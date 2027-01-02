package adm

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/a3app/loft/internal/forward"
	"github.com/a3app/loft/internal/identity"
	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/internal/sstp"
	"github.com/a3app/loft/internal/transport"
	"github.com/a3app/loft/server/ingress"
	"github.com/a3app/loft/server/panel/admproto"
	"github.com/a3app/loft/server/sstpin"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
)

// Restrict the installer test to an offline, locally provided archive.
type accelArchive string

func (path accelArchive) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.String() != accelURL {
		return nil, os.ErrPermission
	}
	f, err := os.Open(string(path))
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: 200, Body: f, Header: make(http.Header), Request: req}, nil
}

func installTestAccel(t *testing.T, o *Ops, archive string) {
	t.Helper()
	if err := os.MkdirAll(o.sys("/dev"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/ppp", o.sys("/dev/ppp")); err != nil {
		t.Fatal(err)
	}
	o.HTTP = &http.Client{Transport: accelArchive(archive)}
	simulated := o.Stream
	o.Stream = func(ctx context.Context, w io.Writer, name string, args ...string) error {
		switch name {
		case "tar", "cmake":
			cmd := exec.CommandContext(ctx, name, args...)
			cmd.Stdout, cmd.Stderr = w, w
			return cmd.Run()
		default:
			return simulated(ctx, w, name, args...)
		}
	}
	r := &runner{o: o, w: os.Stderr, j: &admproto.Job{}}
	if err := r.install(t.Context(), inboundPackage("sstp")); err != nil {
		t.Fatal(err)
	}
	if !o.accelInstalled() {
		t.Fatal("installer did not register the server")
	}
	if info, err := os.Stat(o.sys("/var/log/loft-sstp")); err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		t.Fatalf("private SSTP log directory missing before service start: %v", err)
	}
}

