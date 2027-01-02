package ingress

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/a3app/loft/internal/forward"
	"github.com/a3app/loft/internal/transport"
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

func (e *Engine) open(ctx context.Context, r forward.Rule, proto string, port int) (net.Conn, error) {
	member, lan, err := forward.Target(e.overlay.N(), r)
	if err != nil {
		return nil, err
	}
	p, err := e.overlay.ForwardDevice(member, r.Device)
	if err != nil {
		return nil, err
	}
	return e.DialPeer(ctx, *p, proto, lan, port)
}

func (e *Engine) DialPeer(ctx context.Context, p transport.ForwardPeer, proto, lan string, port int) (net.Conn, error) {
	if !p.Live() {
		return nil, net.ErrClosed
	}
	if !p.L3() {
		return p.Open(proto, lan, port)
	}
	if lan == "" {
		lan = p.IP()
	}
	return e.l3.dial(ctx, p, lan, proto, port)
}

// One bounded userspace stack per active L3 session. Its only link goes to
// this member and replies are accepted only from the same authenticated lease.
type packetSwitch struct {
	sync.Mutex
	links map[transport.ForwardPeer]*link
}
type link struct {
	ep     *channel.Endpoint
	stack  *stack.Stack
	cancel context.CancelFunc
	refs   int
}
type linkConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *linkConn) Close() error { err := c.Conn.Close(); c.once.Do(c.release); return err }
func (s *packetSwitch) acquire(p transport.ForwardPeer) (*link, error) {
	s.Lock()
	defer s.Unlock()
	if l := s.links[p]; l != nil {
		l.refs++
		return l, nil
	}
	if len(s.links) >= 256 {
		return nil, errors.New("too many L3 endpoints")
	}
	ip := net.ParseIP(p.Gateway()).To4()
	if ip == nil {
		return nil, errors.New("missing gateway")
	}
	ep := channel.New(256, 1280, "")
	st := stack.New(stack.Options{NetworkProtocols: []stack.NetworkProtocolFactory{ipv4.NewProtocol}, TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol}})
	if err := st.CreateNIC(1, ep); err != nil {
		st.Close()
		return nil, errors.New(err.String())
	}
	a := tcpip.AddrFrom4([4]byte(ip))
	if err := st.AddProtocolAddress(1, tcpip.ProtocolAddress{Protocol: ipv4.ProtocolNumber, AddressWithPrefix: a.WithPrefix()}, stack.AddressProperties{}); err != nil {
		st.Close()
		return nil, errors.New(err.String())
	}
	st.SetRouteTable([]tcpip.Route{{Destination: header.IPv4EmptySubnet, NIC: 1}})
	ctx, cancel := context.WithCancel(context.Background())
	l := &link{ep, st, cancel, 1}
	if s.links == nil {
		s.links = map[transport.ForwardPeer]*link{}
	}
	s.links[p] = l
	go func() {
		for {
			pkt := ep.ReadContext(ctx)
			if pkt == nil {
				return
			}
			v := pkt.ToView()
			b := make([]byte, v.Size())
			_, _ = v.Read(b)
			v.Release()
			pkt.DecRef()
			if err := p.Send(b); err != nil {
				return
			}
		}
	}()
	return l, nil
}
func (s *packetSwitch) dial(ctx context.Context, p transport.ForwardPeer, target, proto string, port int) (net.Conn, error) {
	l, err := s.acquire(p)
	if err != nil {
		return nil, err
	}
	release := func() {
		s.Lock()
		l.refs--
		idle := l.refs == 0
		s.Unlock()
		if idle {
			time.AfterFunc(15*time.Second, func() {
				s.Lock()
				if l.refs != 0 || s.links[p] != l {
					s.Unlock()
					return
				}
				delete(s.links, p)
				s.Unlock()
				l.cancel()
				l.stack.Close()
				l.ep.Close()
			})
		}
	}
	dst := tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFrom4([4]byte(net.ParseIP(target).To4())), Port: uint16(port)}
	var c net.Conn
	if proto == "udp" {
		c, err = gonet.DialUDP(l.stack, nil, &dst, ipv4.ProtocolNumber)
	} else {
		c, err = gonet.DialContextTCP(ctx, l.stack, dst, ipv4.ProtocolNumber)
	}
	if err != nil {
		release()
		return nil, err
	}
	return &linkConn{Conn: c, release: release}, nil
}

