package transport

// GET front tests: handshake, seq order, Leave, idle pacing, and RTT.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/a3app/loft/internal/cdn"
	"github.com/a3app/loft/internal/config"
	ecrypto "github.com/a3app/loft/internal/crypto"
	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/internal/testcfg"
	"github.com/a3app/loft/internal/wire"
)

// The nonce prefix of a data cookie can match the auth tag for the
// entire session. Verify the proof without touching the server's replay cache.
func cookieHandshake(r *http.Request, token []byte) bool {
	c := r.Header.Get("Cookie")
	if !strings.HasPrefix(c, "session=") {
		return false
	}
	blob, err := wire.DecodeUplink(strings.TrimPrefix(c, "session="))
	if err != nil {
		return false
	}
	_, _, err = ecrypto.CheckAuth(token, blob, nil)
	return err == nil
}

func TestCookieHandshakeRequiresValidProof(t *testing.T) {
	token := []byte("test-token-please-change")
	proof, _, _, err := ecrypto.MakeAuth(token)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Cookie", "session="+wire.EncodeUplink(proof, wire.UplinkBase64))
	if !cookieHandshake(r, token) {
		t.Fatal("valid handshake missed")
	}
	// Keep the tag and length, but invalidate the proof.
	proof[len(proof)-1] ^= 1
	for _, enc := range []byte{wire.UplinkBase64, wire.UplinkCookie85} {
		r.Header.Set("Cookie", "session="+wire.EncodeUplink(proof, enc))
		if cookieHandshake(r, token) {
			t.Fatalf("accepted invalid proof with encoding %d", enc)
		}
	}
}

// TestGETEcho opens a mux TCP echo through the GET front.
func TestGETEcho(t *testing.T) {
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(c)
		}
	}()

	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	ts := httptest.NewServer(http.HandlerFunc(gs.ServeHTTP))
	defer ts.Close()

	g, err := NewGET(token, config.Outbound{
		Type:         "get",
		URL:          ts.URL,
		Path:         "/static/v3/build",
		Fingerprint:  "go",
		HeaderBudget: 4096,
		Inflight:     2,
		Insecure:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	conn, err := g.Open(echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte("ping-get")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 8)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatal(err)
	}
	if string(buf) != "ping-get" {
		t.Fatalf("got %q", buf)
	}
}

// TestGETRejectsLegacyV1Handshake: HMAC-only 0x02, path new, X-Auth are 404.
func TestGETRejectsLegacyV1Handshake(t *testing.T) {
	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	ts := httptest.NewServer(http.HandlerFunc(gs.ServeHTTP))
	defer ts.Close()

	nonce := []byte("1234567890abcdef")
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write(nonce)
	proof := append([]byte{0x02}, nonce...)
	proof = append(proof, mac.Sum(nil)[:16]...)
	h := wire.Hello{InstanceID: "legacy-phone", Caps: wire.MemberCaps}
	auth := append(proof, h.Encode()...)

	req, err := http.NewRequest(http.MethodGet, ts.URL+"/static/v3/build/new/1.js", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", "session="+wire.EncodeUplink(auth, 0))
	req.Header.Set("X-Auth", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status %d", resp.StatusCode)
	}
}

// TestGETHandshakeClientSID: 0x02 Cookie, sid in the path, no X-Auth.
// Handshake still works when the edge hides X-Session.
func TestGETHandshakeClientSID(t *testing.T) {
	isolateTestMux(t)
	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	var sawAuth, sawRID atomic.Bool
	var pathSID atomic.Value
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Auth") != "" {
			sawAuth.Store(true)
		}
		if r.Header.Get("X-Request-Id") != "" {
			sawRID.Store(true)
		}
		if cookieHandshake(r, gs.Token) {
			sid, _ := parseGETPath("/static/v3/build", r.URL.Path)
			pathSID.Store(sid)
		}
		rec := httptest.NewRecorder()
		gs.ServeHTTP(rec, r)
		for k, vv := range rec.Header() {
			if k == "X-Session" {
				continue
			}
			w.Header()[k] = vv
		}
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	}))
	defer ts.Close()
	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: ts.URL, Path: "/static/v3/build",
		Fingerprint: "go", HeaderBudget: 4096, Inflight: 1, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	if sawAuth.Load() {
		t.Fatal("client still sends X-Auth")
	}
	if sawRID.Load() {
		t.Fatal("client still sends X-Request-Id")
	}
	sid, _ := pathSID.Load().(string)
	if !validGETSID(sid) {
		t.Fatalf("path sid %q", sid)
	}
	if g.sid != sid {
		t.Fatalf("client sid %q path %q", g.sid, sid)
	}
}

// TestGETLargeEchoInflight echoes a large payload with inflight > 1.
func TestGETLargeEchoInflight(t *testing.T) {
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(c)
		}
	}()

	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	ts := httptest.NewServer(http.HandlerFunc(gs.ServeHTTP))
	defer ts.Close()

	g, err := NewGET(token, config.Outbound{
		Type:         "get",
		URL:          ts.URL,
		Path:         "/static/v3/build",
		Fingerprint:  "go",
		HeaderBudget: 4096,
		Inflight:     4,
		Insecure:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	conn, err := g.Open(echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(12 * time.Second))
	payload := make([]byte, 32*1024)
	for i := range payload {
		payload[i] = byte(i)
	}
	errc := make(chan error, 1)
	go func() {
		_, err := conn.Write(payload)
		errc <- err
	}()
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatal(err)
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("mismatch n=%d first=%d", len(got), got[0])
	}
}

// TestGETDelayedWrite echoes after the origin pauses mid-stream.
func TestGETDelayedWrite(t *testing.T) {
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(c)
		}
	}()

	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	ts := httptest.NewServer(http.HandlerFunc(gs.ServeHTTP))
	defer ts.Close()

	g, err := NewGET(token, config.Outbound{
		Type:         "get",
		URL:          ts.URL,
		Path:         "/static/v3/build",
		Fingerprint:  "go",
		HeaderBudget: 4096,
		Inflight:     4,
		Insecure:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	conn, err := g.Open(echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	time.Sleep(300 * time.Millisecond)
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte("ping-get")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 8)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatal(err)
	}
	if string(buf) != "ping-get" {
		t.Fatalf("got %q", buf)
	}
}

// TestGETLargeEcho echoes a large payload on the GET front.
func TestGETLargeEcho(t *testing.T) {
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(c)
		}
	}()

	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	ts := httptest.NewServer(http.HandlerFunc(gs.ServeHTTP))
	defer ts.Close()

	g, err := NewGET(token, config.Outbound{
		Type:         "get",
		URL:          ts.URL,
		Path:         "/static/v3/build",
		Fingerprint:  "go",
		HeaderBudget: 4096,
		Inflight:     2,
		Insecure:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	conn, err := g.Open(echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	want := make([]byte, 40<<10)
	for i := range want {
		want[i] = byte(i * 3)
	}
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := conn.Write(want); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(want))
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatal("large get mismatch")
	}
}

