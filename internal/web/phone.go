package web

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gundestrup/DiscSelector-flow/internal/store"
)

//go:embed phone.html
var phonePage string

// The phone page keeps its style and script inside the file. Its policy names
// those two blocks by hash, so that it allows no other inline code.
var phoneHashes = sync.OnceValues(func() (style, script string) {
	hash := func(tag string) string {
		_, rest, found := strings.Cut(phonePage, "<"+tag+">")
		block, _, closed := strings.Cut(rest, "</"+tag+">")
		if !found || !closed {
			return "'none'"
		}
		sum := sha256.Sum256([]byte(block))
		return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	return hash("style"), hash("script")
})

//go:embed static/tmdb.svg
var tmdbLogo []byte

type phoneDisc struct {
	ID       string `json:"id,omitempty"`
	Unit     string `json:"unit"`
	Artist   string `json:"artist,omitempty"`
	Title    string `json:"title"`
	Category string `json:"category,omitempty"`
	Sub      string `json:"sub,omitempty"`
	Notes    string `json:"notes,omitempty"`
	Info     string `json:"info,omitempty"`
}

type phoneInfo struct {
	store.Info
	Picture string `json:"picture,omitempty"` // a data: address
}

// phone writes the whole catalog as one page with its own search, for a
// telephone or any other device without this program.
func (a app) phone(w http.ResponseWriter, r *http.Request) {
	infos, discs, err := a.everything(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	data := struct {
		Made  string                `json:"made"`
		Discs []phoneDisc           `json:"discs"`
		Infos map[string]*phoneInfo `json:"infos"`
		Logo  string                `json:"logo,omitempty"` // of TMDB, which asks for it where its data is shown
	}{Made: time.Now().Format(time.DateOnly), Discs: []phoneDisc{}, Infos: map[string]*phoneInfo{}}
	// The same list as plain text, for viewers that do not run scripts.
	var list strings.Builder
	unit := ""
	for _, d := range discs {
		data.Discs = append(data.Discs, phoneDisc{d.id, d.unit, d.Artist, d.Title, d.Category, d.Subcategory, d.Notes, d.Info})
		if i := infos[d.Info]; i.Fetched != 0 {
			data.Infos[d.Info] = &phoneInfo{Info: i}
			if data.Logo == "" && (strings.HasPrefix(d.Info, "movie-") || strings.HasPrefix(d.Info, "tv-")) {
				data.Logo = "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(tmdbLogo)
			}
		}
		if d.unit != unit {
			unit = d.unit
			fmt.Fprintf(&list, "<h2>%s</h2>\n", html.EscapeString(unit))
		}
		fmt.Fprintf(&list, "<p><b>%s</b> %s</p>\n", d.id, html.EscapeString(strings.TrimPrefix(d.Artist+" - "+d.Title, " - ")))
	}
	if r.URL.Query().Get("covers") == "1" {
		a.smallCovers(data.Infos)
	}
	b, err := json.Marshal(data) // escapes <, so it cannot end the script element
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="my-discs-%s.html"`, data.Made))
	style, script := phoneHashes()
	page := strings.NewReplacer("__STYLE_HASH__", style, "__SCRIPT_HASH__", script).Replace(phonePage)
	before, rest, _ := strings.Cut(page, "<!--LIST-->")
	middle, after, _ := strings.Cut(rest, "<!--DATA-->")
	for _, part := range []string{before, list.String(), middle, string(b), after} {
		// The page is static, the list is escaped and the JSON escapes <.
		// nosemgrep: go.lang.security.audit.xss.no-io-writestring-to-responsewriter.no-io-writestring-to-responsewriter
		if _, err := io.WriteString(w, part); err != nil {
			log.Printf("phone page: %v", err)
			return
		}
	}
}

func (a app) smallCovers(infos map[string]*phoneInfo) {
	work := make(chan *phoneInfo)
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for i := range work {
				if b, err := a.st.Cover(i.Key); err == nil {
					i.Picture = smallPicture(b)
				}
			}
		})
	}
	for _, i := range infos {
		if i.Cover {
			work <- i
		}
	}
	close(work)
	wg.Wait()
}

const smallW = 120 // pixels, sharp enough in a list on a telephone

// smallPicture returns a small JPEG as a data: address, or "" when b is not a
// picture.
func smallPicture(b []byte) string {
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return ""
	}
	r := src.Bounds()
	w := min(smallW, r.Dx())
	h := max(1, r.Dy()*w/r.Dx())
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w { // the average of the pixels that become this one
			var sum [3]uint32
			n := uint32(0)
			for sy := r.Min.Y + y*r.Dy()/h; sy < max(r.Min.Y+(y+1)*r.Dy()/h, r.Min.Y+y*r.Dy()/h+1); sy++ {
				for sx := r.Min.X + x*r.Dx()/w; sx < r.Min.X+(x+1)*r.Dx()/w; sx++ {
					cr, cg, cb, _ := src.At(sx, sy).RGBA()
					sum[0], sum[1], sum[2], n = sum[0]+cr>>8, sum[1]+cg>>8, sum[2]+cb>>8, n+1
				}
			}
			dst.SetRGBA(x, y, color.RGBA{uint8(sum[0] / n), uint8(sum[1] / n), uint8(sum[2] / n), 255}) //nolint:gosec // an average of bytes is a byte
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 72}); err != nil {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(out.Bytes())
}
