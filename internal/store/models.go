package store

import (
	"archive/zip"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gundestrup/DiscSelector-flow/internal/sheet"
)

// A model is the file <id>.json in the folder "models", with its picture in
// <id>.png. Copying the two to another catalog copies the model.

var (
	modelRE  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	reserved = regexp.MustCompile(`^(con|prn|aux|nul|com\d|lpt\d)$`) // no file can have these names on Windows
	notInID  = regexp.MustCompile(`[^a-z0-9]+`)
)

const maxModelFile = 64 << 10

func (s *Store) model(id string) (sheet.Model, error) {
	var m sheet.Model
	if !modelRE.MatchString(id) {
		return m, ErrNotFound
	}
	f, err := s.models.Open(id + ".json")
	if errors.Is(err, fs.ErrNotExist) {
		return m, ErrNotFound
	} else if err != nil {
		return m, err
	}
	defer f.Close()
	if err := json.NewDecoder(io.LimitReader(f, maxModelFile)).Decode(&m); err != nil {
		return m, fmt.Errorf("this is not a complete model file: %w", err)
	}
	m.ID, m.Picture = id, 0
	if fi, err := s.models.Stat(id + ".png"); err == nil {
		m.Picture = max(1, fi.ModTime().UnixMilli()) // so that a browser never shows an old one
	}
	_, err = m.Type()
	return m, err
}

