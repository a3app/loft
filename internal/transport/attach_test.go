package transport

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a3app/loft/internal/config"
	ecrypto "github.com/a3app/loft/internal/crypto"
	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/wire"
)

func attachGET(t *testing.T, token string, caps wire.Cap) (*GET, *GETServer, *httptest.Server) {
	t.Helper()
	isolateTestMux(t)
	gs := NewGETServer(token, "/static/v3/build")
	gs.Info = NodeInfo{Token: []byte(token), Caps: caps}
	ts := httptest.NewServer(http.HandlerFunc(gs.ServeHTTP))
	t.Cleanup(ts.Close)
	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: ts.URL, Path: "/static/v3/build",
		Fingerprint: "go", HeaderBudget: 4096, Inflight: 1, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	g.offer = caps
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	t.Cleanup(cancel)
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	return g, gs, ts
}

func attachH2(t *testing.T, g *GET, gs *GETServer) {
	t.Helper()
	h2url := startH2L3(t, &H2Server{Info: gs.Info, Path: "/api/v1/tunnel", Seen: gs.Seen})
	o := attachOutbound(g.cfg, wire.FrontH2, g.fronts)
	o.URL = h2url
	o.Insecure = true
	o.Fingerprint = "go"
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	parent, stream, _, _, err := dialH2CONNECT(ctx, o, g.token)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.runAttach(ctx, pairCloser{ReadWriteCloser: stream, extra: parent}, wire.FrontH2); err != nil {
		t.Fatal(err)
	}
	if !g.attachLive.Load() {
		t.Fatal("attach not live")
	}
}

