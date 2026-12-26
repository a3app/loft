package inbound

import (
	"encoding/binary"
	"fmt"
	"io"
	"sync"
)

// packetPipe is one IP datagram per length-prefixed record. The loft
// service owns Wintun; loft-core only sees packets.
type packetPipe struct {
	f     io.ReadWriteCloser
	name  string
	mu    sync.Mutex
	frame []byte
}

// Name is the interface name reported to the rest of the client ("Loft").
func (p *packetPipe) Name() string { return p.name }

// Close closes the pipe; the service sees the end of the stream.
func (p *packetPipe) Close() error { return p.f.Close() }

// Read returns one IP packet. It reads the length header, then the packet
// directly into b. Zero signals EOF. A length outside 20..65535
// means the stream is broken, since no IPv4 packet is shorter than its
// 20-byte header.
func (p *packetPipe) Read(b []byte) (int, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(p.f, hdr[:]); err != nil {
		return 0, err
	}
	n := int(binary.LittleEndian.Uint32(hdr[:]))
	if n == 0 {
		return 0, io.EOF
	}
	if n < 20 || n > 65535 {
		return 0, fmt.Errorf("tun pipe: len %d", n)
	}
	if n > len(b) {
		return 0, io.ErrShortBuffer
	}
	return io.ReadFull(p.f, b[:n])
}

// Keep each frame together even when multiple packet producers write.
func (p *packetPipe) Write(b []byte) (int, error) {
	if len(b) < 20 || len(b) > 65535 {
		return 0, fmt.Errorf("tun pipe: write %d", len(b))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 4 + len(b)
	if cap(p.frame) < n {
		p.frame = make([]byte, n)
	}
	frame := p.frame[:n]
	binary.LittleEndian.PutUint32(frame, uint32(len(b)))
	copy(frame[4:], b)
	written, err := p.f.Write(frame)
	if err != nil {
		return 0, err
	}
	if written != n {
		return 0, io.ErrShortWrite
	}
	return len(b), nil
}
