package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/a3app/loft/internal/forward"
	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/server/panel/admproto"
	"github.com/a3app/loft/server/panel/auth"
)

type publicationState struct {
	apply      sync.Mutex
	mu         sync.Mutex
	tickets    map[string]*serviceTicket
	generation uint64
}
type serviceTicket struct {
	rule           forward.Rule
	session, proof string
	expires        time.Time
	used           bool
}

func (s *Server) forwards(ctx context.Context, by string) (forward.View, error) {
	var v forward.View
	err := s.Adm(by).Call(ctx, admproto.OpForwardGet, nil, &v)
	return v, err
}

func (s *Server) forwardGet(w http.ResponseWriter, r *http.Request) {
	by := userOf(r).Login
	v, err := s.forwards(r.Context(), by)
	if err != nil {
		admFail(w, err)
		return
	}
	var raw admproto.Network
	if err = s.Adm(by).Call(r.Context(), admproto.OpNetworkGet, nil, &raw); err != nil {
		admFail(w, err)
		return
	}
	type member struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		IP    string `json:"ip"`
		VLAN  int    `json:"vlan"`
		Multi bool   `json:"multi,omitempty"`
	}
	var members []member
	var routes []netconf.Route
	if n, err := netconf.ParseCommands(raw.Text); err == nil {
		for _, m := range n.Members {
			if m.Authorized {
				members = append(members, member{m.ID, m.Name, m.IP, m.VLAN, m.Multi})
			}
		}
		routes = n.Routes
	}
	var users, zones []string
	roles := map[string]string{}
	for _, u := range s.Store.List() {
		if !u.Disabled {
			users = append(users, u.Login)
		}
	}
	for _, role := range s.Store.Roles() {
		roles[role.ID] = role.Name
	}
	certs := map[string]string{}
	s.dom.mu.Lock()
	s.dom.load()
	for _, z := range s.dom.f.Zones {
		if s.dom.prov(z.Provider) != nil {
			zones = append(zones, z.Name)
		}
	}
	for _, c := range s.dom.f.Certs {
		if c.Use == "service" {
			certs[c.ID] = strings.Join(c.Names, ", ")
		}
	}
	s.dom.mu.Unlock()
	ok(w, map[string]any{"table": v, "members": members, "routes": routes, "users": users, "roles": roles, "certs": certs, "zones": zones})
}

// Replace the table against its last read revision. Run DNS and ACME only for
// the changed rule, and only after checking ports, names, routes and policy.
func (s *Server) forwardSave(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Base   string       `json:"base"`
		Rule   forward.Rule `json:"rule"`
		Delete string       `json:"delete"`
	}
	if !readJSON(w, r, 32<<10, &in) {
		return
	}
	by := userOf(r).Login
	if in.Rule.ID == "" && in.Delete == "" {
		in.Rule.ID = newID("f-")
	}
	auditTarget(r, firstOf(in.Delete, in.Rule.ID))
	s.startJob(w, by, func(ctx context.Context) (any, error) {
		s.publications.apply.Lock()
		defer s.publications.apply.Unlock()
		v, err := s.forwards(ctx, by)
		if err != nil {
			return nil, err
		}
		if in.Base != v.Base {
			return nil, errors.New("rules changed, reload the page")
		}
		changed := firstOf(in.Delete, in.Rule.ID)
		i := slices.IndexFunc(v.Rules, func(rule forward.Rule) bool { return rule.ID == changed })
		if in.Delete != "" {
			if i < 0 {
				return nil, errors.New("unknown rule")
			}
			v.Rules = slices.Delete(v.Rules, i, i+1)
		} else {
			in.Rule.Domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(in.Rule.Domain), "."))
			if i < 0 {
				v.Rules = append(v.Rules, in.Rule)
				i = len(v.Rules) - 1
			} else {
				v.Rules[i] = in.Rule
			}
		}
		if err := forward.Validate(v.Rules); err != nil {
			return nil, err
		}
		if err := s.Adm(by).Call(ctx, admproto.OpForwardApply, forward.Apply{Config: forward.Config{Rules: v.Rules}, Base: v.Base, Check: true}, nil); err != nil {
			return nil, err
		}
		if in.Delete == "" && v.Rules[i].On {
			rule := &v.Rules[i]
			for _, u := range rule.Users {
				if _, err := s.Store.Get(u); err != nil {
					return nil, err
				}
			}
			for _, id := range rule.Roles {
				if _, ok := s.Store.RoleOf(id); !ok {
					return nil, errors.New("unknown role")
				}
			}
			if rule.DNS {
				if err := s.serviceDNS(ctx, *rule); err != nil {
					return nil, err
				}
			}
			if rule.Kind == "https" && rule.Cert == "" {
				if err := s.serviceCert(ctx, by, rule); err != nil {
					return nil, err
				}
			}
		}
		if err := s.commitForwards(ctx, by, v); err != nil {
			return nil, err
		}
		s.publications.mu.Lock()
		s.publications.generation++
		for k, t := range s.publications.tickets {
			if t.rule.ID == changed {
				delete(s.publications.tickets, k)
			}
		}
		s.publications.mu.Unlock()
		return map[string]string{"id": changed}, nil
	})
}

