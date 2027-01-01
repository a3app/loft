// Package forward defines publications shared by the panel, helper and node.
package forward

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a3app/loft/internal/netconf"
)

const File = "forward.json"
const HTTPBridge = "127.0.0.1:18092"

type Rule struct {
	ID       string   `json:"id"`
	On       bool     `json:"on"`
	Label    string   `json:"label,omitempty"`
	Bind     string   `json:"bind"` // concrete local address, never INADDR_ANY
	Kind     string   `json:"kind"` // http, https, tls, tcp, udp, both, ip
	Preset   string   `json:"preset,omitempty"`
	Domain   string   `json:"domain,omitempty"`
	From     int      `json:"from"`
	Last     int      `json:"last,omitempty"`
	To       int      `json:"to"`
	Member   string   `json:"member,omitempty"`
	Device   string   `json:"device,omitempty"`
	IP       string   `json:"ip,omitempty"`
	Protocol int      `json:"protocol,omitempty"`
	UpTLS    bool     `json:"up_tls,omitempty"`
	Rewrite  bool     `json:"rewrite,omitempty"`
	Redirect bool     `json:"redirect,omitempty"`
	DNS      bool     `json:"dns,omitempty"`
	Cert     string   `json:"cert,omitempty"`
	Access   string   `json:"access"` // public, ip, login, selected
	Sources  []string `json:"sources,omitempty"`
	Users    []string `json:"users,omitempty"`
	Roles    []string `json:"roles,omitempty"`
	Until    int64    `json:"until,omitempty"`
	Hours    string   `json:"hours,omitempty"` // HH:MM-HH:MM, server local time
	Limit    int      `json:"limit,omitempty"`
	Mbps     int      `json:"mbps,omitempty"`
	Log      bool     `json:"log,omitempty"`
}
type KeyPair struct{ Chain, Key string }
type Config struct {
	Rules     []Rule             `json:"rules"`
	Panel     string             `json:"panel"`
	Local     string             `json:"local"`
	PanelPort int                `json:"panel_port,omitempty"`
	Pairs     map[string]KeyPair `json:"pairs,omitempty"`
}
type Apply struct {
	Config
	Base  string
	Check bool
}
type Bind struct {
	IP   string `json:"ip"`
	Name string `json:"name"`
}
type View struct {
	Devices []Device          `json:"devices,omitempty"`
	Rules   []Rule            `json:"rules"`
	Base    string            `json:"base"`
	Binds   []Bind            `json:"binds"`
	Panel   string            `json:"panel"`
	Status  map[string]Status `json:"status,omitempty"`
}
type Status struct {
	Waiting bool   `json:"waiting,omitempty"`
	Paused  bool   `json:"paused,omitempty"`
	Error   string `json:"error,omitempty"`
	Active  int64  `json:"active"`
	Count   int64  `json:"count"`
	Bytes   int64  `json:"bytes"`
	Seen    int64  `json:"seen"`
}

func (r Rule) Login() bool { return r.Access == "login" || r.Access == "selected" }
func (r Rule) Web() bool   { return r.Kind == "http" || r.Kind == "https" }
func (r Rule) Named() bool { return r.Web() || r.Kind == "tls" }
func (r Rule) End() int {
	if r.Last == 0 {
		return r.From
	}
	return r.Last
}
func (r Rule) URL() string {
	if r.From == 443 {
		return "https://" + r.Domain
	}
	return "https://" + net.JoinHostPort(r.Domain, strconv.Itoa(r.From))
}
func (r Rule) AllowsUser(login, role string) bool {
	return r.Access == "login" || r.Access == "selected" && (slices.Contains(r.Users, login) || slices.Contains(r.Roles, role))
}
func (r Rule) Active(t time.Time) bool {
	if !r.On || r.Until > 0 && t.Unix() >= r.Until {
		return false
	}
	if r.Hours == "" {
		return true
	}
	a, b, _ := strings.Cut(r.Hours, "-")
	now := t.Format("15:04")
	if a < b {
		return now >= a && now < b
	}
	return now >= a || now < b
}
func (r Rule) Allows(ip netip.Addr) bool {
	if !ip.IsValid() {
		return false
	}
	if len(r.Sources) == 0 {
		return r.Access != "ip"
	}
	ip = ip.Unmap()
	for _, s := range r.Sources {
		if a, e := netip.ParseAddr(s); e == nil && a == ip {
			return true
		}
		if p, e := netip.ParsePrefix(s); e == nil && p.Contains(ip) {
			return true
		}
	}
	return false
}

