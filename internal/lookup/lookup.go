// Package lookup finds films and series at TMDB and music at Discogs. Both ask
// for a key, which every user gets there and enters in this program.
package lookup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // the pictures of both sources
	_ "image/png"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gundestrup/DiscSelector-flow/internal/store"
)

// Problem is something the user has to know or do before it can work.
type Problem struct{ text string }

func (p *Problem) Error() string { return p.text }

func problem(format string, a ...any) error { return &Problem{fmt.Sprintf(format, a...)} }

// Keys are what the user got from the sources. For Discogs either the token or
// the other two will do.
type Keys struct {
	TMDB          string `json:"tmdb,omitempty"` // an API key or an API read access token
	DiscogsToken  string `json:"discogsToken,omitempty"`
	DiscogsKey    string `json:"discogsKey,omitempty"`
	DiscogsSecret string `json:"discogsSecret,omitempty"`
}

// The names of the sources in the API of this program.
const (
	TMDB    = "tmdb"
	Discogs = "discogs"
)

// Addresses are the servers used. Only tests use others than Real.
type Addresses struct{ TMDB, TMDBImages, Discogs, DiscogsImages string }

var Real = Addresses{
	TMDB:          "https://api.themoviedb.org/3",
	TMDBImages:    "https://image.tmdb.org/t/p/",
	Discogs:       "https://api.discogs.com",
	DiscogsImages: "https://i.discogs.com/",
}

type Client struct {
	at   Addresses
	file string // with the keys, outside every catalog
	http *http.Client

	mu   sync.Mutex
	keys Keys

	tmdb, discogs pace
}

// New reads the keys saved in the folder with the program's own settings.
func New(config string, at Addresses) *Client {
	c := &Client{at: at, file: filepath.Join(config, "keys.json"), tmdb: pace{gap: 30 * time.Millisecond}, discogs: pace{gap: 1100 * time.Millisecond}}
	c.http = &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, // keys go nowhere else
	}
	if b, err := os.ReadFile(c.file); err == nil {
		_ = json.Unmarshal(b, &c.keys) // a damaged file means entering them again
	}
	return c
}

// Has tells which sources have a key. The keys themselves are never shown.
func (c *Client) Has() map[string]bool {
	k := c.get()
	return map[string]bool{TMDB: k.TMDB != "", Discogs: k.DiscogsToken != "" || k.DiscogsKey != "" && k.DiscogsSecret != ""}
}

func (c *Client) get() Keys {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.keys
}

// SetKeys tries the keys in k at source and keeps them if they work.
func (c *Client) SetKeys(ctx context.Context, source string, k Keys) error {
	for _, s := range []*string{&k.TMDB, &k.DiscogsToken, &k.DiscogsKey, &k.DiscogsSecret} {
		*s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(*s), "Bearer "))
	}
	var err error
	switch {
	case source == TMDB && k.TMDB != "":
		err = c.askTMDB(ctx, k, "/authentication", nil, &struct{}{})
	case source == Discogs && (k.DiscogsToken != "" || k.DiscogsKey != "" && k.DiscogsSecret != ""):
		err = c.askDiscogs(ctx, k, "/database/search", url.Values{"q": {"a"}, "per_page": {"1"}}, &struct{}{})
	default:
		return problem("enter the key first")
	}
	if err != nil {
		return err
	}
	return c.change(source, k)
}

// DropKeys forgets the keys of source.
func (c *Client) DropKeys(source string) error { return c.change(source, Keys{}) }

func (c *Client) change(source string, k Keys) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	keys := c.keys
	if source == TMDB {
		keys.TMDB = k.TMDB
	} else {
		k.TMDB = keys.TMDB
		keys = k
	}
	b, err := json.MarshalIndent(keys, "", "  ")
	if err != nil {
		return err
	}
	if keys == (Keys{}) {
		if err := os.Remove(c.file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	} else {
		if err := os.MkdirAll(filepath.Dir(c.file), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(c.file, b, 0o600); err != nil {
			return err
		}
	}
	c.keys = keys
	return nil
}

// ImageHosts are the servers with the small pictures in a list of candidates.
func (c *Client) ImageHosts() string {
	var hosts []string
	for _, a := range []string{c.at.TMDBImages, c.at.DiscogsImages} {
		if u, err := url.Parse(a); err == nil {
			hosts = append(hosts, u.Scheme+"://"+u.Host)
		}
	}
	return strings.Join(hosts, " ")
}

// Kinds are the first parts of the keys that source gives.
func Kinds(source string) []string {
	if source == Discogs {
		return []string{"master", "release"}
	}
	return []string{"movie", "tv"}
}

/* ---------- asking ---------- */

// pace spreads requests, as both sources allow only so many in a minute.
type pace struct {
	gap  time.Duration
	mu   sync.Mutex
	next time.Time
}

func (p *pace) wait(ctx context.Context) error {
	p.mu.Lock()
	at := time.Now()
	if p.next.After(at) {
		at = p.next
	}
	p.next = at.Add(p.gap)
	p.mu.Unlock()
	return sleep(ctx, time.Until(at))
}

func (p *pace) hold(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.next = time.Now().Add(d)
}

func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

const (
	maxAnswer  = 8 << 20
	maxPicture = 5 << 20
	longest    = time.Minute // to wait when a source says it is too busy
)

// fetch gets address. Errors never contain it, as a key can be part of it.
func (c *Client) fetch(ctx context.Context, name string, p *pace, address string, header http.Header, limit int64) ([]byte, error) {
	for try := 0; ; try++ {
		if err := p.wait(ctx); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return nil, problem("%s gave an address that cannot be used", name)
		}
		req.Header = header.Clone()
		req.Header.Set("User-Agent", "DiscSelector") // Discogs refuses programs without a name
		resp, err := c.http.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, problem("%s cannot be reached. Is this computer online?", name)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		_ = resp.Body.Close()
		switch {
		case err != nil || int64(len(b)) > limit:
			return nil, problem("the answer of %s did not arrive completely. Try again", name)
		case resp.StatusCode == http.StatusOK:
			return b, nil
		case resp.StatusCode == http.StatusTooManyRequests && try < 2:
			p.hold(retryAfter(resp.Header.Get("Retry-After")))
		case resp.StatusCode == http.StatusTooManyRequests:
			return nil, problem("%s is getting too many requests. Try again in a few minutes", name)
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			return nil, problem("%s does not accept your key. Check it in Set up, Online sources", name)
		case resp.StatusCode == http.StatusNotFound:
			return nil, problem("%s does not have that title any more", name)
		default:
			return nil, problem("%s has a problem of its own (%d). Try again later", name, resp.StatusCode)
		}
	}
}

