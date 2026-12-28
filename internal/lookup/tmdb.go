package lookup

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gundestrup/DiscSelector-flow/internal/store"
)

func (c *Client) askTMDB(ctx context.Context, k Keys, path string, query url.Values, answer any) error {
	if k.TMDB == "" {
		return problem("enter your TMDB key first, in Set up, Online sources")
	}
	h := http.Header{}
	if query == nil {
		query = url.Values{}
	}
	if strings.Contains(k.TMDB, ".") { // the long token has dots, the short key has none
		h.Set("Authorization", "Bearer "+k.TMDB)
	} else {
		query.Set("api_key", k.TMDB)
	}
	return c.ask(ctx, "TMDB", &c.tmdb, c.at.TMDB+path, query, h, answer)
}

// year of a date like 1999-03-31, or 0.
func year(date string) int {
	y, _ := strconv.Atoi(date[:min(4, len(date))])
	return y
}

func (c *Client) poster(size, path string) string {
	if !strings.HasPrefix(path, "/") {
		return ""
	}
	return c.at.TMDBImages + size + path
}

func (c *Client) findVideo(ctx context.Context, kind, title string, inYear int) ([]Candidate, error) {
	query := url.Values{"query": {title}, "include_adult": {"false"}}
	var r struct {
		Results []struct {
			ID           int64
			Title, Name  string
			Original     string `json:"original_title"`
			OriginalName string `json:"original_name"`
			Released     string `json:"release_date"`
			FirstAired   string `json:"first_air_date"`
			Overview     string
			Poster       string `json:"poster_path"`
			Votes        int    `json:"vote_count"`
		}
	}
	if err := c.askTMDB(ctx, c.get(), "/search/"+kind, query, &r); err != nil {
		return nil, err
	}
	out := []Candidate{}
	for _, x := range r.Results {
		out = append(out, Candidate{
			Key: kind + "-" + strconv.FormatInt(x.ID, 10), Title: x.Title + x.Name, original: x.Original + x.OriginalName, votes: x.Votes,
			Year: year(x.Released + x.FirstAired), Detail: x.Overview, Thumb: c.poster("w92", x.Poster),
		})
	}
	// Those of the right year first; the source lists the others by popularity.
	if inYear > 0 {
		var near, far []Candidate
		for _, x := range out {
			if closeTo(x.Year, inYear) {
				near = append(near, x)
			} else {
				far = append(far, x)
			}
		}
		out = append(near, far...)
	}
	return out, nil
}

type named struct{ Name string }

func names(list []named) []string {
	out := []string{}
	for _, n := range list {
		if n.Name != "" {
			out = append(out, n.Name)
		}
	}
	return out
}

type video struct {
	Title, Name, Overview, Tagline string
	Original                       string  `json:"original_title"`
	OriginalName                   string  `json:"original_name"`
	Released                       string  `json:"release_date"`
	FirstAired                     string  `json:"first_air_date"`
	Poster                         string  `json:"poster_path"`
	Rating                         float64 `json:"vote_average"`
	Runtime                        int
	EpisodeTime                    []int `json:"episode_run_time"`
	Seasons                        int   `json:"number_of_seasons"`
	Episodes                       int   `json:"number_of_episodes"`
	Genres                         []named
	Creators                       []named `json:"created_by"`
	Studios                        []named `json:"production_companies"`
	Countries                      []named `json:"production_countries"`
	Credits                        struct {
		Cast []struct{ Name, Character string }
		Crew []struct{ Name, Job string }
	}
}

func (c *Client) video(ctx context.Context, kind, id string) (video, store.Info, string, error) {
	var v video
	err := c.askTMDB(ctx, c.get(), "/"+kind+"/"+id, url.Values{"append_to_response": {"credits"}}, &v)
	info := store.Info{
		Title: v.Title + v.Name, Original: v.Original + v.OriginalName, Year: year(v.Released + v.FirstAired), About: v.Overview,
		Genres: names(v.Genres), Studio: strings.Join(first(names(v.Studios), 3), ", "), Country: strings.Join(names(v.Countries), ", "),
		Rating: float64(int(v.Rating*10+.5)) / 10, URL: "https://www.themoviedb.org/" + kind + "/" + id,
	}
	if info.Original == info.Title {
		info.Original = ""
	}
	for _, p := range first(v.Credits.Cast, 12) {
		info.Cast = append(info.Cast, store.Person{Name: p.Name, Role: p.Character})
	}
	return v, info, c.poster("w342", v.Poster), err
}

func first[T any](list []T, n int) []T { return list[:min(len(list), n)] }

func (c *Client) movie(ctx context.Context, id string) (store.Info, string, error) {
	v, info, cover, err := c.video(ctx, "movie", id)
	info.Minutes = v.Runtime
	var by []string
	for _, p := range v.Credits.Crew {
		if p.Job == "Director" {
			by = append(by, p.Name)
		}
	}
	info.By = strings.Join(first(by, 3), ", ")
	return info, cover, err
}

func (c *Client) series(ctx context.Context, id string) (store.Info, string, error) {
	v, info, cover, err := c.video(ctx, "tv", id)
	info.Seasons, info.Episodes = v.Seasons, v.Episodes
	if len(v.EpisodeTime) > 0 {
		info.Minutes = v.EpisodeTime[0]
	}
	info.By = strings.Join(first(names(v.Creators), 3), ", ")
	return info, cover, err
}
