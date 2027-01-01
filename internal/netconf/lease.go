package netconf

// Live overlay leases: sticky member IPs, multi-instance caps, hold-then-GC.
//
// A lease ties one running client install (member id + instance_id) to an
// overlay IP. When the client disconnects, the lease goes offline but the
// IP stays reserved for the lease hold time; a reconnect inside that window
// resumes the same lease (Status code ok_resumed). After the hold the lease
// is garbage-collected and the IP returns to the pool.

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/a3app/loft/internal/wire"
)

// Lease binds one running instance of a subscriber key to an overlay IP.
type Lease struct {
	Extra      []Address
	MemberID   string
	InstanceID string
	IP         string
	Online     bool
	Sticky     bool
	Seen       time.Time
}

// Registry is the live set of overlay leases for one Network.
type Registry struct {
	mu     sync.Mutex
	net    *Network
	leases map[string]*Lease // memberID+"\x00"+instanceID
	byIP   map[string]*Lease
	now    func() time.Time
	// path is the lease file set by Persist ("" = memory only). See
	// lease_store.go for why leases are kept on disk.
	path string
}

// NewRegistry holds leases for n. n must remain valid for the registry lifetime.
func NewRegistry(n *Network) *Registry {
	return &Registry{
		net:    n,
		leases: map[string]*Lease{},
		byIP:   map[string]*Lease{},
		now:    time.Now,
	}
}

// keyOf is memberID + NUL + instanceID, unique per running instance.
func keyOf(memberID, instanceID string) string { return memberID + "\x00" + instanceID }

// newInstanceID is 8 random bytes, hex-encoded, when Admit gets an empty instance.
func newInstanceID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Admit checks the key's policy and returns the overlay IP for this instance.
// Empty instanceID is minted. The same instance reconnects (OKResumed) without a new IP.
func (r *Registry) Admit(memberID, instanceID string) (ip string, inst string, code wire.Code) {
	l, c := r.AdmitPort(memberID, instanceID, true)
	return l.IP, l.InstanceID, c
}

// Address is an additional IP of the same instance. It does not count as
// another session, use another key or get its own lease timer.
type Address struct {
	VLAN int    `json:"vlan"`
	IP   string `json:"ip"`
}

// AdmitPort reserves the complete address set before publishing any of it.
// A legacy client receives only its native address.
func (r *Registry) AdmitPort(memberID, instanceID string, multiVLAN bool) (Lease, wire.Code) {
	return r.AdmitDevice(memberID, instanceID, "", multiVLAN)
}

// AdmitDevice can migrate an offline legacy lease on the first signed
// handshake. An existing verified lease always wins over a client hint.
func (r *Registry) AdmitDevice(memberID, instanceID, legacy string, multiVLAN bool) (Lease, wire.Code) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gc()
	l := Lease{MemberID: memberID, InstanceID: instanceID}
	if !r.net.Enabled {
		return l, wire.NetDisabled
	}
	m := r.net.MemberByID(memberID)
	if m == nil {
		return l, wire.AuthBadKey
	}
	if !m.Authorized {
		return l, wire.AuthNotAuthorized
	}
	if m.PrimaryVLAN() < 0 || m.NoNative && !multiVLAN {
		return l, wire.VLANDenied
	}
	if instanceID == "" {
		l.InstanceID = newInstanceID()
	}
	k := keyOf(memberID, l.InstanceID)
	old := r.leases[k]
	var migrate string
	if old == nil && legacy != "" && legacy != instanceID {
		key := keyOf(memberID, legacy)
		if prev := r.leases[key]; prev != nil && !prev.Online {
			old = prev
			migrate = key
		}
	}
	// Returning after a disconnect consumes a slot too.
	if (old == nil || !old.Online) && len(r.onlineOf(memberID)) >= m.MaxSessions() {
		if !m.Multi {
			return l, wire.AuthAlreadyOnline
		}
		return l, wire.AuthLimit
	}
	code := wire.OK
	if old != nil {
		l = *old
		l.InstanceID = instanceID
		code = wire.OKResumed
	} else {
		var err error
		l.IP, l.Sticky, err = r.pickIP(m)
		if err != nil {
			return l, wire.IPPool
		}
	}
	if multiVLAN && len(m.ExtraVLANs()) != len(l.Extra) {
		used := r.used()
		used[l.IP] = true
		kept := map[int]string{}
		for _, a := range l.Extra {
			kept[a.VLAN] = a.IP
		}
		l.Extra = nil
		for _, id := range m.ExtraVLANs() {
			ip := kept[id]
			if ip == "" {
				var err error
				ip, err = r.net.nextFreeIn(id, used)
				if err != nil {
					return Lease{InstanceID: l.InstanceID}, wire.IPPool
				}
				used[ip] = true
			}
			l.Extra = append(l.Extra, Address{VLAN: id, IP: ip})
		}
	}
	l.Online = true
	l.Seen = r.now()
	changed := old == nil || migrate != "" || !slices.Equal(old.Extra, l.Extra)
	if migrate != "" {
		r.drop(migrate, old)
	}
	r.leases[k] = &l
	r.byIP[l.IP] = &l
	for _, a := range l.Extra {
		r.byIP[a.IP] = &l
	}
	if changed {
		r.save()
	}
	out := l
	if multiVLAN {
		out.Extra = slices.Clone(l.Extra)
	} else {
		out.Extra = nil
	}
	return out, code
}

