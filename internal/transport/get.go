package transport

// GET + header-uplink front. Inflight, exclusive Puller, and pad hold are here.
//
// The GET front exists because many CDNs and proxies forward only plain GET
// requests. Everything rides those:
//   - Each request is GET {base}{path}/{sid}/{seq}{ext}, for example
//     .../{sid}/17.js, so it looks like a static file fetch. sid is the
//     session id, seq counts requests 1, 2, 3, ...
//   - Uplink (client to node) is a sealed batch of mux frames in the Cookie
//     header "session=". The very first request carries 0x02 + Hello there.
//   - Downlink (node to client) is the sealed response body.
//   - With nothing to send, the client still sends small Pad requests so the
//     node always has an open request to answer with downlink.
//
// The client keeps several GETs in flight ("inflight"). They can finish in
// any order, so both sides reorder by seq before touching the mux: a frame
// applied out of order would corrupt the byte streams inside it (apps then
// see TLS errors). mux.Pull is still one-at-a-time, in seq order (the
// Puller). Up to pullWin in-order seqs wait for that turn so that many
// bodies can sit on the origin pool while one Pull fills. The client
// AIMDs pad inflight in [padFloor, pad_max]; the node wait window is the
// ceiling. Each response starts with a Report frame that says up to which
// seq the node has applied uplink. Lost requests are retried on the same
// seq with only their resin frames (those that must arrive); draft frames
// (non-DNS datagrams and Pad) are not resent.

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/a3app/loft/internal/cdn"
	"github.com/a3app/loft/internal/config"
	ecrypto "github.com/a3app/loft/internal/crypto"
	"github.com/a3app/loft/internal/metrics"
	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/internal/wire"
)

// GET is the GET + header-uplink transport. Any CDN/proxy that only
// forwards GET can sit in front; which vendor is node config, not protocol.
// It is the client side. It also serves as the lane host for 0x04 attach
// (see attach_client.go), even when the session owner is another front.
//
// sid is the session id in the URL and seq the last seq handed out.
// nextSeq is the next downlink seq to apply; held keeps bodies that arrived
// early until the gap before them fills. busy means the last applied
// downlink carried real traffic, upBusy the same for uplink; both keep the
// pump filling inflight.
type GET struct {
	prof         cdn.Profile
	cfg          config.Outbound
	token        []byte
	client       *http.Client
	clients      []*http.Client
	born         []time.Time
	drain        []getH2Drain
	h2MaxAge     time.Duration // 0 = keep HTTP/2 until error
	poolMu       sync.Mutex
	rr           uint32               // poolMu, tie breaker across HTTP/2 clients
	uploads      map[*http.Client]int // poolMu, unfinished bulk GETs by client
	base         string
	path         string
	host         string
	sess         *mux.Session
	holdGen      uint64
	key          []byte // key and sid are immutable once the workers start
	sid          string
	sidLost      atomic.Bool
	seq          atomic.Uint64
	started      atomic.Bool
	stop         context.CancelFunc
	pumpStopped  chan struct{} // pump no longer consumes the shared mux
	done         chan struct{}
	dead         sync.Once
	mu           sync.Mutex
	pushMu       sync.Mutex
	offer        wire.Cap
	nextSeq      uint64
	held         map[uint64][]wire.Frame
	keepAlive    time.Duration
	busy         atomic.Bool
	upBusy       atomic.Bool
	catch        atomic.Int32 // extra pad GETs after useful up/down
	lastLive     atomic.Int64 // unix nano of last useful up/down
	caps         wire.Cap
	connUp       atomic.Uint64
	connDown     atomic.Uint64
	trips        getTrips
	lastDrop     atomic.Int64
	budget       atomic.Int32  // live header budget; 413 halves it, floor 1024
	miss         atomic.Int32  // first 404 of a quiet period gates Tune404
	lastOK       atomic.Int64  // unix nano of the last GET that returned a body
	calmUntil    atomic.Int64  // unix nano; H2 ENHANCE_YOUR_CALM shared backoff
	liveInflight atomic.Int32  // node Tune / Status; pump caps outstanding
	liveGetDown  atomic.Uint32 // Status get_down; 0 = 256 KiB default
	livePadMax   atomic.Uint32 // Status/Tune pad_max ceiling; live count is pad.live()
	pad          padAIMD
	note         atomic.Uint32 // packed CmdTune to send once on next GET
	liveH2       atomic.Int32  // HTTP/2 connections; node Status/Tune
	uplinkEnc    atomic.Int32  // wire.UplinkBase64 or UplinkCookie85
	applied      atomic.Uint64 // CmdReport applied-through GET seq
	ticket       []byte
	fronts       []wire.FrontEP
	// ownerFront is set when this GET value is only the lane host for a
	// ws/h2/quic/h3 session (not an HTTP GET). Empty on a real GET: the CDN
	// socket is not a bulk lane.
	ownerFront   string
	cc           byte // congestion control Status chose; QUIC lanes follow it
	ownerArm     func(*GET)
	ownerDown    func()
	ownerOnce    atomic.Bool
	attachLive   atomic.Bool
	attachMu     sync.Mutex
	attach       io.Closer
	lanes        []*attachLane
	nextLane     atomic.Int64
	holdDispatch atomic.Bool
	dispatchOn   atomic.Bool
	attaching    atomic.Bool
	attachOff    atomic.Bool
	dropToGET    atomic.Bool
	attachWG     sync.WaitGroup
}

// getTrips is per-GET HTTP timing: pad vs bulk body vs fat Cookie uplink.
// Used to split CDN delay (edge TTFB) from origin body and header budget.
type getTrips struct {
	errN      atomic.Int64
	pad       tripBucket
	bulk      tripBucket
	up        tripBucket
	maxTTFBNs atomic.Int64
}

type tripBucket struct {
	n, ttfbNs, totalNs, bytes atomic.Int64
}

func (b *tripBucket) add(ttfb, total time.Duration, n int) {
	b.n.Add(1)
	b.ttfbNs.Add(ttfb.Nanoseconds())
	b.totalNs.Add(total.Nanoseconds())
	b.bytes.Add(int64(n))
}

// TripSummary is pad/bulk/up HTTP timing for CDN vs direct GET debug.
func (g *GET) TripSummary() string {
	if g == nil {
		return ""
	}
	n := g.trips.pad.n.Load() + g.trips.bulk.n.Load() + g.trips.up.n.Load()
	if n == 0 && g.trips.errN.Load() == 0 {
		return "get trips=0"
	}
	avg := func(b *tripBucket) (ttfb, total, kb float64) {
		c := b.n.Load()
		if c == 0 {
			return 0, 0, 0
		}
		ttfb = float64(b.ttfbNs.Load()) / float64(c) / 1e6
		total = float64(b.totalNs.Load()) / float64(c) / 1e6
		kb = float64(b.bytes.Load()) / float64(c) / 1024
		return
	}
	pT, pTot, _ := avg(&g.trips.pad)
	bT, bTot, bKB := avg(&g.trips.bulk)
	uT, uTot, uKB := avg(&g.trips.up)
	return fmt.Sprintf(
		"get trips=%d err=%d max_ttfb=%.0fms | pad n=%d ttfb=%.0fms total=%.0fms | bulk n=%d ttfb=%.0fms total=%.0fms body=%.1fKiB | up n=%d ttfb=%.0fms total=%.0fms hdr=%.1fKiB",
		n, g.trips.errN.Load(), float64(g.trips.maxTTFBNs.Load())/1e6,
		g.trips.pad.n.Load(), pT, pTot,
		g.trips.bulk.n.Load(), bT, bTot, bKB,
		g.trips.up.n.Load(), uT, uTot, uKB,
	)
}

// noteTrip files one GET's timing: as "up" when the Cookie carried at least
// 2 KiB, as "bulk" when the body was at least 8 KiB, else as "pad".
func (g *GET) noteTrip(ttfb, total time.Duration, up, down int, err error) {
	if err != nil {
		g.trips.errN.Add(1)
		return
	}
	for {
		cur := g.trips.maxTTFBNs.Load()
		if ttfb.Nanoseconds() <= cur || g.trips.maxTTFBNs.CompareAndSwap(cur, ttfb.Nanoseconds()) {
			break
		}
	}
	switch {
	case up >= 2048:
		g.trips.up.add(ttfb, total, up)
	case down >= 8192:
		g.trips.bulk.add(ttfb, total, down)
	default:
		g.trips.pad.add(ttfb, total, down)
	}
}

func (g *GET) observeDownlink(ttfb time.Duration, frames []wire.Frame) {
	// Only authenticated Data indicates download demand. Pads, Reports and
	// queued client writes say nothing about the server's backlog.
	// Use fill ratio so a small burst does not double the pad traffic.
	capBytes := int(wire.ClampGetDown(int(g.liveGetDown.Load())))
	g.pad.trip(time.Now(), ttfb, muxDataBytes(frames) >= capBytes/2)
}

// NewGET builds a GET client from o. Handshake runs in Start.
// Unset path, header budget and inflight come from the CDN profile. If a
// GET session is parked from before a drop (client hold), its sid, key and
// seq are reused, so Start can continue it without a new 0x02.
func NewGET(token string, o config.Outbound) (*GET, error) {
	prof, err := cdn.Lookup(o.CDN)
	if err != nil {
		return nil, err
	}
	if prof.Front == "ws" {
		return nil, fmt.Errorf("cdn profile %q is ws, use type ws", prof.Name)
	}
	if o.Path == "" {
		o.Path = prof.Path
	}
	if o.HeaderBudget <= 0 {
		o.HeaderBudget = prof.HeaderBudget
	}
	if o.Inflight <= 0 {
		o.Inflight = prof.Inflight
	}
	o.Inflight = min(o.Inflight, wire.PlainGETMax)
	if strings.TrimSpace(o.CDN) != "" && prof.Inflight > 0 {
		o.Inflight = min(o.Inflight, prof.Inflight)
	}
	cl, err := httpClient(o, token)
	if err != nil {
		return nil, err
	}
	u, err := parseURL(o.URL)
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(o.URL, "/")
	sess, gen := takeClientHold(token)
	g := &GET{
		prof:     prof,
		cfg:      o,
		token:    []byte(token),
		client:   cl,
		clients:  []*http.Client{cl},
		born:     []time.Time{time.Now()},
		h2MaxAge: parseH2MaxAge(o.H2MaxAgeMS),
		base:     base,
		path:     strings.TrimRight(o.Path, "/"),
		host:     u.Host,
		sess:     sess,
		holdGen:  gen,
		done:     make(chan struct{}),
		held:     map[uint64][]wire.Frame{},
	}
	if sid, key, seq := clientHoldGET(); sid != "" {
		g.sid = sid
		g.key = key
		g.seq.Store(seq)
	}
	if o.HeaderBudget > 0 {
		g.budget.Store(int32(o.HeaderBudget))
	}
	if o.Inflight > 0 {
		g.liveInflight.Store(int32(o.Inflight))
	}
	g.liveH2.Store(1)
	g.pad.init()
	return g, nil
}

