// Package origin serves the node's public HTTPS origin.
// Cover HTML, GET/WS/H2 fronts, splice, and signed roster/lists share one mux.
package origin

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/net/http2"

	"github.com/a3app/loft/internal/cdn"
	"github.com/a3app/loft/internal/config"
	ecrypto "github.com/a3app/loft/internal/crypto"
	"github.com/a3app/loft/internal/metrics"
	"github.com/a3app/loft/internal/netconf"
	"github.com/a3app/loft/internal/transport"
	"github.com/a3app/loft/internal/wire"
	"github.com/a3app/loft/server/origin/cover"
)

// New builds the origin HTTP handler: roster, lists, H2, splice, GET, WebSocket, cover.
func New(cfg *config.ServerConfig, n *netconf.Network) (http.Handler, error) {
	// 1. The overlay switch (member traffic) and the node info that every
	// front sends to clients.
	info := nodeInfo(cfg)
	if n != nil {
		transport.SetNetSwitch(transport.NewOverlay(n))
		if !n.P2PEnabled() {
			info.Caps &^= wire.CapP2P
		}
	}
	// 2. A controller signs the roster (the list of nodes clients may use)
	// and the lists with its key; relays have no controller key.
	if !cfg.IsRelay() {
		priv, err := ecrypto.LoadControllerKey(cfg.ControllerKey)
		if err == nil {
			fl := transport.NewFleet(priv, cfg)
			transport.FleetCtl = fl
			pin := wire.PinOf(priv.Public().(ed25519.PublicKey))
			transport.CurrentPin = func() []byte { return pin }
			if cfg.ControllerKey != "" {
				roll := filepath.Join(filepath.Dir(cfg.ControllerKey), "controller.roll")
				fl.SetKeyRoll(ecrypto.LoadKeyRoll(roll, priv.Public().(ed25519.PublicKey)))
				fl.SetTakeover(ownTakeover(filepath.Join(filepath.Dir(cfg.ControllerKey), "controller.epoch"), priv))
			}
			info.KeyRollFn = fl.KeyRoll
			info.RosterFn = fl.RosterBytes
			info.Caps |= wire.CapRoster
			listsKey = priv
			if blob, ser, hash := signLists(cfg, priv); len(blob) > 0 {
				lists.Store(&signedLists{blob, ser, hash})
				info.ListsFn = currentLists
				info.Caps |= wire.CapLists | wire.CapListsInline
			}
			transport.ListsBlob = currentListsBlob
		}
	}
	// 3. The front servers. The GET front adapts to the CDN in front of the
	// node (edge and CDN profile).
	edge, err := cfg.EdgeByte()
	if err != nil {
		return nil, err
	}
	getProf := getProfile(cfg, edge)
	getFront := transport.NewGETServerProfile(cfg.Token, cfg.GetPath, getProf)
	getFront.Edge = edge
	getFront.Decoy = append([]string(nil), cfg.Decoy...)
	getFront.Info = info
	if n := advertisedH2(cfg.GetH2, edge); n > 1 {
		getFront.H2Conns = n
	}
	getFront.GetDown = wire.ClampGetDown(cfg.GetDown)
	getFront.SetPadMax(cfg.PadMax)
	metrics.SetLive(&metrics.Live{
		Sessions: func() int {
			if o := transport.NetSwitch(); o != nil {
				return o.Len()
			}
			return 0
		},
		GETSessions: getFront.NSessions,
		HoldParked:  transport.HoldParked,
	})
	wss := &transport.WSSServer{Token: []byte(cfg.Token), Decoy: append([]string(nil), cfg.Decoy...), Info: info}
	h2s := &transport.H2Server{Info: info, Path: cfg.H2Path}
	if getFront.Seen == nil {
		getFront.Seen = ecrypto.NewNonces()
	}
	splice := &transport.SpliceServer{Token: []byte(cfg.Token), Seen: getFront.Seen}
	site := coverHandler(cfg.CoverDir)

	// Plain HandlerFunc: Go 1.22+ ServeMux 404s HTTP/2 CONNECT (empty path,
	// :authority is the target). Catch-all CONNECT was an open proxy; splice
	// is only fronts: connect, and every request carries 0x02.
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == cfg.RosterPath:
			serveRoster(w, r)
		case r.Method == http.MethodGet && r.URL.Path == cfg.ListsPath:
			serveLists(w, r)
		case r.Method == http.MethodConnect && h2s.Match(r) && (cfg.HasFront(wire.FrontH2) || cfg.HasFront(wire.FrontL3)):
			h2s.ServeHTTP(w, r)
		case r.Method == http.MethodConnect && cfg.HasFront(wire.FrontConnect):
			splice.ServeHTTP(w, r)
		case cfg.HasFront(wire.FrontGET) && getFront.Match(r.URL.Path):
			getFront.ServeHTTP(w, r)
		case cfg.HasFront(wire.FrontWS) && (r.URL.Path == cfg.WSPath || strings.HasPrefix(r.URL.Path, cfg.WSPath+"/")):
			if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
				wss.ServeHTTP(w, r)
				return
			}
			http.NotFound(w, r)
		default:
			site.ServeHTTP(w, r)
		}
	})
	transport.Hub = h
	return h, nil
}

