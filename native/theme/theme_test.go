package theme

import (
	"context"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"gioui.org/font"
)

// setup points the user theme dir at a temp dir and returns it.
func setup(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	old := userConfigDir
	userConfigDir = func() (string, error) { return base, nil }
	t.Cleanup(func() { userConfigDir = old })
	dir := filepath.Join(base, "thundergopher", "themes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func write(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name+".json")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBuiltinsAreValid(t *testing.T) {
	// Acts as the init-time check that the embedded JSON is intact.
	names := BuiltinNames()
	if len(names) < 2 {
		t.Fatalf("names = %v", names)
	}
	for _, n := range names {
		if _, err := readBuiltin(n); err != nil {
			t.Errorf("%s: %v", n, err)
			continue
		}
		th, ok := Builtin(n)
		if !ok {
			t.Errorf("Builtin(%q) failed", n)
			continue
		}
		if th.Source != "builtin" || th.Name != n {
			t.Errorf("%s: source %q name %q", n, th.Source, th.Name)
		}
		if len(th.Accounts) != 6 {
			t.Errorf("%s: %d accounts", n, len(th.Accounts))
		}
	}
	if _, ok := Builtin("nope"); ok {
		t.Error("Builtin(nope) ok")
	}
	d := Default()
	if d.Name != "gruvbox-dark" {
		t.Errorf("default = %s", d.Name)
	}
	d.Accounts[0] = color.NRGBA{}
	if Default().Accounts[0] == (color.NRGBA{}) {
		t.Error("Default shares its account slice")
	}
}

func TestBuiltinsDefineEveryToken(t *testing.T) {
	for _, n := range BuiltinNames() {
		f, err := readBuiltin(n)
		if err != nil {
			t.Errorf("%s: %v", n, err)
			continue
		}
		for k := range tokenKinds {
			if _, ok := f.tokens[k]; ok {
				continue
			}
			// Themes with a base only set colours; layout comes from the base.
			if f.base != "" && kindOf(k) != kColor {
				continue
			}
			// backdrop may come from the base (same dim layer for dark themes).
			if k == "backdrop" && f.base != "" {
				continue
			}
			t.Errorf("%s lacks token %s", n, k)
		}
	}
}

var cssVar = regexp.MustCompile(`(?m)^\s*--([a-z0-9-]+):\s*([^;]+);`)

func TestGruvboxDarkMatchesAppCSS(t *testing.T) {
	data, err := os.ReadFile("../../frontend/src/app.css")
	if err != nil {
		t.Skip("app.css not available:", err)
	}
	css := string(data)
	if i := strings.Index(css, "html, body"); i > 0 {
		css = css[:i] // only the :root block
	}
	dark, err := builtinFile("gruvbox-dark")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, m := range cssVar.FindAllStringSubmatch(css, -1) {
		key, val := m[1], strings.TrimSpace(m[2])
		k, ok := keyKind(key)
		if !ok {
			t.Errorf("app.css variable --%s is not a theme token", key)
			continue
		}
		want, err := parseValue(k, val)
		if err != nil {
			t.Errorf("--%s: %v", key, err)
			continue
		}
		if got := dark.tokens[key]; got != want {
			t.Errorf("--%s: json %v, css %v", key, got, want)
		}
		n++
	}
	if n < 25 {
		t.Errorf("only %d variables compared", n)
	}
	if dark.tokens["text-1"] != (color.NRGBA{0xFB, 0xF1, 0xC7, 255}) {
		t.Error("text-1 is not #FBF1C7")
	}
}

func kindOf(key string) kind {
	k, _ := keyKind(key)
	return k
}

func TestParseValues(t *testing.T) {
	tests := []struct {
		k    kind
		in   any
		want any
		err  string
	}{
		{kColor, "#abc", color.NRGBA{0xaa, 0xbb, 0xcc, 255}, ""},
		{kColor, "#ABCDEF", color.NRGBA{0xab, 0xcd, 0xef, 255}, ""},
		{kColor, "#11223344", color.NRGBA{0x11, 0x22, 0x33, 0x44}, ""},
		{kColor, " rgb(1, 2,3) ", color.NRGBA{1, 2, 3, 255}, ""},
		{kColor, "rgba(0, 0, 0, 0.5)", color.NRGBA{0, 0, 0, 128}, ""},
		{kColor, "RGBA(255,255,255,1)", color.NRGBA{255, 255, 255, 255}, ""},
		{kColor, "transparent", color.NRGBA{}, ""},
		{kColor, "#12", nil, "bad colour"},
		{kColor, "#ggg", nil, "non-hex"},
		{kColor, "rgb(1,2)", nil, "components"},
		{kColor, "rgb(1,2,300)", nil, "0-255"},
		{kColor, "rgba(1,2,3,2)", nil, "alpha"},
		{kColor, "red", nil, "bad colour"},
		{kColor, 5.0, nil, "wrong JSON type"},
		{kColor, true, nil, "wrong JSON type"},
		{kLength, "12px", length{12, false}, ""},
		{kLength, "12", length{12, false}, ""},
		{kLength, 12.0, length{12, false}, ""},
		{kLength, "0.75em", length{0.75, true}, ""},
		{kLength, ".5em", length{0.5, true}, ""},
		{kLength, "3dp", length{3, false}, ""},
		{kLength, "2rem", nil, "bad unit"},
		{kLength, "12 pt", nil, "bad unit"},
		{kLength, "abc", nil, "bad length"},
		{kLength, "-4px", nil, "negative"},
		{kFontSize, "1.2em", nil, "em is not allowed"},
		{kFontSize, 0.0, nil, "greater than 0"},
		{kDuration, "0.2s", 200 * time.Millisecond, ""},
		{kDuration, "0.2s ease", 200 * time.Millisecond, ""},
		{kDuration, "150ms linear", 150 * time.Millisecond, ""},
		{kDuration, "0", time.Duration(0), ""},
		{kDuration, "2m", nil, "bad duration"},
		{kDuration, 200.0, nil, "wrong JSON type"},
		{kWeight, 300.0, 300.0, ""},
		{kWeight, "500", 500.0, ""},
		{kWeight, 50.0, nil, "100-900"},
		{kWeight, 450.5, nil, "100-900"},
		{kNumber, 1.3, 1.3, ""},
		{kNumber, 0.0, nil, "greater than 0"},
		{kFamily, "'DM Mono', ui-monospace, monospace", "'DM Mono', ui-monospace, monospace", ""},
		{kFamily, `"A, B", serif`, `"A, B", serif`, ""},
		{kFamily, "'DM Mono, monospace", nil, "unterminated"},
		{kFamily, "a,,b", nil, "empty family"},
		{kFamily, 3.0, nil, "wrong JSON type"},
	}
	for _, tc := range tests {
		got, err := parseValue(tc.k, tc.in)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("parse(%v) err = %v, want %q", tc.in, err, tc.err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("parse(%v) = %v, %v; want %v", tc.in, got, err, tc.want)
		}
	}
}

func TestValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		json string
		want []string // every substring must appear
	}{
		{"unknown top", `{"name":"x","colour":1}`, []string{"unknown top-level key", `"colour"`}},
		{"unknown token", `{"name":"x","tokens":{"bg-5":"#000"}}`, []string{`"tokens.bg-5"`, "unknown token", `did you mean "bg-3"`}},
		{"css style key", `{"name":"x","tokens":{"--accent":"#000"}}`, []string{"unknown token", `"accent"`}},
		{"bad colour", `{"name":"x","tokens":{"accent":"#12"}}`, []string{`"tokens.accent"`, "bad colour"}},
		{"wrong type", `{"name":"x","tokens":{"gap":true}}`, []string{`"tokens.gap"`, "wrong JSON type", "boolean"}},
		{"bad unit", `{"name":"x","tokens":{"gap":"2rem"}}`, []string{`"tokens.gap"`, "bad unit"}},
		{"missing name", `{"tokens":{}}`, []string{`"name"`, "required"}},
		{"name wrong type", `{"name":3}`, []string{`"name"`, "wrong JSON type"}},
		{"tokens wrong type", `{"name":"x","tokens":[]}`, []string{`"tokens"`, "wrong JSON type"}},
		{"bad json", `{"name":`, []string{"invalid JSON"}},
		{"trailing", `{"name":"x"} {}`, []string{"unexpected data"}},
		{"bad base name", `{"name":"x","base":"../evil"}`, []string{`"base"`, "path separators"}},
		{"acct gap", `{"name":"x","tokens":{"acct-9":"#000"}}`, []string{"without gaps", "acct-7"}},
		{"many", `{"name":"x","tokens":{"accent":"nope","gap":"zz","hovr":"#000"}}`, []string{"tokens.accent", "tokens.gap", "tokens.hovr", `"hover"`}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := setup(t)
			p := write(t, dir, "bad", tc.json)
			th, err := LoadFile(p)
			if err == nil {
				t.Fatalf("no error, theme %+v", th)
			}
			for _, w := range append(tc.want, "bad.json") {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q lacks %q", err, w)
				}
			}
		})
	}
}

