// Package catalog knows which catalog folder is open, remembers the ones used
// before, and lets the user look for a folder.
package catalog

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/gundestrup/DiscSelector-flow/internal/store"
)

// ErrClosed is returned for everything that needs an open catalog.
var ErrClosed = errors.New("no catalog is open")

const maxRecent = 8

// Catalogs holds the open catalog, if any. Only one is open at a time.
type Catalogs struct {
	config string // folder of this program's own settings

	mu      sync.RWMutex // held for reading during every use of st
	st      *store.Store
	id      string // new for every opening, so that an old browser tab is recognised
	problem string // why the last catalog could not be opened at the start

	listMu sync.Mutex // guards the file with the catalogs used before
}

// New opens nothing yet. In config is the list of catalogs used before.
func New(config string) *Catalogs { return &Catalogs{config: config} }

// Start opens the catalog used last. That it cannot be opened is not an error:
// the user is told and can choose another.
func (c *Catalogs) Start() {
	folder := ""
	if r := c.recent(); len(r) > 0 {
		folder = r[0]
	} else if store.Exists(c.config) { // where the first versions kept the only one
		folder = c.config
	}
	if folder == "" {
		return
	}
	if err := c.Open(folder); err != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.problem = message(err)
	}
}

// Use runs fn with the open catalog, which stays open until fn returns. With
// id set, that must be the catalog the caller has seen.
func (c *Catalogs) Use(id string, fn func(*store.Store)) error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.st == nil {
		return ErrClosed
	}
	if id != "" && id != c.id {
		return fmt.Errorf("%w: another catalog was opened in the meantime. Reload this page", store.ErrInvalid)
	}
	fn(c.st)
	return nil
}

// Open opens the catalog in folder and then closes the one that was open. The
// database file itself will do as well.
func (c *Catalogs) Open(folder string) error {
	folder, err := absolute(folder)
	if err != nil {
		return err
	}
	if fi, err := os.Stat(folder); err == nil && !fi.IsDir() && filepath.Base(folder) == store.DBFile {
		folder = filepath.Dir(folder)
	}
	st, err := store.Open(folder)
	if err != nil {
		return err
	}
	return c.set(st)
}

// Create makes a catalog in the new folder name in parent, and opens it. The
// look and print settings of the open catalog go with it.
func (c *Catalogs) Create(parent, name string) error {
	if err := checkName(name); err != nil {
		return err
	}
	parent, err := absolute(parent)
	if err != nil {
		return err
	}
	if fi, err := os.Stat(parent); err != nil || !fi.IsDir() {
		return fmt.Errorf("%w: the folder %s does not exist", store.ErrInvalid, parent)
	}
	return c.create(filepath.Join(parent, strings.TrimSpace(name)))
}

func (c *Catalogs) create(folder string) error {
	st, err := store.Create(folder)
	if err != nil {
		return err
	}
	ctx := context.Background()
	err = c.Use("", func(old *store.Store) {
		if ui, err := old.Setting(ctx, "ui"); err == nil && ui != "" {
			if err := st.SetSetting(ctx, "ui", ui); err != nil {
				log.Printf("copy settings: %v", err) // not worth stopping for
			}
		}
	})
	if err != nil && !errors.Is(err, ErrClosed) {
		return errors.Join(err, st.Close())
	}
	return c.set(st)
}

// OpenOrCreate is for a folder given when the program starts.
func (c *Catalogs) OpenOrCreate(folder string) error {
	folder, err := absolute(folder)
	if err != nil {
		return err
	}
	if _, err := os.Stat(folder); errors.Is(err, fs.ErrNotExist) {
		return c.create(folder)
	}
	if entries, err := os.ReadDir(folder); err == nil && len(entries) == 0 {
		return c.create(folder)
	}
	return c.Open(folder)
}

func (c *Catalogs) set(st *store.Store) error {
	c.mu.Lock()
	old := c.st
	c.st, c.id, c.problem = st, rand.Text(), ""
	c.mu.Unlock()
	if err := c.remember(st.Folder()); err != nil {
		log.Printf("remember %s: %v", st.Folder(), err) // the catalog itself is fine
	}
	if old != nil {
		return old.Close()
	}
	return nil
}

func (c *Catalogs) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.st == nil {
		return nil
	}
	st := c.st
	c.st, c.id = nil, ""
	return st.Close()
}

func absolute(folder string) (string, error) {
	if strings.TrimSpace(folder) == "" {
		return "", fmt.Errorf("%w: choose a folder", store.ErrInvalid)
	}
	return filepath.Abs(folder)
}

var badName = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`) // what Windows refuses, so a catalog can go anywhere

func checkName(name string) error {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return fmt.Errorf("%w: give the catalog a name", store.ErrInvalid)
	case badName.MatchString(name) || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") || len(name) > 100 || !filepath.IsLocal(name):
		return fmt.Errorf(`%w: that name cannot be used for a folder. Leave out < > : " / \ | ? * and a dot at the start or end`, store.ErrInvalid)
	}
	return nil
}