func retryAfter(header string) time.Duration {
	s, err := strconv.Atoi(header)
	if err != nil {
		s = 20
	}
	return min(max(time.Duration(s)*time.Second, 0), longest)
}

func (c *Client) ask(ctx context.Context, name string, p *pace, address string, query url.Values, header http.Header, answer any) error {
	b, err := c.fetch(ctx, name, p, address+"?"+query.Encode(), header, maxAnswer)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, answer); err != nil {
		return problem("%s gave an answer this program does not understand", name)
	}
	return nil
}

// picture fetches a cover. A title without a usable one is fine too.
func (c *Client) picture(ctx context.Context, name string, address string) ([]byte, error) {
	if address == "" {
		return nil, nil
	}
	b, err := c.fetch(ctx, name, &pace{}, address, http.Header{}, maxPicture)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, nil //nolint:nilerr // the text is worth keeping without it
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(b)); err != nil || cfg.Width > 4000 || cfg.Height > 4000 {
		return nil, nil //nolint:nilerr // not a picture we can show
	}
	return b, nil
}

/* ---------- finding ---------- */

// Query is what to look for. Kind is movie, tv, music, or video for either of
// the first two.
type Query struct {
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Artist string `json:"artist"`
	Year   int    `json:"year"`
	Whole  string `json:"whole"` // the title with "season 2", when that may belong to it
}

// Candidate is a title a source offers.
type Candidate struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	By     string `json:"by"`
	Year   int    `json:"year"`
	Detail string `json:"detail"`
	Thumb  string `json:"thumb"`

	original string
	votes    int
}

// Found is what a search gave. Sure is the key of the one it must be, if any.
type Found struct {
	List []Candidate `json:"list"`
	Sure string      `json:"sure"`
}

// Find searches the source that goes with the kind.
func (c *Client) Find(ctx context.Context, q Query) (Found, error) {
	if strings.TrimSpace(q.Title) == "" && strings.TrimSpace(q.Artist) == "" {
		return Found{}, problem("enter a title to look for")
	}
	if q.Kind == "music" {
		list, err := c.findMusic(ctx, q)
		return Found{List: list, Sure: sure(q, list)}, err
	}
	if q.Whole != "" { // "Rainy Season 2" may be a film, "Lost season 2" is not
		list, err := c.findVideo(ctx, "movie", q.Whole, q.Year)
		if err != nil {
			return Found{}, err
		}
		if key := sure(Query{Title: q.Whole, Year: q.Year}, list); key != "" {
			return Found{List: list, Sure: key}, nil
		}
	}
	kinds := []string{"movie", "tv"}
	if q.Kind == "tv" || q.Kind == "movie" {
		kinds = []string{q.Kind}
	}
	out := Found{List: []Candidate{}}
	for _, kind := range kinds {
		list, err := c.findVideo(ctx, kind, q.Title, q.Year)
		if err != nil {
			return Found{}, err
		}
		if out.Sure = sure(q, list); out.Sure != "" {
			out.List = append(list, out.List...)
			break
		}
		out.List = append(out.List, list[:min(len(list), 10)]...)
	}
	return out, nil
}

var (
	kindPattern = regexp.MustCompile(`^(movie|tv|master|release)$`)
	idPattern   = regexp.MustCompile(`^[0-9]{1,12}$`)
)

// Fetch gets everything about one title, and its cover if there is one.
func (c *Client) Fetch(ctx context.Context, key string) (store.Info, []byte, error) {
	kind, id, _ := strings.Cut(key, "-")
	if !store.ValidInfoKey(key) {
		return store.Info{}, nil, problem("that title is not known")
	}
	if !kindPattern.MatchString(kind) {
		return store.Info{}, nil, problem("that title is not known")
	}
	if !idPattern.MatchString(id) {
		return store.Info{}, nil, problem("that title is not known")
	}
	var info store.Info
	var cover string
	var err error
	name := "TMDB"
	switch kind {
	case "movie":
		info, cover, err = c.movie(ctx, id)
	case "tv":
		info, cover, err = c.series(ctx, id)
	default:
		name = "Discogs"
		info, cover, err = c.album(ctx, kind, id)
	}
	if err != nil {
		return info, nil, err
	}
	info.Key = key
	picture, err := c.picture(ctx, name, cover)
	return info, picture, err
}
