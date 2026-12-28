// Package sheet knows every storage unit type and renders its titlesheet as
// SVG in real-world millimetres.
package sheet

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

// Panel is one column of titles. Coordinates are mm from the sheet's top left.
type Panel struct {
	L     float64   `json:"l"`
	R     float64   `json:"r"`
	T     float64   `json:"t"`
	B     float64   `json:"b"`
	TextX float64   `json:"textX"`
	Base  []float64 `json:"base"`  // text baseline of each slot
	First int       `json:"first"` // slot number of Base[0]
}

// Sheet is the geometry of one printed page of a titlesheet.
type Sheet struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	W        float64        `json:"w"`
	H        float64        `json:"h"`
	RowH     float64        `json:"rowH"`
	Gap      float64        `json:"gap"`   // baseline to the rule below it
	Style    string         `json:"style"` // panel, album or label
	TwoLine  bool           `json:"twoLine"`
	Outline  [][][2]float64 `json:"outline"`
	Notches  [][4]float64   `json:"notches"`
	Ticks    [][4]float64   `json:"ticks"` // windows of the numbered selector scale
	TitleBar *[4]float64    `json:"titleBar"`
	Panels   []Panel        `json:"panels"`
	Thumb    *[4]float64    `json:"thumb"` // round-topped finger cutout
	Fold     float64        `json:"fold"`  // below this line is a white strip to fold over, 0 for none
	Color    string         `json:"color"` // of the frame on the original, "" when unknown
	Gutter   bool           `json:"-"`     // slot numbers stand on the frame, left of the titles
	Radius   float64        `json:"-"`     // of the right hand corners of a panel with a gutter
}

// Layout is one way to print a unit type: one or more sheets.
type Layout struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Sheets []Sheet `json:"-"`
	Size   string  `json:"size"` // of the first sheet, to compare with an old one
	// Estimated layouts are derived from a sibling model, not from official data.
	Estimated bool `json:"estimated"`
	// To start a new model from this one.
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	Cols  int     `json:"cols"`
	Pages int     `json:"pages"`
}

type Type struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Capacity int      `json:"capacity"`
	Shape    string   `json:"shape"` // which icon to draw
	Layouts  []Layout `json:"layouts"`
	Own      bool     `json:"own"`     // defined by the user
	Picture  string   `json:"picture"` // address of the user's picture, if any
}

// CustomType is the only type whose capacity the user chooses.
const CustomType = "custom"

//go:embed sheets.json
var sheetsJSON []byte

var (
	types  []Type
	sheets = map[string]Sheet{}
)

