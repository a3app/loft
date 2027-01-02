// Keenetic RCI support adapted from pulu-agent/internal/routerinstall.
package main

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"time"
)

// RCI is a Keenetic web session (for Entware-on-USB when SSH 222 is down).
type RCI struct {
	Base    string
	Client  *http.Client
	Cookie  string
	Product string
	Realm   string
	Release string
}

var errRouterHTTPS = errors.New("router HTTPS unavailable")

func NewRCI(host string) *RCI {
	jar, _ := cookiejar.New(nil)
	return &RCI{
		Base: "https://" + host,
		Client: &http.Client{
			// Connect directly to the router. No environment proxy, HTTP
			// fallback or redirects, including during an Entware reboot.
			Transport:     &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}},
			Timeout:       12 * time.Second,
			Jar:           jar,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Login talks to Keenetic/Netcraze web UI.
// Current KeeneticOS: GET /auth → 401 + challenge, then POST JSON
// {login, password: sha256(challenge + md5(login:realm:pass))}.
func (r *RCI) Login(user, pass string) error {
	if user == "" {
		user = "admin"
	}
	if !strings.HasPrefix(r.Base, "https://") {
		return errRouterHTTPS
	}
	resp, err := r.Client.Get(r.Base + "/auth")
	if err != nil {
		return fmt.Errorf("%w: %w", errRouterHTTPS, err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	r.captureAuth(resp)
	if resp.StatusCode == http.StatusOK {
		r.grabCookie(resp)
		return nil
	}
	if resp.StatusCode != http.StatusUnauthorized {
		return fmt.Errorf("unexpected router authentication status: %d", resp.StatusCode)
	}
	realm := resp.Header.Get("X-NDM-Realm")
	challenge := resp.Header.Get("X-NDM-Challenge")
	if realm == "" || challenge == "" {
		return fmt.Errorf("роутер не прислал данные для входа в KeeneticOS")
	}
	// KeeneticOS requires this intermediate digest for its challenge
	// response. Never persist it or send it as a credential.
	md5hp := md5hex(user + ":" + realm + ":" + pass)
	sha := sha256hex(challenge + md5hp)

	return r.postAuthJSON(user, sha)
}

func (r *RCI) postAuthJSON(user, hashed string) error {
	raw, _ := json.Marshal(map[string]string{"login": user, "password": hashed})
	req, err := http.NewRequest(http.MethodPost, r.Base+"/auth", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("auth json http %d", resp.StatusCode)
	}
	r.captureAuth(resp)
	r.grabCookie(resp)
	return nil
}

func (r *RCI) captureAuth(resp *http.Response) {
	if resp == nil {
		return
	}
	if p := strings.TrimSpace(resp.Header.Get("X-NDM-Product")); p != "" {
		r.Product = p
	}
	if realm := strings.TrimSpace(resp.Header.Get("X-NDM-Realm")); realm != "" {
		r.Realm = realm
	}
	for _, k := range []string{"X-NDM-Release", "X-NDM-Version", "X-NDM-Firmware", "X-NDM-Software"} {
		if v := strings.TrimSpace(resp.Header.Get(k)); v != "" {
			r.Release = v
			break
		}
	}
}

func (r *RCI) grabCookie(resp *http.Response) {
	for _, c := range resp.Cookies() {
		if c.Name != "" {
			r.Cookie = c.Name + "=" + c.Value
			return
		}
	}
	if v := resp.Header.Get("Set-Cookie"); v != "" {
		r.Cookie = strings.Split(v, ";")[0]
	}
}

func (r *RCI) post(path string, body any) ([]byte, int, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequest(http.MethodPost, r.Base+path, strings.NewReader(string(raw)))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if r.Cookie != "" {
		req.Header.Set("Cookie", r.Cookie)
	}
	resp, err := r.Client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return b, resp.StatusCode, err
}

func (r *RCI) get(path string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, r.Base+path, nil)
	if err != nil {
		return nil, err
	}
	if r.Cookie != "" {
		req.Header.Set("Cookie", r.Cookie)
	}
	resp, err := r.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return b, fmt.Errorf("rci %s http %d", path, resp.StatusCode)
	}
	return b, nil
}

// ListUSB tries a few RCI paths Keenetic has used for mounted disks.
func (r *RCI) ListUSB() ([]USB, error) {
	for _, p := range []string{"/rci/show/media", "/rci/media", "/rci/show/storage"} {
		b, err := r.get(p)
		if err != nil || len(b) == 0 {
			continue
		}
		if us := parseRCIMedia(b); len(us) > 0 {
			return us, nil
		}
	}
	return nil, fmt.Errorf("диски через веб-морду не видны")
}

func (r *RCI) Parse(cmd string) (string, error) {
	body, err := r.parseRaw(cmd)
	if err != nil {
		return body, err
	}
	if msg := rciErrorMessage(body); msg != "" {
		return body, fmt.Errorf("%s", msg)
	}
	return body, nil
}

func (r *RCI) parseRaw(cmd string) (string, error) {
	payloads := []any{
		map[string]any{"parse": cmd},
		[]any{map[string]any{"parse": cmd}},
	}
	var last error
	var lastBody string
	for _, body := range payloads {
		b, code, err := r.post("/rci/", body)
		lastBody = string(b)
		if err == nil && code < 300 {
			return lastBody, nil
		}
		if err != nil {
			last = err
		} else {
			last = fmt.Errorf("parse http %d: %s", code, trimLog(lastBody))
		}
	}
	if last == nil {
		last = fmt.Errorf("parse failed")
	}
	return lastBody, last
}

// componentPollGap is how long to wait between polls of a continued RCI call.
var componentPollGap = 700 * time.Millisecond

// parseContinued runs cmd and follows a Keenetic "continued" command with GET
// on the same URL until it finishes or returns an error status.
func (r *RCI) parseContinued(cmd string, wait time.Duration) (string, error) {
	body, err := r.parseRaw(cmd)
	if err != nil {
		return body, err
	}
	return r.awaitContinued("/rci/", body, wait)
}

// refreshComponentCatalog downloads the firmware component index.
// Without it, install answers "component is unavailable" and commit answers
// "commit without a component list".
func (r *RCI) refreshComponentCatalog() (string, error) {
	b, code, err := r.post("/rci/components/list", map[string]any{})
	if err == nil && code < 300 {
		body, aerr := r.awaitContinued("/rci/components/list", string(b), 2*time.Minute)
		if aerr == nil {
			return body, nil
		}
		err = aerr
	} else if err == nil {
		err = fmt.Errorf("components list http %d", code)
	}
	body, perr := r.parseContinued("components list", 2*time.Minute)
	if perr == nil {
		return body, nil
	}
	if err != nil {
		return body, fmt.Errorf("%v; %v", err, perr)
	}
	return body, perr
}

func (r *RCI) awaitContinued(path, body string, wait time.Duration) (string, error) {
	if msg := rciErrorMessage(body); msg != "" {
		return body, fmt.Errorf("%s", msg)
	}
	if !rciContinued(body) {
		return body, nil
	}
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		time.Sleep(componentPollGap)
		b, err := r.get(path)
		if err != nil {
			return body, err
		}
		body = string(b)
		if msg := rciErrorMessage(body); msg != "" {
			return body, fmt.Errorf("%s", msg)
		}
		if !rciContinued(body) {
			return body, nil
		}
	}
	return body, fmt.Errorf("команда не завершилась")
}

