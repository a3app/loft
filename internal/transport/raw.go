package transport

// Length-prefixed auth, AEAD(Status), and AEAD(mux) over a byte stream.
//
// h2 and h3 open one HTTP CONNECT stream and then treat it as a plain pipe.
// Both sides run the same exchange on it: the client writes 0x02 + Hello,
// the node answers with sealed Status, and from then on each message is one
// sealed batch of mux frames (see msg.go for the framing). The client half
// is rawSess/startRaw, the node half is serveRaw.

import (
	"context"
	"io"
	"net"
	"sync"
	"time"

	"github.com/quic-go/quic-go"

	"github.com/a3app/loft/internal/config"
	ecrypto "github.com/a3app/loft/internal/crypto"
	"github.com/a3app/loft/internal/memberlink"
	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/wire"
)

// rawSess runs mux over a bidirectional byte stream (h2 CONNECT, h3 CONNECT).
// holdGen identifies this session's claim on the client hold (the mux kept
// across reconnects); only the current holder may send Leave or close it.
// lanes is the extra fronts attached to this session with 0x04, if any.
// gate lets those lanes take over Pull from writeLoop.
type rawSess struct {
	conn    net.Conn
	sess    *mux.Session
	key     []byte
	holdGen uint64
	done    chan struct{}
	dead    sync.Once
	lanes   *GET
	gate    pullGate
}

// Session returns the live mux session.
func (r *rawSess) Session() *mux.Session { return r.sess }

// Done is closed when the stream or mux dies.
func (r *rawSess) Done() <-chan struct{} { return r.done }

// die closes Done once.
func (r *rawSess) die() { r.dead.Do(func() { close(r.done) }) }

// Open opens a mux stream to target.
func (r *rawSess) Open(target string) (net.Conn, error) {
	return r.sess.Open(target)
}

// Park drops the stream without Leave or mux.Close.
// The mux stays in the client hold, so the next session picks up the same
// streams, and the node keeps its side parked for the hold window.
func (r *rawSess) Park() error {
	if r.holdGen == 0 {
		return r.Close()
	}
	if r.lanes != nil {
		r.lanes.closeAttach()
	}
	parkClient(r.sess, "", nil, 0)
	r.die()
	if r.conn != nil {
		return r.conn.Close()
	}
	return nil
}

// Close sends CmdLeave, then closes mux and the stream.
func (r *rawSess) Close() error {
	if r.lanes != nil {
		r.lanes.closeAttach()
	}
	if holdOwner(r.holdGen) && r.conn != nil && len(r.key) > 0 {
		if sealed, err := sealLeave(r.key, nil); err == nil {
			_ = r.conn.SetWriteDeadline(time.Now().Add(800 * time.Millisecond))
			_ = writeMsg(r.conn, sealed)
			_ = r.conn.SetWriteDeadline(time.Time{})
		}
	}
	// Same as QUIC: a held mux stays parked so the next front keeps stream
	// ids. Closing it here aliased a fresh client stream onto a parked one.
	if r.holdGen != 0 && r.sess != nil && r.sess.Holding() {
		parkClient(r.sess, "", nil, 0)
	} else if releaseClientHold(r.holdGen) || r.holdGen == 0 {
		r.sess.Close()
	}
	r.die()
	if r.conn != nil {
		return r.conn.Close()
	}
	return nil
}

// startRaw writes auth, reads AEAD(Status), and starts mux loops.
// A clean close instead of Status is read as a refused key (afterProof).
// After Status it caches what the node said (overlay address, DNS, peers,
// decoy), reuses the held mux if one is parked, binds the inner cipher, and
// starts extra 0x04 lanes when the node offers a ticket.
func startRaw(ctx context.Context, conn net.Conn, token []byte, offer wire.Cap, addr, sni string, cfg config.Outbound, front string) (*rawSess, error) {
	// CONNECT streams need not implement SetDeadline. Interrupt only
	// startup I/O; after Status the mux owns the live stream.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	hello := newClientHello(offer)
	proof, nonce, sk, err := ecrypto.MakeAuth(token)
	if err != nil {
		conn.Close()
		return nil, err
	}
	auth := clientDeviceAuth(proof, hello)
	if err := writeMsg(conn, auth); err != nil {
		conn.Close()
		return nil, err
	}
	raw, err := readMsg(conn)
	if !stop() {
		return nil, ctx.Err()
	}
	if err != nil {
		conn.Close()
		return nil, afterProof(err)
	}
	key, plain, err := ecrypto.OpenHello(sk, nonce, raw, nil)
	if err != nil {
		conn.Close()
		return nil, err
	}
	st, err := wire.DecodeStatus(plain)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if !st.Code.OK() {
		conn.Close()
		return nil, wire.Fail(st.Code, st.Program)
	}
	RememberVis(st)
	if memberlink.IsMember(front) {
		return newMemberStream(conn, key, st, front), nil
	}
	if addr == "" {
		addr = conn.RemoteAddr().String()
	}
	if err := adoptDecoy(addr, sni, st, true); err != nil {
		conn.Close()
		return nil, err
	}
	sess, gen := takeClientHold(string(token))
	sess.SetHold(st.Caps.Has(wire.CapHold))
	AskLists(sess, st)
	takeInner(front, key, st)
	var under any
	if q, ok := conn.(interface{ quicConn() *quic.Conn }); ok {
		under = q.quicConn()
	}
	takeCC(st, under)
	s := &rawSess{conn: conn, sess: sess, key: key, holdGen: gen, done: make(chan struct{})}
	s.lanes = startBulkLanes(ctx, front, cfg, token, key, st, offer, sess, s.done, func(b *GET) {
		s.gate.handover()
		b.adoptLane(noopCloser{}, func(p []byte) error { return writeMsg(conn, p) }, front)
	}, func() { s.gate.resume() })
	go s.readLoop()
	go s.writeLoop()
	return s, nil
}

