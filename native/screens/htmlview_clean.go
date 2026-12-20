package screens

// The sanitizer of the browser page, and the only one between a hostile
// message and that page: it gets the HTML as received. It is separate from the
// mail package's policy, which the Wails app shares.
//
// Nothing of the input is copied through as markup. Only the elements and
// attributes listed here are written again, from their parsed names and
// values; style attributes are rebuilt by cleanStyle; text is escaped.

import (
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// linkRel is set on every link that stays.
const linkRel = "noopener noreferrer"

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// allowedTags are written. <body> is written as a <div>. Any other tag is left
// out and its text stays, except for hiddenTags.
var allowedTags = wordSet("a abbr acronym address article aside b bdi bdo big blockquote br " +
	"caption center cite code col colgroup dd del dfn div dl dt em figcaption figure font " +
	"footer h1 h2 h3 h4 h5 h6 header hr i img ins kbd li main mark nav ol p pre q s samp " +
	"section small span strike strong sub sup table tbody td tfoot th thead time tr tt u " +
	"ul var wbr")

// hiddenTags are left out together with their content.
var hiddenTags = wordSet("applet iframe math noembed noframes noscript object script select " +
	"style svg template textarea title xmp")

// attrRules are the attributes written on any element, and the values they may
// have (surrounding space removed). href, src, style, alt, title and the font
// attributes are handled in cleanAttr.
var attrRules = map[string]*regexp.Regexp{
	"align":       regexp.MustCompile(`(?i)^(?:left|right|center|justify|top|middle|bottom)$`),
	"valign":      regexp.MustCompile(`(?i)^(?:top|middle|bottom|baseline)$`),
	"dir":         regexp.MustCompile(`(?i)^(?:ltr|rtl|auto)$`),
	"lang":        regexp.MustCompile(`^[A-Za-z]{1,8}(?:-[A-Za-z0-9]{1,8}){0,3}$`),
	"width":       dimension,
	"height":      dimension,
	"bgcolor":     legacyColor,
	"border":      smallNumber,
	"cellpadding": smallNumber,
	"cellspacing": smallNumber,
	"colspan":     smallNumber,
	"rowspan":     smallNumber,
}

var (
	dimension   = regexp.MustCompile(`^\d{1,4}(?:\.\d{1,2})?(?:%|px)?$`)
	smallNumber = regexp.MustCompile(`^\d{1,3}$`)
	legacyColor = regexp.MustCompile(`(?i)^(?:#?[0-9a-f]{6}|#[0-9a-f]{3}|transparent|` + cssColorName + `)$`)
	fontSize    = regexp.MustCompile(`^[+-]?[1-7]$`)
	dataImage   = regexp.MustCompile(`(?i)^data:image/(?:png|jpeg|gif|webp);base64,[a-z0-9+/]*={0,2}$`)
)

// cleanPage rewrites a message's HTML to the allowed elements and attributes.
func cleanPage(in string) string {
	var out strings.Builder
	z := html.NewTokenizer(strings.NewReader(in))
	hidden, depth := "", 0 // the hiddenTags element we are inside of
	body := false
	for {
		kind := z.Next()
		switch kind {
		case html.ErrorToken:
			return out.String()
		case html.TextToken:
			if hidden == "" {
				out.WriteString(html.EscapeString(string(z.Text())))
			}
			continue
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
		default: // comments and doctypes
			continue
		}
		t := z.Token()
		start := kind != html.EndTagToken
		// A browser honours the slash of <x/> only in SVG and MathML.
		foreign := func(name string) bool { return name == "svg" || name == "math" }
		if hidden != "" {
			if start && foreign(hidden) {
				z.NextIsNotRawText() // <style> in SVG has ordinary children
			}
			switch {
			case t.Data != hidden:
			case !start, hidden == "select": // <select> closes an open one
				if depth--; depth == 0 {
					hidden = ""
				}
			case !(kind == html.SelfClosingTagToken && foreign(hidden)):
				depth++
			}
			continue
		}
		switch {
		case start && hiddenTags[t.Data]:
			if !(kind == html.SelfClosingTagToken && foreign(t.Data)) {
				hidden, depth = t.Data, 1
			}
		case start && t.Data == "body":
			// Kept for the page's colours. It is never closed here: a browser
			// puts what follows </body> in the body too.
			if !body {
				body = true
				writeTag(&out, "div", t.Attr)
			}
		case start && allowedTags[t.Data]:
			writeTag(&out, t.Data, t.Attr)
		case !start && allowedTags[t.Data]:
			out.WriteString("</" + t.Data + ">")
		}
	}
}

// writeTag writes a start tag again with the attributes that pass.
func writeTag(out *strings.Builder, tag string, attrs []html.Attribute) {
	out.WriteString("<" + tag)
	seen := map[string]bool{}
	linked := false
	for _, a := range attrs {
		if seen[a.Key] { // a browser reads the first
			continue
		}
		seen[a.Key] = true
		v, ok := cleanAttr(tag, a.Key, a.Val)
		if !ok {
			continue
		}
		linked = linked || a.Key == "href"
		out.WriteString(" " + a.Key + `="` + html.EscapeString(v) + `"`)
	}
	if linked {
		out.WriteString(` rel="` + linkRel + `"`)
	}
	out.WriteString(">")
}

// cleanAttr returns the value to write for an attribute, or false to drop it.
func cleanAttr(tag, key, val string) (string, bool) {
	trimmed := strings.Trim(val, " \t\r\n\f")
	switch key {
	case "style":
		v := cleanStyle(val)
		return v, v != ""
	case "title":
		return val, true
	case "alt":
		return val, tag == "img"
	case "href":
		if tag != "a" {
			return "", false
		}
		return absoluteLink(val)
	case "src": // only images carried in the message itself
		v := strings.Join(strings.Fields(val), "")
		return v, tag == "img" && dataImage.MatchString(v)
	case "color":
		return trimmed, tag == "font" && legacyColor.MatchString(trimmed)
	case "size":
		return trimmed, tag == "font" && fontSize.MatchString(trimmed)
	}
	rule, ok := attrRules[key]
	return trimmed, ok && rule.MatchString(trimmed)
}

// absoluteLink accepts http://host, https://host and mailto: addresses.
func absoluteLink(s string) (string, bool) {
	s = strings.Trim(s, " \t\r\n\f")
	u, err := url.Parse(s)
	if err != nil {
		return "", false
	}
	lower := strings.ToLower(s)
	switch u.Scheme {
	case "http", "https":
		return s, strings.HasPrefix(lower, u.Scheme+"://") && u.Hostname() != ""
	case "mailto":
		return s, strings.HasPrefix(lower, "mailto:") && u.Opaque != ""
	}
	return "", false
}