func rciContinued(body string) bool {
	v, ok := rciJSON(body)
	if !ok {
		return false
	}
	cont := false
	walkRCI(v, func(m map[string]any) {
		if b, ok := m["continued"].(bool); ok && b {
			cont = true
		}
	})
	return cont
}

func rciErrorMessage(body string) string {
	v, ok := rciJSON(body)
	if !ok {
		return ""
	}
	msg := ""
	walkRCI(v, func(m map[string]any) {
		if msg != "" {
			return
		}
		if s, ok := m["status"].(string); ok && strings.EqualFold(s, "error") {
			if t := strVal(m, "message"); t != "" {
				msg = t
			} else {
				msg = "error"
			}
			return
		}
		arr, ok := m["status"].([]any)
		if !ok {
			return
		}
		for _, item := range arr {
			im, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if !strings.EqualFold(strVal(im, "status"), "error") {
				continue
			}
			if t := strVal(im, "message"); t != "" {
				msg = t
			} else {
				msg = "error"
			}
			return
		}
	})
	return msg
}

func rciJSON(body string) (any, bool) {
	body = strings.TrimSpace(body)
	if body == "" || (body[0] != '{' && body[0] != '[') {
		return nil, false
	}
	var v any
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		return nil, false
	}
	return v, true
}

