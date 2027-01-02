package adm

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/a3app/loft/internal/config"
	"github.com/a3app/loft/internal/identity"
	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/internal/transport"
	"github.com/a3app/loft/server/ingress"
	"github.com/a3app/loft/server/panel/admproto"
	"github.com/a3app/loft/server/panel/catalog"
	"github.com/a3app/loft/server/proxyin"
)

func protocolLab(t *testing.T) (*Ops, *netconf.Network, string) {
	t.Helper()
	o, _ := pkgOps(t)
	o.Etc = filepath.Join(o.Root, "etc/loft")
	vlessTree(t, o)
	for _, proto := range []string{"trojan", "ss"} {
		p, _ := catalog.Find(proto)
		for f, data := range p.Files {
			if e := os.WriteFile(o.sys(f), []byte(data), 0644); e != nil {
				t.Fatal(e)
			}
		}
	}
	n := &netconf.Network{ID: "lab", Enabled: true, Peers: netconf.PeersVLAN, CIDR: "10.10.0.0/24", Gateway: "10.10.0.1",
		VLANs:   []netconf.VLAN{{ID: 10, Name: "home"}, {ID: 20, Name: "guest", CIDR: "10.20.0.0/24", Gateway: "10.20.0.1"}},
		Members: []netconf.Member{{ID: "native", Authorized: true, VLAN: 10, IP: "10.10.0.15"}, {ID: "alice", Authorized: true, VLAN: 10, IP: "10.10.0.16"}, {ID: "bob", Authorized: true, VLAN: 20, IP: "10.20.0.18"}}}
	n.Session.LeaseHoldMS = 1
	n.Session.KeepaliveMS = 250
	decoy := httptest.NewUnstartedServer(http.NotFoundHandler())
	decoy.EnableHTTP2 = true
	decoy.TLS = &tls.Config{CurvePreferences: []tls.CurveID{tls.X25519}, SessionTicketsDisabled: false}
	decoy.StartTLS()
	t.Cleanup(decoy.Close)
	if err := os.MkdirAll(o.tlsDir(), 0700); err != nil {
		t.Fatal(err)
	}
	cert := decoy.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	for f, data := range map[string][]byte{
		o.conf():     []byte(netconf.RenderCommands(*n)),
		o.nodeConf(): []byte("advertise: https://127.0.0.1\n"),
		filepath.Join(o.tlsDir(), "fullchain.pem"): pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}),
		filepath.Join(o.tlsDir(), "privkey.pem"):   pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}),
	} {
		if err = os.WriteFile(f, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return o, n, decoy.Listener.Addr().String()
}

func TestInboundSync(t *testing.T) {
	o, _, _ := protocolLab(t)
	ctx := t.Context()
	if err := o.ensureVLESS(); err != nil {
		t.Fatal(err)
	}
	legacy, e := o.VLESSClient(ctx, admproto.VLESSClient{ID: "alice", Mint: true})
	if e != nil {
		t.Fatal(e)
	}
	r := admproto.InboundSync{Members: map[string][]string{"alice": inboundProtocols, "bob": {"vless", "ss"}}, Select: "alice", Require: inboundProtocols}
	links, e := o.InboundSync(ctx, r)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(links["vless"], legacy.UUID) {
		t.Fatal("lost pre-upgrade UUID")
	}
	for _, p := range inboundProtocols {
		if _, err := ParseXrayLink(links[p]); err != nil {
			t.Fatal(p, err)
		}
		runtime, e := os.ReadFile(o.inboundFile(p, ".json"))
		if e != nil {
			t.Fatal(e)
		}
		if bytes.Contains(runtime, []byte("freedom")) || !bytes.Contains(runtime, []byte("blackhole")) {
			t.Fatal("unrestricted outbound", p)
		}
		table, e := os.ReadFile(o.accountFile(p))
		if e != nil {
			t.Fatal(e)
		}
		if !bytes.Contains(table, []byte("alice")) || bytes.Contains(table, []byte(legacy.UUID)) {
			t.Fatal("wrong account table", p)
		}
		if _, e = o.InboundSync(ctx, r); e != nil {
			t.Fatal(e)
		}
		now, _ := os.ReadFile(o.inboundFile(p, ".json"))
		if !bytes.Equal(now, runtime) {
			t.Fatal("unstable config", p)
		}
	}
	r.Members["alice"] = []string{"loft"}
	r.Require = nil
	if links, e = o.InboundSync(ctx, r); e != nil || len(links) != 0 {
		t.Fatal("revocation", e)
	}
	for _, p := range inboundProtocols {
		table, e := os.ReadFile(o.accountFile(p))
		if e != nil || bytes.Contains(table, []byte("alice")) {
			t.Fatal("stale account", p, e)
		}
	}
	if err := os.Remove(filepath.Join(o.tlsDir(), "privkey.pem")); err != nil {
		t.Fatal(err)
	}
	r.Members["alice"] = inboundProtocols
	if _, e = o.InboundSync(ctx, r); e == nil {
		t.Fatal("accepted missing certificate")
	}
	if c, _ := o.inboundClients("vless"); c["alice"] != "" {
		t.Fatal("partial apply")
	}
}

func localPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func labXray(t *testing.T, o *Ops, conf map[string]any, port int) {
	t.Helper()
	conf["log"] = map[string]any{"loglevel": "debug"}
	data, err := json.Marshal(conf)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "lab.json")
	if err = os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cmd := exec.CommandContext(ctx, os.Getenv("LOFT_TEST_XRAY"), "run", "-c", file)
	cmd.Env = append(os.Environ(), "SSL_CERT_FILE="+filepath.Join(o.tlsDir(), "fullchain.pem"))
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err = cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() {
		cancel()
		<-done
		if t.Failed() {
			t.Log(out.String())
		}
	})
	for i := 0; i < 150; i++ {
		select {
		case e := <-done:
			done <- e
			t.Fatalf("Xray exited: %v", e)
		default:
		}
		c, e := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 50*time.Millisecond)
		if e == nil {
			c.Close()
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("Xray did not start")
}

