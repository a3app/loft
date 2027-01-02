package transport

// Client roster fetch: GET public manifest, verify Ed25519, pin controller_pub.
//
// The roster is the controller-signed list of live fronts and relays. A
// client normally gets it inside Status, but a fresh client has no session
// yet. So the roster is also published as a plain JSON file ("manifest") on
// a public URL, typically behind a CDN. HTTPS authenticates the origin
// during first use. Every manifest must also have a valid signature.

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/a3app/loft/internal/config"
	"github.com/a3app/loft/internal/protect"
	"github.com/a3app/loft/internal/wire"
)

// ParseControllerPub decodes a 32-byte controller Ed25519 key from hex or base64.
func ParseControllerPub(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if b, err := hex.DecodeString(s); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil && len(b) == 32 {
		return b, nil
	}
	return nil, fmt.Errorf("controller_pub: want 32 bytes")
}

// fetchManifest applies the same trust policy to the roster and address
// lists. Either one can establish the controller pin on first use.
func fetchManifest(ctx context.Context, rawURL string, timeout time.Duration, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil || req.URL.Hostname() == "" || req.URL.User != nil {
		return nil, fmt.Errorf("invalid manifest URL")
	}
	switch req.URL.Scheme {
	case "https":
	case "http":
		if len(PinnedControllerPub()) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("HTTP manifest requires a pinned controller key")
		}
	default:
		return nil, fmt.Errorf("unsupported manifest URL scheme")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", chromeUA)
	tr := &http.Transport{
		TLSClientConfig:   &tls.Config{MinVersion: tls.VersionTLS12},
		DialContext:       protect.DialContext,
		DisableKeepAlives: true,
	}
	// Use a single request so a redirect cannot change the trusted origin.
	res, err := tr.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("manifest fetch: HTTP %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("manifest exceeds %d bytes", limit)
	}
	return b, nil
}

// FetchRoster GETs a public roster JSON manifest, verifies it, and stores the roster.
func FetchRoster(ctx context.Context, url string) error {
	b, err := fetchManifest(ctx, url, 8*time.Second, 64<<10)
	if err != nil {
		return err
	}
	RememberKeyRoll(wire.ManifestRoll(b))
	r, err := wire.ParseManifest(b)
	if err != nil {
		return err
	}
	if err := r.Verify(); err != nil {
		return err
	}
	if !RememberRoster(r.Encode()) {
		return fmt.Errorf("roster: controller_pub required (set controller_pub or tofu: true)")
	}
	return nil
}

// BootstrapRoster pins controller_pub then fetches from bootstrap and CDN
// manifest URLs. Direct (non-CDN) node origins are skipped: a GET without sid
// is spliced to decoy and hangs until the 8s timeout. A roster already held
// from Status is enough for reconnect.
// Empty controller_pub refuses the roster unless cfg.Tofu (trust first valid signer).
func BootstrapRoster(ctx context.Context, cfg *config.ClientConfig) {
	if cfg == nil {
		return
	}
	pub, err := ParseControllerPub(cfg.ControllerPub)
	AllowTOFU(err == nil && len(pub) == 0 && cfg.Tofu)
	if err != nil {
		return
	}
	if len(pub) == ed25519.PublicKeySize {
		PinControllerPub(pub)
	} else if cfg.Tofu {
		if pub := loadPersistedPub(); len(pub) == 32 {
			PinControllerPub(pub)
		}
	}
	replayStoredRolls()
	if len(CachedRoster()) > 0 {
		return
	}
	decoy := decoyNodeHosts(cfg)
	urls := []string{}
	if cfg.Bootstrap != "" && !skipPublicFetch(cfg.Bootstrap, decoy) {
		urls = append(urls, cfg.Bootstrap)
	}
	path := "/static/v3/manifest.json"
	seen := map[string]struct{}{}
	for _, u := range urls {
		seen[u] = struct{}{}
	}
	for _, o := range cfg.Outbounds {
		if o.CDN == "" || o.URL == "" {
			continue
		}
		base := httpOriginURL(o.URL)
		if base == "" {
			continue
		}
		urls = appendPublicURL(urls, seen, strings.TrimRight(base, "/")+path, decoy)
	}
	for _, u := range urls {
		cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		err := FetchRoster(cctx, u)
		cancel()
		if err == nil {
			return
		}
	}
}

