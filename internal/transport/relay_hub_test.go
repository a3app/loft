package transport

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/http2"

	"github.com/coder/websocket"

	"github.com/a3app/loft/internal/config"
	"github.com/a3app/loft/internal/identity"
	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/wire"
)

// hubSess is a Holder dialer that exposes one mux session (relay trunk).
type hubSess struct{ s *mux.Session }

func (d hubSess) Open(target string) (net.Conn, error) { return d.s.Open(target) }
func (d hubSess) Session() *mux.Session                { return d.s }
func (d hubSess) Done() <-chan struct{}                { return d.s.Done() }
func (d hubSess) Close() error                         { d.s.Close(); return nil }

func hubTestCleanup(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		Hub = nil
		clearClientHold()
		clearServerPark()
	})
}

func pumpTrunk(a, b *mux.Session) {
	go func() {
		for !a.Closed() {
			if fs := a.Pull(64*1024, 20*time.Millisecond); len(fs) > 0 {
				b.Push(fs)
			}
		}
	}()
	go func() {
		for !b.Closed() {
			if fs := b.Pull(64*1024, 20*time.Millisecond); len(fs) > 0 {
				a.Push(fs)
			}
		}
	}()
}

func TestAlpnEmptyBeforeHandshake(t *testing.T) {
	certFile, keyFile := quicCertFiles(t)
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"h2", "http/1.1"},
		MinVersion:   tls.VersionTLS13,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 2)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		got <- alpnOf(c)
		_ = handshakeTLS(c)
		got <- alpnOf(c)
	}()
	cli, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{
		InsecureSkipVerify: true,
		NextProtos:         []string{"h2", "http/1.1"},
		ServerName:         "node.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	select {
	case before := <-got:
		if before != "" {
			t.Fatalf("ALPN before Handshake = %q", before)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("accept")
	}
	select {
	case after := <-got:
		if after != "h2" {
			t.Fatalf("ALPN after Handshake = %q", after)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("handshake")
	}
}

func TestHubH2PrefaceAndHTTP11(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	go b.Write([]byte(h2Preface))
	c, h2 := hubH2(a)
	if !h2 {
		t.Fatal("preface not HTTP/2")
	}
	head := make([]byte, len(h2Preface))
	if _, err := io.ReadFull(c, head); err != nil || string(head) != h2Preface {
		t.Fatalf("preface lost: %q %v", head, err)
	}

	a, b = net.Pipe()
	defer a.Close()
	defer b.Close()
	go b.Write([]byte("GET /api/v1/sync HTTP/1.1\r\nHost: x\r\n\r\n"))
	_, h2 = hubH2(a)
	if h2 {
		t.Fatal("HTTP/1.1 request taken as HTTP/2")
	}
}

func TestPipeHubHTTP2GET(t *testing.T) {
	hubTestCleanup(t)
	body := make([]byte, 256<<10)
	for i := range body {
		body[i] = byte(i)
	}
	Hub = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(body)
	})

	cli, srv := mux.NewClient(), mux.NewServer()
	t.Cleanup(cli.Close)
	t.Cleanup(srv.Close)
	pumpTrunk(cli, srv)
	go func() {
		for {
			st, err := srv.Accept()
			if err != nil {
				return
			}
			_, port, _ := net.SplitHostPort(st.Target())
			go serveHub(st, port)
		}
	}()

	h := &Holder{}
	h.Set(hubSess{s: cli})
	certFile, keyFile := quicCertFiles(t)
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"h2", "http/1.1"},
		MinVersion:   tls.VersionTLS13,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		pipeHub(h, &relayRuntime{}, c)
	}()

	tr := &http2.Transport{
		DialTLSContext: func(ctx context.Context, _, _ string, _ *tls.Config) (net.Conn, error) {
			return tls.Dial("tcp", ln.Addr().String(), &tls.Config{
				InsecureSkipVerify: true,
				NextProtos:         []string{"h2"},
				ServerName:         "node.test",
			})
		},
	}
	client := &http.Client{Transport: tr, Timeout: 8 * time.Second}
	resp, err := client.Get("https://node.test/static/v3/build")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(body) {
		t.Fatalf("body %d want %d", len(got), len(body))
	}
}

