package screens

import (
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

const (
	hostileRefresh = `<meta http-equiv="refresh" content="0;url=http://x.invalid/r">`
	hostileCSP     = `<meta http-equiv="Content-Security-Policy" content="default-src *">`
	hostileAll     = hostileRefresh + hostileCSP + `<base href="http://x.invalid/"><link rel="stylesheet" href="http://x.invalid/l"><script>alert(1)</script><form action="http://x.invalid/f"><button formaction="http://x.invalid/b">go</button></form><iframe src="http://x.invalid/i"></iframe>`
)

// escaped is hostileRefresh written as entities.
var escapedRefresh = strings.NewReplacer("<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(hostileRefresh)

// Every case goes through the real mail.Open, then the page made from its raw
// HTML is parsed as a browser would and checked for what became live.
func TestHostileHTML(t *testing.T) {
	type tc struct{ name, charset, body string }
	body := func(name, b string) tc { return tc{name, "utf-8", b} }
	cases := []tc{
		body("style breakout", "<style></style>"+hostileAll),
		body("style breakout upper case", "<STYLE></StYlE>"+hostileAll),
		body("style breakout slash space", "<style></style/ >"+hostileAll),
		body("style breakout slash tag", "<style></style/"+hostileAll),
		body("style breakout attribute", "<style></style x>"+hostileAll),
		body("style breakout newline", "<style></style\r\n>"+hostileAll),
		body("style end tag with NUL", "<style></style\x00>"+hostileAll),
		body("style name with NUL", "<style></sty\x00le>"+hostileAll),
		body("self-closing style", "<style/>"+hostileAll),
		body("self-closing style then end", "<style/></style>"+hostileAll),
		body("self-closing style after style", "<style></style><style />"+escapedRefresh+hostileAll),
		body("entities after style", "<style></style>"+escapedRefresh),
		body("numeric entities after style", "<style></style>&#60;meta http-equiv=refresh content=0&#62;&#x3c;base href=//x.invalid&#x3e;"),
		body("entities inside style", "<style>&lt;/style&gt;"+escapedRefresh+"</style>"+escapedRefresh),
		body("entities after self-closing style", "<style/></style/>"+escapedRefresh),
		body("markup inside script", "<script>"+hostileAll+"</script>"),
		body("self-closing script", "<script/>"+hostileAll),
		body("noscript", "<noscript>"+hostileAll+"</noscript>"),
		body("style in noscript", `<noscript><p title="</noscript>`+hostileRefresh+`">`),
		body("base", `<base href="http://x.invalid/"><BASE target=_blank><a href="x">l</a>`),
		body("meta refresh", hostileRefresh+`<META HTTP-EQUIV=Refresh CONTENT="0;url=//x.invalid">`),
		body("second CSP", hostileCSP),
		body("form action", `<form action="http://x.invalid/f" method=post><input name=a><input type=submit formaction="http://x.invalid/g"></form>`),
		body("a target", `<a href="http://x.invalid/a" target="_top" ping="http://x.invalid/p">l</a><area href="http://x.invalid/b" target=x>`),
		body("javascript and data links", `<a href="javascript:alert(1)">j</a><a href="data:text/html,x">d</a><img src=x onerror=alert(1)>`),
		body("link", `<link rel="preload" as="image" href="http://x.invalid/a"><link rel="dns-prefetch" href="//x.invalid">`),
		body("css import", `<style>@import url("http://x.invalid/i.css"); @import "//x.invalid/j.css";</style>`),
		body("css url", `<style>body{background:url(http://x.invalid/bg)}@font-face{font-family:f;src:url(http://x.invalid/font)}</style><p style="background-image:url(http://x.invalid/s)">p</p>`),
		body("meta charset utf-7", `<meta charset="utf-7">+ADw-meta http-equiv=refresh content=0+AD4-`),
		tc{"header charset utf-7", "utf-7", `+ADw-meta http-equiv=refresh content=0+AD4-+ADw-/style+AD4-` + hostileAll},
		tc{"header charset windows-1251", "windows-1251", "<style></style>\xe0" + hostileAll},
		tc{"header charset utf-16", "utf-16le", "<style></style>" + hostileAll},
		body("BOM", "\xef\xbb\xbf<style></style>\xef\xbb\xbf"+hostileAll),
		tc{"ISO-2022-JP", "iso-2022-jp", "<style>\x1b$B</style>" + hostileAll + "\x1b(B"},
		tc{"ISO-2022-JP in our utf-8", "utf-8", "\x1b$B<style></style>\x1b(J" + hostileAll},
		body("unclosed style", "<style>"+hostileAll),
		body("unclosed comment", "<style><!--</style>"+hostileAll),
		body("plaintext", "<plaintext>"+hostileAll),
		body("svg style", "<svg><style>"+hostileAll+"</style></svg>"),
	}
	raws := make([]string, len(cases))
	for i, c := range cases {
		raws[i] = htmlMessage(c.charset, c.body)
	}
	opened := openRaw(t, raws)
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) { checkPage(t, wrapPage(opened[i])) })
	}
}

