package transport

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/a3app/loft/internal/mux"
)

// ForwardTLS is installed by the controller before Listen. Only unclaimed
// connections reach it, after normal node authentication and CDN handling.
var ForwardTLS func(net.Conn, string) bool

func PeekSNI(c net.Conn) (net.Conn, string, error) {
	_ = c.SetReadDeadline(time.Now().Add(helloWait))
	b, h, e := readClientHello(c)
	_ = c.SetReadDeadline(time.Time{})
	return &prefixConn{Conn: c, prefix: b}, normSNI(h.SNI), e
}

// ForwardPeer pins a publication to an authenticated session, never to the
// next client that obtains the same lease.
type ForwardPeer struct {
	p *ovPeer
	o *Overlay
}

func (o *Overlay) ForwardPeer(member string) (*ForwardPeer, error) {
	return o.ForwardDevice(member, "")
}

var ErrDeviceOffline = errors.New("forwarding device offline")

func (o *Overlay) ForwardDevice(member, device string) (*ForwardPeer, error) {
	if o == nil {
		return nil, errors.New("network offline")
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	n := o.N()
	if n == nil || !n.Enabled {
		return nil, errors.New("network offline")
	}
	if m := n.MemberByID(member); m == nil || !m.Authorized {
		return nil, errors.New("member not authorized")
	} else if m.Multi && device == "" {
		return nil, errors.New("select a device for this member")
	}
	var found *ovPeer
	for _, p := range o.tab {
		if p.proxy != nil || p.root != nil || p.member == "" || p.member != member || (p.sess != nil && p.sess.Closed()) {
			continue
		}
		if device != "" && (p.platform == "" || p.inst != device) {
			continue
		}
		if found != nil {
			return nil, errors.New("multiple active devices for member")
		}
		found = p
	}
	if found == nil && device != "" {
		return nil, ErrDeviceOffline
	}
	if found == nil {
		return nil, errors.New("member offline")
	}
	return &ForwardPeer{found, o}, nil
}
func (p ForwardPeer) IP() string      { return p.p.ip }
func (p ForwardPeer) Member() string  { return p.p.member }
func (p ForwardPeer) Gateway() string { return p.o.N().Seg(p.p.vlan).Gateway }
func (p ForwardPeer) L3() bool        { return p.p.l3 != nil }
func (p ForwardPeer) Live() bool {
	p.o.mu.Lock()
	defer p.o.mu.Unlock()
	return p.o.tab[p.p.ip] == p.p && (p.p.sess == nil || !p.p.sess.Closed())
}
func (p ForwardPeer) Send(b []byte) error {
	if !p.Live() || !p.L3() {
		return net.ErrClosed
	}
	return p.p.l3.WriteIP(b)
}
func (p ForwardPeer) SendProtocol(proto byte, b []byte) error {
	if len(b) > 65515 {
		return io.ErrShortBuffer
	}
	return p.Send(encapsulateIPv4(net.ParseIP(p.Gateway()), net.ParseIP(p.IP()), proto, b))
}

// A UDP mapping has its own mux stream and preserves message boundaries.
// The hostname is deliberately unresolvable for clients without this extension.
const udpPrefix = "loft-udp-"
const udpSuffix = ".invalid"

func (p ForwardPeer) Open(network, lan string, port int) (net.Conn, error) {
	if !p.Live() {
		return nil, net.ErrClosed
	}
	if p.p.sess == nil {
		return nil, errors.New("no mux session")
	}
	host := lan
	if host == "" {
		host = "127.0.0.1"
	}
	if network == "udp" {
		host = udpPrefix + host + udpSuffix
	}
	st, err := p.p.sess.Open(net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	if network == "udp" {
		return udpStream{st}, nil
	}
	return st, nil
}

type udpStream struct{ net.Conn }

func (u udpStream) Write(b []byte) (int, error) {
	if len(b) > 65507 {
		return 0, io.ErrShortBuffer
	}
	f := make([]byte, len(b)+2)
	binary.BigEndian.PutUint16(f, uint16(len(b)))
	copy(f[2:], b)
	if _, err := u.Conn.Write(f); err != nil {
		return 0, err
	}
	return len(b), nil
}
func (u udpStream) Read(b []byte) (int, error) {
	var h [2]byte
	if _, e := io.ReadFull(u.Conn, h[:]); e != nil {
		return 0, e
	}
	n := int(binary.BigEndian.Uint16(h[:]))
	if n > len(b) {
		return 0, io.ErrShortBuffer
	}
	return io.ReadFull(u.Conn, b[:n])
}
func serveForwardUDP(st *mux.Stream) bool {
	h, port, e := net.SplitHostPort(st.Target())
	if e != nil || !strings.HasPrefix(h, udpPrefix) || !strings.HasSuffix(h, udpSuffix) {
		return false
	}
	ip := net.ParseIP(strings.TrimSuffix(strings.TrimPrefix(h, udpPrefix), udpSuffix)).To4()
	if ip == nil || !ip.IsGlobalUnicast() && !ip.Equal(net.IPv4(127, 0, 0, 1)) {
		return true
	}
	c, e := net.DialTimeout("udp4", net.JoinHostPort(ip.String(), port), 5*time.Second)
	if e != nil {
		return true
	}
	defer c.Close()
	relay := func(dst, src net.Conn) {
		buf := make([]byte, 65535)
		for {
			_ = src.SetReadDeadline(time.Now().Add(2 * time.Minute))
			n, e := src.Read(buf)
			if e != nil {
				return
			}
			if _, e = dst.Write(buf[:n]); e != nil {
				return
			}
		}
	}
	u := udpStream{st}
	go func() { relay(u, c); st.Close() }()
	relay(c, u)
	return true
}
