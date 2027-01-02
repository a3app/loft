// Command loft-core is the GUI helper: GET/WS/H2/QUIC/H3/L3 front, SOCKS5, and
// in-process or loft-priv TUN. It prints STATUS lines on stdout.
//
// The desktop apps start loft-core.exe on Windows and loft-front elsewhere.
// The process connects to the server over one or more "fronts" (ways of
// packing loft traffic into HTTPS:
// get, ws, h2, quic, h3, l3), or speaks SSTP, VLESS or Trojan to a foreign
// server, and gives the apps a local SOCKS5 port and optionally a TUN device
// (a virtual network card that captures all traffic). loft-priv is the small
// privileged helper that creates the TUN and passes its file descriptor here
// over a unix socket. The app reads the STATUS lines (state, overlay IP,
// byte rates) to draw its window.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/a3app/loft/clients/go/inbound"
	"github.com/a3app/loft/internal/cdn"
	"github.com/a3app/loft/internal/config"
	ecrypto "github.com/a3app/loft/internal/crypto"
	"github.com/a3app/loft/internal/protect"
	"github.com/a3app/loft/internal/sstp"
	"github.com/a3app/loft/internal/transport"
	"github.com/a3app/loft/internal/trojan"
	"github.com/a3app/loft/internal/vless"
	"github.com/a3app/loft/internal/wire"
)

// frontDecoy, frontPBK and frontSNI are -decoy / -pbk / -sni for direct loft fronts.
var frontDecoy, frontPBK, frontSNI string

// Per-front CLI paths. Empty uses outboundFor defaults / GET-cover remap.
var frontWSPath, frontH2Path, frontH3Path string

// statusFront is the live bulk front Supervise last handed the GUI (STATUS front=).
var statusFrontMu sync.Mutex
var statusFront string

// frontH2MaxAgeMS is -h2-max-age in milliseconds (0 = keep HTTP/2 until error).
var frontH2MaxAgeMS int

// Matches LOFT_KEY in the Windows GUI, including space for its terminator.
// The GUI writes the complete key into a 4096-byte pipe before launch.
const desktopTokenBuffer = 2048

// Older GUIs close stdin after the key. A framed key leaves the same
// private pipe available to the existing SOCKS control reader.
func desktopHandshake(r io.Reader, size int) (string, error) {
	if size == 0 {
		return readDesktopToken(r)
	}
	if size < 1 || size >= desktopTokenBuffer {
		return "", errors.New("invalid desktop key size")
	}
	key, err := readDesktopToken(io.LimitReader(r, int64(size)))
	if err != nil || len(key) != size {
		return "", errors.New("incomplete desktop key")
	}
	return key, nil
}

func readDesktopToken(r io.Reader) (string, error) {
	b, err := io.ReadAll(io.LimitReader(r, desktopTokenBuffer))
	defer clear(b)
	if err != nil || len(b) == 0 || len(b) >= desktopTokenBuffer || strings.ContainsAny(string(b), "\x00\r\n") {
		return "", errors.New("invalid desktop key")
	}
	return string(b), nil
}

