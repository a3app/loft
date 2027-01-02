package adm

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/a3app/loft/clients/go/inbound"
	"github.com/a3app/loft/internal/config"
	"github.com/a3app/loft/internal/identity"
	"github.com/a3app/loft/internal/memberlink"
	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/internal/transport"
	"github.com/a3app/loft/server/ingress"
	"github.com/a3app/loft/server/panel/admproto"
	"github.com/a3app/loft/server/proxyin"
)

type labPeer struct {
	name, ip string
	d        transport.Dialer
	packets  chan []byte
	cfg      *config.ClientConfig
}

func (p *labPeer) listen() {
	p.packets = make(chan []byte, 16)
	go func() {
		for {
			_, data, e := p.d.Session().ReadDgram()
			if e != nil {
				return
			}
			if len(data) >= 28 {
				p.packets <- data
			}
		}
	}()
}
func (p *labPeer) echo() {
	go func() {
		for {
			s, e := p.d.Session().Accept()
			if e != nil {
				return
			}
			go func(s *mux.Stream) { defer s.Close(); io.Copy(s, s) }(s)
		}
	}()
}
func labCheck(t *testing.T, c net.Conn, allowed bool) {
	t.Helper()
	defer c.Close()
	c.SetDeadline(time.Now().Add(4 * time.Second))
	const msg = "peer service"
	_, e := io.WriteString(c, msg)
	b := make([]byte, len(msg))
	if e == nil {
		_, e = io.ReadFull(c, b)
	}
	if allowed && (e != nil || string(b) != msg) {
		t.Fatalf("missing echo: %v", e)
	}
	if !allowed && e == nil {
		t.Fatal("forbidden stream delivered")
	}
}
func (p *labPeer) tcp(t *testing.T, dst string, port int, allowed bool) {
	t.Helper()
	c, e := p.d.Session().Open(net.JoinHostPort(dst, strconv.Itoa(port)))
	if e != nil {
		t.Fatal(e)
	}
	labCheck(t, c, allowed)
}
func (p *labPeer) packet(t *testing.T, dst *labPeer, proto byte, port int, allowed bool) {
	t.Helper()
	b := make([]byte, 32)
	b[0] = 0x45
	b[3] = 32
	b[8] = 64
	b[9] = proto
	copy(b[12:], net.ParseIP(p.ip).To4())
	copy(b[16:], net.ParseIP(dst.ip).To4())
	target := transport.OverlayUDP
	if proto == 17 {
		binary.BigEndian.PutUint16(b[20:], 13211)
		binary.BigEndian.PutUint16(b[22:], uint16(port))
		b[25] = 12
	} else {
		b[20] = 8
		target = dst.ip + ":1"
	}
	copy(b[28:], "ping")
	if e := p.d.Session().WriteDgram(target, b); e != nil {
		t.Fatal(e)
	}
	wait := 4 * time.Second
	if !allowed {
		wait = 350 * time.Millisecond
	}
	select {
	case got := <-dst.packets:
		if !allowed || got[9] != proto || net.IP(got[12:16]).String() != p.ip || net.IP(got[16:20]).String() != dst.ip || string(got[28:]) != "ping" {
			t.Fatal("unexpected datagram", p.name, dst.name, proto)
		}
	case <-time.After(wait):
		if allowed {
			t.Fatalf("missing protocol %d from %s to %s", proto, p.name, dst.name)
		}
	}
}

