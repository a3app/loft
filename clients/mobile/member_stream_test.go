package mobile

import (
	"github.com/a3app/loft/internal/identity"
	"github.com/a3app/loft/internal/memberlink"
	"testing"
)

func TestMemberTransportShare(t *testing.T) {
	key, _, _ := identity.NewKey()
	for _, raw := range []string{"vless://abc@host.test:4433?security=reality&flow=xtls-rprx-vision&sni=host.test&pbk=x&type=tcp", "trojan://abc@host.test:4434?security=tls&sni=host.test&type=tcp", "ss://2022-blake3-aes-128-gcm:a%3Ab@host.test:8388"} {
		token, host, kind, e := memberlink.Pack(key, raw)
		if e != nil {
			t.Fatal(e)
		}
		text, e := ParseShare("loft://" + token + "@" + host + "/?type=" + kind + "#alice")
		if e != nil {
			t.Fatal(kind, e)
		}
		for i := 0; i < 2; i++ {
			c, _, e := decodeFile([]byte(text))
			if e != nil || primaryType(c) != kind || c.Token != token || len(loftOnly(c).Outbounds) != 1 || c.Outbounds[0].URL != "https://"+host {
				t.Fatal(kind, "import", e)
			}
			text, e = ParseShare(text)
			if e != nil {
				t.Fatal(e)
			}
		}
	}
}
