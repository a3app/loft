package transport

// L3 front: HTTP/2 CONNECT (same path and 0x02 as h2), then AEAD IP datagrams.
// Corked 0x01 batches amortize Seal/Open; Rebind swaps CONNECT without dropping the IP pump.
//
// The l3 front is for clients that want a plain IP tunnel instead of the
// mux: after the usual 0x02 handshake, the HTTP/2 CONNECT body carries
// whole IPv4/IPv6 packets, each message encrypted with the session key. It
// is opt-in (fronts: l3) and is not a mux front. "Corking" means holding
// small packets for up to l3CorkWait (or until l3Cork bytes) so several go
// out in one encrypted message; urgent packets (UDP, ICMP, TCP SYN/FIN/RST,
// ACK-only) flush at once so handshakes, DNS and inner TCP ACKs are not delayed.

import (
	"context"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/a3app/loft/internal/config"
	ecrypto "github.com/a3app/loft/internal/crypto"
	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/wire"
)

// l3InCap is the inbound packet queue length; l3Cork and l3CorkWait bound
// one batch by size and delay; l3Rebind limits one Rebind attempt.
const (
	l3InCap    = 256
	l3Cork     = 16 << 10
	l3CorkWait = 2 * time.Millisecond
	l3Rebind   = 15 * time.Second
)

// L3 is HTTP/2 CONNECT carrying IPv4/IPv6 datagrams. Opt-in via fronts: l3.
type L3 struct {
	cfg   config.Outbound
	token []byte
	offer wire.Cap
	inner *l3Sess
	conn  net.Conn
}

// NewL3 builds an L3 client that has not yet CONNECT'd.
func NewL3(token string, o config.Outbound, offer wire.Cap) *L3 {
	return &L3{cfg: o, token: []byte(token), offer: offer | wire.CapL3}
}

// Session is nil: L3 has no mux.
func (l *L3) Session() *mux.Session { return nil }

// Done is closed when the CONNECT stream dies and Rebind did not replace it.
func (l *L3) Done() <-chan struct{} {
	if l.inner == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return l.inner.done
}

// Open is mux-only. L3 carries IP; use WriteIP/ReadIP.
func (l *L3) Open(string) (net.Conn, error) {
	return nil, fmt.Errorf("l3: IP front")
}

// WriteIP seals one datagram onto the CONNECT body (corked unless urgent).
func (l *L3) WriteIP(p []byte) error {
	if l.inner == nil {
		return io.ErrClosedPipe
	}
	return l.inner.WriteIP(p)
}

// ReadIP blocks for one datagram from the node.
func (l *L3) ReadIP() ([]byte, error) {
	if l.inner == nil {
		return nil, io.EOF
	}
	return l.inner.ReadIP()
}

// Park drops CONNECT without a Leave frame.
func (l *L3) Park() error {
	if l.inner != nil {
		l.inner.die()
	}
	if l.conn != nil {
		return l.conn.Close()
	}
	return nil
}

// Close tears down the CONNECT stream.
func (l *L3) Close() error {
	if l.inner != nil {
		l.inner.die()
	}
	if l.conn != nil {
		return l.conn.Close()
	}
	return nil
}

// Start dials TLS and HTTP/2 CONNECT, then runs the L3 handshake.
func (l *L3) Start(ctx context.Context) error {
	c, stream, addr, sni, err := dialH2CONNECT(ctx, l.cfg, l.token)
	if err != nil {
		return err
	}
	inner, err := startL3(ctx, stream, l.token, l.offer, addr, sni)
	if err != nil {
		_ = stream.Close()
		_ = c.Close()
		return err
	}
	l.conn = c
	l.inner = inner
	return nil
}

// Rebind replaces the CONNECT 4-tuple after an egress change.
// Overlay IP pump, inbound queue, and Done stay; a fresh 0x02 mints a new AEAD key.
func (l *L3) Rebind() error {
	if l == nil || l.inner == nil {
		return fmt.Errorf("l3 rebind: not live")
	}
	select {
	case <-l.inner.done:
		return fmt.Errorf("l3 rebind: not live")
	default:
	}
	ctx, cancel := context.WithTimeout(context.Background(), l3Rebind)
	defer cancel()
	c, stream, addr, sni, err := dialH2CONNECT(ctx, l.cfg, l.token)
	if err != nil {
		return err
	}
	key, st, err := l3Handshake(stream, l.token, l.offer, addr, sni)
	if err != nil {
		_ = c.Close()
		return err
	}
	old := l.conn
	l.conn = c
	l.inner.adoptPort(stream, key, portView(st))
	if old != nil && old != c {
		_ = old.Close()
	}
	return nil
}

