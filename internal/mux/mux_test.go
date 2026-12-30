package mux

// Stream, datagram, Leave, deadline, Pull, and rate tests.

import (
	"encoding/binary"
	"io"
	"net"
	"testing"
	"testing/synctest"
	"time"

	"github.com/a3app/loft/internal/wire"
)

func TestTryOpenBackpressure(t *testing.T) {
	s := NewClient()
	defer s.Close()
	st, err := s.TryOpen("192.0.2.1:53")
	if err != nil {
		t.Fatal(err)
	}
	for len(s.pri) < cap(s.pri) {
		s.pri <- wire.Frame{Cmd: wire.CmdPing}
	}
	if _, err := s.TryOpen("192.0.2.2:53"); err != ErrCongested {
		t.Fatalf("open: %v", err)
	}
	if n, err := st.Write([]byte("query")); n != 0 || err != ErrCongested {
		t.Fatalf("write: %d, %v", n, err)
	}
	_ = st.Close()
	if len(s.streams) != 0 {
		t.Fatal("congested streams left registered")
	}
}

// TestRateShapesBulkNotPri delays bulk Data and leaves Ping instant.
func TestRateShapesBulkNotPri(t *testing.T) {
	s := NewServer()
	s.setRate(8000, 8000)
	bulk := make([]byte, 16<<10)
	t0 := time.Now()
	if err := s.send(wire.Frame{Cmd: wire.CmdData, StreamID: 2, Payload: bulk}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(t0); d < 700*time.Millisecond {
		t.Fatalf("bulk too fast: %s", d)
	}
	t1 := time.Now()
	if err := s.send(wire.Frame{Cmd: wire.CmdPing, Payload: []byte{1, 2, 3, 4, 5, 6, 7, 8}}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(t1); d > 50*time.Millisecond {
		t.Fatalf("ping shaped: %s", d)
	}
	s.Close()
	if err := s.send(wire.Frame{Cmd: wire.CmdData, StreamID: 2, Payload: bulk}); err != ErrClosed {
		t.Fatalf("closed: %v", err)
	}
}

// TestDgramRoundTrip sends a UDP datagram from client to server.
func TestDgramRoundTrip(t *testing.T) {
	c, s := NewClient(), NewServer()
	go func() {
		for {
			fs := c.Pull(64*1024, 50*time.Millisecond)
			if len(fs) > 0 {
				s.Push(fs)
			}
		}
	}()
	go func() {
		for {
			fs := s.Pull(64*1024, 50*time.Millisecond)
			if len(fs) > 0 {
				c.Push(fs)
			}
		}
	}()
	if err := c.WriteDgram("1.2.3.4:53", []byte("dns")); err != nil {
		t.Fatal(err)
	}
	addr, data, err := s.ReadDgram()
	if err != nil || addr != "1.2.3.4:53" || string(data) != "dns" {
		t.Fatalf("%s %q %v", addr, data, err)
	}
}

// TestLargeDgramDoesNotJumpData keeps TUN QUIC (~1200 B) from starving TCP
// ACKs: Pull drains pri first, so a pri CmdDgram would ride every GET
// ahead of Data already queued in out. DNS still jumps.
func TestLargeDgramDoesNotJumpData(t *testing.T) {
	c := NewClient()
	st, err := c.Open("1.2.3.4:80")
	if err != nil {
		t.Fatal(err)
	}
	open := c.Pull(64*1024, 0)
	if len(open) == 0 || open[0].Cmd != wire.CmdOpen {
		t.Fatal("open")
	}
	if _, err := st.Write(make([]byte, 8000)); err != nil {
		t.Fatal(err)
	}
	if err := c.WriteDgram("17.248.214.68:443", make([]byte, 1200)); err != nil {
		t.Fatal(err)
	}
	fs := c.Pull(64*1024, 0)
	if len(fs) == 0 {
		t.Fatal("empty")
	}
	if fs[0].Cmd == wire.CmdDgram {
		t.Fatal("quic dgram jumped TCP Data")
	}
	var sawData, sawDgram bool
	for _, f := range fs {
		switch f.Cmd {
		case wire.CmdData:
			sawData = true
		case wire.CmdDgram:
			sawDgram = true
		}
	}
	if !sawData || !sawDgram {
		t.Fatalf("data=%v dgram=%v n=%d", sawData, sawDgram, len(fs))
	}

	if _, err := st.Write(make([]byte, 8000)); err != nil {
		t.Fatal(err)
	}
	if err := c.WriteDgram("1.2.3.4:53", []byte("dns")); err != nil {
		t.Fatal(err)
	}
	fs = c.Pull(64*1024, 0)
	if len(fs) == 0 || fs[0].Cmd != wire.CmdDgram {
		t.Fatal("dns dgram must still jump Data")
	}
}

// TestFilterDgram steals matching datagrams and leaves others for ReadDgram.
func TestFilterDgram(t *testing.T) {
	c, s := NewClient(), NewServer()
	go pump(c, s)
	go pump(s, c)
	got := make(chan []byte, 1)
	s.FilterDgram(func(addr string, data []byte) bool {
		if addr == "10.8.0.1:1" {
			got <- data
			return true
		}
		return false
	})
	if err := c.WriteDgram("10.8.0.1:1", []byte("icmp")); err != nil {
		t.Fatal(err)
	}
	if err := c.WriteDgram("1.2.3.4:53", []byte("dns")); err != nil {
		t.Fatal(err)
	}
	select {
	case d := <-got:
		if string(d) != "icmp" {
			t.Fatalf("%q", d)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("filter")
	}
	addr, data, err := s.ReadDgram()
	if err != nil || addr != "1.2.3.4:53" || string(data) != "dns" {
		t.Fatalf("%s %q %v", addr, data, err)
	}
}

// TestBytes counts Dgram payload on send and receive.
func TestBytes(t *testing.T) {
	c := NewClient()
	if err := c.WriteDgram("1.2.3.4:53", []byte("dns")); err != nil {
		t.Fatal(err)
	}
	up, down := c.Bytes()
	if up == 0 || down != 0 {
		t.Fatalf("client up=%d down=%d", up, down)
	}
	s := NewServer()
	fs := c.Pull(64*1024, 50*time.Millisecond)
	if len(fs) == 0 {
		t.Fatal("no frame")
	}
	s.Push(fs)
	_, d2 := s.Bytes()
	if d2 != up {
		t.Fatalf("server down=%d want %d", d2, up)
	}
}

// TestWriteChunksOverMaxPayload splits a 40 KiB write under MaxPayload.
func TestWriteChunksOverMaxPayload(t *testing.T) {
	cli, srv := NewClient(), NewServer()
	go pump(cli, srv)
	go pump(srv, cli)
	go func() {
		st, err := srv.Accept()
		if err != nil {
			return
		}
		defer st.Close()
		_, _ = io.Copy(st, st)
	}()
	st, err := cli.Open("example.com:443")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	want := make([]byte, 40<<10)
	for i := range want {
		want[i] = byte(i)
	}
	_ = st.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := st.Write(want); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(want))
	if _, err := io.ReadFull(st, got); err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatal("large write mismatch")
	}
}

func TestTuneIsPriority(t *testing.T) {
	s := NewClient()
	if err := s.send(wire.TuneFrame(wire.TuneCalm, 16, 12<<10)); err != nil {
		t.Fatal(err)
	}
	got := s.Pull(64*1024, 0)
	if len(got) != 1 || got[0].Cmd != wire.CmdTune {
		t.Fatalf("%+v", got)
	}
}

// TestWriteChunksFitGETCookie keeps CmdData ≤ streamChunk so a Yandex
// Cookie (16 KiB encoded, concurrent) is one GET without ENHANCE_YOUR_CALM.
func TestWriteChunksFitGETCookie(t *testing.T) {
	c := NewClient()
	st, err := c.Open("1.2.3.4:80")
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Pull(64*1024, 0) // drain Open
	if _, err := st.Write(make([]byte, streamChunk+1)); err != nil {
		t.Fatal(err)
	}
	fs := c.Pull(64*1024, 0)
	if len(fs) < 2 {
		t.Fatalf("frames %d", len(fs))
	}
	for _, f := range fs {
		if f.Cmd == wire.CmdData && len(f.Payload) > streamChunk {
			t.Fatalf("chunk %d > %d", len(f.Payload), streamChunk)
		}
	}
}

// TestChunkFitsYandexCookie is one CmdData in a 16 KiB encoded Cookie.
func TestChunkFitsYandexCookie(t *testing.T) {
	plain := wire.HeaderSize + streamChunk
	sealed := plain + 12 + 16
	cookie := sealed*4/3 + len("session=")
	if cookie > 18<<10 {
		t.Fatalf("cookie %d > 18KiB (plain %d)", cookie, plain)
	}
	if streamChunk <= smallPri {
		t.Fatalf("streamChunk %d <= smallPri %d", streamChunk, smallPri)
	}
}

// TestOpenEcho opens a stream and echoes Data.
func TestOpenEcho(t *testing.T) {
	cli, srv := NewClient(), NewServer()
	go pump(cli, srv)
	go pump(srv, cli)
	go func() {
		st, err := srv.Accept()
		if err != nil {
			return
		}
		defer st.Close()
		_, _ = io.Copy(st, st)
	}()
	st, err := cli.Open("example.com:443")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	_ = st.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.ReadFull(st, buf); err != nil {
		t.Fatal(err)
	}
	if string(buf) != "ping" {
		t.Fatal(string(buf))
	}
}

// TestDataBeforeOpen holds Data until Open (GET/HTTP2 reordering).
func TestDataBeforeOpen(t *testing.T) {
	cli, srv := NewClient(), NewServer()
	go pump(cli, srv)
	go pump(srv, cli)
	done := make(chan string, 1)
	go func() {
		st, err := srv.Accept()
		if err != nil {
			return
		}
		defer st.Close()
		buf := make([]byte, 5)
		if _, err := io.ReadFull(st, buf); err != nil {
			return
		}
		done <- string(buf)
	}()
	id := uint32(1)
	srv.Push([]wire.Frame{{Cmd: wire.CmdData, StreamID: id, Payload: []byte("hello")}})
	srv.Push([]wire.Frame{{Cmd: wire.CmdOpen, StreamID: id, Payload: EncodeTarget("example.com", 443)}})
	select {
	case got := <-done:
		if got != "hello" {
			t.Fatalf("got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("data dropped before open")
	}
}

// TestPullPriorityBeforeData drains Ping before queued bulk Data (bufferbloat).
func TestPullPriorityBeforeData(t *testing.T) {
	s := NewClient()
	bulk := make([]byte, smallPri+1)
	if err := s.send(wire.Frame{Cmd: wire.CmdData, Payload: bulk}); err != nil {
		t.Fatal(err)
	}
	if err := s.send(wire.Frame{Cmd: wire.CmdPing, Payload: []byte("p")}); err != nil {
		t.Fatal(err)
	}
	got := s.Pull(64*1024, 0)
	if len(got) < 2 {
		t.Fatalf("got %d", len(got))
	}
	if got[0].Cmd != wire.CmdPing {
		t.Fatalf("want ping first, got %d", got[0].Cmd)
	}
	if got[1].Cmd != wire.CmdData {
		t.Fatalf("want data second, got %d", got[1].Cmd)
	}
}

// TestOtherStreamSmallJumpsBulk lets a new stream's tiny Data jump bulk
// (Speedtest loaded ping) without reordering the download stream.
func TestOtherStreamSmallJumpsBulk(t *testing.T) {
	s := NewClient()
	a, err := s.Open("a.example:443")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Open("b.example:443")
	if err != nil {
		t.Fatal(err)
	}
	bulk := make([]byte, streamChunk)
	if _, err := a.Write(bulk); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	got := s.Pull(64*1024, 0)
	var data []wire.Frame
	for _, f := range got {
		if f.Cmd == wire.CmdData {
			data = append(data, f)
		}
	}
	if len(data) < 2 {
		t.Fatalf("data %d", len(data))
	}
	if string(data[0].Payload) != "ping" {
		t.Fatalf("want ping first n0=%d", len(data[0].Payload))
	}
	if len(data[1].Payload) != len(bulk) {
		t.Fatalf("bulk second n=%d", len(data[1].Payload))
	}
}

// TestSmallDataDoesNotJumpBulk keeps TLS record order on one stream.
func TestSmallDataDoesNotJumpBulk(t *testing.T) {
	s := NewClient()
	bulk := make([]byte, 12<<10)
	if err := s.send(wire.Frame{Cmd: wire.CmdData, Payload: bulk}); err != nil {
		t.Fatal(err)
	}
	if err := s.send(wire.Frame{Cmd: wire.CmdData, Payload: []byte("ping")}); err != nil {
		t.Fatal(err)
	}
	got := s.Pull(64*1024, 0)
	if len(got) < 2 {
		t.Fatalf("got %d", len(got))
	}
	if len(got[0].Payload) != len(bulk) || string(got[1].Payload) != "ping" {
		t.Fatalf("reordered n0=%d n1=%d", len(got[0].Payload), len(got[1].Payload))
	}
}

// TestSameStreamSmallStaysInOrder keeps a 4-byte write behind earlier bulk
// on the same stream (inner TLS record order).
func TestSameStreamSmallStaysInOrder(t *testing.T) {
	s := NewClient()
	st, err := s.Open("example.com:443")
	if err != nil {
		t.Fatal(err)
	}
	bulk := make([]byte, streamChunk)
	if _, err := st.Write(bulk); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Write([]byte("ack")); err != nil {
		t.Fatal(err)
	}
	got := s.Pull(64*1024, 0)
	var data []wire.Frame
	for _, f := range got {
		if f.Cmd == wire.CmdData {
			data = append(data, f)
		}
	}
	if len(data) < 2 {
		t.Fatalf("data frames %d", len(data))
	}
	if len(data[0].Payload) != len(bulk) || string(data[1].Payload) != "ack" {
		t.Fatalf("reordered n0=%d n1=%d", len(data[0].Payload), len(data[1].Payload))
	}
}

// TestHubDataNotPri keeps hub:* Data on out. Pull races pri against out;
// a 4 KiB hub record in pri and a 12 KiB record in out reorder the member
// HTTP/WS byte pipe (inner WS RSV bits / HTTP/2 frame too large).
func TestHubDataNotPri(t *testing.T) {
	s := NewClient()
	st, err := s.Open(net.JoinHostPort(wire.HubHost, wire.HubHTTPPort))
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Pull(64*1024, 0)
	if _, err := st.Write(make([]byte, 100)); err != nil {
		t.Fatal(err)
	}
	if s.PriQueued() != 0 {
		t.Fatalf("hub small Data on pri")
	}
	if _, err := st.Write(make([]byte, streamChunk)); err != nil {
		t.Fatal(err)
	}
	got := s.Pull(64*1024, 0)
	if len(got) < 2 {
		t.Fatalf("data %d", len(got))
	}
	if len(got[0].Payload) != 100 {
		t.Fatalf("first %d", len(got[0].Payload))
	}
	n := 100
	for _, f := range got[1:] {
		if f.Cmd != wire.CmdData {
			t.Fatalf("cmd %d", f.Cmd)
		}
		if len(f.Payload) > hubChunk {
			t.Fatalf("hub chunk %d > %d", len(f.Payload), hubChunk)
		}
		n += len(f.Payload)
	}
	if n != 100+streamChunk {
		t.Fatalf("got %d want %d", n, 100+streamChunk)
	}
}

func TestSetPullOffFreezesPull(t *testing.T) {
	s := NewClient()
	st, err := s.Open("1.2.3.4:80")
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Pull(64*1024, 0)
	if _, err := st.Write([]byte("ab")); err != nil {
		t.Fatal(err)
	}
	s.SetPullOff(true)
	if got := s.Pull(64*1024, 0); len(got) != 0 {
		t.Fatalf("off %d", len(got))
	}
	s.SetPullOff(false)
	got := s.Pull(64*1024, 0)
	var body []byte
	for _, f := range got {
		if f.Cmd == wire.CmdData {
			body = append(body, f.Payload...)
		}
	}
	if string(body) != "ab" {
		t.Fatalf("body %q", body)
	}
}

func TestUnpullRestoresOrder(t *testing.T) {
	s := NewClient()
	st, err := s.Open(net.JoinHostPort(wire.HubHost, wire.HubHTTPPort))
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Pull(64*1024, 0)
	if _, err := st.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Write([]byte("def")); err != nil {
		t.Fatal(err)
	}
	got := s.Pull(64*1024, 0)
	if len(got) == 0 {
		t.Fatal("empty")
	}
	s.Unpull(got)
	if _, err := st.Write([]byte("ghi")); err != nil {
		t.Fatal(err)
	}
	again := s.Pull(64*1024, 0)
	var body []byte
	for _, f := range again {
		if f.Cmd == wire.CmdData {
			body = append(body, f.Payload...)
		}
	}
	if string(body) != "abcdefghi" {
		t.Fatalf("body %q", body)
	}
}

func TestHubWriteChunks(t *testing.T) {
	s := NewClient()
	st, err := s.Open(net.JoinHostPort(wire.HubHost, wire.HubHTTPPort))
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Pull(64*1024, 0)
	const n = 2500
	if _, err := st.Write(make([]byte, n)); err != nil {
		t.Fatal(err)
	}
	got := s.Pull(64*1024, 0)
	var sum int
	for _, f := range got {
		if f.Cmd != wire.CmdData {
			continue
		}
		if len(f.Payload) > hubChunk {
			t.Fatalf("chunk %d", len(f.Payload))
		}
		sum += len(f.Payload)
	}
	if sum != n {
		t.Fatalf("sum %d want %d frames %d", sum, n, len(got))
	}
}

// TestPushDoesNotStarveOtherStream delivers Data to stream 2 while stream 1 is full.
func TestPushDoesNotStarveOtherStream(t *testing.T) {
	s := NewServer()
	defer s.Close()
	s.Push([]wire.Frame{
		{Cmd: wire.CmdOpen, StreamID: 2, Payload: EncodeTarget("a.example", 443)},
		{Cmd: wire.CmdOpen, StreamID: 4, Payload: EncodeTarget("b.example", 443)},
	})
	st1, err := s.Accept()
	if err != nil {
		t.Fatal(err)
	}
	st2, err := s.Accept()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < cap(st1.in); i++ {
		s.handle(wire.Frame{Cmd: wire.CmdData, StreamID: 2, Payload: []byte{byte(i)}})
	}
	done := make(chan string, 1)
	go func() {
		buf := make([]byte, 4)
		if _, err := io.ReadFull(st2, buf); err != nil {
			return
		}
		done <- string(buf)
	}()
	pushed := make(chan struct{})
	go func() {
		s.Push([]wire.Frame{
			{Cmd: wire.CmdData, StreamID: 2, Payload: []byte("more")},
			{Cmd: wire.CmdData, StreamID: 4, Payload: []byte("ping")},
		})
		close(pushed)
	}()
	select {
	case got := <-done:
		if got != "ping" {
			t.Fatalf("%q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stream 2 blocked behind full stream 1")
	}
	select {
	case <-pushed:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("Push blocked on full stream")
	}
}

// TestWriteDgramDropsWhenFull returns immediately when out and pri are full.
func TestWriteDgramDropsWhenFull(t *testing.T) {
	s := NewClient()
	defer s.Close()
	for i := 0; i < cap(s.out); i++ {
		s.out <- wire.Frame{Cmd: wire.CmdData, Payload: []byte("x")}
	}
	for i := 0; i < cap(s.pri); i++ {
		s.pri <- wire.Frame{Cmd: wire.CmdPing}
	}
	t0 := time.Now()
	err := s.WriteDgram("1.2.3.4:1", []byte("z"))
	if time.Since(t0) > 50*time.Millisecond {
		t.Fatalf("blocked %s", time.Since(t0))
	}
	if err != ErrCongested {
		t.Fatalf("got %v", err)
	}
}

// Fill the park FIFO without a reader. In synctest only blocking advances
// the clock, so copying 8 MiB under -race cannot look like a stalled Push.
func fillStreamPark(t *testing.T, s *Session, host string) *Stream {
	t.Helper()
	s.Push([]wire.Frame{{Cmd: wire.CmdOpen, StreamID: 2, Payload: EncodeTarget(host, 1)}})
	st, err := s.Accept()
	if err != nil {
		t.Fatal(err)
	}
	if st.isHub() != (host == wire.HubHost) {
		t.Fatalf("unexpected stream type for %q", st.target)
	}
	data := []wire.Frame{{Cmd: wire.CmdData, StreamID: 2, Payload: make([]byte, 4096)}}
	if !st.isHub() {
		for range cap(st.in) {
			s.Push(data)
		}
	}
	for n := 0; n < streamParkMax; n += len(data[0].Payload) {
		s.Push(data)
	}
	if st.dead.Load() || st.parkN != streamParkMax {
		t.Fatalf("at park limit: dead=%v parked=%d", st.dead.Load(), st.parkN)
	}
	return st
}

func TestPushParksThenResets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewServer()
		defer s.Close()
		start := time.Now()
		st := fillStreamPark(t, s, "a.example")
		s.Push([]wire.Frame{{Cmd: wire.CmdData, StreamID: 2, Payload: []byte{1}}})
		if d := time.Since(start); d != 0 {
			t.Fatalf("Push blocked %s", d)
		}
		if !st.dead.Load() {
			t.Fatal("ordinary stream still live beyond park limit")
		}
	})
}

// A full hub:* stream must keep accepting data and let ctl:1 through on
// the same trunk before any of the parked bytes are read.
func TestPushHubNeverBlocksIngest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewServer()
		defer s.Close()
		start := time.Now()
		st := fillStreamPark(t, s, wire.HubHost)
		s.Push([]wire.Frame{{Cmd: wire.CmdData, StreamID: 2, Payload: []byte("a")}})
		s.Push([]wire.Frame{
			{Cmd: wire.CmdData, StreamID: 2, Payload: []byte("b")},
			{Cmd: wire.CmdOpen, StreamID: 4, Payload: EncodeTarget(wire.CtlHost, 1)},
		})
		ctl, err := s.Accept()
		if err != nil {
			t.Fatal(err)
		}
		if d := time.Since(start); d != 0 {
			t.Fatalf("Push+ctl blocked %s", d)
		}
		if st.dead.Load() {
			t.Fatal("hub stream Reset")
		}
		host, _, err := net.SplitHostPort(ctl.Target())
		if err != nil || host != wire.CtlHost {
			t.Fatalf("ctl target %q", ctl.Target())
		}
		if n, err := io.CopyN(io.Discard, st, streamParkMax); err != nil {
			t.Fatalf("drain: %v after %d", err, n)
		}
		var tail [2]byte
		if _, err := io.ReadFull(st, tail[:]); err != nil || string(tail[:]) != "ab" {
			t.Fatalf("hub data beyond park limit: %q, err=%v", tail, err)
		}
	})
}

