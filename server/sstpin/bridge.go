// Package sstpin bridges a private Accel-PPP network namespace to Loft.
// The TLS stream and the IP link use separate local sockets. Only a
// privileged peer can assert an authenticated PPP account.
package sstpin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/a3app/loft/internal/transport"
)

const (
	Port   = "4435"
	Socket = "sstp.sock"
	Front  = "/run/loft-sstp/in.sock"
	File   = "inbound-sstp.json"
)

type Account struct{ Member, KeyHash string }
type Accounts map[string]Account

type Bridge struct {
	Overlay                  *transport.Overlay
	Dir, Etc, Front, Address string
	mu                       sync.Mutex
	accounts                 Accounts
	active                   map[string]context.CancelFunc
	slots                    chan struct{}
}

func (b *Bridge) Watch(ctx context.Context) {
	if b.Front == "" {
		b.Front = Front
	}
	if b.Address == "" {
		b.Address = ":" + Port
	}
	b.slots = make(chan struct{}, 512)
	b.active = make(map[string]context.CancelFunc)
	var public net.Listener
	var local *net.UnixListener
	defer func() {
		if public != nil {
			public.Close()
		}
		if local != nil {
			local.Close()
		}
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var last error
	for {
		a := Accounts{}
		data, err := os.ReadFile(filepath.Join(b.Etc, File))
		if err != nil || json.Unmarshal(data, &a) != nil {
			a = nil
		}
		b.mu.Lock()
		for login, cancel := range b.active {
			if a[login] != b.accounts[login] {
				cancel()
			}
		}
		b.accounts = a
		b.mu.Unlock()
		info, err := os.Stat(b.Front)
		if len(a) == 0 || err != nil || info.Mode()&os.ModeSocket == 0 {
			if public != nil {
				public.Close()
				public = nil
			}
		} else {
			if local == nil {
				addr := &net.UnixAddr{Name: filepath.Join(b.Dir, Socket), Net: "unixpacket"}
				if fi, e := os.Lstat(addr.Name); e == nil && fi.Mode()&os.ModeSocket != 0 {
					_ = os.Remove(addr.Name)
				}
				local, err = net.ListenUnix("unixpacket", addr)
				if err == nil {
					go b.accept(ctx, local, b.session)
				}
			}
			if local != nil && public == nil {
				public, err = net.Listen("tcp", b.Address)
				if err == nil {
					go b.accept(ctx, public, b.relay)
				}
			}
			if err != nil && last == nil {
				log.Printf("sstp listener: %v", err)
			}
			last = err
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func (b *Bridge) accept(ctx context.Context, l net.Listener, serve func(context.Context, net.Conn)) {
	for {
		c, e := l.Accept()
		if e != nil {
			return
		}
		select {
		case b.slots <- struct{}{}:
			go func() { defer func() { <-b.slots }(); defer c.Close(); serve(ctx, c) }()
		default:
			c.Close()
		}
	}
}
func (b *Bridge) relay(ctx context.Context, c net.Conn) {
	d, err := net.DialTimeout("unix", b.Front, 3*time.Second)
	if err != nil {
		return
	}
	defer d.Close()
	stop := context.AfterFunc(ctx, func() { d.Close(); c.Close() })
	defer stop()
	src := c.RemoteAddr().(*net.TCPAddr)
	dst := c.LocalAddr().(*net.TCPAddr)
	family := "TCP4"
	if src.IP.To4() == nil {
		family = "TCP6"
	}
	d.SetWriteDeadline(time.Now().Add(3 * time.Second))
	if _, err = fmt.Fprintf(d, "PROXY %s %s %s %d %d\r\n", family, src.IP, dst.IP, src.Port, dst.Port); err != nil {
		return
	}
	d.SetWriteDeadline(time.Time{})
	go func() { io.Copy(d, c); d.Close() }()
	io.Copy(c, d)
}
func (b *Bridge) session(parent context.Context, c net.Conn) {
	if !privileged(c.(*net.UnixConn)) {
		return
	}
	c.SetDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 2048)
	n, e := c.Read(buf)
	if e != nil || n < 1 || n > 96 {
		return
	}
	login := string(buf[:n])
	b.mu.Lock()
	a := b.accounts[login]
	if a.Member == "" || b.active[login] != nil {
		b.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parent)
	b.active[login] = cancel
	b.mu.Unlock()
	defer func() { cancel(); b.mu.Lock(); delete(b.active, login); b.mu.Unlock() }()
	link, e := b.Overlay.AdmitSSTP(ctx, c, a.Member, login, a.KeyHash)
	if e != nil {
		return
	}
	defer link.Close()
	p, ok := link.Peer()
	if !ok {
		return
	}
	reply := append(net.ParseIP(p.IP()).To4(), net.ParseIP(p.Gateway()).To4()...)
	if len(reply) != 8 {
		return
	}
	if _, e = c.Write(reply); e != nil {
		return
	}
	c.SetDeadline(time.Time{})
	link.Ready()
	serve(link, c, buf)
}
