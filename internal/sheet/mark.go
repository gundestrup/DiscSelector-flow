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

// apart is the room in mm from the name to the address.
const apart = 4.0

func markWidth(tall float64) float64 { return tall * markW / markH }

func bothWidth(tall float64) float64 { return markWidth(tall) + apart + addressWidth(tall) }

// sign puts the logo, the name and the address on the frame of a titlesheet, where
// the originals have their own print: at the bottom, or else at the top. It keeps
// clear of everything else, and leaves out what does not fit.
func sign(b *strings.Builder, s Sheet, d Design, heading string) signed {
	if len(s.Outline) == 0 || len(s.Panels) == 0 {
		return signed{}
	}
	piece := s.Outline[len(s.Outline)-1] // where there are several, on the last
	g := signer{b: b, s: s, piece: piece, taken: s.taken(heading)}
	g.ink, g.accent = signInks(s, d)
	left, right := g.edges()
	if a, ok := g.find(markWidth, left, true, false); ok {
		g.putMark(a)
	} else if a, ok := g.find(markWidth, right, false, false); ok {
		g.putMark(a)
	}
	if a, ok := g.find(addressWidth, right, false, false); ok {
		g.putAddress(a)
	}
	if !g.on.mark && !g.on.address {
		if a, ok := g.find(bothWidth, right, false, true); ok {
			tall := a.y1 - a.y0
			g.putMark(box{a.x0, a.y0, a.x0 + markWidth(tall), a.y1})
			g.putAddress(box{a.x1 - addressWidth(tall), a.y0, a.x1, a.y1})
		}
	}
	if !g.on.mark {
		if a, ok := g.find(markWidth, right, false, true); ok {
			g.putMark(a)
		}
	}
	if !g.on.address {
		if a, ok := g.find(addressWidth, right, false, true); ok {
			g.putAddress(a)
		}
	}
	return g.on
}

// signInks are the colours that can be read on the frame.
func signInks(s Sheet, d Design) (ink, accent string) {
	switch {
	case s.Style == "label", d.Color == "#ffffff":
		return text, "#e65c00"
	case d.defs == nil && dark(d.Color):
		return d.ink, "#ff7a1f"
	}
	return d.ink, d.ink
}

// signer finds room on a titlesheet for the logo, the name and the address.
type signer struct {
	b           *strings.Builder
	s           Sheet
	piece       [][2]float64 // the part of the sheet to sign
	taken       []box
	ink, accent string
	on          signed
}

func (g *signer) putMark(a box) {
	g.b.WriteString(drawMark(a, g.ink, g.accent))
	g.on.mark = true
	g.taken = append(g.taken, a.grown(apart/2))
}

func (g *signer) putAddress(a box) {
	g.b.WriteString(drawAddress(a, g.ink))
	g.on.address = true
	g.taken = append(g.taken, a.grown(apart/2))
}

// edges are the places to stand at, from the outside in: the edges of the
// columns, at the notches too.
func (g *signer) edges() (left, right []float64) {
	s := g.s
	for _, p := range s.Panels {
		left, right = append(left, p.L), append(right, p.R)
	}
	if s.Style == "album" {
		x0, _, x1, _ := bounds(g.piece)
		left, right = []float64{x0 + 4.7}, []float64{x1 - 4.7}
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
	return left, right
}

// find takes the first edge, unless there is much more room at a later one.
func (g *signer) find(width func(tall float64) float64, edges []float64, fromLeft, top bool) (best box, ok bool) {
	for _, x := range edges {
		if a := g.largest(width, x, fromLeft, top); (a.y1-a.y0)*.75 > best.y1-best.y0 {
			best = a
		}
	}
	return best, best != box{}
}

// largest is the largest box that fits at the edge x.
func (g *signer) largest(width func(tall float64) float64, x float64, fromLeft, top bool) box {
	const tallest, smallest, step = 4.6, 2.4, .1 // mm
	for tall := tallest; tall >= smallest; tall -= step {
		a := box{x0: x, x1: x + width(tall)}
		if !fromLeft {
			a.x0, a.x1 = x-width(tall), x
		}
		y := g.middle(a.x0, a.x1, top)
		a.y0, a.y1 = y-tall/2, y+tall/2
		if g.fits(a) {
			return a
		}
	}
	return box{}
}

// middle is the height between the columns and the edge of the sheet.
func (g *signer) middle(x0, x1 float64, top bool) float64 {
	s := g.s
	_, py0, _, py1 := bounds(g.piece)
	edge := py1
	if top {
		edge = py0
	}
	if s.Style == "album" {
		if top {
			return edge + 2.35
		}
		return edge - 2.35
	}
	if s.Style == "label" && !top { // beside the name of the unit
		return s.Panels[len(s.Panels)-1].B + 2.3
	}
	if t := s.TitleBar; t != nil && (t[1] < s.H/2) == top {
		return t[1] + t[3]/2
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

// fits tells whether a is on the sheet and clear of everything on it.
func (g *signer) fits(a box) bool {
	const clear = .7 // mm
	a = a.grown(clear)
	for _, p := range [][2]float64{{a.x0, a.y0}, {a.x1, a.y0}, {a.x0, a.y1}, {a.x1, a.y1}} {
		if !inside(g.piece, p) {
			return false
		}
	}
	return !slices.ContainsFunc(g.taken, a.meets)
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
