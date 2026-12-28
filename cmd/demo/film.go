package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/gundestrup/DiscSelector-flow/internal/catalog"
	"github.com/gundestrup/DiscSelector-flow/internal/lookup"
	"github.com/gundestrup/DiscSelector-flow/internal/web"
)

const (
	width, height = 1200, 760
	tick          = 40 // ms; the AVIF counts in 25 parts of a second
)

// overlay shows a caption and a pointer above everything else in the page.
const overlay = `window.__demo ??= (() => {
  const box = document.createElement("div"), text = document.createElement("div"), dot = document.createElement("div");
  box.popover = "manual";
  box.style.cssText = "position:fixed;inset:0;width:100%;height:100%;margin:0;padding:0;border:0;background:none;pointer-events:none;overflow:hidden";
  text.style.cssText = "position:absolute;left:50%;bottom:26px;transform:translateX(-50%);padding:12px 26px;border-radius:99px;background:#142136;color:#f0f4f8;font:600 21px/1.3 system-ui,sans-serif;white-space:nowrap;box-shadow:0 6px 24px #0006;border:2px solid #2dd4bf";
  dot.style.cssText = "position:absolute;width:30px;height:30px;margin:-15px;border-radius:50%;background:#2dd4bf66;border:3px solid #14b8a6;box-shadow:0 0 0 2px #fff";
  box.append(text, dot);
  document.body.append(box);
  return (words, x, y) => {
    if (box.matches(":popover-open")) box.hidePopover();
    if (words === null) return;
    text.textContent = words;
    text.hidden = words === "";
    dot.hidden = x === undefined;
    if (x !== undefined) { dot.style.left = x + "px"; dot.style.top = y + "px"; }
    box.showPopover();
  };
})(); `

type frame struct {
	png  []byte
	time int // ms
}

type film struct {
	*chrome
	frames []frame
	stills map[string][]byte
	words  string // the caption
	err    error  // the first thing that went wrong; after it nothing is done
}

// record plays the whole demo.
func record(ctx context.Context, work, version string) (*film, error) {
	theirs, theirURL, err := serve(ctx, func(self string) http.Handler { return sources(self) })
	if err != nil {
		return nil, err
	}
	defer func() { _ = theirs.Close() }()
	cat := catalog.New(filepath.Join(work, "settings"))
	defer func() { _ = cat.Close() }()
	if err := cat.OpenOrCreate(filepath.Join(work, "My discs")); err != nil {
		return nil, err
	}
	find := lookup.New(filepath.Join(work, "settings"), lookup.Addresses{TMDB: theirURL + "/3", TMDBImages: theirURL + "/t/p/", Discogs: theirURL, DiscogsImages: theirURL + "/i/"})
	for source, k := range map[string]lookup.Keys{lookup.TMDB: {TMDB: "demo"}, lookup.Discogs: {DiscogsToken: "demo"}} {
		if err := find.SetKeys(ctx, source, k); err != nil {
			return nil, err
		}
	}
	ours, url, err := serve(ctx, func(string) http.Handler { return web.New(cat, find, version, true, func() {}, &web.Pages{}) })
	if err != nil {
		return nil, err
	}
	defer func() { _ = ours.Close() }()
	list := filepath.Join(work, "Disc Library.csv")
	if err := os.WriteFile(list, []byte(csv()), 0o600); err != nil {
		return nil, err
	}
	c, err := startChrome(ctx, work)
	if err != nil {
		return nil, err
	}
	defer c.close()
	f := &film{chrome: c, stills: map[string][]byte{}}
	f.do(c.tab(url, width, height, 1))
	f.play(ctx, url, list, work)
	return f, f.err
}