func TestLoadFillsDefaultsAndResolves(t *testing.T) {
	dir := setup(t)
	write(t, dir, "mine", `{"name":"Mine","author":"me","version":"2",
	  "tokens":{"accent":"#112233","font-size":20,"fs-sm":"0.5em","gap":"1em","label-font-weight":300,
	  "border-hover-transition":"100ms","acct-1":"#fff"}}`)
	th, err := Load("mine")
	if err != nil {
		t.Fatal(err)
	}
	d := Default()
	if th.Name != "Mine" || th.Author != "me" || th.Version != "2" || !strings.HasSuffix(th.Source, "mine.json") {
		t.Errorf("meta: %+v", th)
	}
	if th.Accent != (color.NRGBA{0x11, 0x22, 0x33, 255}) {
		t.Errorf("accent %v", th.Accent)
	}
	if th.Bg4 != d.Bg4 || th.Text3 != d.Text3 || th.Typeface != d.Typeface {
		t.Error("missing tokens not filled from gruvbox-dark")
	}
	if th.FontSize != 20 || th.FsSM != 10 || th.Gap != 20 || th.FsXS != 15 {
		t.Errorf("sizes: fs %v sm %v gap %v xs %v", th.FontSize, th.FsSM, th.Gap, th.FsXS)
	}
	if th.LabelFontWeight != font.Light || th.BorderHoverTransition != 100*time.Millisecond {
		t.Errorf("weight %v transition %v", th.LabelFontWeight, th.BorderHoverTransition)
	}
	if len(th.Accounts) != 6 || th.Accounts[0] != (color.NRGBA{255, 255, 255, 255}) || th.Accounts[1] != d.Accounts[1] {
		t.Errorf("accounts %v", th.Accounts)
	}
	if th.Em(2) != 40 {
		t.Errorf("Em(2) = %v", th.Em(2))
	}
}

