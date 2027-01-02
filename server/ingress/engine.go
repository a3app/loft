// Package ingress publishes selected services through authenticated loft sessions.
package ingress

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/a3app/loft/internal/forward"
	"github.com/a3app/loft/internal/transport"
	"golang.org/x/time/rate"
)

type route struct {
	forward.Rule
	panel, local               string
	panelPort                  int
	cert                       *tls.Certificate
	ctx                        context.Context
	stop                       context.CancelFunc
	active, count, bytes, seen atomic.Int64
	speed                      *rate.Limiter
}
type socket struct {
	ip    string
	port  int
	proto string
}
type endpoint struct {
	socket
	host string
}
type listener struct {
	io.Closer
	mode string
}
type Engine struct {
	overlay *transport.Overlay
	port    int
	mu      sync.RWMutex
	routes  map[endpoint]*route
	sockets map[socket]listener
	errors  map[string]string
	// Dial is replaced in tests: a production node never dials a host from a request.
	dial  func(context.Context, forward.Rule, string, int) (net.Conn, error)
	slots chan struct{}
	l3    packetSwitch
}

func New(o *transport.Overlay, port int) *Engine {
	e := &Engine{overlay: o, port: port, sockets: map[socket]listener{}, slots: make(chan struct{}, 4096)}
	e.dial = e.open
	if o != nil {
		o.GatewayReply = e.reply
		o.DialPeer = e.DialPeer
	}
	return e
}

func (e *Engine) Close() { _ = e.Apply(forward.Config{}) }

