package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/a3app/loft/server/panel/web"
)

func (l lease) retire(reason string, end int64) lease {
	return lease{Issued: l.Issued, Until: end, End: reason}
}

// Keep blocked bindings as comments. DNS publishers ignore them, but the
// original IP, key digest and deadline survive a registry restart.
func (r *registry) parseEntry(v []string) (string, lease, error) {
	bad := errors.New("invalid registry entry")
	var l lease
	if len(v) == 0 {
		return "", l, bad
	}
	if len(v) >= 2 && v[0] == "#" && v[1] == "offline" {
		l.Offline = true
		v = v[2:]
	} else if len(v) >= 2 && v[0] == "#" && (v[1] == "blocked" || v[1] == "member-blocked" || v[1] == "both-blocked") {
		l.Blocked = v[1] != "member-blocked"
		l.MemberBlocked = v[1] != "blocked"
		v = v[2:]
	} else if v[0] == "#" {
		if (len(v) != 2 && len(v) != 5) || !r.valid(v[1]) {
			return "", l, bad
		}
		l.End = "retired" // pre-management registry, unknown end reason
		if len(v) == 5 {
			l.End = v[2]
			if l.End != "expired" && l.End != "released" && l.End != "retired" {
				return "", l, bad
			}
			issued, e1 := strconv.ParseInt(v[3], 10, 64)
			until, e2 := strconv.ParseInt(v[4], 10, 64)
			if e1 != nil || e2 != nil {
				return "", l, bad
			}
			l.Issued, l.Until = issued, until
		}
		return v[1], l, nil
	}
	if len(v) >= 7 && strings.HasPrefix(v[len(v)-1], "days=") {
		days, err := strconv.Atoi(strings.TrimPrefix(v[len(v)-1], "days="))
		if err != nil || days < 1 || days > 365 {
			return "", l, bad
		}
		l.Days = days
		v = v[:len(v)-1]
	}
	// The older five-field format has no reliable initial issuance date.
	if (len(v) < 5 || len(v) > 7) || v[2] != "#" || !r.valid(v[1]) || !web.PublicIPv4(v[0]) || len(v[3]) != 64 {
		return "", l, bad
	}
	if _, err := hex.DecodeString(v[3]); err != nil {
		return "", l, bad
	}
	until, err := strconv.ParseInt(v[4], 10, 64)
	if err != nil {
		return "", l, bad
	}
	l.IP, l.Digest, l.Until = v[0], v[3], until
	if len(v) >= 6 {
		l.Issued, err = strconv.ParseInt(v[5], 10, 64)
		if err != nil {
			return "", l, bad
		}
	}
	if len(v) == 7 {
		l.MemberRevision, err = strconv.ParseInt(v[6], 10, 64)
		if err != nil || l.MemberRevision < 1 {
			return "", l, bad
		}
	}
	if l.MemberBlocked && l.MemberRevision == 0 {
		return "", l, bad
	}
	return v[1], l, nil
}

type managedRef struct {
	Name, IP, Digest, Status string
	MemberBlocked            bool
	MemberRevision           int64
	Until                    int64
}
type leaseInfo struct {
	MemberBlocked  bool   `json:"memberBlocked,omitempty"`
	MemberRevision int64  `json:"memberRevision,omitempty"`
	Status         string `json:"status"`
	Issued         int64  `json:"issued"`
	Until          int64  `json:"until"`
}

func (l lease) info(now int64) leaseInfo {
	status := "active"
	switch {
	case l.IP == "":
		status = l.End
	case l.Until <= now:
		status = "expired"
	case l.Blocked || l.MemberBlocked:
		status = "blocked"
	case l.Offline || l.dnsUntil() <= now:
		status = "offline"
	}
	return leaseInfo{Status: status, Issued: l.Issued, Until: l.Until, MemberBlocked: l.MemberBlocked, MemberRevision: l.MemberRevision}
}

