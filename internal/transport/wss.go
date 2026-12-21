package transport

// WebSocket front: TLS, HTTP upgrade, then auth / AEAD(Status) / AEAD(mux).
//
// The client opens an ordinary WebSocket (HTTP/1.1 upgrade over TLS) and
// sends the 0x02 handshake plus Hello as the first binary message. The node
// answers with the Status sealed (AEAD-encrypted) under the session key;
// after that every binary message is one sealed batch of mux frames. Many
// CDNs pass WebSocket through, so this front also works behind a CDN.
//
// This file also holds the write pump shared by the stream fronts (ws,
// quic, h2, h3) and pullGate, which lets attached bulk lanes take over Pull.

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/a3app/loft/internal/config"
	ecrypto "github.com/a3app/loft/internal/crypto"
	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/internal/wire"
)

// WSS is the generic CDN profile (Cloudflare and anything that passes WebSocket).
type WSS struct {
	cfg     config.Outbound
	token   []byte
	sess    *mux.Session
	conn    *websocket.Conn
	raw     net.Conn
	tcp     *net.TCPConn
	key     []byte
	holdGen uint64
	done    chan struct{}
	dead    sync.Once
	mu      sync.Mutex
	closed  bool
	offer   wire.Cap
	lanes   *GET
	gate    pullGate
	stripe  int
	readGen atomic.Uint64
	warm    atomic.Pointer[wssWarm]
}

// wssWarm is a TCP+WS already upgraded, 0x02 not yet sent. Stripe kicks this
// at trunkStripePrefetch so rotateTrunk's steal is only Hello+Status.
type wssWarm struct {
	c    *websocket.Conn
	raw  net.Conn
	tcp  *net.TCPConn
	err  error
	done chan struct{}
}

// NewWSS builds a WebSocket client that has not yet dialed.
func NewWSS(token string, o config.Outbound) *WSS {
	sess, gen := takeClientHold(token)
	return &WSS{cfg: o, token: []byte(token), sess: sess, holdGen: gen, done: make(chan struct{})}
}

// Start dials WebSocket, writes auth, reads AEAD(Status), and starts mux loops.
func (w *WSS) Start(ctx context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.conn != nil {
		return nil
	}
	d, err := w.dialAuth(ctx)
	if err != nil {
		return err
	}
	RememberVis(d.st)
	w.sess.SetHold(d.st.Caps.Has(wire.CapHold))
	takeInner(wire.FrontWS, d.key, d.st)
	takeCC(d.st, nil)
	if err := adoptDecoy(d.addr, d.sni, d.st, strings.TrimSpace(w.cfg.CDN) == ""); err != nil {
		d.c.Close(websocket.StatusNormalClosure, "decoy")
		return err
	}
	AskLists(w.sess, d.st)
	if w.offer.Has(wire.CapRelay) {
		w.sess.SetRelay("trunk")
	}
	w.conn = d.c
	w.raw = d.raw
	w.tcp = d.tcp
	w.key = d.key
	w.lanes = startBulkLanes(ctx, wire.FrontWS, w.cfg, w.token, d.key, d.st, w.offer, w.sess, w.done, func(b *GET) {
		w.gate.handover()
		b.adoptLane(noopCloser{}, func(p []byte) error {
			return d.c.Write(context.Background(), websocket.MessageBinary, p)
		}, wire.FrontWS)
	}, func() { w.gate.resume() })
	go w.readLoop()
	go w.writeLoop()
	return nil
}

type wssDial struct {
	c    *websocket.Conn
	raw  net.Conn
	tcp  *net.TCPConn
	key  []byte
	st   wire.Status
	addr string
	sni  string
}

