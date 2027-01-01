package transport

import (
	"net"
	"testing"
	"time"

	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/netconf"
)

func TestPublishedMuxUDP(t *testing.T) {
	ln, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		b := make([]byte, 1024)
		for {
			n, src, err := ln.ReadFrom(b)
			if err != nil {
				return
			}
			ln.WriteTo(b[:n], src)
		}
	}()
	o := NewOverlay(&netconf.Network{ID: "n", CIDR: "10.1.0.0/24", Gateway: "10.1.0.1", Enabled: true, Members: []netconf.Member{{ID: "alice", IP: "10.1.0.3", Authorized: true}}})
	a, b := mux.NewClient(), mux.NewServer()
	defer a.Close()
	defer b.Close()
	for _, pair := range [][2]*mux.Session{{a, b}, {b, a}} {
		go func() {
			for {
				select {
				case <-t.Context().Done():
					return
				default:
				}
				if frames := pair[0].Pull(65536, 10*time.Millisecond); len(frames) > 0 {
					pair[1].Push(frames)
				}
			}
		}()
	}
	bindMember(t, o, "alice", b)
	go func() {
		if st, e := a.Accept(); e == nil {
			handleIncoming(st)
		}
	}()
	p, err := o.ForwardPeer("alice")
	if err != nil {
		t.Fatal(err)
	}
	c, err := p.Open("udp", "", ln.LocalAddr().(*net.UDPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	for _, data := range []string{"first", "next packet"} {
		if _, err := c.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 128)
		n, err := c.Read(buf)
		if err != nil || string(buf[:n]) != data {
			t.Fatal(err, n)
		}
	}
}
