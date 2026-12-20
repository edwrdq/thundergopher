package mailtext

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	zwnj = '\u200C'
	zwj  = '\u200D'
)

// cursive are the scripts whose letters join, where a joiner changes how a word
// is spelled.
var cursive = []*unicode.RangeTable{
	unicode.Adlam, unicode.Arabic, unicode.Chorasmian, unicode.Hanifi_Rohingya,
	unicode.Mandaic, unicode.Manichaean, unicode.Mongolian, unicode.Nko,
	unicode.Old_Uyghur, unicode.Phags_Pa, unicode.Psalter_Pahlavi,
	unicode.Sogdian, unicode.Syriac,
}

func joiner(r rune) bool { return r == zwnj || r == zwj }

func cursiveLetter(r rune) bool { return unicode.IsLetter(r) && unicode.In(r, cursive...) }

func virama(r rune) bool { return norm.NFC.PropertiesString(string(r)).CCC() == 9 }

// joiners drops every ZWNJ and ZWJ except where a script needs one. s must
// already be free of other invisible runes.
func joiners(s string) string {
	if !strings.ContainsFunc(s, joiner) {
		return s
	}
	var b strings.Builder
	var last, base rune // last kept rune, and last one that is not a non-spacing mark
	for i, r := range s {
		if joiner(r) {
			next, _ := utf8.DecodeRuneInString(s[i+utf8.RuneLen(r):])
			keep := virama(last)
			if r == zwj {
				keep = keep || virama(next) && unicode.IsLetter(last) || cursiveLetter(base)
			} else {
				keep = keep || cursiveLetter(base) && cursiveLetter(next)
			}
			if !keep {
				continue
			}
		}
		b.WriteRune(r)
		last = r
		if !unicode.Is(unicode.Mn, r) {
			base = r
		}
	}
	return b.String()
}
