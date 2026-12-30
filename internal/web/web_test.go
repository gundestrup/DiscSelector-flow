package web

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gundestrup/DiscSelector-flow/internal/catalog"
	"github.com/gundestrup/DiscSelector-flow/internal/importer"
	"github.com/gundestrup/DiscSelector-flow/internal/lookup"
	"github.com/gundestrup/DiscSelector-flow/internal/sheet"
)

func newApp(t *testing.T) http.Handler {
	t.Helper()
	cat := catalog.New(filepath.Join(t.TempDir(), "config"))
	t.Cleanup(func() { cat.Close() })
	if err := cat.Create(t.TempDir(), "Discs"); err != nil {
		t.Fatal(err)
	}
	return New(cat, lookup.New(t.TempDir(), lookup.Real), "1.2.3", true, func() {}, &Pages{})
}

func call(t *testing.T, app http.Handler, method, url, body string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, "http://127.0.0.1:8765"+url, strings.NewReader(body))
	for i := 0; i < len(header); i += 2 {
		if header[i] == "Host" {
			r.Host = header[i+1]
			continue
		}
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	return w
}

func upload(t *testing.T, app http.Handler, data, options string, commit bool) importer.Result {
	t.Helper()
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	m.WriteField("options", options)
	if commit {
		m.WriteField("commit", "1")
	}
	f, _ := m.CreateFormFile("file", "x.csv")
	io.WriteString(f, data)
	m.Close()
	w := call(t, app, "POST", "/api/import", b.String(), "Content-Type", m.FormDataContentType())
	var r importer.Result
	if err := json.Unmarshal(w.Body.Bytes(), &r); w.Code != 200 || err != nil {
		t.Fatalf("import: %d %s", w.Code, w.Body)
	}
	return r
}

func TestOnlyTheAppItselfMayCall(t *testing.T) {
	app := newApp(t)
	for _, tc := range []struct {
		method, url string
		header      []string
		want        int
	}{
		{"GET", "/api/state", nil, 200},
		{"GET", "/api/state", []string{"Host", "localhost:8765"}, 200},
		{"GET", "/api/state", []string{"Host", "[::1]:8765"}, 200},
		{"GET", "/api/state", []string{"Host", "evil.example"}, 403},
		{"POST", "/api/quit", []string{"Origin", "http://evil.example"}, 403},
		{"POST", "/api/quit", []string{"Sec-Fetch-Site", "cross-site"}, 403},
	} {
		if w := call(t, app, tc.method, tc.url, "", tc.header...); w.Code != tc.want {
			t.Errorf("%s %s %v = %d, want %d", tc.method, tc.url, tc.header, w.Code, tc.want)
		}
	}
}

func TestImportPrintExport(t *testing.T) {
	app := newApp(t)
	const csv = "Disc ID,Artist/Author,Title\nA01,,<script>alert(1)</script>\nA20,Björk,Post\n"
	if r := upload(t, app, csv, `{"defaultType":"selector-100fx"}`, false); r.Added != 2 {
		t.Fatalf("preview %+v", r)
	}
	upload(t, app, csv, `{"defaultType":"selector-100fx"}`, true)

	w := call(t, app, "GET", "/print/unit/1?paper=legal&design=space", "")
	page := w.Body.String()
	if w.Code != 200 || !strings.Contains(page, "@page{size:355.60mm 215.90mm") || !strings.Contains(page, "Björk - Post") {
		t.Errorf("print = %d %.300s", w.Code, page)
	}
	if strings.Contains(page, "<script") {
		t.Error("a title was printed as markup")
	}
	a4 := call(t, app, "GET", "/print/unit/1?paper=a4&design=space", "").Body.String()
	if n := strings.Count(a4, `class="page"`); n != 2 || !strings.Contains(a4, `id="frame1"`) || strings.Contains(a4, `id="frame"`) {
		t.Errorf("A4 gave %d pages, or IDs that clash", n)
	}
	if w := call(t, app, "GET", "/print/unit/9", ""); w.Code != 404 {
		t.Errorf("print of a missing unit = %d", w.Code)
	}

	out := call(t, app, "GET", "/export.csv", "").Body.String()
	if r := upload(t, app, out, `{}`, true); r.Unchanged != 2 || r.Added+r.Conflicts != 0 {
		t.Errorf("importing our own export = %+v", r)
	}
	other := newApp(t)
	upload(t, other, out, `{}`, true)
	if again := call(t, other, "GET", "/export.csv", "").Body.String(); again != out {
		t.Errorf("round trip changed the export:\n%s\n%s", out, again)
	}
}