// TestGETPushOrderedDropsLateSeq drops a late body after an empty hole for that seq.
func TestGETPushOrderedDropsLateSeq(t *testing.T) {
	g := &GET{sess: mux.NewClient(), held: map[uint64][]wire.Frame{}, nextSeq: 2}
	g.started.Store(true)
	dg := func(s string) wire.Frame {
		return wire.Frame{Cmd: wire.CmdDgram, Payload: append(mux.EncodeTarget("1.2.3.4", 53), s...)}
	}
	// finishMux(empty) on a timed-out GET used to advance nextSeq. The real
	// body for that seq then arrived late and was dropped — TLS hole.
	g.pushOrdered(2, nil)
	g.pushOrdered(2, []wire.Frame{dg("lost")})
	g.pushOrdered(3, []wire.Frame{dg("ok")})
	_, data, err := g.sess.ReadDgram()
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "ok" {
		t.Fatalf("got %q (late seq after empty hole leaked)", data)
	}
}

func TestGETPipelineSlotCapsInflight(t *testing.T) {
	g := &GET{cfg: config.Outbound{Inflight: 4}}
	g.seq.Store(10)
	g.nextSeq = 7 // ahead = 10-7+1 = 4
	if g.pipelineSlot() {
		t.Fatal("ahead==inflight")
	}
	g.nextSeq = 8 // ahead = 3
	if !g.pipelineSlot() {
		t.Fatal("ahead<inflight")
	}
}

// TestGETPushOrdered applies held downlink in GET seq order.
func TestGETPushOrdered(t *testing.T) {
	g := &GET{sess: mux.NewClient(), held: map[uint64][]wire.Frame{}, nextSeq: 2}
	g.started.Store(true)
	dg := func(s string) wire.Frame {
		return wire.Frame{Cmd: wire.CmdDgram, Payload: append(mux.EncodeTarget("1.2.3.4", 53), s...)}
	}
	g.pushOrdered(4, []wire.Frame{dg("c")})
	g.pushOrdered(3, []wire.Frame{dg("b")})
	select {
	case <-time.After(20 * time.Millisecond):
	default:
	}
	g.pushOrdered(2, []wire.Frame{dg("a")})
	var got string
	for i := 0; i < 3; i++ {
		_, data, err := g.sess.ReadDgram()
		if err != nil {
			t.Fatal(err)
		}
		got += string(data)
	}
	if got != "abc" {
		t.Fatalf("order %q", got)
	}
}

// TestGETLeaveDropsSession forgets the GET session after Close sends CmdLeave.
func TestGETLeaveDropsSession(t *testing.T) {
	isolateTestMux(t)
	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	ts := httptest.NewServer(http.HandlerFunc(gs.ServeHTTP))
	defer ts.Close()

	g, err := NewGET(token, config.Outbound{
		Type:         "get",
		URL:          ts.URL,
		Path:         "/static/v3/build",
		Fingerprint:  "go",
		HeaderBudget: 4096,
		Inflight:     2,
		Insecure:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	gs.mu.Lock()
	n := len(gs.sessions)
	gs.mu.Unlock()
	if n != 1 {
		t.Fatalf("sessions after start: %d", n)
	}
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		gs.mu.Lock()
		n = len(gs.sessions)
		gs.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("GET session still live after leave: %d", n)
}

// TestGETIdleDropsSession forgets a GET sid after idle_ms with no further GET.
func TestGETIdleDropsSession(t *testing.T) {
	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	gs.idle = 80 * time.Millisecond
	ts := httptest.NewServer(http.HandlerFunc(gs.ServeHTTP))
	defer ts.Close()

	g, err := NewGET(token, config.Outbound{
		Type:         "get",
		URL:          ts.URL,
		Path:         "/static/v3/build",
		Fingerprint:  "go",
		HeaderBudget: 4096,
		Inflight:     2,
		Insecure:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	if g.stop != nil {
		g.stop()
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		gs.mu.Lock()
		n := len(gs.sessions)
		gs.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	gs.mu.Lock()
	n := len(gs.sessions)
	gs.mu.Unlock()
	t.Fatalf("GET session still live after idle: %d", n)
}

// TestGETCloseAfterHandoverSkipsLeave: Holder.Set closes the old front
// after the next Start. Leave must not drop the server session.
func TestGETCloseAfterHandoverSkipsLeave(t *testing.T) {
	isolateTestMux(t)
	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	gs.Info.Caps = wire.CapHold
	ts := httptest.NewServer(http.HandlerFunc(gs.ServeHTTP))
	defer ts.Close()

	g, err := NewGET(token, config.Outbound{
		Type:         "get",
		URL:          ts.URL,
		Path:         "/static/v3/build",
		Fingerprint:  "go",
		HeaderBudget: 4096,
		Inflight:     2,
		Insecure:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	sess := g.sess
	_, _ = takeClientHold("")
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	if sess.Closed() {
		t.Fatal("mux closed")
	}
	time.Sleep(200 * time.Millisecond)
	gs.mu.Lock()
	n := len(gs.sessions)
	gs.mu.Unlock()
	if n != 1 {
		t.Fatalf("sessions %d", n)
	}
}

// TestGETXAuthAdoptsHeldMux reuses the server mux on a hold-gap handshake
// (new GET HTTP sid) so inner TCP survives a hold gap.
func TestGETXAuthAdoptsHeldMux(t *testing.T) {
	isolateTestMux(t)
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(c)
		}
	}()

	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	gs.Info.Caps = wire.CapHold
	ts := httptest.NewServer(http.HandlerFunc(gs.ServeHTTP))
	defer ts.Close()

	mk := func() *GET {
		g, err := NewGET(token, config.Outbound{
			Type: "get", URL: ts.URL, Path: "/static/v3/build",
			Fingerprint: "go", HeaderBudget: 4096, Inflight: 2, Insecure: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		g.offer = wire.CapHold
		return g
	}
	g1 := mk()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := g1.Start(ctx); err != nil {
		t.Fatal(err)
	}
	conn, err := g1.Open(echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
	if _, err := conn.Write([]byte("ping-get")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 8)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatal(err)
	}

	if err := g1.Park(); err != nil {
		t.Fatal(err)
	}
	clientHoldMu.Lock()
	clientHold.sid, clientHold.key, clientHold.seq = "", nil, 0
	clientHoldMu.Unlock()

	g2 := mk()
	if err := g2.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g2.Close()

	gs.mu.Lock()
	n := len(gs.sessions)
	var sm *mux.Session
	for _, ss := range gs.sessions {
		sm = ss.mux
	}
	streams := 0
	if sm != nil {
		streams = sm.StreamCount()
	}
	gs.mu.Unlock()
	if n != 1 {
		t.Fatalf("sessions %d, want 1 (old HTTP sid stolen)", n)
	}
	if streams != 1 {
		t.Fatalf("server streams %d, mux replaced", streams)
	}
	if _, err := conn.Write([]byte("ping-get")); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatal(err)
	}
}

// TestGETIdleDoesNotPoll does not storm GETs while mux is idle.
func TestGETIdleDoesNotPoll(t *testing.T) {
	var n atomic.Int32
	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		gs.ServeHTTP(w, r)
	}))
	defer ts.Close()
	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: ts.URL, Path: "/static/v3/build",
		Fingerprint: "go", HeaderBudget: 4096, Inflight: 1, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	time.Sleep(400 * time.Millisecond)
	got := n.Load()
	if got > 2 {
		t.Fatalf("idle GET storm %d (handshake only)", got)
	}
}

// TestGETMuxUsesCookie puts later uplink in Cookie, not X-Request-Id.
func TestGETMuxUsesCookie(t *testing.T) {
	var lastCookie, lastRID atomic.Value
	lastCookie.Store("")
	lastRID.Store("")
	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastCookie.Store(r.Header.Get("Cookie"))
		lastRID.Store(r.Header.Get("X-Request-Id"))
		gs.ServeHTTP(w, r)
	}))
	defer ts.Close()
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		c, err := echo.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		io.Copy(c, c)
	}()
	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: ts.URL, Path: "/static/v3/build",
		Fingerprint: "go", HeaderBudget: 4096, Inflight: 1, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	conn, err := g.Open(echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	if _, err := conn.Write([]byte("ping-get")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 8)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatal(err)
	}
	cookie, _ := lastCookie.Load().(string)
	rid, _ := lastRID.Load().(string)
	if !strings.HasPrefix(cookie, "session=") {
		t.Fatalf("mux GET cookie %q", cookie)
	}
	if rid != "" {
		t.Fatalf("mux GET still uses X-Request-Id")
	}
}

