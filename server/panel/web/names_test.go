package web

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a3app/loft/server/panel/admproto"
	"github.com/a3app/loft/server/panel/store"
	"golang.org/x/crypto/acme"
)

type nameTestAdm struct{ fakeAdm }

func (a nameTestAdm) Call(ctx context.Context, op string, body, out any) error {
	if op == admproto.OpDomainActivate {
		req := body.(admproto.DomainActivate)
		pair, err := tls.X509KeyPair([]byte(req.Fullchain), []byte(req.Key))
		if err != nil {
			return err
		}
		leaf, err := x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			return err
		}
		if err := leaf.VerifyHostname(req.Name); err != nil {
			return err
		}
		*a.ops = append(*a.ops, op)
		*a.host = req.Name
		*out.(*admproto.NodeInfo) = admproto.NodeInfo{Host: req.Name, Panel: req.Panel}
		return nil
	}
	err := a.fakeAdm.Call(ctx, op, body, out)
	if err == nil && op == admproto.OpNodeInfo {
		out.(*admproto.NodeInfo).Panel = testIP
	}
	return err
}

type nameTransport func(*http.Request) (*http.Response, error)

func (rt nameTransport) RoundTrip(r *http.Request) (*http.Response, error) { return rt(r) }

func TestFreeNameWizard(t *testing.T) {
	for _, label := range []string{"11223344556677889900", "my-node"} {
		t.Run(label, func(t *testing.T) { testFreeNameWizard(t, label) })
	}
}

