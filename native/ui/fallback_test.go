package ui

import (
	"go/scanner"
	"go/token"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"
	tfont "github.com/go-text/typesetting/font"

	"github.com/edwrdq/thundergopher/native/fonts"
	"github.com/edwrdq/thundergopher/native/theme"
)

// Every non-ASCII rune the app itself writes must be in DM Mono or be painted
// as a shape, or merely starting the app would load system fonts.
func TestOwnStringsNeedNoSystemFont(t *testing.T) {
	face := fonts.Collection()[0].Face.Face()
	var files []string
	for _, pat := range []string{"*.go", "../screens/*.go", "../../cmd/thundergopher-native/*.go"} {
		m, err := filepath.Glob(pat)
		if err != nil || len(m) == 0 {
			t.Fatal(pat, err)
		}
		files = append(files, m...)
	}
	for _, name := range files {
		// scenes.go holds the non-ASCII sample text of -screen compose-unicode.
		if strings.HasSuffix(name, "_test.go") || filepath.Base(name) == "scenes.go" {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		fs := token.NewFileSet()
		var sc scanner.Scanner
		sc.Init(fs.AddFile(name, fs.Base(), len(src)), src, nil, 0)
		for pos, tok, lit := sc.Scan(); tok != token.EOF; pos, tok, lit = sc.Scan() {
			if tok != token.STRING && tok != token.CHAR {
				continue
			}
			v, err := strconv.Unquote(lit)
			if err != nil || chromeSymbol(v) {
				continue
			}
			for _, r := range v {
				if _, ok := face.NominalGlyph(r); r >= 0x80 && !ok {
					t.Errorf("%s: %q (%U) is not in DM Mono", fs.Position(pos), r, r)
				}
			}
		}
	}
}

func TestChromeSymbolsLoadNothing(t *testing.T) {
	asked := 0
	env := &Env{Th: theme.Default(), Fallback: fonts.NewFallbackWith(func(rune, bool) (*tfont.Font, string, bool) {
		asked++
		return nil, "", false
	})}
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Constraints: layout.Constraints{Max: image.Pt(500, 100)}}
	cell := env.Measure(gtx, "0", env.Th.FontSize, BodyWeight)
	for _, s := range []string{"▾", "▴", "│"} {
		if got := env.Body(gtx, s, env.Th.Text3).Size; got != cell {
			t.Errorf("%s is %v, want the cell of \"0\" %v", s, got, cell)
		}
	}
	env.Fallback.Wait()
	if asked != 0 {
		t.Errorf("resolver called %d times", asked)
	}
}

// Label, Editor-based inputs and the text area all take their shaper from
// ShaperFor, so each must ask for the runes it draws.
func TestWidgetsAskForTheirText(t *testing.T) {
	asked := make(chan rune, 16)
	env := &Env{Th: theme.Default(), Fallback: fonts.NewFallbackWith(func(r rune, _ bool) (*tfont.Font, string, bool) {
		asked <- r
		return nil, "", false
	})}
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Constraints: layout.Constraints{Max: image.Pt(500, 100)}}
	var in, pass Input
	var area TextArea
	in.SetText("П")
	area.SetText("λ")
	pass.Password = true
	pass.SetText("Ω")
	env.Body(gtx, "Ж", env.Th.Text3)
	in.Layout(gtx, env)
	area.Layout(gtx, env)
	pass.Layout(gtx, env) // only the mask is drawn
	env.Fallback.Wait()
	close(asked)
	got := ""
	for r := range asked {
		got += string(r)
	}
	if got != "ЖПλ" {
		t.Errorf("asked for %q, want %q", got, "ЖПλ")
	}
}