func labNative(t *testing.T, o *transport.Overlay) {
	const token = "lt_protocol_lab_local"
	old, oldKeys := transport.NetSwitch(), transport.AuthKeys
	transport.SetNetSwitch(o)
	ring := identity.NewRing()
	ring.Put("native", token)
	transport.AuthKeys = ring
	transport.SetInstanceFile(filepath.Join(t.TempDir(), "instance"))
	t.Cleanup(func() { transport.SetInstanceFile(""); transport.AuthKeys = oldKeys; transport.SetNetSwitch(old) })
	labGET(t, token)
}

func labGET(t *testing.T, token string) transport.Dialer {
	gs := transport.NewGETServer(token, "/lab")
	ts := httptest.NewServer(http.HandlerFunc(gs.ServeHTTP))
	t.Cleanup(ts.Close)
	g, err := transport.NewGET(token, config.Outbound{Type: "get", URL: ts.URL, Path: "/lab", Fingerprint: "go", HeaderBudget: 4096, Inflight: 2})
	if err != nil {
		t.Fatal(err)
	}
	if err = g.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close() })
	go func() {
		for {
			s, e := g.Session().Accept()
			if e != nil {
				return
			}
			go func() {
				defer s.Close()
				io.Copy(s, s)
			}()
		}
	}()
	return g
}