// Start sends the first GET (0x02 Cookie, client-chosen sid) and starts the inflight pump.
// With a parked sid and key it skips the handshake and just restarts the
// pump. Otherwise it reads Status from the first response body: a 404
// there means the node refused the key. Status sets keepalive, the edge
// preset, the Cookie encoding, how many HTTP/2 connections to use, and the
// ticket and fronts that attach needs.
func (g *GET) Start(ctx context.Context) (err error) {
	g.mu.Lock()
	if g.started.Load() {
		g.mu.Unlock()
		return nil
	}
	// Status OK admits the member before the pump starts. A later Start
	// error (mux=false without CapConnect, adoptDecoy) must CmdLeave or
	// the next front waits idle_ms. sendLeave uses roundTrip; pushOrdered
	// takes g.mu, so Leave runs after Unlock. closeIdleFront then drops
	// the h2 pool that would otherwise keep the node session.
	defer func() {
		leave := err != nil && !g.started.Load() && len(g.key) > 0 && g.sid != "" && g.sid != "new"
		drop := !g.started.Load()
		g.mu.Unlock()
		if leave {
			g.sendLeave()
		}
		if drop {
			g.closeIdleFront()
		}
	}()
	if g.sid != "" && g.sid != "new" && len(g.key) > 0 {
		if g.keepAlive <= 0 {
			g.keepAlive = 15 * time.Second
		}
		loopCtx, stop := context.WithCancel(context.Background())
		g.stop = stop
		g.nextSeq = g.seq.Load() + 1
		g.started.Store(true)
		n := g.cfg.Inflight
		if n < 1 {
			n = 1
		}
		if v := int(g.liveInflight.Load()); v > n {
			n = v
		}
		if g.liveInflight.Load() <= 0 {
			g.liveInflight.Store(int32(n))
		}
		g.noteFrontOK()
		g.pumpStopped = make(chan struct{})
		go g.pump(loopCtx, n)
		return nil
	}
	hello := newClientHello(g.offer)
	proof, nonce, sk, err := ecrypto.MakeAuth(g.token)
	if err != nil {
		return err
	}
	auth := append(proof, hello.Encode()...)
	g.sid = ecrypto.RandomID()
	// A broken TCP path can affect consecutive dials. Allow two short,
	// cancellable backoffs. The origin caches the initial Status, so keep
	// both the original Hello and its seq even if only the response was lost.
	body, _, seq, err := g.roundTripAt(ctx, auth, nil, 0)
	for _, wait := range []time.Duration{100 * time.Millisecond, 300 * time.Millisecond} {
		if err == nil || !(errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || tlsRecordFailure(err)) {
			break
		}
		if !g.sleepCtx(ctx, wait) {
			return ctx.Err()
		}
		g.closeIdleFront()
		body, _, _, err = g.roundTripAt(ctx, auth, nil, seq)
	}
	if err != nil {
		if status404(err) {
			return refused()
		}
		return fmt.Errorf("get handshake: %w", err)
	}
	if g.sid == "" || g.sid == "new" {
		return fmt.Errorf("get handshake: empty session")
	}
	key, plain, err := ecrypto.OpenHello(sk, nonce, body, []byte(g.sid))
	if err != nil {
		return fmt.Errorf("get handshake: status: %w", err)
	}
	g.key = key
	st, err := wire.DecodeStatus(plain)
	if err != nil {
		return fmt.Errorf("get handshake: status: %w", err)
	}
	if !st.Code.OK() {
		return wire.Fail(st.Code, st.Program)
	}
	RememberVis(st)
	takeInner(wire.FrontGET, key, st)
	takeCC(st, nil)
	g.caps = st.Caps
	g.ticket = append([]byte(nil), st.Ticket...)
	g.fronts = append([]wire.FrontEP(nil), st.Fronts...)
	g.sess.SetHold(st.Caps.Has(wire.CapHold))
	if !g.cfg.UseMux() && !st.Caps.Has(wire.CapConnect) {
		return fmt.Errorf("node requires mux")
	}
	ka := time.Duration(st.KeepaliveMS) * time.Millisecond
	if ka <= 0 {
		ka = 15 * time.Second
	}
	g.keepAlive = ka
	// edge raises the pump to the node preset. header_budget and inflight
	// then only lower it. CmdTune on a later GET is authoritative.
	g.applyStatusEdge(st)
	if st.UplinkEnc == wire.UplinkCookie85 {
		g.uplinkEnc.Store(int32(wire.UplinkCookie85))
	}
	if st.H2Conns > 1 {
		n := int(st.H2Conns)
		if n > 4 {
			n = 4
		}
		g.liveH2.Store(int32(n))
	}
	if addr, sni, _, err := resolveTLS(g.cfg); err == nil {
		if err := adoptDecoy(addr, sni, st, strings.TrimSpace(g.cfg.CDN) == ""); err != nil {
			return err
		}
	}
	AskLists(g.sess, st)
	loopCtx, stop := context.WithCancel(context.Background())
	g.stop = stop
	g.nextSeq = g.seq.Load() + 1
	g.started.Store(true)
	n := g.cfg.Inflight
	if n < 1 {
		n = 1
	}
	if v := int(g.liveInflight.Load()); v > n {
		n = v
	}
	if g.liveInflight.Load() <= 0 {
		g.liveInflight.Store(int32(n))
	}
	g.noteFrontOK()
	g.pumpStopped = make(chan struct{})
	go g.pump(loopCtx, n)
	return nil
}

// applyStatusEdge runs after the handshake GET and before the pump.
// tight sets the preset, including a higher inflight. Status numbers only lower it.
func (g *GET) applyStatusEdge(st wire.Status) {
	if st.Edge == wire.EdgeTight {
		budget := min(g.headerLimit(), int(wire.EdgeTightBudget))
		g.budget.Store(int32(budget))
		g.liveInflight.Store(int32(wire.EdgeTightInflight))
		g.cfg.HeaderBudget = budget
		g.cfg.Inflight = int(wire.EdgeTightInflight)
		g.prof.TripTimeout = wire.EdgeTightTrip
	}
	if st.HeaderBudget > 0 {
		cur := g.budget.Load()
		if cur <= 0 || int32(st.HeaderBudget) < cur {
			g.budget.Store(int32(st.HeaderBudget))
			g.cfg.HeaderBudget = int(st.HeaderBudget)
		}
	}
	if st.Inflight > 0 {
		cur := g.liveInflight.Load()
		if cur <= 0 || int32(st.Inflight) < cur {
			g.liveInflight.Store(int32(st.Inflight))
			g.cfg.Inflight = int(st.Inflight)
		}
	}
	if st.GetDown > 0 {
		g.liveGetDown.Store(st.GetDown)
	}
	if st.PadMax > 0 {
		n := wire.ClampPadMax(int(st.PadMax))
		g.livePadMax.Store(uint32(n))
		g.pad.setCeil(n)
	}
}

// Session returns the live mux session.
func (g *GET) Session() *mux.Session { return g.sess }

// ConnBytes returns spliced CONNECT bytes when mux is off.
func (g *GET) ConnBytes() (uint64, uint64) {
	return g.connUp.Load(), g.connDown.Load()
}

// Done is closed when the pump dies or held seqs overflow.
func (g *GET) Done() <-chan struct{} { return g.done }

// Open starts the front if needed. Mux off uses HTTP CONNECT splice.
func (g *GET) Open(target string) (net.Conn, error) {
	if !g.started.Load() {
		if err := g.Start(context.Background()); err != nil {
			return nil, err
		}
	}
	if !g.cfg.UseMux() {
		return g.openConnect(target)
	}
	return g.sess.Open(target)
}

// die closes Done once.
func (g *GET) die() {
	g.dead.Do(func() { close(g.done) })
	g.closeAttach()
}

// lanesCarry is true when 0x04 lanes Pull the mux. A GET pad failure must
// not die(): that closeAttach's the lanes and mux Open hangs (direct GET
// after attach ws on the same origin).
func (g *GET) lanesCarry() bool { return g != nil && g.attachLive.Load() }

// nextGETSeq is the seq for one GET. After attach, lanes are the mux
// uplink; GET is keepalive/Report only (seq 0). Incrementing seq then
// left holes when a pad failed (worker break on lanesCarry) and the node
// held later Cookies until held_overflow Closed the mux.
func (g *GET) nextGETSeq() uint64 {
	if g.lanesCarry() {
		return 0
	}
	return g.seq.Add(1)
}

// dropLostSid forgets a GET HTTP sid the origin already 404'd.
// Mux closes so parkOrClose takes Close (fresh 0x02) instead of Park of
// the dead sid, which 404-loops forever while 0/1 stays on a dead utun.
func (g *GET) dropLostSid() {
	// Several workers may exhaust their retries together. Only the first
	// retires this session. In-flight requests still need the same sid/key.
	if !g.sidLost.CompareAndSwap(false, true) {
		return
	}
	forgetGETSid(g.sess)
	if g.sess != nil {
		g.sess.Close()
	}
	if g.stop != nil {
		g.stop()
	}
	g.die()
}

// Rebind replaces GET HTTP/2 sockets after an egress change.
// Mux, sid, key, seq, and the pump stay. Inflight GETs finish on
// drained clients or retry the same seq (radioGap). CONNECT splice
// on the old pool dies; mux Open does not. The node keys the session
// on sid, not the client address.
func (g *GET) Rebind() error {
	if !g.started.Load() || g.sidLost.Load() || len(g.key) == 0 || g.sid == "" || g.sid == "new" {
		return fmt.Errorf("get rebind: not live")
	}
	select {
	case <-g.done:
		return fmt.Errorf("get rebind: not live")
	default:
	}
	return g.swapFront()
}

// swapFront parks the live HTTP pool and dials a fresh one. Mux, sid, and
// seq stay. In-flight GETs finish on drain or retry the same seq.
func (g *GET) swapFront() error {
	n := int(g.liveH2.Load())
	if n < 1 {
		n = 1
	}
	if n > 4 {
		n = 4
	}
	next := make([]*http.Client, 0, n)
	for i := 0; i < n; i++ {
		cl, err := httpClient(g.cfg, string(g.token))
		if err != nil {
			for _, c := range next {
				if c != nil {
					c.CloseIdleConnections()
				}
			}
			return err
		}
		next = append(next, cl)
	}
	now := time.Now()
	g.poolMu.Lock()
	seen := make(map[*http.Client]struct{}, len(g.clients)+1)
	for _, c := range g.clients {
		g.parkDrainLocked(c, now)
		seen[c] = struct{}{}
	}
	if g.client != nil {
		if _, ok := seen[g.client]; !ok {
			g.parkDrainLocked(g.client, now)
		}
	}
	g.clients = next
	g.born = make([]time.Time, len(next))
	for i := range g.born {
		g.born[i] = now
	}
	g.client = next[0]
	g.sweepDrainLocked(now)
	g.poolMu.Unlock()
	return nil
}

// Park stops the pump without Leave or mux.Close. Same GET sid resumes.
func (g *GET) Park() error {
	if g.stop != nil {
		g.stop()
		if g.pumpStopped != nil {
			<-g.pumpStopped
		}
	}
	g.dropIdleFront()
	if g.sess != nil && !g.sess.Closed() && !g.sidLost.Load() && g.sid != "" && g.sid != "new" {
		parkClient(g.sess, g.sid, g.key, g.seq.Load())
	}
	g.die()
	return nil
}

// Close stops the pump. CmdLeave only if this front still owns the hold.
// Holder.Set closes the previous dialer after the next Start.
func (g *GET) Close() error {
	if g.stop != nil {
		g.stop()
	}
	g.closeAttach()
	if holdOwner(g.holdGen) {
		g.sendLeave()
	}
	if releaseClientHold(g.holdGen) || g.holdGen == 0 {
		g.sess.Close()
	}
	g.die()
	return nil
}

// sendLeave is the last GET: CmdLeave, then the node Detach+Release.
// Independent of the loop ctx so SIGTERM can still deliver it (GUI SIGKILL is 1.5s).
// started is not required: Start may Leave after Status OK and before the pump.
func (g *GET) sendLeave() {
	if g.sidLost.Load() || g.key == nil || g.sid == "" || g.sid == "new" {
		return
	}
	raw, err := encodeLeave()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()
	_, _, _ = g.roundTrip(ctx, nil, raw)
}

// getJob is one uplink batch with its GET seq.
type getJob struct {
	seq     uint64
	limit   int // per-job snapshot: Tune only changes subsequent batches
	payload []byte
	retry   []byte // aliases payload for pure stream/control batches
}

