package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/a3app/loft/server/panel/adm"
	"github.com/a3app/loft/server/panel/admproto"
	"github.com/a3app/loft/server/panel/store"
)

// FreeNames is opt-in. Only an administrator-provided DNS suffix selects
// the HTTPS endpoint. A browser cannot supply a registry URL or an address.
type FreeNames struct {
	mu             sync.Mutex
	zone, ip, path string
	client         *http.Client
}

type nameLease struct {
	Zone, IP, Key, Name string
	Until               int64
	RenewAt             int64
}

func NewFreeNames(dir, zone, ip string) (*FreeNames, error) {
	if !adm.ValidDomain(zone) || len(zone) > 220 || !PublicIPv4(ip) {
		return nil, errors.New("invalid registry zone or installation IP")
	}
	dialer := net.Dialer{Timeout: 5 * time.Second, LocalAddr: &net.TCPAddr{IP: net.ParseIP(ip)}}
	return &FreeNames{zone: strings.ToLower(zone), ip: ip, path: filepath.Join(dir, "subdomain.json"),
		client: &http.Client{Timeout: 12 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport: &http.Transport{DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
				return dialer.DialContext(ctx, "tcp4", address)
			}},
		}}, nil
}

func (n *FreeNames) load() (nameLease, error) {
	var l nameLease
	b, err := os.ReadFile(n.path)
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	if json.Unmarshal(b, &l) != nil || l.IP != n.ip || l.Zone != n.zone || len(l.Key) != 64 {
		return nameLease{}, errors.New("subdomain state does not match this installation")
	}
	return l, nil
}

func (n *FreeNames) save(l nameLease) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	return store.WriteAtomic(n.path, b, 0600)
}

func (n *FreeNames) status() (string, int64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	l, _ := n.load()
	return l.Name, l.Until
}

// A reservation that was never applied is left to expire. Reusing the
// pending secret makes a lost claim response safe to retry.
func (n *FreeNames) change(ctx context.Context, action string, st store.Settings) (string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	l, err := n.load()
	if err != nil {
		return "", err
	}
	active := l.Name != "" && (st.Domain == l.Name || st.PanelDomain == l.Name)
	switch action {
	case "claim":
		if st.Domain != n.ip || st.PanelDomain != "" || time.Until(st.CertUntil) <= 0 {
			return "", errors.New("first configure trusted HTTPS on the installed IP")
		}
		if l.Name != "" && l.Until > time.Now().Unix() {
			return l.Name, nil
		}
		if l.Key == "" || l.Name != "" {
			key := make([]byte, 32)
			rand.Read(key)
			l = nameLease{IP: n.ip, Zone: n.zone, Key: hex.EncodeToString(key)}
			if err := n.save(l); err != nil {
				return "", err
			}
		}
	case "renew", "activate":
		pending := l.Name != "" && st.FreePending == l.Name && st.Domain == n.ip && st.PanelDomain == ""
		// Retention may span months, but DNS needs a six-hour heartbeat.
		// Older state files only held the 48-hour DNS deadline.
		at := l.RenewAt
		if at == 0 && action == "renew" {
			at = l.Until - int64(42*time.Hour/time.Second)
		}
		if at == 0 { // legacy state has no offline retention
			return l.Name, nil
		}
		now := time.Now().Unix()
		if (action == "renew" && !active && !pending) || l.Name == "" || l.Until <= now || at > now {
			return l.Name, nil
		}
		action = "renew"
	case "release":
		if active {
			return "", errors.New("switch away from this subdomain before releasing it")
		}
		if l.Name == "" {
			return "", nil
		}
	default:
		return "", errors.New("unknown lease action")
	}
	body, _ := json.Marshal(map[string]string{"action": action, "name": l.Name, "ip": n.ip})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://names."+n.zone+"/v1/lease", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+l.Key)
	res, err := n.client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if action == "release" && (res.StatusCode == http.StatusOK || res.StatusCode == http.StatusGone) {
		return "", os.Remove(n.path)
	}
	if action == "renew" && res.StatusCode == http.StatusGone {
		l.Until = time.Now().Unix()
		if err := n.save(l); err != nil {
			return "", err
		}
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("subdomain registry: HTTP %d", res.StatusCode)
	}
	var reply struct {
		Name       string
		Until      int64
		LeaseUntil int64
	}
	if err = json.NewDecoder(io.LimitReader(res.Body, 1024)).Decode(&reply); err != nil {
		return "", err
	}
	label, ok := strings.CutSuffix(reply.Name, "."+n.zone)
	if reply.LeaseUntil == 0 {
		reply.LeaseUntil = reply.Until // original v1 registry
	}
	now := time.Now()
	if !ok || strings.Contains(label, ".") || label != strings.ToLower(label) || !adm.ValidDomain(reply.Name) || (l.Name != "" && l.Name != reply.Name) ||
		reply.Until <= now.Unix() || reply.Until > now.Add(49*time.Hour).Unix() ||
		reply.LeaseUntil < reply.Until || reply.LeaseUntil > now.Add(365*24*time.Hour+time.Hour).Unix() {
		return "", errors.New("invalid lease from subdomain registry")
	}
	l.Name, l.Until = reply.Name, reply.LeaseUntil
	l.RenewAt = min(now.Add(6*time.Hour).Unix(), reply.Until-int64(time.Hour/time.Second))
	return l.Name, n.save(l)
}

