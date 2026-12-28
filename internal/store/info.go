package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"regexp"
	"strings"
	"time"
)

// Info is what TMDB or Discogs knows about a title. Several discs can share
// one: a series on six discs, or two copies of a film.
type Info struct {
	Key      string   `json:"key"` // movie-603, tv-1399, master-96559 or release-249504
	Title    string   `json:"title"`
	Original string   `json:"original,omitempty"` // title, when that is another one
	By       string   `json:"by,omitempty"`       // director, creator or artist
	Year     int      `json:"year,omitempty"`
	Genres   []string `json:"genres,omitempty"`
	About    string   `json:"about,omitempty"`
	Cast     []Person `json:"cast,omitempty"`
	Tracks   []Track  `json:"tracks,omitempty"`
	Minutes  int      `json:"minutes,omitempty"` // of a film, or one episode
	Seasons  int      `json:"seasons,omitempty"`
	Episodes int      `json:"episodes,omitempty"`
	Studio   string   `json:"studio,omitempty"` // or record label
	Country  string   `json:"country,omitempty"`
	Format   string   `json:"format,omitempty"`
	Rating   float64  `json:"rating,omitempty"` // 0 to 10
	URL      string   `json:"url"`              // the page at the source

	Cover   bool  `json:"cover"`
	Fetched int64 `json:"fetched"` // Unix time, 0 when only the key is left
}

type Person struct {
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
}

type Track struct {
	Position string `json:"position,omitempty"`
	Title    string `json:"title"`
	Length   string `json:"length,omitempty"`
}

// DiscRef points at a disc in a unit, or on the table when Loose is set. With
// the title nothing happens to another disc that took its place meanwhile.
type DiscRef struct {
	UnitID int64  `json:"unitId"`
	Slot   int    `json:"slot"`
	Loose  int64  `json:"loose"`
	Title  string `json:"title"`
}

const (
	coverExt = ".jpg" // whatever it is inside; browsers look at the content
	// TMDB allows its data to be kept for six months. After that only the key
	// stays, and the user can fetch it again.
	keepInfo = 180 * 24 * time.Hour
)

var infoKeyRE = regexp.MustCompile(`^(movie|tv|master|release)-[0-9]{1,12}$`)

func ValidInfoKey(key string) bool { return infoKeyRE.MatchString(key) }

// SaveInfo stores i, and its cover if there is one.
func (s *Store) SaveInfo(ctx context.Context, i Info, cover []byte) error {
	if !ValidInfoKey(i.Key) {
		return invalid("bad key %q", i.Key)
	}
	var err error
	if len(cover) > 0 {
		err = writeFile(s.covers, i.Key+coverExt, cover)
	} else {
		err = remove(s.covers, i.Key+coverExt)
	}
	if err != nil {
		return err
	}
	i.Fetched = time.Now().Unix()
	b, err := json.Marshal(i)
	if err != nil {
		return err
	}
	_, err = s.q.ExecContext(ctx, `INSERT INTO infos (key, fetched, data) VALUES (?,?,?) ON CONFLICT (key) DO UPDATE SET fetched = excluded.fetched, data = excluded.data`, i.Key, i.Fetched, string(b))
	return err
}

