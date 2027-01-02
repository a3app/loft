package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLeaseLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosts")
	r, err := openRegistry(path, "n.example.org")
	if err != nil {
		t.Fatal(err)
	}
	const ip = "93.184.216.34"
	token := strings.Repeat("dc", 32)
	call := func(action, name, src, key string, want int) string {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"action": action, "ip": ip, "name": name})
		q := httptest.NewRequest("POST", "/v1/lease", strings.NewReader(string(body)))
		q.RemoteAddr = "127.0.0.1:4500"
		q.Header.Set("X-Real-IP", src)
		q.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, q)
		if w.Code != want {
			t.Fatalf("%s status %d: %s", action, w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), key) {
			t.Fatal("secret in reply")
		}
		var reply struct{ Name string }
		json.Unmarshal(w.Body.Bytes(), &reply)
		return reply.Name
	}
	call("claim", "", "1.1.1.1", token, 400)
	call("claim", "chosen.n.example.org", ip, token, 400)
	name := call("claim", "", ip, token, 200)
	if !r.valid(name) || call("claim", "", ip, token, 200) != name {
		t.Fatal("claim not idempotent")
	}
	other := strings.Repeat("fe", 32)
	call("claim", "", ip, other, 409)
	call("release", name, ip, other, 403)
	call("renew", name, ip, other, 403)
	call("renew", name, ip, token, 200)
	if got, err := os.ReadFile(path); err != nil || !strings.Contains(string(got), ip+" "+name+" #") || strings.Contains(string(got), token) {
		t.Fatal("hosts entry or digest missing")
	}
	r, err = openRegistry(path, "n.example.org")
	if err != nil {
		t.Fatal(err)
	}
	call("release", name, ip, token, 200)
	call("renew", name, ip, token, 410)
	second := call("claim", "", ip, other, 200)
	if second == name {
		t.Fatal("reissued name")
	}
	call("release", second, ip, other, 200)
	third := call("claim", "", ip, other, 200)
	call("release", third, ip, other, 200)
	call("claim", "", ip, other, 429)
	if err := r.expire(time.Now().Add(25 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	fourth := call("claim", "", ip, other, 200)
	if err := r.expire(time.Now().Add(30*24*time.Hour + time.Minute)); err != nil {
		t.Fatal(err)
	}
	call("renew", fourth, ip, other, 410)
	got, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(got), ip) || !strings.Contains(string(got), "# "+name) || !strings.Contains(string(got), "# "+second) {
		t.Fatalf("expiry: %s", got)
	}
}

func TestGuestOfflineRetention(t *testing.T) {
	const ip = "1.2.3.4"
	path := filepath.Join(t.TempDir(), "hosts")
	open := func() *registry {
		r, err := openRegistry(path, "lft.cx")
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := open()
	call := func(action, name, token string, want int) string {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"ip": ip, "action": action, "name": name})
		req := httptest.NewRequest("POST", "/v1/lease", strings.NewReader(string(body)))
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("X-Real-IP", ip)
		req.Header.Set("Authorization", "Bearer "+strings.Repeat(token, 32))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s: %d %s", action, w.Code, w.Body.String())
		}
		if want != 200 {
			return ""
		}
		var reply struct {
			Name              string
			Until, LeaseUntil int64
		}
		if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
			t.Fatal(err)
		}
		if reply.LeaseUntil-reply.Until != 28*86400 || reply.LeaseUntil != r.entries[reply.Name].Until {
			t.Fatal(reply)
		}
		return reply.Name
	}
	name := call("claim", "", "ac", 200)
	l := r.entries[name]
	if l.Until != l.Issued+30*86400 {
		t.Fatal("wrong guest term")
	}
	// Simulate the last successful renewal 29 days ago.
	l.Issued -= 29 * 86400
	l.Until -= 29 * 86400
	r.entries[name] = l
	if err := r.expire(time.Now()); err != nil {
		t.Fatal(err)
	}
	published := func() bool {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(string(b), "\n"+ip+" "+name+" #")
	}
	r = open()
	if published() || r.entries[name].info(time.Now().Unix()).Status != "offline" {
		t.Fatal("stale address still published or reservation lost")
	}
	call("renew", name, "ab", 403)
	call("claim", "", "ab", 409)
	call("renew", name, "ac", 200)
	r = open()
	next := r.entries[name]
	if !published() || next.Issued != l.Issued || next.Until < time.Now().Unix()+30*86400-5 {
		t.Fatal("valid renewal did not restore DNS")
	}
	next.Until -= 3 * 86400
	r.entries[name] = next
	if err := r.expire(time.Now()); err != nil {
		t.Fatal(err)
	}
	if call("claim", "", "ac", 200) != name || !published() {
		t.Fatal("failed to retry the original claim after a DNS pause")
	}
	next = r.entries[name]
	if err := r.expire(time.Unix(next.Until, 0)); err != nil {
		t.Fatal(err)
	}
	call("renew", name, "ac", 410)
	if published() || r.entries[name].End != "expired" {
		t.Fatal("expired lease not retired")
	}
}
