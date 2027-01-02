// Command loft-panel-names is an optional, single-writer registry. Run only
// on the operator's DNS host, behind a local TLS proxy that overwrites
// X-Real-IP. Its state file doubles as an atomically updated DNS hosts file.
package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/a3app/loft/server/panel/adm"
	"github.com/a3app/loft/server/panel/store"
	"github.com/a3app/loft/server/panel/web"
)

const (
	defaultDays = 30
	dnsLifetime = 48 * time.Hour
)

type lease struct {
	IP             string
	Digest         string
	Until          int64
	Days           int // retention from the last renewal, fixed when issued
	Offline        bool
	Issued         int64
	MemberBlocked  bool
	MemberRevision int64
	Blocked        bool
	End            string // released or expired, with no remaining IP or digest
}

// A stale VPS address must not stay published for the whole retention period.
// Older rows have no Days and their original deadline remains authoritative.
func (l lease) dnsUntil() int64 {
	window := time.Duration(l.Days) * 24 * time.Hour
	return l.Until - int64(max(0, window-dnsLifetime)/time.Second)
}

type registry struct {
	mu         sync.Mutex
	slimPort   uint
	path, zone string
	entries    map[string]lease       // entries with no IP are permanently retired
	claims     map[string][]time.Time // short-term throttle, also limit at the TLS proxy
}

func openRegistry(path, zone string) (*registry, error) {
	zone = strings.ToLower(zone)
	if !adm.ValidDomain(zone) || len(zone) > 220 || path == "" {
		return nil, errors.New("provide -zone and -hosts")
	}
	r := &registry{path: path, zone: zone, entries: map[string]lease{}, claims: map[string][]time.Time{}}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return r, r.write()
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if !sc.Scan() || sc.Text() != "# loft-names "+zone {
		return nil, errors.New("unexpected registry header or zone")
	}
	for sc.Scan() {
		name, l, err := r.parseEntry(strings.Fields(sc.Text()))
		if err != nil {
			return nil, err
		}
		if _, ok := r.entries[name]; ok {
			return nil, errors.New("duplicate lease")
		}
		r.entries[name] = l
	}
	return r, sc.Err()
}

func (r *registry) valid(name string) bool {
	id, ok := strings.CutSuffix(name, "."+r.zone)
	return ok && !strings.Contains(id, ".") && id == strings.ToLower(id) && adm.ValidDomain(name)
}

func (r *registry) write() error {
	var b strings.Builder
	now := time.Now().Unix()
	fmt.Fprintln(&b, "# loft-names", r.zone)
	for name, l := range r.entries {
		if l.IP == "" {
			fmt.Fprintln(&b, "#", name, l.End, l.Issued, l.Until)
			continue
		}
		switch {
		case l.Blocked && l.MemberBlocked:
			fmt.Fprint(&b, "# both-blocked ")
		case l.MemberBlocked:
			fmt.Fprint(&b, "# member-blocked ")
		case l.Blocked:
			fmt.Fprint(&b, "# blocked ")
		case l.Offline || l.dnsUntil() <= now:
			fmt.Fprint(&b, "# offline ")
		}
		fmt.Fprintf(&b, "%s %s # %s %d %d", l.IP, name, l.Digest, l.Until, l.Issued)
		if l.MemberRevision > 0 {
			fmt.Fprintf(&b, " %d", l.MemberRevision)
		}
		if l.Days > 0 {
			fmt.Fprintf(&b, " days=%d", l.Days)
		}
		b.WriteByte('\n')
	}
	return store.WriteAtomic(r.path, []byte(b.String()), 0640)
}

func (r *registry) expire(now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for ip, recent := range r.claims {
		for len(recent) != 0 && !now.Before(recent[0].Add(24*time.Hour)) {
			recent = recent[1:]
		}
		if len(recent) == 0 {
			delete(r.claims, ip)
		} else {
			r.claims[ip] = recent
		}
	}
	changed := map[string]lease{}
	for name, l := range r.entries {
		if l.IP == "" {
			continue
		}
		if l.Until <= now.Unix() {
			changed[name] = l
			r.entries[name] = l.retire("expired", l.Until)
		} else if !l.Offline && l.dnsUntil() <= now.Unix() {
			changed[name] = l
			l.Offline = true
			r.entries[name] = l
		}
	}
	if len(changed) > 0 {
		if err := r.write(); err != nil {
			for name, l := range changed {
				r.entries[name] = l
			}
			return err
		}
	}
	return nil
}