// TestGETMuxYandexUsesCookie puts later uplink in Cookie so the edge can drop X-Request-Id.
func TestGETMuxYandexUsesCookie(t *testing.T) {
	var lastCookie, lastRID atomic.Value
	lastCookie.Store("")
	lastRID.Store("")
	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastCookie.Store(r.Header.Get("Cookie"))
		lastRID.Store(r.Header.Get("X-Request-Id"))
		gs.ServeHTTP(w, r)
	}))
	defer ts.Close()
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		c, err := echo.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		io.Copy(c, c)
	}()
	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: ts.URL, Path: "/static/v3/build", CDN: "yandex",
		Fingerprint: "go", HeaderBudget: 4096, Inflight: 1, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	conn, err := g.Open(echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	if _, err := conn.Write([]byte("ping-cdn")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 8)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatal(err)
	}
	cookie, _ := lastCookie.Load().(string)
	rid, _ := lastRID.Load().(string)
	if !strings.HasPrefix(cookie, "session=") {
		t.Fatalf("yandex mux GET cookie %q", cookie)
	}
	if rid != "" {
		t.Fatalf("yandex mux GET still uses X-Request-Id")
	}
}

// TestGETBulkThroughput downloads a large echo through GET.
func TestGETBulkThroughput(t *testing.T) {
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(c)
		}
	}()

	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	ts := httptest.NewServer(http.HandlerFunc(gs.ServeHTTP))
	defer ts.Close()

	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: ts.URL, Path: "/static/v3/build",
		Fingerprint: "go", HeaderBudget: 16 << 10, Inflight: 4, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	conn, err := g.Open(echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))

	const n = 512 << 10
	payload := make([]byte, n)
	for i := range payload {
		payload[i] = byte(i)
	}
	t0 := time.Now()
	errc := make(chan error, 1)
	go func() {
		_, err := conn.Write(payload)
		errc <- err
	}()
	got := make([]byte, n)
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatal(err)
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	dt := time.Since(t0)
	bps := float64(n) / dt.Seconds()
	t.Logf("%dB in %s → %.0f B/s (%.2f Mbit/s)", n, dt, bps, bps*8/1e6)
	if bps < 125000 {
		t.Fatalf("GET mux %.0f B/s < 1 Mbit/s", bps)
	}
	if string(got) != string(payload) {
		t.Fatal("payload mismatch")
	}
}

// TestGETBulkUpload uploads a large body through GET.
func TestGETBulkUpload(t *testing.T) {
	isolateTestMux(t)
	sink, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Close()
	var recvd atomic.Int64
	done := make(chan struct{})
	go func() {
		c, err := sink.Accept()
		if err != nil {
			return
		}
		n, _ := io.Copy(io.Discard, c)
		c.Close()
		recvd.Store(n)
		close(done)
	}()

	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	ts := httptest.NewServer(http.HandlerFunc(gs.ServeHTTP))
	defer ts.Close()

	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: ts.URL, Path: "/static/v3/build",
		Fingerprint: "go", HeaderBudget: 16 << 10, Inflight: 4, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	conn, err := g.Open(sink.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))

	const n = 512 << 10
	payload := make([]byte, n)
	for i := range payload {
		payload[i] = byte(i)
	}
	t0 := time.Now()
	if _, err := conn.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatalf("sink got %d / %d", recvd.Load(), n)
	}
	dt := time.Since(t0)
	if recvd.Load() != int64(n) {
		t.Fatalf("sink %d want %d", recvd.Load(), n)
	}
	bps := float64(n) / dt.Seconds()
	t.Logf("upload %dB in %s → %.0f B/s (%.2f Mbit/s)", n, dt, bps, bps*8/1e6)
	if bps < 125000 {
		t.Fatalf("GET mux upload %.0f B/s < 1 Mbit/s", bps)
	}
}

// TestPullHoldIdleDoesNotPark keeps keepalive pads from sitting 250ms as Puller.
func TestPullHoldIdleDoesNotPark(t *testing.T) {
	ms := mux.NewServer()
	first, more := pullHold(nil, ms)
	if first != 0 || more != 0 {
		t.Fatalf("idle pad hold %s %s", first, more)
	}
	open := []wire.Frame{{Cmd: wire.CmdOpen, Payload: mux.EncodeTarget("127.0.0.1", 9)}}
	first, more = pullHold(open, ms)
	if first != getDownlinkMore {
		t.Fatalf("open hold %s", first)
	}
	dg := []wire.Frame{{Cmd: wire.CmdDgram}}
	first, _ = pullHold(dg, ms)
	if first != getDgramHold {
		t.Fatalf("dgram hold %s", first)
	}
	if _, err := ms.Open("127.0.0.1:9"); err != nil {
		t.Fatal(err)
	}
	first, more = pullHold(dg, ms)
	if first != 0 || more != getDownlinkFill {
		t.Fatalf("dgram with live TCP hold %s %s", first, more)
	}
	_ = ms.Pull(1<<20, 0) // drain Open so OutQueued is 0
	first, more = pullHold(nil, ms)
	if first != getDownlinkFill || more != getDownlinkFill {
		t.Fatalf("idle pad with live TCP hold %s %s", first, more)
	}
}

func pullWinSess(downSeq uint64, pulling bool) *serverSess {
	ss := &serverSess{
		mux:      mux.NewServer(),
		downSeq:  downSeq,
		pulling:  pulling,
		held:     map[uint64][]wire.Frame{},
		skipPull: map[uint64]struct{}{},
	}
	ss.cond = sync.NewCond(&ss.mu)
	return ss
}

// TestPullWindowPadsWait: seq inside [downSeq, downSeq+pullWin) with a pad
// waitTurn sits until it is Puller. Pre-window those pads skipped after 5ms.
func TestPullWindowPadsWait(t *testing.T) {
	ss := pullWinSess(1, true)
	done := make(chan bool, 1)
	go func() {
		_, pulled := ss.ingestAndPull(2, nil, getTurnWait, true)
		done <- pulled
	}()
	time.Sleep(3 * getTurnWait)
	select {
	case pulled := <-done:
		t.Fatalf("seq=2 skipped inside pullWin pulled=%v", pulled)
	default:
	}
	ss.endPull(1)
	select {
	case pulled := <-done:
		if !pulled {
			t.Fatal("seq=2 did not Pull")
		}
	case <-time.After(time.Second):
		t.Fatal("seq=2 still waiting after endPull")
	}
}

