package transport

// uTLS dial, session_id inject, ClientHello split, and HTTP/2 client.
//
// The client's TLS must look like a browser's, so it is built with uTLS
// (a library that copies the exact ClientHello of Chrome or Firefox). The
// 32-byte TLS session_id field, which browsers fill with random bytes,
// instead carries a value only a member can make. The node reads it from
// the first packet and so tells loft from any other visitor before TLS
// finishes; everyone else is handed to the decoy site.
//   - sid v2 is an HMAC over the hello keyed by the member key.
//   - sid v3 is bound to the node's mask_pub key and the hello's key share.
//     A mask node (one that shows a certificate shaped like the decoy's)
//     needs v3.

import (
	"context"
	"crypto/ecdh"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	utls "github.com/refraction-networking/utls"
	"golang.org/x/net/http2"

	"github.com/a3app/loft/internal/config"
	"github.com/a3app/loft/internal/protect"
)

// tlsToken is the secret for mask + session_id HMAC. A CDN hop is ordinary
// TLS to the edge: no loft ClientHello, no borrowed-cert mask. The CDN ends
// TLS itself and never forwards the ClientHello, so a marked session_id
// would be useless there.
func tlsToken(o config.Outbound, token []byte) []byte {
	if strings.TrimSpace(o.CDN) != "" {
		return nil
	}
	return token
}

// helloID maps a fingerprint name to a uTLS ClientHelloID (default Chrome).
//
// Why there is a choice at all: users in Russia report that DPI treats some
// ClientHellos as more suspicious than others when they go to hosting
// addresses. Chrome is the one most proxies imitate, so it is the first to
// be watched; Firefox, Edge, 360 Browser and QQ Browser are reported to pass
// more often. These are observations, not a published rule, so the
// fingerprint is a setting to try, not a fix.
//
// Every name here must offer TLS 1.3 with an X25519 key share: the
// session_id mark (sid v2 and v3) and the mask are built from that share.
// That is why uTLS's Android (OkHttp) and 360 Browser 7.5 are not offered:
// both are TLS 1.2 hellos without a key share. TestFingerprintsHandshake
// checks every name against both node paths.
//
// The uTLS versions are old (Edge 106, 360 Browser 11, QQ Browser 11.1,
// Firefox 120). An outdated version can stand out by itself; newer ones need
// a newer uTLS or a ClientHello captured from the real browser.
func helloID(fp string) utls.ClientHelloID {
	switch fp {
	case "firefox":
		return utls.HelloFirefox_Auto
	case "edge":
		return utls.HelloEdge_106
	case "360":
		return utls.Hello360_11_0
	case "qq":
		return utls.HelloQQ_Auto
	case "go":
		return utls.HelloGolang
	default:
		return utls.HelloChrome_Auto
	}
}

// tlsSess is the uTLS session cache, so a reconnect can resume TLS like a
// browser instead of doing a full handshake.
var tlsSess = utls.NewLRUClientSessionCache(64)

// tuneTCP turns on TCP_NODELAY and leaves the kernel buffers alone.
// SetReadBuffer locks SO_RCVBUF. On a path that reorders packets the receive
// window then sticks near 32 KiB (~1.6 Mbit/s at 160 ms) and does not grow.
// Autotune opened that window to ~2.3 MB (11 Mbit/s down, 27 Mbit/s up).
// TCP_NOTSENT_LOWAT at 16 KiB caps unsent data so a ping is not queued for
// the 0.5–2 s a 512 KiB–2 MiB send buffer used to add. TLS, prefixConn, and
// other wrappers are unwrapped.
func tuneTCP(c net.Conn) {
	t := tcpOf(c)
	if t == nil {
		return
	}
	_ = t.SetNoDelay(true)
	if n, pin := standTCP(); pin {
		_ = t.SetReadBuffer(n)
		_ = t.SetWriteBuffer(n)
	}
	standApplyLowat(t)
}

// trunkLowat / trunkOutq / trunkPaceBps are for a CapRelay WSS trunk.
// cubic slow-start grew to 21 packets; msk1→us1 lost that flight (RTO 88 s).
// 1 KiB overlay lived, 8 KiB lived after 2 KiB hub chunks, 64 KiB still
// died. Cap unsent at 4 KiB, inflight at 12 KiB (~IW), pace 2 Mbit.
const (
	trunkLowat   = 4 << 10
	trunkOutq    = 12 << 10
	trunkPaceBps = 2_000_000 / 8
)

