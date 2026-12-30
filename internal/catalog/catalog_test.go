package catalog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gundestrup/DiscSelector-flow/internal/store"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func refuses(t *testing.T, err error, want string) {
	t.Helper()
	if !errors.Is(err, store.ErrInvalid) || !strings.Contains(err.Error(), want) {
		t.Errorf("error %v, want %q", err, want)
	}
}

func start(t *testing.T, config string) *Catalogs {
	t.Helper()
	c := New(config)
	c.Start()
	t.Cleanup(func() { c.Close() })
	return c
}

func TestFirstStartAndTheNext(t *testing.T) {
	config, docs := filepath.Join(t.TempDir(), "config"), t.TempDir()
	c := start(t, config)
	first := createTwo(t, c, docs)
	refusedChanges(t, c, docs, first)
	nextStartAndForget(t, config, docs)
	unpluggedStick(t, config, docs)
}

// createTwo makes two catalogs, and gives what was known of the first.
func createTwo(t *testing.T, c *Catalogs, docs string) Info {
	t.Helper()
	if i := c.Info(); i.ID != "" || i.Problem != "" || len(i.Recent) != 0 {
		t.Fatalf("the first time: %+v", i)
	}
	if err := c.Use("", func(*store.Store) { t.Error("used a catalog that is not there") }); !errors.Is(err, ErrClosed) {
		t.Errorf("use: %v", err)
	}
	must(t, c.Create(docs, " One "))
	first := c.Info()
	if first.Open.Name != "One" || !first.Open.Catalog || first.ID == "" {
		t.Errorf("created: %+v", first)
	}
	must(t, c.Use(first.ID, func(st *store.Store) { must(t, st.SetSetting(t.Context(), "ui", `{"ui":"modern"}`)) }))
	must(t, c.Create(docs, "Two"))
	must(t, c.Use("", func(st *store.Store) {
		if v, _ := st.Setting(t.Context(), "ui"); v != `{"ui":"modern"}` {
			t.Errorf("the look did not come along: %q", v)
		}
	}))
	return first
}

func refusedChanges(t *testing.T, c *Catalogs, docs string, first Info) {
	t.Helper()
	// A tab that still shows the first catalog must not change the second.
	refuses(t, c.Use(first.ID, func(*store.Store) { t.Error("wrong catalog used") }), "another catalog was opened")

	refuses(t, c.Create(docs, "Two"), "already a catalog")
	refuses(t, c.Create(filepath.Join(docs, "none"), "x"), "does not exist")
	refuses(t, c.Create("", "x"), "choose a folder")
	for _, bad := range []string{"", " ", "a/b", `a\b`, "..", ".hidden", "dot.", "a:b", strings.Repeat("x", 101)} {
		if err := c.Create(docs, bad); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("name %q: %v", bad, err)
		}
	}
	refuses(t, c.Open(docs), "there is no catalog in")
	refuses(t, c.Open(" "), "choose a folder")
	if c.Info().Open.Name != "Two" {
		t.Error("a failed change closed the open catalog")
	}
	must(t, c.Open(filepath.Join(docs, "One", store.DBFile))) // the file will do
	must(t, c.Close())
	must(t, c.Close())
}

func nextStartAndForget(t *testing.T, config, docs string) {
	t.Helper()
	c := start(t, config)
	if i := c.Info(); i.Open.Name != "One" || len(i.Recent) != 2 || i.Recent[1].Name != "Two" {
		t.Errorf("the next start: %+v", i)
	}
	must(t, c.Forget(filepath.Join(docs, "Two")))
	if i := c.Info(); len(i.Recent) != 1 || !store.Exists(filepath.Join(docs, "Two")) {
		t.Errorf("forgotten: %+v", i.Recent)
	}
	must(t, c.Close())
}

// An unplugged USB stick must not stop the program.
func unpluggedStick(t *testing.T, config, docs string) {
	t.Helper()
	must(t, os.Rename(filepath.Join(docs, "One"), filepath.Join(docs, "Gone")))
	c := start(t, config)
	if i := c.Info(); i.ID != "" || !strings.HasPrefix(i.Problem, "there is no catalog in") || i.Recent[0].Catalog {
		t.Errorf("catalog gone: %+v", i)
	}
	must(t, c.Open(filepath.Join(docs, "Gone")))
	if p := c.Info().Problem; p != "" {
		t.Errorf("old problem still shown: %s", p)
	}
	must(t, c.Close())
	longAndDamagedList(t, c, config)
}