// TestIngestAndPullYieldsToAttach: a pad waiting inside pullWin must leave
// when setAttach Broadcasts, not sit until TripTimeout. Direct GET after
// attach ws otherwise trip-cancels and die()s the lanes.
func TestIngestAndPullYieldsToAttach(t *testing.T) {
	ss := pullWinSess(1, true)
	done := make(chan bool, 1)
	go func() {
		_, pulled := ss.ingestAndPull(2, nil, 5*time.Second, true)
		done <- pulled
	}()
	time.Sleep(20 * time.Millisecond)
	ss.mu.Lock()
	ss.bulk = wire.FrontWS
	ss.cond.Broadcast()
	ss.mu.Unlock()
	select {
	case pulled := <-done:
		if pulled {
			t.Fatal("waiter Pulled after attach")
		}
	case <-time.After(time.Second):
		t.Fatal("waiter still blocked after attach")
	}
}

// TestPushUplinkLockedAfterAttachNoHold: lost GET pad seq after attach
// must not sit in held. Inflight pads used to fill 256 and Close the mux
// (GET :444 upload after attach ws,h2).
func TestPushUplinkLockedAfterAttachNoHold(t *testing.T) {
	ss := pullWinSess(1, false)
	ss.bulk = wire.FrontWS
	ss.nextSeq = 10
	ss.mu.Lock()
	for seq := uint64(12); seq < 12+300; seq++ {
		ss.pushUplinkLocked(seq, nil)
	}
	ss.mu.Unlock()
	if ss.mux.Closed() {
		t.Fatal("held_overflow closed mux")
	}
	ss.mu.Lock()
	nheld, next := len(ss.held), ss.nextSeq
	ss.mu.Unlock()
	if nheld != 0 || next != 10 {
		t.Fatalf("held=%d nextSeq=%d", nheld, next)
	}
}

// TestNextGETSeqZeroWhenLanesCarry: pump seq stays 0 after attach.
func TestNextGETSeqZeroWhenLanesCarry(t *testing.T) {
	g := &GET{}
	g.seq.Store(40)
	if got := g.nextGETSeq(); got != 41 {
		t.Fatalf("seq=%d", got)
	}
	g.attachLive.Store(true)
	if got := g.nextGETSeq(); got != 0 {
		t.Fatalf("attached seq=%d", got)
	}
	if g.seq.Load() != 41 {
		t.Fatalf("seq advanced under attach %d", g.seq.Load())
	}
	if g.outstanding() != 0 {
		t.Fatalf("outstanding=%d", g.outstanding())
	}
}

// TestPaceKeepaliveWhenLanesCarry: mux OutQueued is dispatchLoop's, not a
// GET pad stampede after attach.
func TestPaceKeepaliveWhenLanesCarry(t *testing.T) {
	ms := mux.NewClient()
	if _, err := ms.Open("127.0.0.1:9"); err != nil {
		t.Fatal(err)
	}
	g := &GET{sess: ms, keepAlive: 15 * time.Second}
	if d := g.pace(); d != 0 {
		t.Fatalf("queued pace %s", d)
	}
	g.attachLive.Store(true)
	if d := g.pace(); d < time.Second {
		t.Fatalf("attach pace %s", d)
	}
	if g.wantFull() {
		t.Fatal("wantFull after attach")
	}
}

// TestPullWindowBeyondSkips: seq >= downSeq+pullWin still skips after 5ms
// (H1 pad stampede past the origin-fetch pool).
func TestPullWindowBeyondSkips(t *testing.T) {
	ss := pullWinSess(1, true)
	t0 := time.Now()
	_, pulled := ss.ingestAndPull(1+uint64(pullWin)+1, nil, getTurnWait, true)
	if pulled {
		t.Fatal("seq beyond pullWin Pulled")
	}
	if dt := time.Since(t0); dt > 100*time.Millisecond {
		t.Fatalf("beyond skip %s", dt)
	}
}

// TestPullWindowDataDoesNotWait: Data (waitTurn=0) still skips at once so
// H2 upload Cookies are not queued behind Pull.
func TestPullWindowDataDoesNotWait(t *testing.T) {
	ss := pullWinSess(1, true)
	t0 := time.Now()
	_, pulled := ss.ingestAndPull(2, nil, 0, false)
	if pulled {
		t.Fatal("Data GET Pulled")
	}
	if dt := time.Since(t0); dt > 20*time.Millisecond {
		t.Fatalf("Data skip %s", dt)
	}
	ss.mu.Lock()
	_, skipped := ss.skipPull[2]
	ss.mu.Unlock()
	if !skipped {
		t.Fatal("Data seq not in skipPull")
	}
}

// TestPadCapFollowsPullWin: unset pad_max advertises W, not wire.PadMaxDefault.
func TestPadCapFollowsPullWin(t *testing.T) {
	s := NewGETServer("t", "/p")
	if got := s.padCap(); got != pullWin {
		t.Fatalf("unset padCap=%d want %d", got, pullWin)
	}
	s.SetPadMax(0)
	if s.PadMax != pullWin {
		t.Fatalf("SetPadMax(0)=%d want %d", s.PadMax, pullWin)
	}
	s.SetPadMax(6)
	if got := s.padCap(); got != 6 {
		t.Fatalf("pad_max=6 padCap=%d", got)
	}
}

// TestGETGatewayPingFast answers overlay ICMP echo on the GET front.
func TestGETGatewayPingFast(t *testing.T) {
	n := &netconf.Network{ID: "n", CIDR: "10.8.0.0/24", Gateway: "10.8.0.1", Peers: netconf.PeersHub, Enabled: true}
	o := NewOverlay(n)
	oldKeys, oldSwitch := AuthKeys, NetSwitch()
	AuthKeys = nil
	SetNetSwitch(o)
	defer func() {
		AuthKeys = oldKeys
		SetNetSwitch(oldSwitch)
	}()

	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	ts := httptest.NewServer(http.HandlerFunc(gs.ServeHTTP))
	defer ts.Close()

	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: ts.URL, Path: "/static/v3/build",
		Fingerprint: "go", HeaderBudget: 16 << 10, Inflight: 4, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	pkt := makeEchoPkt(net.IPv4(10, 8, 0, 2), net.IPv4(10, 8, 0, 1), []byte("ping"))
	t0 := time.Now()
	if err := g.sess.WriteDgram("10.8.0.1:1", pkt); err != nil {
		t.Fatal(err)
	}
	got := make(chan []byte, 1)
	go func() {
		_, data, err := g.sess.ReadDgram()
		if err != nil {
			close(got)
			return
		}
		got <- data
	}()
	select {
	case data, ok := <-got:
		if !ok {
			t.Fatal("read dgram")
		}
		dt := time.Since(t0)
		t.Logf("GET gateway ping %s", dt)
		if dt > 400*time.Millisecond {
			t.Fatalf("GET gateway ping %s; idle 1s pace or async ICMP", dt)
		}
		if len(data) < 28 {
			t.Fatalf("short icmp %d", len(data))
		}
		ihl := int(data[0]&0x0f) * 4
		if ihl < 20 || len(data) < ihl+8 || data[ihl] != icmpReply {
			t.Fatalf("want echo-reply, type=%d", data[ihl])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout")
	}
}

// startH2GET starts a TLS httptest with HTTP/2 enabled.
func startH2GET(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	ts := httptest.NewUnstartedServer(h)
	ts.EnableHTTP2 = true
	ts.TLS = &tls.Config{NextProtos: []string{"h2", "http/1.1"}}
	ts.StartTLS()
	t.Cleanup(ts.Close)
	return ts
}

// echoFast listens on 127.0.0.1 and echoes bytes until close.
func echoFast(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(c)
		}
	}()
	return ln
}

