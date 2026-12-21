package theme

import (
	"fmt"
	"image/color"
	"os"
	"sort"
	"strings"
	"testing"
)

// Contrast policy (WCAG 2.x contrast ratio, text drawn on the panel
// background bg-4; colours with alpha are composited over what is below).
//
//	primary:   text-1, text-2, text-3 on bg-4  >= 4.5  (main text, emphasis)
//	secondary: text-4, text-5         on bg-4  >= 3.0  (muted and dim text)
//	accent:    accent                 on bg-4  >= 3.0
//	selection: text-3 on hover and on active   >= 3.0  (text in a hovered or
//	           selected row; the UI draws it large enough for the 3.0 rule)
//
// Also text-1 .. text-5 never get less contrasty as the number grows.
const (
	minPrimary   = 4.5
	minSecondary = 3.0
	minAccent    = 3.0
	minSelection = 3.0
)

// contrastExceptions lists "theme/check" keys that may fall below the limit,
// with the lowest ratio accepted. Every added palette has a passing colour for
// every check, so nothing is waived for them. The two Gruvbox themes are this
// project's original values (gruvbox-dark is pinned to frontend/src/app.css by
// TestGruvboxDarkMatchesAppCSS) and their dim text-5 is below 3.0; they are
// kept as they are and the floor stops them from getting worse.
var contrastExceptions = map[string]float64{
	"gruvbox-dark/text-5 on bg-4":  2.69,
	"gruvbox-light/text-5 on bg-4": 2.44,
}

// over composites c over bg (bg is opaque).
func over(c, bg color.NRGBA) color.NRGBA {
	a := float64(c.A) / 255
	mix := func(f, b uint8) uint8 { return uint8(float64(f)*a + float64(b)*(1-a) + 0.5) }
	return color.NRGBA{mix(c.R, bg.R), mix(c.G, bg.G), mix(c.B, bg.B), 255}
}

func contrast(a, b color.NRGBA) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestBuiltinThemesContrast(t *testing.T) {
	check := func(name, what string, got, want float64) {
		if got >= want {
			return
		}
		if floor, ok := contrastExceptions[name+"/"+what]; ok && got >= floor {
			return
		}
		t.Errorf("theme %s: %s contrast %.2f is below %.1f", name, what, got, want)
	}
	for _, name := range BuiltinNames() {
		th, ok := Builtin(name)
		if !ok {
			t.Errorf("theme %s does not load", name)
			continue
		}
		bg := th.Bg4
		if bg.A != 255 {
			t.Errorf("theme %s: bg-4 must be opaque", name)
		}
		text := []color.NRGBA{th.Text1, th.Text2, th.Text3, th.Text4, th.Text5}
		prev := 1e9
		for i, c := range text {
			r := contrast(over(c, bg), bg)
			tok := fmt.Sprintf("text-%d on bg-4", i+1)
			if i < 3 {
				check(name, tok, r, minPrimary)
			} else {
				check(name, tok, r, minSecondary)
			}
			if r > prev+1e-9 {
				t.Errorf("theme %s: text-%d (%.2f) has more contrast than text-%d (%.2f); lower numbers must be brighter",
					name, i+1, r, i, prev)
			}
			prev = r
		}
		check(name, "accent on bg-4", contrast(over(th.Accent, bg), bg), minAccent)
		for _, sel := range []struct {
			tok string
			c   color.NRGBA
		}{{"hover", th.Hover}, {"active", th.Active}} {
			b := over(sel.c, bg)
			check(name, "text-3 on "+sel.tok, contrast(over(th.Text3, b), b), minSelection)
		}
	}
}

