package transport

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/wire"
)

// Proxy sessions share the registry, ACL and lifetime of native ports. The
// mux is only a lifetime handle. An ordinary proxy cannot accept reverse Opens.
const proxyPrefix = "proxy:"

type ProxySession struct {
	keyHash        string
	Protocol       string
	o              *Overlay
	handle         *mux.Session
	ctx            context.Context
	cancel         context.CancelFunc
	received, sent atomic.Uint64
}

func (o *Overlay) AdmitProxy(member, protocol, keyHash string) (*ProxySession, error) {
	if o == nil || o.N() == nil || member == "" || (protocol != "vless" && protocol != "trojan" && protocol != "ss") {
		return nil, errDenied
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &ProxySession{keyHash: keyHash, Protocol: protocol, o: o, handle: mux.NewServer(), ctx: ctx, cancel: cancel}
	st := wire.Status{Caps: wire.NodeCaps}
	o.bind(&st, wire.Hello{MemberID: member, InstanceID: proxyPrefix + protocol, Caps: wire.MemberCaps}, s.handle, nil, nil, s)
	if !st.Code.OK() || st.IP == "" {
		s.Close()
		return nil, errors.New("proxy admission: " + st.Code.String())
	}
	go func() { <-s.handle.Done(); s.cancel(); s.o.Detach(s.handle) }()
	return s, nil
}
func (s *ProxySession) Done() <-chan struct{} { return s.ctx.Done() }
func (s *ProxySession) Close()                { s.cancel(); s.handle.Close(); s.o.Detach(s.handle) }
func (s *ProxySession) Account(size int, fromClient bool) error {
	if err := s.handle.WaitPayload(size); err != nil {
		return err
	}
	if fromClient {
		s.received.Add(uint64(size))
	} else {
		s.sent.Add(uint64(size))
	}
	return s.ctx.Err()
}

type PeerDial func(context.Context, ForwardPeer, string, string, int) (net.Conn, error)

// OpenProxy returns a stream or a connected datagram flow. Unknown overlay
// addresses are never passed to host routing, even when a peer disconnects.
func (s *ProxySession) OpenProxy(network, target string, dial PeerDial) (net.Conn, error) {
	if s.handle.Closed() {
		return nil, errDenied
	}
	return s.o.openFlow(s.ctx, s.handle, nil, network, target, dial)
}

func (o *Overlay) openFlow(ctx context.Context, handle *mux.Session, sink l3Sink, network, target string, dial PeerDial) (net.Conn, error) {
	host, pt, err := net.SplitHostPort(target)
	port, perr := strconv.ParseUint(pt, 10, 16)
	if err != nil || perr != nil || host == "" || port == 0 || strings.ContainsAny(host, "\x00\r\n%") || (ctx.Err() != nil || handle != nil && handle.Closed()) || (network != "tcp" && network != "udp") {
		return nil, errDenied
	}
	if ip := net.ParseIP(host); ip != nil {
		host = ip.String()
		target = net.JoinHostPort(host, pt)
	}

	n := o.N()
	direct := o.Contains(host)
	via := host
	if !direct {
		via = o.Routed(host)
	}
	o.mu.Lock()
	dst := o.tab[via]
	src := o.byS[handle]
	if sink != nil {
		src = o.byL3[sink]
	}
	src = o.sourceFor(src, dst, host)
	o.mu.Unlock()
	if src == nil || o.N() != n || !n.Enabled {
		return nil, errDenied
	}
	ip := net.ParseIP(host)
	if direct || via != "" {
		if !n.Allow(o.packet(src, ip, dst, network, pt, !direct)) {
			return nil, errDenied
		}
		if port == 53 && o.IsDNS(host) && o.isGateway(src, host) {
			a, b := net.Pipe()
			if network == "tcp" {
				go o.serveDNSTCP(b)
			} else {
				go func() {
					defer b.Close()
					buf := make([]byte, 65535)
					for {
						n, err := b.Read(buf)
						if err != nil {
							return
						}
						if _, err = b.Write(o.ResolveDNS(buf[:n])); err != nil {
							return
						}
					}
				}()
			}
			return a, nil
		}
		if dst == nil || dst.proxy != nil || dial == nil || (ctx.Err() != nil || handle != nil && handle.Closed()) {
			return nil, errDenied
		}
		lan := ""
		if !direct {
			lan = host
		}
		ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		return dial(ctx, ForwardPeer{dst, o}, network, lan, int(port))
	}
	// Configured offline routes must never leak to the external interface.
	for _, r := range n.Routes {
		if _, sub, e := net.ParseCIDR(r.Dst); e == nil && sub.Contains(ip) {
			return nil, errDenied
		}
	}
	who := o.whoMember(src.member)
	if network == "tcp" {
		return dialOut(who, target)
	}
	if spliceDenied(host) {
		return nil, errDenied
	}
	if router := Egress.Load(); router != nil {
		a, b := net.Pipe()
		udp := router.NewUDP(who, func(_ string, data []byte) { b.SetWriteDeadline(time.Now().Add(5 * time.Second)); _, _ = b.Write(data) })
		go func() {
			defer b.Close()
			defer udp.Close()
			buf := make([]byte, 65535)
			for {
				n, e := b.Read(buf)
				if e != nil {
					return
				}
				udp.Send(target, buf[:n])
			}
		}()
		return a, nil
	}
	return (&net.Dialer{Control: dialGuard, Timeout: 10 * time.Second}).DialContext(ctx, "udp", target)
}

func (s *ProxySession) Relay(a, b net.Conn) {
	defer a.Close()
	defer b.Close()
	pump := func(dst, src net.Conn, up bool) {
		defer dst.Close()
		defer src.Close()
		buf := make([]byte, 32<<10)
		for {
			n, e := src.Read(buf)
			if n > 0 {
				if s.Account(n, up) != nil {
					return
				}
				if w, err := dst.Write(buf[:n]); err != nil || w != n {
					return
				}
			}
			if e != nil {
				return
			}
		}
	}
	go pump(a, b, false)
	pump(b, a, true)
}