// play is the script.
func (f *film) play(ctx context.Context, url, list, work string) {
	f.say("Import your list from MyDiscgear")
	f.goTo("#/transfer", "main h2")
	f.hold(1400)
	f.do(f.upload(".drop input", list))
	f.wait(`document.querySelector(".mapping, .stats, main h3")?.textContent.includes("Check")`)
	f.hold(1600)
	f.still("import")
	f.click("main button.is-primary", "Import")
	f.wait(`Alpine.$data(document.body).units.length === 3`)

	f.say("Every storage unit at a glance")
	f.goTo("#/", "table.units a")
	f.quiet()
	f.hold(1800)
	f.still("units")
	f.click("table.units td a", "")
	f.wait(`document.querySelectorAll("main tr").length > 20`)
	f.say("Every disc in its slot")
	f.hold(1800)
	f.still("unit")

	f.arrange()
	f.print(url)

	f.say("Search in every field")
	f.goTo("#/library", "main input[type=search]") // other pages have a table too
	for i := range "star" {
		f.do(f.eval(fmt.Sprintf(`(() => { const e = document.querySelector("main input[type=search]"); e.focus(); e.value = %q; e.dispatchEvent(new Event("input", { bubbles: true })); })()`, "star"[:i+1]), nil))
		f.hold(240)
	}
	f.hold(1700)

	f.say("Prefer a modern look?")
	f.click(".look", "")
	f.wait(`document.documentElement.dataset.ui === "modern"`)
	f.hold(1200)
	f.say("Fetch covers and descriptions with your own key")
	f.goTo("#/sources", "main button")
	f.click("main button", "Look up all")
	f.wait(fmt.Sprintf(`(({ ended, found }) => ended && found === %d)(Alpine.$data(document.body).batch)`, len(discs)))
	f.quiet()
	f.say("Your collection, with covers")
	f.goTo("#/library", ".items")
	f.click("button", "Covers")
	f.wait(`[...document.querySelectorAll(".items img")].filter((i) => i.naturalWidth > 0).length > 7`)
	f.hold(1800)
	f.click(".items *", "Orbit Nine (2004)")
	f.wait(`document.querySelector(".details h2")?.textContent.includes("Orbit Nine")`)
	f.say("Everything about a disc, and where it is")
	f.hold(2000)
	f.still("collection")
	f.say("Dark mode")
	f.do(f.dark(true))
	f.hold(1800)
	f.still("dark")
	f.phone(ctx, url, work)
}

// arrange adds a disc by hand and moves others.
func (f *film) arrange() {
	const (
		saved = `!document.querySelector("dialog[open]") && document.querySelector(%q)?.innerText.trim() === %q`
		plan  = `document.querySelector("dialog[open] .plan")?.textContent.includes(%q)`
	)
	d := discs[len(discs)-1]
	f.say("Add a disc by hand")
	f.click("main button", "Add disc")
	f.wait(`document.querySelector("dialog[open] #d-title")`)
	f.write("#d-title", d.title, 4)
	f.write("#d-cat", d.category, 1)
	f.write("#d-sub", d.sub, 1)
	f.hold(900)
	f.still("add")
	f.click("dialog[open] button[type=submit]", "")
	f.wait(fmt.Sprintf(saved, "#slot-10 .c-title", d.title))
	f.quiet()
	f.hold(1300)

	f.say("Make room where you want it")
	f.click("main button", "Add space")
	f.wait(`document.querySelector("dialog[open] #s-at")`)
	f.write("#s-at", "5", 1)
	f.wait(fmt.Sprintf(plan, "A05"))
	f.hold(1500)
	f.click("dialog[open] button[type=submit]", "")
	f.wait(fmt.Sprintf(saved, "#slot-5 .c-title", ""))
	f.quiet()
	f.hold(1300)

	f.say("Put a disc on the table")
	f.click("#slot-4 .pick input", "")
	f.click(".chosen button", "Put on the table")
	f.wait(`document.querySelector(".thetable li")`)
	f.quiet()
	f.hold(1300)
	f.say("Then put it in another storage unit")
	f.goTo("#/unit/2", "#slot-7")
	f.wait(`Alpine.$data(document.body).unit.id === 2`)
	f.click(".thetable .name", "")
	f.click("#slot-7 .act button", "Put")
	f.wait(fmt.Sprintf(saved, "#slot-7 .c-title", "Midnight Ferry (2011)"))
	f.quiet()
	f.hold(1500)
}

