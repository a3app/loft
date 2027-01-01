package adm

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/a3app/loft/internal/forward"
	"github.com/a3app/loft/server/panel/admproto"
)

func TestForwardHostAddresses(t *testing.T) {
	o, _ := nodeSetup(t)
	network := &fakeNet{addrs: []string{"192.168.10.2/24"}}
	o.Exec = network.exec
	o.PanelEtc = t.TempDir()
	v, err := o.Forwards(t.Context())
	if err != nil || len(v.Binds) != 2 || v.Binds[0].IP != "203.0.113.10" || v.Binds[1].Name != "eth0" {
		t.Fatalf("host addresses: %+v, %v", v.Binds, err)
	}
}

func TestForwardPanelPort(t *testing.T) {
	o, _ := nodeSetup(t)
	o.ForwardBinds = []forward.Bind{{IP: "192.0.2.10", Name: "WAN"}}
	for _, tc := range []struct {
		set  string
		want int
	}{{"24443", 24443}, {"", 0}, {"443", 443}, {"0", -1}, {"65536", -1}, {"443/path", -1}} {
		if err := os.WriteFile(o.PanelEnv, []byte("PANEL_HOSTS=panel.example.net\nPANEL_HTTPS_PORT="+tc.set+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		before, err := o.Forwards(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		// A caller cannot supply a different portal or port in the rules.
		err = o.ApplyForwards(t.Context(), forward.Apply{Base: before.Base, Config: forward.Config{Panel: "elsewhere.example.org", PanelPort: 1234}})
		if tc.want < 0 {
			if err == nil {
				t.Fatalf("accepted invalid port %q", tc.set)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		saved, _, err := o.readForwards()
		if err != nil || saved.Panel != "panel.example.net" || saved.PanelPort != tc.want {
			t.Fatalf("port %q: panel %q, port %d, err %v", tc.set, saved.Panel, saved.PanelPort, err)
		}
	}
}

func TestForwardApply(t *testing.T) {
	o, node := nodeSetup(t)
	o.ForwardBinds = []forward.Bind{{IP: "192.0.2.10", Name: "WAN"}}
	view, err := o.Forwards(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rule := forward.Rule{ID: "first", On: true, Kind: "tcp", Bind: view.Binds[0].IP, Member: "alice-phone", From: 2222, To: 22, Access: "ip", Sources: []string{"198.51.100.8"}}
	apply := forward.Apply{Base: view.Base, Check: true, Config: forward.Config{Rules: []forward.Rule{rule}}}
	if err = o.ApplyForwards(t.Context(), apply); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(o.forwardFile()); !os.IsNotExist(err) {
		t.Fatal("preflight wrote config")
	}
	apply.Check = false
	if err = o.ApplyForwards(t.Context(), apply); err != nil {
		t.Fatal(err)
	}
	if len(node.calls) != 0 {
		t.Fatal("reloaded for a port change", node.calls)
	}
	if err = o.ApplyForwards(t.Context(), apply); err == nil {
		t.Fatal("accepted stale revision")
	}
	if fi, err := os.Stat(o.forwardFile()); err != nil || fi.Mode().Perm() != 0640 {
		t.Fatal("unsafe config permissions")
	}
	view, err = o.Forwards(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	apply.Base = view.Base
	web := forward.Rule{ID: "site", On: true, Kind: "http", Domain: "old.example.net", Bind: rule.Bind, Member: "bob", From: 80, To: 8123, Access: "public"}
	apply.Rules = append(apply.Rules, web)
	if o.ApplyForwards(t.Context(), apply) == nil {
		t.Fatal("accepted the panel hostname")
	}
	apply.Rules[1].Domain = "nas.example.org"
	o.NginxTest = func() error { return errors.New("invalid site") }
	if o.ApplyForwards(t.Context(), apply) == nil {
		t.Fatal("nginx failure ignored")
	}
	if v, err := o.Forwards(t.Context()); err != nil || v.Base != view.Base {
		t.Fatal("failed nginx test committed table")
	}
	if b, _ := os.ReadFile(o.nginxSite()); string(b) != testSite {
		t.Fatal("nginx site was not restored")
	}
	o.NginxTest = func() error { return nil }
	if err = o.ApplyForwards(t.Context(), apply); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(o.nginxSite()); !strings.Contains(string(b), "server_name nas.example.org;") || !strings.Contains(string(b), "X-Loft-Source $remote_addr;") {
		t.Fatal("missing HTTP bridge")
	}
	if _, err = o.DomainSet(t.Context(), admproto.DomainSet{Name: "nas.example.org"}); err == nil {
		t.Fatal("node took a published name")
	}
	o.ForwardBinds = []forward.Bind{}
	view, err = o.Forwards(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	apply.Base = view.Base
	apply.Rules = apply.Rules[:1]
	if err = o.ApplyForwards(t.Context(), apply); err != nil {
		t.Fatal("could not delete a rule with missing interface", err)
	}
	if b, _ := os.ReadFile(o.nginxSite()); strings.Contains(string(b), "nas.example.org") {
		t.Fatal("stale nginx site")
	}
}
