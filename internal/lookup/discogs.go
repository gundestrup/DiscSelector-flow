package lookup

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/gundestrup/DiscSelector-flow/internal/store"
)

func (c *Client) askDiscogs(ctx context.Context, k Keys, path string, query url.Values, answer any) error {
	h := http.Header{"Accept": {"application/vnd.discogs.v2.plaintext+json"}}
	switch {
	case k.DiscogsToken != "":
		h.Set("Authorization", "Discogs token="+k.DiscogsToken)
	case k.DiscogsKey != "" && k.DiscogsSecret != "":
		h.Set("Authorization", "Discogs key="+k.DiscogsKey+", secret="+k.DiscogsSecret)
	default:
		return problem("enter your Discogs token first, in Set up, Online sources")
	}
	return c.ask(ctx, "Discogs", &c.discogs, c.at.Discogs+path, query, h, answer)
}

var barcode = regexp.MustCompile(`^[0-9][0-9 -]{7,16}[0-9]$`)

// findMusic looks for albums first. Discogs calls those masters, and has a
// release for every edition of one. An album with one edition has no master.
func (c *Client) findMusic(ctx context.Context, q Query) ([]Candidate, error) {
	out := []Candidate{}
	for _, kind := range []string{"master", "release"} {
		query := url.Values{"type": {kind}, "per_page": {"15"}}
		switch {
		case barcode.MatchString(q.Title):
			if kind == "master" {
				continue // only an edition has one
			}
			query.Set("barcode", strings.NewReplacer(" ", "", "-", "").Replace(q.Title))
		case q.Artist != "":
			query.Set("artist", q.Artist)
			if q.Title != "" {
				query.Set("release_title", q.Title)
			}
		default:
			query.Set("q", q.Title)
		}
		var r struct {
			Results []struct {
				ID                           int64
				Title, Country, Thumb, Catno string
				Year                         any // a text in most answers
				Format, Label, Genre         []string
			}
		}
		if err := c.askDiscogs(ctx, c.get(), "/database/search", query, &r); err != nil {
			return nil, err
		}
		for _, x := range r.Results {
			by, title, ok := strings.Cut(x.Title, " - ")
			if !ok {
				by, title = "", x.Title
			}
			year, _ := strconv.Atoi(fmt.Sprint(x.Year))
			detail := x.Genre
			if kind == "release" {
				detail = []string{strings.Join(x.Format, ", "), x.Country, strings.Join(first(x.Label, 1), ""), x.Catno}
			}
			n := Candidate{Key: kind + "-" + strconv.FormatInt(x.ID, 10), Title: title, By: plainName(by), Year: year, Detail: joined(detail)}
			if strings.HasPrefix(x.Thumb, c.at.DiscogsImages) {
				n.Thumb = x.Thumb
			}
			out = append(out, n)
		}
		if kind == "master" && sure(q, out) != "" {
			break
		}
	}
	return out, nil
}

func joined(parts []string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " · ")
}

// Discogs numbers artists with the same name: "Nirvana (2)".
var sameName = regexp.MustCompile(`\s\(\d+\)(,|$| )`)

func plainName(s string) string { return strings.TrimSpace(sameName.ReplaceAllString(s, "$1")) }

func (c *Client) album(ctx context.Context, kind, id string) (store.Info, string, error) {
	var r struct {
		Title, Country, URI string
		Year                int
		Artists             []struct{ Name, Join string }
		Labels              []struct{ Name, Catno string }
		Formats             []struct {
			Name, Qty    string
			Descriptions []string
		}
		Genres, Styles []string
		Tracklist      []struct{ Position, Title, Duration string }
		Images         []struct{ Type, URI string }
	}
	err := c.askDiscogs(ctx, c.get(), "/"+kind+"s/"+id, nil, &r)
	info := store.Info{Title: r.Title, Year: r.Year, Country: r.Country, Genres: append(r.Genres, first(r.Styles, 4)...), URL: "https://www.discogs.com/" + kind + "/" + id}
	for i, a := range r.Artists {
		info.By += plainName(a.Name)
		if i < len(r.Artists)-1 {
			if join := strings.TrimSpace(a.Join); join == "" || join == "," {
				info.By += ", "
			} else {
				info.By += " " + join + " "
			}
		}
	}
	for _, l := range first(r.Labels, 1) {
		info.Studio = joined([]string{plainName(l.Name), l.Catno})
	}
	for _, f := range first(r.Formats, 1) {
		info.Format = strings.Join(append([]string{f.Name}, f.Descriptions...), ", ")
	}
	for _, t := range first(r.Tracklist, 200) {
		info.Tracks = append(info.Tracks, store.Track{Position: t.Position, Title: t.Title, Length: t.Duration})
	}
	cover := ""
	for _, i := range r.Images {
		if strings.HasPrefix(i.URI, c.at.DiscogsImages) && (cover == "" || i.Type == "primary") {
			cover = i.URI
		}
	}
	return info, cover, err
}
