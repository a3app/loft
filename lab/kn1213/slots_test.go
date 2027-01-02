package checkpoint

import (
	"errors"
	"hash/crc32"
	"strings"
	"testing"
)

type memory struct {
	bytes       []byte
	calls, fail int
	readError   bool
}

var interrupted = errors.New("simulated failure")

func (m *memory) ReadAt(buf []byte, off int) error {
	if m.readError {
		return interrupted
	}
	copy(buf, m.bytes[off:off+len(buf)])
	return nil
}

func (m *memory) WriteAt(buf []byte, off int) error {
	m.calls++
	if m.calls == m.fail {
		copy(m.bytes[off:], buf[:10])
		return interrupted
	}
	copy(m.bytes[off:off+len(buf)], buf)
	return nil
}

func (m *memory) Sync() error {
	m.calls++
	if m.calls == m.fail {
		return interrupted
	}
	return nil
}

func seed(seq uint32, data string) *memory {
	b := make([]byte, Size)
	copy(b, magic)
	le.PutUint32(b[8:], seq)
	le.PutUint32(b[12:], uint32(len(data)))
	le.PutUint32(b[16:], crc32.ChecksumIEEE([]byte(data)))
	le.PutUint32(b[20:], crc32.ChecksumIEEE(b[:20]))
	copy(b[Page:], data)
	return &memory{bytes: b}
}

func open(t *testing.T, a, b *memory) *Pair {
	t.Helper()
	p, err := Open(a, b)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestInterruptedSave(t *testing.T) {
	for i, phase := range []string{"payload", "payload-sync", "header", "header-sync"} {
		t.Run(phase, func(t *testing.T) {
			a, b := seed(1, "original file contents"), seed(2, "active")
			p := open(t, a, b)
			a.fail = i + 1
			if err := p.Save("a newer configuration"); !errors.Is(err, interrupted) || p.Config() != "active" || b.calls != 0 {
				t.Fatal("failed write acknowledged")
			}
			q := open(t, a, b)
			// If the final flush failed, either complete generation may survive.
			if q.Config() != "active" && !(i == 3 && q.Config() == "a newer configuration") {
				t.Fatal("torn record accepted")
			}
			if err := p.Save("retry"); err != nil || open(t, a, b).Config() != "retry" {
				t.Fatal("retry failed", err)
			}
		})
	}
}

func TestLimitsAndRotation(t *testing.T) {
	a, b := seed(1, "old"), seed(2, "current")
	p := open(t, a, b)
	if p.Save("current") != nil || p.Save("") == nil || p.Save(strings.Repeat("x", Capacity+1)) == nil || a.calls+b.calls != 0 {
		t.Fatal("unexpected write")
	}
	for i, v := range []string{strings.Repeat("x", Capacity), "other", "short"} {
		if err := p.Save(v); err != nil {
			t.Fatal(err)
		}
		p = open(t, a, b)
		if p.Config() != v || int(p.Generation()) != i+3 || p.Degraded() {
			t.Fatal("round trip")
		}
	}
	for _, v := range a.bytes[Page+len("short"):] {
		if v != 0 {
			t.Fatal("stale data after shrink")
		}
	}
}

func TestCorruption(t *testing.T) {
	for _, pos := range []int{0, 8, 12, 16, 20, Page} {
		a, b := seed(1, "prior"), seed(2, "new")
		b.bytes[pos] ^= 1
		p := open(t, a, b)
		if p.Config() != "prior" || !p.Degraded() {
			t.Fatal("corrupt slot used", pos)
		}
		a.bytes[Page] ^= 1
		if _, err := Open(a, b); err == nil {
			t.Fatal("both slots corrupt")
		}
	}
}

func TestAmbiguousReadOrOverflow(t *testing.T) {
	a, b := seed(1, "a"), seed(1, "b")
	if _, err := Open(a, b); err == nil {
		t.Fatal("equal sequence")
	}
	b.readError = true
	if _, err := Open(a, b); !errors.Is(err, interrupted) {
		t.Fatal("ignored I/O error")
	}
	b = seed(^uint32(0), "last")
	if open(t, a, b).Save("overflow") == nil || a.calls+b.calls != 0 {
		t.Fatal("overflow")
	}
}
