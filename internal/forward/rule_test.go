package forward

import (
	"net/netip"
	"testing"
	"time"

	"github.com/a3app/loft/internal/netconf"
)

func TestValidate(t *testing.T) {
	site := Rule{ID: "a", On: true, Bind: "192.0.2.1", Kind: "https", From: 443, To: 8123, Member: "alice", Domain: "home.example.org", Access: "login", Redirect: true}
	b := site
	b.ID = "b"
	b.Domain = "second.example.org"
	if err := Validate([]Rule{site, b}); err != nil {
		t.Fatal(err)
	}
	if err := Validate([]Rule{site}, site.Domain); err == nil {
		t.Fatal("panel collision")
	}
	for _, edit := range []func(*Rule){
		func(v *Rule) { v.Domain = site.Domain },
		func(v *Rule) { v.Kind = "tls"; v.Redirect = false },
		func(v *Rule) { v.Kind = "http"; v.Redirect = false; v.From = 80 },
		func(v *Rule) { v.Domain = "a.test; include /tmp/x" },
		func(v *Rule) { v.Access = "selected" },
		func(v *Rule) { v.Bind = "0.0.0.0" },
		func(v *Rule) { v.Access = "ip" },
	} {
		c := b
		edit(&c)
		if err := Validate([]Rule{site, c}); err == nil {
			t.Fatalf("invalid %+v", c)
		}
	}
	r := Rule{ID: "c", On: true, Bind: "192.0.2.1", Kind: "both", From: 10000, Last: 10012, To: 100, Member: "bob", Access: "public"}
	u := r
	u.ID = "d"
	u.Kind = "udp"
	u.From = 10012
	if err := Validate([]Rule{r, u}); err == nil {
		t.Fatal("overlap")
	}
	u.On = false
	if err := Validate([]Rule{r, u}); err != nil {
		t.Fatal(err)
	}
}
func TestSourceScheduleAndTarget(t *testing.T) {
	r := Rule{On: true, Access: "ip", Sources: []string{"192.0.2.0/24"}, Hours: "22:00-03:00"}
	now := time.Date(2026, 1, 1, 22, 0, 0, 0, time.UTC)
	if !r.Active(now) || r.Active(now.Add(5*time.Hour)) || !r.Allows(netip.MustParseAddr("192.0.2.25")) || r.Allows(netip.MustParseAddr("192.0.3.2")) {
		t.Fatal("window or source")
	}
	n := &netconf.Network{Enabled: true, CIDR: "10.1.0.0/24", Members: []netconf.Member{{Authorized: true, ID: "bob", IP: "10.1.0.99"}}, Routes: []netconf.Route{{Dst: "192.168.10.0/24", Member: "bob"}, {Dst: "0.0.0.0/0", Member: "bob"}}}
	r.IP = "10.1.0.99"
	if id, lan, err := Target(n, r); err != nil || id != "bob" || lan != "" {
		t.Fatal(id, lan, err)
	}
	r.IP = "192.168.10.20"
	if id, lan, err := Target(n, r); err != nil || id != "bob" || lan != r.IP {
		t.Fatal(id, lan, err)
	}
	for _, ip := range []string{"127.0.0.1", "10.1.0.76", "8.8.8.8"} {
		r.IP = ip
		if _, _, err := Target(n, r); err == nil {
			t.Fatal(ip)
		}
	}
}

// A manual entry must not bypass selection on a shared member.
func TestMultiTarget(t *testing.T) {
	n := &netconf.Network{Enabled: true, CIDR: "10.10.0.0/24", Members: []netconf.Member{{Authorized: true, Multi: true, ID: "home", IP: "10.10.0.16"}}, Routes: []netconf.Route{{Dst: "192.168.10.0/24", Member: "home"}}}
	device := "dv1-0123456789abcdef0123456789abcdef01234567"
	for _, r := range []Rule{{Member: "home"}, {IP: "10.10.0.16"}, {IP: "192.168.10.5"}, {IP: "10.10.0.16", Device: device}, {Member: "home", Device: "no"}} {
		if _, _, err := Target(n, r); err == nil {
			t.Fatalf("ambiguous destination %+v", r)
		}
	}
	if m, ip, err := Target(n, Rule{Member: "home", Device: device}); err != nil || m != "home" || ip != "" {
		t.Fatal(m, ip, err)
	}
}
