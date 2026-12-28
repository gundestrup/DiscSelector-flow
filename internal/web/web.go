// Package web serves the user interface and its JSON API on localhost.
package web

import (
	"cmp"
	"context"
	"embed"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gundestrup/DiscSelector-flow/internal/catalog"
	"github.com/gundestrup/DiscSelector-flow/internal/importer"
	"github.com/gundestrup/DiscSelector-flow/internal/lookup"
	"github.com/gundestrup/DiscSelector-flow/internal/sheet"
	"github.com/gundestrup/DiscSelector-flow/internal/store"
)

//go:embed static
var static embed.FS

// AppName identifies a running instance to a second one.
const AppName = "DiscSelector"

const maxUpload = 20 << 20

// Server is the part that works without a catalog.
type Server struct {
	cat      *catalog.Catalogs
	find     *lookup.Client
	version  string
	loopback bool
}

// app answers one request with the catalog that is open.
type app struct{ st *store.Store }

type handler = func(*http.Request) (any, error)

// New returns the HTTP handler. quit is called when the user closes the app, and
// pages keeps count of those that are open.
// With loopback set, requests for any other host name are refused, so that a
// web site cannot reach the catalog through DNS rebinding.
func New(cat *catalog.Catalogs, find *lookup.Client, version string, loopback bool, quit func(), pages *Pages) http.Handler {
	s := &Server{cat: cat, find: find, version: version, loopback: loopback}
	files, err := fs.Sub(static, "static")
	if err != nil {
		panic(err) // the embedded directory is fixed at build time
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(files))
	always := func(pattern string, h handler) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
			v, err := h(r)
			reply(w, v, err)
		})
	}
	api := func(pattern string, h func(app, *http.Request) (any, error)) {
		always(pattern, func(r *http.Request) (v any, err error) {
			// The interface says which catalog it shows, so that a tab left open
			// does not change another one.
			closed := cat.Use(r.Header.Get("X-Catalog"), func(st *store.Store) { v, err = h(app{st}, r) })
			return v, cmp.Or(closed, err)
		})
	}
	page := func(pattern string, h func(app, http.ResponseWriter, *http.Request)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := cat.Use("", func(st *store.Store) { h(app{st}, w, r) }); err != nil {
				printError(w, status(err), err)
			}
		})
	}
	always("GET /api/ping", func(*http.Request) (any, error) { return AppName, nil })
	always("GET /api/state", s.state)
	always("GET /api/folders", s.folders)
	always("POST /api/catalog/open", s.openCatalog)
	always("POST /api/catalog/create", s.createCatalog)
	always("POST /api/catalog/forget", s.forgetCatalog)
	always("POST /api/quit", func(*http.Request) (any, error) {
		time.AfterFunc(200*time.Millisecond, quit) // let the reply out first
		return "bye", nil
	})
	mux.HandleFunc("GET /api/alive", pages.alive)
	mux.HandleFunc("GET /print/ruler", ruler)
	mux.HandleFunc("GET /print/model", previewModel)

	api("POST /api/units", app.saveUnit)
	api("PUT /api/units/{id}", app.saveUnit)
	api("DELETE /api/units/{id}", withID((*store.Store).DeleteUnit))
	api("GET /api/units/{id}/discs", app.discs)
	api("PUT /api/units/{id}/discs/{slot}", app.putDisc)
	api("DELETE /api/units/{id}/discs/{slot}", app.deleteDisc)
	api("POST /api/units/{id}/move", app.move)
	api("POST /api/units/{id}/space", app.space)
	api("POST /api/units/{id}/table", app.takeOut)
	api("PUT /api/table/{loose}/units/{id}/{slot}", app.putIn)
	api("DELETE /api/table/{id}", withID((*store.Store).DeleteLoose))
	api("GET /api/library", func(a app, r *http.Request) (any, error) { return a.st.All(r.Context()) })
	api("PUT /api/settings", app.saveSettings)
	api("POST /api/import", app.importFile)
	page("GET /export.csv", app.export)
	page("GET /print/unit/{id}", app.print)
	setupRoutes(api, page)
	s.lookupRoutes(always, api, page)
	page("GET /phone.html", app.phone)
	return s.guard(http.NewCrossOriginProtection().Handler(mux))
}

func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.loopback {
			host := r.Host
			if h, _, err := net.SplitHostPort(host); err == nil {
				host = h
			}
			host = strings.Trim(host, "[]")
			if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
				http.Error(w, "unknown host", http.StatusForbidden)
				return
			}
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: "+s.find.ImageHosts()+"; frame-ancestors 'self'")
		h.Set("Referrer-Policy", "same-origin") // the sources need not know this address
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func status(err error) int {
	var tooBig *http.MaxBytesError
	var problem *lookup.Problem
	switch {
	case errors.As(err, &tooBig): // before ErrInvalid, which may wrap it
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, store.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, store.ErrInvalid):
		return http.StatusBadRequest
	case errors.Is(err, catalog.ErrClosed):
		return http.StatusConflict
	case errors.Is(err, errNotHere):
		return http.StatusForbidden
	case errors.As(err, &problem):
		return http.StatusBadGateway
	}
	return http.StatusInternalServerError
}

