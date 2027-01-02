package transport

// Live reload of network.conf and members.keys (SIGHUP).

import (
	"reflect"

	"github.com/a3app/loft/internal/netconf"
)

// Reload switches the overlay to n without dropping the members it does
// not concern. What a session learnt at Hello (address, gateway, MTU, DNS,
// routes, peers, VLANs, policy, timers) is stamped once, so a change there
// closes every session and clients reconnect with the new values; a change
// to one member closes only that member's sessions. Rules are enforced by
// the node on every packet, but with p2p on they also travel to clients, so
// then a rule change reconnects everyone too. It returns how many sessions
// it closed.
func (o *Overlay) Reload(n *netconf.Network) int {
	if o == nil || n == nil {
		return 0
	}
	o.gate.Lock()
	old := o.N()
	all := old == nil || networkWide(old, n)
	// Proxy associations can carry many datagrams on an already open flow.
	// Re-evaluate them after a policy change even with P2P disabled.
	resetProxies := all || old.ACLDefault != n.ACLDefault || !reflect.DeepEqual(old.Rules, n.Rules)
	// A newly reserved static IP can also belong to a previously
	// unrelated port's dynamic lease (including a secondary VLAN).
	reserved := make(map[string]string)
	for _, m := range n.Members {
		if m.IP != "" {
			reserved[m.IP] = m.ID
		}
	}
	var drop []*ovPeer
	o.mu.Lock()
	for ip, p := range o.tab {
		if owner, ok := reserved[ip]; ok && (owner != p.member || p.root != nil) {
			if p.root != nil {
				p = p.root
			}
			if o.removeLocked(p) {
				drop = append(drop, p)
			}
		}
	}
	for _, p := range o.tab {
		_, sstp := p.l3.(*SSTPPort)
		if p.root == nil && (all || ((sstp || p.proxy != nil) && resetProxies) || memberChanged(old, n, p.member)) {
			if o.removeLocked(p) {
				drop = append(drop, p)
			}
		}
	}
	o.cur.Store(n)
	o.mu.Unlock()
	if o.Reg != nil {
		for _, p := range drop {
			o.releasePeer(p)
		}
		o.Reg.SetNetwork(n)
	}
	if old != nil && !reflect.DeepEqual(old.DNSUpstream(), n.DNSUpstream()) {
		o.dns.Store(newDNSResolver(n.DNSUpstream()))
	}
	o.gate.Unlock()
	for _, p := range drop {
		if p.sess != nil {
			p.sess.Close()
		}
		if link, ok := p.l3.(*SSTPPort); ok {
			link.Close()
		}
		if link, ok := p.l3.(*l3Sess); ok {
			link.mu.Lock()
			c := link.conn
			link.mu.Unlock()
			if c != nil {
				c.Close()
			}
		}
	}
	return len(drop)
}

// networkWide reports a change that sessions learnt at Hello.
func networkWide(a, b *netconf.Network) bool {
	if a.ID != b.ID || a.CIDR != b.CIDR || a.Gateway != b.Gateway || a.MTU != b.MTU || a.Peers != b.Peers ||
		a.PoolFrom != b.PoolFrom || a.PoolTo != b.PoolTo || a.Enabled != b.Enabled || a.P2PEnabled() != b.P2PEnabled() {
		return true
	}
	if !reflect.DeepEqual(a.DNSServers(), b.DNSServers()) || !reflect.DeepEqual(a.Routes, b.Routes) ||
		!reflect.DeepEqual(a.VLANs, b.VLANs) || !reflect.DeepEqual(a.Session, b.Session) {
		return true
	}
	return b.P2PEnabled() && !reflect.DeepEqual(a.Rules, b.Rules)
}

// memberChanged is true when member id was removed, disabled, or edited
// (key, address, VLAN, devices, tags, timers). An unbound session ("") of a
// shared-token node is kept.
func memberChanged(a, b *netconf.Network, id string) bool {
	if id == "" {
		return false
	}
	x, y := a.MemberByID(id), b.MemberByID(id)
	if x == nil || y == nil {
		return true
	}
	return !reflect.DeepEqual(*x, *y)
}
