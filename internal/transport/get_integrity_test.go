package transport

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	utls "github.com/refraction-networking/utls"

	"github.com/a3app/loft/internal/config"
)

// A lost request and a lost response must produce the same byte stream.
// The origin may have ingested the Cookie before the connection closed.
func TestGETDataSurvivesEOF(t *testing.T) {
	for _, stage := range []string{"before_ingest", "after_ingest", "reported"} {
		t.Run(stage, func(t *testing.T) {
			echo := echoListener(t)
			gs := NewGETServer("test-token-please-change", "/static/v3/build")
			var armed, dropped atomic.Bool
			var client atomic.Pointer[GET]
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if armed.Load() && len(r.Header.Get("Cookie")) > 640 && dropped.CompareAndSwap(false, true) {
					if stage != "before_ingest" {
						gs.ServeHTTP(httptest.NewRecorder(), r)
						if stage == "reported" {
							// A slower, earlier GET can report this uplink before we
							// learn that the HTTP response itself was lost.
							_, id := parseGETPath(gs.Path, r.URL.Path)
							seq, err := strconv.ParseUint(id, 10, 64)
							if err != nil {
								t.Error(err)
							}
							client.Load().noteApplied(seq)
						}
					}
					w.Header().Set("Content-Length", "1000")
					w.WriteHeader(http.StatusOK)
					return
				}
				gs.ServeHTTP(w, r)
			}))
			defer ts.Close()
			inflight := 4
			if stage == "reported" {
				inflight = 1
			}
			g := startGET(t, ts.URL, inflight)
			client.Store(g)
			defer g.Close()
			st, err := g.Open(echo.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			st.SetDeadline(time.Now().Add(4 * time.Second))
			want := make([]byte, 32<<10)
			for i := range want {
				want[i] = byte(i/128 + i)
			}
			armed.Store(true)
			if _, err = st.Write(want); err != nil {
				t.Fatal(err)
			}
			got := make([]byte, len(want))
			n, err := io.ReadFull(st, got)
			if !dropped.Load() || err != nil || !bytes.Equal(got, want) {
				t.Fatalf("dropped=%v, echo %d/%d, equal=%v: %v", dropped.Load(), n, len(want), bytes.Equal(got, want), err)
			}
		})
	}
}

func TestGETRetryLostHello(t *testing.T) {
	var attempts atomic.Int32
	gs := NewGETServer("test-token-please-change", "/static/v3/build")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Load() < 2 && cookieHandshake(r, gs.Token) && attempts.Add(1) == 1 {
			gs.ServeHTTP(httptest.NewRecorder(), r)
			w.Header().Set("Content-Length", "1000")
			w.WriteHeader(http.StatusOK)
			return
		}
		gs.ServeHTTP(w, r)
	}))
	defer ts.Close()
	g := startGET(t, ts.URL, 2)
	defer g.Close()
	if attempts.Load() != 2 || gs.NSessions() != 1 {
		t.Fatalf("attempts=%d, sessions=%d", attempts.Load(), gs.NSessions())
	}
	echo := echoListener(t)
	st, err := g.Open(echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.SetDeadline(time.Now().Add(4 * time.Second))
	if _, err = st.Write([]byte("ok")); err != nil {
		t.Fatal(err)
	}
	var got [2]byte
	if _, err = io.ReadFull(st, got[:]); err != nil || string(got[:]) != "ok" {
		t.Fatalf("first stream after lost Status: %v", err)
	}
}

type recordErrorTransport struct {
	calls int
	err   error
}

func (r *recordErrorTransport) RoundTrip(*http.Request) (*http.Response, error) {
	r.calls++
	return nil, r.err
}

func TestGETHandshakeRetryBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name  string
		err   error
		calls int
	}{
		{"eof", io.EOF, 3},
		{"truncated", io.ErrUnexpectedEOF, 3},
		{"header", utls.RecordHeaderError{Msg: "first record does not look like a TLS handshake"}, 3},
		{"local MAC", &net.OpError{Op: "local error", Err: errors.New("tls: bad record MAC")}, 3},
		{"remote MAC", &net.OpError{Op: "remote error", Err: errors.New("tls: bad record MAC")}, 3},
		{"certificate", x509.UnknownAuthorityError{Cert: &x509.Certificate{}}, 1},
		{"untyped", errors.New("tls: bad record MAC"), 1},
		{"status", errors.New("GET front: status 403: local error: tls: bad record MAC"), 1},
		{"cancel", context.Canceled, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearClientHold()
			t.Cleanup(clearClientHold)
			g, err := NewGET("test-token-please-change", config.Outbound{Type: "get", URL: "https://example.test"})
			if err != nil {
				t.Fatal(err)
			}
			tr := &recordErrorTransport{err: tc.err}
			g.client.Transport = tr
			if err = g.Start(context.Background()); err == nil || tr.calls != tc.calls || g.seq.Load() != 1 {
				t.Fatalf("got %d calls, seq %d, err=%v", tr.calls, g.seq.Load(), err)
			}
			if tc.calls == 3 && !frontReset(&url.Error{Op: "Get", Err: tc.err}) {
				t.Fatal("worker won't recover")
			}
		})
	}
}