var nameRE = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
var deviceRE = regexp.MustCompile("^dv1-[a-f0-9]{40}$")

func ValidDevice(id string) bool { return deviceRE.MatchString(id) }

var idRE = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func HostOK(s string) bool { return len(s) <= 253 && nameRE.MatchString(s) }
func (r Rule) validate() error {
	if !idRE.MatchString(r.ID) || len(r.Label) > 160 {
		return errors.New("invalid rule id or description")
	}
	a, e := netip.ParseAddr(r.Bind)
	if e != nil || !a.Is4() || !a.IsGlobalUnicast() || a.IsLoopback() {
		return errors.New("select a local IPv4 address")
	}
	if r.Device != "" && (r.Member == "" || !ValidDevice(r.Device)) {
		return errors.New("invalid forwarding device")
	}
	if (r.Member == "") == (r.IP == "") {
		return errors.New("select a member or an internal IP")
	}
	if r.IP != "" {
		p, e := netip.ParseAddr(r.IP)
		if e != nil || !p.Is4() || !p.IsGlobalUnicast() || p.IsLoopback() {
			return errors.New("invalid internal IPv4 address")
		}
	}
	switch r.Kind {
	case "ip":
		if r.Protocol < 1 || r.Protocol > 254 || r.Protocol == 6 || r.Protocol == 17 || r.From != 0 || r.Last != 0 || r.To != 0 || r.Access != "ip" || len(r.Sources) != 1 || r.IP != "" {
			return errors.New("raw IP needs one member, one source address and a protocol other than TCP/UDP")
		}
		if p, err := netip.ParseAddr(r.Sources[0]); err != nil || !p.Is4() || !p.IsGlobalUnicast() || p.IsLoopback() {
			return errors.New("raw IP needs a single IPv4 peer")
		}
	case "tcp", "udp", "both", "tls", "http", "https":
		if r.From < 1 || r.End() < r.From || r.End() > 65535 || r.End()-r.From >= 64 || r.To < 1 || r.To > 65535-(r.End()-r.From) || r.Protocol != 0 {
			return errors.New("invalid port or range (1–65535, up to 64 ports)")
		}
	default:
		return errors.New("unknown service")
	}
	if r.Named() {
		if !HostOK(r.Domain) || r.End() != r.From {
			return errors.New("enter an exact domain and a single port")
		}
	} else if r.Domain != "" || r.DNS {
		return errors.New("only HTTP and TLS support domain routing")
	}
	if r.Kind != "https" && (r.Login() || r.Redirect || r.Cert != "") {
		return errors.New("login, certificates and redirect require HTTPS termination")
	}
	if !r.Web() && (r.UpTLS || r.Rewrite) {
		return errors.New("HTTP options require a website")
	}
	if r.Preset != "" && !slices.Contains([]string{"rdp", "ssh", "wg", "rdg"}, r.Preset) {
		return errors.New("unknown preset")
	}
	if r.Access != "public" && r.Access != "ip" && !r.Login() {
		return errors.New("select access policy")
	}
	if r.Access == "selected" && len(r.Users)+len(r.Roles) == 0 {
		return errors.New("select users or roles")
	}
	if r.Access == "public" && len(r.Sources) != 0 {
		return errors.New("source filters require IP access or login")
	}
	if r.Access == "ip" && len(r.Sources) == 0 {
		return errors.New("enter source IPs or subnets")
	}
	for _, s := range r.Sources {
		if p, err := netip.ParsePrefix(s); err == nil && p.Addr().Is4() {
			continue
		}
		if a, err := netip.ParseAddr(s); err != nil || !a.Is4() {
			return fmt.Errorf("invalid source %q", s)
		}
	}
	if r.Hours != "" {
		a, b, _ := strings.Cut(r.Hours, "-")
		if len(r.Hours) != 11 || a == b {
			return errors.New("invalid schedule")
		}
		for _, v := range []string{a, b} {
			if _, e := time.Parse("15:04", v); e != nil {
				return errors.New("invalid schedule")
			}
		}
	}
	if r.Limit < 0 || r.Limit > 4096 || r.Mbps < 0 || r.Mbps > 10000 || r.Until < 0 || len(r.Sources) > 128 {
		return errors.New("invalid limits")
	}
	return nil
}