// pump is the only mux Puller. Seq is assigned in Pull order, then HTTP
// workers run in parallel. Extra loops used to Pull concurrently and
// g.seq.Add in a different order than mux.out — origin TLS saw reordered
// records (bad record MAC) and Yandex upload sat at ~100 kbit/s.
//
// Each round it decides how long to wait (pace), Pulls up to one Cookie's
// worth of frames, adds any queued Tune note, and splits the result into
// one or more GETs (SplitUplink keeps resin, Data and Close apart). Empty
// rounds become Pad GETs: paced keepalives when idle, back to back while
// downlink is busy or a catch-up window is open. Pads never take more than
// standPadMax of the inflight slots (unset: half, at least 8; 1.0.43 was
// a quarter / 4), so real uplink is not left waiting a round trip for a
// free worker. While attach lanes carry the mux it does not Pull; GET
// seq stays 0 (keepalive/Report). Mux OutQueued is for dispatchLoop then,
// not a GET pad stampede.
func (g *GET) pump(ctx context.Context, inflight int) {
	// Count actual dispatched HTTP requests, not seqs waiting for ordered
	// delivery. A slow early response must not block worker reuse. Keep
	// unsent bytes in mux so Tune can shrink the next Cookie or window.
	jobs := make(chan getJob, inflight)
	completed := make(chan struct{}, inflight)
	active := 0
	waitSlot := func() bool {
		// Faster connections can lap a stalled one many times. Leave room
		// for every dispatched seq in both peers' reorder queues.
		for active >= g.slots() || (active > 0 && g.outstanding() >= getReorderLimit) {
			select {
			case <-completed:
				active--
			case <-ctx.Done():
				return false
			case <-g.done:
				return false
			}
		}
		return true
	}
	var wg sync.WaitGroup
	for i := 0; i < inflight; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			g.worker(ctx, jobs, completed)
		}()
	}
	defer func() {
		close(jobs)
		if g.pumpStopped != nil {
			close(g.pumpStopped)
		}
		wg.Wait()
	}()
	for {
		if ctx.Err() != nil {
			return
		}
		if g.sess.Closed() {
			g.die()
			return
		}
		if !waitSlot() {
			return
		}
		wait := g.pace()
		if g.lanesCarry() {
			// Pull wait used to be the idle pace; after attach we do
			// not Pull, and OutQueued is lane uplink. Sleep here or
			// pads stampede with incrementing seq.
			if !g.sleepCtx(ctx, wait) {
				return
			}
		}
		pullWait := wait
		queued := g.sess.OutQueued() > 0
		if queued || wait == 0 {
			pullWait = 0
		}
		// Wait on mux rather than sleeping past an arriving upload. On a
		// timeout recheck pad occupancy before issuing another idle GET.
		waitOnly := pullWait > 0 && g.outstanding() > 0
		// Pads must not occupy every worker while idle: Open/Data
		// uplink then waits a full RTT (TCP 1-byte went to ~8 RTT).
		// padAIMD sits on padFloor at idle and slow-starts to Status
		// pad_max on mux backlog. wantFull + PADFULL packs every slot
		// (stand A/B); uplink still wins because queued skips this.
		padMax := standPadMax(g.slots(), g.pad.live())
		if standPadFull() && g.wantFull() {
			padMax = g.slots()
		}
		if pullWait == 0 && !queued && g.outstanding() >= padMax {
			waitOnly = true
		}
		if waitOnly {
			pullWait = 5 * time.Millisecond
		} else if !queued && pullWait == 0 && g.upBusy.Load() && !g.busy.Load() {
			// Open often precedes the first Write by one scheduler turn. Give
			// it a short head start over empty pads without delaying queued Data.
			pullWait = time.Millisecond
		}
		var up []wire.Frame
		if !g.attachLive.Load() {
			if DraftPaused() {
				up = g.sess.PullPriContext(ctx, g.uplinkBudget(), pullWait)
			} else {
				up = g.sess.PullContext(ctx, g.uplinkBudget(), pullWait)
			}
		}
		if ctx.Err() != nil {
			g.sess.Unpull(up)
			return
		}
		if waitOnly && len(up) == 0 {
			continue
		}
		if muxDataBytes(up) >= padBulkUp {
			g.pad.cutUplink()
			padMax = standPadMax(g.slots(), g.pad.live())
		}
		if g.dropToGET.Swap(false) {
			up = append([]wire.Frame{wire.FrontFrame(wire.FrontGET)}, up...)
		}
		if g.sess.Closed() {
			g.die()
			return
		}
		note := g.takeNoteFrame()
		if len(note) > 0 {
			up = append(note, up...)
		}
		limit := g.headerLimit()
		up, err := g.fitUplink(up, cookieBudget(limit, byte(g.uplinkEnc.Load())))
		if err != nil {
			g.sess.Close()
			g.die()
			return
		}
		// The bulk path needs neither classification nor a second copy of
		// the frame slice. Mixed batches still separate control and FIN.
		parts := [][]wire.Frame{up}
		for _, f := range up {
			if f.Cmd != wire.CmdData {
				parts = wire.SplitUplink(up)
				break
			}
		}
		for _, part := range parts {
			if !waitSlot() {
				return
			}
			if muxBusy(part) {
				g.upBusy.Store(true)
				g.markLive()
			} else if len(note) == 0 {
				g.upBusy.Store(false)
				if g.outstanding() >= padMax {
					if !g.sleepCtx(ctx, 5*time.Millisecond) {
						return
					}
					g.restoreNote(note)
					break
				}
				if wait > 0 {
					// paced pad (idle keepalive)
				} else if g.busy.Load() || g.catchingDown() {
					g.noteCatch()
				} else {
					if !g.sleepCtx(ctx, 20*time.Millisecond) {
						return
					}
					g.restoreNote(note)
					break
				}
			}
			raw, err := wire.EncodeBatch(part)
			if err != nil {
				g.restoreNote(note)
				break
			}
			retry := raw
			if resin := wire.ResinOnly(part); len(resin) != len(part) {
				retry = nil
				if len(resin) > 0 {
					retry, err = wire.EncodeBatch(resin)
					if err != nil {
						g.sess.Close()
						g.die()
						return
					}
				}
			}
			seq := g.nextGETSeq()
			select {
			case jobs <- getJob{seq: seq, limit: limit, payload: raw, retry: retry}:
				active++
			case <-ctx.Done():
				return
			}
		}
	}
}

// worker runs one inflight HTTP GET per job and retries on front reset.
// A Report confirms uplink only. Even after it arrives we still need the
// reply body for this seq. On failure retry the same seq with only the
// resin frames, backs off, and reports the trouble to the node as a Tune
// note (413, 404, 429, CALM, reset, GOAWAY). It gives up (kills the
// session) after getRetryMax tries or getRetryWindow (one extra window if
// other GETs still succeed), or when three retries of the same seq all get
// 404, which means the node no longer knows the sid.
func (g *GET) worker(ctx context.Context, jobs <-chan getJob, completed chan<- struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case j, ok := <-jobs:
			if !ok {
				return
			}
			t0 := time.Now()
			tries := 0
			holds := 0
			payload := j.payload
			for {
				if !g.waitCalm(ctx, j.seq) {
					return
				}
				_, _, _, err := g.roundTripLimited(ctx, nil, payload, j.seq, j.limit)
				if err == nil {
					g.miss.Store(0)
					g.noteFrontOK()
					break
				}
				// Pump Close cancels ctx; do not die() on that or Supervise
				// stacks a resume on top of an in-flight teardown.
				if ctx.Err() != nil {
					return
				}
				if g.lanesCarry() {
					// Mux is on lanes. die() used to closeAttach them.
					break
				}
				if headerTooLarge(err) {
					n := g.halveBudget()
					fmt.Fprintf(os.Stderr, "get front 413 budget=%d seq=%d\n", n, j.seq)
					g.queueNote(wire.Tune413)
				}
				if status404(err) {
					// First-attempt 404s race across inflight workers; that
					// is edge noise. Three retries of this seq is origin
					// without the sid. A shared counter used to trip when
					// three workers each saw one retry, and dropLostSid
					// closed the mux (resume, streams drop).
					if tries == 0 {
						if g.miss.Load() == 0 {
							g.queueNote(wire.Tune404)
						}
					} else if sameSeqLost(tries) {
						fmt.Fprintf(os.Stderr, "get front sid lost seq=%d\n", j.seq)
						g.dropLostSid()
						return
					}
					fmt.Fprintf(os.Stderr, "get front 404 seq=%d retry\n", j.seq)
				} else if status429(err) {
					g.queueNote(wire.Tune429)
				} else if !retryableGET(err) {
					fmt.Fprintf(os.Stderr, "get front %v\n", err)
					g.die()
					return
				}
				// Fat Cookie × inflight 16: Yandex GOAWAY ENHANCE_YOUR_CALM.
				// die()+resume slams 16 new GETs and the edge stays calm;
				// mux looks like “traffic then packet loss”. Back off on
				// the same sid instead.
				tries++
				if getGiveUp(tries, t0) {
					// One seq's 504 or trip-cancel used to die() the front.
					// Supervise then resume'd a new sid and every stream
					// reset. Hold the seq while some other GET still
					// returns; a dead edge still give-up's.
					if holdGiveUp(holds, err, g.frontAlive(time.Now())) {
						holds++
						tries = 0
						t0 = time.Now()
						fmt.Fprintf(os.Stderr, "get front hold seq=%d %v\n", j.seq, err)
					} else {
						fmt.Fprintf(os.Stderr, "get front give up seq=%d %v\n", j.seq, err)
						g.die()
						return
					}
				}
				payload = j.retry
				if j.seq > 0 && g.applied.Load() >= j.seq {
					// A Pad retrieves the origin's cached response without
					// repeating already acknowledged uplink frames.
					payload = nil
				}
				if enhanceCalm(err) {
					g.noteCalm()
					g.busy.Store(false)
					if !g.waitCalm(ctx, j.seq) {
						return
					}
					continue
				}
				if frontReset(err) || radioGap(err) || tripCancel(err) {
					fmt.Fprintf(os.Stderr, "get front reset seq=%d %v\n", j.seq, err)
					g.busy.Store(false)
					g.dropIdleFront()
					if strings.Contains(strings.ToLower(err.Error()), "goaway") {
						g.queueNote(wire.TuneGoaway)
					} else {
						g.queueNote(wire.TuneReset)
					}
				}
				wait := 50 * time.Millisecond
				if radioGap(err) {
					wait = time.Duration(tries) * 200 * time.Millisecond
					if wait > 2*time.Second {
						wait = 2 * time.Second
					}
				} else if !frontReset(err) {
					wait = time.Duration(tries) * 150 * time.Millisecond
				}
				if cap := gapHoldDuration(); wait > cap {
					wait = cap
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
			}
			completed <- struct{}{}
		}
	}
}

// Worker retry limits. getHoldMax is how many extra retry windows a seq may
// get while other GETs still succeed; frontAliveWindow is how recent such a
// success must be.
const (
	getRetryMax      = 8
	getRetryWindow   = 12 * time.Second
	getCalmBackoff   = 2 * time.Second
	getHoldMax       = 1
	frontAliveWindow = 15 * time.Second
)

// sameSeqLost is three retries of this seq (tries is the failure count
// already finished). The first 404 is tries==0 and does not count.
func sameSeqLost(tries int) bool { return tries >= 3 }

// noteFrontOK marks a GET that returned a body. give-up uses it so one
// edge 504 does not resume the session while the rest of the pool works.
func (g *GET) noteFrontOK() { g.lastOK.Store(time.Now().UnixNano()) }

// frontAlive is true when some GET returned a body in the last
// frontAliveWindow.
func (g *GET) frontAlive(now time.Time) bool {
	ns := g.lastOK.Load()
	if ns == 0 {
		return false
	}
	return now.Sub(time.Unix(0, ns)) < frontAliveWindow
}

// edgeBlip is an edge/timeout failure of one GET. 404 is not a blip:
// repeated 404 of the same seq is a lost sid.
func edgeBlip(err error) bool {
	if err == nil || status404(err) {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "status 502") ||
		strings.Contains(s, "status 503") ||
		strings.Contains(s, "status 504") ||
		strings.Contains(s, "timeout") ||
		strings.Contains(s, "deadline") ||
		strings.Contains(s, "canceled") ||
		strings.Contains(s, "cancelled")
}

// holdGiveUp keeps the sid across one extra retry window when the front
// still returns bodies. A second window dies, so a poisoned URL cannot
// HOL-block the mux forever.
func holdGiveUp(holds int, err error, alive bool) bool {
	return holds < getHoldMax && edgeBlip(err) && alive
}

// tripCancel is the per-GET timer (child ctx). The pump ctx is checked
// first; this one means the edge sent no byte inside TripTimeout.
func tripCancel(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "context canceled") || strings.Contains(s, "context cancelled")
}

// getGiveUp is the worker retry cap: radioGap used to continue past this
// and occupy inflight forever (SOCKS HOL, LIVE n=1, no die/resume).
func getGiveUp(tries int, t0 time.Time) bool {
	return tries > getRetryMax || time.Since(t0) > getRetryWindow
}

// enhanceCalm reports an HTTP/2 ENHANCE_YOUR_CALM: the edge says the client
// is too aggressive and closes the connection.
func enhanceCalm(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "enhance_your_calm") || strings.Contains(s, "enhance your calm")
}

// noteCalm is H2 ENHANCE_YOUR_CALM: one shared 2s window, one idle drop.
func (g *GET) noteCalm() {
	until := time.Now().Add(getCalmBackoff).UnixNano()
	for {
		cur := g.calmUntil.Load()
		if cur >= until {
			return
		}
		if g.calmUntil.CompareAndSwap(cur, until) {
			fmt.Fprintf(os.Stderr, "get front enhance_your_calm backoff=%s\n", getCalmBackoff)
			g.dropIdleFront()
			g.queueNote(wire.TuneCalm)
			return
		}
	}
}