func TestBuiltinThemesResolveEveryToken(t *testing.T) {
	for _, name := range BuiltinNames() {
		th, ok := Builtin(name)
		if !ok {
			t.Errorf("theme %s does not load", name)
			continue
		}
		f, err := readBuiltin(name)
		if err != nil {
			t.Errorf("theme %s: %v", name, err)
			continue
		}
		// A palette theme sets every colour itself, so no Gruvbox colour can
		// show through by accident. backdrop may come from the base.
		for k, kd := range tokenKinds {
			if kd != kColor || k == "backdrop" {
				continue
			}
			if _, ok := f.tokens[k]; !ok {
				t.Errorf("theme %s: token %s not set by the theme file", name, k)
			}
		}
		for i := 1; i <= 6; i++ {
			if _, ok := f.tokens[fmt.Sprintf("acct-%d", i)]; !ok {
				t.Errorf("theme %s: token acct-%d not set", name, i)
			}
		}
		if th.Backdrop.A == 0 {
			t.Errorf("theme %s: backdrop is fully transparent", name)
		}
		if len(th.Accounts) != 6 || th.Typeface == "" || th.FontSize <= 0 || th.Gap <= 0 {
			t.Errorf("theme %s: incomplete: %d accounts, font %q size %v gap %v", name, len(th.Accounts), th.Typeface, th.FontSize, th.Gap)
		}
		if th.Name != name || f.displayTitle() == "" {
			t.Errorf("theme %s: name %q title %q", name, th.Name, f.displayTitle())
		}
		for i, c := range th.Accounts {
			if c.A == 0 {
				t.Errorf("theme %s: acct-%d is transparent", name, i+1)
			}
		}
	}
}

func TestBuiltinListMarksDarkAndLight(t *testing.T) {
	setup(t)
	all, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(BuiltinNames()) {
		t.Fatalf("List has %d entries, %d built-ins", len(all), len(BuiltinNames()))
	}
	light := map[string]bool{
		"gruvbox-light": true, "catppuccin-latte": true, "tokyo-night-day": true, "rose-pine-dawn": true,
		"solarized-light": true, "everforest-light": true, "kanagawa-lotus": true,
	}
	for _, i := range all {
		th, _ := Builtin(i.Name)
		if want := luminance(th.Bg4) < darkLuminance; i.Dark != want {
			t.Errorf("%s: Dark = %v but bg-4 luminance %.3f", i.Name, i.Dark, luminance(th.Bg4))
		}
		if i.Dark == light[i.Name] {
			t.Errorf("%s: Dark = %v, expected light = %v", i.Name, i.Dark, light[i.Name])
		}
		if i.Title == "" || i.Err != nil || !i.Builtin {
			t.Errorf("%s: %+v", i.Name, i)
		}
	}
}

func TestListGroupedSorted(t *testing.T) {
	dir := setup(t)
	write(t, dir, "my-light", `{"name":"my-light","title":"Aardvark Light","base":"gruvbox-light"}`)
	write(t, dir, "my-dark", `{"name":"my-dark","title":"zebra dark","tokens":{"accent":"#fff"}}`)
	write(t, dir, "broken", `{"name":"broken","tokens":{"accent":"nope"}}`)
	g, err := ListGrouped()
	if err != nil {
		t.Fatal(err)
	}
	sorted := func(s []Info) bool {
		return sort.SliceIsSorted(s, func(a, b int) bool {
			return strings.ToLower(s[a].Title) < strings.ToLower(s[b].Title)
		})
	}
	if !sorted(g.Dark) || !sorted(g.Light) {
		t.Errorf("groups not sorted by title: dark %v light %v", titles(g.Dark), titles(g.Light))
	}
	for _, i := range g.Dark {
		if !i.Dark || i.Err != nil {
			t.Errorf("%s in Dark group: %+v", i.Name, i)
		}
	}
	for _, i := range g.Light {
		if i.Dark || i.Err != nil {
			t.Errorf("%s in Light group: %+v", i.Name, i)
		}
	}
	if len(g.Invalid) != 1 || g.Invalid[0].Name != "broken" {
		t.Errorf("invalid = %+v", g.Invalid)
	}
	if got := len(g.Dark) + len(g.Light); got != len(BuiltinNames())+2 {
		t.Errorf("grouped %d themes, want %d", got, len(BuiltinNames())+2)
	}
	if g.Light[0].Name != "my-light" || g.Dark[len(g.Dark)-1].Name != "my-dark" {
		t.Errorf("user themes misplaced: light %v dark %v", titles(g.Light), titles(g.Dark))
	}
	has := func(s []Info, n string) bool {
		for _, i := range s {
			if i.Name == n {
				return true
			}
		}
		return false
	}
	if !has(g.Dark, DefaultName) || !has(g.Light, "gruvbox-light") || !has(g.Dark, "catppuccin-mocha") || !has(g.Light, "catppuccin-latte") {
		t.Errorf("missing built-ins: dark %v light %v", titles(g.Dark), titles(g.Light))
	}
}