// main connects a loft front and serves SOCKS5 and optional TUN for the GUI.
func main() {
	prefix := "loft-front:"
	if runtime.GOOS == "windows" {
		prefix = "loft-core:"
	}
	token := flag.String("token", "", "member key")
	rawURL := flag.String("url", "", "front URL")
	kind := flag.String("type", "auto", "get | ws | h2 | quic | h3 | l3 | all | get,ws,h2 | loft-vless | loft-trojan | loft-ss | sstp | vless | trojan | auto")
	helloFronts := flag.String("fronts", "", "Hello mux fronts; empty = outbound types. Comma -type still rotates.")
	path := flag.String("path", "", "GET path; empty get is "+config.DefaultGETPath)
	wsPath := flag.String("ws-path", "", "WS path; empty is "+config.DefaultWSPath)
	h2Path := flag.String("h2-path", "", "H2 CONNECT path; empty remaps GET cover to "+config.DefaultH2Path)
	h3Path := flag.String("h3-path", "", "H3 CONNECT path; empty same as h2")
	user := flag.String("user", "", "SSTP username")
	insecure := flag.Bool("insecure", false, "SSTP: skip TLS verify")
	pap := flag.Bool("pap", false, "SSTP: allow PAP and CHAP-MD5")
	sni := flag.String("sni", "", "TLS ServerName for overlay and SSTP/VLESS/Trojan")
	socks := flag.String("socks", config.DebugSOCKS5, "SOCKS5 listen; empty/off to disable")
	cdnName := flag.String("cdn", "", "edge profile: yandex | cloudflare")
	innerName := flag.String("inner", "", "data cipher ask: clear | chacha | aes | aegis | hiae; empty = chacha")
	ccName := flag.String("cc", "", "congestion control ask: off | bbr | fixed; empty = off")
	ccUp := flag.Uint("cc-up", 0, "fixed: upload rate, Mbit/s")
	ccDown := flag.Uint("cc-down", 0, "fixed: download rate, Mbit/s")
	disorder := flag.Bool("disorder", false, "experimental: send the start of ClientHello with TTL 1 so DPI misses the SNI")
	l3Shape := flag.Bool("l3-shape", false, "experimental: shape the l3 front against TLS-in-TLS detection")
	edgeURL := flag.String("edge", "", "CDN URL for the first GET; other fronts use -url")
	decoy := flag.String("decoy", "", "direct-path decoy SNI (dest hostname)")
	pbk := flag.String("pbk", "", "node X25519 public, hex or base64url")
	tun := flag.String("tun", "", "TUN device; empty = off, auto = create (needs root)")
	tunNoexec := flag.Bool("tun-noexec", false, "attach named TUN, skip addr/routes/DNS")
	tunSock := flag.String("tun-sock", "", "unix socket; loft-priv sends utun fd")
	tunPipe := flag.String("tun-pipe", "", "named pipe of length-prefixed IP packets; address and routes stay outside")
	probe := flag.Bool("probe", false, "handshake then exit")
	muxOn := flag.Bool("mux", true, "inner mux; false = HTTP/2 CONNECT splice")
	verbose := flag.Bool("v", false, "SSTP: packet and DNS traces on stderr")
	dnsList := flag.String("dns", "", "SSTP DNS IPv4, comma/space; empty = IPCP then PPP gateway")
	dnsReplace := flag.Bool("dns-replace", false, "SSTP: use only -dns, skip IPCP and gateway")
	instanceFile := flag.String("instance-file", "", "persist overlay instance_id (one file per GUI profile)")
	ifName := flag.String("if", "", "outbound interface or local IP")
	driveOn := flag.Bool("drive", false, "drive-debug log (handoff, stall, handshake)")
	traceFile := flag.String("trace", "", "drive log file; implies -drive")
	h2MaxAge := flag.Duration("h2-max-age", 0, "GET HTTP/2 recycle; 0 keep until error")
	managed := flag.Bool("managed", false, "Windows desktop owns the reconnect schedule")
	retry := flag.Uint("retry", 0, "desktop retry number")
	nodeIPs := flag.String("node-ipv4", "", "IPv4 addresses confirmed by the tunnel service")
	edgeIPs := flag.String("edge-ipv4", "", "edge IPv4 addresses confirmed by the tunnel service")
	var tokenStdin bool
	var tokenSize int
	if runtime.GOOS == "windows" {
		flag.IntVar(&tokenSize, "token-size", 0, "desktop pipe key length before SOCKS commands")
		flag.BoolVar(&tokenStdin, "token-stdin", false, "read the member key from the Windows desktop pipe")
		flag.StringVar(&socksIPURL, "socks-ip-url", "", "look up egress IP through local SOCKS5")
	}
	flag.Parse()
	if tokenStdin {
		key, err := desktopHandshake(os.Stdin, tokenSize)
		if tokenSize == 0 {
			_ = os.Stdin.Close()
		}
		if err != nil || *token != "" || !*managed {
			fmt.Fprintln(os.Stderr, prefix, "invalid desktop key input")
			os.Exit(2)
		}
		*token = key
	}
	if *h2MaxAge > 0 {
		frontH2MaxAgeMS = int(h2MaxAge.Milliseconds())
	}
	if err := protect.BindUplink(*ifName); err != nil {
		fmt.Fprintln(os.Stderr, prefix, "-if:", err)
		os.Exit(2)
	}
	if s := protect.Bound(); s != "" {
		fmt.Fprintf(os.Stderr, "if %s\n", s)
	}
	if *traceFile != "" {
		*driveOn = true
	}
	var drv *transport.Drive
	if *driveOn {
		logPath := *traceFile
		if logPath == "" {
			logPath = transport.DefaultDriveLog()
		}
		var err error
		drv, err = transport.OpenDriveLog(logPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, prefix, "-trace:", err)
			os.Exit(2)
		}
		defer func() {
			drv.Event("STOP")
			_ = drv.Close()
		}()
		transport.SetDrive(drv)
		drv.SetFront(*rawURL)
		fmt.Fprintf(os.Stderr, "drive log %s\n", logPath)
		start := []string{"if=" + protect.Bound(), "url=" + *rawURL, "type=" + *kind}
		if s := strings.TrimSpace(*edgeURL); s != "" {
			start = append(start, "edge="+s)
		}
		drv.Event("START", start...)
	}
	frontDecoy = strings.TrimSpace(*decoy)
	frontPBK = strings.TrimSpace(*pbk)
	frontSNI = strings.TrimSpace(*sni)
	frontWSPath = strings.TrimSpace(*wsPath)
	frontH2Path = strings.TrimSpace(*h2Path)
	frontH3Path = strings.TrimSpace(*h3Path)
	if strings.EqualFold(*kind, "auto") {
		switch {
		case strings.HasPrefix(strings.ToLower(*rawURL), "vless://"):
			*kind = "vless"
		case strings.HasPrefix(strings.ToLower(*rawURL), "trojan://"):
			*kind = "trojan"
		}
	}
	if strings.EqualFold(*kind, "vless") || strings.EqualFold(*kind, "trojan") {
		if *rawURL == "" {
			fmt.Fprintln(os.Stderr, prefix, "-url required")
			os.Exit(2)
		}
	} else if *token == "" || *rawURL == "" {
		fmt.Fprintln(os.Stderr, prefix, "-token and -url required")
		os.Exit(2)
	}
	if *instanceFile == "" && *rawURL != "" &&
		!strings.EqualFold(*kind, "sstp") && !strings.EqualFold(*kind, "vless") && !strings.EqualFold(*kind, "trojan") {
		if u, err := url.Parse(*rawURL); err == nil {
			*instanceFile = transport.DefaultInstanceFile(u.Hostname())
		}
	}
	if *instanceFile != "" {
		transport.SetInstanceFile(*instanceFile)
	}

	// The context ends on Ctrl-C or SIGTERM; everything below stops with it.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *managed {
		if runtime.GOOS != "windows" {
			status("fatal", "Windows desktop required", "", false)
			return
		}
		if *ifName == "" {
			go watchUplink(ctx, stop, protect.UplinkKey)
		}
		if err := protect.ConfigureDesktop(ctx, *rawURL, *edgeURL, *nodeIPs, *edgeIPs, *tunPipe != "", *retry); err != nil {
			var dns *net.DNSError
			if errors.As(err, &dns) || errors.Is(err, context.DeadlineExceeded) {
				status("error", "DNS "+protect.Result(err), "", false)
			} else {
				status("fatal", "Invalid endpoint configuration", "", false)
			}
			return
		}
		transport.ResumeDialOrder(*retry)
	}

	// SSTP, VLESS and Trojan are not loft protocols and have their own loops.
	if strings.EqualFold(*kind, "sstp") {
		runSSTP(ctx, *rawURL, *user, *token, *socks, *tunSock, *tunPipe, *probe, *insecure, *pap, *sni, *verbose, *dnsList, *dnsReplace)
		return
	}
	if strings.EqualFold(*kind, "vless") {
		runVLESS(ctx, *rawURL, *token, *socks, *tunSock, *tunPipe, *probe, *insecure, *sni)
		return
	}
	if strings.EqualFold(*kind, "trojan") {
		runTrojan(ctx, *rawURL, *token, *socks, *tunSock, *tunPipe, *probe, *insecure, *sni)
		return
	}

	// Build the loft client config from the flags and check the cipher and
	// congestion-control asks before dialing anything.
	status("connecting", "", "", false)

	cfg := frontConfig(*token, *rawURL, *kind, *path, *muxOn, *cdnName)
	cfg.Inner = strings.TrimSpace(*innerName)
	if set, id, err := cfg.InnerAsk(); err != nil {
		fmt.Fprintln(os.Stderr, prefix, err)
		os.Exit(2)
	} else if id == wire.InnerHiAE && !ecrypto.HiAEEnabled() {
		fmt.Fprintln(os.Stderr, prefix, "inner hiae: compile with -tags hiae")
		os.Exit(2)
	} else {
		transport.SetClientInner(set, id)
	}
	cfg.CC, cfg.CCUpMbps, cfg.CCDownMbps = strings.TrimSpace(*ccName), uint32(*ccUp), uint32(*ccDown)
	cfg.Disorder, cfg.L3Shape = *disorder, *l3Shape
	if _, _, _, err := cfg.CCAsk(); err != nil {
		fmt.Fprintln(os.Stderr, prefix, err)
		os.Exit(2)
	}
	if s := strings.TrimSpace(*helloFronts); s != "" {
		cfg.Fronts = parseKindList(s)
	}
	// -fronts is the mux set Supervise tries. -edge is a GET inserted in
	// front of that set. WS, H2, QUIC, H3 and the fallback GET keep -url.
	addEnabledFronts(cfg)
	if err := config.PinEdgeGET(cfg, *edgeURL); err != nil {
		fmt.Fprintln(os.Stderr, prefix, err)
		os.Exit(2)
	}
	// -url is the node. Edge GET dials the CDN; ws/h2/quic/h3 and mask_pub
	// stay on the node address.
	transport.SetDirectNode(*rawURL)
	for _, o := range cfg.Outbounds {
		transport.NoteOutbound(o)
	}
	if *probe {
		probeOutbounds(ctx, cfg, !multiKind(*kind))
		return
	}

	// The Holder is what SOCKS5 and TUN dial through. Supervise swaps the live
	// front inside it on every reconnect, so local connections survive.
	h := &transport.Holder{}
	defer h.Close()
	// atomic.Value rejects a second concrete type. get then h3 is a panic.
	var liveMu sync.Mutex
	var liveRaw transport.Dialer
	onSwitch = func() {
		liveMu.Lock()
		d := liveRaw
		liveMu.Unlock()
		if d == nil {
			fmt.Fprintln(os.Stderr, "switch: no front")
			return
		}
		fmt.Fprintln(os.Stderr, "switch: drop live front")
		_ = d.Close()
	}
	// SOCKS binds after the first overlay. Binding at start lets curl
	// CONNECT while Holder is still empty: Open waits 8s then ErrClosed.
	socksGate := inbound.NewSocksGate(h)
	go watchSOCKS(ctx, socksGate)
	defer socksGate.Close()

	// TUN state. bringTUN runs after each (re)connect: the first time it
	// creates the device (named pipe, existing device or a new one), later it
	// only re-attaches the Holder.
	var (
		tunMu   sync.Mutex
		tunDev  *inbound.Device
		tunLive atomic.Bool
		resumes atomic.Uint64
	)
	exclude := hostsOf(cfg, *rawURL)
	bringTUN := func() {
		ip := transport.OverlayIP()
		if ip == "" {
			if *tunPipe != "" {
				status("error", "tunnel address missing", "", false)
				stop()
			}
			return
		}
		tunMu.Lock()
		defer tunMu.Unlock()
		if tunDev != nil {
			// After a reconnect the node may have given another overlay
			// address; the interface must take it before traffic flows,
			// or the system drops every reply sent to the new address.
			if err := tunDev.Readdress(ip); err != nil {
				fmt.Fprintf(os.Stderr, "tun readdress %s: %v\n", ip, err)
			}
			tunDev.Attach(h)
			return
		}
		if *tunPipe != "" {
			var err error
			tunDev, err = startPipe(*tunPipe, ip, h, stop)
			if err != nil {
				status("error", err.Error(), "", false)
				stop()
				return
			}
			tunLive.Store(true)
			return
		}
		if *tun == "" {
			return
		}
		var (
			c   *inbound.Device
			err error
		)
		if *tunNoexec {
			c, err = inbound.AttachTUN(*tun, ipCIDR(ip), h)
		} else {
			c, err = inbound.StartTUN(*tun, ipCIDR(ip), false, h, exclude)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "tun: %v\n", err)
			return
		}
		tunDev = c
		tunLive.Store(true)
		fmt.Fprintf(os.Stderr, "tun up %s\n", *tun)
	}
	defer func() {
		tunMu.Lock()
		c := tunDev
		tunDev = nil
		tunMu.Unlock()
		_ = c.Close()
	}()

	// With -tun-sock, loft-priv creates the utun and sends its fd over the
	// socket; the device starts as soon as the fd arrives.
	if *tunSock != "" {
		ln, err := inbound.ListenTUNSock(*tunSock)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tun sock: %v\n", err)
		} else {
			defer ln.Close()
			go func() {
				fd, name, err := inbound.AcceptTUNFD(ln)
				if err != nil {
					fmt.Fprintf(os.Stderr, "tun fd: %v\n", err)
					return
				}
				c, err := inbound.StartTUNFromFD(fd, name, h)
				if err != nil {
					fmt.Fprintf(os.Stderr, "tun: %v\n", err)
					return
				}
				tunMu.Lock()
				tunDev = c
				tunMu.Unlock()
				tunLive.Store(true)
				fmt.Fprintf(os.Stderr, "tun up %s\n", name)
				status("on", "", transport.OverlayIP(), true)
				<-ctx.Done()
			}()
		}
	}

	// Run Supervise: keep one front up, reconnect on network change or stall,
	// and on each new front update the Holder, the TUN and the STATUS line.
	first := make(chan struct{})
	var once sync.Once
	var pathCh <-chan struct{}
	if !*managed {
		pathCh = transport.MergePath(ctx, transport.WatchPath(ctx), transport.WatchStall(ctx, h, drv))
	}
	go func() {
		err := transport.SuperviseOn(ctx, cfg, pathCh, func(d transport.Dialer, o config.Outbound) {
			// Supervise waits on this dialer. The holder may swap in an
			// L3Net wrapper; switch must close the dialer, not the wrapper.
			raw := d
			if live, ok := h.Live().(*inbound.L3Net); ok {
				if p, ok := d.(transport.IPPump); ok {
					live.Swap(d, p)
				} else {
					h.Set(d)
				}
			} else {
				if w, err := inbound.WrapL3(d); err != nil {
					fmt.Fprintf(os.Stderr, "l3 net: %v\n", err)
				} else {
					d = w
				}
				h.Set(d)
			}
			liveMu.Lock()
			liveRaw = raw
			liveMu.Unlock()
			setStatusFront(o.Type)
			ip := transport.OverlayIP()
			bringTUN()
			if *managed && resumes.Load() == 0 {
				path := transport.WatchStall(ctx, h, drv)
				go func() {
					select {
					case <-ctx.Done():
					case <-path:
						fmt.Fprintln(os.Stderr, "session stalled, refreshing connection")
						stop()
					}
				}()
			}
			if *tunPipe != "" {
				if !tunLive.Load() || ctx.Err() != nil {
					stop()
					return
				}
				// A Windows lease belongs to one transport. Let the GUI reopen
				// it with fresh endpoint addresses after a network change.
				go func() {
					select {
					case <-ctx.Done():
					case <-raw.Done():
						fmt.Fprintln(os.Stderr, "tunnel transport closed")
						stop()
					}
				}()
			}
			n := resumes.Add(1)
			if *managed {
				fmt.Fprintf(os.Stderr, "connected front=%s overlay=%s\n", o.Type, ip)
			} else if n == 1 {
				fmt.Fprintf(os.Stderr, "front %s overlay=%s %s\n", o.Type, ip, transport.SessionLine(*rawURL))
			} else {
				fmt.Fprintf(os.Stderr, "resume %s overlay=%s n=%d %s\n", o.Type, ip, n, transport.SessionLine(*rawURL))
			}
			if drv != nil {
				drv.Event("LIVE", fmt.Sprintf("n=%d", n), "type="+o.Type, "overlay="+ip)
			}
			status("on", "", ip, tunLive.Load())
			once.Do(func() { close(first) })
		})
		if err != nil && ctx.Err() == nil {
			if *managed {
				var response wire.Error
				if transport.PermanentDialError(err) && errors.As(err, &response) {
					status("fatal", "server "+response.Code.String(), "", false)
				} else {
					status("error", "connection "+protect.Result(err), "", false)
				}
			} else {
				status("error", err.Error(), "", false)
			}
			stop()
		}
	}()
	// Wait for the first connection, then bind SOCKS and report byte rates.
	select {
	case <-first:
	case <-ctx.Done():
		return
	}
	if !inbound.SocksOff(*socks) {
		bound, err := socksGate.Set(*socks)
		if err != nil {
			if *managed {
				status("fatal", "SOCKS listen "+protect.Result(err), "", false)
			} else {
				status("error", "socks "+err.Error(), "", false)
			}
			os.Exit(2)
		}
		fmt.Fprintf(os.Stderr, "socks5 %s\n", bound)
		reportSocksIP(ctx, bound)
	}
	go spark(ctx, h, &tunLive)
	<-ctx.Done()
}