// dialWS is TLS + WebSocket upgrade. 0x02 is authWS, so stripe can prefetch
// the 5-tuple without stealing the server mux.
func (w *WSS) dialWS(ctx context.Context) (c *websocket.Conn, raw net.Conn, tcp *net.TCPConn, err error) {
	if testStripeLoopback {
		return w.dialWSStd(ctx)
	}
	u, err := parseURL(w.cfg.URL)
	if err != nil {
		return nil, nil, nil, err
	}
	addr, sni, insecure, err := resolveTLS(w.cfg)
	if err != nil {
		return nil, nil, nil, err
	}
	opts := &websocket.DialOptions{
		HTTPHeader: http.Header{
			"User-Agent": []string{chromeUA},
			"Origin":     []string{"https://" + sni},
		},
		CompressionMode: websocket.CompressionDisabled,
	}
	if u.Scheme == "wss" || u.Scheme == "https" {
		opts.HTTPClient = &http.Client{
			Transport: &http.Transport{
				ForceAttemptHTTP2: false,
				TLSClientConfig: &tls.Config{
					ServerName:         sni,
					InsecureSkipVerify: insecure,
					NextProtos:         []string{"http/1.1"},
				},
				DialTLSContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
					c, err := dialTLSALPNContext(ctx, addr, sni, w.cfg.Fingerprint, insecure, w.token, []string{"http/1.1"})
					if err != nil {
						return nil, err
					}
					raw = c
					tcp = tcpOf(c)
					if w.offer.Has(wire.CapRelay) {
						tuneTrunk(c)
					}
					return c, nil
				},
			},
		}
	}
	wsURL, err := wsDialURL(w.cfg.URL)
	if err != nil {
		return nil, nil, nil, err
	}
	if !isLocalUrl(wsURL) {
		return nil, nil, nil, fmt.Errorf("ws url")
	}
	c, _, err = websocket.Dial(ctx, wsURL, opts)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("wss dial: %w", err)
	}
	c.SetReadLimit(2 << 20)
	return c, raw, tcp, nil
}

// dialWSStd is httptest-safe TLS (no uTLS). Production stripe uses dialWS.
func (w *WSS) dialWSStd(ctx context.Context) (c *websocket.Conn, raw net.Conn, tcp *net.TCPConn, err error) {
	addr, sni, insecure, err := resolveTLS(w.cfg)
	if err != nil {
		return nil, nil, nil, err
	}
	wsURL, err := wsDialURL(w.cfg.URL)
	if err != nil {
		return nil, nil, nil, err
	}
	if !isLocalUrl(wsURL) {
		return nil, nil, nil, fmt.Errorf("ws url")
	}
	opts := &websocket.DialOptions{
		CompressionMode: websocket.CompressionDisabled,
		HTTPClient: &http.Client{
			Transport: &http.Transport{
				ForceAttemptHTTP2: false,
				TLSClientConfig: &tls.Config{
					ServerName:         sni,
					InsecureSkipVerify: insecure,
					NextProtos:         []string{"http/1.1"},
				},
				DialTLSContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
					d, err := (&net.Dialer{}).DialContext(ctx, "tcp4", addr)
					if err != nil {
						return nil, err
					}
					tcp = tcpOf(d)
					tc := tls.Client(d, &tls.Config{
						ServerName:         sni,
						InsecureSkipVerify: insecure,
						NextProtos:         []string{"http/1.1"},
					})
					if err := tc.HandshakeContext(ctx); err != nil {
						d.Close()
						return nil, err
					}
					raw = tc
					if w.offer.Has(wire.CapRelay) {
						tuneTrunk(tc)
					}
					return tc, nil
				},
			},
		},
	}
	c, _, err = websocket.Dial(ctx, wsURL, opts)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("wss dial: %w", err)
	}
	c.SetReadLimit(2 << 20)
	return c, raw, tcp, nil
}