func titles(s []Info) []string {
	var out []string
	for _, i := range s {
		out = append(out, i.Title)
	}
	return out
}

func resetBuiltinCache() {
	builtinMu.Lock()
	builtinCache = map[string]*file{}
	builtinMu.Unlock()
}

func cached() []string {
	builtinMu.Lock()
	defer builtinMu.Unlock()
	var out []string
	for k := range builtinCache {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Only the selected theme (and gruvbox-dark, which every theme inherits
// defaults from) is kept in memory; listing parses files one by one and
// drops them.
func TestBuiltinsAreLoadedLazily(t *testing.T) {
	setup(t)
	resetBuiltinCache()
	t.Cleanup(resetBuiltinCache)
	BuiltinNames()
	if _, err := List(); err != nil {
		t.Fatal(err)
	}
	if _, err := ListGrouped(); err != nil {
		t.Fatal(err)
	}
	if c := cached(); len(c) != 0 {
		t.Errorf("listing cached parsed themes: %v", c)
	}
	if _, err := Load("nord"); err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(cached(), ","), "gruvbox-dark,nord"; got != want {
		t.Errorf("cached after Load(nord) = %s, want %s", got, want)
	}
}

func TestBuiltinPalettesFallBackToGruvboxWhenBroken(t *testing.T) {
	dir := setup(t)
	// A user theme built on a palette theme but with a bad value.
	write(t, dir, "mine", `{"name":"mine","base":"catppuccin-mocha","tokens":{"accent":"#12"}}`)
	th, err := LoadOrDefault("mine")
	if err == nil || !strings.Contains(err.Error(), "tokens.accent") {
		t.Fatalf("err = %v", err)
	}
	if th.Name != DefaultName || th.Bg4 != Default().Bg4 {
		t.Errorf("fell back to %s", th.Name)
	}
	// A base that does not exist.
	write(t, dir, "ghosty", `{"name":"ghosty","base":"catppuccin-nonexistent"}`)
	if th, err := LoadOrDefault("ghosty"); err == nil || th.Name != DefaultName {
		t.Errorf("ghosty: %v %v", th.Name, err)
	}
	// A good child of a palette theme inherits its colours.
	write(t, dir, "child", `{"name":"child","base":"nord","tokens":{"gap":"20px"}}`)
	c, err := LoadOrDefault("child")
	nord, _ := Builtin("nord")
	if err != nil || c.Bg4 != nord.Bg4 || c.Gap != 20 {
		t.Errorf("child: %v %+v", err, c.Bg4)
	}
	// Every built-in loads as itself, never as the fallback.
	for _, n := range BuiltinNames() {
		th, err := LoadOrDefault(n)
		if err != nil || th.Name != n {
			t.Errorf("%s: loaded %s, err %v", n, th.Name, err)
		}
	}
}

func TestBuiltinPalettesAreDistinct(t *testing.T) {
	seen := map[[3]color.NRGBA]string{}
	for _, n := range BuiltinNames() {
		th, _ := Builtin(n)
		k := [3]color.NRGBA{th.Bg4, th.Text3, th.Accent}
		if o, dup := seen[k]; dup {
			t.Errorf("themes %s and %s have the same bg-4, text-3 and accent", o, n)
		}
		seen[k] = n
	}
}

// Every built-in that is not Gruvbox needs source and licence in
// THIRD_PARTY_LICENSES, and a mention in the docs.
func TestBuiltinThemesAreCredited(t *testing.T) {
	lic, err := os.ReadFile("../../THIRD_PARTY_LICENSES")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := os.ReadFile("../../docs/themes-native.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(lic), "## Theme palettes") {
		t.Error("THIRD_PARTY_LICENSES has no \"## Theme palettes\" section")
	}
	for _, n := range BuiltinNames() {
		if strings.HasPrefix(n, "gruvbox-") {
			continue
		}
		if !strings.Contains(string(lic), "`"+n+"`") {
			t.Errorf("theme %s is not listed in THIRD_PARTY_LICENSES", n)
		}
		if !strings.Contains(string(doc), "`"+n+"`") {
			t.Errorf("theme %s is not listed in docs/themes-native.md", n)
		}
	}
}