// withOverlay installs a tiny overlay fabric for the duration of t.
func withOverlay(t *testing.T) {
	t.Helper()
	n := &netconf.Network{ID: "n", CIDR: "10.8.0.0/24", Gateway: "10.8.0.1", Peers: netconf.PeersHub, Enabled: true}
	o := NewOverlay(n)
	oldKeys, oldSwitch := AuthKeys, NetSwitch()
	AuthKeys = nil
	SetNetSwitch(o)
	t.Cleanup(func() {
		AuthKeys = oldKeys
		SetNetSwitch(oldSwitch)
	})
}

// TestGETFrontRTT measures GET RTT with a delayed origin.
func TestGETFrontRTT(t *testing.T) {
	withOverlay(t)
	echo := echoFast(t)

	slow, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Close()
	const originDelay = 40 * time.Millisecond
	go func() {
		c, err := slow.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 4096)
		for {
			n, err := c.Read(buf)
			if n > 0 {
				time.Sleep(originDelay)
				if _, werr := c.Write(buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	const token = "test-token-please-change"
	const rtt = 80 * time.Millisecond
	gs := NewGETServer(token, "/static/v3/build")
	var gets atomic.Int64
	var proto atomic.Value
	ts := startH2GET(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets.Add(1)
		proto.Store(r.Proto)
		time.Sleep(rtt)
		gs.ServeHTTP(w, r)
	}))

	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: ts.URL, Path: "/static/v3/build",
		Fingerprint: "go", HeaderBudget: 16 << 10, Inflight: 8, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	pkt := makeEchoPkt(net.IPv4(10, 8, 0, 2), net.IPv4(10, 8, 0, 1), []byte("ping"))
	t0 := time.Now()
	if err := g.sess.WriteDgram("10.8.0.1:1", pkt); err != nil {
		t.Fatal(err)
	}
	icmpCh := make(chan []byte, 1)
	go func() {
		_, data, err := g.sess.ReadDgram()
		if err != nil {
			close(icmpCh)
			return
		}
		icmpCh <- data
	}()
	var icmpDT time.Duration
	select {
	case _, ok := <-icmpCh:
		if !ok {
			t.Fatal("icmp read")
		}
		icmpDT = time.Since(t0)
	case <-time.After(3 * time.Second):
		t.Fatal("icmp timeout")
	}
	t.Logf("ICMP gateway h2+%s: %s", rtt, icmpDT)
	if icmpDT > rtt+80*time.Millisecond {
		t.Fatalf("ICMP %s; want ~1 front RTT (%s)", icmpDT, rtt)
	}

	slowConn, err := g.Open(slow.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_ = slowConn.SetDeadline(time.Now().Add(8 * time.Second))
	t1 := time.Now()
	if _, err := slowConn.Write([]byte("p")); err != nil {
		t.Fatal(err)
	}
	one := make([]byte, 1)
	if _, err := io.ReadFull(slowConn, one); err != nil {
		t.Fatal(err)
	}
	tcpDT := time.Since(t1)
	_ = slowConn.Close()
	t.Logf("TCP 1-byte h2+%s origin+%s: %s", rtt, originDelay, tcpDT)
	if tcpDT > 2*rtt+originDelay+80*time.Millisecond {
		t.Fatalf("TCP echo %s; pad GET should catch origin inside 2 RTT", tcpDT)
	}

	conn, err := g.Open(echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	const nbyte = 512 << 10
	payload := make([]byte, nbyte)
	gets.Store(0)
	t2 := time.Now()
	errc := make(chan error, 1)
	go func() {
		_, err := conn.Write(payload)
		errc <- err
	}()
	got := make([]byte, nbyte)
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatal(err)
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	dt := time.Since(t2)
	bps := float64(nbyte) / dt.Seconds()
	mbits := bps * 8 / 1e6
	t.Logf("bulk echo %dB in %s → %.2f Mbit/s GETs=%d proto=%v icmp=%s tcp1=%s",
		nbyte, dt, mbits, gets.Load(), proto.Load(), icmpDT, tcpDT)
	if bps < 250000 {
		t.Fatalf("GET h2 RTT bulk echo %.2f Mbit/s < 2 Mbit/s", mbits)
	}
}

// TestGETBulkEchoH1RTT echoes a large payload over HTTP/1.1 with injected RTT.
func TestGETBulkEchoH1RTT(t *testing.T) {
	isolateTestMux(t)
	echo := echoFast(t)
	const token = "test-token-please-change"
	const rtt = 80 * time.Millisecond
	gs := NewGETServer(token, "/static/v3/build")
	var gets atomic.Int64
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets.Add(1)
		time.Sleep(rtt)
		gs.ServeHTTP(w, r)
	}))
	defer ts.Close()

	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: ts.URL, Path: "/static/v3/build",
		Fingerprint: "go", HeaderBudget: 16 << 10, Inflight: 8, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	conn, err := g.Open(echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	const nbyte = 256 << 10
	payload := make([]byte, nbyte)
	gets.Store(0)
	t0 := time.Now()
	errc := make(chan error, 1)
	go func() {
		_, err := conn.Write(payload)
		errc <- err
	}()
	got := make([]byte, nbyte)
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatal(err)
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	dt := time.Since(t0)
	bps := float64(nbyte) / dt.Seconds()
	mbits := bps * 8 / 1e6
	t.Logf("h1 bulk echo %dB in %s → %.2f Mbit/s GETs=%d", nbyte, dt, mbits, gets.Load())
	if bps < 500000 {
		t.Fatalf("GET h1 RTT bulk %.2f Mbit/s < 4 Mbit/s (pre-fix ~6)", mbits)
	}
}

// TestGETDownloadRTT downloads a large body under injected RTT.
func TestGETDownloadRTT(t *testing.T) {
	src, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	const nbyte = 512 << 10
	go func() {
		c, err := src.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = c.Write(make([]byte, nbyte))
		_, _ = io.Copy(io.Discard, c)
	}()

	const token = "test-token-please-change"
	const rtt = 80 * time.Millisecond
	gs := NewGETServer(token, "/static/v3/build")
	var gets atomic.Int64
	ts := startH2GET(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets.Add(1)
		time.Sleep(rtt)
		gs.ServeHTTP(w, r)
	}))

	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: ts.URL, Path: "/static/v3/build",
		Fingerprint: "go", HeaderBudget: 16 << 10, Inflight: 8, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	conn, err := g.Open(src.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	t0 := time.Now()
	got := make([]byte, nbyte)
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatal(err)
	}
	dt := time.Since(t0)
	bps := float64(nbyte) / dt.Seconds()
	mbits := bps * 8 / 1e6
	t.Logf("download %dB in %s → %.2f Mbit/s GETs=%d", nbyte, dt, mbits, gets.Load())
	if bps < 1e6 {
		t.Fatalf("GET h2 download %.2f Mbit/s < 8 Mbit/s", mbits)
	}
}

