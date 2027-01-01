package ingress

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a3app/loft/internal/forward"
)

func httpServer(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 64 << 10}
}

func (e *Engine) httpHandler(s socket, fixed *route) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		host := q.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.TrimSuffix(strings.ToLower(host), ".")
		if !forward.HostOK(host) || q.Method == "CONNECT" || q.URL.IsAbs() {
			http.Error(w, "bad request", 400)
			return
		}
		current := s
		src, _, _ := net.SplitHostPort(q.RemoteAddr)
		if s.proto == "bridge" {
			if src != "127.0.0.1" {
				http.NotFound(w, q)
				return
			}
			current = socket{q.Header.Get("X-Loft-Address"), 80, "tcp"}
			src = q.Header.Get("X-Loft-Source")
		}
		ip, err := netip.ParseAddr(src)
		r := e.lookup(endpoint{current, host})
		if err != nil || r == nil || fixed != nil && r != fixed || fixed == nil && r.Kind != "http" && !(r.Redirect && current.port == 80) {
			http.Error(w, "unknown site", http.StatusMisdirectedRequest)
			return
		}
		if !r.admit(ip) {
			http.Error(w, "access denied", 403)
			return
		}
		defer r.active.Add(-1)
		if current.port == 80 && r.Redirect {
			http.Redirect(w, q, r.URL()+q.URL.RequestURI(), http.StatusPermanentRedirect)
			return
		}
		if r.Login() && !r.authorize(w, q) {
			return
		}
		// A published backend never sees portal or dashboard credentials.
		stripCookies(q)
		hostPort := net.JoinHostPort(host, strconv.Itoa(r.To))
		scheme := "http"
		if r.UpTLS {
			scheme = "https"
		}
		backend := &http.Transport{
			DialContext:       func(ctx context.Context, _, _ string) (net.Conn, error) { return e.connect(ctx, r, "tcp", r.From) },
			TLSClientConfig:   &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12},
			DisableKeepAlives: true, ResponseHeaderTimeout: 60 * time.Second,
		}
		proxy := httputil.ReverseProxy{Transport: backend, Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme = scheme
			p.Out.URL.Host = hostPort
			p.Out.Host = q.Host
			if r.Rewrite {
				p.Out.Host = net.JoinHostPort("127.0.0.1", strconv.Itoa(r.To))
				if r.IP != "" {
					p.Out.Host = net.JoinHostPort(r.IP, strconv.Itoa(r.To))
				}
			}
			for k := range p.Out.Header {
				name := strings.ToLower(k)
				if strings.HasPrefix(name, "x-loft-") || strings.HasPrefix(name, "x-forwarded-") || name == "forwarded" || name == "x-real-ip" {
					p.Out.Header.Del(k)
				}
			}
			p.Out.Header.Set("X-Forwarded-For", ip.String())
			p.Out.Header.Set("X-Real-IP", ip.String())
			p.Out.Header.Set("X-Forwarded-Host", q.Host)
			p.Out.Header.Set("X-Forwarded-Proto", r.Kind)
		}, ModifyResponse: func(res *http.Response) error {
			// Disallow parent-domain cookies and replacement of the gateway cookie.
			cookies := res.Header.Values("Set-Cookie")
			res.Header.Del("Set-Cookie")
			for _, line := range cookies {
				c, err := http.ParseSetCookie(line)
				if err != nil || reservedCookie(c.Name) {
					continue
				}
				c.Domain = ""
				res.Header.Add("Set-Cookie", c.String())
			}
			if r.Login() {
				res.Header.Set("Cache-Control", "private, no-store")
			}
			return nil
		}, ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) { http.Error(w, "service unavailable", 502) }}
		proxy.ServeHTTP(w, q)
	})
}

const gateCookie = "__Host-loft-access"
const nonceCookie = "__Host-loft-start"
const callback = "/.well-known/loft/access"

func reservedCookie(k string) bool {
	return k == "loft_panel" || k == gateCookie || k == nonceCookie || k == "__Host-loft-return"
}
func stripCookies(q *http.Request) {
	list := q.Cookies()
	q.Header.Del("Cookie")
	for _, c := range list {
		if !reservedCookie(c.Name) {
			q.AddCookie(c)
		}
	}
}
func digest(v string) string { s := sha256.Sum256([]byte(v)); return hex.EncodeToString(s[:]) }
func setCookie(w http.ResponseWriter, name, value string, seconds int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: seconds})
}

var verifier = http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 16}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// Only digests go over the local check channel. The browser never supplies a
// URL or an upstream address, and panel session cookies never leave the panel.
func (r *route) check(ctx context.Context, ticket, proof string, exchange bool) int {
	h, _, err := net.SplitHostPort(r.local)
	if err != nil || !net.ParseIP(h).IsLoopback() {
		return 503
	}
	form := url.Values{"id": {r.ID}, "site": {r.URL()}, "ticket": {digest(ticket)}, "proof": {digest(proof)}, "exchange": {strconv.FormatBool(exchange)}}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://"+r.local+"/api/forward/check", strings.NewReader(form.Encode()))
	if err != nil {
		return 503
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := verifier.Do(req)
	if err != nil {
		return 503
	}
	defer res.Body.Close()
	io.Copy(io.Discard, io.LimitReader(res.Body, 512))
	return res.StatusCode
}
func (r *route) authorize(w http.ResponseWriter, q *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !forward.HostOK(r.panel) || q.TLS == nil {
		http.Error(w, "sign-in unavailable", 503)
		return false
	}
	if q.URL.Path == callback {
		nonce, err := q.Cookie(nonceCookie)
		ticket := q.URL.Query().Get("code")
		if err != nil || len(ticket) != 64 || r.check(q.Context(), ticket, nonce.Value, true) != 204 {
			http.Error(w, "invalid or expired sign-in", 403)
			return false
		}
		setCookie(w, nonceCookie, "", -1)
		setCookie(w, gateCookie, ticket+"."+nonce.Value, 3600)
		next := "/"
		if back, err := q.Cookie("__Host-loft-return"); err == nil {
			if value, err := url.QueryUnescape(back.Value); err == nil && strings.HasPrefix(value, "/") && !strings.HasPrefix(value, "//") {
				next = value
			}
			setCookie(w, "__Host-loft-return", "", -1)
		}
		http.Redirect(w, q, r.URL()+next, 303)
		return false
	}
	if c, err := q.Cookie(gateCookie); err == nil {
		t, p, ok := strings.Cut(c.Value, ".")
		if ok && len(t) == 64 && len(p) == 64 {
			switch r.check(q.Context(), t, p, false) {
			case 204:
				return true
			case 401:
			case 403:
				http.Error(w, "access denied", 403)
				return false
			default:
				http.Error(w, "sign-in unavailable", 503)
				return false
			}
		}
	}
	if q.Method != "GET" || q.Header.Get("Upgrade") != "" {
		http.Error(w, "sign in first", 401)
		return false
	}
	var b [32]byte
	rand.Read(b[:])
	proof := hex.EncodeToString(b[:])
	setCookie(w, nonceCookie, proof, 300)
	if back := url.QueryEscape(q.URL.RequestURI()); len(back) < 3000 {
		setCookie(w, "__Host-loft-return", back, 300)
	}
	portal := r.panel
	if r.panelPort != 0 && r.panelPort != 443 {
		portal = net.JoinHostPort(portal, strconv.Itoa(r.panelPort))
	}
	http.Redirect(w, q, "https://"+portal+"/#service/"+r.ID+"/"+digest(proof), 303)
	return false
}