func TestUnitCapacityComesFromType(t *testing.T) {
	app := newApp(t)
	w := call(t, app, "POST", "/api/units", `{"label":"a","name":"x","type":"selector-50","capacity":999}`)
	if !strings.Contains(w.Body.String(), `"label":"A"`) || !strings.Contains(w.Body.String(), `"capacity":50`) {
		t.Errorf("unit = %s", w.Body)
	}
	if w := call(t, app, "PUT", "/api/units/1/discs/51", `{"title":"x"}`); w.Code != 400 {
		t.Errorf("slot past the end = %d", w.Code)
	}
	if w := call(t, app, "POST", "/api/units", `{"label":"B","name":"x","type":"nope"}`); w.Code != 400 {
		t.Errorf("unknown type = %d", w.Code)
	}
}

func TestMoveAndTable(t *testing.T) {
	app := newApp(t)
	upload(t, app, "Disc ID,Title\nA01,One\nA02,Two\nB01,Three\n", `{"defaultType":"selector-50"}`, true)
	for _, tc := range []struct {
		method, url, body string
		code              int
		want              string
	}{
		{"POST", "/api/units/1/move", `{"slots":[1,2],"toUnit":2,"toSlot":0,"preview":true}`, 200, "[2,3]"},
		{"POST", "/api/units/1/move", `{"slots":[1],"toUnit":2,"toSlot":1}`, 400, "B01 is not empty"},
		// An edit that cannot be moved must not be half done.
		{"PUT", "/api/units/1/discs/1", `{"title":"Changed","toUnit":2,"toSlot":1}`, 400, "B01 is not empty"},
		{"GET", "/api/units/1/discs", "", 200, `"title":"One"`},
		{"PUT", "/api/units/1/discs/1", `{"title":"Changed","toUnit":2,"toSlot":2}`, 200, "ok"},
		{"GET", "/api/units/2/discs", "", 200, `"title":"Changed"`},
		{"POST", "/api/units/2/space", `{"at":1,"count":49}`, 400, "not enough room"},
		{"POST", "/api/units/2/space", `{"at":1,"count":2}`, 200, `{"first":1,"last":2,"moved":2}`},
		{"POST", "/api/units/2/table", `{"slots":[3,4]}`, 200, "ok"},
		{"GET", "/api/state", "", 200, `"from":"B03"`},
		{"PUT", "/api/table/1/units/1/2", "", 400, "A02 is not empty"},
		{"PUT", "/api/table/1/units/1/9", "", 200, "ok"},
		{"DELETE", "/api/table/1", "", 404, "not found"},
	} {
		w := call(t, app, tc.method, tc.url, tc.body)
		if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) {
			t.Errorf("%s %s %s = %d %s", tc.method, tc.url, tc.body, w.Code, w.Body)
		}
	}
	// The export is the backup, so it must hold the disc on the table as well.
	out := call(t, app, "GET", "/export.csv", "").Body.String()
	if r := upload(t, app, out, `{}`, true); r.Unchanged != 3 || r.Added+r.Conflicts != 0 {
		t.Errorf("importing our own export = %+v", r)
	}
	other := newApp(t)
	if r := upload(t, other, out, `{}`, true); r.Added != 3 || len(r.Units) != 1 {
		t.Errorf("restoring a backup = %+v", r)
	}
	if again := call(t, other, "GET", "/export.csv", "").Body.String(); again != out {
		t.Errorf("round trip changed the export:\n%s\n%s", out, again)
	}
}

