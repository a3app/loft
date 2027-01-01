package ingress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/a3app/loft/internal/config"
	"github.com/a3app/loft/internal/forward"
	"github.com/a3app/loft/internal/identity"
	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/internal/transport"
	"github.com/a3app/loft/internal/wire"
)

// A separate client process for each installation, including its private
// instance directory and reconnect state. No system routes or TUN needed.
const labToken = "lt_device_test_local"

func TestDeviceClient(t *testing.T) {
	url := os.Getenv("LOFT_TEST_DEVICE_URL")
	if url == "" {
		t.Skip("spawned by TestDeviceForwarding")
	}
	if !strings.HasPrefix(url, "http://127.0.0.1:") {
		t.Fatal("only loopback is allowed on the device stand")
	}
	dir := os.Getenv("LOFT_TEST_DEVICE_PATH")
	transport.SetInstanceFile(dir)
	g, err := transport.NewGET(labToken, config.Outbound{Type: "get", URL: url, Path: "/lab", Fingerprint: "go", HeaderBudget: 4096, Inflight: 2})
	if err != nil {
		t.Fatal(err)
	}
	if err = g.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	go func() {
		for {
			s, err := g.Session().Accept()
			if err != nil {
				return
			}
			go func() {
				defer s.Close()
				buf := make([]byte, 4)
				if _, err := io.ReadFull(s, buf); err == nil {
					fmt.Fprintf(s, "%s:%s", filepath.Base(dir), buf)
				}
			}()
		}
	}()
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestDeviceForwarding(t *testing.T) {
	root := t.TempDir()
	n := &netconf.Network{ID: "lab", Enabled: true, CIDR: "10.10.0.0/24", Gateway: "10.10.0.1",
		Members: []netconf.Member{{Authorized: true, ID: "home", IP: "10.10.0.16", Multi: true, MultiLimit: 3}}}
	n.Session.LeaseHoldMS = 10
	o := transport.NewOverlay(n)
	old, oldKeys := transport.NetSwitch(), transport.AuthKeys
	transport.SetNetSwitch(o)
	ring := identity.NewRing()
	ring.Put("home", labToken)
	transport.AuthKeys = ring
	defer func() { transport.AuthKeys = oldKeys; transport.SetNetSwitch(old) }()
	gs := transport.NewGETServer(labToken, "/lab")
	ts := httptest.NewServer(http.HandlerFunc(gs.ServeHTTP))
	defer ts.Close()
	eng := New(o, 443)
	defer eng.Close()
	wait := func(n int) {
		t.Helper()
		until := time.Now().Add(8 * time.Second)
		for len(o.Peers()) != n {
			if time.Now().After(until) {
				t.Fatalf("expected %d live devices, saw %d", n, len(o.Peers()))
			}
			time.Sleep(15 * time.Millisecond)
		}
	}
	start := func(name string) (transport.Peer, func()) {
		t.Helper()
		existing := map[string]bool{}
		for _, p := range o.Peers() {
			existing[p.Device] = true
		}
		ctx, cancel := context.WithTimeout(t.Context(), 80*time.Second)
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDeviceClient$")
		cmd.Env = append(os.Environ(), "LOFT_TEST_DEVICE_URL="+ts.URL, "LOFT_TEST_DEVICE_PATH="+filepath.Join(root, name))
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		in, err := cmd.StdinPipe()
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if err = cmd.Start(); err != nil {
			cancel()
			t.Fatal(err)
		}
		stopped := false
		stop := func() {
			if stopped {
				return
			}
			stopped = true
			in.Close()
			if err := cmd.Wait(); err != nil {
				t.Error(err)
			}
			cancel()
		}
		t.Cleanup(stop)
		wait(len(existing) + 1)
		for _, p := range o.Peers() {
			if !existing[p.Device] && forward.ValidDevice(p.Device) {
				return p, stop
			}
		}
		t.Fatal("missing verified installation")
		return transport.Peer{}, stop
	}
	first, stopA := start("A")
	second, stopB := start("B")
	defer stopA()
	defer stopB()
	if first.Device == second.Device || first.IP == second.IP {
		t.Fatal("devices were merged")
	}
	r := forward.Rule{ID: "home-a", Kind: "tls", Domain: "service.example.net", Bind: "192.0.2.10", Member: "home", Device: first.Device, From: 443, To: 8443, Access: "public", On: true}
	if err := eng.Apply(forward.Config{Rules: []forward.Rule{r}}); err != nil {
		t.Fatal(err)
	}
	ping := func(want string) {
		t.Helper()
		a, b := net.Pipe()
		defer a.Close()
		defer b.Close()
		a.SetDeadline(time.Now().Add(14 * time.Second))
		if !eng.TLS(testConn{b}, r.Domain) {
			t.Fatal("route missing")
		}
		if _, err := a.Write([]byte("ping")); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 6)
		if _, err := io.ReadFull(a, buf); err != nil || string(buf) != want+":ping" {
			t.Fatalf("destination %q, err=%v", buf, err)
		}
	}
	ping("A")
	stopA()
	wait(1)
	time.Sleep(30 * time.Millisecond)
	third, stopC := start("C")
	defer stopC()
	if third.IP != first.IP {
		t.Fatalf("original address was not reused: %s vs %s", third.IP, first.IP)
	}
	if !eng.Status()[r.ID].Waiting {
		t.Fatalf("missing waiting state: %+v", eng.Status())
	}
	if _, err := eng.open(t.Context(), r, "tcp", 8443); !errors.Is(err, transport.ErrDeviceOffline) {
		t.Fatalf("offline route: %v", err)
	}
	if _, err := o.ForwardPeer("home"); err == nil {
		t.Fatal("ambiguous forwarding")
	}
	resumed, stopAgain := start("A")
	defer stopAgain()
	if resumed.Device != first.Device || resumed.IP == first.IP || eng.Status()[r.ID].Waiting {
		t.Fatal("identity did not follow A")
	}
	ping("A")
	r.Device = second.Device
	if err := eng.Apply(forward.Config{Rules: []forward.Rule{r}}); err != nil {
		t.Fatal(err)
	}
	ping("B")
}

