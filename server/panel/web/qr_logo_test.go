package web

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/a3app/loft/server/panel/auth"
	"github.com/a3app/loft/server/panel/store"
	"rsc.io/qr/coding"
)

func qrTestPNG(t *testing.T, im image.Image) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestQRLogoSettings(t *testing.T) {
	e := newEnv(t)
	c, csrf := e.owner()
	const path = "/api/settings/qr"
	get := func() string { return e.do("GET", "/api/settings", nil, c, "").body["qr_logo"].(string) }
	if get() != "loft" {
		t.Fatal("missing default")
	}
	change := map[string]any{"logo": "brass", "preview": true}
	if r := e.do("POST", path, change, nil, ""); r.code != 401 {
		t.Fatalf("unauthenticated %d", r.code)
	}
	if r := e.do("POST", path, change, c, ""); r.code != 403 {
		t.Fatalf("no CSRF %d", r.code)
	}
	h, _ := auth.Hash("viewer password!")
	e.srv.Store.Add(store.User{Login: "viewer", Role: store.RoleViewer, Hash: h})
	v := e.do("POST", "/api/login", map[string]string{"login": "viewer", "password": "viewer password!"}, nil, "")
	if r := e.do("POST", path, change, v.cookie, v.body["csrf"].(string)); r.code != 403 {
		t.Fatalf("viewer %d", r.code)
	}
	if r := e.do("POST", path, change, c, csrf); r.code != 200 || !strings.Contains(r.raw(), "loft-qr-brass") || get() != "loft" {
		t.Fatal("preview persisted or returned wrong logo")
	}
	change["preview"] = false
	if r := e.do("POST", path, change, c, csrf); r.code != 200 || get() != "brass" {
		t.Fatal("save failed")
	}
	link := "loft://lt_" + strings.Repeat("a", 48) + "@vpn.example.net/?get=/static/js&ws=/ws&h2=/h2&fp=chrome#alice-phone"
	svg, err := e.srv.profileQR(link)
	if err != nil || !strings.Contains(svg, `data-logo="brass"`) || strings.Contains(svg, link) {
		t.Fatal("wrong member code")
	}
	plain, _ := qrSVG("vless://test")
	if other, _ := e.srv.profileQR("vless://test"); other != plain {
		t.Fatal("VLESS changed")
	}
	for _, bad := range []map[string]string{{"logo": "unknown"}, {"logo": "custom", "png": "<svg/>"}, {"logo": "brass", "png": "invalid"}} {
		if r := e.do("POST", path, bad, c, csrf); r.code != 400 || get() != "brass" {
			t.Fatal("bad upload changed settings")
		}
	}
	im := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for y := 4; y < 36; y++ {
		for x := 4; x < 36; x++ {
			if x < 14 || y > 25 {
				im.Set(x, y, color.Black)
			}
		}
	}
	in := qrTestPNG(t, im)
	if r := e.do("POST", path, map[string]string{"logo": "custom", "png": in}, c, csrf); r.code != 200 || !strings.Contains(r.raw(), "data:image/png;base64,") {
		t.Fatal("custom logo")
	}
	e.do("POST", "/api/settings/panel", map[string]string{"session_idle": "30m", "session_max": "7d", "lang": "ru"}, c, csrf)
	st, _ := e.srv.Settings.Get()
	if get() != "custom" || st.QRPNG == "" || st.QRPNG == in {
		t.Fatal("custom logo not normalized and saved")
	}
	_, cut := storedLogo(st).silhouette(57, 14)
	if !cut[23*57+23] || cut[23*57+33] || !cut[33*57+33] {
		t.Fatal("expected L-shaped clearance")
	}
	if r := e.do("POST", path, map[string]string{"logo": "none"}, c, csrf); r.code != 200 {
		t.Fatalf("clear %d", r.code)
	}
	st, _ = e.srv.Settings.Get()
	plain, _ = qrSVG(link)
	if other, _ := e.srv.profileQR(link); other != plain || st.QRPNG != "" {
		t.Fatal("remove failed")
	}
}

func TestQRLogoContour(t *testing.T) {
	for _, im := range []image.Image{image.NewGray(image.Rect(0, 0, 20, 20)), image.NewNRGBA(image.Rect(0, 0, 20, 20)), image.NewNRGBA(image.Rect(0, 0, 257, 20))} {
		if _, err := customLogo(qrTestPNG(t, im)); err == nil {
			t.Fatal("accepted opaque, empty or oversized image")
		}
	}
	logo := storedLogo(store.Settings{QRLogo: "custom", QRPNG: "corrupt"})
	if logo.name != "loft" {
		t.Fatal("failed fallback")
	}
	p, err := coding.NewPlan(9, coding.Q, 0)
	if err != nil {
		t.Fatal(err)
	}
	n := len(p.Pixel)
	_, cut := logo.silhouette(n, 13)
	if !fitsLogo(p, cut) || cut[(n/2-2)*n+n/2+4] || !cut[(n/2+5)*n+n/2+4] {
		t.Fatal("Loft outline")
	}
	cut[0] = true
	if fitsLogo(p, cut) {
		t.Fatal("finder covered")
	}
	for i := range cut {
		cut[i] = p.Pixel[i/n][i%n].Role() == coding.Data
	}
	if fitsLogo(p, cut) {
		t.Fatal("error budget exceeded")
	}
	for _, length := range []int{80, 115, 150, 210, 450, 830, 2048} {
		link := "loft://" + strings.Repeat("x", length-7)
		svg, err := logo.render(link)
		if err != nil || (length < 1000 && !strings.Contains(svg, `data-logo="loft"`)) {
			t.Fatalf("length %d: %v", length, err)
		}
	}
	if _, err := logo.render("loft://" + strings.Repeat("x", 2048)); err == nil {
		t.Fatal("link too long")
	}
}