func (e *Engine) reply(p *transport.ForwardPeer, b []byte) bool {
	if len(b) < 20 {
		return false
	}
	if src := net.IP(b[12:16]).String(); src != p.IP() {
		// A gateway may answer for its explicitly routed LAN, but never
		// another member, an unassigned subnet, or the default route.
		if b[9] != 6 && b[9] != 17 {
			return false
		}
		m, lan, err := forward.Target(e.overlay.N(), forward.Rule{IP: src})
		if err != nil || m != p.Member() || lan != src {
			return false
		}
	}
	if b[9] != 6 && b[9] != 17 {
		e.mu.RLock()
		var target *route
		var conn net.PacketConn
		for k, r := range e.routes {
			if k.proto == "ip" && r.Member == p.Member() && r.Protocol == int(b[9]) {
				conn, _ = e.sockets[k.socket].Closer.(net.PacketConn)
				target = r
				break
			}
		}
		e.mu.RUnlock()
		if conn == nil || !target.Active(time.Now()) || target.ctx.Err() != nil {
			return false
		}
		current, err := e.overlay.ForwardDevice(target.Member, target.Device)
		if err != nil || *current != *p {
			return false
		}
		n := int(b[0]&15) * 4
		if n >= 20 && len(b) > n && target.charge(len(b)-n) {
			_, _ = conn.WriteTo(b[n:], &net.IPAddr{IP: net.ParseIP(target.Sources[0])})
		}
		return true
	}
	e.l3.Lock()
	l := e.l3.links[*p]
	e.l3.Unlock()
	if l == nil {
		return false
	}
	pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(append([]byte(nil), b...))})
	pkt.NetworkProtocolNumber = header.IPv4ProtocolNumber
	l.ep.InjectInbound(header.IPv4ProtocolNumber, pkt)
	pkt.DecRef()
	return true
}

type flow struct {
	r       *route
	q       chan []byte
	peer    *transport.ForwardPeer
	retired chan struct{}
}

func (e *Engine) packetListener(s socket) (net.PacketConn, error) {
	var c net.PacketConn
	var err error
	if s.proto == "ip" {
		c, err = net.ListenPacket(fmt.Sprintf("ip4:%d", s.port), s.ip)
	} else {
		c, err = net.ListenPacket("udp4", fmt.Sprintf("%s:%d", s.ip, s.port))
	}
	if err != nil {
		return nil, err
	}
	go func() {
		var mu sync.Mutex
		flows := map[string]*flow{}
		buf := make([]byte, 65535)
		for {
			n, src, err := c.ReadFrom(buf)
			if err != nil {
				return
			}
			r := e.lookup(endpoint{s, ""})
			if r == nil || r.ctx.Err() != nil || !r.Active(time.Now()) || !r.Allows(client(src)) {
				continue
			}
			if s.proto == "ip" {
				p, err := e.overlay.ForwardDevice(r.Member, r.Device)
				if err == nil && p.L3() && r.admit(client(src)) {
					if r.charge(n) {
						_ = p.SendProtocol(byte(s.port), buf[:n])
					}
					r.active.Add(-1)
				}
				continue
			}
			key := src.String()
			mu.Lock()
			f := flows[key]
			// A UDP source can keep sending across a disconnect. Never
			// keep refreshing the old L3 mapping once the session changes.
			if f != nil && f.peer != nil && !f.peer.Live() {
				close(f.retired)
				delete(flows, key)
				f = nil
			}
			if f == nil || f.r != r {
				var peer *transport.ForwardPeer
				if r.Device != "" {
					peer, err = e.overlay.ForwardDevice(r.Member, r.Device)
					if err != nil {
						mu.Unlock()
						continue
					}
				}
				if len(flows) >= 1024 || !r.admit(client(src)) {
					mu.Unlock()
					continue
				}
				f = &flow{r: r, q: make(chan []byte, 8), peer: peer, retired: make(chan struct{})}
				flows[key] = f
				go func(f *flow) {
					defer r.active.Add(-1)
					defer func() {
						mu.Lock()
						if flows[key] == f {
							delete(flows, key)
						}
						mu.Unlock()
					}()
					e.udpFlow(f, s.port, c, src)
				}(f)
			}
			mu.Unlock()
			select {
			case f.q <- append([]byte(nil), buf[:n]...):
			default:
			}
		}
	}()
	return c, nil
}
func (e *Engine) udpFlow(f *flow, port int, ln net.PacketConn, src net.Addr) {
	c, err := e.connect(f.r.ctx, f.r, "udp", port)
	if err != nil {
		return
	}
	defer c.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		b := make([]byte, 65535)
		for {
			n, err := c.Read(b)
			if err != nil {
				return
			}
			if f.peer != nil && !f.peer.Live() {
				return
			}
			if _, err = ln.WriteTo(b[:n], src); err != nil {
				return
			}
		}
	}()
	timer := time.NewTimer(90 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-done:
			return
		case <-f.retired:
			return
		case <-f.r.ctx.Done():
			return
		case <-timer.C:
			return
		case b := <-f.q:
			timer.Reset(90 * time.Second)
			_ = c.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if _, err = c.Write(b); err != nil {
				return
			}
		}
	}
}
