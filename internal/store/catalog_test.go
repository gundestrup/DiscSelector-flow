package store

import (
	"archive/zip"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gundestrup/DiscSelector-flow/internal/sheet"
)

func reopen(t *testing.T, folder string) *Store {
	t.Helper()
	s, err := Open(folder)
	must(t, err)
	t.Cleanup(func() { s.Close() })
	return s
}

func write(t *testing.T, path, data string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(path), 0o700))
	must(t, os.WriteFile(path, []byte(data), 0o600))
}

// database makes discs.db in a new folder the way another program would.
func database(t *testing.T, statements string) string {
	t.Helper()
	folder := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(folder, DBFile))
	must(t, err)
	_, err = db.ExecContext(t.Context(), statements)
	must(t, err)
	must(t, db.Close())
	return folder
}

func TestCreateAndOpen(t *testing.T) {
	top := t.TempDir()
	folder := filepath.Join(top, "new", "My discs")
	s, err := Create(folder)
	must(t, err)
	fill(t, s, unit(t, s, "A", 5), 1, 2)
	must(t, s.Close())
	// Nothing but the database and its two folders may be needed to move a catalog.
	entries, err := os.ReadDir(folder)
	must(t, err)
	if len(entries) != 3 || entries[0].Name() != CoverDir || entries[1].Name() != DBFile || entries[2].Name() != ModelDir {
		t.Errorf("a closed catalog has %v", entries)
	}
	moved := filepath.Join(top, "elsewhere")
	must(t, os.Rename(folder, moved))
	must(t, os.Remove(filepath.Join(moved, ModelDir))) // an empty folder is easily lost on the way
	s = reopen(t, moved)
	if all, err := s.All(t.Context()); err != nil || len(all) != 2 {
		t.Errorf("after moving: %v %v", all, err)
	}
	if len(cats(t, s)) != 8 {
		t.Error("the categories are not there once")
	}

	_, err = Create(moved)
	refuses(t, err, "already a catalog")
	full := filepath.Join(top, "full")
	write(t, filepath.Join(full, "letter.txt"), "x")
	_, err = Create(full)
	refuses(t, err, "is not empty")
	_, err = Create(filepath.Join(full, "letter.txt"))
	refuses(t, err, "letter.txt") // Windows gives another reason than the others
	_, err = Create(filepath.Join(full, "letter.txt", "sub"))
	refuses(t, err, "")
	_, err = Open(full)
	refuses(t, err, "there is no catalog in")
	clean := filepath.Join(top, "clean")
	write(t, filepath.Join(clean, ".DS_Store"), "x")
	s, err = Create(clean)
	must(t, err)
	must(t, s.Close())
}

// Files that are not ours must be refused and left as they were.
func TestForeignFiles(t *testing.T) {
	newer := t.TempDir()
	s, err := Create(filepath.Join(newer, "c"))
	must(t, err)
	_, err = s.db.ExecContext(t.Context(), `PRAGMA user_version = 99`)
	must(t, err)
	must(t, s.Close())
	text := t.TempDir()
	write(t, filepath.Join(text, DBFile), strings.Repeat("not a database ", 100))
	for want, folder := range map[string]string{
		"newer version":             filepath.Join(newer, "c"),
		"is not a DiscSelector cat": database(t, `CREATE TABLE units (x); PRAGMA journal_mode = WAL`),
		"cannot be read":            text,
	} {
		file := filepath.Join(folder, DBFile)
		before, err := os.ReadFile(file)
		must(t, err)
		_, err = Open(folder)
		refuses(t, err, want)
		if after, _ := os.ReadFile(file); !slices.Equal(before, after) {
			t.Errorf("%s: the file was changed", want)
		}
	}
}

const early = `CREATE TABLE units (id INTEGER PRIMARY KEY, label TEXT NOT NULL UNIQUE, name TEXT NOT NULL, type TEXT NOT NULL, capacity INTEGER NOT NULL CHECK (capacity > 0));
CREATE TABLE discs (id INTEGER PRIMARY KEY, unit_id INTEGER NOT NULL REFERENCES units(id) ON DELETE CASCADE, slot INTEGER NOT NULL, artist TEXT NOT NULL DEFAULT '', title TEXT NOT NULL DEFAULT '', category TEXT NOT NULL DEFAULT '', subcategory TEXT NOT NULL DEFAULT '', notes TEXT NOT NULL DEFAULT '', UNIQUE (unit_id, slot));
CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO units VALUES (1, 'A', 'Old', 'selector-50', 50);
INSERT INTO discs (unit_id, slot, title) VALUES (1, 7, 'Kept');`

