package main

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"strings"
)

// disc is one of the made-up discs in the pictures.
type disc struct{ id, artist, title, category, sub string }

var discs = []disc{
	{"A01", "", "The Glass Lighthouse (1998)", "DVD", "Drama"},
	{"A02", "", "Orbit Nine (2004)", "DVD", "Science Fiction"},
	{"A03", "", "Paper Tigers (1987)", "DVD", "Comedy"},
	{"A04", "", "Midnight Ferry (2011)", "DVD", "Horror"},
	{"A05", "", "The Clockmaker's Son (2002)", "DVD", "Drama"},
	{"A06", "", "Salt and Thunder (1995)", "DVD", "Action"},
	{"A07", "", "Seven Quiet Rooms (2009)", "DVD", "Horror"},
	{"A08", "", "Harbour Lights (1979)", "DVD", "Drama"},
	{"A09", "", "The Long Winter Road (2006)", "DVD", "Action"},
	{"A11", "", "Little Robot Parade (2013)", "DVD", "Childrens"},
	{"A12", "", "Copper Sky (1992)", "DVD", "Western"},
	{"A13", "", "A Song for Island Nights (2000)", "DVD", "Musical"},
	{"B01", "", "Star Garden (2016)", "Blu-ray", "Science Fiction"},
	{"B02", "", "The Last Cartographer (2014)", "Blu-ray", "Action"},
	{"B03", "", "Velvet Machines (2018)", "Blu-ray", "Science Fiction"},
	{"B04", "", "Northbound (2010)", "Blu-ray", "Drama"},
	{"B05", "", "Fox on the Roof (2015)", "Blu-ray", "Childrens"},
	{"B06", "", "Under Starlight (2019)", "Blu-ray", "Drama"},
	{"C01", "The Tin Kites", "Slow Weather", "Music", "Alternative"},
	{"C02", "Marble Coast", "Night Swimming Lessons", "Music", "Electronic"},
	{"C03", "Ada Lund Trio", "Blue Kitchen", "Music", "Jazz"},
	{"C04", "Paper Moons", "Starboard", "Music", "Classic Rock"},
	{"A10", "", "Winter Comet (2008)", "DVD", "Science Fiction"}, // is added by hand
}

// csv is the list as it is imported, without the last disc.
func csv() string {
	var b strings.Builder
	b.WriteString("Disc ID,Artist/Author,Title,Category,SubCategory\n")
	for _, d := range discs[:len(discs)-1] {
		fmt.Fprintf(&b, "%s,%s,%s,%s,%s\n", d.id, d.artist, d.title, d.category, d.sub)
	}
	return b.String()
}

