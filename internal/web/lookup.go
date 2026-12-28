package web

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/gundestrup/DiscSelector-flow/internal/lookup"
	"github.com/gundestrup/DiscSelector-flow/internal/store"
)

// lookupRoutes adds what has to do with TMDB and Discogs. No request waits for
// them while it holds the catalog.
func (s *Server) lookupRoutes(always func(string, handler), api func(string, func(app, *http.Request) (any, error)), page func(string, func(app, http.ResponseWriter, *http.Request))) {
	always("PUT /api/sources/{source}", s.keys(func(r *http.Request, source string) error {
		k, err := decode[lookup.Keys](r)
		if err != nil {
			return err
		}
		return s.find.SetKeys(r.Context(), source, k)
	}))
	always("DELETE /api/sources/{source}", s.keys(func(_ *http.Request, source string) error { return s.find.DropKeys(source) }))

	always("POST /api/lookup/guess", func(r *http.Request) (any, error) {
		d, err := decode[store.Disc](r)
		return lookup.Guess(d.Artist, d.Title, d.Category, d.Subcategory), err
	})
	always("POST /api/lookup/find", func(r *http.Request) (any, error) {
		q, err := decode[lookup.Query](r)
		if err != nil {
			return nil, err
		}
		return s.find.Find(r.Context(), q)
	})
	always("POST /api/lookup/take", s.take)
	api("GET /api/lookup/todo", s.todo)
	api("POST /api/lookup/unlink", func(a app, r *http.Request) (any, error) {
		discs, err := decode[[]store.DiscRef](r)
		if err != nil {
			return nil, err
		}
		return a.st.LinkInfo(r.Context(), "", discs)
	})
	api("DELETE /api/lookup/{source}", func(a app, r *http.Request) (any, error) {
		source := r.PathValue("source")
		if source != lookup.TMDB && source != lookup.Discogs {
			return nil, store.ErrNotFound
		}
		return "ok", a.st.ForgetInfo(r.Context(), lookup.Kinds(source)...)
	})
	api("GET /api/infos", func(a app, r *http.Request) (any, error) { return a.st.Infos(r.Context()) })
	page("GET /covers/{key}", app.cover)
}

// keys runs a change of the user's keys, which nobody else may touch.
func (s *Server) keys(do func(*http.Request, string) error) handler {
	return func(r *http.Request) (any, error) {
		if !s.loopback {
			return nil, errNotHere
		}
		source := r.PathValue("source")
		if source != lookup.TMDB && source != lookup.Discogs {
			return nil, store.ErrNotFound
		}
		if err := do(r, source); err != nil {
			return nil, err
		}
		return s.find.Has(), nil
	}
}

// take links discs to a title, which is fetched first if it is not here yet.
func (s *Server) take(r *http.Request) (any, error) {
	v, err := decode[struct {
		Key   string
		Discs []store.DiscRef
		Again bool // fetch it even so
	}](r)
	if err != nil {
		return nil, err
	}
	ctx, id := r.Context(), r.Header.Get("X-Catalog")
	var info store.Info
	if closed := s.cat.Use(id, func(st *store.Store) { info, err = st.Info(ctx, v.Key) }); closed != nil {
		return nil, closed
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	fetch := v.Again || info.Fetched == 0
	var cover []byte
	if fetch {
		if info, cover, err = s.find.Fetch(ctx, v.Key); err != nil {
			return nil, err
		}
	}
	closed := s.cat.Use(id, func(st *store.Store) {
		// In one go, or another request could tidy it away before it is linked.
		err = st.InTx(ctx, true, func(tx *store.Store) error {
			if fetch {
				if err := tx.SaveInfo(ctx, info, cover); err != nil {
					return err
				}
			}
			n, err := tx.LinkInfo(ctx, v.Key, v.Discs)
			if err == nil && n == 0 {
				return badRequest(errors.New("this disc was changed in the meantime. Reload this page"))
			}
			return err
		})
		if err == nil {
			info, err = st.Info(ctx, v.Key)
		}
	})
	return info, errors.Join(closed, err)
}

// todo is a title to look up for one or more discs.
type todo struct {
	Key   string          `json:"key"` // known, but it was too old to keep
	Name  string          `json:"name"`
	Query lookup.Query    `json:"query"`
	Discs []store.DiscRef `json:"discs"`
}

// todo lists the discs nothing is known about, as far as a source can help.
// Discs of one series are together, so that it is asked only once.
func (s *Server) todo(a app, r *http.Request) (any, error) {
	infos, discs, err := a.everything(r.Context())
	if err != nil {
		return nil, err
	}
	has := s.find.Has()
	out, at := []*todo{}, map[string]*todo{}
	for _, d := range discs {
		if infos[d.Info].Fetched != 0 {
			continue
		}
		q := lookup.Guess(d.Artist, d.Title, d.Category, d.Subcategory)
		source := lookup.TMDB
		if q.Kind == "music" {
			source = lookup.Discogs
		}
		if q.Kind == "" || !has[source] {
			continue
		}
		group := d.Info + q.Group()
		if at[group] == nil {
			at[group] = &todo{Key: d.Info, Name: d.Title, Query: q}
			if d.Artist != "" {
				at[group].Name = d.Artist + " - " + d.Title
			}
			out = append(out, at[group])
		}
		at[group].Discs = append(at[group].Discs, d.ref)
	}
	return out, nil
}

// located is a disc in a unit or on the table.
type located struct {
	store.Disc
	ref  store.DiscRef
	id   string // A07, or "" on the table
	unit string
}

func (a app) everything(ctx context.Context) (map[string]store.Info, []located, error) {
	infos, err := a.st.Infos(ctx)
	if err != nil {
		return nil, nil, err
	}
	all, err := a.st.All(ctx)
	if err != nil {
		return nil, nil, err
	}
	table, err := a.st.Table(ctx)
	if err != nil {
		return nil, nil, err
	}
	var out []located
	for _, h := range all {
		out = append(out, located{h.Disc, store.DiscRef{UnitID: h.UnitID, Slot: h.Slot, Title: h.Title}, discID(h.UnitLabel, h.Slot), h.UnitLabel + ": " + h.UnitName})
	}
	for _, l := range table {
		out = append(out, located{l.Disc, store.DiscRef{Loose: l.ID, Title: l.Title}, "", "On the table"})
	}
	return infos, out, nil
}

func (a app) cover(w http.ResponseWriter, r *http.Request) {
	b, err := a.st.Cover(r.PathValue("key"))
	if err != nil {
		http.Error(w, message(err), status(err))
		return
	}
	kind := http.DetectContentType(b)
	if kind != "image/jpeg" && kind != "image/png" {
		http.Error(w, "not a picture", http.StatusUnsupportedMediaType)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable") // the address changes with the picture
	if _, err := w.Write(b); err != nil {                                   //nolint:gosec // sent as an image, and browsers may not guess (nosniff)
		log.Printf("send cover: %v", err)
	}
}
