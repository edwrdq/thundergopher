// Package fonts embeds DM Mono (SIL OFL 1.1, see OFL.txt) and exposes it as a
// Gio font collection.
//
// Weights embedded: Light 300 (body text), Regular 400, Medium 500 (labels).
// There is no italic; Gio falls back to the upright face.
package fonts

import (
	"embed"
	"fmt"
	"sync"

	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/text"
)

// Family is the family name the embedded faces register under.
const Family font.Typeface = "DM Mono"

//go:embed fontdata/*.ttf
var files embed.FS

var (
	once  sync.Once
	faces []font.FontFace
	err   error
)

func load() {
	for _, name := range []string{"DMMono-Light.ttf", "DMMono-Regular.ttf", "DMMono-Medium.ttf"} {
		src, e := files.ReadFile("fontdata/" + name)
		if e != nil {
			err = e
			return
		}
		fs, e := opentype.ParseCollection(src)
		if e != nil {
			err = fmt.Errorf("fonts: parse %s: %w", name, e)
			return
		}
		faces = append(faces, fs...)
	}
}

// Collection returns the embedded faces. They are parsed once and cached.
// The slice is shared; do not modify it. It panics only if the embedded data
// is corrupt, which the package tests rule out.
func Collection() []font.FontFace {
	once.Do(load)
	if err != nil {
		panic(err)
	}
	return faces
}

// NewShaper returns a text shaper that has the embedded DM Mono registered and
// keeps the system fonts as fallback.
//
// Gio v0.10.3 treats font.Font.Typeface as a CSS-like comma separated family
// list (quotes allowed), tries the families in order and falls back to system
// fonts for glyphs the listed families lack. Generic names such as "monospace"
// are expanded by Gio. Unknown names such as "ui-monospace" are skipped. So the
// theme's `font` token can be used verbatim as a Typeface. An empty Typeface
// uses the first collection face (DM Mono).
func NewShaper() *text.Shaper {
	return text.NewShaper(text.WithCollection(Collection()))
}

// NewShaperNoSystem is like NewShaper but without system fonts. Use it in
// tests for deterministic output.
func NewShaperNoSystem() *text.Shaper {
	return text.NewShaper(text.NoSystemFonts(), text.WithCollection(Collection()))
}
