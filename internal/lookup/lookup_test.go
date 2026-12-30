package lookup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// sources is a stand-in for both servers. answers go by path; the requests
// that came in are kept.
type sources struct {
	*Client
	answers map[string]string
	asked   []*http.Request
	fail    func(w http.ResponseWriter) bool
}

func fake(t *testing.T) *sources {
	t.Helper()
	s := &sources{answers: map[string]string{"/3/authentication": `{"success":true}`, "/database/search": `{"results":[]}`}}
	var cover bytes.Buffer
	if err := jpeg.Encode(&cover, image.NewGray(image.Rect(0, 0, 20, 30)), nil); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.asked = append(s.asked, r)
		if s.fail != nil && s.fail(w) {
			return
		}
		switch a, ok := s.answers[r.URL.Path]; {
		case ok:
			fmt.Fprint(w, a)
		case strings.HasSuffix(r.URL.Path, "/good.jpg"):
			_, _ = w.Write(cover.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	s.Client = New(filepath.Join(t.TempDir(), "settings"), Addresses{TMDB: srv.URL + "/3", TMDBImages: srv.URL + "/t/p/", Discogs: srv.URL, DiscogsImages: srv.URL + "/i/"})
	s.tmdb.gap, s.discogs.gap = 0, 0
	return s
}

func withKeys(t *testing.T) *sources {
	t.Helper()
	s := fake(t)
	if err := errors.Join(s.SetKeys(t.Context(), TMDB, Keys{TMDB: "short"}), s.SetKeys(t.Context(), Discogs, Keys{DiscogsToken: "token"})); err != nil {
		t.Fatal(err)
	}
	s.asked = nil
	return s
}

func wants(t *testing.T, err error, text string) {
	t.Helper()
	var p *Problem
	if !errors.As(err, &p) || !strings.Contains(err.Error(), text) {
		t.Errorf("got %v, want a problem with %q", err, text)
	}
}

func TestKeys(t *testing.T) {
	s := fake(t)
	refusedKeys(t, s)
	everyKindOfKey(t, s)
	keysAreKeptAndDropped(t, s)
	unusableSettingsFolder(t, s)
}

func refusedKeys(t *testing.T, s *sources) {
	t.Helper()
	ctx := t.Context()
	_, err := s.Find(ctx, Query{Kind: "movie", Title: "x"})
	wants(t, err, "TMDB key first")
	_, err = s.Find(ctx, Query{Kind: "music", Title: "x"})
	wants(t, err, "Discogs token first")
	wants(t, s.SetKeys(ctx, TMDB, Keys{TMDB: "  "}), "enter the key")
	wants(t, s.SetKeys(ctx, Discogs, Keys{DiscogsKey: "only half"}), "enter the key")
	wants(t, s.SetKeys(ctx, "other", Keys{TMDB: "x"}), "enter the key")

	s.fail = func(w http.ResponseWriter) bool { w.WriteHeader(http.StatusUnauthorized); return true }
	wants(t, s.SetKeys(ctx, TMDB, Keys{TMDB: "wrong"}), "does not accept your key")
	if h := s.Has(); h[TMDB] || h[Discogs] {
		t.Errorf("a refused key was kept: %v", h)
	}
	s.fail = nil
}

func everyKindOfKey(t *testing.T, s *sources) {
	t.Helper()
	ctx := t.Context()
	for _, x := range []struct {
		source      string
		keys        Keys
		auth, query string
	}{
		{TMDB, Keys{TMDB: " short "}, "", "api_key=short"},
		{TMDB, Keys{TMDB: "Bearer a.long.one"}, "Bearer a.long.one", ""},
		{Discogs, Keys{DiscogsKey: "k", DiscogsSecret: "s"}, "Discogs key=k, secret=s", ""},
		{Discogs, Keys{DiscogsToken: "tok"}, "Discogs token=tok", ""},
	} {
		s.asked = nil
		if err := s.SetKeys(ctx, x.source, x.keys); err != nil {
			t.Fatal(err)
		}
		r := s.asked[0]
		if r.Header.Get("Authorization") != x.auth || !strings.Contains(r.URL.RawQuery, x.query) || r.UserAgent() != "DiscSelector" {
			t.Errorf("%+v: asked with %q %q %q", x.keys, r.Header.Get("Authorization"), r.URL.RawQuery, r.UserAgent())
		}
	}
}

func keysAreKeptAndDropped(t *testing.T, s *sources) {
	t.Helper()
	fi, err := os.Stat(s.file)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("others can read the keys: %v", fi.Mode())
	}
	if again := New(filepath.Dir(s.file), s.at); !again.Has()[TMDB] || !again.Has()[Discogs] {
		t.Error("the keys are gone after a restart")
	}
	if err := errors.Join(s.DropKeys(TMDB), s.DropKeys(Discogs), s.DropKeys(Discogs)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.file); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file with the keys is still there: %v", err)
	}
}