func TestServeHubPrefaceOnHub1(t *testing.T) {
	hubTestCleanup(t)
	Hub = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !viaHub(r.Context()) {
			t.Error("serveHub request unmarked")
		}
		w.Write([]byte("ok"))
	})

	cli, srv := mux.NewClient(), mux.NewServer()
	t.Cleanup(cli.Close)
	t.Cleanup(srv.Close)
	pumpTrunk(cli, srv)
	go func() {
		st, err := srv.Accept()
		if err != nil {
			return
		}
		serveHub(st, wire.HubHTTPPort)
	}()
	st, err := cli.Open(net.JoinHostPort(wire.HubHost, wire.HubHTTPPort))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	tr := &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(context.Context, string, string, *tls.Config) (net.Conn, error) {
			return st, nil
		},
	}
	client := &http.Client{Transport: tr, Timeout: 8 * time.Second}
	resp, err := client.Get("http://hub/static/v3/build")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(got) != "ok" {
		t.Fatalf("status %d body %q", resp.StatusCode, got)
	}
}

func TestPipeHubHTTP11(t *testing.T) {
	hubTestCleanup(t)
	Hub = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ws-ok"))
	})

	cli, srv := mux.NewClient(), mux.NewServer()
	t.Cleanup(cli.Close)
	t.Cleanup(srv.Close)
	pumpTrunk(cli, srv)
	go func() {
		for {
			st, err := srv.Accept()
			if err != nil {
				return
			}
			_, port, _ := net.SplitHostPort(st.Target())
			go serveHub(st, port)
		}
	}()
	h := &Holder{}
	h.Set(hubSess{s: cli})
	certFile, keyFile := quicCertFiles(t)
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"h2", "http/1.1"},
		MinVersion:   tls.VersionTLS13,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		pipeHub(h, &relayRuntime{}, c)
	}()

	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: true,
				NextProtos:         []string{"http/1.1"},
				ServerName:         "node.test",
			},
			ForceAttemptHTTP2: false,
		},
		Timeout: 8 * time.Second,
	}
	resp, err := client.Get("https://" + ln.Addr().String() + "/api/v1/sync")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	if resp.ProtoMajor != 1 || resp.StatusCode != 200 || string(got) != "ws-ok" {
		t.Fatalf("proto %s status %d body %q", resp.Proto, resp.StatusCode, got)
	}
}

// nopCloseWrite matches mux.Stream: spliceHub closeWrite after the client
// FIN must not kill the hub stream (mux has no half-close).
type nopCloseWrite struct{ net.Conn }

func (nopCloseWrite) CloseWrite() error { return nil }

// TestSpliceHubClientFINKeepsResponse: client CloseWrite after the request
// must not Close the hub stream; the response still copies.
func TestSpliceHubClientFINKeepsResponse(t *testing.T) {
	cA, cB := localTCP(t)
	hA, hB := localTCP(t)
	go spliceHub(cB, nopCloseWrite{hA})

	req := []byte("GET /x HTTP/1.1\r\nHost: x\r\n\r\n")
	if _, err := cA.Write(req); err != nil {
		t.Fatal(err)
	}
	if cw, ok := cA.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
	got := make([]byte, len(req))
	if _, err := io.ReadFull(hB, got); err != nil {
		t.Fatalf("hub read request: %v", err)
	}
	body := make([]byte, 256<<10)
	for i := range body {
		body[i] = byte(i)
	}
	if _, err := hB.Write(body); err != nil {
		t.Fatal(err)
	}
	_ = hB.Close()
	_ = cA.SetDeadline(time.Now().Add(5 * time.Second))
	gotBody, err := io.ReadAll(cA)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotBody) != len(body) {
		t.Fatalf("response %d want %d", len(gotBody), len(body))
	}
}