func (w *WSS) authWS(ctx context.Context, c *websocket.Conn) (key []byte, st wire.Status, err error) {
	hello := newClientHello(w.offer)
	proof, nonce, sk, err := ecrypto.MakeAuth(w.token)
	if err != nil {
		c.Close(websocket.StatusInternalError, "auth")
		return nil, wire.Status{}, err
	}
	auth := append(proof, hello.Encode()...)
	if err := c.Write(ctx, websocket.MessageBinary, auth); err != nil {
		c.Close(websocket.StatusInternalError, "write")
		return nil, wire.Status{}, err
	}
	_, stRaw, err := c.Read(ctx)
	if err != nil {
		c.Close(websocket.StatusInternalError, "status")
		return nil, wire.Status{}, afterProof(err)
	}
	key, plain, err := ecrypto.OpenHello(sk, nonce, stRaw, nil)
	if err != nil {
		c.Close(websocket.StatusInternalError, "status")
		return nil, wire.Status{}, err
	}
	st, err = wire.DecodeStatus(plain)
	if err != nil {
		c.Close(websocket.StatusInternalError, "status")
		return nil, wire.Status{}, err
	}
	if !st.Code.OK() {
		c.Close(websocket.StatusInternalError, "status")
		return nil, wire.Status{}, wire.Fail(st.Code, st.Program)
	}
	return key, st, nil
}

func (w *WSS) dialAuth(ctx context.Context) (wssDial, error) {
	addr, sni, _, err := resolveTLS(w.cfg)
	if err != nil {
		return wssDial{}, err
	}
	c, raw, tcp, err := w.dialWS(ctx)
	if err != nil {
		return wssDial{}, err
	}
	key, st, err := w.authWS(ctx, c)
	if err != nil {
		return wssDial{}, err
	}
	return wssDial{c: c, raw: raw, tcp: tcp, key: key, st: st, addr: addr, sni: sni}, nil
}

// Session returns the live mux session.
func (w *WSS) Session() *mux.Session { return w.sess }

// Done is closed when the socket or mux dies.
func (w *WSS) Done() <-chan struct{} { return w.done }

// die closes Done once.
func (w *WSS) die() { w.dead.Do(func() { close(w.done) }) }

// Open starts the front if needed and opens a mux stream to target.
func (w *WSS) Open(target string) (net.Conn, error) {
	w.mu.Lock()
	need := w.conn == nil && !w.closed
	w.mu.Unlock()
	if need {
		if err := w.Start(context.Background()); err != nil {
			return nil, err
		}
	}
	return w.sess.Open(target)
}

// Park drops the WebSocket without Leave or mux.Close. Streams stay for gap_hold.
// gap_hold (Status gap_hold_ms) is how long the node keeps a parked mux.
func (w *WSS) Park() error {
	w.dropWarm()
	if w.lanes != nil {
		w.lanes.closeAttach()
	}
	w.mu.Lock()
	w.closed = true
	conn := w.conn
	tcp := w.tcp
	raw := w.raw
	w.conn = nil
	w.mu.Unlock()
	if w.holdGen != 0 {
		parkClient(w.sess, "", nil, 0)
	}
	w.die()
	if conn == nil {
		return nil
	}
	if tcp != nil && w.offer.Has(wire.CapRelay) {
		_ = tcp.SetLinger(1)
		_ = tcp.CloseWrite()
		// websocket.Close waits for a close frame; after CloseWrite the
		// peer is gone and that blocks until the process hits nofile
		// (~1k rotates). Close the TCP fd instead.
		go func() {
			time.Sleep(400 * time.Millisecond)
			_ = tcp.Close()
			if raw != nil {
				_ = raw.Close()
			}
		}()
		return nil
	}
	return conn.Close(websocket.StatusNormalClosure, "")
}

// Close sends CmdLeave and closes the WebSocket.
func (w *WSS) Close() error {
	w.dropWarm()
	if w.lanes != nil {
		w.lanes.closeAttach()
	}
	w.mu.Lock()
	w.closed = true
	conn := w.conn
	key := w.key
	w.mu.Unlock()
	if holdOwner(w.holdGen) && conn != nil && len(key) > 0 {
		if sealed, err := sealLeave(key, nil); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
			_ = conn.Write(ctx, websocket.MessageBinary, sealed)
			cancel()
		}
	}
	if releaseClientHold(w.holdGen) || w.holdGen == 0 {
		w.sess.Close()
	}
	w.die()
	if conn != nil {
		return conn.Close(websocket.StatusNormalClosure, "")
	}
	return nil
}

