package sheet

import (
	"strings"
	"unicode/utf8"
)

// Advance widths of Arial for ASCII 32..126, in 1/1000 em. Helvetica and
// Liberation Sans share them, so text fits the same on every platform.
var arial = [95]float64{
	278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 278, 278, 584, 584, 584, 556,
	1015, 667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, 722, 778,
	667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 278, 278, 278, 469, 556,
	333, 556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, 556, 556,
	556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500, 334, 260, 334, 584,
}

// textWidth measures s at the given font size. Non-ASCII letters are assumed
// wide enough to never overflow.
func textWidth(s string, size float64) float64 {
	w := 0.0
	for _, r := range s {
		switch {
		case r >= 32 && r <= 126:
			w += arial[r-32]
		case r == 'æ' || r == 'œ':
			w += 944
		case r < 0x250:
			w += 667
		default:
			w += 1000
		}
	}
	return w * size / 1000
}

// fit makes s fit width by condensing first, then shrinking, then cutting. It
// returns the text, the font size and the horizontal condensing factor.
func fit(s string, size, width float64) (string, float64, float64) {
	const minCondense, minShrink = 0.82, 0.8
	w := textWidth(s, size)
	if w <= width {
		return s, size, 1
	}
	if f := width / w; f >= minCondense {
		return s, size, f
	} else if f >= minCondense*minShrink {
		return s, size * f / minCondense, minCondense
	}
	size *= minShrink
	for s != "" && textWidth(s+"…", size)*minCondense > width {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	return strings.TrimRight(s, " -") + "…", size, minCondense
}

// wrap splits s over two lines at a word boundary, if it needs two.
func wrap(s string, size, width float64) (string, string) {
	if textWidth(s, size) <= width {
		return s, ""
	}
	cut := 0
	for i, r := range s {
		if r == ' ' && textWidth(s[:i], size) <= width {
			cut = i
		}
	}
	if cut == 0 {
		return s, ""
	}
	return s[:cut], s[cut+1:]
}