// multiKind is -type all or a comma list. Those sessions rotate in Supervise.
func multiKind(kind string) bool {
	k := strings.ToLower(strings.TrimSpace(kind))
	return k == "all" || strings.Contains(k, ",")
}

// probeOutbounds handshakes cfg.Outbounds. stopAtFirst returns on the first session.
func probeOutbounds(ctx context.Context, cfg *config.ClientConfig, stopAtFirst bool) {
	if cfg == nil || len(cfg.Outbounds) == 0 {
		status("error", "no front", "", false)
		os.Exit(2)
	}
	failed := 0
	for _, o := range cfg.Outbounds {
		status("connecting", o.Type, "", false)
		d, err := transport.Start(ctx, cfg.Token, o)
		if err != nil {
			failed++
			fmt.Fprintf(os.Stderr, "front %s: %v\n", o.Type, err)
			continue
		}
		ip := transport.OverlayIP()
		setStatusFront(o.Type)
		fmt.Fprintf(os.Stderr, "ok overlay=%s front=%s dns=%s %s\n", ip, o.Type, strings.Join(transport.OverlayDNS(), ","), transport.SessionLine(o.URL))
		_ = d.Close()
		if stopAtFirst {
			status("on", "", ip, false)
			return
		}
	}
	if failed == len(cfg.Outbounds) {
		status("error", "no front", "", false)
		os.Exit(2)
	}
}

