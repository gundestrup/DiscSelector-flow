package sheet

import (
	"cmp"
	"fmt"
	"html"
	"math"
	"math/rand/v2" // nosemgrep: go.lang.security.audit.crypto.math_random.math-random-used -- fixed seed: reprints look the same
	"slices"
	"strings"
)

type Paper struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	W    float64 `json:"w"` // portrait, mm
	H    float64 `json:"h"`
}

var Papers = []Paper{
	{"a4", "A4", 210, 297},
	{"a3", "A3", 297, 420},
	{"legal", "US Legal (8½ × 14 in)", 215.9, 355.6},
	{"letter", "US Letter (8½ × 11 in)", 215.9, 279.4},
	{"tabloid", "US Tabloid (11 × 17 in)", 279.4, 431.8},
}

func PaperByID(id string) (Paper, bool) {
	i := slices.IndexFunc(Papers, func(p Paper) bool { return p.ID == id })
	if i < 0 {
		return Paper{}, false
	}
	return Papers[i], true
}

// TextOnly prints nothing but the titles, on a preprinted sheet.
const TextOnly = "text"

// Original gives every sheet the frame colour Discgear printed it in.
const Original = "black"

type Design struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"` // swatch, and frame colour when defs is empty
	ink   string // text on the frame
	panel string
	defs  func() string // defines #frame
}