// waitCalm holds until the CALM window ends, staggered by seq so 16
// workers do not redial in one tick.
func (g *GET) waitCalm(ctx context.Context, seq uint64) bool {
	ns := g.calmUntil.Load()
	if ns == 0 {
		return true
	}
	d := time.Until(time.Unix(0, ns))
	if d <= 0 {
		return true
	}
	d += time.Duration(seq%8) * 150 * time.Millisecond
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// dropIdleFront parks a dead HTTP pool so the next GET dials a new one.
// CloseIdleConnections leaves a half-dead persistConn in-use after RST/EOF;
// the next GET then blocks in Transport.getConn across a radio gap.
func (g *GET) dropIdleFront() {
	now := time.Now().UnixNano()
	prev := g.lastDrop.Load()
	if prev != 0 && now-prev < int64(200*time.Millisecond) {
		return
	}
	if !g.lastDrop.CompareAndSwap(prev, now) {
		return
	}
	if err := g.swapFront(); err != nil {
		g.closeIdleFront()
	}
}

// closeIdleFront closes idle connections of every client in the pool and in
// drain. Used after a failed handshake so the node session can end.
func (g *GET) closeIdleFront() {
	g.poolMu.Lock()
	cs := append([]*http.Client(nil), g.clients...)
	ds := make([]*http.Client, len(g.drain))
	for i, d := range g.drain {
		ds[i] = d.c
	}
	g.poolMu.Unlock()
	if len(cs) == 0 && g.client != nil {
		g.client.CloseIdleConnections()
	}
	for _, c := range cs {
		if c != nil {
			c.CloseIdleConnections()
		}
	}
	for _, c := range ds {
		if c != nil {
			c.CloseIdleConnections()
		}
	}
}

// pickClient keeps round-robin for polls, control traffic and CDN requests.
func (g *GET) pickClient() *http.Client {
	return g.selectClient(false)
}

// selectClient reserves a bulk upload on the least loaded HTTP/2 client.
// Equal request counts over time would let a slow connection consume most
// of the shared inflight window. Break ties in round-robin order. Use the
// client identity so late completions after rotation do not debit a new pool.
func (g *GET) selectClient(upload bool) *http.Client {
	n := int(g.liveH2.Load())
	if n < 1 {
		n = 1
	}
	g.poolMu.Lock()
	defer g.poolMu.Unlock()
	if n > len(g.clients) {
		g.growClientsLocked(n)
	}
	g.rotateLocked()
	n = min(n, len(g.clients))
	c := g.client
	if n > 0 {
		g.rr++
		start := int(g.rr % uint32(n))
		c = g.clients[start]
		if upload {
			for j := 1; j < n && g.uploads[c] > 0; j++ {
				other := g.clients[(start+j)%n]
				if g.uploads[other] < g.uploads[c] {
					c = other
				}
			}
		}
	}
	if upload {
		if g.uploads == nil {
			g.uploads = make(map[*http.Client]int, n)
		}
		g.uploads[c]++
	}
	return c
}

func (g *GET) releaseUpload(c *http.Client) {
	g.poolMu.Lock()
	defer g.poolMu.Unlock()
	g.uploads[c]--
	if g.uploads[c] == 0 {
		delete(g.uploads, c)
	}
}

// growClientsLocked adds HTTP/2 clients up to n (at most 4). poolMu held.
func (g *GET) growClientsLocked(n int) {
	if n > 4 {
		n = 4
	}
	now := time.Now()
	for len(g.clients) < n {
		cl, err := httpClient(g.cfg, string(g.token))
		if err != nil {
			return
		}
		g.clients = append(g.clients, cl)
		g.born = append(g.born, now)
	}
}

// getH2Drain is a retired HTTP/2 client and when it was retired. Its
// in-flight GETs may still finish; it is closed after h2DrainTTL.
type getH2Drain struct {
	c *http.Client
	t time.Time
}

const (
	h2MaxAgeMin = 15 * time.Second
	h2MaxAgeMax = time.Hour
	h2DrainTTL  = 30 * time.Second
	h2DrainCap  = 8
)

// parseH2MaxAge turns h2_max_age_ms into a duration clamped to
// [h2MaxAgeMin, h2MaxAgeMax]. Zero or less turns rotation off.
func parseH2MaxAge(ms int) time.Duration {
	if ms <= 0 {
		return 0
	}
	d := time.Duration(ms) * time.Millisecond
	if d < h2MaxAgeMin {
		return h2MaxAgeMin
	}
	if d > h2MaxAgeMax {
		return h2MaxAgeMax
	}
	return d
}

// rotateLocked replaces at most one HTTP/2 client older than h2MaxAge.
// The old Transport stays in drain so in-flight GETs finish; CloseIdle
// later. 0 max-age is a no-op.
func (g *GET) rotateLocked() {
	g.sweepDrainLocked(time.Now())
	if g.h2MaxAge <= 0 {
		return
	}
	now := time.Now()
	for i := range g.clients {
		if i >= len(g.born) {
			g.born = append(g.born, now)
			continue
		}
		if now.Sub(g.born[i]) < g.h2MaxAge {
			continue
		}
		cl, err := httpClient(g.cfg, string(g.token))
		if err != nil {
			return
		}
		g.parkDrainLocked(g.clients[i], now)
		g.clients[i] = cl
		g.born[i] = now
		return
	}
}

// parkDrainLocked moves c to drain, closing the oldest when more than
// h2DrainCap wait there. poolMu held.
func (g *GET) parkDrainLocked(c *http.Client, now time.Time) {
	if c == nil {
		return
	}
	g.drain = append(g.drain, getH2Drain{c: c, t: now})
	for len(g.drain) > h2DrainCap {
		old := g.drain[0]
		g.drain = g.drain[1:]
		if old.c != nil {
			old.c.CloseIdleConnections()
		}
	}
}

// sweepDrainLocked closes drained clients older than h2DrainTTL. poolMu held.
func (g *GET) sweepDrainLocked(now time.Time) {
	if len(g.drain) == 0 {
		return
	}
	keep := g.drain[:0]
	for _, d := range g.drain {
		if now.Sub(d.t) < h2DrainTTL {
			keep = append(keep, d)
			continue
		}
		if d.c != nil {
			d.c.CloseIdleConnections()
		}
	}
	g.drain = keep
}

// markLive records useful mux so pace stays warm for a short window.
func (g *GET) markLive() {
	g.catch.Store(8)
	g.lastLive.Store(time.Now().UnixNano())
}

// liveWindow is true for 800ms after the last useful up or down.
func (g *GET) liveWindow() bool {
	t := g.lastLive.Load()
	if t == 0 {
		return false
	}
	return time.Since(time.Unix(0, t)) < 800*time.Millisecond
}

// outstanding is seqs assigned but not yet applied by pushOrdered.
func (g *GET) outstanding() int {
	if g.lanesCarry() {
		return 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.nextSeq == 0 {
		return int(g.seq.Load())
	}
	n := int64(g.seq.Load()) - int64(g.nextSeq) + 1
	if n < 0 {
		return 0
	}
	return int(n)
}

// catchingDown is true while extra pad GETs after useful mux remain.
func (g *GET) catchingDown() bool {
	return g.catch.Load() > 0
}

// wantFull keeps inflight packed after useful mux. A count of empty
// pads used to clear busy (inflight=8 blows past 4 in one RTT) and
// the pump slept 1s — live download fell ~10× vs an 80ms pipeline.
func (g *GET) wantFull() bool {
	if g.lanesCarry() {
		return false
	}
	return g.busy.Load() || g.catchingDown() || g.sess.OutQueued() > 0 || g.liveWindow()
}

// noteCatch consumes one catch pad after a full inflight GET.
func (g *GET) noteCatch() {
	for {
		v := g.catch.Load()
		if v <= 0 {
			return
		}
		if g.catch.CompareAndSwap(v, v-1) {
			return
		}
	}
}

// pace: idle GETs around keepalive/2 with jitter so the public path is not a metronome.
// busy / catch / uplink → fill inflight (download). lastLive or live TCP
// warms at 20ms so a gapped download does not sleep 1s (~10×). pace=0
// on lastLive packed 8 pads and TCP 1-byte waited ~8 RTT.
func (g *GET) pace() time.Duration {
	if g.lanesCarry() {
		d := g.keepAlive / 2
		if d < time.Second {
			d = time.Second
		}
		return jitterDur(d)
	}
	if g.busy.Load() || g.catchingDown() || g.sess.OutQueued() > 0 {
		return 0
	}
	if g.liveWindow() || g.sess.StreamCount() > 0 {
		return 20 * time.Millisecond
	}
	d := g.keepAlive / 2
	if d < time.Second {
		d = time.Second
	}
	return jitterDur(d)
}

func (g *GET) headerLimit() int {
	h := int(g.budget.Load())
	if h <= 0 {
		h = g.cfg.HeaderBudget
	}
	if h <= 0 {
		h = 16 << 10
	}
	return h
}

func (g *GET) uplinkBudget() int {
	return cookieBudget(g.headerLimit(), byte(g.uplinkEnc.Load()))
}

// Reserve the session= prefix and the exact seal overhead. Z85 encodes whole
// four-byte blocks and prefixes a tag and a two-byte blob length.
func cookieBudget(h int, enc byte) int {
	h -= len("session=")
	n := h * 3 / 4
	if enc == wire.UplinkCookie85 {
		n = min((h-1)/5*4-2, 65535)
	}
	return max(0, n-ecrypto.SealOverhead)
}

// fitUplink runs before assigning seqs. Pull can cross its soft limit by
// one frame. Return the suffix to the head of the mux so the next Pull
// can fill the remaining space and Close cannot overtake split Data.
func (g *GET) fitUplink(fs []wire.Frame, limit int) ([]wire.Frame, error) {
	if limit <= wire.HeaderSize {
		return nil, wire.ErrTooLarge
	}
	left := limit
	for i := 0; i < len(fs); {
		f := fs[i]
		n := wire.HeaderSize + len(f.Payload)
		if n <= left {
			left -= n
			i++
			continue
		}
		if f.Cmd == wire.CmdData && left > wire.HeaderSize {
			k := left - wire.HeaderSize
			prefix := f.Payload[:k:k]
			f.Payload = f.Payload[k:]
			tail := fs[i:]
			tail[0] = f
			g.sess.Unpull(tail)
			fs[i].Payload = prefix
			return fs[:i+1], nil
		}
		if n > limit {
			// UDP is atomic. An oversized datagram cannot become two datagrams.
			if f.Cmd == wire.CmdDgram || f.Cmd == wire.CmdPad {
				fs = append(fs[:i], fs[i+1:]...)
				continue
			}
			return nil, wire.ErrTooLarge
		}
		g.sess.Unpull(fs[i:])
		return fs[:i], nil
	}
	return fs, nil
}

// sleepCtx waits d or returns false if ctx is done.
func (g *GET) sleepCtx(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// pipelineSlot measures ordered delivery lag in tests. The pump counts
// active requests separately so a late reply cannot stall all workers.
func (g *GET) pipelineSlot() bool {
	n := g.cfg.Inflight
	if n < 1 {
		n = 1
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.nextSeq == 0 {
		return true
	}
	ahead := int64(g.seq.Load()) - int64(g.nextSeq) + 1
	return ahead < int64(n)
}

// muxBusy is true when frames carry Open, Data, Dgram, Leave, or Close (not Pad/Ping/Pong).
// Precisely: any frame other than Pad, Ping, Pong, Tune and Report.
func muxBusy(frames []wire.Frame) bool {
	for _, f := range frames {
		switch f.Cmd {
		case wire.CmdPad, wire.CmdPing, wire.CmdPong, wire.CmdTune, wire.CmdReport:
			continue
		default:
			return true
		}
	}
	return false
}

// slots is the live inflight limit (from Status or Tune), at least 1.
func (g *GET) slots() int {
	n := int(g.liveInflight.Load())
	if n < 1 {
		return 1
	}
	return n
}

// packNote packs a Tune note into one word so it fits an atomic: event in
// the top byte, then inflight, then the 16-bit budget.
func packNote(ev, inflight byte, budget uint16) uint32 {
	return uint32(ev)<<24 | uint32(inflight)<<16 | uint32(budget)
}

// queueNote asks the next GET to carry a Tune note telling the node what
// went wrong (ev) and the client's current inflight and budget. Only one
// note waits at a time; a newer one is dropped while the first is queued.
func (g *GET) queueNote(ev byte) {
	if ev == 0 {
		return
	}
	inf := byte(g.liveInflight.Load())
	if inf == 0 {
		n := g.cfg.Inflight
		if n < 1 {
			n = 1
		}
		if n > 255 {
			n = 255
		}
		inf = byte(n)
	}
	bud := uint16(g.budget.Load())
	g.note.CompareAndSwap(0, packNote(ev, inf, bud))
}

// takeNoteFrame takes the queued note as a Tune frame, if any.
func (g *GET) takeNoteFrame() []wire.Frame {
	v := g.note.Swap(0)
	if v == 0 {
		return nil
	}
	return []wire.Frame{wire.TuneFrame(byte(v>>24), byte(v>>16), uint16(v))}
}

// restoreNote puts a taken note back when the pump did not send it.
func (g *GET) restoreNote(note []wire.Frame) {
	if len(note) == 0 || note[0].Cmd != wire.CmdTune {
		return
	}
	t, ok := wire.ParseTune(note[0].Payload)
	if !ok || t.Event == 0 {
		return
	}
	g.note.CompareAndSwap(0, packNote(t.Event, t.Inflight, t.Budget))
}

// applyTune applies a TuneSet from the node: new budget, inflight and
// number of HTTP/2 connections (at most 4). Other events are ignored.
func (g *GET) applyTune(t wire.Tune) {
	if t.Event != wire.TuneSet {
		return
	}
	if t.Budget > 0 {
		if cap := g.cfg.HeaderBudget; cap > 0 && int(t.Budget) > cap {
			t.Budget = uint16(cap)
		}
		g.budget.Store(int32(t.Budget))
		fmt.Fprintf(os.Stderr, "get front tune budget=%d\n", t.Budget)
	}
	if t.Inflight > 0 {
		if cap := g.cfg.Inflight; cap > 0 && int(t.Inflight) > cap {
			t.Inflight = uint8(cap)
		}
		g.liveInflight.Store(int32(t.Inflight))
		fmt.Fprintf(os.Stderr, "get front tune inflight=%d\n", t.Inflight)
	}
	if t.H2Conns > 1 {
		n := int(t.H2Conns)
		if n > 4 {
			n = 4
		}
		g.liveH2.Store(int32(n))
		fmt.Fprintf(os.Stderr, "get front tune h2=%d\n", n)
	}
	if t.PadMax > 0 {
		n := uint32(wire.ClampPadMax(int(t.PadMax)))
		if cur := g.livePadMax.Load(); cur > 0 && n > cur {
			n = cur
		}
		if s := uint32(g.slots()); n > s {
			n = s
		}
		g.livePadMax.Store(n)
		g.pad.setCeil(uint8(n))
		fmt.Fprintf(os.Stderr, "get front tune pad_max=%d\n", n)
	}
}

// noteApplied records CmdReport applied-through. It does not acknowledge the response body.
func (g *GET) noteApplied(n uint64) {
	for {
		cur := g.applied.Load()
		if n <= cur {
			return
		}
		if g.applied.CompareAndSwap(cur, n) {
			return
		}
	}
}

// radioGap reports a network-level failure: no route, a timeout, a reset or
// an unexpected EOF, as when the radio drops or the network changes.
// Errors are matched by text because they come wrapped from several layers
// (net, TLS, HTTP/2) with no common type.
func radioGap(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "no route") ||
		strings.Contains(s, "network is unreachable") ||
		strings.Contains(s, "network unreachable") ||
		strings.Contains(s, "network down") ||
		strings.Contains(s, "host is down") ||
		strings.Contains(s, "i/o timeout") ||
		strings.Contains(s, "deadline exceeded") ||
		strings.Contains(s, "connection timed out") ||
		strings.Contains(s, "connection reset") ||
		strings.Contains(s, "broken pipe") ||
		strings.Contains(s, "unexpected eof") ||
		strings.HasSuffix(s, "eof") ||
		strings.Contains(s, ": eof")
}

// frontReset reports a dropped HTTP connection that the worker should retry:
// any radioGap, plus a refused connection, GOAWAY or an HTTP/2 stream error.
func frontReset(err error) bool {
	if err == nil {
		return false
	}
	if radioGap(err) || tlsRecordFailure(err) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "connection refused") ||
		strings.Contains(s, "goaway") ||
		strings.Contains(s, "stream error") ||
		strings.Contains(s, "http2: client conn")
}

// retryableGET is a transient front/CDN failure. 405 must not HOL-block
// (wrong method). 413 retries after halveBudget. 404 retries; worker
// dropLostSid()+die() only after three consecutive misses (origin lost the sid).
func retryableGET(err error) bool {
	if err == nil {
		return false
	}
	if frontReset(err) || radioGap(err) {
		return true
	}
	s := strings.ToLower(err.Error())
	if strings.Contains(s, "method not allowed") {
		return false
	}
	if headerTooLarge(err) || status404(err) {
		return true
	}
	if strings.Contains(s, "status 4") {
		return strings.Contains(s, "status 408") || strings.Contains(s, "status 429")
	}
	return strings.Contains(s, "timeout") ||
		strings.Contains(s, "deadline") ||
		strings.Contains(s, "canceled") ||
		strings.Contains(s, "cancelled") ||
		strings.Contains(s, "status 502") ||
		strings.Contains(s, "status 503") ||
		strings.Contains(s, "status 504") ||
		strings.Contains(s, "unavailable") ||
		strings.Contains(s, "eof") ||
		strings.Contains(s, "http2:")
}

func headerTooLarge(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "header too large") || strings.Contains(s, "status 413")
}

func status404(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "status 404")
}