// Run a real client, server, REALITY target and native Loft device exclusively
// on loopback. No test traffic or configuration is sent to a deployed node.
func TestRealProtocolMembers(t *testing.T) {
	if os.Getenv("LOFT_TEST_XRAY") == "" {
		t.Skip("set LOFT_TEST_XRAY to a local Xray executable")
	}
	for _, proto := range inboundProtocols {
		t.Run(proto, func(t *testing.T) {
			o, n, target := protocolLab(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			overlay := transport.NewOverlay(n)
			labNative(t, overlay)
			eng := ingress.New(overlay, 443)
			t.Cleanup(eng.Close)
			v, err := newVLESS(4433, "example.com:443")
			if err != nil {
				t.Fatal(err)
			}
			if err = o.writeVLESSLocked(v, map[string]string{}); err != nil {
				t.Fatal(err)
			}
			req := admproto.InboundSync{Members: map[string][]string{"alice": {proto}, "bob": {proto}}, Select: "alice"}
			links, err := o.InboundSync(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			guest, err := o.InboundSync(ctx, admproto.InboundSync{Select: "bob"})
			if err != nil {
				t.Fatal(err)
			}
			bridge := proxyin.New(overlay, eng.DialPeer)
			stopped := make(chan struct{})
			go func() { bridge.Watch(ctx, o.Etc); close(stopped) }()
			defer func() { cancel(); <-stopped }()
			var conf map[string]any
			b, err := os.ReadFile(o.inboundFile(proto, ".json"))
			if err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(b, &conf); err != nil {
				t.Fatal(err)
			}
			in := conf["inbounds"].([]any)[0].(map[string]any)
			port := localPort(t)
			in["port"] = port
			in["listen"] = "127.0.0.1"
			if proto == "vless" {
				in["streamSettings"].(map[string]any)["realitySettings"].(map[string]any)["dest"] = target
			}
			labXray(t, o, conf, port)
			client := func(link string) int {
				t.Helper()
				l, e := ParseXrayLink(link)
				if e != nil {
					t.Fatal(e)
				}
				if l.Host != "127.0.0.1" {
					t.Fatal("non-loopback profile")
				}
				field := "servers"
				if proto == "vless" {
					field = "vnext"
				}
				srv := l.out["settings"].(map[string]any)[field].([]any)[0].(map[string]any)
				srv["port"] = port
				if proto == "trojan" {
					cert, _ := os.ReadFile(filepath.Join(o.tlsDir(), "fullchain.pem"))
					ts := l.out["streamSettings"].(map[string]any)["tlsSettings"].(map[string]any)
					ts["certificates"] = []any{map[string]any{"usage": "verify", "certificate": strings.Split(strings.TrimSpace(string(cert)), "\n")}}
					ts["disableSystemRoot"] = true
				}
				local := localPort(t)
				listener := map[string]any{"listen": "127.0.0.1", "port": local, "protocol": "dokodemo-door", "settings": map[string]any{"address": "10.10.0.15", "port": 8181, "network": "tcp,udp"}}
				labXray(t, o, map[string]any{"inbounds": []any{listener}, "outbounds": []any{l.out}}, local)
				return local
			}
			entry := client(links[proto])
			echo := func(network string, port int) bool {
				t.Helper()
				c, e := net.DialTimeout(network, fmt.Sprintf("127.0.0.1:%d", port), time.Second)
				if e != nil {
					t.Fatal(e)
				}
				defer c.Close()
				c.SetDeadline(time.Now().Add(20 * time.Second))
				if _, e = c.Write([]byte("loft")); e != nil {
					return false
				}
				buf := make([]byte, 4)
				_, e = io.ReadFull(c, buf)
				return e == nil && string(buf) == "loft"
			}
			if !echo("tcp", entry) {
				t.Fatalf("native TCP echo failed, peers %+v", overlay.Peers())
			}
			if !echo("udp", entry) {
				t.Fatalf("native UDP echo failed, peers %+v", overlay.Peers())
			}
			guestEntry := client(guest[proto])
			if echo("tcp", guestEntry) {
				t.Fatal("cross-VLAN access")
			}
			found := map[string]bool{}
			for _, p := range overlay.Peers() {
				if p.Front == proto {
					if p.Member == "alice" && p.IP == "10.10.0.16" && p.Rx >= 8 && p.Tx >= 8 {
						found[p.Member] = true
					}
					if p.Member == "bob" && p.IP == "10.20.0.18" {
						found[p.Member] = true
					}
				}
			}
			if len(found) != 2 {
				t.Fatalf("wrong identity or counters %+v", overlay.Peers())
			}
			// The same unmodified user profile follows the new VLAN and IP.
			moved := *n
			moved.Members = append([]netconf.Member(nil), n.Members...)
			moved.MemberByID("bob").VLAN = 10
			moved.MemberByID("bob").IP = "10.10.0.18"
			overlay.Reload(&moved)
			if !echo("tcp", guestEntry) {
				t.Fatalf("member could not follow move: %+v", overlay.Peers())
			}
			ok := false
			for _, p := range overlay.Peers() {
				if p.Member == "bob" && p.IP == "10.10.0.18" && p.Front == proto {
					ok = true
				}
			}
			if !ok {
				t.Fatal("wrong switch row after move")
			}
			delete(req.Members, "alice")
			if _, err = o.InboundSync(ctx, req); err != nil {
				t.Fatal(err)
			}
			time.Sleep(1150 * time.Millisecond)
			if echo("tcp", entry) {
				t.Fatal("old profile still works through unmodified Xray")
			}
			for _, p := range overlay.Peers() {
				if p.Member == "alice" {
					t.Fatal("link after revocation")
				}
			}
		})
	}
}

// Fresh packages share one preinstalled core but have separate units,
// credentials and node tables. A failed service may not report success.
func TestInboundInstall(t *testing.T) {
	o, h := pkgOps(t)
	ctx := t.Context()
	core, _ := catalog.Find("vless")
	root := o.sys(core.Release.Dir)
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, core.Release.Bin), []byte("fixture"), 0700); err != nil {
		t.Fatal(err)
	}
	r := runner{o: o, w: io.Discard}
	for _, proto := range inboundProtocols {
		p, _ := catalog.Find(proto)
		if err := r.installRelease(ctx, p); err != nil {
			t.Fatal(proto, err)
		}
		if !o.releaseInstalled(p) || !strings.Contains(strings.Join(h.ran, "\n"), "systemctl is-active --quiet "+p.Unit) {
			t.Fatal("missing startup check", proto)
		}
		conf := o.inboundFile(proto, ".json")
		for _, f := range []string{conf, o.accountFile(proto)} {
			st, e := os.Stat(f)
			if e != nil || st.Mode().Perm() != 0600 {
				t.Fatal("missing or public configuration", proto, e)
			}
		}
		if binary := os.Getenv("LOFT_TEST_XRAY"); binary != "" {
			if out, e := exec.CommandContext(ctx, binary, "run", "-test", "-c", conf).CombinedOutput(); e != nil {
				t.Fatalf("empty %s config: %v %s", proto, e, out)
			}
		}
	}
	for _, proto := range []string{"trojan", "ss"} {
		p, _ := catalog.Find(proto)
		if e := r.removeRelease(ctx, p); e != nil {
			t.Fatal(e)
		}
		if _, e := os.Stat(o.accountFile(proto)); !os.IsNotExist(e) {
			t.Fatal("table survived removal")
		}
	}
	o.Stream = func(ctx context.Context, w io.Writer, cmd string, args ...string) error {
		if cmd == "systemctl" && args[0] == "is-active" {
			return fmt.Errorf("inactive")
		}
		return h.stream(ctx, w, cmd, args...)
	}
	p, _ := catalog.Find("trojan")
	if err := r.installRelease(ctx, p); err == nil {
		t.Fatal("reported success for inactive unit")
	}
}