// sources stands in for TMDB and Discogs and knows only the discs above.
func sources(self string) http.Handler {
	type m = map[string]any
	mux := http.NewServeMux()
	handle := func(pattern string, answer func(*http.Request) m) {
		mux.HandleFunc("GET "+pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(answer(r))
		})
	}
	find := func(words string) (int, disc, string, string) {
		for i, d := range discs {
			title, year, _ := strings.Cut(strings.TrimSuffix(d.title, ")"), " (")
			if strings.EqualFold(title, words) || fmt.Sprint(i+1) == words {
				return i + 1, d, title, year
			}
		}
		return 0, disc{}, "", ""
	}
	film := func(id int, d disc, title, year string) m {
		return m{
			"id": id, "title": title, "original_title": title, "release_date": year + "-05-01", "vote_count": 100, "vote_average": 6 + float64(id%25)/10,
			"poster_path": fmt.Sprintf("/%d.png", id), "runtime": 88 + id*3, "genres": []m{{"name": d.sub}},
			"overview":             "A made-up story for this picture. Someone sets out, finds more than they were looking for, and comes home changed.",
			"production_companies": []m{{"name": "Example Pictures"}}, "production_countries": []m{{"name": "Denmark"}},
			"credits": m{"cast": []m{{"name": "Alex Example", "character": "The traveller"}, {"name": "Robin Sample", "character": "The neighbour"}},
				"crew": []m{{"name": []string{"Dana Demo", "Kim Placeholder", "Lee Specimen"}[id%3], "job": "Director"}}},
		}
	}
	handle("/3/authentication", func(*http.Request) m { return m{"success": true} })
	handle("/3/search/{kind}", func(r *http.Request) m {
		id, d, title, year := find(r.URL.Query().Get("query"))
		if id == 0 || r.PathValue("kind") != "movie" {
			return m{"results": []m{}}
		}
		return m{"results": []m{film(id, d, title, year)}}
	})
	handle("/3/movie/{id}", func(r *http.Request) m { return film(find(r.PathValue("id"))) })
	handle("/database/search", func(r *http.Request) m {
		q := r.URL.Query()
		id, d, title, _ := find(q.Get("release_title"))
		if id == 0 {
			return m{"results": []m{}}
		}
		return m{"results": []m{{"id": id, "title": d.artist + " - " + title, "year": "2001", "genre": []string{d.sub}, "format": []string{"CD"}, "label": []string{"Example Records"}}}}
	})
	album := func(r *http.Request) m {
		id, d, title, _ := find(r.PathValue("id"))
		return m{"title": title, "year": 2001, "artists": []m{{"name": d.artist}}, "genres": []string{d.sub},
			"tracklist": []m{{"position": "1", "title": "Opening", "duration": "4:10"}, {"position": "2", "title": "Halfway there", "duration": "3:52"}, {"position": "3", "title": "Closing time", "duration": "5:27"}},
			"images":    []m{{"type": "primary", "uri": fmt.Sprintf("%s/i/%d.png", self, id)}}}
	}
	handle("/masters/{id}", album)
	handle("/releases/{id}", album)
	picture := func(h int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			_ = png.Encode(w, cover(r.PathValue("file"), 342, h))
		}
	}
	mux.HandleFunc("GET /t/p/{size}/{file}", picture(513))
	mux.HandleFunc("GET /i/{file}", picture(342))
	return mux
}

// cover draws a sky, a sun and hills, in colours and shapes that go with name.
func cover(name string, w, h int) image.Image {
	f := fnv.New32a()
	_, _ = f.Write([]byte(name + name)) // names that are nearly the same must not look alike
	seed := float64((f.Sum32()*2654435761>>8)%9973) / 9973
	pick := func(n float64) float64 { _, r := math.Modf(seed * n); return r }
	hue := pick(7.3)
	sunX, sunY, sunR := (0.2+0.6*pick(13.7))*float64(w), (0.22+0.25*pick(29.1))*float64(h), (0.1+0.13*pick(41.9))*float64(w)
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			fx, fy := float64(x)/float64(w), float64(y)/float64(h)
			c := tint(hue, 0.65, 0.22+0.5*fy)
			if d := math.Hypot(float64(x)-sunX, float64(y)-sunY); d < sunR {
				c = tint(hue+0.12, 0.85, 0.82)
			} else if d < sunR*1.12 {
				c = tint(hue+0.1, 0.6, 0.6)
			}
			for i := range 4 {
				n := float64(i)
				top := 0.55 + 0.11*n + 0.05*math.Sin(fx*(4+3*pick(17.3+n))+n*2+seed*20) + 0.02*math.Sin(fx*17+n*5+seed*50)
				if fy > top {
					c = tint(hue+0.5+0.03*n, 0.5, 0.42-0.1*n)
				}
			}
			m.SetRGBA(x, y, c)
		}
	}
	return m
}

// tint is a colour from hue, saturation and lightness.
func tint(h, s, l float64) color.RGBA {
	part := func(n float64) uint8 {
		k := math.Mod(n+h*12, 12)
		v := l - s*min(l, 1-l)*max(-1, min(k-3, 9-k, 1))
		return uint8(255 * max(0, min(1, v)))
	}
	return color.RGBA{part(0), part(8), part(4), 255}
}
