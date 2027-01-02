package memberlink

import (
	"strings"
	"testing"
)

func TestBoundProfile(t *testing.T) {
	key := "lt_" + strings.Repeat("a", 48)
	for _, proto := range []string{"ss", "trojan", "vless"} {
		link := map[string]string{
			"ss":     "ss://2022-blake3-aes-128-gcm:x%3Ay@host.test:8388",
			"trojan": "trojan://demo@host.test:4434?security=tls&sni=host.test&type=tcp",
			"vless":  "vless://u@host.test:4433?security=reality&sni=host.test&type=tcp&pbk=p&flow=xtls-rprx-vision",
		}[proto]
		tok, host, kind, e := Pack(key, link+"#label")
		if e != nil || kind != "loft-"+proto {
			t.Fatal(proto, e)
		}
		k, u, e := Unpack(tok, kind, host)
		if e != nil || k != key || u.String() != link {
			t.Fatal(proto, "round trip")
		}
		for _, bad := range [][3]string{{tok, kind, "other.test:443"}, {tok, "get", host}, {key, kind, host}, {tok + "!", kind, host}} {
			if _, _, e = Unpack(bad[0], bad[1], bad[2]); e == nil {
				t.Fatal("mismatched carrier")
			}
		}
	}
	for _, raw := range []string{"trojan://a@x:443?security=none&type=tcp&sni=x", "trojan://a@x:443?security=tls&type=tcp&sni=x&allowInsecure=1", "ss://bad:p@x:443", "https://u@x:443"} {
		if _, _, _, e := Pack(key, raw); e == nil {
			t.Fatal("unsupported link")
		}
	}
}
