package transport

// Controller hub: relay trunks Open hub:1 (HTTP/1.1) or hub:2 (HTTP/2);
// ctl:1 is fleet control. Member Open is overlay Handle or internet TCP.
//
// Every stream a client opens inside the mux names a target "host:port".
// On the node that target decides where the stream goes: to another member
// on the overlay, to the controller's own service addresses (only for a relay
// trunk), or out to the internet. hub and ctl are not real hosts; they are
// names reserved inside the mux between a relay and the controller.

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"golang.org/x/net/http2"

	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/wire"
)

// Hub is the controller HTTP handler that serves member fronts over a relay trunk.
// A relay does not run a member's loft session itself: it removes the public
// TLS and forwards the plain HTTP bytes to the controller through a hub:*
// stream, and the controller serves them with this handler as if they came
// in directly.
var Hub http.Handler

// hubCtxKey marks a request that arrived on a relay hub stream.
// RemoteAddr is not enough: HTTP/1.1 GET/WS is dummy "hub:1" (host lost),
// and H2 CONNECT is dummyAddr("h2") on both direct and hub.
type hubCtxKey struct{}

func viaHub(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(hubCtxKey{}).(bool)
	return v
}

func hubHandler(h http.Handler) http.Handler {
	if h == nil {
		return nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), hubCtxKey{}, true)))
	})
}

// pinStatusFront keeps only the owner front in Status. Empty Fronts would
// make attachNames fall back to h2,ws,quic,h3. A member that then 0x04-
// attached those would Open extra hub:* on the same trunk and handover()
// the Puller off the owner socket.
//
// Mask/decoy/canary/roster are the controller's TLS identity. Copying them
// onto the relay address makes later ClientHellos sid v3 against a mask-off
// terminator (splice). H2Conns>1 opens extra TLS, same poison.
func pinStatusFront(st *wire.Status, front string) {
	if st == nil || front == "" {
		return
	}
	keep := wire.FrontEP{Name: front}
	for _, e := range st.Fronts {
		if e.Name == front {
			keep = e
			break
		}
	}
	st.Fronts = []wire.FrontEP{keep}
	if bit := wire.CapForFront(front); bit != 0 {
		st.Caps = st.Caps&^wire.FrontBits | bit
	}
	st.MaskPub = nil
	st.Decoy = nil
	st.CanaryFlags = 0
	st.CanaryPad = 0
	st.H2Conns = 0
	st.Inflight = 1
	st.Roster = nil
	st.ListsSerial = 0
	st.ListsHash = nil
	st.Caps &^= wire.CapListsInline
	st.P2P = 0
	st.Caps &^= wire.CapP2P
}

// FleetCtl is the controller fleet (nil if this node is not a controller).
var FleetCtl *Fleet

// attachHello stamps hold and instance_id from Hello onto the mux.
// CapRelay is NOT applied here: a member Hello used to copy NodeCaps and
// become a trunk. Trunk role is applyRelayRole in finishStatus (token known).
// CapHold / instance_id stay so Park + 0x02 still reattach the mux.
func attachHello(ms *mux.Session, rest []byte) {
	if ms == nil || len(rest) == 0 {
		return
	}
	h, err := wire.DecodeHello(rest)
	if err != nil {
		return
	}
	if h.Caps.Has(wire.CapHold) {
		ms.SetHold(true)
	}
	if h.InstanceID != "" {
		ms.SetInstance(sessionInstance(h))
	}
}

// proxyStream routes one Open: overlay Handle, ctl:1, hub:*, or internet TCP.
// The overlay gets the first look, so overlay addresses never leak to the
// internet path. ctl and hub are refused on a session that is not a relay
// trunk. Internet TCP follows the egress rules for the member behind the
// session and is then copied both ways until either side ends.
func proxyStream(st *mux.Stream) {
	defer st.Close()
	target := st.Target()
	host, port, err := net.SplitHostPort(target)
	if err != nil || host == "" {
		st.Reset(wire.StreamRefused)
		return
	}
	if o := NetSwitch(); o != nil && o.Handle(st) {
		return
	}
	if host == wire.CtlHost {
		if !st.SessRelay() || FleetCtl == nil {
			st.Reset(wire.StreamRefused)
			return
		}
		FleetCtl.ServeCtl(st)
		return
	}
	if host == wire.HubHost {
		if !st.SessRelay() {
			st.Reset(wire.StreamRefused)
			return
		}
		serveHub(st, port)
		return
	}
	conn, err := dialOut(whoOf(st.Sess()), target)
	if err != nil {
		st.Reset(wire.StreamRefused)
		return
	}
	tuneTCP(conn)
	defer conn.Close()
	go func() { standRelay(conn, st); conn.Close() }()
	standRelay(st, conn)
}

