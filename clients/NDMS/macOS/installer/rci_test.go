package main

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRCILoginRequiresTrustedHTTPS(t *testing.T) {
	var posts atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.URL.Path != "/auth" {
			t.Error("unexpected request")
		}
		switch r.Method {
		case http.MethodGet:
			w.Header().Set("X-NDM-Realm", "router")
			w.Header().Set("X-NDM-Challenge", "fixture-challenge")
			w.WriteHeader(http.StatusUnauthorized)
		case http.MethodPost:
			posts.Add(1)
			var body struct{ Login, Password string }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Login != "admin" || body.Password != "3cb4e3634bc1c01f0fb60648238d7f47dfe5bd0088910f54e2c1d9e35904d9cd" {
				t.Error("incompatible KeeneticOS authentication response")
			}
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "ok", Secure: true})
		default:
			t.Error("unexpected method")
		}
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	defer srv.Close()
	r := NewRCI(strings.TrimPrefix(srv.URL, "https://"))
	if err := r.Login("", "fixture-password"); !errors.Is(err, errRouterHTTPS) || posts.Load() != 0 {
		t.Fatal("sent credentials to an untrusted server")
	}
	r.Client.Transport = srv.Client().Transport
	if err := r.Login("", "fixture-password"); err != nil || posts.Load() != 1 || r.Cookie != "session=ok" {
		t.Fatalf("trusted login failed: %v", err)
	}
}

func TestRCILoginRejectsHTTPAndRedirects(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("X-NDM-Realm", "router")
		w.Header().Set("X-NDM-Challenge", "fixture-challenge")
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	r := NewRCI(strings.TrimPrefix(srv.URL, "https://"))
	r.Client.Transport = srv.Client().Transport
	if err := r.Login("admin", "fixture-password"); err == nil || calls.Load() != 1 {
		t.Fatal("accepted a redirect as a challenge")
	}
	r.Base = "http://router.invalid"
	if err := r.Login("admin", "fixture-password"); !errors.Is(err, errRouterHTTPS) {
		t.Fatal("accepted cleartext login")
	}
}