// TestHubParkPreservesOrder: park overflow plus a concurrent reader must
// keep Data in Push order (send-to-in while park held reordered HTTP/2).
func TestHubParkPreservesOrder(t *testing.T) {
	s := NewServer()
	defer s.Close()
	s.Push([]wire.Frame{{Cmd: wire.CmdOpen, StreamID: 2, Payload: EncodeTarget(wire.HubHost, 1)}})
	st, err := s.Accept()
	if err != nil {
		t.Fatal(err)
	}
	const chunks = 2000
	const size = 4096
	done := make(chan error, 1)
	go func() {
		buf := make([]byte, size)
		for i := 0; i < chunks; i++ {
			binary.BigEndian.PutUint32(buf, uint32(i))
			s.Push([]wire.Frame{{Cmd: wire.CmdData, StreamID: 2, Payload: buf}})
		}
		done <- nil
	}()
	buf := make([]byte, size)
	for i := 0; i < chunks; i++ {
		if _, err := io.ReadFull(st, buf); err != nil {
			t.Fatalf("read %d: %v", i, err)
		}
		got := binary.BigEndian.Uint32(buf)
		if got != uint32(i) {
			t.Fatalf("order %d want %d", got, i)
		}
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("push stalled")
	}
}

// TestPullSmallDataThenCloseOrder: EnrolNo is small Data (pri); Close used
// to sit on out, and Pull(maxWait>0) could pick Close first. 200 times so
// a select race cannot hide.
func TestPullSmallDataThenCloseOrder(t *testing.T) {
	for i := 0; i < 200; i++ {
		s := NewClient()
		st := newStream(s, 1)
		s.mu.Lock()
		s.streams[1] = st
		s.mu.Unlock()
		if _, err := st.Write([]byte("enrol_no")); err != nil {
			s.Close()
			t.Fatal(err)
		}
		if err := st.Close(); err != nil {
			s.Close()
			t.Fatal(err)
		}
		got := s.Pull(64*1024, 10*time.Millisecond)
		s.Close()
		if len(got) < 2 {
			t.Fatalf("iter %d got %d", i, len(got))
		}
		if got[0].Cmd != wire.CmdData || got[1].Cmd != wire.CmdClose {
			t.Fatalf("iter %d order %d %d", i, got[0].Cmd, got[1].Cmd)
		}
	}
}