func walkRCI(cur any, fn func(map[string]any)) {
	switch v := cur.(type) {
	case map[string]any:
		fn(v)
		for _, child := range v {
			walkRCI(child, fn)
		}
	case []any:
		for _, child := range v {
			walkRCI(child, fn)
		}
	}
}

func trimLog(s string) string {
	s = strings.TrimSpace(s)
	// The wizard journal pretty-prints these bodies. A few hundred bytes
	// cut a Keenetic object in the middle, so the cap stays large.
	const max = 64 << 10
	if len(s) > max {
		return s[:max] + "…"
	}
	return s
}

// OpkgDiskSpec turns a USB path/label into Keenetic "LABEL:" / "storage:/".
func OpkgDiskSpec(disk string) string {
	disk = strings.TrimSpace(disk)
	if disk == "" {
		return "storage:/"
	}
	if strings.HasPrefix(disk, "storage:") {
		return disk
	}
	if strings.Contains(disk, "/") && !strings.HasSuffix(disk, ":") {
		parts := strings.Split(strings.Trim(disk, "/"), "/")
		disk = parts[len(parts)-1]
	}
	if strings.HasSuffix(disk, ":/") || strings.HasSuffix(disk, ":") {
		return disk
	}
	return disk + ":"
}

// Components reports which firmware components look installed.
func (r *RCI) Components() map[string]bool {
	for _, p := range []string{"/rci/show/components", "/rci/components", "/rci/show/system/components"} {
		b, err := r.get(p)
		if err != nil || len(b) == 0 {
			continue
		}
		if m := parseComponents(b); len(m) > 0 {
			return m
		}
	}
	if body, err := r.Parse("show components"); err == nil {
		if m := parseComponents([]byte(body)); len(m) > 0 {
			return m
		}
	}
	return map[string]bool{}
}

func parseComponents(body []byte) map[string]bool {
	out := map[string]bool{}
	var generic any
	if err := json.Unmarshal(body, &generic); err == nil {
		walkComponents(generic, out)
	}
	if len(out) == 0 {
		parseComponentsText(string(body), out)
	}
	return out
}

func walkComponents(cur any, out map[string]bool) {
	switch v := cur.(type) {
	case map[string]any:
		name := strings.ToLower(strVal(v, "name", "id", "component", "feature"))
		if name == "" {
			for _, k := range []string{"ssh", "opkg", "ext", "ext-utils", "tun", "tuntap"} {
				if inner, ok := v[k]; ok {
					out[k] = componentOn(inner)
				}
			}
		} else if name == "ssh" || name == "opkg" || name == "ext" || name == "ext-utils" || name == "tun" || name == "tuntap" {
			if _, has := v["installed"]; has {
				out[name] = truthy(v["installed"])
			} else if _, has := v["enabled"]; has {
				out[name] = truthy(v["enabled"])
			} else {
				out[name] = componentOn(v)
			}
		}
		for _, child := range v {
			walkComponents(child, out)
		}
	case []any:
		for _, child := range v {
			walkComponents(child, out)
		}
	}
}