// readLoop decrypts binary messages and pushes them into mux.
func (w *WSS) readLoop() {
	gen := w.readGen.Load()
	ctx := context.Background()
	for {
		select {
		case <-w.done:
			return
		default:
		}
		if w.readGen.Load() != gen {
			return
		}
		w.mu.Lock()
		c := w.conn
		key := w.key
		w.mu.Unlock()
		if c == nil {
			if w.readGen.Load() != gen {
				return
			}
			w.die()
			return
		}
		_, data, err := c.Read(ctx)
		if err != nil {
			if w.readGen.Load() != gen {
				return
			}
			if w.sess.Holding() {
				w.die()
				return
			}
			w.sess.Close()
			w.die()
			return
		}
		plain, err := ecrypto.Open(key, data, nil)
		if err != nil {
			continue
		}
		ingestPlain(w.sess, plain)
	}
}

// wsPullBytes is one WebSocket binary message. 512 KiB HOL'd inner TCP ACKs
// and live download fell to ~7 Mbit while upload (no inner ACK wait) hit ~27.
// (HOL is head-of-line blocking: small inner TCP ACKs waited behind a big
// message, so the sender inside the tunnel slowed down.)
const wsPullBytes = 48 << 10

// trunkPullBytes is one WS message on a CapRelay trunk. standPull (48 KiB)
// plus hub 12 KiB Data dumped ~8–16 KiB TLS records into cwnd=10; the
// reverse path lost the burst and RTO never recovered. One hubChunk plus
// header stays under two MSS.
const trunkPullBytes = 2 << 10

// trunkStripeBytes is how much sealed uplink a CapRelay WSS may put on one
// TCP. msk1→us1 delivers ~32 KiB per 5-tuple then blackholes the rest
// (raw :9999: 8/16/24/32 KiB OK, 40 KiB+ never ACKed; 8×8 KiB sequential
// OK). Handshake is ~3–5 KiB before writeLoop; 8 KiB of mux stays under
// the wall. Supervise Parks and redials; us1 adoptServerMux keeps hub:*.
const trunkStripeBytes = 8 << 10

// trunkStripePrefetch starts the next 5-tuple while this one still writes.
// One trunk Pull is 2 KiB, so 4 KiB is two messages before the wall.
const trunkStripePrefetch = 4 << 10

// testStripeLoopback lets tests hit rotateTrunk on httptest (127.0.0.1).
// Production skips loopback: the 32 KiB 5-tuple wall is WAN-only.
var testStripeLoopback bool

// errTrunkRotate closes this WebSocket so Supervise Parks and dials a new
// 5-tuple. The mux (and hub streams) stay. The last batch was written and
// flushed: pumpGated must not Unpull it or hub:* bytes replay on the next
// TCP and the inner WS parser dies (RSV).
var errTrunkRotate = errors.New("trunk rotate")

// errTrunkFlush is a stripe rotate whose last batch may still be in flight.
// pumpGated Unpulls so the next 5-tuple resends.
var errTrunkFlush = errors.New("trunk rotate unflushed")

// wsPriBytes is a WS message that is only control/small Data so a loaded
// ping is not stuck behind 96 KiB of already-sealed bulk.
const wsPriBytes = 8 << 10

// wsPrefetch is sealed messages prepared while a Write is in flight.
// 6×96 KiB was ~2 s of loaded download latency at 8 Mbit (speedtest ↓2057 ms).
const wsPrefetch = 2

// wsWriteTO is how long one binary Write may block. A trunk in RTO backoff
// (88–120 s) otherwise pins writeLoop until the kernel gives up.
const wsWriteTO = 15 * time.Second

// trunkWriteTO is the TCP write deadline on a CapRelay stripe. The msk1→us1
// 5-tuple blackholes; without a deadline websocket.Write sits in sendmsg
// until RTO (minutes) and mux-up looks alive with Send-Q stuck.
const trunkWriteTO = 3 * time.Second