// A model of the user's own: picture size, printing, and a backup that finds
// the model again by its name.
func TestOwnModel(t *testing.T) {
	app := newApp(t)
	const box = `{"name":"Shoebox","capacity":60,"w":200,"h":120,"cols":3,"pages":2,"overview":true,"color":"#336699"}`
	if w := call(t, app, "POST", "/api/models", box); w.Code != 200 {
		t.Fatalf("model = %d %s", w.Code, w.Body)
	}
	if w := call(t, app, "POST", "/api/models", strings.Replace(box, `"cols":3`, `"cols":10`, 1)); w.Code != 400 || !strings.Contains(w.Body.String(), "too many") {
		t.Errorf("too narrow = %d %s", w.Code, w.Body)
	}
	pic := func(w, h int) string {
		var b bytes.Buffer
		png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)))
		return b.String()
	}
	for body, code := range map[string]int{pic(640, 400): 200, pic(641, 400): 400, "<svg onload='x'/>": 400} {
		if w := call(t, app, "PUT", "/api/models/shoebox/picture", body); w.Code != code {
			t.Errorf("picture = %d %s, want %d", w.Code, w.Body, code)
		}
	}
	if w := call(t, app, "GET", "/api/models/shoebox/picture", ""); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
		t.Errorf("picture = %d %s", w.Code, w.Header())
	}
	const csv = "Disc ID,Title\nA60,Last\n"
	upload(t, app, csv, `{"defaultType":"own-shoebox"}`, true)
	page := call(t, app, "GET", "/print/unit/1?design=black", "").Body.String()
	if n := strings.Count(page, `class="page"`); n != 3 || !strings.Contains(page, "#336699") || strings.Count(page, ">Last<") != 2 {
		t.Errorf("%d pages", n)
	}
	out := call(t, app, "GET", "/export.csv", "").Body.String()
	if !strings.Contains(out, "Shoebox") || strings.Contains(out, "own-") {
		t.Errorf("export: %s", out)
	}
	other := newApp(t)
	call(t, other, "POST", "/api/models", strings.Replace(box, "Shoebox", "Shoebox?", 1)) // takes the file name
	call(t, other, "POST", "/api/models", box)
	if r := upload(t, other, out, `{}`, true); r.Units[0].Type != "own-shoebox-2" {
		t.Errorf("imported as %s", r.Units[0].Type)
	}
	if w := call(t, app, "GET", "/print/model?capacity=60&w=200&h=120&cols=3&pages=2&color=%23000000", ""); w.Code != 200 {
		t.Errorf("preview = %d %s", w.Code, w.Body)
	}
	w := call(t, app, "GET", "/backup.zip", "")
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil || len(z.File) != 5 || !strings.HasPrefix(z.File[0].Name, "Discs 2") || !strings.Contains(w.Header().Get("Content-Disposition"), ".zip") {
		t.Errorf("backup = %d %v %v", w.Code, w.Header(), err)
	}
}

// The interface must work offline and under the content security policy, which
// Go tests cannot run but can check for the usual slips.
func TestInterfaceIsSelfContained(t *testing.T) {
	app := newApp(t)
	for _, f := range []string{"/", "/app.js", "/app.css", "/icons.svg", "/logo.svg", "/wordmark.svg", "/print.js", "/vendor/bulma.min.css", "/vendor/alpine-csp.min.js"} {
		w := call(t, app, "GET", f, "")
		if w.Code != 200 || w.Body.Len() == 0 {
			t.Errorf("%s: %d", f, w.Code)
		}
		if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") || strings.Contains(csp, "unsafe-eval") {
			t.Errorf("%s: policy %q", f, csp)
		}
	}
	page := call(t, app, "GET", "/", "").Body.String()
	for _, bad := range []string{"x-html", "://", "<iframe", " onclick"} {
		if strings.Contains(page, bad) {
			t.Errorf("index.html contains %q", bad)
		}
	}
	if strings.Index(page, `src="app.js"`) > strings.Index(page, `src="vendor/alpine-csp.min.js"`) {
		t.Error("app.js must load before Alpine")
	}
	// Every icon the page or script names must be in the sprite.
	icons := call(t, app, "GET", "/icons.svg", "").Body.String()
	for _, m := range regexp.MustCompile(`icons\.svg#([a-z-]+)"`).FindAllStringSubmatch(page, -1) {
		if !strings.Contains(icons, `id="`+m[1]+`"`) {
			t.Errorf("icon %q is missing", m[1])
		}
	}
	for _, typ := range sheet.Types() {
		if !strings.Contains(icons, `id="shape-`+typ.Shape+`"`) {
			t.Errorf("shape %q is missing", typ.Shape)
		}
	}
}

