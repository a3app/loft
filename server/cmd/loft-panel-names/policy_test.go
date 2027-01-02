package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPolicyRegistry(t *testing.T) {
	const ip = "1.2.3.4"
	const name = "my-node.lft.cx"
	token := strings.Repeat("ab", 32)
	raw, _ := hex.DecodeString(token)
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	var answer atomic.Value
	answer.Store("")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := map[string]string{}
		if r.Method != "POST" || r.URL.Path != "/internal/names/authorize" || r.Header.Get("Authorization") != "" ||
			json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 3 || body["zone"] != "lft.cx" || body["ip"] != ip || body["digest"] != digest {
			t.Error("expected just IP, zone and key digest")
		}
		label := answer.Load().(string)
		if label == "" {
			w.WriteHeader(403)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"name": label, "leaseDays": 90})
	}))
	defer ts.Close()
	path := filepath.Join(t.TempDir(), "hosts")
	open := func() *registry {
		r, err := openRegistry(path, "lft.cx")
		if err != nil {
			t.Fatal(err)
		}
		r.slimPort = uint(ts.Listener.Addr().(*net.TCPAddr).Port)
		return r
	}
	r := open()
	call := func(verb, label string, code int) {
		t.Helper()
		data, _ := json.Marshal(map[string]string{"action": verb, "ip": ip, "name": label})
		q := httptest.NewRequest("POST", "/v1/lease", strings.NewReader(string(data)))
		q.RemoteAddr = "127.0.0.1:4900"
		q.Header.Set("X-Real-IP", ip)
		q.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, q)
		if w.Code != code || strings.Contains(w.Body.String(), token) || (code == 200 && verb != "release" && !strings.Contains(w.Body.String(), name)) {
			t.Fatalf("unexpected %s response %d %s", verb, w.Code, w.Body.String())
		}
	}
	call("claim", "", 403)
	for _, invalid := range []string{"a.foreign.example", "second.level.lft.cx", "-host.lft.cx"} {
		answer.Store(invalid)
		call("claim", "", 503)
	}
	answer.Store(name)
	call("claim", "", 200)
	r = open()
	first := r.entries[name]
	if first.Days != 90 || first.Until-first.Issued != 90*86400 {
		t.Fatal("missing site lease term")
	}
	first.Until -= 8 * 3600
	r.entries[name] = first
	answer.Store("")
	call("claim", "", 200)
	call("renew", name, 200)
	if v := r.entries[name]; v.Days != 90 || v.Until <= first.Until {
		t.Fatal("wrong renewal period")
	}
	call("release", name, 200)
	call("claim", "", 403)
	answer.Store(name)
	call("claim", "", 409)
	ts.Close()
	call("claim", "", 503)
}
