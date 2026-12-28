package store

import (
	"context"
	"strings"
	"testing"
)

func cats(t *testing.T, s *Store) map[string]Category {
	t.Helper()
	all, err := s.Categories(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]Category{}
	for _, c := range all {
		m[c.Name] = c
	}
	return m
}

func has(c Category, sub string) int64 {
	for _, s := range c.Subs {
		if s.Name == sub {
			return s.ID
		}
	}
	return 0
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func refuses(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error %v, want %q", err, want)
	}
}

func TestCategories(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	c := cats(t, s)
	if len(c) != 8 || len(c["Music"].Subs) != 82 || c["Blu-ray"].SameAs != c["DVD"].ID || len(c["Blu-ray"].Subs) != 19 {
		t.Fatalf("original list: %+v", c)
	}
	u, err := s.SaveUnit(ctx, Unit{Label: "A", Name: "x", Type: "selector-50", Capacity: 50})
	must(t, err)
	must(t, s.PutDisc(ctx, u.ID, Disc{Slot: 1, Title: "One", Category: "Blu-ray", Subcategory: "Drama"}))
	must(t, s.PutDisc(ctx, u.ID, Disc{Slot: 2, Title: "Two", Category: "Music", Subcategory: "Drama"}))

	// A shared list changes for both, and the discs follow a new name.
	must(t, s.AddSubcategory(ctx, c["Blu-ray"].ID, "War"))
	must(t, s.RenameSubcategory(ctx, has(c["DVD"], "Drama"), "Serious"))
	_, err = s.SaveCategory(ctx, c["Blu-ray"].ID, "BD", c["DVD"].ID)
	must(t, err)
	c = cats(t, s)
	if has(c["DVD"], "War") == 0 || has(c["BD"], "Serious") == 0 {
		t.Errorf("shared list: %+v", c["DVD"])
	}
	d, err := s.Discs(ctx, u.ID)
	must(t, err)
	if d[0].Category != "BD" || d[0].Subcategory != "Serious" || d[1].Subcategory != "Drama" {
		t.Errorf("discs after renaming: %+v", d)
	}

	_, err = s.SaveCategory(ctx, c["DVD"].ID, "DVD", c["Music"].ID)
	refuses(t, err, "BD uses the sub-categories")
	_, err = s.SaveCategory(ctx, 0, "UHD", c["BD"].ID)
	refuses(t, err, "itself uses the list")
	_, err = s.SaveCategory(ctx, 0, "music", 0)
	refuses(t, err, "already a category")
	refuses(t, s.DeleteCategory(ctx, c["DVD"].ID), "BD uses")
	refuses(t, s.AddSubcategory(ctx, c["DVD"].ID, "war"), "already has")

	// Its own list starts as a copy and is then independent.
	_, err = s.SaveCategory(ctx, c["BD"].ID, "BD", 0)
	must(t, err)
	must(t, s.DeleteSubcategory(ctx, has(cats(t, s)["BD"], "War")))
	c = cats(t, s)
	if has(c["DVD"], "War") == 0 || has(c["BD"], "War") != 0 || len(c["BD"].Subs) != 19 {
		t.Errorf("own list: %+v", c["BD"])
	}

	// One category back to the original.
	refuses(t, s.RestoreCategory(ctx, c["BD"].ID), "your own category")
	must(t, s.RestoreCategory(ctx, c["DVD"].ID))
	if x := cats(t, s)["DVD"]; has(x, "War") != 0 || has(x, "Drama") == 0 || len(x.Subs) != 19 {
		t.Errorf("restored DVD: %+v", x)
	}
	// Only what is missing.
	must(t, s.DeleteSubcategory(ctx, has(c["Music"], "Jazz")))
	must(t, s.AddSubcategory(ctx, c["Music"].ID, "Mine"))
	must(t, s.RestoreCategories(ctx, false))
	c = cats(t, s)
	if has(c["Music"], "Jazz") == 0 || has(c["Music"], "Mine") == 0 || c["Blu-ray"].SameAs != c["DVD"].ID || c["BD"].ID == 0 {
		t.Errorf("missing brought back: %+v", c)
	}
	// Everything. Discs keep what they have.
	must(t, s.RestoreCategories(ctx, true))
	if c = cats(t, s); len(c) != 8 || has(c["Music"], "Mine") != 0 || len(c["Music"].Subs) != 82 {
		t.Errorf("factory defaults: %+v", c)
	}
	if d, _ := s.Discs(ctx, u.ID); d[0].Category != "BD" {
		t.Errorf("the reset changed a disc: %+v", d[0])
	}
}

func TestRestoreNeedsTheSharedList(t *testing.T) {
	ctx, s := t.Context(), open(t)
	c := cats(t, s)
	_, err := s.SaveCategory(ctx, c["Blu-ray"].ID, "Blu-ray", 0)
	must(t, err)
	must(t, s.DeleteCategory(ctx, c["DVD"].ID))
	refuses(t, s.RestoreCategory(ctx, c["Blu-ray"].ID), "shares the list of DVD, which is missing")
	must(t, s.RestoreCategories(ctx, false))
	must(t, s.RestoreCategory(ctx, c["Blu-ray"].ID))
	c = cats(t, s)
	if c["Blu-ray"].SameAs != c["DVD"].ID {
		t.Errorf("Blu-ray: %+v", c["Blu-ray"])
	}
	refuses(t, s.RenameSubcategory(ctx, has(c["DVD"], "Drama"), "ACTION"), "already has the sub-category Action")
	refuses(t, s.AddSubcategory(ctx, c["DVD"].ID, strings.Repeat("x", 201)), "too long")
	_, err = s.SaveCategory(ctx, c["Music"].ID, "Music", c["Music"].ID)
	refuses(t, err, "choose another category")
}