func longAndDamagedList(t *testing.T, c *Catalogs, config string) {
	t.Helper()
	for i := range maxRecent + 2 {
		must(t, c.remember(fmt.Sprint(i)))
	}
	if r := c.recent(); len(r) != maxRecent || r[0] != fmt.Sprint(maxRecent+1) {
		t.Errorf("a long list: %v", r)
	}

	must(t, os.WriteFile(filepath.Join(config, "recent.json"), []byte("{"), 0o600))
	if i := start(t, config).Info(); i.ID != "" || i.Problem != "" {
		t.Errorf("damaged list: %+v", i)
	}
}

func TestCatalogOfTheFirstVersions(t *testing.T) {
	config := filepath.Join(t.TempDir(), "DiscSelector")
	st, err := store.Create(config)
	must(t, err)
	must(t, st.Close())
	if i := start(t, config).Info(); i.Open.Path != config {
		t.Errorf("not found: %+v", i)
	}
}

func TestFolderOnTheCommandLine(t *testing.T) {
	top := t.TempDir()
	c := start(t, t.TempDir())
	must(t, os.Mkdir(filepath.Join(top, "empty"), 0o700))
	for _, name := range []string{"new", "empty", "new"} {
		must(t, c.OpenOrCreate(filepath.Join(top, name)))
		if got := c.Info().Open.Name; got != name {
			t.Errorf("open: %s, want %s", got, name)
		}
	}
	refuses(t, c.OpenOrCreate(top), "there is no catalog in")
	refuses(t, c.OpenOrCreate(""), "choose a folder")
}

func TestBrowse(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, d := range []string{"Documents", "b", "A", ".hidden", "$Recycle"} {
		must(t, os.Mkdir(filepath.Join(home, d), 0o700))
	}
	must(t, os.WriteFile(filepath.Join(home, "file"), nil, 0o600))
	st, err := store.Create(filepath.Join(home, "Documents", "My discs"))
	must(t, err)
	must(t, st.Close())
	if parent, name := suggest(); parent != filepath.Join(home, "Documents") || name != "My discs 2" {
		t.Errorf("suggested %s in %s", name, parent)
	}

	l, err := Browse("")
	must(t, err)
	var names []string
	for _, f := range l.Folders {
		names = append(names, f.Name)
	}
	if got := strings.Join(names, " "); got != "A b Documents" || l.Path != home || l.Parent != filepath.Dir(home) || l.Places[0].Path != home {
		t.Errorf("home: %s, %+v", got, l)
	}
	l, err = Browse(filepath.Join(home, "Documents"))
	must(t, err)
	if len(l.Folders) != 1 || !l.Folders[0].Catalog || l.Catalog {
		t.Errorf("documents: %+v", l)
	}
	_, err = Browse(filepath.Join(home, "file"))
	refuses(t, err, "cannot be opened")
	for _, p := range l.Places {
		if strings.HasPrefix(p.Name, ".") || strings.HasPrefix(p.Name, "com.apple.") {
			t.Errorf("offers a system volume: %+v", p)
		}
	}
	root := filepath.VolumeName(home) + string(filepath.Separator)
	if l, err := Browse(root); err != nil || l.Parent != "" {
		t.Errorf("top: %+v %v", l.Parent, err)
	}
}

// Not every computer has a drive to list.
func TestDriveName(t *testing.T) {
	path, want := filepath.Join(t.TempDir(), "USB stick"), "USB stick"
	if v := filepath.VolumeName(path); v != "" { // on Windows the letter is the name
		want = v
	}
	if got := driveName(path); got != want {
		t.Errorf("driveName(%s) = %s, want %s", path, got, want)
	}
}

// Switching while requests are running must neither block nor use a closed
// database. Worth most with -race.
func TestSwitchWhileInUse(t *testing.T) {
	docs := t.TempDir()
	c := start(t, t.TempDir())
	must(t, c.Create(docs, "a"))
	must(t, c.Create(docs, "b"))
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 40 {
				err := c.Use("", func(st *store.Store) {
					if _, err := st.Units(t.Context()); err != nil {
						t.Errorf("used while closed: %v", err)
					}
				})
				if err != nil {
					t.Error(err)
				}
				if n := len(c.Info().Recent); n != 2 {
					t.Errorf("%d catalogs on the list while it is being changed", n)
				}
			}
		})
	}
	for range 5 {
		must(t, c.Open(filepath.Join(docs, "a")))
		must(t, c.Open(filepath.Join(docs, "b")))
	}
	wg.Wait()
}
