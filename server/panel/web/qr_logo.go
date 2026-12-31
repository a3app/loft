package web

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"net/http"
	"strings"

	"github.com/a3app/loft/server/panel/store"
)

// This dummy profile has no credentials. Settings previews go through the
// same renderer as member links and never need to fetch a member key.
const qrSample = "loft://demo-only@demo.invalid/static/js?type=get&fp=chrome&example=#Loft-Preview"

type qrLogo struct {
	name string
	png  string
	mask image.Image
}

func storedLogo(st store.Settings) qrLogo {
	if st.QRLogo == "custom" {
		if l, err := customLogo(st.QRPNG); err == nil {
			return l
		}
	}
	if st.QRLogo == "brass" || st.QRLogo == "none" {
		return qrLogo{name: st.QRLogo}
	}
	return qrLogo{name: "loft"}
}

// Accept only small PNG rasters. Never interpolate caller-provided SVG,
// URLs or file metadata into the inline SVG returned to the panel.
func customLogo(encoded string) (qrLogo, error) {
	bad := errors.New("invalid transparent logo")
	if len(encoded) > 384<<10 {
		return qrLogo{}, bad
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return qrLogo{}, bad
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 256 || cfg.Height > 256 {
		return qrLogo{}, bad
	}
	im, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return qrLogo{}, bad
	}
	var box image.Rectangle
	visible := 0
	for y := 0; y < cfg.Height; y++ {
		for x := 0; x < cfg.Width; x++ {
			_, _, _, a := im.At(x, y).RGBA()
			if a >= 0x2000 {
				box = box.Union(image.Rect(x, y, x+1, y+1))
				visible++
			}
		}
	}
	// Reject blank images and opaque rectangular backgrounds even if padded.
	if box.Empty() || visible*100 > box.Dx()*box.Dy()*98 {
		return qrLogo{}, bad
	}
	cropped := image.NewNRGBA(image.Rect(0, 0, box.Dx(), box.Dy()))
	for y := 0; y < box.Dy(); y++ {
		for x := 0; x < box.Dx(); x++ {
			cropped.Set(x, y, im.At(x+box.Min.X, y+box.Min.Y))
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, cropped); err != nil {
		return qrLogo{}, bad
	}
	return qrLogo{"custom", base64.StdEncoding.EncodeToString(out.Bytes()), cropped}, nil
}

func (s *Server) settingsQR(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Logo    string `json:"logo"`
		PNG     string `json:"png"`
		Preview bool   `json:"preview"`
	}
	if !readJSON(w, r, 400<<10, &in) {
		return
	}
	l := qrLogo{name: in.Logo}
	switch in.Logo {
	case "loft", "brass", "none":
		if in.PNG != "" {
			fail(w, 400, "unexpected logo image")
			return
		}
	case "custom":
		var err error
		l, err = customLogo(in.PNG)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
	default:
		fail(w, 400, "unknown QR logo")
		return
	}
	svg, err := l.render(qrSample)
	if err != nil {
		fail(w, 500, "QR preview failed")
		return
	}
	if in.Preview {
		auditSkip(r)
	} else {
		if _, err = s.Settings.Update(func(st *store.Settings) { st.QRLogo, st.QRPNG = l.name, l.png }); err != nil {
			fail(w, 500, err.Error())
			return
		}
	}
	ok(w, map[string]string{"qr_logo": l.name, "qr_preview": svg})
}

func (s *Server) profileQR(link string) (string, error) {
	if !strings.HasPrefix(link, "loft://") {
		return qrSVG(link)
	}
	var st store.Settings
	if s.Settings != nil {
		st, _ = s.Settings.Get()
	}
	return storedLogo(st).render(link)
}

// The polygon follows the vector mark in docs/brand/svg/loft-mark.svg.
// Round the ridge symmetrically, with optical centering for the L's foot.
const loftMark = `<path fill="%s" d="M36.42 7.16 Q37.6 5.76 38.78 7.16 L57.6 29.52V63.76A4.4 4.4 0 0 0 62 68.16H84.8A3.2 3.2 0 0 1 88 71.36V86.16A3.84 3.84 0 0 1 84.16 90H21.44A3.84 3.84 0 0 1 17.6 86.16V29.52Z"/><rect x="28.8" y="36.24" width="17.6" height="21.84" rx="2.56" fill="%s"/>`
const brassInk = `<defs><linearGradient id="loft-qr-brass" x1="0%" y1="12%" x2="90%" y2="100%"><stop stop-color="#A3712E"/><stop offset=".26" stop-color="#CDA14D"/><stop offset=".5" stop-color="#E1B863"/><stop offset=".72" stop-color="#CA9B4C"/><stop offset="1" stop-color="#AC7630"/></linearGradient></defs>`

func (l qrLogo) silhouette(size int, height float64) (string, []bool) {
	cut := make([]bool, size*size)
	center := float64(size+8) / 2
	gap := math.Max(1.42, height*.155)
	if l.mask != nil {
		b := l.mask.Bounds()
		scale := height / float64(max(b.Dx(), b.Dy()))
		w, h := scale*float64(b.Dx()), scale*float64(b.Dy())
		// Test nearby alpha pixels only, including holes and concave corners.
		for y := 0; y < b.Dy(); y++ {
			for x := 0; x < b.Dx(); x++ {
				_, _, _, a := l.mask.At(x, y).RGBA()
				if a < 0x2000 {
					continue
				}
				px := float64(size/2) - w/2 + (float64(x)+.5)*scale
				py := float64(size/2) - h/2 + (float64(y)+.5)*scale
				radius := gap + .71*scale
				for j := max(0, int(py-radius)); j < size && float64(j) <= py+radius; j++ {
					for i := max(0, int(px-radius)); i < size && float64(i) <= px+radius; i++ {
						dx, dy := float64(i)-px, float64(j)-py
						if dx*dx+dy*dy <= radius*radius {
							cut[j*size+i] = true
						}
					}
				}
			}
		}
		return fmt.Sprintf(`<image x="%.5f" y="%.5f" width="%.5f" height="%.5f" href="data:image/png;base64,%s"/>`, center-w/2, center-h/2, w, h, l.png), cut
	}
	scale := height / 83.54
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			px, py := float64(x-size/2)/scale+49.8, float64(y-size/2)/scale+48.23
			cut[y*size+x] = nearLoft(px, py, gap/scale)
		}
	}
	glyph := fmt.Sprintf(loftMark, "#1A1714", "#E8B84A")
	if l.name == "brass" {
		glyph = brassInk + fmt.Sprintf(loftMark, "url(#loft-qr-brass)", "#1A1714")
	}
	return fmt.Sprintf(`<g transform="translate(%g %g) scale(%.8f) translate(-49.8 -48.23)">%s</g>`, center, center, scale, glyph), cut
}

func nearLoft(x, y, pad float64) bool {
	points := [...][2]float64{{17.6, 29.52}, {37.6, 6.46}, {57.6, 29.52}, {57.6, 68.16}, {88, 68.16}, {88, 90}, {17.6, 90}}
	inside := false
	for i, a := range points {
		b := points[(i+1)%len(points)]
		dx, dy := b[0]-a[0], b[1]-a[1]
		t := min(1., max(0., ((x-a[0])*dx+(y-a[1])*dy)/(dx*dx+dy*dy)))
		u, v := x-a[0]-t*dx, y-a[1]-t*dy
		if u*u+v*v <= pad*pad {
			return true
		}
		if (a[1] > y) != (b[1] > y) && x < a[0]+dx*(y-a[1])/dy {
			inside = !inside
		}
	}
	return inside
}
