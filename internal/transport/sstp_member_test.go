package transport

import (
	"net"
	"strings"
	"testing"

	"github.com/a3app/loft/internal/netconf"
)

func TestSSTPAdmissionAndLease(t *testing.T) {
	hash := strings.Repeat("ab", 32)
	n := &netconf.Network{ID: "lab", CIDR: "10.8.0.0/24", Gateway: "10.8.0.1", Peers: netconf.PeersVLAN, Enabled: true,
		Members: []netconf.Member{{ID: "a", IP: "10.8.0.16", Authorized: true, KeySHA256: hash}, {ID: "disabled", KeySHA256: hash}, {ID: "trunk", Authorized: true, KeySHA256: hash, NoNative: true, Tagged: []int{20}}}}
	o := NewOverlay(n)
	join := func(member, login, key string) *SSTPPort {
		c, d := net.Pipe()
		t.Cleanup(func() { c.Close(); d.Close() })
		link, err := o.AdmitSSTP(t.Context(), c, member, login, key)
		if err != nil {
			return nil
		}
		t.Cleanup(link.Close)
		return link
	}
	if join("a", "u", "") != nil || join("unknown", "u", hash) != nil || join("disabled", "u", hash) != nil || join("trunk", "u", hash) != nil || join("a", "u", "old") != nil {
		t.Fatal("accepted invalid account")
	}
	first := join("a", "u", hash)
	if first == nil || join("a", "another", hash) != nil {
		t.Fatal("session limit")
	}
	peers := o.Peers()
	if len(peers) != 1 || peers[0].Device == "" || peers[0].IP != "10.8.0.16" || peers[0].Front != "sstp" {
		t.Fatal("incorrect switch binding")
	}
	id := peers[0].Device
	frame := make([]byte, 40)
	frame[0], frame[3], frame[8], frame[9] = 0x45, 40, 64, 6
	copy(frame[12:], net.ParseIP("10.8.0.17").To4())
	copy(frame[16:], net.ParseIP("10.8.0.15").To4())
	if first.ToStack(frame) {
		t.Fatal("spoof accepted")
	}
	frame[15] = 16
	frame[6] = 0x20
	if first.ToStack(frame) {
		t.Fatal("fragment accepted")
	}
	frame[6] = 0
	if !first.ToStack(frame) {
		t.Fatal("valid source dropped")
	}
	first.Close()
	second := join("a", "u", hash)
	if second == nil || o.Peers()[0].Device != id {
		t.Fatal("device changed on reconnect")
	}
	dst, err := o.ForwardDevice("a", id)
	if err != nil {
		t.Fatal(err)
	}
	changed := *n
	changed.Members = append([]netconf.Member(nil), n.Members...)
	changed.Members[0].KeySHA256 = strings.Repeat("cd", 32)
	o.Reload(&changed)
	if dst.Live() || join("a", "u", hash) != nil || second.Context().Err() == nil {
		t.Fatal("stale member key survived reload")
	}
}
