package netconf

import (
	"fmt"
	"slices"
)

// PrimaryVLAN is the session's control address and default egress. With
// no native network the lowest permitted tag is primary, never VLAN 0.
// A port with no memberships is disconnected and cannot get a lease.
func (m Member) PrimaryVLAN() int {
	if m.NoNative {
		if len(m.Tagged) == 0 {
			return -1
		}
		return m.Tagged[0]
	}
	return m.VLAN
}

func (m Member) ExtraVLANs() []int {
	if m.NoNative && len(m.Tagged) > 0 {
		return m.Tagged[1:]
	}
	return m.Tagged
}

func (n *Network) validateMemberships() error {
	vlans := make(map[int]bool, len(n.VLANs))
	for _, v := range n.VLANs {
		if v.ID < 1 || v.ID > 4094 || vlans[v.ID] {
			return fmt.Errorf("duplicate or invalid vlan %d", v.ID)
		}
		vlans[v.ID] = true
	}
	for i := range n.Members {
		m := &n.Members[i]
		// Legacy networks can use a numeric group without declaring
		// VLAN objects. Explicit tagged memberships always require them.
		unknown := m.VLAN != 0 && !vlans[m.VLAN] && (len(vlans) > 0 || len(m.Tagged) > 0)
		if m.VLAN < 0 || m.VLAN > 4094 || (m.NoNative && m.VLAN != 0) || unknown {
			return fmt.Errorf("member %s: invalid native vlan %d", m.ID, m.VLAN)
		}
		slices.Sort(m.Tagged)
		for j, id := range m.Tagged {
			if !vlans[id] || id == m.VLAN || (j > 0 && m.Tagged[j-1] == id) {
				return fmt.Errorf("member %s: unknown, repeated or native tagged vlan %d", m.ID, id)
			}
		}
	}
	return nil
}
