// Two fixed-size files store complete, independently recoverable /opt trees.
// Only the inactive file is written. A valid header commits the payload.
package checkpoint

import (
	"errors"
	"hash/crc32"
)

const (
	TreeBytes = 64 << 20
	treeMagic = "LFTOPT02"
	chunk     = 128 << 10
)

type Tree struct {
	File   File
	Seq    uint32
	Length int
	CRC    uint32
	Count  int
	Empty  bool
}

// OpenTree verifies the entire payload before a single path is restored.
// Seq zero distinguishes a corrupt reservation from a verified checkpoint.
func OpenTree(f File) (Tree, error) {
	t := Tree{File: f}
	h := make([]byte, Page)
	if err := f.ReadAt(h, 0); err != nil {
		return t, err
	}
	t.Empty = true
	for _, b := range h {
		if b != 0xa5 {
			t.Empty = false
			break
		}
	}
	if string(h[:8]) != treeMagic || le.Uint32(h[24:]) != crc32.ChecksumIEEE(h[:24]) {
		return t, nil
	}
	t.Length = int(le.Uint32(h[12:]))
	t.CRC = le.Uint32(h[16:])
	t.Count = int(le.Uint32(h[20:]))
	if t.Length < 1 || t.Length > TreeBytes-Page || t.Count < 1 || t.Count > 32768 {
		return t, nil
	}
	b := make([]byte, chunk)
	var crc uint32
	for i := 0; i < t.Length; i += chunk {
		n := min(chunk, t.Length-i)
		if err := f.ReadAt(b[:n], Page+i); err != nil {
			return t, err
		}
		crc = crc32.Update(crc, crc32.IEEETable, b[:n])
	}
	if crc == t.CRC {
		t.Seq = le.Uint32(h[8:])
	}
	return t, nil
}

func Latest(a, b Tree) (int, error) {
	if a.Empty && b.Empty {
		return -1, nil
	}
	if a.Seq == b.Seq {
		return -1, errCorrupt
	}
	if a.Seq > b.Seq {
		return 0, nil
	}
	return 1, nil
}

type Stream struct {
	file             File
	pos, used, avail int
	buf              []byte
	crc              uint32
	limit            int
}

func (t Tree) Reader() *Stream {
	return &Stream{file: t.File, limit: t.Length, buf: make([]byte, chunk)}
}
func Writer(f File) *Stream {
	return &Stream{file: f, limit: TreeBytes - Page, buf: make([]byte, chunk)}
}
func (s *Stream) Remaining() int { return s.limit - s.pos }
func (s *Stream) Get(p []byte) error {
	if len(p) > s.Remaining() {
		return errCorrupt
	}
	for len(p) > 0 {
		if s.used == s.avail {
			s.used = 0
			s.avail = min(chunk, s.Remaining())
			if err := s.file.ReadAt(s.buf[:s.avail], Page+s.pos); err != nil {
				return err
			}
		}
		n := copy(p, s.buf[s.used:s.avail])
		s.used += n
		s.pos += n
		p = p[n:]
	}
	return nil
}
func (s *Stream) flush() error {
	if s.used == 0 {
		return nil
	}
	padded := (s.used + Page - 1) / Page * Page
	clear(s.buf[s.used:padded])
	if err := s.file.WriteAt(s.buf[:padded], Page+s.pos-s.used); err != nil {
		return err
	}
	s.used = 0
	return nil
}
func (s *Stream) Put(p []byte) error {
	if len(p) > s.Remaining() {
		return errors.New("tree too large")
	}
	s.crc = crc32.Update(s.crc, crc32.IEEETable, p)
	for len(p) > 0 {
		n := copy(s.buf[s.used:], p)
		s.used += n
		s.pos += n
		p = p[n:]
		if s.used == chunk {
			if err := s.flush(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Stream) Commit(seq uint32, count int) (Tree, error) {
	if seq == 0 || s.pos == 0 || count < 1 || count > 32768 {
		return Tree{}, errCorrupt
	}
	if err := s.flush(); err != nil {
		return Tree{}, err
	}
	if err := s.file.Sync(); err != nil {
		return Tree{}, err
	}
	h := make([]byte, Page)
	copy(h, treeMagic)
	le.PutUint32(h[8:], seq)
	le.PutUint32(h[12:], uint32(s.pos))
	le.PutUint32(h[16:], s.crc)
	le.PutUint32(h[20:], uint32(count))
	le.PutUint32(h[24:], crc32.ChecksumIEEE(h[:24]))
	if err := s.file.WriteAt(h, 0); err != nil {
		return Tree{}, err
	}
	if err := s.file.Sync(); err != nil {
		return Tree{}, err
	}
	t, err := OpenTree(s.file)
	if err != nil {
		return t, err
	}
	if t.Seq != seq || t.Length != s.pos || t.Count != count || t.CRC != s.crc {
		return t, errCorrupt
	}
	return t, nil
}
