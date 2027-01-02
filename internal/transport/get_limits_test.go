package transport

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	ecrypto "github.com/a3app/loft/internal/crypto"
	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/wire"
)

func TestGETCookieLimitAndOrder(t *testing.T) {
	for _, enc := range []byte{wire.UplinkBase64, wire.UplinkCookie85} {
		for _, h := range []int{1024, 4096, 8192, 16384, 24576, 65535} {
			t.Run(fmt.Sprintf("%d-%d", enc, h), func(t *testing.T) {
				g := &GET{sess: mux.NewClient()}
				defer g.sess.Close()
				g.budget.Store(int32(h))
				g.uplinkEnc.Store(int32(enc))
				st, err := g.sess.Open("example.org:443")
				if err != nil {
					t.Fatal(err)
				}
				want := bytes.Repeat([]byte("GET payload 123456789"), 2400)
				if _, err = st.Write(want); err != nil {
					t.Fatal(err)
				}
				var got []byte
				opened := false
				for jobs := 0; g.sess.OutQueued() > 0; jobs++ {
					if jobs > 128 {
						t.Fatal("uplink stalled")
					}
					limit := g.uplinkBudget()
					fs := g.sess.Pull(limit, 0)
					if jobs == 0 {
						fs = append([]wire.Frame{wire.TuneFrame(wire.Tune413, 4, uint16(h))}, fs...)
					}
					fs, err = g.fitUplink(fs, limit)
					if err != nil {
						t.Fatal(err)
					}
					for _, part := range wire.SplitUplink(fs) {
						raw, err := wire.EncodeBatch(part)
						if err != nil {
							t.Fatal(err)
						}
						blob := make([]byte, len(raw)+ecrypto.SealOverhead)
						if n := len("session=") + len(wire.EncodeUplink(blob, enc)); n > h {
							t.Fatalf("encoded %d > %d", n, h)
						}
						for _, f := range part {
							switch f.Cmd {
							case wire.CmdOpen:
								opened = true
							case wire.CmdData:
								if !opened {
									t.Fatal("data before open")
								}
								got = append(got, f.Payload...)
							}
						}
					}
				}
				if !bytes.Equal(got, want) {
					t.Fatalf("corrupt stream, got %d bytes", len(got))
				}
			})
		}
	}
}

func TestGETLeaveAfterCanceledRequests(t *testing.T) {
	ss := pullWinSess(2, false)
	defer ss.mux.Close()
	ss.nextSeq = 2
	ss.ingestAndPull(5, []wire.Frame{{Cmd: wire.CmdLeave}}, 0, false)
	if !ss.mux.Closed() {
		t.Fatal("standalone Leave queued behind canceled GETs")
	}
}

func TestGETRetiredTicket(t *testing.T) {
	gs := NewGETServer("test", "/test")
	h := wire.Hello{Version: 1, InstanceID: t.Name(), Min: wire.ProtoMin, Max: wire.Proto, Caps: wire.CapHold}
	a := gs.spawn([]byte("a"), h.Encode(), nil)
	gs.touch(a)
	b := gs.spawn([]byte("b"), h.Encode(), nil)
	defer gs.drop(b.id)
	defer b.mux.Close()
	if gs.get(a.id) != nil || lookupTicket(a.id) != nil || lookupTicket(b.id) != b {
		t.Fatal("wrong ticket after handover")
	}
	gs.expireIdle(a)
	a.ingestAndPull(2, []wire.Frame{{Cmd: wire.CmdLeave}}, 0, false)
	if b.mux.Closed() || b.mux != a.mux {
		t.Fatal("stale Leave closed adopted mux")
	}
}

func TestGETPadUsesDownlink(t *testing.T) {
	g := &GET{sess: mux.NewClient()}
	defer g.sess.Close()
	g.pad.setCeil(8)
	g.liveGetDown.Store(16 << 10)
	g.observeDownlink(100*time.Millisecond, []wire.Frame{{Cmd: wire.CmdPad, Payload: make([]byte, 8192)}})
	if g.pad.live() != padFloor {
		t.Fatal("padding grew window")
	}
	g.observeDownlink(100*time.Millisecond, []wire.Frame{{Cmd: wire.CmdData, Payload: make([]byte, 8192)}})
	if g.pad.live() != 8 {
		t.Fatal("download with empty uplink did not grow window")
	}
}

func TestGETTuneCannotRaiseCeilings(t *testing.T) {
	g := &GET{}
	g.cfg.HeaderBudget = 16 << 10
	g.cfg.Inflight = 96
	g.liveInflight.Store(96)
	g.budget.Store(16 << 10)
	g.applyStatusEdge(wire.Status{Inflight: 48, HeaderBudget: 8192})
	g.applyTune(wire.Tune{Event: wire.TuneSet, Inflight: 12, Budget: 4096})
	if g.slots() != 12 || g.headerLimit() != 4096 {
		t.Fatal("Tune failed to reduce window")
	}
	g.applyTune(wire.Tune{Event: wire.TuneSet, Inflight: 96, Budget: 32768})
	if g.slots() != 48 || g.headerLimit() != 8192 {
		t.Fatal("Tune exceeded negotiated ceilings")
	}
}

func TestGETTightKeepsSmallerHeaderBudget(t *testing.T) {
	g := &GET{}
	g.cfg.HeaderBudget = 4096
	g.applyStatusEdge(wire.Status{Edge: wire.EdgeTight, HeaderBudget: 16 << 10})
	if g.headerLimit() != 4096 {
		t.Fatalf("budget %d", g.headerLimit())
	}
}

func TestGETUploadObeysLiveTune(t *testing.T) {
	gs := NewGETServer("test-token-please-change", "/static/v3/build")
	var active, peak atomic.Int32
	var oversize atomic.Bool
	ts := startH2GET(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !cookieHandshake(r, gs.Token) {
			if len(r.Header.Get("Cookie")) > 2048 {
				oversize.Store(true)
			}
			n := active.Add(1)
			defer active.Add(-1)
			for prev := peak.Load(); n > prev && !peak.CompareAndSwap(prev, n); prev = peak.Load() {
			}
			time.Sleep(8 * time.Millisecond)
		}
		gs.ServeHTTP(w, r)
	}))
	g := startGET(t, ts.URL, 8)
	defer g.Close()
	g.applyTune(wire.Tune{Event: wire.TuneSet, Inflight: 2, Budget: 2048})
	ln := echoListener(t)
	defer ln.Close()
	c, err := g.Open(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	data := bytes.Repeat([]byte("window"), 4096)
	if _, err = c.Write(data); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(data))
	if _, err = io.ReadFull(c, got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, got) || peak.Load() != 2 || oversize.Load() {
		t.Fatalf("peak=%d oversize=%t equal=%t", peak.Load(), oversize.Load(), bytes.Equal(data, got))
	}
}
