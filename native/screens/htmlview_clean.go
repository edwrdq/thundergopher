package screens

// The second pass over the message, for the browser page only. The mail
// package's sanitizer is shared and keeps relative links; in a page opened
// from disk those point at local files.
//
// Nothing of the input is copied through as markup: every tag is written again
// from its parsed name and attributes, text is escaped, and style sheets lose
// every "<", so no content can turn into an element.

import (
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// linkRel is set on every link that stays.
const linkRel = "noopener noreferrer"

var plainName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// droppedTags are never written. Their text stays, except for rawDropped.
var droppedTags = map[string]bool{
	"applet": true, "base": true, "embed": true, "form": true, "frame": true,
	"frameset": true, "iframe": true, "link": true, "math": true, "meta": true,
	"noembed": true, "noframes": true, "noscript": true, "object": true,
	"plaintext": true, "script": true, "svg": true, "template": true,
	"textarea": true, "title": true, "xmp": true,
}

// rawDropped are dropped together with their content.
var rawDropped = map[string]bool{"iframe": true, "noembed": true, "noframes": true, "script": true}

// droppedAttrs carry an address, or act on a link or a page.
var droppedAttrs = map[string]bool{
	"action": true, "background": true, "cite": true, "codebase": true,
	"data": true, "formaction": true, "http-equiv": true, "icon": true,
	"longdesc": true, "manifest": true, "ping": true, "poster": true,
	"profile": true, "rel": true, "srcdoc": true, "srcset": true,
	"target": true, "usemap": true,
}

// cleanPage keeps only absolute http, https and mailto links, and only data:
// images as sources. CSS is not rewritten: pageCSP is what stops @import and
// url().
func cleanPage(in string) string {
	var out strings.Builder
	z := html.NewTokenizer(strings.NewReader(in))
	inStyle, skip := false, false
	for {
		switch z.Next() {
		case html.ErrorToken:
			if inStyle {
				out.WriteString("</style>")
			}
			return out.String()
		case html.TextToken:
			switch {
			case skip:
			case inStyle: // "\3C " is "<" to CSS
				out.WriteString(strings.ReplaceAll(string(z.Text()), "<", `\3C `))
			default:
				out.WriteString(html.EscapeString(string(z.Text())))
			}
		case html.StartTagToken:
			t := z.Token()
			skip = rawDropped[t.Data]
			if writeTag(&out, t) && t.Data == "style" {
				inStyle = true
			}
		case html.SelfClosingTagToken:
			// A browser ignores the slash on <style/>, so it is not written.
			if t := z.Token(); t.Data != "style" {
				writeTag(&out, t)
			}
		case html.EndTagToken:
			t := z.Token()
			skip = false
			if t.Data == "style" {
				if !inStyle {
					continue
				}
				inStyle = false
			}
			if plainName.MatchString(t.Data) && !droppedTags[t.Data] {
				out.WriteString("</" + t.Data + ">")
			}
		}
		// Comments and doctypes are left out.
	}
}

// writeTag writes a start tag again and reports whether it did.
func writeTag(out *strings.Builder, t html.Token) bool {
	if !plainName.MatchString(t.Data) || droppedTags[t.Data] {
		return false
	}
	out.WriteString("<" + t.Data)
	linked := false
	for _, a := range t.Attr {
		v := a.Val
		switch {
		case !plainName.MatchString(a.Key), droppedAttrs[a.Key], strings.HasPrefix(a.Key, "on"):
			continue
		case a.Key == "href":
			var ok bool
			if v, ok = absoluteLink(v); !ok || linked || (t.Data != "a" && t.Data != "area") {
				continue
			}
			linked = true
		case a.Key == "src":
			if !strings.HasPrefix(strings.ToLower(v), "data:image/") {
				continue
			}
		}
		out.WriteString(" " + a.Key + `="` + html.EscapeString(v) + `"`)
	}
	if linked {
		out.WriteString(` rel="` + linkRel + `"`)
	}
	out.WriteString(">")
	return true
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