// tuneTrunk is tuneTCP plus the trunk LOWAT/pacing. Call after dialTLS on a
// CapRelay client (the relay's WSS to the controller).
func tuneTrunk(c net.Conn) {
	t := tcpOf(c)
	if t == nil {
		return
	}
	applyTrunkTune(t)
}

// paceTrunkWrite sleeps ~one 8 KiB window per 140 ms RTT. 16 ms/4 KiB still
// put 40 KiB in the kernel in one RTT; 8 KiB overlay was the largest that
// survived IW=10 on msk1→us1.
func trunkRemoteLoopback(tcp *net.TCPConn) bool {
	if tcp == nil {
		return false
	}
	a, ok := tcp.RemoteAddr().(*net.TCPAddr)
	return ok && a.IP.IsLoopback()
}

func paceTrunkWrite(n int, tcp *net.TCPConn) {
	if n <= 0 {
		return
	}
	if trunkRemoteLoopback(tcp) {
		return
	}
	d := 140 * time.Millisecond * time.Duration(n) / (1 << 10)
	if d < 20*time.Millisecond {
		d = 20 * time.Millisecond
	}
	if d > 200*time.Millisecond {
		d = 200 * time.Millisecond
	}
	time.Sleep(d)
}

// tcpOf finds the *net.TCPConn under TLS and the node's own wrappers, or nil.
func tcpOf(c net.Conn) *net.TCPConn {
	for i := 0; i < 8 && c != nil; i++ {
		switch u := c.(type) {
		case *net.TCPConn:
			return u
		case *prefixConn:
			c = u.Conn
		case *maskConn:
			c = u.Conn
		case interface{ NetConn() net.Conn }:
			c = u.NetConn()
		default:
			return nil
		}
	}
	return nil
}

// tcpTuneListener calls tuneTCP on every Accept.
type tcpTuneListener struct{ net.Listener }

// Accept returns the next conn with TCP_NODELAY and the autotuned socket limits.
func (l tcpTuneListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	tuneTCP(c)
	return c, nil
}

// TuneListener wraps ln so Accept sets TCP_NODELAY and the autotuned socket limits.
func TuneListener(ln net.Listener) net.Listener {
	if ln == nil {
		return nil
	}
	return tcpTuneListener{ln}
}

type originConnKey struct{}

// OriginConnContext stores c on ctx and drops TCP_NOTSENT_LOWAT.
// TuneListener sets 16 KiB for overlay ping; that cap on a loft TCP
// front (GET/WS/H2) held download at ~11 Mbit (Yandex GET 10.6, direct
// GET 11.9, WS 11.0). QUIC/H3, which skip TCP LOWAT, ran 24/18 Mbit
// on the same path. spliceDecoy already clears it; origin HTTP must too.
func OriginConnContext(ctx context.Context, c net.Conn) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	standClearLowat(tcpOf(c))
	return context.WithValue(ctx, originConnKey{}, c)
}

// ClearOriginLowat drops TCP_NOTSENT_LOWAT on the request's TCP conn.
func ClearOriginLowat(r *http.Request) {
	if r == nil {
		return
	}
	c, _ := r.Context().Value(originConnKey{}).(net.Conn)
	standClearLowat(tcpOf(c))
}

// dialTLS dials TCP, injects session HMAC, and completes uTLS. Mask is tried when advertised.
func dialTLS(addr, sni, fingerprint string, insecure bool, token []byte) (net.Conn, error) {
	return dialTLSALPN(addr, sni, fingerprint, insecure, token, []string{"h2", "http/1.1"})
}

// dialTLSContext is dialTLS bound to ctx. A cancelled ctx aborts SYN and Handshake.
func dialTLSContext(ctx context.Context, addr, sni, fingerprint string, insecure bool, token []byte) (net.Conn, error) {
	return dialTLSALPNContext(ctx, addr, sni, fingerprint, insecure, token, []string{"h2", "http/1.1"})
}

// dialTLSALPN is dialTLS with an explicit ALPN list. WebSocket must offer
// only http/1.1: the node prefers h2, and an h2 socket cannot HTTP Upgrade.
func dialTLSALPN(addr, sni, fingerprint string, insecure bool, token []byte, alpn []string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return dialTLSALPNContext(ctx, addr, sni, fingerprint, insecure, token, alpn)
}

