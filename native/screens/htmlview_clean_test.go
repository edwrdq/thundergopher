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

// bothPaths runs check on the page made from the input directly, and on the
// page made from what mail.Open returns for it, which is what the app does.
func bothPaths(t *testing.T, bodies []string, check func(t *testing.T, i int, page string)) {
	t.Helper()
	opened := openBodies(t, bodies)
	for i := range bodies {
		check(t, i, wrapPage(bodies[i]))
		check(t, i, wrapPage(opened[i]))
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

// The policy lets nothing load: images only from data:, and inline style only
// as attributes.
func TestPageCSPAllowsNoSource(t *testing.T) {
	got := map[string]string{}
	for _, d := range strings.Split(pageCSP, "; ") {
		name, sources, _ := strings.Cut(d, " ")
		if _, ok := got[name]; ok {
			t.Errorf("directive twice: %s", name)
		}
		got[name] = sources
		switch d {
		case "img-src data:", "style-src-attr 'unsafe-inline'":
		default:
			if sources != "'none'" {
				t.Errorf("directive allows a source: %q", d)
			}
		}
	}
	for _, d := range []string{"default-src", "img-src", "style-src", "style-src-attr", "font-src",
		"script-src", "connect-src", "frame-src", "form-action", "base-uri"} {
		if got[d] == "" {
			t.Errorf("missing %s", d)
		}
	}
	for _, bad := range []string{"http", "*", "'self'", "unsafe-eval", "unsafe-hashes", "blob:"} {
		if strings.Contains(pageCSP, bad) {
			t.Errorf("CSP has %s", bad)
		}
	}
}

// What a message is for has to come through.
func TestPageKeepsContent(t *testing.T) {
	const in = `<style>p > a{color:red}</style><table width="10" id="i" class="c"><tr><td style="color:red">A &amp; &lt;b&gt;<br/><img src="data:image/png;base64,AA==" alt="i"></td></tr></table>`
	const want = `<table width="10"><tr><td style="color:red">A &amp; &lt;b&gt;<br><img src="data:image/png;base64,AA==" alt="i"></td></tr></table>`
	if got := cleanPage(in); got != want {
		t.Errorf("got %s", got)
	}
}

func TestPageElements(t *testing.T) {
	cases := [][2]string{
		{`<style>a{}`, ``},
		{`<style/>a{}</style>after`, `after`},
		{`<script/>x</script>after`, `after`},
		{`<title>t</title><head><meta name=x></head>after`, `after`},
		{`<svg/>after`, `after`},
		{`<math />after`, `after`},
		{`<svg><svg></svg>hidden</svg>after`, `after`},
		{`<svg><svg/>hidden</svg>after`, `after`},
		{`<svg><style></svg>after`, `after`},
		{`<svg><title/></svg>after`, `after`},
		{`<math><script>x</math>after`, `after`},
		{`<template/>hidden</template>after`, `after`},
		{`<template><template></template><p>hidden</p></template>after`, `after`},
		{`<select><option>hidden</select>after`, `after`},
		{`<select><option>hidden<select>after`, `after`},
		{`<textarea></p></textarea>after`, `after`},
		{`<iframe><p>x</p></iframe><noembed>x</noembed><noframes>x</noframes>after`, `after`},
		{`<object><param><object></object>x</object>after`, `after`},
		{`</svg></template></style>after`, `after`},
		{`<form><label>name</label><input value=v><button>go</button></form>`, `namego`},
		{`<custom-tag onclick=x>kept</custom-tag>`, `kept`},
		{`<body bgcolor="#ffffff" style="margin:0" onload=x><p>a</p></body>b</html>`, `<div bgcolor="#ffffff" style="margin:0"><p>a</p>b`},
		{`</body><body><body>a`, `<div>a`},
		{`<a href="https://example.test/" href="javascript:x" name=n download>l</a>`, `<a href="https://example.test/" rel="noopener noreferrer">l</a>`},
		{`<area href="https://example.test/"><map name=m>x</map>`, `x`},
		{`<font color="#ff0000" size="+2" face="x">f</font>`, `<font color="#ff0000" size="+2">f</font>`},
		{`<p color=red size=1 alt=a title="&quot;<t>" dir=RTL lang=en-GB>p</p>`, `<p title="&#34;&lt;t&gt;" dir="RTL" lang="en-GB">p</p>`},
		{`<td width="100%" height="20px" align=center valign=top colspan=2 rowspan="3" nowrap>`, `<td width="100%" height="20px" align="center" valign="top" colspan="2" rowspan="3">`},
		{`<table width="-1" height="1e9" border="x" cellpadding="99999" bgcolor="url(x)" align="a b">`, `<table>`},
		{`<img src="data:image/svg+xml;base64,AA=="><img src="data:image/png,<x>"><img src="cid:a"><img src="DATA:IMAGE/GIF;BASE64,R0lG ODlh">`, `<img><img><img><img src="DATA:IMAGE/GIF;BASE64,R0lGODlh">`},
	}
	for _, c := range cases {
		if got := cleanPage(c[0]); got != c[1] {
			t.Errorf("%q: got %q, want %q", c[0], got, c[1])
		}
	}
}