func wsPullMax(sess *mux.Session, pullWait time.Duration) (max int, wait time.Duration) {
	max, wait = standPull(), pullWait
	if sess != nil && sess.Relay() {
		if max > trunkPullBytes {
			max = trunkPullBytes
		}
		if sess.PriQueued() > 0 {
			wait = 0
		}
		return max, wait
	}
	if sess != nil && sess.PriQueued() > 0 {
		max = wsPriBytes
		wait = 0
	}
	return max, wait
}

func wsWrite(ctx context.Context, c *websocket.Conn, p []byte) error {
	if ctx == nil {
		ctx = context.Background()
	}
	wctx, cancel := context.WithTimeout(ctx, wsWriteTO)
	defer cancel()
	return c.Write(wctx, websocket.MessageBinary, p)
}

// writeLoop Pulls mux, seals, and writes binary messages. Empty batches are not sent.
// 4 ms = node pumpWS. 1 s wait HOL'd inner ACKs; 1 MiB GET leftover ~58 KiB.
func (w *WSS) writeLoop() {
	ctx := context.Background()
	var sc recScratch
	pumpWS(w.sess, 4*time.Millisecond, w.done, w.closedConn, func(frames []wire.Frame) ([]byte, error) {
		blob, _, err := sc.pack(w.key, nil, frames)
		return blob, err
	}, func(sealed []byte) error {
		// recScratch reuses the seal buffer on the next Pull. websocket
		// Write may pass a large payload through bufio to the conn.
		cp := append([]byte(nil), sealed...)
		if w.offer.Has(wire.CapRelay) && w.tcp != nil {
			_ = w.tcp.SetWriteDeadline(time.Now().Add(trunkWriteTO))
		}
		err := wsWrite(ctx, w.conn, cp)
		if w.tcp != nil {
			_ = w.tcp.SetWriteDeadline(time.Time{})
		}
		if err != nil {
			return err
		}
		if w.stripeOn() {
			w.stripe += len(cp)
			if w.stripe >= trunkStripePrefetch {
				w.kickWarm()
			}
			if w.stripe >= trunkStripeBytes {
				w.stripe = 0
				if err := w.rotateTrunk(); err != nil {
					return err
				}
			}
		}
		return nil
	}, &w.gate)
	w.die()
}

// pullGate hands Pull from the owner write loop to the lane dispatcher.
// handover blocks until the owner is outside Pull and write.
// The owner is the front that did the 0x02 handshake. When attached bulk
// lanes come up, they take over sending; the mux must have exactly one
// Puller or frames would leave out of order. resume gives Pull back.
type pullGate struct {
	mu    sync.Mutex
	pause atomic.Bool
}

func (g *pullGate) handover() {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.pause.Store(true)
	g.mu.Unlock()
}

func (g *pullGate) resume() {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.pause.Store(false)
	g.mu.Unlock()
}

// pumpWS prefetches a few sealed WS messages. Control/small Data is pulled
// into its own short message so a loaded ping is not stuck behind bulk.
// A non-nil gate runs pull and write on one goroutine under the gate lock
// so 0x04 can take the Puller without a second writer.
// 0x04 is attach: another front joining this session by its ticket. Despite
// the name, quic, h2 and h3 use this pump too.
//
// recScratch in the seal closure is only valid with a gate (pumpGated:
// seal, Write, next seal). Prefetch (gate == nil) holds sealed slices on
// `out` while the sealer runs ahead — those sites allocate per batch.
func pumpWS(sess *mux.Session, pullWait time.Duration, done <-chan struct{}, dead func() bool, seal func([]wire.Frame) ([]byte, error), write func([]byte) error, gate *pullGate) {
	if gate != nil {
		pumpGated(sess, pullWait, done, dead, seal, write, gate)
		return
	}
	out := make(chan []byte, wsPrefetch)
	go func() {
		defer close(out)
		for {
			if dead() {
				return
			}
			max, wait := wsPullMax(sess, pullWait)
			var frames []wire.Frame
			if DraftPaused() {
				frames = sess.PullPri(max, wait)
			} else {
				frames = sess.Pull(max, wait)
			}
			if dead() {
				return
			}
			if len(frames) == 0 {
				continue
			}
			sealed, err := seal(frames)
			if err != nil {
				continue
			}
			select {
			case out <- sealed:
			case <-done:
				return
			}
		}
	}()
	for sealed := range out {
		if err := write(sealed); err != nil {
			return
		}
	}
}