func (s *Server) serviceDNS(ctx context.Context, r forward.Rule) error {
	if net.ParseIP(r.Bind).IsPrivate() {
		return errors.New("automatic DNS requires a public address")
	}
	s.dom.mu.Lock()
	defer s.dom.mu.Unlock()
	s.dom.load()
	z := s.dom.zoneFor(r.Domain)
	if z == nil || s.dom.prov(z.Provider) == nil {
		return errors.New("add a managed DNS zone first")
	}
	api := s.providerAPI(*s.dom.prov(z.Provider))
	have, err := api.Records(ctx, z.Name)
	if err != nil {
		return err
	}
	rec := Record{Type: "A", Name: relName(r.Domain, z.Name), Value: r.Bind}
	for _, v := range have {
		if v.Name != rec.Name {
			continue
		}
		if v.Type == "A" && v.Value == rec.Value {
			return nil
		}
		if v.Type == "A" || v.Type == "CNAME" {
			return fmt.Errorf("DNS record already exists for %s", r.Domain)
		}
	}
	if err = s.putRecord(ctx, z, api, rec, false); err != nil {
		return err
	}
	return s.dom.save()
}
func (s *Server) serviceCert(ctx context.Context, by string, r *forward.Rule) error {
	s.dom.mu.Lock()
	s.dom.load()
	method := "http-01"
	if z := s.dom.zoneFor(r.Domain); z != nil && s.dom.prov(z.Provider) != nil {
		method = "dns-01"
	}
	for _, c := range s.dom.f.Certs {
		if c.Use == "service" && nameCovers(c.Names, r.Domain) && c.Until.After(time.Now()) {
			r.Cert = c.ID
			break
		}
	}
	s.dom.mu.Unlock()
	if r.Cert != "" {
		return nil
	}
	r.Cert = newID("c-")
	st, _ := s.Settings.Get()
	_, err := s.issueCert(ctx, by, []string{r.Domain}, method, "service", st.ACMEEmail, r.Cert)
	return err
}
func (s *Server) commitForwards(ctx context.Context, by string, v forward.View) error {
	c := forward.Config{Rules: v.Rules, Pairs: map[string]forward.KeyPair{}}
	s.dom.mu.Lock()
	s.dom.load()
	for _, r := range v.Rules {
		if r.On && r.Kind == "https" {
			for _, cert := range s.dom.f.Certs {
				if cert.Use == "service" && cert.ID == r.Cert {
					c.Pairs[r.Cert] = forward.KeyPair{Chain: cert.Fullchain, Key: cert.Key}
				}
			}
		}
	}
	s.dom.mu.Unlock()
	return s.Adm(by).Call(ctx, admproto.OpForwardApply, forward.Apply{Config: c, Base: v.Base}, nil)
}
func (s *Server) refreshPublications(ctx context.Context, id string) error {
	s.publications.apply.Lock()
	defer s.publications.apply.Unlock()
	v, err := s.forwards(ctx, "renewal")
	if err != nil {
		return err
	}
	for _, r := range v.Rules {
		if r.On && r.Cert == id {
			return s.commitForwards(ctx, "renewal", v)
		}
	}
	return nil
}