// frontOrder is the try-list for -type. Stock public path is GET.
// all and a comma list are the mux fronts Supervise rotates.
// WS fallback is only for an explicit ws URL or -type ws.
func frontOrder(kind, raw string, muxOn, fallback bool) []string {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "all" {
		return append([]string{}, wire.FrontOrder...)
	}
	if strings.Contains(kind, ",") {
		return parseKindList(kind)
	}
	if kind == "auto" {
		kind = ""
	}
	if !muxOn && (kind == "" || kind == "get" || kind == "ws") {
		return []string{"get"}
	}
	switch kind {
	case "get":
		return []string{"get"}
	case "ws":
		if fallback {
			return []string{"ws", "get"}
		}
		return []string{"ws"}
	case "h2", "quic", "h3", "l3":
		return []string{kind}
	case "":
		if strings.HasPrefix(raw, "ws://") || strings.HasPrefix(raw, "wss://") {
			if fallback {
				return []string{"ws", "get"}
			}
			return []string{"ws"}
		}
		return []string{"get"}
	default:
		return []string{kind}
	}
}

// parseKindList keeps known front names, in the order given.
func parseKindList(kind string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range strings.Split(kind, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		f, err := wire.ParseFront(p)
		if err != nil || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	if len(out) == 0 {
		return []string{"get"}
	}
	return out
}

// addEnabledFronts appends mux fronts from cfg.Fronts that -type did not
// already dial. Order is GET, WS, H2, QUIC, H3. Mux-off stays one outbound.
func addEnabledFronts(cfg *config.ClientConfig) {
	if cfg == nil || len(cfg.Fronts) < 2 || len(cfg.Outbounds) == 0 {
		return
	}
	base := cfg.Outbounds[0]
	if base.Mux != nil && !*base.Mux {
		return
	}
	have := map[string]bool{}
	for _, o := range cfg.Outbounds {
		have[strings.ToLower(o.Type)] = true
	}
	want := map[string]bool{}
	for _, f := range cfg.Fronts {
		want[strings.ToLower(f)] = true
	}
	for _, f := range wire.FrontOrder {
		if !want[f] || have[f] {
			continue
		}
		o := outboundFor(base.URL, f, "", base.CDN)
		o.Insecure = base.Insecure
		o.Fingerprint = base.Fingerprint
		o.Decoy = base.Decoy
		o.MaskPub = base.MaskPub
		o.H2MaxAgeMS = base.H2MaxAgeMS
		cfg.Outbounds = append(cfg.Outbounds, o)
		have[f] = true
	}
}

// frontConfig is the in-memory ClientConfig Supervise uses for this helper.
func frontConfig(token, raw, kind, path string, muxOn bool, cdnName string) *config.ClientConfig {
	cfg := &config.ClientConfig{Token: token, Select: "auto"}
	for _, t := range frontOrder(kind, raw, muxOn, false) {
		o := outboundFor(raw, t, path, cdnName)
		if !muxOn {
			f := false
			o.Mux = &f
		}
		cfg.Outbounds = append(cfg.Outbounds, o)
	}
	return cfg
}

// dial tries fronts in frontOrder and returns the first working Dialer.
func dial(ctx context.Context, token, raw, kind, path string, muxOn bool, cdnName string) (transport.Dialer, string, error) {
	var last error
	for _, t := range frontOrder(kind, raw, muxOn, true) {
		status("connecting", t, "", false)
		o := outboundFor(raw, t, path, cdnName)
		if !muxOn {
			f := false
			o.Mux = &f
		}
		d, err := transport.Start(ctx, token, o)
		if err == nil {
			setStatusFront(t)
			return d, t, nil
		}
		last = err
		fmt.Fprintf(os.Stderr, "front %s: %v\n", t, err)
	}
	if last == nil {
		last = fmt.Errorf("no front")
	}
	return nil, "", last
}

// outboundFor builds an Outbound for a get/ws/h2/quic/h3/l3 front URL.
func outboundFor(raw, kind, path, cdnName string) config.Outbound {
	o := config.Outbound{
		Name:         "loft",
		Type:         kind,
		URL:          raw,
		Path:         path,
		CDN:          strings.TrimSpace(cdnName),
		Decoy:        strings.TrimSpace(frontDecoy),
		MaskPub:      strings.TrimSpace(frontPBK),
		SNI:          strings.TrimSpace(frontSNI),
		Fingerprint:  "chrome",
		Insecure:     true,
		HeaderBudget: 16 << 10,
		Inflight:     8,
		H2MaxAgeMS:   frontH2MaxAgeMS,
	}
	if p, err := cdn.Lookup(o.CDN); err == nil && o.CDN != "" {
		o.HeaderBudget = p.HeaderBudget
		if p.Inflight > 0 {
			o.Inflight = p.Inflight
		}
		if strings.EqualFold(p.Name, "yandex") {
			o.Insecure = false
		}
	}
	switch kind {
	case "loft-vless", "loft-trojan", "loft-ss":
		o.Insecure = false
	case "get":
		o.URL = httpOrigin(raw)
		if o.Path == "" {
			o.Path = config.DefaultGETPath
		}
	case "ws":
		wsPath := config.DefaultWSPath
		if frontWSPath != "" {
			wsPath = frontWSPath
			o.URL = forceWSPath(wsURL(raw), wsPath)
		} else {
			o.URL = withWSPath(wsURL(raw), wsPath)
		}
	case "h2", "h3", "l3":
		o.URL = httpOrigin(raw)
		custom := ""
		if kind == "h2" {
			custom = frontH2Path
		}
		if kind == "h3" {
			custom = frontH3Path
		}
		if custom != "" {
			o.Path = custom
		} else if o.Path == "" || getCoverPath(o.Path) {
			// GUI used to pass the GET cover (/static/js) for every loft kind.
			// CONNECT Match is /api/v1/tunnel; a leftover GET path is 404.
			o.Path = config.DefaultH2Path
		}
	case "quic":
		o.URL = httpOrigin(raw)
	}
	return o
}

// getCoverPath is a GET static cover. It is not an h2/h3 CONNECT resource.
func getCoverPath(p string) bool {
	p = strings.TrimSpace(p)
	return strings.HasPrefix(p, "/static/") || strings.HasSuffix(p, ".js")
}

// httpOrigin maps a ws(s) URL to the matching http(s) origin.
func httpOrigin(raw string) string {
	s := strings.TrimSpace(raw)
	switch {
	case strings.HasPrefix(s, "wss://"):
		s = "https://" + strings.TrimPrefix(s, "wss://")
	case strings.HasPrefix(s, "ws://"):
		s = "http://" + strings.TrimPrefix(s, "ws://")
	}
	u, err := url.Parse(s)
	if err != nil {
		return s
	}
	host := u.Host
	if host == "" {
		host = u.Path
	}
	scheme := u.Scheme
	if scheme == "" {
		scheme = "https"
	}
	return scheme + "://" + host
}

// wsURL maps an http(s) URL to the matching ws(s) URL.
func wsURL(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "https://") {
		return "wss://" + strings.TrimPrefix(s, "https://")
	}
	if strings.HasPrefix(s, "http://") {
		return "ws://" + strings.TrimPrefix(s, "http://")
	}
	if !strings.HasPrefix(s, "ws://") && !strings.HasPrefix(s, "wss://") {
		s = "wss://" + s
	}
	return s
}