func (r *registry) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if req.URL.Path == "/internal/names/leases" && r.slimPort != 0 {
		r.manage(w, req)
		return
	}
	if req.Method != "POST" || req.URL.Path != "/v1/lease" {
		http.NotFound(w, req)
		return
	}
	peer, _, _ := net.SplitHostPort(req.RemoteAddr)
	ip := req.Header.Get("X-Real-IP")
	key, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	raw, err := hex.DecodeString(key)
	if !net.ParseIP(peer).IsLoopback() || !web.PublicIPv4(ip) || !ok || err != nil || len(raw) != 32 {
		http.Error(w, "invalid origin or credentials", 403)
		return
	}
	var in struct{ Action, IP, Name string }
	if json.NewDecoder(http.MaxBytesReader(w, req.Body, 1024)).Decode(&in) != nil || in.IP != ip {
		http.Error(w, "address does not match the request source", 400)
		return
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	name := in.Name
	days := defaultDays
	if in.Action == "claim" && name == "" {
		for n, l := range r.entries {
			if l.IP != ip {
				continue
			}
			if l.Digest != digest || l.Until <= now.Unix() {
				http.Error(w, "address already leased", 409)
				return
			}
			name = n // idempotent retry after a lost reply
			break
		}
		if name == "" {
			if len(r.claims[ip]) >= 2 {
				http.Error(w, "please retry later", http.StatusTooManyRequests)
				return
			}
			if r.slimPort != 0 {
				// The operator's policy service is authoritative for ALL new
				// grants. Never fall back to a random name if it is offline.
				approved, status := r.authorize(req, ip, digest)
				if status != 200 {
					http.Error(w, "name not approved", status)
					return
				}
				if _, used := r.entries[approved.Name]; used {
					http.Error(w, "name unavailable", 409)
					return
				}
				name, days = approved.Name, approved.LeaseDays
			}
			for name == "" {
				b := make([]byte, 10)
				rand.Read(b)
				name = hex.EncodeToString(b) + "." + r.zone
				if _, used := r.entries[name]; used {
					name = ""
				}
			}
		}
	} else if (in.Action == "renew" || in.Action == "release") && r.valid(name) {
		l := r.entries[name]
		if l.IP == "" || l.Until <= now.Unix() {
			http.Error(w, "expired", 410)
			return
		}
		if l.IP != ip || l.Digest != digest {
			http.Error(w, "not the owner", 403)
			return
		}
	} else {
		http.Error(w, "invalid request", 400)
		return
	}
	old, exists := r.entries[name]
	if (old.Blocked || old.MemberBlocked) && in.Action != "release" {
		http.Error(w, "blocked", 403)
		return
	}
	// A repeated claim with a live DNS record is idempotent. If the first
	// response was lost and DNS has since paused, the original IP and key
	// can reactivate the retained name instead of getting an expired reply.
	if old.Days > 0 {
		days = old.Days
	}
	term := time.Duration(days) * 24 * time.Hour
	if exists && ((in.Action == "claim" && old.dnsUntil() > now.Unix()) || (in.Action == "renew" && old.Until > now.Add(term-time.Hour).Unix())) {
		writeReply(w, name, old)
		return
	}
	next := lease{IP: ip, Digest: digest, Days: days, Until: now.Add(term).Unix(), Issued: old.Issued, MemberRevision: old.MemberRevision}
	if !exists {
		next.Issued = now.Unix()
	}
	if in.Action == "release" {
		next = old.retire("released", now.Unix())
	}
	r.entries[name] = next
	if err := r.write(); err != nil {
		if exists {
			r.entries[name] = old
		} else {
			delete(r.entries, name)
		}
		http.Error(w, "cannot persist lease", 503)
		return
	}
	if !exists {
		r.claims[ip] = append(r.claims[ip], now)
	}
	writeReply(w, name, next)
}

type approval struct {
	Name      string
	LeaseDays int
}

// authorize sends no lease key or site credential. Only a pending grant
// matching this key digest, the source IP and this exact zone can be used.
func (r *registry) authorize(req *http.Request, ip, digest string) (approval, int) {
	buf, _ := json.Marshal(map[string]string{"zone": r.zone, "ip": ip, "digest": digest})
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/internal/names/authorize", r.slimPort)
	q, err := http.NewRequestWithContext(req.Context(), "POST", endpoint, bytes.NewReader(buf))
	if err != nil {
		return approval{}, 503
	}
	q.Header.Set("Content-Type", "application/json")
	c := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(q)
	if err != nil {
		return approval{}, 503
	}
	defer res.Body.Close()
	if res.StatusCode == 403 {
		return approval{}, 403
	}
	reply := approval{LeaseDays: defaultDays} // older Slim replies contained only a name
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1024)).Decode(&reply) != nil || !r.valid(reply.Name) || reply.LeaseDays < 1 || reply.LeaseDays > 365 {
		return approval{}, 503
	}
	return reply, 200
}

func writeReply(w http.ResponseWriter, name string, l lease) {
	w.Header().Set("Content-Type", "application/json")
	// v1 panels use until to schedule their six-hour heartbeat.
	if l.End != "" {
		l.Until = 0
	}
	json.NewEncoder(w).Encode(map[string]any{"name": name, "until": l.dnsUntil(), "leaseUntil": l.Until})
}

func main() {
	path := flag.String("hosts", "", "private hosts file read by the DNS publisher")
	zone := flag.String("zone", "", "dedicated DNS suffix")
	slimPort := flag.Uint("slim-port", 0, "local Slim policy port, required for site-managed names")
	port := flag.Uint("port", 8097, "loopback HTTP port behind a trusted TLS proxy")
	flag.Parse()
	r, err := openRegistry(*path, *zone)
	if err != nil {
		log.Fatal(err)
	}
	if *slimPort > 65535 {
		log.Fatal("invalid Slim port")
	}
	r.slimPort = *slimPort
	if err = r.expire(time.Now()); err != nil {
		log.Fatal(err)
	}
	go func() {
		for now := range time.Tick(time.Minute) {
			if err := r.expire(now); err != nil {
				log.Printf("expire: %v", err)
			}
		}
	}()
	srv := http.Server{Addr: fmt.Sprintf("127.0.0.1:%d", *port), Handler: r, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, MaxHeaderBytes: 8192}
	log.Fatal(srv.ListenAndServe())
}
