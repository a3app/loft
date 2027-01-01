package ingress

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/a3app/loft/internal/forward"
	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/internal/transport"
	"github.com/a3app/loft/internal/wire"
)

type testConn struct{ net.Conn }

func (testConn) LocalAddr() net.Addr { return &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 443} }
func (testConn) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP("198.51.100.8"), Port: 12345}
}

func TestSharedTLSAndWebAuth(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	cert := server.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	pair := forward.KeyPair{Chain: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})), Key: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}))}
	site := server.Certificate().DNSNames[0]
	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		calls.Add(1)
		if q.Host != site || q.Header.Get("X-Forwarded-For") != "198.51.100.8" || q.Header.Get("Cookie") != "app=ok" {
			t.Errorf("unexpected upstream headers %v", q.Header)
		}
		w.Header().Add("Set-Cookie", "loft_panel=bad")
		w.Header().Add("Set-Cookie", "foo=y; Domain=.example.org")
		fmt.Fprint(w, "success")
	}))
	defer upstream.Close()
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.FormValue("ticket") == digest(strings.Repeat("a", 64)) && q.FormValue("proof") == digest(strings.Repeat("b", 64)) {
			w.WriteHeader(204)
			return
		}
		w.WriteHeader(401)
	}))
	defer panel.Close()
	e := New(nil, 443)
	defer e.Close()
	e.dial = func(ctx context.Context, r forward.Rule, proto string, p int) (net.Conn, error) {
		if proto != "tcp" || p != 8123 {
			t.Errorf("%s %d", proto, p)
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", upstream.Listener.Addr().String())
	}
	r := forward.Rule{ID: "web", On: true, Bind: "192.0.2.10", Member: "bob", Kind: "https", Domain: site, From: 443, To: 8123, Access: "login", Cert: "test"}
	conf := forward.Config{Rules: []forward.Rule{r}, Pairs: map[string]forward.KeyPair{"test": pair}, Panel: "panel.example.org", Local: panel.Listener.Addr().String()}
	if err := e.Apply(conf); err != nil {
		t.Fatal(err)
	}
	portal := "https://panel.example.org"
	run := func(host, cookie string, want int) {
		t.Helper()
		a, b := net.Pipe()
		defer a.Close()
		a.SetDeadline(time.Now().Add(4 * time.Second))
		go func() {
			c, name, err := transport.PeekSNI(testConn{b})
			if err != nil || !e.TLS(c, name) {
				b.Close()
			}
		}()
		c := tls.Client(a, &tls.Config{ServerName: site, RootCAs: pool})
		req, _ := http.NewRequest("GET", "https://"+host+"/path?test=1", nil)
		req.Header.Set("X-Forwarded-For", "spoofed")
		req.Header.Set("Cookie", "app=ok; loft_panel=secret; "+gateCookie+"="+cookie)
		if err := req.Write(c); err != nil {
			t.Fatal(err)
		}
		res, err := http.ReadResponse(bufio.NewReader(c), req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%d: %s", res.StatusCode, body)
		}
		if want == 303 && !strings.HasPrefix(res.Header.Get("Location"), portal+"/#service/web/") {
			t.Fatal(res.Header)
		}
		if want == 200 && (string(body) != "success" || len(res.Cookies()) != 1 || res.Cookies()[0].Domain != "") {
			t.Fatalf("bad proxy response %v %s", res.Header, body)
		}
	}
	run(site, "none", 303)
	current := e.lookup(endpoint{socket{r.Bind, 443, "tcp"}, site})
	if err := e.Apply(conf); err != nil || current.ctx.Err() != nil {
		t.Fatalf("reload disrupted unchanged HTTPS route: %v", err)
	}
	conf.PanelPort = 24443
	if err := e.Apply(conf); err != nil {
		t.Fatal(err)
	}
	portal += ":24443"
	run(site, "none", 303)
	run("other.example.org", "none", 421)
	if calls.Load() != 0 {
		t.Fatal("upstream reached before login")
	}
	run(site, strings.Repeat("a", 64)+"."+strings.Repeat("b", 64), 200)
	if calls.Load() != 1 {
		t.Fatal("missing upstream request")
	}
}

type echoL3 struct{ o *transport.Overlay }

func (p *echoL3) WriteIP(b []byte) error {
	pkt := append([]byte(nil), b...)
	copy(pkt[12:16], b[16:20])
	copy(pkt[16:20], b[12:16])
	copy(pkt[20:22], b[22:24])
	copy(pkt[22:24], b[20:22])
	p.o.DeliverL3(p, pkt)
	return nil
}
func TestL3UDPReturn(t *testing.T) {
	o := transport.NewOverlay(&netconf.Network{Enabled: true, ID: "n", Routes: []netconf.Route{{Dst: "192.168.10.0/24", Member: "test"}}, CIDR: "10.1.0.0/24", Gateway: "10.1.0.1", Members: []netconf.Member{{Authorized: true, IP: "10.1.0.2", ID: "test"}}})
	e := New(o, 443)
	defer e.Close()
	sink := &echoL3{o}
	var st wire.Status
	o.BindL3(&st, wire.Hello{MemberID: "test", InstanceID: "abc"}, sink, nil)
	defer o.DetachL3(sink)
	if !st.Code.OK() {
		t.Fatal(st.Code)
	}
	for _, rule := range []forward.Rule{{Member: "test"}, {IP: "192.168.10.4"}} {
		c, err := e.open(t.Context(), rule, "udp", 1234)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(time.Second))
		if _, err = c.Write([]byte("ping")); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 16)
		n, err := c.Read(buf)
		if err != nil || string(buf[:n]) != "ping" {
			t.Fatal(n, err)
		}
	}
}

func TestMappingRemoved(t *testing.T) {
	e := New(nil, 443)
	r := forward.Rule{ID: "tls", On: true, Bind: "192.0.2.10", Member: "bob", Kind: "tls", Domain: "pass.example.org", From: 443, To: 8443, Access: "public"}
	if err := e.Apply(forward.Config{Rules: []forward.Rule{r}}); err != nil {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	client, backend := net.Pipe()
	defer backend.Close()
	e.dial = func(_ context.Context, _ forward.Rule, _ string, p int) (net.Conn, error) {
		if p != 8443 {
			t.Error(p)
		}
		return client, nil
	}
	if e.TLS(testConn{b}, "unknown.example.org") || !e.TLS(testConn{b}, r.Domain) {
		t.Fatal("SNI routing")
	}
	a.SetDeadline(time.Now().Add(time.Second))
	backend.SetDeadline(time.Now().Add(time.Second))
	go io.WriteString(a, "hello")
	buf := make([]byte, 5)
	if _, err := io.ReadFull(backend, buf); err != nil || string(buf) != "hello" {
		t.Fatal(err)
	}
	e.Close()
	if _, err := backend.Read(buf); err != io.EOF {
		t.Fatalf("upstream not closed: %v", err)
	}
}
