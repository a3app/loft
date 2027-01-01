package transport

// Mux hold: keep streams across a brief front drop (metro, LTE, LEO handover).
// Cap hold + Status gap_hold_ms. Leave still tears the session.
//
// Without hold, a dropped front (the HTTPS connection under the mux) would
// close the mux, and with it every inner TCP connection of the user. With
// hold, both sides "park" the mux instead: they keep it, with its streams
// and buffered frames, for gap_hold_ms. If the client reconnects in time
// with the same instance_id (a persistent id of one client install), the
// node hands the parked mux to the new front and the streams continue as if
// nothing happened. A Leave frame is an explicit goodbye and is never parked.
// Hold is on only when the client sends CapHold in Hello.

import (
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/a3app/loft/internal/metrics"
	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/internal/wire"
)

// parkedMux is a node-side mux waiting for its client to come back.
type parkedMux struct {
	sess  *mux.Session
	until time.Time
	gen   uint64
}

// liveFront is a mux whose ServeHTTP has not yet parked. A stripe rotate
// 0x02 often arrives before the old Read sees EOF; steal it instead of
// NewServer (that would drop hub:*).
type liveFront struct {
	sess *mux.Session
	stop func()
	done <-chan struct{}
}

var (
	serverPark   sync.Map // member_id NUL instance_id -> parkedMux
	serverLive   sync.Map // parkKey -> liveFront
	parkGen      atomic.Uint64
	clientHoldMu sync.Mutex
	// clientHold is the client side: one mux that SOCKS/TUN streams live
	// on, plus, for the GET front, the sid, session key and sequence number
	// needed to resume the same GET session without a new 0x02.
	clientHold struct {
		sess  *mux.Session
		tok   string
		sid   string
		key   []byte
		seq   uint64
		gen   uint64
		until time.Time
	}
	// visGapMS, visKeepaliveMS and visCaps are copied from the last Status
	// the node sent this client. WatchStall reads keepalive_ms from here
	// so a laptop that slept through the Ping interval can reconnect
	// without waiting for three dead mux pings.
	visGapMS       atomic.Uint32
	visKeepaliveMS atomic.Uint32
	visCaps        atomic.Uint64
	gapHoldFn      = defaultGapHold
)

// defaultGapHold is the park time: the node's gap_hold_ms from Status on a
// client, the overlay session settings on a node, else the built-in default.
func defaultGapHold() time.Duration {
	if ms := visGapMS.Load(); ms > 0 {
		return time.Duration(ms) * time.Millisecond
	}
	if o := NetSwitch(); o != nil && o.N() != nil {
		return o.N().Session.Gap()
	}
	return netconf.DefaultSession().Gap()
}

func gapHoldDuration() time.Duration { return gapHoldFn() }

// HoldParked is mux sessions currently parked for gap_hold.
func HoldParked() int {
	n := 0
	now := time.Now()
	serverPark.Range(func(_, v any) bool {
		p, ok := v.(parkedMux)
		if !ok || p.sess == nil || p.sess.Closed() || now.After(p.until) {
			return true
		}
		n++
		return true
	})
	return n
}

// rememberHold keeps gap_hold_ms, keepalive_ms and the node caps from Status.
// Zero values mean "the node omitted the field"; we leave the last known
// number in place rather than falling back to 0, which would look like
// "Ping every 0 ms".
func rememberHold(st wire.Status) {
	if st.GapHoldMS > 0 {
		visGapMS.Store(st.GapHoldMS)
	}
	if st.KeepaliveMS > 0 {
		visKeepaliveMS.Store(st.KeepaliveMS)
	}
	visCaps.Store(uint64(st.Caps))
}

// keepaliveMS is how often the live session must Ping, in milliseconds.
// The node tells the client this in Status. If this process has not seen
// a Status yet, the protocol default is 15 s (see DefaultSession).
func keepaliveMS() int64 {
	if ms := visKeepaliveMS.Load(); ms > 0 {
		return int64(ms)
	}
	return int64(netconf.DefaultSession().KeepaliveMS)
}

// clientHolds reports whether the node supports hold (unknown counts as yes).
func clientHolds() bool {
	c := wire.Cap(visCaps.Load())
	return c == 0 || c.Has(wire.CapHold)
}

// clientHoldMux is the mux that SOCKS/TUN streams sit on. Reused across
// Park until gap_hold expires, then a new mux (inner TCP RSTs).
func clientHoldMux() *mux.Session {
	s, _ := takeClientHold("")
	return s
}