func (s *Server) freeName(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action string `json:"action"`
	}
	if !readJSON(w, r, 1024, &in) {
		return
	}
	if s.Names == nil || (in.Action != "claim" && in.Action != "release") {
		fail(w, 400, "subdomains unavailable or unknown action")
		return
	}
	s.certMu.Lock()
	defer s.certMu.Unlock()
	st, err := s.Settings.Get()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	// Stop a queued switch even if the registry cannot be reached to
	// release the record immediately.
	if in.Action == "release" && st.FreePending != "" {
		if err := s.cancelFreeName(); err != nil {
			fail(w, 500, err.Error())
			return
		}
	}
	name, err := s.Names.change(r.Context(), in.Action, st)
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	auditTarget(r, in.Action+" "+name)
	ok(w, map[string]string{"name": name})
}

func (s *Server) cancelFreeName() error {
	_, err := s.Settings.Update(func(st *store.Settings) {
		st.FreePending, st.FreeRetryAt = "", 0
	})
	return err
}

// activateFreeName is called under certMu, both by the wizard and the
// background worker. The live node keeps serving its IP throughout ACME.
func (s *Server) activateFreeName(ctx context.Context, by, name string, st store.Settings) (any, error) {
	var current admproto.NodeInfo
	if err := s.Adm(by).Call(ctx, admproto.OpNodeInfo, nil, &current); err != nil {
		return nil, admErr(err)
	}
	if current.Host != st.Domain || current.Panel != s.AutoIP {
		return nil, errors.New("server address changed, refresh the wizard")
	}
	if st.Domain == name && time.Until(st.CertUntil) > 0 {
		return current, nil
	}
	if st.Domain != s.AutoIP || st.PanelDomain != "" || time.Until(st.CertUntil) <= 0 || s.ACME == nil {
		return nil, errors.New("first configure trusted HTTPS on the installed IP")
	}
	waiting := func(at int64) any {
		return struct {
			admproto.NodeInfo
			RetryAt int64 `json:"free_retry_at"`
		}{current, at}
	}
	if st.FreePending == name && st.FreeRetryAt > time.Now().Unix() {
		return waiting(st.FreeRetryAt), nil
	}
	// A previously claimed, unused name may be retained with DNS paused.
	if _, err := s.Names.change(ctx, "activate", st); err != nil {
		return nil, err
	}
	if err := s.ACME.preflight(ctx, name, s.AutoIP); err != nil {
		return nil, fmt.Errorf("subdomain certificate: %w, IP unchanged", err)
	}
	cert, err := s.ACME.issueNames(ctx, []string{name}, st.ACMEEmail, nil, true)
	if delay, limited := acmeLimited(err); limited {
		// Round up to avoid sending the next order before Retry-After.
		at := time.Now().Add(delay).Unix() + 1
		if _, err := s.Settings.Update(func(x *store.Settings) {
			x.FreePending, x.FreeRetryAt = name, at
		}); err != nil {
			return nil, err
		}
		s.logf("waiting for certificate for %s, next attempt after %s", name, time.Unix(at, 0).UTC())
		s.sysEvent("cert-pending", name)
		return waiting(at), nil
	}
	if err != nil {
		return nil, fmt.Errorf("subdomain certificate: %w, IP unchanged", err)
	}
	if reserved, until := s.Names.status(); reserved != name || until <= time.Now().Unix() {
		return nil, errors.New("subdomain lease expired during certificate issuance")
	}
	// Once the helper begins the restart, give it its own complete deadline.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	apply, cancel := context.WithTimeout(context.WithoutCancel(ctx), 95*time.Second)
	defer cancel()
	info, err := s.applyAddressWithCert(apply, by, admproto.DomainSet{Name: name, Panel: s.AutoIP}, &cert)
	if err == nil {
		s.sysEvent("subdomain-active", name)
	}
	return info, err
}

// followNameOnce only renews a selected name. An unapplied reservation
// still expires. All decisions are reread from disk after taking certMu.
func (s *Server) followNameOnce(ctx context.Context) error {
	s.certMu.Lock()
	defer s.certMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	st, err := s.Settings.Get()
	if err != nil {
		return err
	}
	if _, err := s.Names.change(ctx, "renew", st); err != nil {
		return err
	}
	if st.FreePending == "" {
		return nil
	}
	name, until := s.Names.status()
	if st.FreePending != name || until <= time.Now().Unix() || st.Domain != s.AutoIP || st.PanelDomain != "" {
		return s.cancelFreeName()
	}
	if st.FreeRetryAt > time.Now().Unix() || time.Until(st.CertUntil) <= 0 {
		return nil
	}
	// Persist a safe fallback before network I/O. A temporary DNS or
	// installation error or a restart must not trigger a tight retry loop.
	if _, err := s.Settings.Update(func(x *store.Settings) {
		x.FreeRetryAt = time.Now().Add(time.Hour).Unix()
	}); err != nil {
		return err
	}
	attempt, cancel := context.WithTimeout(ctx, jobTimeout)
	defer cancel()
	_, err = s.activateFreeName(attempt, "renewal", name, st)
	return err
}

func (s *Server) FollowNames(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		if err := s.followNameOnce(ctx); err != nil && ctx.Err() == nil {
			s.logf("subdomain renewal: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