func sstpLab(t *testing.T, archive string) (*Ops, *netconf.Network, *url.URL) {
	t.Helper()
	o, n, _ := protocolLab(t)
	if archive != "" {
		installTestAccel(t, o, archive)
	} else {
		for _, path := range []string{accelBin, "/etc/systemd/system/loft-sstp.service"} {
			if err := os.MkdirAll(filepath.Dir(o.sys(path)), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(o.sys(path), nil, 0700); err != nil {
				t.Fatal(err)
			}
		}
	}
	n.MemberByID("alice").KeySHA256 = strings.Repeat("ab", 32)
	n.MemberByID("bob").KeySHA256 = strings.Repeat("cd", 32)
	if e := os.WriteFile(o.conf(), []byte(netconf.RenderCommands(*n)), 0600); e != nil {
		t.Fatal(e)
	}
	links, e := o.InboundSync(t.Context(), admproto.InboundSync{Members: map[string][]string{"alice": {"sstp"}, "bob": {"sstp"}}, Select: "alice", Require: []string{"sstp"}})
	if e != nil {
		t.Fatal(e)
	}
	u, e := url.Parse(links["sstp"])
	if e != nil || u.User == nil || u.Port() != sstpin.Port {
		t.Fatal("missing SSTP link")
	}
	return o, n, u
}
func TestSSTPAccount(t *testing.T) {
	o, n, u := sstpLab(t, "")
	pass, _ := u.User.Password()
	if pass == "" {
		t.Fatal("no password")
	}
	b, e := os.ReadFile(o.accountFile("sstp"))
	if e != nil || strings.Contains(string(b), pass) || !strings.Contains(string(b), u.User.Username()) {
		t.Fatal("bad account table")
	}
	n.MemberByID("alice").KeySHA256 = strings.Repeat("ef", 32)
	if e := os.WriteFile(o.conf(), []byte(netconf.RenderCommands(*n)), 0600); e != nil {
		t.Fatal(e)
	}
	links, e := o.InboundSync(t.Context(), admproto.InboundSync{Members: map[string][]string{"alice": {"sstp"}}, Select: "alice"})
	if e != nil || links["sstp"] == "" || strings.Contains(links["sstp"], pass) {
		t.Fatal("rotation", e)
	}
}

// Run only in a disposable Linux VM. A second private network namespace
// contains the PPP interfaces, as in the production service.
func TestRealSSTP(t *testing.T) {
	bin := os.Getenv("LOFT_TEST_ACCEL")
	archive := os.Getenv("LOFT_TEST_ACCEL_SOURCE")
	if archive == "" && bin == "" {
		t.Skip("set LOFT_TEST_ACCEL inside an isolated Linux test namespace")
	}
	o, n, u := sstpLab(t, archive)
	if archive != "" {
		bin = o.sys(accelBin)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for _, line := range []string{"permit tcp host 10.20.0.18 host 10.10.0.16 eq 8081 vlan 20 10", "permit udp host 10.20.0.18 host 10.10.0.16 eq 8081 vlan 20 10", "deny ip any any vlan 20 10"} {
		rule, e := netconf.ParseACLLine(strings.Fields(line))
		if e != nil {
			t.Fatal(e)
		}
		n.Rules = append(n.Rules, rule)
	}
	overlay := transport.NewOverlay(n)
	old, oldKeys := transport.NetSwitch(), transport.AuthKeys
	transport.SetNetSwitch(overlay)
	transport.AuthKeys = identity.NewRing()
	transport.AuthKeys.Put("native", "lt_lab_native")
	transport.SetInstanceFile(filepath.Join(t.TempDir(), "instance"))
	t.Cleanup(func() { transport.SetInstanceFile(""); transport.AuthKeys = oldKeys; transport.SetNetSwitch(old) })

	eng := ingress.New(overlay, 443)
	defer eng.Close()
	front := o.sys(sstpin.Front)
	if e := os.MkdirAll(filepath.Dir(front), 0750); e != nil {
		t.Fatal(e)
	}
	filter := o.inboundFile("sstp", ".nft")
	if e := os.WriteFile(filter, []byte(inboundPackage("sstp").Files["/etc/loft-panel/sstp.nft"]), 0600); e != nil {
		t.Fatal(e)
	}
	cmd := exec.CommandContext(ctx, "unshare", "-n", "sh", "-ec", `ip link set lo up
 nft -f "$1"
 shift
 exec "$@"`, "sh", filter, bin, "-c", o.inboundFile("sstp", ".conf"))
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if e := cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { cancel(); cmd.Wait() }()
	b := &sstpin.Bridge{Overlay: overlay, Etc: o.Etc, Dir: o.Dir, Front: front, Address: "127.0.0.1:" + sstpin.Port}
	done := make(chan struct{})
	go func() { b.Watch(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for i := 0; ; i++ {
		if _, e := os.Stat(filepath.Join(o.Dir, sstpin.Socket)); e == nil {
			break
		}
		if i > 80 {
			t.Fatal("Accel-PPP not ready")
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Setenv("SSL_CERT_FILE", filepath.Join(o.tlsDir(), "fullchain.pem"))
	dial := func(id string) *sstp.Session {
		accounts, e := o.inboundClients("sstp")
		if e != nil {
			t.Fatal(e)
		}
		pass := accounts[id]
		c, e := sstp.Dial(ctx, sstp.Config{URL: u.Host, User: sstpLogin(id, pass), Password: pass})
		if e != nil {
			t.Fatal(e)
		}
		if !c.IP.Equal(net.ParseIP(n.MemberByID(id).IP)) {
			t.Fatal("wrong IP", c.IP)
		}
		if len(c.DNS) == 0 || !c.DNS[0].Equal(c.Peer) {
			t.Fatal("missing segment DNS")
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	pass, _ := u.User.Password()
	if bad, e := sstp.Dial(ctx, sstp.Config{URL: u.Host, User: u.User.Username(), Password: pass + "bad"}); e == nil {
		bad.Close()
		t.Fatal("wrong password accepted")
	}
	alice, bob := dial("alice"), dial("bob")
	a, packets := testPPP(t, alice)
	g, _ := testPPP(t, bob)
	native := &labPeer{name: "native", ip: "10.10.0.15", d: labGET(t, "lt_lab_native")}
	native.listen()
	for _, p := range overlay.Peers() {
		t.Log(p.Member, p.IP, p.Front, p.Rx, p.Tx)
	}
	dst1, e1 := overlay.ForwardPeer("alice")
	if e1 != nil {
		t.Fatal(e1)
	}
	dctx, cancel1 := context.WithTimeout(ctx, 3*time.Second)
	defer cancel1()
	c1, e1 := eng.DialPeer(dctx, *dst1, "tcp", "", 8080)
	if e1 != nil {
		t.Fatal("direct", e1)
	}
	labCheck(t, c1, true)
	t.Log("Loft -> SSTP TCP")
	native.tcp(t, alice.IP.String(), 8080, true)
	t.Log("SSTP -> Loft TCP")
	testDialPPP(t, a, native.ip, 8080, true)
	t.Log("cross-VLAN TCP permit 8081 / deny 8080")
	testDialPPP(t, g, alice.IP.String(), 8081, true)
	testDialPPP(t, g, alice.IP.String(), 8080, false)
	t.Log("Loft -> SSTP ICMP/UDP")
	peer := &labPeer{name: "alice", ip: alice.IP.String(), packets: packets}
	native.packet(t, peer, 1, 1, true)
	native.packet(t, peer, 17, 8888, true)
	t.Log("SSTP -> Loft ICMP/UDP, cross-segment datagrams, source validation")
	send := func(from *sstp.Session, source, target string, protocol byte, port int, recv chan []byte, want bool) {
		t.Helper()
		pkt := make([]byte, 32)
		pkt[0], pkt[3], pkt[8], pkt[9] = 0x45, 32, 64, protocol
		copy(pkt[12:], net.ParseIP(source).To4())
		copy(pkt[16:], net.ParseIP(target).To4())
		if protocol == 17 {
			binary.BigEndian.PutUint16(pkt[20:], 13211)
			binary.BigEndian.PutUint16(pkt[22:], uint16(port))
			pkt[25] = 12
		} else {
			pkt[20] = 8
		}
		copy(pkt[28:], "ping")
		if e := from.WriteIP(pkt); e != nil {
			t.Fatal(e)
		}
		wait := 350 * time.Millisecond
		if want {
			wait = 3 * time.Second
		}
		select {
		case got := <-recv:
			if !want || got[9] != protocol || string(got[28:]) != "ping" || net.IP(got[12:16]).String() != source {
				t.Fatal("unexpected datagram", protocol, port)
			}
		case <-time.After(wait):
			if want {
				t.Fatal("missing datagram", protocol, port)
			}
		}
	}
	send(alice, alice.IP.String(), native.ip, 1, 1, native.packets, true)
	send(alice, alice.IP.String(), native.ip, 17, 8080, native.packets, true)
	send(bob, bob.IP.String(), peer.ip, 17, 8081, packets, true)
	send(bob, bob.IP.String(), peer.ip, 17, 8080, packets, false)
	send(bob, bob.IP.String(), peer.ip, 1, 1, packets, false)
	send(bob, native.ip, peer.ip, 17, 8081, packets, false)
	t.Log("selected device -> SSTP TCP/UDP")
	var id string
	for _, p := range overlay.Peers() {
		if p.Member == "alice" && p.Front == "sstp" && p.Tx != 0 && p.Rx != 0 {
			id = p.Device
		}
	}
	if id == "" {
		t.Fatal("missing device or traffic")
	}
	dst, e := overlay.ForwardDevice("alice", id)
	if e != nil {
		t.Fatal(e)
	}
	for _, proto := range []string{"tcp", "udp"} {
		timeout, stop := context.WithTimeout(ctx, 4*time.Second)
		c, e := eng.DialPeer(timeout, *dst, proto, "", 8080)
		stop()
		if e != nil {
			t.Fatal(e)
		}
		labCheck(t, c, true)
	}
	if host := os.Getenv("LOFT_TEST_SSTP_BIND"); host == "192.0.2.9" {
		t.Log("published TCP and UDP port -> SSTP device")
		rule := forward.Rule{ID: "test", On: true, Bind: host, Kind: "both", From: 34219, To: 8080, Member: "alice", Device: id, Access: "public"}
		if err := eng.Apply(forward.Config{Rules: []forward.Rule{rule}}); err != nil {
			t.Fatal(err)
		}
		for _, proto := range []string{"tcp", "udp"} {
			c, e := net.DialTimeout(proto, host+":34219", 3*time.Second)
			if e != nil {
				t.Fatal(e)
			}
			labCheck(t, c, true)
		}
	}
	t.Log("revoke SSTP without removing native or second session")
	if _, e = o.InboundSync(ctx, admproto.InboundSync{Members: map[string][]string{"bob": {"sstp"}}}); e != nil {
		t.Fatal(e)
	}
	for i := 0; dst.Live() && i < 40; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if dst.Live() {
		t.Fatal("session survived revocation")
	}
	if _, e = overlay.ForwardPeer("bob"); e != nil {
		t.Fatal(e)
	}
	if old, e := sstp.Dial(ctx, sstp.Config{URL: u.Host, User: u.User.Username(), Password: pass}); e == nil {
		old.Close()
		t.Fatal("revoked credential accepted")
	}
	if _, e = overlay.ForwardPeer("native"); e != nil {
		t.Fatal(e)
	}
	t.Log("live ACL change invalidates SSTP flows")
	prev, e := overlay.ForwardPeer("bob")
	if e != nil {
		t.Fatal(e)
	}
	updated := *n
	updated.Rules = nil
	overlay.Reload(&updated)
	if prev.Live() {
		t.Fatal("old policy still active")
	}
}

func testDialPPP(t *testing.T, s *stack.Stack, host string, port uint16, allowed bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	c, err := gonet.DialContextTCP(ctx, s, tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFrom4([4]byte(net.ParseIP(host).To4())), Port: port}, ipv4.ProtocolNumber)
	if err != nil && !allowed {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	labCheck(t, c, allowed)
}

// Independent TCP/IP stack for the remote device. No host routing or
// loopback shortcut can deliver data to these listeners.
func testPPP(t *testing.T, sess *sstp.Session) (*stack.Stack, chan []byte) {
	s := stack.New(stack.Options{NetworkProtocols: []stack.NetworkProtocolFactory{ipv4.NewProtocol}, TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol}})
	ep := channel.New(256, 1280, "")
	addr := tcpip.AddrFrom4([4]byte(sess.IP.To4()))
	if s.CreateNIC(1, ep) != nil || s.AddProtocolAddress(1, tcpip.ProtocolAddress{Protocol: ipv4.ProtocolNumber, AddressWithPrefix: addr.WithPrefix()}, stack.AddressProperties{}) != nil {
		t.Fatal("PPP test NIC")
	}
	s.SetRouteTable([]tcpip.Route{{Destination: header.IPv4EmptySubnet, NIC: 1}})
	t.Cleanup(func() { ep.Close(); s.Close() })
	for _, port := range []uint16{8080, 8081} {
		l, err := gonet.ListenTCP(s, tcpip.FullAddress{NIC: 1, Addr: addr, Port: port}, ipv4.ProtocolNumber)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, e := l.Accept()
				if e != nil {
					return
				}
				go func() { defer c.Close(); io.Copy(c, c) }()
			}
		}()
	}
	ud, err := gonet.DialUDP(s, &tcpip.FullAddress{NIC: 1, Addr: addr, Port: 8080}, nil, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ud.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, e := ud.ReadFrom(buf)
			if e != nil {
				return
			}
			ud.WriteTo(buf[:n], from)
		}
	}()
	packets := make(chan []byte, 16)
	go func() {
		for {
			pkt := ep.ReadContext(t.Context())
			if pkt == nil {
				return
			}
			v := pkt.ToView()
			pkt.DecRef()
			err := sess.WriteIP(v.AsSlice())
			v.Release()
			if err != nil {
				return
			}
		}
	}()
	go func() {
		for {
			b, e := sess.ReadIP()
			if e != nil {
				return
			}
			if len(b) >= 28 && (b[9] == 1 || b[9] == 17 && string(b[28:]) == "ping") {
				packets <- b
				continue
			}
			pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(b)})
			ep.InjectInbound(ipv4.ProtocolNumber, pkt)
			pkt.DecRef()
		}
	}()
	return s, packets
}

func TestSSTPInstallerPinAndPurge(t *testing.T) {
	o, _, _ := sstpLab(t, "")
	files := inboundPackage("sstp").Files
	unit := files["/etc/systemd/system/loft-sstp.service"]
	const logPath = "/var/log/loft-sstp/accel.log"
	if !strings.Contains(unit, "StandardError=append:"+logPath+"\n") || !strings.Contains(unit, "LogsDirectoryMode=0700\n") {
		t.Fatal("Accel-PPP cannot reopen a journald socket as /dev/stderr")
	}
	if rotate := files["/etc/logrotate.d/loft-sstp"]; !strings.HasPrefix(rotate, logPath+" {") || !strings.Contains(rotate, "copytruncate") {
		t.Fatal("SSTP log rotation must preserve the open descriptor")
	}
	r := &runner{o: o, w: io.Discard}
	src := filepath.Join(t.TempDir(), "archive")
	if err := os.WriteFile(src, []byte("wrong source"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.buildAccel(t.Context(), src, t.TempDir()); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatal("accepted unverified Accel-PPP archive")
	}
	for _, p := range []string{"-bindings.json", "-clients.json", ".secrets", ".conf"} {
		fi, e := os.Stat(o.inboundFile("sstp", p))
		if e != nil || fi.Mode().Perm() != 0600 {
			t.Fatal("unexpected permissions", p)
		}
	}
	if err := r.remove(t.Context(), inboundPackage("sstp"), true); err != nil {
		t.Fatal(err)
	}
	if o.accelInstalled() {
		t.Fatal("server remains installed")
	}
	for _, name := range []string{o.accountFile("sstp"), o.inboundFile("sstp", "-bindings.json"), o.inboundFile("sstp", "-clients.json"), o.inboundFile("sstp", ".secrets"), o.inboundFile("sstp", ".conf")} {
		if _, e := os.Stat(name); !os.IsNotExist(e) {
			t.Fatal("did not purge", name)
		}
	}
}
