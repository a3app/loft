package transport

import (
	"fmt"
	"io"
	"testing"

	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/wire"
)

func BenchmarkGETBatch(b *testing.B) {
	for _, size := range []int{12 << 10, 1 << 10} {
		var frames []wire.Frame
		const total = 256 << 10
		for left := total; left > 0; left -= size {
			frames = append(frames, wire.Frame{Cmd: wire.CmdData, StreamID: 1, Payload: make([]byte, min(left, size))})
		}
		b.Run(fmt.Sprintf("encode-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(total)
			for b.Loop() {
				if _, err := wire.EncodeBatch(frames); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("receive-%d", size), func(b *testing.B) {
			s := mux.NewClient()
			defer s.Close()
			st, err := s.Open("example.org:443")
			if err != nil {
				b.Fatal(err)
			}
			raw, err := wire.EncodeBatch(frames)
			if err != nil {
				b.Fatal(err)
			}
			dst := make([]byte, total)
			b.ReportAllocs()
			b.SetBytes(total)
			for b.Loop() {
				if !ingestPlain(s, raw) {
					b.Fatal("decode")
				}
				if _, err := io.ReadFull(st, dst); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
