package web

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/a3app/loft/server/panel/admproto"
	"github.com/a3app/loft/server/panel/store"
)

const testIP = "93.184.216.34" // Never dialed. All I/O stays on httptest.
type ipAdm struct{ installed int }

func (a *ipAdm) Call(ctx context.Context, op string, in, out any) error {
	switch op {
	case admproto.OpNodeInfo:
		*out.(*admproto.NodeInfo) = admproto.NodeInfo{Host: testIP, Panel: testIP}
	case admproto.OpCertInstall:
		c := in.(admproto.CertInstall)
		p, err := tls.X509KeyPair([]byte(c.Fullchain), []byte(c.Key))
		if err != nil {
			return err
		}
		leaf, err := x509.ParseCertificate(p.Certificate[0])
		if err != nil {
			return err
		}
		if err = leaf.VerifyHostname(testIP); err != nil {
			return err
		}
		if c.Target != "node" {
			return fmt.Errorf("target %s", c.Target)
		}
		a.installed++
	default:
		return fmt.Errorf("unexpected op %s", op)
	}
	return nil
}

func TestIPBootAndRenewal(t *testing.T) {
	e := newEnv(t)
	s := e.srv
	s.AutoIP = testIP
	s.Hosts = []string{testIP}
	helper := new(ipAdm)
	s.Adm = func(by string) Adm { return helper }
	orders := mockIssuer(t, e, testIP, 0)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if delay := s.renewOnce(ctx); delay != time.Hour {
		t.Errorf("retry in %s", delay)
	}
	st, err := s.Settings.Get()
	if err != nil || st.Domain != testIP || st.NodeCertMethod != "http-01" || time.Until(st.CertUntil) < 159*time.Hour || helper.installed != 1 {
		t.Fatalf("first issue: %+v, %v", st, err)
	}
	s.renewOnce(ctx)
	if orders.Load() != 1 {
		t.Fatal("duplicate order")
	}
	s.Settings.Update(func(x *store.Settings) { x.CertUntil = time.Now().Add(70 * time.Hour) })
	s.renewOnce(ctx)
	if orders.Load() != 2 || helper.installed != 2 {
		t.Fatalf("renewal orders %d, installs %d", orders.Load(), helper.installed)
	}
	s.Settings.Update(func(x *store.Settings) {
		x.Domain = "own.example.org"
		x.CertUntil = time.Time{}
		x.NodeCertNames = nil
	})
	s.renewOnce(ctx)
	if orders.Load() != 2 {
		t.Fatal("overwrote a custom address")
	}
}

func TestIPCertificateBoundaries(t *testing.T) {
	a := &ACME{localIPs: func() []net.IP { return nil }, probe: func(*http.Request) (*http.Response, error) { t.Fatal("unexpected probe"); return nil, nil }}
	for _, ip := range []string{"100.64.1.1", "10.1.2.3", "192.0.2.1", "127.0.0.1", "169.254.169.254", "0.0.0.0", "::1", "224.0.0.1", "198.18.0.9", "240.0.0.1"} {
		if PublicIPv4(ip) {
			t.Errorf("not public: %s", ip)
		}
	}
	if a.Preflight(context.Background(), testIP) == nil {
		t.Fatal("nonlocal address allowed")
	}
	if _, err := a.IssueNames(context.Background(), []string{testIP, "dns.example.org"}, "", nil); err == nil {
		t.Fatal("mixed identifiers")
	}
	if certDue(testIP, "http-01", time.Now().Add(100*time.Hour)) || !certDue(testIP, "http-01", time.Now().Add(48*time.Hour)) || !certDue("node.example.org", "http-01", time.Now().Add(10*24*time.Hour)) || certDue(testIP, "upload", time.Now().Add(time.Hour)) {
		t.Fatal("incorrect renewal window")
	}
}

