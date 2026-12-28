package importer

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/gundestrup/DiscSelector-flow/internal/store"
)

// Same shape as a page saved from mydiscgear.com: layout table around the list,
// unclosed style rules, "-------" where no category was chosen.
const page = `<!DOCTYPE HTML PUBLIC "-//W3C//DTD HTML 4.01 Transitional//EN"><html><head><TITLE>Disc Library</TITLE></head><body>
<table><tr><td><table><tr><td>menu</td></tr></table>
<table border=1><tr><td><b>Disc ID</b></td><td>Artist/Author</td><td>Title</td><td>Category</td><td>SubCategory</td></tr>
<tr>	<td align=center>A01</td>	<td></td>	<td>P&aring; sporet &amp; hjem</td>	<td>DVD</td>	<td>Adult</td></tr>
<tr><td>A100</td><td>Queen</td><td>Jazz</td><td>-------</td><td>---------</td></tr>
<tr><td>B02</td><td>&nbsp;</td><td></td><td>DVD</td><td>Adult</td></tr>
<tr><td>R14</td><td></td><td>Winter Harbour</td><td>Blu-ray</td><td>War</td></tr></table></td></tr></table></body></html>`

func open(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Create(filepath.Join(t.TempDir(), "t"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func run(t *testing.T, s *store.Store, data string, o Options, commit bool) Result {
	t.Helper()
	tb, err := Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	r, err := Run(t.Context(), s, tb, o, commit)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestDiscgearPage(t *testing.T) {
	s := open(t)
	o := Options{DefaultType: "selector-100fx", Types: map[string]string{"R": "selector-50"}, Names: map[string]string{"R": "Films"}}
	if r := run(t, s, page, o, false); r.Added != 3 || len(r.Units) != 2 {
		t.Fatalf("preview = %+v", r)
	}
	if u, _ := s.Units(t.Context()); len(u) != 0 {
		t.Fatalf("preview stored %v", u)
	}
	run(t, s, page, o, true)
	units, err := s.Units(t.Context())
	if err != nil || len(units) != 2 {
		t.Fatalf("units = %v, %v", units, err)
	}
	if u := units[0]; u.Label != "A" || u.Type != "selector-100fx" || u.Capacity != 100 || u.Count != 2 {
		t.Errorf("unit A = %+v", u)
	}
	if u := units[1]; u.Label != "R" || u.Name != "Films" || u.Capacity != 50 {
		t.Errorf("unit R = %+v", u)
	}
	discs, _ := s.Discs(t.Context(), units[0].ID)
	if d := discs[0]; d.Title != "På sporet & hjem" || d.Category != "DVD" || d.Subcategory != "Adult" {
		t.Errorf("A01 = %+v", d)
	}
	if d := discs[1]; d.Slot != 100 || d.Artist != "Queen" || d.Category != "" || d.Subcategory != "" {
		t.Errorf("A100 = %+v", d)
	}
	if r := run(t, s, page, o, true); r.Unchanged != 3 || r.Added+r.Updated+r.Conflicts != 0 {
		t.Errorf("second import = %+v", r)
	}
}

func TestConflicts(t *testing.T) {
	s := open(t)
	run(t, s, "Disc ID,Title,Notes\nA01,Old,keep me\n", Options{}, true)
	if r := run(t, s, "Disc ID,Title\nA01,New\n", Options{}, true); r.Conflicts != 1 || r.Updated != 0 {
		t.Fatalf("default = %+v", r)
	}
	if r := run(t, s, "Disc ID,Title\nA01,New\n", Options{Overwrite: true}, true); r.Updated != 1 {
		t.Fatalf("overwrite = %+v", r)
	}
	if all, _ := s.All(t.Context()); all[0].Title != "New" || all[0].Notes != "keep me" {
		t.Errorf("after overwrite = %+v", all[0])
	}
}

// What a file does not tell must survive the import of that file.
func TestColumnsThatAreNotInTheFile(t *testing.T) {
	s := open(t)
	run(t, s, "Disc ID,Artist,Title,Category,SubCategory,Notes\nA01,Queen,Jazz (1978),Music,Rock,keep me\n", Options{}, true)
	if r := run(t, s, "Disc ID,Title\nA01,Jazz (1978)\n", Options{Overwrite: true}, true); r.Unchanged != 1 {
		t.Errorf("the same title = %+v", r)
	}
	for _, o := range []Options{{Overwrite: true}, {Overwrite: true, Mapping: map[string]int{"id": 0, "title": 1, "category": -1}}} {
		run(t, s, "Disc ID,Title\nA01,Jazz\n", o, true)
		all, err := s.All(t.Context())
		if err != nil || len(all) != 1 {
			t.Fatal(all, err)
		}
		if want := all[0]; want.Title != "Jazz" || want.Artist != "Queen" || want.Category != "Music" || want.Subcategory != "Rock" || want.Notes != "keep me" {
			t.Errorf("%+v: %+v", o, want)
		}
	}
	// A column that is there and empty does count.
	run(t, s, "Disc ID,Title,Category\nA01,Jazz,\n", Options{Overwrite: true}, true)
	if all, _ := s.All(t.Context()); all[0].Category != "" || all[0].Subcategory != "Rock" {
		t.Errorf("an empty column = %+v", all[0])
	}
}

func TestTextFormats(t *testing.T) {
	for name, tc := range map[string]struct {
		data, artist, title string
		slot                int
	}{
		"semicolon":    {"Artist;Title\nBjörk;Post\n", "Björk", "Post", 1},
		"tab":          {"ID\tTitle\nB7\tPost\n", "", "Post", 7},
		"windows-1252": {"Artist,Title\nBj\xf6rk,Post\n", "Björk", "Post", 1},
		"utf-16":       {"\xff\xfeI\x00D\x00,\x00T\x00i\x00t\x00l\x00e\x00\n\x00A\x003\x00,\x00\xe6\x00\n\x00", "", "æ", 3},
		"no header":    {"A05,Queen,Jazz\nA06,Queen,Innuendo\n", "Queen", "Jazz", 5},
		"bom":          {"\xef\xbb\xbfTitle,Artist\nPost,Björk\n", "Björk", "Post", 1},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			run(t, s, tc.data, Options{}, true)
			all, _ := s.All(t.Context())
			if len(all) == 0 || all[0].Artist != tc.artist || all[0].Title != tc.title || all[0].Slot != tc.slot {
				t.Errorf("got %+v", all)
			}
		})
	}
}

func TestProblemsAreReported(t *testing.T) {
	r := run(t, open(t), "Disc ID,Title\nA01,x\nA01,y\nA99,z\nwhat?,q\n", Options{DefaultType: "selector-50"}, true)
	if got := strings.Join(r.Problems, "\n"); r.Added != 1 || len(r.Problems) != 3 ||
		!strings.Contains(got, "A01 appears more than once") || !strings.Contains(got, "A99 does not fit") || !strings.Contains(got, `"what?"`) {
		t.Errorf("added %d, problems:\n%s", r.Added, got)
	}
}

// Only categories use dashes for "none"; a disc can really be called "-".
func TestDashIsATitle(t *testing.T) {
	s := open(t)
	run(t, s, "Disc ID,Title,Category,SubCategory\nA01,-,-------,--\n", Options{}, true)
	if all, _ := s.All(t.Context()); len(all) != 1 || all[0].Title != "-" || all[0].Category != "" || all[0].Subcategory != "" {
		t.Errorf("got %+v", all)
	}
}

func TestUnitsWithoutALabel(t *testing.T) {
	s := open(t)
	const list = "Unit name,Title,Unit type\nShelf,One,\nShelf,Two,\nAttic,Three,Selector 80\n"
	if r := run(t, s, list, Options{}, true); r.Added != 3 || len(r.Units) != 2 || r.Units[0].Label != "A" || r.Units[1].Label != "B" || r.Units[1].Type != "selector-80" {
		t.Errorf("units: %+v", r.Units)
	}
	if r := run(t, s, list, Options{}, true); r.Unchanged != 3 || len(r.Problems) != 0 {
		t.Errorf("again: %+v", r)
	}
	all, _ := s.All(t.Context())
	if len(all) != 3 || all[1].Slot != 2 || all[1].UnitName != "Shelf" {
		t.Errorf("discs: %+v", all)
	}
}

// A unit without a model that fits becomes as large as it has to be.
func TestLargeUnits(t *testing.T) {
	s := open(t)
	r := run(t, s, "Disc ID,Title\nA450,x\nB3,y\nC2000,z\n", Options{}, true)
	if r.Added != 2 || r.Units[0].Capacity != 450 || r.Units[2].Capacity != 1000 || len(r.Problems) != 1 || !strings.Contains(r.Problems[0], "C2000 does not fit") {
		t.Errorf("result: %+v %v", r.Units, r.Problems)
	}
}

func TestFreeLabel(t *testing.T) {
	var units []store.Unit
	taken := map[string]bool{}
	for i := range 702 {
		l, err := freeLabel(units, taken)
		if err != nil {
			t.Fatal(err)
		}
		if want := map[int]string{0: "A", 25: "Z", 26: "AA", 701: "ZZ"}[i]; want != "" && l != want {
			t.Errorf("label %d = %s, want %s", i, l, want)
		}
		if i%2 == 0 {
			units = append(units, store.Unit{Label: l})
		} else {
			taken[l] = true
		}
	}
	if _, err := freeLabel(units, taken); err == nil {
		t.Error("a label after ZZ")
	}
}

func TestFilesWithoutDiscs(t *testing.T) {
	for _, data := range []string{"", "\n\n", "<html><p>no table</p></html>", "%PDF-1.4 damaged"} {
		if tb, err := Parse([]byte(data)); err == nil {
			t.Errorf("%q gave %+v", data, tb)
		}
	}
}

// Files come from anywhere: whatever is in them, reading must not crash, and
// what is read must fit the catalog or be reported.
func FuzzParse(f *testing.F) {
	for _, s := range []string{page, "Disc ID,Title\nA01,x\n", "a;b\n1;2\n", "\xff\xfeA\x00", "%PDF-1.4\n1 0 obj<<>>endobj", "<table><tr><td>A1<table>", "\"", "Unit name,Title,Unit type\n,x,On the table\n"} {
		f.Add([]byte(s))
	}
	st, err := store.Create(filepath.Join(f.TempDir(), "t"))
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() { st.Close() })
	f.Fuzz(func(t *testing.T, data []byte) {
		tb, err := Parse(data)
		if err != nil {
			return
		}
		if _, err := Run(t.Context(), st, tb, Options{}, false); err != nil {
			t.Errorf("%q: %v", data, err)
		}
	})
}