// TestGETDownloadNotStalledByTUNDgrams is TUN default-route: Apple QUIC
// (~1200 B UDP) plus ICMP share the exclusive GET Puller with TCP. CmdDgram
// used to jump pri and park Puller 80ms; ACKs starved and 512 KiB crawled.
func TestGETDownloadNotStalledByTUNDgrams(t *testing.T) {
	src, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	const nbyte = 512 << 10
	go func() {
		c, err := src.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = c.Write(make([]byte, nbyte))
		_, _ = io.Copy(io.Discard, c)
	}()

	const token = "test-token-please-change"
	const rtt = 80 * time.Millisecond
	gs := NewGETServer(token, "/static/v3/build")
	var gets atomic.Int64
	ts := startH2GET(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets.Add(1)
		time.Sleep(rtt)
		gs.ServeHTTP(w, r)
	}))

	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: ts.URL, Path: "/static/v3/build",
		Fingerprint: "go", HeaderBudget: 16 << 10, Inflight: 8, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	stop := make(chan struct{})
	defer close(stop)
	go func() {
		pkt := make([]byte, 1200)
		for {
			select {
			case <-stop:
				return
			default:
				_ = g.sess.WriteDgram("17.248.214.68:443", pkt)
				time.Sleep(5 * time.Millisecond)
			}
		}
	}()

	conn, err := g.Open(src.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	t0 := time.Now()
	got := make([]byte, nbyte)
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatal(err)
	}
	dt := time.Since(t0)
	bps := float64(nbyte) / dt.Seconds()
	mbits := bps * 8 / 1e6
	t.Logf("download with TUN QUIC flood %dB in %s → %.2f Mbit/s GETs=%d", nbyte, dt, mbits, gets.Load())
	if bps < 500000 {
		t.Fatalf("GET h2 download under TUN dgrams %.2f Mbit/s < 4 Mbit/s", mbits)
	}
}

// TestGETDownloadGapped: origin pauses mid-body. Empty pads used to clear busy
// and sleep 1s, turning a 150ms hole into ~1.2s (~10× vs 80ms pipeline).
func TestGETDownloadGapped(t *testing.T) {
	src, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	const nbyte = 512 << 10
	const gap = 150 * time.Millisecond
	go func() {
		c, err := src.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = c.Write(make([]byte, 64<<10))
		time.Sleep(gap)
		_, _ = c.Write(make([]byte, nbyte-64<<10))
		_, _ = io.Copy(io.Discard, c)
	}()

	const token = "test-token-please-change"
	const rtt = 80 * time.Millisecond
	gs := NewGETServer(token, "/static/v3/build")
	var gets atomic.Int64
	ts := startH2GET(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets.Add(1)
		time.Sleep(rtt)
		gs.ServeHTTP(w, r)
	}))

	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: ts.URL, Path: "/static/v3/build",
		Fingerprint: "go", HeaderBudget: 16 << 10, Inflight: 8, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	conn, err := g.Open(src.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	t0 := time.Now()
	got := make([]byte, nbyte)
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatal(err)
	}
	dt := time.Since(t0)
	bps := float64(nbyte) / dt.Seconds()
	mbits := bps * 8 / 1e6
	t.Logf("gapped download %dB gap=%s in %s → %.2f Mbit/s GETs=%d", nbyte, gap, dt, mbits, gets.Load())
	if dt > 2*time.Second {
		t.Fatalf("gapped download %s; empty pad must not idle 1s", dt)
	}
	if bps < 500000 {
		t.Fatalf("GET h2 gapped download %.2f Mbit/s < 4 Mbit/s", mbits)
	}
}

func TestGETThroughput100ms(t *testing.T) { testGETThroughput(t, 48, 100*time.Millisecond) }

func TestGETUploadWideWindow(t *testing.T) { testGETThroughput(t, 96, 100*time.Millisecond) }

// A stalled HTTP/2 connection must not keep accumulating upload requests.
// The other two can keep working up to the peer's reorder limit, then the
// entire stream must resume in order when the missing requests arrive.
func TestGETUploadStalledH2(t *testing.T) {
	isolateTestMux(t)
	const token = "test-token-please-change"
	const window = 48
	prof := cdn.GenericGET()
	prof.Inflight = 96
	gs := NewGETServerProfile(token, "/static/v3/build", prof)
	gs.H2Conns = 3
	release := make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	var first sync.Once
	var slow string
	var blocked atomic.Int32
	ts := startH2GET(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		size := len(r.Header.Get("Cookie"))
		if size > 16<<10 {
			t.Errorf("Cookie length %d", size)
		}
		if size >= padBulkUp && !cookieHandshake(r, gs.Token) {
			first.Do(func() { slow = r.RemoteAddr })
			if slow == r.RemoteAddr {
				select {
				case <-release:
				default:
					blocked.Add(1)
					<-release
				}
			}
		}
		gs.ServeHTTP(w, r)
	}))
	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: ts.URL, Path: "/static/v3/build", Inflight: window,
		Fingerprint: "chrome", HeaderBudget: 16 << 10, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	defer resume()
	conn, err := g.Open(echoFast(t).Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	want := make([]byte, 8<<20)
	if _, err := rand.Read(want); err != nil {
		t.Fatal(err)
	}
	written := make(chan error, 1)
	go func() {
		_, err := conn.Write(want)
		written <- err
	}()
	deadline := time.Now().Add(5 * time.Second)
	for g.outstanding() < getReorderLimit && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if n := g.outstanding(); n != getReorderLimit {
		t.Fatalf("outstanding=%d, blocked=%d", n, blocked.Load())
	}
	if n := blocked.Load(); n == 0 || n > window/3 {
		t.Fatalf("stalled connection took %d of %d slots", n, window)
	}
	resume()
	got := make([]byte, len(want))
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatal(err)
	}
	if err := <-written; err != nil || !bytes.Equal(got, want) {
		t.Fatalf("upload mismatch, write error %v", err)
	}
}

func testGETThroughput(t *testing.T, window int, rtt time.Duration) {
	isolateTestMux(t)
	const nbyte = 2 << 20
	const token = "test-token-please-change"

	// Both endpoints must agree on the same direct GET window.
	prof := cdn.GenericGET()
	prof.Inflight = window
	gs := NewGETServerProfile(token, "/static/v3/build", prof)
	var gets, peak, oversize, active, maxActive atomic.Int64
	var uploading atomic.Int64
	var parallelUpload atomic.Bool
	ts := startH2GET(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets.Add(1)
		now := active.Add(1)
		defer active.Add(-1)
		for prev := maxActive.Load(); now > prev && !maxActive.CompareAndSwap(prev, now); prev = maxActive.Load() {
		}
		n := int64(len(r.Header.Get("Cookie")))
		// Concurrent download polls alone don't prove that uploads overlap.
		if n >= padBulkUp {
			if uploading.Add(1) > 1 {
				parallelUpload.Store(true)
			}
			defer uploading.Add(-1)
		}
		if n > 16<<10 {
			oversize.Add(1)
		}
		for prev := peak.Load(); n > prev && !peak.CompareAndSwap(prev, n); prev = peak.Load() {
		}
		time.Sleep(rtt)
		gs.ServeHTTP(w, r)
	}))

	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: ts.URL, Path: "/static/v3/build",
		Fingerprint: "go", HeaderBudget: 16 << 10, Inflight: window, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	downDT := measureDownload(t, g, nbyte, 30*time.Second)
	downM := float64(nbyte) / downDT.Seconds() * 8 / 1e6
	upDT := measureUpload(t, g, nbyte, 30*time.Second)
	upM := float64(nbyte) / upDT.Seconds() * 8 / 1e6
	t.Logf("%s RTT window=%d 2MiB down %.2f Mbit/s in %s; up %.2f Mbit/s in %s; GETs=%d",
		rtt, window, downM, downDT, upM, upDT, gets.Load())
	t.Logf("peak Cookie=%d oversize=%d active=%d", peak.Load(), oversize.Load(), maxActive.Load())
	if !parallelUpload.Load() {
		t.Error("no concurrent bulk uploads")
	}
	if n := maxActive.Load(); n > int64(window) {
		t.Errorf("peak concurrent GETs %d exceeded window %d", n, window)
	}
	if oversize.Load() != 0 {
		t.Errorf("Cookie exceeded 16 KiB")
	}
	requireThroughput(t, "GET download", downM, 25)
	requireThroughput(t, "GET upload", upM, 20)
}

