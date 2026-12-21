// Package theme loads JSON themes for the native UI.
//
// Token names mirror the CSS variables in frontend/src/app.css without the
// leading "--". See docs/themes-native.md for the full format.
package theme

import (
	"embed"
	"fmt"
	"image/color"
	"io/fs"
	"math"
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
	Title   string // display title: the "title" field, else the "name" field
	Author  string
	Version string
	Builtin bool
	Path    string // empty for built-ins
	Err     error  // non-nil if the file is invalid
	// Dark is true when the resolved panel background (bg-4) is darker than
	// mid grey (relative luminance below 0.18). False for invalid themes.
	Dark bool
}

var (
	builtinOnce  sync.Once
	builtinNames []string // sorted stems of themes/*.json; the files are not read
	builtinDirE  error

	builtinMu    sync.Mutex
	builtinCache = map[string]*file{} // only themes that were asked for
)

func listBuiltinNames() {
	ents, err := builtinFS.ReadDir("themes")
	if err != nil {
		builtinDirE = err
		return
	}
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".json") {
			builtinNames = append(builtinNames, strings.TrimSuffix(e.Name(), ".json"))
		}
	}
	sort.Strings(builtinNames)
}

func hasBuiltin(name string) bool {
	builtinOnce.Do(listBuiltinNames)
	i := sort.SearchStrings(builtinNames, name)
	return i < len(builtinNames) && builtinNames[i] == name
}

// readBuiltin reads and parses one embedded file without caching it.
func readBuiltin(name string) (*file, error) {
	data, err := builtinFS.ReadFile("themes/" + name + ".json")
	if err != nil {
		return nil, err
	}
	f, err := parseFile("builtin:"+name, "", data)
	if err != nil {
		return f, err
	}
	if f.name != name {
		return f, fmt.Errorf("builtin %s: name %q must equal the file name", name, f.name)
	}
	return f, nil
}

// builtinFile returns the parsed embedded theme, reading just that one file
// the first time it is needed. Only themes that were used stay in memory.
func builtinFile(name string) (*file, error) {
	if !hasBuiltin(name) {
		return nil, fs.ErrNotExist
	}
	builtinMu.Lock()
	defer builtinMu.Unlock()
	if f, ok := builtinCache[name]; ok {
		return f, nil
	}
	f, err := readBuiltin(name)
	if err != nil {
		return f, err
	}
	builtinCache[name] = f
	return f, nil
}

// BuiltinNames returns the names of the embedded themes, sorted. It reads the
// directory listing only, no theme file.
func BuiltinNames() []string {
	builtinOnce.Do(listBuiltinNames)
	return append([]string(nil), builtinNames...)
}

// Builtin returns a copy of the named built-in theme.
func Builtin(name string) (*Theme, bool) {
	if !hasBuiltin(name) {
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
		t, ok := Builtin(DefaultName)
		if !ok {
			panic("theme: built-in " + DefaultName + " missing")
		}
		defaultTheme = t
	})
	return defaultTheme.clone()
}

// darkLuminance is the relative luminance where white and black text have the
// same WCAG contrast; backgrounds below it count as dark.
const darkLuminance = 0.179

// luminance is the WCAG 2.x relative luminance of c (alpha ignored).
func luminance(c color.NRGBA) float64 {
	lin := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}