// l3Sess is the authenticated IP pump on one CONNECT stream.
// The same type serves the client and the node side. mu guards conn and key
// (swapped by adopt); wmu guards the cork batch and write error.
type l3Sess struct {
	mu   sync.Mutex
	conn net.Conn
	key  []byte
	in   chan []byte
	done chan struct{}
	dead sync.Once

	wmu   sync.Mutex
	cork  [][]byte
	corkN int
	timer *time.Timer
	werr  error
	rec   []byte // writeSealed scratch; wmu

	// shape is set when both sides agreed CapL3Shape (experimental, see
	// l3shape.go); flows tracks TCP flows for it, and corkStart says the
	// cork holds the start of a flow, so the next message is padded.
	shape     bool
	flows     *l3ShapeFlows
	corkStart bool
}

// enableShape switches l3 shaping on for this session.
func (s *l3Sess) enableShape() {
	s.shape = true
	s.flows = newL3ShapeFlows()
}

// noteRecv is called for each packet that came from the peer. With shaping
// on, the first data of a flow from the peer is answered at once with a
// padding-only message (l3shape.go, step 2).
func (s *l3Sess) noteRecv(pkt []byte) {
	if s.shape && s.flows.noteRecv(pkt) {
		go s.chaff()
	}
}

// chaff sends one padding-only message of a random size.
func (s *l3Sess) chaff() {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	select {
	case <-s.done:
		return
	default:
	}
	if s.werr != nil {
		return
	}
	size := l3ChaffSize()
	if err := s.sealWriteLocked(wire.EncodeL3Padded(nil, size)); err != nil {
		s.werr = err
		return
	}
	l3StatChaffN.Add(1)
	l3StatChaff.Add(uint64(size))
}

// die flushes pending packets and closes done once.
func (s *l3Sess) die() {
	s.wmu.Lock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	_ = s.flushLocked()
	s.wmu.Unlock()
	s.dead.Do(func() { close(s.done) })
}

// adopt swaps the live CONNECT and AEAD key. Old readLoop returns without die().
func (s *l3Sess) adopt(conn net.Conn, key []byte) { s.adoptPort(conn, key, PortView{}) }
func (s *l3Sess) adoptPort(conn net.Conn, key []byte, v PortView) {
	s.wmu.Lock()
	_ = s.flushLocked()
	s.mu.Lock()
	old := s.conn
	s.conn = conn
	s.key = key
	s.werr = nil
	s.mu.Unlock()
	s.wmu.Unlock()
	go s.readPortLoop(conn, key, v)
	if old != nil && old != conn {
		_ = old.Close()
	}
}

// WriteIP implements l3Sink.
func (s *l3Sess) WriteIP(p []byte) error {
	if s == nil || len(p) < 20 {
		return nil
	}
	pkt := append([]byte(nil), p...)
	s.wmu.Lock()
	defer s.wmu.Unlock()
	select {
	case <-s.done:
		return io.ErrClosedPipe
	default:
	}
	if s.werr != nil {
		return s.werr
	}
	urgent := l3Urgent(pkt)
	if s.shape && s.flows.noteSend(pkt) {
		// The start of a flow (its SYN or first data) waits in the cork
		// and makes the message padded, even a SYN that would flush at once.
		urgent = false
		s.corkStart = true
	}
	if s.corkN+len(pkt)+3 > l3Cork && len(s.cork) > 0 {
		if err := s.flushLocked(); err != nil {
			return err
		}
	}
	s.cork = append(s.cork, pkt)
	s.corkN += len(pkt) + 3
	if urgent || s.corkN >= l3Cork {
		return s.flushLocked()
	}
	if s.timer == nil {
		wait := l3CorkWait
		if s.corkStart {
			wait = l3ShapeWait
		}
		s.timer = time.AfterFunc(wait, s.flushAsync)
	}
	return nil
}

// flushAsync is the cork timer: send what has gathered.
func (s *l3Sess) flushAsync() {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	s.timer = nil
	_ = s.flushLocked()
}

// flushLocked sends the cork batch; a send error sticks in werr so later
// writes fail fast. Caller holds wmu.
func (s *l3Sess) flushLocked() error {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if len(s.cork) == 0 {
		return s.werr
	}
	pkts := s.cork
	padded := s.corkStart
	s.cork = nil
	s.corkN = 0
	s.corkStart = false
	err := s.sendLocked(pkts, padded)
	if err != nil {
		s.werr = err
	}
	return err
}

