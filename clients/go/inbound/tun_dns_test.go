package inbound

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/transport"
	"github.com/a3app/loft/internal/wire"
)

func dnsStack(t *testing.T) (*tunStack, *mux.Session) {
	t.Helper()
	transport.RememberVis(wire.Status{IP: "10.8.0.2", Gateway: "10.8.0.1"})
	t.Cleanup(func() { transport.RememberVis(wire.Status{}) })
	s := mux.NewClient()
	t.Cleanup(s.Close)
	st := &tunStack{emitCh: make(chan []byte, 8)}
	st.Attach(sessDial{s: s})
	return st, s
}

func pullDNS(t *testing.T, s *mux.Session, addr string) []byte {
	t.Helper()
	frames := s.Pull(65536, 2*time.Second)
	if len(frames) != 1 || frames[0].Cmd != wire.CmdDgram {
		t.Fatalf("want one mux datagram, got %v", frames)
	}
	pl := frames[0].Payload
	host, _, _ := net.SplitHostPort(addr)
	target := mux.EncodeTarget(host, 53)
	if !bytes.HasPrefix(pl, target) {
		t.Fatalf("want %s, got %x", addr, pl)
	}
	return pl[len(target):]
}

func answerMux(s *mux.Session, addr string, q []byte, rcode byte) {
	host, _, _ := net.SplitHostPort(addr)
	b := append([]byte(nil), q...)
	b[2] |= 0x80
	b[3] = rcode
	s.Push([]wire.Frame{{Cmd: wire.CmdDgram, Payload: append(mux.EncodeTarget(host, 53), b...)}})
}

func readDNS(t *testing.T, ch <-chan []byte) []byte {
	t.Helper()
	select {
	case b := <-ch:
		return b
	case <-time.After(2 * time.Second):
		t.Fatal("no DNS response")
		return nil
	}
}

func TestGatewayDNSConcurrentReuse(t *testing.T) {
	st, s := dnsStack(t)
	src, gw := net.IPv4(10, 8, 0, 2), net.IPv4(10, 8, 0, 1)
	q := dnsQuestion("example.com", 1)
	send := func(port uint16) []byte {
		pkt := encodeUDP(src, port, gw, 53, q)
		if !st.handleUDP(pkt) {
			t.Fatal("UDP not consumed")
		}
		clear(pkt) // The next TUN read may already own this buffer.
		b := pullDNS(t, s, dnsPrimary)
		if !bytes.Equal(b[2:], q[2:]) {
			t.Fatal("corrupt question")
		}
		return b
	}
	a, b := send(10000), send(10001)
	if bytes.Equal(a[:2], b[:2]) {
		t.Fatal("duplicate upstream ID")
	}
	// Wrong question, wrong endpoint and wrong session must not match.
	bad := append([]byte(nil), b...)
	bad[13] ^= 1
	answerMux(s, dnsPrimary, bad, 0)
	answerMux(s, dnsBackup, b, 0)
	other := mux.NewClient()
	defer other.Close()
	hookICMP(other, st)
	answerMux(other, dnsPrimary, b, 0)
	answerMux(s, dnsPrimary, b, 3)
	check := func(port uint16, rcode byte) {
		p := readDNS(t, st.emitCh)
		if !gw.Equal(net.IP(p[12:16])) || !src.Equal(net.IP(p[16:20])) ||
			binary.BigEndian.Uint16(p[22:]) != port || !bytes.Equal(p[28:30], q[:2]) ||
			p[30]&0x80 == 0 || p[31] != rcode || !bytes.Equal(p[32:], q[4:]) {
			t.Fatalf("bad TUN reply %x", p)
		}
	}
	check(10001, 3)
	answerMux(s, dnsPrimary, a, 0)
	check(10000, 0)
	if len(st.emitCh) != 0 || len(st.udpNat) != 0 || s.OutQueued() != 0 {
		t.Fatal("broadcast or retried NXDOMAIN")
	}
}