// dialTLSALPNContext is dialTLSALPN bound to ctx.
// Order: if the SNI is the decoy site's name rather than the node's, the
// node answers with mask records, so go straight to the mask dial.
// Otherwise dial TCP, apply the canary policy cached for addr (Fat: use the
// Chrome fingerprint instead of the small Go one; Split: send ClientHello in
// two TLS records; or disorder, when the client turned it on), stamp
// session_id, and handshake. If the handshake fails the
// way a mask certificate makes ordinary TLS fail, retry once as mask.
func dialTLSALPNContext(ctx context.Context, addr, sni, fingerprint string, insecure bool, token []byte, alpn []string) (net.Conn, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if protect.Managed() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
	}
	if len(alpn) == 0 {
		alpn = []string{"h2", "http/1.1"}
	}
	if len(token) > 0 && maskOnDecoySNI(addr, sni) {
		return dialMaskContext(ctx, addr, sni, fingerprint, token, CachedMaskPub(addr), alpn)
	}
	raw, err := protect.DialContext(ctx, "tcp4", addr)
	if err != nil {
		return nil, err
	}
	tuneTCP(raw)
	pol := CachedCanary(addr)
	if pol.Fat && fingerprint == "go" {
		fingerprint = "chrome"
	}
	raw = helloConn(raw, pol)
	cfg := &utls.Config{
		ServerName:         sni,
		InsecureSkipVerify: insecure,
		NextProtos:         append([]string(nil), alpn...),
		ClientSessionCache: tlsSess,
	}
	u := utls.UClient(raw, cfg, helloID(fingerprint))
	if err := finishClientHello(u, token, sni, alpn, CachedMaskPub(addr)); err != nil {
		raw.Close()
		return nil, err
	}
	start := time.Now()
	err = u.HandshakeContext(ctx)
	protect.Trace("TLS", start, err)
	if err != nil {
		raw.Close()
		if maskHandshake(err) && maskOnDecoySNI(addr, sni) {
			return dialMaskContext(ctx, addr, sni, fingerprint, token, CachedMaskPub(addr), alpn)
		}
		return nil, err
	}
	noteKEX("tls")
	return u, nil
}

// tlsRecordFailure identifies a connection rejected by TLS. Only the GET
// layer may retry over a fresh connection. Certificate failures and HTTP
// status text must never trigger this recovery path.
func tlsRecordFailure(err error) bool {
	var header utls.RecordHeaderError
	if errors.As(err, &header) {
		return header.Msg == "first record does not look like a TLS handshake"
	}
	// uTLS wraps its unexported alert type in net.OpError.
	var op *net.OpError
	return errors.As(err, &op) && (op.Op == "local error" || op.Op == "remote error") &&
		op.Err != nil && op.Err.Error() == "tls: bad record MAC"
}

// maskHandshake reports whether err looks like a mask CertificateVerify failure.
// A mask certificate does not verify like an ordinary one, so plain TLS to
// a mask node fails with one of these messages.
func maskHandshake(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "Ed25519") ||
		strings.Contains(s, "invalid signature") ||
		strings.Contains(s, "certificate verify") ||
		strings.Contains(s, "expected an Ed25519") ||
		strings.Contains(s, "x509:") ||
		strings.Contains(s, "tls: bad certificate")
}

// finishClientHello applies ALPN and session_id (sid v3 when maskPub is
// known, else sid v2), then re-marshals the hello.
func finishClientHello(u *utls.UConn, token []byte, sni string, alpn []string, maskPub []byte) error {
	if err := u.BuildHandshakeState(); err != nil {
		return err
	}
	if len(alpn) > 0 {
		for _, ext := range u.Extensions {
			if a, ok := ext.(*utls.ALPNExtension); ok {
				a.AlpnProtocols = append([]string(nil), alpn...)
			}
		}
		u.HandshakeState.Hello.AlpnProtocols = append([]string(nil), alpn...)
	}
	if len(token) > 0 {
		rnd := u.HandshakeState.Hello.Random
		if len(rnd) == 32 {
			share, priv := sidMaterial(u)
			h := clientHello{Random: rnd, SNI: sni, KeyShare: share}
			var sid []byte
			if len(maskPub) == 32 {
				if len(priv) == 32 {
					sid = sid3FromPriv(priv, maskPub, h)
				}
				if len(sid) != 32 {
					return fmt.Errorf("mask: sid v3")
				}
			} else {
				sid = sessionHMAC(token, h)
			}
			u.HandshakeState.Hello.SessionId = sid
		}
	}
	// HelloGolang is encoded by the native handshake from its own
	// fields. The preset serializer uses u.Extensions, which is empty
	// for this profile and would discard supported_versions and ALPN.
	if u.ClientHelloID == utls.HelloGolang {
		return nil
	}
	return u.MarshalClientHello()
}