func localTCP(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ch := make(chan net.Conn, 1)
	errc := make(chan error, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			errc <- err
			return
		}
		ch <- c
	}()
	a, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	select {
	case b := <-ch:
		return a, b
	case err := <-errc:
		t.Fatal(err)
	case <-time.After(2 * time.Second):
		t.Fatal("accept")
	}
	return nil, nil
}

// TestPipeHubHTTP2Large: 9 MiB through hub:2 (past streamParkMax) with ctl:1
// writes during the download. Push must not Reset hub or stall ctl.
func TestPipeHubHTTP2Large(t *testing.T) {
	hubTestCleanup(t)
	body := make([]byte, 9<<20)
	for i := range body {
		body[i] = byte(i)
	}
	Hub = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
		_, _ = w.Write(body)
	})

	cli, srv := mux.NewClient(), mux.NewServer()
	cli.SetRelay("msk1")
	srv.SetRelay("msk1")
	t.Cleanup(cli.Close)
	t.Cleanup(srv.Close)
	pumpTrunk(cli, srv)
	go func() {
		for {
			st, err := srv.Accept()
			if err != nil {
				return
			}
			host, port, _ := net.SplitHostPort(st.Target())
			if host == wire.CtlHost {
				go io.Copy(io.Discard, st)
				continue
			}
			go serveHub(st, port)
		}
	}()

	ctlDone := make(chan error, 1)
	go func() {
		st, err := cli.Open(net.JoinHostPort(wire.CtlHost, wire.CtlPort))
		if err != nil {
			ctlDone <- err
			return
		}
		defer st.Close()
		for i := 0; i < 40; i++ {
			if _, err := st.Write([]byte("beat")); err != nil {
				ctlDone <- err
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		ctlDone <- nil
	}()

	h := &Holder{}
	h.Set(hubSess{s: cli})
	certFile, keyFile := quicCertFiles(t)
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"h2", "http/1.1"},
		MinVersion:   tls.VersionTLS13,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		pipeHub(h, &relayRuntime{}, c)
	}()

	tr := &http2.Transport{
		DialTLSContext: func(ctx context.Context, _, _ string, _ *tls.Config) (net.Conn, error) {
			return tls.Dial("tcp", ln.Addr().String(), &tls.Config{
				InsecureSkipVerify: true,
				NextProtos:         []string{"h2"},
				ServerName:         "node.test",
			})
		},
	}
	client := &http.Client{Transport: tr, Timeout: 20 * time.Second}
	resp, err := client.Get("https://node.test/static/v3/build")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(body) {
		t.Fatalf("body %d want %d", len(got), len(body))
	}
	select {
	case err := <-ctlDone:
		if err != nil {
			t.Fatalf("ctl: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ctl stalled")
	}
}

// TestHubGETMuxEcho: GET 0x02 through pipeHub, then mux Open echo.
// Live msk1 handshake worked and still hung here (fan/mask pinned).
func TestHubGETMuxEcho(t *testing.T) {
	hubTestCleanup(t)
	const token = "test-token-please-change"
	gs := NewGETServer(token, "/static/v3/build")
	gs.Info = NodeInfo{Token: []byte(token), Caps: wire.CapGET | wire.CapTicket | wire.CapStatus | wire.CapHold, GetPath: "/static/v3/build"}
	Hub = http.HandlerFunc(gs.ServeHTTP)

	echo := echoTCP(t)
	cli, srv := mux.NewClient(), mux.NewServer()
	t.Cleanup(cli.Close)
	t.Cleanup(srv.Close)
	pumpTrunk(cli, srv)
	go func() {
		for {
			st, err := srv.Accept()
			if err != nil {
				return
			}
			_, port, _ := net.SplitHostPort(st.Target())
			go serveHub(st, port)
		}
	}()
	h := &Holder{}
	h.Set(hubSess{s: cli})
	certFile, keyFile := quicCertFiles(t)
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"h2", "http/1.1"},
		MinVersion:   tls.VersionTLS13,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go pipeHub(h, &relayRuntime{}, c)
		}
	}()

	g, err := NewGET(token, config.Outbound{
		Type: "get", URL: "https://" + ln.Addr().String(), Path: "/static/v3/build",
		Fingerprint: "go", HeaderBudget: 4096, Inflight: 48, Insecure: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	g.offer = wire.CapGET | wire.CapTicket | wire.CapStatus | wire.CapHold
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	t.Cleanup(cancel)
	if err := g.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	if len(g.fronts) != 1 || g.fronts[0].Name != wire.FrontGET {
		t.Fatalf("hub fronts %+v", g.fronts)
	}
	c, err := g.Open(echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("echo %q %v", buf, err)
	}
	echoBytes(t, g, echo.Addr().String(), make([]byte, 256<<10), 8*time.Second)
}

func hubTLSPipe(t *testing.T, h *Holder) string {
	t.Helper()
	certFile, keyFile := quicCertFiles(t)
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"h2", "http/1.1"},
		MinVersion:   tls.VersionTLS13,
	})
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
			go pipeHub(h, &relayRuntime{}, c)
		}
	}()
	return ln.Addr().String()
}