func pingEcho(t *testing.T, g *GET, addr, want string) {
	t.Helper()
	c, err := g.Open(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Write([]byte(want)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, len(want))
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != want {
		t.Fatalf("echo %q %v", buf, err)
	}
}

func TestGETStatusTicket(t *testing.T) {
	const token = "test-token-please-change"
	g, _, _ := attachGET(t, token, wire.CapGET|wire.CapTicket|wire.CapStatus)
	if string(g.ticket) != g.sid || !validGETSID(g.sid) {
		t.Fatalf("ticket %q sid %q", g.ticket, g.sid)
	}
	if len(g.fronts) != 1 || g.fronts[0].Name != wire.FrontGET || g.fronts[0].Path != "/static/v3/build" {
		t.Fatalf("fronts %+v", g.fronts)
	}
}

func TestNodeInfoStatusFronts(t *testing.T) {
	n := NodeInfo{
		Caps:    wire.CapGET | wire.CapWS | wire.CapH2 | wire.CapQUIC | wire.CapStatus,
		GetPath: "/portal/assets",
		WSPath:  "/portal/sync",
		H2Path:  "/portal/tunnel",
	}
	st := n.Status("")
	if len(st.Fronts) != 4 {
		t.Fatalf("fronts %d %+v", len(st.Fronts), st.Fronts)
	}
	if st.Fronts[0].Name != wire.FrontGET || st.Fronts[0].Path != "/portal/assets" {
		t.Fatalf("get %+v", st.Fronts[0])
	}
	if st.Fronts[1].Path != "/portal/sync" || st.Fronts[2].Path != "/portal/tunnel" {
		t.Fatalf("%+v", st.Fronts)
	}
	if st.Fronts[3].Name != wire.FrontQUIC || st.Fronts[3].Path != "" {
		t.Fatalf("quic %+v", st.Fronts[3])
	}

	n.Caps |= wire.CapL3
	st = n.Status("")
	if len(st.Fronts) != 5 {
		t.Fatalf("with l3 fronts %d %+v", len(st.Fronts), st.Fronts)
	}
	last := st.Fronts[len(st.Fronts)-1]
	if last.Name != wire.FrontL3 || last.Path != "/portal/tunnel" {
		t.Fatalf("l3 %+v", last)
	}
}

func TestNodeInfoStatusDecoyAdvertise(t *testing.T) {
	n := NodeInfo{Decoy: []string{"127.0.0.1:8443"}, Advertise: "https://hello.loft.cx"}
	st := n.Status("")
	if len(st.Decoy) != 1 || st.Decoy[0] != "hello.loft.cx:443" {
		t.Fatalf("decoy %+v", st.Decoy)
	}
	n.Decoy = []string{"origin.example:443"}
	st = n.Status("")
	if len(st.Decoy) != 1 || st.Decoy[0] != "origin.example:443" {
		t.Fatalf("public %+v", st.Decoy)
	}
}

func TestAttachOutboundUsesStatusPath(t *testing.T) {
	SetDirectNode("")
	get := config.Outbound{Type: "get", URL: "https://example.com"}
	learned := []wire.FrontEP{
		{Name: wire.FrontH2, Path: "/portal/api/tunnel"},
		{Name: wire.FrontWS, Path: "/portal/api/sync"},
	}
	h2 := attachOutbound(get, wire.FrontH2, learned)
	if h2.Path != "/portal/api/tunnel" || h2.URL != "https://example.com" {
		t.Fatalf("h2 %+v", h2)
	}
	ws := attachOutbound(get, wire.FrontWS, learned)
	if ws.URL != "wss://example.com/portal/api/sync" {
		t.Fatalf("ws %q", ws.URL)
	}
	def := attachOutbound(get, wire.FrontH2, nil)
	if def.Path != config.DefaultH2Path {
		t.Fatalf("default %q", def.Path)
	}
	evil := attachOutbound(get, wire.FrontWS, []wire.FrontEP{
		{Name: wire.FrontWS, Path: "/portal/api/sync", URL: "wss://evil.example/x"},
	})
	if evil.URL != "wss://example.com/portal/api/sync" {
		t.Fatalf("status url %q", evil.URL)
	}
	at := attachOutbound(get, wire.FrontWS, []wire.FrontEP{
		{Name: wire.FrontWS, Path: "@evil.example/x"},
	})
	if at.URL != "wss://example.com"+config.DefaultWSPath {
		t.Fatalf("at-path %q", at.URL)
	}
}

func TestAttachOutboundDirectNode(t *testing.T) {
	SetDirectNode("https://loft.example:444")
	t.Cleanup(func() { SetDirectNode("") })
	get := config.Outbound{Type: "get", URL: "https://cdn.example", CDN: "yandex"}
	h2 := attachOutbound(get, wire.FrontH2, nil)
	if !strings.Contains(h2.URL, "loft.example:444") || strings.Contains(h2.URL, "cdn.example") {
		t.Fatalf("h2 url %q", h2.URL)
	}
	ws := attachOutbound(get, wire.FrontWS, nil)
	if !strings.Contains(ws.URL, "loft.example:444") || strings.Contains(ws.URL, "cdn.example") {
		t.Fatalf("ws url %q", ws.URL)
	}
}

func TestAttachNoTicketSkipsExtras(t *testing.T) {
	const token = "test-token-please-change"
	g, _, _ := attachGET(t, token, wire.CapGET|wire.CapStatus)
	g.attachExtras(context.Background())
	if g.attachLive.Load() {
		t.Fatal("attached without ticket cap")
	}
}

func TestAttachExtrasStandFanOff(t *testing.T) {
	t.Setenv("LOFT_STAND_FAN", "off")
	const token = "test-token-please-change"
	g, _, _ := attachGET(t, token, wire.CapGET|wire.CapWS|wire.CapTicket|wire.CapStatus)
	if len(g.attachNames()) == 0 {
		t.Fatal("would attach")
	}
	t0 := time.Now()
	g.attachExtras(context.Background())
	if time.Since(t0) > 200*time.Millisecond {
		t.Fatal("dialed extras")
	}
	if g.attachLive.Load() || g.attaching.Load() {
		t.Fatal("attached")
	}
}

func TestAttachH2SameSession(t *testing.T) {
	echo := echoTCP(t)
	const token = "test-token-please-change"
	caps := wire.CapGET | wire.CapH2 | wire.CapTicket | wire.CapStatus | wire.CapHold
	g, gs, _ := attachGET(t, token, caps)
	attachH2(t, g, gs)
	pingEcho(t, g, echo.Addr().String(), "ping")
}

func TestAttachRejectsBadHMACAndReplay(t *testing.T) {
	const token = "test-token-please-change"
	caps := wire.CapGET | wire.CapH2 | wire.CapTicket | wire.CapStatus
	g, _, _ := attachGET(t, token, caps)
	sa, ca := net.Pipe()
	t.Cleanup(func() { _ = sa.Close(); _ = ca.Close() })
	go func() {
		blob, err := readMsg(sa)
		if err != nil {
			return
		}
		serveAttach(sa, blob, wire.FrontH2, nil)
	}()
	badKey := make([]byte, 32)
	copy(badKey, g.key)
	badKey[0] ^= 0xff
	blob, err := ecrypto.MakeAttach(badKey, g.sid, wire.FrontH2)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeMsg(ca, blob); err != nil {
		t.Fatal(err)
	}
	_ = ca.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := readMsg(ca); err == nil {
		t.Fatal("bad hmac attached")
	}

	sa2, ca2 := net.Pipe()
	t.Cleanup(func() { _ = sa2.Close(); _ = ca2.Close() })
	go func() {
		blob, err := readMsg(sa2)
		if err != nil {
			return
		}
		serveAttach(sa2, blob, wire.FrontH2, nil)
	}()
	good, err := ecrypto.MakeAttach(g.key, g.sid, wire.FrontH2)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeMsg(ca2, good); err != nil {
		t.Fatal(err)
	}
	_ = ca2.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := readMsg(ca2); err != nil {
		t.Fatal(err)
	}
	sa3, ca3 := net.Pipe()
	t.Cleanup(func() { _ = sa3.Close(); _ = ca3.Close() })
	go func() {
		serveAttach(sa3, good, wire.FrontH2, nil)
	}()
	_ = ca3.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := readMsg(ca3); err == nil {
		t.Fatal("replay attached")
	}
}

func TestAttachFrontMismatch(t *testing.T) {
	const token = "test-token-please-change"
	g, _, _ := attachGET(t, token, wire.CapGET|wire.CapTicket|wire.CapStatus)
	blob, err := ecrypto.MakeAttach(g.key, g.sid, wire.FrontWS)
	if err != nil {
		t.Fatal(err)
	}
	sa, ca := net.Pipe()
	t.Cleanup(func() { _ = sa.Close(); _ = ca.Close() })
	go func() {
		b, err := readMsg(sa)
		if err != nil {
			return
		}
		serveAttach(sa, b, wire.FrontH2, nil)
	}()
	if err := writeMsg(ca, blob); err != nil {
		t.Fatal(err)
	}
	_ = ca.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := readMsg(ca); err == nil {
		t.Fatal("ws blob on h2 attached")
	}
}

func TestAttachDropFallsBackToGET(t *testing.T) {
	echo := echoTCP(t)
	const token = "test-token-please-change"
	caps := wire.CapGET | wire.CapH2 | wire.CapTicket | wire.CapStatus | wire.CapHold
	g, gs, _ := attachGET(t, token, caps)
	attachH2(t, g, gs)
	g.closeAttach()
	deadline := time.Now().Add(2 * time.Second)
	for g.attachLive.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	pingEcho(t, g, echo.Addr().String(), "pong")
}

func TestAttachWSSameSession(t *testing.T) {
	echo := echoTCP(t)
	const token = "test-token-please-change"
	caps := wire.CapGET | wire.CapWS | wire.CapTicket | wire.CapStatus | wire.CapHold
	g, gs, _ := attachGET(t, token, caps)
	hs := httptest.NewServer(&WSSServer{Token: []byte(token), Info: gs.Info, Seen: gs.Seen})
	t.Cleanup(hs.Close)
	o := attachOutbound(g.cfg, wire.FrontWS, g.fronts)
	o.URL = "ws" + strings.TrimPrefix(hs.URL, "http")
	o.Insecure = true
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := g.attachWS(ctx, o); err != nil {
		t.Fatal(err)
	}
	if !g.attachLive.Load() {
		t.Fatal("ws attach not live")
	}
	pingEcho(t, g, echo.Addr().String(), "ping-ws")
}

// TestWSTicketAttachesH2 is a WS 0x02 that owns the mux. Status.ticket is a
// fresh sid. H2 joins with 0x04. Echo stays up after the H2 lane drops.
func TestWSTicketAttachesH2(t *testing.T) {
	echo := echoTCP(t)
	const token = "test-token-please-change"
	caps := wire.CapWS | wire.CapH2 | wire.CapTicket | wire.CapStatus | wire.CapHold
	info := NodeInfo{Token: []byte(token), Caps: caps}
	seen := ecrypto.NewNonces()
	hs := httptest.NewServer(&WSSServer{Token: []byte(token), Info: info, Seen: seen})
	t.Cleanup(hs.Close)
	h2url := startH2L3(t, &H2Server{Info: info, Path: "/api/v1/tunnel", Seen: seen})
	SetDirectNode(h2url)
	t.Cleanup(func() { SetDirectNode("") })

	w := NewWSS(token, config.Outbound{
		Type: "ws", URL: "ws" + strings.TrimPrefix(hs.URL, "http"),
		Fingerprint: "go", Insecure: true,
	})
	w.offer = caps
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := w.Start(ctx); err != nil {
		t.Fatal(err)
	}
	cancel()
	t.Cleanup(func() { _ = w.Close() })
	if w.lanes == nil || !validGETSID(string(w.lanes.ticket)) {
		t.Fatalf("ws ticket %q", ticketOf(w))
	}
	// finishAttach sets attachLive before it publishes the front names.
	// Wait for this session's complete set of fronts after each transition.
	waitBulk := func(timeout time.Duration, want ...string) {
		t.Helper()
		slices.Sort(want)
		deadline := time.Now().Add(timeout)
		for {
			active := w.lanes.attachLive.Load()
			owner := liveOwner.Load() == w.lanes
			bulk := LiveBulk()
			got := strings.Split(bulk, "+")
			slices.Sort(got)
			if active && owner && slices.Equal(got, want) {
				return
			}
			if !time.Now().Before(deadline) {
				t.Fatalf("want fronts %v, got bulk %q (active=%t, owner=%t)", want, bulk, active, owner)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	waitBulk(3*time.Second, wire.FrontWS, wire.FrontH2)
	c, err := w.Open(echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Write([]byte("ping-ws")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 7)
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "ping-ws" {
		t.Fatalf("echo %q %v", buf, err)
	}

	w.lanes.attachMu.Lock()
	var h2 io.Closer
	for _, ln := range w.lanes.lanes {
		if ln != nil && ln.front == wire.FrontH2 {
			h2 = ln.conn
		}
	}
	w.lanes.attachMu.Unlock()
	if h2 == nil {
		t.Fatal("no h2 lane")
	}
	_ = h2.Close()
	waitBulk(2*time.Second, wire.FrontWS)
	if _, err := c.Write([]byte("ping-go")); err != nil {
		t.Fatal(err)
	}
	buf = make([]byte, 7)
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "ping-go" {
		t.Fatalf("echo after drop %q %v", buf, err)
	}
}

func ticketOf(w *WSS) string {
	if w == nil || w.lanes == nil {
		return ""
	}
	return string(w.lanes.ticket)
}

func TestAttachExtrasSkippedWithoutCapTicket(t *testing.T) {
	const token = "test-token-please-change"
	g, _, _ := attachGET(t, token, wire.CapGET|wire.CapH2|wire.CapStatus)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	g.attachExtras(ctx)
	if g.attachLive.Load() {
		t.Fatal("auto-attach without CapTicket")
	}
}

// TestStartBulkLanesSkipsRelay: a CapRelay Hello must not 0x04-attach; that
// handover()s the trunk Puller and ctl:1 dies.
func TestStartBulkLanesSkipsRelay(t *testing.T) {
	st := wire.Status{
		Caps:   wire.CapTicket | wire.CapWS | wire.CapH2,
		Ticket: []byte("0123456789abcdef01234567"),
		Fronts: []wire.FrontEP{{Name: wire.FrontH2}},
	}
	key := make([]byte, 32)
	done := make(chan struct{})
	g := startBulkLanes(context.Background(), wire.FrontWS, config.Outbound{}, []byte("tok"), key, st, wire.CapRelay|wire.CapHold, mux.NewClient(), done, nil, nil)
	if g != nil {
		t.Fatal("relay trunk armed bulk lanes")
	}
}

func TestPinStatusFrontKeepsOwner(t *testing.T) {
	st := wire.Status{
		Caps:         wire.CapGET | wire.CapWS | wire.CapH2 | wire.CapTicket | wire.CapHold | wire.CapListsInline | wire.CapP2P,
		MaskPub:      make([]byte, 32),
		Decoy:        []string{"hello.loft.cx:443"},
		CanaryFlags:  1,
		CanaryPad:    8,
		H2Conns:      4,
		P2P:          1,
		Roster:       []byte{1, 2, 3},
		ListsSerial:  9,
		ListsHash:    make([]byte, 32),
		Fronts: []wire.FrontEP{
			{Name: wire.FrontGET, Path: "/static/v3/build"},
			{Name: wire.FrontWS, Path: "/api/v1/sync"},
			{Name: wire.FrontH2, Path: "/api/v1/tunnel"},
		},
	}
	pinStatusFront(&st, wire.FrontGET)
	if len(st.Fronts) != 1 || st.Fronts[0].Name != wire.FrontGET || st.Fronts[0].Path != "/static/v3/build" {
		t.Fatalf("fronts %+v", st.Fronts)
	}
	if !st.Caps.Has(wire.CapGET) || !st.Caps.Has(wire.CapTicket) || !st.Caps.Has(wire.CapHold) {
		t.Fatalf("caps %v", st.Caps)
	}
	if st.Caps.Has(wire.CapWS) || st.Caps.Has(wire.CapH2) {
		t.Fatalf("extra front caps %v", st.Caps)
	}
	if len(st.MaskPub) != 0 || len(st.Decoy) != 0 || st.CanaryFlags != 0 || st.CanaryPad != 0 || st.H2Conns != 0 || st.Inflight != 1 || st.Roster != nil || st.ListsSerial != 0 || len(st.ListsHash) != 0 || st.Caps.Has(wire.CapListsInline) || st.P2P != 0 || st.Caps.Has(wire.CapP2P) {
		t.Fatalf("hub identity %+v", st)
	}
	pinStatusFront(nil, wire.FrontWS)
	pinStatusFront(&st, "")
	if st.Fronts[0].Name != wire.FrontGET {
		t.Fatal("empty front rewrote")
	}
	missing := wire.Status{Caps: wire.CapH2 | wire.CapWS}
	pinStatusFront(&missing, wire.FrontWS)
	if len(missing.Fronts) != 1 || missing.Fronts[0].Name != wire.FrontWS {
		t.Fatalf("synthesized %+v", missing.Fronts)
	}
}

func TestAttachNamesOwnerOnly(t *testing.T) {
	g := &GET{ownerFront: wire.FrontWS, fronts: []wire.FrontEP{{Name: wire.FrontWS}}}
	if names := g.attachNames(); len(names) != 0 {
		t.Fatalf("owner-only %v", names)
	}
	g.fronts = []wire.FrontEP{{Name: wire.FrontGET}, {Name: wire.FrontWS}}
	if names := g.attachNames(); len(names) != 0 {
		t.Fatalf("get+owner %v", names)
	}
	g.ownerFront = wire.FrontGET
	g.fronts = []wire.FrontEP{{Name: wire.FrontGET}, {Name: wire.FrontWS}, {Name: wire.FrontH2}}
	names := g.attachNames()
	if len(names) != 2 || names[0] != wire.FrontWS || names[1] != wire.FrontH2 {
		t.Fatalf("direct extras %v", names)
	}
	if ownerOnlyFronts(nil, wire.FrontWS) || ownerOnlyFronts([]wire.FrontEP{}, wire.FrontWS) {
		t.Fatal("empty Fronts is fallback extras")
	}
	if !ownerOnlyFronts([]wire.FrontEP{{Name: wire.FrontWS}}, wire.FrontWS) {
		t.Fatal("ws-only")
	}
	if ownerOnlyFronts([]wire.FrontEP{{Name: wire.FrontWS}, {Name: wire.FrontH2}}, wire.FrontWS) {
		t.Fatal("ws+h2")
	}
}

func TestStartBulkLanesSkipsOwnerOnlyFronts(t *testing.T) {
	st := wire.Status{
		Caps:   wire.CapTicket | wire.CapWS | wire.CapH2,
		Ticket: []byte("0123456789abcdef01234567"),
		Fronts: []wire.FrontEP{{Name: wire.FrontWS}},
	}
	key := make([]byte, 32)
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	g := startBulkLanes(context.Background(), wire.FrontWS, config.Outbound{}, []byte("tok"), key, st, wire.CapWS|wire.CapH2, mux.NewClient(), done, nil, nil)
	if g != nil {
		t.Fatal("owner-only Status armed bulk lanes")
	}
	st.Fronts = []wire.FrontEP{{Name: wire.FrontWS}, {Name: wire.FrontH2}}
	g = startBulkLanes(context.Background(), wire.FrontWS, config.Outbound{}, []byte("tok"), key, st, wire.CapWS|wire.CapH2, mux.NewClient(), done, nil, nil)
	if g == nil {
		t.Fatal("direct extra fronts skipped")
	}
}

func TestGETStatusViaHubPinsOwner(t *testing.T) {
	const token = "test-token-please-change"
	caps := wire.CapGET | wire.CapWS | wire.CapH2 | wire.CapTicket | wire.CapStatus
	gs := NewGETServer(token, "/static/v3/build")
	gs.Info = NodeInfo{Token: []byte(token), Caps: caps, GetPath: "/static/v3/build"}
	ts := httptest.NewServer(hubHandler(http.HandlerFunc(gs.ServeHTTP)))
	t.Cleanup(ts.Close)
	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: ts.URL, Path: "/static/v3/build",
		Fingerprint: "go", HeaderBudget: 4096, Inflight: 48, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	g.offer = caps
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	t.Cleanup(cancel)
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	if len(g.fronts) != 1 || g.fronts[0].Name != wire.FrontGET {
		t.Fatalf("hub fronts %+v", g.fronts)
	}
	if g.caps.Has(wire.CapWS) || g.caps.Has(wire.CapH2) {
		t.Fatalf("hub Caps listed extras %v", g.caps)
	}
	if !g.caps.Has(wire.CapGET) || !g.caps.Has(wire.CapTicket) {
		t.Fatalf("hub Caps lost owner %v", g.caps)
	}
	if len(g.attachNames()) != 0 {
		t.Fatalf("would attach %v", g.attachNames())
	}
	if g.cfg.Inflight != 1 || g.liveInflight.Load() != 1 {
		t.Fatalf("hub inflight cfg=%d live=%d", g.cfg.Inflight, g.liveInflight.Load())
	}
}

func TestGETStatusDirectKeepsFronts(t *testing.T) {
	const token = "test-token-please-change"
	caps := wire.CapGET | wire.CapWS | wire.CapH2 | wire.CapTicket | wire.CapStatus
	g, _, _ := attachGET(t, token, caps)
	if len(g.fronts) < 3 {
		t.Fatalf("direct fronts %+v", g.fronts)
	}
	if len(g.attachNames()) == 0 {
		t.Fatal("direct GET skipped extras")
	}
}

func TestServeRawAsHubRefusesAttach(t *testing.T) {
	sa, ca := net.Pipe()
	t.Cleanup(func() { _ = sa.Close(); _ = ca.Close() })
	done := make(chan struct{})
	go func() {
		defer close(done)
		serveRawAs(sa, NodeInfo{Caps: wire.CapH2 | wire.CapWS | wire.CapTicket}, nil, wire.FrontH2, nil, true)
	}()
	blob, err := ecrypto.MakeAttach(make([]byte, 32), "0123456789abcdef01234567", wire.FrontH2)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeMsg(ca, blob); err != nil {
		t.Fatal(err)
	}
	_ = ca.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := readMsg(ca); err == nil {
		t.Fatal("hub 0x04 attached")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("serveRawAs hung")
	}
}

func TestHubHandlerMarksViaHub(t *testing.T) {
	var hub, direct bool
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if viaHub(r.Context()) {
			hub = true
		} else {
			direct = true
		}
		w.WriteHeader(http.StatusOK)
	})
	ts := httptest.NewServer(hubHandler(h))
	t.Cleanup(ts.Close)
	resp, err := http.Get(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !hub {
		t.Fatal("hub request unmarked")
	}
	ts2 := httptest.NewServer(h)
	t.Cleanup(ts2.Close)
	resp, err = http.Get(ts2.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !direct {
		t.Fatal("direct request marked hub")
	}
}
