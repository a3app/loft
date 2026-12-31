package web

import (
	"fmt"
	"strings"

	"rsc.io/qr/coding"
)

// Render only Loft links with a logo. Keep four quiet modules on all sides.
// If a large link cannot use Q, retain the original M encoder's capacity.
func (l qrLogo) render(text string) (string, error) {
	if l.name == "none" || len(text) > 2048 || !strings.HasPrefix(text, "loft://") {
		return qrSVG(text)
	}
	enc := coding.String(text)
	version := coding.Version(4)
	for ; version <= coding.MaxVersion && enc.Bits(version) > version.DataBytes(coding.Q)*8; version++ {
	}
	if version > coding.MaxVersion {
		return qrSVG(text)
	}
	plan, err := coding.NewPlan(version, coding.Q, 0)
	if err != nil {
		return "", err
	}
	code, err := plan.Encode(enc)
	if err != nil {
		return "", err
	}
	size := code.Size
	n := size + 8
	for _, fraction := range []float64{.21, .19, .17, .15, .13, .11} {
		// Limit the footprint on dense matrices with more alignment targets.
		height := min(80, n)
		mark, cut := l.silhouette(size, float64(height)*fraction)
		if !fitsLogo(plan, cut) {
			continue
		}
		var svg strings.Builder
		fmt.Fprintf(&svg, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" role="img" aria-label="QR" data-logo="%s"><rect width="%d" height="%d" fill="#fff"/><g fill="#1A1714"><path d="`, n, n, l.name, n, n)
		drawModules(&svg, code, cut)
		svg.WriteString(`"/>`)
		for _, p := range [][2]int{{4, 4}, {n - 11, 4}, {4, n - 11}} {
			fmt.Fprintf(&svg, `<g transform="translate(%d %d)"><rect width="7" height="7" rx=".36"/><rect x="1" y="1" width="5" height="5" rx=".35" fill="#fff"/><rect x="2" y="2" width="3" height="3" rx=".48"/></g>`, p[0], p[1])
		}
		svg.WriteString("</g>" + mark + "</svg>")
		return svg.String(), nil
	}
	return qrSVG(text)
}

// Count all codewords under the mark and its border as lost, even if the
// original color happens to match. Each Reed-Solomon block has its own
// budget. Reserve part of it for the camera and for imperfect lighting.
func fitsLogo(p *coding.Plan, cut []bool) bool {
	touched := make([]bool, p.DataBytes+p.CheckBytes)
	for i, hide := range cut {
		if !hide {
			continue
		}
		px := p.Pixel[i/len(p.Pixel)][i%len(p.Pixel)]
		switch px.Role() {
		case coding.Data, coding.Check:
			touched[px.Offset()/8] = true
		case coding.Alignment, coding.Extra: // interior alignment targets may lie at the center
		default:
			return false
		}
	}
	checks := p.CheckBytes / p.Blocks
	for i, start := 0, 0; i < p.Blocks; i++ {
		// The final blocks have one more data byte when the split is uneven.
		end := start + p.DataBytes/p.Blocks
		if i >= p.Blocks-p.DataBytes%p.Blocks {
			end++
		}
		check := p.DataBytes + i*checks
		lost := 0
		for _, part := range [][]bool{touched[start:end], touched[check : check+checks]} {
			for _, v := range part {
				if v {
					lost++
				}
			}
		}
		if lost > checks*2/5 {
			return false
		}
		start = end
	}
	return true
}

// Trace the edge of each connected run rather than rounding each module
// separately. This keeps the ink continuous at fractional browser scales.
func drawModules(out *strings.Builder, c *coding.Code, cut []bool) {
	n := c.Size
	black := func(x, y int) bool {
		if x < 0 || y < 0 || x >= n || y >= n || cut[y*n+x] {
			return false
		}
		if (x < 7 && (y < 7 || y >= n-7)) || (x >= n-7 && y < 7) {
			return false
		}
		return c.Black(x, y)
	}
	// Four directed edges at each vertex, clockwise with ink on the right.
	step := [4]int{1, n + 1, -1, -n - 1}
	edges := make([]byte, (n+1)*(n+1))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if !black(x, y) {
				continue
			}
			v := y*(n+1) + x
			if !black(x, y-1) {
				edges[v] |= 1
			}
			if !black(x+1, y) {
				edges[v+1] |= 2
			}
			if !black(x, y+1) {
				edges[v+n+2] |= 4
			}
			if !black(x-1, y) {
				edges[v+n+1] |= 8
			}
		}
	}
	vx := [4]float64{1, 0, -1, 0}
	vy := [4]float64{0, 1, 0, -1}
	for origin := range edges {
		for initial := 0; initial < 4; initial++ {
			if edges[origin]&(1<<initial) == 0 {
				continue
			}
			cmd := "M"
			v, d := origin, initial
			for {
				edges[v] &^= 1 << d
				v += step[d]
				// A right turn keeps diagonally touching islands separate.
				next := (d + 1) % 4
				if edges[v]&(1<<next) == 0 && !(v == origin && next == initial) {
					next = d
					if edges[v]&(1<<next) == 0 && !(v == origin && next == initial) {
						next = (d + 3) % 4
					}
				}
				if next != d {
					x, y := float64(v%(n+1)+4), float64(v/(n+1)+4)
					r := .39
					if next == (d+3)%4 {
						r = .25
					}
					fmt.Fprintf(out, "%s%.2f %.2fQ%.0f %.0f %.2f %.2f", cmd, x-vx[d]*r, y-vy[d]*r, x, y, x+vx[next]*r, y+vy[next]*r)
					cmd = "L"
				}
				if v == origin && next == initial {
					break
				}
				d = next
			}
			out.WriteByte('Z')
		}
	}
}
