package main

import (
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/internal/transport"
	"github.com/a3app/loft/internal/wire"
)

// Keep the switch and client protocol real, terminating packets in memory.
// No host route, TUN interface or external listener is needed.
type standEndpoint struct{ packets [][]byte }

func (e *standEndpoint) WriteIP(b []byte) error {
	e.packets = append(e.packets, slices.Clone(b))
	return nil
}

func TestSwitchVLANs(t *testing.T) {
	path := os.Getenv("LOFT_DEVSTAND_VLAN_CONFIG")
	if path == "" {
		dir := t.TempDir()
		seed(dir)
		path = filepath.Join(dir, "network.conf")
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.WriteString("config member alice-phone tagged 20 30\n")
		if err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	n, err := netconf.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	sw := transport.NewOverlay(n)
	connect := func(id string) (*standEndpoint, wire.Status) {
		t.Helper()
		end := &standEndpoint{}
		st := wire.Status{Caps: wire.NodeCaps}
		sw.BindL3(&st, wire.Hello{MemberID: id, InstanceID: "device", Caps: wire.MemberCaps}, end, nil)
		s, err := wire.DecodeStatus(st.Encode())
		if err != nil || !s.Code.OK() {
			t.Fatalf("connect %s: code %v, %v", id, s.Code, err)
		}
		t.Cleanup(func() { sw.DetachL3(end) })
		return end, s
	}
	a, st := connect("alice-phone")
	b, bs := connect("bob")
	guest, gs := connect("guest-01")
	if st.IP != "10.77.10.14" || st.VLAN != 10 || len(st.ExtraVLANs) != 2 || st.ExtraVLANs[0].VLAN != 20 || st.ExtraVLANs[1].VLAN != 30 || st.P2P != 0 {
		t.Fatalf("wrong assignments: %v %v", st.IP, st.ExtraVLANs)
	}
	if len(sw.Peers()) != 3 || sw.Len() != 3 {
		t.Fatal("extra addresses counted as devices")
	}
	transport.RememberVis(st)
	t.Cleanup(func() { transport.RememberVis(wire.Status{}) })
	if routes := transport.OverlayRoutes(); !slices.Equal(routes, []string{"10.77.20.0/24", "10.77.30.0/24"}) {
		t.Fatal(routes)
	}
	port := transport.OverlayPort()
	office := st.ExtraVLANs[0].IP
	send := func(end *standEndpoint, src, dst string) {
		packet := make([]byte, 32)
		packet[0], packet[8], packet[9] = 0x45, 64, 17
		binary.BigEndian.PutUint16(packet[2:], 32)
		copy(packet[12:], net.ParseIP(src).To4())
		copy(packet[16:], net.ParseIP(dst).To4())
		binary.BigEndian.PutUint16(packet[20:], 7001)
		binary.BigEndian.PutUint16(packet[22:], 7002)
		binary.BigEndian.PutUint16(packet[24:], 12)
		copy(packet[28:], "test")
		sw.DeliverL3(end, packet)
	}
	send(a, gs.IP, bs.IP)
	if len(b.packets) != 1 || net.IP(b.packets[0][12:16]).String() != office {
		t.Fatal("VLAN 20 packet not sourced from the assigned address")
	}
	send(b, bs.IP, office)
	if len(a.packets) != 1 || net.IP(a.packets[0][16:20]).String() != office {
		t.Fatal("return path")
	}
	mapped := port.LocalPacket(a.packets[0])
	if net.IP(mapped[16:20]).String() != st.IP || net.IP(mapped[12:16]).String() != bs.IP || string(mapped[28:]) != "test" {
		t.Fatal("client TUN mapping")
	}
	send(a, st.IP, gs.IP)
	send(guest, gs.IP, st.ExtraVLANs[1].IP)
	send(b, bs.IP, st.IP)
	if len(guest.packets) != 0 || len(a.packets) != 1 {
		t.Fatal("VLAN isolation or guest ACL bypassed")
	}
	// A live edit revokes just one tag. Only this port should reconnect.
	changed, err := netconf.ParseCommands(strings.Replace(netconf.RenderCommands(*n), "tagged 20 30", "tagged 30", 1))
	if err != nil {
		t.Fatal(err)
	}
	if dropped := sw.Reload(changed); dropped != 1 {
		t.Fatalf("dropped %d sessions", dropped)
	}
	next, ns := connect("alice-phone")
	sw.DetachL3(a)
	transport.RememberVis(ns)
	if len(ns.ExtraVLANs) != 1 || ns.ExtraVLANs[0] != st.ExtraVLANs[1] || ns.IP != st.IP || transport.OverlayPort().Alias(net.ParseIP(office)) || slices.Contains(transport.OverlayRoutes(), "10.77.20.0/24") {
		t.Fatal("stale or lost bindings after reconnect")
	}
	send(b, bs.IP, office)
	send(a, office, bs.IP)
	send(next, office, bs.IP)
	if len(next.packets) != 0 || len(a.packets) != 1 || len(b.packets) != 1 || sw.Len() != 3 {
		t.Fatal("revoked address still active or new session lost")
	}
}
