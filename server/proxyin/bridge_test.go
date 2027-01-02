package proxyin

import (
	"encoding/json"
	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/internal/transport"
	"github.com/a3app/loft/internal/trojan"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBridgeLifetime(t *testing.T) {
	dir := t.TempDir()
	key := trojan.LocalAuth("local-test-relay")
	table := Accounts{key: {Member: "alice", Protocol: "ss", KeyHash: "aa"}}
	data, _ := json.Marshal(table)
	if e := os.WriteFile(filepath.Join(dir, File("ss")), data, 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(dir, File("vless")), []byte("{"), 0600); e != nil {
		t.Fatal(e)
	}
	accounts, e := read(dir)
	if e == nil || len(accounts) != 1 || accounts[key] != table[key] {
		t.Fatal("corrupt protocol affected healthy table")
	}
	n := &netconf.Network{ID: "local", Enabled: true, CIDR: "10.10.0.0/24", Gateway: "10.10.0.1", Members: []netconf.Member{{ID: "alice", Authorized: true, KeySHA256: "aa"}}}
	o := transport.NewOverlay(n)
	b := New(o, nil)
	b.refresh(accounts, time.Now())
	if l := b.acquire(trojan.LocalAuth("subscriber")); l != nil {
		t.Fatal("accepted subscriber credential on local transport")
	}
	a, c := b.acquire(key), b.acquire(key)
	if a == nil || a != c || o.Len() != 1 {
		t.Fatal("multiple streams consumed more than one session")
	}
	b.release(a)
	b.refresh(table, time.Now().Add(time.Hour))
	if o.Len() != 1 {
		t.Fatal("evicted live session")
	}
	b.release(c)
	b.refresh(table, time.Now().Add(time.Minute))
	if o.Len() != 0 {
		t.Fatal("idle session kept link")
	}
	if b.acquire(key) == nil {
		t.Fatal("could not reconnect")
	}
	b.refresh(nil, time.Now())
	if o.Len() != 0 {
		t.Fatal("credential revoke kept link")
	}
}

func TestBridgeRejectsUnauthenticatedRequest(t *testing.T) {
	b := New(nil, nil)
	a, c := net.Pipe()
	defer a.Close()
	a.SetDeadline(time.Now().Add(time.Second))
	go b.handle(c)
	if _, e := a.Write(make([]byte, 59)); e != nil {
		t.Fatal(e)
	}
	if _, e := a.Read(make([]byte, 1)); e == nil {
		t.Fatal("invalid request accepted")
	} else if err, ok := e.(net.Error); ok && err.Timeout() {
		t.Fatal("invalid request not closed")
	}
}
