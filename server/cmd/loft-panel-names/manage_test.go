package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestManageRegistry(t *testing.T) {
	const ip = "1.2.3.4"
	const name = "example.lft.cx"
	path := filepath.Join(t.TempDir(), "hosts")
	open := func() *registry {
		r, err := openRegistry(path, "lft.cx")
		if err != nil {
			t.Fatal(err)
		}
		r.slimPort = 8080
		return r
	}
	r := open()
	now := time.Now().Unix()
	key := strings.Repeat("aa", 32)
	digest := strings.Repeat("ab", 32)
	// Use a real claim to obtain a matching digest, then move it to a custom label.
	call := func(verb, label string, want int) string {
		data, _ := json.Marshal(map[string]string{"action": verb, "ip": ip, "name": label})
		q := httptest.NewRequest("POST", "/v1/lease", bytes.NewReader(data))
		q.RemoteAddr = "127.0.0.1:4900"
		q.Header.Set("X-Real-IP", ip)
		q.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, q)
		if w.Code != want {
			t.Fatalf("%s: %d %s", verb, w.Code, w.Body.String())
		}
		var out struct{ Name string }
		json.Unmarshal(w.Body.Bytes(), &out)
		return out.Name
	}
	r.slimPort = 0
	id := call("claim", "", 200)
	l := r.entries[id]
	if l.Issued < now || l.Until-l.Issued != 30*86400 || l.dnsUntil()-l.Issued != 48*3600 {
		t.Fatal("incorrect initial deadline")
	}
	digest = l.Digest
	delete(r.entries, id)
	l.Until -= 2 * 3600
	r.entries[name] = l
	r.slimPort = 8080
	serve := func() *httptest.Server {
		ts := httptest.NewServer(r)
		t.Cleanup(ts.Close)
		return ts
	}
	ts := serve()
	ref := managedRef{Name: name, IP: ip, Digest: digest, Status: "active", Until: l.Until}
	control := func(verb string, want int, extra ...string) leaseInfo {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"action": verb, "zone": r.zone, "leases": []managedRef{ref}})
		q, _ := http.NewRequest("POST", ts.URL+"/internal/names/leases", bytes.NewReader(b))
		q.Header.Set("X-Loft-Slim", "8080")
		q.Header.Set("Content-Type", "application/json")
		for _, h := range extra {
			q.Header.Set(h, ip)
		}
		resp, err := http.DefaultClient.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s: %d instead of %d", verb, resp.StatusCode, want)
		}
		var out map[string]leaseInfo
		if want == 200 {
			if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
				t.Fatal(err)
			}
		}
		return out[name]
	}
	control("block", 403, "Origin")
	control("block", 403, "X-Real-IP")
	ref.Digest = strings.Repeat("ba", 32)
	control("block", 409)
	ref.Digest = digest
	if control("block", 200).Status != "blocked" {
		t.Fatal("block")
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "\n"+ip+" ") {
		t.Fatal("blocked name published")
	}
	ts.Close()
	r = open()
	ts = serve()
	call("renew", name, 403)
	call("claim", "", 403)
	ref.Status = "blocked"
	if x := control("unblock", 200); x.Status != "active" || x.Until != l.Until {
		t.Fatal(x)
	}
	call("renew", name, 200)
	current := control("status", 200)
	if current.Issued != l.Issued || current.Until <= l.Until {
		t.Fatal("renewal changed issue date or not reflected")
	}
	ref.Status = "active"
	control("release", 409)
	ref.Until = current.Until
	oldPath := r.path
	r.path = filepath.Join(t.TempDir(), "missing", "hosts")
	control("block", 503)
	if control("status", 200).Status != "active" {
		t.Fatal("failed write changed state")
	}
	r.path = oldPath
	if control("release", 200).Status != "released" {
		t.Fatal("release")
	}
	ts.Close()
	r = open()
	ts = serve()
	call("renew", name, 410)
	if x := control("status", 200); x.Status != "released" || x.Issued != l.Issued {
		t.Fatal(x)
	}
	control("unblock", 409)
}

func TestManageLegacy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosts")
	data := "# loft-names lft.cx\n# old.lft.cx\n1.2.3.4 new.lft.cx # " + strings.Repeat("aa", 32) + " 1790000000\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := openRegistry(path, "lft.cx")
	if err != nil {
		t.Fatal(err)
	}
	if r.entries["old.lft.cx"].End != "retired" || r.entries["new.lft.cx"].Issued != 0 {
		t.Fatal("incorrect migration")
	}
	if err = r.expire(time.Unix(1800000000, 0)); err != nil {
		t.Fatal(err)
	}
	r, err = openRegistry(path, "lft.cx")
	if err != nil || r.entries["new.lft.cx"].End != "expired" {
		t.Fatal("expiry")
	}
}

func TestManageMemberRestrictions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosts")
	open := func() *registry {
		r, err := openRegistry(path, "lft.cx")
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := open()
	now := time.Now().Unix()
	const a = "first.lft.cx"
	const b = "other.lft.cx"
	const c = "third.lft.cx"
	first := lease{IP: "1.2.3.4", Digest: strings.Repeat("ab", 32), Issued: now, Until: now + 120}
	other := lease{IP: "1.2.3.5", Digest: strings.Repeat("ac", 32), Issued: now, Until: now + 120, Blocked: true}
	r.entries[a] = first
	r.entries[b] = other
	r.entries[c] = first.retire("released", now)
	apply := func(block bool, rev int64) {
		refs := []managedRef{
			{Name: a, IP: first.IP, Digest: first.Digest, MemberBlocked: block, MemberRevision: rev},
			{Name: b, IP: other.IP, Digest: other.Digest, MemberBlocked: block, MemberRevision: rev},
			{Name: c, IP: first.IP, Digest: first.Digest, MemberBlocked: block, MemberRevision: rev},
		}
		info := map[string]leaseInfo{}
		if err := r.applyMembers(refs, now, info); err != nil {
			t.Fatal(err)
		}
		if len(info) != 3 || info[c].Status != "released" {
			t.Fatal(info)
		}
	}
	apply(true, 1)
	r = open()
	for _, name := range []string{a, b} {
		if !r.entries[name].MemberBlocked || r.entries[name].info(now).Status != "blocked" {
			t.Fatal("missing account block")
		}
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "\n1.2.") {
		t.Fatal("published blocked address")
	}
	apply(false, 2)
	r = open()
	if r.entries[a].info(now).Status != "active" || r.entries[b].info(now).Status != "blocked" || r.entries[b].MemberBlocked {
		t.Fatal("manual restriction was lost")
	}
	apply(true, 1)
	if r.entries[a].info(now).Status != "active" {
		t.Fatal("stale block")
	}
	apply(true, 3)
	apply(false, 2)
	if !r.entries[a].MemberBlocked {
		t.Fatal("stale unblock")
	}
	if err := r.expire(time.Unix(now+121, 0)); err != nil {
		t.Fatal(err)
	}
	apply(false, 4)
	if r.entries[a].End != "expired" || r.entries[b].End != "expired" {
		t.Fatal("expired binding restored")
	}
}
