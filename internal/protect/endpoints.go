package protect

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/a3app/loft/internal/wire"
)

// A desktop core lives for one GUI attempt. Only the socket address is
// replaced. HTTP Host, TLS identity and session caches retain the URL host.
type endpoints struct {
	hosts  map[string][]netip.Addr
	retry  uint
	tunnel bool
}

var desktop atomic.Pointer[endpoints]

func Managed() bool { return desktop.Load() != nil }

func endpointHost(raw string) string {
	if !strings.Contains(raw, "://") {
		raw = "//" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return canonical(u.Hostname())
}

func canonical(name string) string { return strings.ToLower(strings.TrimSuffix(name, ".")) }

// ConfigureDesktop installs the exact IPv4 set ACKed by the Windows service.
// SOCKS-only clients resolve through the system before the first dial.
func ConfigureDesktop(ctx context.Context, node, edge, nodeIPs, edgeIPs string, tunnel bool, retry uint) error {
	e := &endpoints{hosts: make(map[string][]netip.Addr), retry: retry, tunnel: tunnel}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for _, target := range []struct{ label, raw, csv string }{{"node", node, nodeIPs}, {"edge", edge, edgeIPs}} {
		if target.label == "edge" && target.raw == "" {
			continue
		}
		host := endpointHost(target.raw)
		if host == "" {
			return fmt.Errorf("invalid %s address", target.label)
		}
		if len(e.hosts[host]) > 0 {
			continue
		}
		var ips []netip.Addr
		if tunnel {
			for _, s := range strings.Split(target.csv, ",") {
				ip, err := netip.ParseAddr(s)
				if err != nil || !ip.Is4() || ip.IsUnspecified() || ip.IsMulticast() || len(ips) >= 64 {
					return fmt.Errorf("invalid %s service IPv4 list", target.label)
				}
				ips = append(ips, ip)
			}
		} else {
			start := time.Now()
			var err error
			ips, err = net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
			log.Printf("DNS system %s ipv4=%d elapsed=%dms result=%s", target.label, len(ips), time.Since(start).Milliseconds(), Result(err))
			if err != nil {
				return fmt.Errorf("DNS %s: %w", target.label, err)
			}
			if len(ips) == 0 {
				return fmt.Errorf("DNS %s: no IPv4 addresses", target.label)
			}
		}
		e.hosts[host] = ips
	}
	desktop.Store(e)
	return nil
}

// Result is safe for the journal even when err contains a URL, key or body.
func Result(err error) string {
	var status wire.Error
	var dns *net.DNSError
	var n net.Error
	var code syscall.Errno
	var invalid x509.CertificateInvalidError
	var issuer x509.UnknownAuthorityError
	var hostname x509.HostnameError
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &n) && n.Timeout():
		return "timeout"
	case errors.As(err, &status):
		if name := status.Code.Name(); name != "" {
			return name
		}
		return "protocol error"
	case errors.As(err, &dns):
		if dns.IsNotFound {
			return "DNS name not found"
		}
		return "DNS failure"
	case errors.As(err, &invalid), errors.As(err, &issuer), errors.As(err, &hostname):
		return "certificate verification failed"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "peer closed connection"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "connection reset"
	case isUnreachable(err):
		return "network unreachable"
	case errors.As(err, &code):
		return "socket error"
	default:
		return "failed"
	}
}

// Trace only accepts fixed stage names. Endpoint addresses, profile names
// and server-provided error messages must not reach desktop logs.
func Trace(stage string, start time.Time, err error) {
	if !Managed() {
		return
	}
	switch stage {
	case "TLS", "QUIC", "TCP", "front":
	default:
		stage = "connection"
	}
	log.Printf("%s elapsed=%dms result=%s", stage, time.Since(start).Milliseconds(), Result(err))
}

// Discovered fronts must have a matching service route before they can
// carry a TUN session. Other clients can use any discovered front.
func PermittedEndpoint(addr string) bool {
	e := desktop.Load()
	if e == nil || !e.tunnel {
		return true
	}
	host, _, err := net.SplitHostPort(addr)
	return err == nil && len(e.hosts[canonical(host)]) > 0
}

func targets(addr string) []string {
	e := desktop.Load()
	if e == nil {
		return nil
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil
	}
	ips := e.hosts[canonical(host)]
	var out []string
	for i := range ips {
		ip := ips[(uint(i)+e.retry)%uint(len(ips))]
		out = append(out, net.JoinHostPort(ip.String(), port))
	}
	return out
}

// Give later A records a chance even when the first IP drops every SYN.
func dialTargets(ctx context.Context, network string, addresses []string, dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
	}
	var last error
	for i, addr := range addresses {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		budget := 4 * time.Second
		if until, ok := ctx.Deadline(); ok {
			share := time.Until(until) / time.Duration(len(addresses)-i)
			budget = min(budget, max(share, 500*time.Millisecond))
		}
		sub, cancel := context.WithTimeout(ctx, budget)
		start := time.Now()
		c, err := dial(sub, network, addr)
		cancel()
		Trace("TCP", start, err)
		if err == nil {
			return c, nil
		}
		last = err
	}
	return nil, last
}

// DialTCP keeps the setup timeout local to socket establishment.
func DialTCP(ctx context.Context, addr string, timeout time.Duration) (net.Conn, error) {
	sub, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return DialContext(sub, "tcp", addr)
}

func ResolveUDP4(ctx context.Context, addr string) (*net.UDPAddr, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if a := targets(addr); len(a) > 0 {
		addr = a[0]
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	p, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return nil, fmt.Errorf("invalid UDP port")
	}
	if ip, err := netip.ParseAddr(host); err == nil && ip.Is4() {
		return &net.UDPAddr{IP: ip.AsSlice(), Port: int(p)}, nil
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("no IPv4 address for UDP")
	}
	return &net.UDPAddr{IP: ips[0].AsSlice(), Port: int(p)}, nil
}