// httpOriginURL is the scheme://host[:port] of raw, with ws/wss mapped to
// http/https, or "" when raw has no host.
func httpOriginURL(raw string) string {
	s := strings.TrimSpace(raw)
	switch {
	case strings.HasPrefix(s, "wss://"):
		s = "https://" + strings.TrimPrefix(s, "wss://")
	case strings.HasPrefix(s, "ws://"):
		s = "http://" + strings.TrimPrefix(s, "ws://")
	}
	u, err := parseURL(s)
	if err != nil || u.Host == "" {
		return ""
	}
	scheme := u.Scheme
	if scheme == "" {
		scheme = "https"
	}
	return scheme + "://" + u.Host
}

// originHostPort is host:port of raw, defaulting https to 443 and http to 80.
func originHostPort(raw string) string {
	base := httpOriginURL(raw)
	if base == "" {
		return ""
	}
	u, err := parseURL(base)
	if err != nil {
		return ""
	}
	host := u.Hostname()
	if host == "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "http" {
			port = "80"
		} else {
			port = "443"
		}
	}
	return net.JoinHostPort(host, port)
}

// decoyNodeHosts is host:port that must not take a sid-less GET.
// CDN == "" is the node. -cdn stamped on the node URL is still the node
// when another outbound (the edge) has a different host: directNodeURL
// is skipped too. Unauthenticated TLS to the node is spliced to decoy
// and the GET sits until the client timeout.
func decoyNodeHosts(cfg *config.ClientConfig) map[string]struct{} {
	m := map[string]struct{}{}
	if cfg == nil {
		return m
	}
	direct := originHostPort(directNodeURL())
	other := false
	for _, o := range cfg.Outbounds {
		hp := originHostPort(o.URL)
		if hp == "" {
			continue
		}
		if o.CDN == "" {
			m[hp] = struct{}{}
		}
		if direct != "" && hp != direct {
			other = true
		}
	}
	if direct != "" && other {
		m[direct] = struct{}{}
	}
	return m
}

// appendPublicURL adds raw unless it is empty, already listed, or a node origin.
func appendPublicURL(urls []string, seen map[string]struct{}, raw string, decoy map[string]struct{}) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || skipPublicFetch(raw, decoy) {
		return urls
	}
	if _, ok := seen[raw]; ok {
		return urls
	}
	seen[raw] = struct{}{}
	return append(urls, raw)
}

// skipPublicFetch reports whether url points at a node origin from decoy.
func skipPublicFetch(url string, decoy map[string]struct{}) bool {
	hp := originHostPort(url)
	if hp == "" {
		return false
	}
	_, ok := decoy[hp]
	return ok
}

// applyRosterIdentity copies decoy SNI and mask_pub from a matching roster
// relay onto addr so the first ClientHello is dest-shaped.
// "Dest-shaped" means the ClientHello uses the decoy site's name as SNI and
// carries the sid v3 mark for that node's mask key, so to the network it
// looks like a visit to the decoy site. With no host match, the first entry
// that has a decoy or mask key (or the controller itself, id "self") is used.
func applyRosterIdentity(addr, urlHost string) {
	urlHost = strings.ToLower(strings.TrimSpace(urlHost))
	var fallback wire.RelayInfo
	var found bool
	for _, e := range CachedRoster() {
		eh := ""
		if u, err := parseURL(e.URL); err == nil {
			eh = strings.ToLower(u.Hostname())
		}
		if eh != "" && eh == urlHost {
			applyRelayIdentity(addr, e)
			return
		}
		if !found && (e.ID == "self" || e.Decoy != "" || len(e.MaskPub) == 32) {
			fallback = e
			found = true
		}
	}
	if found {
		applyRelayIdentity(addr, fallback)
	}
}

// applyRelayIdentity remembers e's decoy name and mask key for addr.
func applyRelayIdentity(addr string, e wire.RelayInfo) {
	if e.Decoy != "" {
		RememberDecoy(addr, []string{e.Decoy})
	}
	if len(e.MaskPub) == 32 {
		RememberMaskPub(addr, e.MaskPub)
	}
}