// The settings folder may be unusable.
func unusableSettingsFolder(t *testing.T, s *sources) {
	t.Helper()
	ctx := t.Context()
	bad := New(filepath.Join(t.TempDir(), "file"), s.at)
	if err := os.WriteFile(filepath.Dir(bad.file), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := bad.SetKeys(ctx, TMDB, Keys{TMDB: "x"}); err == nil || bad.Has()[TMDB] {
		t.Errorf("a key that could not be saved counts as set: %v", err)
	}
}

func TestProblems(t *testing.T) {
	ctx := t.Context()
	s := withKeys(t)
	q := Query{Kind: "movie", Title: "x"}
	code, after := 0, ""
	s.fail = func(w http.ResponseWriter) bool {
		w.Header().Set("Retry-After", after)
		w.WriteHeader(code)
		return true
	}
	for c, want := range map[int]string{403: "does not accept", 404: "does not have", 500: "(500)", 302: "(302)"} {
		code = c
		_, err := s.Find(ctx, q)
		wants(t, err, want)
	}
	s.asked, code, after = nil, 429, "0"
	_, err := s.Find(ctx, q)
	wants(t, err, "too many requests")
	if len(s.asked) != 3 {
		t.Errorf("asked %d times", len(s.asked))
	}
	// Waiting must end when the user goes away.
	after = "50"
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if _, err := s.Find(short, q); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("while waiting: %v", err)
	}
	s.tmdb.hold(0)
	if retryAfter("x") != 20*time.Second || retryAfter("9999") != longest || retryAfter("-5") != 0 {
		t.Error("bad waiting times")
	}

	s.fail = nil
	s.answers["/3/search/movie"] = "<html>"
	_, err = s.Find(ctx, q)
	wants(t, err, "does not understand")
	_, err = s.Find(ctx, Query{Kind: "movie", Title: " "})
	wants(t, err, "enter a title")
	_, _, err = s.Fetch(ctx, "movie-../../x")
	wants(t, err, "not known")
	for _, key := range []string{"movie-1", "tv-1", "release-1"} {
		_, _, err = s.Fetch(ctx, key)
		wants(t, err, "does not have")
	}
	// The address of a request can hold the key, so no error may show it.
	s.at.TMDB = "http://127.0.0.1:1"
	_, err = s.Find(ctx, q)
	wants(t, err, "cannot be reached")
	s.at.TMDB = "http://bad host"
	_, err = s.Find(ctx, q)
	wants(t, err, "cannot be used")
	if strings.Contains(err.Error(), "short") {
		t.Errorf("shows the key: %v", err)
	}
	if _, err := s.fetch(ctx, "x", &pace{}, s.at.Discogs+"/database/search", http.Header{}, 3); err == nil {
		t.Error("an endless answer was taken")
	}
	ended, stop := context.WithCancel(ctx)
	stop()
	if _, err := s.picture(ended, "x", "http://127.0.0.1:1/"); !errors.Is(err, context.Canceled) {
		t.Errorf("after the end: %v", err)
	}
	if _, err := (&sources{Client: s.Client}).fetch(ended, "x", &pace{}, s.at.Discogs, http.Header{}, 3); !errors.Is(err, context.Canceled) {
		t.Errorf("after the end: %v", err)
	}
}

