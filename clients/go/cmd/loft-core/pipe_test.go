package main

import (
	"context"
	"io"
	"net"
	"testing"
)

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
