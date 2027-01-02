package transport

import (
	"context"
	"encoding/binary"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/wire"
)

// SSTPPort is one authenticated PPP link. Its device selector identifies
// the issued account (one simultaneous session), not the client's hardware.
type SSTPPort struct {
	o              *Overlay
	c              net.Conn
	ctx            context.Context
	cancel         context.CancelFunc
	meter          *mux.Session
	once           sync.Once
	ready          atomic.Bool
	sent, received atomic.Uint64
}

func (o *Overlay) AdmitSSTP(parent context.Context, c net.Conn, member, login, keyHash string) (*SSTPPort, error) {
	if o == nil || o.N() == nil || c == nil || keyHash == "" || login == "" || member == "" {
		return nil, errDenied
	}
	ctx, cancel := context.WithCancel(parent)
	s := &SSTPPort{o: o, c: c, ctx: ctx, cancel: cancel, meter: mux.NewServer()}
	st := wire.Status{}
	instance := deviceID([]byte("loft/sstp/account/" + login))
	o.bindMember(&st, wire.Hello{MemberID: member, InstanceID: instance}, nil, s, nil, nil, keyHash)
	if !st.Code.OK() || st.IP == "" || st.NoNative {
		s.Close()
		return nil, errDenied
	}
	s.meter.SetRate(uint64(st.RateBPS))
	if st.SessionTTLMS != 0 {
		timer := time.AfterFunc(time.Duration(st.SessionTTLMS)*time.Millisecond, cancel)
		context.AfterFunc(ctx, func() { timer.Stop() })
	}
	context.AfterFunc(ctx, s.Close)
	return s, nil
}

func (s *SSTPPort) Peer() (ForwardPeer, bool) {
	s.o.mu.Lock()
	defer s.o.mu.Unlock()
	p := s.o.byL3[s]
	return ForwardPeer{p, s.o}, p != nil
}
func (s *SSTPPort) Context() context.Context { return s.ctx }
func (s *SSTPPort) Ready()                   { s.ready.Store(true) }
func (s *SSTPPort) Close() {
	s.once.Do(func() {
		s.cancel()
		s.c.Close()
		s.meter.Close()
		s.o.DetachL3(s)
	})
}
func (s *SSTPPort) WriteIP(b []byte) error {
	if !s.ready.Load() || s.ctx.Err() != nil || s.meter.WaitPayload(len(b)) != nil {
		return net.ErrClosed
	}
	s.c.SetWriteDeadline(time.Now().Add(2 * time.Second))
	n, err := s.c.Write(b)
	s.sent.Add(uint64(n))
	return err
}
func (s *SSTPPort) Open(network, target string) (net.Conn, error) {
	return s.o.openFlow(s.ctx, nil, s, network, target, s.o.DialPeer)
}

// ToStack consumes gateway replies and switched datagrams here. New TCP
// streams and non-overlay UDP flows are terminated by the userspace stack.
func (s *SSTPPort) ToStack(b []byte) bool {
	if len(b) < 28 || b[0] != 0x45 || int(binary.BigEndian.Uint16(b[2:4])) != len(b) || binary.BigEndian.Uint16(b[6:8])&0x3fff != 0 {
		return false
	}
	p, ok := s.Peer()
	if !ok || net.IP(b[12:16]).String() != p.IP() || s.ctx.Err() != nil || s.meter.WaitPayload(len(b)) != nil {
		return false
	}
	dst := net.IP(b[16:20]).String()
	s.received.Add(uint64(len(b)))
	gateway := s.o.isGateway(p.p, dst)
	switch b[9] {
	case 6, 17:
		if b[9] == 17 && !ValidOverlayUDP(b) || b[9] == 6 && len(b) < 40 {
			return false
		}
		if gateway {
			if binary.BigEndian.Uint16(b[22:24]) == 53 {
				return true
			}
		} else if b[9] == 6 || !s.o.Contains(dst) {
			return true
		}
	case 1:
	default:
		return false
	}
	s.o.DeliverL3(s, b)
	return false
}