// print chooses a design and shows the page that goes to the printer.
func (f *film) print(url string) {
	const drawn = `document.querySelector("main iframe")?.contentDocument?.querySelector("svg")`
	f.say("Print a titlesheet that fits")
	f.goTo("#/print/1", "#o-layout")
	f.wait(drawn)
	f.hold(1700)
	f.still("titlesheet")
	f.click(".designs label", "Discware Orange")
	f.wait(`document.querySelector("main iframe").contentWindow.location.search.includes("design=orange") && ` + drawn)
	f.hold(1300)
	if f.err != nil {
		return
	}
	// The page opens in this tab instead of a new one, where it could not be seen.
	f.do(f.eval(`window.open = (page) => { window.__page = page.replace("auto=1", "auto=0"); }`, nil))
	f.click("main button.is-primary", "Print titlesheet")
	f.wait(`window.__page`)
	f.do(f.eval(`location.href = window.__page`, nil))
	f.wait(`location.pathname.startsWith("/print/") && document.readyState === "complete" && document.querySelector(".page svg")`)
	f.do(f.eval(`document.body.style.zoom = .8`, nil))
	f.say("Print it, cut it out, and put it in your unit")
	f.hold(2400)
	f.do(f.eval(fmt.Sprintf(`location.href = %q`, url), nil))
	f.wait(`location.pathname === "/" && window.Alpine && Alpine.$data(document.body).units?.length === 3`)
}

// phone shows the file for the phone, which is made to be opened by itself.
func (f *film) phone(ctx context.Context, url, work string) {
	if f.err != nil {
		return
	}
	file := filepath.Join(work, "my-discs.html")
	f.do(download(ctx, url+"/phone.html?covers=1", file))
	f.do(f.tab("file://"+file, 390, 700, 1))
	f.wait(`document.querySelectorAll("#rows button").length > 5`)
	f.hold(0)
	f.still("phone")
	f.do(f.eval(`document.querySelector("#rows button").click()`, nil))
	f.wait(`document.querySelector("dialog[open]")`)
	f.hold(0)
	f.still("phone-disc")
	f.do(f.tab("about:blank", width, height, 1))
	f.do(f.eval(fmt.Sprintf(`(async () => {
  document.body.style.cssText = "margin:0;height:100vh;display:flex;gap:70px;justify-content:center;align-items:flex-start;padding-top:28px;box-sizing:border-box;background:linear-gradient(#ff8a1f,#e65c00)";
  for (const d of %q.split(" ")) { const i = new Image(); i.src = "data:image/png;base64," + d; i.style.cssText = "height:630px;border-radius:34px;border:9px solid #17181b;box-shadow:0 18px 50px #0007"; document.body.append(i); await i.decode(); }
})()`, base64.StdEncoding.EncodeToString(f.stills["phone"])+" "+base64.StdEncoding.EncodeToString(f.stills["phone-disc"])), nil))
	delete(f.stills, "phone-disc")
	f.say("Take the list with you on your phone")
	f.hold(2400)
	f.still("phone")
}

func (f *film) do(err error) {
	if f.err == nil && err != nil {
		f.err = fmt.Errorf("at %q: %w", f.words, err)
	}
}

func (f *film) say(words string) { f.words = words }

func (f *film) wait(code string) {
	if f.err == nil {
		f.do(f.until(code))
	}
}

func (f *film) goTo(hash, css string) {
	if f.err == nil {
		f.do(f.eval(fmt.Sprintf("location.hash = %q", hash), nil))
		f.wait(fmt.Sprintf("document.querySelector(%q)", css))
	}
}

// write fills in a field, in so many steps.
func (f *film) write(css, text string, steps int) {
	for i := 1; i <= steps && f.err == nil; i++ {
		f.do(f.eval(fmt.Sprintf(`(() => { const e = document.querySelector(%q); e.focus(); e.value = %q; e.dispatchEvent(new Event("input", { bubbles: true })); })()`, css, text[:len(text)*i/steps]), nil))
		f.hold(280)
	}
}

// quiet takes away the message in the corner.
func (f *film) quiet() {
	if f.err == nil {
		f.do(f.eval(`document.getElementById("toast")?.matches(":popover-open") && document.getElementById("toast").hidePopover()`, nil))
	}
}

// settle waits until the page has been drawn.
func (f *film) settle() {
	if f.err == nil {
		f.do(f.eval(`new Promise((r) => setTimeout(() => requestAnimationFrame(() => requestAnimationFrame(r)), 250))`, nil))
	}
}

// add takes one picture for the film, with a pointer at x and y if there are any.
func (f *film) add(ms int, at ...float64) {
	if f.err != nil {
		return
	}
	spot := ""
	if len(at) == 2 {
		spot = fmt.Sprintf(", %f, %f", at[0], at[1])
	}
	f.do(f.eval(overlay+fmt.Sprintf("window.__demo(%q%s)", f.words, spot), nil))
	f.settle()
	b, err := f.shot()
	f.do(err)
	f.frames = append(f.frames, frame{b, ms / tick * tick})
	f.do(f.eval("window.__demo(null)", nil))
}

