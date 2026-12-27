// Package protect marks VPN process sockets so they use the physical path
// (Android VpnService.protect). iOS uses excludedRoutes instead; the hook is a no-op.
//
// The problem: when loft runs as a VPN, the OS sends all traffic into the
// tunnel, including loft's own connection to the node. That connection
// would then loop back into loft itself. Every socket loft opens toward the
// node (and every DNS lookup it needs to reconnect) must therefore go out
// the real network. This package does that in two ways: an OS hook
// (Set, for Android) and an interface pin (Bind, the -if option), and gives
// dialers that apply both.
package protect

import (
	"context"
	"errors"
	"fmt"
	"net"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// Func is VpnService.protect(fd). True means the fd is bound off the tunnel.
type Func func(fd int) bool

var current Func

// Set installs the OS protector. Nil clears it.
func Set(f Func) { current = f }

// NetDialer is a Dialer whose new fds go through the protector and -if bind.
func NetDialer(timeout time.Duration) *net.Dialer {
	d := &net.Dialer{Timeout: timeout}
	if ip := localIPv4(); ip != nil {
		d.LocalAddr = &net.TCPAddr{IP: ip}
	}
	if current != nil || boundIndex() > 0 {
		d.Control = Control
		// PreferGo: overlay 10.8.0.1 and systemd-resolved 127.0.0.53
		// blackhole on a bound/protected socket. Dial public DNS instead.
		if runtime.GOOS != "windows" {
			d.Resolver = &net.Resolver{PreferGo: true, Dial: resolverDial}
		}
	}
	return d
}

// Timeout dials with NetDialer.
func Timeout(network, addr string, timeout time.Duration) (net.Conn, error) {
	ctx := context.Background()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	return DialContext(ctx, network, addr)
}

// DialContext dials through the protector. ctx cancel aborts a stuck SYN.
func DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	d := NetDialer(0)
	if loopbackAddr(addr) {
		d.LocalAddr = nil // bound LocalAddr toward 127/8 never delivers
	} else if ip := localIPv4(); ip != nil && strings.HasPrefix(network, "udp") {
		d.LocalAddr = &net.UDPAddr{IP: ip}
	}
	var c net.Conn
	var err error
	if addrs := targets(addr); len(addrs) > 0 && (network == "tcp" || network == "tcp4") {
		c, err = dialTargets(ctx, "tcp4", addrs, d.DialContext)
	} else {
		c, err = d.DialContext(ctx, network, addr)
	}
	if err != nil {
		return nil, wrapBindErr(addr, err)
	}
	return c, nil
}

// wrapBindErr names the -if pin on EHOSTUNREACH/ENETUNREACH. 0/1 via utun
// swallows dests that have no ifscope /32 on the bound iface.
func wrapBindErr(addr string, err error) error {
	if err == nil || boundIndex() <= 0 || !isUnreachable(err) {
		return err
	}
	if n := Bound(); n != "" {
		return fmt.Errorf("%s: %w (bound %s)", addr, err, n)
	}
	return err
}

func isUnreachable(err error) bool {
	return errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETUNREACH)
}

// resolverDial is the Dial of the protected resolver. Bind and Android
// protect both swap loopback/private nameservers (see bypassDNS).
func resolverDial(ctx context.Context, network, address string) (net.Conn, error) {
	if current != nil || boundIndex() > 0 {
		address = bypassDNS(network, address)
	}
	d := 5 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		if r := time.Until(deadline); r > 0 && r < d {
			d = r
		}
	}
	return Timeout(network, address, d)
}

// bypassDNS replaces overlay/private nameservers with a public resolver.
// Public IPs (8.8.8.8, ISP) stay so a working physical DNS is reused.
// Fallback is 8.8.4.4 (Google secondary): loft.app pins scutil DNS /32 on
// the uplink, and 8.8.4.4 is the usual macOS resolver. 1.1.1.1 is often
// unpinned and blackholes on a bound socket under 0/1.
func bypassDNS(network, address string) string {
	host, port, err := net.SplitHostPort(address)
	if err == nil {
		if ip := net.ParseIP(host); ip != nil && !poisonDNS(ip) {
			return address
		}
	}
	if port == "" {
		port = "53"
	}
	if strings.Contains(network, "6") {
		return net.JoinHostPort("2001:4860:4860::8844", port)
	}
	return net.JoinHostPort("8.8.4.4", port)
}

// poisonDNS is a nameserver address that may sit behind the tunnel
// (loopback, private, link-local, unspecified) and so cannot be trusted
// while the tunnel is down.
func poisonDNS(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
}

// loopbackAddr is a 127/8 or ::1 dest. SO_BINDTOIFINDEX toward it blackholes
// systemd-resolved (127.0.0.53) when -if is the uplink.
func loopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Control is net.Dialer.Control: bind to -if, then protect the raw fd.
func Control(network, address string, c syscall.RawConn) error {
	idx := boundIndex()
	if loopbackAddr(address) {
		idx = 0
	}
	f := current
	if idx <= 0 && f == nil {
		return nil
	}
	ipv6 := strings.Contains(network, "6")
	var sockErr error
	if err := c.Control(func(fd uintptr) {
		if idx > 0 {
			sockErr = setBoundIf(int(fd), idx, ipv6)
		}
		if sockErr == nil && f != nil && !f(int(fd)) {
			sockErr = errProtect
		}
	}); err != nil {
		return err
	}
	return sockErr
}

// ListenUDP4 is a wildcard UDP socket, protected and bound when set.
func ListenUDP4() (*net.UDPConn, error) {
	la := &net.UDPAddr{}
	if ip := localIPv4(); ip != nil {
		la.IP = ip
	}
	c, err := net.ListenUDP("udp4", la)
	if err != nil {
		return nil, err
	}
	if Managed() && boundIndex() > 0 {
		raw, e := c.SyscallConn()
		if e == nil {
			e = Control("udp4", "", raw)
		}
		if e != nil {
			c.Close()
			return nil, e
		}
	} else {
		Apply(c)
	}
	return c, nil
}

// Apply runs bind + protector on an existing socket. No-op if unset.
func Apply(conn syscall.Conn) {
	if conn == nil {
		return
	}
	idx := boundIndex()
	f := current
	if idx <= 0 && f == nil {
		return
	}
	rc, err := conn.SyscallConn()
	if err != nil {
		return
	}
	_ = rc.Control(func(fd uintptr) {
		if idx > 0 {
			_ = setBoundIf(int(fd), idx, false)
		}
		if f != nil {
			f(int(fd))
		}
	})
}

// protectError is returned when the OS protector refuses a socket.
type protectError struct{}

func (protectError) Error() string { return "protect" }

var errProtect protectError
