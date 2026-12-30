package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gundestrup/DiscSelector-flow/internal/catalog"
	"github.com/gundestrup/DiscSelector-flow/internal/lookup"
	"github.com/gundestrup/DiscSelector-flow/internal/store"
)

// withSources is an app with a stand-in for TMDB and Discogs, and the folder of
// its catalog.
func withSources(t *testing.T, loopback bool) (http.Handler, string) {
	t.Helper()
	var cover bytes.Buffer
	pic := image.NewRGBA(image.Rect(0, 0, 342, 513))
	for i := range pic.Pix {
		pic.Pix[i] = 200
	}
	if err := jpeg.Encode(&cover, pic, nil); err != nil {
		t.Fatal(err)
	}
	answers := map[string]string{
		"/3/authentication":  `{}`,
		"/3/search/movie":    `{"results":[{"id":603,"title":"The Matrix","release_date":"1999-03-31"}]}`,
		"/3/movie/603":       `{"title":"The Matrix","release_date":"1999-03-31","poster_path":"/x.jpg","credits":{"cast":[{"name":"Keanu </script> Reeves"}]}}`,
		"/3/tv/1":            `{"name":"No cover"}`,
		"/t/p/w342/x.jpg":    cover.String(),
		"/database/search":   `{"results":[]}`,
		"/masters/2":         `{"title":"Nevermind","year":1991}`,
		"/3/movie/500500500": `{`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a, ok := answers[r.URL.Path]; ok {
			fmt.Fprint(w, a)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	cat, folder := catalog.New(t.TempDir()), t.TempDir()
	t.Cleanup(func() { cat.Close() })
	if err := cat.Create(folder, "Discs"); err != nil {
		t.Fatal(err)
	}
	find := lookup.New(t.TempDir(), lookup.Addresses{TMDB: srv.URL + "/3", TMDBImages: srv.URL + "/t/p/", Discogs: srv.URL, DiscogsImages: srv.URL + "/i/"})
	return New(cat, find, "1.2.3", loopback, func() {}, &Pages{}), filepath.Join(folder, "Discs")
}

const list = "Disc ID,Artist/Author,Title,Category\n" +
	"A01,,The Matrix (1999),DVD\nA02,,Some Show s01,DVD\nA03,,Some Show s02,DVD\nA04,Nirvana,Nevermind,Music\nA05,,Windows 95,Software\nB01,,\"<b>Bold</b> & \"\"quoted\"\"\",DVD\n"

func get[T any](t *testing.T, app http.Handler, method, url, body string) T {
	t.Helper()
	var v T
	w := call(t, app, method, url, body)
	if err := json.Unmarshal(w.Body.Bytes(), &v); w.Code != 200 || err != nil {
		t.Fatalf("%s %s: %d %s", method, url, w.Code, w.Body)
	}
	return v
}

func TestLookup(t *testing.T) {
	app, folder := withSources(t, true)
	upload(t, app, list, `{}`, true)
	enterKeys(t, app, folder)
	todo := listToLookUp(t, app)
	takeWhatIsFound(t, app, todo)
	serveCovers(t, app, folder)
	dropLinks(t, app)
}

// wanter checks the code of an answer and a text in it.
func wanter(t *testing.T, app http.Handler) func(method, url, body string, code int, text string) {
	return func(method, url, body string, code int, text string) {
		t.Helper()
		if w := call(t, app, method, url, body); w.Code != code || !strings.Contains(w.Body.String(), text) {
			t.Errorf("%s %s = %d %s, want %d %q", method, url, w.Code, w.Body, code, text)
		}
	}
}

// waitingItem is one title that waits to be looked up.
type waitingItem struct {
	Key, Name string
	Query     lookup.Query
	Discs     []store.DiscRef
}

func enterKeys(t *testing.T, app http.Handler, folder string) {
	t.Helper()
	wants := wanter(t, app)

	// Without keys there is nothing to do, and the user is told where to go.
	wants("GET", "/api/lookup/todo", "", 200, "[]")
	wants("POST", "/api/lookup/find", `{"kind":"movie","title":"x"}`, 502, "Set up")
	wants("PUT", "/api/sources/tmdb", `{"tmdb":""}`, 502, "enter the key")
	wants("PUT", "/api/sources/tmdb", `{`, 400, "")
	wants("PUT", "/api/sources/imdb", `{"tmdb":"x"}`, 404, "")
	w := call(t, app, "PUT", "/api/sources/tmdb", `{"tmdb":"my-secret-key"}`)
	if w.Code != 200 || strings.Contains(w.Body.String(), "secret") {
		t.Fatalf("key = %d %s", w.Code, w.Body)
	}
	// A key belongs to the user, not to the catalog, which may be given away.
	db, err := os.ReadFile(filepath.Join(folder, store.DBFile))
	if err != nil || bytes.Contains(db, []byte("my-secret-key")) {
		t.Errorf("the key is in the catalog: %v", err)
	}
}

func listToLookUp(t *testing.T, app http.Handler) []waitingItem {
	t.Helper()
	wants := wanter(t, app)
	todo := get[[]waitingItem](t, app, "GET", "/api/lookup/todo", "")
	if len(todo) != 3 || todo[0].Query.Title != "The Matrix" || len(todo[1].Discs) != 2 {
		t.Fatalf("to do without Discogs: %+v", todo)
	}
	wants("PUT", "/api/sources/discogs", `{"discogsToken":"t"}`, 200, `"discogs":true`)
	if todo = get[[]waitingItem](t, app, "GET", "/api/lookup/todo", ""); len(todo) != 4 || todo[2].Name != "Nirvana - Nevermind" {
		t.Fatalf("to do: %+v", todo)
	}
	return todo
}

func takeWhatIsFound(t *testing.T, app http.Handler, todo []waitingItem) {
	t.Helper()
	wants := wanter(t, app)
	wants("POST", "/api/lookup/guess", `{"title":"Some Show s02","category":"DVD"}`, 200, `"title":"Some Show"`)
	wants("POST", "/api/lookup/find", `{`, 400, "")
	found := get[lookup.Found](t, app, "POST", "/api/lookup/find", `{"kind":"movie","title":"The Matrix","year":1999}`)
	if found.Sure != "movie-603" {
		t.Errorf("found %+v", found)
	}
	take := func(key string, discs []store.DiscRef) string {
		b, _ := json.Marshal(map[string]any{"key": key, "discs": discs})
		return string(b)
	}
	if i := get[store.Info](t, app, "POST", "/api/lookup/take", take("movie-603", todo[0].Discs)); i.Title != "The Matrix" || !i.Cover || i.Fetched == 0 {
		t.Errorf("taken: %+v", i)
	}
	wants("POST", "/api/lookup/take", take("tv-1", todo[1].Discs), 200, `"cover":false`)
	wants("POST", "/api/lookup/take", take("master-2", todo[2].Discs), 200, "Nevermind")
	wants("POST", "/api/lookup/take", take("tv-404", todo[1].Discs), 502, "does not have")
	wants("POST", "/api/lookup/take", take("movie-500500500", todo[1].Discs), 502, "does not understand")
	wants("POST", "/api/lookup/take", take("movie-603", []store.DiscRef{{UnitID: 1, Slot: 1, Title: "Another"}}), 400, "changed in the meantime")
	wants("POST", "/api/lookup/take", `{`, 400, "")
	if w := call(t, app, "POST", "/api/lookup/take", take("tv-1", todo[1].Discs), "X-Catalog", "old"); w.Code != 400 || !strings.Contains(w.Body.String(), "another catalog") {
		t.Errorf("for another catalog = %d %s", w.Code, w.Body)
	}
	if infos := get[map[string]store.Info](t, app, "GET", "/api/infos", ""); len(infos) != 3 {
		t.Errorf("known: %+v", infos)
	}
	if todo = get[[]waitingItem](t, app, "GET", "/api/lookup/todo", ""); len(todo) != 1 {
		t.Errorf("left to do: %+v", todo)
	}
}

func serveCovers(t *testing.T, app http.Handler, folder string) {
	t.Helper()
	wants := wanter(t, app)
	w := call(t, app, "GET", "/covers/movie-603", "")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("cover = %d %v", w.Code, w.Header())
	}
	wants("GET", "/covers/tv-1", "", 404, "")
	if err := os.WriteFile(filepath.Join(folder, store.CoverDir, "tv-1.jpg"), []byte("<script>"), 0o600); err != nil {
		t.Fatal(err)
	}
	wants("GET", "/covers/tv-1", "", 415, "not a picture")
}

func dropLinks(t *testing.T, app http.Handler) {
	t.Helper()
	wants := wanter(t, app)

	// An import that brings another title to a slot takes the old link away.
	upload(t, app, "Disc ID,Title\nA01,Something else\nA02,Some Show s01\n", `{"overwrite":true}`, true)
	if infos := get[map[string]store.Info](t, app, "GET", "/api/infos", ""); len(infos) != 2 {
		t.Errorf("known after the import: %+v", infos)
	}
	wants("POST", "/api/lookup/unlink", `{`, 400, "")
	wants("POST", "/api/lookup/unlink", `[{"unitId":1,"slot":4,"title":"Nevermind"}]`, 200, "1")
	wants("DELETE", "/api/lookup/imdb", "", 404, "")
	wants("DELETE", "/api/lookup/discogs", "", 200, "ok")
	wants("DELETE", "/api/lookup/tmdb", "", 200, "ok")
	wants("GET", "/api/infos", "", 200, "{}")
	wants("DELETE", "/api/sources/tmdb", "", 200, `"tmdb":false`)
}

func TestKeysAreForThisComputerOnly(t *testing.T) {
	app, _ := withSources(t, false)
	for _, method := range []string{"PUT", "DELETE"} {
		if w := call(t, app, method, "/api/sources/tmdb", `{"tmdb":"x"}`); w.Code != 403 {
			t.Errorf("%s from elsewhere = %d %s", method, w.Code, w.Body)
		}
	}
}

func TestPhonePage(t *testing.T) {
	app, _ := withSources(t, true)
	upload(t, app, list, `{}`, true)
	call(t, app, "PUT", "/api/sources/tmdb", `{"tmdb":"x"}`)
	if w := call(t, app, "GET", "/phone.html", ""); strings.Contains(w.Body.String(), `"logo"`) {
		t.Error("the logo of TMDB without any of its data")
	}
	if w := call(t, app, "POST", "/api/lookup/take", `{"key":"movie-603","discs":[{"unitId":1,"slot":1,"title":"The Matrix (1999)"}]}`); w.Code != 200 {
		t.Fatalf("take = %d %s", w.Code, w.Body)
	}
	call(t, app, "POST", "/api/units/1/table", `{"slots":[5]}`)
	for _, covers := range []string{"0", "1"} {
		checkPhonePage(t, app, covers)
	}
}

func checkPhonePage(t *testing.T, app http.Handler, covers string) {
	t.Helper()
	w := call(t, app, "GET", "/phone.html?covers="+covers, "")
	page := w.Body.String()
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Disposition"), ".html") {
		t.Fatalf("phone page = %d %v", w.Code, w.Header())
	}
	if !strings.Contains(page, "script-src 'sha256-") || !strings.Contains(page, "style-src 'sha256-") || strings.Contains(page, "unsafe-inline") {
		t.Error("the phone page does not name its script and style by hash")
	}
	if n := strings.Count(page, "</script>"); n != 2 { // a title cannot end one early
		t.Errorf("%d ends of a script", n)
	}
	if !strings.Contains(page, "<b>B01</b> &lt;b&gt;Bold&lt;/b&gt; &amp;") || !strings.Contains(page, "<h2>On the table</h2>") || strings.Contains(page, "<!--LIST-->") {
		t.Error("the plain list is wrong")
	}
	checkPhoneData(t, page, covers)
}

