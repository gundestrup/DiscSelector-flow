package store

import (
	"context"
	"slices"
	"strconv"
	"strings"
)

// Loose is a disc on "the table": taken out of its unit and not yet put in
// another. From is the ID it had, such as C05.
type Loose struct {
	ID int64 `json:"id"`
	Disc
	From string `json:"from"`
}

func discID(label string, slot int) string {
	n := strconv.Itoa(slot)
	if len(n) < 2 {
		n = "0" + n
	}
	return label + n
}

func discs(n int) string {
	if n == 1 {
		return "1 disc"
	}
	return strconv.Itoa(n) + " discs"
}

func slotsEmpty(n int) string {
	switch n {
	case 0:
		return "no empty slots"
	case 1:
		return "1 empty slot"
	}
	return strconv.Itoa(n) + " empty slots"
}

func (s *Store) usedSlots(ctx context.Context, unitID int64) (map[int]bool, error) {
	ds, err := s.Discs(ctx, unitID)
	used := make(map[int]bool, len(ds))
	for _, d := range ds {
		used[d.Slot] = true
	}
	return used, err
}

// picked checks a choice of slots: sorted, no doubles, and a disc in each.
func (s *Store) picked(ctx context.Context, unit Unit, slots []int) ([]int, error) {
	slots = slices.Compact(slices.Sorted(slices.Values(slots)))
	if len(slots) == 0 {
		return nil, invalid("choose at least one disc")
	}
	used, err := s.usedSlots(ctx, unit.ID)
	if err != nil {
		return nil, err
	}
	for _, n := range slots {
		if !used[n] {
			return nil, invalid("there is no disc in %s any more", discID(unit.Label, n))
		}
	}
	return slots, nil
}

// emptySlots picks n empty slots of u, starting at slot at. The first one must
// be at itself, unless at is 0: then any empty slot will do.
func emptySlots(u Unit, used map[int]bool, at, n int) ([]int, error) {
	if at < 0 || at > u.Capacity {
		return nil, invalid("unit %s has slots 1 to %d", u.Label, u.Capacity)
	}
	if used[at] {
		return nil, invalid("%s is not empty. Choose an empty slot, or make room first", discID(u.Label, at))
	}
	var free []int
	for i := max(at, 1); i <= u.Capacity; i++ {
		if !used[i] {
			free = append(free, i)
		}
	}
	if len(free) < n {
		where := "unit " + u.Label
		if at > 1 {
			where += " from " + discID(u.Label, at) + " on"
		}
		return nil, invalid("there is not enough room: %s has %s, and you are moving %s", where, slotsEmpty(len(free)), discs(n))
	}
	return free[:n], nil
}

// relocate moves discs of one unit to other slots, all at once, so that they
// may trade places among themselves on the way.
func (s *Store) relocate(ctx context.Context, fromUnit int64, from []int, toUnit int64, to []int) error {
	for i, slot := range from { // no real disc has a negative slot
		if _, err := s.q.ExecContext(ctx, `UPDATE discs SET slot = ? WHERE unit_id = ? AND slot = ?`, -i-1, fromUnit, slot); err != nil {
			return err
		}
	}
	for i, slot := range to {
		if _, err := s.q.ExecContext(ctx, `UPDATE discs SET unit_id = ?, slot = ? WHERE unit_id = ? AND slot = ?`, toUnit, slot, fromUnit, -i-1); err != nil {
			return err
		}
	}
	return nil
}

// Move puts the discs in the empty slots of toUnit from toSlot on, in order,
// and returns those slots. It never moves or replaces another disc. With toSlot
// 0 they go in the first empty slots. With commit false nothing changes.
func (s *Store) Move(ctx context.Context, fromUnit int64, slots []int, toUnit int64, toSlot int, commit bool) (to []int, err error) {
	err = s.InTx(ctx, commit, func(t *Store) error {
		src, err := t.Unit(ctx, fromUnit)
		if err != nil {
			return err
		}
		dst, err := t.Unit(ctx, toUnit)
		if err != nil {
			return err
		}
		if slots, err = t.picked(ctx, src, slots); err != nil {
			return err
		}
		used, err := t.usedSlots(ctx, toUnit)
		if err != nil {
			return err
		}
		if fromUnit == toUnit {
			for _, n := range slots {
				delete(used, n) // these are lifted out first
			}
		}
		if to, err = emptySlots(dst, used, toSlot, len(slots)); err != nil {
			return err
		}
		return t.relocate(ctx, fromUnit, slots, toUnit, to)
	})
	return to, err
}