// Models returns the storage unit types the user defined. The files can come
// from anywhere, so those that are no good are explained in bad, not used.
func (s *Store) Models() (models []sheet.Model, bad []string, err error) {
	entries, err := fs.ReadDir(s.models.FS(), ".")
	if err != nil {
		return nil, nil, err
	}
	models, bad = []sheet.Model{}, []string{}
	for _, e := range entries {
		id, isModel := strings.CutSuffix(e.Name(), ".json")
		if !isModel || strings.HasPrefix(id, ".") {
			continue
		}
		m, err := s.model(id)
		if !modelRE.MatchString(id) {
			err = errors.New("the file name may only have small letters, digits and hyphens")
		}
		if err != nil {
			bad = append(bad, fmt.Sprintf("%s: %v", e.Name(), err))
			continue
		}
		models = append(models, m)
	}
	slices.SortFunc(models, func(a, b sheet.Model) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return models, bad, nil
}

// Types returns the user's own models followed by the built-in ones.
func (s *Store) Types() ([]sheet.Type, error) {
	models, _, err := s.Models()
	if err != nil {
		return nil, err
	}
	var out []sheet.Type
	for _, m := range models {
		t, err := m.Type()
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return append(out, sheet.Types()...), nil
}

// writeFile replaces a file in one go, so that it is never half there.
func writeFile(dir *os.Root, name string, data []byte) error {
	tmp := "." + name + ".tmp"
	f, err := dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = dir.Rename(tmp, name)
	}
	if err != nil {
		_ = dir.Remove(tmp)
	}
	return err
}

func (s *Store) writeModel(m sheet.Model) error {
	id := m.ID
	m.ID, m.Picture = "", 0
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(s.models, id+".json", append(b, '\n'))
}

func remove(dir *os.Root, name string) error {
	if err := dir.Remove(name); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// newID makes a file name of the name of a model that taken does not know.
func newID(name string, taken func(id string) bool) string {
	base := strings.Trim(notInID.ReplaceAllString(strings.ToLower(name), "-"), "-")
	base = strings.TrimRight(base[:min(len(base), 40)], "-")
	if base == "" || reserved.MatchString(base) {
		base = strings.TrimRight("model-"+base, "-")
	}
	id := base
	for n := 2; taken(id); n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}

func (s *Store) fileExists(id string) bool {
	for _, ext := range []string{".json", ".png"} {
		if _, err := s.models.Lstat(id + ext); err == nil {
			return true
		}
	}
	return false
}

// SaveModel creates the model when its ID is empty and updates it otherwise,
// together with the units of that model.
func (s *Store) SaveModel(ctx context.Context, m sheet.Model) (sheet.Model, error) {
	t, err := m.Type()
	if err != nil {
		return m, invalid("%v", err)
	}
	m.Name = t.Name
	err = s.InTx(ctx, true, func(s *Store) error {
		types, err := s.Types()
		if err != nil {
			return err
		}
		if x, ok := sheet.FindName(types, m.Name); ok && (x.ID != t.ID || m.ID == "") {
			return invalid("there is already a model called %s", x.Name)
		}
		if m.ID == "" {
			m.ID = newID(m.Name, s.fileExists)
			return s.writeModel(m)
		}
		if _, ok := sheet.Find(types, t.ID); !ok {
			return ErrNotFound
		}
		units, err := s.Units(ctx)
		if err != nil {
			return err
		}
		for _, u := range units {
			if u.Type != t.ID || u.Capacity == m.Capacity {
				continue
			}
			u.Capacity = m.Capacity
			if _, err := s.SaveUnit(ctx, u); err != nil {
				return invalid("storage unit %s is of this model: %v", u.Label, plain(err))
			}
		}
		return s.writeModel(m) // last, so that a refusal above changes nothing
	})
	return m, err
}

func (s *Store) DeleteModel(ctx context.Context, id string) error {
	return s.InTx(ctx, true, func(s *Store) error {
		if !modelRE.MatchString(id) || !s.fileExists(id) {
			return ErrNotFound
		}
		units, err := s.Units(ctx)
		if err != nil {
			return err
		}
		for _, u := range units {
			if u.Type == sheet.OwnPrefix+id {
				return invalid("storage unit %s is of this model. Give it another model first", u.Label)
			}
		}
		return errors.Join(remove(s.models, id+".json"), remove(s.models, id+".png"))
	})
}

// SetPicture stores the picture of a model; nil removes it.
func (s *Store) SetPicture(ctx context.Context, id string, png []byte) error {
	return s.InTx(ctx, true, func(s *Store) error {
		if _, err := s.model(id); err != nil {
			return err
		}
		if png == nil {
			return remove(s.models, id+".png")
		}
		return writeFile(s.models, id+".png", png)
	})
}

func (s *Store) Picture(id string) ([]byte, error) {
	if !modelRE.MatchString(id) {
		return nil, ErrNotFound
	}
	b, err := s.models.ReadFile(id + ".png")
	if errors.Is(err, fs.ErrNotExist) {
		err = ErrNotFound
	}
	return b, err
}

// modelsToFiles empties the table that held the models at first.
func (s *Store) modelsToFiles(ctx context.Context) error {
	var n int
	if err := s.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table' AND name = 'models'`).Scan(&n); err != nil || n == 0 {
		return err
	}
	rows, err := s.q.QueryContext(ctx, `SELECT id, name, capacity, w, h, cols, pages, overview, color, picture FROM models ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type old struct {
		id      int64
		model   sheet.Model
		picture []byte
	}
	var all []old
	for rows.Next() {
		var o old
		m := &o.model
		if err := rows.Scan(&o.id, &m.Name, &m.Capacity, &m.W, &m.H, &m.Cols, &m.Pages, &m.Overview, &m.Color, &o.picture); err != nil {
			return err
		}
		all = append(all, o)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	// Files of an earlier try that was cut short are written again, so only the
	// names given here count as taken.
	given := map[string]bool{}
	for _, o := range all {
		o.model.ID = newID(o.model.Name, func(id string) bool { return given[id] })
		given[o.model.ID] = true
		if err := s.writeModel(o.model); err != nil {
			return err
		}
		if o.picture != nil {
			if err := writeFile(s.models, o.model.ID+".png", o.picture); err != nil {
				return err
			}
		}
		// The mark keeps a model called "2" apart from the model with ID 2.
		if _, err := s.q.ExecContext(ctx, `UPDATE units SET type = '*' || ? WHERE type = 'own-' || ?`, o.model.TypeID(), o.id); err != nil {
			return err
		}
	}
	_, err = s.q.ExecContext(ctx, `UPDATE units SET type = substr(type, 2) WHERE type LIKE '*own-%'; DROP TABLE models`)
	return err
}

// Backup writes the whole catalog to a new ZIP file at path. Unpacked, it is a
// folder called name that can be opened as it is.
func (s *Store) Backup(ctx context.Context, path, name string) (err error) {
	tmp, err := os.MkdirTemp("", "discselector")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(tmp)) }()
	if _, err := s.q.ExecContext(ctx, `VACUUM INTO ?`, filepath.Join(tmp, DBFile)); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	z := zip.NewWriter(f)
	add := func(from fs.FS, file, to string) error {
		b, err := fs.ReadFile(from, file)
		if err != nil {
			return err
		}
		w, err := z.CreateHeader(&zip.FileHeader{Name: name + "/" + to, Method: zip.Deflate, Modified: time.Now()})
		if err == nil {
			_, err = w.Write(b)
		}
		return err
	}
	if err := add(os.DirFS(tmp), DBFile, DBFile); err != nil {
		return err
	}
	for _, d := range []struct {
		dir  string
		root *os.Root
		ext  []string
	}{{ModelDir, s.models, []string{".json", ".png"}}, {CoverDir, s.covers, []string{coverExt}}} {
		if _, err := z.Create(name + "/" + d.dir + "/"); err != nil {
			return err
		}
		entries, err := fs.ReadDir(d.root.FS(), ".")
		if err != nil {
			return err
		}
		for _, e := range entries {
			if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") || !slices.Contains(d.ext, filepath.Ext(e.Name())) {
				continue
			}
			if err := add(d.root.FS(), e.Name(), d.dir+"/"+e.Name()); err != nil {
				return err
			}
		}
	}
	return z.Close()
}