// Infos returns everything that is known, by key. What is linked but too old
// to keep is in it with Fetched 0.
func (s *Store) Infos(ctx context.Context) (map[string]Info, error) {
	entries, err := fs.ReadDir(s.covers.FS(), ".")
	if err != nil {
		return nil, err
	}
	covers := map[string]bool{}
	for _, e := range entries {
		covers[strings.TrimSuffix(e.Name(), coverExt)] = true
	}
	rows, err := s.q.QueryContext(ctx, `SELECT key, fetched, data FROM infos`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Info{}
	for rows.Next() {
		var key, data string
		var i Info
		if err := rows.Scan(&key, &i.Fetched, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &i); err != nil {
			return nil, err
		}
		i.Key, i.Cover = key, covers[key]
		out[key] = i
	}
	return out, rows.Err()
}

// Info returns what is known about one title.
func (s *Store) Info(ctx context.Context, key string) (Info, error) {
	var i Info
	var data string
	err := s.q.QueryRowContext(ctx, `SELECT fetched, data FROM infos WHERE key = ?`, key).Scan(&i.Fetched, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return i, ErrNotFound
	}
	if err != nil {
		return i, err
	}
	if err := json.Unmarshal([]byte(data), &i); err != nil {
		return i, err
	}
	_, err = s.covers.Stat(key + coverExt)
	i.Key, i.Cover = key, err == nil
	return i, nil
}

// Cover returns the picture of a title.
func (s *Store) Cover(key string) ([]byte, error) {
	if !ValidInfoKey(key) {
		return nil, ErrNotFound
	}
	b, err := s.covers.ReadFile(key + coverExt)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	return b, err
}

// LinkInfo says that discs are the title with that key, which must have been
// saved. An empty key takes the link away. It returns how many it changed.
func (s *Store) LinkInfo(ctx context.Context, key string, discs []DiscRef) (int, error) {
	n := 0
	err := s.InTx(ctx, true, func(t *Store) error {
		if key != "" {
			var known bool
			if err := t.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM infos WHERE key = ?`, key).Scan(&known); err != nil {
				return err
			}
			if !known {
				return ErrNotFound
			}
		}
		for _, d := range discs {
			query, args := `UPDATE discs SET info = ? WHERE unit_id = ? AND slot = ? AND title = ?`, []any{key, d.UnitID, d.Slot, d.Title}
			if d.Loose != 0 {
				query, args = `UPDATE loose SET info = ? WHERE id = ? AND title = ?`, []any{key, d.Loose, d.Title}
			}
			res, err := t.q.ExecContext(ctx, query, args...)
			if err != nil {
				return err
			}
			changed, err := res.RowsAffected()
			if err != nil {
				return err
			}
			n += int(changed)
		}
		return t.dropUnused(ctx)
	})
	return n, err
}

// ForgetInfo removes all that came from one source: its kinds are the first
// parts of the keys.
func (s *Store) ForgetInfo(ctx context.Context, kinds ...string) error {
	return s.InTx(ctx, true, func(t *Store) error {
		for _, kind := range kinds {
			for _, table := range []string{"discs", "loose"} {
				if _, err := t.q.ExecContext(ctx, `UPDATE `+table+` SET info = '' WHERE info LIKE ? || '-%'`, kind); err != nil {
					return err
				}
			}
		}
		return t.dropUnused(ctx)
	})
}

// cleanInfo runs when a catalog is opened. It removes what is too old to keep,
// and what no disc uses any more.
func (s *Store) cleanInfo(ctx context.Context, now time.Time) error {
	return s.InTx(ctx, true, func(t *Store) error {
		if _, err := t.q.ExecContext(ctx, `UPDATE infos SET fetched = 0, data = '{}' WHERE fetched > 0 AND fetched < ?`, now.Add(-keepInfo).Unix()); err != nil {
			return err
		}
		return t.dropUnused(ctx)
	})
}

func (s *Store) dropUnused(ctx context.Context) error {
	if _, err := s.q.ExecContext(ctx, `DELETE FROM infos WHERE key NOT IN (SELECT info FROM discs UNION SELECT info FROM loose)`); err != nil {
		return err
	}
	rows, err := s.q.QueryContext(ctx, `SELECT key FROM infos WHERE fetched > 0`)
	if err != nil {
		return err
	}
	defer rows.Close()
	used := map[string]bool{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return err
		}
		used[key] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	entries, err := fs.ReadDir(s.covers.FS(), ".")
	if err != nil {
		return err
	}
	for _, e := range entries { // only files that are ours by name
		key, ok := strings.CutSuffix(e.Name(), coverExt)
		if ok && ValidInfoKey(key) && !used[key] {
			if err := remove(s.covers, e.Name()); err != nil {
				return err
			}
		}
	}
	return nil
}
