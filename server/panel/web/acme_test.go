package web

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPreflightRejectsBadName(t *testing.T) {
	a := &ACME{Dir: t.TempDir()}
	ctx := context.Background()
	for _, name := range []string{
		"",
		"localhost",
		"127.0.0.1",
		"169.254.169.254",
		"::1",
		"http://example.com",
		"example.com:80",
		"example.com/x",
		"user@example.com",
		"example.com.",
		".example.com",
	} {
		// trailing dot is stripped, example.com. becomes example.com and is a DNS name
		if name == "example.com." {
			continue
		}
		if err := a.Preflight(ctx, name); err == nil {
			t.Fatalf("%q accepted", name)
		}
	}
}

func TestPreflightRejectsInternal(t *testing.T) {
	a := &ACME{Dir: t.TempDir()}
	ctx := context.Background()
	cases := []net.IP{
		net.IPv4(127, 0, 0, 1),
		net.IPv4(10, 0, 0, 1),
		net.IPv4(169, 254, 169, 254),
		net.IPv4(192, 168, 1, 1),
		net.ParseIP("::1"),
		net.ParseIP("fc00::1"),
	}
	for _, ip := range cases {
		a.lookup = func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: ip}}, nil
		}
		a.probe = func(*http.Request) (*http.Response, error) {
			t.Fatal("GET to internal address")
			return nil, nil
		}
		if err := a.Preflight(ctx, "vpn.example.net"); err == nil {
			t.Fatalf("%s accepted", ip)
		}
	}
}

func TestPreflightPinsPublic(t *testing.T) {
	here := net.ParseIP(testIP)
	other := net.ParseIP("8.8.8.8")
	v6 := net.ParseIP("2001:4860:4860::8888")
	var calls int
	a := &ACME{
		lookup: func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: other}, {IP: here}, {IP: net.IPv4(10, 0, 0, 1)}, {IP: v6}}, nil
		},
		localIPs: func() []net.IP { return []net.IP{here, v6} },
		probe: func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Host != "vpn.example.net" || r.Method != "GET" || r.URL.Scheme != "http" || r.URL.Port() != "80" ||
				!strings.HasPrefix(r.URL.Path, "/.well-known/acme-challenge/loft-probe-") {
				t.Fatalf("unexpected probe %s %s host %q", r.Method, r.URL, r.Host)
			}
			if calls == 1 && r.URL.Hostname() == here.String() {
				return nil, errors.New("first address unavailable")
			}
			if calls != 2 || r.URL.Hostname() != v6.String() {
				t.Fatalf("unexpected destination %s", r.URL)
			}
			w := httptest.NewRecorder()
			w.WriteString(r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
			return w.Result(), nil
		},
	}
	if err := a.Preflight(context.Background(), "Vpn.Example.NET"); err != nil || calls != 2 {
		t.Fatalf("calls=%d, error %v", calls, err)
	}
}

func TestPreflightFailsClosed(t *testing.T) {
	ip := net.ParseIP(testIP)
	a := &ACME{
		lookup: func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: ip}}, nil
		},
		localIPs: func() []net.IP { return nil },
		probe: func(*http.Request) (*http.Response, error) {
			t.Fatal("unexpected request")
			return nil, nil
		},
	}
	ctx := context.Background()
	if a.Preflight(ctx, "vpn.example.net") == nil {
		t.Fatal("accepted a name without a local public IP")
	}
	a.localIPs = func() []net.IP { return []net.IP{ip} }
	if a.preflight(ctx, "vpn.example.net", "8.8.8.8") == nil {
		t.Fatal("accepted the wrong installation IP")
	}
	calls := 0
	a.probe = func(*http.Request) (*http.Response, error) {
		calls++
		w := httptest.NewRecorder()
		w.Header().Set("Location", "https://example.net/")
		w.WriteHeader(http.StatusFound)
		return w.Result(), nil
	}
	if a.Preflight(ctx, "vpn.example.net") == nil || calls != 1 {
		t.Fatalf("unexpected redirect handling, calls=%d", calls)
	}
}

func TestPreflightMismatch(t *testing.T) {
	a := &ACME{
		Dir: t.TempDir(),
		lookup: func(context.Context, string) ([]net.IPAddr, error) {
			return []net.IPAddr{{IP: net.IPv4(203, 0, 113, 10)}}, nil
		},
		localIPs: func() []net.IP { return []net.IP{net.ParseIP("8.8.8.8")} },
		probe: func(*http.Request) (*http.Response, error) {
			t.Fatal("GET on mismatch")
			return nil, nil
		},
	}
	if err := a.Preflight(context.Background(), "vpn.example.net"); err == nil {
		t.Fatal("mismatch accepted")
	}
}
