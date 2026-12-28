package sheet

import (
	"encoding/xml"
	"io"
	"maps"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func render(t *testing.T, typ Type, o Options) []Page {
	t.Helper()
	o.Type, o.UnitLabel, o.UnitName = typ, "A", "Films & <b>more</b>"
	if o.Capacity == 0 {
		o.Capacity = typ.Capacity
	}
	o.ScaleX, o.ScaleY = 1, 1
	pages, err := Render(o)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pages {
		d := xml.NewDecoder(strings.NewReader(p.SVG))
		for {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("invalid SVG: %v", err)
			}
		}
	}
	return pages
}

// Every slot of every unit type must be printed exactly once in each layout.
func TestLayoutsCoverEverySlot(t *testing.T) {
	a3, _ := PaperByID("a3")
	for _, typ := range Types() {
		for _, l := range typ.Layouts {
			seen := map[int]int{}
			for _, s := range pages(typ, l, typ.Capacity) {
				for _, p := range s.Panels {
					for i, y := range p.Base {
						seen[p.First+i]++
						if y < p.T || y > p.B+.01 || p.TextX < p.L || p.R > s.W || p.B > s.H {
							t.Errorf("%s/%s slot %d is outside its panel", typ.ID, l.ID, p.First+i)
						}
					}
				}
			}
			for n := 1; n <= typ.Capacity; n++ {
				want := 1
				if l.ID == "all" { // the overview, and then the pages
					want = 2
				}
				if seen[n] != want {
					t.Errorf("%s/%s prints slot %d %d times", typ.ID, l.ID, n, seen[n])
				}
			}
			for _, d := range Designs {
				render(t, typ, Options{Layout: l.ID, Design: d.ID, Paper: a3})
			}
		}
	}
}

func TestPaper(t *testing.T) {
	fx, _ := TypeByID("selector-100fx")
	a4, _ := PaperByID("a4")
	legal, _ := PaperByID("legal")
	if p := render(t, fx, Options{Paper: legal}); len(p) != 1 || p[0].W != legal.H {
		t.Errorf("legal: %d pages, first %gx%g", len(p), p[0].W, p[0].H)
	}
	if p := render(t, fx, Options{Paper: a4}); len(p) != 2 {
		t.Errorf("A4: %d pages, want 2 parts", len(p))
	}
	// All types must be printable on A4 one way or the other, except the ones
	// too tall to split.
	for _, typ := range Types() {
		if _, err := Render(Options{Type: typ, Capacity: typ.Capacity, Paper: a4, ScaleX: 1, ScaleY: 1}); err != nil {
			t.Errorf("%s on A4: %v", typ.ID, err)
		}
	}
}

func TestOrder(t *testing.T) {
	o := Options{Capacity: 5, UnitLabel: "C", Items: []Item{{1, "", "Zulu"}, {3, "Beta", "x"}, {4, "alpha", "y"}}}
	if r := o.rows(); r[2] != (row{num: "2"}) || r[3] != (row{"3", "Beta", "x"}) {
		t.Errorf("by slot: %v", r)
	}
	o.Order, o.FullID = "artist", true
	if r := o.rows(); r[1].num != "C04" || r[2].num != "C03" || r[3].num != "C01" || len(r) != 3 {
		t.Errorf("by artist: %v", r)
	}
}

func TestFit(t *testing.T) {
	long := strings.Repeat("Mickey og bønnestagen ", 5)
	for _, width := range []float64{10, 40, 80, 150, 400} {
		s, size, squeeze := fit(long, 3, width)
		if w := textWidth(s, size) * squeeze; w > width+.01 {
			t.Errorf("fit to %g gave %g wide %q", width, w, s)
		}
	}
	if s, size, squeeze := fit("short", 3, 40); s != "short" || size != 3 || squeeze != 1 {
		t.Errorf("short text was changed: %q %g %g", s, size, squeeze)
	}
	if a, b := wrap("The Lord of the Rings", 3, 20); a+" "+b != "The Lord of the Rings" || textWidth(a, 3) > 20 {
		t.Errorf("wrap = %q, %q", a, b)
	}
}

