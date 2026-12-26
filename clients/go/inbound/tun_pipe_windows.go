//go:build windows

package inbound

// tun_pipe_windows.go is the client side of the Windows packet pipe. On
// Windows the loft service owns the Wintun adapter (the virtual network
// card) and runs with admin rights; loft-core runs without them and gets
// IP packets from the service through a named pipe. Each packet travels as
// a 4-byte little-endian length followed by the packet bytes.

import (
	"fmt"
	"os"
	"syscall"
	"time"
)

// OpenPacketPipe dials a pipe the service is already listening on.
func OpenPacketPipe(name string) (tunIO, error) {
	if name == "" {
		return nil, fmt.Errorf("tun pipe: empty")
	}
	var last error
	deadline := time.Now().Add(15 * time.Second)
	for {
		f, err := os.OpenFile(name, os.O_RDWR|syscall.FILE_FLAG_OVERLAPPED, 0)
		if err == nil {
			return &packetPipe{f: f, name: "Loft"}, nil
		}
		last = err
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("tun pipe: %w", last)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