func TestInboundReissue(t *testing.T) {
	o, n, _ := protocolLab(t)
	req := admproto.InboundSync{Select: "alice", Members: map[string][]string{"alice": inboundProtocols, "bob": inboundProtocols}}
	old, err := o.InboundSync(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	lookup := admproto.InboundSync{Select: "bob"}
	other, err := o.InboundSync(t.Context(), lookup)
	if err != nil {
		t.Fatal(err)
	}
	n.MemberByID("alice").KeySHA256 = strings.Repeat("ab", 32)
	if err = os.WriteFile(o.conf(), []byte(netconf.RenderCommands(*n)), 0600); err != nil {
		t.Fatal(err)
	}
	changed, err := o.InboundSync(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	kept, err := o.InboundSync(t.Context(), lookup)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range inboundProtocols {
		if old[p] == changed[p] || changed[p] == "" || other[p] != kept[p] {
			t.Fatal("wrong reissue scope", p)
		}
	}
}

func TestInboundRollback(t *testing.T) {
	o, _, _ := protocolLab(t)
	req := admproto.InboundSync{Select: "alice", Members: map[string][]string{"alice": inboundProtocols}}
	old, err := o.InboundSync(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, p := range inboundProtocols {
		for _, file := range []string{o.inboundFile(p, "-clients.json"), o.inboundFile(p, ".json"), o.accountFile(p)} {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			files[file] = data
		}
	}
	save := storeWrite
	defer func() { storeWrite = save }()
	failed := false
	storeWrite = func(file string, data []byte, m os.FileMode) error {
		if !failed && file == o.inboundFile("ss", ".json") {
			failed = true
			return fmt.Errorf("disk full")
		}
		return save(file, data, m)
	}
	req.Members["bob"] = inboundProtocols
	if _, err = o.InboundSync(t.Context(), req); err == nil || !failed {
		t.Fatal("did not report write failure")
	}
	for file, want := range files {
		data, err := os.ReadFile(file)
		if err != nil || !bytes.Equal(want, data) {
			t.Fatalf("%s not restored", filepath.Base(file))
		}
	}
	got, err := o.InboundSync(t.Context(), admproto.InboundSync{Select: "alice"})
	for _, p := range inboundProtocols {
		if err != nil || old[p] != got[p] {
			t.Fatal("old profile lost", p, err)
		}
	}
}