func TestWithoutACatalog(t *testing.T) {
	cat, docs := catalog.New(t.TempDir()), t.TempDir()
	t.Cleanup(func() { cat.Close() })
	app := New(cat, lookup.New(t.TempDir(), lookup.Real), "1.2.3", true, func() {}, &Pages{})
	if w := call(t, app, "GET", "/api/state", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"id":""`) || strings.Contains(w.Body.String(), `"units"`) {
		t.Errorf("state = %d %s", w.Code, w.Body)
	}
	for _, url := range []string{"/api/library", "/export.csv", "/backup.zip", "/print/unit/1"} {
		if w := call(t, app, "GET", url, ""); w.Code != 409 || !strings.Contains(w.Body.String(), "no catalog is open") {
			t.Errorf("%s = %d %s", url, w.Code, w.Body)
		}
	}
	switchCatalogs(t, app, docs)
	noFoldersForTheNetwork(t, cat)
}

// catalogInfo reads the answer to a change of catalog.
func catalogInfo(t *testing.T, w *httptest.ResponseRecorder) (i catalog.Info) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), &i); err != nil || w.Code != 200 || i.ID == "" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	return i
}

// switchCatalogs makes two catalogs in docs and goes between them.
func switchCatalogs(t *testing.T, app http.Handler, docs string) {
	t.Helper()
	folder := func(path string) string { b, _ := json.Marshal(path); return string(b) }
	one := catalogInfo(t, call(t, app, "POST", "/api/catalog/create", `{"folder":`+folder(docs)+`,"name":"One"}`))
	two := catalogInfo(t, call(t, app, "POST", "/api/catalog/create", `{"folder":`+folder(docs)+`,"name":"Two"}`))
	const unit = `{"label":"A","name":"x","type":"selector-50"}`
	if w := call(t, app, "POST", "/api/units", unit, "X-Catalog", one.ID); w.Code != 400 || !strings.Contains(w.Body.String(), "another catalog") {
		t.Errorf("a tab with the other catalog = %d %s", w.Code, w.Body)
	}
	if w := call(t, app, "POST", "/api/units", unit, "X-Catalog", two.ID); w.Code != 200 {
		t.Errorf("a tab with this catalog = %d %s", w.Code, w.Body)
	}
	if i := catalogInfo(t, call(t, app, "POST", "/api/catalog/open", `{"folder":`+folder(one.Open.Path)+`}`)); i.Open.Name != "One" {
		t.Errorf("opened %+v", i.Open)
	}
	if i := catalogInfo(t, call(t, app, "POST", "/api/catalog/forget", `{"folder":`+folder(two.Open.Path)+`}`)); len(i.Recent) != 1 {
		t.Errorf("recent %+v", i.Recent)
	}
	if w := call(t, app, "GET", "/api/folders?path="+url.QueryEscape(docs), ""); w.Code != 200 || strings.Count(w.Body.String(), `"catalog":true`) != 2 {
		t.Errorf("folders = %d %s", w.Code, w.Body)
	}
}

// When the network can reach the program, it must not show folders.
func noFoldersForTheNetwork(t *testing.T, cat *catalog.Catalogs) {
	t.Helper()
	open := New(cat, lookup.New(t.TempDir(), lookup.Real), "1.2.3", false, func() {}, &Pages{})
	for _, tc := range [][3]string{{"GET", "/api/folders", ""}, {"POST", "/api/catalog/open", `{}`}, {"POST", "/api/catalog/create", `{}`}, {"POST", "/api/catalog/forget", `{}`}} {
		if w := call(t, open, tc[0], tc[1], tc[2], "Host", "192.168.1.5"); w.Code != 403 {
			t.Errorf("%s from the network = %d", tc[1], w.Code)
		}
	}
	if w := call(t, open, "GET", "/api/state", "", "Host", "192.168.1.5"); w.Code != 200 || strings.Contains(w.Body.String(), "TestWithoutACatalog") {
		t.Errorf("state for the network = %d %.300s", w.Code, w.Body)
	}
}

// Every request that changes something, right and wrong.
func TestRequests(t *testing.T) {
	app := newApp(t)
	for _, tc := range []struct {
		method, url, body string
		code              int
		want              string
	}{
		{"POST", "/api/units", `{"label":"A","name":"x","type":"selector-50"}`, 200, `"id":1`},
		{"PUT", "/api/units/1", `{"label":"A","name":"y","type":"custom","capacity":7}`, 200, `"capacity":7`},
		{"PUT", "/api/units/x", `{}`, 400, "bad id"},
		{"PUT", "/api/units/1", `{`, 400, "error"},
		{"PUT", "/api/units/9", `{"label":"B","name":"y","type":"custom","capacity":7}`, 404, "not found"},
		{"PUT", "/api/units/1/discs/2", `{"title":"One","isNew":true}`, 200, "ok"},
		{"PUT", "/api/units/1/discs/2", `{"title":"Two","isNew":true}`, 400, "A02 is not empty"},
		{"PUT", "/api/units/1/discs/x", `{}`, 400, "bad slot"},
		{"PUT", "/api/units/1/discs/2", `[]`, 400, "error"},
		{"GET", "/api/library", "", 200, `"title":"One"`},
		{"DELETE", "/api/units/1/discs/2", "", 200, "ok"},
		{"DELETE", "/api/units/1/discs/2", "", 404, "not found"},
		{"DELETE", "/api/units/x/discs/2", "", 400, "bad id"},
		{"GET", "/api/units/9/discs", "", 404, "not found"},
		{"GET", "/api/units/x/discs", "", 400, "bad id"},
		{"POST", "/api/units/x/move", `{}`, 400, "bad id"},
		{"POST", "/api/units/1/move", ``, 400, "error"},
		{"POST", "/api/units/x/space", `{}`, 400, "bad id"},
		{"POST", "/api/units/1/space", ``, 400, "error"},
		{"POST", "/api/units/x/table", `{}`, 400, "bad id"},
		{"POST", "/api/units/1/table", ``, 400, "error"},
		{"PUT", "/api/table/x/units/1/2", "", 400, "bad loose"},
		{"PUT", "/api/table/1/units/x/2", "", 400, "bad id"},
		{"DELETE", "/api/table/x", "", 400, "bad id"},

		{"PUT", "/api/settings", `{"ui":"modern"}`, 200, "modern"},
		{"PUT", "/api/settings", `7`, 400, "error"},
		{"GET", "/api/state", "", 200, `"settings":{"ui":"modern"}`},
		{"GET", "/api/state", "", 200, `"version":"1.2.3"`},

		{"POST", "/api/categories", `{"name":"Vinyl"}`, 200, "9"},
		{"PUT", "/api/categories/9", `{"name":"LP","sameAs":0}`, 200, "9"},
		{"PUT", "/api/categories/x", `{"name":"LP"}`, 400, "bad id"},
		{"POST", "/api/categories", ``, 400, "error"},
		{"POST", "/api/categories/9/subcategories", `{"name":"Single"}`, 200, "ok"},
		{"POST", "/api/categories/9/subcategories", ``, 400, "error"},
		{"POST", "/api/categories/x/subcategories", `{}`, 400, "bad id"},
		{"GET", "/api/state", "", 200, `"name":"Single"`},
		{"POST", "/api/categories/9/restore", "", 400, "your own category"},
		{"DELETE", "/api/categories/9", "", 200, "ok"},
		{"DELETE", "/api/categories/9", "", 404, "not found"},
		{"POST", "/api/categories/restore", `{"reset":true}`, 200, "ok"},
		{"POST", "/api/categories/restore", ``, 400, "error"},

		{"POST", "/api/models", `[]`, 400, "error"},
		{"PUT", "/api/models/none", `{"name":"x","capacity":9,"w":200,"h":120,"cols":3,"pages":1,"color":"#000000"}`, 404, "not found"},
		{"POST", "/api/models", `{"id":"../../x","name":"Mine","capacity":9,"w":200,"h":120,"cols":3,"pages":1,"color":"#000000"}`, 200, `"id":"mine"`},
		{"GET", "/api/models/mine/picture", "", 404, "not found"},
		{"GET", "/api/models/..%2f..%2fdiscs/picture", "", 404, "not found"},
		{"DELETE", "/api/models/mine/picture", "", 200, "ok"},
		{"DELETE", "/api/models/mine", "", 200, "ok"},

		{"POST", "/api/import", "x", 400, "error"},
		{"GET", "/print/unit/x", "", 400, "bad id"},
		{"GET", "/print/unit/1?design=ink&sx=999&sy=98.5&ox=2&oy=-900&order=title&titleFirst=1&fullId=1&auto=1", "", 200, "print.js"},
		{"GET", "/print/ruler?paper=letter", "", 200, "150"},
		{"GET", "/print/ruler", "", 200, "@page{size:"},
		{"GET", "/print/model?capacity=0", "", 422, "number of discs"},
		{"GET", "/print/model?capacity=9&w=420&h=420&cols=3&pages=1&color=%23000000", "", 422, "does not fit"},
		{"GET", "/nothing", "", 404, ""},
		{"GET", "/notices.txt", "", 200, "GNU AFFERO GENERAL PUBLIC LICENSE"},
		{"GET", "/notices.txt", "", 200, "Caleb Porzio"},
		{"DELETE", "/api/units/1", "", 200, "ok"},
		{"GET", "/api/ping", "", 200, AppName},
	} {
		w := call(t, app, tc.method, tc.url, tc.body)
		if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) {
			t.Errorf("%s %s %s = %d %.300s", tc.method, tc.url, tc.body, w.Code, w.Body)
		}
	}
	if w := call(t, app, "PUT", "/api/settings", `{"x":"`+strings.Repeat("x", maxUpload)+`"}`); w.Code != 413 || !strings.Contains(w.Body.String(), "limit is 20 MB") {
		t.Errorf("a huge request = %d", w.Code)
	}
}

// A unit whose model file was taken away must say so, not print another sheet.
func TestMissingModel(t *testing.T) {
	cat := catalog.New(t.TempDir())
	t.Cleanup(func() { cat.Close() })
	if err := cat.Create(t.TempDir(), "x"); err != nil {
		t.Fatal(err)
	}
	app := New(cat, lookup.New(t.TempDir(), lookup.Real), "1.2.3", true, func() {}, &Pages{})
	call(t, app, "POST", "/api/models", `{"name":"Mine","capacity":9,"w":200,"h":120,"cols":3,"pages":1,"color":"#000000"}`)
	upload(t, app, "Disc ID,Title\nA01,Kept\n", `{"defaultType":"own-mine"}`, true)
	if err := os.Remove(filepath.Join(cat.Info().Open.Path, "models", "mine.json")); err != nil {
		t.Fatal(err)
	}
	if w := call(t, app, "GET", "/print/unit/1", ""); w.Code != 400 || !strings.Contains(w.Body.String(), "mine.json") {
		t.Errorf("print = %d %s", w.Code, w.Body)
	}
	if out := call(t, app, "GET", "/export.csv", "").Body.String(); !strings.Contains(out, "Kept") {
		t.Errorf("export: %s", out)
	}
	if w := call(t, app, "PUT", "/api/units/1", `{"label":"A","name":"x","type":"selector-50"}`); w.Code != 200 {
		t.Errorf("another model = %d %s", w.Code, w.Body)
	}
}

func TestQuit(t *testing.T) {
	done := make(chan bool)
	app := New(catalog.New(t.TempDir()), lookup.New(t.TempDir(), lookup.Real), "1.2.3", true, func() { close(done) }, &Pages{})
	if w := call(t, app, "POST", "/api/quit", ""); w.Code != 200 {
		t.Fatalf("quit = %d", w.Code)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("the program did not stop")
	}
}

func TestLoopbackAddr(t *testing.T) {
	for addr, want := range map[string]bool{"127.0.0.1:80": true, "[::1]:80": true, "localhost:80": true, "0.0.0.0:80": false, ":80": false, "192.168.1.2:80": false, "x": false} {
		if LoopbackAddr(addr) != want {
			t.Errorf("%s: %v", addr, !want)
		}
	}
}
