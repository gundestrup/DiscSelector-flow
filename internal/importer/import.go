package importer

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/gundestrup/DiscSelector-flow/internal/sheet"
	"github.com/gundestrup/DiscSelector-flow/internal/store"
)

// idRE matches disc IDs such as A01, B100 or plain 7.
var idRE = regexp.MustCompile(`^(?i)([a-z]{0,2})[ -]?0*(\d{1,4})$`)

type Options struct {
	Mapping     map[string]int    `json:"mapping"`     // nil: use the guess
	DefaultType string            `json:"defaultType"` // "": pick from the highest slot
	Types       map[string]string `json:"types"`       // unit label -> type
	Names       map[string]string `json:"names"`       // unit label -> name
	Overwrite   bool              `json:"overwrite"`   // replace discs that differ
}

type UnitResult struct {
	Label    string `json:"label"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	New      bool   `json:"new"`
	Rows     int    `json:"rows"`
	Capacity int    `json:"capacity"`
}

type Result struct {
	Table
	Sample    [][]string   `json:"sample"`
	Units     []UnitResult `json:"units"`
	Added     int          `json:"added"`
	Updated   int          `json:"updated"`
	Unchanged int          `json:"unchanged"`
	Conflicts int          `json:"conflicts"` // differ from the catalog, left alone
	Problems  []string     `json:"problems"`
}

// OnTable is the unit type our own export gives a disc that lies on the table.
const OnTable = "On the table"

type record struct {
	label, unit, typ string
	disc             store.Disc
	line             int
}

func (r record) onTable() bool { return r.label == "" && r.typ == OnTable }

// key tells the units in a file apart: by label, or by name without one.
func (r record) key() string {
	if r.label == "" {
		return "\x00" + r.unit
	}
	return r.label
}

func (r record) loose() store.Disc { d := r.disc; d.Slot = 0; return d }

var dashes = regexp.MustCompile(`^-+$`) // Discware's "no category chosen"

func records(t Table, m map[string]int, res *Result) []record {
	var out []record
	next := map[string]int{}
	for i, row := range t.Rows {
		get := func(f string) string {
			c, ok := m[f]
			if !ok || c < 0 || c >= len(row) {
				return ""
			}
			v := strings.TrimSpace(row[c])
			if (f == "category" || f == "subcategory") && dashes.MatchString(v) {
				return ""
			}
			return v
		}
		r := record{unit: get("unit"), typ: get("type"), line: i + 1, disc: store.Disc{
			Artist: get("artist"), Title: get("title"), Category: get("category"),
			Subcategory: get("subcategory"), Notes: get("notes"),
		}}
		if r.disc.Artist == "" && r.disc.Title == "" {
			continue // an empty slot
		}
		id := get("id")
		if id != "" {
			p := idRE.FindStringSubmatch(id)
			if p == nil {
				res.Problems = append(res.Problems, fmt.Sprintf("Row %d: cannot read disc ID %q", r.line, id))
				continue
			}
			r.label = strings.ToUpper(p[1])
			r.disc.Slot, _ = strconv.Atoi(p[2])
		}
		key := r.label + "\x00" + r.unit
		if id == "" {
			r.disc.Slot = next[key] + 1
		}
		next[key] = max(next[key], r.disc.Slot)
		out = append(out, r)
	}
	return out
}

// keepUntold gives d what old has in the columns that are not in the file: a
// list of titles alone must not wipe the categories and the notes.
func keepUntold(d, old store.Disc, mapping map[string]int) store.Disc {
	for name, f := range map[string]struct {
		to   *string
		from string
	}{
		"artist":      {&d.Artist, old.Artist},
		"title":       {&d.Title, old.Title},
		"category":    {&d.Category, old.Category},
		"subcategory": {&d.Subcategory, old.Subcategory},
		"notes":       {&d.Notes, old.Notes},
	} {
		if c, ok := mapping[name]; !ok || c < 0 {
			*f.to = f.from
		}
	}
	return d
}

func freeLabel(units []store.Unit, taken map[string]bool) (string, error) {
	used := map[string]bool{}
	for _, u := range units {
		used[u.Label] = true
	}
	for i := range 27 * 26 {
		l := string(rune('A' + i%26))
		if i >= 26 {
			l = string(rune('A'+i/26-1)) + l
		}
		if !used[l] && !taken[l] {
			return l, nil
		}
	}
	return "", errors.New("all unit labels are in use")
}

// Run imports t. With commit false nothing is stored, but the result is exactly
// what a real import would report.
func Run(ctx context.Context, st *store.Store, t Table, o Options, commit bool) (Result, error) {
	res := Result{Table: t, Problems: []string{}, Units: []UnitResult{}, Sample: t.Rows[:min(len(t.Rows), 6)]}
	if o.Mapping != nil {
		res.Mapping = o.Mapping
	}
	recs := records(t, res.Mapping, &res)
	top, labels := 0, map[string]bool{}
	highest := map[string]int{} // slot of each unit in the file
	for _, r := range recs {
		if r.onTable() {
			continue
		}
		top = max(top, r.disc.Slot)
		labels[r.label] = true
		highest[r.key()] = max(highest[r.key()], r.disc.Slot)
	}
	types, err := st.Types()
	if err != nil {
		return res, err
	}
	def, ok := sheet.Find(types, o.DefaultType)
	if !ok {
		def = sheet.TypeForSlots(top)
	}

	err = st.InTx(ctx, commit, func(tx *store.Store) error {
		table, err := tx.Table(ctx)
		if err != nil {
			return err
		}
		type target struct {
			unit  store.Unit
			discs map[int]store.Disc
			seen  map[int]bool
			at    int
		}
		targets := map[string]*target{}
		for _, r := range recs {
			if r.onTable() {
				i := slices.IndexFunc(table, func(l store.Loose) bool { l.Info = ""; return l.Disc == r.loose() && l.From == r.unit })
				if i >= 0 {
					table = slices.Delete(table, i, i+1) // a second copy is a disc of its own
					res.Unchanged++
					continue
				}
				if err := tx.AddLoose(ctx, r.loose(), r.unit); err != nil {
					return fmt.Errorf("row %d: %w", r.line, err)
				}
				res.Added++
				continue
			}
			key := r.key()
			tg := targets[key]
			if tg == nil {
				units, err := tx.Units(ctx)
				if err != nil {
					return err
				}
				i := slices.IndexFunc(units, func(u store.Unit) bool {
					if r.label != "" {
						return u.Label == r.label
					}
					return r.unit != "" && strings.EqualFold(u.Name, r.unit)
				})
				tg = &target{seen: map[int]bool{}, discs: map[int]store.Disc{}, at: len(res.Units)}
				if i >= 0 {
					tg.unit = units[i]
					old, err := tx.Discs(ctx, tg.unit.ID)
					if err != nil {
						return err
					}
					for _, d := range old {
						tg.discs[d.Slot] = d
					}
				} else {
					label := r.label
					if label == "" {
						if label, err = freeLabel(units, labels); err != nil {
							return err
						}
					}
					typ := def
					if x, ok := sheet.FindName(types, r.typ); ok {
						typ = x
					}
					if x, ok := sheet.Find(types, o.Types[label]); ok {
						typ = x
					}
					name := r.unit
					if n := strings.TrimSpace(o.Names[label]); n != "" {
						name = n
					}
					if name == "" {
						name = "Unit " + label
					}
					if typ.ID == sheet.CustomType { // as large as it has to be
						typ.Capacity = min(max(typ.Capacity, highest[key]), 1000)
					}
					tg.unit, err = tx.SaveUnit(ctx, store.Unit{Label: label, Name: name, Type: typ.ID, Capacity: typ.Capacity})
					if err != nil {
						return err
					}
				}
				u := tg.unit
				res.Units = append(res.Units, UnitResult{Label: u.Label, Name: u.Name, Type: u.Type, New: i < 0, Capacity: u.Capacity})
				targets[key] = tg
			}
			res.Units[tg.at].Rows++
			d := r.disc
			id := fmt.Sprintf("%s%02d", tg.unit.Label, d.Slot)
			old, exists := tg.discs[d.Slot]
			switch {
			case tg.seen[d.Slot]:
				res.Problems = append(res.Problems, fmt.Sprintf("Row %d: %s appears more than once, kept the first", r.line, id))
				continue
			case d.Slot < 1 || d.Slot > tg.unit.Capacity:
				res.Problems = append(res.Problems, fmt.Sprintf("Row %d: %s does not fit, unit %s holds %d discs", r.line, id, tg.unit.Label, tg.unit.Capacity))
				continue
			}
			tg.seen[d.Slot] = true
			if exists {
				d.Info = old.Info
				d = keepUntold(d, old, res.Mapping)
			}
			switch {
			case exists && old == d:
				res.Unchanged++
				continue
			case exists && !o.Overwrite:
				res.Conflicts++
				continue
			case exists:
				res.Updated++
			default:
				res.Added++
			}
			if err := tx.PutDisc(ctx, tg.unit.ID, d); err != nil {
				return fmt.Errorf("row %d: %w", r.line, err)
			}
			if old.Info != "" && (old.Title != d.Title || old.Artist != d.Artist) { // another disc now
				if _, err := tx.LinkInfo(ctx, "", []store.DiscRef{{UnitID: tg.unit.ID, Slot: d.Slot, Title: d.Title}}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return res, err
}
