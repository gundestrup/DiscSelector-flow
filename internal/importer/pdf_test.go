package importer

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// tinyPDF makes a PDF with one string per operation, the way browsers paint.
func tinyPDF(pages ...string) []byte {
	var b bytes.Buffer
	var at []int
	obj := func(format string, a ...any) {
		at = append(at, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n"+format+"\nendobj\n", append([]any{len(at)}, a...)...)
	}
	b.WriteString("%PDF-1.4\n")
	var kids []string
	for i := range pages {
		kids = append(kids, fmt.Sprintf("%d 0 R", 4+2*i))
	}
	obj("<</Type/Catalog/Pages 2 0 R>>")
	obj("<</Type/Pages/Count %d/Kids[%s]>>", len(pages), strings.Join(kids, " "))
	obj("<</Type/Font/Subtype/Type1/BaseFont/Helvetica/Encoding/WinAnsiEncoding>>")
	for i, p := range pages {
		obj("<</Type/Page/Parent 2 0 R/MediaBox[0 0 612 792]/Resources<</Font<</F1 3 0 R>>>>/Contents %d 0 R>>", 5+2*i)
		obj("<</Length %d>>stream\n%s\nendstream", len(p), p)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, o := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, x)
	return b.Bytes()
}

func paint(size int, x, y float64, s string) string {
	return fmt.Sprintf("BT /F1 %d Tf %g %g Td (%s) Tj ET\n", size, x, y, s)
}

func TestPrintedPage(t *testing.T) {
	first := paint(8, 26, 770, "3/10/2019") + paint(8, 318, 770, "Disc Library") +
		paint(8, 57, 754, "Disc ID") + paint(8, 88, 754, "Artist/Author") + paint(8, 141, 754, "Title") + paint(8, 373, 754, "Category") + paint(8, 411, 754, "SubCategory") +
		paint(10, 62, 740, "A01") + paint(10, 141, 740, "S\\370r\\370vere") + paint(10, 373, 740, "DVD") + paint(10, 411, 740, "Adult") +
		// a title on two lines, with its ID halfway between them
		paint(10, 62, 720, "A02") + paint(10, 88, 720, "Queen") + paint(10, 141, 726, "A Night at") + paint(10, 141, 714, "the Opera") + paint(10, 373, 720, "-------") +
		paint(8, 26, 15, "http://www.mydiscgear.com/library.php") + paint(8, 560, 15, "1/2")
	second := paint(8, 26, 770, "3/10/2019") + paint(8, 318, 770, "Disc Library") +
		paint(10, 62, 754, "B100") + paint(10, 141, 754, "Jazz") + paint(8, 26, 15, "http://www.mydiscgear.com/library.php") + paint(8, 560, 15, "2/2")
	// a title filled to the edge, letter by letter, runs straight into the category
	x := 361.0
	second += paint(10, 62, 734, "B101") + paint(10, 141, 734, "Silverston")
	for _, c := range "eDVD" {
		second += paint(10, x, 734, string(c))
		if x += 6; x < 373.25 && c == 'e' {
			x = 373.25
		}
	}
	got, err := Parse(tinyPDF(first, second))
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"A01", "", "Sørøvere", "DVD", "Adult"}, {"A02", "Queen", "A Night at the Opera", "-------", ""}, {"B100", "", "Jazz", "", ""}, {"B101", "", "Silverstone", "DVD", ""}}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Errorf("rows = %q", got.Rows)
	}
	if want := map[string]int{"id": 0, "artist": 1, "title": 2, "category": 3, "subcategory": 4}; !reflect.DeepEqual(got.Mapping, want) {
		t.Errorf("mapping = %v", got.Mapping)
	}
}

func TestOtherPDFs(t *testing.T) {
	good := tinyPDF(paint(10, 60, 700, "An invoice"))
	for name, data := range map[string][]byte{"no table": good, "cut off": good[:len(good)/2], "empty": []byte("%PDF-1.4\n")} {
		if tb, err := Parse(data); err == nil {
			t.Errorf("%s: got %+v", name, tb)
		}
	}
}

// The same library exported both ways must give the same discs. The files are
// private, so they are not in the repository and the test is skipped elsewhere.
func TestRealExports(t *testing.T) {
	read := func(name string) Table {
		data, err := os.ReadFile(filepath.Join("..", "..", "original", name))
		if err != nil {
			t.Skip(err)
		}
		tb, err := Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		return tb
	}
	page, printed := read("Disc Library.html"), read("Disc Library.pdf")
	if len(page.Rows) != len(printed.Rows) {
		t.Errorf("%d rows in the page, %d in the PDF", len(page.Rows), len(printed.Rows))
	}
	bad := 0
	for i := range min(len(page.Rows), len(printed.Rows)) {
		if !reflect.DeepEqual(page.Rows[i], printed.Rows[i]) {
			if bad++; bad <= 10 {
				t.Errorf("row %d: page %q, PDF %q", i+1, page.Rows[i], printed.Rows[i])
			}
		}
	}
	t.Logf("%d rows compared, %d differ", len(page.Rows), bad)
}
