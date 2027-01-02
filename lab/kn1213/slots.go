// Package checkpoint keeps two generations of one opaque configuration.
// The backing files have fixed lengths. There is only one writer.
package checkpoint

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
)

const (
	Page     = 4096
	Capacity = 1 << 20
	Size     = Page + Capacity
	magic    = "LFTUSB01"
)

// File operations must transfer the whole buffer or return an error.
type File interface {
	ReadAt([]byte, int) error
	WriteAt([]byte, int) error
	Sync() error
}

type record struct {
	seq  uint32
	data string
}

type Pair struct {
	files   [2]File
	entries [2]record
	current int
}

var (
	le         = binary.LittleEndian
	errCorrupt = errors.New("invalid Loft record")
)

func decode(file File) (record, error) {
	h := make([]byte, Page)
	if err := file.ReadAt(h, 0); err != nil {
		return record{}, err
	}
	seq, n := le.Uint32(h[8:]), le.Uint32(h[12:])
	if string(h[:8]) != magic || seq == 0 || n == 0 || n > Capacity || le.Uint32(h[20:]) != crc32.ChecksumIEEE(h[:20]) {
		return record{}, errCorrupt
	}
	buf := make([]byte, n)
	if err := file.ReadAt(buf, Page); err != nil {
		return record{}, err
	}
	if crc32.ChecksumIEEE(buf) != le.Uint32(h[16:]) {
		return record{}, errCorrupt
	}
	return record{seq, string(buf)}, nil
}

// Open tolerates a torn record, but never overwrites an unreadable medium.
func Open(a, b File) (*Pair, error) {
	p := &Pair{files: [2]File{a, b}}
	for i, f := range p.files {
		r, err := decode(f)
		if err != nil && err != errCorrupt {
			return nil, err
		}
		p.entries[i] = r
		if r.seq > p.entries[p.current].seq {
			p.current = i
		}
	}
	if p.entries[0].seq == p.entries[1].seq {
		return nil, errors.New("no unambiguous checkpoint")
	}
	return p, nil
}

func (p *Pair) Config() string     { return p.entries[p.current].data }
func (p *Pair) Generation() uint32 { return p.entries[p.current].seq }
func (p *Pair) Degraded() bool     { return p.entries[1-p.current].seq == 0 }

// Save publishes the new header only after the inactive payload is durable.
// The previous current file stays intact through both syncs and verification.
func (p *Pair) Save(data string) error {
	if data == p.Config() {
		return nil
	}
	if len(data) == 0 || len(data) > Capacity || p.Generation() == ^uint32(0) {
		return errors.New("checkpoint outside limits")
	}
	idx := 1 - p.current
	f := p.files[idx]
	seq := p.Generation() + 1
	length := max(len(data), len(p.entries[idx].data))
	if p.Degraded() {
		length = Capacity
	}
	// If the write fails, a retry must clear any uncommitted tail.
	p.entries[idx] = record{}
	buf := make([]byte, (length+Page-1)/Page*Page)
	copy(buf, data)
	if err := f.WriteAt(buf, Page); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	h := make([]byte, Page)
	copy(h, magic)
	le.PutUint32(h[8:], seq)
	le.PutUint32(h[12:], uint32(len(data)))
	le.PutUint32(h[16:], crc32.ChecksumIEEE(buf[:len(data)]))
	le.PutUint32(h[20:], crc32.ChecksumIEEE(h[:20]))
	if err := f.WriteAt(h, 0); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	r, err := decode(f)
	if err != nil {
		return err
	}
	if r.seq != seq || r.data != data {
		return errCorrupt
	}
	p.entries[idx] = r
	p.current = idx
	return nil
}