func TestAcctWraps(t *testing.T) {
	th := Default()
	n := len(th.Accounts)
	if th.Acct(0) != th.Acct(n) || th.Acct(n+2) != th.Accounts[2] || th.Acct(-1) != th.Accounts[n-1] {
		t.Error("Acct does not wrap")
	}
	if (&Theme{Accent: color.NRGBA{1, 2, 3, 4}}).Acct(5) != (color.NRGBA{1, 2, 3, 4}) {
		t.Error("empty accounts should fall back to accent")
	}
}

func TestAccountCountExtends(t *testing.T) {
	dir := setup(t)
	write(t, dir, "eight", `{"name":"eight","tokens":{"acct-7":"#010101","acct-8":"#020202"}}`)
	th, err := Load("eight")
	if err != nil || len(th.Accounts) != 8 || th.Acct(8) != th.Accounts[0] {
		t.Fatalf("%v %v", th, err)
	}
}

func TestInheritance(t *testing.T) {
	dir := setup(t)
	write(t, dir, "a", `{"name":"a","base":"gruvbox-light","tokens":{"accent":"#010101","red":"#020202"}}`)
	write(t, dir, "b", `{"name":"b","base":"a","tokens":{"red":"#030303"}}`)
	write(t, dir, "c", `{"name":"c","base":"b","tokens":{"gap":"20px"}}`)
	light, _ := Builtin("gruvbox-light")

	th, err := Load("c")
	if err != nil {
		t.Fatal(err)
	}
	if th.Accent != (color.NRGBA{1, 1, 1, 255}) { // from a
		t.Errorf("accent %v", th.Accent)
	}
	if th.Red != (color.NRGBA{3, 3, 3, 255}) { // b overrides a
		t.Errorf("red %v", th.Red)
	}
	if th.Gap != 20 { // c
		t.Errorf("gap %v", th.Gap)
	}
	if th.Bg4 != light.Bg4 || th.Text3 != light.Text3 { // from light, not dark
		t.Error("tokens not inherited from the built-in base")
	}
	if th.Name != "c" {
		t.Errorf("name %q", th.Name)
	}
}

