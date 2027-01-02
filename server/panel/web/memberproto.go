package web

import (
	"context"
	"fmt"
	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/server/panel/admproto"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/a3app/loft/server/panel/store"
)

// memberproto.go keeps which extra protocols a network member may use
// (VLESS / Trojan / Shadowsocks / SSTP) besides the loft overlay. The flags live
// in the panel's settings.json, not in network.conf: loft-node's parser
// still rejects unknown config member keys.

var (
	memberProtoID  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	memberProtoOK  = map[string]bool{"loft": true, "vless": true, "trojan": true, "ss": true, "sstp": true}
	memberProtoOrd = []string{"loft", "vless", "trojan", "ss", "sstp"}
)

type memberProtoOut struct {
	Members map[string][]string `json:"members"`
}

type memberProtoIn struct {
	ID     string   `json:"id"`
	Proto  []string `json:"proto"`
	Delete bool     `json:"delete"`
}

func (s *Server) memberProtoGet(w http.ResponseWriter, r *http.Request) {
	st, err := s.Settings.Get()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w, memberProtoOut{Members: copyMemberProto(st.MemberProto)})
}

func (s *Server) memberProtoSet(w http.ResponseWriter, r *http.Request) {
	var in memberProtoIn
	if !readJSON(w, r, 4<<10, &in) {
		return
	}
	id := strings.TrimSpace(in.ID)
	if !memberProtoID.MatchString(id) {
		fail(w, http.StatusBadRequest, "member id: latin letters, digits, . _ -; up to 64")
		return
	}
	auditTarget(r, id)
	proto, err := normMemberProto(in.Proto)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.protocolMu.Lock()
	defer s.protocolMu.Unlock()
	st, err := s.Settings.Get()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	next := copyMemberProto(st.MemberProto)
	var require []string
	if in.Delete {
		delete(next, id)
	} else {
		for _, p := range proto {
			if p != "loft" && !slices.Contains(next[id], p) {
				require = append(require, p)
			}
		}
		next[id] = proto
	}
	a := s.Adm(userOf(r).Login)
	if err = a.Call(r.Context(), admproto.OpInboundSync, admproto.InboundSync{Members: next, Select: id, Require: require}, nil); err != nil {
		admFail(w, err)
		return
	}
	if _, err = s.Settings.Update(func(v *store.Settings) { v.MemberProto = next }); err != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if e := a.Call(ctx, admproto.OpInboundSync, admproto.InboundSync{Members: copyMemberProto(st.MemberProto)}, nil); e != nil {
			s.logf("rollback inbound assignments: %v", e)
		}
		fail(w, 500, err.Error())
		return
	}
	ok(w, memberProtoOut{Members: next})
}

// Repair pre-upgrade assignments and pick up package installs and renewed TLS
// certificates. Concurrent requests must not reinstate a withdrawn credential.
func (s *Server) reconcileInbounds(ctx context.Context, by, network string) error {
	s.protocolMu.Lock()
	defer s.protocolMu.Unlock()
	st, err := s.Settings.Get()
	if err != nil {
		return err
	}
	members := copyMemberProto(st.MemberProto)
	if network != "" {
		n, e := netconf.Parse([]byte(network))
		if e != nil {
			return e
		}
		kept := map[string]bool{}
		for _, m := range n.Members {
			kept[m.ID] = true
		}
		for id := range members {
			if !kept[id] {
				delete(members, id)
			}
		}
		if len(members) != len(st.MemberProto) {
			if _, e = s.Settings.Update(func(v *store.Settings) { v.MemberProto = members }); e != nil {
				return e
			}
		}
	}
	return s.Adm(by).Call(ctx, admproto.OpInboundSync, admproto.InboundSync{Members: members}, nil)
}

func normMemberProto(in []string) ([]string, error) {
	seen := map[string]bool{}
	for _, p := range in {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if !memberProtoOK[p] {
			return nil, fmt.Errorf("unknown protocol %q", p)
		}
		seen[p] = true
	}
	out := make([]string, 0, len(seen))
	for _, p := range memberProtoOrd {
		if seen[p] {
			out = append(out, p)
		}
	}
	return out, nil
}

func copyMemberProto(in map[string][]string) map[string][]string {
	out := map[string][]string{}
	if in == nil {
		return out
	}
	for id, p := range in {
		out[id] = slices.Clone(p)
	}
	return out
}