func TestGatewayDNSFallback(t *testing.T) {
	for _, test := range []struct {
		name string
		code byte
	}{{"silence", 255}, {"SERVFAIL", 2}, {"REFUSED", 5}} {
		t.Run(test.name, func(t *testing.T) {
			st, s := dnsStack(t)
			q := dnsQuestion("example.com", 1)
			resp := make(chan []byte, 1)
			ask := func() { resp <- st.dns.resolve(s, q, false, 600*time.Millisecond) }
			go ask()
			a := pullDNS(t, s, dnsPrimary)
			if test.code != 255 {
				answerMux(s, dnsPrimary, a, test.code)
			}
			b := pullDNS(t, s, dnsBackup)
			answerMux(s, dnsPrimary, a, 3) // Late
			answerMux(s, dnsBackup, b, 0)
			if got := readDNS(t, resp); got[3] != 0 || !bytes.Equal(got[:2], q[:2]) {
				t.Fatalf("bad reply %x", got)
			}
			go ask()
			answerMux(s, dnsBackup, pullDNS(t, s, dnsBackup), 0)
			if got := readDNS(t, resp); got[3] != 0 {
				t.Fatal("did not remember backup")
			}
			st.dns.mu.Lock()
			st.dns.backoffUntil = time.Now().Add(-time.Second)
			st.dns.mu.Unlock()
			go ask()
			answerMux(s, dnsPrimary, pullDNS(t, s, dnsPrimary), 0)
			if got := readDNS(t, resp); got[3] != 0 {
				t.Fatal("did not recover")
			}
		})
	}
}

// service_tunnel.py supplies a real Wintun frame and writes the resulting
// packet back to the service. Only the two upstreams are simulated here.
func TestWintunDNSFallback(t *testing.T) {
	local, gateway := "198.18.6.1", "198.18.6.2"
	st, s := dnsStack(t)
	frame := encodeUDP(net.ParseIP(local), 12345, net.ParseIP(gateway), 53, dnsQuestion("test.invalid", 1))
	input := os.Getenv("LOFT_TEST_DNS_FRAME")
	if input != "" {
		var err error
		frame, err = hex.DecodeString(input)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(frame) >= 20 && net.IP(frame[12:16]).String() == "198.18.7.1" {
		local, gateway = "198.18.7.1", "198.18.7.2"
	}
	transport.RememberVis(wire.Status{IP: local, Gateway: gateway})
	if len(frame) < 40 || !st.handleUDP(frame) {
		t.Fatal("expected a UDP query for the gateway")
	}
	primary := pullDNS(t, s, "1.1.1.1:53")
	// Leave the first query unanswered. Wait for the production timeout.
	backup := pullDNS(t, s, "8.8.8.8:53")
	if len(backup) < 12 || len(primary) < 12 || !bytes.Equal(primary[2:], backup[2:]) {
		t.Fatal("different fallback question")
	}
	// One A record, TTL 0, with a documentation-only address.
	binary.BigEndian.PutUint16(backup[6:], 1)
	backup = append(backup, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4, 192, 0, 2, 42)
	answerMux(s, "8.8.8.8:53", backup, 0)
	reply := readDNS(t, st.emitCh)
	if len(reply) < 44 || !bytes.HasSuffix(reply, []byte{192, 0, 2, 42}) {
		t.Fatal("no answer from the backup resolver")
	}
	if input != "" {
		fmt.Printf("DNS_FRAME=%x\n", reply)
	}
}

func TestGatewayDNSJournal(t *testing.T) {
	var d tunDNS
	for range 10 {
		d.record(dnsPrimary, true, true)
	}
	check := func(server string, ok, live bool, want string) {
		t.Helper()
		event, log := d.record(server, ok, live)
		if event != want || log != (want != "") {
			t.Fatalf("%s ok=%v: event=%q log=%v, want %q", server, ok, event, log, want)
		}
	}
	check(dnsPrimary, false, false, "") // disconnected or congested
	check(dnsPrimary, false, true, " event=primary-failed")
	check(dnsBackup, false, true, "") // no false success when both fail
	check(dnsBackup, true, false, "")
	check(dnsBackup, true, true, " event=backup-active")
	check(dnsBackup, true, true, "")
	check(dnsPrimary, false, true, "")
	check(dnsBackup, true, true, "")
	check(dnsPrimary, true, true, " event=primary-restored")
	check(dnsPrimary, true, true, "")
	check(dnsPrimary, false, true, " event=primary-failed")
	check(dnsBackup, true, true, " event=backup-active")
}

func TestGatewayDNSFailClosed(t *testing.T) {
	st, s := dnsStack(t)
	q := dnsQuestion("example.com", 1)
	check := func(a []byte) {
		if len(a) != len(q) || a[2]&0x80 == 0 || a[3]&15 != 2 || !bytes.Equal(a[:2], q[:2]) {
			t.Fatalf("want SERVFAIL %x", a)
		}
	}
	check(st.dns.resolve(nil, q, false, dnsBudget))
	check(st.dns.resolve(s, q, false, 75*time.Millisecond))
	if len(st.dns.pending) != 0 {
		t.Fatal("pending left after timeout")
	}
	s.Close()
	check(st.dns.resolve(s, q, false, dnsBudget))
}

func TestGatewayDNSTCP(t *testing.T) {
	st, s := dnsStack(t)
	client, server := net.Pipe()
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(3 * time.Second))
	go st.serveLocalDNSTCP(server)
	q := dnsQuestion("example.com", 1)
	if _, err := client.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(q))), q...)); err != nil {
		t.Fatal(err)
	}
	for i, ip := range []string{"1.1.1.1", "8.8.8.8"} {
		var id uint32
		var b []byte
		for len(b) == 0 {
			fs := s.Pull(65536, time.Second)
			if len(fs) == 0 {
				t.Fatal("no TCP DNS frame")
			}
			for _, f := range fs {
				switch f.Cmd {
				case wire.CmdOpen:
					if !bytes.Equal(f.Payload, mux.EncodeTarget(ip, 53)) {
						t.Fatalf("wrong target %x", f.Payload)
					}
					id = f.StreamID
				case wire.CmdData:
					if f.StreamID != id || !bytes.Equal(f.Payload[2:], q) {
						t.Fatalf("bad query %x", f.Payload)
					}
					b = f.Payload
				}
			}
		}
		b[4] |= 0x80
		if i == 0 {
			b[5] = 2
		}
		s.Push([]wire.Frame{{Cmd: wire.CmdData, StreamID: id, Payload: b}})
	}
	b := make([]byte, len(q)+2)
	if _, err := io.ReadFull(client, b); err != nil || b[4]&0x80 == 0 || b[5] != 0 || !bytes.Equal(b[2:4], q[:2]) {
		t.Fatalf("TCP: %x %v", b, err)
	}
}