// serveHub serves Hub on hub:2 as HTTP/2 or otherwise HTTP/1.1 over the stream.
// A Dist relay that missed ALPN still Opens hub:1 for GET/H2; the preface
// is sniffed so those clients are served HTTP/2 instead of HTTP/1.1.
func serveHub(st *mux.Stream, port string) {
	h := Hub
	if h == nil {
		st.Reset(wire.StreamRefused)
		return
	}
	h = hubHandler(h)
	c, h2 := hubConn(st, port == wire.HubH2Port)
	if h2 {
		H2HTTPServer().ServeConn(c, &http2.ServeConnOpts{Handler: h})
		return
	}
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ConnState: func(c net.Conn, st http.ConnState) {
			if st == http.StateActive || st == http.StateHijacked {
				_ = c.SetDeadline(time.Time{})
			}
		},
	}
	ln := &onceLn{c: c, ch: make(chan struct{})}
	_ = srv.Serve(ln)
}

// hubConn peeks the HTTP/2 preface so a hub:1 stream that is actually
// HTTP/2 (old relay, empty ALPN) still reaches ServeConn. Peeked bytes
// stay on the returned conn.
//
// HTTP/1.1 (WS/GET) must not keep a bufio.Reader on the stream: http.Server
// and websocket.Accept each bring one, and a 4096-byte peek buffer nested
// under Hijack leftover (golang/go#32314) desyncs inner WS (RSV bits).
func hubConn(st net.Conn, h2port bool) (net.Conn, bool) {
	br := bufio.NewReaderSize(st, len(h2Preface))
	_ = st.SetReadDeadline(time.Now().Add(10 * time.Second))
	head, err := br.Peek(len(h2Preface))
	_ = st.SetReadDeadline(time.Time{})
	h2 := h2port || (err == nil && bytes.Equal(head, []byte(h2Preface)))
	if h2 {
		// hubPeek has no ConnectionState: peekedConn's empty TLS state makes
		// http2.ServeConn GOAWAY (need h2 ALPN) on a mux stream.
		return net.Conn(&hubPeek{Conn: st, r: br}), true
	}
	n := br.Buffered()
	prefix := make([]byte, n)
	_, _ = io.ReadFull(br, prefix)
	return net.Conn(&hubPrefix{Conn: st, r: io.MultiReader(bytes.NewReader(prefix), st)}), false
}

// hubPeek reads peeked bytes. Unlike peekedConn it does not implement
// ConnectionState, so HTTP/2 ServeConn treats a hub stream as h2c.
type hubPeek struct {
	net.Conn
	r *bufio.Reader
}

func (p *hubPeek) Read(b []byte) (int, error) { return p.r.Read(b) }

// hubPrefix is peeked HTTP/1.1 bytes then the raw stream. No bufio.
type hubPrefix struct {
	net.Conn
	r io.Reader
}

func (p *hubPrefix) Read(b []byte) (int, error) { return p.r.Read(b) }

// onceLn is a net.Listener that Accepts the hub stream once, then blocks the
// next Accept until that connection closes, so http.Server.Serve returns.
//
// Why the wait, and why it matters: http.Server.Serve hands the first conn to
// its own goroutine, then loops and Accepts again. If that second Accept blocked
// forever, Serve would park forever too — one leaked goroutine (plus the server
// and the stream it pins) for every HTTP/1.1 hub or masked connection, growing
// without bound as WebSocket-front clients reconnect. The wrapper below closes
// ch when http.Server finishes the connection (its own defer closes the conn),
// which unblocks the second Accept; Serve then returns and nothing is retained.
type onceLn struct {
	c     net.Conn
	mu    sync.Mutex
	taken bool
	ch    chan struct{}
}

// Accept returns the hub stream (wrapped so its Close unblocks the listener)
// on the first call; later calls wait for that connection to close.
func (o *onceLn) Accept() (net.Conn, error) {
	o.mu.Lock()
	if o.taken {
		o.mu.Unlock()
		<-o.ch
		return nil, net.ErrClosed
	}
	o.taken = true
	c := o.c
	o.mu.Unlock()
	return &onceConn{Conn: c, ln: o}, nil
}

// Close unblocks Accept. Guarded by mu so two Closes cannot both reach the
// default branch and close ch twice (which would panic).
func (o *onceLn) Close() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	select {
	case <-o.ch:
	default:
		close(o.ch)
	}
	return nil
}

// onceConn is the single connection onceLn hands out. When http.Server is done
// with it (connection closed), its Close also closes the listener, so the
// parked second Accept returns and Serve exits.
type onceConn struct {
	net.Conn
	ln *onceLn
}

// Close closes the underlying stream, then unblocks the listener.
func (c *onceConn) Close() error {
	err := c.Conn.Close()
	_ = c.ln.Close()
	return err
}

// Addr is the hub stream's local address.
func (o *onceLn) Addr() net.Addr { return o.c.LocalAddr() }
