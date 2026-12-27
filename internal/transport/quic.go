package transport

// QUIC mux front: first client-initiated bidi stream, length-prefixed like h2.
//
// A front is one way to carry the loft mux. This one is plain QUIC over UDP:
// the client opens one bidirectional stream and sends the 0x02 handshake
// plus Hello on it; the node answers with the sealed Status; then both sides
// exchange sealed batches of mux frames. Every message on the stream is a
// u32 length and a body (msg.go). QUIC handles loss and retransmission, so
// this front copes better than TCP on lossy links.

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/quic-go/quic-go"

	"github.com/a3app/loft/internal/config"
	ecrypto "github.com/a3app/loft/internal/crypto"
	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/protect"
	"github.com/a3app/loft/internal/wire"
)

// quicALPN is the QUIC TLS ALPN. Default h3 so the Initial is not a unique
// "loft" token. Raw mux still runs on the first bidi stream when the h3 HTTP
// front is off. Set server quic_alpn: loft only for old clients.
const quicALPN = "h3"

// quicSess is the QUIC TLS session cache.
var quicSess = tls.NewLRUClientSessionCache(64)

// dialQUIC dials addr with a UDP socket that goes through protect (Android).
// The Initial carries the loft mark (quicmark.go) so a decoy node routes it
// to loft: v3 when mask_pub for addr is known, else v2 under token.
func dialQUIC(ctx context.Context, addr string, token []byte, tc *tls.Config, qc *quic.Config) (*quic.Conn, error) {
	udpAddr, err := protect.ResolveUDP4(ctx, addr)
	if err != nil {
		return nil, err
	}
	random, scid, err := newQUICMark(token, CachedMaskPub(addr))
	if err != nil {
		return nil, err
	}
	pc, err := protect.ListenUDP4()
	if err != nil {
		return nil, err
	}
	// Wildcard UDP can leave the GET/TCP egress (VPN). Bind the same IPv4.
	if ua, ok := pc.LocalAddr().(*net.UDPAddr); ok && (ua.IP == nil || ua.IP.IsUnspecified()) {
		if ip := net.ParseIP(physicalAddr()); ip != nil && ip.To4() != nil {
			_ = pc.Close()
			pc, err = net.ListenUDP("udp4", &net.UDPAddr{IP: ip.To4()})
			if err != nil {
				return nil, err
			}
			protect.Apply(pc)
		}
	}
	tc = tc.Clone()
	tc.Rand = &markRand{first: random}
	tr := &quic.Transport{Conn: pc, ConnectionIDGenerator: &markCIDs{first: scid}}
	start := time.Now()
	conn, err := tr.Dial(ctx, udpAddr, tc, qc)
	protect.Trace("QUIC udp4 "+udpAddr.String(), start, err)
	if err != nil {
		_ = tr.Close()
		_ = pc.Close()
		return nil, err
	}
	go func() {
		<-conn.Context().Done()
		_ = tr.Close()
		_ = pc.Close()
	}()
	return conn, nil
}

// quicCfg is the shared client and server QUIC config.
// Receive windows match h2StreamWindow / h2ConnWindow: quic-go's 512 KiB
// initial at ~200 ms mux-rtt is ~20 Mbit ceiling before auto-tune, and a
// stuck CONNECT body credits ~64 KiB/RTT (~2.4 Mbit). Pin 4/8 MiB like h2.
func quicCfg() *quic.Config {
	return &quic.Config{
		EnableDatagrams:                true,
		Allow0RTT:                      true,
		KeepAlivePeriod:                15 * time.Second,
		MaxIdleTimeout:                 120 * time.Second,
		HandshakeIdleTimeout:           10 * time.Second,
		InitialStreamReceiveWindow:     uint64(h2StreamWindow),
		MaxStreamReceiveWindow:         uint64(h2StreamWindow),
		InitialConnectionReceiveWindow: uint64(h2ConnWindow),
		MaxConnectionReceiveWindow:     uint64(h2ConnWindow),
	}
}

// QUIC is the loss-tolerant front. Retransmit is QUIC's. Path change still
// Parks: one UDP 4-tuple, no CID migration onto a new socket.
// To park is to drop the connection but keep the mux and its streams alive
// for gap_hold_ms, so a reconnect picks them up (hold.go).
type QUIC struct {
	cfg     config.Outbound
	token   []byte
	sess    *mux.Session
	conn    *quic.Conn
	stream  *quic.Stream
	key     []byte
	holdGen uint64
	done    chan struct{}
	dead    sync.Once
	offer   wire.Cap
	lanes   *GET
	gate    pullGate
}

// NewQUIC builds a QUIC client that has not yet dialed.
// It takes the parked client mux when one is still held, so streams of a
// front that just dropped carry on here.
func NewQUIC(token string, o config.Outbound) *QUIC {
	sess, gen := takeClientHold(token)
	return &QUIC{cfg: o, token: []byte(token), sess: sess, holdGen: gen, done: make(chan struct{})}
}