func sinkTCP(t *testing.T, n int) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(30 * time.Second))
		if _, err := io.CopyN(io.Discard, c, int64(n)); err != nil {
			return
		}
		_, _ = c.Write([]byte("ACK!"))
	}()
	return ln.Addr().String()
}

func uploadSink(t *testing.T, d Dialer, addr string, n int, dead time.Duration) {
	t.Helper()
	c, err := d.Open(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(dead))
	if _, err := c.Write(make([]byte, n)); err != nil {
		t.Fatalf("upload write %v", err)
	}
	got := make([]byte, 4)
	if _, err := io.ReadFull(c, got); err != nil {
		t.Fatalf("upload ack %v", err)
	}
	if string(got) != "ACK!" {
		t.Fatalf("ack %q", got)
	}
}

func echoPing(t *testing.T, d Dialer, addr string) {
	t.Helper()
	c, err := d.Open(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("echo %q %v", buf, err)
	}
}

func echoBytes(t *testing.T, d Dialer, addr string, payload []byte, dead time.Duration) {
	t.Helper()
	c, err := d.Open(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(dead))
	errc := make(chan error, 1)
	go func() {
		_, err := c.Write(payload)
		errc <- err
	}()
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(c, got); err != nil {
		t.Fatalf("echo read %v", err)
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("echo len %d first %q", len(got), got[:min(8, len(got))])
	}
}

