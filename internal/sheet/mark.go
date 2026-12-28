package sheet

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"
)

// Home is where the program and its source code are.
const Home = "https://github.com/gundestrup/DiscSelector-flow"

// mark is the logo and the name, markW × markH in its own units, with INK and
// ACCENT for the colours. It is made by scripts/draw-headline.py.
//
//go:embed mark.svg
var mark string

const (
	markW, markH = 1734, 176
	markTall     = 5.0 // mm on paper
	markEdge     = 8.0 // mm to the edges of the paper
)

// box is a rectangle in mm.
type box struct{ x0, y0, x1, y1 float64 }

func (a box) meets(b box) bool { return a.x0 < b.x1 && b.x0 < a.x1 && a.y0 < b.y1 && b.y0 < a.y1 }

func (a box) grown(by float64) box { return box{a.x0 - by, a.y0 - by, a.x1 + by, a.y1 + by} }

// drawMark draws the logo and name, as tall as b.
func drawMark(b box, ink, accent string) string {
	return fmt.Sprintf(`<g class="mark" transform="translate(%.2f %.2f) scale(%.5f)">%s</g>`, b.x0, b.y0, (b.y1-b.y0)/markH,
		strings.NewReplacer("INK", ink, "ACCENT", accent).Replace(strings.TrimSpace(mark)))
}

// addressSize is the letter size of the address beside a mark this tall.
const addressSize = .6

func address() string { return strings.TrimPrefix(Home, "https://") }

func addressWidth(tall float64) float64 { return textWidth(address(), tall*addressSize) }

func drawAddress(b box, ink string) string {
	size := (b.y1 - b.y0) * addressSize
	return fmt.Sprintf(`<a href="%s" target="_blank" rel="noopener"><text x="%.2f" y="%.2f" font-size="%.2f" fill="%s" text-anchor="end">%s</text></a>`,
		Home, b.x1, (b.y0+b.y1)/2+size*.36, size, ink, address())
}

// signed tells what is on a titlesheet already.
type signed struct{ mark, address bool }

// signature is the logo and name at the bottom left of the paper and the address
// at the bottom right, for what is not on the titlesheet. What would touch the
// taken part of the paper is left out.
func signature(w, h float64, taken box, on signed) string {
	const ink, accent = "#142136", "#e65c00"
	bottom := h - markEdge
	name := box{markEdge, bottom - markTall, markEdge + markTall*markW/markH, bottom}
	link := box{w - markEdge - addressWidth(markTall), bottom - markTall, w - markEdge, bottom}
	out := ""
	if !on.mark && !name.meets(taken) {
		out += drawMark(name, ink, accent)
	}
	if !on.address && !link.meets(taken) {
		out += drawAddress(link, ink)
	}
	return out
}