// Session returns the live mux session.
func (q *QUIC) Session() *mux.Session { return q.sess }

// Done is closed when the stream or mux dies.
func (q *QUIC) Done() <-chan struct{} { return q.done }

// die closes Done once.
func (q *QUIC) die() { q.dead.Do(func() { close(q.done) }) }

// Start dials QUIC, writes auth on the first bidi stream, and starts mux loops.
// After Status it caches what the node told it (adoptDecoy) and, when the
// node issued a ticket, starts bulk lanes: extra fronts attached to the same
// mux with 0x04 (attach) to spread bulk data.
func (q *QUIC) Start(ctx context.Context) error {
	addr, sni, insecure, err := resolveTLS(q.cfg)
	if err != nil {
		return err
	}
	tc := &tls.Config{
		ServerName:         sni,
		InsecureSkipVerify: insecure,
		NextProtos:         []string{quicALPN},
		MinVersion:         tls.VersionTLS13,
		ClientSessionCache: quicSess,
	}
	conn, err := dialQUIC(ctx, addr, q.token, tc, quicCfg())
	if err != nil {
		return fmt.Errorf("quic dial: %w", err)
	}
	st, err := conn.OpenStreamSync(ctx)
	if err != nil {
		conn.CloseWithError(0, "stream")
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.CloseWithError(0, "cancel") })
	defer stop()
	hello := newClientHello(q.offer)
	proof, nonce, sk, err := ecrypto.MakeAuth(q.token)
	if err != nil {
		conn.CloseWithError(0, "auth")
		return err
	}
	auth := append(proof, hello.Encode()...)
	if err := writeMsg(st, auth); err != nil {
		conn.CloseWithError(0, "auth")
		return fmt.Errorf("quic mux: %w", err)
	}
	raw, err := readMsg(st)
	if !stop() {
		return ctx.Err()
	}
	if err != nil {
		conn.CloseWithError(0, "status")
		es := err.Error()
		if strings.Contains(es, "HEADERS") || strings.Contains(es, "0x105") {
			return fmt.Errorf("quic mux: node is HTTP/3 (use type h3)")
		}
		return afterProof(err)
	}
	key, plain, err := ecrypto.OpenHello(sk, nonce, raw, nil)
	if err != nil {
		conn.CloseWithError(0, "status")
		return err
	}
	status, err := wire.DecodeStatus(plain)
	if err != nil {
		conn.CloseWithError(0, "status")
		return err
	}
	if !status.Code.OK() {
		// The node already admitted this conn and is blocked in its read
		// loop. Leaving it open holds the member until idle timeout, so the
		// next front cannot take the session.
		conn.CloseWithError(0, "status")
		return wire.Fail(status.Code, status.Program)
	}
	RememberVis(status)
	q.sess.SetHold(status.Caps.Has(wire.CapHold))
	takeInner(wire.FrontQUIC, key, status)
	takeCC(status, conn)
	if err := adoptDecoy(addr, sni, status, true); err != nil {
		_ = conn.CloseWithError(0, "decoy")
		return err
	}
	AskLists(q.sess, status)
	q.conn, q.stream, q.key = conn, st, key
	noteQUICKEX(conn)
	q.lanes = startBulkLanes(ctx, wire.FrontQUIC, q.cfg, q.token, key, status, q.offer, q.sess, q.done, func(b *GET) {
		q.gate.handover()
		b.adoptLane(noopCloser{}, func(p []byte) error { return writeMsg(st, p) }, wire.FrontQUIC)
	}, func() { q.gate.resume() })
	go q.readLoop()
	go q.writeLoop()
	return nil
}

// noteQUICKEX records the TLS group quic-go actually negotiated.
// quic and h3 do not go through the mask stack, so without this the debug
// line stays "kex=-" after a successful UDP handshake.
func noteQUICKEX(conn *quic.Conn) {
	if conn == nil {
		return
	}
	id := uint16(conn.ConnectionState().TLS.CurveID)
	if id == 0 {
		noteKEX("tls")
		return
	}
	noteKEX(kexName(id))
}

// Open starts the front if needed and opens a mux stream to target.
func (q *QUIC) Open(target string) (net.Conn, error) {
	if q.stream == nil {
		if err := q.Start(context.Background()); err != nil {
			return nil, err
		}
	}
	return q.sess.Open(target)
}

// Park drops QUIC without Leave or mux.Close.
// Leave (CmdLeave) is the frame that tells the node to end the session; a
// park skips it so the node holds the mux for a reconnect.
func (q *QUIC) Park() error {
	if q.lanes != nil {
		q.lanes.closeAttach()
	}
	parkClient(q.sess, "", nil, 0)
	q.die()
	if q.conn != nil {
		return q.conn.CloseWithError(0, "")
	}
	return nil
}

