package sheet

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

// Model is a storage unit type the user defined. ID is the name of its file in
// the catalog, without the extension; ID and Picture are not in the file itself.
type Model struct {
	ID       string  `json:"id,omitempty"`
	Name     string  `json:"name"`
	Capacity int     `json:"capacity"`
	W        float64 `json:"w"` // of one sheet, mm
	H        float64 `json:"h"`
	Cols     int     `json:"cols"`     // on one sheet
	Pages    int     `json:"pages"`    // sheets the discs are divided over
	Overview bool    `json:"overview"` // also one sheet with every disc
	Color    string  `json:"color"`
	Picture  int64   `json:"picture,omitempty"` // changes with every upload, 0 for none
}

const (
	minPitch  = 3.0  // mm, still readable
	minColumn = 25.0 // mm
	maxSheet  = 420.0
)

var colorRE = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// OwnPrefix starts the type ID of every model of the user's own.
const OwnPrefix = "own-"

func (m Model) TypeID() string { return OwnPrefix + m.ID }

// Type checks the measurements and lays out the sheets. Its errors are meant
// for the user.
func (m Model) Type() (Type, error) {
	t := Type{ID: m.TypeID(), Name: strings.TrimSpace(m.Name), Capacity: m.Capacity, Shape: "box", Own: true}
	if m.Picture > 0 {
		t.Picture = fmt.Sprintf("/api/models/%s/picture?v=%d", m.ID, m.Picture)
	}
	switch {
	case t.Name == "":
		return t, fmt.Errorf("give the model a name")
	case m.Capacity < 1 || m.Capacity > 1000:
		return t, fmt.Errorf("the number of discs must be between 1 and 1000")
	case !(m.W >= 40 && m.W <= maxSheet && m.H >= 40 && m.H <= maxSheet):
		return t, fmt.Errorf("the sheet must be between 40 and %.0f mm wide and high", maxSheet)
	case m.Cols < 1 || m.Cols > 10:
		return t, fmt.Errorf("a sheet can have 1 to 10 columns")
	case m.Pages < 1 || m.Pages > 20:
		return t, fmt.Errorf("the discs can be divided over 1 to 20 pages")
	case !colorRE.MatchString(m.Color):
		return t, fmt.Errorf("choose a colour for the frame")
	}
	pages, err := m.sheets(m.Cols, m.Pages)
	if err != nil {
		return t, err
	}
	name := "Titlesheet"
	if len(pages) > 1 {
		name = fmt.Sprintf("%d pages", len(pages))
	}
	each := Layout{ID: "pages", Name: name, Sheets: pages}.measured()
	if !m.Overview || len(pages) == 1 {
		t.Layouts = []Layout{each}
		return t, nil
	}
	whole, err := m.overview()
	if err != nil {
		return t, err
	}
	t.Layouts = []Layout{
		Layout{ID: "all", Name: "Overview and " + name, Sheets: append(append([]Sheet{}, whole...), pages...)}.measured(),
		Layout{ID: "overview", Name: "Overview only", Sheets: whole}.measured(),
		each,
	}
	return t, nil
}

// overview has as few columns as the rows allow.
func (m Model) overview() ([]Sheet, error) {
	var first error
	for cols := m.Cols; cols <= 10; cols++ {
		s, err := m.sheets(cols, 1)
		if err == nil {
			return s, nil
		}
		if first == nil {
			first = err
		}
	}
	return nil, fmt.Errorf("%d discs do not fit on one overview page of this size, leave out the overview or make the sheet larger", m.Capacity)
}

// sheets divides the discs evenly. The last page may have empty rows.
func (m Model) sheets(cols, pages int) ([]Sheet, error) {
	rows := (m.Capacity + cols*pages - 1) / (cols * pages)
	edge := max(3, min(7, min(m.W, m.H)*.045))
	top := edge + 5 // room for the name of the unit
	colW := (m.W - edge*float64(cols+1)) / float64(cols)
	pitch := (m.H - top - edge) / float64(rows)
	if colW < minColumn {
		return nil, fmt.Errorf("%d columns are too many for a sheet %.0f mm wide, they would be %.0f mm each", cols, m.W, max(0, colW))
	}
	if pitch < minPitch {
		room := int((m.H - top - edge) / minPitch)
		return nil, fmt.Errorf("%d rows are too many for a sheet %.0f mm high, there is room for %d. Use more columns or more pages", rows, m.H, room)
	}
	base := Sheet{ID: m.TypeID(), Name: m.Name, W: m.W, H: m.H, RowH: pitch, Gap: math.Min(1.4, pitch*.28), Style: "panel",
		TwoLine: pitch >= 7.5, Color: strings.ToLower(m.Color),
		Outline: [][][2]float64{{{0, 0}, {m.W, 0}, {m.W, m.H}, {0, m.H}}}}
	line := pitch
	if base.TwoLine {
		line = pitch / 2
	}
	var out []Sheet
	for first := 1; first <= m.Capacity; {
		s := base
		for c := range cols {
			l := edge + float64(c)*(colW+edge)
			p := Panel{L: l, R: l + colW, T: top, B: m.H - edge, TextX: l + 1, First: first}
			for r := range rows {
				p.Base = append(p.Base, top+pitch*float64(r)+line-base.Gap)
			}
			first += rows
			s.Panels = append(s.Panels, p)
		}
		out = append(out, s)
	}
	return out, nil
}