func getProfile(cfg *config.ServerConfig, edge byte) cdn.Profile {
	getProf := cdn.GenericGET()
	if edge == wire.EdgeTight {
		getProf = cdn.Yandex()
	} else if p, lerr := cdn.Lookup(cfg.CDN); lerr == nil && strings.TrimSpace(cfg.CDN) != "" {
		getProf = p
	}
	// A larger request window requires an explicit direct-origin opt-in.
	// Named CDN profiles and tight edges retain their own ceilings.
	if edge == wire.EdgePlain && strings.TrimSpace(cfg.CDN) == "" && cfg.GetInflight > 0 {
		getProf.Inflight = min(cfg.GetInflight, wire.PlainGETMax)
	}
	return getProf
}

// advertisedH2 is the Status h2_conns byte. 0 leaves the client on one HTTP/2.
// Tight with get_h2 unset asks for four. One TCP through Yandex sat upload
// around 2–3 Mbit. Two TCPs at the same inflight 16 measured about 5–6 Mbit.
// Inflight stays 16 across the pool; 32 requests on two TCPs did not go faster.
// Explicit get_h2: 1 stays one. A set count above 1 is capped at 4.
func advertisedH2(getH2 int, edge byte) byte {
	if getH2 > 1 {
		if getH2 > 4 {
			getH2 = 4
		}
		return byte(getH2)
	}
	if getH2 == 0 && edge == wire.EdgeTight {
		return 4
	}
	return 0
}

// nodeInfo fills Status fields shared by every front on this node.
func nodeInfo(cfg *config.ServerConfig) transport.NodeInfo {
	var mask *transport.Mask
	if cfg.Mask && len(cfg.Decoy) > 0 {
		mask = transport.NewMask([]byte(cfg.Token), transport.MaskIdentity(cfg.Decoy, cfg.Advertise))
	}
	var pub []byte
	if mask != nil {
		pub = mask.Public()
	}
	return transport.NodeInfo{
		Token:       []byte(cfg.Token),
		Decoy:       append([]string(nil), cfg.Decoy...),
		Advertise:   cfg.Advertise,
		Caps:        transport.ServerCaps(cfg, mask != nil),
		MaskPub:     pub,
		Replicas:    append([]string(nil), cfg.Replicas...),
		CanaryFlags: cfg.Canary.Flags(),
		CanaryPad:   cfg.Canary.Pad16(),
		QuicALPN:    cfg.QuicALPN,
		Roster:      nil,
		GetPath:     cfg.GetPath,
		WSPath:      cfg.WSPath,
		H2Path:      cfg.H2Path,
		H3Path:      cfg.H3Path,
	}
}

// Listen serves HTTPS on cfg.Listen. Without cert/key it is plaintext HTTP.
func Listen(cfg *config.ServerConfig, h http.Handler) error {
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		ConnContext:       transport.OriginConnContext,
	}
	if cfg.CertFile == "" || cfg.KeyFile == "" {
		return srv.ListenAndServe()
	}
	cert, err := tls.LoadX509KeyPair(cfg.CertFile, cfg.KeyFile)
	if err != nil {
		return err
	}
	srv.TLSConfig = &tls.Config{
		MinVersion:   tls.VersionTLS13,
		NextProtos:   []string{"h2", "http/1.1"},
		Certificates: []tls.Certificate{cert},
	}
	transport.EnableIPFallback(srv.TLSConfig, cfg.KeyFile)
	transport.EnableHTTP2ExtendedConnect()
	_ = http2.ConfigureServer(srv, transport.H2HTTPServer())
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	ln = transport.TuneListener(ln)
	var mask *transport.Mask
	if cfg.Mask && len(cfg.Decoy) > 0 {
		mask = transport.NewMask([]byte(cfg.Token), transport.MaskIdentity(cfg.Decoy, cfg.Advertise))
	}
	ln = transport.WrapDecoyMask(ln, []byte(cfg.Token), cfg.Decoy, mask, h,
		transport.PublicSNIs(cfg.Advertise, cfg.CertFile)...)
	transport.ApplyCDNPeers(ln, cfg.CDNPeers)
	transport.ApplyDecoyProxy(ln, cfg.DecoyProxy)
	return srv.Serve(tls.NewListener(ln, srv.TLSConfig))
}