// withWSPath puts fallback on a URL that has no path (cover is /).
func withWSPath(raw, fallback string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = fallback
	}
	return u.String()
}

// forceWSPath sets the WS resource, replacing a leftover GET cover.
func forceWSPath(raw, path string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if path != "" {
		u.Path = path
	}
	return u.String()
}

// setStatusFront is the live bulk front STATUS front= reports.
func setStatusFront(t string) {
	statusFrontMu.Lock()
	statusFront = t
	statusFrontMu.Unlock()
}

// ipCIDR uses the negotiated prefix, with /24 for legacy servers.
func ipCIDR(ip string) string { return inbound.OverlayCIDR(ip, "") }

// hostsOf is every dial hostname TUN split routes must not capture.
func hostsOf(cfg *config.ClientConfig, raw string) []string {
	out := outboundHosts(raw)
	seen := map[string]bool{}
	for _, h := range out {
		seen[h] = true
	}
	if cfg == nil {
		return out
	}
	for _, o := range cfg.Outbounds {
		for _, h := range outboundHosts(o.URL) {
			if h == "" || seen[h] {
				continue
			}
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}

// outboundHosts returns the front hostname so TUN split routes can exclude it.
func outboundHosts(raw string) []string {
	u, err := url.Parse(strings.Replace(strings.Replace(raw, "wss://", "https://", 1), "ws://", "http://", 1))
	if err != nil {
		return nil
	}
	h := u.Hostname()
	if h == "" {
		return nil
	}
	return []string{h}
}

// runVLESS is VLESS TCP+TLS: SOCKS5 and optional utun via the userspace stack.
//
// Steps: dial and probe the VLESS server (connection errors go to STATUS),
// fix the overlay IP to vless.TunIP, serve SOCKS5, accept a utun fd from
// loft-priv if asked, then print byte rates every second until the context
// ends or the client dies.
func runVLESS(ctx context.Context, rawURL, uuid, socks, tunSock, tunPipe string, probe, insecure bool, sni string) {
	status("connecting", "vless", "", false)
	live := atomic.Bool{}
	cli, err := vless.New(vless.Config{
		URL: rawURL, UUID: uuid, SNI: sni, Insecure: insecure,
		Log: func(s string) {
			if live.Load() {
				return
			}
			status("connecting", s, "", false)
		},
	})
	if err != nil {
		reportFailure("vless configuration", err, true)
		os.Exit(2)
	}
	defer cli.Close()
	if err := cli.Probe(ctx); err != nil {
		reportFailure("vless connection", err, false)
		os.Exit(2)
	}
	live.Store(true)
	ip := vless.TunIP
	transport.RememberOverlay(ip, ip)
	if probe {
		fmt.Fprintf(os.Stderr, "vless: up ip=%s\n", ip)
		status("on", "", ip, false)
		return
	}
	defer serveSOCKS(ctx, socks, cli).Close()
	tunLive := atomic.Bool{}
	if tunPipe != "" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		dev, err := startPipe(tunPipe, ip, cli, cancel)
		if err != nil {
			reportFailure("tunnel pipe", err, false)
			return
		}
		defer dev.Close()
		tunLive.Store(true)
	} else if tunSock != "" {
		ln, err := inbound.ListenTUNSock(tunSock)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tun sock: %v\n", err)
		} else {
			defer ln.Close()
			go func() {
				fd, name, err := inbound.AcceptTUNFD(ln)
				if err != nil {
					fmt.Fprintf(os.Stderr, "tun fd: %v\n", err)
					return
				}
				c, err := inbound.StartTUNFromFD(fd, name, cli)
				if err != nil {
					fmt.Fprintf(os.Stderr, "tun: %v\n", err)
					return
				}
				defer c.Close()
				tunLive.Store(true)
				fmt.Fprintf(os.Stderr, "tun up %s\n", name)
				status("on", "", ip, true)
				<-ctx.Done()
			}()
		}
	}
	on := func() { statusN("on", "", ip, tunLive.Load(), 0, 0) }
	on()
	rates := newByteRates(cli.Bytes())
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-cli.Done():
			return
		case <-t.C:
			up, down := cli.Bytes()
			ru, rd := rates.sample(time.Now(), up, down)
			statusN("on", "", ip, tunLive.Load(), ru, rd)
		}
	}
}

