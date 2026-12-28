package lookup

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// What people write behind a title on a disc.
var (
	years      = regexp.MustCompile(`\(((?:19|20)\d\d)\s*[–—-]\s*(?:(?:19|20)\d\d)?\s*\)?`)                  // (1987-1994), of a series
	oneYear    = regexp.MustCompile(`[(\[]((?:19|20)\d\d)[)\]]?`)                                            // (1999)
	episodes   = regexp.MustCompile(`(?i)[\s,:–-]*\b(?:s\d{1,2}(?:\s?[de]\d{1,3})*\b|mini[- ]?series\b).*$`) // s04d03
	season     = regexp.MustCompile(`(?i)[\s,:–-]*\b(?:(?:the\s+)?(?:complete|final|last|first|second|third|fourth|fifth|sixth)\s+)?(?:season|series|sæson|staffel|saison)\b.*$`)
	discNumber = regexp.MustCompile(`(?i)[\s,:–-]*\b(?:(?:dis[ck]|cd|dvd)\s*\d+\s*[a-z]?(?:/[a-z0-9]+)?|d\d{1,2}|\d/\d|bonus(?:\s+(?:dis[ck]|dvd|material))?|extras)\s*$`)
	brackets   = regexp.MustCompile(`\s*[(\[][^)\]]*[)\]]?`) // (Director's Cut)
	article    = regexp.MustCompile(`(?i)^(.*), (the|a|an|den|det|der|die|das|le|la|les|el|los)$`)
)

// Guess makes a query of what is written on a disc. Kind is "" when neither
// source has this sort of disc.
func Guess(artist, title, category, subcategory string) Query {
	q := Query{Title: title, Artist: artist, Kind: kindOf(category, subcategory)}
	if q.Kind != "music" {
		if m := years.FindStringSubmatch(q.Title); m != nil {
			q.Year, _ = strconv.Atoi(m[1])
			q.Title = years.ReplaceAllString(q.Title, " ")
			if q.Kind == "video" {
				q.Kind = "tv"
			}
		}
	}
	if m := oneYear.FindStringSubmatch(q.Title); m != nil && q.Year == 0 {
		q.Year, _ = strconv.Atoi(m[1])
		q.Title = oneYear.ReplaceAllString(q.Title, " ")
	}
	if q.Kind != "music" {
		if cut := episodes.ReplaceAllString(q.Title, ""); cut != q.Title && tidy(cut) != "" {
			q.Title = cut
			if q.Kind == "video" {
				q.Kind = "tv"
			}
		}
		if cut := season.ReplaceAllString(q.Title, ""); cut != q.Title && tidy(cut) != "" {
			q.Whole, q.Title = tidy(q.Title), cut
		}
	}
	for { // "disc 2 bonus" has two
		cut := discNumber.ReplaceAllString(q.Title, "")
		if cut == q.Title || tidy(cut) == "" {
			break
		}
		q.Title = cut
	}
	if cut := brackets.ReplaceAllString(q.Title, " "); tidy(cut) != "" {
		q.Title = cut
	}
	q.Title = tidy(q.Title)
	if m := article.FindStringSubmatch(q.Title); m != nil {
		q.Title = m[2] + " " + m[1]
	}
	if q.Kind == "music" && q.Artist == "" {
		if by, title, ok := strings.Cut(q.Title, " - "); ok {
			q.Artist, q.Title = strings.TrimSpace(by), strings.TrimSpace(title)
		}
	}
	return q
}

func tidy(s string) string {
	return strings.Trim(strings.Join(strings.Fields(s), " "), " ,:;-–")
}

func kindOf(category, subcategory string) string {
	has := func(s string, words ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(strings.ToLower(s), w) })
	}
	switch {
	case has(category, "music", "musik", "audio", "vinyl", "sacd") || slices.Contains([]string{"cd", "cds", "lp"}, strings.ToLower(category)):
		return "music"
	case has(category, "tv", "series", "serie"):
		return "tv"
	case has(category, "dvd", "blu", "movie", "film", "video", "vcd", "4k", "uhd"):
		if has(subcategory, "tv ", "series") {
			return "tv"
		}
		return "video"
	}
	return ""
}

// words of a title, blind to case, accents and punctuation.
func words(s string) []string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(strings.ReplaceAll(s, "&", " and "))) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteString(map[rune]string{'ø': "o", 'æ': "ae", 'ß': "ss", 'œ': "oe", 'đ': "d", 'ł': "l"}[r])
			if !strings.ContainsRune("øæßœđł", r) {
				b.WriteRune(r)
			}
		case unicode.Is(unicode.Mn, r) || r == '\'' || r == '’': // accents, and "Ocean's"
		default:
			b.WriteByte(' ')
		}
	}
	w := strings.Fields(b.String())
	if len(w) > 1 && w[0] == "the" {
		w = w[1:]
	}
	return w
}

// Group is the same for discs that belong together, such as all of one series.
func (q Query) Group() string {
	return strings.Join([]string{q.Kind, strings.Join(words(q.Artist), " "), strings.Join(words(q.Title), ""), strconv.Itoa(q.Year)}, "|")
}

func closeTo(a, b int) bool { return a-b <= 1 && b-a <= 1 }

// within reports whether every word of the shorter title is in the longer one.
func within(a, b []string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	return len(a) > 0 && !slices.ContainsFunc(a, func(w string) bool { return !slices.Contains(b, w) })
}

// alike is within for titles of about the same length.
func alike(a, b []string) bool {
	short, long := min(len(a), len(b)), max(len(a), len(b))
	return short > 1 && 2*short >= long && within(a, b)
}

// sure picks the candidate it must be, or none: a wrong cover is worse than a
// question to the user.
func sure(q Query, list []Candidate) string {
	title := words(q.Title)
	same := func(x Candidate) bool {
		joined := strings.Join(title, "")
		return joined != "" && (strings.Join(words(x.Title), "") == joined || strings.Join(words(x.original), "") == joined)
	}
	var hits, near []Candidate
	for _, x := range list {
		if q.Kind == "music" {
			if same(x) && within(words(q.Artist), words(x.By)) {
				return x.Key // the albums come in order of relevance
			}
			continue
		}
		right := q.Year == 0 || closeTo(x.Year, q.Year)
		if same(x) && right {
			hits = append(hits, x)
		}
		if q.Year > 0 && right && (alike(title, words(x.Title)) || alike(title, words(x.original))) {
			near = append(near, x)
		}
	}
	if len(hits) == 0 && len(near) == 1 { // other words, but the year fits and nothing else does
		return near[0].Key
	}
	if len(hits) == 1 {
		return hits[0].Key
	}
	// Films share names. Take the known one if the others are hardly known.
	slices.SortStableFunc(hits, func(a, b Candidate) int { return b.votes - a.votes })
	if len(hits) > 1 && hits[0].votes >= 50 && hits[0].votes >= 10*hits[1].votes {
		return hits[0].Key
	}
	return ""
}