// TestHubWSMuxEcho: WS 0x02 through pipeHub+pumpTrunk, then mux Open echo.
// Live msk1 handshake worked and hung on Open (fan/mask pinned).
func TestHubWSMuxEcho(t *testing.T) {
	hubTestCleanup(t)
	const token = "test-token-please-change"
	info := NodeInfo{Token: []byte(token), Caps: wire.CapWS | wire.CapTicket | wire.CapStatus | wire.CapHold, WSPath: "/api/v1/sync"}
	Hub = &WSSServer{Token: []byte(token), Info: info}

	echo := echoTCP(t)
	cli, srv := mux.NewClient(), mux.NewServer()
	t.Cleanup(cli.Close)
	t.Cleanup(srv.Close)
	pumpTrunk(cli, srv)
	go func() {
		for {
			st, err := srv.Accept()
			if err != nil {
				return
			}
			_, port, _ := net.SplitHostPort(st.Target())
			go serveHub(st, port)
		}
	}()
	h := &Holder{}
	h.Set(hubSess{s: cli})
	addr := hubTLSPipe(t, h)

	w := NewWSS(token, config.Outbound{
		Type: "ws", URL: "wss://" + addr + "/api/v1/sync",
		Fingerprint: "go", Insecure: true,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	t.Cleanup(cancel)
	if err := w.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	echoPing(t, w, echo.Addr().String())
	echoBytes(t, w, echo.Addr().String(), make([]byte, 256<<10), 8*time.Second)
}

// TestHubWSIdleThenEcho: ReadHeaderTimeout is 10s. A leftover deadline on the
// hijacked hub stream would kill WS Read before Open.
func TestHubWSIdleThenEcho(t *testing.T) {
	hubTestCleanup(t)
	const token = "test-token-please-change"
	info := NodeInfo{Token: []byte(token), Caps: wire.CapWS | wire.CapTicket | wire.CapStatus | wire.CapHold, WSPath: "/api/v1/sync"}
	Hub = &WSSServer{Token: []byte(token), Info: info}

	echo := echoTCP(t)
	cli, srv := mux.NewClient(), mux.NewServer()
	t.Cleanup(cli.Close)
	t.Cleanup(srv.Close)
	pumpTrunk(cli, srv)
	go func() {
		for {
			st, err := srv.Accept()
			if err != nil {
				return
			}
			_, port, _ := net.SplitHostPort(st.Target())
			go serveHub(st, port)
		}
	}()
	h := &Holder{}
	h.Set(hubSess{s: cli})
	addr := hubTLSPipe(t, h)

	w := NewWSS(token, config.Outbound{
		Type: "ws", URL: "wss://" + addr + "/api/v1/sync",
		Fingerprint: "go", Insecure: true,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	if err := w.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	time.Sleep(12 * time.Second)
	echoPing(t, w, echo.Addr().String())
}

// TestHubWSSTrunkMuxEcho is the live path: member WS → pipeHub → WS trunk → controller.
func TestHubWSSTrunkMuxEcho(t *testing.T) {
	hubTestCleanup(t)
	const memberTok, relayTok = "lt_alice", "lt_ru1"
	prevFleet, prevAuth, prevRelay := FleetCtl, AuthKeys, RelayKeys
	t.Cleanup(func() {
		FleetCtl, AuthKeys, RelayKeys = prevFleet, prevAuth, prevRelay
	})
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	members, relays := identity.NewRing(), identity.NewRing()
	members.Put("alice", memberTok)
	relays.Put("ru1", relayTok)
	AuthKeys, RelayKeys = members, relays
	FleetCtl = NewFleet(priv, &config.ServerConfig{Relays: []config.RelayEntry{{ID: "ru1"}}})

	info := NodeInfo{
		Caps:   wire.NodeCaps,
		WSPath: "/api/v1/sync", GetPath: "/static/v3/build",
	}
	wss := &WSSServer{Token: []byte("node"), Info: info}
	gs := NewGETServer("node", "/static/v3/build")
	gs.Info = info
	hnd := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			wss.ServeHTTP(w, r)
			return
		}
		if gs.Match(r.URL.Path) {
			gs.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
	Hub = hnd
	hs := httptest.NewTLSServer(hnd)
	t.Cleanup(hs.Close)

	rw := NewWSS(relayTok, config.Outbound{
		Type: "ws", URL: "wss://" + strings.TrimPrefix(hs.URL, "https://") + "/api/v1/sync",
		Fingerprint: "go", Insecure: true,
	})
	rw.offer = wire.MemberCaps | wire.CapRelay
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	t.Cleanup(cancel)
	if err := rw.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rw.Close() })

	holder := &Holder{}
	holder.Set(rw)
	addr := hubTLSPipe(t, holder)

	w := NewWSS(memberTok, config.Outbound{
		Type: "ws", URL: "wss://" + addr + "/api/v1/sync",
		Fingerprint: "go", Insecure: true,
	})
	if err := w.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	uploadSink(t, w, sinkTCP(t, 64<<10), 64<<10, 8*time.Second)
	uploadSink(t, w, sinkTCP(t, 256<<10), 256<<10, 8*time.Second)
}

// TestHubWSSTrunkStripeSwap is the same 64 KiB mux-up with WAN stripe on
// loopback: rotateTrunk must keep hub:* across several 8 KiB 5-tuples.
func TestHubWSSTrunkStripeSwap(t *testing.T) {
	hubTestCleanup(t)
	testStripeLoopback = true
	t.Cleanup(func() { testStripeLoopback = false })
	const memberTok, relayTok = "lt_alice", "lt_ru1"
	prevFleet, prevAuth, prevRelay := FleetCtl, AuthKeys, RelayKeys
	t.Cleanup(func() {
		FleetCtl, AuthKeys, RelayKeys = prevFleet, prevAuth, prevRelay
	})
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	members, relays := identity.NewRing(), identity.NewRing()
	members.Put("alice", memberTok)
	relays.Put("ru1", relayTok)
	AuthKeys, RelayKeys = members, relays
	FleetCtl = NewFleet(priv, &config.ServerConfig{Relays: []config.RelayEntry{{ID: "ru1"}}})

	info := NodeInfo{
		Caps:   wire.NodeCaps,
		WSPath: "/api/v1/sync", GetPath: "/static/v3/build",
	}
	wss := &WSSServer{Token: []byte("node"), Info: info}
	hnd := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			wss.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
	Hub = hnd
	hs := httptest.NewTLSServer(hnd)
	t.Cleanup(hs.Close)
	// Second 5-tuple must full-handshake: utls session resume vs httptest
	// is "no cipher suite" and rotateTrunk would fall back to Supervise.
	hs.TLS.SessionTicketsDisabled = true

	rw := NewWSS(relayTok, config.Outbound{
		Type: "ws", URL: "wss://" + strings.TrimPrefix(hs.URL, "https://") + "/api/v1/sync",
		Fingerprint: "go", Insecure: true,
	})
	rw.offer = wire.MemberCaps | wire.CapRelay
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	if err := rw.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rw.Close() })

	holder := &Holder{}
	holder.Set(rw)
	addr := hubTLSPipe(t, holder)

	w := NewWSS(memberTok, config.Outbound{
		Type: "ws", URL: "wss://" + addr + "/api/v1/sync",
		Fingerprint: "go", Insecure: true,
	})
	if err := w.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	uploadSink(t, w, sinkTCP(t, 64<<10), 64<<10, 25*time.Second)
}

