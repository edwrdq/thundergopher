package core

import (
	"html"
	"regexp"
	"strings"

	"github.com/edwrdq/thundergopher/mail"
	"github.com/microcosm-cc/bluemonday"
)

var (
	reDropBlocks = regexp.MustCompile(`(?is)<(style|script|head)\b[^>]*>.*?</(?:style|script|head)\s*>`)
	reComments   = regexp.MustCompile(`(?s)<!--.*?-->`)
	reBreaks     = regexp.MustCompile(`(?i)<br\b[^>]*>|</(?:div|tr|li|h[1-6])\s*>`)
	reParaEnd    = regexp.MustCompile(`(?i)</p\s*>`)
	reLiOpen     = regexp.MustCompile(`(?i)<li\b[^>]*>`)
	reSpaces     = regexp.MustCompile(`[ \t\x{00a0}]+`)
	reNLPad      = regexp.MustCompile(` ?\n ?`)
	reNewlines   = regexp.MustCompile(`\n{3,}`)
	strip        = bluemonday.StrictPolicy()
)

// PlainBody returns a plain-text rendering of m. Text is preferred; otherwise
// the sanitized HTML is converted and fromHTML is true.
// Link targets are dropped; only link text is kept.
func PlainBody(m *mail.Message) (text string, fromHTML bool) {
	if m == nil {
		return "", false
	}
	if t := strings.TrimSpace(m.Text); t != "" {
		return m.Text, false
	}
	s := reDropBlocks.ReplaceAllString(m.SanitizedHTML(), "")
	s = reComments.ReplaceAllString(s, "")
	s = reLiOpen.ReplaceAllString(s, "- ")
	s = reParaEnd.ReplaceAllString(s, "\n\n")
	s = reBreaks.ReplaceAllString(s, "\n")
	s = strip.Sanitize(s)
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\r", "")
	s = reSpaces.ReplaceAllString(s, " ")
	s = reNLPad.ReplaceAllString(s, "\n")
	s = reNewlines.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s), true
}