// runTrojan is Trojan TCP+TLS / REALITY / XHTTP: SOCKS5 and optional utun via the userspace stack.
//
// The steps are the same as runVLESS, with a Trojan client.
func runTrojan(ctx context.Context, rawURL, password, socks, tunSock, tunPipe string, probe, insecure bool, sni string) {
	status("connecting", "trojan", "", false)
	live := atomic.Bool{}
	cli, err := trojan.New(trojan.Config{
		URL: rawURL, Password: password, SNI: sni, Insecure: insecure,
		Log: func(s string) {
			if live.Load() {
				return
			}
			status("connecting", s, "", false)
		},
	})
	if err != nil {
		reportFailure("trojan configuration", err, true)
		os.Exit(2)
	}
	defer cli.Close()
	if err := cli.Probe(ctx); err != nil {
		reportFailure("trojan connection", err, false)
		os.Exit(2)
	}
	live.Store(true)
	ip := trojan.TunIP
	transport.RememberOverlay(ip, ip)
	if probe {
		fmt.Fprintf(os.Stderr, "trojan: up ip=%s\n", ip)
		status("on", "", ip, false)
		return
	}
	defer serveSOCKS(ctx, socks, cli).Close()
	tunLive := atomic.Bool{}
	if tunPipe != "" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		dev, err := startPipe(tunPipe, ip, cli, cancel)
		if err != nil {
			reportFailure("tunnel pipe", err, false)
			return
		}
		defer dev.Close()
		tunLive.Store(true)
	} else if tunSock != "" {
		ln, err := inbound.ListenTUNSock(tunSock)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tun sock: %v\n", err)
		} else {
			defer ln.Close()
			go func() {
				fd, name, err := inbound.AcceptTUNFD(ln)
				if err != nil {
					fmt.Fprintf(os.Stderr, "tun fd: %v\n", err)
					return
				}
				c, err := inbound.StartTUNFromFD(fd, name, cli)
				if err != nil {
					fmt.Fprintf(os.Stderr, "tun: %v\n", err)
					return
				}
				defer c.Close()
				tunLive.Store(true)
				fmt.Fprintf(os.Stderr, "tun up %s\n", name)
				status("on", "", ip, true)
				<-ctx.Done()
			}()
		}
	}
	on := func() { statusN("on", "", ip, tunLive.Load(), 0, 0) }
	on()
	rates := newByteRates(cli.Bytes())
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-cli.Done():
			return
		case <-t.C:
			up, down := cli.Bytes()
			ru, rd := rates.sample(time.Now(), up, down)
			statusN("on", "", ip, tunLive.Load(), ru, rd)
		}
	}
}