func (f *film) hold(ms int) {
	if ms > 0 {
		f.add(ms)
	}
}

// still keeps a picture without the caption.
func (f *film) still(name string) {
	f.settle()
	if f.err == nil {
		b, err := f.shot()
		f.do(err)
		f.stills[name] = b
	}
}

// click shows the pointer on an element and clicks it. Of all that match css it
// takes the first that is visible and has text as its words or label.
func (f *film) click(css, text string) {
	if f.err != nil {
		return
	}
	find := fmt.Sprintf(`[...document.querySelectorAll(%q)].find((e) => e.checkVisibility() && !e.disabled && [e.textContent.trim(), e.title, e.ariaLabel ?? ""].some((t) => t.startsWith(%q)))`, css, text)
	f.wait(find)
	f.settle()
	var at []float64
	if f.err == nil {
		f.do(f.eval(fmt.Sprintf(`(() => { const e = %s; e.scrollIntoView({ block: "nearest" }); const b = e.getBoundingClientRect(); return [b.x + b.width / 2, b.y + b.height / 2]; })()`, find), &at))
	}
	f.add(720, at...)
	if f.err == nil {
		f.do(f.mouse(at[0], at[1]))
	}
}

// encode writes the film as WebP and AVIF, and the stills as WebP.
func (f *film) encode(ctx context.Context, out string) error {
	work, err := os.MkdirTemp("", "discselector-frames-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(work) }()
	webp := []string{"-loop", "0", "-lossy", "-q", "78", "-m", "6"}
	var list strings.Builder
	last := ""
	for i, fr := range f.frames {
		last = fmt.Sprintf("f%03d.png", i)
		file := filepath.Join(work, last)
		if err := os.WriteFile(file, fr.png, 0o600); err != nil {
			return err
		}
		webp = append(webp, "-d", fmt.Sprint(fr.time), file)
		fmt.Fprintf(&list, "file %s\nduration %.2f\n", last, float64(fr.time)/1000)
	}
	fmt.Fprintf(&list, "file %s\n", last) // ffmpeg forgets the time of the last one otherwise
	names := filepath.Join(work, "list.txt")
	if err := os.WriteFile(names, []byte(list.String()), 0o600); err != nil {
		return err
	}
	jobs := [][]string{
		append(append([]string{"img2webp"}, webp...), "-o", filepath.Join(out, "demo.webp")),
		{"ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-f", "concat", "-i", names, "-fps_mode", "vfr",
			"-c:v", "libsvtav1", "-crf", "34", "-preset", "5", "-pix_fmt", "yuv420p", filepath.Join(out, "demo.avif")},
	}
	for name, b := range f.stills {
		file := filepath.Join(work, name+".png")
		if err := os.WriteFile(file, b, 0o600); err != nil {
			return err
		}
		jobs = append(jobs, []string{"img2webp", "-lossy", "-q", "86", "-m", "6", file, "-o", filepath.Join(out, name+".webp")})
	}
	done := make(chan error)
	for _, j := range jobs {
		go func() {
			// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command -- img2webp and ffmpeg are fixed names
			b, err := exec.CommandContext(ctx, j[0], j[1:]...).CombinedOutput()
			if err != nil {
				err = fmt.Errorf("%s: %w: %s", j[0], err, b)
			}
			done <- err
		}()
	}
	for range jobs {
		err = errors.Join(err, <-done)
	}
	fmt.Printf("%d pictures and an animation of %d s in %s\n", len(f.stills), f.length()/1000, out)
	return err
}

func (f *film) length() (ms int) {
	for _, fr := range f.frames {
		ms += fr.time
	}
	return ms
}

// serve starts a server on a free port of this computer.
func serve(ctx context.Context, h func(self string) http.Handler) (*http.Server, string, error) {
	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", err
	}
	at := (&url.URL{Scheme: "http", Host: ln.Addr().String()}).String()
	s := &http.Server{Handler: h(at), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = s.Serve(ln) }()
	return s, at, nil
}

func download(ctx context.Context, url, file string) error {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(url + ": " + resp.Status)
	}
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	_, err = f.ReadFrom(resp.Body)
	return errors.Join(err, f.Close())
}
