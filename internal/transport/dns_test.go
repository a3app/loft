package transport

// Tests for overlay DNS upstream parsing, DoH/UDP resolve, and gateway match.

import (
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/internal/wire"
)

// TestDNSAAAANoDataWhileIPv4Only answers AAAA with NOERROR/empty so
// Happy Eyeballs does not egress the node's native IPv6.
func TestDNSAAAANoDataWhileIPv4Only(t *testing.T) {
	RememberVis(wire.Status{IP: "10.8.0.2"})
	defer RememberVis(wire.Status{})
	q := dnsQuestion("example.com", dnsTypeAAAA)
	r := newDNSResolver(nil)
	ans := r.Resolve(q)
	if len(ans) < 12 {
		t.Fatal("short")
	}
	flags := binary.BigEndian.Uint16(ans[2:4])
	if flags&0x8000 == 0 || flags&0xf != 0 {
		t.Fatalf("flags %#x", flags)
	}
	if binary.BigEndian.Uint16(ans[6:8]) != 0 {
		t.Fatal("answers")
	}
	if dnsQType(q) != dnsTypeAAAA {
		t.Fatal("qtype")
	}
}

func dnsQuestion(name string, qtype uint16) []byte {
	q := make([]byte, 12)
	binary.BigEndian.PutUint16(q[0:2], 1)
	binary.BigEndian.PutUint16(q[4:6], 1) // QDCOUNT
	for _, lab := range splitDNSName(name) {
		q = append(q, byte(len(lab)))
		q = append(q, lab...)
	}
	q = append(q, 0)
	var t [4]byte
	binary.BigEndian.PutUint16(t[0:2], qtype)
	binary.BigEndian.PutUint16(t[2:4], 1) // IN
	return append(q, t[:]...)
}

func splitDNSName(name string) [][]byte {
	var out [][]byte
	start := 0
	for i := 0; i <= len(name); i++ {
		if i == len(name) || name[i] == '.' {
			if i > start {
				out = append(out, []byte(name[start:i]))
			}
			start = i + 1
		}
	}
	return out
}

// TestDNSFailSetsRcode checks dnsFail sets QR and SERVFAIL.
func TestDNSFailSetsRcode(t *testing.T) {
	q := make([]byte, 12)
	binary.BigEndian.PutUint16(q[0:2], 0x1234)
	q[2] = 0x01 // RD
	out := dnsFail(q)
	if len(out) < 12 {
		t.Fatal("short")
	}
	if binary.BigEndian.Uint16(out[0:2]) != 0x1234 {
		t.Fatal("id")
	}
	flags := binary.BigEndian.Uint16(out[2:4])
	if flags&0x8000 == 0 || flags&0xf != 2 {
		t.Fatalf("flags %#x", flags)
	}
}

// TestParseDNSUp covers DoH, DoT default port, reserved quic, and UDP.
func TestParseDNSUp(t *testing.T) {
	u, err := parseDNSUp("https://1.1.1.1/dns-query")
	if err != nil || u.kind != "https" {
		t.Fatalf("%+v %v", u, err)
	}
	u, err = parseDNSUp("tls://1.1.1.1")
	if err != nil || u.kind != "tls" || u.addr != "1.1.1.1:853" {
		t.Fatalf("%+v %v", u, err)
	}
	if _, err = parseDNSUp("quic://1.1.1.1"); err == nil {
		t.Fatal("quic reserved")
	}
	u, err = parseDNSUp("8.8.8.8")
	if err != nil || u.kind != "udp" || u.addr != "8.8.8.8:53" {
		t.Fatalf("%+v %v", u, err)
	}
}

// TestDNSOverUDP resolves through a local UDP upstream.
func TestDNSOverUDP(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	go func() {
		buf := make([]byte, 512)
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		buf[2] |= 0x80
		_, _ = pc.WriteTo(buf[:n], addr)
	}()
	q := dnsQuestion("example.com", 1)
	binary.BigEndian.PutUint16(q[0:2], 7)
	r := newDNSResolver([]string{pc.LocalAddr().String()})
	ans := r.Resolve(q)
	if len(ans) < 12 || binary.BigEndian.Uint16(ans[0:2]) != 7 {
		t.Fatalf("%x", ans)
	}
	if ans[2]&0x80 == 0 || ans[3]&15 != 0 {
		t.Fatal("not a response")
	}
}

// TestDNSOverHTTPS POSTs application/dns-message to a DoH test server.
func TestDNSOverHTTPS(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/dns-message" {
			http.Error(w, "ct", 400)
			return
		}
		b, _ := io.ReadAll(r.Body)
		if len(b) >= 3 {
			b[2] |= 0x80
		}
		w.Header().Set("Content-Type", "application/dns-message")
		_, _ = w.Write(b)
	}))
	defer srv.Close()
	q := make([]byte, 12)
	binary.BigEndian.PutUint16(q[0:2], 9)
	r := newDNSResolver(nil)
	r.cli = srv.Client()
	ans, err := r.doH(t.Context(), srv.URL, q)
	if err != nil {
		t.Fatal(err)
	}
	if binary.BigEndian.Uint16(ans[0:2]) != 9 || ans[2]&0x80 == 0 {
		t.Fatalf("%x", ans)
	}
}

