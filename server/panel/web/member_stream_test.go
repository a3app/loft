package web

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/a3app/loft/internal/config"
	"github.com/a3app/loft/internal/identity"
	"github.com/a3app/loft/internal/memberlink"
	"github.com/a3app/loft/server/panel/admproto"
	"gopkg.in/yaml.v3"
)

type testInboundProfiles struct{ links admproto.InboundLinks }

func (a testInboundProfiles) Call(_ context.Context, op string, in, out any) error {
	if op == admproto.OpInboundSync {
		*out.(*admproto.InboundLinks) = a.links
	}
	return nil
}
func TestNetworkMemberProfiles(t *testing.T) {
	key, _, _ := identity.NewKey()
	a := testInboundProfiles{admproto.InboundLinks{
		"sstp":   "sstp://loft-test:example@host.test:4435#test",
		"ss":     "ss://2022-blake3-aes-128-gcm:ZGVtbw%3D%3D%3AZGVtbw%3D%3D@host.test:8388#test",
		"trojan": "trojan://test@host.test:4434?security=tls&sni=host.test&type=tcp#test",
		"vless":  "vless://67740cfa-9d4c-42d2-9114-4134548dd77c@host.test:4433?encryption=none&flow=xtls-rprx-vision&fp=chrome&pbk=R139ipzrcmXhMSmAaXbHkYXui24515xtW0_yrTn2TLI&security=reality&sid=12345678&sni=example.com&type=tcp#test",
	}}
	s := newEnv(t).srv
	out := memberKeyOut{IssuedKey: admproto.IssuedKey{Key: key, ID: "test"}}
	s.attachInbounds(t.Context(), a, &out, []string{"vless", "ss", "trojan", "sstp"})
	if out.SSTP != a.links["sstp"] || !strings.Contains(out.SSTPQR, "<svg") {
		t.Fatal("missing native SSTP profile")
	}
	if len(out.MemberProfiles) != 3 || out.VLESS != a.links["vless"] || out.Trojan != a.links["trojan"] || out.SS != a.links["ss"] {
		t.Fatal("proxy links or profiles missing")
	}
	var vpn struct {
		Kind, Username, Password string
		Outbounds                []config.Outbound
	}
	if yaml.Unmarshal([]byte(out.SSTPFile), &vpn) != nil || vpn.Kind != "sstp" || vpn.Username != "loft-test" || vpn.Password != "example" || len(vpn.Outbounds) != 1 || vpn.Outbounds[0].Type != "sstp" || vpn.Outbounds[0].URL != "https://host.test:4435" {
		t.Fatal("invalid SSTP download")
	}
	for proto, p := range out.MemberProfiles {
		var cfg config.ClientConfig
		if yaml.Unmarshal([]byte(p.File), &cfg) != nil || len(cfg.Outbounds) != 1 || cfg.P2P == nil || *cfg.P2P {
			t.Fatal("invalid download", proto)
		}
		u, err := url.Parse(p.Link)
		if err != nil || u.Scheme != "loft" || u.User.Username() != cfg.Token || "https://"+u.Host != cfg.Outbounds[0].URL || u.Query().Get("type") != cfg.Outbounds[0].Type || !strings.Contains(p.QR, "<svg") {
			t.Fatal("profile mismatch", proto)
		}
		k, inner, e := memberlink.Unpack(cfg.Token, "loft-"+proto, u.Host)
		original, _ := url.Parse(strings.TrimSuffix(a.links[proto], "#test"))
		if e != nil || k != key || inner.String() != original.String() {
			t.Fatal("wrong carrier", proto)
		}
	}
}