func checkPhoneData(t *testing.T, page, covers string) {
	t.Helper()
	m := regexp.MustCompile(`(?s)id="data">(.*?)</script>`).FindStringSubmatch(page)
	var data struct {
		Discs []phoneDisc
		Infos map[string]phoneInfo
		Logo  string
	}
	if m == nil || json.Unmarshal([]byte(m[1]), &data) != nil {
		t.Fatal("the data cannot be read")
	}
	if len(data.Discs) != 6 || data.Discs[0].ID != "A01" || data.Discs[5].Unit != "On the table" || data.Infos["movie-603"].Title != "The Matrix" {
		t.Errorf("data: %+v", data)
	}
	if !strings.HasPrefix(data.Logo, "data:image/svg+xml;base64,") {
		t.Errorf("logo = %.40q", data.Logo)
	}
	if pic := data.Infos["movie-603"].Picture; strings.HasPrefix(pic, "data:image/jpeg;base64,") != (covers == "1") || len(pic) > 8000 {
		t.Errorf("covers=%s: a picture of %d bytes", covers, len(pic))
	}
}

func TestSmallPicture(t *testing.T) {
	if smallPicture([]byte("x")) != "" {
		t.Error("made a picture out of nothing")
	}
	var b bytes.Buffer
	src := image.NewRGBA(image.Rect(0, 0, 500, 2)) // so flat that there is less than a row
	for x := range 500 {
		src.Set(x, 0, color.White)
	}
	if err := jpeg.Encode(&b, src, nil); err != nil {
		t.Fatal(err)
	}
	if smallPicture(b.Bytes()) == "" {
		t.Error("a flat picture is refused")
	}
}
