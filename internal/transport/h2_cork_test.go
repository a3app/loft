package transport

import (
	"bytes"
	"testing"
	"testing/synctest"
	"time"
)

func TestH2HTTPServerWindows(t *testing.T) {
	s := H2HTTPServer()
	if s.MaxUploadBufferPerStream < h2StreamWindow {
		t.Fatalf("stream window %d", s.MaxUploadBufferPerStream)
	}
	if s.MaxUploadBufferPerConnection < s.MaxUploadBufferPerStream {
		t.Fatalf("conn window %d < stream %d", s.MaxUploadBufferPerConnection, s.MaxUploadBufferPerStream)
	}
	if s.MaxReadFrameSize < 1<<20 {
		t.Fatalf("frame %d", s.MaxReadFrameSize)
	}
}

func TestQuicCfgWindows(t *testing.T) {
	c := quicCfg()
	if c.InitialStreamReceiveWindow != uint64(h2StreamWindow) || c.MaxStreamReceiveWindow != uint64(h2StreamWindow) {
		t.Fatalf("stream %d/%d want %d", c.InitialStreamReceiveWindow, c.MaxStreamReceiveWindow, h2StreamWindow)
	}
	if c.InitialConnectionReceiveWindow != uint64(h2ConnWindow) || c.MaxConnectionReceiveWindow != uint64(h2ConnWindow) {
		t.Fatalf("conn %d/%d want %d", c.InitialConnectionReceiveWindow, c.MaxConnectionReceiveWindow, h2ConnWindow)
	}
	if c.MaxConnectionReceiveWindow < c.MaxStreamReceiveWindow {
		t.Fatalf("conn window %d < stream %d", c.MaxConnectionReceiveWindow, c.MaxStreamReceiveWindow)
	}
}

func TestCorkWriterCloseFlushes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var buf bytes.Buffer
		c := newCorkWriter(&buf)
		if _, err := c.Write([]byte("hello")); err != nil {
			t.Fatal(err)
		}
		if buf.Len() != 0 {
			t.Fatalf("unflushed %q", buf.Bytes())
		}
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
		if buf.String() != "hello" {
			t.Fatalf("got %q", buf.String())
		}
	})
}

func TestCorkWriterTicker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var buf bytes.Buffer
		c := newCorkWriter(&buf)
		defer c.Close()
		if _, err := c.Write([]byte("hi")); err != nil {
			t.Fatal(err)
		}
		// The ticker starts before virtual time advances. Wait for the
		// flush to finish before looking at the underlying buffer.
		time.Sleep(corkWait)
		synctest.Wait()
		if buf.String() != "hi" {
			t.Fatalf("ticker did not flush: %q", buf.String())
		}
	})
}