// TestOverlayIsDNS matches any segment gateway address.
func TestOverlayIsDNS(t *testing.T) {
	n := &netconf.Network{
		ID: "n", CIDR: "10.8.0.0/24", Gateway: "10.8.0.1", Enabled: true,
		VLANs: []netconf.VLAN{{ID: 10, CIDR: "10.9.0.0/24", Gateway: "10.9.0.1"}},
	}
	o := NewOverlay(n)
	if !o.IsDNS("10.8.0.1") || !o.IsDNS("10.9.0.1") || o.IsDNS("10.8.0.2") || o.IsDNS("8.8.8.8") {
		t.Fatal("segment gateways")
	}
}

// TestDNSUDPIdleTimeout requires dnsTimeout of at least one second.
func TestDNSUDPIdleTimeout(t *testing.T) {
	if dnsTimeout < time.Second {
		t.Fatal(dnsTimeout)
	}
}

func TestDNSUpstreamFallback(t *testing.T) {
	for _, test := range []struct {
		name  string
		rcode byte
		badID bool
		retry bool
	}{
		{"SERVFAIL", 2, false, true}, {"REFUSED", 5, false, true}, {"wrong-id", 0, true, true},
		{"NXDOMAIN", 3, false, false}, {"NODATA", 0, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			hit := make(chan bool, 1)
			endpoint := func(backup bool) *httptest.Server {
				s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					b, err := io.ReadAll(r.Body)
					if err != nil || len(b) < 12 {
						w.WriteHeader(400)
						return
					}
					b[2] |= 128
					if backup {
						hit <- true
					} else {
						b[3] = test.rcode
						if test.badID {
							b[0] ^= 1
						}
					}
					w.Header().Set("Content-Type", "application/dns-message")
					_, _ = w.Write(b)
				}))
				t.Cleanup(s.Close)
				return s
			}
			a, b := endpoint(false), endpoint(true)
			r := newDNSResolver(nil)
			r.ups = []dnsUp{{kind: "https", addr: a.URL}, {kind: "https", addr: b.URL}}
			q := dnsQuestion("example.com", 1)
			ans := r.Resolve(q)
			want := test.rcode
			if test.retry {
				want = 0
			}
			if (len(hit) > 0) != test.retry || ans[3]&15 != want || ans[0] != q[0] {
				t.Fatalf("fallback=%d answer=%x", len(hit), ans)
			}
		})
	}
}

func TestDNSNoPublicOverride(t *testing.T) {
	r := newDNSResolver([]string{"quic://192.0.2.1"})
	if len(r.ups) != 0 || r.Resolve(dnsQuestion("example.com", 1))[3]&15 != 2 {
		t.Fatal("unsupported policy fell back to public DNS")
	}
	if got := newDNSResolver(nil).ups; len(got) != 2 || got[0].addr == got[1].addr {
		t.Fatalf("defaults: %v", got)
	}
}

func TestDNSUDPTruncatedRetriesTCP(t *testing.T) {
	// Windows can exclude different port ranges for TCP and UDP. Reserve
	// both sockets before testing the retry on the same resolver address.
	var tcp net.Listener
	var udp net.PacketConn
	var err error
	for range 32 {
		udp, err = net.ListenPacket("udp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		tcp, err = net.Listen("tcp4", udp.LocalAddr().String())
		if err == nil {
			break
		}
		udp.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	defer tcp.Close()
	addr := tcp.Addr().String()
	go func() {
		var b [512]byte
		n, peer, err := udp.ReadFrom(b[:])
		if err == nil && n >= 12 {
			b[2] |= 0x82 // QR and TC
			_, _ = udp.WriteTo(b[:n], peer)
		}
	}()
	go func() {
		c, err := tcp.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(time.Second))
		var hdr [2]byte
		if _, err := io.ReadFull(c, hdr[:]); err != nil {
			return
		}
		q := make([]byte, binary.BigEndian.Uint16(hdr[:]))
		if _, err := io.ReadFull(c, q); err != nil || len(q) < 12 {
			return
		}
		q[2] |= 0x80
		_, _ = c.Write(append(hdr[:], q...))
	}()
	a := newDNSResolver([]string{addr}).Resolve(dnsQuestion("example.com", 1))
	if len(a) < 12 || a[2]&0x82 != 0x80 || a[3]&15 != 0 {
		t.Fatalf("TCP retry failed: %x", a)
	}
}
