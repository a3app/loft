package inbound

// Gateway DNS is resolved inside the session. A host socket would follow
// Windows' competing default routes or a split exclusion for the resolver.

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"time"

	"github.com/a3app/loft/internal/dnswire"
	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/transport"
)

const (
	dnsTypeAAAA = 28
	dnsMax      = 4096
	dnsBudget   = 3 * time.Second
	dnsPrimary  = "1.1.1.1:53"
	dnsBackup   = "8.8.8.8:53"
)

// The mux datagram protocol has no source port. Reserve a separate ID for
// each in-flight exchange, then restore the caller's ID and exact tuple.
type dnsKey struct {
	session *mux.Session
	addr    string
	id      uint16
}

type dnsWaiter struct {
	query []byte
	reply chan []byte
}

type tunDNS struct {
	mu           sync.Mutex
	pending      map[dnsKey]dnsWaiter
	backoffUntil time.Time
	usingBackup  bool
	logs         uint32
}

func (d *tunDNS) deliver(sess *mux.Session, addr string, b []byte) bool {
	if len(b) < 12 || len(b) > dnsMax || b[2]&0x80 == 0 {
		return false
	}
	key := dnsKey{sess, addr, binary.BigEndian.Uint16(b)}
	d.mu.Lock()
	w, ok := d.pending[key]
	d.mu.Unlock()
	if !ok || !dnswire.Match(w.query, b) {
		return false
	}
	select {
	case w.reply <- append([]byte(nil), b...):
	default:
	}
	return true
}

func (d *tunDNS) udp(sess *mux.Session, addr string, q []byte, deadline time.Time) ([]byte, error) {
	w := dnsWaiter{append([]byte(nil), q...), make(chan []byte, 1)}
	var seed [2]byte
	rand.Read(seed[:])
	k := dnsKey{sess, addr, binary.BigEndian.Uint16(seed[:])}
	d.mu.Lock()
	if len(d.pending) >= maxUDP {
		d.mu.Unlock()
		return nil, mux.ErrCongested
	}
	if d.pending == nil {
		d.pending = make(map[dnsKey]dnsWaiter)
	}
	for d.pending[k].reply != nil {
		k.id++
	}
	binary.BigEndian.PutUint16(w.query, k.id)
	d.pending[k] = w
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		delete(d.pending, k)
		d.mu.Unlock()
	}()
	if err := sess.WriteDgram(addr, w.query); err != nil {
		return nil, err
	}
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case ans := <-w.reply:
		copy(ans[:2], q[:2])
		return ans, nil
	case <-sess.Done():
		return nil, net.ErrClosed
	case <-timer.C:
		return nil, os.ErrDeadlineExceeded
	}
}

// A TCP retry must not repeat a truncated UDP exchange.
func dnsTCP(sess *mux.Session, addr string, q []byte, deadline time.Time) ([]byte, error) {
	c, err := sess.TryOpen(addr)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	_ = c.SetDeadline(deadline)
	buf := binary.BigEndian.AppendUint16(nil, uint16(len(q)))
	if _, err = c.Write(append(buf, q...)); err != nil {
		return nil, err
	}
	if _, err = io.ReadFull(c, buf); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint16(buf))
	if n < 12 || n > dnsMax {
		return nil, fmt.Errorf("dns length %d", n)
	}
	ans := make([]byte, n)
	if _, err = io.ReadFull(c, ans); err != nil {
		return nil, err
	}
	if !dnswire.Match(q, ans) || ans[2]&2 != 0 {
		return nil, fmt.Errorf("invalid dns reply")
	}
	return ans, nil
}

func overlayDNS(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.Equal(net.ParseIP(transport.OverlayGateway())) {
		return true
	}
	return transport.OverlayPort().TaggedGateway(ip)
}

