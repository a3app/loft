// Package memberlink encodes a Loft member profile that reaches the node
// through one assigned proxy. Both credentials belong in the client's
// protected token store. The endpoint, logs and process args stay public.
package memberlink

import (
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
)

// Target is consumed inside the local authenticated bridge. No listener,
// DNS lookup or IP route is installed for it.
const Target = "member.loft.invalid:443"
const Prefix = "lm1."

var ErrProfile = errors.New("invalid Loft member transport profile")

func IsMember(kind string) bool {
	switch kind {
	case "loft-vless", "loft-trojan", "loft-ss":
		return true
	}
	return false
}

func Pack(key, link string) (token, endpoint, kind string, err error) {
	u, e := url.Parse(link)
	if e != nil || !strings.HasPrefix(key, "lt_") || len(key) != 51 || !valid(u) {
		return "", "", "", ErrProfile
	}
	u.Fragment = ""
	u.RawFragment = ""
	return Prefix + key + "." + base64.RawURLEncoding.EncodeToString([]byte(u.String())), u.Host, "loft-" + u.Scheme, nil
}

func valid(u *url.URL) bool {
	if u == nil || u.User == nil || u.User.Username() == "" || u.Hostname() == "" || u.Port() == "" || u.Path != "" || u.Opaque != "" {
		return false
	}
	q := u.Query()
	switch u.Scheme {
	case "ss":
		return u.RawQuery == "" && u.User.Username() == "2022-blake3-aes-128-gcm"
	case "vless", "trojan":
		for k, v := range q {
			if len(v) != 1 {
				return false
			}
			switch k {
			case "security", "sni", "type", "flow", "fp", "pbk", "sid", "encryption":
			default:
				return false
			}
		}
		if q.Get("type") != "tcp" || q.Get("sni") == "" {
			return false
		}
		if u.Scheme == "trojan" {
			return q.Get("security") == "tls"
		}
		return q.Get("security") == "reality" && q.Get("pbk") != "" && q.Get("flow") == "xtls-rprx-vision"
	}
	return false
}

func Unpack(token, kind, endpoint string) (string, *url.URL, error) {
	rest, ok := strings.CutPrefix(token, Prefix)
	key, data, split := strings.Cut(rest, ".")
	if !ok || !split || !strings.HasPrefix(key, "lt_") || len(key) != 51 || len(data) > 4096 {
		return "", nil, ErrProfile
	}
	b, e := base64.RawURLEncoding.DecodeString(data)
	if e != nil {
		return "", nil, ErrProfile
	}
	u, e := url.Parse(string(b))
	if e != nil || !valid(u) || kind != "loft-"+u.Scheme || !strings.EqualFold(u.Host, endpoint) {
		return "", nil, ErrProfile
	}
	return key, u, nil
}
