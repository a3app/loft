package transport

// WebSocket echo and unknown-front Start tests.

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/a3app/loft/internal/config"
	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/wire"
)

// TestWSSEcho opens a mux TCP echo through the WebSocket front.
func TestWSSEcho(t *testing.T) {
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
	hs := httptest.NewServer(&WSSServer{Token: []byte(token)})
	defer hs.Close()
	wsURL := "ws" + strings.TrimPrefix(hs.URL, "http")

	w := NewWSS(token, config.Outbound{
		Type:        "ws",
		URL:         wsURL,
		Fingerprint: "go",
		Insecure:    true,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := w.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	conn, err := w.Open(echo.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte("ping-cdn")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 8)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatal(err)
	}
	if string(buf) != "ping-cdn" {
		t.Fatalf("got %q", buf)
	}
}

// TestStartUnknown rejects an outbound type that is not a known front.
func TestStartUnknown(t *testing.T) {
	_, err := Start(context.Background(), "t", config.Outbound{Type: "nope", URL: "https://x"})
	if err == nil {
		t.Fatal("expected error")
	}
}

// TestWSSThroughput moves 2 MiB each way over WebSocket. The live Mac GUI
// uses -type ws; GET inflight does not apply. Localhost should be far above
// the Yandex ZeroTier bar (~34 Mbit).
func TestWSSThroughput(t *testing.T) {
	isolateTestMux(t)
	const nbyte = 2 << 20
	const token = "test-token-please-change"
	hs := httptest.NewServer(&WSSServer{Token: []byte(token)})
	defer hs.Close()
	wsURL := "ws" + strings.TrimPrefix(hs.URL, "http")

	w := NewWSS(token, config.Outbound{
		Type:        "ws",
		URL:         wsURL,
		Fingerprint: "go",
		Insecure:    true,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := w.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	downDT := measureDownload(t, w, nbyte, 20*time.Second)
	downM := float64(nbyte) / downDT.Seconds() * 8 / 1e6
	upDT := measureUpload(t, w, nbyte, 20*time.Second)
	upM := float64(nbyte) / upDT.Seconds() * 8 / 1e6
	t.Logf("ws 2MiB down %.2f Mbit/s in %s; up %.2f Mbit/s in %s", downM, downDT, upM, upDT)
	requireThroughput(t, "ws download", downM, 80)
	requireThroughput(t, "ws upload", upM, 80)
}

func TestWsPullMaxRelayCaps(t *testing.T) {
	s := mux.NewClient()
	max, _ := wsPullMax(s, time.Millisecond)
	if max != standPull() {
		t.Fatalf("member pull %d", max)
	}
	s.SetRelay("msk1")
	max, wait := wsPullMax(s, time.Millisecond)
	if max != trunkPullBytes {
		t.Fatalf("relay pull %d want %d", max, trunkPullBytes)
	}
	_ = s.Enqueue(wire.Frame{Cmd: wire.CmdPing, Payload: []byte("xxxxxxxx")})
	max, wait = wsPullMax(s, time.Millisecond)
	if max != trunkPullBytes || wait != 0 {
		t.Fatalf("relay+pri pull %d wait %s", max, wait)
	}
}

func TestTrunkStripeBytesUnderPathQuota(t *testing.T) {
	if trunkStripeBytes <= 0 || trunkStripeBytes > 24<<10 {
		t.Fatalf("stripe %d", trunkStripeBytes)
	}
	if trunkStripePrefetch <= 0 || trunkStripePrefetch >= trunkStripeBytes {
		t.Fatalf("prefetch %d stripe %d", trunkStripePrefetch, trunkStripeBytes)
	}
	if trunkRemoteLoopback(nil) {
		t.Fatal("nil tcp")
	}
	if !waitTrunkFlushed(nil) {
		t.Fatal("nil tcp flushed")
	}
	if trunkWriteTO <= 0 || trunkWriteTO >= wsWriteTO {
		t.Fatalf("trunk write to %v ws %v", trunkWriteTO, wsWriteTO)
	}
}

func TestTrunkRotateErrors(t *testing.T) {
	if errors.Is(errTrunkFlush, errTrunkRotate) {
		t.Fatal("flush is rotate")
	}
	if errors.Is(errTrunkRotate, errTrunkFlush) {
		t.Fatal("rotate is flush")
	}
}