// pumpGated is pumpWS without the prefetch goroutine. The gate lock covers
// Pull and write, so handover waits out an in-flight batch and then owns Pull.
func pumpGated(sess *mux.Session, pullWait time.Duration, done <-chan struct{}, dead func() bool, seal func([]wire.Frame) ([]byte, error), write func([]byte) error, gate *pullGate) {
	var last time.Time
	var writes, nbytes int
	var maxGap time.Duration
	defer func() {
		if standTrace() && writes > 0 {
			log.Printf("stand pump writes=%d bytes=%d maxgap=%s", writes, nbytes, maxGap.Round(time.Millisecond))
		}
	}()
	for {
		if dead() {
			return
		}
		select {
		case <-done:
			return
		default:
		}
		gate.mu.Lock()
		if gate.pause.Load() {
			gate.mu.Unlock()
			select {
			case <-done:
				return
			case <-time.After(5 * time.Millisecond):
			}
			continue
		}
		max, wait := wsPullMax(sess, pullWait)
		var frames []wire.Frame
		if DraftPaused() {
			frames = sess.PullPri(max, wait)
		} else {
			frames = sess.Pull(max, wait)
		}
		if len(frames) > 0 {
			if sealed, err := seal(frames); err == nil {
				standWrote(len(sealed), &last, &writes, &nbytes, &maxGap)
				if err := write(sealed); err != nil {
					if !errors.Is(err, errTrunkRotate) {
						sess.Unpull(frames)
					}
					gate.mu.Unlock()
					return
				}
			}
		}
		gate.mu.Unlock()
	}
}

// closedConn reports whether Close has been called.
func (w *WSS) closedConn() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}

func (w *WSS) stripeOn() bool {
	return w.offer.Has(wire.CapRelay) && w.tcp != nil && (testStripeLoopback || !trunkRemoteLoopback(w.tcp))
}

func (w *WSS) kickWarm() {
	n := &wssWarm{done: make(chan struct{})}
	if !w.warm.CompareAndSwap(nil, n) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		c, raw, tcp, err := w.dialWS(ctx)
		cancel()
		n.c, n.raw, n.tcp, n.err = c, raw, tcp, err
		close(n.done)
	}()
}

func (w *WSS) dropWarm() {
	n := w.warm.Swap(nil)
	if n == nil {
		return
	}
	go func() {
		<-n.done
		if n.c != nil {
			_ = n.c.Close(websocket.StatusNormalClosure, "")
		}
		if n.tcp != nil {
			_ = n.tcp.Close()
		} else if n.raw != nil {
			_ = n.raw.Close()
		}
	}()
}

func (w *WSS) takeWarm(ctx context.Context) (*websocket.Conn, net.Conn, *net.TCPConn, error) {
	n := w.warm.Swap(nil)
	if n == nil {
		return w.dialWS(ctx)
	}
	select {
	case <-n.done:
	case <-ctx.Done():
		go func() {
			<-n.done
			if n.c != nil {
				_ = n.c.Close(websocket.StatusNormalClosure, "")
			}
		}()
		return nil, nil, nil, ctx.Err()
	}
	if n.err != nil || n.c == nil {
		return w.dialWS(ctx)
	}
	return n.c, n.raw, n.tcp, nil
}

func (w *WSS) pingFlush() bool {
	w.mu.Lock()
	c := w.conn
	tcp := w.tcp
	w.mu.Unlock()
	if c == nil {
		return false
	}
	if tcp != nil {
		_ = tcp.SetWriteDeadline(time.Now().Add(2 * time.Second))
	}
	pctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	err := c.Ping(pctx)
	cancel()
	if tcp != nil {
		_ = tcp.SetWriteDeadline(time.Time{})
	}
	if err != nil {
		log.Printf("loft-relay: trunk ping %v", err)
		return false
	}
	return true
}