func status429(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "status 429")
}

// halveBudget is HTTP 413: the protocol says halve the header budget, floor
// 1024, and split the uplink over more GETs.
func (g *GET) halveBudget() int {
	for {
		cur := int(g.budget.Load())
		h := cur
		if h <= 0 {
			h = g.cfg.HeaderBudget
			if h <= 0 {
				h = 16 << 10
			}
		}
		n := h / 2
		if n < 1024 {
			n = 1024
		}
		if cur == n {
			return n
		}
		if g.budget.CompareAndSwap(int32(cur), int32(n)) {
			return n
		}
	}
}

// roundTrip is roundTripAt with seq assigned inside.
func (g *GET) roundTrip(ctx context.Context, auth, uplink []byte) ([]byte, http.Header, error) {
	b, h, _, err := g.roundTripAt(ctx, auth, uplink, 0)
	return b, h, err
}

// roundTripAt issues one GET. Auth and later uplink both use Cookie session=.
// An empty uplink becomes a Pad of random size.
// Uplink is sealed with the session key and the sid as associated data.
// The request carries browser headers (Sec-Fetch-*, Origin, Referer). The
// timer is reset on the first response byte and on every body read, so it
// limits silence, not total time. A downlink body is opened and applied in
// seq order (finishMux). seq 0 means take the next seq.
func (g *GET) roundTripAt(ctx context.Context, auth, uplink []byte, seq uint64) ([]byte, http.Header, uint64, error) {
	return g.roundTripLimited(ctx, auth, uplink, seq, g.headerLimit())
}

func (g *GET) roundTripLimited(ctx context.Context, auth, uplink []byte, seq uint64, limit int) ([]byte, http.Header, uint64, error) {
	var blob []byte
	var err error
	if len(auth) > 0 {
		blob = auth
	} else {
		payload := uplink
		if len(payload) == 0 {
			pad := make([]byte, 24+randN(80))
			_, _ = rand.Read(pad)
			payload, err = wire.EncodeBatch([]wire.Frame{{Cmd: wire.CmdPad, Payload: pad}})
			if err != nil {
				return nil, nil, seq, err
			}
		}
		blob, err = ecrypto.Seal(g.key, payload, []byte(g.sid))
		if err != nil {
			return nil, nil, seq, err
		}
	}
	if seq == 0 {
		seq = g.nextGETSeq()
	}
	ext := g.prof.Ext
	if ext == "" {
		ext = ".js"
	}
	url := fmt.Sprintf("%s%s/%s/%d%s", g.base, g.path, g.sid, seq, ext)
	// 2s was shorter than Google/Chrome TLS+HTTP2. Timed-out GETs used to
	// finishMux(empty) and skip that seq — the next DATA was a hole in the
	// TLS record stream (ERR_SSL_PROTOCOL_ERROR / LibreSSL bad decrypt).
	timeout := g.tripTimeout(len(auth) > 0)
	rctx, cancel := context.WithCancel(ctx)
	idle := time.AfterFunc(timeout, cancel)
	defer func() {
		idle.Stop()
		cancel()
	}()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, seq, err
	}
	dest := g.prof.FetchDest
	if dest == "" {
		dest = "script"
	}
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en-US;q=0.8,en;q=0.7")
	req.Header.Set("User-Agent", chromeUA)
	req.Header.Set("Sec-Fetch-Dest", dest)
	req.Header.Set("Sec-Fetch-Mode", "cors")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Origin", g.base)
	req.Header.Set("Referer", g.base+"/")
	enc := byte(0)
	if len(auth) == 0 {
		enc = byte(g.uplinkEnc.Load())
	}
	if enc == wire.UplinkCookie85 && len(blob) > 65535 {
		return nil, nil, seq, wire.ErrTooLarge
	}
	hdr := wire.EncodeUplink(blob, enc)
	if len(auth) == 0 && len("session=")+len(hdr) > limit {
		return nil, nil, seq, wire.ErrTooLarge
	}
	req.Header.Set("Cookie", "session="+hdr)
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		GotFirstResponseByte: func() { idle.Reset(timeout) },
	}))

	t0 := time.Now()
	var cli *http.Client
	if len(uplink) >= padBulkUp && g.liveH2.Load() > 1 && g.cfg.CDN == "" {
		cli = g.selectClient(true)
		defer g.releaseUpload(cli)
	} else {
		cli = g.pickClient()
	}
	resp, err := cli.Do(req)
	ttfb := time.Since(t0)
	if err != nil {
		g.noteTrip(ttfb, ttfb, len(blob), 0, err)
		// Do not finishMux(empty): that skips this seq and the next GET's
		// DATA lands in the middle of a TLS record (Chrome ERR_SSL_PROTOCOL_ERROR).
		return nil, nil, seq, err
	}
	defer resp.Body.Close()
	resp.Body = idleReader{ReadCloser: resp.Body, idle: idle, d: timeout}
	if resp.StatusCode == http.StatusMethodNotAllowed {
		g.noteTrip(ttfb, time.Since(t0), len(blob), 0, fmt.Errorf("status"))
		return nil, nil, seq, fmt.Errorf("GET front: method not allowed (use type get)")
	}
	if resp.StatusCode == http.StatusRequestEntityTooLarge || resp.StatusCode == 413 {
		g.noteTrip(ttfb, time.Since(t0), len(blob), 0, fmt.Errorf("status"))
		return nil, nil, seq, fmt.Errorf("GET front: header too large (413): lower header_budget")
	}
	if resp.StatusCode != http.StatusOK {
		slurp, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		g.noteTrip(ttfb, time.Since(t0), len(blob), 0, fmt.Errorf("status"))
		return nil, resp.Header, seq, fmt.Errorf("GET front: status %d: %s", resp.StatusCode, slurp)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	total := time.Since(t0)
	if err != nil {
		g.noteTrip(ttfb, total, len(blob), len(body), err)
		return nil, resp.Header, seq, err
	}
	g.noteTrip(ttfb, total, len(blob), len(body), nil)
	if len(auth) > 0 {
		// Only the handshake assigns a session ID. Later responses can
		// arrive concurrently, even after the session has been retired.
		if sid := resp.Header.Get("X-Session"); sid != "" {
			g.sid = sid
		}
		return body, resp.Header, seq, nil
	}
	var frames []wire.Frame
	if len(body) > 0 && g.key != nil && g.sid != "new" {
		plain, err := ecrypto.Open(g.key, body, []byte(g.sid))
		if err != nil {
			// Do not finishMux(empty): that punches a hole in the TLS stream.
			return nil, resp.Header, seq, err
		}
		frames, err = wire.DecodeBatchView(plain)
		if err != nil {
			return nil, resp.Header, seq, err
		}
	}
	g.observeDownlink(ttfb, frames)
	g.finishMux(seq, auth, frames)
	return body, resp.Header, seq, nil
}

// idleReader resets the GET idle timer on each body byte so a streaming
// bulk response is not killed by the TTFB budget.
type idleReader struct {
	io.ReadCloser
	idle *time.Timer
	d    time.Duration
}

func (r idleReader) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	if n > 0 && r.idle != nil {
		r.idle.Reset(r.d)
	}
	return n, err
}

// tripTimeout is how long one GET may stay silent: 20 s for the handshake,
// else the profile's TripTimeout, else 15 s.
func (g *GET) tripTimeout(auth bool) time.Duration {
	if auth {
		return 20 * time.Second
	}
	if d := g.prof.TripTimeout; d > 0 {
		return d
	}
	return 15 * time.Second
}

// finishMux applies downlink in GET seq order.
func (g *GET) finishMux(seq uint64, auth []byte, frames []wire.Frame) {
	if len(auth) > 0 {
		return
	}
	g.pushOrdered(seq, frames)
}

// getReorderLimit bounds both directions and the server's skipped pulls.
const getReorderLimit = 256

// pushOrdered applies downlink in GET seq order. Inflight>1 otherwise
// reorders CmdData and Chrome shows ERR_CONNECTION_CLOSED / TLS bad decrypt.
func (g *GET) pushOrdered(seq uint64, frames []wire.Frame) {
	// Serialize sequence advancement with delivery. Otherwise two workers
	// can acquire pushMu in the opposite order after releasing mu.
	g.pushMu.Lock()
	defer g.pushMu.Unlock()
	g.mu.Lock()
	if !g.started.Load() || g.nextSeq == 0 {
		g.mu.Unlock()
		frames, applied, has := wire.SplitReport(frames)
		if has {
			g.noteApplied(applied)
		}
		g.sess.Push(frames)
		return
	}
	if seq < g.nextSeq {
		g.mu.Unlock()
		return
	}
	if seq > g.nextSeq {
		if len(g.held) >= getReorderLimit {
			g.mu.Unlock()
			g.die()
			return
		}
		g.held[seq] = frames
		g.mu.Unlock()
		return
	}
	var batch [][]wire.Frame
	batch = append(batch, frames)
	g.nextSeq++
	for {
		extra, ok := g.held[g.nextSeq]
		if !ok {
			break
		}
		delete(g.held, g.nextSeq)
		batch = append(batch, extra)
		g.nextSeq++
	}
	g.mu.Unlock()
	useful := false
	for _, fs := range batch {
		fs, applied, has := wire.SplitReport(fs)
		if has {
			g.noteApplied(applied)
		}
		var keep []wire.Frame
		for _, f := range fs {
			if f.Cmd == wire.CmdTune {
				if t, ok := wire.ParseTune(f.Payload); ok {
					g.applyTune(t)
				}
				continue
			}
			keep = append(keep, f)
		}
		if muxBusy(keep) {
			useful = true
		}
		if len(keep) > 0 {
			g.sess.Push(keep)
		}
	}
	if useful {
		g.busy.Store(true)
		g.markLive()
	} else if !g.liveWindow() {
		g.busy.Store(false)
	}
}

// chromeUA is the browser User-Agent GET and WS send on the public path.
const chromeUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// randN returns a random integer in [0, n).
func randN(n int) int {
	if n <= 0 {
		return 0
	}
	var b [2]byte
	_, _ = rand.Read(b[:])
	return int(b[0]) % n
}

