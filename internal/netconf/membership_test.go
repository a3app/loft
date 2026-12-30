package netconf

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a3app/loft/internal/wire"
)

const vlanConfig = `network lab
enable
ipif overlay 10.8.0.0/24
  gateway 10.8.0.1
  peers vlan
create vlan 10 name home
config vlan 10 cidr 10.8.10.0/24
create vlan 20 name work
config vlan 20 cidr 10.8.20.0/24
create vlan 30 name devices
config vlan 30 cidr 10.8.30.0/24
create member pc
enable member pc
config member pc tags staff
`

func TestPortMembershipConfig(t *testing.T) {
	const prefix = "config member pc "
	for _, bad := range []string{"tagged", "tagged -1", "tagged 0", "tagged 30 30", "tagged 30 40", "tagged 20x", "tagged 4095", "native yes", "vlan 10\n" + prefix + "tagged 10", "vlan 10\n" + prefix + "native none"} {
		if _, err := ParseCommands(vlanConfig + prefix + bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	n, err := ParseCommands(vlanConfig + prefix + "native none\n" + prefix + "tagged 30 10 20")
	if err != nil {
		t.Fatal(err)
	}
	n, err = ParseCommands(RenderCommands(*n))
	if err != nil {
		t.Fatal(err)
	}
	m := n.MemberByID("pc")
	if !m.NoNative || m.PrimaryVLAN() != 10 || !slices.Equal(m.ExtraVLANs(), []int{20, 30}) || !slices.Equal(m.Tags, []string{"staff"}) {
		t.Fatalf("%+v", m)
	}
	r := NewRegistry(n)
	if _, c := r.AdmitPort("pc", "id", false); c != wire.VLANDenied {
		t.Fatal("legacy port connected without a native segment")
	}
	l, c := r.AdmitPort("pc", "id", true)
	if !c.OK() || !strings.HasPrefix(l.IP, "10.8.10.") || len(l.Extra) != 2 {
		t.Fatal(l, c)
	}
	m.Tagged = nil
	r.SetNetwork(n)
	if _, c := r.AdmitPort("pc", "id", true); c != wire.VLANDenied || len(r.byIP) != 0 {
		t.Fatal("disconnected port reached the default network")
	}
}

func TestPortLeaseAtomicity(t *testing.T) {
	n, err := ParseCommands(vlanConfig + "config member pc vlan 10\nconfig member pc tagged 20 30\nconfig vlan 30 pool 10.8.30.7 10.8.30.7\ncreate member other\nconfig member other vlan 30\nconfig member other ipaddress 10.8.30.7\nenable member other")
	if err != nil {
		t.Fatal(err)
	}
	r := NewRegistry(n)
	if _, c := r.AdmitPort("pc", "inst", true); c != wire.IPPool || len(r.byIP) != 0 || len(r.leases) != 0 {
		t.Fatalf("partial admission %v %v", c, r.byIP)
	}
	legacy, c := r.AdmitPort("pc", "inst", false)
	if !c.OK() || len(legacy.Extra) != 0 || len(r.byIP) != 1 {
		t.Fatal(legacy, c)
	}
	if _, c = r.AdmitPort("pc", "inst", true); c != wire.IPPool || len(r.byIP) != 1 {
		t.Fatal("previous lease lost on failed upgrade")
	}
	n.Members = n.Members[:1]
	r.SetNetwork(n)
	path := filepath.Join(t.TempDir(), "leases")
	r.Persist(path)
	l, c := r.AdmitPort("pc", "inst", true)
	if c != wire.OKResumed || len(l.Extra) != 2 || l.IP != legacy.IP || len(r.byIP) != 3 {
		t.Fatal(l, c)
	}
	if _, c = r.AdmitPort("pc", "other", true); c != wire.AuthAlreadyOnline {
		t.Fatal(c)
	}
	r = NewRegistry(n)
	r.Persist(path)
	again, c := r.AdmitPort("pc", "inst", true)
	if c != wire.OKResumed || !slices.Equal(again.Extra, l.Extra) || again.IP != l.IP {
		t.Fatal(again, c)
	}
	r.Release("pc", "inst")
	r.now = func() time.Time { return time.Now().Add(48 * time.Hour) }
	r.gc()
	if len(r.byIP) != 0 || len(r.leases) != 0 {
		t.Fatal("expired aliases still reserved")
	}
}