var Designs = []Design{
	{Original, "Original colour", "#262626", "#fff", "#fff", nil},
	{"ink", "Black and White (ink saver)", "#ffffff", "#111", "#fff", nil},
	{TextOnly, "Text only (for blank Discgear sheets)", "#ffffff", "#111", "#fff", nil},
	{"orange", "Discware Orange", "#ff6600", "#fff", "#fff", func() string {
		return gradient("#ff8a1f", "#ff6600", "#d94e00")
	}},
	{"blue", "Blue Light", "#1769aa", "#fff", "#f6fbff", func() string {
		return gradient("#5cc3f2", "#1769aa", "#0a2f5c")
	}},
	{"green", "Green", "#2e7d32", "#fff", "#f8fcf6", func() string {
		return gradient("#8bc34a", "#2e7d32", "#123d17")
	}},
	{"sunset", "Sunset", "#b0305c", "#fff", "#fffaf5", func() string {
		return gradient("#ffb347", "#d6336c", "#3b1053")
	}},
	{"space", "Space", "#0b1030", "#fff", "#f7f8ff", func() string {
		r := rand.New(rand.NewPCG(7, 7)) // fixed seed: reprints look the same
		var b strings.Builder
		b.WriteString(`<pattern id="frame" width="90" height="90" patternUnits="userSpaceOnUse"><rect width="90" height="90" fill="#0b1030"/>`)
		for range 90 {
			fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="%.2f" fill="#fff" opacity="%.2f"/>`, r.Float64()*90, r.Float64()*90, .1+r.Float64()*.35, .3+r.Float64()*.7)
		}
		b.WriteString(`</pattern>`)
		return b.String()
	}},
	{"discs", "Discs", "#4a4f5a", "#fff", "#fff", func() string {
		return `<pattern id="frame" width="14" height="14" patternUnits="userSpaceOnUse"><rect width="14" height="14" fill="#4a4f5a"/>` +
			`<g fill="none" stroke="#868d9c" stroke-width=".35"><circle cx="7" cy="7" r="5.6"/><circle cx="7" cy="7" r="3.6" opacity=".5"/><circle cx="7" cy="7" r="1.3"/></g></pattern>`
	}},
}

func gradient(a, b, c string) string {
	return fmt.Sprintf(`<linearGradient id="frame" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="%s"/><stop offset=".5" stop-color="%s"/><stop offset="1" stop-color="%s"/></linearGradient>`, a, b, c)
}

func DesignByID(id string) Design {
	for _, d := range Designs {
		if d.ID == id {
			return d
		}
	}
	return Designs[0]
}

// Item is one disc on a titlesheet.
type Item struct {
	Slot          int
	Artist, Title string
}

type Options struct {
	Type       Type
	Layout     string
	Capacity   int
	UnitLabel  string
	UnitName   string
	Items      []Item
	Design     string
	Paper      Paper
	Order      string // slot, artist or title
	TitleFirst bool   // "Title - Artist" instead of "Artist - Title"
	FullID     bool   // print A07 instead of 7
	ScaleX     float64
	ScaleY     float64
	OffsetX    float64 // mm
	OffsetY    float64
}

type row struct {
	num, first, second string
}

func (o Options) rows() map[int]row {
	items := slices.Clone(o.Items)
	key := func(i Item) string {
		if o.Order == "artist" {
			return strings.ToLower(cmp.Or(i.Artist, i.Title) + "\x00" + i.Title)
		}
		return strings.ToLower(cmp.Or(i.Title, i.Artist))
	}
	sorted := o.Order == "artist" || o.Order == "title"
	if sorted {
		slices.SortStableFunc(items, func(a, b Item) int {
			return cmp.Or(cmp.Compare(key(a), key(b)), cmp.Compare(a.Slot, b.Slot))
		})
	}
	num := func(slot int) string {
		if o.FullID {
			return fmt.Sprintf("%s%02d", o.UnitLabel, slot)
		}
		return fmt.Sprint(slot)
	}
	out := map[int]row{}
	if !sorted { // empty slots keep their number so they can be written by hand
		for s := 1; s <= o.Capacity; s++ {
			out[s] = row{num: num(s)}
		}
	}
	for i, it := range items {
		at := it.Slot
		if sorted {
			at = i + 1
		}
		r := row{num: num(it.Slot), first: it.Artist, second: it.Title}
		if o.TitleFirst {
			r.first, r.second = r.second, r.first
		}
		out[at] = r
	}
	return out
}

const pageMargin = 5 // mm most printers cannot print on

type tile struct{ x0, x1 float64 }

// tiles splits a sheet between its columns when the paper is too small.
func tiles(s Sheet, sx, sy float64, p Paper) (w, h float64, out []tile, err error) {
	sw, sh := s.W*sx, s.H*sy
	fits := func(pw, ph float64) bool { return sw <= pw-2*pageMargin && sh <= ph-2*pageMargin }
	portrait, landscape := fits(p.W, p.H), fits(p.H, p.W)
	switch whole := []tile{{0, s.W}}; {
	case portrait && (sh > sw || !landscape):
		return p.W, p.H, whole, nil
	case landscape:
		return p.H, p.W, whole, nil
	}
	if s.Style == "panel" && sh <= p.W-2*pageMargin {
		best := math.Inf(1)
		for i := 0; i+1 < len(s.Panels); i++ {
			if s.Panels[i+1].L < s.Panels[i].R {
				continue
			}
			cut := (s.Panels[i].R + s.Panels[i+1].L) / 2
			if widest := max(cut, s.W-cut); widest < best {
				best, out = widest, []tile{{0, cut}, {cut, s.W}}
			}
		}
		if best*sx <= p.H-2*pageMargin {
			return p.H, p.W, out, nil
		}
	}
	return 0, 0, nil, fmt.Errorf("a %.0f × %.0f mm titlesheet does not fit on %s, choose larger paper", sw, sh, p.Name)
}

// Page is one piece of paper.
type Page struct {
	W, H float64
	SVG  string
}

// Render draws the titlesheet of a unit.
func Render(o Options) ([]Page, error) {
	if len(o.Type.Layouts) == 0 {
		return nil, fmt.Errorf("unknown storage unit type")
	}
	layout := o.Type.Layouts[0]
	for _, l := range o.Type.Layouts {
		if l.ID == o.Layout {
			layout = l
		}
	}
	rows, d := o.rows(), DesignByID(o.Design)
	var out []Page
	for _, s := range pages(o.Type, layout, o.Capacity) {
		w, h, ts, err := tiles(s, o.ScaleX, o.ScaleY, o.Paper)
		if err != nil {
			return nil, err
		}
		body, on := drawSheet(s, d, o, rows)
		for i, t := range ts {
			out = append(out, Page{w, h, drawPage(s, t, i, len(ts), body, on, d, o, w, h)})
		}
	}
	return out, nil
}

func drawPage(s Sheet, t tile, i, n int, body string, on signed, d Design, o Options, w, h float64) string {
	var b strings.Builder
	tw, th := (t.x1-t.x0)*o.ScaleX, s.H*o.ScaleY
	ox, oy := (w-tw)/2+o.OffsetX, (h-th)/2+o.OffsetY
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.2fmm" height="%.2fmm" viewBox="0 0 %.2f %.2f" font-family="Arial, Helvetica, 'Liberation Sans', sans-serif">`, w, h, w, h)
	b.WriteString(`<defs>`)
	if d.defs != nil {
		b.WriteString(d.defs())
	}
	fmt.Fprintf(&b, `<clipPath id="tile"><rect x="%.2f" y="-1" width="%.2f" height="%.2f"/></clipPath></defs>`, t.x0-.15, t.x1-t.x0+.3, s.H+2)
	fmt.Fprintf(&b, `<g transform="translate(%.3f %.3f) scale(%.4f %.4f) translate(%.3f 0)"><g clip-path="url(#tile)">%s</g></g>`, ox, oy, o.ScaleX, o.ScaleY, -t.x0, body)
	// Crop marks just outside the corners.
	b.WriteString(`<g stroke="#999" stroke-width=".15">`)
	for _, x := range []float64{ox, ox + tw} {
		for _, y := range []float64{oy, oy + th} {
			dx, dy := -1.0, -1.0
			if x > ox {
				dx = 1
			}
			if y > oy {
				dy = 1
			}
			fmt.Fprintf(&b, `<path d="M%.2f %.2fh%.1fM%.2f %.2fv%.1f"/>`, x+dx, y, dx*3, x, y+dy, dy*3)
		}
	}
	b.WriteString(`</g>`)
	if n > 1 {
		x, anchor := ox+tw, "end"
		if i > 0 {
			x, anchor = ox, "start"
		}
		fmt.Fprintf(&b, `<text x="%.2f" y="%.2f" font-size="3" fill="#777" text-anchor="%s">Part %d of %d: cut along this edge and join the two parts</text>`, x, oy+th+6, anchor, i+1, n)
	}
	if d.ID != TextOnly { // that is printed on an original sheet
		below := 5.0 // the crop marks
		if n > 1 {
			below = 8 // and the text
		}
		b.WriteString(signature(w, h, box{ox - 5, oy - 5, ox + tw + 5, oy + th + below}, on))
	}
	b.WriteString(`</svg>`)
	return b.String()
}

func label(b *strings.Builder, x, y, size, width float64, fill, extra, s string) {
	s, size, squeeze := fit(s, size, width)
	t := ""
	if squeeze < 1 {
		// Scale around x so the anchor stays put.
		t = fmt.Sprintf(` transform="translate(%.3f 0) scale(%.3f 1)"`, x, squeeze)
		x = 0
	}
	fmt.Fprintf(b, `<text x="%.2f" y="%.2f" font-size="%.2f" fill="%s"%s%s>%s</text>`, x, y, size, fill, t, extra, html.EscapeString(s))
}

func drawSheet(s Sheet, d Design, o Options, rows map[int]row) (string, signed) {
	var b strings.Builder
	if d.ID == Original && s.Color != "" {
		d.Color, d.ink = s.Color, inkOn(s.Color)
	}
	fill := d.Color
	if d.defs != nil {
		fill = "url(#frame)"
	}
	heading := strings.TrimSpace(o.UnitLabel + "  " + o.UnitName)
	if strings.EqualFold(o.UnitName, "unit "+o.UnitLabel) {
		heading = o.UnitName
	}
	if d.ID != TextOnly {
		drawFrame(&b, s, d, fill)
	}
	titles{&b, s, d, o, rows, heading, fill, d.ID != TextOnly}.draw()
	var on signed
	if d.ID != TextOnly {
		on = sign(&b, s, d, heading)
	}
	return b.String(), on
}

const text = "#111"

// drawFrame draws everything the original sheets have preprinted.
func drawFrame(b *strings.Builder, s Sheet, d Design, fill string) {
	for _, poly := range s.Outline {
		f := fill
		if s.Style == "label" {
			f = "#fff"
		}
		b.WriteString(`<path d="M`)
		for i, p := range poly {
			if i > 0 {
				b.WriteByte('L')
			}
			fmt.Fprintf(b, "%.2f %.2f", p[0], p[1])
		}
		fmt.Fprintf(b, `Z" fill="%s" stroke="#555" stroke-width=".2"/>`, f)
		if s.Style == "album" {
			x0, y0, x1, y1 := bounds(poly)
			fmt.Fprintf(b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s" stroke="#555" stroke-width=".15"/>`, x0+4.7, y0+4.7, x1-x0-9.4, y1-y0-9.4, d.panel)
		}
	}
	if s.Fold > 0 {
		_, _, _, bottom := bounds(s.Outline[0])
		fmt.Fprintf(b, `<rect x="0" y="%.2f" width="%.2f" height="%.2f" fill="#fff" stroke="#555" stroke-width=".2"/>`, s.Fold, s.W, bottom-s.Fold)
		fmt.Fprintf(b, `<path d="M0 %.2fH%.2f" stroke="#111" stroke-width=".3" stroke-dasharray="1.5 1"/>`, s.Fold, s.W)
		label(b, s.W/2, (s.Fold+bottom)/2+1, 2.8, s.W-10, text, ` text-anchor="middle"`, "Fold this strip back to show the number scale above, or up to cover it.")
	}
	for _, n := range s.Notches {
		fmt.Fprintf(b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="#fff" stroke="#999" stroke-width=".1"/>`, n[0], n[1], n[2], n[3])
	}
	if c := s.Thumb; c != nil {
		r := c[2] / 2
		fmt.Fprintf(b, `<path d="M%.2f %.2fV%.2fa%.2f %.2f 0 0 1 %.2f 0V%.2fZ" fill="#fff" stroke="#999" stroke-width=".15"/>`, c[0], c[1]+c[3], c[1]+r, r, r, c[2], c[1]+c[3])
	}
}

// titles draws what is written on one sheet, and what the columns need for it.
type titles struct {
	b             *strings.Builder
	s             Sheet
	d             Design
	o             Options
	rows          map[int]row
	heading, fill string
	frame         bool // false on a preprinted sheet, which has all but the titles
}

func (t titles) draw() {
	for pi, p := range t.s.Panels {
		if t.frame {
			t.column(p, string(rune('A'+pi)))
		}
		t.lines(pi)
	}
	t.name()
	if t.frame {
		t.scale()
	}
}

// column draws the background of a column. Those of a label have a letter.
func (t titles) column(p Panel, letter string) {
	b, s, d := t.b, t.s, t.d
	switch s.Style {
	case "panel":
		r := s.Radius
		if len(s.Notches) == 0 && !s.Gutter { // the notched classic models have square panels
			r = 4
		}
		fmt.Fprintf(b, `<path d="M%.2f %.2fH%.2fa%.1f %.1f 0 0 1 %.1f %.1fV%.2fa%.1f %.1f 0 0 1 %.1f %.1fH%.2fZ" fill="%s"%s/>`,
			p.L, p.T, p.R-r, r, r, r, r, p.B-r, r, r, -r, r, p.L, d.panel, outlineIf(d.ID == "ink"))
	case "label":
		fmt.Fprintf(b, `<rect x="4.6" y="%.2f" width="6" height="8" rx=".5" fill="%s" stroke="#555" stroke-width=".2"/>`, p.T+7, t.fill)
		label(b, 7.6, p.T+12.8, 5, 6, d.ink, ` text-anchor="middle"`, letter)
		label(b, p.L, p.B+3.2, 2.6, p.R-p.L, "#333", "", t.heading)
	}
}

// lines draws the rules, numbers and titles of a column.
func (t titles) lines(pi int) {
	s, p := t.s, t.s.Panels[pi]
	pitch := s.RowH
	if n := len(p.Base) - 1; n > 0 {
		pitch = (p.Base[n] - p.Base[0]) / float64(n)
	}
	lineH := pitch
	if s.TwoLine {
		lineH = pitch / 2
	}
	size := min(3.1, lineH*.66)
	// The official baselines hug the rule below. Centre the capitals instead.
	lift := max(0, (lineH-size*.716)/2-s.Gap)
	for i, y := range p.Base {
		if t.frame && (i < len(p.Base)-1 || s.Style != "panel") {
			ly := y + s.Gap
			if s.TwoLine {
				ly += lineH
			}
			fmt.Fprintf(t.b, `<path d="M%.2f %.2fH%.2f" stroke="#777" stroke-width=".15"/>`, p.L, ly, p.R)
		}
		slot := p.First + i
		r := t.rows[slot]
		if r.num == "" || slot > t.o.Capacity {
			continue
		}
		y -= lift
		nw := t.number(pi, y, size, r.num)
		t.title(r, p.TextX+nw, y, size, p.R-p.TextX-nw-1, lineH)
	}
}

// number draws the number of a slot. It returns the width that takes from the title.
func (t titles) number(pi int, y, size float64, num string) float64 {
	s, p := t.s, t.s.Panels[pi]
	if s.Gutter {
		if t.frame { // a preprinted sheet has the numbers already
			room := p.L - 1.2
			if pi > 0 {
				room -= s.Panels[pi-1].R
			}
			label(t.b, p.L-.7, y, size*.85, room, t.d.ink, ` text-anchor="end"`, num)
		}
		return 0
	}
	label(t.b, p.TextX, y, size, 12, text, ` font-weight="bold"`, num)
	nw := textWidth("00 ", size) * 1.08
	if t.o.Capacity >= 100 {
		nw = textWidth("100 ", size) * 1.08
	}
	if t.o.FullID {
		nw += textWidth(t.o.UnitLabel, size) * 1.08
	}
	return nw
}

// title draws the two parts of a title, on one line or on two.
func (t titles) title(r row, x, y, size, width, lineH float64) {
	l1, l2 := r.first, r.second
	if !t.s.TwoLine {
		if l1 != "" && l2 != "" {
			l1 += " - "
		}
		label(t.b, x, y, size, width, text, "", l1+l2)
		return
	}
	if l1 == "" || l2 == "" {
		l1, l2 = wrap(l1+l2, size, width)
	}
	label(t.b, x, y, size, width, text, "", l1)
	label(t.b, x, y+lineH, size, width, text, "", l2)
}

// name puts the name of the unit where the original sheets carried branding.
func (t titles) name() {
	b, s, d := t.b, t.s, t.d
	first, last := s.Panels[0], s.Panels[len(s.Panels)-1]
	switch bar := s.TitleBar; {
	case !t.frame && bar == nil: // the heading would land on preprinted branding
	case bar != nil:
		if t.frame {
			fmt.Fprintf(b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="2" fill="%s"%s/>`, bar[0], bar[1], bar[2], bar[3], d.panel, outlineIf(d.ID == "ink"))
		}
		label(b, bar[0]+3, bar[1]+bar[3]*.72, bar[3]*.68, bar[2]-6, text, ` font-weight="bold"`, t.heading)
	case s.Style == "album":
		for _, poly := range s.Outline {
			x0, y0, _, _ := bounds(poly)
			label(b, x0+first.L, y0+first.T-.6, 3.2, last.R-first.L, text, ` font-weight="bold"`, t.heading)
		}
	case s.Style == "panel":
		x, end, size := s.headingAt()
		label(b, x, first.T-(first.T-size*.72)/2, size, end-x, d.ink, ` font-weight="bold"`, t.heading)
	}
}

// scale draws the windows of the numbered selector scale.
func (t titles) scale() {
	for i, w := range t.s.Ticks {
		fmt.Fprintf(t.b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="#fff"%s/>`, w[0], w[1], w[2], w[3], outlineIf(t.d.ID == "ink"))
		if i > 0 {
			label(t.b, w[0]+w[2]/2, w[1]-.8, 2.6, 8, t.d.ink, ` text-anchor="middle" font-weight="bold"`, fmt.Sprint(i*2))
		}
	}
}

// headingAt is where the name of the unit stands above the columns, and its size.
func (s Sheet) headingAt() (x, end, size float64) {
	first := s.Panels[0]
	x, end, size = first.L, first.R, min(6.5, first.T*.55)
	if len(s.Notches) == 0 {
		return x, end, size
	}
	// stay clear of the clip notches
	x += 2
	n := s.Notches[0]
	if n[0]-x > 45 {
		return x, n[0] - 2, size
	}
	x = n[0] + n[2] + 3
	end = x + first.R - first.L
	if len(s.Notches) > 1 {
		end = min(end, s.Notches[1][0]-2)
	}
	return x, end, size
}

func outlineIf(on bool) string {
	if on {
		return ` stroke="#555" stroke-width=".2"`
	}
	return ""
}

// inkOn is black or white, whichever can be read on a frame of colour hex.
func inkOn(hex string) string {
	if brightness(hex) > 140 {
		return "#111"
	}
	return "#fff"
}

func dark(hex string) bool { return brightness(hex) < 70 }

// brightness is from 0 to 255, and 0 for what is not a colour.
func brightness(hex string) int {
	var r, g, b int
	if _, err := fmt.Sscanf(hex, "#%02x%02x%02x", &r, &g, &b); err != nil {
		return 0
	}
	return (299*r + 587*g + 114*b) / 1000
}

func bounds(poly [][2]float64) (x0, y0, x1, y1 float64) {
	x0, y0 = math.Inf(1), math.Inf(1)
	for _, p := range poly {
		x0, y0, x1, y1 = min(x0, p[0]), min(y0, p[1]), max(x1, p[0]), max(y1, p[1])
	}
	return
}

// Ruler is a page to measure how much the printer shrinks or stretches.
func Ruler(p Paper) Page {
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.2fmm" height="%.2fmm" viewBox="0 0 %.2f %.2f" font-family="Arial, Helvetica, sans-serif"><g stroke="#000" stroke-width=".25">`, p.W, p.H, p.W, p.H)
	// The rulers stand apart, so no tick of one can be mistaken for the other.
	const x, y, vx, vy = 40, 45, 40, 80
	fmt.Fprintf(&b, `<path d="M%d %dh150M%d %dv150"/>`, x, y, vx, vy)
	for i := 0; i <= 150; i += 5 {
		l := 2
		if i%50 == 0 {
			l = 6
		}
		fmt.Fprintf(&b, `<path d="M%d %dv-%dM%d %dh-%d"/>`, x+i, y, l, vx, vy+i, l)
	}
	b.WriteString(`</g><g font-size="4">`)
	for i := 0; i <= 150; i += 50 {
		fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="middle">%d</text><text x="%d" y="%d" text-anchor="end">%d</text>`, x+i, y-8, i, vx-8, vy+i+1, i)
	}
	b.WriteString(`<text x="60" y="90" font-size="6" font-weight="bold">Titlesheet scaling test</text>` +
		`<text x="60" y="100">Print at 100 % / actual size. Measure both rulers from 0 to 150 mm</text>` +
		`<text x="60" y="106">and enter what you measured in the scaling tool.</text></g>`)
	b.WriteString(signature(p.W, p.H, box{}, signed{}))
	b.WriteString(`</svg>`)
	return Page{p.W, p.H, b.String()}
}
