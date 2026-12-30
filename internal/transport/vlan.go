package transport

import (
	"encoding/binary"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/a3app/loft/internal/mux"
	"github.com/a3app/loft/internal/wire"
)

// PortView is an immutable snapshot of the addresses learned by one client.
// The host keeps one TUN address. The node selects a leased source IP on
// the destination segment, and replies are mapped back at the client edge.
type PortView struct {
	primary netip.Addr
	aliases map[netip.Addr]bool
	subnets []netip.Prefix
	tagged  []wire.VLANAddress
	udp     bool
}

func portView(st wire.Status) PortView {
	var v PortView
	v.primary, _ = netip.ParseAddr(st.IP)
	if !v.primary.Is4() {
		return v
	}
	v.udp = st.Caps.Has(wire.CapMultiVLAN)
	if st.OverlayPrefix >= 16 && st.OverlayPrefix <= 32 {
		v.subnets = append(v.subnets, netip.PrefixFrom(v.primary, int(st.OverlayPrefix)).Masked())
	}
	if st.NoNative {
		v.tagged = append(v.tagged, wire.VLANAddress{IP: st.IP, VLAN: st.VLAN, Prefix: st.OverlayPrefix, Gateway: st.Gateway})
	}
	if len(st.ExtraVLANs) > 0 {
		v.aliases = make(map[netip.Addr]bool, len(st.ExtraVLANs))
	}
	for _, a := range st.ExtraVLANs {
		ip, err := netip.ParseAddr(a.IP)
		if err != nil || !ip.Is4() || a.Prefix < 16 || a.Prefix > 32 {
			continue
		}
		v.aliases[ip] = true
		v.tagged = append(v.tagged, a)
		subnet := netip.PrefixFrom(ip, int(a.Prefix)).Masked()
		if !slices.Contains(v.subnets, subnet) {
			v.subnets = append(v.subnets, subnet)
		}
	}
	return v
}

// OverlayPort returns the current view. Reconnect replaces, never merges.
func OverlayPort() PortView {
	visMu.Lock()
	defer visMu.Unlock()
	return visPort
}

func (v PortView) Tagged() []wire.VLANAddress { return slices.Clone(v.tagged) }

func (v PortView) Routes() []string {
	if len(v.tagged) == 0 {
		return nil
	}
	var routes []string
	for _, prefix := range v.subnets {
		routes = append(routes, prefix.String())
	}
	return routes
}

// TaggedGateway includes the DNS/ICMP endpoint of every tagged segment.
func (v PortView) TaggedGateway(ip net.IP) bool {
	for _, a := range v.tagged {
		if a.Gateway != "" && ip.Equal(net.ParseIP(a.Gateway)) {
			return true
		}
	}
	return false
}

func (v PortView) Alias(ip net.IP) bool {
	if len(v.aliases) == 0 {
		return false
	}
	a, ok := netip.AddrFromSlice(ip.To4())
	return ok && v.aliases[a]
}

func (v PortView) HasSubnets() bool { return len(v.subnets) > 0 }

func (v PortView) Contains(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip.To4())
	if !ok {
		return false
	}
	for _, prefix := range v.subnets {
		if prefix.Contains(a) {
			return true
		}
	}
	return false
}

// LocalPacket restores the single TUN address, including the transport
// pseudo-header checksum. The packet stays untouched on ordinary ports.
func (v PortView) LocalPacket(pkt []byte) []byte {
	if len(pkt) >= 20 && pkt[0]>>4 == 4 && v.Alias(pkt[16:20]) {
		return rewriteIPv4Address(pkt, v.primary.AsSlice(), 16)
	}
	return pkt
}

// OverlayUDP preserves both UDP ports on a mux (ordinary internet Dgrams
// carry only the remote endpoint). It is never sent to an internet socket.
const OverlayUDP = "loft.udp:0"

func (v PortView) SwitchUDP(ip net.IP) bool { return v.udp && v.Contains(ip) }

func (v PortView) Owns(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip.To4())
	return ok && (a == v.primary || v.aliases[a])
}

// ValidOverlayUDP accepts only complete unfragmented IPv4 UDP packets.
// Do not let a different transport or hidden payload ride this channel.
func ValidOverlayUDP(p []byte) bool {
	return len(p) >= 28 && p[0] == 0x45 && p[9] == 17 && binary.BigEndian.Uint16(p[6:8])&0x3fff == 0 &&
		int(binary.BigEndian.Uint16(p[2:4])) == len(p) && int(binary.BigEndian.Uint16(p[24:26])) == len(p)-20 &&
		binary.BigEndian.Uint16(p[20:22]) != 0 && binary.BigEndian.Uint16(p[22:24]) != 0
}

func (o *Overlay) deliverUDP(from *mux.Session, b []byte) {
	if o == nil || !ValidOverlayUDP(b) {
		return
	}
	ip := net.IP(b[16:20])
	o.mu.Lock()
	dst := o.tab[ip.String()]
	src := o.sourceFor(o.byS[from], dst, "")
	o.mu.Unlock()
	if src == nil || !src.rawUDP || dst == nil || dst.sess == from {
		return
	}
	p := o.packet(src, ip, dst, "udp", strconv.Itoa(int(binary.BigEndian.Uint16(b[22:24]))), false)
	p.Sport = int(binary.BigEndian.Uint16(b[20:22]))
	if !o.N().Allow(p) {
		return
	}
	l3Emit(dst, rewriteIPv4Src(b, net.ParseIP(src.ip)))
}

// TaggedStatus is a compact status token for desktop helpers and gomobile.
func (v PortView) TaggedStatus() string {
	parts := make([]string, 0, len(v.tagged))
	for _, a := range v.tagged {
		parts = append(parts, strconv.Itoa(int(a.VLAN))+"@"+a.IP+"/"+strconv.Itoa(int(a.Prefix)))
	}
	return strings.Join(parts, ",")
}

// PrimaryPrefix returns the assigned mask only for this exact session IP.
func (v PortView) PrimaryPrefix(ip string) int {
	if len(v.subnets) > 0 && ip == v.primary.String() {
		return v.subnets[0].Bits()
	}
	return 0
}
