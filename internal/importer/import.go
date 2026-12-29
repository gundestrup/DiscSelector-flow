package importer

import (
	"cmp"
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
	types, err := st.Types()
	if err != nil {
		return res, err
	}
	err = st.InTx(ctx, commit, func(tx *store.Store) error {
		table, err := tx.Table(ctx)
		if err != nil {
			return err
		}
		in := &importing{tx: tx, o: o, res: &res, types: types, table: table, targets: map[string]*target{}}
		in.survey(recs)
		for _, r := range recs {
			if err := in.add(ctx, r); err != nil {
				return err
			}
		}
		return nil
	})
	return res, err
}

// importing is an import on its way.
type importing struct {
	tx      *store.Store
	o       Options
	res     *Result
	types   []sheet.Type
	def     sheet.Type         // for a unit that does not say what it is
	labels  map[string]bool    // in the file
	highest map[string]int     // slot of each unit in the file
	table   []store.Loose      // discs on the table that no row was matched with yet
	targets map[string]*target // by the key of a record
}

// target is a unit that discs are imported to.
type target struct {
	unit  store.Unit
	discs map[int]store.Disc // that were there before
	seen  map[int]bool       // slots the file has used
	at    int                // in Result.Units
}

// survey looks at the whole file for what the new units need.
func (in *importing) survey(recs []record) {
	top := 0
	in.labels, in.highest = map[string]bool{}, map[string]int{}
	for _, r := range recs {
		if r.onTable() {
			continue
		}
		top = max(top, r.disc.Slot)
		in.labels[r.label] = true
		in.highest[r.key()] = max(in.highest[r.key()], r.disc.Slot)
	}
	def, ok := sheet.Find(in.types, in.o.DefaultType)
	if !ok {
		def = sheet.TypeForSlots(top)
	}
	in.def = def
}

func (in *importing) add(ctx context.Context, r record) error {
	if r.onTable() {
		return in.layOnTable(ctx, r)
	}
	tg, err := in.target(ctx, r)
	if err != nil {
		return err
	}
	in.res.Units[tg.at].Rows++
	if !in.takeSlot(tg, r) {
		return nil
	}
	return in.put(ctx, tg, r)
}

func (in *importing) layOnTable(ctx context.Context, r record) error {
	i := slices.IndexFunc(in.table, func(l store.Loose) bool { l.Info = ""; return l.Disc == r.loose() && l.From == r.unit })
	if i >= 0 {
		in.table = slices.Delete(in.table, i, i+1) // a second copy is a disc of its own
		in.res.Unchanged++
		return nil
	}
	if err := in.tx.AddLoose(ctx, r.loose(), r.unit); err != nil {
		return fmt.Errorf("row %d: %w", r.line, err)
	}
	in.res.Added++
	return nil
}

// target finds the unit of r, or makes it.
func (in *importing) target(ctx context.Context, r record) (*target, error) {
	if tg := in.targets[r.key()]; tg != nil {
		return tg, nil
	}
	units, err := in.tx.Units(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(units, func(u store.Unit) bool {
		if r.label != "" {
			return u.Label == r.label
		}
		return r.unit != "" && strings.EqualFold(u.Name, r.unit)
	})
	tg := &target{seen: map[int]bool{}, discs: map[int]store.Disc{}, at: len(in.res.Units)}
	if i >= 0 {
		tg.unit = units[i]
		old, err := in.tx.Discs(ctx, tg.unit.ID)
		if err != nil {
			return nil, err
		}
		for _, d := range old {
			tg.discs[d.Slot] = d
		}
	} else if tg.unit, err = in.newUnit(ctx, r, units); err != nil {
		return nil, err
	}
	u := tg.unit
	in.res.Units = append(in.res.Units, UnitResult{Label: u.Label, Name: u.Name, Type: u.Type, New: i < 0, Capacity: u.Capacity})
	in.targets[r.key()] = tg
	return tg, nil
}

// newUnit makes the unit of r: as the user chose, or else as the file says.
func (in *importing) newUnit(ctx context.Context, r record, units []store.Unit) (store.Unit, error) {
	label := r.label
	if label == "" {
		var err error
		if label, err = freeLabel(units, in.labels); err != nil {
			return store.Unit{}, err
		}
	}
	typ := in.def
	if x, ok := sheet.FindName(in.types, r.typ); ok {
		typ = x
	}
	if x, ok := sheet.Find(in.types, in.o.Types[label]); ok {
		typ = x
	}
	name := cmp.Or(strings.TrimSpace(in.o.Names[label]), r.unit, "Unit "+label)
	if typ.ID == sheet.CustomType { // as large as it has to be
		typ.Capacity = min(max(typ.Capacity, in.highest[r.key()]), 1000)
	}
	return in.tx.SaveUnit(ctx, store.Unit{Label: label, Name: name, Type: typ.ID, Capacity: typ.Capacity})
}

// takeSlot reports whether r can have its slot, and tells the user if not.
func (in *importing) takeSlot(tg *target, r record) bool {
	slot := r.disc.Slot
	id := fmt.Sprintf("%s%02d", tg.unit.Label, slot)
	switch {
	case tg.seen[slot]:
		in.res.Problems = append(in.res.Problems, fmt.Sprintf("Row %d: %s appears more than once, kept the first", r.line, id))
		return false
	case slot < 1 || slot > tg.unit.Capacity:
		in.res.Problems = append(in.res.Problems, fmt.Sprintf("Row %d: %s does not fit, unit %s holds %d discs", r.line, id, tg.unit.Label, tg.unit.Capacity))
		return false
	}
	tg.seen[slot] = true
	return true
}

// put stores the disc of r, unless the same or another one is to stay.
func (in *importing) put(ctx context.Context, tg *target, r record) error {
	d := r.disc
	old, exists := tg.discs[d.Slot]
	if exists {
		d.Info = old.Info
		d = keepUntold(d, old, in.res.Mapping)
	}
	switch {
	case exists && old == d:
		in.res.Unchanged++
		return nil
	case exists && !in.o.Overwrite:
		in.res.Conflicts++
		return nil
	case exists:
		in.res.Updated++
	default:
		in.res.Added++
	}
	if err := in.tx.PutDisc(ctx, tg.unit.ID, d); err != nil {
		return fmt.Errorf("row %d: %w", r.line, err)
	}
	if old.Info == "" || (old.Title == d.Title && old.Artist == d.Artist) {
		return nil
	}
	// It is another disc now.
	_, err := in.tx.LinkInfo(ctx, "", []store.DiscRef{{UnitID: tg.unit.ID, Slot: d.Slot, Title: d.Title}})
	return err
}