// The sizes come from the PDFs; the 100 sheet also confirms the official one.
func TestFanSheets(t *testing.T) {
	a4, _ := PaperByID("a4")
	for id, w := range map[string]float64{"selector-100": 250.95, "selector-80s": 198.08, "selector-50": 99.1, "selector-50fx": 99.1} {
		typ, _ := TypeByID(id)
		l := typ.Layouts[len(typ.Layouts)-1]
		if l.ID != "fan" || l.Sheets[0].W != w || l.Estimated {
			t.Fatalf("%s: %+v", id, l)
		}
		if typ.Layouts[0].ID != "standard" {
			t.Errorf("%s: the fan-made sheet is the default", id)
		}
		if ps := l.Sheets[0].Panels; ps[len(ps)-1].First+len(ps[0].Base)-1 != typ.Capacity {
			t.Errorf("%s: the sheet has other slots than the unit", id)
		}
		items := []Item{{21, "", "Second column"}}
		p := render(t, typ, Options{Layout: "fan", Paper: a4, Items: items})
		if len(p) != 1 || !strings.Contains(p[0].SVG, `text-anchor="end">21<`) || !strings.Contains(p[0].SVG, "Second column") {
			t.Errorf("%s: %d pages", id, len(p))
		}
		// On a preprinted sheet only the titles may be printed.
		p = render(t, typ, Options{Layout: "fan", Design: TextOnly, Paper: a4, Items: items})
		if strings.Contains(p[0].SVG, ">21<") {
			t.Errorf("%s: text only prints the numbers again", id)
		}
	}
}

// Models known by name only must say that their sheets are a guess, and every
// slot needs a place on every sheet that is offered.
func TestModelsWithoutMeasurements(t *testing.T) {
	for id, capacity := range map[string]int{"selector-100e": 100, "selector-100e-hd": 100,
		"disc-zen": 60, "eurotops-50": 50, "eurotops-100": 100, "discus-22": 22} {
		typ, ok := TypeByID(id)
		if !ok || typ.Capacity != capacity {
			t.Fatalf("%s: %+v", id, typ)
		}
		for _, l := range typ.Layouts {
			n := 0
			for _, s := range l.Sheets {
				for _, p := range s.Panels {
					n += len(p.Base)
				}
			}
			if n != capacity || l.Estimated == (l.ID == "fan") {
				t.Errorf("%s, %s: %d places, estimated %v", id, l.Name, n, l.Estimated)
			}
		}
	}
}

// Sizes from Discware Lite 1.6, which numbers each half of these on its own page.
func TestOfficialSheetsFromLite16(t *testing.T) {
	a4, _ := PaperByID("a4")
	for id, pages := range map[string]int{"selector-80s": 1, "selector-120hd": 2, "browser-100st": 2, "album-120": 2} {
		typ, _ := TypeByID(id)
		l := typ.Layouts[0]
		if l.Estimated || len(l.Sheets) != pages {
			t.Errorf("%s: %d sheets, estimated %v", id, len(l.Sheets), l.Estimated)
		}
		next := 1
		for _, s := range l.Sheets {
			for _, p := range s.Panels {
				if p.First != next || p.L < 0 || p.R > s.W || p.B > s.H || p.TextX < p.L {
					t.Errorf("%s: panel %d at %.1f to %.1f of %.1f", id, p.First, p.L, p.R, s.W)
				}
				next += len(p.Base)
			}
		}
		if next != typ.Capacity+1 {
			t.Errorf("%s: slots end at %d", id, next-1)
		}
		if got := render(t, typ, Options{Paper: a4, Items: []Item{{typ.Capacity, "", "Last"}}}); len(got) != pages || !strings.Contains(got[pages-1].SVG, "Last") {
			t.Errorf("%s: %d pages", id, len(got))
		}
	}
}

// The handled 40 and 80 have a strip to fold over below the number scale.
func TestFoldStrip(t *testing.T) {
	want := map[string]bool{"selector-40h": true, "selector-80h": true}
	for _, ty := range Types() {
		s := ty.Layouts[0].Sheets[0]
		if (s.Fold > 0) != want[s.ID] {
			t.Errorf("%s: fold at %.2f", s.ID, s.Fold)
		}
		for _, k := range s.Ticks {
			if s.Fold > 0 && k[1]+k[3] > s.Fold {
				t.Errorf("%s: the scale runs into the fold strip", s.ID)
			}
		}
	}
}

// Text that starts above its column is printed on the frame and lost.
func TestTextStaysInsideItsColumn(t *testing.T) {
	for _, typ := range Types() {
		for _, l := range typ.Layouts {
			for _, s := range l.Sheets {
				for _, p := range s.Panels {
					line := s.RowH
					if len(p.Base) > 1 {
						line = (p.Base[len(p.Base)-1] - p.Base[0]) / float64(len(p.Base)-1)
					}
					if s.TwoLine {
						line /= 2
					}
					size := min(3.1, line*.66)
					lift := max(0, (line-size*.716)/2-s.Gap)
					if top := p.Base[0] - lift - size*.716; top < p.T {
						t.Errorf("%s/%s, %s: slot %d starts %.2f mm above its column", typ.ID, l.ID, s.ID, p.First, p.T-top)
					}
				}
			}
		}
	}
}

