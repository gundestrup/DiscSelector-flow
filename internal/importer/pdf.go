package importer

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/ledongthuc/pdf"
)

var errNoTable = errors.New("no table of discs found in this file")

// textRun is text painted in one go. Browsers paint a table cell by cell, row by
// row, so the order of the runs tells the rows apart even when a long title
// wraps around its vertically centred disc ID.
type textRun struct {
	x, y, size float64
	text       string
	glyphs     []pdf.Text
}

// pdfTable reads the Disc Library page after it was printed to a PDF. The
// header is on the first page only; its cells tell where each column starts.
func pdfTable(data []byte) (t Table, err error) {
	defer func() { // the PDF reader panics on damaged files
		if p := recover(); p != nil {
			t, err = Table{}, fmt.Errorf("cannot read this PDF: %v", p)
		}
	}()
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Table{}, fmt.Errorf("cannot read this PDF: %w", err)
	}
	var starts []float64
	var row []string // the row being read, nil outside the table
	var size, lastY float64
	last := -1 // column of the previous run
	flush := func() {
		if row != nil {
			for i, c := range row {
				row[i] = strings.Join(strings.Fields(c), " ")
			}
			t.Rows = append(t.Rows, row)
		}
		row = nil
	}
	for n := 1; n <= r.NumPage(); n++ {
		page := r.Page(n)
		if page.V.IsNull() {
			continue
		}
		runs := textRuns(page.Content().Text)
		if starts == nil {
			at := 0
			if t.Header, starts, at = pdfHeader(runs); starts == nil {
				continue
			}
			runs = runs[at:]
		}
		for _, u := range byColumn(runs, starts) {
			col := column(u.x, starts)
			switch {
			case col < 0: // left of the table: the date or address of the page
				continue
			case col == 0 && last == 0 && row != nil && math.Abs(u.y-lastY) < 1:
				// an ID painted in pieces
			case col == 0:
				if !idRE.MatchString(strings.TrimSpace(u.text)) {
					continue
				}
				flush()
				row, size = make([]string, len(starts)), u.size
			case row == nil || math.Abs(u.size-size) > .1: // page header or footer
				continue
			}
			if math.Abs(u.y-lastY) >= 1 {
				row[col] += " " // the next line of a wrapped cell
			}
			row[col] += u.text
			last, lastY = col, u.y
		}
	}
	flush()
	if len(t.Rows) == 0 {
		return Table{}, errNoTable
	}
	t.Mapping = mapHeader(t.Header)
	return t, nil
}

// textRuns joins glyphs that follow each other on a line. A gap wider than any
// letter starts a new run, and so does going back or changing size.
func textRuns(glyphs []pdf.Text) []textRun {
	var out []textRun
	var x float64
	for _, g := range glyphs {
		if n := len(out) - 1; n >= 0 && math.Abs(g.Y-out[n].y) < 1 && g.FontSize == out[n].size && g.X >= x-.01 && g.X-x < g.FontSize*1.3+g.W {
			out[n].text += g.S
			out[n].glyphs = append(out[n].glyphs, g)
		} else {
			out = append(out, textRun{x: g.X, y: g.Y, size: g.FontSize, text: g.S, glyphs: []pdf.Text{g}})
		}
		x = g.X
	}
	return out
}

// column tells which column x is in, or -1 when it is left of the table.
func column(x float64, starts []float64) int {
	col := -1
	for i, s := range starts {
		if x >= s-1 {
			col = i
		}
	}
	return col
}

// byColumn splits runs that go on into the next column, which happens when a
// cell is filled to its edge. Text that starts left of the table stays whole.
func byColumn(runs []textRun, starts []float64) []textRun {
	var out []textRun
	for _, u := range runs {
		from, col := 0, column(u.x, starts)
		for i, g := range u.glyphs {
			if c := column(g.X, starts); col >= 0 && c > col {
				out = append(out, textRun{u.glyphs[from].X, u.y, u.size, glyphText(u.glyphs[from:i]), nil})
				from, col = i, c
			}
		}
		out = append(out, textRun{u.glyphs[from].X, u.y, u.size, glyphText(u.glyphs[from:]), nil})
	}
	return out
}

// pdfHeader finds the line with the column names. The names can stand so close
// that they look like one run, so it is split by the names themselves.
func pdfHeader(runs []textRun) (names []string, starts []float64, next int) {
	for i := range runs {
		var line []pdf.Text
		j := i
		for ; j < len(runs) && math.Abs(runs[j].y-runs[i].y) < 1; j++ {
			line = append(line, runs[j].glyphs...)
		}
		names, starts = nil, nil
		for a := 0; a < len(line); {
			b := len(line)
			for ; b > a && field(glyphText(line[a:b])) == ""; b-- {
			}
			if b == a {
				a++ // not a column name
				continue
			}
			names, starts = append(names, strings.TrimSpace(glyphText(line[a:b]))), append(starts, line[a].X)
			a = b
		}
		m := mapHeader(names)
		if _, ok := m["title"]; ok && len(names) >= 2 && m["id"] == 0 && field(names[0]) == "id" {
			return names, starts, j
		}
	}
	return nil, nil, 0
}

func glyphText(gs []pdf.Text) string {
	var b strings.Builder
	for _, g := range gs {
		b.WriteString(g.S)
	}
	return b.String()
}