// Version 1 had no categories. They are added once.
func TestUpgradeFromVersion1(t *testing.T) {
	folder := database(t, early+`PRAGMA user_version = 1; PRAGMA journal_mode = WAL`)
	s := reopen(t, folder)
	if all, err := s.All(t.Context()); err != nil || len(all) != 1 || all[0].Title != "Kept" || len(cats(t, s)) != 8 {
		t.Fatalf("after the upgrade: %v %v", all, err)
	}
	must(t, s.DeleteCategory(t.Context(), cats(t, s)["Games"].ID))
	must(t, s.Close())
	if c := cats(t, reopen(t, folder)); len(c) != 7 {
		t.Errorf("a deleted category came back: %d", len(c))
	}
}

// Version 2 had the models in a table, and units point at them.
func TestUpgradeFromVersion2(t *testing.T) {
	folder := database(t, early+`
CREATE TABLE models (id INTEGER PRIMARY KEY, name TEXT, capacity INTEGER, w REAL, h REAL, cols INTEGER, pages INTEGER, overview INTEGER, color TEXT, picture BLOB, picture_no INTEGER);
INSERT INTO models VALUES (1, '2', 60, 200, 120, 3, 1, 0, '#336699', NULL, 0), (2, 'Æske!', 90, 200, 120, 3, 2, 1, '#000000', x'01', 5), (3, 'æske?', 90, 200, 120, 3, 2, 1, '#000000', NULL, 0);
INSERT INTO units VALUES (2, 'B', 'b', 'own-1', 60), (3, 'C', 'c', 'own-2', 90), (4, 'D', 'd', 'own-3', 90);
PRAGMA user_version = 2`)
	s := reopen(t, folder)
	models, bad, err := s.Models()
	if err != nil || len(models) != 3 || len(bad) != 0 {
		t.Fatalf("models: %+v %v %v", models, bad, err)
	}
	units, err := s.Units(t.Context())
	must(t, err)
	types, err := s.Types()
	must(t, err)
	for i, want := range []string{"Selector 50", "2", "Æske!", "æske?"} {
		if typ, _ := sheet.Find(types, units[i].Type); typ.Name != want {
			t.Errorf("unit %s is %q (%s), want %q", units[i].Label, typ.Name, units[i].Type, want)
		}
	}
	if p, err := s.Picture("ske"); err != nil || string(p) != "\x01" {
		t.Errorf("picture: %q %v", p, err)
	}
	must(t, s.Close())
	if m, _, _ := reopen(t, folder).Models(); len(m) != 3 {
		t.Errorf("opened again: %d models", len(m))
	}
}