// TestHubWSSTrunkPOSTBody is member HTTP POST → pipeHub → WSS trunk, no inner loft WS.
func TestHubWSSTrunkPOSTBody(t *testing.T) {
	hubTestCleanup(t)
	const memberTok, relayTok = "lt_alice", "lt_ru1"
	prevFleet, prevAuth, prevRelay := FleetCtl, AuthKeys, RelayKeys
	t.Cleanup(func() {
		FleetCtl, AuthKeys, RelayKeys = prevFleet, prevAuth, prevRelay
	})
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	members, relays := identity.NewRing(), identity.NewRing()
	members.Put("alice", memberTok)
	relays.Put("ru1", relayTok)
	AuthKeys, RelayKeys = members, relays
	FleetCtl = NewFleet(priv, &config.ServerConfig{Relays: []config.RelayEntry{{ID: "ru1"}}})

	body := make([]byte, 64<<10)
	for i := range body {
		body[i] = byte(i)
	}
	gotn := make(chan int, 1)
	Hub = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, err := io.Copy(io.Discard, r.Body)
		gotn <- int(n)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte("OK"))
	})
	info := NodeInfo{Caps: wire.NodeCaps, WSPath: "/api/v1/sync"}
	hnd := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			(&WSSServer{Token: []byte("node"), Info: info}).ServeHTTP(w, r)
			return
		}
		Hub.ServeHTTP(w, r)
	})
	hs := httptest.NewTLSServer(hnd)
	t.Cleanup(hs.Close)
	rw := NewWSS(relayTok, config.Outbound{
		Type: "ws", URL: "wss://" + strings.TrimPrefix(hs.URL, "https://") + "/api/v1/sync",
		Fingerprint: "go", Insecure: true,
	})
	rw.offer = wire.MemberCaps | wire.CapRelay
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	t.Cleanup(cancel)
	if err := rw.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rw.Close() })
	h := &Holder{}
	h.Set(rw)
	addr := hubTLSPipe(t, h)

	cli := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}}
	req, err := http.NewRequest("POST", "https://"+addr+"/upload", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = int64(len(body))
	res, err := cli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	select {
	case n := <-gotn:
		if n != len(body) {
			t.Fatalf("body %d want %d", n, len(body))
		}
	case <-time.After(8 * time.Second):
		t.Fatal("no body")
	}
}

