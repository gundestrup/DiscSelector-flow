package store

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Create(filepath.Join(t.TempDir(), "my discs #1 æ%20")) // awkward characters on purpose
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func unit(t *testing.T, s *Store, label string, capacity int) Unit {
	t.Helper()
	u, err := s.SaveUnit(t.Context(), Unit{Label: label, Name: "Unit " + label, Type: "custom", Capacity: capacity})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func titles(t *testing.T, s *Store, id int64) map[int]string {
	t.Helper()
	ds, err := s.Discs(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	m := map[int]string{}
	for _, d := range ds {
		m[d.Slot] = d.Title
	}
	return m
}

// fill puts discs named after their slot in the given slots.
func fill(t *testing.T, s *Store, u Unit, slots ...int) {
	t.Helper()
	for _, n := range slots {
		if err := s.PutDisc(t.Context(), u.ID, Disc{Slot: n, Title: discID(u.Label, n), Notes: "n"}); err != nil {
			t.Fatal(err)
		}
	}
}

// row shows a unit as its titles in slot order, with - for an empty slot.
func row(t *testing.T, s *Store, u Unit) string {
	t.Helper()
	m, out := titles(t, s, u.ID), make([]string, u.Capacity)
	for i := range out {
		if out[i] = m[i+1]; out[i] == "" {
			out[i] = "-"
		}
	}
	return strings.Join(out, " ")
}

func TestMoveOnlyIntoEmptySlots(t *testing.T) {
	for _, tc := range []struct {
		slots  []int
		same   bool // within unit A
		to     int
		a, b   string
		reject bool
	}{
		{slots: []int{1}, to: 2, a: "- A02 A03 - -", b: "B01 A01 B03 -"},
		{slots: []int{3, 1}, to: 2, a: "- A02 - - -", b: "B01 A01 B03 A03"},
		{slots: []int{2}, to: 0, a: "A01 - A03 - -", b: "B01 A02 B03 -"},
		{slots: []int{1}, to: 1, reject: true},
		{slots: []int{1, 2}, to: 3, reject: true},
		{slots: []int{1, 2, 3}, to: 0, reject: true},
		{slots: []int{1, 2}, to: 4, reject: true},
		{slots: []int{1}, to: 5, reject: true},
		{slots: []int{4}, to: 2, reject: true},
		{to: 2, reject: true},
		{slots: []int{1, 2, 3}, same: true, to: 3, a: "- - A01 A02 A03", b: "B01 - B03 -"},
		{slots: []int{1}, same: true, to: 1, a: "A01 A02 A03 - -", b: "B01 - B03 -"},
		{slots: []int{1}, same: true, to: 2, reject: true},
	} {
		s, ctx := open(t), t.Context()
		a, b := unit(t, s, "A", 5), unit(t, s, "B", 4)
		fill(t, s, a, 1, 2, 3)
		fill(t, s, b, 1, 3)
		dst := b
		if tc.same {
			dst = a
		}
		const a0, b0 = "A01 A02 A03 - -", "B01 - B03 -"
		plan, err := s.Move(ctx, a.ID, tc.slots, dst.ID, tc.to, false)
		if row(t, s, a) != a0 || row(t, s, b) != b0 {
			t.Fatalf("%+v: the preview moved discs", tc)
		}
		if errors.Is(err, ErrInvalid) != tc.reject {
			t.Errorf("%+v: preview %v", tc, err)
		}
		done, err := s.Move(ctx, a.ID, tc.slots, dst.ID, tc.to, true)
		if errors.Is(err, ErrInvalid) != tc.reject || !slices.Equal(plan, done) {
			t.Errorf("%+v: %v %v, preview %v", tc, done, err, plan)
		}
		if tc.reject {
			tc.a, tc.b = a0, b0
		}
		if got := row(t, s, a); got != tc.a {
			t.Errorf("%+v: A = %s", tc, got)
		}
		if got := row(t, s, b); got != tc.b {
			t.Errorf("%+v: B = %s", tc, got)
		}
	}
}

func TestAddSpace(t *testing.T) {
	const start = "A01 A02 - A04 A05 A06 - -"
	for _, tc := range []struct {
		at, n int
		left  bool
		want  string // empty: refused
		space Space
	}{
		{1, 1, false, "- A01 A02 A04 A05 A06 - -", Space{1, 1, 2}},
		{2, 3, false, "A01 - - - A02 A04 A05 A06", Space{2, 4, 4}},
		{4, 2, false, "A01 A02 - - - A04 A05 A06", Space{4, 5, 3}},
		{7, 2, false, start, Space{7, 8, 0}},
		{3, 1, false, start, Space{3, 3, 0}},
		{4, 3, false, "", Space{}},
		{1, 4, false, "", Space{}},
		{5, 1, true, "A01 A02 A04 A05 - A06 - -", Space{5, 5, 2}},
		{5, 2, true, "", Space{}},
		{8, 3, true, "A01 A02 A04 A05 A06 - - -", Space{6, 8, 3}},
		{2, 1, true, "", Space{}},
		{0, 1, false, "", Space{}},
		{9, 1, false, "", Space{}},
		{1, 0, false, "", Space{}},
	} {
		s, ctx := open(t), t.Context()
		a := unit(t, s, "A", 8)
		fill(t, s, a, 1, 2, 4, 5, 6)
		plan, err1 := s.AddSpace(ctx, a.ID, tc.at, tc.n, tc.left, false)
		if got := row(t, s, a); got != start {
			t.Fatalf("%+v: the preview moved discs: %s", tc, got)
		}
		done, err2 := s.AddSpace(ctx, a.ID, tc.at, tc.n, tc.left, true)
		if refused := tc.want == ""; errors.Is(err1, ErrInvalid) != refused || errors.Is(err2, ErrInvalid) != refused {
			t.Errorf("%+v: %v, %v", tc, err1, err2)
		} else if refused {
			tc.want = start
		}
		if got := row(t, s, a); got != tc.want {
			t.Errorf("%+v: %s", tc, got)
		}
		if plan != tc.space || done != tc.space {
			t.Errorf("%+v: said %+v, did %+v", tc, plan, done)
		}
	}
}

func TestTable(t *testing.T) {
	s, ctx := open(t), t.Context()
	a, b := unit(t, s, "A", 4), unit(t, s, "B", 2)
	fill(t, s, a, 1, 2, 3)
	fill(t, s, b, 1)
	if err := s.TakeOut(ctx, a.ID, []int{3, 4}); !errors.Is(err, ErrInvalid) {
		t.Errorf("taking out an empty slot: %v", err)
	}
	if err := s.TakeOut(ctx, a.ID, []int{3, 1}); err != nil {
		t.Fatal(err)
	}
	on, err := s.Table(ctx)
	if err != nil || len(on) != 2 || on[0].From != "A01" || on[1].Title != "A03" || on[1].Notes != "n" {
		t.Fatalf("table = %+v, %v", on, err)
	}
	if got := row(t, s, a); got != "- A02 - -" {
		t.Errorf("A = %s", got)
	}
	for _, slot := range []int{0, 1, 3} {
		if err := s.PutIn(ctx, on[0].ID, b.ID, slot); !errors.Is(err, ErrInvalid) {
			t.Errorf("put in B slot %d: %v", slot, err)
		}
	}
	if err := s.DeleteUnit(ctx, a.ID); err != nil { // the table is not part of a unit
		t.Fatal(err)
	}
	if err := s.PutIn(ctx, on[0].ID, b.ID, 2); err != nil {
		t.Fatal(err)
	}
	if err := s.PutIn(ctx, on[0].ID, b.ID, 2); err == nil {
		t.Error("the same disc was put in twice")
	}
	if got := row(t, s, b); got != "B01 A01" {
		t.Errorf("B = %s", got)
	}
	if on, _ = s.Table(ctx); len(on) != 1 || on[0].Title != "A03" {
		t.Errorf("left on the table: %+v", on)
	}
}

func TestUnitRules(t *testing.T) {
	s, ctx := open(t), t.Context()
	a := unit(t, s, "A", 10)
	for _, u := range []Unit{{Label: "a", Name: "x", Capacity: 1}, {Label: "1", Name: "x", Capacity: 1}, {Label: "B", Capacity: 1}, {Label: "B", Name: "x"}} {
		if _, err := s.SaveUnit(ctx, u); !errors.Is(err, ErrInvalid) {
			t.Errorf("SaveUnit(%+v) = %v", u, err)
		}
	}
	if err := s.PutDisc(ctx, a.ID, Disc{Slot: 10, Title: "x"}); err != nil {
		t.Fatal(err)
	}
	a.Capacity = 9
	if _, err := s.SaveUnit(ctx, a); !errors.Is(err, ErrInvalid) {
		t.Errorf("shrinking below a used slot: %v", err)
	}
	if err := s.DeleteUnit(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.All(ctx); len(all) != 0 {
		t.Errorf("discs left behind: %v", all)
	}
}