// The page's own list, written out again so that a change to the sanitizer's
// is noticed.
var (
	pageTags = wordSet("html head title meta body a abbr acronym address article aside b bdi bdo " +
		"big blockquote br caption center cite code col colgroup dd del dfn div dl dt em " +
		"figcaption figure font footer h1 h2 h3 h4 h5 h6 header hr i img ins kbd li main mark " +
		"nav ol p pre q s samp section small span strike strong sub sup table tbody td tfoot th " +
		"thead time tr tt u ul var wbr")
	pageAttrs = wordSet("style width height align valign bgcolor cellpadding cellspacing border " +
		"colspan rowspan color size alt title dir lang href src rel")
)

// checkAllowed rejects any element, attribute or style declaration that is not
// on the list.
func checkAllowed(t *testing.T, n *html.Node) {
	t.Helper()
	if !pageTags[n.Data] || n.Namespace != "" {
		t.Errorf("element <%s> %q", n.Data, n.Namespace)
	}
	if n.Data == "meta" { // ours; compared as a whole by checkPage
		return
	}
	for _, a := range n.Attr {
		switch {
		case !pageAttrs[a.Key] || a.Namespace != "":
			t.Errorf("attribute %s on <%s>", a.Key, n.Data)
		case a.Key == "style":
			checkStyle(t, a.Val)
		case a.Key == "src" && !strings.HasPrefix(strings.ToLower(a.Val), "data:image/"):
			t.Errorf("src %q", a.Val)
		case a.Key == "href":
			if _, ok := absoluteLink(a.Val); !ok {
				t.Errorf("href %q", a.Val)
			}
		}
	}
}

func checkPage(t *testing.T, page string) {
	t.Helper()
	if !strings.HasPrefix(page, pageHead) {
		t.Fatal("the page does not start with our head")
	}
	if _, name, _ := charset.DetermineEncoding([]byte(page), ""); name != "utf-8" {
		t.Errorf("sniffed charset %q", name)
	}
	ourMetas := []string{
		"http-equiv=Content-Security-Policy content=" + pageCSP,
		"charset=utf-8",
		"name=referrer content=no-referrer",
		"http-equiv=x-dns-prefetch-control content=off",
	}
	// A browser with scripting off reads <noscript> content as markup.
	for _, scripting := range []bool{true, false} {
		doc, err := html.ParseWithOptions(strings.NewReader(page), html.ParseOptionEnableScripting(scripting))
		if err != nil {
			t.Fatal(err)
		}
		var metas []string
		var head *html.Node
		var walk func(n *html.Node)
		walk = func(n *html.Node) {
			if n.Type == html.ElementNode {
				checkAllowed(t, n)
				var attrs []string
				for _, a := range n.Attr {
					attrs = append(attrs, a.Key+"="+a.Val)
					v := strings.ToLower(strings.TrimSpace(a.Val))
					switch {
					case strings.HasPrefix(a.Key, "on"), a.Key == "target", a.Key == "ping",
						a.Key == "action", a.Key == "formaction", a.Key == "srcdoc",
						a.Key == "http-equiv" && n.Data != "meta",
						a.Key == "href" && (strings.HasPrefix(v, "javascript:") || strings.HasPrefix(v, "data:")):
						t.Errorf("live attribute %s on <%s>", a.Key, n.Data)
					}
				}
				switch n.Data {
				case "head":
					head = n
				case "meta":
					metas = append(metas, strings.Join(attrs, " "))
				case "style", "base", "link", "script", "iframe", "frame", "frameset", "form", "object", "embed", "applet", "svg", "math":
					t.Errorf("live <%s>", n.Data)
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(doc)
		if !slices.Equal(metas, ourMetas) {
			t.Errorf("meta elements: %q", metas)
		}
		first := head.FirstChild
		if first == nil || first.Type != html.ElementNode || first.Data != "meta" ||
			len(first.Attr) != 2 || first.Attr[0].Val != "Content-Security-Policy" || first.Attr[1].Val != pageCSP {
			t.Error("the CSP is not the first element in head")
		}
	}
}
