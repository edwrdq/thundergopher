// Package theme loads JSON themes for the native UI.
//
// Token names mirror the CSS variables in frontend/src/app.css without the
// leading "--". See docs/themes-native.md for the full format.
package theme

import (
	"embed"
	"fmt"
	"image/color"
	"sort"
	"strings"
	"sync"
	"time"

	"gioui.org/font"
	"gioui.org/unit"
)

//go:embed themes/*.json
var builtinFS embed.FS

// DefaultName is the built-in theme used as the fallback for everything.
const DefaultName = "gruvbox-dark"

// Theme is a fully resolved theme: every field is set.
type Theme struct {
	Name    string
	Author  string
	Version string
	// Source is "builtin" or the path of the theme file.
	Source string

	// Surfaces and lines.
	Bg3         color.NRGBA // page background behind the panels
	Bg4         color.NRGBA // panel background
	Hover       color.NRGBA
	Active      color.NRGBA
	Backdrop    color.NRGBA
	Border      color.NRGBA
	BorderHover color.NRGBA
	LabelColor  color.NRGBA

	// Text, system24 order: Text1 is the brightest (highest contrast).
	Text1, Text2, Text3, Text4, Text5 color.NRGBA

	Accent color.NRGBA
	Red    color.NRGBA
	// Accounts holds acct-1 .. acct-N. Use Acct to index it.
	Accounts []color.NRGBA

	// Typography.
	Typeface        font.Typeface // family list, usable as font.Font.Typeface
	FontSize        unit.Sp       // base size (1em)
	FsXS, FsSM      unit.Sp       // fs-xs, fs-sm, resolved from em
	LineHeight      float32       // multiple of the font size
	LabelFontWeight font.Weight   // Gio weight (CSS weight - 400)

	// Layout.
	Gap             unit.Dp
	BorderThickness unit.Dp
	RowPad          unit.Dp
	PanelPad        unit.Dp
	LabelPad        unit.Dp
	LabelInset      unit.Dp

	BorderHoverTransition time.Duration
}

// Acct returns the colour for the account at position i (0-based). It wraps
// around: with 6 colours the 7th account reuses the first.
func (t *Theme) Acct(i int) color.NRGBA {
	n := len(t.Accounts)
	if n == 0 {
		return t.Accent
	}
	return t.Accounts[((i%n)+n)%n]
}

// Em returns f times the base font size, for sizes written in em in CSS.
func (t *Theme) Em(f float32) unit.Sp { return unit.Sp(f) * t.FontSize }

// EmDp is like Em but as a length for layout.
func (t *Theme) EmDp(f float32) unit.Dp { return unit.Dp(f) * unit.Dp(t.FontSize) }

func (t *Theme) clone() *Theme {
	c := *t
	c.Accounts = append([]color.NRGBA(nil), t.Accounts...)
	return &c
}

// Info describes a theme available to Load.
type Info struct {
	Name    string // the name to pass to Load (file name without .json)
	Title   string // the "name" field inside the file
	Author  string
	Version string
	Builtin bool
	Path    string // empty for built-ins
	Err     error  // non-nil if the file is invalid
}

var (
	builtinOnce  sync.Once
	builtinFiles map[string]*file
	builtinErr   error
	builtinList  []string
)

func loadBuiltins() {
	builtinFiles = map[string]*file{}
	ents, err := builtinFS.ReadDir("themes")
	if err != nil {
		builtinErr = err
		return
	}
	var errs []string
	for _, e := range ents {
		stem := strings.TrimSuffix(e.Name(), ".json")
		data, err := builtinFS.ReadFile("themes/" + e.Name())
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		f, err := parseFile("builtin:"+stem, "", data)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		if f.name != stem {
			errs = append(errs, fmt.Sprintf("builtin %s: name %q must equal the file name", stem, f.name))
		}
		builtinFiles[stem] = f
		builtinList = append(builtinList, stem)
	}
	sort.Strings(builtinList)
	if len(errs) > 0 {
		builtinErr = fmt.Errorf("theme: embedded built-ins are broken: %s", strings.Join(errs, "; "))
	}
}

func builtins() map[string]*file {
	builtinOnce.Do(loadBuiltins)
	return builtinFiles
}

// BuiltinNames returns the names of the embedded themes, sorted.
func BuiltinNames() []string {
	builtins()
	return append([]string(nil), builtinList...)
}

// Builtin returns a copy of the named built-in theme.
func Builtin(name string) (*Theme, bool) {
	if _, ok := builtins()[name]; !ok {
		return nil, false
	}
	t, _, err := (&loader{}).load(name)
	if err != nil {
		return nil, false
	}
	return t, true
}

var (
	defaultOnce  sync.Once
	defaultTheme *Theme
)

// Default returns the built-in Gruvbox dark theme. It never fails: the
// embedded JSON is checked by the tests, and if it were corrupt anyway this
// panics at first use, never silently. Each call returns a fresh copy.
func Default() *Theme {
	defaultOnce.Do(func() {
		builtins()
		if builtinErr != nil {
			panic(builtinErr)
		}
		t, ok := Builtin(DefaultName)
		if !ok {
			panic("theme: built-in " + DefaultName + " missing")
		}
		defaultTheme = t
	})
	return defaultTheme.clone()
}
