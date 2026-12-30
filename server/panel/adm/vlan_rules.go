package adm

import (
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/a3app/loft/internal/netconf"
)

// A VLAN change only affects exit rules, never the channel devices themselves.
type vlanRules struct {
	next             chanStore
	conf             string
	previous, egress []byte
	hadEgress        bool
}

func (o *Ops) planVLANRules(text string, next *netconf.Network, moves map[int]int) (*vlanRules, error) {
	old, err := netconf.ParseCommands(text)
	if err != nil {
		if len(moves) > 0 {
			return nil, fmt.Errorf("previous network: %w", err)
		}
		return nil, nil // first network or repair of an invalid file
	}
	removed := map[int]int{}
	for _, v := range old.VLANs {
		if next.VLANByID(v.ID) != nil {
			continue
		}
		removed[v.ID] = 0
		// In the text editor a unique unchanged name and subnet identify a rename.
		for _, nv := range next.VLANs {
			if old.VLANByID(nv.ID) == nil && (v.Name != "" || v.CIDR != "") && nv.Name == v.Name && nv.CIDR == v.CIDR {
				if removed[v.ID] != 0 {
					removed[v.ID] = 0
					break
				}
				removed[v.ID] = nv.ID
			}
		}
	}
	for id, to := range moves {
		if _, ok := removed[id]; !ok || to <= 0 || next.VLANByID(to) == nil || old.VLANByID(to) != nil {
			return nil, fmt.Errorf("invalid VLAN move %d to %d", id, to)
		}
		removed[id] = to
	}
	seen := map[int]bool{}
	for _, to := range removed {
		if to == 0 {
			continue
		}
		if seen[to] {
			return nil, fmt.Errorf("ambiguous VLAN move to %d", to)
		}
		seen[to] = true
	}
	if len(removed) == 0 {
		return nil, nil
	}
	s, err := o.readChans()
	if err != nil {
		return nil, err
	}
	changed := false
	out := s.Rules.Rules[:0]
	for _, r := range s.Rules.Rules {
		if r.Match == "vlan" {
			id, _ := strconv.Atoi(r.Value)
			if to, ok := removed[id]; ok {
				changed = true
				if to == 0 {
					continue
				}
				r.Value = strconv.Itoa(to)
			}
		}
		out = append(out, r)
	}
	if !changed {
		return nil, nil
	}
	s.Rules.Rules = out
	conf, err := EgressConf(s)
	if err != nil {
		return nil, err
	}
	previous, err := os.ReadFile(o.chanFile())
	if err != nil {
		return nil, err
	}
	egress, err := os.ReadFile(o.egressFile())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return &vlanRules{next: s, conf: conf, previous: previous, egress: egress, hadEgress: err == nil}, nil
}

func (p *vlanRules) write(o *Ops) error {
	if err := o.writeChans(p.next); err != nil {
		return err
	}
	return o.writeOwned(o.egressFile(), []byte(p.conf), 0o640, o.UID, o.GID)
}

func (p *vlanRules) rollback(o *Ops) error {
	err := storeWrite(o.chanFile(), p.previous, 0o600)
	if p.hadEgress {
		return errors.Join(err, o.writeOwned(o.egressFile(), p.egress, 0o640, o.UID, o.GID))
	}
	if e := os.Remove(o.egressFile()); !errors.Is(e, os.ErrNotExist) {
		return errors.Join(err, e)
	}
	return err
}