// Close sends CmdLeave and closes the QUIC connection.
// Leave is sent only while this front still owns the client hold; a newer
// front may already be using the same mux.
func (q *QUIC) Close() error {
	if q.lanes != nil {
		q.lanes.closeAttach()
	}
	if holdOwner(q.holdGen) && q.stream != nil && len(q.key) > 0 {
		if sealed, err := sealLeave(q.key, nil); err == nil {
			_ = q.stream.SetWriteDeadline(time.Now().Add(800 * time.Millisecond))
			_ = writeMsg(q.stream, sealed)
		}
	}
	// Hold keeps this mux. The server parks it when the QUIC conn drops
	// (Leave is often lost). Closing the client mux here made the next
	// front start stream ids at 1 and read the parked server stream.
	if q.holdGen != 0 && q.sess != nil && q.sess.Holding() {
		parkClient(q.sess, "", nil, 0)
	} else if releaseClientHold(q.holdGen) || q.holdGen == 0 {
		q.sess.Close()
	}
	q.die()
	if q.conn != nil {
		return q.conn.CloseWithError(0, "bye")
	}
	return nil
}

// readLoop decrypts length-prefixed batches and pushes them into mux.
func (q *QUIC) readLoop() {
	for {
		raw, err := readMsg(q.stream)
		if err != nil {
			if q.sess.Holding() {
				q.die()
				return
			}
			q.sess.Close()
			q.die()
			return
		}
		plain, err := ecrypto.Open(q.key, raw, nil)
		if err != nil {
			continue
		}
		ingestPlain(q.sess, plain)
	}
}

// writeLoop Pulls mux, seals, and writes length-prefixed batches.
// Pull takes the frames ready to send; only one writer (the Puller) may do
// that at a time. The gate lets bulk lanes take over Pull (wss.go).
func (q *QUIC) writeLoop() {
	var sc recScratch
	pumpWS(q.sess, time.Second, q.done, q.deadConn, func(frames []wire.Frame) ([]byte, error) {
		_, rec, err := sc.pack(q.key, nil, frames)
		return rec, err
	}, func(rec []byte) error {
		_, err := q.stream.Write(rec)
		return err
	}, &q.gate)
	q.die()
}

// deadConn reports whether Done is closed.
func (q *QUIC) deadConn() bool {
	select {
	case <-q.done:
		return true
	default:
		return false
	}
}

// ListenQUIC serves the quic front on UDP (ALPN h3). Prefer ListenUDP when h3 CONNECT is also on.
func ListenQUIC(addr, certFile, keyFile, token string, decoy []string) error {
	info := NodeInfo{Token: []byte(token), Decoy: decoy, Caps: wire.NodeCaps}
	return ListenUDP(addr, certFile, keyFile, info, []string{wire.FrontQUIC})
}

// serveQUIC authenticates the first bidi stream and relays mux on it.
func serveQUIC(c *quic.Conn, seen *ecrypto.Nonces, info NodeInfo) {
	st, err := c.AcceptStream(c.Context())
	if err != nil {
		c.CloseWithError(0, "")
		return
	}
	serveQUICStream(c, st, seen, info)
}

// serveQUICStream is serveQUIC on an already accepted first stream.
//
// The first message is either 0x04 (attach this stream to a live session)
// or 0x02 (a new handshake). A bad or replayed 0x02 just closes the
// connection. Otherwise the node adopts a parked mux for this client if
// there is one, sends the sealed Status with a ticket, and relays mux
// frames until the stream fails; then the mux is dropped (or parked, when
// hold is on).
func serveQUICStream(c *quic.Conn, st *quic.Stream, seen *ecrypto.Nonces, info NodeInfo) {
	defer c.CloseWithError(0, "")
	ctx := c.Context()
	raw, err := readMsg(st)
	if err != nil {
		return
	}
	if ecrypto.LooksLikeAttach(raw) {
		serveAttach(st, raw, wire.FrontQUIC, c)
		return
	}
	a, err := frontAuth(info.Token, raw, seen)
	if err != nil || a.Replay {
		return
	}
	ms, reused := adoptServerMux(a.Rest, a.Token)
	status := info.Status("quic")
	finishStatus(&status, a.Token, "quic", a.Rest, ms, c.RemoteAddr())
	key := a.Key
	gate := &pullGate{}
	ss := bindTicket(ms, key, wire.FrontQUIC, func(b []byte) error { return writeMsg(st, b) }, gate)
	if ss != nil {
		status.Ticket = []byte(ss.id)
		defer ss.releaseTicket()
	}
	applyInner(&status, wire.FrontQUIC, a.Rest)
	applyCC(&status, wire.FrontQUIC, a.Rest, c)
	if ss != nil {
		ss.cc.Store(uint32(status.CC))
	}
	sealed, err := ecrypto.Seal(key, status.Encode(), nil)
	if err != nil {
		return
	}
	commitInner(key, status)
	if err := writeMsg(st, ecrypto.WrapHello(a.EphN, sealed)); err != nil {
		return
	}
	if !reused {
		go serveMux(ms)
		go serveDgrams(ms)
	}
	go pumpMux(ms, st, key, ctx.Done(), gate)
	for {
		raw, err := readMsg(st)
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