// TestPullCloseDoesNotJumpData keeps graceful Close behind queued Data.
func TestPullCloseDoesNotJumpData(t *testing.T) {
	s := NewClient()
	if err := s.send(wire.Frame{Cmd: wire.CmdData, Payload: []byte("bulk")}); err != nil {
		t.Fatal(err)
	}
	if err := s.send(wire.Frame{Cmd: wire.CmdClose, StreamID: 1}); err != nil {
		t.Fatal(err)
	}
	got := s.Pull(64*1024, 0)
	if len(got) < 2 {
		t.Fatalf("got %d", len(got))
	}
	if got[0].Cmd != wire.CmdData || got[1].Cmd != wire.CmdClose {
		t.Fatalf("order %d %d", got[0].Cmd, got[1].Cmd)
	}
}

// TestPullCloseDoesNotJumpBulkData: Close stays in out behind a chunk bigger
// than smallPri, so a TCP FIN cannot pass remaining payload.
func TestPullCloseDoesNotJumpBulkData(t *testing.T) {
	s := NewClient()
	defer s.Close()
	st := newStream(s, 1)
	s.mu.Lock()
	s.streams[1] = st
	s.mu.Unlock()
	bulk := make([]byte, smallPri+1)
	if _, err := st.Write(bulk); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	got := s.Pull(64*1024, 10*time.Millisecond)
	if len(got) < 2 {
		t.Fatalf("got %d", len(got))
	}
	if got[0].Cmd != wire.CmdData || got[1].Cmd != wire.CmdClose {
		t.Fatalf("order %d %d", got[0].Cmd, got[1].Cmd)
	}
}

