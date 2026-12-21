package mux

import (
	"bytes"
	"io"
	"testing"
	"time"

	"github.com/a3app/loft/internal/wire"
)

// A waiting Pull must not let a large TLS record pass its short prefix.
// Exercise both a full batch and a budget that cuts between the records.
func TestPullSmallBeforeBulk(t *testing.T) {
	s := NewClient()
	defer s.Close()
	st, err := s.Open("example.com:443")
	if err != nil {
		t.Fatal(err)
	}
	s.Pull(1024, 0)
	large := make([]byte, smallPri+1)
	for i := 0; i < 100; i++ {
		if _, err := st.Write([]byte("prefix")); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Write(large); err != nil {
			t.Fatal(err)
		}
		lim := 65536
		if i%2 == 0 {
			lim = 1
		}
		got := s.Pull(lim, time.Second)
		if lim == 1 {
			if len(got) != 1 || s.OutQueued() != 1 {
				t.Fatalf("first pull %d, queued %d", len(got), s.OutQueued())
			}
			got = append(got, s.Pull(65536, 0)...)
		}
		if len(got) != 2 || got[0].Cmd != wire.CmdData || string(got[0].Payload) != "prefix" || len(got[1].Payload) != len(large) {
			t.Fatalf("iteration %d: bulk overtook stream prefix", i)
		}
	}
}

// A normal remote Close follows the last Data, even when the reader
// has not drained the channel and some of the stream is still parked.
func TestCloseDrainsParkedData(t *testing.T) {
	for _, target := range []string{"example.com:443", "hub:2"} {
		t.Run(target, func(t *testing.T) {
			s := NewClient()
			defer s.Close()
			st, err := s.Open(target)
			if err != nil {
				t.Fatal(err)
			}
			count := cap(st.in) + 17
			want := make([]byte, count)
			for i := range want {
				want[i] = byte(i)
				s.Push([]wire.Frame{{Cmd: wire.CmdData, StreamID: st.id, Payload: want[i : i+1]}})
			}
			s.Push([]wire.Frame{{Cmd: wire.CmdClose, StreamID: st.id}})
			st.SetReadDeadline(time.Now().Add(time.Second))
			got, err := io.ReadAll(st)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("got %d of %d in order=%v, err=%v", len(got), len(want), bytes.Equal(got, want), err)
			}
		})
	}
}