// Validate checks the whole proposed table before opening sockets or issuing certificates.
func Validate(rules []Rule, reserved ...string) error {
	if len(rules) > 128 {
		return errors.New("at most 128 forwarding rules")
	}
	protected := map[string]string{}
	for _, r := range rules {
		if r.On && r.Login() {
			protected[r.Domain] = r.ID
		}
	}
	seen := map[string]bool{}
	sockets := map[string]map[string]bool{}
	raw := map[string]bool{}
	for _, r := range rules {
		if err := r.validate(); err != nil {
			return fmt.Errorf("%s: %w", r.ID, err)
		}
		if seen[r.ID] {
			return errors.New("duplicate rule id")
		}
		seen[r.ID] = true
		if !r.On {
			continue
		}
		if id := protected[r.Domain]; id != "" && id != r.ID {
			return fmt.Errorf("use a dedicated domain for protected site %s", r.Domain)
		}
		for _, h := range reserved {
			if r.Named() && strings.EqualFold(r.Domain, strings.TrimSuffix(h, ".")) {
				return fmt.Errorf("%s is reserved by loft", h)
			}
		}
		if r.Kind == "ip" {
			for _, k := range []string{"addr/" + r.Bind, "member/" + r.Member} {
				k += "/" + strconv.Itoa(r.Protocol)
				if raw[k] {
					return errors.New("IP protocol already in use")
				}
				raw[k] = true
			}
			continue
		}
		add := func(proto string, p int, mode, name string) error {
			if p == 443 && (proto != "tcp" || mode != "tls") || p == 80 && proto == "tcp" && mode != "http" {
				return fmt.Errorf("%s/%d is reserved by loft", proto, p)
			}
			k := fmt.Sprintf("%s:%d/%s", r.Bind, p, proto)
			m := sockets[k]
			if m == nil {
				m = map[string]bool{}
				sockets[k] = m
			}
			if len(m) > 0 && (!m["/"+mode] || m[name] || name == "") {
				return fmt.Errorf("conflicting rule for %s %s", k, name)
			}
			m["/"+mode], m[name] = true, true
			return nil
		}
		if r.Redirect {
			if err := add("tcp", 80, "http", r.Domain); err != nil {
				return err
			}
		}
		for p := r.From; p <= r.End(); p++ {
			if r.Kind != "udp" {
				mode := "raw"
				if r.Kind == "http" {
					mode = "http"
				} else if r.Named() {
					mode = "tls"
				}
				if err := add("tcp", p, mode, r.Domain); err != nil {
					return err
				}
			}
			if r.Kind == "udp" || r.Kind == "both" {
				if err := add("udp", p, "raw", ""); err != nil {
					return err
				}
			}
		}
	}
	if len(sockets) > 512 {
		return errors.New("too many listeners")
	}
	return nil
}
func (p KeyPair) Certificate(host string) (tls.Certificate, error) {
	cert, err := tls.X509KeyPair([]byte(p.Chain), []byte(p.Key))
	if err != nil {
		return cert, err
	}
	if cert.Leaf == nil || cert.Leaf.VerifyHostname(host) != nil || time.Now().Before(cert.Leaf.NotBefore) || time.Now().After(cert.Leaf.NotAfter) {
		return cert, fmt.Errorf("no valid certificate for %s", host)
	}
	return cert, nil
}

// Target limits manual destinations to assigned addresses and explicit member LANs.
// Never fall back to a socket on the server when a peer is offline.
func Target(n *netconf.Network, r Rule) (member, lan string, err error) {
	if n == nil || !n.Enabled {
		return "", "", errors.New("network offline")
	}
	member = r.Member
	if r.IP != "" {
		ip := net.ParseIP(r.IP)
		if n.ContainsIP(ip) {
			for _, m := range n.Members {
				if m.IP == r.IP {
					member = m.ID
					break
				}
			}
		} else {
			best := 0
			for _, route := range n.Routes {
				_, sub, e := net.ParseCIDR(route.Dst)
				if e != nil || !sub.Contains(ip) {
					continue
				}
				bits, _ := sub.Mask.Size()
				if bits == 0 || bits < best {
					continue
				}
				best = bits
				member = route.Member
				if member == "" {
					hop := n.RouteHop(route)
					for _, m := range n.Members {
						if hop != "" && m.IP == hop {
							member = m.ID
							break
						}
					}
				}
			}
			lan = r.IP
		}
	}
	m := n.MemberByID(member)
	if m == nil || !m.Authorized || member == "" {
		return "", "", errors.New("select an authorized member, reserved IP or routed LAN address")
	}
	if m.Multi && r.Device == "" {
		return "", "", errors.New("select a device for this member")
	}
	if r.Device != "" && (r.IP != "" || !ValidDevice(r.Device)) {
		return "", "", errors.New("invalid forwarding device")
	}
	return member, lan, nil
}