// TestPriSendUnblocksOnClose unblocks a full priority queue when Close runs.
func TestPriSendUnblocksOnClose(t *testing.T) {
	s := NewClient()
	for i := 0; i < cap(s.pri); i++ {
		s.pri <- wire.Frame{Cmd: wire.CmdPing}
	}
	done := make(chan error, 1)
	go func() {
		done <- s.send(wire.Frame{Cmd: wire.CmdPing})
	}()
	time.Sleep(20 * time.Millisecond)
	s.Close()
	select {
	case err := <-done:
		if err != ErrClosed {
			t.Fatalf("send: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pri send still blocked after Close")
	}
}

// TestSendUnblocksOnClose unblocks a full out queue when Close runs.
func TestSendUnblocksOnClose(t *testing.T) {
	s := NewClient()
	// Fill the out buffer so the next send blocks.
	for i := 0; i < cap(s.out); i++ {
		s.out <- wire.Frame{Cmd: wire.CmdPad}
	}
	done := make(chan error, 1)
	go func() {
		done <- s.send(wire.Frame{Cmd: wire.CmdPad})
	}()
	time.Sleep(20 * time.Millisecond)
	s.Close()
	select {
	case err := <-done:
		if err != ErrClosed {
			t.Fatalf("send: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("send still blocked after Close")
	}
}

// TestLeaveClosesSession ends Accept with ErrClosed on CmdLeave.
func TestLeaveClosesSession(t *testing.T) {
	s := NewServer()
	done := make(chan error, 1)
	go func() {
		_, err := s.Accept()
		done <- err
	}()
	s.Push([]wire.Frame{{Cmd: wire.CmdLeave}})
	select {
	case err := <-done:
		if err != ErrClosed {
			t.Fatalf("accept: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("leave did not close accept")
	}
	if !s.Closed() {
		t.Fatal("session still open")
	}
}

// TestUnknownCmdIgnored does not reset the session on an unknown command.
func TestUnknownCmdIgnored(t *testing.T) {
	s := NewServer()
	defer s.Close()
	s.Push([]wire.Frame{{Cmd: 99, StreamID: 0}, {Cmd: wire.CmdReport, Payload: wire.EncodeReport(3)}})
	if s.Closed() {
		t.Fatal("unknown cmd closed session")
	}
}

// TestOpenRetransmitKeepsOneStream ignores a second Open for the same id.
func TestOpenRetransmitKeepsOneStream(t *testing.T) {
	s := NewServer()
	defer s.Close()
	id := uint32(2)
	pl := EncodeTarget("example.com", 443)
	s.Push([]wire.Frame{{Cmd: wire.CmdOpen, StreamID: id, Payload: pl}})
	st, err := s.Accept()
	if err != nil {
		t.Fatal(err)
	}
	s.Push([]wire.Frame{{Cmd: wire.CmdOpen, StreamID: id, Payload: pl}})
	select {
	case <-s.accept:
		t.Fatal("second open accepted")
	default:
	}
	if s.StreamCount() != 1 || st.Target() != "example.com:443" {
		t.Fatalf("count=%d target=%q", s.StreamCount(), st.Target())
	}
}

// TestLeaveWithOpenStream closes the session even with a live stream.
func TestLeaveWithOpenStream(t *testing.T) {
	cli, srv := NewClient(), NewServer()
	go pump(cli, srv)
	go pump(srv, cli)
	opened := make(chan *Stream, 1)
	go func() {
		st, err := srv.Accept()
		if err != nil {
			return
		}
		opened <- st
	}()
	st, err := cli.Open("example.com:443")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	select {
	case <-opened:
	case <-time.After(2 * time.Second):
		t.Fatal("open")
	}
	done := make(chan error, 1)
	go func() {
		_, err := srv.Accept()
		done <- err
	}()
	srv.Push([]wire.Frame{{Cmd: wire.CmdLeave}})
	select {
	case err := <-done:
		if err != ErrClosed {
			t.Fatalf("leave: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("leave with open stream")
	}
}

// TestPullPriSkipsDraft leaves bulk Data in out.
func TestPullPriSkipsDraft(t *testing.T) {
	s := NewClient()
	bulk := make([]byte, 8<<10)
	if err := s.send(wire.Frame{Cmd: wire.CmdData, StreamID: 1, Payload: bulk}); err != nil {
		t.Fatal(err)
	}
	if err := s.send(wire.Frame{Cmd: wire.CmdPing, Payload: []byte{1, 2, 3, 4, 5, 6, 7, 8}}); err != nil {
		t.Fatal(err)
	}
	got := s.PullPri(64*1024, 0)
	if len(got) != 1 || got[0].Cmd != wire.CmdPing {
		t.Fatalf("pri %+v", got)
	}
	rest := s.Pull(64*1024, 0)
	if len(rest) != 1 || rest[0].Cmd != wire.CmdData {
		t.Fatalf("draft %+v", rest)
	}
}

// TestPullZeroWaitDoesNotMiss drains a queued frame without NewTimer(0).
func TestPullZeroWaitDoesNotMiss(t *testing.T) {
	s := NewClient()
	for i := 0; i < 200; i++ {
		if err := s.send(wire.Frame{Cmd: wire.CmdPad, Payload: []byte{byte(i)}}); err != nil {
			t.Fatal(err)
		}
		got := s.Pull(64, 0)
		if len(got) != 1 {
			t.Fatalf("iter %d: Pull(0) got %d frames (NewTimer(0) race)", i, len(got))
		}
	}
}

// TestReadDeadline returns a timeout error from Read.
func TestReadDeadline(t *testing.T) {
	st := newStream(NewClient(), 1)
	_ = st.SetReadDeadline(time.Now().Add(40 * time.Millisecond))
	buf := make([]byte, 8)
	t0 := time.Now()
	_, err := st.Read(buf)
	if err == nil {
		t.Fatal("expected timeout")
	}
	ne, ok := err.(interface{ Timeout() bool })
	if !ok || !ne.Timeout() {
		t.Fatalf("want timeout error, got %v", err)
	}
	if time.Since(t0) > 300*time.Millisecond {
		t.Fatalf("deadline too late: %s", time.Since(t0))
	}
}

// TestKillPreservesBuffered: Close/kill with a read deadline must still
// deliver Data already in st.in (select on done used to EOF first).
func TestKillPreservesBuffered(t *testing.T) {
	st := newStream(NewClient(), 1)
	st.push([]byte("hello"))
	st.kill()
	_ = st.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 5)
	if _, err := io.ReadFull(st, buf); err != nil {
		t.Fatal(err)
	}
	if string(buf) != "hello" {
		t.Fatalf("got %q", buf)
	}
}

// pump copies Pull frames from a into b.Push until a closes.
func pump(a, b *Session) {
	for {
		fs := a.Pull(64*1024, 20*time.Millisecond)
		if len(fs) > 0 {
			b.Push(fs)
		}
		if a.closed.Load() {
			return
		}
	}
}

// TestPushRacesKill: Data arriving while the stream is killed (a lane
// attach pushing into a stream another goroutine resets) must not send on
// the closed channel. Run with -race: the race detector sees it every time.
func TestPushRacesKill(t *testing.T) {
	s := NewClient()
	for i := 0; i < 2000; i++ {
		st := newStream(s, uint32(i+1))
		done := make(chan struct{})
		go func() {
			for j := 0; j < 100; j++ {
				st.push([]byte("x"))
			}
			close(done)
		}()
		st.kill()
		<-done
	}
}

func TestListsAskHook(t *testing.T) {
	s := NewServer()
	got := make(chan [2]uint64, 1)
	s.OnListsAsk(func(have uint64, offset uint32) {
		got <- [2]uint64{have, uint64(offset)}
	})
	s.Push([]wire.Frame{wire.ListsAskFrame(7, 12)})
	select {
	case v := <-got:
		if v[0] != 7 || v[1] != 12 {
			t.Fatalf("%v", v)
		}
	case <-time.After(time.Second):
		t.Fatal("no ask")
	}
}

func TestListsPieceHook(t *testing.T) {
	c := NewClient()
	got := make(chan struct{}, 1)
	c.OnListsPiece(func(serial uint64, total, offset uint32, body []byte) {
		if serial != 3 || total != 4 || offset != 0 || string(body) != "abcd" {
			t.Errorf("%d %d %d %q", serial, total, offset, body)
		}
		got <- struct{}{}
	})
	c.Push([]wire.Frame{wire.ListsPieceFrame(3, 4, 0, []byte("abcd"))})
	select {
	case <-got:
	case <-time.After(time.Second):
		t.Fatal("no piece")
	}
}

func TestListsEnqueuePri(t *testing.T) {
	s := NewServer()
	if err := s.Enqueue(wire.ListsAskFrame(0, 0)); err != nil {
		t.Fatal(err)
	}
	if s.PriQueued() != 1 {
		t.Fatalf("pri %d", s.PriQueued())
	}
}

// TestSetReadDeadlineWakesBlockedRead: a Read that started with no deadline
// returns a timeout soon after another goroutine sets one, as net.Conn
// requires. Before, it went on waiting for data, so a caller cancelling a
// stuck download by setting a deadline of now hung for hours.
func TestSetReadDeadlineWakesBlockedRead(t *testing.T) {
	c := NewClient()
	st, err := c.Open("1.2.3.4:80")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := st.Read(make([]byte, 16))
		done <- err
	}()
	time.Sleep(50 * time.Millisecond) // let Read block with no deadline
	_ = st.SetReadDeadline(time.Now())
	select {
	case err := <-done:
		if ne, ok := err.(interface{ Timeout() bool }); !ok || !ne.Timeout() {
			t.Fatalf("err %v, want a timeout", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Read still blocked after SetReadDeadline")
	}
}
