package transport

// Stand: switches for throughput experiments, and the stripe batch format.
//
// A "stand" is the test bench where loft is measured between two hosts.
// Environment variables named LOFT_STAND_* change buffer sizes, how frames
// are spread over attached lanes (the "fan") and how lanes are written, so
// a run can compare variants without a rebuild. With none set, every
// function here returns the shipping value.
//
// Stripe is one fan mode: frames of one stream may go over different lanes,
// so each frame carries a sequence number and the receiver puts them back
// in order (stripeIngest). ingestPlain, the entry point every front uses
// for an opened batch, lives here because of that.

import (
	"encoding/binary"
	"io"
	"log"
	"os"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/wire"
)

// Stand measurement switches. Unset matches the shipping path.
// LOFT_STAND_TCPBUF and LOFT_STAND_LOWAT override the socket limits; unset is
// kernel autotune and a 16 KiB unsent cap.
//
//	LOFT_STAND_INNER     clear skips inner AEAD (both peers). unset/cache = production cache
//	LOFT_STAND_FAN       affinity | rr | stripe | off
//	LOFT_STAND_DISPATCH  sync | prefetch | queue
//	LOFT_STAND_GETDOWN   GET body bytes (16 KiB..1 MiB). unset = node.conf get_down / 256 KiB
//	LOFT_STAND_PADMAX    idle pad GETs in flight (client). unset = Status pad_max / slots/2, ≥8
//	LOFT_STAND_PADFULL   1 = wantFull packs every inflight slot (download)
//
// stripe puts a per-frame sequence in the sealed batch (leading 0xA5, which a
// normal length prefix cannot be: MaxPayload is 16 KiB). Both peers must set
// the same LOFT_STAND_INNER and LOFT_STAND_FAN. Do not set these on :444.

// standFan is LOFT_STAND_FAN: how attachFan spreads frames over lanes.
// affinity (the default) keeps a stream on one lane; rr picks lanes round
// robin; stripe is rr plus per-frame sequence numbers; off disables extra
// bulk lanes.
func standFan() string {
	switch os.Getenv("LOFT_STAND_FAN") {
	case "off", "rr", "stripe":
		return os.Getenv("LOFT_STAND_FAN")
	default:
		return "affinity"
	}
}

// standSpread is true when frames of one stream may use different lanes.
func standSpread() bool {
	switch standFan() {
	case "rr", "stripe":
		return true
	default:
		return false
	}
}

// Shipping stand (rollback en0 2026-11-04 04:13 attach-fix):
// LOWAT 16 KiB, DISPATCH sync, COPY io.Copy 32 KiB, PULL 48 KiB, FAN affinity.
// Env COPY=256k / LOWAT=off / DISPATCH=prefetch did not beat that table;
// drop-ins on de1 were removed. Speeds: GET-CDN 12.96/16.11 WS 10.27/42.83
// H2 8.77/39.23. Mux Pull is first-frame + drain; CmdData streamChunk 12 KiB.

// standDispatch is LOFT_STAND_DISPATCH: sync writes each lane inline;
// prefetch and queue hand writes to a per-lane goroutine with a queue of 2
// or 4 batches.
func standDispatch() string {
	switch os.Getenv("LOFT_STAND_DISPATCH") {
	case "prefetch", "queue":
		return os.Getenv("LOFT_STAND_DISPATCH")
	default:
		return "sync"
	}
}

// standPull is one sealed batch. Unset is wsPullBytes (48 KiB).
// Clamped under the 1 MiB h2/quic message cap.
func standPull() int {
	n := standEnvInt("LOFT_STAND_PULL", wsPullBytes)
	if n > (1<<20)-4096 {
		return (1 << 20) - 4096
	}
	return n
}

// standGetDown is the GET response body cap. def 0 is getDownlinkBytes
// (node.conf get_down / Status get_down). LOFT_STAND_GETDOWN overrides.
func standGetDown(def int) uint32 {
	if def <= 0 {
		def = getDownlinkBytes
	}
	return wire.ClampGetDown(standEnvInt("LOFT_STAND_GETDOWN", def))
}

// standPadMax is how many idle pad GETs may sit in flight. want is Status
// / Tune pad_max (0 = none). Unset env: want if set, else slots/2 at least 8.
// 1.0.43 shipped slots/4, at least 4.
func standPadMax(slots, want int) int {
	n := standEnvInt("LOFT_STAND_PADMAX", 0)
	if n <= 0 {
		if want > 0 {
			n = want
		} else {
			n = slots / 2
			if n < 8 {
				n = 8
			}
		}
	}
	n = int(wire.ClampPadMax(n))
	if n > slots {
		return slots
	}
	return n
}

// standPadFull is true when a live download may occupy every inflight
// slot with pads. Unset is off: filling 16 stampeded Yandex (pad n≈180,
// TTFB 2.4s, mux-down 8.8). Opt-in LOFT_STAND_PADFULL=1 for A/B.
func standPadFull() bool { return os.Getenv("LOFT_STAND_PADFULL") == "1" }

