//go:build linux

package fonts

// The saving on a font that needs no system fonts, the policy on which files
// are mapped, and what a change to a mapped file does.

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"testing"
	"unsafe"
	"weak"

	giofont "gioui.org/font"
	"gioui.org/text"
	tfont "github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/math/fixed"
)

func tempMono(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gomono.ttf")
	if err := os.WriteFile(path, gomono.TTF, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func mappingOf(path string) []byte {
	mappings.Lock()
	defer mappings.Unlock()
	return mappings.m[path].data
}

// byteSlices returns every non-empty []byte reachable from ft, in a fixed order
// (go-text's Font has no maps on the way to one).
func byteSlices(ft *tfont.Font) [][]byte {
	var out [][]byte
	seen := map[uintptr]bool{}
	var walk func(reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Slice, reflect.Array:
			if v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Uint8 {
				if v.Len() > 0 {
					out = append(out, unsafe.Slice((*byte)(v.UnsafePointer()), v.Len()))
				}
				return
			}
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Pointer:
			if !v.IsNil() && !seen[v.Pointer()] {
				seen[v.Pointer()] = true
				walk(v.Elem())
			}
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Struct:
			for i := range v.NumField() {
				walk(v.Field(i))
			}
		}
	}
	walk(reflect.ValueOf(ft).Elem())
	return out
}

func inside(s, data []byte) bool {
	p, lo := uintptr(unsafe.Pointer(&s[0])), uintptr(unsafe.Pointer(unsafe.SliceData(data)))
	return p >= lo && p < lo+uintptr(len(data))
}

// inMapping returns the slices of ft that point into the mapping of path.
func inMapping(ft *tfont.Font, path string) [][]byte {
	data := mappingOf(path)
	var out [][]byte
	for _, s := range byteSlices(ft) {
		if inside(s, data) {
			out = append(out, s)
		}
	}
	return out
}

func total(slices [][]byte) (n int) {
	for _, s := range slices {
		n += len(s)
	}
	return n
}

// gomono is 173 KB, of which go-text reads 151 KB of 'glyf' in one piece and
// keeps the hinting instructions (82 KB) as slices of it. All of that buffer
// must become garbage.
const (
	monoMoved  = 80_000  // bytes re-pointed
	monoBuffer = 150_000 // the read they pin
)

func TestGoMonoBytesAreRepointed(t *testing.T) {
	allowAnyFile(t)
	path := tempMono(t)

	// Which buffer is released, with the unmapped font as the control.
	for _, mapIt := range []bool{false, true} {
		ft, reads, file := parse(t, path)
		var big []weak.Pointer[byte]
		for _, r := range reads {
			if len(r.buf) >= monoBuffer {
				big = append(big, weak.Make(&r.buf[0]))
			}
		}
		if len(big) != 1 {
			t.Fatalf("%d reads of %d bytes or more, want 1", len(big), monoBuffer)
		}
		if mapIt {
			data, err := mapFile(file, path)
			if err != nil {
				t.Fatal(err)
			}
			if n := rebase(ft, reads, data, file); n < monoMoved {
				t.Errorf("re-pointed %d bytes, want at least %d", n, monoMoved)
			}
		}
		reads = nil
		runtime.GC()
		runtime.GC()
		if alive := big[0].Value() != nil; alive == mapIt {
			t.Errorf("mapped=%v: table buffer alive=%v", mapIt, alive)
		}
		runtime.KeepAlive(ft)
	}

	// And through loadMapped, as the app calls it: heap retained by 8 fonts.
	const n = 8
	retained := func(load func(string) *tfont.Font) int64 {
		var paths []string
		for range n {
			paths = append(paths, tempMono(t))
		}
		fonts := make([]*tfont.Font, n)
		before := liveHeap()
		for i, p := range paths {
			fonts[i] = load(p)
		}
		used := liveHeap() - before
		runtime.KeepAlive(fonts)
		return used
	}
	heap := retained(func(p string) *tfont.Font { ft, _, _ := parse(t, p); return ft })
	mapped := retained(func(p string) *tfont.Font {
		ft, err := loadMapped(p, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := total(inMapping(ft, p)); got < monoMoved {
			t.Fatalf("%d bytes point into the mapping, want at least %d", got, monoMoved)
		}
		return ft
	})
	t.Logf("%d fonts: %d KB on the heap, %d KB mapped", n, heap>>10, mapped>>10)
	if heap-mapped < n*100_000 {
		t.Errorf("mapping saves %d bytes for %d fonts, want at least %d", heap-mapped, n, n*100_000)
	}
}

type fakeInfo struct {
	fs.FileInfo
	mode fs.FileMode
	uid  uint32
}

func (f fakeInfo) Mode() fs.FileMode { return f.mode }
func (f fakeInfo) Sys() any          { return &syscall.Stat_t{Uid: f.uid} }

func TestOnlyRootOwnedReadOnlyFilesAreMappable(t *testing.T) {
	for _, c := range []struct {
		mode fs.FileMode
		uid  uint32
		want bool
	}{
		{0o644, 0, true},
		{0o444, 0, true},
		{0o664, 0, false},
		{0o646, 0, false},
		{0o644, 1000, false},
		{0o444, 1000, false}, // the owner can chmod it
		{0o644 | fs.ModeNamedPipe, 0, false},
	} {
		if got := rootOwned(fakeInfo{mode: c.mode, uid: c.uid}); got != c.want {
			t.Errorf("mode %v uid %d: mappable=%v, want %v", c.mode, c.uid, got, c.want)
		}
	}
}

// A font the user could overwrite stays on the heap, where truncating the file
// does no harm.
func TestOwnFileIsNotMapped(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("files made by root are mapped")
	}
	path := tempMono(t)
	ft, err := loadMapped(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if mappingOf(path) != nil {
		t.Fatal("mapped a file owned by the test user")
	}
	want, _, _ := parse(t, tempMono(t))
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(byteSlices(ft), byteSlices(want)) {
		t.Error("the font changed with its file")
	}
}

func TestReplacingByRenameKeepsTheMapping(t *testing.T) {
	allowAnyFile(t)
	path := tempMono(t)
	want, _, _ := parse(t, tempMono(t))
	ft, err := loadMapped(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	mappedBytes := total(inMapping(ft, path))

	next := path + ".new"
	if err := os.WriteFile(next, make([]byte, 100), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, path); err != nil {
		t.Fatal(err)
	}
	debug.FreeOSMemory()
	if mappedBytes < monoMoved {
		t.Fatalf("only %d bytes mapped", mappedBytes)
	}
	a, b := byteSlices(want), byteSlices(ft)
	if len(a) != len(b) {
		t.Fatalf("%d slices, want %d", len(b), len(a))
	}
	for i := range a {
		if !bytes.Equal(a[i], b[i]) {
			t.Fatalf("slice %d differs after the file was replaced", i)
		}
	}
	sameGlyphs(t, want, ft, []rune("AgW@"))
}

// MAP_PRIVATE does not protect pages that were not written: an overwrite shows
// through, without any signal.
func TestOverwritingInPlaceChangesMappedBytes(t *testing.T) {
	allowAnyFile(t)
	path := tempMono(t)
	ft, err := loadMapped(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	s := inMapping(ft, path)
	before := bytes.Clone(s[0])
	if err := os.WriteFile(path, bytes.Repeat([]byte{0xAA}, len(gomono.TTF)), 0o600); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(before, s[0]) {
		t.Error("mapped bytes did not follow the file")
	}
}

const faultEnv = "THUNDERGOPHER_FONT_FAULT"

var sink byte

// faultChild truncates a mapped font and then uses it. It runs in a subprocess
// because by default that kills the process.
func faultChild(t *testing.T, mode string) {
	allowAnyFile(t)
	path := os.Getenv(faultEnv + "_PATH")
	ft, err := loadMapped(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	s := inMapping(ft, path)
	read := func() { sink = s[len(s)-1][0] }
	// recovering reports whether f panicked with a fault, under SetPanicOnFault.
	recovering := func(f func()) (ok bool) {
		defer debug.SetPanicOnFault(debug.SetPanicOnFault(true))
		defer func() {
			if e, is := recover().(interface{ Addr() uintptr }); is {
				t.Logf("recovered: %v at %#x", e, e.Addr())
				ok = true
			}
		}()
		f()
		return false
	}

	var draw func()
	if mode == "layout" {
		// What the frame goroutine does with a loaded fallback font.
		face := giofont.FontFace{Face: faceRef{tfont.NewFace(ft)}, Font: giofont.Font{Typeface: "x"}}
		shaper := text.NewShaper(text.NoSystemFonts(), text.WithCollection([]giofont.FontFace{face}))
		draw = func() {
			shaper.LayoutString(text.Parameters{PxPerEm: fixed.I(14), MaxWidth: 1000}, "\u65e5\u672c\u8a9e")
		}
	}
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	switch mode {
	case "read":
		read()
	case "layout":
		draw()
	case "recover":
		if !recovering(read) {
			t.Fatal("no recoverable panic")
		}
		return
	case "other-goroutine":
		recovering(func() {
			done := make(chan struct{})
			go func() { defer close(done); read() }()
			<-done
		})
	}
	t.Log("survived the fault")
}

func TestTruncatingAMappedFont(t *testing.T) {
	if mode := os.Getenv(faultEnv); mode != "" {
		faultChild(t, mode)
		return
	}
	run := func(t *testing.T, mode, path string) (string, error) {
		cmd := exec.Command(os.Args[0], "-test.run=^TestTruncatingAMappedFont$", "-test.v")
		cmd.Env = append(os.Environ(), faultEnv+"="+mode, faultEnv+"_PATH="+path, "GOTRACEBACK=single")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	// excerpt is the lines of a crash report that say what and where.
	excerpt := func(out string) string {
		var keep []string
		for _, l := range strings.Split(out, "\n") {
			for _, k := range []string{"unexpected fault", "fatal error", "[signal", "goroutine ", "gioui.org/text.", "go-text/typesetting/font.", "native/fonts.faultChild", "recovered:"} {
				if strings.Contains(l, k) && len(keep) < 16 {
					keep = append(keep, l)
					break
				}
			}
		}
		return strings.Join(keep, "\n")
	}
	crashes := func(t *testing.T, mode, path string) string {
		out, err := run(t, mode, path)
		if err == nil || !strings.Contains(out, "unexpected fault address") || !strings.Contains(out, "SIGBUS") {
			t.Fatalf("want a SIGBUS crash, got %v:\n%s", err, out)
		}
		t.Logf("%v\n%s", err, excerpt(out))
		return out
	}

	t.Run("read", func(t *testing.T) { crashes(t, "read", tempMono(t)) })
	t.Run("SetPanicOnFault", func(t *testing.T) {
		out, err := run(t, "recover", tempMono(t))
		if err != nil || !strings.Contains(out, "recovered:") {
			t.Fatalf("not recovered: %v\n%s", err, out)
		}
		t.Log(excerpt(out))
	})
	t.Run("SetPanicOnFault on another goroutine", func(t *testing.T) {
		crashes(t, "other-goroutine", tempMono(t))
	})
	// gomono's outlines are on the heap, so a fault in real drawing code needs a
	// CFF font. Index 0 of the collection that serves CJK is used.
	t.Run("in Gio layout", func(t *testing.T) {
		src := fontFile(t, '\u65e5', false).File
		b, err := os.ReadFile(src)
		if err != nil {
			t.Skip(err)
		}
		lds, err := ot.NewLoaders(bytes.NewReader(b))
		if err != nil || !lds[0].HasTable(ot.MustNewTag("CFF ")) {
			t.Skipf("%s has no CFF outlines", src)
		}
		path := filepath.Join(t.TempDir(), filepath.Base(src))
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
		if out := crashes(t, "layout", path); !strings.Contains(out, "gioui.org/text.") {
			t.Errorf("the fault was not under Gio's shaper:\n%s", out)
		}
	})
}