// runSSTP is the SSTP VPN path: TLS + PPP, then packet TUN and optional SOCKS.
//
// Steps: dial SSTP (TLS, then PPP login), remember the PPP peer as the
// gateway, wrap the session in SSTPNet (a userspace TCP/IP stack so SOCKS
// connections leave through the PPP link, not the host network), apply the
// -dns choice, serve SOCKS5, accept a utun fd from loft-priv if asked, then
// print byte rates every second until the context ends or the session dies.
func runSSTP(ctx context.Context, rawURL, user, pass, socks, tunSock, tunPipe string, probe bool, insecure, pap bool, sni string, verbose bool, dnsList string, dnsReplace bool) {
	status("connecting", "sstp", "", false)
	live := atomic.Bool{}
	sess, err := sstp.Dial(ctx, sstp.Config{
		URL: rawURL, User: user, Password: pass, Insecure: insecure, PAPCHAP: pap, SNI: sni,
		Log: func(s string) {
			if live.Load() || strings.HasPrefix(s, "up ") {
				fmt.Fprintf(os.Stderr, "sstp: %s\n", s)
				return
			}
			status("connecting", s, "", false)
		},
	})
	if err != nil {
		reportFailure("SSTP", err, false)
		os.Exit(2)
	}
	defer sess.Close()
	live.Store(true)
	ip := sess.IP.String()
	mtu := sess.MTU()
	if p := sess.Peer.To4(); p != nil {
		transport.RememberGateway(p.String())
	}
	if probe {
		fmt.Fprintf(os.Stderr, "sstp: up ip=%s peer=%s dns=%s mppe=%v mtu=%d\n", ip, sess.Peer, inbound.JoinDNS(sess.DNS), sess.MPPE, mtu)
		statusMTU("on", "", ip, false, inbound.JoinDNS(sess.DNS), mtu, 0, 0)
		return
	}
	sn, err := inbound.NewSSTPNet(sess)
	if err != nil {
		reportFailure("SSTP", err, false)
		os.Exit(2)
	}
	defer sn.Close()
	sn.ApplyDNS(inbound.ParseDNSList(dnsList), dnsReplace)
	dns := inbound.JoinDNS(sn.DNS())
	fmt.Fprintf(os.Stderr, "sstp: up ip=%s peer=%s dns=%s mppe=%v mtu=%d\n", ip, sess.Peer, dns, sess.MPPE, mtu)
	on := func(tun bool, up, down uint64) { statusMTU("on", "", ip, tun, dns, sess.MTU(), up, down) }
	if verbose {
		sn.SetLog(func(f string, a ...any) {
			fmt.Fprintf(os.Stderr, "sstp: "+f+"\n", a...)
		})
	}
	defer serveSOCKS(ctx, socks, sn).Close()
	tunLive := atomic.Bool{}
	if tunPipe != "" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		dev, err := openPipe(tunPipe, cancel)
		if err != nil {
			reportFailure("tunnel pipe", err, false)
			return
		}
		// SSTPNet owns and closes the packet pipe.
		sn.AttachTUN(dev)
		tunLive.Store(true)
	} else if tunSock != "" {
		ln, err := inbound.ListenTUNSock(tunSock)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tun sock: %v\n", err)
		} else {
			defer ln.Close()
			go func() {
				fd, name, err := inbound.AcceptTUNFD(ln)
				if err != nil {
					fmt.Fprintf(os.Stderr, "tun fd: %v\n", err)
					return
				}
				dev := inbound.PacketTUNFromFD(fd, name)
				tunLive.Store(true)
				on(true, 0, 0)
				sn.AttachTUN(dev)
			}()
		}
	}
	on(tunLive.Load(), 0, 0)
	rates := newByteRates(sn.Bytes())
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sn.Done():
			return
		case <-t.C:
			up, down := sn.Bytes()
			ru, rd := rates.sample(time.Now(), up, down)
			on(tunLive.Load(), ru, rd)
		}
	}
}

