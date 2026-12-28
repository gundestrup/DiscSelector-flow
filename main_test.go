package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gundestrup/DiscSelector-flow/internal/store"
)

// output can be read while the program writes to it.
type output struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.Write(p)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.String()
}

// launch runs the program until it shows its address.
func launch(t *testing.T, c config) (url string, out *output, stopped chan error) {
	t.Helper()
	out, stopped = &output{}, make(chan error, 1)
	shown := make(chan string, 1)
	c.out, c.open = out, func(u string) error { shown <- u; return errors.New("no browser here") }
	ctx, stop := context.WithCancel(t.Context())
	t.Cleanup(stop)
	go func() { stopped <- run(ctx, c) }()
	select {
	case url = <-shown:
	case err := <-stopped:
		t.Fatalf("stopped at once: %v\n%s", err, out)
	case <-time.After(10 * time.Second):
		t.Fatal("does not start")
	}
	return url, out, stopped
}

func wait(t *testing.T, stopped chan error) error {
	t.Helper()
	select {
	case err := <-stopped:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("does not stop")
		return nil
	}
}

func TestQuitsWhenThePageIsClosed(t *testing.T) {
	url, _, stopped := launch(t, config{addr: "127.0.0.1:0", dir: t.TempDir(), quitAfter: 100 * time.Millisecond})
	ctx, closePage := context.WithCancel(t.Context())
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/api/alive", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if _, err := resp.Body.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	closePage()
	if err := wait(t, stopped); err != nil {
		t.Error(err)
	}
}

// What was being saved when the user chose Quit is saved, although a page is
// still open.
func TestQuitLetsRequestsFinish(t *testing.T) {
	url, _, stopped := launch(t, config{addr: "127.0.0.1:0", folder: filepath.Join(t.TempDir(), "one"), dir: t.TempDir()})
	alive, err := http.Get(url + "/api/alive")
	if err != nil {
		t.Fatal(err)
	}
	defer alive.Body.Close()
	body, rest := io.Pipe()
	r, err := http.NewRequestWithContext(t.Context(), http.MethodPut, url+"/api/settings", body)
	if err != nil {
		t.Fatal(err)
	}
	saved := make(chan string, 1)
	go func() {
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			saved <- err.Error()
			return
		}
		defer resp.Body.Close()
		saved <- resp.Status
	}()
	if _, err := io.WriteString(rest, `{"ui":`); err != nil {
		t.Fatal(err)
	}
	if err := ask(t.Context(), http.MethodPost, strings.TrimPrefix(url, "http://"), "/api/quit", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, alive.Body); err != nil { // ends when the program is stopping
		t.Errorf("the open page: %v", err)
	}
	if _, err := io.WriteString(rest, `"modern"}`); err != nil {
		t.Fatal(err)
	}
	rest.Close()
	if got := <-saved; got != "200 OK" {
		t.Errorf("saving while quitting: %s", got)
	}
	if err := wait(t, stopped); err != nil {
		t.Error(err)
	}
}

func TestOpenBrowser(t *testing.T) {
	var ran []string
	look, run := lookPath, start
	t.Cleanup(func() { lookPath, start = look, run })
	lookPath = func(string) (string, error) { return "", errors.New("no browser") }
	start = func(name string, _ []string) error { ran = append(ran, name); return nil }
	if err := openTab("http://127.0.0.1:1"); err != nil {
		t.Error(err)
	}
	if err := openBrowser("http://127.0.0.1:1"); err != nil || len(ran) != 2 {
		t.Errorf("started %v: %v", ran, err)
	}
	if err := run("no-such-program", nil); err == nil {
		t.Error("started what is not there")
	}
}

func TestStartTwiceAndQuit(t *testing.T) {
	top, dir := t.TempDir(), t.TempDir()
	one, two := filepath.Join(top, "one"), filepath.Join(top, "two")
	url, out, stopped := launch(t, config{addr: "127.0.0.1:0", folder: one, dir: dir})
	addr := strings.TrimPrefix(url, "http://")

	// Started again, it shows the one that runs, and opens a folder there.
	again, _, done := launch(t, config{addr: addr, dir: dir})
	if err := wait(t, done); err != nil || again != url {
		t.Errorf("second start: %s %v", again, err)
	}
	if err := run(t.Context(), config{addr: addr, folder: top, dir: dir, out: &output{}}); err == nil || !strings.Contains(err.Error(), "no catalog in") {
		t.Errorf("a folder without a catalog: %v", err)
	}
	st, err := store.Create(two)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	if err := run(t.Context(), config{addr: addr, folder: two, dir: dir, out: &output{}}); err != nil {
		t.Errorf("open another: %v", err)
	}
	var state struct {
		Catalog struct{ Open struct{ Path string } }
	}
	if err := ask(t.Context(), http.MethodGet, addr, "/api/state", nil, &state); err != nil || state.Catalog.Open.Path != two {
		t.Errorf("open now: %+v %v", state, err)
	}

	if err := ask(t.Context(), http.MethodPost, addr, "/api/quit", nil, nil); err != nil {
		t.Error(err)
	}
	if err := wait(t, stopped); err != nil {
		t.Errorf("quit: %v", err)
	}
	for _, want := range []string{"Catalog: " + one, "running at " + url, "Open that address"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	// The next time it goes on with the last one.
	_, out, _ = launch(t, config{addr: "127.0.0.1:0", dir: dir})
	if !strings.Contains(out.String(), "Catalog: "+two) {
		t.Errorf("the next start:\n%s", out)
	}
}

func TestBadFolderAndAddress(t *testing.T) {
	c := config{addr: "127.0.0.1:0", folder: t.TempDir(), dir: t.TempDir(), out: &output{}}
	c.folder = filepath.Dir(c.folder) // not empty, no catalog
	if err := run(t.Context(), c); err == nil || !strings.Contains(err.Error(), "no catalog in") {
		t.Errorf("folder: %v", err)
	}
	other := httptest.NewServer(http.NotFoundHandler()) // another program on the port
	defer other.Close()
	c.addr = other.Listener.Addr().String()
	if err := run(t.Context(), c); err == nil || !strings.Contains(err.Error(), "-addr") {
		t.Errorf("address in use: %v", err)
	}
}

// Without -addr it must find a port, whatever runs on the usual one.
func TestNextFreePort(t *testing.T) {
	first, err := net.Listen("tcp", net.JoinHostPort(host, "8765"))
	if err == nil {
		defer first.Close()
		srv := &http.Server{Handler: http.NotFoundHandler(), ReadHeaderTimeout: time.Second}
		go srv.Serve(first)
		defer srv.Close()
	}
	ln, running, err := listen(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	if running != "" {
		t.Skip("DiscSelector itself is running on this computer")
	}
	defer ln.Close()
	if ln.Addr().String() == "127.0.0.1:8765" {
		t.Error("took a port that is in use")
	}
}