func TestRealMemberStreams(t *testing.T) {
	if os.Getenv("LOFT_TEST_XRAY") == "" {
		t.Skip("set LOFT_TEST_XRAY to a local Xray executable")
	}
	o, n, localReality := protocolLab(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	n.Members = n.Members[:1]
	protocols := map[string][]string{}
	keys := map[string]string{}
	for i, name := range []string{"vless", "trojan", "ss", "guest"} {
		proto := name
		vlan := 10
		if name == "guest" {
			proto = "ss"
			vlan = 20
		}
		key, sha, e := identity.NewKey()
		if e != nil {
			t.Fatal(e)
		}
		m := netconf.Member{ID: name, Authorized: true, VLAN: vlan, IP: fmt.Sprintf("10.%d.0.%d", vlan, 16+i), KeySHA256: sha}
		if name == "vless" {
			m.Tagged = []int{20}
		}
		if name == "trojan" {
			m.Multi = true
			m.MultiLimit = 2
		}
		n.Members = append(n.Members, m)
		keys[name] = key
		protocols[name] = []string{proto}
	}
	for _, line := range []string{"permit tcp host 10.20.0.19 host 10.10.0.18 eq 8081 vlan 20 10", "permit udp host 10.20.0.19 host 10.10.0.18 eq 8081 vlan 20 10", "deny ip any any vlan 20 10"} {
		rule, e := netconf.ParseACLLine(strings.Fields(line))
		if e != nil {
			t.Fatal(e)
		}
		n.Rules = append(n.Rules, rule)
	}
	if e := os.WriteFile(o.conf(), []byte(netconf.RenderCommands(*n)), 0600); e != nil {
		t.Fatal(e)
	}
	overlay := transport.NewOverlay(n)
	old, oldKeys := transport.NetSwitch(), transport.AuthKeys
	transport.SetNetSwitch(overlay)
	transport.AuthKeys = identity.NewRing()
	t.Cleanup(func() { transport.SetInstanceFile(""); transport.AuthKeys = oldKeys; transport.SetNetSwitch(old) })
	transport.AuthKeys.Put("native", "lt_lab_native")
	for id, k := range keys {
		transport.AuthKeys.Put(id, k)
	}
	eng := ingress.New(overlay, 443)
	t.Cleanup(eng.Close)
	v, e := newVLESS(4433, "example.com:443")
	if e != nil {
		t.Fatal(e)
	}
	if e = o.writeVLESSLocked(v, map[string]string{}); e != nil {
		t.Fatal(e)
	}
	if _, e = o.InboundSync(ctx, admproto.InboundSync{Members: protocols}); e != nil {
		t.Fatal(e)
	}
	bridge := proxyin.New(overlay, eng.DialPeer)
	stopped := make(chan struct{})
	go func() { bridge.Watch(ctx, o.Etc); close(stopped) }()
	defer func() { cancel(); <-stopped }()
	ports := map[string]int{}
	for _, proto := range inboundProtocols {
		var conf map[string]any
		b, e := os.ReadFile(o.inboundFile(proto, ".json"))
		if e != nil {
			t.Fatal(e)
		}
		if e = json.Unmarshal(b, &conf); e != nil {
			t.Fatal(e)
		}
		in := conf["inbounds"].([]any)[0].(map[string]any)
		port := localPort(t)
		ports[proto] = port
		in["port"] = port
		in["listen"] = "127.0.0.1"
		if proto == "vless" {
			in["streamSettings"].(map[string]any)["realitySettings"].(map[string]any)["dest"] = localReality
		}
		labXray(t, o, conf, port)
	}
	devDir := t.TempDir()
	connect := func(name, device, key string, valid bool) *labPeer {
		t.Helper()
		proto := protocols[name][0]
		links, e := o.InboundSync(ctx, admproto.InboundSync{Select: name})
		if e != nil {
			t.Fatal(e)
		}
		u, e := url.Parse(links[proto])
		if e != nil || u.Hostname() != "127.0.0.1" {
			t.Fatal("test endpoint")
		}
		u.Host = fmt.Sprintf("127.0.0.1:%d", ports[proto])
		tok, host, kind, e := memberlink.Pack(key, u.String())
		if e != nil {
			t.Fatal(proto, e)
		}
		transport.SetInstanceFile(filepath.Join(devDir, device))
		cfg := &config.ClientConfig{Token: tok, Outbounds: []config.Outbound{{Name: name, Type: kind, URL: "https://" + host, Insecure: true}}}
		d, _, e := transport.StartSelected(ctx, cfg)
		if !valid {
			if e == nil {
				d.Close()
				t.Fatal("credential mix accepted")
			}
			return nil
		}
		if e != nil {
			t.Fatalf("%s session: %v", name, e)
		}
		t.Cleanup(func() { d.Close() })
		peer := &labPeer{name: name, ip: transport.OverlayIP(), d: d, cfg: cfg}
		peer.echo()
		peer.listen()
		t.Log(name, peer.ip)
		return peer
	}
	connect("ss", "wrong", keys["vless"], false)
	peers := []*labPeer{{name: "native", ip: "10.10.0.15"}}

	for _, m := range n.Members[1:] {
		peer := connect(m.ID, m.ID, keys[m.ID], true)
		if peer.ip != m.IP {
			t.Fatal("unexpected lease", m.ID, peer.ip)
		}
		peers = append(peers, peer)
	}
	// SetInstanceFile invalidates the process-wide GET hold. Establish
	// this reference peer after loading the simulated devices.
	transport.SetInstanceFile(filepath.Join(devDir, "native"))
	peers[0].d = labGET(t, "lt_lab_native")
	peers[0].listen()
	if len(overlay.Peers()) != 5 {
		t.Fatal("unexpected lease count", len(overlay.Peers()))
	}
	for _, a := range peers[:4] {
		for _, b := range peers[:4] {
			if a == b {
				continue
			}
			t.Log("TCP UDP ICMP", a.name, "->", b.name)
			a.tcp(t, b.ip, 8080, true)
			a.packet(t, b, 17, 8080, true)
			a.packet(t, b, 1, 1, true)
		}
	}
	guest := peers[4]
	ss := peers[3]
	guest.tcp(t, ss.ip, 8081, true)
	guest.tcp(t, ss.ip, 8082, false)
	guest.packet(t, ss, 17, 8081, true)
	guest.packet(t, ss, 17, 8082, false)
	guest.packet(t, ss, 1, 1, false)
	var dev, tagged string
	for _, p := range overlay.Peers() {
		if p.Member == "vless" && len(p.Tagged) == 1 {
			tagged = p.Tagged[0].IP
		}
		if p.Member == "trojan" {
			dev = p.Device
		}
		if p.Member != "native" && p.Front != "loft-"+protocols[p.Member][0] {
			t.Fatal(p.Member, p.Front)
		}
	}
	if dev == "" || tagged == "" {
		t.Fatal("missing device or VLAN")
	}
	guest.tcp(t, tagged, 8080, true)
	other := connect("trojan", "second", keys["trojan"], true)
	if other.ip == peers[2].ip {
		t.Fatal("device leases collided")
	}
	if _, e = overlay.ForwardDevice("trojan", ""); e == nil {
		t.Fatal("ambiguous device")
	}
	dest, e := overlay.ForwardDevice("trojan", dev)
	if e != nil || dest.IP() != peers[2].ip {
		t.Fatal("device", e)
	}
	for _, network := range []string{"tcp", "udp"} {
		c, e := dest.Open(network, "", 8080)
		if e != nil {
			t.Fatal(e)
		}
		labCheck(t, c, true)
	}
	peers[1].d.Close()
	reconnected := connect("vless", "vless", keys["vless"], true)
	if reconnected.ip != peers[1].ip {
		t.Fatal("reconnect changed address")
	}
	ss.tcp(t, reconnected.ip, 8080, true)
	delete(protocols, "trojan")
	if _, e = o.InboundSync(ctx, admproto.InboundSync{Members: protocols}); e != nil {
		t.Fatal(e)
	}
	for _, p := range []*labPeer{peers[2], other} {
		select {
		case <-p.d.Done():
		case <-time.After(4 * time.Second):
			t.Fatal("revocation timeout")
		}
	}
	if dest.Live() {
		t.Fatal("stale forwarding")
	}
	ss.tcp(t, reconnected.ip, 8080, true)
	reconnected.d.Close()
	checkMemberServices(t, overlay, reconnected.cfg, reconnected.ip, ss)
}

// Exercise the unmodified client accept loop and packet engine with no OS
// routes. Real loopback services observe the payload; the fake TUN is a pipe.
func checkMemberServices(t *testing.T, o *transport.Overlay, cfg *config.ClientConfig, expected string, src *labPeer) {
	t.Helper()
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	pc, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer pc.Close()
	go func() {
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	go func() {
		b := make([]byte, 1024)
		for {
			n, addr, e := pc.ReadFrom(b)
			if e != nil {
				return
			}
			pc.WriteTo(b[:n], addr)
		}
	}()
	ctx, cancel := context.WithCancel(t.Context())
	path := make(chan struct{}, 1)
	ready := make(chan transport.Dialer, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		transport.SuperviseOn(ctx, cfg, path, func(d transport.Dialer, _ config.Outbound) {
			select {
			case ready <- d:
			case <-ctx.Done():
			}
		})
	}()
	defer func() { cancel(); <-finished }()
	for pass := 0; pass < 2; pass++ {
		var d transport.Dialer
		select {
		case d = <-ready:
		case <-finished:
			t.Fatal("supervisor exited")
		case <-time.After(14 * time.Second):
			t.Fatal("supervisor timeout")
		}
		if transport.OverlayIP() != expected {
			t.Fatal("wrong supervised IP")
		}
		if pass == 0 && os.Getenv("LOFT_TEST_SOAK") != "" {
			t.Log("checking inbound after 34 idle seconds")
			time.Sleep(34 * time.Second)
		}
		src.tcp(t, expected, l.Addr().(*net.TCPAddr).Port, true)
		dest, e := o.ForwardDevice("vless", transport.ClientDeviceID())
		if e != nil {
			t.Fatal(e)
		}
		c, e := dest.Open("udp", "", pc.LocalAddr().(*net.UDPAddr).Port)
		if e != nil {
			t.Fatal(e)
		}
		labCheck(t, c, true)
		a, b := net.Pipe()
		dev, e := inbound.StartStack(a, "pkt", d, expected)
		if e != nil {
			t.Fatal(e)
		}
		ping := make([]byte, 32)
		ping[0] = 0x45
		ping[3] = 32
		ping[8] = 64
		ping[9] = 1
		ping[20] = 8
		copy(ping[12:], net.ParseIP(src.ip).To4())
		copy(ping[16:], net.ParseIP(expected).To4())
		copy(ping[28:], "echo")
		checksum := func(buf []byte) uint16 {
			var sum uint32
			for len(buf) >= 2 {
				sum += uint32(binary.BigEndian.Uint16(buf))
				buf = buf[2:]
			}
			for sum > 65535 {
				sum = sum&65535 + sum>>16
			}
			return ^uint16(sum)
		}
		binary.BigEndian.PutUint16(ping[10:], checksum(ping[:20]))
		binary.BigEndian.PutUint16(ping[22:], checksum(ping[20:]))
		if e = src.d.Session().WriteDgram(expected+":1", ping); e != nil {
			t.Fatal(e)
		}
		select {
		case got := <-src.packets:
			if len(got) != 32 || got[20] != 0 || net.IP(got[12:16]).String() != expected || string(got[28:]) != "echo" || checksum(got[20:]) != 0 {
				t.Fatal("invalid ping reply")
			}
		case <-time.After(4 * time.Second):
			t.Fatal("missing ping reply")
		}
		b.Close()
		dev.Close()
		t.Log("supervised receiver TCP, UDP, ICMP echo passed", pass)
		if pass == 0 {
			path <- struct{}{}
		}
	}
}