// notsentLowat is the shipping cap on unsent socket bytes.
const notsentLowat = 16 << 10

// standTCP reports a pinned SO_RCVBUF/SO_SNDBUF. Unset and "auto" do not pin:
// the kernel grows the buffer, which is the shipping path. A positive byte
// count pins that size for a stand comparison. A bad value does not pin.
func standTCP() (n int, pin bool) {
	v := os.Getenv("LOFT_STAND_TCPBUF")
	if v == "" || v == "auto" {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// standCopies is how many TCP sockets carry one mux when the fan is on.
// Unset is 1 (the owner plus the usual extra fronts). A direct path between
// these hosts puts about 20 Mbit/s on one TCP and keeps climbing past 8–32
// sockets, so one stream needs several sockets to use the path. Clamped 1..64.
func standCopies() int {
	n := standEnvInt("LOFT_STAND_COPIES", 1)
	if n < 1 {
		return 1
	}
	if n > 64 {
		return 64
	}
	return n
}

// standLowat is TCP_NOTSENT_LOWAT. Unset is notsentLowat. "0" and "off" leave
// the kernel limit. A positive count overrides the cap.
func standLowat() int {
	v := os.Getenv("LOFT_STAND_LOWAT")
	switch v {
	case "":
		return notsentLowat
	case "0", "off":
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return notsentLowat
	}
	return n
}

// standCopy is the hub splice buffer. Unset is io.Copy's 32 KiB.
func standCopy() int {
	n := standEnvInt("LOFT_STAND_COPY", 32<<10)
	if n > 4<<20 {
		return 4 << 20
	}
	return n
}

// standTrace turns on the stand write log (LOFT_STAND_TRACE=1).
func standTrace() bool { return os.Getenv("LOFT_STAND_TRACE") == "1" }

// standEnvInt is a positive integer from env name, or def.
func standEnvInt(name string, def int) int {
	v := os.Getenv(name)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return def
	}
	return n
}

// standRelay is io.Copy, or CopyBuffer when LOFT_STAND_COPY is set above 32 KiB.
func standRelay(dst io.Writer, src io.Reader) {
	n := standCopy()
	if n <= 32<<10 {
		_, _ = io.Copy(dst, src)
		return
	}
	buf := make([]byte, n)
	_, _ = io.CopyBuffer(dst, src, buf)
}

// standWrote logs the first writes and a one-line summary so a WAN run shows
// whether the sender waits a full RTT between batches.
func standWrote(n int, last *time.Time, writes, bytes *int, maxGap *time.Duration) {
	if !standTrace() || n <= 0 {
		return
	}
	now := time.Now()
	var gap time.Duration
	if !last.IsZero() {
		gap = now.Sub(*last)
		if gap > *maxGap {
			*maxGap = gap
		}
	}
	*last = now
	*writes++
	*bytes += n
	if *writes <= 8 || *writes%64 == 0 {
		log.Printf("stand write n=%d gap=%s total=%d writes=%d", n, gap.Round(time.Millisecond), *bytes, *writes)
	}
}

// pickRR is the next live lane after the last one used, or -1 if none.
func (f *attachFan) pickRR(lanes []fanLane) int {
	if len(lanes) == 0 {
		return -1
	}
	start := f.rr
	for n := 0; n < len(lanes); n++ {
		i := (start + n) % len(lanes)
		ln := lanes[i]
		if ln.write == nil || (ln.dead != nil && ln.dead.Load()) {
			continue
		}
		f.rr = i + 1
		return i
	}
	return -1
}

// standWrite is one queued batch for a lane writer goroutine.
type standWrite struct {
	write func([]byte) error
	dead  *atomic.Bool
	blob  []byte
}

// emit writes blob on lane ln, inline or through its queue (standDispatch).
// A failed write marks the lane dead.
func (f *attachFan) emit(ln fanLane, blob []byte) {
	switch standDispatch() {
	case "prefetch", "queue":
		f.enqueue(ln, blob)
	default:
		if err := ln.write(blob); err != nil && ln.dead != nil {
			ln.dead.Store(true)
		}
	}
}

// enqueue puts blob on ln's queue, starting that lane's writer on first use.
// It blocks while the queue is full.
func (f *attachFan) enqueue(ln fanLane, blob []byte) {
	depth := 2
	if standDispatch() == "queue" {
		depth = 4
	}
	f.qmu.Lock()
	if f.qs == nil {
		f.qs = map[int]chan standWrite{}
	}
	ch := f.qs[ln.id]
	if ch == nil {
		ch = make(chan standWrite, depth)
		f.qs[ln.id] = ch
		go standWriter(ch)
	}
	f.qmu.Unlock()
	ch <- standWrite{write: ln.write, dead: ln.dead, blob: blob}
}

// standWriter writes queued batches in order until ch closes.
func standWriter(ch <-chan standWrite) {
	for w := range ch {
		if w.write == nil {
			continue
		}
		if err := w.write(w.blob); err != nil && w.dead != nil {
			w.dead.Store(true)
		}
	}
}

// stripePack is 0xA5 || repeated u32be seq || u16be len || frame.
func stripePack(frames []wire.Frame, seqs []uint32) ([]byte, error) {
	out := []byte{0xA5}
	for i, f := range frames {
		b, err := f.Encode()
		if err != nil {
			return nil, err
		}
		var hdr [6]byte
		seq := uint32(0)
		if i < len(seqs) {
			seq = seqs[i]
		}
		binary.BigEndian.PutUint32(hdr[0:4], seq)
		binary.BigEndian.PutUint16(hdr[4:6], uint16(len(b)))
		out = append(out, hdr[:]...)
		out = append(out, b...)
	}
	return out, nil
}

// stripeParse undoes stripePack (without the leading 0xA5).
func stripeParse(plain []byte) ([]uint32, []wire.Frame, error) {
	var seqs []uint32
	var frames []wire.Frame
	for len(plain) > 0 {
		if len(plain) < 6 {
			return nil, nil, wire.ErrShort
		}
		seq := binary.BigEndian.Uint32(plain[0:4])
		n := int(binary.BigEndian.Uint16(plain[4:6]))
		plain = plain[6:]
		if len(plain) < n {
			return nil, nil, wire.ErrShort
		}
		f, _, err := wire.Decode(plain[:n])
		if err != nil {
			return nil, nil, err
		}
		plain = plain[n:]
		seqs = append(seqs, seq)
		frames = append(frames, f)
	}
	return seqs, frames, nil
}

// stripeRB is the reorder buffer of one mux: next is the sequence number
// expected next, hold keeps frames that arrived early.
type stripeRB struct {
	mu   sync.Mutex
	next uint32
	hold map[uint32]wire.Frame
}

var stripeTabs sync.Map // *mux.Session -> *stripeRB; removed when the mux closes

// stripeHoldMax caps the frames one mux keeps while waiting for a gap. A peer
// that never fills the gap would otherwise make the node hold them forever.
const stripeHoldMax = 4096

// stripeIngest pushes frames into sess in sequence order. Frames ahead of
// a gap wait in the buffer; duplicates and old frames are dropped.
//
// Stripe is a stand experiment, so a batch is taken only when this side runs
// with LOFT_STAND_FAN=stripe too; elsewhere any member could otherwise make
// the node buffer frames without limit. Overflowing the buffer closes the mux.
func stripeIngest(sess *mux.Session, body []byte) {
	if standFan() != "stripe" {
		return
	}
	seqs, frames, err := stripeParse(body)
	if err != nil || sess == nil {
		return
	}
	v, loaded := stripeTabs.LoadOrStore(sess, &stripeRB{hold: map[uint32]wire.Frame{}})
	if !loaded {
		go func() {
			<-sess.Done()
			stripeTabs.Delete(sess)
		}()
	}
	rb := v.(*stripeRB)
	rb.mu.Lock()
	var ready []wire.Frame
	overflow := false
	for i, f := range frames {
		seq := seqs[i]
		if seq < rb.next {
			continue
		}
		if seq == rb.next {
			ready = append(ready, f)
			rb.next++
			for {
				h, ok := rb.hold[rb.next]
				if !ok {
					break
				}
				delete(rb.hold, rb.next)
				ready = append(ready, h)
				rb.next++
			}
			continue
		}
		if len(rb.hold) >= stripeHoldMax {
			overflow = true
			break
		}
		rb.hold[seq] = f
	}
	rb.mu.Unlock()
	if overflow {
		sess.Close()
		return
	}
	// One gap filling releases every frame that was waiting. Pushing that
	// pile at once overflows the stream park and Reset drops a live download.
	// Hand the reader a slice at a time.
	const step = 8
	for len(ready) > 0 {
		n := step
		if n > len(ready) {
			n = len(ready)
		}
		sess.Push(ready[:n])
		ready = ready[n:]
		if len(ready) > 0 {
			runtime.Gosched()
		}
	}
}

// isStripe reports a stripe batch by its 0xA5 first byte.
func isStripe(plain []byte) bool {
	return len(plain) > 0 && plain[0] == 0xA5
}

// ingestPlain pushes one opened batch. A stripe batch is reordered first.
func ingestPlain(sess *mux.Session, plain []byte) bool {
	if isStripe(plain) {
		stripeIngest(sess, plain[1:])
		return true
	}
	frames, err := wire.DecodeBatchView(plain)
	if err != nil {
		// Trailing junk used to drop the whole batch, including hub Data
		// already encoded in this AEAD (inner WS then sees RSV on the next
		// header). Keep the valid prefix.
		var keep []wire.Frame
		buf := plain
		for len(buf) > 0 {
			f, n, e := wire.Decode(buf)
			if e != nil {
				break
			}
			keep = append(keep, f)
			buf = buf[n:]
		}
		if sess != nil && len(keep) > 0 {
			sess.Push(keep)
		}
		return false
	}
	if len(frames) > 0 && sess != nil {
		sess.Push(frames)
	}
	return true
}