func badRequest(err error) error { return fmt.Errorf("%w: %w", store.ErrInvalid, err) }

// message is what the user gets to see of err.
func message(err error) string {
	if status(err) == http.StatusRequestEntityTooLarge {
		return fmt.Sprintf("that is too large, the limit is %d MB", maxUpload>>20)
	}
	return strings.TrimPrefix(err.Error(), store.ErrInvalid.Error()+": ")
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		code := status(err)
		if code == http.StatusInternalServerError {
			log.Print(err)
		}
		w.WriteHeader(code)
		v = map[string]string{"error": message(err)}
	}
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write reply: %v", err)
	}
}

func decode[T any](r *http.Request) (T, error) {
	var v T
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		return v, badRequest(err)
	}
	return v, nil
}

func number(r *http.Request, name string) (int64, error) {
	n, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		return 0, badRequest(fmt.Errorf("bad %s", name))
	}
	return n, nil
}

// state is everything the interface needs at the start. Without an open
// catalog that is only which ones there are.
func (s *Server) state(r *http.Request) (any, error) {
	info := s.cat.Info()
	if !s.loopback { // others need not know the folders of this computer
		info.Open.Path, info.Parent, info.Recent = "", "", []catalog.Folder{}
		if info.Problem != "" {
			info.Problem = "The catalog could not be opened. The program tells why in its own window."
		}
	}
	out := map[string]any{"version": s.version, "catalog": info, "local": s.loopback, "sources": s.find.Has(), "designs": sheet.Designs, "papers": sheet.Papers, "settings": struct{}{}}
	var err error
	closed := s.cat.Use("", func(st *store.Store) { err = app{st}.state(r.Context(), out) })
	if errors.Is(closed, catalog.ErrClosed) {
		return out, nil
	}
	return out, cmp.Or(closed, err)
}

func (a app) state(ctx context.Context, out map[string]any) error {
	units, err := a.st.Units(ctx)
	if err != nil {
		return err
	}
	settings, err := a.st.Setting(ctx, "ui")
	if err != nil {
		return err
	}
	table, err := a.st.Table(ctx)
	if err != nil {
		return err
	}
	types, err := a.st.Types()
	if err != nil {
		return err
	}
	models, bad, err := a.st.Models()
	if err != nil {
		return err
	}
	categories, err := a.st.Categories(ctx)
	if err != nil {
		return err
	}
	out["units"], out["table"], out["types"], out["models"], out["badModels"], out["categories"] = units, table, types, models, bad, categories
	out["settings"] = json.RawMessage(cmp.Or(settings, "{}"))
	return nil
}

func (a app) saveSettings(r *http.Request) (any, error) {
	v, err := decode[map[string]any](r)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return v, a.st.SetSetting(r.Context(), "ui", string(b))
}

func (a app) saveUnit(r *http.Request) (any, error) {
	u, err := decode[store.Unit](r)
	if err != nil {
		return nil, err
	}
	u.ID = 0
	if r.PathValue("id") != "" {
		if u.ID, err = number(r, "id"); err != nil {
			return nil, err
		}
	}
	types, err := a.st.Types()
	if err != nil {
		return nil, err
	}
	t, ok := sheet.Find(types, u.Type)
	if !ok {
		return nil, badRequest(errors.New("choose a type of storage unit"))
	}
	if t.ID != sheet.CustomType {
		u.Capacity = t.Capacity
	}
	return a.st.SaveUnit(r.Context(), u)
}

func (a app) discs(r *http.Request) (any, error) {
	id, err := number(r, "id")
	if err != nil {
		return nil, err
	}
	if _, err := a.st.Unit(r.Context(), id); err != nil {
		return nil, err
	}
	return a.st.Discs(r.Context(), id)
}

func slot(r *http.Request) (unit int64, slot int, err error) {
	if unit, err = number(r, "id"); err != nil {
		return
	}
	slot, err = strconv.Atoi(r.PathValue("slot"))
	if err != nil {
		return unit, 0, badRequest(errors.New("bad slot"))
	}
	return unit, slot, nil
}

