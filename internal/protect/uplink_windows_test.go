package protect

import (
	"testing"
	"time"
)

func TestWindowsRouteSelection(t *testing.T) {
	interfaces := map[int]string{1: "LAN", 2: "Loft", 3: "Wi-Fi", 4: "Local Area Connection"}
	resolve := func(index int) string { return interfaces[index] }
	rows := []ipv4Route{
		{index: 1, mask: 0xffffff, metric: 1}, // LAN has no default route.
		{index: 2, metric: 2},                 // Tunnel
		{index: 5, metric: 3},                 // Disconnected
		{index: 1, kind: 2, metric: 4},        // Invalid
		{index: 3, metric: 50},
		{index: 4, metric: 20},
		{index: 3, metric: 20}, // Keep the first equal-cost route.
	}
	if got := pickWindowsRoute(rows, resolve); got != "Local Area Connection" {
		t.Fatalf("selected %q", got)
	}
	if got := pickWindowsRoute(rows[:4], resolve); got != "" {
		t.Fatalf("expected fallback, selected %q", got)
	}
}

func TestWindowsIPv4Table(t *testing.T) {
	// Exercise the actual IP Helper ABI on both architectures in Windows CI.
	if len(windowsRoutes()) == 0 {
		t.Fatal("no IPv4 routes returned by GetIpForwardTable")
	}
	name := physicalFromRoutes()
	if name == "" || tunnelIface(name) {
		t.Fatalf("expected a physical default IPv4 route, got %q", name)
	}
	t.Logf("Windows IPv4 default interface: %s", name)
}

func TestWindowsUplinkAndDNS(t *testing.T) {
	t.Cleanup(func() { _ = Bind("") })
	if err := BindUplink(""); err != nil {
		t.Fatal(err)
	}
	if UplinkKey() == "" || boundIndex() == 0 {
		t.Fatal("no IPv4 default route")
	}
	d := NetDialer(time.Second)
	if d.Control == nil || d.Resolver != nil {
		t.Fatal("bound Windows sockets must retain system DNS")
	}
}
