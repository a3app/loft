package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"testing"
	"time"
)

// The probe must send a hostname to SOCKS even if it cannot resolve locally.
func TestSocksIP(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		b := make([]byte, 256)
		if _, err := io.ReadFull(conn, b[:3]); err != nil || !bytes.Equal(b[:3], []byte{5, 1, 0}) {
			return
		}
		conn.Write([]byte{5, 0})
		if _, err := io.ReadFull(conn, b[:5]); err != nil || b[3] != 3 {
			return
		}
		n := int(b[4])
		if _, err := io.ReadFull(conn, b[:n+2]); err != nil || string(b[:n]) != "ip.invalid" {
			return
		}
		conn.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 80})
		if _, err := conn.Read(b); err != nil {
			return
		}
		fmt.Fprint(conn, "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\n{\"ip\":\"192.0.2.1\"}")
	}()
	if ip := socksIP(ctx, l.Addr().String(), "http://ip.invalid/"); ip != "192.0.2.1" {
		t.Fatalf("got %q", ip)
	}
}
