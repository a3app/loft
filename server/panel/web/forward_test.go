package web

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/a3app/loft/internal/forward"
	"github.com/a3app/loft/server/panel/admproto"
	"github.com/a3app/loft/server/panel/auth"
)

type testForwardAdm struct {
	Adm
	rule forward.Rule
}

func (f testForwardAdm) Call(ctx context.Context, op string, body, out any) error {
	if op == admproto.OpForwardGet {
		*out.(*forward.View) = forward.View{Rules: []forward.Rule{f.rule}}
		return nil
	}
	return f.Adm.Call(ctx, op, body, out)
}

func TestServiceTicketIsolation(t *testing.T) {
	e := newEnv(t)
	c, csrf := e.owner()
	f := testForwardAdm{e.srv.Adm("admin"), forward.Rule{On: true, ID: "nas", Domain: "nas.example.org", Kind: "https", From: 443, Access: "selected", Users: []string{"other"}}}
	e.srv.Adm = func(string) Adm { return f }
	proof := auth.Key("only in the browser")
	grant := func(token string) resp {
		return e.do("POST", "/api/forward/grant", map[string]string{"id": "nas", "proof": proof}, c, token, "Remote", "127.0.0.1:3214", "X-Forwarded-Proto", "https")
	}
	if got := grant(csrf); got.code != 403 {
		t.Fatalf("unlisted owner granted access: %v", got)
	}
	f.rule.Roles = []string{"owner"}
	if got := grant(""); got.code != 403 {
		t.Fatal("missing CSRF accepted")
	}
	got := grant(csrf)
	if got.code != 200 || strings.Contains(got.text, c.Value) {
		t.Fatal(got.code)
	}
	dest, err := url.Parse(got.body["url"].(string))
	if err != nil || dest.Host != f.rule.Domain || dest.Scheme != "https" {
		t.Fatal(dest)
	}
	form := url.Values{"proof": {proof}, "ticket": {auth.Key(dest.Query().Get("code"))}, "site": {f.rule.URL()}, "id": {"nas"}, "exchange": {"true"}}
	check := func(want int, external bool) {
		t.Helper()
		req := httptest.NewRequest("POST", "http://127.0.0.1/api/forward/check", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.RemoteAddr = "127.0.0.1:8443"
		if external {
			req.Header.Set("X-Forwarded-For", "192.0.2.1")
		}
		w := httptest.NewRecorder()
		e.h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("check got %d want %d", w.Code, want)
		}
	}
	check(http.StatusNotFound, true)
	form.Set("proof", "other")
	check(401, false)
	form.Set("proof", proof)
	check(204, false)
	check(401, false)
	form.Set("exchange", "false")
	form.Set("site", "https://other.example.org")
	check(401, false)
	form.Set("site", f.rule.URL())
	check(204, false)
	e.srv.Sessions.Delete(c.Value)
	check(401, false)
}

type saveForwardAdm struct {
	Adm
	saved     forward.Config
	preflight bool
}

func (f *saveForwardAdm) Call(ctx context.Context, op string, body, out any) error {
	switch op {
	case admproto.OpForwardGet:
		*out.(*forward.View) = forward.View{Rules: f.saved.Rules, Base: "test"}
		return nil
	case admproto.OpForwardApply:
		v := body.(forward.Apply)
		if v.Check {
			f.preflight = true
		} else {
			f.saved = v.Config
		}
		return nil
	}
	return f.Adm.Call(ctx, op, body, out)
}

func TestForwardServiceCertificate(t *testing.T) {
	e := newEnv(t)
	e.domainsDir()
	c, csrf := e.owner()
	f := &saveForwardAdm{Adm: e.srv.Adm("admin")}
	e.srv.Adm = func(string) Adm { return f }
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	cert := srv.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	host := srv.Certificate().DNSNames[0]
	upload := map[string]string{
		"use":       "service",
		"fullchain": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})),
		"key":       string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})),
	}
	j := e.job(e.do("POST", "/api/domains/cert/upload", upload, c, csrf), c)
	if j["state"] != "done" {
		t.Fatal(j)
	}
	rule := forward.Rule{On: true, Bind: "192.0.2.10", Member: "alice", Kind: "https", Domain: host, From: 443, To: 8123, Access: "login"}
	j = e.job(e.do("POST", "/api/forward", map[string]any{"base": "test", "rule": rule}, c, csrf), c)
	if j["state"] != "done" || len(f.saved.Rules) != 1 || !f.preflight {
		t.Fatal(j)
	}
	id := f.saved.Rules[0].Cert
	if id == "" || f.saved.Pairs[id].Key != upload["key"] {
		t.Fatal("failed to reuse certificate")
	}
	view := e.do("GET", "/api/forward", nil, c, "")
	if view.code != 200 || !strings.Contains(view.text, host) || strings.Contains(view.text, "PRIVATE KEY") {
		t.Fatal("bad service view")
	}
	if resp := e.do("POST", "/api/domains/cert/delete", map[string]string{"id": id}, c, csrf); resp.code != 409 {
		t.Fatal("removed certificate in use", resp.code)
	}
	e.srv.ACME.put("proof", "answer")
	if resp := e.do("GET", "/.well-known/acme-challenge/proof", nil, nil, "", "Host", host); resp.text != "answer" {
		t.Fatal("HTTP-01 failed", resp.code)
	}
	if resp := e.do("GET", "/.well-known/acme-challenge/../../api/forward", nil, c, "", "Host", host); resp.code != 421 {
		t.Fatal("unknown host reached mux", resp.code)
	}
}
