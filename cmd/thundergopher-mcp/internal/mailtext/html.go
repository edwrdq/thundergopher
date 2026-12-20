package mailtext

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

var (
	reSpaces   = regexp.MustCompile(`[ \t\x{00a0}]+`)
	reNLPad    = regexp.MustCompile(` ?\n ?`)
	reNewlines = regexp.MustCompile(`\n{3,}`)
)

// FromHTML reduces HTML to the text a reader would see. Link and image
// addresses are dropped and nothing is fetched. Elements hidden by the hidden
// attribute, aria-hidden or inline style are left out; stylesheet rules are not
// evaluated. HTML that cannot be parsed yields no text at all, never the input.
func FromHTML(s string) string {
	// Scripting is off, as in a mail client, so <noscript> holds elements
	// rather than raw text.
	doc, err := html.ParseWithOptions(strings.NewReader(s), html.ParseOptionEnableScripting(false))
	if err != nil {
		return ""
	}
	var b strings.Builder
	walk(&b, doc, textState{})
	out := strings.ReplaceAll(b.String(), "\r", "")
	out = reSpaces.ReplaceAllString(out, " ")
	out = reNLPad.ReplaceAllString(out, "\n")
	out = reNewlines.ReplaceAllString(out, "\n\n")
	return strings.TrimSpace(out)
}

// textState is the inherited styling that hides text but that a descendant can
// override.
type textState struct {
	zeroFont  bool // font-size is zero
	rootZero  bool // the root font-size is zero, so rem is zero too
	invisible bool // visibility is hidden or collapse
}

// notDisplayed are elements whose content is never shown as text.
var notDisplayed = map[string]bool{
	"audio": true, "canvas": true, "datalist": true, "head": true,
	"iframe": true, "noembed": true, "noframes": true, "script": true,
	"style": true, "svg": true, "template": true, "title": true, "video": true,
}

func walk(b *strings.Builder, n *html.Node, st textState) {
	switch n.Type {
	case html.TextNode:
		switch {
		case strings.TrimSpace(n.Data) == "":
			// Keeps words apart where a zero-size layout container holds
			// the space between two visible children.
			if st.zeroFont || st.invisible {
				b.WriteByte(' ')
			} else {
				b.WriteString(n.Data)
			}
		case st.zeroFont: // takes no room
		case st.invisible: // blank, but takes room
			b.WriteByte(' ')
		default:
			b.WriteString(n.Data)
		}
		return
	case html.ElementNode:
		if notDisplayed[n.Data] {
			return
		}
		var ok bool
		if st, ok = enter(n, st); !ok {
			return
		}
		switch n.Data {
		case "br":
			b.WriteByte('\n')
		case "li":
			if !st.zeroFont && !st.invisible {
				b.WriteString("- ")
			}
		}
	case html.DocumentNode:
	default: // comments, doctype
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(b, c, st)
	}
	if n.Type == html.ElementNode {
		switch n.Data {
		case "p":
			b.WriteString("\n\n")
		case "div", "tr", "li", "h1", "h2", "h3", "h4", "h5", "h6":
			b.WriteByte('\n')
		case "td", "th":
			b.WriteByte(' ')
		}
	}
}

// enter returns the state inside element n. ok is false if the whole subtree is
// hidden and no descendant can show itself again.
func enter(n *html.Node, st textState) (_ textState, ok bool) {
	var style, aria string
	var haveStyle, haveAria bool
	for _, a := range n.Attr {
		// As in a browser, the first of duplicate attributes counts.
		switch a.Key {
		case "hidden":
			return st, false
		case "style":
			if !haveStyle {
				style, haveStyle = a.Val, true
			}
		case "aria-hidden":
			if !haveAria {
				aria, haveAria = a.Val, true
			}
		}
	}
	if strings.EqualFold(strings.TrimSpace(aria), "true") {
		return st, false
	}
	decl := parseStyle(style)
	if decl["display"] == "none" {
		return st, false
	}
	if v, ok := number(decl["opacity"]); ok && v.value <= 0 {
		return st, false
	}
	switch decl["visibility"] {
	case "hidden", "collapse":
		st.invisible = true
	case "visible", "initial":
		st.invisible = false
	}
	switch fontSizeKind(decl["font-size"]) {
	case sizeZero:
		st.zeroFont = true
	case sizeAbsolute:
		st.zeroFont = false
	case sizeRootRelative:
		st.zeroFont = st.rootZero
	}
	if n.Data == "html" {
		st.rootZero = st.zeroFont
	}
	return st, true
}