// The logo and the address are printed once on every page: on the frame of the
// titlesheet, or on the paper where there is no room for them.
func TestSignature(t *testing.T) {
	const name, address = `class="mark"`, `<a href="` + Home + `"`
	for _, typ := range Types() {
		for _, l := range typ.Layouts {
			for _, p := range Papers {
				pages, err := Render(Options{Type: typ, Layout: l.ID, Capacity: typ.Capacity, Paper: p, ScaleX: 1, ScaleY: 1})
				if err != nil {
					continue // too large for this paper
				}
				for _, page := range pages {
					if strings.Count(page.SVG, name) != 1 || strings.Count(page.SVG, address) != 1 {
						t.Errorf("%s %s on %s: %d logos and %d addresses", typ.ID, l.ID, p.Name, strings.Count(page.SVG, name), strings.Count(page.SVG, address))
					}
				}
			}
		}
	}
	typ, _ := Find(Types(), "selector-50")
	if svg := render(t, typ, Options{Paper: Papers[0], Design: TextOnly})[0].SVG; strings.Contains(svg, name) || strings.Contains(svg, address) {
		t.Error("printed on an original sheet")
	}
	if svg := Ruler(Papers[0]).SVG; !strings.Contains(svg, name) || !strings.Contains(svg, address) {
		t.Error("the test page has no logo or address")
	}
	for _, c := range []struct {
		taken         box
		on            signed
		name, address bool
	}{
		{box{0, 0, 210, 283}, signed{}, true, true},
		{box{0, 0, 210, 283}, signed{mark: true}, false, true},
		{box{0, 0, 210, 290}, signed{}, false, false},
		{box{0, 0, 100, 297}, signed{}, false, true},
		{box{100, 0, 210, 297}, signed{}, true, false},
	} {
		s := signature(210, 297, c.taken, c.on)
		if strings.Contains(s, name) != c.name || strings.Contains(s, address) != c.address {
			t.Errorf("with %v taken: %.80s", c.taken, s)
		}
	}
}

// What is on which sheet. A long name of the unit may push it off the top.
func TestSign(t *testing.T) {
	number := regexp.MustCompile(`-?[0-9.]+`)
	none := map[string]bool{}
	for _, heading := range []string{"A Films", "A " + strings.Repeat("A very long name ", 6)} {
		for _, typ := range Types() {
			for _, l := range typ.Layouts {
				for i, s := range pages(typ, l, typ.Capacity) {
					var b strings.Builder
					on := sign(&b, s, DesignByID(Original), heading)
					if !on.mark && heading == "A Films" {
						none[typ.ID] = true
					}
					// Where the logo and the address were drawn there is nothing else.
					for part := range strings.SplitSeq(b.String(), "</a>") {
						var at box
						if _, after, ok := strings.Cut(part, `class="mark" transform="`); ok {
							n := number.FindAllString(after, 3)
							x, y, scale := float(t, n[0]), float(t, n[1]), float(t, n[2])
							checkFree(t, s, heading, box{x, y, x + markW*scale, y + markH*scale}, typ.ID, l.ID, i)
						}
						if _, after, ok := strings.Cut(part, `<text x="`); ok {
							n := number.FindAllString(after, 3)
							x, y, size := float(t, n[0]), float(t, n[1]), float(t, n[2])
							at = box{x - textWidth(address(), size), y - size*.75, x, y + size*.22}
							checkFree(t, s, heading, at, typ.ID, l.ID, i)
						}
					}
				}
			}
		}
	}
	if want := map[string]bool{"browser-100st": true}; !maps.Equal(none, want) {
		t.Errorf("without the logo on the sheet: %v", none)
	}
}

func float(t *testing.T, s string) float64 {
	t.Helper()
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func checkFree(t *testing.T, s Sheet, heading string, at box, where ...any) {
	t.Helper()
	for _, b := range s.taken(heading) {
		if b.meets(at) {
			t.Errorf("%v: %.1f is on %.1f", where, at, b)
		}
	}
	x0, y0, x1, y1 := bounds(s.Outline[len(s.Outline)-1])
	if at.x0 < x0 || at.y0 < y0 || at.x1 > x1 || at.y1 > y1 {
		t.Errorf("%v: %.1f is outside the sheet", where, at)
	}
}

func TestMediaRange(t *testing.T) {
	typ, ok := TypeByID("mediarange-100")
	if !ok || typ.Capacity != 100 || typ.Layouts[0].Estimated {
		t.Fatalf("unexpected type: %+v", typ)
	}
	s := typ.Layouts[0].Sheets[0]
	places := 0
	for _, p := range s.Panels {
		places += len(p.Base)
	}
	if places != 100 || s.Panels[4].First != 81 {
		t.Errorf("%d places, last column starts at %d", places, s.Panels[4].First)
	}
	a4, _ := PaperByID("a4")
	out := render(t, typ, Options{Paper: a4, Items: []Item{{Slot: 100, Title: "Last one"}}})
	if len(out) != 1 || !strings.Contains(out[0].SVG, "Last one") || !strings.Contains(out[0].SVG, "#565353") {
		t.Errorf("unexpected titlesheet on A4: %d pages", len(out))
	}
}
