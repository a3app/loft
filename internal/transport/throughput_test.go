package transport

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"testing"
	"time"
)

// Absolute throughput targets are for the uninstrumented build. Both
// builds exercise the same transfers, deadlines and protocol assertions.
func requireThroughput(t *testing.T, name string, mbps, minimum float64) {
	t.Helper()
	if raceEnabled {
		t.Logf("%s: -race measurement only (normal build minimum %.0f Mbit/s)", name, minimum)
	} else if mbps < minimum {
		t.Errorf("%s %.2f Mbit/s < %.0f", name, mbps, minimum)
	}
}

func throughputOrigin(t *testing.T, timeout time.Duration) (*net.TCPListener, time.Time) {
	t.Helper()
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(timeout)
	if err := ln.SetDeadline(deadline); err != nil {
		ln.Close()
		t.Fatal(err)
	}
	return ln, deadline
}

func measureDownload(t *testing.T, d Dialer, size int, timeout time.Duration) time.Duration {
	t.Helper()
	want := make([]byte, size)
	rand.Read(want)
	src, deadline := throughputOrigin(t, timeout)
	defer src.Close()
	go func() {
		c, err := src.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.SetDeadline(deadline)
		_, _ = c.Write(want)
		_, _ = io.Copy(io.Discard, c)
	}()
	down, err := d.Open(src.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer down.Close()
	_ = down.SetDeadline(deadline)
	got := make([]byte, size)
	start := time.Now()
	if n, err := io.ReadFull(down, got); err != nil {
		t.Fatalf("downloaded %d/%d bytes: %v", n, size, err)
	}
	elapsed := time.Since(start)
	if !bytes.Equal(got, want) {
		t.Fatalf("download corrupted (%d bytes)", size)
	}
	return elapsed
}

func measureUpload(t *testing.T, d Dialer, size int, timeout time.Duration) time.Duration {
	t.Helper()
	want := make([]byte, size)
	rand.Read(want)
	sink, deadline := throughputOrigin(t, timeout)
	defer sink.Close()
	result := make(chan error, 1)
	go func() {
		c, err := sink.Accept()
		if err != nil {
			result <- err
			return
		}
		defer c.Close()
		_ = c.SetReadDeadline(deadline)
		// Require EOF after exactly size bytes, including for a stalled peer.
		got, err := io.ReadAll(io.LimitReader(c, int64(size)+1))
		if err == nil && !bytes.Equal(got, want) {
			err = fmt.Errorf("upload mismatch: got %d bytes, want %d", len(got), size)
		}
		result <- err
	}()
	up, err := d.Open(sink.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_ = up.SetDeadline(deadline)
	start := time.Now()
	n, err := up.Write(want)
	closeErr := up.Close()
	if err != nil || n != size {
		t.Fatalf("wrote %d/%d bytes: %v", n, size, err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	return time.Since(start)
}
