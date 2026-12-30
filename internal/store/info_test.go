package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestInfo(t *testing.T) {
	s := open(t)
	a, b := unit(t, s, "A", 5), unit(t, s, "B", 5)
	fill(t, s, a, 1, 2)
	matrix := Info{Key: "movie-603", Title: "The Matrix", Year: 1999, Genres: []string{"Action"}, Cast: []Person{{Name: "Keanu Reeves", Role: "Neo"}}}
	linkOneDisc(t, s, a, matrix)
	linkFollowsTheDisc(t, s, a, b, matrix)
	coversAndForgetting(t, s, matrix)
}

func linkOneDisc(t *testing.T, s *Store, a Unit, matrix Info) {
	t.Helper()
	ctx := t.Context()
	first := []DiscRef{{UnitID: a.ID, Slot: 1, Title: "A01"}}

	if _, err := s.LinkInfo(ctx, matrix.Key, first); err != ErrNotFound {
		t.Errorf("linked to something unknown: %v", err)
	}
	refuses(t, s.SaveInfo(ctx, Info{Key: "../x"}, nil), "bad key")
	must(t, s.SaveInfo(ctx, matrix, []byte("jpg")))
	// The second one has another title by now, so it must not be touched.
	if n, err := s.LinkInfo(ctx, matrix.Key, append(first, DiscRef{UnitID: a.ID, Slot: 2, Title: "Old title"})); err != nil || n != 1 {
		t.Fatalf("linked %d discs, %v", n, err)
	}
	infos, err := s.Infos(ctx)
	must(t, err)
	if i := infos[matrix.Key]; i.Title != "The Matrix" || i.Cast[0].Role != "Neo" || !i.Cover || time.Since(time.Unix(i.Fetched, 0)) > time.Minute {
		t.Errorf("stored: %+v", i)
	}
}

// linkedTo checks that only the first disc is linked, wherever it is.
func linkedTo(t *testing.T, s *Store, key, where string) {
	t.Helper()
	all, err := s.All(t.Context())
	must(t, err)
	for _, d := range all {
		if want := map[bool]string{true: key}[d.Title == "A01"]; d.Info != want {
			t.Errorf("%s: %s is linked to %q", where, d.Title, d.Info)
		}
	}
}

// It stays with the disc wherever that goes.
func linkFollowsTheDisc(t *testing.T, s *Store, a, b Unit, matrix Info) {
	t.Helper()
	ctx := t.Context()
	link := func(where string) {
		t.Helper()
		linkedTo(t, s, matrix.Key, where)
	}
	link("at first")
	must(t, s.PutDisc(ctx, a.ID, Disc{Slot: 1, Title: "A01", Notes: "changed"}))
	link("after an edit")
	must(t, second(s.Move(ctx, a.ID, []int{1}, b.ID, 3, true)))
	link("in another unit")
	must(t, s.TakeOut(ctx, b.ID, []int{3}))
	loose, err := s.Table(ctx)
	must(t, err)
	if len(loose) != 1 || loose[0].Info != matrix.Key {
		t.Fatalf("on the table: %+v", loose)
	}
	if n, err := s.LinkInfo(ctx, "", []DiscRef{{Loose: loose[0].ID, Title: "A01"}}); err != nil || n != 1 {
		t.Errorf("unlinked %d discs on the table, %v", n, err)
	}
	if _, err := s.Cover(matrix.Key); err != ErrNotFound {
		t.Errorf("the cover of an unused title is still there: %v", err)
	}
	must(t, s.SaveInfo(ctx, matrix, []byte("jpg")))
	must(t, second(s.LinkInfo(ctx, matrix.Key, []DiscRef{{Loose: loose[0].ID, Title: "A01"}})))
	must(t, s.PutIn(ctx, loose[0].ID, a.ID, 5))
	link("back in a unit")
}

func coversAndForgetting(t *testing.T, s *Store, matrix Info) {
	t.Helper()
	ctx := t.Context()
	if c, err := s.Cover(matrix.Key); err != nil || string(c) != "jpg" {
		t.Errorf("cover: %q %v", c, err)
	}
	if _, err := s.Cover("../discs"); err != ErrNotFound {
		t.Errorf("a file outside the folder: %v", err)
	}
	must(t, s.SaveInfo(ctx, matrix, nil)) // the source has no picture any more
	if _, err := s.Cover(matrix.Key); err != ErrNotFound {
		t.Errorf("the old cover is still there: %v", err)
	}
	must(t, s.ForgetInfo(ctx, "master", "release"))
	linkedTo(t, s, matrix.Key, "after forgetting another source")
	must(t, s.ForgetInfo(ctx, "movie", "tv"))
	if infos, err := s.Infos(ctx); err != nil || len(infos) != 0 {
		t.Errorf("left after forgetting: %v %v", infos, err)
	}
}

func TestOldInfoIsNotKept(t *testing.T) {
	ctx := t.Context()
	s := open(t)
	a := unit(t, s, "A", 5)
	fill(t, s, a, 1, 2)
	for i, key := range []string{"movie-1", "tv-2"} {
		must(t, s.SaveInfo(ctx, Info{Key: key, Title: key}, []byte("jpg")))
		must(t, second(s.LinkInfo(ctx, key, []DiscRef{{UnitID: a.ID, Slot: i + 1, Title: discID("A", i+1)}})))
	}
	stray := filepath.Join(s.dir, CoverDir, "my own picture.jpg")
	write(t, stray, "mine")
	must(t, second(s.q.ExecContext(ctx, `UPDATE infos SET fetched = ? WHERE key = 'movie-1'`, time.Now().Add(-keepInfo-time.Hour).Unix())))

	s = reopen(t, s.dir)
	infos, err := s.Infos(ctx)
	must(t, err)
	if i := infos["movie-1"]; len(infos) != 2 || i.Fetched != 0 || i.Title != "" || i.Cover {
		t.Errorf("kept too long: %+v", infos)
	}
	if i := infos["tv-2"]; i.Title != "tv-2" || !i.Cover {
		t.Errorf("lost too early: %+v", i)
	}
	if _, err := os.Stat(stray); err != nil {
		t.Error("a file that is not ours is gone")
	}
}