func componentOn(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		l := strings.ToLower(strings.TrimSpace(t))
		return l == "yes" || l == "true" || l == "installed" || l == "on" || l == "enabled"
	case map[string]any:
		if _, ok := t["installed"]; ok {
			return truthy(t["installed"])
		}
		if _, ok := t["enabled"]; ok {
			return truthy(t["enabled"])
		}
		if s := strVal(t, "status", "state"); s != "" {
			return componentOn(s)
		}
		return false
	default:
		return false
	}
}

func truthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		l := strings.ToLower(strings.TrimSpace(t))
		return l == "yes" || l == "true" || l == "1" || l == "on" || l == "installed" || l == "enabled"
	case float64:
		return t != 0
	default:
		return false
	}
}

func parseComponentsText(s string, out map[string]bool) {
	low := strings.ToLower(s)
	for _, name := range []string{"ssh", "opkg", "ext", "ext-utils", "tun", "tuntap"} {
		idx := strings.Index(low, name)
		if idx < 0 {
			continue
		}
		window := low[idx:]
		if len(window) > 160 {
			window = window[:160]
		}
		if strings.Contains(window, "not installed") || strings.Contains(window, "uninstalled") {
			out[name] = false
			continue
		}
		if strings.Contains(window, "installed") || strings.Contains(window, "enabled") || strings.Contains(window, "yes") {
			out[name] = true
		}
	}
}

func parseRCIMedia(b []byte) []USB {
	var generic any
	if err := json.Unmarshal(b, &generic); err != nil {
		return nil
	}
	var raw []any
	switch v := generic.(type) {
	case []any:
		raw = v
	case map[string]any:
		for _, k := range []string{"media", "storage", "list"} {
			if arr, ok := v[k].([]any); ok {
				raw = arr
				break
			}
		}
		if raw == nil {
			raw = []any{v}
		}
	default:
		return nil
	}
	var out []USB
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		label := strVal(m, "label", "name", "id", "uuid")
		fstype := strVal(m, "fstype", "fs", "type")
		path := strVal(m, "directory", "path", "mount")
		if path == "" && label != "" {
			path = "/tmp/mnt/" + strings.TrimSuffix(label, ":")
		}
		if label == "" && path == "" {
			continue
		}
		u := USB{IsOpt: truthy(m["is_opt"]), Path: path, Label: strings.TrimSuffix(label, ":"), FSType: fstype}
		u.ExtOK = strings.Contains(strings.ToLower(u.FSType), "ext") || u.FSType == ""
		if n, ok := numVal(m, "free", "free_space"); ok {
			if n > 1<<20 {
				u.FreeMB = n / (1024 * 1024)
			} else {
				u.FreeMB = n
			}
		}
		if n, ok := numVal(m, "size", "total", "capacity"); ok {
			if n > 1<<20 {
				u.SizeMB = n / (1024 * 1024)
			} else {
				u.SizeMB = n
			}
		}
		out = append(out, u)
	}
	return out
}

func strVal(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

func numVal(m map[string]any, keys ...string) (int64, bool) {
	for _, k := range keys {
		switch v := m[k].(type) {
		case float64:
			return int64(v), true
		case json.Number:
			n, err := v.Int64()
			return n, err == nil
		}
	}
	return 0, false
}

func md5hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func sha256hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

type USB struct {
	Path   string `json:"path"`
	Label  string `json:"label"`
	FSType string `json:"fstype"`
	FreeMB int64  `json:"free_mb"`
	SizeMB int64  `json:"size_mb,omitempty"`
	ExtOK  bool   `json:"ext_ok"`
	IsOpt  bool   `json:"is_opt"`
}
