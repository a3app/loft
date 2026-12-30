package inbound

import (
	"encoding/binary"
	"net"
	"testing"
	"time"

	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/transport"
	"github.com/a3app/loft/internal/wire"
)

func TestVLANTUN(t *testing.T) {
	const home = "10.0.10.5"
	const office = "10.0.20.5"
	st := wire.Status{IP: home, OverlayPrefix: 23, Gateway: "10.0.10.1", Caps: wire.NodeCaps, ExtraVLANs: []wire.VLANAddress{{VLAN: 20, IP: office, Gateway: "10.0.20.1", Prefix: 24}}}
	transport.RememberVis(st)
	defer transport.RememberVis(wire.Status{})
	a, b := mux.NewClient(), mux.NewServer()
	defer a.Close()
	defer b.Close()
	mem := &memTun{}
	stack := &tunStack{ifc: mem}
	stack.Attach(sessDial{s: a})
	if OverlayCIDR(home, "") != "10.0.10.5/23" || !overlayDNS(net.ParseIP("10.0.20.1")) || !stack.inOverlay(net.ParseIP("10.0.20.222")) {
		t.Fatal("missing segment or mask")
	}
	remote := net.ParseIP("10.0.20.8")
	tag := net.ParseIP(office)
	send := func(addr string, pkt []byte) {
		t.Helper()
		if err := b.WriteDgram(addr, pkt); err != nil {
			t.Fatal(err)
		}
		a.Push(b.Pull(65536, time.Second))
	}
	// Unsolicited traffic to our alias must reach the single OS interface.
	req := encodeUDP(remote, 4000, tag, 4100, []byte("office"))
	send(transport.OverlayUDP, req)
	if len(mem.w) != 1 {
		t.Fatalf("missing UDP packet, got %d", len(mem.w))
	}
	got := mem.w[0]
	if net.IP(got[16:20]).String() != home || checksum(got[:20]) != 0 || udpChecksum(got[12:16], got[16:20], got[20:]) != 65535 {
		t.Fatal("wrong local IP or UDP checksum")
	}
	// Same remote socket, different local ports. Restore only the right source.
	for i, src := range []string{home, tunLocal} {
		if !stack.handleUDP(encodeUDP(net.ParseIP(src), uint16(5000+i), remote, 4000, []byte("q"))) {
			t.Fatal("UDP ignored")
		}
		fs := a.Pull(65536, time.Second)
		if len(fs) != 1 {
			t.Fatalf("outgoing frames %d", len(fs))
		}
		b.Push(fs)
		addr, packet, err := b.ReadDgram()
		if err != nil || addr != transport.OverlayUDP || !transport.ValidOverlayUDP(packet) {
			t.Fatal(addr, err)
		}
	}
	send(transport.OverlayUDP, encodeUDP(remote, 4000, tag, 5001, []byte("answer")))
	if len(mem.w) != 2 || net.IP(mem.w[1][16:20]).String() != tunLocal || binary.BigEndian.Uint16(mem.w[1][22:]) != 5001 {
		t.Fatal("incorrect reverse UDP mapping")
	}
	send(net.JoinHostPort(office, "1"), makeEcho(remote, tag, 1, 2, []byte("echo")))
	fs := a.Pull(65536, time.Second)
	if len(fs) != 1 {
		t.Fatal("missing ICMP reply")
	}
	b.Push(fs)
	_, reply, err := b.ReadDgram()
	if err != nil || len(reply) < 28 || reply[20] != icmpReply || net.IP(reply[12:16]).String() != office || checksum(reply[:20]) != 0 {
		t.Fatal("wrong source on tagged ICMP")
	}
	transport.RememberVis(wire.Status{IP: home, OverlayPrefix: 23, Caps: wire.NodeCaps})
	send(transport.OverlayUDP, req)
	if len(mem.w) != 2 || stack.inOverlay(remote) || overlayDNS(net.ParseIP("10.0.20.1")) {
		t.Fatal("alias remained after reconnect")
	}
}
