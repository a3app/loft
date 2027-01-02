// Package proxyin connects authenticated Xray accounts to the Loft switch.
// Xray chooses a private outbound by inbound user.
// The node accepts only single-purpose random local credentials. Clients
// never supply the member, VLAN, source IP or the bridge password.
package proxyin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/a3app/loft/internal/memberlink"
	"github.com/a3app/loft/internal/transport"
	"github.com/a3app/loft/internal/trojan"
)

const Address = "127.0.0.1:18094"

func File(proto string) string { return "inbound-" + proto + ".json" }

type Account struct{ Member, Protocol, KeyHash string }
type Accounts map[string]Account
type lease struct {
	session *transport.ProxySession
	users   int
	last    time.Time
	account Account
}
type grant struct {
	key     string
	account Account
}
type Bridge struct {
	overlay  *transport.Overlay
	dial     transport.PeerDial
	mu       sync.Mutex
	accounts Accounts
	live     map[string]*lease
	slots    chan struct{}
	tunnels  map[net.Conn]grant
}

func New(o *transport.Overlay, dial transport.PeerDial) *Bridge {
	return &Bridge{overlay: o, dial: dial, live: map[string]*lease{}, tunnels: make(map[net.Conn]grant), slots: make(chan struct{}, 2048)}
}

// Fail closed per protocol. A damaged table must not revoke healthy
// accounts from a different unit.
func read(dir string) (Accounts, error) {
	accounts := Accounts{}
	var result error
	for _, proto := range []string{"vless", "trojan", "ss"} {
		entries, e := readTable(filepath.Join(dir, File(proto)), proto)
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil {
			result = errors.Join(result, e)
			continue
		}
		for k, a := range entries {
			if _, duplicate := accounts[k]; duplicate {
				return nil, errors.New("duplicate local proxy credential")
			}
			accounts[k] = a
		}
	}
	return accounts, result
}

func readTable(file, proto string) (Accounts, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var entries Accounts
	if json.Unmarshal(data, &entries) != nil || entries == nil {
		return nil, fmt.Errorf("invalid %s account table", proto)
	}
	for k, a := range entries {
		if len(k) != 56 || a.Member == "" || a.Protocol != proto {
			return nil, fmt.Errorf("invalid %s account", proto)
		}
	}
	return entries, nil
}

func (b *Bridge) refresh(accounts Accounts, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.accounts = accounts
	for c, g := range b.tunnels {
		if accounts[g.key] != g.account {
			delete(b.tunnels, c)
			c.Close()
		}
	}
	for k, l := range b.live {
		if accounts[k] != l.account || (l.users == 0 && now.Sub(l.last) > 30*time.Second) {
			delete(b.live, k)
			l.session.Close()
		}
	}
}
func (b *Bridge) acquire(key string) *lease {
	b.mu.Lock()
	defer b.mu.Unlock()
	account, ok := b.accounts[key]
	if !ok {
		return nil
	}
	l := b.live[key]
	if l != nil {
		select {
		case <-l.session.Done():
			l.session.Close()
			delete(b.live, key)
			l = nil
		default:
		}
	}
	if l == nil {
		sess, err := b.overlay.AdmitProxy(account.Member, account.Protocol, account.KeyHash)
		if err != nil {
			return nil
		}
		l = &lease{account: account, session: sess}
		b.live[key] = l
	}
	l.users++
	return l
}
func (b *Bridge) release(l *lease) { b.mu.Lock(); l.users--; l.last = time.Now(); b.mu.Unlock() }

// Watch reloads atomically replaced tables. Removing a credential closes
// existing flows even if the owning Xray unit could not be restarted.
func (b *Bridge) Watch(ctx context.Context, dir string) {
	var ln net.Listener
	defer func() {
		if ln != nil {
			ln.Close()
		}
		b.refresh(nil, time.Now())
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var prev string
	for {
		accounts, err := read(dir)
		b.refresh(accounts, time.Now())
		if len(accounts) > 0 && ln == nil {
			var listenErr error
			ln, listenErr = net.Listen("tcp4", Address)
			err = errors.Join(err, listenErr)
			if listenErr == nil {
				go b.Serve(ln)
			}
		} else if len(accounts) == 0 && ln != nil {
			ln.Close()
			ln = nil
		}
		if err == nil {
			prev = ""
		} else if err.Error() != prev {
			prev = err.Error()
			log.Printf("protocol bridge: %s", prev)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func (b *Bridge) Serve(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		select {
		case b.slots <- struct{}{}:
			go func() { defer func() { <-b.slots }(); b.handle(c) }()
		default:
			c.Close()
		}
	}
}
func (b *Bridge) handle(c net.Conn) {
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(8 * time.Second))
	key, target, udp, err := trojan.ReadLocalRequest(c)
	if err != nil {
		return
	}
	c.SetReadDeadline(time.Time{})
	// Register the lifetime before authenticating. Profile withdrawal
	// closes even an idle member connection. A carrier never acquires
	// the synthetic per-protocol lease used by ordinary proxy traffic.
	if !udp && target == memberlink.Target {
		b.mu.Lock()
		account, ok := b.accounts[key]
		if ok {
			b.tunnels[c] = grant{key, account}
		}
		b.mu.Unlock()
		if !ok {
			return
		}
		defer func() { b.mu.Lock(); delete(b.tunnels, c); b.mu.Unlock() }()
		b.overlay.ServeMemberStream(c, account.Member, account.Protocol, account.KeyHash)
		return
	}
	l := b.acquire(key)
	if l == nil {
		return
	}
	defer b.release(l)
	s := l.session
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-s.Done():
			c.Close()
		case <-done:
		}
	}()
	if udp {
		b.packets(s, c)
		return
	}
	dst, err := s.OpenProxy("tcp", target, b.dial)
	if err == nil {
		s.Relay(c, dst)
	}
}
func (b *Bridge) packets(s *transport.ProxySession, c net.Conn) {
	// A single UDP association may contain several destinations. Bind every
	// reply to its own address and check each new flow against the source ACL.
	flows := map[string]net.Conn{}
	defer func() {
		for _, f := range flows {
			f.Close()
		}
	}()
	var out sync.Mutex
	reply := func(f net.Conn, a net.Addr) {
		buf := make([]byte, 65535)
		for {
			n, err := f.Read(buf)
			if err != nil || s.Account(n, false) != nil {
				return
			}
			out.Lock()
			c.SetWriteDeadline(time.Now().Add(8 * time.Second))
			err = trojan.WritePacket(c, a, buf[:n])
			out.Unlock()
			if err != nil {
				return
			}
		}
	}
	for {
		c.SetReadDeadline(time.Now().Add(time.Minute))
		a, p, err := trojan.ReadPacket(c)
		if err != nil || s.Account(len(p), true) != nil {
			return
		}
		target := a.String()
		f := flows[target]
		if f == nil {
			if len(flows) >= 64 {
				return
			}
			f, err = s.OpenProxy("udp", target, b.dial)
			if err != nil {
				continue
			}
			flows[target] = f
			go reply(f, a)
		}
		f.SetWriteDeadline(time.Now().Add(8 * time.Second))
		if _, err = f.Write(p); err != nil {
			f.Close()
			delete(flows, target)
		}
	}
}