// TestHubWSSTrunkRawWS echoes binary WS messages through pipeHub+WSS trunk
// with no inner loft mux, to isolate inner WS framing on hub:*.
func TestHubWSSTrunkRawWS(t *testing.T) {
	hubTestCleanup(t)
	const relayTok = "lt_ru1"
	prevFleet, prevAuth, prevRelay := FleetCtl, AuthKeys, RelayKeys
	t.Cleanup(func() {
		FleetCtl, AuthKeys, RelayKeys = prevFleet, prevAuth, prevRelay
	})
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	relays := identity.NewRing()
	relays.Put("ru1", relayTok)
	AuthKeys, RelayKeys = identity.NewRing(), relays
	FleetCtl = NewFleet(priv, &config.ServerConfig{Relays: []config.RelayEntry{{ID: "ru1"}}})

	Hub = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
			InsecureSkipVerify: true, OriginPatterns: []string{"*"},
			CompressionMode: websocket.CompressionDisabled,
		})
		if err != nil {
			return
		}
		defer c.Close(websocket.StatusNormalClosure, "")
		c.SetReadLimit(2 << 20)
		ctx := context.Background()
		go func() {
			buf := make([]byte, 12<<10)
			for {
				if err := c.Write(ctx, websocket.MessageBinary, buf); err != nil {
					return
				}
			}
		}()
		for {
			_, _, err := c.Read(ctx)
			if err != nil {
				return
			}
		}
	})
	info := NodeInfo{Caps: wire.NodeCaps, WSPath: "/api/v1/sync"}
	hnd := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/sync") && !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/api/v1/sync" {
			(&WSSServer{Token: []byte("node"), Info: info}).ServeHTTP(w, r)
			return
		}
		Hub.ServeHTTP(w, r)
	})
	hs := httptest.NewTLSServer(hnd)
	t.Cleanup(hs.Close)
	rw := NewWSS(relayTok, config.Outbound{
		Type: "ws", URL: "wss://" + strings.TrimPrefix(hs.URL, "https://") + "/api/v1/sync",
		Fingerprint: "go", Insecure: true,
	})
	rw.offer = wire.MemberCaps | wire.CapRelay
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	t.Cleanup(cancel)
	if err := rw.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rw.Close() })
	h := &Holder{}
	h.Set(rw)
	addr := hubTLSPipe(t, h)

	wsURL := "wss://" + addr + "/echo"
	c, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true, NextProtos: []string{"http/1.1"}},
		}},
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(websocket.StatusNormalClosure, "")
	c.SetReadLimit(2 << 20)
	go func() {
		for {
			if _, _, err := c.Read(ctx); err != nil {
				return
			}
		}
	}()
	payload := make([]byte, 48<<10)
	for i := range payload {
		payload[i] = byte(i)
	}
	for i := 0; i < 4; i++ {
		if err := c.Write(ctx, websocket.MessageBinary, payload); err != nil {
			t.Fatalf("write %d %v", i, err)
		}
	}
	time.Sleep(200 * time.Millisecond)
}

// TestBounceCopyWriteErrorUnblocksReader: dst.Write error must not leave a
// drain goroutine; spliceHub still owns src (Close would kill the reverse copy).
func TestBounceCopyWriteErrorUnblocksReader(t *testing.T) {
	pr, pw := net.Pipe()
	defer pr.Close()
	defer pw.Close()
	done := make(chan struct{})
	go func() {
		bounceCopy(errWriter{}, pr)
		close(done)
	}()
	if _, err := pw.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	_ = pw.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("bounceCopy leaked after Write error")
	}
}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
