// Package importer reads the "Disc Library" page from MyDiscgear / Discware
// Online, saved as HTML or printed to PDF, as well as CSV and TSV lists, and
// merges them into the store.
package importer

import (
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"regexp"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/text/encoding/charmap"
)

// Fields a source column can be mapped to, in guessing order.
var Fields = []string{"id", "artist", "title", "category", "subcategory", "notes", "unit", "type"}

// Table is the raw content of a file before columns get a meaning.
type Table struct {
	Header  []string       `json:"header"`
	Rows    [][]string     `json:"-"`
	Mapping map[string]int `json:"mapping"` // field -> column
}

var synonyms = map[string]string{
	"discid": "id", "id": "id", "slot": "id", "slotnumber": "id", "position": "id", "number": "id", "no": "id",
	"artistauthor": "artist", "artist": "artist", "author": "artist",
	"title": "title", "disctitle": "title", "album": "title", "name": "title",
	"category": "category", "genre": "category",
	"subcategory": "subcategory", "subgenre": "subcategory",
	"notes": "notes", "note": "notes", "comments": "notes", "comment": "notes",
	"unit": "unit", "unitname": "unit", "storageunit": "unit", "storageunitname": "unit",
	"unittype": "type", "storageunittype": "type",
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

func field(header string) string {
	return synonyms[nonAlnum.ReplaceAllString(strings.ToLower(header), "")]
}

func mapHeader(cells []string) map[string]int {
	m := map[string]int{}
	for i, c := range cells {
		if f := field(c); f != "" {
			if _, dup := m[f]; !dup {
				m[f] = i
			}
		}
	}
	return m
}

// Parse detects encoding and format and guesses the column mapping.
func Parse(data []byte) (Table, error) {
	if bytes.HasPrefix(data, []byte("%PDF-")) {
		return pdfTable(data)
	}
	text := decode(data)
	var rows [][]string
	if looksHTML(text) {
		rows = htmlRows(text)
	} else {
		var err error
		if rows, err = csvRows(text); err != nil {
			return Table{}, err
		}
	}
	if len(rows) == 0 {
		return Table{}, errNoTable
	}
	// The header is not always first: saved pages can have layout rows above it.
	for i, r := range rows {
		if i == 25 {
			break
		}
		if m := mapHeader(r); len(m) >= 2 {
			_, hasTitle := m["title"]
			_, hasArtist := m["artist"]
			if hasTitle || hasArtist {
				return Table{Header: r, Rows: rows[i+1:], Mapping: m}, nil
			}
		}
	}
	return guess(rows), nil
}

func guess(rows [][]string) Table {
	width := 0
	for _, r := range rows {
		width = max(width, len(r))
	}
	t := Table{Header: make([]string, width), Rows: rows, Mapping: map[string]int{}}
	for i := range t.Header {
		t.Header[i] = "Column " + string(rune('A'+i%26))
	}
	next := 0
	hits := 0
	for _, r := range rows {
		if len(r) > 0 && idRE.MatchString(strings.TrimSpace(r[0])) {
			hits++
		}
	}
	if hits*2 > len(rows) {
		t.Mapping["id"] = 0
		next = 1
	}
	names := []string{"artist", "title", "category", "subcategory"}
	if width-next == 1 {
		names = []string{"title"}
	}
	for _, f := range names {
		if next < width {
			t.Mapping[f] = next
			next++
		}
	}
	return t
}

func decode(b []byte) string {
	for bom, order := range map[string]binary.ByteOrder{"\xff\xfe": binary.LittleEndian, "\xfe\xff": binary.BigEndian} {
		if bytes.HasPrefix(b, []byte(bom)) {
			u := make([]uint16, 0, len(b)/2)
			for i := 2; i+1 < len(b); i += 2 {
				u = append(u, order.Uint16(b[i:]))
			}
			return string(utf16.Decode(u))
		}
	}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if utf8.Valid(b) {
		return string(b)
	}
	out, err := charmap.Windows1252.NewDecoder().Bytes(b)
	if err != nil {
		return strings.ToValidUTF8(string(b), "\uFFFD")
	}
	return string(out)
}

func looksHTML(s string) bool {
	s = strings.ToLower(s[:min(len(s), 20000)])
	return strings.Contains(s, "<html") || strings.Contains(s, "<table") || strings.Contains(s, "<!doctype html")
}

func csvRows(s string) ([][]string, error) {
	first := s
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		first = s[:i]
	}
	delim, best := ',', 0
	for _, d := range ",;\t|" {
		if n := strings.Count(first, string(d)); n > best {
			delim, best = d, n
		}
	}
	r := csv.NewReader(strings.NewReader(s))
	r.Comma = delim
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	return r.ReadAll()
}

// htmlRows returns the rows of the table holding most cells, ignoring tables
// that merely wrap another one.
func htmlRows(s string) [][]string {
	doc, err := html.Parse(strings.NewReader(s))
	if err != nil {
		return nil
	}
	var best [][]string
	bestN := 0
	var walk func(*html.Node) bool // reports whether a table is inside
	walk = func(n *html.Node) bool {
		inside := false
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if walk(c) {
				inside = true
			}
		}
		if n.DataAtom != atom.Table {
			return inside
		}
		if !inside {
			rows, cells := tableRows(n)
			if cells > bestN {
				best, bestN = rows, cells
			}
		}
		return true
	}
	walk(doc)
	return best
}

func tableRows(table *html.Node) (rows [][]string, cells int) {
	for tr := range table.Descendants() {
		if tr.DataAtom != atom.Tr {
			continue
		}
		var r []string
		for td := tr.FirstChild; td != nil; td = td.NextSibling {
			if td.DataAtom == atom.Td || td.DataAtom == atom.Th {
				r = append(r, nodeText(td))
			}
		}
		if len(r) > 0 {
			rows = append(rows, r)
			cells += len(r)
		}
	}
	return rows, cells
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	for d := range n.Descendants() {
		if d.Type == html.TextNode {
			b.WriteString(d.Data)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ") // also folds &nbsp;
}