func init() {
	var all []Sheet
	if err := json.Unmarshal(sheetsJSON, &all); err != nil {
		panic(fmt.Sprintf("embedded sheets.json: %v", err)) // a build defect, not a runtime condition
	}
	for _, s := range all {
		if s.ID == "disc-studio-100" {
			s.Thumb = &[4]float64{83.2, 110.7, 26.7, s.H - 110.7}
		}
		sheets[s.ID] = s
	}
	const (
		tabA = "selector-100-titlesheet-for-tab-a-1-100"
		tabB = "selector-100-titlesheet-for-tab-b-1-50"
		tabC = "selector-100-titlesheet-for-tab-c-51-100"
		alb1 = "cd-dvd-literature-album-100-titlesheet-page-1"
		alb2 = "cd-dvd-literature-album-100-titlesheet-page-2"
	)
	one := func(ids ...string) []Layout {
		return []Layout{{ID: "standard", Name: "Standard titlesheet", Sheets: pick(ids...)}}
	}
	est := func(l []Layout) []Layout { l[0].Estimated = true; return l }
	fan100 := fanSheet(20, 250.95, 4.70, 54.19, 103.67, 153.20, 202.95)
	fan80 := fanSheet(20, 198.08, 6.69, 55.33, 103.97, 152.61)
	fan50 := fanSheet(25, 99.10, 6.14, 53.89)
	with := func(l []Layout, more ...Layout) []Layout { return append(l, more...) }

	// like is for models known by name and capacity only: the sheets of the
	// closest models, best guess first, all of them estimates.
	like := func(names ...string) []Layout {
		var out []Layout
		for i, n := range names {
			id, name := strings.ToLower(strings.ReplaceAll(n, " ", "-")), "Same as "+n
			l := Layout{ID: id, Name: name, Estimated: true}
			if i == 0 {
				l.ID = "standard"
			}
			if id == "selector-100" {
				id = tabA
			}
			l.Sheets = pick(id)
			out = append(out, l)
		}
		return out
	}
	discus22 := like("Discus 20")
	discus22[0].Sheets = []Sheet{rerow(sheets["discus-20"], 11)}

	types = []Type{
		{ID: "selector-40", Name: "Selector 40", Capacity: 40, Shape: "selector-40", Layouts: one("selector-40")},
		{ID: "selector-40h", Name: "Selector 40H (w/ handle)", Capacity: 40, Shape: "selector-40h", Layouts: one("selector-40h")},
		{ID: "romdex-40", Name: "ROMdex 40 (same as 40H)", Capacity: 40, Shape: "selector-40h", Layouts: one("selector-40h")},
		{ID: "selector-50", Name: "Selector 50", Capacity: 50, Shape: "selector-50", Layouts: with(one("selector-50"),
			Layout{ID: "tabs", Name: "Two pages with large rows (tabs A + B)", Sheets: pick("selector-50-tab-a", "selector-50-tab-b")}, fan50)},
		{ID: "selector-50fx", Name: "Selector 50FX", Capacity: 50, Shape: "selector-50fx", Layouts: with(one("selector-50fx"), fan50)},
		{ID: "eurotops-50", Name: "Eurotops MM331B (50)", Capacity: 50, Shape: "selector-50fx", Layouts: with(like("Selector 50FX", "Selector 50"), fan50)},
		{ID: "selector-60", Name: "Selector 60", Capacity: 60, Shape: "selector-60", Layouts: one("selector-60")},
		{ID: "selector-60h", Name: "Selector 60H (w/ handle)", Capacity: 60, Shape: "selector-60h", Layouts: one("selector-60h")},
		{ID: "disc-zen", Name: "Disc Zen", Capacity: 60, Shape: "selector-60", Layouts: like("Selector 60", "Selector 60H")},
		{ID: "selector-80", Name: "Selector 80", Capacity: 80, Shape: "selector-80", Layouts: with(one("selector-80"), fan80)},
		{ID: "selector-80h", Name: "Selector 80H (w/ handle)", Capacity: 80, Shape: "selector-80h", Layouts: with(one("selector-80h"), fan80)},
		{ID: "selector-80s", Name: "Selector 80S", Capacity: 80, Shape: "selector-80s", Layouts: with(one("selector-80s"), fan80)},
		{ID: "discselect-80", Name: "DiscSelect 80", Capacity: 80, Shape: "selector-80h", Layouts: with(est(one("selector-80h")), fan80)},
		{ID: "romdex-80", Name: "ROMdex 80 (same as 80H)", Capacity: 80, Shape: "selector-80h", Layouts: with(one("selector-80h"), fan80)},
		{ID: "selector-100", Name: "Selector 100", Capacity: 100, Shape: "selector-100", Layouts: with([]Layout{{ID: "standard", Name: "Overview, all 100 on one page (tab A)", Sheets: pick(tabA)}},
			Layout{ID: "tabs", Name: "Two pages with large rows (tabs B + C)", Sheets: pick(tabB, tabC)},
			Layout{ID: "all", Name: "Overview and two pages (tabs A + B + C)", Sheets: pick(tabA, tabB, tabC)}, fan100)},
		{ID: "selector-100fx", Name: "Selector 100FX", Capacity: 100, Shape: "selector-100fx", Layouts: one("selector-100fx")},
		{ID: "selector-100hd", Name: "Selector 100HD", Capacity: 100, Shape: "selector-100fx", Layouts: est(one("selector-100fx"))},
		{ID: "selector-100e", Name: "Selector 100e", Capacity: 100, Shape: "selector-100", Layouts: with(like("Selector 100", "Selector 100FX"), fan100)},
		{ID: "selector-100e-hd", Name: "Selector 100e HD", Capacity: 100, Shape: "selector-100fx", Layouts: with(like("Selector 100FX", "Selector 100"), fan100)},
		{ID: "eurotops-100", Name: "Eurotops MM331B (100)", Capacity: 100, Shape: "selector-100fx", Layouts: with(like("Selector 100FX", "Selector 100"), fan100)},
		{ID: "auto-100", Name: "100 Auto", Capacity: 100, Shape: "selector-100fx", Layouts: est(one("selector-100fx"))},
		{ID: "mediarange-100", Name: "MediaRange Selector 100", Capacity: 100, Shape: "selector-100", Layouts: []Layout{mediaRange100()}},
		{ID: "selector-120hd", Name: "Selector 120HD", Capacity: 120, Shape: "selector-120hd", Layouts: one("selector-120hd-1", "selector-120hd-2")},
		{ID: "browser-100st", Name: "Browser 100ST", Capacity: 100, Shape: "browser-100st", Layouts: one("browser-100st-1", "browser-100st-2")},
		{ID: "studio-100", Name: "Studio 100", Capacity: 100, Shape: "studio-100", Layouts: one("disc-studio-100")},
		{ID: "album-80", Name: "CD Literature Album 80", Capacity: 80, Shape: "album-80", Layouts: one("cd-literature-album-80")},
		{ID: "album-100", Name: "CD/DVD Literature Album 100", Capacity: 100, Shape: "album-100", Layouts: one(alb1, alb2)},
		{ID: "album-120", Name: "Literature Album 120", Capacity: 120, Shape: "album-100", Layouts: one("literature-album-120-1", "literature-album-120-2")},
		{ID: "discus-20", Name: "Discus 20", Capacity: 20, Shape: "discus-20", Layouts: one("discus-20")},
		{ID: "discus-22", Name: "Discus 22", Capacity: 22, Shape: "discus-20", Layouts: discus22},
		{ID: "discus-40", Name: "Discus 40", Capacity: 40, Shape: "discus-40", Layouts: one("discus-40")},
		{ID: "locker-40", Name: "CD Locker", Capacity: 40, Shape: "locker", Layouts: one("cd-locker")},
		{ID: CustomType, Name: "Other / custom", Capacity: 100, Shape: "box", Layouts: est(one(alb1))},
	}
	for _, t := range types {
		for i, l := range t.Layouts {
			t.Layouts[i] = l.measured()
		}
	}
}