// buildUTLSHello marshals a browser ClientHello (no record header).
// session_id is sid v3 when maskPub is 32 bytes. v2 is only the fallback
// when mask_pub is not known. The hybrid decapsulation key is returned when
// the fingerprint offered X25519MLKEM768.
func buildUTLSHello(sni, fingerprint string, token, maskPub []byte, alpn []string) (clientKX, error) {
	if len(alpn) == 0 {
		alpn = []string{"h2", "http/1.1"}
	}
	p1, p2 := net.Pipe()
	defer p1.Close()
	defer p2.Close()
	go io.Copy(io.Discard, p2)
	cfg := &utls.Config{
		ServerName:         sni,
		InsecureSkipVerify: true,
		NextProtos:         append([]string(nil), alpn...),
	}
	u := utls.UClient(p1, cfg, helloID(fingerprint))
	if err := u.BuildHandshakeState(); err != nil {
		return clientKX{}, err
	}
	if len(alpn) > 0 {
		for _, ext := range u.Extensions {
			if a, ok := ext.(*utls.ALPNExtension); ok {
				a.AlpnProtocols = append([]string(nil), alpn...)
			}
		}
		u.HandshakeState.Hello.AlpnProtocols = append([]string(nil), alpn...)
	}
	rnd := u.HandshakeState.Hello.Random
	share, priv := sidMaterial(u)
	h := clientHello{Random: rnd, SNI: sni, KeyShare: share}
	var sid []byte
	if len(maskPub) == 32 {
		if len(priv) != 32 || len(rnd) != 32 {
			return clientKX{}, fmt.Errorf("mask: sid v3")
		}
		sid = sid3FromPriv(priv, maskPub, h)
		if len(sid) != 32 {
			return clientKX{}, fmt.Errorf("mask: sid v3")
		}
	} else if len(token) > 0 && len(rnd) == 32 {
		sid = sessionHMAC(token, h)
	}
	if len(sid) == 32 {
		u.HandshakeState.Hello.SessionId = sid
	}
	if err := u.MarshalClientHello(); err != nil {
		return clientKX{}, err
	}
	raw := u.HandshakeState.Hello.Raw
	if len(raw) >= 5 && raw[0] == 0x16 {
		raw = raw[5:]
	}
	if len(raw) < 4 || raw[0] != hsClientHello {
		return clientKX{}, fmt.Errorf("mask: utls hello")
	}
	parsed, perr := parseClientHello(raw)
	kx := clientKX{raw: raw, xPriv: priv}
	if perr == nil {
		if len(kx.xPriv) != 32 {
			kx.xPriv = utlsSharePriv(u, parsed.sidShare())
		}
		kx.hybridX = hybridScalar(u, parsed.hybridX)
		if ks := u.HandshakeState.State13.KeyShareKeys; ks != nil {
			kx.mlkem = ks.Mlkem
		}
	}
	return kx, nil
}

// sidMaterial is the X25519 public and private sid v3 binds: the standalone
// share, or the hybrid half when that is all the hello carries. (A hybrid
// share is X25519MLKEM768: a post-quantum key joined with an X25519 key.)
func sidMaterial(u *utls.UConn) (pub, priv []byte) {
	pub = utlsShare(u)
	priv = utlsSharePriv(u, pub)
	if len(priv) == 32 {
		return pub, priv
	}
	ks := u.HandshakeState.State13.KeyShareKeys
	if ks != nil && ks.MlkemEcdhe != nil {
		return ks.MlkemEcdhe.PublicKey().Bytes(), ks.MlkemEcdhe.Bytes()
	}
	return pub, priv
}

// hybridScalar is the X25519 private inside the hybrid key share.
func hybridScalar(u *utls.UConn, hx []byte) []byte {
	ks := u.HandshakeState.State13.KeyShareKeys
	if ks == nil || len(hx) != 32 {
		return nil
	}
	if ks.MlkemEcdhe != nil && bytesEqual(ks.MlkemEcdhe.PublicKey().Bytes(), hx) {
		return ks.MlkemEcdhe.Bytes()
	}
	if ks.Ecdhe != nil && bytesEqual(ks.Ecdhe.PublicKey().Bytes(), hx) {
		return ks.Ecdhe.Bytes()
	}
	return nil
}

