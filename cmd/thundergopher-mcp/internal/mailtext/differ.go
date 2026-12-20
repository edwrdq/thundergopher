package mailtext

import (
	"regexp"
	"strings"
	"unicode"
)

// reURL matches link targets, which text made from HTML does not have. A match
// ends at the first non-ASCII rune, so text glued to a link is still compared.
var reURL = regexp.MustCompile(`(?i)(?:https?://|www\.|mailto:)[\x21-\x7e]*`)

// unspaced are the scripts written without spaces between words.
var unspaced = []*unicode.RangeTable{
	unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai,
	unicode.Lao, unicode.Khmer, unicode.Myanmar,
}

// Differ reports whether the decoded text of a text/plain part and the text
// FromHTML made of a text/html part show substantially different words. Order
// is not considered.
func Differ(plain, html string) bool {
	a, b := words(plain), words(html)
	if len(a) == 0 || len(b) == 0 {
		return len(a) != len(b)
	}
	count := map[string]int{}
	for _, w := range a {
		count[w]++
	}
	for _, w := range b {
		count[w]--
	}
	onlyA, onlyB := 0, 0
	for _, n := range count {
		onlyA += max(n, 0)
		onlyB += max(-n, 0)
	}
	extra := max(onlyA, onlyB)
	return extra >= 8 || (extra >= 3 && extra*4 > max(len(a), len(b)))
}

// words splits the visible text of s into lower-case words. In scripts without
// spaces every rune counts as a word.
func words(s string) []string {
	s = strings.ToLower(reURL.ReplaceAllString(clean(s), " "))
	var out []string
	var word strings.Builder
	end := func() {
		if word.Len() > 0 {
			out = append(out, word.String())
			word.Reset()
		}
	}
	for _, r := range s {
		switch {
		case joiner(r):
		case !unicode.In(r, unicode.L, unicode.N, unicode.M):
			end()
		case unicode.In(r, unspaced...):
			end()
			out = append(out, string(r))
		default:
			word.WriteRune(r)
		}
	}
	end()
	return out
}
