package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/png"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gundestrup/DiscSelector-flow/internal/sheet"
	"github.com/gundestrup/DiscSelector-flow/internal/store"
)

// Every picture of a storage unit has this size, the proportions of our own
// drawings. The interface scales what the user chooses to it.
const (
	pictureW, pictureH = 640, 400
	maxPicture         = 2 << 20
)

// setupRoutes adds what the user can define: models and categories.
func setupRoutes(api func(string, func(app, *http.Request) (any, error)), page func(string, func(app, http.ResponseWriter, *http.Request))) {
	api("POST /api/models", app.saveModel)
	api("PUT /api/models/{id}", app.saveModel)
	api("DELETE /api/models/{id}", func(a app, r *http.Request) (any, error) {
		return "ok", a.st.DeleteModel(r.Context(), r.PathValue("id"))
	})
	api("PUT /api/models/{id}/picture", app.setPicture)
	api("DELETE /api/models/{id}/picture", func(a app, r *http.Request) (any, error) {
		return "ok", a.st.SetPicture(r.Context(), r.PathValue("id"), nil)
	})
	page("GET /api/models/{id}/picture", app.picture)

	api("POST /api/categories", app.saveCategory)
	api("PUT /api/categories/{id}", app.saveCategory)
	api("DELETE /api/categories/{id}", withID((*store.Store).DeleteCategory))
	api("POST /api/categories/{id}/restore", withID((*store.Store).RestoreCategory))
	api("POST /api/categories/restore", func(a app, r *http.Request) (any, error) {
		o, err := decode[struct{ Reset bool }](r)
		if err != nil {
			return nil, err
		}
		return "ok", a.st.RestoreCategories(r.Context(), o.Reset)
	})
	api("POST /api/categories/{id}/subcategories", named((*store.Store).AddSubcategory))
	api("PUT /api/subcategories/{id}", named((*store.Store).RenameSubcategory))
	api("DELETE /api/subcategories/{id}", withID((*store.Store).DeleteSubcategory))

	page("GET /backup.zip", app.backup)
}

// withID and named make handlers of store methods.
func withID(do func(*store.Store, context.Context, int64) error) func(app, *http.Request) (any, error) {
	return func(a app, r *http.Request) (any, error) {
		id, err := number(r, "id")
		if err != nil {
			return nil, err
		}
		return "ok", do(a.st, r.Context(), id)
	}
}

func named(do func(*store.Store, context.Context, int64, string) error) func(app, *http.Request) (any, error) {
	return func(a app, r *http.Request) (any, error) {
		id, err := number(r, "id")
		if err != nil {
			return nil, err
		}
		v, err := decode[struct{ Name string }](r)
		if err != nil {
			return nil, err
		}
		return "ok", do(a.st, r.Context(), id, v.Name)
	}
}

func (a app) saveModel(r *http.Request) (any, error) {
	m, err := decode[sheet.Model](r)
	if err != nil {
		return nil, err
	}
	m.ID, m.Picture = r.PathValue("id"), 0
	return a.st.SaveModel(r.Context(), m)
}

func (a app) setPicture(r *http.Request) (any, error) {
	data, err := io.ReadAll(io.LimitReader(r.Body, maxPicture+1))
	if err != nil {
		return nil, err
	}
	c, kind, err := image.DecodeConfig(bytes.NewReader(data))
	switch {
	case err != nil || kind != "png":
		return nil, badRequest(errors.New("the picture must be a PNG image"))
	case c.Width != pictureW || c.Height != pictureH:
		return nil, badRequest(fmt.Errorf("the picture must be %d × %d pixels, this one is %d × %d", pictureW, pictureH, c.Width, c.Height))
	case len(data) > maxPicture:
		return nil, badRequest(fmt.Errorf("the picture may be at most %d MB", maxPicture>>20))
	}
	return "ok", a.st.SetPicture(r.Context(), r.PathValue("id"), data)
}

func (a app) picture(w http.ResponseWriter, r *http.Request) {
	png, err := a.st.Picture(r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	if _, err := w.Write(png); err != nil { //nolint:gosec // sent as an image, and browsers may not guess (nosniff)
		log.Printf("send picture: %v", err)
	}
}

// previewModel draws the sheets of a model that is not saved yet.
func previewModel(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	whole := func(k string) int { n, _ := strconv.Atoi(q.Get(k)); return n }
	mm := func(k string) float64 { f, _ := strconv.ParseFloat(q.Get(k), 64); return f }
	t, err := sheet.Model{Name: "x", Capacity: whole("capacity"), W: mm("w"), H: mm("h"), Cols: whole("cols"),
		Pages: whole("pages"), Overview: q.Get("overview") == "1", Color: q.Get("color")}.Type()
	if err != nil {
		printError(w, http.StatusUnprocessableEntity, err)
		return
	}
	o := sheet.Options{Type: t, Capacity: t.Capacity, UnitLabel: "A", UnitName: q.Get("name"), Design: sheet.Original, ScaleX: 1, ScaleY: 1,
		Items: []sheet.Item{{Slot: 1, Artist: "Artist", Title: "Title of the first disc"}, {Slot: t.Capacity, Artist: "Artist", Title: "Title of the last disc"}}}
	var pages []sheet.Page
	for _, id := range []string{"a4", "legal", "a3", "tabloid"} { // the smallest that will do
		o.Paper, _ = sheet.PaperByID(id)
		if pages, err = sheet.Render(o); err == nil {
			printPage(w, r, "Preview", pages)
			return
		}
	}
	printError(w, http.StatusUnprocessableEntity, err)
}

func (a app) saveCategory(r *http.Request) (any, error) {
	c, err := decode[struct {
		Name   string
		SameAs int64
	}](r)
	if err != nil {
		return nil, err
	}
	var id int64
	if r.PathValue("id") != "" {
		if id, err = number(r, "id"); err != nil {
			return nil, err
		}
	}
	return a.st.SaveCategory(r.Context(), id, c.Name, c.SameAs)
}

// backup sends the whole catalog folder as a ZIP file.
func (a app) backup(w http.ResponseWriter, r *http.Request) {
	dir, err := os.MkdirTemp("", "discselector")
	if err != nil {
		fail(w, err)
		return
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			log.Printf("backup: %v", err)
		}
	}()
	name := filepath.Base(a.st.Folder())
	if strings.ContainsAny(name, `/\:`) { // the top of a drive has no name
		name = AppName
	}
	name += " " + time.Now().Format(time.DateOnly)
	path := filepath.Join(dir, "backup.zip")
	if err := a.st.Backup(r.Context(), path, name); err != nil {
		log.Printf("backup: %v", err)
		http.Error(w, "the backup could not be made", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name + ".zip"}))
	http.ServeFile(w, r, path)
}
