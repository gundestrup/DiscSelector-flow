package web

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gundestrup/DiscSelector-flow/internal/catalog"
	"github.com/gundestrup/DiscSelector-flow/internal/lookup"
)

func TestPages(t *testing.T) {
	gone := make(chan struct{}, 1)
	p := &Pages{Grace: 200 * time.Millisecond, Gone: func() { gone <- struct{}{} }}
	srv := httptest.NewServer(http.HandlerFunc(p.alive))
	defer srv.Close()
	open := func() context.CancelFunc {
		ctx, closePage := context.WithCancel(t.Context())
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := resp.Body.Read(make([]byte, 1)); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return closePage
	}
	quiet := func(why string) {
		select {
		case <-gone:
			t.Fatal("gone " + why)
		case <-time.After(500 * time.Millisecond):
		}
	}
	quiet("before a page was opened")
	open()() // reloaded
	second := open()
	quiet("while a page is open")
	second()
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Fatal("never gone")
	}
}

// The page asks for it like for everything else, and the program does not wait
// for the page to go.
func TestAliveEndsWithTheProgram(t *testing.T) {
	done := make(chan struct{})
	app := New(catalog.New(t.TempDir()), lookup.New(t.TempDir(), lookup.Real), "1.2.3", true, func() {}, &Pages{Done: done})
	srv := httptest.NewServer(app)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/api/alive")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if kind := resp.Header.Get("Content-Type"); resp.StatusCode != http.StatusOK || kind != "text/event-stream" {
		t.Errorf("alive = %s %s", resp.Status, kind)
	}
	close(done)
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		t.Error(err)
	}
}