func TestModels(t *testing.T) {
	ctx, s := t.Context(), open(t)
	m := sheet.Model{Name: " Shoebox ", Capacity: 90, W: 200, H: 120, Cols: 3, Pages: 2, Color: "#336699"}
	m, err := s.SaveModel(ctx, m)
	must(t, err)
	if m.ID != "shoebox" || m.Name != "Shoebox" {
		t.Errorf("saved as %+v", m)
	}
	other := sheet.Model{Name: "selector 80", Capacity: 9, W: 200, H: 120, Cols: 3, Pages: 1, Color: "#000000"}
	_, err = s.SaveModel(ctx, other)
	refuses(t, err, "already a model called Selector 80")
	other.Name = "SHOEBOX"
	_, err = s.SaveModel(ctx, other)
	refuses(t, err, "already a model called Shoebox")
	other.Name = ""
	_, err = s.SaveModel(ctx, other)
	refuses(t, err, "give the model a name")
	for name, id := range map[string]string{"Shoebox!": "shoebox-2", "CON": "model-con", "盒子": "model", "../../etc/passwd": "etc-passwd", strings.Repeat("long ", 30): "long-long-long-long-long-long-long-long"} {
		other.Name = name
		if x, err := s.SaveModel(ctx, other); err != nil || x.ID != id {
			t.Errorf("%q is in %q, want %q (%v)", name, x.ID, id, err)
		}
	}

	u, err := s.SaveUnit(ctx, Unit{Label: "A", Name: "x", Type: m.TypeID(), Capacity: 90})
	must(t, err)
	must(t, s.PutDisc(ctx, u.ID, Disc{Slot: 85, Title: "Late"}))
	m.Capacity = 84
	_, err = s.SaveModel(ctx, m)
	refuses(t, err, "storage unit A is of this model: slot 85 is in use")
	if x, err := s.model(m.ID); err != nil || x.Capacity != 90 {
		t.Errorf("a refused change was half done: %+v %v", x, err)
	}
	m.Capacity, m.Name = 100, "Big shoebox"
	m, err = s.SaveModel(ctx, m)
	must(t, err)
	if u, _ = s.Unit(ctx, u.ID); u.Capacity != 100 || m.ID != "shoebox" {
		t.Errorf("the unit holds %d, the model is in %s", u.Capacity, m.ID)
	}
	refuses(t, s.DeleteModel(ctx, m.ID), "storage unit A is of this model")
	must(t, s.DeleteUnit(ctx, u.ID))
	must(t, s.SetPicture(ctx, m.ID, []byte("png")))
	must(t, s.DeleteModel(ctx, m.ID))
	for _, id := range []string{m.ID, "none", "../discs", "", "A"} {
		if _, err := s.Picture(id); err != ErrNotFound {
			t.Errorf("picture %q: %v", id, err)
		}
		if err := s.SetPicture(ctx, id, []byte("x")); err != ErrNotFound {
			t.Errorf("set picture %q: %v", id, err)
		}
		if err := s.DeleteModel(ctx, id); err != ErrNotFound {
			t.Errorf("delete %q: %v", id, err)
		}
	}
	m.ID = "gone"
	if _, err := s.SaveModel(ctx, m); err != ErrNotFound {
		t.Errorf("changing a missing model: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(s.Folder(), ModelDir, ".*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// Anything can lie in the models folder, and none of it may stop the program.
func TestModelFilesFromElsewhere(t *testing.T) {
	s := open(t)
	const good = `{"name":"Good","capacity":60,"w":200,"h":120,"cols":3,"pages":1,"color":"#336699","id":"../x","picture":7}`
	dir := filepath.Join(s.Folder(), ModelDir)
	for name, data := range map[string]string{
		"good.json": good, "Bad Name.json": good, "broken.json": `{"name":`, "narrow.json": strings.Replace(good, `"cols":3`, `"cols":10`, 1),
		"script.json": strings.Replace(good, "#336699", `\"/><script>`, 1), ".hidden.json": "x", "readme.txt": "x", "folder.json/x": "x",
	} {
		write(t, filepath.Join(dir, name), data)
	}
	models, bad, err := s.Models()
	if err != nil || len(models) != 1 || models[0].ID != "good" || models[0].Picture != 0 {
		t.Errorf("models = %+v, %v", models, err)
	}
	got := strings.Join(bad, "\n")
	for _, want := range []string{"Bad Name.json: the file name may only", "broken.json: ", "narrow.json: 10 columns are too many", "script.json: choose a colour", "folder.json: "} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if len(bad) != 5 {
		t.Errorf("%d problems:\n%s", len(bad), got)
	}
	if types, err := s.Types(); err != nil || len(types) != 1+len(sheet.Types()) {
		t.Errorf("types: %d %v", len(types), err)
	}
}

func TestBackup(t *testing.T) {
	ctx, s := t.Context(), open(t)
	fill(t, s, unit(t, s, "A", 5), 2)
	m, err := s.SaveModel(ctx, sheet.Model{Name: "Box", Capacity: 9, W: 200, H: 120, Cols: 3, Pages: 1, Color: "#000000"})
	must(t, err)
	must(t, s.SetPicture(ctx, m.ID, []byte("png")))
	write(t, filepath.Join(s.Folder(), ModelDir, "private.txt"), "x")

	path := filepath.Join(t.TempDir(), "b.zip")
	must(t, s.SaveInfo(ctx, Info{Key: "movie-603", Title: "The Matrix"}, []byte("jpg")))
	write(t, filepath.Join(s.dir, CoverDir, "Thumbs.db"), "not ours")
	must(t, s.Backup(ctx, path, "Copy"))
	if err := s.Backup(ctx, path, "Copy"); err == nil {
		t.Error("an existing file was replaced")
	}
	// Unpacked, it must open as it is.
	to := t.TempDir()
	z, err := zip.OpenReader(path)
	must(t, err)
	defer z.Close()
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		r, err := f.Open()
		must(t, err)
		b, err := io.ReadAll(r)
		must(t, err)
		write(t, filepath.Join(to, filepath.FromSlash(f.Name)), string(b))
	}
	if !slices.Equal(names, []string{"Copy/discs.db", "Copy/models/", "Copy/models/box.json", "Copy/models/box.png", "Copy/covers/", "Copy/covers/movie-603.jpg"}) {
		t.Errorf("in the backup: %v", names)
	}
	b := reopen(t, filepath.Join(to, "Copy"))
	if p, err := b.Picture(m.ID); err != nil || string(p) != "png" {
		t.Errorf("picture in the backup: %q %v", p, err)
	}
	if all, err := b.All(ctx); err != nil || len(all) != 1 || len(cats(t, b)) != 8 {
		t.Errorf("discs in the backup: %v %v", all, err)
	}
}

func TestDiscAndSettingRules(t *testing.T) {
	ctx, s := t.Context(), open(t)
	a := unit(t, s, "A", 3)
	must(t, s.AddDisc(ctx, a.ID, Disc{Slot: 2, Title: "First"}))
	refuses(t, s.AddDisc(ctx, a.ID, Disc{Slot: 2, Title: "Second"}), "A02 is not empty")
	refuses(t, s.AddDisc(ctx, a.ID, Disc{Slot: 4, Title: "x"}), "slots 1 to 3")
	refuses(t, s.AddDisc(ctx, a.ID, Disc{Slot: 1, Title: " "}), "enter a title")
	if err := s.AddDisc(ctx, 99, Disc{Slot: 1, Title: "x"}); err != ErrNotFound {
		t.Errorf("no such unit: %v", err)
	}
	if got := row(t, s, a); got != "- First -" {
		t.Errorf("A = %s", got)
	}
	must(t, s.DeleteDisc(ctx, a.ID, 2))
	if err := s.DeleteDisc(ctx, a.ID, 2); err != ErrNotFound {
		t.Errorf("deleted twice: %v", err)
	}
	refuses(t, s.AddLoose(ctx, Disc{}, "A01"), "enter a title")

	for _, want := range []string{"", "one", "two"} {
		if want != "" {
			must(t, s.SetSetting(ctx, "k", want))
		}
		if v, err := s.Setting(ctx, "k"); err != nil || v != want {
			t.Errorf("setting = %q %v, want %q", v, err, want)
		}
	}
}

// After a failure in the middle, everything must be as it was.
func TestRollback(t *testing.T) {
	ctx, s := t.Context(), open(t)
	a := unit(t, s, "A", 3)
	err := s.InTx(ctx, true, func(tx *Store) error {
		must(t, tx.PutDisc(ctx, a.ID, Disc{Slot: 1, Title: "x"}))
		return tx.InTx(ctx, true, func(in *Store) error { return in.PutDisc(ctx, a.ID, Disc{Slot: 9, Title: "y"}) })
	})
	refuses(t, err, "slots 1 to 3")
	if got := row(t, s, a); got != "- - -" {
		t.Errorf("A = %s", got)
	}
	// Every method must report a closed database instead of an empty answer.
	must(t, s.Close())
	for name, err := range map[string]error{
		"Units": second(s.Units(ctx)), "Discs": second(s.Discs(ctx, 1)), "All": second(s.All(ctx)), "Table": second(s.Table(ctx)),
		"Categories": second(s.Categories(ctx)), "Setting": second(s.Setting(ctx, "k")), "SaveUnit": second(s.SaveUnit(ctx, a)),
		"SetSetting": s.SetSetting(ctx, "k", "v"), "DeleteModel": s.DeleteModel(ctx, "x"), "Restore": s.RestoreCategories(ctx, true),
		"Types": second(s.Types()), "Backup": s.Backup(ctx, filepath.Join(t.TempDir(), "x.zip"), "x"), "TakeOut": s.TakeOut(ctx, 1, []int{1}),
		"AddSub": s.AddSubcategory(ctx, 1, "x"), "DeleteCategory": s.DeleteCategory(ctx, 1), "PutDisc": s.PutDisc(ctx, 1, Disc{Slot: 1, Title: "x"}),
	} {
		if err == nil {
			t.Errorf("%s says nothing about a closed catalog", name)
		}
	}
}

func second[T any](_ T, err error) error { return err }