// jitterDur returns d ± 1/3, not below d/2. Idle GET/Ping only — not the live 20ms path.
func jitterDur(d time.Duration) time.Duration {
	if d <= 0 {
		return d
	}
	span := d / 3
	if span <= 0 {
		return d
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	n := (int64(b[0])<<24 | int64(b[1])<<16 | int64(b[2])<<8 | int64(b[3])) & 0x7fffffff
	out := d - span + time.Duration(n%int64(span*2+1))
	if min := d / 2; out < min {
		return min
	}
	return out
}

// GETServer is the origin for the GET front (CDN or direct).
// It is the node side: it answers the handshake GET, then every later GET
// of the session. Answers look like static files (default font/woff2) and
// are never cacheable.
type GETServer struct {
	Profile cdn.Profile
	Token   []byte
	Path    string
	Decoy   []string
	Info    NodeInfo
	Seen    *ecrypto.Nonces
	H2Conns byte   // advertised Status h2_conns; 0 = client keeps one
	Edge    byte   // Status edge preset; 0 plain, 1 tight
	GetDown uint32 // GET body cap; 0 = getDownlinkBytes (256 KiB)
	PadMax  uint8  // idle pad GET ceiling; 0 = pullWin

	mu       sync.Mutex
	sessions map[string]*serverSess
	hs       map[string]*serverSess // 0x02 nonce → sess (GET Cookie retry)
	tune     *frontTune
	idle     time.Duration // 0 = DefaultSession idle_ms; tests shorten it
}

// serverSess is one GET session: ordered uplink, in-order downlink Puller.
// It is also the ticket record other fronts attach to with 0x04.
//
// Uplink: nextSeq is the next seq to Push into the mux; held keeps early
// arrivals. Downlink: downSeq is the seq whose GET may Pull next, pulling
// is true while it does, and replied is the last seq answered. Seq in
// [downSeq, downSeq+pullWin) wait for that turn (pads); farther seqs skip.
// skipPull marks seqs that already returned without pulling, so downSeq
// can step over them. replies caches the last replyCacheN sealed bodies
// by seq: a retried GET gets the same body again rather than new data, so
// nothing is lost or doubled.
type serverSess struct {
	id         string
	key        []byte
	cc         atomic.Uint32 // congestion control the 0x02 agreed; lanes follow it
	hsNonce    string        // key in GETServer.hs, guarded by GETServer.mu
	hello      []byte        // eph_n || Seal(Status) for idempotent handshake retry
	mux        *mux.Session
	once       sync.Once
	mu         sync.Mutex
	cond       *sync.Cond
	nextSeq    uint64
	downSeq    uint64
	replied    uint64
	pulling    bool
	retired    bool // HTTP sid superseded, mux belongs to another handshake
	held       map[uint64][]wire.Frame
	skipPull   map[uint64]struct{}
	replies    map[uint64][]byte
	replyQ     []uint64
	replyBytes int
	replyStart int // entries before this index are expired markers
	lastGET    time.Time
	idle       *time.Timer
	dropReason string
	bulk       string
	att        *attachLink
	links      []*attachLink
	linkSeq    int
	pumping    bool
	seen       *ecrypto.Nonces
	getDown    uint32 // GET body cap copied from GETServer at spawn
	// Owner socket of a non-GET 0x02. The write loop pauses when the first
	// 0x04 lands and this socket becomes a lane, so one dispatcher Pulls.
	ownerFront string
	ownerWrite func([]byte) error
	ownerOn    atomic.Bool
	gate       *pullGate
	relOnce    sync.Once
}

// ticketTab maps every live ticket (sid) to its session, for 0x04 lookups
// from any front.
var ticketTab sync.Map // GET sid → *serverSess

// sessionBulkFront is the live bulk mux front for sess (ticket table).
// Empty when the session has no ticket. A fan is "ws+h2".
func sessionBulkFront(sess *mux.Session) string {
	if sess == nil {
		return ""
	}
	var name string
	ticketTab.Range(func(_, v any) bool {
		ss, ok := v.(*serverSess)
		if !ok || ss == nil || ss.mux != sess {
			return true
		}
		name = ss.bulkFront()
		return false
	})
	return name
}

// A lost response can be followed by one full reorder window plus late
// arrivals from the preceding window. Bound large downloads separately.
// Expired bodies leave markers so a retry cannot silently replace Data with Pad.
const (
	replyCacheN     = 2 * getReorderLimit
	replyCacheBytes = 32 << 20
)

// NewGETServer builds a GET origin with the generic CDN profile.
func NewGETServer(token, path string) *GETServer {
	return NewGETServerProfile(token, path, cdn.GenericGET())
}

// NewGETServerProfile builds a GET origin with a named CDN profile (path, ext, type).
func NewGETServerProfile(token, path string, prof cdn.Profile) *GETServer {
	if path == "" {
		path = prof.Path
	}
	if prof.Ext == "" {
		prof.Ext = ".woff2"
	}
	if prof.ContentType == "" {
		prof.ContentType = "font/woff2"
	}
	return &GETServer{
		Profile:  prof,
		Token:    []byte(token),
		Path:     strings.TrimRight(path, "/"),
		Seen:     ecrypto.NewNonces(),
		sessions: map[string]*serverSess{},
		hs:       map[string]*serverSess{},
		tune:     newFrontTune(prof),
	}
}

// contentType is the response Content-Type (default font/woff2).
func (s *GETServer) contentType() string {
	if s.Profile.ContentType != "" {
		return s.Profile.ContentType
	}
	return "font/woff2"
}

// Match reports whether p is under this front's asset path.
func (s *GETServer) Match(p string) bool {
	return strings.HasPrefix(p, s.Path+"/")
}

// ServeHTTP handles the first GET (auth) and later GETs (header uplink, exclusive Puller).
//
// Handshake: a Cookie that looks like 0x02 is checked against the member
// keys. A wrong key gets a plain 404. A repeated 0x02 (the client retrying
// a lost response) gets the same Status again. A good one creates the
// session (or reuses a parked mux for the same member and instance) and
// answers with sealed Status.
//
// Later GETs: open the Cookie, apply Front and Tune notes, then either
// replay the cached reply for a retried seq, or apply uplink in seq order
// and, when this GET's turn as Puller comes, Pull downlink into the body.
// A GET that is not Puller in time answers with just a Report and pad.
// While attach lanes carry the mux, GET only feeds uplink.
func (s *GETServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	metrics.GETEnter()
	t0 := time.Now()
	defer func() { metrics.GETLeave(time.Since(t0)) }()
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ClearOriginLowat(r)
	setCDNHeaders(w)
	sid, seqStr := parseGETPath(s.Path, r.URL.Path)
	seq, _ := strconv.ParseUint(seqStr, 10, 64)
	blob, _ := wire.DecodeUplink(uplinkHeader(r))
	if viaHub(r.Context()) && ecrypto.LooksLikeAttach(blob) {
		metrics.IncHTTP(http.StatusNotFound)
		http.NotFound(w, r)
		return
	}

	var ss *serverSess
	tryHS := ecrypto.LooksLikeAuth(blob)
	if tryHS {
		a, err := frontAuth(s.Token, blob, s.Seen)
		if err != nil {
			ss = s.get(sid)
			if ss == nil {
				// A wrong key is an ordinary miss, as the protocol requires.
				// A sealed reject lets a prober that chose eph_c confirm a
				// loft node.
				metrics.IncHTTP(http.StatusNotFound)
				http.NotFound(w, r)
				traceMISS(sid, seq, "auth", r)
				return
			}
		} else {
			if a.Replay {
				s.mu.Lock()
				ss = s.hs[string(a.Nonce)]
				s.mu.Unlock()
				if ss == nil || len(ss.hello) == 0 {
					metrics.IncHTTP(http.StatusNotFound)
					http.NotFound(w, r)
					traceMISS(sid, seq, "auth", r)
					return
				}
				w.Header().Set("X-Session", ss.id)
				w.Header().Set("Content-Type", s.contentType())
				w.Header().Set("Content-Length", strconv.Itoa(len(ss.hello)))
				if r.Method != http.MethodHead {
					_, _ = io.Copy(w, bytes.NewReader(ss.hello))
				}
				s.touch(ss)
				traceHS(ss, r, seq)
				return
			}
			ss = s.spawnWant(a.Key, a.Rest, a.Token, sid)
			if seq > 0 {
				ss.nextSeq = seq + 1
			} else {
				ss.nextSeq = 2
			}
			ss.downSeq = ss.nextSeq
			if ss.nextSeq > 0 {
				ss.replied = ss.nextSeq - 1
			}
			w.Header().Set("X-Session", ss.id)
			sid = ss.id
			st := s.Info.Status(ss.id)
			if len(s.Info.Token) == 0 {
				// Overlay instance_id is Hello, not the GET HTTP sid (X-Session).
				st = withDecoy(netconf.DefaultSession().Status(wire.OK, "", "", "", 1280, 0), s.Decoy)
			}
			finishStatus(&st, a.Token, ss.id, a.Rest, ss.mux, remoteAddr(r.RemoteAddr))
			if validGETSID(ss.id) {
				st.Ticket = []byte(ss.id)
			}
			if st.InstanceID == "" {
				if h, err := wire.DecodeHello(a.Rest); err == nil {
					st.InstanceID = h.InstanceID
				}
			}
			if s.tune != nil {
				st.HeaderBudget, st.Inflight = s.tune.advertised()
			}
			st.Edge = s.Edge
			st.UplinkEnc = wire.UplinkCookie85
			st.H2Conns = s.H2Conns
			st.GetDown = s.bodyCap()
			st.PadMax = s.padCap()
			applyInner(&st, wire.FrontGET, a.Rest)
			if viaHub(r.Context()) {
				pinStatusFront(&st, wire.FrontGET)
			}
			sealed, err := ecrypto.Seal(ss.key, st.Encode(), []byte(ss.id))
			if err != nil {
				http.Error(w, "unavailable", http.StatusBadGateway)
				return
			}
			commitInner(ss.key, st)
			ss.hello = ecrypto.WrapHello(a.EphN, sealed)
			s.mu.Lock()
			if s.sessions[ss.id] == ss {
				ss.hsNonce = string(a.Nonce)
				s.hs[ss.hsNonce] = ss
			}
			s.mu.Unlock()
			w.Header().Set("Content-Type", s.contentType())
			w.Header().Set("Content-Length", strconv.Itoa(len(ss.hello)))
			if r.Method != http.MethodHead {
				_, _ = io.Copy(w, bytes.NewReader(ss.hello))
			}
			s.touch(ss)
			traceHS(ss, r, seq)
			return
		}
	}
	if ss == nil {
		ss = s.get(sid)
		if ss == nil {
			metrics.IncHTTP(http.StatusNotFound)
			http.NotFound(w, r)
			traceMISS(sid, seq, "nosid", r)
			return
		}
	}
	s.touch(ss)
	var frames []wire.Frame
	if len(blob) > 0 {
		plain, err := ecrypto.Open(ss.key, blob, []byte(ss.id))
		if err != nil {
			// Do not ingest as empty: that advances nextSeq and the
			// client retry of the same seq is dropped (TLS bad MAC).
			http.Error(w, "unavailable", http.StatusBadGateway)
			traceGET(ss, r, seq, nil, "badmac", false, 0)
			return
		}
		frames, err = wire.DecodeBatchView(plain)
		if err != nil {
			http.Error(w, "unavailable", http.StatusBadGateway)
			traceGET(ss, r, seq, nil, "badwire", false, 0)
			return
		}
		var bulk string
		frames, bulk = wire.SplitFront(frames)
		if bulk == wire.FrontGET {
			ss.closeAttach()
		}
	}
	// HTTP/2 waiters sit until they are Puller. Jumping downSeq on
	// a 200ms timeout skipped Pulls and live GET download lagged WS.
	// HTTP/1.1: a Data GET must not sit behind another conn.
	// Upload Data on HTTP/2 used to wait the same 5s Puller queue:
	// Yandex Cookie TTFB went 238ms (pad) → 973ms (14 KiB up) and
	// CDN upload sat at ~3 Mbit. Return empty at once if not Puller;
	// jump stays false so downSeq is not skipped.
	turn := s.h2Turn()
	jump := false
	if r.ProtoMajor < 2 {
		if usefulMux(frames) {
			// Same as H2 Data: skip at once if not Puller, but do
			// not jump downSeq. Jump over the pad seqs left only
			// padMax (4 of 16) as Puller and one origin conn
			// carried ~910 KiB.
			turn = 0
		} else {
			jump = true
			turn = getTurnWait
		}
	} else if usefulMux(frames) {
		turn = 0
	}
	frames, ev := wire.SplitTune(frames)
	if ev != 0 {
		s.tune.observe(ev)
	}
	if seq > 0 {
		if cached := ss.replayReply(seq); cached != nil {
			s.writeSealed(w, r, cached)
			traceGET(ss, r, seq, frames, "replay", false, 0)
			return
		}
	}
	if ev == 0 {
		s.tune.recover()
	}
	tPull := time.Now()
	if ss.attachPulls() {
		// Pads: keepalive/Report only. A lost pad seq used to sit in
		// held until held_overflow Closed the mux (GET :444 upload
		// after attach). Open/Data still Push: the GET pump may have
		// Pulled them before attachLive.
		ss.mu.Lock()
		if !ss.retired && usefulMux(frames) {
			ss.mux.Push(frames)
		}
		ss.mu.Unlock()
		down := ss.withReport(nil)
		s.writeGET(w, r, ss, seq, down)
		traceGET(ss, r, seq, frames, "attach", false, 0)
		return
	}
	down, pulled := ss.ingestAndPull(seq, frames, turn, jump)
	wait := time.Since(tPull)
	down = ss.withReport(down)
	if tf, ok := s.tune.takeReply(); ok {
		down = append([]wire.Frame{tf}, down...)
	}
	if ss.mux.Closed() {
		s.dropSession(ss)
	}
	if pulled {
		sealed, err := s.sealDown(ss, down)
		if err != nil {
			ss.endPull(seq)
			http.Error(w, "unavailable", http.StatusBadGateway)
			traceGET(ss, r, seq, frames, "seal", true, wait)
			return
		}
		sealed = ss.rememberReply(seq, sealed)
		ss.endPull(seq)
		s.writeSealed(w, r, sealed)
		traceGET(ss, r, seq, frames, "ingest", true, wait)
		return
	}
	if cached := ss.replayReply(seq); cached != nil {
		s.writeSealed(w, r, cached)
		traceGET(ss, r, seq, frames, "replay", false, wait)
		return
	}
	s.writeGET(w, r, ss, seq, down)
	traceGET(ss, r, seq, frames, viaAfterPull(ss, seq, false, false), false, wait)
}

// writeGET seals downlink (with pad to ~400 bytes) and writes the GET body.
func (s *GETServer) writeGET(w http.ResponseWriter, r *http.Request, ss *serverSess, seq uint64, down []wire.Frame) {
	sealed, err := s.sealDown(ss, down)
	if err != nil {
		http.Error(w, "unavailable", http.StatusBadGateway)
		return
	}
	if seq > 0 {
		sealed = ss.rememberReply(seq, sealed)
	}
	s.writeSealed(w, r, sealed)
}

var getPlainPool = sync.Pool{New: func() any { return new([]byte) }}

// sealDown seals a downlink batch with the sid as associated data. A batch
// under 400 bytes gets a Pad that brings it to 400 bytes plus a random
// amount, so short answers do not all have the same small size.
func (s *GETServer) sealDown(ss *serverSess, down []wire.Frame) ([]byte, error) {
	rawSize := 0
	for _, f := range down {
		rawSize += wire.HeaderSize + len(f.Payload)
	}
	if rawSize < 400 {
		pad := make([]byte, 400-rawSize+randN(200))
		_, _ = rand.Read(pad)
		down = append(down, wire.Frame{Cmd: wire.CmdPad, Payload: pad})
	}
	scratch := getPlainPool.Get().(*[]byte)
	payload, err := wire.EncodeBatchInto(*scratch, down)
	if err != nil {
		return nil, err
	}
	sealed, err := ecrypto.Seal(ss.key, payload, []byte(ss.id))
	// Seal owns its output. Retain only ordinary GET buffers.
	if cap(payload) <= getDownlinkBytes+wire.MaxPayload+1024 {
		*scratch = payload[:0]
		getPlainPool.Put(scratch)
	}
	return sealed, err
}

func (s *GETServer) writeSealed(w http.ResponseWriter, r *http.Request, sealed []byte) {
	if len(sealed) == 0 {
		http.Error(w, "GET reply expired", http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", s.contentType())
	w.Header().Set("Content-Length", strconv.Itoa(len(sealed)))
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.Copy(w, bytes.NewReader(sealed))
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

// spawn allocates a GET HTTP sid. Mux is adopted on handshake (member +
// instance_id + CapHold) the same way WS does, so a hold-gap handshake
// does not RST inner TCP. A second serveMux is not started on reuse.
func (s *GETServer) spawn(key, rest, token []byte) *serverSess {
	return s.spawnWant(key, rest, token, "")
}

// spawnWant is spawn with a client-chosen sid (24 hex). Path "new" and
// collisions fall back to RandomID; X-Session still echoes the live id.
func (s *GETServer) spawnWant(key, rest, token []byte, wantID string) *serverSess {
	ms, reused := adoptServerMux(rest, token)
	// A live mux can already have been adopted by takeLive. Retire its
	// previous HTTP ticket even in that case, without closing the mux.
	if old := s.takeByInstance(parkOwner(token), helloInstance(rest), ms, reused); old != nil {
		if old.mux != ms {
			ms.Close()
			ms = old.mux
			setLive(ms, nil, nil)
		} else {
			// GET has no socket reader that would consume the stolen marker.
			ms.TakeStolen()
		}
		reused = true
	}
	id := wantID
	if !validGETSID(id) {
		id = ecrypto.RandomID()
	}
	ss := &serverSess{
		id:       id,
		key:      key,
		mux:      ms,
		held:     map[uint64][]wire.Frame{},
		skipPull: map[uint64]struct{}{},
		replies:  map[uint64][]byte{},
		getDown:  s.bodyCap(),
	}
	ss.cond = sync.NewCond(&ss.mu)
	s.mu.Lock()
	if s.sessions[ss.id] != nil {
		ss.id = ecrypto.RandomID()
	}
	s.sessions[ss.id] = ss
	s.mu.Unlock()
	ticketTab.Store(ss.id, ss)
	rememberMuxTicket(ss)
	if !reused {
		ss.once.Do(func() {
			go serveMux(ss.mux)
			go serveDgrams(ss.mux)
		})
	}
	return ss
}

// takeByInstance takes a live GET mux for this member+instance under another HTTP sid.
// GET has no TCP connection drop; idle_ms (touch/expireIdle) and CmdLeave
// forget the HTTP sid. The mux lives in the session map, not only in
// serverPark. Caller must not Close the returned mux.
func (s *GETServer) takeByInstance(owner, inst string, adopted *mux.Session, reused bool) *serverSess {
	if inst == "" {
		return nil
	}
	s.mu.Lock()
	var ss *serverSess
	for _, cur := range s.sessions {
		if cur == nil || cur.mux == nil || (reused && cur.mux != adopted) {
			continue
		}
		if cur.mux.Owner() != owner || cur.mux.Instance() != inst || cur.mux.Closed() {
			continue
		}
		s.retireLocked(cur)
		ss = cur
		break
	}
	s.mu.Unlock()
	if ss != nil {
		// A retired long poll may still be reading the shared mux. Drain
		// that reader before the new client can send on its resumed stream.
		ss.mu.Lock()
		for ss.pulling && ss.cond != nil {
			ss.cond.Wait()
		}
		ss.mu.Unlock()
		ss.closeAttach()
	}
	return ss
}

// get returns the live session for id, or nil.
func (s *GETServer) get(id string) *serverSess {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[id]
}

// GET Puller hold. Idle pads used to sit 250ms as exclusive Puller;
// ICMP and TCP 1-byte then waited that plus an HTTP/2 waiter jump.
const (
	// Yandex origin-fetch is HTTP/1.1: one body in flight per origin
	// conn, pool ~10–12. 256 KiB × client padMax 8: mux-down mean
	// 25.4 Mbit (2.4× vs 10.6), 5/5 complete. 128×pad4 (1.0.43) stays
	// ~10; 256×pad4 ~14. padFull (16 slots) mean 34, 1/5 EOF.
	// 384+ more EOFs. 992 vacuums onto one conn (cwnd 96).
	// Do not keep-fill toward 1 MiB (15ms: loaded 139→272 ms, 11→8.7).
	getDownlinkBytes = 256 << 10
	getDownlinkMore  = 15 * time.Millisecond
	getDownlinkFill  = 3 * time.Millisecond
	// Overlay ICMP is sync (FilterDgram). Internet ICMP with no live
	// TCP stream is async: hold this GET so the echo-reply can ride
	// the same body. pullHold skips this when StreamCount()>0.
	getDgramHold = 80 * time.Millisecond
	getTurnWait  = 5 * time.Millisecond
	// HTTP/2 waiters poll until they are Puller. Safety cap only.
	// Tight edges override this via Profile.PullWait (Yandex origin-fetch is 5s).
	getH2PullerWait = 5 * time.Second
	// pullWin is the node wait-window ceiling (Status pad_max when unset).
	// mux.Pull stays serial. Client AIMDs [padFloor, pullWin]; 8 leaves
	// headroom on Yandex origin-fetch (~10–12 H1) for Cookie uplink.
	pullWin = 8
)

// h2Turn is how long a non-Puller HTTP/2 GET waits to become Puller.
// Yandex PullWait is 1s: a 5s sit is an nginx 504 and the client drops the sid.
func (s *GETServer) h2Turn() time.Duration {
	if s != nil && s.Profile.PullWait > 0 {
		return s.Profile.PullWait
	}
	return getH2PullerWait
}

// pullHold is how long the exclusive Puller waits for mux downlink.
// Empty keepalive pads return immediately so they do not stall ping/upload.
// Live TCP: wait 3ms for first mux so a pad on another origin conn picks
// up a 256 KiB slice instead of returning empty (app_limited cwnd 10).
// Do not keep-fill toward 1 MiB (Yandex 2026-11-03: 15ms keep-fill
// 11→8.7 Mbit, loaded 139→272 ms).
func pullHold(frames []wire.Frame, ms *mux.Session) (first, more time.Duration) {
	if ms != nil && ms.OutQueued() > 0 {
		return 0, getDownlinkFill
	}
	n := muxDataBytes(frames)
	if n >= 2048 {
		return 0, 0
	}
	if n > 0 || hasCmd(frames, wire.CmdOpen) {
		return getDownlinkMore, getDownlinkFill
	}
	if hasCmd(frames, wire.CmdDgram) || hasCmd(frames, wire.CmdPing) {
		// Overlay ICMP is sync (FilterDgram). Internet ICMP is async:
		// hold this GET so the echo-reply can ride the same body.
		// TUN default dumps Apple QUIC/ICMP into CmdDgram; parking the
		// exclusive Puller 80ms while TCP streams are live lets ACKs
		// wait behind those GETs and the download window stalls.
		if ms != nil && ms.StreamCount() > 0 {
			return 0, getDownlinkFill
		}
		return getDgramHold, getDownlinkFill
	}
	if ms != nil && ms.StreamCount() > 0 {
		return getDownlinkFill, getDownlinkFill
	}
	return 0, 0
}

// muxDataBytes is the total CmdData payload in frames (bulk-upload detector).
func muxDataBytes(frames []wire.Frame) int {
	n := 0
	for _, f := range frames {
		if f.Cmd == wire.CmdData {
			n += len(f.Payload)
		}
	}
	return n
}

// usefulMux is true when frames carry Open, Data, Dgram, Leave, or Close.
func usefulMux(frames []wire.Frame) bool {
	for _, f := range frames {
		switch f.Cmd {
		case wire.CmdPad, wire.CmdPing, wire.CmdPong, wire.CmdTune, wire.CmdReport:
			continue
		default:
			return true
		}
	}
	return false
}

// hasCmd reports whether any frame is cmd.
func hasCmd(frames []wire.Frame, cmd byte) bool {
	for _, f := range frames {
		if f.Cmd == cmd {
			return true
		}
	}
	return false
}

// bodyCap is the live GET body cap: node.conf get_down, then stand override.
func (s *GETServer) bodyCap() uint32 {
	if s == nil {
		return standGetDown(0)
	}
	return standGetDown(int(s.GetDown))
}

// SetPadMax is node.conf pad_max. Handshake Status and live Tune start here.
// n<=0 is pullWin (window of waiting pads), not wire.PadMaxDefault.
func (s *GETServer) SetPadMax(n int) {
	if s == nil {
		return
	}
	if n <= 0 {
		n = pullWin
	}
	s.PadMax = wire.ClampPadMax(n)
	if s.tune != nil {
		s.tune.setPad(s.PadMax)
	}
}

// padCap is the live idle-pad cap: node.conf pad_max, then stand override.
func (s *GETServer) padCap() uint8 {
	want := pullWin
	if s != nil && s.PadMax > 0 {
		want = int(s.PadMax)
	}
	if s != nil && s.tune != nil {
		if n := s.tune.pad(); n > 0 {
			want = int(n)
		}
	}
	return wire.ClampPadMax(standPadMax(int(wire.PadMaxMax), want))
}

// downlinkMax is the GET body cap. Fat Cookie uplink does not shrink it:
// pullHold already returns at once (≥2 KiB CmdData).
func downlinkMax(ss *serverSess, _ []wire.Frame) int {
	n := 0
	if ss != nil {
		n = int(ss.getDown)
	}
	return int(standGetDown(n))
}

// pullDownlink holds up to first for mux, then more after useful data.
func pullDownlink(ss *serverSess, first, more time.Duration, up []wire.Frame) []wire.Frame {
	deadline := time.Now()
	if first > 0 {
		deadline = time.Now().Add(first)
	}
	max := downlinkMax(ss, up)
	ms := ss.mux
	var down []wire.Frame
	n := 0
	for n < max {
		wait := time.Until(deadline)
		if wait < 0 {
			wait = 0
		}
		chunk := ms.Pull(max-n, wait)
		if len(chunk) == 0 {
			if usefulMux(down) || wait == 0 {
				break
			}
			continue
		}
		down = append(down, chunk...)
		for _, f := range chunk {
			n += wire.HeaderSize + len(f.Payload)
		}
		if usefulMux(down) {
			if more <= 0 {
				deadline = time.Now()
			} else {
				deadline = time.Now().Add(more)
			}
		}
	}
	return down
}

// ingestAndPull applies uplink in seq order. Only downSeq Pulls mux
// downlink (serial). Seq in [downSeq, downSeq+pullWin) wait for that turn
// so several bodies fill the origin pool. pullLoop assigned bodies to
// whatever GET was free; a dropped HTTP response then lost mux Data
// (Speedtest/YouTube TLS holes).
func (ss *serverSess) ingestAndPull(seq uint64, frames []wire.Frame, waitTurn time.Duration, jump bool) ([]wire.Frame, bool) {
	ss.mu.Lock()
	if ss.retired {
		ss.mu.Unlock()
		return nil, false
	}
	if seq == 0 {
		if len(frames) > 0 {
			ss.mux.Push(frames)
		}
		ss.mu.Unlock()
		first, more := pullHold(frames, ss.mux)
		return pullDownlink(ss, first, more, frames), false
	}
	ss.pushUplinkLocked(seq, frames)
	if ss.mux.Closed() {
		ss.mu.Unlock()
		return nil, false
	}
	if ss.downSeq == 0 {
		ss.downSeq = seq
	}
	ss.drainSkipPullLocked()
	if seq < ss.downSeq {
		ss.mu.Unlock()
		return nil, false
	}
	deadline := time.Time{}
	if waitTurn > 0 {
		deadline = time.Now().Add(waitTurn)
	}
	for seq != ss.downSeq || ss.pulling {
		if ss.retired || ss.mux.Closed() || ss.attachPullsLocked() {
			// setAttach already Broadcast. Do not sit as Puller while
			// dispatchAttach Pulls: the client GET then trip-cancels.
			ss.mu.Unlock()
			return nil, false
		}
		if seq < ss.downSeq {
			ss.mu.Unlock()
			return nil, false
		}
		ss.drainSkipPullLocked()
		if seq == ss.downSeq && !ss.pulling {
			break
		}
		notTurn := seq != ss.downSeq
		inWin := seq < ss.downSeq+uint64(pullWin)
		// Pads inside pullWin wait for downSeq. Data (waitTurn==0) still
		// skip at once so upload Cookies are not queued behind Pull.
		waitWin := inWin && waitTurn > 0
		// Deadline is only "I am not Puller yet". Once seq==downSeq,
		// wait for the previous Pull to endPull; a 5ms fire while
		// pulling is still true used to return empty and skip this
		// seq (held-mux echo, H1 Data Cookies).
		timedOut := notTurn && !waitWin && (waitTurn <= 0 || (!deadline.IsZero() && time.Now().After(deadline)))
		if timedOut {
			if jump && notTurn && seq > ss.replied {
				ss.replied = seq
			} else if notTurn {
				if !ss.skipPullLocked(seq) {
					ss.mu.Unlock()
					ss.mux.Close()
					return nil, false
				}
			}
			if ss.cond != nil {
				ss.cond.Broadcast()
			}
			ss.mu.Unlock()
			return nil, false
		}
		if ss.cond == nil {
			ss.mu.Unlock()
			time.Sleep(time.Millisecond)
			ss.mu.Lock()
			continue
		}
		wait := 2 * time.Millisecond
		if !waitWin && notTurn && !deadline.IsZero() {
			if remain := time.Until(deadline); remain < wait {
				wait = remain
			}
		}
		if wait < 0 {
			wait = 0
		}
		timer := time.AfterFunc(wait, func() {
			ss.mu.Lock()
			if ss.cond != nil {
				ss.cond.Broadcast()
			}
			ss.mu.Unlock()
		})
		ss.cond.Wait()
		timer.Stop()
	}
	if seq < ss.downSeq || ss.attachPullsLocked() {
		ss.mu.Unlock()
		return nil, false
	}
	ss.pulling = true
	ss.mu.Unlock()
	first, more := pullHold(frames, ss.mux)
	down := pullDownlink(ss, first, more, frames)
	ss.mu.Lock()
	retired := ss.retired
	ss.mu.Unlock()
	if retired {
		ss.mux.Unpull(down)
		ss.endPull(seq)
		return nil, false
	}
	return down, true
}

// endPull ends seq's turn as Puller: marks it replied, moves downSeq on and
// wakes the GETs waiting for their turn.
func (ss *serverSess) endPull(seq uint64) {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if !ss.pulling {
		return
	}
	ss.pulling = false
	if seq > ss.replied {
		ss.replied = seq
	}
	ss.downSeq = ss.replied + 1
	ss.drainSkipPullLocked()
	if ss.cond != nil {
		ss.cond.Broadcast()
	}
}

// rememberReply caches body as the reply for seq and returns what to send.
// If seq already has a reply, that one wins, so two attempts at one seq
// always get identical bytes.
func (ss *serverSess) rememberReply(seq uint64, body []byte) []byte {
	if seq == 0 || len(body) == 0 {
		return body
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.replies == nil {
		ss.replies = map[uint64][]byte{}
	}
	if prev, ok := ss.replies[seq]; ok {
		return prev
	}
	ss.replies[seq] = body
	ss.replyQ = append(ss.replyQ, seq)
	ss.replyBytes += len(body)
	for len(ss.replyQ) > replyCacheN {
		old := ss.replyQ[0]
		ss.replyQ = ss.replyQ[1:]
		ss.replyBytes -= len(ss.replies[old])
		delete(ss.replies, old)
		if ss.replyStart > 0 {
			ss.replyStart--
		}
	}
	for ss.replyBytes > replyCacheBytes && ss.replyStart < len(ss.replyQ) {
		old := ss.replyQ[ss.replyStart]
		ss.replyStart++
		ss.replyBytes -= len(ss.replies[old])
		ss.replies[old] = []byte{}
	}
	return body
}

// replayReply returns nil for a new seq and a non-nil empty slice when
// the response exceeded the cache's byte retention window.
func (ss *serverSess) replayReply(seq uint64) []byte {
	if seq == 0 {
		return nil
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.replies == nil {
		return nil
	}
	return ss.replies[seq]
}

// withReport prepends CmdReport: highest contiguous ingested GET seq.
func (ss *serverSess) withReport(down []wire.Frame) []wire.Frame {
	ss.mu.Lock()
	applied := uint64(0)
	if ss.nextSeq > 0 {
		applied = ss.nextSeq - 1
	}
	ss.mu.Unlock()
	return append([]wire.Frame{wire.ReportFrame(applied)}, down...)
}

// skipPullLocked marks seq as a GET that will not Pull. downSeq steps
// over it. ss.mu must be held. false means the skip map overflowed.
func (ss *serverSess) skipPullLocked(seq uint64) bool {
	if ss.skipPull == nil {
		ss.skipPull = map[uint64]struct{}{}
	}
	if len(ss.skipPull) >= getReorderLimit {
		ss.dropReason = "skip_overflow"
		return false
	}
	ss.skipPull[seq] = struct{}{}
	return true
}

// drainSkipPullLocked advances downSeq over Data GETs that already
// returned empty (HTTP/2 upload workers). ss.mu must be held.
func (ss *serverSess) drainSkipPullLocked() {
	if ss.skipPull == nil {
		return
	}
	for {
		if _, ok := ss.skipPull[ss.downSeq]; !ok {
			return
		}
		delete(ss.skipPull, ss.downSeq)
		ss.downSeq++
		if ss.replied < ss.downSeq-1 {
			ss.replied = ss.downSeq - 1
		}
	}
}

// pushUplink applies uplink in seq order, holding out-of-order GETs.
func (ss *serverSess) pushUplink(seq uint64, frames []wire.Frame) {
	if seq == 0 {
		ss.mux.Push(frames)
		return
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	ss.pushUplinkLocked(seq, frames)
}

// pushUplinkLocked is pushUplink with ss.mu already held.
func (ss *serverSess) pushUplinkLocked(seq uint64, frames []wire.Frame) {
	// Close cancels outstanding HTTP requests before sending a standalone
	// Leave. Those missing seqs will never be retried. Waiting for them
	// leaves a live mux with stale stream IDs for the next handshake.
	if len(frames) == 1 && frames[0].Cmd == wire.CmdLeave && frames[0].StreamID == 0 && seq >= ss.nextSeq {
		ss.mux.Close()
		return
	}
	if ss.attachPullsLocked() {
		if usefulMux(frames) {
			ss.mux.Push(frames)
		}
		return
	}
	if ss.nextSeq == 0 {
		ss.nextSeq = seq
	}
	if seq < ss.nextSeq {
		return
	}
	if seq > ss.nextSeq {
		// Inflight 48 plus the next wave (Speedtest download→upload)
		// used to hit 64 and Close the mux: download looked fine, upload died.
		if len(ss.held) >= getReorderLimit {
			ss.dropReason = "held_overflow"
			ss.mux.Close()
			return
		}
		ss.held[seq] = frames
		return
	}
	ss.mux.Push(frames)
	ss.nextSeq++
	for {
		extra, ok := ss.held[ss.nextSeq]
		if !ok {
			break
		}
		delete(ss.held, ss.nextSeq)
		ss.mux.Push(extra)
		ss.nextSeq++
	}
}

// NSessions is the live GET sid table size.
func (s *GETServer) NSessions() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	n := len(s.sessions)
	s.mu.Unlock()
	return n
}

// retireLocked unpublishes one HTTP session without closing its mux.
// Caller holds s.mu. The old timer and queued GETs must not act on a
// new owner after a handover.
func (s *GETServer) retireLocked(ss *serverSess) {
	ss.mu.Lock()
	ss.retired = true
	if ss.idle != nil {
		ss.idle.Stop()
		ss.idle = nil
	}
	if ss.cond != nil {
		ss.cond.Broadcast()
	}
	ss.mu.Unlock()
	delete(s.sessions, ss.id)
	if s.hs[ss.hsNonce] == ss {
		delete(s.hs, ss.hsNonce)
	}
	ticketTab.CompareAndDelete(ss.id, ss)
	forgetMuxTicket(ss)
}

// drop forgets the GET HTTP sid. CapHold parks the mux (WS dropServerMux)
// so a later handshake with the same instance_id can adopt it. Leave already
// closed the mux; park then no-ops.
func (s *GETServer) drop(id string) { s.dropSession(s.get(id)) }

func (s *GETServer) dropSession(ss *serverSess) {
	if ss == nil {
		return
	}
	id := ss.id
	s.mu.Lock()
	if s.sessions[id] != ss {
		s.mu.Unlock()
		return
	}
	s.retireLocked(ss)
	s.mu.Unlock()
	ss.closeAttach()
	ss.mu.Lock()
	reason := ss.dropReason
	last := ss.replied
	ss.mu.Unlock()
	if reason == "" {
		reason = "mux"
	}
	sessEvent("DROP", "sid="+shortSID(id), fmt.Sprintf("last_seq=%d", last), "reason="+reason)
	dropServerMux(ss.mux)
}

// idleDur is how long a GET session may sit with no HTTP request.
// Overlay member idle_ms wins; else DefaultSession (120 s). Tests set s.idle.
func (s *GETServer) idleDur(ss *serverSess) time.Duration {
	if s != nil && s.idle > 0 {
		return s.idle
	}
	member := ""
	if ss != nil && ss.mux != nil {
		member = ss.mux.Owner()
	}
	if o := NetSwitch(); o != nil && o.N() != nil {
		if ms := o.sessionOf(member).IdleMS; ms > 0 {
			return time.Duration(ms) * time.Millisecond
		}
	}
	return time.Duration(netconf.DefaultSession().IdleMS) * time.Millisecond
}

// touch stamps lastGET and rearms idle_ms. GET has no connection drop, so
// this timer is what Releases a member whose client vanished.
func (s *GETServer) touch(ss *serverSess) {
	if s == nil || ss == nil {
		return
	}
	d := s.idleDur(ss)
	if d <= 0 {
		return
	}
	now := time.Now()
	ss.mu.Lock()
	if ss.retired {
		ss.mu.Unlock()
		return
	}
	ss.lastGET = now
	if ss.idle != nil {
		ss.idle.Stop()
	}
	ss.idle = time.AfterFunc(d, func() { s.expireIdle(ss) })
	ss.mu.Unlock()
}

// expireIdle drops a GET sid that had no request for idle_ms. mux.Close
// runs serveMux's Detach so the overlay lease is Released; drop then
// no-ops park because the mux is already closed.
func (s *GETServer) expireIdle(ss *serverSess) {
	d := s.idleDur(ss)
	ss.mu.Lock()
	if ss.retired || (d > 0 && !ss.lastGET.IsZero() && time.Since(ss.lastGET) < d) {
		ss.mu.Unlock()
		return
	}
	ss.dropReason = "idle"
	if ss.mux != nil {
		ss.mux.Close()
	}
	ss.mu.Unlock()
	s.dropSession(ss)
}

// parseGETPath splits {base}/{session}/{seq}.ext into sid and seq.
func parseGETPath(prefix, p string) (sid string, seq string) {
	rest := strings.TrimPrefix(p, prefix+"/")
	parts := strings.Split(rest, "/")
	if len(parts) == 0 {
		return "", ""
	}
	sid = parts[0]
	if len(parts) > 1 {
		seq = strings.TrimSuffix(parts[1], filepath.Ext(parts[1]))
	}
	return sid, seq
}

// setCDNHeaders disables caching so a CDN does not store AEAD bodies.
func setCDNHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, no-store, no-cache, must-revalidate, max-age=0")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
	w.Header().Set("CDN-Cache-Control", "no-store")
	w.Header().Set("X-Accel-Expires", "0")
	w.Header().Set("Vary", "Cookie")
}

// uplinkHeader is Cookie session= (GET uplink). An edge may prepend
// its own Cookie; scan every Cookie header.
func uplinkHeader(r *http.Request) string {
	if r == nil {
		return ""
	}
	for _, raw := range r.Header.Values("Cookie") {
		if v := sessionCookieValue(raw); v != "" {
			return v
		}
	}
	return ""
}

func sessionCookieValue(raw string) string {
	const key = "session="
	for _, part := range strings.Split(raw, ";") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, key) {
			return strings.TrimPrefix(part, key)
		}
	}
	return ""
}

// validGETSID is a client-chosen GET HTTP sid (RandomID: 24 lowercase hex).
func validGETSID(sid string) bool {
	if len(sid) != 24 {
		return false
	}
	for i := 0; i < len(sid); i++ {
		c := sid[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