// The signed-in panel issues a short one-use code. Destination is always
// looked up by ID. The client must also possess the host-only random proof.
func (s *Server) forwardGrant(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID, Proof string }
	if !readJSON(w, r, 2048, &in) {
		return
	}
	cookie, err := r.Cookie(cookieName)
	u := userOf(r)
	proof, e := hex.DecodeString(in.Proof)
	if err != nil || !secure(r) || r.Header.Get("Authorization") != "" || e != nil || len(proof) != 32 {
		fail(w, 403, "sign in on the panel over HTTPS")
		return
	}
	p := &s.publications
	p.mu.Lock()
	generation := p.generation
	p.mu.Unlock()
	v, err := s.forwards(r.Context(), u.Login)
	if err != nil {
		admFail(w, err)
		return
	}
	for _, rule := range v.Rules {
		if rule.ID != in.ID || !rule.Active(time.Now()) || !rule.Login() || !rule.AllowsUser(u.Login, u.Role) {
			continue
		}
		var token [32]byte
		rand.Read(token[:])
		code := hex.EncodeToString(token[:])
		p.mu.Lock()
		defer p.mu.Unlock()
		if generation != p.generation {
			fail(w, 409, "rules changed, reload the page")
			return
		}
		if p.tickets == nil {
			p.tickets = map[string]*serviceTicket{}
		}
		for k, t := range p.tickets {
			if time.Now().After(t.expires) {
				delete(p.tickets, k)
			}
		}
		if len(p.tickets) >= 8192 {
			fail(w, 429, "too many service sessions")
			return
		}
		p.tickets[auth.Key(code)] = &serviceTicket{rule: rule, proof: in.Proof, session: auth.Key(cookie.Value), expires: time.Now().Add(time.Minute)}
		auditTarget(r, rule.Domain)
		w.Header().Set("Cache-Control", "no-store")
		ok(w, map[string]string{"url": rule.URL() + "/.well-known/loft/access?code=" + code})
		return
	}
	fail(w, 403, "access denied")
}

// Only a direct node request can redeem or validate a grant. No user password,
// panel bearer token, or service cookie is transmitted on this endpoint.
func (s *Server) forwardCheck(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !net.ParseIP(host).IsLoopback() || r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Forwarded-Proto") != "" {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if err := r.ParseForm(); err != nil {
		w.WriteHeader(400)
		return
	}
	p := &s.publications
	p.mu.Lock()
	defer p.mu.Unlock()
	k := r.PostForm.Get("ticket")
	t := p.tickets[k]
	if t == nil || time.Now().After(t.expires) || t.proof != r.PostForm.Get("proof") || t.rule.ID != r.PostForm.Get("id") || t.rule.URL() != r.PostForm.Get("site") || t.used == (r.PostForm.Get("exchange") == "true") {
		w.WriteHeader(401)
		return
	}
	login := s.Sessions.LiveUser(t.session)
	if login == "" {
		delete(p.tickets, k)
		w.WriteHeader(401)
		return
	}
	u, err := s.Store.Get(login)
	if err != nil || u.Disabled || !t.rule.AllowsUser(u.Login, u.Role) || !t.rule.Active(time.Now()) {
		delete(p.tickets, k)
		w.WriteHeader(403)
		return
	}
	if !t.used {
		t.used = true
		t.expires = time.Now().Add(time.Hour)
	}
	w.WriteHeader(http.StatusNoContent)
}