func TestGatewayDNSDisconnect(t *testing.T) {
	st, s := dnsStack(t)
	q := dnsQuestion("example.com", 1)
	resp := make(chan []byte, 1)
	go func() { resp <- st.dns.resolve(s, q, false, dnsBudget) }()
	pullDNS(t, s, dnsPrimary)
	s.Close()
	if ans := readDNS(t, resp); len(ans) < 12 || ans[3]&15 != 2 || len(st.dns.pending) != 0 {
		t.Fatalf("session lost: %x", ans)
	}
}

func TestExplicitPrivateDNSPreserved(t *testing.T) {
	st, s := dnsStack(t)
	const server = "10.8.0.99"
	transport.RememberVis(wire.Status{IP: "10.8.0.2", Gateway: "10.8.0.1", DNS: []string{server}})
	q := dnsQuestion("private.example", 1)
	if !st.handleUDP(encodeUDP(net.ParseIP("10.8.0.2"), 1234, net.ParseIP(server), 53, q)) {
		t.Fatal("packet not handled")
	}
	if got := pullDNS(t, s, server+":53"); !bytes.Equal(got, q) {
		t.Fatalf("private query changed: %x", got)
	}
}

func TestGatewayDNSOversizeUDP(t *testing.T) {
	st, s := dnsStack(t)
	q := dnsQuestion("example.com", 1)
	st.handleUDP(encodeUDP(net.ParseIP("10.8.0.2"), 1234, net.ParseIP("10.8.0.1"), 53, q))
	req := pullDNS(t, s, dnsPrimary)
	// One large EDNS OPT record pushes this over the IPv4 MTU.
	req[11] = 1
	req = append(req, 0, 0, 41, 16, 0, 0, 0, 0, 0, 5, 0)
	req = append(req, make([]byte, 1280)...)
	answerMux(s, dnsPrimary, req, 0)
	p := readDNS(t, st.emitCh)
	if len(p) != 28+len(q) || p[30]&0x82 != 0x82 || !bytes.Equal(p[28:30], q[:2]) {
		t.Fatalf("expected short response with TC, got %x", p)
	}
}