func TestInheritanceErrors(t *testing.T) {
	dir := setup(t)
	write(t, dir, "cyc1", `{"name":"cyc1","base":"cyc2"}`)
	write(t, dir, "cyc2", `{"name":"cyc2","base":"cyc1"}`)
	write(t, dir, "self", `{"name":"self","base":"self"}`)
	write(t, dir, "orphan", `{"name":"orphan","base":"ghost"}`)
	write(t, dir, "badbase", `{"name":"badbase","tokens":{"gap":"zz"}}`)
	write(t, dir, "child", `{"name":"child","base":"badbase"}`)
	for i := 0; i <= 9; i++ { // chain of 11 files: depth 10 > 8
		next := `,"base":"d` + string(rune('0'+i+1)) + `"`
		if i == 9 {
			next = ""
		}
		write(t, dir, "d"+string(rune('0'+i)), `{"name":"d"`+next+`}`)
	}
	tests := []struct{ name, want string }{
		{"cyc1", "cycle"},
		{"self", "cycle"},
		{"orphan", `base theme "ghost" not found`},
		{"child", "badbase.json"},
		{"d0", "deeper than 8"},
		{"d2", ""}, // 8 hops: fine
		{"missing", "not found"},
		{"../x", "path separators"},
		{"a/b", "path separators"},
		{"", "empty"},
	}
	for _, tc := range tests {
		_, err := Load(tc.name)
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("Load(%q): %v", tc.name, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("Load(%q) err = %v, want %q", tc.name, err, tc.want)
		}
	}
	if _, err := Load("missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("not ErrNotFound: %v", err)
	}
}

func TestBuiltinWinsOverUserFile(t *testing.T) {
	dir := setup(t)
	write(t, dir, "gruvbox-dark", `{"name":"fake","tokens":{"accent":"#000"}}`)
	th, err := Load("gruvbox-dark")
	if err != nil || th.Name != "gruvbox-dark" {
		t.Fatalf("%v %v", th, err)
	}
	list, _ := List()
	for _, i := range list {
		if i.Name == "gruvbox-dark" && !i.Builtin {
			t.Error("user file shadowing a built-in listed")
		}
	}
}

func TestLoadOrDefault(t *testing.T) {
	dir := setup(t)
	write(t, dir, "broken", `{"name":"b","tokens":{"accent":"zzz"}}`)
	for _, name := range []string{"broken", "missing", "../x"} {
		th, err := LoadOrDefault(name)
		if err == nil || th == nil || th.Name != "gruvbox-dark" {
			t.Errorf("LoadOrDefault(%q) = %v, %v", name, th, err)
		}
	}
	th, err := LoadOrDefault("gruvbox-light")
	if err != nil || th.Name != "gruvbox-light" {
		t.Errorf("%v %v", th, err)
	}
}

func TestListAndDir(t *testing.T) {
	dir := setup(t)
	got, err := Dir()
	if err != nil || got != dir {
		t.Fatalf("Dir = %q, %v; want %q", got, err, dir)
	}
	write(t, dir, "zeta", `{"name":"Zeta","author":"z"}`)
	write(t, dir, "alpha", `{"name":"Alpha"}`)
	write(t, dir, "oops", `{"name":"Oops","tokens":{"gap":"1rem"}}`)
	os.WriteFile(filepath.Join(dir, "style.css"), []byte(":root{}"), 0o644)
	list, err := List()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, i := range list {
		names = append(names, i.Name)
		if i.Name == "oops" && i.Err == nil {
			t.Error("oops should carry an error")
		}
		if i.Name == "zeta" && (i.Title != "Zeta" || i.Author != "z" || i.Builtin) {
			t.Errorf("zeta: %+v", i)
		}
	}
	want := strings.Join(BuiltinNames(), ",") + ",alpha,oops,zeta"
	if strings.Join(names, ",") != want {
		t.Errorf("names = %v, want %s", names, want)
	}
}

func TestListWithoutDir(t *testing.T) {
	dir := setup(t)
	os.RemoveAll(dir)
	list, err := List()
	if err != nil || len(list) != len(BuiltinNames()) {
		t.Errorf("%d items, %v", len(list), err)
	}
}

type recorder struct {
	mu   sync.Mutex
	th   []*Theme
	errs []error
}