// sign puts the logo, the name and the address on the frame of a titlesheet, where
// the originals have their own print: at the bottom, or else at the top. It keeps
// clear of everything else, and leaves out what does not fit.
func sign(b *strings.Builder, s Sheet, d Design, heading string) (on signed) {
	const (
		tallest, smallest, step = 4.6, 2.4, .1 // mm
		clear                   = .7
		apart                   = 4.0 // from the name to the address
	)
	if len(s.Outline) == 0 || len(s.Panels) == 0 {
		return on
	}
	piece := s.Outline[len(s.Outline)-1] // where there are several, on the last
	px0, py0, px1, py1 := bounds(piece)
	taken := s.taken(heading)
	fits := func(a box) bool {
		a = a.grown(clear)
		for _, p := range [][2]float64{{a.x0, a.y0}, {a.x1, a.y0}, {a.x0, a.y1}, {a.x1, a.y1}} {
			if !inside(piece, p) {
				return false
			}
		}
		return !slices.ContainsFunc(taken, a.meets)
	}

	// The edges to stand at: those of the columns, at the notches too.
	var left, right []float64
	for _, p := range s.Panels {
		left, right = append(left, p.L), append(right, p.R)
	}
	if s.Style == "album" {
		left, right = []float64{px0 + 4.7}, []float64{px1 - 4.7}
	}
	for _, n := range s.Notches {
		right = append(right, n[0]-1.5)
	}
	if s.Style == "label" { // the corners are round
		for i := range 4 {
			right = append(right, s.Panels[0].R-4*float64(i+1))
		}
	}
	slices.Sort(left)
	slices.Sort(right)
	slices.Reverse(right)

	// middle is the height between the columns and the edge of the sheet.
	middle := func(x0, x1 float64, top bool) float64 {
		if s.Style == "album" {
			if top {
				return py0 + 2.35
			}
			return py1 - 2.35
		}
		if s.Style == "label" && !top { // beside the name of the unit
			return s.Panels[len(s.Panels)-1].B + 2.3
		}
		if t := s.TitleBar; t != nil && (t[1] < s.H/2) == top {
			return t[1] + t[3]/2
		}
		edge := py0
		if !top {
			edge = py1
		}
		near := (py0 + py1) / 2
		for _, p := range s.Panels {
			switch {
			case p.R <= x0 || p.L >= x1 || p.B < py0 || p.T > py1:
			case top:
				near = min(near, p.T)
			default:
				near = max(near, p.B)
			}
		}
		return (near + edge) / 2
	}
	// largest is the largest box that fits at the edge x.
	largest := func(width func(tall float64) float64, x float64, fromLeft, top bool) (a box) {
		for tall := tallest; tall >= smallest; tall -= step {
			a = box{x0: x, x1: x + width(tall)}
			if !fromLeft {
				a.x0, a.x1 = x-width(tall), x
			}
			y := middle(a.x0, a.x1, top)
			a.y0, a.y1 = y-tall/2, y+tall/2
			if fits(a) {
				return a
			}
		}
		return box{}
	}
	// find takes the first edge, unless there is much more room at a later one.
	find := func(width func(tall float64) float64, edges []float64, fromLeft, top bool) (best box, ok bool) {
		for _, x := range edges {
			if a := largest(width, x, fromLeft, top); (a.y1-a.y0)*.75 > best.y1-best.y0 {
				best = a
			}
		}
		return best, best != box{}
	}
	markWidth := func(tall float64) float64 { return tall * markW / markH }
	both := func(tall float64) float64 { return markWidth(tall) + apart + addressWidth(tall) }

	ink, accent := d.ink, d.ink
	switch {
	case s.Style == "label", d.Color == "#ffffff":
		ink, accent = text, "#e65c00"
	case d.defs == nil && dark(d.Color):
		accent = "#ff7a1f"
	}
	put := func(a box, isMark bool) {
		if isMark {
			b.WriteString(drawMark(a, ink, accent))
			on.mark = true
		} else {
			b.WriteString(drawAddress(a, ink))
			on.address = true
		}
		taken = append(taken, a.grown(apart/2))
	}
	if a, ok := find(markWidth, left, true, false); ok {
		put(a, true)
	} else if a, ok := find(markWidth, right, false, false); ok {
		put(a, true)
	}
	if a, ok := find(addressWidth, right, false, false); ok {
		put(a, false)
	}
	if !on.mark && !on.address {
		if a, ok := find(both, right, false, true); ok {
			tall := a.y1 - a.y0
			put(box{a.x0, a.y0, a.x0 + markWidth(tall), a.y1}, true)
			put(box{a.x1 - addressWidth(tall), a.y0, a.x1, a.y1}, false)
		}
	}
	if !on.mark {
		if a, ok := find(markWidth, right, false, true); ok {
			put(a, true)
		}
	}
	if !on.address {
		if a, ok := find(addressWidth, right, false, true); ok {
			put(a, false)
		}
	}
	return on
}

// taken is every part of a sheet with something on it.
func (s Sheet) taken(heading string) []box {
	var out []box
	add := func(r [4]float64) { out = append(out, box{r[0], r[1], r[0] + r[2], r[1] + r[3]}) }
	for _, p := range s.Panels {
		b := box{p.L, p.T, p.R, p.B}
		if s.Style == "label" { // the name of the unit is below
			out = append(out, box{p.L, p.B, p.L + min(p.R-p.L, textWidth(heading, 2.6)) + 2, p.B + 4})
		}
		if s.Gutter {
			b.x0 -= 5
		}
		out = append(out, b)
	}
	for _, n := range s.Notches {
		add(n)
	}
	for _, t := range s.Ticks {
		out = append(out, box{t[0] - 1, t[1] - 3, t[0] + t[2] + 1, t[1] + t[3]})
	}
	if s.TitleBar != nil {
		add(*s.TitleBar)
	}
	if s.Thumb != nil {
		add(*s.Thumb)
	}
	if s.Fold > 0 {
		out = append(out, box{0, s.Fold, s.W, s.H})
	}
	if s.Style == "panel" && s.TitleBar == nil {
		x, end, size := s.headingAt()
		width := min(end-x, textWidth(heading, size)*1.12)
		out = append(out, box{x, 0, x + width + 2, s.Panels[0].T})
	}
	return out
}

// inside tells whether p is in the closed line poly.
func inside(poly [][2]float64, p [2]float64) bool {
	in := false
	for i, a := range poly {
		b := poly[(i+1)%len(poly)]
		if (a[1] > p[1]) != (b[1] > p[1]) && p[0] < (b[0]-a[0])*(p[1]-a[1])/(b[1]-a[1])+a[0] {
			in = !in
		}
	}
	return in
}