func closeTrunkTCP(tcp *net.TCPConn, raw net.Conn, linger int) {
	if tcp != nil {
		_ = tcp.SetLinger(linger)
		if linger > 0 {
			_ = tcp.CloseWrite()
		}
		_ = tcp.Close()
	}
	if raw != nil {
		_ = raw.Close()
	}
}

// rotateTrunk is make-before-break: Ping-ACK the last batch, 0x02 on a
// fresh 5-tuple (steal on us1), swap conn under the same writeLoop, then
// RST/FIN the old TCP. Supervise never sees Done, so pipeHub keeps the
// mux and TUN TCP is not left with a 1–3 s blackhole every 8 KiB.
func (w *WSS) rotateTrunk() error {
	flushed := w.pingFlush()
	// Steal (0x02) EOFs the old WS. Bump before auth so the old readLoop
	// returns without die(); otherwise writeLoop sees Done and the mux stalls.
	w.readGen.Add(1)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	c, raw, tcp, err := w.takeWarm(ctx)
	if err == nil {
		var key []byte
		var st wire.Status
		key, st, err = w.authWS(ctx, c)
		if err == nil {
			RememberVis(st)
			w.sess.SetHold(st.Caps.Has(wire.CapHold))
			takeInner(wire.FrontWS, key, st)
			takeCC(st, nil)
			w.mu.Lock()
			oldC, oldTCP, oldRaw := w.conn, w.tcp, w.raw
			w.conn, w.raw, w.tcp, w.key = c, raw, tcp, key
			w.mu.Unlock()
			go w.readLoop()
			if oldC != nil {
				linger := 0
				if flushed {
					linger = 1
				}
				closeTrunkTCP(oldTCP, oldRaw, linger)
			}
			cancel()
			log.Printf("loft-relay: trunk swap hold=%v flushed=%v", w.sess != nil && w.sess.Holding(), flushed)
			return nil
		}
		if c != nil {
			_ = c.Close(websocket.StatusInternalError, "swap")
		}
		closeTrunkTCP(tcp, raw, 0)
	}
	cancel()
	log.Printf("loft-relay: trunk rotate hold=%v flushed=%v err=%v", w.sess != nil && w.sess.Holding(), flushed, err)
	w.mu.Lock()
	oldTCP, oldRaw := w.tcp, w.raw
	w.conn = nil
	w.mu.Unlock()
	if flushed {
		closeTrunkTCP(oldTCP, oldRaw, 1)
	} else {
		closeTrunkTCP(oldTCP, oldRaw, 0)
	}
	select {
	case <-w.done:
	case <-time.After(time.Second):
	}
	if flushed {
		return errTrunkRotate
	}
	return errTrunkFlush
}

// WSSServer is the origin for the WebSocket front.
type WSSServer struct {
	Token []byte
	Decoy []string
	Info  NodeInfo
	Seen  *ecrypto.Nonces
}

