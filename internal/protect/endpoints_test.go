package protect

import (
	"context"
	"errors"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestWindowsDesktopServiceAddresses(t *testing.T) {
	previous := desktop.Load()
	t.Cleanup(func() { desktop.Store(previous) })
	ctx := context.Background()
	if err := ConfigureDesktop(ctx, "https://private@Node.invalid.:443/a?secret=test", "https://edge.invalid/", "192.0.2.1,192.0.2.2", "192.0.2.3", true, 1); err != nil {
		t.Fatal(err)
	}
	if got := targets("node.invalid:8443"); !reflect.DeepEqual(got, []string{"192.0.2.2:8443", "192.0.2.1:8443"}) {
		t.Fatal(got)
	}
	if !PermittedEndpoint("NODE.invalid:443") || PermittedEndpoint("other.invalid:443") {
		t.Fatal("lease mismatch")
	}
	for _, tc := range []struct{ host, want string }{{"node.invalid", "192.0.2.2:443"}, {"edge.invalid", "192.0.2.3:443"}} {
		a, err := ResolveUDP4(ctx, tc.host+":443")
		if err != nil || a.String() != tc.want {
			t.Fatal(a, err)
		}
	}
	for _, invalid := range []string{"", "::1", "0.0.0.0", "224.0.0.1", "127.0.0.1,bad"} {
		if err := ConfigureDesktop(ctx, "node.invalid:443", "", invalid, "", true, 0); err == nil {
			t.Fatalf("accepted %q", invalid)
		}
	}
	if !PermittedEndpoint("edge.invalid:443") {
		t.Fatal("partial configuration published")
	}
}

func TestWindowsDesktopTCPUsesConfirmedAddress(t *testing.T) {
	previous := desktop.Load()
	t.Cleanup(func() { desktop.Store(previous) })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	if err := ConfigureDesktop(ctx, "https://node.invalid/", "", "127.0.0.1", "", true, 0); err != nil {
		t.Fatal(err)
	}
	c, err := DialContext(ctx, "tcp4", "node.invalid:"+port)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.RemoteAddr().String() != ln.Addr().String() {
		t.Fatal(c.RemoteAddr())
	}
}

func TestWindowsAddressBudgetAndCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	attempts := 0
	addresses := []string{"192.0.2.1:443", "192.0.2.2:443"}
	dial := func(sub context.Context, network, addr string) (net.Conn, error) {
		deadline, ok := sub.Deadline()
		if !ok || addr != addresses[attempts] || network != "tcp4" {
			t.Fatal(addr)
		}
		attempts++
		if attempts == 1 {
			if time.Until(deadline) > 1600*time.Millisecond {
				t.Fatal("first address took entire budget")
			}
			return nil, context.DeadlineExceeded
		}
		a, b := net.Pipe()
		b.Close()
		return a, nil
	}
	c, err := dialTargets(ctx, "tcp4", addresses, dial)
	if err != nil || attempts != 2 {
		t.Fatal(err, attempts)
	}
	c.Close()
	cancel()
	if _, err := dialTargets(ctx, "tcp4", addresses, dial); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := ResolveUDP4(ctx, "node.invalid:443"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if strings.Contains(Result(errors.New("https://secret@host/path?token=secret")), "secret") {
		t.Fatal("unsafe diagnostic")
	}
}