// ListenAll serves TCP HTTPS and UDP QUIC/H3 on the same port.
func ListenAll(cfg *config.ServerConfig, h http.Handler) error {
	if cfg.IsRelay() {
		return transport.RunRelay(context.Background(), cfg)
	}
	errc := make(chan error, 2)
	info := nodeInfo(cfg)
	if transport.FleetCtl != nil {
		info.RosterFn = transport.FleetCtl.RosterBytes
		info.Caps |= wire.CapRoster
	}
	if l := lists.Load(); l != nil && len(l.blob) > 0 {
		info.ListsFn = currentLists
		info.Caps |= wire.CapLists | wire.CapListsInline
	}
	// UDP only when it will actually serve: quic/h3, or a decoy splice.
	// ListenUDP returns nil at once when those fronts are off; treating that
	// as ListenAll success used to exit main and kill the TCP origin.
	udp := cfg.CertFile != "" && cfg.KeyFile != "" &&
		(cfg.HasFront(wire.FrontQUIC) || cfg.HasFront(wire.FrontH3) || len(cfg.Decoy) > 0)
	if udp {
		go func() {
			if len(cfg.Decoy) > 0 {
				errc <- transport.ListenUDPDecoy(cfg.Listen, cfg.CertFile, cfg.KeyFile, info, cfg.EnabledFronts(), cfg.Decoy[0])
				return
			}
			errc <- transport.ListenUDP(cfg.Listen, cfg.CertFile, cfg.KeyFile, info, cfg.EnabledFronts())
		}()
	}
	go func() { errc <- Listen(cfg, h) }()
	return <-errc
}

// lists is the signed lists payload, swapped by ReloadLists.
type signedLists struct {
	blob   []byte
	serial uint64
	hash   []byte
}

var (
	lists    atomic.Pointer[signedLists]
	listsKey ed25519.PrivateKey
)

// currentLists returns the serial and hash of the signed lists now in
// force (0 and nil before any). The node advertises them in its info reply,
// so a client can tell whether its copy of the lists is stale.
func currentLists() (uint64, []byte) {
	if l := lists.Load(); l != nil {
		return l.serial, l.hash
	}
	return 0, nil
}

// currentListsBlob returns the serial and the whole signed lists payload,
// for transport to send to clients that ask for the lists themselves.
func currentListsBlob() (uint64, []byte) {
	if l := lists.Load(); l != nil {
		return l.serial, l.blob
	}
	return 0, nil
}

// ReloadLists re-signs cfg.Lists (on SIGHUP). Lists that appear on a node
// that started without any are served, but clients learn of them only
// after a restart (the capability is set at start).
func ReloadLists(cfg *config.ServerConfig) {
	if listsKey == nil {
		return
	}
	blob, ser, hash := signLists(cfg, listsKey)
	lists.Store(&signedLists{blob, ser, hash})
}

// signLists encodes and Ed25519-signs the controller address lists.
func signLists(cfg *config.ServerConfig, priv ed25519.PrivateKey) ([]byte, uint64, []byte) {
	if len(cfg.Lists) == 0 {
		return nil, 0, nil
	}
	names := make([]string, 0, len(cfg.Lists))
	for n := range cfg.Lists {
		names = append(names, n)
	}
	sort.Strings(names)
	l := wire.Lists{Serial: uint64(time.Now().Unix())}
	if l.Serial == 0 {
		l.Serial = 1
	}
	for _, n := range names {
		wireName := n
		if n == "@" {
			wireName = ""
		}
		al := wire.AddrList{Name: wireName}
		for _, s := range cfg.Lists[n] {
			a := wire.ParseListEntry(s)
			if a.Kind != 0 && a.Val != "" {
				al.Entries = append(al.Entries, a)
			}
		}
		if len(al.Entries) == 0 && wireName == "" {
			continue
		}
		l.Sets = append(l.Sets, al)
	}
	l = ecrypto.SignLists(priv, l)
	h := l.Hash()
	return l.Encode(), l.Serial, h[:]
}

// serveLists writes the signed lists as a JSON manifest.
func serveLists(w http.ResponseWriter, r *http.Request) {
	cur := lists.Load()
	if cur == nil || len(cur.blob) == 0 {
		http.NotFound(w, r)
		return
	}
	l, err := wire.DecodeLists(cur.blob)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	b, err := l.ManifestJSON()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

// serveRoster writes the signed fleet roster as a JSON manifest.
func serveRoster(w http.ResponseWriter, r *http.Request) {
	var raw []byte
	if transport.FleetCtl != nil {
		raw = transport.FleetCtl.RosterBytes()
	}
	if len(raw) == 0 {
		http.NotFound(w, r)
		return
	}
	ros, err := wire.DecodeRoster(raw)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	b, err := ros.ManifestJSONRoll(transport.FleetCtl.KeyRoll())
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

// coverHandler serves CoverDir if it is a directory, else the embedded cover site.
func coverHandler(dir string) http.Handler {
	if dir != "" {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return http.FileServer(http.Dir(dir))
		}
	}
	return cover.Handler()
}

// ownTakeover reads this controller's Takeover. One signed by an earlier
// controller key (the key changed since the promotion) is signed again with
// the current key, keeping its generation, so relays that follow the new
// key still accept it.
func ownTakeover(path string, priv ed25519.PrivateKey) []byte {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	t, err := wire.DecodeTakeover(b)
	if err != nil {
		return nil
	}
	if t.Verify(priv.Public().(ed25519.PublicKey)) != nil {
		t.Sign(priv)
		b = t.Encode()
		_ = os.WriteFile(path, b, 0o600)
	}
	return b
}
