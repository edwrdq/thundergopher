package screens

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// pageElements parses the finished page and returns the elements of its body.
func pageElements(t *testing.T, page string) []*html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	var out []*html.Node
	var walk func(n *html.Node, inBody bool)
	walk = func(n *html.Node, inBody bool) {
		if n.Type == html.ElementNode {
			if inBody {
				out = append(out, n)
			}
			inBody = inBody || n.Data == "body"
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, inBody)
		}
	}
	walk(doc, false)
	return out
}

func attr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

// bothPaths runs check on the page made from the raw input, and on the page
// made from the same input after mail.Open's sanitizer.
func bothPaths(t *testing.T, bodies []string, check func(t *testing.T, i int, page string)) {
	t.Helper()
	cleaned := openSanitized(t, bodies)
	for i := range bodies {
		check(t, i, wrapPage(bodies[i]))
		check(t, i, wrapPage(cleaned[i]))
	}
}

func TestPageLinks(t *testing.T) {
	cases := []struct {
		href string
		keep bool
	}{
		{"http://example.test/a?b=1&c=2#d", true},
		{"https://example.test/", true},
		{"HTTPS://example.test/", true},
		{"mailto:someone@example.test", true},
		{"page.html", false},
		{"/etc/passwd", false},
		{"../x", false},
		{"//host.example.test/a", false},
		{`\\host\a`, false},
		{"#top", false},
		{"?q=1", false},
		{"", false},
		{"www.example.test", false},
		{"http:page.html", false},
		{"https:/path", false},
		{"http:///path", false},
		{"mailto:", false},
		{"file:///etc/passwd", false},
		{"FILE:///etc/passwd", false},
		{"data:text/html,x", false},
		{"javascript:alert(1)", false},
		{"JaVaScRiPt:alert(1)", false},
		{" javascript:alert(1)", false},
		{"java&#9;script:alert(1)", false},
		{"&#106;avascript:alert(1)", false},
		{"vbscript:x", false},
		{"ftp://example.test/", false},
		{"tel:+100", false},
		{"blob:http://example.test/x", false},
		{"about:blank", false},
		{"cid:part1", false},
		{"smb://host/share", false},
	}
	var bodies []string
	for _, c := range cases {
		bodies = append(bodies, `<a href="`+c.href+`" rel="opener" target="_blank">text</a>`)
	}
	bothPaths(t, bodies, func(t *testing.T, i int, page string) {
		links := 0
		for _, n := range pageElements(t, page) {
			href, ok := attr(n, "href")
			if !ok {
				continue
			}
			links++
			if rel, _ := attr(n, "rel"); rel != linkRel {
				t.Errorf("%q: rel %q", cases[i].href, rel)
			}
			if !cases[i].keep {
				t.Errorf("%q: kept as %q", cases[i].href, href)
			}
		}
		if cases[i].keep && links != 1 {
			t.Errorf("%q: %d links: %s", cases[i].href, links, page)
		}
		if !strings.Contains(page, "text") {
			t.Errorf("%q: link text lost", cases[i].href)
		}
	})
}

func TestPageNoMetaRefresh(t *testing.T) {
	const r = `<meta http-equiv="refresh" content="0;url=http://x.invalid">`
	bodies := []string{
		r,
		`<META HTTP-EQUIV=Refresh CONTENT="0;url=//x.invalid">`,
		`<meta http-equiv="refresh" content="0"/>`,
		"<style></style>" + r,
		"<style/>" + r,
		"<style>" + r + "</style>",
		"<style></style x>" + r,
		"<svg><style>" + r + "</style></svg>",
		"<math><mi><style>" + r,
		"<noscript>" + r + "</noscript>",
		`<noscript><p title="</noscript>` + r + `">`,
		"<textarea></textarea>" + r,
		"<title>" + r + "</title>",
		"<template>" + r + "</template>",
		"<!--x--!>" + r,
		`<p title='">` + r + `'>p</p>`,
		"<plaintext>" + r,
	}
	bothPaths(t, bodies, func(t *testing.T, i int, page string) {
		for _, n := range pageElements(t, page) {
			if n.Data == "meta" {
				t.Errorf("case %d: meta in %s", i, page)
			}
		}
	})
}

func TestPageStripsBaseFormLink(t *testing.T) {
	bodies := []string{
		`<base href="http://x.invalid/"><p>a</p>`,
		`<form action="http://x.invalid/f"><button formaction="http://x.invalid/g">go</button></form>`,
		`<link rel="stylesheet" href="http://x.invalid/l"><link rel=preload href=//x.invalid>`,
		`<table background="http://x.invalid/b"><tr><td>a</td></tr></table>`,
		`<img src="/etc/passwd"><img src="http://x.invalid/p" srcset="http://x.invalid/s 2x">`,
		`<video poster="http://x.invalid/v"></video><blockquote cite="x">q</blockquote>`,
	}
	bothPaths(t, bodies, func(t *testing.T, i int, page string) {
		for _, n := range pageElements(t, page) {
			switch n.Data {
			case "base", "form", "link":
				t.Errorf("case %d: <%s>", i, n.Data)
			}
			for _, a := range n.Attr {
				if strings.Contains(a.Val, "x.invalid") || strings.Contains(a.Val, "passwd") {
					t.Errorf("case %d: %s=%q on <%s>", i, a.Key, a.Val, n.Data)
				}
			}
		}
	})
}

// CSS is left as written; the policy is what makes @import and url() inert, so
// this checks that no directive allows a fetch and the CSS stays CSS. Whether a
// browser obeys the policy needs a browser.
func TestPageCSSInert(t *testing.T) {
	for _, d := range strings.Split(pageCSP, "; ") {
		switch d {
		case "img-src data:", "style-src 'unsafe-inline'":
		default:
			if !strings.HasSuffix(d, " 'none'") {
				t.Errorf("directive allows a source: %q", d)
			}
		}
	}
	for _, d := range []string{"default-src", "img-src", "style-src", "font-src"} {
		if !strings.Contains(pageCSP, d+" ") {
			t.Errorf("missing %s", d)
		}
	}
	page := wrapPage(`<style>@import "http://x.invalid/i.css"; a{background:url(//x.invalid/b)} b::after{content:"</p><meta>"}</style><p style="background:url(/etc/passwd)">p</p>`)
	for _, n := range pageElements(t, page) {
		switch n.Data {
		case "style", "p":
		default:
			t.Errorf("CSS became <%s>: %s", n.Data, page)
		}
	}
	if !strings.Contains(page, `content:"\3C /p>\3C meta>"`) {
		t.Errorf("< not escaped in CSS: %s", page)
	}
}

// What a message is for has to come through.
func TestPageKeepsContent(t *testing.T) {
	const in = `<style>p > a{color:red}</style><table width="10"><tr><td style="color:red">A &amp; &lt;b&gt;<br/><img src="data:image/png;base64,AA==" alt="i"></td></tr></table>`
	const want = `<style>p > a{color:red}</style><table width="10"><tr><td style="color:red">A &amp; &lt;b&gt;<br><img src="data:image/png;base64,AA==" alt="i"></td></tr></table>`
	if got := cleanPage(in); got != want {
		t.Errorf("got %s", got)
	}
	if got := cleanPage("<style>a{}"); got != "<style>a{}</style>" {
		t.Errorf("unclosed style: %s", got)
	}
}