// utlsShare returns the X25519 public from uTLS key_share, or nil.
func utlsShare(u *utls.UConn) []byte {
	ks := u.HandshakeState.State13.KeyShareKeys
	if ks == nil {
		return nil
	}
	if ks.Ecdhe != nil {
		b := ks.Ecdhe.PublicKey().Bytes()
		if len(b) == 32 {
			return b
		}
	}
	if ks.MlkemEcdhe != nil {
		b := ks.MlkemEcdhe.PublicKey().Bytes()
		if len(b) == 32 {
			return b
		}
	}
	return nil
}

// utlsSharePriv returns the X25519 private whose public equals pub.
func utlsSharePriv(u *utls.UConn, pub []byte) []byte {
	ks := u.HandshakeState.State13.KeyShareKeys
	if ks == nil {
		return nil
	}
	try := func(k *ecdh.PrivateKey) []byte {
		if k == nil {
			return nil
		}
		got := k.PublicKey().Bytes()
		if len(pub) == 0 || bytesEqual(got, pub) {
			if k.Curve() == ecdh.X25519() || len(got) == 32 {
				return k.Bytes()
			}
		}
		return nil
	}
	if p := try(ks.Ecdhe); len(p) == 32 {
		return p
	}
	return try(ks.MlkemEcdhe)
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// splitHelloConn writes the first TLS handshake record as two records so a
// middlebox must reassemble ClientHello. Optional; server readClientHello concatenates.
type splitHelloConn struct {
	net.Conn
	at   int
	used bool
}

// Write splits the first handshake record at s.at, then writes later records whole.
func (s *splitHelloConn) Write(p []byte) (int, error) {
	if s.used || s.at <= 0 || len(p) < 8 || p[0] != 0x16 {
		return s.Conn.Write(p)
	}
	s.used = true
	payload := p[5:]
	if s.at >= len(payload) {
		return s.Conn.Write(p)
	}
	if err := writeTLSRecord(s.Conn, 0x16, payload[:s.at]); err != nil {
		return 0, err
	}
	if err := writeTLSRecord(s.Conn, 0x16, payload[s.at:]); err != nil {
		return 0, err
	}
	return len(p), nil
}

// httpClient is the HTTP/2 client GET uses. ReadIdleTimeout is 0 so idle ping cannot kill the conn.
// TLS goes through dialTLSContext, so the GET front gets the same browser
// ClientHello and session_id as the other fronts. A plain http:// URL (tests,
// a local proxy) gets a stock transport.
func httpClient(o config.Outbound, token string) (*http.Client, error) {
	u, err := parseURL(o.URL)
	if err != nil {
		return nil, err
	}
	if u.Scheme == "http" {
		return &http.Client{Timeout: 0, Transport: &http.Transport{
			ForceAttemptHTTP2:   true,
			MaxIdleConns:        64,
			MaxIdleConnsPerHost: 32,
			MaxConnsPerHost:     32,
		}}, nil
	}
	addr, sni, insecure, err := resolveTLS(o)
	if err != nil {
		return nil, err
	}
	tok := tlsToken(o, []byte(token))
	idlePing := time.Duration(0)
	if strings.EqualFold(strings.TrimSpace(o.CDN), "yandex") {
		// Direct GET: 5s ping killed a 1s-RTT h2 conn (TLS hole on retry).
		// Yandex CDN GOAWAY/RST after a quiet or long-lived h2 conn; a 20s
		// ping keeps the session off that cliff without the 5s false death.
		idlePing = 20 * time.Second
	}
	t2 := &http2.Transport{
		AllowHTTP:        false,
		ReadIdleTimeout:  idlePing,
		MaxReadFrameSize: 1 << 20,
		DialTLSContext: func(ctx context.Context, network, _ string, _ *tls.Config) (net.Conn, error) {
			return dialTLSContext(ctx, addr, sni, o.Fingerprint, insecure, tok)
		},
	}
	return &http.Client{Transport: t2}, nil
}

// parseURL parses a front URL. Empty raw is an error.
func parseURL(raw string) (*httpURL, error) {
	if raw == "" {
		return nil, fmt.Errorf("empty url")
	}
	u, err := httpParse(raw)
	if err != nil {
		return nil, err
	}
	return u, nil
}
