package wire

import (
	"encoding/binary"
	"errors"
	"net"
)

// VLANAddress is an overlay IPv4 binding assigned by the node. Frames
// remain IP packets or mux streams. No client-supplied tag is trusted.
type VLANAddress struct {
	VLAN    uint16 `json:"vlan"`
	IP      string `json:"ip"`
	Prefix  uint8  `json:"prefix"`
	Gateway string `json:"gateway,omitempty"`
}

// Append-only Status extension after OverlayPrefix. VL, flags, u16 count,
// then 11 bytes per address. Older readers stop at the prefix.
func (s Status) appendVLANs(dst []byte) []byte {
	if !s.NoNative && len(s.ExtraVLANs) == 0 {
		return dst
	}
	flags := byte(0)
	if s.NoNative {
		flags = 1
	}
	dst = append(dst, 'V', 'L', flags)
	dst = binary.BigEndian.AppendUint16(dst, uint16(len(s.ExtraVLANs)))
	for _, a := range s.ExtraVLANs {
		dst = binary.BigEndian.AppendUint16(dst, a.VLAN)
		dst = append(dst, a.Prefix)
		var pair [8]byte
		copy(pair[:4], net.ParseIP(a.IP).To4())
		copy(pair[4:], net.ParseIP(a.Gateway).To4())
		dst = append(dst, pair[:]...)
	}
	return dst
}

func (s *Status) decodeVLANs(b []byte) error {
	if len(b) < 2 || b[0] != 'V' || b[1] != 'L' {
		return nil
	}
	if len(b) < 5 {
		return ErrShort
	}
	s.NoNative = b[2]&1 != 0
	count := int(binary.BigEndian.Uint16(b[3:5]))
	b = b[5:]
	if count > 4094 || len(b) < count*11 {
		return ErrShort
	}
	invalid := errors.New("invalid VLAN lease in status")
	if s.NoNative && s.VLAN == 0 {
		return invalid
	}
	ids := map[uint16]bool{s.VLAN: true}
	ips := map[string]bool{s.IP: true}
	for range count {
		a := VLANAddress{VLAN: binary.BigEndian.Uint16(b), Prefix: b[2], IP: net.IP(b[3:7]).String()}
		if a.VLAN == 0 || a.VLAN > 4094 || ids[a.VLAN] || a.Prefix < 16 || a.Prefix > 32 || ips[a.IP] || a.IP == "0.0.0.0" {
			return invalid
		}
		if gw := net.IP(b[7:11]); !gw.IsUnspecified() {
			a.Gateway = gw.String()
		}
		s.ExtraVLANs = append(s.ExtraVLANs, a)
		ids[a.VLAN] = true
		ips[a.IP] = true
		b = b[11:]
	}
	return nil
}

// OwnsAddress includes alias addresses of this port.
func (s *Status) OwnsAddress(ip string) bool {
	if ip == s.IP {
		return true
	}
	for _, a := range s.ExtraVLANs {
		if ip == a.IP {
			return true
		}
	}
	return false
}