// message is what the user gets to see of err.
func message(err error) string {
	return strings.TrimPrefix(err.Error(), store.ErrInvalid.Error()+": ")
}

/* ---------- catalogs used before ---------- */

func (c *Catalogs) recentFile() string { return filepath.Join(c.config, "recent.json") }

func (c *Catalogs) recent() []string {
	c.listMu.Lock()
	defer c.listMu.Unlock()
	return c.readRecent()
}

// changeRecent takes folder off the list, and puts it first again if first is set.
func (c *Catalogs) changeRecent(folder string, first bool) error {
	c.listMu.Lock()
	defer c.listMu.Unlock()
	list := slices.DeleteFunc(c.readRecent(), func(f string) bool { return f == folder })
	if first {
		list = append([]string{folder}, list...)
	}
	return c.writeRecent(list[:min(len(list), maxRecent)])
}

func (c *Catalogs) readRecent() []string {
	var list []string
	b, err := os.ReadFile(c.recentFile())
	if err == nil {
		err = json.Unmarshal(b, &list)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("read %s: %v", c.recentFile(), err) // only the list is lost, not the catalogs
	}
	return list
}

func (c *Catalogs) writeRecent(list []string) error {
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(c.config, 0o700); err != nil {
		return err
	}
	return os.WriteFile(c.recentFile(), b, 0o600)
}

func (c *Catalogs) remember(folder string) error { return c.changeRecent(folder, true) }

// Forget takes a folder off the list. The folder itself is not touched.
func (c *Catalogs) Forget(folder string) error { return c.changeRecent(folder, false) }

/* ---------- what the interface shows ---------- */

// Folder is a place on this computer.
type Folder struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Catalog bool   `json:"catalog"` // holds one
}

func folder(path string) Folder {
	return Folder{Name: filepath.Base(path), Path: path, Catalog: store.Exists(path)}
}

// Info tells which catalog is open and what else there is to choose.
type Info struct {
	ID      string   `json:"id"` // "" when none is open
	Open    Folder   `json:"open"`
	Problem string   `json:"problem"`
	Recent  []Folder `json:"recent"`
	Parent  string   `json:"parent"` // suggestions for a new one
	Name    string   `json:"name"`
}

func (c *Catalogs) Info() Info {
	c.mu.RLock()
	defer c.mu.RUnlock()
	i := Info{ID: c.id, Problem: c.problem, Recent: []Folder{}}
	if c.st != nil {
		i.Open = folder(c.st.Folder())
	}
	for _, f := range c.recent() {
		i.Recent = append(i.Recent, folder(f))
	}
	i.Parent, i.Name = suggest()
	return i
}

// suggest returns a place and an unused name for a new catalog.
func suggest() (parent, name string) {
	parent, err := os.UserHomeDir()
	if err != nil {
		return "", "My discs"
	}
	if docs := filepath.Join(parent, "Documents"); isDir(docs) {
		parent = docs
	}
	name = "My discs"
	for n := 2; n < 100; n++ {
		if _, err := os.Lstat(filepath.Join(parent, name)); err != nil {
			break
		}
		name = fmt.Sprintf("My discs %d", n)
	}
	return parent, name
}

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// Listing is one folder and the folders in it.
type Listing struct {
	Folder
	Parent  string   `json:"parent"` // "" at the top
	Folders []Folder `json:"folders"`
	Places  []Folder `json:"places"` // to start from
}

// Browse lists the folders in path, or in the home folder when path is empty.
func Browse(path string) (Listing, error) {
	home, err := os.UserHomeDir()
	if path == "" {
		if err != nil {
			return Listing{}, err
		}
		path = home
	}
	if path, err = filepath.Abs(path); err != nil {
		return Listing{}, err
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return Listing{}, fmt.Errorf("%w: this folder cannot be opened: %w", store.ErrInvalid, err)
	}
	l := Listing{Folder: folder(path), Folders: []Folder{}}
	if up := filepath.Dir(path); up != path {
		l.Parent = up
	}
	for _, e := range entries {
		full := filepath.Join(path, e.Name())
		if strings.HasPrefix(e.Name(), ".") || strings.HasPrefix(e.Name(), "$") {
			continue
		}
		if e.IsDir() || e.Type()&fs.ModeSymlink != 0 && isDir(full) {
			l.Folders = append(l.Folders, folder(full))
		}
	}
	slices.SortFunc(l.Folders, func(a, b Folder) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	for _, p := range []string{home, filepath.Join(home, "Desktop"), filepath.Join(home, "Documents")} {
		if home != "" && isDir(p) {
			l.Places = append(l.Places, folder(p))
		}
	}
	for _, d := range drives() {
		l.Places = append(l.Places, Folder{Name: driveName(d), Path: d})
	}
	return l, nil
}

func driveName(path string) string {
	if v := filepath.VolumeName(path); v != "" {
		return v
	}
	return filepath.Base(path)
}
