package inbound

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"sync"
	"testing"
)

type frameBuffer struct{ bytes.Buffer }

func (*frameBuffer) Close() error { return nil }

func TestPacketPipeFrames(t *testing.T) {
	buf := &frameBuffer{}
	p := &packetPipe{f: buf}
	var wg sync.WaitGroup
	for i := 1; i <= 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			packet := bytes.Repeat([]byte{byte(i)}, 20+i)
			if n, err := p.Write(packet); n != len(packet) || err != nil {
				t.Errorf("packet %d: %d bytes, %v", i, n, err)
			}
		}(i)
	}
	wg.Wait()
	seen := map[byte]bool{}
	for i := 0; i < 32; i++ {
		var b [64]byte
		n, err := p.Read(b[:])
		if err != nil || n != 20+int(b[0]) || seen[b[0]] || !bytes.Equal(b[:n], bytes.Repeat(b[:1], n)) {
			t.Fatalf("broken frame %d: n=%d err=%v", i, n, err)
		}
		seen[b[0]] = true
	}
	if buf.Len() != 0 {
		t.Fatal("data left after last frame")
	}
}

func TestPacketPipeInvalidFrames(t *testing.T) {
	for _, tt := range []struct {
		size uint32
		want error
	}{{0, io.EOF}, {19, nil}, {20, io.ErrUnexpectedEOF}, {1500, io.ErrShortBuffer}, {65536, nil}} {
		buf := &frameBuffer{}
		buf.Write(binary.LittleEndian.AppendUint32(nil, tt.size))
		buf.WriteByte(0)
		p := &packetPipe{f: buf}
		if _, err := p.Read(make([]byte, 100)); err == nil || (tt.want != nil && !errors.Is(err, tt.want)) {
			t.Errorf("size %d: got %v, want %v", tt.size, err, tt.want)
		}
	}
}