// Watch follows atomic helper writes. Reloading rules doesn't disconnect unrelated members.
func (e *Engine) Watch(ctx context.Context, path, status string) {
	var prev os.FileInfo
	var nextStatus time.Time
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	defer e.Close()
	for {
		fi, err := os.Stat(path)
		switch {
		case err != nil:
			if prev != nil {
				e.Close()
				prev = nil
				nextStatus = time.Time{}
				_ = os.Remove(status)
			}
		case prev == nil || !os.SameFile(prev, fi) || !prev.ModTime().Equal(fi.ModTime()):
			b, readErr := os.ReadFile(path)
			var c forward.Config
			err = readErr
			if err == nil {
				err = json.Unmarshal(b, &c)
			}
			if err == nil {
				err = e.Apply(c)
			}
			if err != nil {
				log.Printf("forward: %v", err)
				e.Close()
			}
			// Retry a permissions race with the helper's chown on the next tick.
			if readErr == nil {
				prev = fi
			} else {
				prev = nil
			}
			nextStatus = time.Now()
		}
		if !nextStatus.IsZero() && !time.Now().Before(nextStatus) {
			stats := e.Status()
			if len(stats) == 0 {
				_ = os.Remove(status)
				nextStatus = time.Time{}
			} else {
				if err := writeStatus(status, stats); err != nil {
					log.Printf("forward status: %v", err)
				}
				nextStatus = time.Now().Add(4 * time.Second)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func writeStatus(path string, stats map[string]forward.Status) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".forward-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(stats)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (e *Engine) Status() map[string]forward.Status {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := map[string]forward.Status{}
	for _, r := range e.routes {
		if _, ok := out[r.ID]; ok {
			continue
		}
		s := forward.Status{Paused: !r.Active(time.Now()), Active: r.active.Load(), Count: r.count.Load(), Bytes: r.bytes.Load(), Seen: r.seen.Load(), Error: e.errors[r.ID]}
		if e.overlay != nil && s.Error == "" {
			m, _, err := forward.Target(e.overlay.N(), r.Rule)
			if err == nil {
				var p *transport.ForwardPeer
				p, err = e.overlay.ForwardDevice(m, r.Device)
				if err == nil && r.Kind == "ip" && !p.L3() {
					err = errors.New("L3 session required")
				}
			}
			if errors.Is(err, transport.ErrDeviceOffline) {
				s.Waiting = true
			} else if err != nil {
				s.Error = err.Error()
			}
		}
		out[r.ID] = s
	}
	for id, msg := range e.errors {
		if _, ok := out[id]; !ok {
			out[id] = forward.Status{Error: msg}
		}
	}
	return out
}

func (e *Engine) Apply(c forward.Config) error {
	if c.PanelPort < 0 || c.PanelPort > 65535 {
		return errors.New("invalid panel HTTPS port")
	}
	if err := forward.Validate(c.Rules, c.Panel); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	next := map[endpoint]*route{}
	want := map[socket]string{}
	old := map[string]*route{}
	for _, r := range e.routes {
		old[r.ID] = r
	}
	e.errors = map[string]string{}
	for _, v := range c.Rules {
		if !v.On {
			continue
		}
		var cert *tls.Certificate
		if v.Kind == "https" {
			pair, err := c.Pairs[v.Cert].Certificate(v.Domain)
			if err != nil {
				e.errors[v.ID] = err.Error()
				continue
			}
			cert = &pair
		}
		r := old[v.ID]
		if r != nil && r.panel == c.Panel && r.panelPort == c.PanelPort && r.local == c.Local && reflect.DeepEqual(r.Rule, v) && r.ctx.Err() == nil &&
			(cert == nil || reflect.DeepEqual(cert.Certificate, r.cert.Certificate)) {
			delete(old, v.ID)
		} else {
			r = &route{Rule: v, panel: c.Panel, panelPort: c.PanelPort, local: c.Local, cert: cert}
			r.ctx, r.stop = context.WithCancel(context.Background())
			if v.Mbps > 0 {
				r.speed = rate.NewLimiter(rate.Limit(v.Mbps*125000), 128<<10)
			}
		}
		add := func(proto string, p int, mode, name string) {
			s := socket{v.Bind, p, proto}
			next[endpoint{s, name}] = r
			if proto != "ip" && p == e.port {
				if mode != "tls" {
					e.errors[v.ID] = "node port is reserved"
				}
				return
			}
			if proto == "tcp" && p == 80 {
				want[socket{"127.0.0.1", 18092, "bridge"}] = "http"
				return
			}
			want[s] = mode
		}
		if v.Redirect {
			add("tcp", 80, "http", v.Domain)
		}
		if v.Kind == "ip" {
			add("ip", v.Protocol, "ip", "")
			continue
		}
		for p := v.From; p <= v.End(); p++ {
			if v.Kind != "udp" {
				mode := "raw"
				if v.Kind == "http" {
					mode = "http"
				} else if v.Named() {
					mode = "tls"
				}
				add("tcp", p, mode, v.Domain)
			}
			if v.Kind == "udp" || v.Kind == "both" {
				add("udp", p, "udp", "")
			}
		}
	}
	for _, r := range old {
		r.stop()
	}
	for s, l := range e.sockets {
		if want[s] != l.mode {
			l.Close()
			delete(e.sockets, s)
		}
	}
	e.routes = next
	for s, mode := range want {
		if _, ok := e.sockets[s]; ok {
			continue
		}
		l, err := e.listen(s, mode)
		if err == nil {
			e.sockets[s] = listener{l, mode}
			continue
		}
		for k, r := range next {
			if k.socket == s || s.proto == "bridge" && k.port == 80 {
				e.errors[r.ID] = err.Error()
			}
		}
	}
	for _, r := range next {
		if e.errors[r.ID] != "" {
			r.stop()
		}
	}
	return nil
}
func (e *Engine) listen(s socket, mode string) (io.Closer, error) {
	addr := net.JoinHostPort(s.ip, strconv.Itoa(s.port))
	if mode == "udp" || mode == "ip" {
		return e.packetListener(s)
	}
	l, err := net.Listen("tcp4", addr)
	if err != nil {
		return nil, err
	}
	if mode == "http" {
		srv := httpServer(e.httpHandler(s, nil))
		go srv.Serve(l)
	} else {
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				select {
				case e.slots <- struct{}{}:
				default:
					c.Close()
					continue
				}
				go func() {
					defer func() { <-e.slots }()
					var host string
					if mode == "tls" {
						conn, name, err := transport.PeekSNI(c)
						if err != nil || name == "" {
							c.Close()
							return
						}
						c, host = conn, name
					}
					if !e.accept(c, s, host) {
						c.Close()
					}
				}()
			}
		}()
	}
	return l, nil
}
func (e *Engine) lookup(k endpoint) *route {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.routes[k]
}
func (e *Engine) TLS(c net.Conn, name string) bool {
	a, ok := c.LocalAddr().(*net.TCPAddr)
	if !ok || name == "" {
		return false
	}
	return e.accept(c, socket{a.IP.String(), a.Port, "tcp"}, name)
}
func client(a net.Addr) netip.Addr {
	h, _, err := net.SplitHostPort(a.String())
	if err != nil {
		h = a.String()
	}
	ip, _ := netip.ParseAddr(h)
	return ip.Unmap()
}
func (r *route) admit(ip netip.Addr) bool {
	if r.ctx.Err() != nil || !r.Active(time.Now()) || !r.Allows(ip) {
		return false
	}
	maxConn := int64(r.Limit)
	if maxConn == 0 {
		maxConn = 512
	}
	if r.active.Add(1) > maxConn {
		r.active.Add(-1)
		return false
	}
	r.count.Add(1)
	r.seen.Store(time.Now().Unix())
	if r.Log {
		log.Printf("forward: rule=%s source=%s", r.ID, ip)
	}
	return true
}
func (e *Engine) accept(c net.Conn, s socket, name string) bool {
	r := e.lookup(endpoint{s, name})
	if r == nil {
		return false
	}
	if r.Kind == "https" {
		if r.ctx.Err() != nil || !r.Active(time.Now()) || !r.Allows(client(c.RemoteAddr())) {
			c.Close()
			return true
		}
		tlsConn := tls.Server(c, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{*r.cert}})
		srv := httpServer(e.httpHandler(s, r))
		go srv.Serve(&single{Conn: tlsConn})
		return true
	}
	if !r.admit(client(c.RemoteAddr())) {
		c.Close()
		return true
	}
	go func() {
		defer r.active.Add(-1)
		defer c.Close()
		dst, err := e.connect(r.ctx, r, "tcp", s.port)
		if err != nil {
			return
		}
		defer dst.Close()
		go func() { io.Copy(dst, c); dst.Close() }()
		io.Copy(c, dst)
	}()
	return true
}