func (r *recorder) cb(t *Theme, err error) {
	r.mu.Lock()
	r.th, r.errs = append(r.th, t), append(r.errs, err)
	r.mu.Unlock()
}

func (r *recorder) wait(t *testing.T, n int) (*Theme, error) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		if len(r.th) >= n {
			th, err := r.th[n-1], r.errs[n-1]
			r.mu.Unlock()
			return th, err
		}
		r.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for callback %d", n)
	return nil, nil
}

func TestWatcher(t *testing.T) {
	dir := setup(t)
	write(t, dir, "base", `{"name":"base","tokens":{"red":"#0A0A0A"}}`)
	p := write(t, dir, "live", `{"name":"live","base":"base","tokens":{"accent":"#111111"}}`)

	rec := &recorder{}
	w := NewWatcher("live", rec.cb)
	w.Interval = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	th, err := w.Start(ctx)
	if err != nil || th.Accent != (color.NRGBA{0x11, 0x11, 0x11, 255}) {
		t.Fatalf("initial: %v %v", th, err)
	}
	time.Sleep(60 * time.Millisecond)
	rec.mu.Lock()
	if len(rec.th) != 0 {
		t.Errorf("callback fired without a change")
	}
	rec.mu.Unlock()

	// 1. good edit (different size so the signature changes even on coarse clocks)
	write(t, dir, "live", `{"name":"live2","base":"base","tokens":{"accent":"#222222"}}`)
	th, err = rec.wait(t, 1)
	if err != nil || th.Accent != (color.NRGBA{0x22, 0x22, 0x22, 255}) || th.Name != "live2" {
		t.Fatalf("after edit: %v %v", th, err)
	}

	// 2. broken edit keeps the last good theme and reports the error
	write(t, dir, "live", `{"name":"live2","tokens":{"accent":"oops"}} `)
	th, err = rec.wait(t, 2)
	if err == nil || !strings.Contains(err.Error(), "accent") {
		t.Fatalf("expected accent error, got %v", err)
	}
	if th.Accent != (color.NRGBA{0x22, 0x22, 0x22, 255}) {
		t.Errorf("did not keep last good theme: %v", th.Accent)
	}

	// 3. a base edit is noticed too
	write(t, dir, "live", `{"name":"live3","base":"base","tokens":{}}`)
	if th, err = rec.wait(t, 3); err != nil || th.Red != (color.NRGBA{0x0A, 0x0A, 0x0A, 255}) {
		t.Fatalf("recover: %v %v", th, err)
	}
	write(t, dir, "base", `{"name":"base","tokens":{"red":"#0B0B0B"}}`)
	if th, err = rec.wait(t, 4); err != nil || th.Red != (color.NRGBA{0x0B, 0x0B, 0x0B, 255}) {
		t.Fatalf("base edit: %v %v", th, err)
	}

	// 4. deleting the file reports an error, keeps the last good theme
	os.Remove(p)
	th, err = rec.wait(t, 5)
	if err == nil || th.Name != "live3" {
		t.Fatalf("after delete: %v %v", th, err)
	}
}

func TestWatcherBadFromTheStart(t *testing.T) {
	dir := setup(t)
	write(t, dir, "live", `{"name":`)
	rec := &recorder{}
	w := NewWatcher("live", rec.cb)
	w.Interval = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	th, err := w.Start(ctx)
	if err == nil || th.Name != "gruvbox-dark" {
		t.Fatalf("initial: %v %v", th.Name, err)
	}
	write(t, dir, "live", `{"name":"live","tokens":{"accent":"#333333"}}`)
	th, err = rec.wait(t, 1)
	if err != nil || th.Accent != (color.NRGBA{0x33, 0x33, 0x33, 255}) {
		t.Fatalf("after fix: %v %v", th, err)
	}
	// Another bad edit when nothing was good before would give Default; here
	// something was good, so the last good theme is kept.
	write(t, dir, "live", `{"name":"live","tokens":{"accent":"x"}}`)
	th, err = rec.wait(t, 2)
	if err == nil || th.Accent != (color.NRGBA{0x33, 0x33, 0x33, 255}) {
		t.Fatalf("bad again: %v %v", th.Accent, err)
	}
	w.SetName("gruvbox-light")
	if th, err = rec.wait(t, 3); err != nil || th.Name != "gruvbox-light" {
		t.Fatalf("SetName: %v %v", th, err)
	}
}