// mockIssuer exercises the actual ACME client, including HTTP-01, locally.
func mockIssuer(t *testing.T, e *env, host string, limited int32) *atomic.Int32 {
	s := e.srv
	s.ACME.localIPs = func() []net.IP { return []net.IP{net.ParseIP(testIP)} }
	kind, profile := "ip", "shortlived"
	if host != testIP {
		kind, profile = "dns", ""
	}
	s.ACME.lookup = func(_ context.Context, name string) ([]net.IPAddr, error) {
		if kind != "dns" || name != host {
			t.Errorf("unexpected DNS lookup for %s", name)
		}
		return []net.IPAddr{{IP: net.ParseIP(testIP)}}, nil
	}
	answer := func(url string) string {
		req := httptest.NewRequest("GET", url, nil)
		w := httptest.NewRecorder()
		e.h.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Errorf("challenge response %d", w.Code)
		}
		return w.Body.String()
	}
	s.ACME.probe = func(req *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		e.h.ServeHTTP(w, req)
		return w.Result(), nil
	}
	var orders atomic.Int32
	var accepted atomic.Bool
	var chain atomic.Value
	ca, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		w.Header().Set("Replay-Nonce", "bm9uY2U")
		w.Header().Set("Content-Type", "application/json")
		decode := func(dst any) {
			var jws struct{ Payload string }
			if err := json.NewDecoder(r.Body).Decode(&jws); err != nil {
				t.Error(err)
			}
			raw, err := base64.RawURLEncoding.DecodeString(jws.Payload)
			if err != nil {
				t.Error(err)
			}
			if err := json.Unmarshal(raw, dst); err != nil {
				t.Error(err)
			}
		}
		switch r.URL.Path {
		case "/dir":
			fmt.Fprintf(w, `{"newNonce":"%[1]s/nonce","newAccount":"%[1]s/signup","newOrder":"%[1]s/new","meta":{"profiles":{"shortlived":"test"}}}`, base)
		case "/nonce":
		case "/signup":
			w.Header().Set("Location", base+"/account")
			w.WriteHeader(201)
			fmt.Fprint(w, `{"status":"valid"}`)
		case "/new":
			var order struct {
				Profile     string
				Identifiers []struct{ Type, Value string }
			}
			decode(&order)
			if order.Profile != profile || len(order.Identifiers) != 1 || order.Identifiers[0].Type != kind || order.Identifiers[0].Value != host {
				t.Errorf("bad order %+v", order)
			}
			if attempt := orders.Add(1); attempt <= limited {
				retry := "7200"
				if attempt == 2 {
					retry = time.Now().Add(3 * time.Hour).UTC().Format(http.TimeFormat)
				}
				w.Header().Set("Retry-After", retry)
				w.WriteHeader(http.StatusTooManyRequests)
				fmt.Fprint(w, `{"type":"urn:ietf:params:acme:error:rateLimited","detail":"test limit"}`)
				return
			}
			accepted.Store(false)
			w.Header().Set("Location", base+"/order")
			w.WriteHeader(201)
			fmt.Fprintf(w, `{"status":"pending","authorizations":["%s/auth"]}`, base)
		case "/auth":
			status := "pending"
			if accepted.Load() {
				status = "valid"
			}
			fmt.Fprintf(w, `{"status":"%s","identifier":{"type":"%s","value":"%s"},"challenges":[{"type":"http-01","url":"%s/check","token":"mytoken"}]}`, status, kind, host, base)
		case "/check":
			if !strings.HasPrefix(answer("http://"+host+"/.well-known/acme-challenge/mytoken"), "mytoken.") {
				t.Error("missing key authorization")
			}
			accepted.Store(true)
			fmt.Fprint(w, `{"status":"valid","type":"http-01"}`)
		case "/order":
			fmt.Fprintf(w, `{"status":"ready","finalize":"%s/sign"}`, base)
		case "/sign":
			var body struct{ CSR string }
			decode(&body)
			der, err := base64.RawURLEncoding.DecodeString(body.CSR)
			if err != nil {
				t.Error(err)
				return
			}
			csr, err := x509.ParseCertificateRequest(der)
			if err != nil {
				t.Error(err)
				return
			}
			if kind == "dns" {
				if len(csr.IPAddresses) != 0 || len(csr.DNSNames) != 1 || csr.DNSNames[0] != host {
					t.Error("expected the individual DNS name only")
				}
			} else if len(csr.DNSNames) != 0 || len(csr.IPAddresses) != 1 || csr.IPAddresses[0].String() != testIP {
				t.Error("expected an IP SAN only")
			}
			leaf := &x509.Certificate{SerialNumber: big.NewInt(42), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(160 * time.Hour), IPAddresses: csr.IPAddresses, DNSNames: csr.DNSNames}
			if kind == "dns" {
				leaf.NotAfter = time.Now().Add(90 * 24 * time.Hour)
			}
			b, err := x509.CreateCertificate(rand.Reader, leaf, leaf, csr.PublicKey, ca)
			if err != nil {
				t.Error(err)
				return
			}
			chain.Store(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: b}))
			w.Header().Set("Location", base+"/order")
			fmt.Fprintf(w, `{"status":"valid","certificate":"%s/chain"}`, base)
		case "/chain":
			w.Header().Set("Content-Type", "application/pem-certificate-chain")
			w.Write(chain.Load().([]byte))
		default:
			t.Errorf("unexpected URL %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	s.ACME.URL = server.URL + "/dir"
	return &orders
}