// TestGETH2UploadNotPullerQueued: HTTP/2 Data GETs must not wait 5s to
// become exclusive Puller. That queue made CDN Cookie TTFB ~1s.
func TestGETH2UploadNotPullerQueued(t *testing.T) {
	isolateTestMux(t)
	const token = "test-token-please-change"
	// Measure several full windows so a single scheduling delay during
	// the forced gap does not dominate the throughput measurement.
	const nbyte = 1 << 20
	gs := NewGETServer(token, "/static/v3/build")
	// Withhold one Data GET. A higher sequence must finish while that
	// gap still prevents it from taking the exclusive Puller turn.
	var held atomic.Uint64
	later := make(chan struct{})
	signal := sync.OnceFunc(func() { close(later) })
	var bypassed atomic.Bool
	ts := startH2GET(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(40 * time.Millisecond)
		if len(r.Header.Get("Cookie")) < padBulkUp || cookieHandshake(r, gs.Token) {
			gs.ServeHTTP(w, r)
			return
		}
		_, seqStr := parseGETPath(gs.Path, r.URL.Path)
		seq, _ := strconv.ParseUint(seqStr, 10, 64)
		if seq != 0 && held.CompareAndSwap(0, seq) {
			select {
			case <-later:
				bypassed.Store(true)
			case <-r.Context().Done():
				return
			case <-time.After(gs.h2Turn()):
				t.Errorf("no later Data GET finished while holding seq %d", seq)
			}
		}
		gs.ServeHTTP(w, r)
		if r.ProtoMajor == 2 && seq > held.Load() {
			signal()
		}
	}))

	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: ts.URL, Path: "/static/v3/build",
		Fingerprint: "go", HeaderBudget: 12 << 10, Inflight: 16, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	dt := measureUpload(t, g, nbyte, 15*time.Second)
	if !bypassed.Load() {
		t.Errorf("HTTP/2 Data GETs did not bypass held seq %d", held.Load())
	}
	mbits := float64(nbyte) / dt.Seconds() * 8 / 1e6
	t.Logf("h2 upload %dKiB + 40ms/GET: %.2f Mbit/s in %s ttfb_max=%.0fms %s",
		nbyte>>10, mbits, dt, float64(g.trips.maxTTFBNs.Load())/1e6, g.TripSummary())
	// Even a full 12 KiB cookie every 40 ms is below 2.5 Mbit/s
	// when serialized. Keep the same minimum for 16 concurrent GETs.
	requireThroughput(t, "h2 upload", mbits, 8)
}

func TestRetryableGET(t *testing.T) {
	if !retryableGET(fmt.Errorf("GET front: header too large (413): lower header_budget")) {
		t.Fatal("413")
	}
	if !retryableGET(fmt.Errorf("GET front: status 404: 404 page not found")) {
		t.Fatal("404")
	}
	if retryableGET(fmt.Errorf("GET front: method not allowed (use type get)")) {
		t.Fatal("405")
	}
	if !retryableGET(fmt.Errorf("read: connection reset by peer")) {
		t.Fatal("reset")
	}
	if !retryableGET(fmt.Errorf("GET front: status 504: timeout")) {
		t.Fatal("504")
	}
	if !retryableGET(fmt.Errorf(`Get "https://cdn.example/x.js": context canceled`)) {
		t.Fatal("canceled")
	}
	if !frontReset(fmt.Errorf("http2: client conn not usable")) {
		t.Fatal("h2 conn")
	}
	calm := fmt.Errorf(`Get "https://cdn.example/x.js": http2: server sent GOAWAY and closed the connection; LastStreamID=1, ErrCode=ENHANCE_YOUR_CALM, debug=""`)
	if !enhanceCalm(calm) || !retryableGET(calm) || !frontReset(calm) {
		t.Fatal("calm")
	}
	noRoute := fmt.Errorf(`Get "%s/x.js": dial tcp4: connect: no route to host`, testcfg.FrontHTTPS())
	if !radioGap(noRoute) || !retryableGET(noRoute) || !frontReset(noRoute) {
		t.Fatal("no route")
	}
	if !radioGap(fmt.Errorf("Get: i/o timeout")) {
		t.Fatal("i/o timeout")
	}
}

// TestDropIdleFrontReplacesClient parks the live Transport so getConn
// cannot stick on a half-dead persistConn after RST.
func TestDropIdleFrontReplacesClient(t *testing.T) {
	g, err := NewGET("test-token-please-change", config.Outbound{
		Type: "get", URL: "http://127.0.0.1:1", Path: "/static/v3/build",
		Fingerprint: "go", HeaderBudget: 4096, Inflight: 1, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	old := g.client
	if old == nil || len(g.clients) == 0 {
		t.Fatal("no client")
	}
	g.dropIdleFront()
	if g.client == nil || g.client == old {
		t.Fatal("client not replaced")
	}
	if g.clients[0] != g.client {
		t.Fatal("pool stale")
	}
	g.lastDrop.Store(0)
	g.dropIdleFront()
	if g.client == old {
		t.Fatal("second replace reused first Transport")
	}
}

// TestGETRadioGapKeepsSession retries a dropped GET on the same sid; mux stays.
func TestGETRadioGapKeepsSession(t *testing.T) {
	t.Cleanup(clearClientHold)
	echo := echoListener(t)

	var live, cut atomic.Bool
	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cookieHandshake(r, gs.Token) {
			gs.ServeHTTP(w, r)
			return
		}
		if live.Load() && cut.CompareAndSwap(false, true) {
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Error("hijack")
				return
			}
			c, _, err := hj.Hijack()
			if err == nil {
				_ = c.Close()
			}
			return
		}
		gs.ServeHTTP(w, r)
	}))
	defer ts.Close()

	g := startGET(t, ts.URL, 2)
	defer g.Close()

	conn, err := g.Open(echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ping := func(s string) {
		t.Helper()
		_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
		if _, err := conn.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, len(s))
		if _, err := io.ReadFull(conn, buf); err != nil {
			t.Fatal(err)
		}
		if string(buf) != s {
			t.Fatalf("got %q", buf)
		}
	}
	ping("hold-gap")
	live.Store(true)
	ping("aftergap")
	select {
	case <-g.Done():
		t.Fatal("front died across radio gap")
	default:
	}
	if !cut.Load() {
		t.Fatal("no cut")
	}
}

func TestDownlinkMaxIgnoresUplink(t *testing.T) {
	if downlinkMax(nil, nil) != getDownlinkBytes {
		t.Fatal("empty")
	}
	fat := []wire.Frame{{Cmd: wire.CmdData, Payload: make([]byte, 4<<10)}}
	if downlinkMax(nil, fat) != getDownlinkBytes {
		t.Fatalf("up %d", downlinkMax(nil, fat))
	}
	pad := []wire.Frame{{Cmd: wire.CmdPad, Payload: make([]byte, 4<<10)}}
	if downlinkMax(nil, pad) != getDownlinkBytes {
		t.Fatal("pad")
	}
	ss := &serverSess{getDown: 128 << 10}
	if downlinkMax(ss, nil) != 128<<10 {
		t.Fatalf("sess %d", downlinkMax(ss, nil))
	}
}