// sendLocked seals pkts as one message (one packet, or a batch) and writes
// it on the current conn. padded makes it a type 0x02 message padded to a
// size bucket (shaping only).
func (s *l3Sess) sendLocked(pkts [][]byte, padded bool) error {
	var plain []byte
	var payload int
	for _, p := range pkts {
		payload += len(p)
	}
	l3StatPayload.Add(uint64(payload))
	switch {
	case padded:
		n := 3 + 2*len(pkts) + payload
		size := l3ShapeBucket(n)
		plain = wire.EncodeL3Padded(pkts, size)
		l3StatPaddedN.Add(1)
		l3StatPad.Add(uint64(size - n))
	case len(pkts) == 1:
		plain = wire.EncodeL3(wire.L3IP, pkts[0])
	default:
		plain = wire.EncodeL3Batch(pkts)
	}
	return s.sealWriteLocked(plain)
}

// sealWriteLocked seals one plaintext with the session key and writes it on
// the current conn. Caller holds wmu.
func (s *l3Sess) sealWriteLocked(plain []byte) error {
	s.mu.Lock()
	conn, key := s.conn, s.key
	s.mu.Unlock()
	if conn == nil || len(key) == 0 {
		return io.ErrClosedPipe
	}
	return writeSealed(conn, &s.rec, key, plain, nil)
}

// ReadIP waits for one inbound datagram.
func (s *l3Sess) ReadIP() ([]byte, error) {
	select {
	case <-s.done:
		return nil, io.EOF
	case p := <-s.in:
		return p, nil
	}
}

// l3Urgent: ICMP, UDP, TCP SYN/FIN/RST, ACK-only. Corked ACKs HOL-block
// inner TCP (peer send window drains; 1 MiB GET leftover ~176 KiB).
func l3Urgent(p []byte) bool {
	if len(p) < 20 {
		return false
	}
	switch p[9] {
	case 1, ipProtoUDP:
		return true
	case ipProtoTCP:
		ihl := int(p[0]&0x0f) * 4
		if ihl < 20 || len(p) < ihl+14 {
			return true
		}
		flags := p[ihl+13]
		if flags&(tcpSYN|tcpFIN|tcpRST) != 0 {
			return true
		}
		doff := int(p[ihl+12]>>4) * 4
		return flags&tcpACK != 0 && len(p) <= ihl+doff
	default:
		return false
	}
}

// l3BadOpen and l3BadSplit count l3 messages dropped whole: ones that did
// not decrypt, and ones whose packet list did not parse. Both should stay
// at zero; L3RecvErrors reports them for debugging lost packets.
var l3BadOpen, l3BadSplit atomic.Uint64

// L3RecvErrors returns how many l3 messages were dropped because they did
// not decrypt or did not parse.
func L3RecvErrors() (open, split uint64) { return l3BadOpen.Load(), l3BadSplit.Load() }

// l3Deliver splits one decrypted message into packets and emits each copy.
func l3Deliver(plain []byte, emit func([]byte)) {
	pkts, err := wire.SplitL3(plain)
	if err != nil {
		l3BadSplit.Add(1)
		return
	}
	if len(pkts) == 0 {
		return
	}
	for _, p := range pkts {
		if len(p) < 20 {
			continue
		}
		emit(append([]byte(nil), p...))
	}
}

// l3Handshake writes 0x02 and reads AEAD(Status). On error it closes conn.
// Return this connection’s Status so aliases cannot leak across sessions.
func l3Handshake(conn net.Conn, token []byte, offer wire.Cap, addr, sni string) ([]byte, wire.Status, error) {
	if l3ShapeAsk.Load() {
		offer |= wire.CapL3Shape
	}
	hello := newClientHello(offer | wire.CapL3)
	proof, nonce, sk, err := ecrypto.MakeAuth(token)
	if err != nil {
		conn.Close()
		return nil, wire.Status{}, err
	}
	auth := append(proof, hello.Encode()...)
	if err := writeMsg(conn, auth); err != nil {
		conn.Close()
		return nil, wire.Status{}, err
	}
	raw, err := readMsg(conn)
	if err != nil {
		conn.Close()
		return nil, wire.Status{}, afterProof(err)
	}
	key, plain, err := ecrypto.OpenHello(sk, nonce, raw, nil)
	if err != nil {
		conn.Close()
		return nil, wire.Status{}, err
	}
	st, err := wire.DecodeStatus(plain)
	if err != nil {
		conn.Close()
		return nil, wire.Status{}, err
	}
	if !st.Code.OK() {
		conn.Close()
		return nil, wire.Status{}, wire.Fail(st.Code, st.Program)
	}
	// A node that did not enable l3 still answers 0x02 on the h2 path and
	// then speaks mux. CapL3 is the only signal that the body is IP frames.
	if !st.Caps.Has(wire.CapL3) {
		conn.Close()
		return nil, wire.Status{}, fmt.Errorf("l3: node has no l3")
	}
	RememberVis(st)
	if addr == "" {
		addr = conn.RemoteAddr().String()
	}
	if err := adoptDecoy(addr, sni, st, true); err != nil {
		conn.Close()
		return nil, wire.Status{}, err
	}
	takeInner(wire.FrontL3, key, st)
	takeCC(st, nil)
	return key, st, nil
}