// spark emits STATUS lines once a second with byte-rate deltas for the GUI.
func spark(ctx context.Context, h *transport.Holder, tun *atomic.Bool) {
	rates := newByteRates(h.Bytes())
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			up, down := h.Bytes()
			ru, rd := rates.sample(time.Now(), up, down)
			statusN("on", "", transport.OverlayIP(), tun.Load(), ru, rd)
		}
	}
}

// Take the baseline before the first tick so the first second is visible.
type byteRates struct {
	at       time.Time
	up, down uint64
}

func newByteRates(up, down uint64) byteRates {
	return byteRates{at: time.Now(), up: up, down: down}
}

// STATUS carries bytes per second. A busy client may miss a tick, and a
// replacement transport can reset either cumulative counter.
func (r *byteRates) sample(now time.Time, up, down uint64) (uint64, uint64) {
	seconds := now.Sub(r.at).Seconds()
	if seconds <= 0 {
		return 0, 0
	}
	rate := func(current, previous uint64) uint64 {
		if current < previous {
			return 0
		}
		return uint64(float64(current-previous)/seconds + 0.5)
	}
	sent, received := rate(up, r.up), rate(down, r.down)
	r.at, r.up, r.down = now, up, down
	return sent, received
}

// status writes a STATUS line with zero byte rates.
func status(state, msg, ip string, tun bool) {
	statusN(state, msg, ip, tun, 0, 0)
}

// statusN writes one STATUS line. msg is last so the GUI can keep spaces.
func statusN(state, msg, ip string, tun bool, up, down uint64) {
	statusDNS(state, msg, ip, tun, strings.Join(transport.OverlayDNS(), ","), up, down)
}

// statusDNS writes a STATUS line with an explicit resolver list (SSTP).
func statusDNS(state, msg, ip string, tun bool, dns string, up, down uint64) {
	statusMTU(state, msg, ip, tun, dns, 0, up, down)
}

// statusMTU writes one STATUS line on stdout for the GUI as key=value pairs:
// state, overlay IP, overlay gateway, whether the TUN is up, DNS servers,
// MTU (SSTP only, when known), byte rates while on, overlay routes, the live
// front and the fronts learned from the server. The other status* helpers
// all end here.
func statusMTU(state, msg, ip string, tun bool, dns string, mtu int, up, down uint64) {
	tunS := "0"
	if tun {
		tunS = "1"
	}
	var line string
	// msg is always last so the GUI can keep spaces in the error text.
	gw := transport.OverlayGateway()
	routes := transport.OverlayRoutes()
	if runtime.GOOS == "windows" && tun {
		ip, routes = transport.DesktopLease(ip, routes)
	}
	rts := strings.Join(routes, ",")
	routeKV := ""
	if rts != "" {
		routeKV = " routes=" + rts
	}
	if id := transport.ClientDeviceID(); state == "on" && id != "" {
		routeKV += " device=" + id
	}
	if tags := transport.OverlayPort().TaggedStatus(); tags != "" {
		routeKV += " vlans=" + tags
	}
	statusFrontMu.Lock()
	front := statusFront
	statusFrontMu.Unlock()
	if fan := transport.LiveBulk(); fan != "" {
		front = fan
	}
	if front != "" {
		routeKV += " front=" + front
	}
	if fronts := transport.FormatFronts(transport.LearnedFronts()); fronts != "" {
		routeKV += " fronts=" + fronts
	}
	if state == "on" {
		if mtu > 0 {
			line = fmt.Sprintf("STATUS state=%s ip=%s gw=%s tun=%s dns=%s mtu=%d up=%d down=%d%s msg=%s\n", state, ip, gw, tunS, dns, mtu, up, down, routeKV, sanitize(msg))
		} else {
			line = fmt.Sprintf("STATUS state=%s ip=%s gw=%s tun=%s dns=%s up=%d down=%d%s msg=%s\n", state, ip, gw, tunS, dns, up, down, routeKV, sanitize(msg))
		}
	} else {
		line = fmt.Sprintf("STATUS state=%s ip=%s gw=%s tun=%s dns=%s%s msg=%s\n", state, ip, gw, tunS, dns, routeKV, sanitize(msg))
	}
	_, _ = os.Stdout.WriteString(line)
	_ = os.Stdout.Sync()
}

// sanitize strips CR/LF from STATUS msg so the line stays one record.
func sanitize(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return s
}

// Connection errors from third-party protocols can include credentials
// embedded in a URL. Never pass those strings to the Windows journal.
func reportFailure(stage string, err error, permanent bool) {
	if !protect.Managed() {
		status("error", err.Error(), "", false)
		return
	}
	state := "error"
	if permanent {
		state = "fatal"
	}
	status(state, stage+" "+protect.Result(err), "", false)
}

// A Windows default route can change while the old NIC still has its IP.
// Debounce two samples, including loss of the route during DHCP renewal.
func watchUplink(ctx context.Context, stop func(), sample func() string) {
	original := sample()
	fmt.Fprintln(os.Stderr, "uplink", original)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	waitUplinkChange(ctx, stop, sample, original, tick.C)
}

func waitUplinkChange(ctx context.Context, stop func(), sample func() string, original string, ticks <-chan time.Time) {
	previous := original
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			current := sample()
			if current != original && current == previous {
				fmt.Fprintf(os.Stderr, "uplink changed from [%s] to [%s], refreshing DNS and routes\n", original, current)
				stop()
				return
			}
			previous = current
		}
	}
}