// readLoop decrypts length-prefixed batches and pushes them into mux.
// A batch that fails to open is skipped, not fatal. When the stream ends
// and the mux is held, the mux is left alive for the next session.
func (r *rawSess) readLoop() {
	for {
		raw, err := readMsg(r.conn)
		if err != nil {
			if r.sess.Holding() {
				r.die()
				return
			}
			r.sess.Close()
			r.die()
			return
		}
		plain, err := ecrypto.Open(r.key, raw, nil)
		if err != nil {
			continue
		}
		ingestPlain(r.sess, plain)
	}
}

// writeLoop Pulls mux, seals, and writes length-prefixed batches.
// recScratch is safe: gate is set, pumpGated seals then Writes on this goroutine.
func (r *rawSess) writeLoop() {
	var sc recScratch
	pumpWS(r.sess, time.Second, r.done, r.deadConn, func(frames []wire.Frame) ([]byte, error) {
		_, rec, err := sc.pack(r.key, nil, frames)
		return rec, err
	}, func(rec []byte) error {
		_, err := r.conn.Write(rec)
		return err
	}, &r.gate)
	r.die()
}

func (r *rawSess) deadConn() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

// pumpMux is the origin write path for h2/h3/quic: prefetch like WSS so
// seal overlaps the previous write instead of Pull(48KiB, 200ms) one-at-a-time.
func pumpMux(ms *mux.Session, conn io.Writer, key []byte, done <-chan struct{}, gate *pullGate) {
	var sc recScratch
	pumpWS(ms, 4*time.Millisecond, done, func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	}, func(frames []wire.Frame) ([]byte, error) {
		if gate == nil {
			raw, err := wire.EncodeBatch(frames)
			if err != nil {
				return nil, err
			}
			return ecrypto.Seal(key, raw, nil)
		}
		_, rec, err := sc.pack(key, nil, frames)
		return rec, err
	}, func(b []byte) error {
		if gate == nil {
			return writeMsg(conn, b)
		}
		_, err := conn.Write(b)
		return err
	}, gate)
}

// serveRaw authenticates, writes AEAD(Status), and relays mux on conn.
func serveRaw(conn net.Conn, info NodeInfo, seen *ecrypto.Nonces) {
	serveRawAs(conn, info, seen, wire.FrontH2, nil, false)
}

// serveRawAs is serveRaw tagged with the front that accepted conn (h2 or h3).
// The first message decides what this stream is: a 0x04 attach (join an
// existing session as an extra lane), an l3 session (raw IP packets), or a
// normal 0x02 handshake. A bad key or a replayed 0x02 just closes the
// stream, so the node says nothing to a prober. On success the node adopts
// a parked mux for the same member and instance if there is one, binds a
// ticket so other fronts can attach, and sends sealed Status. sock is the
// QUIC connection under an h3 CONNECT, nil on TCP. hub is true when this
// CONNECT arrived on a relay hub stream: Status lists only this front, and
// 0x04 is refused (protocol.md §4.4).
func serveRawAs(conn net.Conn, info NodeInfo, seen *ecrypto.Nonces, front string, sock any, hub bool) {
	defer conn.Close()
	raw, err := readMsg(conn)
	if err != nil {
		return
	}
	if front == "" {
		front = wire.FrontH2
	}
	if ecrypto.LooksLikeAttach(raw) {
		if hub {
			return
		}
		serveAttach(conn, raw, front, sock)
		return
	}
	if seen == nil {
		seen = ecrypto.NewNonces()
	}
	a, err := frontAuth(info.Token, raw, seen)
	if err != nil || a.Replay {
		return
	}
	h, _ := wire.DecodeHello(a.Rest)
	if h.Caps.Has(wire.CapL3) && info.Caps.Has(wire.CapL3) {
		serveL3(conn, info, a, sock)
		return
	}
	if !info.Caps.Has(wire.CapH2) && !info.Caps.Has(wire.CapH3) {
		return
	}
	ms, reused := adoptServerMux(a.Rest, a.Token)
	st := info.Status(front)
	finishStatus(&st, a.Token, front, a.Rest, ms, conn.RemoteAddr())
	key := a.Key
	gate := &pullGate{}
	ss := bindTicket(ms, key, front, func(b []byte) error { return writeMsg(conn, b) }, gate)
	if ss != nil {
		st.Ticket = []byte(ss.id)
		defer ss.releaseTicket()
	}
	applyInner(&st, front, a.Rest)
	applyCC(&st, front, a.Rest, sock)
	if ss != nil {
		ss.cc.Store(uint32(st.CC))
	}
	if hub {
		pinStatusFront(&st, front)
	}
	sealed, err := ecrypto.Seal(key, st.Encode(), nil)
	if err != nil {
		return
	}
	commitInner(key, st)
	if err := writeMsg(conn, ecrypto.WrapHello(a.EphN, sealed)); err != nil {
		return
	}
	if !reused {
		go serveMux(ms)
		go serveDgrams(ms)
	}
	done := make(chan struct{})
	defer close(done)
	go pumpMux(ms, conn, key, done, gate)
	for {
		raw, err := readMsg(conn)
		if err != nil {
			dropServerMux(ms)
			return
		}
		plain, err := ecrypto.Open(key, raw, nil)
		if err != nil {
			continue
		}
		ingestPlain(ms, plain)
	}
}
