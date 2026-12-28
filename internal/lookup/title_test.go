package lookup

import "testing"

func TestGuess(t *testing.T) {
	for _, x := range []struct {
		artist, title, category, sub string
		want                         Query
	}{
		{"", "Winter Harbour (2003)", "DVD", "Comedy", Query{Kind: "video", Title: "Winter Harbour", Year: 2003}},
		{"", "Missing bracket (2003", "DVD", "", Query{Kind: "video", Title: "Missing bracket", Year: 2003}},
		{"", "The Long Bridge (2001) 2/2", "DVD", "", Query{Kind: "video", Title: "The Long Bridge", Year: 2001}},
		{"", "Return to port (1989) bonus", "DVD", "", Query{Kind: "video", Title: "Return to port", Year: 1989}},
		{"", "Harbour Watch - TNG (1987–1994) s03", "DVD", "", Query{Kind: "tv", Title: "Harbour Watch - TNG", Year: 1987}},
		{"", "Some Show (2004-) s04d03", "Blu-ray", "", Query{Kind: "tv", Title: "Some Show", Year: 2004}},
		{"", "42 s03d02", "DVD", "", Query{Kind: "tv", Title: "42"}},
		{"", "Lanterns - s02", "Blu-ray", "War", Query{Kind: "tv", Title: "Lanterns"}},
		{"", "Meridian - mini series", "DVD", "", Query{Kind: "tv", Title: "Meridian"}},
		{"", "Meridian Final season d01", "DVD", "", Query{Kind: "video", Title: "Meridian", Whole: "Meridian Final season d01"}},
		{"", "Paper Circus season 1", "DVD", "TV Series", Query{Kind: "tv", Title: "Paper Circus", Whole: "Paper Circus season 1"}},
		{"", "Blue Heron disc 2 bonus", "DVD", "", Query{Kind: "video", Title: "Blue Heron"}},
		{"", "Tower: Disc 3a/b", "DVD", "", Query{Kind: "video", Title: "Tower"}},
		{"", "Alien (Director's Cut)", "4K UHD", "", Query{Kind: "video", Title: "Alien"}},
		{"", "Matrix, The", "DVD", "", Query{Kind: "video", Title: "The Matrix"}},
		{"", "s02", "DVD", "", Query{Kind: "video", Title: "s02"}},
		{"", "Season", "DVD", "", Query{Kind: "video", Title: "Season"}},
		{"", "Disc 1", "DVD", "", Query{Kind: "video", Title: "Disc 1"}},
		{"", "(untitled)", "DVD", "", Query{Kind: "video", Title: "(untitled)"}},
		{"", "1999 A Winter Voyage", "DVD", "", Query{Kind: "video", Title: "1999 A Winter Voyage"}},
		{"Queen", "Greatest Hits CD 2", "Music", "Rock", Query{Kind: "music", Artist: "Queen", Title: "Greatest Hits"}},
		{"", "Queen - Jazz (1978)", "CD", "", Query{Kind: "music", Artist: "Queen", Title: "Jazz", Year: 1978}},
		{"", "Lost", "TV", "", Query{Kind: "tv", Title: "Lost"}},
		{"", "Windows 95", "Software", "", Query{Title: "Windows 95"}},
	} {
		if got := Guess(x.artist, x.title, x.category, x.sub); got != x.want {
			t.Errorf("%q: %+v, want %+v", x.title, got, x.want)
		}
	}
}

func TestGroup(t *testing.T) {
	a := Guess("", "Harbour Watch - TNG (1987–1994) s03", "DVD", "").Group()
	if b := Guess("", "Harbour Watch: TNG (1987-1994) s05d01", "Blu-ray", "").Group(); a != b {
		t.Errorf("%s and %s are the same series", a, b)
	}
	if b := Guess("", "Harbour Watch", "DVD", "").Group(); a == b {
		t.Errorf("%s is something else", b)
	}
}

func TestSure(t *testing.T) {
	film := func(key, title string, year, votes int) Candidate {
		return Candidate{Key: key, Title: title, original: title, Year: year, votes: votes}
	}
	for name, x := range map[string]struct {
		q    Query
		list []Candidate
		want string
	}{
		"nothing":                 {Query{Title: "x"}, nil, ""},
		"spelling":                {Query{Title: "Oceans eleven"}, []Candidate{film("a", "Ocean's Eleven", 2001, 1)}, "a"},
		"accents":                 {Query{Title: "Kod & blod"}, []Candidate{film("a", "Kød and Blod", 2001, 1)}, "a"},
		"other word":              {Query{Title: "Alien"}, []Candidate{film("a", "Aliens", 1986, 900)}, ""},
		"same name, year tells":   {Query{Title: "House", Year: 1985}, []Candidate{film("a", "House", 1977, 900), film("b", "House", 1986, 3)}, "b"},
		"same name, no year":      {Query{Title: "House"}, []Candidate{film("a", "House", 1977, 900), film("b", "House", 1986, 300)}, ""},
		"same name, one is known": {Query{Title: "Heat"}, []Candidate{film("a", "Heat", 1972, 5), film("b", "Heat", 1995, 6000)}, "b"},
		"wrong year":              {Query{Title: "Heat", Year: 1960}, []Candidate{film("a", "Heat", 1995, 6000)}, ""},
		"longer title, right year": {Query{Title: "Star Wars Return of the Jedi", Year: 1983},
			[]Candidate{film("a", "Return of the Jedi", 1983, 1), film("b", "Making of", 1983, 1)}, "a"},
		"one word is too little": {Query{Title: "Batman", Year: 1989}, []Candidate{film("a", "Batman Special", 1989, 1)}, ""},
		"no letters":             {Query{Title: "?!"}, []Candidate{film("a", "...", 1983, 1)}, ""},
		"music, right artist":    {Query{Kind: "music", Title: "Hits", Artist: "Queen"}, []Candidate{{Key: "a", Title: "Hits", By: "Abba"}, {Key: "b", Title: "Hits", By: "The Queen"}}, "b"},
		"music, no artist":       {Query{Kind: "music", Title: "Hits"}, []Candidate{{Key: "a", Title: "Hits", By: "Abba"}}, ""},
	} {
		if got := sure(x.q, x.list); got != x.want {
			t.Errorf("%s: %q, want %q", name, got, x.want)
		}
	}
}
