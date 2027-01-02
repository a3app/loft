package transport

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/netconf"
)

func TestProxyMemberPolicy(t *testing.T) {
	o := switchVLANs(t)
	for _, pair := range [][2]string{{"alice", "old"}, {"ghost", ""}} {
		if s, e := o.AdmitProxy(pair[0], "vless", pair[1]); e == nil {
			s.Close()
			t.Fatal("accepted stale or unknown member")
		}
	}
	s, e := o.AdmitProxy("alice", "vless", "aa")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	peers := o.Peers()
	if len(peers) != 1 || len(peers[0].Tagged) != 2 || peers[0].Front != "vless" || peers[0].Device != "" {
		t.Fatalf("unexpected switch row %+v", peers)
	}
	if p, e := o.ForwardPeer("alice"); e == nil || p != nil {
		t.Fatal("selected proxy as inbound target")
	}
	if other, e := o.AdmitProxy("alice", "ss", "aa"); e == nil {
		other.Close()
		t.Fatal("bypassed member session limit")
	}
	b := mux.NewServer()
	defer b.Close()
	defer o.Detach(b)
	o.attach("10.77.20.12", 20, b, nil, "bob", "native")
	dial := func(ctx context.Context, d ForwardPeer, proto, lan string, port int) (net.Conn, error) {
		if d.Member() != "bob" || port != 1234 || lan != "" {
			t.Fatal("wrong destination")
		}
		c, p := net.Pipe()
		p.Close()
		return c, nil
	}
	if c, err := s.OpenProxy("tcp", "10.77.20.12:1234", dial); err != nil {
		t.Fatal("tagged VLAN", err)
	} else {
		c.Close()
	}
	for _, target := range []string{"10.77.20.13:1234", "10.77.20.12:0", "127.0.0.1:9000"} {
		if c, err := s.OpenProxy("tcp", target, dial); err == nil {
			c.Close()
			t.Fatal("accepted", target)
		}
	}
	n := *o.N()
	n.Rules = []netconf.Rule{{Action: "drop", Proto: "tcp", Dport: []int{1234}}}
	o.Reload(&n)
	select {
	case <-s.Done():
	case <-time.After(time.Second):
		t.Fatal("open session survived ACL change")
	}
	s2, err := o.AdmitProxy("alice", "trojan", "aa")
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if c, err := s2.OpenProxy("tcp", "10.77.20.12:1234", dial); err == nil {
		c.Close()
		t.Fatal("ignored ACL")
	}
	n2 := n
	n2.Members = append([]netconf.Member(nil), n.Members...)
	m := n2.MemberByID("alice")
	m.VLAN = 20
	m.Tagged = nil
	o.Reload(&n2)
	s3, err := o.AdmitProxy("alice", "ss", "aa")
	if err != nil {
		t.Fatal(err)
	}
	defer s3.Close()
	for _, p := range o.Peers() {
		if p.Member == "alice" && (!strings.HasPrefix(p.IP, "10.77.20.") || len(p.Tagged) > 0) {
			t.Fatalf("wrong segment after move %+v", p)
		}
	}
	n3 := n2
	n3.Members = append([]netconf.Member(nil), n2.Members...)
	n3.MemberByID("alice").Authorized = false
	o.Reload(&n3)
	if x, e := o.AdmitProxy("alice", "ss", "aa"); e == nil {
		x.Close()
		t.Fatal("disabled user admitted")
	}
}

func TestProxyGatewayDNS(t *testing.T) {
	o := switchVLANs(t)
	upstream, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer upstream.Close()
	go func() {
		var packet [512]byte
		for {
			n, a, e := upstream.ReadFrom(packet[:])
			if e != nil {
				return
			}
			packet[2] |= 128
			upstream.WriteTo(packet[:n], a)
		}
	}()
	o.dns.Store(newDNSResolver([]string{upstream.LocalAddr().String()}))
	s, e := o.AdmitProxy("alice", "trojan", "aa")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	for _, proto := range []string{"tcp", "udp"} {
		for _, gw := range []string{"10.77.10.1:53", "10.77.20.1:53"} {
			c, e := s.OpenProxy(proto, gw, nil)
			if e != nil {
				t.Fatal(proto, gw, e)
			}
			c.SetDeadline(time.Now().Add(2 * time.Second))
			q := []byte{0, 22, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 1, 'x', 0, 0, 1, 0, 1}
			if proto == "tcp" {
				q = append(binary.BigEndian.AppendUint16(nil, uint16(len(q))), q...)
			}
			if _, err := c.Write(q); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, len(q))
			if _, err := io.ReadFull(c, buf); err != nil {
				t.Fatal(err)
			}
			c.Close()
			if buf[len(buf)-17]&128 == 0 {
				t.Fatal("missing DNS response")
			}
		}
	}
}