type single struct{ net.Conn }

func (s *single) Accept() (net.Conn, error) {
	if s.Conn == nil {
		return nil, io.EOF
	}
	c := s.Conn
	s.Conn = nil
	return c, nil
}
func (s *single) Close() error   { return nil }
func (s *single) Addr() net.Addr { return s.Conn.LocalAddr() }

func (e *Engine) connect(ctx context.Context, r *route, proto string, p int) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	c, err := e.dial(ctx, r.Rule, proto, r.To+p-r.From)
	if err != nil {
		return nil, err
	}
	w := &counted{Conn: c, r: r}
	w.stop = context.AfterFunc(r.ctx, func() { c.Close() })
	return w, nil
}

type counted struct {
	net.Conn
	r    *route
	stop func() bool
}

func (c *counted) Close() error { c.stop(); return c.Conn.Close() }
func (c *counted) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if n > 0 && !c.r.charge(n) {
		return 0, net.ErrClosed
	}
	return n, err
}
func (c *counted) Write(b []byte) (int, error) {
	if !c.r.charge(len(b)) {
		return 0, net.ErrClosed
	}
	return c.Conn.Write(b)
}
func (r *route) charge(n int) bool {
	if !r.Active(time.Now()) || r.ctx.Err() != nil {
		return false
	}
	if r.speed != nil {
		for left := n; left > 0; {
			k := min(left, r.speed.Burst())
			if r.speed.WaitN(r.ctx, k) != nil {
				return false
			}
			left -= k
		}
	}
	r.bytes.Add(int64(n))
	return true
}