// Keep the same external UDP socket through a disconnected and reattached
// L3 client. Only the matching authenticated session may send or receive.
func TestDeviceUDPReconnect(t *testing.T) {
	n := &netconf.Network{ID: "lab", Enabled: true, CIDR: "10.10.0.0/24", Gateway: "10.10.0.1",
		Members: []netconf.Member{{Authorized: true, ID: "home", Multi: true, MultiLimit: 3}}}
	o := transport.NewOverlay(n)
	eng := New(o, 443)
	// Inject already authenticated Hellos at the overlay boundary. The
	// transport tests cover the signed L3 handshake itself.
	attach := func(k byte) *echoL3 {
		p := &echoL3{o}
		h := wire.Hello{MemberID: "home", InstanceID: fmt.Sprint(k), DeviceProof: make([]byte, wire.DeviceProofSize)}
		h.DeviceProof[1] = k
		var st wire.Status
		o.BindL3(&st, h, p, nil)
		if !st.Code.OK() {
			t.Fatal(st.Code)
		}
		t.Cleanup(func() { o.DetachL3(p) })
		return p
	}
	a := attach(1)
	id := o.Peers()[0].Device
	attach(2)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := socket{"127.0.0.1", 0, "udp"}
	r := &route{Rule: forward.Rule{ID: "udp", Member: "home", Device: id, Kind: "udp", To: 8080, On: true, Access: "public"}, ctx: ctx}
	eng.routes = map[endpoint]*route{{s, ""}: r}
	ln, err := eng.packetListener(s)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	c, err := net.Dial("udp4", ln.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	exchange := func(online bool) {
		t.Helper()
		d := 2 * time.Second
		if !online {
			d = 150 * time.Millisecond
		}
		c.SetDeadline(time.Now().Add(d))
		if _, err := c.Write([]byte("ping")); err != nil {
			t.Fatal(err)
		}
		var buf [16]byte
		n, err := c.Read(buf[:])
		if !online {
			if !errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatalf("unexpected offline delivery %q: %v", buf[:n], err)
			}
			return
		}
		if err != nil || string(buf[:n]) != "ping" {
			t.Fatalf("UDP %q: %v", buf[:n], err)
		}
	}
	exchange(true)
	o.DetachL3(a)
	exchange(false)
	attach(1)
	exchange(true)
}