// ServeHTTP upgrades, authenticates message 1, writes AEAD(Status), and relays mux.
// Message 1 may instead be 0x04, which attaches this socket to a live
// session as an extra lane. A held mux of the same client is adopted, so
// streams survive a reconnect.
func (s *WSSServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
		OriginPatterns:     []string{"*"},
		CompressionMode:    websocket.CompressionDisabled,
	})
	if err != nil {
		return
	}
	defer c.Close(websocket.StatusNormalClosure, "")
	c.SetReadLimit(2 << 20)
	// Request context after Hijack is undefined (coder/websocket Accept).
	// Trunk (direct WSS) and hub both Upgrade; a canceled ctx closes the
	// websocket (AfterFunc) and the next inner Read sees RSV/unmasked.
	_, auth, err := c.Read(context.Background())
	if err != nil {
		return
	}
	if ecrypto.LooksLikeAttach(auth) {
		if viaHub(r.Context()) {
			return
		}
		live := context.Background()
		wrap := wsAttach{
			write: func(p []byte) error { return c.Write(live, websocket.MessageBinary, p) },
			read: func() ([]byte, error) {
				_, b, err := c.Read(live)
				return b, err
			},
			close: func() error { return c.Close(websocket.StatusNormalClosure, "") },
		}
		serveAttach(wrap, auth, wire.FrontWS, nil)
		return
	}
	if s.Seen == nil {
		s.Seen = ecrypto.NewNonces()
	}
	a, err := frontAuth(s.Token, auth, s.Seen)
	if err != nil || a.Replay {
		// No sealed reject: it would confirm loft to a prober. The protocol
		// requires a wrong key to look like an ordinary site's refusal.
		c.Close(websocket.StatusPolicyViolation, "no")
		return
	}
	ms, reused := adoptServerMux(a.Rest, a.Token)
	st := s.Info.Status("ws")
	if len(s.Info.Token) == 0 {
		st = withDecoy(netconf.DefaultSession().Status(wire.OK, "", "", "", 1280, 0), s.Decoy)
	}
	finishStatus(&st, a.Token, "ws", a.Rest, ms, remoteAddr(r.RemoteAddr))
	key := a.Key
	gate := &pullGate{}
	ss := bindTicket(ms, key, wire.FrontWS, func(b []byte) error {
		return c.Write(context.Background(), websocket.MessageBinary, b)
	}, gate)
	if ss != nil {
		st.Ticket = []byte(ss.id)
		defer ss.releaseTicket()
	}
	applyInner(&st, wire.FrontWS, a.Rest)
	if viaHub(r.Context()) {
		pinStatusFront(&st, wire.FrontWS)
	}
	sealed, err := ecrypto.Seal(key, st.Encode(), nil)
	if err != nil {
		return
	}
	commitInner(key, st)
	hello := ecrypto.WrapHello(a.EphN, sealed)
	if err := c.Write(context.Background(), websocket.MessageBinary, hello); err != nil {
		return
	}
	if !reused {
		go serveMux(ms)
		go serveDgrams(ms)
	}
	live, stop := context.WithCancel(context.Background())
	defer stop()
	pumpDone := make(chan struct{})
	setLive(ms, stop, pumpDone)
	front := ms.FrontGen()
	var pumps sync.WaitGroup
	pumps.Add(1)
	var sc recScratch
	go func() {
		defer close(pumpDone)
		defer pumps.Done()
		pumpWS(ms, 4*time.Millisecond, live.Done(), func() bool { return live.Err() != nil }, func(frames []wire.Frame) ([]byte, error) {
			blob, _, err := sc.pack(key, nil, frames)
			return blob, err
		}, func(sealed []byte) error {
			cp := append([]byte(nil), sealed...)
			return wsWrite(live, c, cp)
		}, gate)
	}()
	for {
		_, data, err := c.Read(live)
		if err != nil {
			stop()
			pumps.Wait()
			// A newer 0x02 already stole this mux (make-before-break
			// stripe, or a 0x02 that won the race with this Read).
			// SetPullOff here would freeze the new pump's Pull.
			if ms.FrontGen() != front {
				_ = ms.TakeStolen()
				return
			}
			ms.SetPullOff(true)
			dropServerMux(ms)
			return
		}
		if ms.FrontGen() != front {
			stop()
			pumps.Wait()
			_ = ms.TakeStolen()
			return
		}
		plain, err := ecrypto.Open(key, data, nil)
		if err != nil {
			continue
		}
		ingestPlain(ms, plain)
	}
}

// serveMux Accepts mux streams and proxies each one until the session ends.
func serveMux(ms *mux.Session) {
	ov := NetSwitch()
	defer func() {
		if ov != nil {
			ov.Detach(ms)
		}
	}()
	for {
		st, err := ms.Accept()
		if err != nil {
			return
		}
		go proxyStream(st)
	}
}