// startL3 writes 0x02, reads AEAD(Status), and pumps IP frames.
func startL3(ctx context.Context, conn net.Conn, token []byte, offer wire.Cap, addr, sni string) (*l3Sess, error) {
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	key, status, err := l3Handshake(conn, token, offer, addr, sni)
	if !stop() {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	s := &l3Sess{conn: conn, key: key, in: make(chan []byte, l3InCap), done: make(chan struct{})}
	if status.Caps.Has(wire.CapL3Shape) {
		s.enableShape()
	}
	go s.readPortLoop(conn, key, portView(status))
	return s, nil
}

// readLoop decrypts messages from conn into the inbound queue. Messages
// that fail to decrypt are skipped. When conn ends, the session dies only
// if conn is still the live one; after a Rebind the old loop just exits.
func (s *l3Sess) readLoop(conn net.Conn, key []byte) { s.readPortLoop(conn, key, PortView{}) }
func (s *l3Sess) readPortLoop(conn net.Conn, key []byte, v PortView) {
	defer func() {
		s.mu.Lock()
		replaced := s.conn != conn
		s.mu.Unlock()
		if !replaced {
			s.die()
		}
	}()
	for {
		raw, err := readMsg(conn)
		if err != nil {
			return
		}
		plain, err := ecrypto.Open(key, raw, nil)
		if err != nil {
			l3BadOpen.Add(1)
			continue
		}
		l3Deliver(plain, func(pkt []byte) {
			s.noteRecv(pkt)
			select {
			case s.in <- v.LocalPacket(pkt):
			case <-s.done:
			}
		})
		select {
		case <-s.done:
			return
		default:
		}
	}
}

// serveL3 authenticates (already done), writes AEAD(Status), and switches IP.
// This is the node side. Each packet from the client goes to
// Overlay.DeliverL3; packets for this client come back through link, which
// the overlay holds as this session's l3Sink. When the CONNECT ends, the
// lease is released. sock is the QUIC connection under HTTP/3, nil on TCP.
func serveL3(conn net.Conn, info NodeInfo, a ecrypto.Auth, sock any) {
	defer conn.Close()
	link := &l3Sess{conn: conn, key: a.Key, in: make(chan []byte, l3InCap), done: make(chan struct{})}
	defer func() {
		link.die()
		if o := NetSwitch(); o != nil {
			o.DetachL3(link)
		}
	}()
	st := info.Status("l3")
	finishStatusL3(&st, a.Token, a.Rest, link, conn.RemoteAddr())
	applyInner(&st, wire.FrontL3, a.Rest)
	applyCC(&st, wire.FrontL3, a.Rest, sock)
	if h, err := wire.DecodeHello(a.Rest); err == nil && h.Caps.Has(wire.CapL3Shape) {
		// Echo the experimental bit only to a client that asked (wire.CapL3Shape).
		st.Caps |= wire.CapL3Shape
		link.enableShape()
	}
	sealed, err := ecrypto.Seal(a.Key, st.Encode(), nil)
	if err != nil {
		return
	}
	commitInner(a.Key, st)
	if err := writeMsg(conn, ecrypto.WrapHello(a.EphN, sealed)); err != nil {
		return
	}
	if !st.Code.OK() {
		return
	}
	for {
		raw, err := readMsg(conn)
		if err != nil {
			return
		}
		plain, err := ecrypto.Open(a.Key, raw, nil)
		if err != nil {
			l3BadOpen.Add(1)
			continue
		}
		o := NetSwitch()
		l3Deliver(plain, func(pkt []byte) {
			link.noteRecv(pkt)
			if o != nil {
				o.DeliverL3(link, pkt)
			}
		})
	}
}

// Shaped reports whether the node agreed to l3 shaping on this session
// (experimental, see l3shape.go).
func (l *L3) Shaped() bool { return l != nil && l.inner != nil && l.inner.shape }
