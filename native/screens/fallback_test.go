package screens

import (
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	tfont "github.com/go-text/typesetting/font"

	"github.com/edwrdq/thundergopher/native/fonts"
	"github.com/edwrdq/thundergopher/native/theme"
)

// Starting the app and browsing mail that DM Mono covers must not read the
// system font index or load a fallback font. It runs in a child process with an
// empty cache directory: fontscan reads the index once per process and always
// writes its cache file, so the file shows any scan, ours or Gio's.
func TestAppStartLoadsNoFallbackFont(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("relies on XDG_CACHE_HOME")
	}
	const child = "TG_FONT_CHILD"
	if os.Getenv(child) == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestAppStartLoadsNoFallbackFont$", "-test.v")
		cmd.Env = append(os.Environ(), child+"=1", "XDG_CACHE_HOME="+t.TempDir())
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	indexes := func() []string {
		m, _ := filepath.Glob(filepath.Join(os.Getenv("XDG_CACHE_HOME"), "font_index*"))
		return m
	}
	fb := fonts.NewFallback()
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Now: testNow, Constraints: layout.Exact(image.Pt(1280, 800))}
	draw := func(a *App) {
		for range 2 {
			ops.Reset()
			a.Layout(gtx)
		}
		fb.Wait()
	}
	for _, sc := range []string{"inbox", "idle", "help", "accounts", "message", "message-html",
		"settings", "settings-form", "compose", "compose-suggest", "compose-confirm", "compose-reply", "compose-discard"} {
		demo := NewDemo(testNow)
		demo.Latency, demo.SendDelay = 0, 0
		a := New(demo)
		a.Now = func() time.Time { return testNow }
		a.Env.Fallback = fb
		a.SetTheme(theme.Default(), nil)
		if err := a.Prepare(sc); err != nil {
			t.Fatal(err)
		}
		draw(a)
		if sc == "message" {
			a.msg.parts, a.msg.blocks = buildBody("caf\u00e9 \u20ac5 \u2039\u203a \u00b7 \u2014\u2026")
			draw(a)
		}
		if got, idx := fb.Loaded(), indexes(); len(got) != 0 || len(idx) != 0 {
			t.Fatalf("scene %s: loaded %v, index files %v", sc, got, idx)
		}
	}
	// Control: the check above can see a scan.
	fb.ShaperFor("\u65e5")
	fb.Wait()
	if len(indexes()) == 0 {
		t.Error("no index file after a CJK rune; this test detects nothing")
	}
}

// The reader draws bodies itself (paintStyled), so check that path asks for the
// body's fonts too.
func TestReaderBodyAsksForItsRunes(t *testing.T) {
	asked := make(chan rune, 8)
	demo := NewDemo(testNow)
	demo.Latency = 0
	a := New(demo)
	a.Now = func() time.Time { return testNow }
	a.Env.Fallback = fonts.NewFallbackWith(func(r rune, _ bool) (*tfont.Font, string, bool) {
		asked <- r
		return nil, "", false
	})
	a.SetTheme(theme.Default(), nil)
	if err := a.Prepare("message"); err != nil {
		t.Fatal(err)
	}
	a.msg.parts, a.msg.blocks = buildBody("Ж\n> λ")
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Now: testNow, Constraints: layout.Exact(image.Pt(1280, 800))}
	a.Layout(gtx)
	a.Env.Fallback.Wait()
	close(asked)
	got := ""
	for r := range asked {
		got += string(r)
	}
	if got != "Жλ" {
		t.Errorf("asked for %q, want %q", got, "Жλ")
	}
}
