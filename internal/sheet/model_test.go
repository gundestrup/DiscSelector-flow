package sheet

import (
	"strings"
	"testing"
)

func TestModelSheets(t *testing.T) {
	for _, tc := range []struct {
		m      Model
		sheets int // of the first layout
	}{
		{Model{Capacity: 100, W: 250, H: 110, Cols: 5, Pages: 1}, 1},
		{Model{Capacity: 100, W: 250, H: 110, Cols: 5, Pages: 2, Overview: true}, 3},
		{Model{Capacity: 7, W: 120, H: 120, Cols: 2, Pages: 3}, 2}, // the third would be empty
		{Model{Capacity: 4, W: 200, H: 60, Cols: 4, Pages: 1}, 1},  // one row
		{Model{Capacity: 1, W: 40, H: 40, Cols: 1, Pages: 1}, 1},
		{Model{Capacity: 1000, W: 400, H: 280, Cols: 6, Pages: 4}, 4},
	} {
		checkModel(t, tc.m, tc.sheets)
	}
}

func checkModel(t *testing.T, m Model, sheets int) {
	t.Helper()
	m.Name, m.Color = "Mine", "#ffffff"
	typ, err := m.Type()
	if err != nil {
		t.Errorf("%+v: %v", m, err)
		return
	}
	if n := len(typ.Layouts[0].Sheets); n != sheets {
		t.Errorf("%+v: %d sheets, want %d", m, n, sheets)
	}
	a3, _ := PaperByID("a3")
	for _, l := range typ.Layouts {
		checkPrinted(t, m, l.ID, placed(t, m, l.ID, l.Sheets))
		checkDrawing(t, m, l.ID, render(t, typ, Options{Layout: l.ID, Design: Original, Paper: a3})[0].SVG)
	}
}

// placed checks that every column fits, and counts how often a slot is printed.
func placed(t *testing.T, m Model, id string, sheets []Sheet) map[int]int {
	t.Helper()
	seen := map[int]int{}
	for _, s := range sheets {
		if s.W != m.W || s.H != m.H {
			t.Errorf("%s: %g × %g", id, s.W, s.H)
		}
		for i, p := range s.Panels {
			if p.L < 0 || p.R > s.W || p.B > s.H || i > 0 && p.L < s.Panels[i-1].R {
				t.Errorf("%s: panel %+v does not fit", id, p)
			}
			countRows(t, id, p, seen)
		}
	}
	return seen
}

// countRows adds the slots of a column, each of which must be inside it.
func countRows(t *testing.T, id string, p Panel, seen map[int]int) {
	t.Helper()
	for r, y := range p.Base {
		seen[p.First+r]++
		if y < p.T || y > p.B {
			t.Errorf("%s: slot %d outside its column", id, p.First+r)
		}
	}
}

func checkPrinted(t *testing.T, m Model, id string, seen map[int]int) {
	t.Helper()
	want := 1
	if id == "all" {
		want = 2
	}
	for n := 1; n <= m.Capacity; n++ {
		if seen[n] != want {
			t.Errorf("%+v %s: slot %d printed %d times", m, id, n, seen[n])
		}
	}
}

func checkDrawing(t *testing.T, m Model, id, svg string) {
	t.Helper()
	if strings.Contains(svg, `fill="#fff" font-weight="bold"`) {
		t.Error("white text on a white frame")
	}
	if strings.Contains(svg, "NaN") || strings.Contains(svg, "Inf") {
		t.Errorf("%+v %s: a size is not a number", m, id)
	}
}

func TestModelsThatAreRefused(t *testing.T) {
	good := Model{Name: "x", Capacity: 100, W: 200, H: 120, Cols: 4, Pages: 1, Color: "#000000"}
	for want, change := range map[string]func(*Model){
		"name":            func(m *Model) { m.Name = " " },
		"between 1 and":   func(m *Model) { m.Capacity = 0 },
		"mm wide":         func(m *Model) { m.W = 5000 },
		"columns are":     func(m *Model) { m.Cols = 9 },
		"rows are":        func(m *Model) { m.Capacity = 900 },
		"pages":           func(m *Model) { m.Pages = 0 },
		"colour":          func(m *Model) { m.Color = `"/><script>` },
		"leave out the o": func(m *Model) { m.Capacity, m.Pages, m.Overview = 900, 9, true },
	} {
		m := good
		change(&m)
		if _, err := m.Type(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: error %v, want %q", m, err, want)
		}
	}
}

// Every sheet comes in the colour of the original, with readable text on it.
func TestOriginalColours(t *testing.T) {
	a3, _ := PaperByID("a3")
	for id, color := range map[string]string{"selector-80": "#000000", "selector-100": "#363636", "selector-100fx": "#252525", "studio-100": "#343434"} {
		typ, _ := TypeByID(id)
		if svg := render(t, typ, Options{Design: Original, Paper: a3})[0].SVG; !strings.Contains(svg, `fill="`+color+`"`) {
			t.Errorf("%s is not %s", id, color)
		}
	}
}