// putDisc stores a disc. With toUnit and toSlot it also moves, both or neither.
func (a app) putDisc(r *http.Request) (any, error) {
	unit, at, err := slot(r)
	if err != nil {
		return nil, err
	}
	d, err := decode[struct {
		store.Disc
		IsNew  bool // the slot must be empty
		ToUnit int64
		ToSlot int
	}](r)
	if err != nil {
		return nil, err
	}
	d.Slot = at
	if d.IsNew {
		return "ok", a.st.AddDisc(r.Context(), unit, d.Disc)
	}
	return "ok", a.st.InTx(r.Context(), true, func(tx *store.Store) error {
		if err := tx.PutDisc(r.Context(), unit, d.Disc); err != nil {
			return err
		}
		if d.ToUnit == 0 || d.ToUnit == unit && d.ToSlot == at {
			return nil
		}
		_, err := tx.Move(r.Context(), unit, []int{at}, d.ToUnit, d.ToSlot, true)
		return err
	})
}

func (a app) deleteDisc(r *http.Request) (any, error) {
	unit, at, err := slot(r)
	if err != nil {
		return nil, err
	}
	return "ok", a.st.DeleteDisc(r.Context(), unit, at)
}

// move and space answer with what they did, or would do with preview set.
func (a app) move(r *http.Request) (any, error) {
	unit, err := number(r, "id")
	if err != nil {
		return nil, err
	}
	m, err := decode[struct {
		Slots   []int
		ToUnit  int64
		ToSlot  int
		Preview bool
	}](r)
	if err != nil {
		return nil, err
	}
	return a.st.Move(r.Context(), unit, m.Slots, m.ToUnit, m.ToSlot, !m.Preview)
}

func (a app) space(r *http.Request) (any, error) {
	unit, err := number(r, "id")
	if err != nil {
		return nil, err
	}
	m, err := decode[struct {
		At, Count     int
		Left, Preview bool
	}](r)
	if err != nil {
		return nil, err
	}
	return a.st.AddSpace(r.Context(), unit, m.At, m.Count, m.Left, !m.Preview)
}

func (a app) takeOut(r *http.Request) (any, error) {
	unit, err := number(r, "id")
	if err != nil {
		return nil, err
	}
	m, err := decode[struct{ Slots []int }](r)
	if err != nil {
		return nil, err
	}
	return "ok", a.st.TakeOut(r.Context(), unit, m.Slots)
}

func (a app) putIn(r *http.Request) (any, error) {
	unit, at, err := slot(r)
	if err != nil {
		return nil, err
	}
	loose, err := number(r, "loose")
	if err != nil {
		return nil, err
	}
	return "ok", a.st.PutIn(r.Context(), loose, unit, at)
}