// fanSheet is a sheet NirnrootSandwich shared on r/discgear for units whose
// original sheets are no longer sold, measured from the PDFs: 20 or 25 rows a
// column, numbers on the frame, and the name of the unit on the strip below.
func fanSheet(rows int, w float64, left ...float64) Layout {
	const top, first, panelW, gap = 4.36, 8.85, 43.18, 1.3
	pitch, bottom, h, bar := 4.828, 100.7, 107.7, [2]float64{101.8, 4.8} // the bar's top and height
	if rows == 25 {
		pitch, bottom, h, bar = 4.847, 125.18, 129.75, [2]float64{125.8, 3.4}
	}
	s := Sheet{ID: "fan", W: w, H: h, RowH: pitch, Gap: gap, Style: "panel", Gutter: true,
		Outline:  [][][2]float64{{{0, 0}, {w, 0}, {w, h}, {0, h}}},
		TitleBar: &[4]float64{left[0], bar[0], left[len(left)-1] + panelW - left[0], bar[1]}}
	if len(left) > 2 { // the wide sheets have it under the middle columns only
		s.TitleBar[0], s.TitleBar[2] = left[1], left[len(left)-2]+panelW-left[1]
	}
	for i, l := range left {
		p := Panel{L: l, R: l + panelW, T: top, B: bottom, TextX: l + 1, First: i*rows + 1}
		for r := range rows {
			p.Base = append(p.Base, first+pitch*float64(r)-gap)
		}
		s.Panels = append(s.Panels, p)
	}
	return Layout{ID: "fan", Name: "Fan-made sheet from r/discgear", Sheets: []Sheet{s}}
}

