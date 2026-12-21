package screens

import (
	"errors"
	"net/url"
	"regexp"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxLinkLen is the longest address that is made clickable. Longer ones stay
// plain visible text (the confirm box must always show the whole address).
const maxLinkLen = 2048

// linkRe finds the start of a link candidate: http://, https://, mailto: or a
// bare www. host. The candidate runs to the next space, angle bracket, quote or
// control character; trimLink then drops trailing punctuation.
var linkRe = regexp.MustCompile("(?i)(?:https?://|mailto:|www\\.)[^\\s<>\"\\x00-\\x1f\\x7f]+")

// linkMatch is one link found in a line of text.
type linkMatch struct {
	Start, End int    // byte offsets of the visible text in the line
	Text       string // the text as written in the message
	URL        string // what would be opened: Text, or https:// + Text for www.
}

// findLinks returns the links in one line of text, in order. The visible text
// of a link is always exactly what the message contains; a bare www. link has
// URL = "https://" + Text, which the confirm box shows in full.
func findLinks(line string) []linkMatch {
	var out []linkMatch
	for _, loc := range linkRe.FindAllStringIndex(line, -1) {
		s, e := loc[0], loc[1]
		if s > 0 {
			// Not in the middle of a word or of a longer host name.
			p, _ := utf8.DecodeLastRuneInString(line[:s])
			if unicode.IsLetter(p) || unicode.IsDigit(p) || p == '_' || p == '.' || p == '/' || p == '@' {
				continue
			}
		}
		e = s + trimLink(line[s:e])
		txt := line[s:e]
		u := txt
		lower := strings.ToLower(txt)
		switch {
		case strings.HasPrefix(lower, "www."):
			host := lower
			if i := strings.IndexAny(host, "/?#:"); i >= 0 {
				host = host[:i]
			}
			if strings.Count(host, ".") < 2 || strings.HasSuffix(host, ".") {
				continue
			}
			u = "https://" + txt
		case strings.HasPrefix(lower, "mailto:"):
			if !strings.Contains(txt, "@") || len(txt) <= len("mailto:@") {
				continue
			}
		default:
			i := strings.Index(txt, "://")
			if len(txt) <= i+3 {
				continue
			}
		}
		if len(u) > maxLinkLen {
			continue
		}
		out = append(out, linkMatch{Start: s, End: e, Text: txt, URL: u})
	}
	return out
}

// trimLink returns how many bytes of s belong to the link: trailing
// punctuation and unbalanced closing brackets are cut ("(see https://x.y/z)."
// is https://x.y/z).
func trimLink(s string) int {
	for len(s) > 0 {
		c := s[len(s)-1]
		switch c {
		case '.', ',', ';', ':', '!', '?', '\'', '*':
			s = s[:len(s)-1]
			continue
		case ')', ']', '}':
			open := map[byte]byte{')': '(', ']': '[', '}': '{'}[c]
			if strings.Count(s, string(c)) > strings.Count(s, string(open)) {
				s = s[:len(s)-1]
				continue
			}
		}
		break
	}
	return len(s)
}

// errBadLink is returned for an address the reader refuses to open.
var errBadLink = errors.New("link not allowed")

// validateOpenURL accepts only plain http, https and mailto addresses without
// spaces, control or invisible formatting characters. It returns the address
// to hand to the opener. Everything else (javascript:, file:, data:, ...) is
// refused.
func validateOpenURL(s string) (string, error) {
	if s == "" || len(s) > maxLinkLen {
		return "", errBadLink
	}
	for _, r := range s {
		if r > unicode.MaxASCII || unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			// Non-ASCII is refused too: look-alike host names are the usual
			// trick behind a link that reads differently from where it goes.
			return "", errBadLink
		}
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", errBadLink
	}
	switch u.Scheme {
	case "http", "https":
		if u.Host == "" || u.Hostname() == "" {
			return "", errBadLink
		}
	case "mailto":
		if u.Opaque == "" || !strings.Contains(u.Opaque, "@") {
			return "", errBadLink
		}
	default:
		return "", errBadLink
	}
	// The scheme must be at the very start, spelled in ASCII letters only, so
	// the string can never be read as an option by the opener.
	if !strings.HasPrefix(strings.ToLower(s), u.Scheme+":") {
		return "", errBadLink
	}
	return s, nil
}

// URLOpener opens an address outside the app. Tests use a fake; the real one
// is xdgOpener. It is only ever called after the user confirmed the exact
// address in the reader, and always off the UI goroutine.
type URLOpener interface {
	Open(url string) error
}

// xdgOpener hands the address to the system opener (xdg-open, open or
// rundll32) as one argument (no shell).
type xdgOpener struct{}

func (xdgOpener) Open(u string) error {
	v, err := validateOpenURL(u)
	if err != nil {
		return err
	}
	cmd := openCmd(runtime.GOOS, v)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