// importFile previews an import, or performs it when the form has commit=1.
func (a app) importFile(r *http.Request) (any, error) {
	f, _, err := r.FormFile("file")
	if err != nil {
		return nil, badRequest(err)
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	var o importer.Options
	if v := r.FormValue("options"); v != "" {
		if err := json.Unmarshal([]byte(v), &o); err != nil {
			return nil, badRequest(err)
		}
	}
	t, err := importer.Parse(data)
	if err != nil {
		return nil, badRequest(err)
	}
	return importer.Run(r.Context(), a.st, t, o, r.FormValue("commit") == "1")
}

func (a app) export(w http.ResponseWriter, r *http.Request) {
	units, err := a.st.Units(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	known, err := a.st.Types()
	if err != nil {
		fail(w, err)
		return
	}
	types := map[int64]string{}
	for _, u := range units {
		types[u.ID] = u.Type
		if t, ok := sheet.Find(known, u.Type); ok && t.Own {
			types[u.ID] = t.Name // the ID means nothing in another catalog
		}
	}
	all, err := a.st.All(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	table, err := a.st.Table(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="disc-library-%s.csv"`, time.Now().Format(time.DateOnly)))
	c := csv.NewWriter(w)
	c.Write([]string{"\ufeffDisc ID", "Artist/Author", "Title", "Category", "SubCategory", "Notes", "Unit name", "Unit type"}) // \ufeff tells Excel this is UTF-8
	for _, d := range all {
		c.Write([]string{discID(d.UnitLabel, d.Slot), d.Artist, d.Title, d.Category, d.Subcategory, d.Notes, d.UnitName, types[d.UnitID]})
	}
	for _, d := range table { // no slot, so no ID; the unit name tells where it was
		c.Write([]string{"", d.Artist, d.Title, d.Category, d.Subcategory, d.Notes, d.From, importer.OnTable})
	}
	c.Flush()
	if err := c.Error(); err != nil {
		log.Printf("export: %v", err)
	}
}

func discID(label string, slot int) string { return fmt.Sprintf("%s%02d", label, slot) }

func scale(v string) float64 {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 50 || f > 150 {
		return 1
	}
	return f / 100
}

func offset(v string) float64 {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < -50 || f > 50 {
		return 0
	}
	return f
}

func (a app) sheetOptions(ctx context.Context, r *http.Request) (sheet.Options, error) {
	var o sheet.Options
	id, err := number(r, "id")
	if err != nil {
		return o, err
	}
	u, err := a.st.Unit(ctx, id)
	if err != nil {
		return o, err
	}
	discs, err := a.st.Discs(ctx, id)
	if err != nil {
		return o, err
	}
	q := r.URL.Query()
	types, err := a.st.Types()
	if err != nil {
		return o, err
	}
	t, ok := sheet.Find(types, u.Type)
	if id, own := strings.CutPrefix(u.Type, sheet.OwnPrefix); !ok && own {
		return o, badRequest(fmt.Errorf("the model of this storage unit is missing: %s.json in the folder %s. Put it back, or choose another model in the properties", id, store.ModelDir))
	}
	paper, ok := sheet.PaperByID(q.Get("paper"))
	if !ok {
		paper = sheet.Papers[0]
	}
	o = sheet.Options{
		Type: t, Layout: q.Get("layout"), Capacity: u.Capacity, UnitLabel: u.Label, UnitName: u.Name,
		Design: q.Get("design"), Paper: paper, Order: q.Get("order"),
		TitleFirst: q.Get("titleFirst") == "1", FullID: q.Get("fullId") == "1",
		ScaleX: scale(q.Get("sx")), ScaleY: scale(q.Get("sy")), OffsetX: offset(q.Get("ox")), OffsetY: offset(q.Get("oy")),
	}
	for _, d := range discs {
		o.Items = append(o.Items, sheet.Item{Slot: d.Slot, Artist: d.Artist, Title: d.Title})
	}
	return o, nil
}

func (a app) print(w http.ResponseWriter, r *http.Request) {
	o, err := a.sheetOptions(r.Context(), r)
	if err != nil {
		printError(w, status(err), err)
		return
	}
	pages, err := sheet.Render(o)
	if err != nil {
		printError(w, http.StatusUnprocessableEntity, err)
		return
	}
	printPage(w, r, "Titlesheet "+o.UnitLabel+" "+o.UnitName, pages)
}

func ruler(w http.ResponseWriter, r *http.Request) {
	p, ok := sheet.PaperByID(r.URL.Query().Get("paper"))
	if !ok {
		p = sheet.Papers[0]
	}
	printPage(w, r, "Titlesheet scaling test", []sheet.Page{sheet.Ruler(p)})
}

func fail(w http.ResponseWriter, err error) { http.Error(w, message(err), status(err)) }

var errorPage = template.Must(template.New("error").Parse(`<!doctype html><meta charset="utf-8"><body style="font:16px Arial,sans-serif;padding:2em;color:#a33">{{.}}`))

var printPageHTML = template.Must(template.New("print").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>{{.Title}}</title><style>
@page{size:{{printf "%.2f" .W}}mm {{printf "%.2f" .H}}mm;margin:0}
*{-webkit-print-color-adjust:exact;print-color-adjust:exact}
html,body{margin:0}
.page{break-after:page;break-inside:avoid;overflow:hidden}
.page:last-child{break-after:auto}
.page svg{display:block}
@media screen{body{background:#8b8f96;padding:12px}.page{background:#fff;margin:0 auto 12px;box-shadow:0 2px 10px #0006;max-width:{{printf "%.2f" .W}}mm}.page svg{width:100%;height:auto}}
</style>{{if .Auto}}<script src="/print.js" defer></script>{{end}}</head><body>{{range .Pages}}<div class="page">{{.}}</div>{{end}}</body></html>`))

func printError(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	if err := errorPage.Execute(w, message(err)); err != nil {
		log.Printf("send error page: %v", err)
	}
}

func printPage(w http.ResponseWriter, r *http.Request, title string, pages []sheet.Page) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	data := struct {
		Title string
		W, H  float64
		Auto  bool
		Pages []template.HTML
	}{Title: title, W: pages[0].W, H: pages[0].H, Auto: r.URL.Query().Get("auto") == "1"}
	for i, p := range pages {
		// IDs inside the drawings must be unique in the document.
		svg := p.SVG
		for _, id := range []string{"frame", "tile"} {
			svg = strings.ReplaceAll(svg, `id="`+id+`"`, fmt.Sprintf(`id="%s%d"`, id, i))
			svg = strings.ReplaceAll(svg, `"url(#`+id+`)"`, fmt.Sprintf(`"url(#%s%d)"`, id, i))
		}
		// The drawings escape the text they contain; see sheet.Render.
		// nosemgrep: go.lang.security.audit.xss.template-html-does-not-escape.unsafe-template-type, go.net.xss.formatted-template-string-taint.formatted-template-string-taint
		data.Pages = append(data.Pages, template.HTML(svg)) //nolint:gosec // the drawings escape the text they contain
	}
	if err := printPageHTML.Execute(w, data); err != nil {
		log.Printf("send page: %v", err)
	}
}

// LoopbackAddr reports whether addr only accepts connections from this machine.
func LoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}
