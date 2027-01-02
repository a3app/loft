package checkpoint

import (
	"bytes"
	"errors"
	"testing"
)

func blankTree() *memory {
	return &memory{bytes: bytes.Repeat([]byte{0xa5}, Page+3*chunk)}
}

func TestStreamRoundTrip(t *testing.T) {
	a, b := blankTree(), blankTree()
	first, _ := OpenTree(a)
	second, _ := OpenTree(b)
	if index, err := Latest(first, second); index != -1 || err != nil {
		t.Fatal("fresh slots")
	}
	content := bytes.Repeat([]byte("binary\x00"), 39000)
	w := Writer(b)
	for i := 0; i < len(content); i += 5987 {
		if err := w.Put(content[i:min(i+5987, len(content))]); err != nil {
			t.Fatal(err)
		}
	}
	rec, err := w.Commit(7, 706)
	if err != nil {
		t.Fatal(err)
	}
	if index, err := Latest(first, rec); index != 1 || err != nil {
		t.Fatal("selection")
	}
	if index, err := Latest(rec, first); index != 0 || err != nil {
		t.Fatal("selection")
	}
	if _, err := Latest(rec, rec); err == nil {
		t.Fatal("tie accepted")
	}
	r := rec.Reader()
	out := make([]byte, len(content))
	for i := 0; i < len(out); i += 4093 {
		if err := r.Get(out[i:min(i+4093, len(out))]); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(out, content) || r.Remaining() != 0 || r.Get([]byte{1}) == nil {
		t.Fatal("wrong payload or overread")
	}
	for _, offset := range []int{0, 8, 12, 16, 20, 24, Page, Page + chunk, Page + len(content) - 1} {
		b.bytes[offset] ^= 1
		invalid, err := OpenTree(b)
		if err != nil || invalid.Seq != 0 || invalid.Empty {
			t.Fatal("damage ignored", offset)
		}
		if _, err = Latest(first, invalid); err == nil {
			t.Fatal("silent reset")
		}
		b.bytes[offset] ^= 1
	}
}

func TestInterruptedTree(t *testing.T) {
	for phase := 1; phase <= 5; phase++ {
		a, b := blankTree(), blankTree()
		old := Writer(a)
		if err := old.Put([]byte("prior generation")); err != nil {
			t.Fatal(err)
		}
		prev, err := old.Commit(1, 1)
		if err != nil {
			t.Fatal(err)
		}
		b.fail = phase
		w := Writer(b)
		err = w.Put(bytes.Repeat([]byte("a"), chunk+3))
		if err == nil {
			_, err = w.Commit(2, 2)
		}
		if !errors.Is(err, interrupted) {
			t.Fatal(phase, err)
		}
		good, err := OpenTree(a)
		if err != nil || good != prev {
			t.Fatal("lost prior generation")
		}
		next, err := OpenTree(b)
		if err != nil {
			t.Fatal(err)
		}
		if next.Seq != 0 && (phase != 5 || next.Seq != 2) {
			t.Fatal("partial generation accepted")
		}
		if _, err = Latest(good, next); err != nil {
			t.Fatal("unrecoverable")
		}
	}
}

func TestTreeBounds(t *testing.T) {
	a := blankTree()
	w := Writer(a)
	w.pos = TreeBytes - Page
	if w.Put([]byte("overflow")) == nil || a.calls != 0 {
		t.Fatal("overflow")
	}
	w = Writer(a)
	if _, err := w.Commit(1, 10); err == nil {
		t.Fatal("empty tree")
	}
	if err := w.Put([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Commit(0, 1); err == nil {
		t.Fatal("sequence overflow")
	}
	if _, err := w.Commit(1, 32769); err == nil {
		t.Fatal("too many entries")
	}
	if a.calls != 0 {
		t.Fatal("invalid commit touched medium")
	}
	a.readError = true
	if _, err := OpenTree(a); !errors.Is(err, interrupted) {
		t.Fatal("ignored read error")
	}
}

// Once both files have been used, a partial overwrite must never be treated
// as a newer snapshot. A shorter successful write must hide the old tail.
func TestTreeReuseAndShrink(t *testing.T) {
	save := func(f *memory, seq uint32, data []byte) {
		t.Helper()
		w := Writer(f)
		if err := w.Put(data); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Commit(seq, 1); err != nil {
			t.Fatal(err)
		}
	}
	a, b := blankTree(), blankTree()
	save(a, 1, bytes.Repeat([]byte{1}, chunk+35))
	save(b, 2, []byte("current"))
	a.fail = a.calls + 1
	w := Writer(a)
	if err := w.Put(bytes.Repeat([]byte{2}, chunk)); !errors.Is(err, interrupted) {
		t.Fatal("expected interrupted overwrite")
	}
	left, err := OpenTree(a)
	if err != nil || left.Seq != 0 || left.Empty {
		t.Fatal("torn overwrite accepted")
	}
	right, err := OpenTree(b)
	if err != nil || right.Seq != 2 {
		t.Fatal("active snapshot lost")
	}
	if index, err := Latest(left, right); err != nil || index != 1 {
		t.Fatal("wrong fallback")
	}
	save(a, 3, []byte("new"))
	left, err = OpenTree(a)
	if err != nil || left.Seq != 3 || left.Length != 3 {
		t.Fatal("slot reuse failed")
	}
	r := left.Reader()
	data := make([]byte, 3)
	if r.Get(data) != nil || string(data) != "new" || r.Get(data[:1]) == nil {
		t.Fatal("old data exposed past shorter payload")
	}
}