// drop releases all indexes together, including tagged addresses.
func (r *Registry) drop(k string, l *Lease) {
	delete(r.leases, k)
	if r.byIP[l.IP] == l {
		delete(r.byIP, l.IP)
	}
	for _, a := range l.Extra {
		if r.byIP[a.IP] == l {
			delete(r.byIP, a.IP)
		}
	}
}

// Release marks the instance offline; the IP stays reserved until Hold elapses.
func (r *Registry) Release(memberID, instanceID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if l := r.leases[keyOf(memberID, instanceID)]; l != nil {
		l.Online = false
		l.Seen = r.now()
	}
}

// onlineOf lists currently Online leases for memberID.
func (r *Registry) onlineOf(memberID string) []*Lease {
	var out []*Lease
	for _, l := range r.leases {
		if l.MemberID == memberID && l.Online {
			out = append(out, l)
		}
	}
	return out
}

// pickIP prefers the member sticky IP when not held and still in the
// member's segment, else the next free address in that segment. Other
// members' sticky IPs stay reserved so a pool assign cannot steal them.
func (r *Registry) pickIP(m *Member) (ip string, sticky bool, err error) {
	used := r.used()
	stickyIP := m.StickyIP()
	if stickyIP != "" {
		s := r.net.Seg(m.PrimaryVLAN())
		_, cidr, e := net.ParseCIDR(s.CIDR)
		if e != nil || !cidr.Contains(net.ParseIP(stickyIP)) {
			stickyIP = ""
		}
	}
	if stickyIP != "" {
		holder := r.byIP[stickyIP]
		taken := holder != nil && (holder.Online || r.now().Sub(holder.Seen) < r.hold(m))
		if !taken {
			return stickyIP, true, nil
		}
	}
	ip, err = r.net.nextFreeIn(m.PrimaryVLAN(), used)
	return ip, false, err
}

// used is IPs still reserved: segment gateways, every member sticky IP,
// online leases, and offline leases inside Hold. Sticky addresses stay
// reserved even when that member is offline, so nextFreeIn cannot assign
// one member's reserved address to another.
func (r *Registry) used() map[string]bool {
	u := map[string]bool{}
	for _, gw := range r.net.Gateways() {
		u[gw] = true
	}
	if r.net != nil {
		for i := range r.net.Members {
			if ip := r.net.Members[i].StickyIP(); ip != "" {
				u[ip] = true
			}
		}
	}
	// Admit runs GC first, including member-specific hold intervals.
	for ip := range r.byIP {
		u[ip] = true
	}
	return u
}

// hold is DefaultSession merged with network then member LeaseHold.
func (r *Registry) hold(m *Member) time.Duration {
	return DefaultSession().Merge(r.net.Session).Merge(m.Session).Hold()
}

