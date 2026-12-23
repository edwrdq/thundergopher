package screens

import (
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// A picture the message hides is there to report that the message was opened,
// so it is not fetched. The sanitizer drops most of what hides an element, so
// this looks at the message as received. It errs on the side of "hidden": of
// two declarations that disagree, the one that hides counts.
//
// It knows what a message says about an element itself. It does not know style
// sheets, or a picture that is tiny but does not say so.

// tinyPixels is the size up to which a picture is taken for a tracking pixel.
const tinyPixels = 3

// shownPictures returns the src of every <img> in the message that neither it
// nor an element around it hides.
func shownPictures(in string) map[string]bool {
	shown := map[string]bool{}
	root, err := html.ParseWithOptions(strings.NewReader(in), html.ParseOptionEnableScripting(false))
	if err != nil {
		return shown // nested too deeply: the page is not drawn either
	}
	var walk func(n *html.Node, visible bool)
	walk = func(n *html.Node, visible bool) {
		if n.Type == html.ElementNode {
			h := hidingOf(n)
			if h.gone {
				return
			}
			// Unlike the rest, visibility can be undone further in.
			visible = !h.invisible && (visible || h.visible)
			if n.Data == "img" && visible {
				shown[nodeAttr(n, "src")] = true
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, visible)
		}
	}
	walk(root, true)
	return shown
}

func nodeAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// hiding is what an element does to itself and to what is in it.
type hiding struct {
	gone               bool // nothing in it can be seen
	invisible, visible bool // visibility:hidden or visible
}

func hidingOf(n *html.Node) (h hiding) {
	if n.Data == "template" {
		h.gone = true
	}
	style := ""
	for _, a := range n.Attr {
		switch a.Key {
		case "hidden":
			h.gone = true
		case "style":
			style = a.Val
		}
	}
	// In an address "/*" does not begin a comment, elsewhere it does.
	for _, s := range []string{style, cssComment.ReplaceAllString(style, "")} {
		h.read(n, s)
	}
	return h
}

var (
	cssComment = regexp.MustCompile(`(?s)/\*.*?(?:\*/|$)`)
	cssEscape  = regexp.MustCompile(`(?s)\\(?:[0-9a-fA-F]{1,6}[ \t\r\n\f]?|.)`)
	cssNumber  = regexp.MustCompile(`^\+?((?:[0-9]*\.)?[0-9]+(?:e[+-]?[0-9]+)?)\s*(%|[a-z]*)`)
)

func (h *hiding) read(n *html.Node, style string) {
	decl := map[string][]string{}
	for _, d := range strings.Split(style, ";") {
		if k, v, ok := strings.Cut(d, ":"); ok {
			v, _, _ = strings.Cut(cssPlain(v), "!")
			k = cssPlain(k)
			decl[k] = append(decl[k], strings.TrimSpace(v))
		}
	}
	any := func(k string, is func(string) bool) bool {
		for _, v := range decl[k] {
			if is(v) {
				return true
			}
		}
		return false
	}
	is := func(want ...string) func(string) bool {
		return func(v string) bool {
			for _, w := range want {
				if v == w {
					return true
				}
			}
			return false
		}
	}
	h.gone = h.gone || any("display", is("none")) || any("content-visibility", is("hidden")) ||
		any("opacity", func(v string) bool {
			f, unit, ok := cssLength(v)
			if unit == "%" {
				f /= 100
			}
			return ok && f < .05 || strings.HasPrefix(v, "-")
		})
	h.invisible = h.invisible || any("visibility", is("hidden", "collapse"))
	h.visible = h.visible || any("visibility", is("visible"))

	// Cells and tables grow with what is in them, so a small size in pixels
	// means nothing there: width="1" is how a column is made narrow.
	grows := false
	switch n.Data {
	case "table", "tbody", "thead", "tfoot", "tr", "td", "th", "caption", "colgroup", "col":
		grows = true
	}
	for _, side := range []string{"width", "height"} {
		// A height in percent mostly means none, except on the picture.
		percent := side == "width" || n.Data == "img"
		tiny := func(v string) bool {
			f, unit, ok := cssLength(v)
			if unit == "%" {
				return ok && percent && f < 1
			}
			return ok && f <= tinyPixels
		}
		if any("min-"+side, func(v string) bool { _, _, ok := cssLength(v); return ok && !tiny(v) }) {
			continue // it wins over both others
		}
		size := func(v string) bool { return tiny(v) && (!grows || strings.HasSuffix(v, "%")) }
		if any("max-"+side, tiny) || any(side, size) ||
			len(decl[side]) == 0 && size(strings.TrimSpace(nodeAttr(n, side))) {
			h.gone = true
		}
	}
}

// cssPlain is s in lower case, with escapes written out.
func cssPlain(s string) string {
	s = cssEscape.ReplaceAllStringFunc(s, func(e string) string {
		if c, err := strconv.ParseUint(strings.TrimRight(e[1:], " \t\r\n\f"), 16, 32); err == nil {
			return string(rune(c))
		}
		return e[1:]
	})
	return strings.ToLower(strings.TrimSpace(s))
}

// cssLength reads a length in pixels, or in percent.
func cssLength(v string) (f float64, unit string, ok bool) {
	m := cssNumber.FindStringSubmatch(v)
	if m == nil {
		return 0, "", false
	}
	f, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, "", false
	}
	if m[2] == "%" {
		return f, "%", true
	}
	k, known := map[string]float64{"": 1, "px": 1, "pt": 4. / 3, "pc": 16, "em": 16, "rem": 16, "ex": 8, "ch": 8,
		"in": 96, "cm": 96 / 2.54, "mm": 9.6 / 2.54, "q": 2.4 / 2.54, "vw": 6, "vh": 6, "vmin": 6, "vmax": 6}[m[2]]
	return f * k, "px", known || f == 0
}