func TestUplinkBudgetCookie85(t *testing.T) {
	g := &GET{}
	g.budget.Store(16 << 10)
	b64 := g.uplinkBudget()
	g.uplinkEnc.Store(int32(wire.UplinkCookie85))
	z := g.uplinkBudget()
	if z <= b64 {
		t.Fatalf("z85 %d <= b64 %d", z, b64)
	}
	one := wire.HeaderSize + 12<<10
	if z < one {
		t.Fatalf("z85 %d < 12KiB frame", z)
	}
}

func TestPickClientRoundRobin(t *testing.T) {
	a, b := &http.Client{}, &http.Client{}
	g := &GET{clients: []*http.Client{a, b}}
	g.liveH2.Store(2)
	seen := map[*http.Client]int{}
	for i := 0; i < 20; i++ {
		seen[g.pickClient()]++
	}
	if seen[a] == 0 || seen[b] == 0 {
		t.Fatalf("%v", seen)
	}
}

func TestGETUploadRotation(t *testing.T) {
	a, b := &http.Client{}, &http.Client{}
	g := &GET{
		cfg:      config.Outbound{Type: "get", URL: "http://127.0.0.1/"},
		clients:  []*http.Client{a, b},
		born:     []time.Time{time.Now(), time.Now()},
		h2MaxAge: time.Minute,
	}
	g.liveH2.Store(2)
	first, second := g.selectClient(true), g.selectClient(true)
	if first == second {
		t.Fatal("initial uploads used the same connection")
	}
	g.born[0] = time.Now().Add(-time.Hour)
	next := g.selectClient(true)
	if next == a || next == b {
		t.Fatal("new connection did not take the next upload")
	}
	g.releaseUpload(a)
	if g.uploads[next] != 1 || g.uploads[b] != 1 {
		t.Fatal("retired connection changed the active pool's load")
	}
	g.releaseUpload(b)
	g.releaseUpload(next)
	if len(g.uploads) != 0 {
		t.Fatal("completed uploads retained in the pool")
	}
}

func TestParseH2MaxAge(t *testing.T) {
	if parseH2MaxAge(0) != 0 || parseH2MaxAge(-1) != 0 {
		t.Fatal("off")
	}
	if parseH2MaxAge(1000) != h2MaxAgeMin {
		t.Fatal("floor")
	}
	if parseH2MaxAge(60000) != time.Minute {
		t.Fatal("60s")
	}
	if parseH2MaxAge(int((2*time.Hour)/time.Millisecond)) != h2MaxAgeMax {
		t.Fatal("cap")
	}
}

func TestPickClientRotatesAged(t *testing.T) {
	a := &http.Client{}
	g := &GET{
		cfg:      config.Outbound{Type: "get", URL: "http://127.0.0.1/"},
		clients:  []*http.Client{a},
		born:     []time.Time{time.Now().Add(-time.Hour)},
		h2MaxAge: 15 * time.Second,
	}
	g.liveH2.Store(1)
	got := g.pickClient()
	if got == nil || got == a {
		t.Fatal("did not rotate")
	}
	if len(g.drain) != 1 || g.drain[0].c != a {
		t.Fatalf("drain %+v", g.drain)
	}
	if g.pickClient() == a {
		t.Fatal("still picking aged")
	}
}

func TestPickClientNoRotateWhenOff(t *testing.T) {
	a := &http.Client{}
	g := &GET{
		clients: []*http.Client{a},
		born:    []time.Time{time.Now().Add(-time.Hour)},
	}
	g.liveH2.Store(1)
	if g.pickClient() != a {
		t.Fatal("rotated with max-age 0")
	}
}

func TestSetCDNHeadersVaryCookie(t *testing.T) {
	rec := httptest.NewRecorder()
	setCDNHeaders(rec)
	got := rec.Header().Get("Vary")
	if got != "Cookie" {
		t.Fatalf("Vary=%q", got)
	}
}

func TestUplinkHeaderFindsSessionAmongCookies(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/static/v3/build/ab/1.js", nil)
	r.Header["Cookie"] = []string{"edge=1", "other=x; session=PAYLOAD; trail=1"}
	if got := uplinkHeader(r); got != "PAYLOAD" {
		t.Fatalf("got %q", got)
	}
	r2 := httptest.NewRequest(http.MethodGet, "/", nil)
	r2.Header.Set("X-Request-Id", "OLD")
	if got := uplinkHeader(r2); got != "" {
		t.Fatalf("rid %q", got)
	}
}

func TestYandexUplinkFitsOneChunk(t *testing.T) {
	g := &GET{}
	g.budget.Store(16 << 10)
	n := g.uplinkBudget()
	one := wire.HeaderSize + 12<<10
	if n < 8<<10 {
		t.Fatalf("uplink %d too small", n)
	}
	// Pull takes the first frame even if it overshoots by a header.
	if one > n+256 {
		t.Fatalf("12KiB frame %d >> uplink %d", one, n)
	}
}

func TestNoteCalmBackoff(t *testing.T) {
	g := &GET{}
	if !g.waitCalm(context.Background(), 1) {
		t.Fatal("empty")
	}
	g.noteCalm()
	if g.calmUntil.Load() == 0 {
		t.Fatal("until")
	}
}

func TestHalveHeaderBudget(t *testing.T) {
	g := &GET{}
	g.budget.Store(12 << 10)
	if n := g.halveBudget(); n != 6<<10 {
		t.Fatalf("halve 12KiB -> %d", n)
	}
	if n := g.halveBudget(); n != 3<<10 {
		t.Fatalf("halve 6KiB -> %d", n)
	}
	g.budget.Store(1024)
	if n := g.halveBudget(); n != 1024 {
		t.Fatalf("floor %d", n)
	}
	g.cfg.HeaderBudget = 16 << 10
	g.budget.Store(0)
	if n := g.halveBudget(); n != 8<<10 {
		t.Fatalf("from cfg %d", n)
	}
}

func TestReplyCacheKeepsFirstBody(t *testing.T) {
	ss := &serverSess{replies: map[uint64][]byte{}}
	a := ss.rememberReply(7, []byte("first"))
	b := ss.rememberReply(7, []byte("second"))
	if string(a) != "first" || string(b) != "first" {
		t.Fatalf("overwrite %q %q", a, b)
	}
	if string(ss.replayReply(7)) != "first" {
		t.Fatal("replay")
	}
	if ss.replayReply(8) != nil {
		t.Fatal("miss")
	}
}

func TestGETEchoSurvivesDroppedBody(t *testing.T) {
	isolateTestMux(t)
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(c)
		}
	}()

	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	var n atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		gs.ServeHTTP(rec, r)
		if !cookieHandshake(r, gs.Token) && n.Add(1)%4 == 0 {
			if hj, ok := w.(http.Hijacker); ok {
				c, _, err := hj.Hijack()
				if err == nil {
					_ = c.Close()
					return
				}
			}
		}
		for k, vv := range rec.Header() {
			w.Header()[k] = vv
		}
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	}))
	defer ts.Close()

	g, err := NewGET(token, config.Outbound{
		Type:         "get",
		URL:          ts.URL,
		Path:         "/static/v3/build",
		Fingerprint:  "go",
		HeaderBudget: 4096,
		Inflight:     4,
		Insecure:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	conn, err := g.Open(echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(12 * time.Second))
	want := make([]byte, 8<<10)
	for i := range want {
		want[i] = byte(i)
	}
	if _, err := conn.Write(want); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(want))
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatal("echo mismatch after dropped GET bodies")
	}
}