// gc drops offline leases whose Hold has elapsed and frees their IPs.
func (r *Registry) gc() {
	now := r.now()
	dropped := false
	defer func() {
		// Write only when something was dropped: gc runs on every Admit.
		if dropped {
			r.save()
		}
	}()
	for k, l := range r.leases {
		m := r.net.MemberByID(l.MemberID)
		h := DefaultSession().Merge(r.net.Session).Hold()
		if m != nil {
			h = r.hold(m)
		}
		if !l.Online && now.Sub(l.Seen) >= h {
			r.drop(k, l)
			dropped = true
		}
	}
}

// AllocateIP is nextFree with an optional used set (gateways are always reserved).
func (n *Network) AllocateIP(used map[string]bool) (string, error) {
	return n.AllocateIPIn(0, used)
}

// AllocateIPIn is AllocateIP for a segment (0 = default overlay).
func (n *Network) AllocateIPIn(vlan int, used map[string]bool) (string, error) {
	if used == nil {
		used = map[string]bool{}
	}
	return n.nextFreeIn(vlan, used)
}

// nextFree is nextFreeIn for the default overlay.
func (n *Network) nextFree(used map[string]bool) (string, error) {
	return n.nextFreeIn(0, used)
}

// nextFreeIn scans the segment CIDR from network+1 (or PoolFrom) through PoolTo.
func (n *Network) nextFreeIn(vlan int, used map[string]bool) (string, error) {
	if used == nil {
		used = map[string]bool{}
	}
	for _, gw := range n.Gateways() {
		used[gw] = true
	}
	s := n.Seg(vlan)
	ip, ipnet, err := parseCIDR4(s.CIDR)
	if err != nil {
		return "", err
	}
	ones, bits := ipnet.Mask.Size()
	if bits-ones > 16 {
		return "", errWide
	}
	from, to, err := poolBounds(s.PoolFrom, s.PoolTo, ipnet)
	if err != nil {
		return "", err
	}
	cur := ip.Mask(ipnet.Mask)
	inc(cur)
	if from != nil && bytes.Compare(cur, from) < 0 {
		cur = append(net.IP(nil), from...)
	}
	for ipnet.Contains(cur) {
		if to != nil && bytes.Compare(cur, to) > 0 {
			break
		}
		addr := cur.String()
		if !used[addr] && !isBroadcast(cur, ipnet) {
			return addr, nil
		}
		inc(cur)
	}
	return "", errPool
}

// SetNetwork checks each reservation against its own segment, not just
// the union of all subnets. New tags are allocated at the next admission.
func (r *Registry) SetNetwork(n *Network) {
	r.mu.Lock()
	defer r.mu.Unlock()
	old := r.net
	r.net = n
	for k, l := range r.leases {
		m := n.MemberByID(l.MemberID)
		before := old.MemberByID(l.MemberID)
		if m == nil || before == nil || before.IP != m.IP || !m.Authorized || !r.validAddress(m.PrimaryVLAN(), l.IP, m.ID, true) {
			r.drop(k, l)
			continue
		}
		l.Extra = slices.DeleteFunc(l.Extra, func(a Address) bool {
			if slices.Contains(m.ExtraVLANs(), a.VLAN) && r.validAddress(a.VLAN, a.IP, m.ID, false) {
				return false
			}
			delete(r.byIP, a.IP)
			return true
		})
	}
	r.save()
}

func (r *Registry) validAddress(id int, ip, member string, primary bool) bool {
	if id < 0 || r.net.IsGateway(ip) {
		return false
	}
	_, network, err := net.ParseCIDR(r.net.Seg(id).CIDR)
	addr := net.ParseIP(ip).To4()
	if err != nil || addr == nil || !network.Contains(addr) || addr.Equal(network.IP) || isBroadcast(addr, network) {
		return false
	}
	for _, m := range r.net.Members {
		if m.IP == ip && (m.ID != member || !primary) {
			return false
		}
	}
	return true
}

// AllocateAnonymous reserves an address until the shared-token session
// disconnects. Named leases and their tags must skip it too.
func (r *Registry) AllocateAnonymous() (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gc()
	ip, err := r.net.nextFreeIn(0, r.used())
	if err == nil {
		r.byIP[ip] = &Lease{IP: ip, Online: true}
	}
	return ip, err
}

func (r *Registry) ReleaseAnonymous(ip string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if l := r.byIP[ip]; l != nil && l.MemberID == "" {
		delete(r.byIP, ip)
	}
}
