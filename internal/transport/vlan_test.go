package transport

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"

	"github.com/a3app/loft/internal/config"
	"github.com/a3app/loft/internal/identity"
	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/internal/wire"
)

func switchVLANs(t *testing.T) *Overlay {
	t.Helper()
	n := reloadNet(t, `create vlan 10 name private
config vlan 10 cidr 10.77.10.0/24
create vlan 20 name office
config vlan 20 cidr 10.77.20.0/24
create vlan 30 name guest
config vlan 30 cidr 10.77.30.0/24
config member alice vlan 10
config member alice tagged 20 30
config member bob vlan 20
`)
	n.Peers = netconf.PeersVLAN
	no := false
	n.P2P = &no
	o := NewOverlay(n)
	old := NetSwitch()
	SetNetSwitch(o)
	t.Cleanup(func() { SetNetSwitch(old) })
	return o
}

// Real Hello, key lookup, status, encrypted IP pump and membership reload.
func TestVLANL3Session(t *testing.T) {
	o := switchVLANs(t)
	old := AuthKeys
	ring := identity.NewRing()
	const token = "lt_vlan_lab"
	ring.Put("alice", token)
	AuthKeys = ring
	t.Cleanup(func() { AuthKeys = old; RememberVis(wire.Status{}) })
	a, b := net.Pipe()
	done := make(chan struct{})
	go func() { defer close(done); serveRaw(b, NodeInfo{Caps: wire.NodeCaps}, nil) }()
	t.Cleanup(func() { a.Close(); b.Close(); <-done })
	_ = a.SetDeadline(time.Now().Add(5 * time.Second))
	inner, err := startL3(context.Background(), a, []byte(token), wire.MemberCaps, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer inner.die()
	port := OverlayPort()
	if len(port.Tagged()) != 2 || !port.SwitchUDP(net.ParseIP("10.77.20.9")) {
		t.Fatal(port.Tagged())
	}
	for _, addr := range port.Tagged() {
		req := makeEchoPkt(net.ParseIP(OverlayIP()), net.ParseIP(addr.Gateway), []byte("tagged"))
		if err := inner.WriteIP(req); err != nil {
			t.Fatal(err)
		}
		reply, err := inner.ReadIP()
		if err != nil || len(reply) < 28 || reply[20] != icmpReply || net.IP(reply[16:20]).String() != OverlayIP() || net.IP(reply[12:16]).String() != addr.Gateway || ipChecksum(reply[:20]) != 0 {
			t.Fatalf("VLAN %d invalid echo %v %v", addr.VLAN, reply, err)
		}
	}
	n, err := netconf.ParseCommands(netconf.RenderCommands(*o.N()))
	if err != nil {
		t.Fatal(err)
	}
	n.MemberByID("alice").Tagged = []int{20}
	if o.Reload(n) != 1 {
		t.Fatal("L3 connection survived membership change")
	}
	select {
	case <-inner.done:
	case <-time.After(2 * time.Second):
		t.Fatal("L3 pump did not close")
	}
}

// Transfer actual mux frames synchronously. A missing response fails after
// a bounded wait, without leaving a background pump behind.
func vlanFrames(t *testing.T, from, to *mux.Session) {
	t.Helper()
	fs := from.Pull(65536, 2*time.Second)
	if len(fs) == 0 {
		t.Fatal("missing frame")
	}
	to.Push(fs)
}

func TestVLANMux(t *testing.T) {
	o := switchVLANs(t)
	bind := func(id string) (*mux.Session, *mux.Session, wire.Status) {
		client, server := mux.NewClient(), mux.NewServer()
		t.Cleanup(func() { o.Detach(server); server.Close(); client.Close() })
		st := wire.Status{Caps: wire.NodeCaps}
		o.Bind(&st, wire.Hello{MemberID: id, InstanceID: "laptop", Caps: wire.MemberCaps}, server, nil)
		if !st.Code.OK() {
			t.Fatal(st.Code)
		}
		hookServerDgrams(server)
		return client, server, st
	}
	a, sa, alice := bind("alice")
	b, sb, bob := bind("bob")
	office := alice.ExtraVLANs[0].IP
	if alice.P2P != 0 || o.Who(sa).VLAN != 10 {
		t.Fatal("bad primary policy")
	}
	// Both directions require selecting the tagged address for the VLAN ACL.
	tcp := func(from, src, dst, to *mux.Session, ip string) {
		t.Helper()
		stream, err := from.Open(net.JoinHostPort(ip, "5432"))
		if err != nil {
			t.Fatal(err)
		}
		defer stream.Close()
		vlanFrames(t, from, src)
		st, err := src.Accept()
		if err != nil {
			t.Fatal(err)
		}
		go o.Forward(st, ip, "5432")
		vlanFrames(t, dst, to)
		peer, err := to.Accept()
		if err != nil {
			t.Fatal(err)
		}
		defer peer.Close()
		if peer.Target() != "127.0.0.1:5432" {
			t.Fatal(peer.Target())
		}
		if _, err = stream.Write([]byte("sql")); err != nil {
			t.Fatal(err)
		}
		vlanFrames(t, from, src)
		vlanFrames(t, dst, to)
		buf := make([]byte, 3)
		_ = peer.SetReadDeadline(time.Now().Add(time.Second))
		if _, err = io.ReadFull(peer, buf); err != nil || string(buf) != "sql" {
			t.Fatal(err, string(buf))
		}
	}
	tcp(a, sa, sb, b, bob.IP)
	tcp(b, sb, sa, a, office)
	// Only the authenticated address may appear as a UDP source.
	pkt := make([]byte, 32)
	pkt[0], pkt[3], pkt[8], pkt[9] = 0x45, 32, 64, 17
	copy(pkt[12:], net.ParseIP("10.77.30.5").To4())
	copy(pkt[16:], net.ParseIP(bob.IP).To4())
	binary.BigEndian.PutUint16(pkt[20:], 4321)
	binary.BigEndian.PutUint16(pkt[22:], 7777)
	binary.BigEndian.PutUint16(pkt[24:], 12)
	copy(pkt[28:], "data")
	if err := a.WriteDgram(OverlayUDP, pkt); err != nil {
		t.Fatal(err)
	}
	vlanFrames(t, a, sa)
	vlanFrames(t, sb, b)
	addr, data, err := b.ReadDgram()
	if err != nil || addr != OverlayUDP || !ValidOverlayUDP(data) || net.IP(data[12:16]).String() != office || string(data[28:]) != "data" {
		t.Fatal(addr, data, err)
	}
	// VLAN-local ACL can still deny a port.
	r, err := netconf.ParseACLLine([]string{"deny", "udp", "any", "any", "eq", "7777", "vlan", "20", "20"})
	if err != nil {
		t.Fatal(err)
	}
	n := *o.N()
	n.Rules = []netconf.Rule{r}
	if o.Reload(&n) != 0 {
		t.Fatal("ACL-only update disconnected clients")
	}
	o.deliverUDP(sa, pkt)
	for _, f := range sb.Pull(65536, 0) {
		if f.Cmd == wire.CmdDgram {
			t.Fatal("denied datagram forwarded")
		}
	}
	o.Detach(sa)
	if o.Len() != 1 {
		t.Fatal(o.Len())
	}
}

func TestVLANNegotiation(t *testing.T) {
	o := switchVLANs(t)
	for _, c := range []struct {
		node, client wire.Cap
		want         int
	}{
		{wire.NodeCaps, wire.MemberCaps &^ wire.CapMultiVLAN, 0},
		{wire.NodeCaps &^ wire.CapMultiVLAN, wire.MemberCaps, 0},
		{wire.NodeCaps, wire.MemberCaps, 2},
	} {
		st := wire.Status{Caps: c.node}
		s := mux.NewServer()
		o.Bind(&st, wire.Hello{MemberID: "alice", InstanceID: "phone", Caps: c.client}, s, nil)
		if !st.Code.OK() || st.VLAN != 10 || len(st.ExtraVLANs) != c.want {
			t.Fatalf("%v %+v", st.Code, st.ExtraVLANs)
		}
		o.Detach(s)
		s.Close()
	}
}

// Two independent authenticated clients on loopback. Opening Bob changes
// the process-wide UI snapshot: Alice must still use her own lease map.
func TestVLANLoopback(t *testing.T) {
	t.Run("default", func(t *testing.T) { loopbackVLAN(t, "") })
	t.Run("go", func(t *testing.T) { loopbackVLAN(t, "go") })
}

func loopbackVLAN(t *testing.T, profile string) {
	o := switchVLANs(t)
	old := AuthKeys
	ring := identity.NewRing()
	ring.Put("alice", "lt_lab_a")
	ring.Put("bob", "lt_lab_b")
	AuthKeys = ring
	t.Cleanup(func() { AuthKeys = old; RememberVis(wire.Status{}) })
	EnableHTTP2ExtendedConnect()
	url := startH2L3(t, &H2Server{Info: NodeInfo{Caps: wire.NodeCaps}, Path: "/api/v1/tunnel"})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dial := func(key string) *L3 {
		t.Helper()
		link := NewL3(key, config.Outbound{Type: "l3", URL: url, Path: "/api/v1/tunnel", Fingerprint: profile, Insecure: true}, wire.MemberCaps)
		if err := link.Start(ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { link.Close() })
		return link
	}
	read := func(link *L3) []byte {
		t.Helper()
		ch := make(chan []byte, 1)
		go func() { p, _ := link.ReadIP(); ch <- p }()
		select {
		case p := <-ch:
			if len(p) < 28 {
				t.Fatal("connection closed before reply")
			}
			return p
		case <-ctx.Done():
			t.Fatal("packet timeout")
		}
		return nil
	}
	alice := dial("lt_lab_a")
	home := OverlayIP()
	leases := OverlayPort().Tagged()
	if len(leases) != 2 {
		t.Fatal(leases)
	}
	bob := dial("lt_lab_b")
	office := OverlayIP()
	if len(OverlayPort().Tagged()) != 0 || o.Len() != 2 {
		t.Fatal("membership leaked between keys")
	}
	req := makeEchoPkt(net.ParseIP(home), net.ParseIP(office), []byte("ping"))
	if err := alice.WriteIP(req); err != nil {
		t.Fatal(err)
	}
	received := read(bob)
	if net.IP(received[12:16]).String() != leases[0].IP || net.IP(received[16:20]).String() != office {
		t.Fatal("wrong VLAN at destination")
	}
	reply, ok := icmpEchoSwap(received)
	if !ok {
		t.Fatal("invalid echo")
	}
	if err := bob.WriteIP(reply); err != nil {
		t.Fatal(err)
	}
	returned := read(alice)
	if net.IP(returned[12:16]).String() != office || net.IP(returned[16:20]).String() != home || returned[20] != icmpReply {
		t.Fatal("wrong echo reply delivered to client")
	}
}
