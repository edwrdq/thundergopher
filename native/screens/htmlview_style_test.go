package screens

import (
	"regexp"
	"strings"
	"testing"
	"unicode"
)

var (
	styleProps = wordSet("color background-color font-family font-size font-weight font-style " +
		"text-align text-decoration line-height padding padding-top padding-right padding-bottom " +
		"padding-left margin margin-top margin-right margin-bottom margin-left width height " +
		"max-width border border-width border-style border-color border-radius border-collapse " +
		"border-spacing border-top border-right border-bottom border-left border-top-width " +
		"border-right-width border-bottom-width border-left-width border-top-style " +
		"border-right-style border-bottom-style border-left-style border-top-color " +
		"border-right-color border-bottom-color border-left-color vertical-align white-space display")
	styleDisplays = wordSet("none block inline inline-block table inline-table table-row table-cell " +
		"table-row-group table-header-group table-footer-group table-column table-column-group table-caption")
	// Banned anywhere. Property names such as position are checked against
	// styleProps instead: as a quoted font name the word does nothing.
	styleBanned = []string{`\`, "/*", "*/", "@", "<", ">", "{", "}", "url(", "expression", "javascript",
		"behavior", "binding"}
	negative   = regexp.MustCompile(`(^|[ :,(])-[0-9.]`)
	quoted     = regexp.MustCompile(`'[^']*'|"[^"]*"`)
	cssNumFunc = regexp.MustCompile(`(rgb|hsl)a?\([0-9 .,%]*\)`)
)

// checkStyle asserts the invariant of a written style attribute.
func checkStyle(t *testing.T, style string) {
	t.Helper()
	if style == "" {
		return
	}
	if len(style) > maxStyleOut {
		t.Errorf("style of %d bytes", len(style))
	}
	for _, r := range style {
		if r < ' ' || r > unicode.MaxASCII-1 {
			t.Errorf("rune %U in style %q", r, style)
		}
	}
	for _, bad := range styleBanned {
		if strings.Contains(style, bad) {
			t.Errorf("%q in style %q", bad, style)
		}
	}
	if negative.MatchString(quoted.ReplaceAllString(style, `''`)) {
		t.Errorf("negative number in %q", style)
	}
	if strings.ContainsAny(cssNumFunc.ReplaceAllString(style, ""), "()") {
		t.Errorf("parentheses in %q", style)
	}
	if strings.Count(style, `"`)%2 != 0 || strings.Count(style, `'`)%2 != 0 {
		t.Errorf("open quote in %q", style)
	}
	for _, d := range strings.Split(style, ";") {
		name, value, ok := strings.Cut(d, ":")
		value = strings.TrimSuffix(value, " !important")
		if !ok || !styleProps[name] || value == "" || len(value) > maxStyleValue || strings.ContainsAny(value, ":!") {
			t.Errorf("declaration %q", d)
		}
		if name == "display" && !styleDisplays[value] {
			t.Errorf("display %q", value)
		}
	}
}

// hostileStyles are style attribute values, as the HTML source has them, and
// what must be left of them.
var hostileStyles = []struct{ in, want string }{
	{`background:url(javascript:alert(1))`, ``},
	{`background-image:url(http://x.invalid/a)`, ``},
	{`background:red url(//x.invalid/a)`, ``},
	{`background-color:url(x)`, ``},
	{`background:\75rl(//x.invalid)`, ``},
	{`background:u\72l(//x.invalid)`, ``},
	{`background:\000075rl(x);color:red`, `color:red`},
	{`b\61 ckground:red`, ``},
	{`width:expression(alert(1))`, ``},
	{`width:EXPRESSION(1);color:red`, `color:red`},
	{`behavior:url(#default#x)`, ``},
	{`font-family:behavior;color:red`, `color:red`},
	{`font-family:'javascript';color:red`, `color:red`},
	{`-moz-binding:url(//x.invalid/b#x)`, ``},
	{`position:fixed;top:0;left:0;width:100%;height:100%;z-index:99999`, `width:100%;height:100%`},
	{`position:absolute`, ``},
	{`z-index:1;transform:scale(9);opacity:0;float:left;visibility:hidden;filter:blur(1px);content:'x';overflow:hidden;clip-path:none`, ``},
	{`margin:-500px 0 0;margin-top:-1px;width:-5px;padding:-1em;line-height:-1`, ``},
	{`margin:0 -1px;color:red`, `color:red`},
	{`width:calc(100% - 1px);color:var(--x);height:attr(x)`, ``},
	{`@import url(//x.invalid/a.css);color:red`, `color:red`},
	{`@import "//x.invalid/a.css";`, ``},
	{`po/**/sition:fixed`, ``},
	{`col/**/or:red`, ``},
	{`color:r/**/ed`, ``},
	{`color:red/*;position:fixed`, ``},
	{`/*x*/color:red;width:1px`, `width:1px`},
	{`POSITION:FIXED;COLOR:RED;Display:NONE`, `color:red;display:none`},
	{`display:flex;display:contents;display:grid;display:list-item`, ``},
	{"\uff43olor:red", ``},
	{"color:\uff52ed", ``},
	{"bac\u212aground-color:red", ``},
	{"w\u0130dth:1px", ``},
	{"col\u200bor:red", ``},
	{"color:red\u200b", ``},
	{"color:\u00a0red", ``},
	{"font-family:'\u0430rial'", ``},
	{"co\x00lor:red", ``},
	{"color:r\x00ed", ``},
	{"color:red\x0b", ``},
	{"color:\nred;\r\n\twidth\n:\f1px", `color:red;width:1px`},
	{"posi\ntion:fixed", ``},
	{`background:&#117;rl(//x.invalid)`, ``},
	{`background:url&lpar;//x.invalid&rpar;`, ``},
	{`&#112;osition:fixed`, ``},
	{`color:red&#59;position:fixed`, `color:red`},
	{`color:red&quot;;position:fixed`, ``},
	{`color:&#92;72 ed`, ``},
	{`content:'a;color:red;b';width:1px`, `width:1px`},
	{`font-family:'a;position:fixed';width:1px`, `width:1px`},
	{`font-family:'Open Sans', Arial, -apple-system, sans-serif`, `font-family:'open sans', arial, -apple-system, sans-serif`},
	{`font-family:&quot;Segoe UI&quot;`, `font-family:"segoe ui"`},
	{`width:1px;font-family:'open;color:red`, `width:1px`},
	{`font-fAmilY:'position'`, `font-family:'position'`},
	{`font-family:a -0;width:1px`, `width:1px`},
	{`font-family:'a -0'`, `font-family:'a -0'`},
	{`width:1px;color:rgb(0,0,0;height:1px`, `width:1px`},
	{`color:red);height:1px`, `height:1px`},
	{`color:red}body{position:fixed`, ``},
	{`color:red}</style><script>x()</script>`, ``},
	{`width:1px!important;color:red ! important;height:1px !important !important`, `width:1px !important;color:red !important`},
	{`width:100000px;height:99999999999999999999em;padding:1e9px`, ``},
	{`color:rgb(1, 2, 3);background-color:rgba(0,0,0,.5);border-color:hsl(10, 20%, 30%) #fff`,
		`color:rgb(1, 2, 3);background-color:rgba(0,0,0,.5);border-color:hsl(10, 20%, 30%) #fff`},
	{`background:#FF0000;background:linear-gradient(red,blue)`, `background-color:#ff0000`},
	{`border:1px solid #ccc;border-radius:4px 4px 0 0;border-collapse:collapse`, `border:1px solid #ccc;border-radius:4px 4px 0 0;border-collapse:collapse`},
	{`background:linear-gradient(135deg,#7C3AED,#2563eb)`, `background-color:#7c3aed`},
	{`background:radial-gradient(circle at top, #abc 0%, #fff 100%)`, `background-color:#abc`},
	{`background:linear-gradient(#111111,#222),url(//x.invalid/a)`, ``},
	{`background:linear-gradient(#12345,#222222)`, ``},
	{`background-image:linear-gradient(#111111,#222222)`, ``},
	{`width:1px;color:` + strings.Repeat("r", 1<<20), ``},
	{`font-family:` + strings.Repeat("a", maxStyleValue+1) + `;width:1px`, `width:1px`},
}

func TestPageHostileStyles(t *testing.T) {
	bodies := make([]string, len(hostileStyles))
	for i, c := range hostileStyles {
		bodies[i] = `<div style="` + strings.ReplaceAll(c.in, `"`, "&quot;") + `">t</div>`
	}
	bothPaths(t, bodies, func(t *testing.T, i int, page string) {
		c := hostileStyles[i]
		checkPage(t, page)
		got := ""
		for _, n := range pageElements(t, page) {
			if v, ok := attr(n, "style"); ok {
				got = v
			}
		}
		if got != c.want {
			t.Errorf("%.80q: got %.200q, want %q", c.in, got, c.want)
		}
	})
}

func TestPageManyDeclarations(t *testing.T) {
	got := cleanStyle(strings.Repeat("color:red;", 1000))
	if len(got) > maxStyleOut || !strings.HasPrefix(got, "color:red;color:red") {
		t.Fatalf("%d bytes", len(got))
	}
	checkStyle(t, got)
	if cleanStyle(strings.Repeat("color:red;", maxStyleIn)) != "" {
		t.Fatal("an oversized attribute was kept")
	}
}

func FuzzPageStyle(f *testing.F) {
	for _, c := range hostileStyles {
		if len(c.in) < 4096 {
			f.Add(c.in)
		}
	}
	f.Add(`display:table-cell;vertical-align:middle;white-space:nowrap;text-decoration:underline line-through`)
	f.Fuzz(func(t *testing.T, in string) {
		out := cleanStyle(in)
		checkStyle(t, out)
		if again := cleanStyle(out); again != out {
			t.Errorf("not idempotent: %q then %q", out, again)
		}
	})
}