func TestGETCacheCoversUploadWindow(t *testing.T) {
	ss := &serverSess{}
	body := []byte("sealed response")
	ss.rememberReply(2, body)
	for seq := uint64(3); seq <= getReorderLimit+1; seq++ {
		ss.rememberReply(seq, []byte("later"))
	}
	if !bytes.Equal(ss.replayReply(2), body) {
		t.Fatal("lost early reply while client could still retry")
	}
}

func TestGETCacheByteLimit(t *testing.T) {
	ss := &serverSess{}
	body := make([]byte, 256<<10)
	for seq := uint64(1); seq <= replyCacheN+2; seq++ {
		ss.rememberReply(seq, body)
	}
	if ss.replyBytes > replyCacheBytes || len(ss.replies) > replyCacheN {
		t.Fatalf("reply cache grew to %d bytes, %d entries", ss.replyBytes, len(ss.replies))
	}
	if ss.replayReply(1) != nil || len(ss.replayReply(replyCacheN+2)) != len(body) {
		t.Fatal("wrong eviction order")
	}
	for _, expired := range [][]byte{ss.replayReply(3), ss.rememberReply(3, []byte("replacement"))} {
		if expired == nil || len(expired) > 0 {
			t.Fatal("expired response can be replaced with fresh data")
		}
		w := httptest.NewRecorder()
		new(GETServer).writeSealed(w, httptest.NewRequest("GET", "/", nil), expired)
		if w.Code != http.StatusConflict {
			t.Fatal("lost response treated as success")
		}
	}
}

// Simulate the transport reporting a fatal TLS alert for a data request.
// The worker must reopen the front and recover the same stream on a new pool.
type macFailureTransport struct {
	http.RoundTripper
	failed atomic.Bool
}

func (tr *macFailureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if len(req.Header.Get("Cookie")) > 2000 && tr.failed.CompareAndSwap(false, true) {
		return nil, &net.OpError{Op: "local error", Err: errors.New("tls: bad record MAC")}
	}
	return tr.RoundTripper.RoundTrip(req)
}

func TestGETDataSurvivesRecordFailure(t *testing.T) {
	clearClientHold()
	t.Cleanup(clearClientHold)
	echo := echoListener(t)
	gs := NewGETServer("test-token-please-change", "/static/v3/build")
	ts := httptest.NewServer(http.HandlerFunc(gs.ServeHTTP))
	defer ts.Close()
	g, err := NewGET("test-token-please-change", config.Outbound{Type: "get", URL: ts.URL, Path: "/static/v3/build", HeaderBudget: 4096, Inflight: 4})
	if err != nil {
		t.Fatal(err)
	}
	original := g.client
	tr := &macFailureTransport{RoundTripper: original.Transport}
	original.Transport = tr
	if err = g.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	st, err := g.Open(echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.SetDeadline(time.Now().Add(4 * time.Second))
	want := bytes.Repeat([]byte("recover a TLS record"), 512)
	if _, err = st.Write(want); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(want))
	if _, err = io.ReadFull(st, got); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("stream did not recover: %v", err)
	}
	if !tr.failed.Load() || g.pickClient() == original || gs.NSessions() != 1 {
		t.Fatal("expected a fresh connection pool and one session")
	}
}

// Exercise a real, certificate-verified TLS stream inside GET. Drop an
// interior Cookie after the inner handshake, while a large record is in
// flight. A Pad in place of its Data used to break TLS record integrity.
func TestGETInnerTLSAfterLostCookie(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("inner TLS read: %v", err)
			return
		}
		_, _ = w.Write(body)
	}))
	defer origin.Close()
	gs := NewGETServer("test-token-please-change", "/static/v3/build")
	var ready atomic.Bool
	var bulk atomic.Int32
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ready.Load() && len(r.Header.Get("Cookie")) > 2000 && bulk.Add(1) == 2 {
			w.Header().Set("Content-Length", "1000")
			w.WriteHeader(http.StatusOK)
			return
		}
		gs.ServeHTTP(w, r)
	}))
	defer front.Close()
	g := startGET(t, front.URL, 1)
	defer g.Close()
	tr := origin.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig.DynamicRecordSizingDisabled = true
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) { return g.Open(addr) }
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 6 * time.Second}
	want := bytes.Repeat([]byte("inner TLS stream"), 4096)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, origin.URL, bytes.NewReader(want))
	if err != nil {
		t.Fatal(err)
	}
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { ready.Store(true) }}))
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil || !bytes.Equal(got, want) || bulk.Load() < 2 {
		t.Fatalf("inner TLS echo %d/%d, bulk requests %d: %v", len(got), len(want), bulk.Load(), err)
	}
}