// takeClientHold hands out the parked mux, or a new one. Each handout bumps
// gen. Close of an older front must not Session.Close the mux a newer front
// already owns: Holder.Set closes the previous dialer after the next Start.
func takeClientHold(token string) (*mux.Session, uint64) {
	clientHoldMu.Lock()
	defer clientHoldMu.Unlock()
	now := time.Now()
	if clientHold.sess != nil && !clientHold.sess.Closed() && now.Before(clientHold.until) {
		if token == "" || clientHold.tok == "" || token == clientHold.tok {
			clientHold.gen++
			if clientHold.tok == "" {
				clientHold.tok = token
			}
			return clientHold.sess, clientHold.gen
		}
		// Another client in this process (relay trunk vs member, or two
		// members). Sharing the mux mixed inner Open onto the trunk and
		// the inner WS parser died (RSV / AEAD fail).
		s := mux.NewClient()
		s.SetHold(true)
		return s, 0
	}
	if clientHold.sess != nil {
		clientHold.sess.Close()
	}
	clientHold.tok = token
	clientHold.sess = mux.NewClient()
	clientHold.sess.SetHold(true)
	clientHold.sid, clientHold.key, clientHold.seq = "", nil, 0
	clientHold.until = now.Add(24 * time.Hour)
	clientHold.gen++
	return clientHold.sess, clientHold.gen
}

// holdOwner is false after a newer front's Start has taken the hold.
// That front's dialer is already on this mux. Leave from the old Close
// would drop the server session under the live streams.
func holdOwner(gen uint64) bool {
	clientHoldMu.Lock()
	defer clientHoldMu.Unlock()
	return gen != 0 && clientHold.gen == gen
}

// releaseClientHold closes the parked mux only when gen is still the owner.
// False means a newer front has taken the hold.
func releaseClientHold(gen uint64) bool {
	clientHoldMu.Lock()
	defer clientHoldMu.Unlock()
	if gen == 0 || clientHold.gen != gen {
		return false
	}
	if clientHold.sess != nil {
		clientHold.sess.Close()
		clientHold.sess = nil
	}
	clientHold.sid, clientHold.key, clientHold.seq = "", nil, 0
	clientHold.tok = ""
	return true
}

// parkClient keeps sess (and the GET resume state, if any) for one
// gap_hold, after the front under it dropped.
func parkClient(sess *mux.Session, sid string, key []byte, seq uint64) {
	if sess == nil {
		return
	}
	clientHoldMu.Lock()
	defer clientHoldMu.Unlock()
	if sess.Closed() {
		return
	} // an old profile may close after its replacement started
	clientHold.sess = sess
	clientHold.sid = sid
	clientHold.key = append([]byte(nil), key...)
	clientHold.seq = seq
	clientHold.until = time.Now().Add(gapHoldDuration())
}

// clientHoldGET returns the parked GET sid, key and sequence number while the
// hold is still valid, so a new GET front can resume the session.
func clientHoldGET() (sid string, key []byte, seq uint64) {
	clientHoldMu.Lock()
	defer clientHoldMu.Unlock()
	if clientHold.sess == nil || clientHold.sess.Closed() || time.Now().After(clientHold.until) {
		return "", nil, 0
	}
	return clientHold.sid, append([]byte(nil), clientHold.key...), clientHold.seq
}

// forgetGETSid drops a parked GET HTTP sid the origin already 404'd.
// Mux stays until Close; the next Start must 0x02 instead of replaying the sid.
func forgetGETSid(sess *mux.Session) {
	clientHoldMu.Lock()
	defer clientHoldMu.Unlock()
	if clientHold.sess != sess {
		return // a late 404 must not clear a different session
	}
	clientHold.sid, clientHold.key, clientHold.seq = "", nil, 0
}

// clearClientHold closes the parked mux unconditionally.
func clearClientHold() {
	clientHoldMu.Lock()
	defer clientHoldMu.Unlock()
	if clientHold.sess != nil {
		clientHold.sess.Close()
		clientHold.sess = nil
	}
	clientHold.sid, clientHold.key, clientHold.seq = "", nil, 0
	clientHold.tok = ""
}

// clearServerPark drops every parked node mux. Tests share EnsureInstance
// and often the same token; leftover CapHold parks then poison the next
// GET/WS (TestSessTrace after TestHub*).
func clearServerPark() {
	serverPark.Range(func(k, v any) bool {
		serverPark.Delete(k)
		if p, ok := v.(parkedMux); ok && p.sess != nil {
			p.sess.Close()
		}
		return true
	})
}

// parkOwner is the member id from the authenticated token. Empty ring (shared
// token) is one park namespace. Hello.MemberID is not used: it is written by
// the client, and trusting it would let one member take over another's
// parked mux.
func parkOwner(token []byte) string {
	if AuthKeys == nil || AuthKeys.Len() == 0 {
		return ""
	}
	return AuthKeys.IDFor(token)
}

// parkKey is the serverPark key; "" (no instance_id) means "never park".
func parkKey(owner, inst string) string {
	if inst == "" {
		return ""
	}
	return owner + "\x00" + inst
}

