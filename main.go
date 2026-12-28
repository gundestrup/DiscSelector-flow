// DiscSelector is a standalone catalog and titlesheet printer for Discgear
// storage units. It runs a small web server on this machine and opens the
// browser on it.
package main

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gundestrup/DiscSelector-flow/internal/catalog"
	"github.com/gundestrup/DiscSelector-flow/internal/lookup"
	"github.com/gundestrup/DiscSelector-flow/internal/web"
	"github.com/gundestrup/DiscSelector-flow/menubar"
)

const (
	host      = "127.0.0.1"
	firstPort = 8765
	ports     = 10 // to try when another program uses the first
	quitGrace = 15 * time.Second
)

//go:embed VERSION
var version string

// testSources is a stand-in for TMDB and Discogs. Only the click tests set it,
// when they build the program.
var testSources string

type config struct {
	addr      string // "" for the usual address, or the next one that is free
	folder    string // of the catalog, "" for the one used last
	dir       string // of the program's own settings
	out       io.Writer
	open      func(url string) error // shows the browser, nil for not
	shown     func(url string)       // told the address, nil for nobody
	howToStop string                 // told after the address
	// quitAfter stops the program this long after its last page is closed, 0 for
	// not. A Mac has the menu bar to stop it with.
	quitAfter time.Duration
}

func main() {
	addr := flag.String("addr", "", fmt.Sprintf("address to listen on (default %s:%d, or the next free port)", host, firstPort))
	noBrowser := flag.Bool("no-browser", false, "do not open the browser")
	tab := flag.Bool("tab", false, "open a normal browser tab, not a window of its own")
	showVersion := flag.Bool("version", false, "say which version this is")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Usage: %s [options] [catalog folder]\n\nWithout a folder, the catalog used last is opened. A folder that is new or empty becomes a new catalog.\n\n", filepath.Base(os.Args[0]))
		flag.PrintDefaults()
	}
	flag.Parse()
	version = strings.TrimSpace(version)
	if *showVersion {
		fmt.Println(web.AppName, version)
		return
	}
	settings, err := os.UserConfigDir()
	if err != nil {
		settings = os.TempDir() // only the list of used catalogs is kept there
	}
	c := config{addr: *addr, folder: flag.Arg(0), dir: filepath.Join(settings, web.AppName), out: os.Stdout, open: openBrowser,
		howToStop: "Choose Quit on the page, or close this window, to stop the program."}
	if *tab {
		c.open = openTab
	}
	if *noBrowser {
		c.open = nil
	}
	if runtime.GOOS != "darwin" && !*noBrowser {
		c.quitAfter = quitGrace
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	if exe, e := os.Executable(); e == nil && inApp(exe) {
		err = runApp(ctx, c, menubar.Run)
	} else if err = run(ctx, c); err != nil {
		log.Print(err)
		waitForReader()
	}
	stop()
	if err != nil {
		os.Exit(1)
	}
}

func run(ctx context.Context, c config) error {
	ln, running, err := listen(ctx, c.addr)
	if err != nil {
		return err
	}
	if running != "" {
		if c.folder != "" {
			if err := openThere(ctx, running, c.folder); err != nil {
				return err
			}
		}
		c.show(loopbackURL(running, ""))
		return nil
	}
	defer ln.Close()

	cat := catalog.New(c.dir)
	at := lookup.Real
	if testSources != "" {
		at = lookup.Addresses{TMDB: testSources + "/3", TMDBImages: testSources + "/t/p/", Discogs: testSources, DiscogsImages: testSources + "/i/"}
	}
	defer func() {
		if err := cat.Close(); err != nil {
			log.Printf("close catalog: %v", err)
		}
	}()
	if c.folder == "" {
		cat.Start()
	} else if err := cat.OpenOrCreate(c.folder); err != nil {
		return err
	}
	if info := cat.Info(); info.ID != "" {
		fmt.Fprintln(c.out, "Catalog:", info.Open.Path)
	} else if info.Problem != "" {
		fmt.Fprintln(c.out, info.Problem)
	}

	ctx, stop := context.WithCancel(ctx)
	defer stop()
	pages := &web.Pages{Grace: c.quitAfter, Done: ctx.Done()}
	if c.quitAfter > 0 {
		pages.Gone = stop
	}
	srv := &http.Server{
		Handler:           web.New(cat, lookup.New(c.dir, at), version, web.LoopbackAddr(ln.Addr().String()), stop, pages),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	c.show(loopbackURL(ln.Addr().String(), ""))
	fmt.Fprintln(c.out, c.howToStop)

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	err = srv.Shutdown(shutdown)
	if errors.Is(err, context.DeadlineExceeded) {
		return srv.Close() // or the catalog waits for them as well
	}
	return err
}

func (c config) show(url string) {
	fmt.Fprintln(c.out, "DiscSelector is running at", url)
	if c.shown != nil {
		c.shown(url)
	}
	if c.open == nil {
		return
	}
	if err := c.open(url); err != nil {
		fmt.Fprintln(c.out, "Open that address in your browser.")
	}
}

// listen returns a listener, or the address where DiscSelector runs already.
func listen(ctx context.Context, addr string) (ln net.Listener, running string, err error) {
	try := []string{addr}
	if addr == "" {
		try = nil
		for i := range ports {
			try = append(try, net.JoinHostPort(host, strconv.Itoa(firstPort+i)))
		}
	}
	var lc net.ListenConfig
	for _, a := range try {
		if ln, err = lc.Listen(ctx, "tcp", a); err == nil {
			return ln, "", nil
		}
		if alreadyRunning(ctx, a) {
			return nil, a, nil
		}
	}
	return nil, "", fmt.Errorf("%w (choose another address with -addr)", err)
}

func alreadyRunning(ctx context.Context, addr string) bool {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var name string
	return ask(ctx, http.MethodGet, addr, "/api/ping", nil, &name) == nil && name == web.AppName
}

// openThere has the running program open folder.
func openThere(ctx context.Context, addr, folder string) error {
	folder, err := filepath.Abs(folder)
	if err != nil {
		return err
	}
	return ask(ctx, http.MethodPost, addr, "/api/catalog/open", map[string]string{"folder": folder}, nil)
}

// loopbackURL is the address of this program on this computer. It is plain HTTP
// because it listens on the loopback interface only.
func loopbackURL(addr, path string) string {
	return (&url.URL{Scheme: "http", Host: addr, Path: path}).String()
}

func ask(ctx context.Context, method, addr, path string, body, answer any) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	r, err := http.NewRequestWithContext(ctx, method, loopbackURL(addr, path), bytes.NewReader(b))
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var e struct{ Error string }
		if err := json.NewDecoder(resp.Body).Decode(&e); err != nil || e.Error == "" {
			return errors.New(resp.Status)
		}
		return errors.New(e.Error)
	}
	if answer == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(answer)
}

// lookPath and start are what openBrowser needs of the system.
var lookPath, start = exec.LookPath, startProgram

func startProgram(name string, args []string) error {
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command -- opens the browser on our own address
	cmd := exec.CommandContext(context.Background(), name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // or it stays behind as a zombie
	return nil
}

// waitForReader keeps the window that Windows opens for a double-clicked
// program, so that the error can be read.
func waitForReader() {
	fi, err := os.Stdin.Stat()
	if runtime.GOOS != "windows" || err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return
	}
	fmt.Print("Press Enter to close this window.")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
}