// mediaRange100 is the index card of the MediaRange Selector 100 (article BOX81),
// measured from the blank template MediaRange offers for download.
func mediaRange100() Layout {
	const w, h, top, bottom, panelW, pitch, rule, gap = 251.69, 107.87, 4.47, 99.93, 44.45, 4.774, 9.19, 1.3
	s := Sheet{ID: "mediarange-100", W: w, H: h, RowH: pitch, Gap: gap, Style: "panel", Gutter: true, Radius: 4.9,
		Color:    "#565353",
		Outline:  [][][2]float64{{{0, 0}, {w, 0}, {w, h}, {0, h}}},
		TitleBar: &[4]float64{56.67, 100.75, 142.14, 6.32}}
	for i, l := range []float64{8, 56.63, 105.47, 154.34, 203.25} {
		p := Panel{L: l, R: l + panelW, T: top, B: bottom, TextX: l + 1, First: i*20 + 1}
		for r := range 20 {
			p.Base = append(p.Base, rule+pitch*float64(r)-gap)
		}
		s.Panels = append(s.Panels, p)
	}
	return Layout{ID: "standard", Name: "Index card", Sheets: []Sheet{s}}
}

// measured fills in what the interface shows about a layout.
func (l Layout) measured() Layout {
	s := l.Sheets[0]
	l.Size = fmt.Sprintf("%.0f × %.0f mm", s.W, s.H)
	l.W, l.H, l.Cols, l.Pages = s.W, s.H, len(s.Panels), len(l.Sheets)
	return l
}

func pick(ids ...string) []Sheet {
	out := make([]Sheet, len(ids))
	for i, id := range ids {
		s, ok := sheets[id]
		if !ok {
			panic("embedded sheets.json lacks " + id)
		}
		out[i] = s
	}
	return out
}

func renumber(ps []Panel, first int) []Panel {
	out := append([]Panel(nil), ps...)
	for i := range out {
		out[i].First = first
		first += len(out[i].Base)
	}
	return out
}

// rerow divides the panels of s into n rows each.
func rerow(s Sheet, n int) Sheet {
	ps := make([]Panel, len(s.Panels))
	for i, p := range s.Panels {
		pitch := (p.B - p.T) / float64(n)
		p.Base = make([]float64, n)
		for r := range p.Base {
			p.Base[r] = p.T + pitch*float64(r+1) - s.Gap
		}
		ps[i] = p
	}
	s.Panels = renumber(ps, 1)
	return s
}

func Types() []Type { return types }

func TypeByID(id string) (Type, bool) { return Find(types, id) }

// Find looks id up in ts, which may include the user's own models.
func Find(ts []Type, id string) (Type, bool) {
	for _, t := range ts {
		if t.ID == id {
			return t, true
		}
	}
	return Type{}, false
}

// FindName accepts an ID or a display name, for imported files. The user's own
// models go by name only, as their IDs differ from one catalog to the next.
func FindName(ts []Type, name string) (Type, bool) {
	for _, t := range ts {
		if strings.EqualFold(t.Name, name) || !t.Own && strings.EqualFold(t.ID, name) {
			return t, true
		}
	}
	return Type{}, false
}

// TypeForSlots suggests a type for a unit whose highest used slot is top.
func TypeForSlots(top int) Type {
	id := "selector-100"
	switch {
	case top > 120:
		id = CustomType
	case top > 100:
		id = "selector-120hd"
	case top <= 0 || top > 80:
	case top > 50:
		id = "selector-80"
	default:
		id = "selector-50"
	}
	t, _ := TypeByID(id)
	return t
}

// pages returns the sheets of a layout. Custom units get as many as they need.
func pages(t Type, l Layout, capacity int) []Sheet {
	if t.ID != CustomType {
		return l.Sheets
	}
	base := l.Sheets[0]
	var out []Sheet
	for first := 1; first <= capacity; first += 50 {
		s := base
		s.Panels = renumber(s.Panels, first)
		out = append(out, s)
	}
	return out
}