// adoptServerMux reuses a parked mux for the same member+instance, or starts a new one.
func adoptServerMux(rest, token []byte) (ms *mux.Session, reused bool) {
	h, err := wire.DecodeHello(rest)
	inst := ""
	if err == nil {
		inst = sessionInstance(h)
	}
	owner := parkOwner(token)
	if inst != "" && err == nil && h.Caps.Has(wire.CapHold) {
		if p := takeLive(owner, inst); p != nil {
			p.SetPullOff(false)
			attachHello(p, rest)
			p.SetOwner(owner)
			bindServerLists(p)
			setLive(p, nil, nil)
			metrics.IncHoldResume()
			log.Printf("loft: adopt stolen inst=%q owner=%q hold=%v relay=%v", inst, owner, p.Holding(), p.Relay())
			return p, true
		}
		if p := takeParked(owner, inst); p != nil {
			p.SetPullOff(false)
			attachHello(p, rest)
			p.SetOwner(owner)
			bindServerLists(p)
			setLive(p, nil, nil)
			metrics.IncHoldResume()
			log.Printf("loft: adopt reused inst=%q owner=%q hold=%v relay=%v", inst, owner, p.Holding(), p.Relay())
			return p, true
		}
	}
	ms = mux.NewServer()
	attachHello(ms, rest)
	ms.SetOwner(owner)
	bindServerLists(ms)
	setLive(ms, nil, nil)
	log.Printf("loft: adopt new inst=%q owner=%q hold=%v caps_hold=%v", inst, owner, ms.Holding(), err == nil && h.Caps.Has(wire.CapHold))
	return ms, false
}

func setLive(ms *mux.Session, stop func(), done <-chan struct{}) {
	if ms == nil {
		return
	}
	k := parkKey(ms.Owner(), ms.Instance())
	if k == "" {
		return
	}
	serverLive.Store(k, liveFront{sess: ms, stop: stop, done: done})
}

func takeLive(owner, inst string) *mux.Session {
	k := parkKey(owner, inst)
	if k == "" {
		return nil
	}
	v, ok := serverLive.Load(k)
	if !ok {
		return nil
	}
	lf := v.(liveFront)
	if lf.sess == nil || lf.sess.Closed() {
		serverLive.Delete(k)
		return nil
	}
	lf.sess.MarkStolen()
	lf.sess.BumpFront()
	lf.sess.SetPullOff(true)
	if lf.stop != nil {
		lf.stop()
	}
	if lf.done != nil {
		select {
		case <-lf.done:
		case <-time.After(200 * time.Millisecond):
		}
	}
	return lf.sess
}

// helloInstance is Hello's instance_id, or "" if Hello does not decode.
func helloInstance(rest []byte) string {
	h, err := wire.DecodeHello(rest)
	if err != nil {
		return ""
	}
	return sessionInstance(h)
}

// takeParked removes and returns the parked mux for owner+inst, if it is
// still alive and within its hold time.
func takeParked(owner, inst string) *mux.Session {
	k := parkKey(owner, inst)
	if k == "" {
		return nil
	}
	v, ok := serverPark.Load(k)
	if !ok {
		return nil
	}
	p := v.(parkedMux)
	serverPark.Delete(k)
	if p.sess == nil || p.sess.Closed() || time.Now().After(p.until) {
		if p.sess != nil {
			p.sess.Close()
		}
		return nil
	}
	return p.sess
}

// parkServer parks ms for one gap_hold. A timer closes it if nobody adopted
// it by then; the timer checks it still owns the slot, because a newer park
// under the same key may have replaced it.
func parkServer(ms *mux.Session) {
	if ms == nil || ms.Closed() {
		return
	}
	inst := ms.Instance()
	if inst == "" || !ms.Holding() {
		log.Printf("loft: park drop inst=%q hold=%v owner=%q", inst, ms.Holding(), ms.Owner())
		ms.Close()
		return
	}
	k := parkKey(ms.Owner(), inst)
	d := gapHoldDuration()
	gen := parkGen.Add(1)
	serverPark.Store(k, parkedMux{sess: ms, until: time.Now().Add(d), gen: gen})
	metrics.IncHoldPark()
	log.Printf("loft: park inst=%q owner=%q gen=%d for %s", inst, ms.Owner(), gen, d)
	time.AfterFunc(d, func() {
		v, ok := serverPark.Load(k)
		if !ok {
			return
		}
		p := v.(parkedMux)
		if p.gen != gen {
			return
		}
		serverPark.Delete(k)
		if !p.sess.Closed() {
			p.sess.Close()
		}
	})
}

// dropServerMux is called when a node-side front ends: park if the client
// asked for hold, else close.
func dropServerMux(ms *mux.Session) {
	if ms == nil {
		return
	}
	if ms.TakeStolen() {
		return
	}
	ms.SetPullOff(true)
	k := parkKey(ms.Owner(), ms.Instance())
	if k != "" {
		if v, ok := serverLive.Load(k); ok {
			if v.(liveFront).sess == ms {
				serverLive.Delete(k)
			}
		}
	}
	if ms.Holding() {
		parkServer(ms)
		return
	}
	ms.Close()
}

// parker is a client front that can drop its connection without sending
// Leave, so the node parks the mux.
type parker interface {
	Park() error
}

// parkOrClose ends a client front: park when the front and node support it,
// else close (which sends Leave).
func parkOrClose(d Dialer) error {
	if d == nil {
		return nil
	}
	if s := d.Session(); s == nil || s.Closed() {
		return d.Close()
	}
	if p, ok := d.(parker); ok && clientHolds() {
		return p.Park()
	}
	return d.Close()
}
