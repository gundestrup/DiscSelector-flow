// Package store keeps a disc catalog. A catalog is a folder with the discs in
// one SQLite file and the user's own models as small files in a subfolder, so
// that it can be copied, moved and put on another computer as it is.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure Go driver, so the app cross-compiles without cgo
)

var (
	ErrNotFound = errors.New("not found")
	// ErrInvalid marks problems the user can fix.
	ErrInvalid = errors.New("invalid")
)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// Unit is one physical storage unit. Label is the letter written on its discs.
type Unit struct {
	ID       int64  `json:"id"`
	Label    string `json:"label"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Capacity int    `json:"capacity"`
	Count    int    `json:"count"`
}

type Disc struct {
	Slot        int    `json:"slot"`
	Artist      string `json:"artist"`
	Title       string `json:"title"`
	Category    string `json:"category"`
	Subcategory string `json:"subcategory"`
	Notes       string `json:"notes"`
	Info        string `json:"info"` // key of what a source knows about it; set with LinkInfo only
}

// Hit is a disc together with where it is stored.
type Hit struct {
	Disc
	UnitID    int64  `json:"unitId"`
	UnitLabel string `json:"unitLabel"`
	UnitName  string `json:"unitName"`
}

// querier is satisfied by both *sql.DB and *sql.Tx.
type querier interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type Store struct {
	dir    string
	db     *sql.DB
	q      querier
	models *os.Root // file access cannot leave these folders
	covers *os.Root
}

const schema = `
CREATE TABLE IF NOT EXISTS units (
  id INTEGER PRIMARY KEY,
  label TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  type TEXT NOT NULL,
  capacity INTEGER NOT NULL CHECK (capacity > 0)
);
CREATE TABLE IF NOT EXISTS discs (
  id INTEGER PRIMARY KEY,
  unit_id INTEGER NOT NULL REFERENCES units(id) ON DELETE CASCADE,
  slot INTEGER NOT NULL,
  artist TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL DEFAULT '',
  category TEXT NOT NULL DEFAULT '',
  subcategory TEXT NOT NULL DEFAULT '',
  notes TEXT NOT NULL DEFAULT '',
  info TEXT NOT NULL DEFAULT '',
  UNIQUE (unit_id, slot)
);
CREATE TABLE IF NOT EXISTS loose (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  origin TEXT NOT NULL DEFAULT '',
  artist TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL DEFAULT '',
  category TEXT NOT NULL DEFAULT '',
  subcategory TEXT NOT NULL DEFAULT '',
  notes TEXT NOT NULL DEFAULT '',
  info TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS infos (key TEXT PRIMARY KEY, fetched INTEGER NOT NULL, data TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS categories (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL UNIQUE COLLATE NOCASE,
  same_as INTEGER REFERENCES categories(id)
);
CREATE TABLE IF NOT EXISTS subcategories (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  category_id INTEGER NOT NULL REFERENCES categories(id) ON DELETE CASCADE,
  name TEXT NOT NULL COLLATE NOCASE,
  UNIQUE (category_id, name)
);`

// What a catalog folder contains.
const (
	DBFile   = "discs.db"
	ModelDir = "models"
	CoverDir = "covers"
)

const (
	appID   = 0x44534C54 // marks the database as ours
	version = 4          // of the tables
)

// Exists reports whether folder holds a catalog.
func Exists(folder string) bool {
	fi, err := os.Stat(filepath.Join(folder, DBFile))
	return err == nil && fi.Mode().IsRegular()
}

// Create makes a catalog in folder, which must be new or empty.
func Create(folder string) (*Store, error) {
	if Exists(folder) {
		return nil, invalid("there is already a catalog in %s. Open that one, or choose another name", folder)
	}
	entries, err := os.ReadDir(folder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, invalid("%s cannot be used: %v", folder, err)
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") { // such as .DS_Store
			return nil, invalid("%s is not empty. Choose another name or place", folder)
		}
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, invalid("the folder cannot be made: %v", err)
	}
	return openIn(folder, "rwc")
}

// Open opens the catalog in folder.
func Open(folder string) (*Store, error) {
	if !Exists(folder) {
		return nil, invalid("there is no catalog in %s. A catalog is a folder with the file %s", folder, DBFile)
	}
	return openIn(folder, "rw")
}

func openIn(folder, mode string) (*Store, error) {
	path := filepath.ToSlash(filepath.Join(folder, DBFile))
	if !strings.HasPrefix(path, "/") {
		path = "/" + path // C:/x becomes /C:/x
	}
	db, err := sql.Open("sqlite", "file://"+(&url.URL{Path: path}).EscapedPath()+"?mode="+mode+"&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{dir: folder, db: db, q: db}
	if err := s.prepare(context.Background()); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) prepare(ctx context.Context) error {
	if err := s.identify(ctx); err != nil {
		return err
	}
	// Not WAL: it keeps recent changes in a second file, which gets lost when the
	// folder is synchronised or copied, and it does not work on network drives.
	if _, err := s.db.ExecContext(ctx, `PRAGMA journal_mode = DELETE`); err != nil {
		return invalid("the catalog in %s cannot be changed: %v", s.dir, err)
	}
	for name, root := range map[string]**os.Root{ModelDir: &s.models, CoverDir: &s.covers} {
		dir := filepath.Join(s.dir, name)
		err := os.MkdirAll(dir, 0o700)
		if err == nil {
			*root, err = os.OpenRoot(dir)
		}
		if err != nil {
			return invalid("the folder %s cannot be used: %v", dir, err)
		}
	}
	err := s.upgrade(ctx)
	if err == nil {
		err = s.cleanInfo(ctx, time.Now())
	}
	if err != nil {
		return invalid("the catalog in %s cannot be changed: %v", s.dir, plain(err))
	}
	return nil
}

// identify refuses files that are not ours before anything is written to them.
func (s *Store) identify(ctx context.Context) error {
	var id, v, all, ours int
	err := s.db.QueryRowContext(ctx, `SELECT (SELECT application_id FROM pragma_application_id), (SELECT user_version FROM pragma_user_version),
  (SELECT COUNT(*) FROM sqlite_schema), (SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table' AND name IN ('units', 'discs', 'settings'))`).Scan(&id, &v, &all, &ours)
	early := id == 0 && v < version && ours == 3 // from before catalogs had a mark
	switch file := filepath.Join(s.dir, DBFile); {
	case err != nil:
		return invalid("%s cannot be read: %v", file, err)
	case id != appID && !early && all > 0:
		return invalid("%s is not a DiscSelector catalog", file)
	case v > version:
		return invalid("the catalog in %s was made with a newer version of DiscSelector. Use that version, or a later one", s.dir)
	}
	return nil
}

// upgrade makes the tables and does what may happen only once to a catalog.
func (s *Store) upgrade(ctx context.Context) error {
	return s.InTx(ctx, true, func(tx *Store) error {
		if _, err := tx.q.ExecContext(ctx, schema); err != nil {
			return err
		}
		var v int
		if err := tx.q.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&v); err != nil || v >= version {
			return err
		}
		if v < 2 {
			if err := tx.RestoreCategories(ctx, true); err != nil {
				return err
			}
		}
		if err := tx.modelsToFiles(ctx); err != nil {
			return err
		}
		for _, table := range []string{"discs", "loose"} { // older ones have no column info
			var has bool
			if err := tx.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = 'info'`, table).Scan(&has); err != nil {
				return err
			}
			if has {
				continue
			}
			if _, err := tx.q.ExecContext(ctx, `ALTER TABLE `+table+` ADD COLUMN info TEXT NOT NULL DEFAULT ''`); err != nil {
				return err
			}
		}
		_, err := tx.q.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d; PRAGMA application_id = %d`, version, appID))
		return err
	})
}

// Folder is where the catalog is.
func (s *Store) Folder() string { return s.dir }

func (s *Store) Close() error {
	err := s.db.Close()
	for _, root := range []*os.Root{s.models, s.covers} {
		if root != nil {
			err = errors.Join(err, root.Close())
		}
	}
	return err
}

// InTx runs fn atomically. With commit false everything fn did is discarded,
// which is how an import is previewed. Inside another InTx, fn simply joins it
// and the outer one decides.
func (s *Store) InTx(ctx context.Context, commit bool, fn func(*Store) error) error {
	if _, nested := s.q.(*sql.Tx); nested {
		return fn(s)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // does nothing after a commit
	in := *s
	in.q = tx
	if err := fn(&in); err != nil {
		return err
	}
	if !commit {
		return nil
	}
	return tx.Commit()
}

const unitCols = `SELECT u.id, u.label, u.name, u.type, u.capacity,
  (SELECT COUNT(*) FROM discs d WHERE d.unit_id = u.id) FROM units u `

func scanUnit(row interface{ Scan(...any) error }) (Unit, error) {
	var u Unit
	err := row.Scan(&u.ID, &u.Label, &u.Name, &u.Type, &u.Capacity, &u.Count)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return u, err
}

func (s *Store) Units(ctx context.Context) ([]Unit, error) {
	rows, err := s.q.QueryContext(ctx, unitCols+`ORDER BY length(u.label), u.label`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Unit{}
	for rows.Next() {
		u, err := scanUnit(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) Unit(ctx context.Context, id int64) (Unit, error) {
	return scanUnit(s.q.QueryRowContext(ctx, unitCols+`WHERE u.id = ?`, id))
}

var labelRE = regexp.MustCompile(`^[A-Z]{1,2}$`)

// SaveUnit creates the unit when ID is zero and updates it otherwise.
func (s *Store) SaveUnit(ctx context.Context, u Unit) (Unit, error) {
	u.Label = strings.ToUpper(strings.TrimSpace(u.Label))
	u.Name = strings.TrimSpace(u.Name)
	if !labelRE.MatchString(u.Label) {
		return u, invalid("the label must be one or two letters, A to ZZ")
	}
	if u.Name == "" {
		return u, invalid("give the storage unit a name")
	}
	if u.Capacity < 1 || u.Capacity > 1000 {
		return u, invalid("capacity must be between 1 and 1000")
	}
	var clash int
	if err := s.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM units WHERE label = ? AND id <> ?`, u.Label, u.ID).Scan(&clash); err != nil {
		return u, err
	}
	if clash > 0 {
		return u, invalid("label %s is already used by another unit", u.Label)
	}
	if u.ID == 0 {
		res, err := s.q.ExecContext(ctx, `INSERT INTO units (label, name, type, capacity) VALUES (?,?,?,?)`, u.Label, u.Name, u.Type, u.Capacity)
		if err != nil {
			return u, err
		}
		u.ID, err = res.LastInsertId()
		return u, err
	}
	var top int
	if err := s.q.QueryRowContext(ctx, `SELECT COALESCE(MAX(slot),0) FROM discs WHERE unit_id = ?`, u.ID).Scan(&top); err != nil {
		return u, err
	}
	if top > u.Capacity {
		return u, invalid("slot %d is in use, but that type only holds %d discs. Move the discs after slot %d first, or put them on the table", top, u.Capacity, u.Capacity)
	}
	res, err := s.q.ExecContext(ctx, `UPDATE units SET label=?, name=?, type=?, capacity=? WHERE id=?`, u.Label, u.Name, u.Type, u.Capacity, u.ID)
	return u, affected(res, err)
}

func affected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return ErrNotFound
}

func (s *Store) DeleteUnit(ctx context.Context, id int64) error {
	return affected(s.q.ExecContext(ctx, `DELETE FROM units WHERE id = ?`, id))
}

func (s *Store) Discs(ctx context.Context, unitID int64) ([]Disc, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT slot, `+discFields+` FROM discs WHERE unit_id = ? ORDER BY slot`, unitID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Disc{}
	for rows.Next() {
		var d Disc
		if err := rows.Scan(&d.Slot, &d.Artist, &d.Title, &d.Category, &d.Subcategory, &d.Notes, &d.Info); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) checkSlot(ctx context.Context, unitID int64, slot int) error {
	u, err := s.Unit(ctx, unitID)
	if err != nil {
		return err
	}
	if slot < 1 || slot > u.Capacity {
		return invalid("unit %s has slots 1 to %d", u.Label, u.Capacity)
	}
	return nil
}

func (d *Disc) clean() error {
	for _, f := range []*string{&d.Artist, &d.Title, &d.Category, &d.Subcategory, &d.Notes} {
		*f = strings.TrimSpace(*f)
	}
	if d.Artist == "" && d.Title == "" {
		return invalid("enter a title or an artist/author")
	}
	return nil
}

// PutDisc stores d in its slot, replacing whatever was there. The link to a
// source stays: the user corrects titles, and changes a wrong link separately.
func (s *Store) PutDisc(ctx context.Context, unitID int64, d Disc) error {
	if err := d.clean(); err != nil {
		return err
	}
	if err := s.checkSlot(ctx, unitID, d.Slot); err != nil {
		return err
	}
	_, err := s.q.ExecContext(ctx, `INSERT INTO discs (unit_id, slot, artist, title, category, subcategory, notes)
VALUES (?,?,?,?,?,?,?) ON CONFLICT (unit_id, slot) DO UPDATE SET artist=excluded.artist, title=excluded.title,
category=excluded.category, subcategory=excluded.subcategory, notes=excluded.notes`,
		unitID, d.Slot, d.Artist, d.Title, d.Category, d.Subcategory, d.Notes)
	return err
}

// AddDisc is PutDisc for an empty slot only.
func (s *Store) AddDisc(ctx context.Context, unitID int64, d Disc) error {
	return s.InTx(ctx, true, func(t *Store) error {
		if err := t.checkSlot(ctx, unitID, d.Slot); err != nil {
			return err
		}
		u, err := t.Unit(ctx, unitID)
		if err != nil {
			return err
		}
		used, err := t.usedSlots(ctx, unitID)
		if err != nil {
			return err
		}
		if _, err := emptySlots(u, used, d.Slot, 1); err != nil {
			return err
		}
		return t.PutDisc(ctx, unitID, d)
	})
}

func (s *Store) DeleteDisc(ctx context.Context, unitID int64, slot int) error {
	return affected(s.q.ExecContext(ctx, `DELETE FROM discs WHERE unit_id = ? AND slot = ?`, unitID, slot))
}

// All returns every disc in unit and slot order.
func (s *Store) All(ctx context.Context) ([]Hit, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT d.slot, d.artist, d.title, d.category, d.subcategory, d.notes, d.info, u.id, u.label, u.name
FROM discs d JOIN units u ON u.id = d.unit_id ORDER BY length(u.label), u.label, d.slot`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Hit{}
	for rows.Next() {
		var h Hit
		if err := rows.Scan(&h.Slot, &h.Artist, &h.Title, &h.Category, &h.Subcategory, &h.Notes, &h.Info, &h.UnitID, &h.UnitLabel, &h.UnitName); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// Setting returns "" when the key was never stored.
func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.q.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?,?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}