// Space is the outcome of AddSpace: the empty slots and how many discs moved.
type Space struct {
	First int `json:"first"`
	Last  int `json:"last"`
	Moved int `json:"moved"`
}

// AddSpace makes n empty slots by shifting discs. To the right, the space starts
// at slot at and the discs from there on move to higher numbers. To the left, it
// ends at slot at and the discs up to there move to lower numbers. Empty slots
// on the way are used up, so no disc moves further than it must.
func (s *Store) AddSpace(ctx context.Context, unitID int64, at, n int, left, commit bool) (sp Space, err error) {
	err = s.InTx(ctx, commit, func(t *Store) error {
		if err := t.checkSlot(ctx, unitID, at); err != nil {
			return err
		}
		u, err := t.Unit(ctx, unitID)
		if err != nil {
			return err
		}
		if n < 1 || n > u.Capacity {
			return invalid("choose 1 to %d empty slots", u.Capacity)
		}
		used, err := t.usedSlots(ctx, unitID)
		if err != nil {
			return err
		}
		step, end := 1, u.Capacity
		if left {
			step, end = -1, 1
		}
		free := 0
		for i := at; i != end+step; i += step {
			if !used[i] {
				free++
			}
		}
		if free < n {
			side := "from " + discID(u.Label, at) + " on"
			if left {
				side = "up to " + discID(u.Label, at)
			}
			return invalid("there is not enough room: unit %s has %s %s. Try the other direction, or put some discs on the table", u.Label, slotsEmpty(free), side)
		}
		var from, to []int
		next := at + n*step // the nearest slot a disc may still use
		for i := at; i != end+step; i += step {
			if !used[i] {
				continue
			}
			if (next-i)*step <= 0 {
				break // this disc and all behind it can stay
			}
			from, to = append(from, i), append(to, next)
			next += step
		}
		sp = Space{First: min(at, at+(n-1)*step), Last: max(at, at+(n-1)*step), Moved: len(from)}
		return t.relocate(ctx, unitID, from, unitID, to)
	})
	return sp, err
}

const discFields = `artist, title, category, subcategory, notes, info`

// Table lists the discs on the table in the order they were put there.
func (s *Store) Table(ctx context.Context) ([]Loose, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT id, origin, `+discFields+` FROM loose ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Loose{}
	for rows.Next() {
		var l Loose
		if err := rows.Scan(&l.ID, &l.From, &l.Artist, &l.Title, &l.Category, &l.Subcategory, &l.Notes, &l.Info); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// TakeOut puts discs of a unit on the table, which leaves their slots empty.
func (s *Store) TakeOut(ctx context.Context, unitID int64, slots []int) error {
	return s.InTx(ctx, true, func(t *Store) error {
		u, err := t.Unit(ctx, unitID)
		if err != nil {
			return err
		}
		if slots, err = t.picked(ctx, u, slots); err != nil {
			return err
		}
		for _, n := range slots {
			if _, err := t.q.ExecContext(ctx, `INSERT INTO loose (origin, `+discFields+`) SELECT ?, `+discFields+` FROM discs WHERE unit_id = ? AND slot = ?`, discID(u.Label, n), unitID, n); err != nil {
				return err
			}
			if err := t.DeleteDisc(ctx, unitID, n); err != nil {
				return err
			}
		}
		return nil
	})
}

// PutIn takes a disc from the table and puts it in an empty slot.
func (s *Store) PutIn(ctx context.Context, looseID, unitID int64, slot int) error {
	return s.InTx(ctx, true, func(t *Store) error {
		if err := t.checkSlot(ctx, unitID, slot); err != nil {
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
		if _, err := emptySlots(u, used, slot, 1); err != nil {
			return err
		}
		if err := affected(t.q.ExecContext(ctx, `INSERT INTO discs (unit_id, slot, `+discFields+`) SELECT ?, ?, `+discFields+` FROM loose WHERE id = ?`, unitID, slot, looseID)); err != nil {
			return err
		}
		return t.DeleteLoose(ctx, looseID)
	})
}

func (s *Store) DeleteLoose(ctx context.Context, id int64) error {
	return affected(s.q.ExecContext(ctx, `DELETE FROM loose WHERE id = ?`, id))
}

// AddLoose puts a new disc straight on the table, for imports.
func (s *Store) AddLoose(ctx context.Context, d Disc, from string) error {
	if err := d.clean(); err != nil {
		return err
	}
	_, err := s.q.ExecContext(ctx, `INSERT INTO loose (origin, `+discFields+`) VALUES (?,?,?,?,?,?,?)`,
		strings.TrimSpace(from), d.Artist, d.Title, d.Category, d.Subcategory, d.Notes, d.Info)
	return err
}