// This is a private, direct loopback protocol, never part of /v1/lease.
// A caller must already know each binding. There is no enumeration endpoint.
func (r *registry) manage(w http.ResponseWriter, q *http.Request) {
	peer, _, _ := net.SplitHostPort(q.RemoteAddr)
	local, ok := q.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok || q.Host != local.String() || peer != "127.0.0.1" || q.Method != "POST" ||
		q.URL.RawQuery != "" || q.Header.Get("Content-Type") != "application/json" ||
		q.Header.Get("X-Loft-Slim") != strconv.FormatUint(uint64(r.slimPort), 10) {
		http.Error(w, "forbidden", 403)
		return
	}
	for _, h := range []string{"Origin", "Sec-Fetch-Site", "Forwarded", "X-Real-IP", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"} {
		if q.Header.Get(h) != "" {
			http.Error(w, "forbidden", 403)
			return
		}
	}
	var in struct {
		Zone, Action string
		Leases       []managedRef
	}
	if json.NewDecoder(http.MaxBytesReader(w, q.Body, 64<<10)).Decode(&in) != nil ||
		in.Zone != r.zone || len(in.Leases) == 0 || len(in.Leases) > 50 ||
		(in.Action != "status" && in.Action != "member" && (len(in.Leases) != 1 || (in.Action != "block" && in.Action != "unblock" && in.Action != "release"))) {
		http.Error(w, "invalid request", 400)
		return
	}
	output := map[string]leaseInfo{}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().Unix()
	if in.Action == "member" {
		if err := r.applyMembers(in.Leases, now, output); err != nil {
			http.Error(w, "cannot persist member restrictions", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(output)
		return
	}
	for _, ref := range in.Leases {
		l, exists := r.entries[ref.Name]
		if !exists || !r.valid(ref.Name) || len(ref.Digest) != 64 || (l.IP != "" && (l.IP != ref.IP || l.Digest != ref.Digest)) {
			if in.Action != "status" {
				http.Error(w, "changed", 409)
				return
			}
			continue
		}
		info := l.info(now)
		if in.Action != "status" {
			if (l.MemberBlocked && in.Action != "release") || info.Status != ref.Status || info.Until != ref.Until || (info.Status != "active" && info.Status != "offline" && info.Status != "blocked") ||
				(in.Action == "block" && l.Blocked) || (in.Action == "unblock" && !l.Blocked) {
				http.Error(w, "changed", 409)
				return
			}
			next := l
			if in.Action == "release" {
				next = l.retire("released", now)
			} else {
				next.Blocked = in.Action == "block"
			}
			r.entries[ref.Name] = next
			if r.write() != nil {
				r.entries[ref.Name] = l
				http.Error(w, "cannot persist lease", 503)
				return
			}
			info = next.info(now)
		}
		output[ref.Name] = info
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(output)
}

// One durable write per batch. Keep independent restrictions intact and
// ignore late deliveries from a previous account revision. Missing bindings
// are not acknowledged, so Slim can retry them after recovery.
func (r *registry) applyMembers(refs []managedRef, now int64, output map[string]leaseInfo) error {
	previous := map[string]lease{}
	for _, ref := range refs {
		l, ok := r.entries[ref.Name]
		if !ok || !r.valid(ref.Name) || ref.MemberRevision <= 0 || len(ref.Digest) != 64 {
			continue
		}
		if l.IP != "" {
			if ref.Digest != l.Digest || ref.IP != l.IP {
				continue
			}
			if l.Until > now && ref.MemberRevision > l.MemberRevision {
				if _, saved := previous[ref.Name]; !saved {
					previous[ref.Name] = l
				}
				l.MemberBlocked, l.MemberRevision = ref.MemberBlocked, ref.MemberRevision
				r.entries[ref.Name] = l
			}
		}
		output[ref.Name] = l.info(now)
	}
	if len(previous) == 0 {
		return nil
	}
	if err := r.write(); err != nil {
		for name, l := range previous {
			r.entries[name] = l
		}
		return err
	}
	return nil
}