// Only the virtual gateway has built-in upstreams. Explicit public or
// private DNS addresses are never substituted. No session means SERVFAIL.
func (d *tunDNS) resolve(sess *mux.Session, q []byte, tcp bool, budget time.Duration) []byte {
	if len(q) < 12 || len(q) > dnsMax || q[2]&0x80 != 0 {
		return nil
	}
	if dnsQType(q) == dnsTypeAAAA && transport.OverlayIPv6() == "" {
		return dnsNoData(q)
	}
	if sess == nil || sess.Closed() {
		return dnsFail(q)
	}
	until := time.Now().Add(budget)
	servers := [2]string{dnsPrimary, dnsBackup}
	d.mu.Lock()
	if time.Now().Before(d.backoffUntil) {
		servers[0], servers[1] = servers[1], servers[0]
	}
	d.mu.Unlock()
	for i, addr := range servers {
		start := time.Now()
		if sess.Closed() || !start.Before(until) {
			break
		}
		host, _, _ := net.SplitHostPort(addr)
		if transport.LookupAddr("", net.ParseIP(host)) == transport.ActDrop {
			continue
		}
		deadline := until
		if i == 0 {
			deadline = until.Add(-budget * 2 / 3)
		}
		var ans []byte
		var err error
		if tcp {
			ans, err = dnsTCP(sess, addr, q, deadline)
		} else {
			ans, err = d.udp(sess, addr, q, deadline)
		}
		ok := err == nil && !dnswire.Retry(ans)
		event, log := d.record(addr, ok, !sess.Closed() && err != mux.ErrCongested)
		if log {
			result := "ok"
			if err != nil {
				result = err.Error()
			} else if !ok {
				result = fmt.Sprintf("rcode=%d", ans[3]&15)
			}
			fmt.Fprintf(os.Stderr, "tun dns path=mux upstream=%s attempt=%d tcp=%t elapsed=%dms result=%s%s\n",
				addr, i+1, tcp, time.Since(start).Milliseconds(), result, event)
		}
		if ok {
			return ans
		}
		if err == mux.ErrCongested {
			break // Both upstreams share the same queue.
		}
	}
	return dnsFail(q)
}

// Backoff controls the next attempt. It doesn't mean the backup answered:
// both servers can fail, and the first usable reply may come on a later query.
// Always journal a change of resolver, even after the initial sample.
func (d *tunDNS) record(addr string, ok, live bool) (string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	event := ""
	if live && addr == dnsPrimary {
		if ok {
			if d.usingBackup || !d.backoffUntil.IsZero() {
				event = " event=primary-restored"
			}
			d.usingBackup = false
			d.backoffUntil = time.Time{}
		} else {
			if d.backoffUntil.IsZero() {
				event = " event=primary-failed"
			}
			d.backoffUntil = time.Now().Add(30 * time.Second)
		}
	} else if live && addr == dnsBackup && ok && !d.usingBackup {
		d.usingBackup = true
		event = " event=backup-active"
	}
	d.logs++
	return event, event != "" || d.logs <= 8 || (!ok && d.logs%64 == 0)
}

// serveLocalDNSTCP answers length-prefixed DNS on a gVisor TCP Open to gateway:53.
func (t *tunStack) serveLocalDNSTCP(c net.Conn) {
	defer c.Close()
	for {
		var hdr [2]byte
		if _, err := io.ReadFull(c, hdr[:]); err != nil {
			return
		}
		n := int(binary.BigEndian.Uint16(hdr[:]))
		if n < 12 || n > dnsMax {
			return
		}
		q := make([]byte, n)
		if _, err := io.ReadFull(c, q); err != nil {
			return
		}
		ans := t.dns.resolve(t.session(), q, true, dnsBudget)
		if len(ans) == 0 {
			return
		}
		binary.BigEndian.PutUint16(hdr[:], uint16(len(ans)))
		if _, err := c.Write(hdr[:]); err != nil {
			return
		}
		if _, err := c.Write(ans); err != nil {
			return
		}
	}
}

// dnsQType returns the record type asked for in DNS query q (for example
// A or AAAA), or 0 if q is too short. It skips the 12-byte header and the
// question name to reach the type field.
func dnsQType(q []byte) uint16 {
	if len(q) < 12 {
		return 0
	}
	off := 12
	for off < len(q) {
		l := int(q[off])
		if l == 0 {
			off++
			break
		}
		if l >= 0xc0 {
			off += 2
			break
		}
		off += 1 + l
	}
	if off+2 > len(q) {
		return 0
	}
	return binary.BigEndian.Uint16(q[off : off+2])
}

// dnsNoData turns query q into an empty successful answer: the name exists
// but has no records of that type. It is used for AAAA (IPv6) questions
// while the overlay has no IPv6, so apps fall back to IPv4 at once instead
// of waiting.
func dnsNoData(q []byte) []byte {
	if len(q) < 12 {
		return nil
	}
	out := append([]byte(nil), q...)
	flags := binary.BigEndian.Uint16(q[2:4])
	flags |= 0x8000
	flags &= 0xfff0
	binary.BigEndian.PutUint16(out[2:4], flags)
	binary.BigEndian.PutUint16(out[6:8], 0)
	binary.BigEndian.PutUint16(out[8:10], 0)
	binary.BigEndian.PutUint16(out[10:12], 0)
	return out
}

// dnsFail turns query q into a SERVFAIL answer (error code 2, "server
// failure"), so the app gives up or tries another server quickly.
func dnsFail(q []byte) []byte {
	if len(q) < 12 {
		return nil
	}
	out := append([]byte(nil), q...)
	flags := binary.BigEndian.Uint16(q[2:4])
	flags |= 0x8000
	flags = (flags & 0xfff0) | 2
	binary.BigEndian.PutUint16(out[2:4], flags)
	return out
}
