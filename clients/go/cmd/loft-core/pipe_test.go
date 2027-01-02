package main

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
)

func TestDesktopToken(t *testing.T) {
	for _, raw := range []string{"", "first\nsecond", "a\x00b", "a\r", strings.Repeat("x", desktopTokenBuffer)} {
		if _, err := readDesktopToken(strings.NewReader(raw)); err == nil {
			t.Error("accepted invalid input")
		}
	}
	for _, raw := range []string{"a+b %", strings.Repeat("x", 511), strings.Repeat("x", desktopTokenBuffer-1)} {
		if got, err := readDesktopToken(strings.NewReader(raw)); err != nil || got != raw {
			t.Error("desktop key did not round-trip")
		}
	}
}

func TestLostPacketPipeStopsCore(t *testing.T) {
	for _, direction := range []string{"read", "write"} {
		t.Run(direction, func(t *testing.T) {
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			client, server := net.Pipe()
			defer client.Close()
			server.Close()
			p := &watchedPipe{client, "Loft", stop}
			var err error
			if direction == "read" {
				_, err = p.Read(make([]byte, 20))
			} else {
				_, err = p.Write(make([]byte, 20))
			}
			if err == nil || ctx.Err() == nil {
				t.Fatalf("pipe error %v, context %v", err, ctx.Err())
			}
		})
	}
}

func TestHealthyPacketPipeKeepsCore(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	p := &watchedPipe{client, "Loft", func() { t.Fatal("unexpected cancellation") }}
	go func() { _, _ = io.Copy(server, server) }()
	if n, err := p.Write([]byte{7}); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	var b [1]byte
	if n, err := p.Read(b[:]); n != 1 || err != nil || b[0] != 7 {
		t.Fatal(n, err, b)
	}
}

func TestDesktopTokenFraming(t *testing.T) {
	const cmd = "socks 127.0.0.1:1080\n"
	r := strings.NewReader("secret" + cmd)
	if got, err := desktopHandshake(r, 6); err != nil || got != "secret" || r.Len() != len(cmd) {
		t.Fatalf("framed handshake failed or consumed a command: %v", err)
	}
	long := "lm1.lt_" + strings.Repeat("a", 48) + "." + strings.Repeat("b", 1143)
	r = strings.NewReader(long + cmd)
	if got, err := desktopHandshake(r, len(long)); err != nil || got != long || r.Len() != len(cmd) {
		t.Fatal("long member token truncated or consumed control data")
	}
	for _, n := range []int{-1, 7, desktopTokenBuffer} {
		if _, err := desktopHandshake(strings.NewReader("secret"), n); err == nil {
			t.Fatalf("accepted invalid length %d", n)
		}
	}
}