func TestPace(t *testing.T) {
	p := pace{gap: 20 * time.Millisecond}
	start := time.Now()
	for range 4 {
		if err := p.wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d < 60*time.Millisecond {
		t.Errorf("4 requests in %v", d)
	}
}

func TestVideo(t *testing.T) {
	ctx := t.Context()
	s := withKeys(t)
	s.answers["/3/search/movie"] = `{"results":[
		{"id":604,"title":"The Matrix Reloaded","original_title":"The Matrix Reloaded","release_date":"2003-05-15","poster_path":null,"vote_count":9000},
		{"id":603,"title":"The Matrix","original_title":"The Matrix","release_date":"1999-03-31","overview":"Neo.","poster_path":"/good.jpg","vote_count":25000}]}`
	s.answers["/3/movie/603"] = `{"id":603,"title":"The Matrix","original_title":"The Matrix","release_date":"1999-03-31","runtime":136,"overview":"Neo.",
		"poster_path":"/good.jpg","vote_average":8.217,"genres":[{"name":"Action"},{"name":"Science Fiction"}],"production_companies":[{"name":"Village"},{"name":""}],
		"production_countries":[{"name":"Australia"}],"credits":{"cast":[{"name":"Keanu Reeves","character":"Neo"}],
		"crew":[{"name":"Lana Wachowski","job":"Director"},{"name":"X","job":"Editor"},{"name":"Lilly Wachowski","job":"Director"}]}}`
	f, err := s.Find(ctx, Query{Kind: "video", Title: "Matrix", Year: 1999})
	if err != nil || f.Sure != "movie-603" || len(f.List) != 2 || f.List[0].Key != "movie-603" || !strings.HasSuffix(f.List[0].Thumb, "/t/p/w92/good.jpg") || f.List[1].Thumb != "" {
		t.Fatalf("found %+v, %v", f, err)
	}
	i, cover, err := s.Fetch(ctx, "movie-603")
	if err != nil || len(cover) == 0 {
		t.Fatalf("%d bytes, %v", len(cover), err)
	}
	b, _ := json.Marshal(i)
	if want := `{"key":"movie-603","title":"The Matrix","by":"Lana Wachowski, Lilly Wachowski","year":1999,"genres":["Action","Science Fiction"],"about":"Neo.",` +
		`"cast":[{"name":"Keanu Reeves","role":"Neo"}],"minutes":136,"studio":"Village","country":"Australia","rating":8.2,"url":"https://www.themoviedb.org/movie/603","cover":false,"fetched":0}`; string(b) != want {
		t.Errorf("film:\n%s\nwant:\n%s", b, want)
	}

	s.answers["/3/search/tv"] = `{"results":[{"id":1396,"name":"Breaking Bad","original_name":"Breaking Bad","first_air_date":"2008-01-20"}]}`
	s.answers["/3/tv/1396"] = `{"name":"Breaking Bad","original_name":"Andet navn","first_air_date":"2008-01-20","created_by":[{"name":"Vince Gilligan"}],
		"number_of_seasons":5,"number_of_episodes":62,"episode_run_time":[45],"poster_path":"/broken.jpg"}`
	s.answers["/t/p/w342/broken.jpg"] = "no picture"
	f, err = s.Find(ctx, Query{Kind: "tv", Title: "Breaking Bad"})
	if err != nil || f.Sure != "tv-1396" {
		t.Fatalf("found %+v, %v", f, err)
	}
	i, cover, err = s.Fetch(ctx, f.Sure)
	if err != nil || cover != nil || i.Seasons != 5 || i.Episodes != 62 || i.Minutes != 45 || i.By != "Vince Gilligan" || i.Original != "Andet navn" {
		t.Errorf("series: %+v, %d bytes, %v", i, len(cover), err)
	}

	// "Rainy Season 2" is a film, although it looks like a season.
	s.answers["/3/search/movie"] = `{"results":[{"id":9,"title":"Rainy Season 2","original_title":"Rainy Season 2","release_date":"2008-09-24"}]}`
	if f, err = s.Find(ctx, Guess("", "Rainy Season 2", "DVD", "")); err != nil || f.Sure != "movie-9" {
		t.Errorf("found %+v, %v", f, err)
	}
	// Nothing certain: both kinds are offered.
	if f, err = s.Find(ctx, Query{Kind: "video", Title: "Something else"}); err != nil || f.Sure != "" || len(f.List) != 2 {
		t.Errorf("found %+v, %v", f, err)
	}
	if f, err = s.Find(ctx, Query{Kind: "tv", Title: "Breaking Bad", Whole: "Breaking Bad season 1"}); err != nil || f.Sure != "tv-1396" {
		t.Errorf("found %+v, %v", f, err)
	}
	delete(s.answers, "/3/search/tv")
	_, err = s.Find(ctx, Query{Kind: "tv", Title: "x"})
	wants(t, err, "does not have")
	delete(s.answers, "/3/search/movie")
	_, err = s.Find(ctx, Query{Kind: "tv", Title: "x", Whole: "x season 2"})
	wants(t, err, "does not have")
}

func TestMusic(t *testing.T) {
	s := withKeys(t)
	findAlbums(t, s)
	findTwoThatMightBeIt(t, s)
	findByBarcodeOrArtist(t, s)
	fetchAlbums(t, s)
}

func findAlbums(t *testing.T, s *sources) {
	t.Helper()
	ctx := t.Context()
	images := s.at.DiscogsImages
	s.answers["/database/search"] = `{"results":[{"id":13814,"title":"Nirvana (2) - Nevermind","year":"1991","genre":["Rock"],"thumb":"` + images + `good.jpg","format":["CD","Album"],"country":"US","label":["DGC","Other"],"catno":"DGCD-24425"}]}`
	f, err := s.Find(ctx, Query{Kind: "music", Artist: "Nirvana", Title: "Nevermind"})
	if err != nil || f.Sure != "master-13814" || len(f.List) != 1 || f.List[0].By != "Nirvana" || f.List[0].Year != 1991 || f.List[0].Detail != "Rock" || f.List[0].Thumb == "" {
		t.Fatalf("found %+v, %v", f, err)
	}
	if q := s.asked[0].URL.Query(); q.Get("artist") != "Nirvana" || q.Get("release_title") != "Nevermind" || q.Get("type") != "master" {
		t.Errorf("asked %v", q)
	}
}

// Two that might be it, so neither is taken for sure.
func findTwoThatMightBeIt(t *testing.T, s *sources) {
	t.Helper()
	f, err := s.Find(t.Context(), Query{Kind: "music", Title: "Something else"})
	if err != nil || f.Sure != "" || len(f.List) != 2 || f.List[1].Key != "release-13814" || f.List[1].Detail != "CD, Album · US · DGC · DGCD-24425" {
		t.Errorf("found %+v, %v", f, err)
	}
}

func findByBarcodeOrArtist(t *testing.T, s *sources) {
	t.Helper()
	ctx := t.Context()
	s.asked = nil
	_, err := s.Find(ctx, Query{Kind: "music", Title: "0720642-442524"})
	if err != nil || len(s.asked) != 1 || s.asked[0].URL.Query().Get("barcode") != "0720642442524" {
		t.Errorf("by barcode: %v, %v", s.asked, err)
	}
	s.asked = nil
	if _, err = s.Find(ctx, Query{Kind: "music", Artist: "Nirvana"}); err != nil || s.asked[0].URL.Query().Has("release_title") {
		t.Errorf("by artist: %v", err)
	}
	s.answers["/database/search"] = `{"results":[{"id":1,"title":"No artist","year":1991,"thumb":"https://elsewhere.example/x.jpg"}]}`
	if f, err := s.Find(ctx, Query{Kind: "music", Title: "x"}); err != nil || f.List[0].Title != "No artist" || f.List[0].Year != 1991 || f.List[0].Thumb != "" {
		t.Errorf("found %+v, %v", f, err)
	}
}

func fetchAlbums(t *testing.T, s *sources) {
	t.Helper()
	ctx := t.Context()
	images := s.at.DiscogsImages

	s.answers["/releases/5"] = `{"title":"Duets","year":1995,"country":"Europe","artists":[{"name":"A (3)","join":"&"},{"name":"B","join":","},{"name":"C"}],
		"labels":[{"name":"Label (2)","catno":"X 1"}],"formats":[{"name":"CD","qty":"1","descriptions":["Album"]}],"genres":["Pop"],"styles":["Ballad"],
		"tracklist":[{"position":"1","title":"One","duration":"3:01"}],
		"images":[{"type":"secondary","uri":"` + images + `bad.jpg"},{"type":"primary","uri":"` + images + `good.jpg"},{"type":"primary","uri":"http://elsewhere.example/x.jpg"}]}`
	i, cover, err := s.Fetch(ctx, "release-5")
	if err != nil || len(cover) == 0 {
		t.Fatalf("%d bytes, %v", len(cover), err)
	}
	b, _ := json.Marshal(i)
	if want := `{"key":"release-5","title":"Duets","by":"A \u0026 B, C","year":1995,"genres":["Pop","Ballad"],"tracks":[{"position":"1","title":"One","length":"3:01"}],` +
		`"studio":"Label · X 1","country":"Europe","format":"CD, Album","url":"https://www.discogs.com/release/5","cover":false,"fetched":0}`; string(b) != want {
		t.Errorf("album:\n%s\nwant:\n%s", b, want)
	}
	s.answers["/masters/6"] = `{"title":"Plain","year":0}`
	if i, cover, err = s.Fetch(ctx, "master-6"); err != nil || cover != nil || i.Title != "Plain" {
		t.Errorf("%+v, %d bytes, %v", i, len(cover), err)
	}
	delete(s.answers, "/database/search")
	_, err = s.Find(ctx, Query{Kind: "music", Title: "x"})
	wants(t, err, "does not have")
}