func testFreeNameWizard(t *testing.T, label string) {
	e := newEnv(t)
	c, csrf := e.owner()
	s := e.srv
	s.AutoIP = testIP
	helper := nameTestAdm{s.Adm("test").(fakeAdm)}
	*helper.host = testIP
	s.Adm = func(string) Adm { return helper }
	const zone = "n.example.org"
	name := label + "." + zone
	const path = "/api/wizard/subdomain"
	claim := func(action string) resp { return e.do("POST", path, map[string]string{"action": action}, c, csrf) }
	apply := func(host string) map[string]any {
		return e.job(e.do("POST", "/api/domain", map[string]string{"name": host, "panel": testIP}, c, csrf), c)
	}
	if r := claim("claim"); r.code != 400 {
		t.Fatalf("registry should be off: %v", r)
	}
	n, err := NewFreeNames(s.ACME.Dir, zone, testIP)
	if err != nil {
		t.Fatal(err)
	}
	s.Names = n
	if r := claim("claim"); r.code != 422 {
		t.Fatal("claim before IP HTTPS")
	}
	if r := e.do("POST", path, map[string]string{"action": "claim"}, nil, ""); r.code != 401 {
		t.Fatal("unauthenticated claim")
	}
	if r := claim("renew"); r.code != 400 {
		t.Fatal("browser attempted renewal")
	}
	expiry := time.Now().UTC().Truncate(time.Second).Add(140 * time.Hour)
	if _, err = s.Settings.Update(func(st *store.Settings) {
		st.Domain = testIP
		st.CertUntil = expiry
		st.NodeCertMethod = "http-01"
		st.NodeCertNames = []string{testIP}
	}); err != nil {
		t.Fatal(err)
	}
	if j := apply(name); j["state"] == "done" {
		t.Fatal("unleased name accepted")
	}
	var key string
	if label == "my-node" {
		key = strings.Repeat("ac", 32)
		if err := n.save(nameLease{IP: testIP, Zone: zone, Key: key}); err != nil {
			t.Fatal(err)
		}
	}
	var calls []string
	n.client.Transport = nameTransport(func(req *http.Request) (*http.Response, error) {
		var in struct{ Action, IP, Name string }
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			t.Fatal(err)
		}
		if in.IP != testIP || req.URL.String() != "https://names."+zone+"/v1/lease" || req.Method != "POST" {
			t.Fatal("unexpected request")
		}
		got := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
		if key == "" {
			key = got
		}
		if got != key || len(key) != 64 || (in.Action != "claim" && in.Name != name) {
			t.Fatal("wrong key or name")
		}
		calls = append(calls, in.Action)
		if len(calls) == 1 {
			return nil, io.ErrUnexpectedEOF
		}
		body := fmt.Sprintf(`{"name":"%s","until":%d}`, name, time.Now().Add(48*time.Hour).Unix())
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	if r := claim("claim"); r.code != 422 {
		t.Fatal("lost reply")
	}
	if r := claim("claim"); r.code != 200 || r.body["name"] != name || strings.Contains(r.text, key) {
		t.Fatal("failed retry")
	}
	if f, err := os.Stat(n.path); err != nil || f.Mode().Perm() != 0600 {
		t.Fatal("private lease state")
	}
	if r := e.do("GET", "/api/wizard", nil, c, ""); r.body["free_name"] != name || r.body["install_ip"] != testIP || strings.Contains(r.text, key) {
		t.Fatalf("wizard data %v", r.body)
	}
	s.ACME.lookup = func(context.Context, string) ([]net.IPAddr, error) { return nil, io.EOF }
	if j := apply(name); j["state"] == "done" || !strings.Contains(fmt.Sprint(j["error"]), "IP unchanged") || slices.Contains(e.ops, admproto.OpDomainSet) {
		t.Fatalf("expected no address change %v", j)
	}
	st, _ := s.Settings.Get()
	if *helper.host != testIP || st.Domain != testIP || !st.CertUntil.Equal(expiry) || st.PanelDomain != "" {
		t.Fatalf("lost the IP after ACME error %+v", st)
	}
	l, _ := n.load()
	l.RenewAt = time.Now().Add(-time.Hour).Unix()
	if err := n.save(l); err != nil {
		t.Fatal(err)
	}
	if _, err := n.change(t.Context(), "renew", st); err != nil || len(calls) != 2 {
		t.Fatal("renewed an unused reservation")
	}
	if _, err := s.applyAddress(t.Context(), "test", admproto.DomainSet{Name: name, Panel: testIP}); err != nil {
		t.Fatal(err)
	}
	st, _ = s.Settings.Get()
	if st.PanelDomain != testIP || !st.PanelCertUntil.Equal(expiry) || !st.CertUntil.IsZero() {
		t.Fatal("certificate roles")
	}
	if r := claim("release"); r.code != 422 {
		t.Fatal("released an active name")
	}
	if _, err := n.change(t.Context(), "renew", st); err != nil {
		t.Fatal(err)
	}
	if _, err := n.change(t.Context(), "renew", st); err != nil {
		t.Fatal(err)
	}
	if j := apply(testIP); j["state"] != "done" {
		t.Fatalf("switch to IP %v", j)
	}
	if r := claim("release"); r.code != 200 {
		t.Fatalf("release %v", r)
	}
	if _, err := os.Stat(n.path); !os.IsNotExist(err) || strings.Join(calls, ",") != "claim,claim,renew,release" {
		t.Fatalf("cleanup %v %v", calls, err)
	}
}

func TestFreeNameWaitsForQuota(t *testing.T) {
	const name = "11223344556677889900.n.example.org"
	e := newEnv(t)
	c, csrf := e.owner()
	s := e.srv
	s.AutoIP = testIP
	helper := nameTestAdm{s.Adm("test").(fakeAdm)}
	*helper.host = testIP
	s.Adm = func(string) Adm { return helper }
	orders := mockIssuer(t, e, name, 2)
	ipUntil := time.Now().UTC().Truncate(time.Second).Add(130 * time.Hour)
	update := func(fn func(*store.Settings)) {
		t.Helper()
		if _, err := s.Settings.Update(fn); err != nil {
			t.Fatal(err)
		}
	}
	update(func(st *store.Settings) {
		st.Domain, st.CertUntil, st.NodeCertMethod, st.NodeCertNames = testIP, ipUntil, "http-01", []string{testIP}
	})
	n, err := NewFreeNames(s.ACME.Dir, "n.example.org", testIP)
	if err != nil {
		t.Fatal(err)
	}
	s.Names = n
	lease := nameLease{Name: name, Zone: n.zone, IP: testIP, Key: strings.Repeat("dc", 32), Until: time.Now().Add(40 * time.Hour).Unix()}
	if err := n.save(lease); err != nil {
		t.Fatal(err)
	}
	activate := func() map[string]any {
		t.Helper()
		resp := e.job(e.do("POST", "/api/domain", map[string]string{"name": name, "panel": testIP}, c, csrf), c)
		if resp["state"] != "done" {
			t.Fatalf("waiting interrupted setup %v", resp)
		}
		return resp["result"].(map[string]any)
	}
	result := activate()
	if result["host"] != testIP || result["free_retry_at"] == nil {
		t.Fatalf("bad job result %+v", result)
	}
	activate()
	assertWaiting := func(delay time.Duration, count int32) {
		t.Helper()
		st, _ := s.Settings.Get()
		left := time.Until(time.Unix(st.FreeRetryAt, 0))
		if st.FreePending != name || st.Domain != testIP || st.PanelDomain != "" || *helper.host != testIP || !st.CertUntil.Equal(ipUntil) || left < delay-time.Minute || left > delay+time.Minute || orders.Load() != count || slices.Contains(e.ops, admproto.OpDomainSet) || slices.Contains(e.ops, admproto.OpDomainActivate) || slices.Contains(e.ops, admproto.OpCertInstall) {
			t.Fatalf("IP interrupted, wrong deadline or duplicate order: %+v, orders %d, ops %v", st, orders.Load(), e.ops)
		}
		w := e.do("GET", "/api/wizard", nil, c, "")
		if w.body["domain"] != testIP || w.body["free_name"] != name || w.body["free_retry_at"] != float64(st.FreeRetryAt) {
			t.Fatalf("wizard %+v", w.body)
		}
	}
	assertWaiting(2*time.Hour, 1)

	// Restart both stores, preserving only the files.
	s.Settings = store.OpenSettings(s.ACME.Dir)
	s.Names, err = NewFreeNames(s.ACME.Dir, n.zone, testIP)
	if err != nil {
		t.Fatal(err)
	}
	renewals := 0
	s.Names.client.Transport = nameTransport(func(r *http.Request) (*http.Response, error) {
		var in struct{ Action, Name string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Action != "renew" || in.Name != name {
			t.Fatal("lease renewal", err, in)
		}
		renewals++
		b := fmt.Sprintf(`{"name":"%s","until":%d}`, name, time.Now().Add(48*time.Hour).Unix())
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(b))}, nil
	})
	run := func() {
		t.Helper()
		if err := s.followNameOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	run()
	assertWaiting(2*time.Hour, 1)
	if renewals != 1 {
		t.Fatal("pending lease not renewed")
	}
	due := func(st *store.Settings) { st.FreeRetryAt = time.Now().Add(-time.Minute).Unix() }
	update(due)
	run()
	run()
	assertWaiting(3*time.Hour, 2)
	update(due)
	run()
	run()
	st, _ := s.Settings.Get()
	if st.FreePending != "" || st.FreeRetryAt != 0 || st.Domain != name || st.PanelDomain != testIP || !st.PanelCertUntil.Equal(ipUntil) || time.Until(st.CertUntil) < 89*24*time.Hour || !slices.Equal(st.NodeCertNames, []string{name}) || !slices.Equal(st.PanelCertNames, []string{testIP}) || orders.Load() != 3 || *helper.host != name || !slices.Contains(e.ops, admproto.OpDomainActivate) {
		t.Fatalf("bad transition: %+v, %d orders", st, orders.Load())
	}
}

func TestFreeNameCancelAndExpiry(t *testing.T) {
	for _, action := range []string{"ip", "own", "release", "expired", "different-name"} {
		t.Run(action, func(t *testing.T) {
			e := newEnv(t)
			c, csrf := e.owner()
			s := e.srv
			s.AutoIP = testIP
			n, err := NewFreeNames(s.ACME.Dir, "n.example.org", testIP)
			if err != nil {
				t.Fatal(err)
			}
			s.Names = n
			n.client.Transport = offlineRT{}
			const name = "11223344556677889900.n.example.org"
			l := nameLease{IP: testIP, Zone: n.zone, Name: name, Key: strings.Repeat("dc", 32), Until: time.Now().Add(48 * time.Hour).Unix()}
			if action == "expired" {
				l.Until = time.Now().Unix() - 1
			}
			if action == "different-name" {
				l.Name = "99887766554433221100.n.example.org"
			}
			if err := n.save(l); err != nil {
				t.Fatal(err)
			}
			s.Settings.Update(func(st *store.Settings) {
				st.Domain, st.CertUntil, st.FreePending, st.FreeRetryAt = testIP, time.Now().Add(120*time.Hour), name, time.Now().Unix()-1
			})
			switch action {
			case "ip", "own":
				host := testIP
				if action == "own" {
					host = "mine.example.net"
				}
				j := e.job(e.do("POST", "/api/domain", map[string]string{"name": host, "panel": testIP}, c, csrf), c)
				if j["state"] != "done" {
					t.Fatal(j)
				}
			case "release":
				if r := e.do("POST", "/api/wizard/subdomain", map[string]string{"action": "release"}, c, csrf); r.code != 422 {
					t.Fatal("expected offline registry")
				}
			}
			if err := s.followNameOnce(t.Context()); err != nil {
				t.Fatal(err)
			}
			st, _ := s.Settings.Get()
			if st.FreePending != "" || st.FreeRetryAt != 0 || slices.Contains(e.ops, admproto.OpDomainActivate) {
				t.Fatal("pending not cleared", st)
			}
		})
	}
}

func TestQuotaResponse(t *testing.T) {
	for _, tc := range []struct {
		status          int
		problem, header string
		want            time.Duration
	}{
		{429, "", "", time.Hour},
		{429, "", "not a date", time.Hour},
		{400, "urn:ietf:params:acme:error:rateLimited", "5400", 90 * time.Minute},
		{403, "urn:ietf:params:acme:error:unauthorized", "120", 0},
		{503, "", "20", 0},
	} {
		h := make(http.Header)
		h.Set("Retry-After", tc.header)
		err := fmt.Errorf("ACME order: %w", &acme.Error{StatusCode: tc.status, ProblemType: tc.problem, Header: h})
		if d, limited := acmeLimited(err); d != tc.want || limited != (tc.want != 0) {
			t.Errorf("unexpected retry %s, %v for %+v", d, limited, tc)
		}
	}
}

func TestFreeNameRetainedAfterDNSPause(t *testing.T) {
	n, err := NewFreeNames(t.TempDir(), "lft.cx", testIP)
	if err != nil {
		t.Fatal(err)
	}
	name := "home.lft.cx"
	now := time.Now().Truncate(time.Second)
	l := nameLease{Name: name, Zone: n.zone, IP: testIP, Key: strings.Repeat("ef", 32), Until: now.Add(12 * time.Hour).Unix(), RenewAt: now.Add(-29 * 24 * time.Hour).Unix()}
	if err = n.save(l); err != nil {
		t.Fatal(err)
	}
	calls := 0
	term := now.Add(30 * 24 * time.Hour).Unix()
	n.client.Transport = nameTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var query struct{ Action, Name string }
		if json.NewDecoder(r.Body).Decode(&query) != nil || query.Name != name || query.Action != "renew" {
			t.Fatal(query)
		}
		b := fmt.Sprintf(`{"name":%q,"until":%d,"leaseUntil":%d}`, name, now.Add(48*time.Hour).Unix(), term)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(b))}, nil
	})
	for _, domain := range []string{testIP, name, name} {
		if _, err = n.change(t.Context(), "renew", store.Settings{Domain: domain}); err != nil {
			t.Fatal(err)
		}
	}
	saved, err := n.load()
	if err != nil || calls != 1 || saved.Until != term || saved.RenewAt < now.Add(6*time.Hour).Unix() || saved.RenewAt > now.Add(6*time.Hour+time.Minute).Unix() {
		t.Fatalf("unexpected heartbeat count %d or deadline %d, %v", calls, saved.Until, err)
	}
}
