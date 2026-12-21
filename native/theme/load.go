package theme

import (
	"errors"
	"fmt"
	"image/color"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/unit"
)

// ErrNotFound is wrapped by Load when no theme has the requested name.
var ErrNotFound = errors.New("theme not found")

const maxBaseDepth = 8

// userConfigDir is replaced in tests so they never touch the real config dir.
var userConfigDir = os.UserConfigDir

// Dir returns the folder user themes live in: <user config dir>/thundergopher/themes.
// Native themes are *.json files there (the Wails app uses *.css in the same folder).
func Dir() (string, error) {
	base, err := userConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "thundergopher", "themes"), nil
}

func checkName(name string) error {
	switch {
	case name == "":
		return errors.New("empty theme name")
	case strings.ContainsAny(name, `/\`) || strings.Contains(name, ".."):
		return fmt.Errorf("invalid theme name %q: must not contain path separators or \"..\"", name)
	case strings.ContainsRune(name, 0):
		return fmt.Errorf("invalid theme name %q", name)
	}
	return nil
}

// loader resolves themes. dir is where user themes (and bases) are looked up.
type loader struct {
	dir   string
	files []string // user files visited, for the watcher (including missing ones)
}

func (l *loader) userDir() (string, error) {
	if l.dir != "" {
		return l.dir, nil
	}
	return Dir()
}

// find returns the file for name: built-ins win, then <dir>/<name>.json.
func (l *loader) find(name string) (*file, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	if hasBuiltin(name) {
		return builtinFile(name)
	}
	dir, err := l.userDir()
	if err != nil {
		return nil, fmt.Errorf("theme %q: %w", name, err)
	}
	path := filepath.Join(dir, name+".json")
	l.files = append(l.files, path)
	return l.readFile(path)
}

func (l *loader) readFile(path string) (*file, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("theme %q: %w (no built-in of that name and no file %s)",
				strings.TrimSuffix(filepath.Base(path), ".json"), ErrNotFound, path)
		}
		return nil, fmt.Errorf("theme %s: %w", path, err)
	}
	return parseFile(path, path, data)
}

// load resolves the named theme.
func (l *loader) load(name string) (*Theme, []string, error) {
	leaf, err := l.find(name)
	if leaf == nil {
		return nil, l.files, err
	}
	t, err2 := l.build(name, leaf, err)
	return t, l.files, err2
}

// build resolves leaf's base chain and merges everything. perr holds the
// parse errors of leaf, which are reported together with later ones.
func (l *loader) build(name string, leaf *file, perr error) (*Theme, error) {
	var errs []error
	if perr != nil {
		errs = append(errs, perr)
	}
	chain := []*file{leaf}
	seen := map[string]bool{name: true}
	order := []string{name}
	cur := leaf
	for cur.base != "" {
		if len(chain)-1 >= maxBaseDepth {
			errs = append(errs, &Error{File: leaf.label, Key: "base",
				Msg: fmt.Sprintf("inheritance chain deeper than %d (%s -> ...)", maxBaseDepth, strings.Join(order, " -> "))})
			break
		}
		if seen[cur.base] {
			errs = append(errs, &Error{File: cur.label, Key: "base",
				Msg: fmt.Sprintf("inheritance cycle: %s -> %s", strings.Join(order, " -> "), cur.base)})
			break
		}
		seen[cur.base] = true
		order = append(order, cur.base)
		bf, err := l.find(cur.base)
		if bf == nil {
			msg := err.Error()
			if errors.Is(err, ErrNotFound) {
				msg = fmt.Sprintf("base theme %q not found", cur.base)
			}
			errs = append(errs, &Error{File: cur.label, Key: "base", Msg: msg})
			break
		}
		if err != nil {
			errs = append(errs, err)
		}
		chain = append(chain, bf)
		cur = bf
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}

	// Merge: Gruvbox dark defaults, then base-most file first.
	tokens := map[string]any{}
	def, err := builtinFile(DefaultName)
	if err != nil {
		return nil, fmt.Errorf("theme: built-in %s is broken: %w", DefaultName, err)
	}
	for k, v := range def.tokens {
		tokens[k] = v
	}
	for i := len(chain) - 1; i >= 0; i-- {
		for k, v := range chain[i].tokens {
			tokens[k] = v
		}
	}
	return assemble(leaf, tokens)
}

func assemble(leaf *file, tk map[string]any) (*Theme, error) {
	t := &Theme{Name: leaf.name, Author: leaf.author, Version: leaf.version, Source: "builtin"}
	if leaf.path != "" {
		t.Source = leaf.path
	}
	col := func(k string) color.NRGBA { return tk[k].(color.NRGBA) }
	t.Bg3, t.Bg4, t.Hover, t.Active, t.Backdrop = col("bg-3"), col("bg-4"), col("hover"), col("active"), col("backdrop")
	t.Border, t.BorderHover, t.LabelColor = col("border"), col("border-hover"), col("label-color")
	t.Text1, t.Text2, t.Text3, t.Text4, t.Text5 = col("text-1"), col("text-2"), col("text-3"), col("text-4"), col("text-5")
	t.Accent, t.Red = col("accent"), col("red")

	maxN := 0
	for k := range tk {
		if m := acctRe.FindStringSubmatch(k); m != nil {
			var n int
			fmt.Sscan(m[1], &n)
			maxN = max(maxN, n)
		}
	}
	var missing []string
	for i := 1; i <= maxN; i++ {
		c, ok := tk[fmt.Sprintf("acct-%d", i)].(color.NRGBA)
		if !ok {
			missing = append(missing, fmt.Sprintf("acct-%d", i))
		}
		t.Accounts = append(t.Accounts, c)
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return nil, &Error{File: leaf.label, Key: "tokens", Msg: "account colours must be numbered without gaps; missing " + strings.Join(missing, ", ")}
	}

	fs := tk["font-size"].(length).v
	px := func(k string) float64 {
		l := tk[k].(length)
		if l.em {
			return l.v * fs
		}
		return l.v
	}
	t.Typeface = font.Typeface(tk["font"].(string))
	t.FontSize = unit.Sp(fs)
	t.FsXS, t.FsSM = unit.Sp(px("fs-xs")), unit.Sp(px("fs-sm"))
	t.LineHeight = float32(tk["line-height"].(float64))
	t.LabelFontWeight = font.Weight(int(tk["label-font-weight"].(float64)) - 400)
	t.Gap, t.BorderThickness, t.RowPad = unit.Dp(px("gap")), unit.Dp(px("border-thickness")), unit.Dp(px("row-pad"))
	t.PanelPad, t.LabelPad, t.LabelInset = unit.Dp(px("panel-pad")), unit.Dp(px("label-pad")), unit.Dp(px("label-inset"))
	t.BorderHoverTransition = tk["border-hover-transition"].(time.Duration)
	return t, nil
}

// Load resolves a theme by name: a built-in, or <Dir()>/<name>.json. The base
// chain is followed and every missing token is filled from the chain and
// finally from the built-in Gruvbox dark theme. Built-ins take precedence over
// user files of the same name.
func Load(name string) (*Theme, error) {
	t, _, err := (&loader{}).load(name)
	return t, err
}

// LoadFile loads a theme from an explicit path. Its base themes are looked up
// as built-ins first, then in the same folder as the file.
func LoadFile(path string) (*Theme, error) {
	t, _, err := loadFile(path)
	return t, err
}

func loadFile(path string) (*Theme, []string, error) {
	l := &loader{dir: filepath.Dir(path), files: []string{path}}
	leaf, err := l.readFile(path)
	if leaf == nil {
		return nil, l.files, err
	}
	t, err2 := l.build(strings.TrimSuffix(filepath.Base(path), ".json"), leaf, err)
	return t, l.files, err2
}

// LoadOrDefault is Load, but on any failure it returns Default() together with
// the error, so the UI can show the problem and keep running.
func LoadOrDefault(name string) (*Theme, error) {
	t, err := Load(name)
	if err != nil || t == nil {
		if err == nil {
			err = fmt.Errorf("theme %q: load returned nothing", name)
		}
		return Default(), err
	}
	return t, nil
}

// title is the display title of a file: "title", else "name".
func (f *file) displayTitle() string {
	if strings.TrimSpace(f.title) != "" {
		return f.title
	}
	return f.name
}

// peek reads a theme file by name without caching it: built-ins from the
// embedded FS, others from the user folder.
func (l *loader) peek(name string) (*file, error) {
	if checkName(name) != nil {
		return nil, errors.New("bad name")
	}
	if hasBuiltin(name) {
		return readBuiltin(name)
	}
	dir, err := l.userDir()
	if err != nil {
		return nil, err
	}
	return l.readFile(filepath.Join(dir, name+".json"))
}

// isDark reports whether the panel background (bg-4) of f, resolved through
// its bases, is dark. Nothing is cached and no theme is fully built.
func (l *loader) isDark(f *file) bool {
	for depth := 0; f != nil && depth <= maxBaseDepth; depth++ {
		if c, ok := f.tokens["bg-4"].(color.NRGBA); ok {
			return luminance(c) < darkLuminance
		}
		next := f.base
		if next == "" {
			next = DefaultName
			if f.label == "builtin:"+DefaultName {
				return true
			}
		}
		f, _ = l.peek(next)
	}
	return true
}

// List returns the built-in themes followed by the valid and invalid *.json
// files in Dir(), each group sorted by name. A missing folder is not an error.
// User files named like a built-in are skipped because the built-in wins.
//
// Built-in files are parsed one at a time and dropped again: List does not
// keep every theme in memory.
func List() ([]Info, error) {
	var out []Info
	l := &loader{}
	for _, n := range BuiltinNames() {
		info := Info{Name: n, Builtin: true}
		f, err := readBuiltin(n)
		if f != nil {
			info.Title, info.Author, info.Version = f.displayTitle(), f.author, f.version
			info.Dark = err == nil && l.isDark(f)
		}
		info.Err = err
		out = append(out, info)
	}
	nb := len(out)
	dir, err := Dir()
	if err != nil {
		return out, err
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return out, nil
		}
		return out, err
	}
	l = &loader{dir: dir}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		stem := strings.TrimSuffix(e.Name(), ".json")
		if hasBuiltin(stem) || checkName(stem) != nil {
			continue
		}
		path := filepath.Join(dir, e.Name())
		info := Info{Name: stem, Path: path}
		if data, err := os.ReadFile(path); err != nil {
			info.Err = err
		} else {
			f, perr := parseFile(path, path, data)
			info.Title, info.Author, info.Version, info.Err = f.displayTitle(), f.author, f.version, perr
			if perr == nil {
				info.Dark = l.isDark(f)
			}
		}
		out = append(out, info)
	}
	u := out[nb:]
	sort.SliceStable(u, func(i, j int) bool { return u[i].Name < u[j].Name })
	return out, nil
}

// Groups is List arranged for a picker.
type Groups struct {
	Dark, Light []Info // valid themes, each sorted by Title (case-insensitive), then Name
	Invalid     []Info // files that failed to parse, sorted by Name
}

// ListGrouped returns List split into dark and light themes, sorted, with
// invalid user files kept apart. The default theme (gruvbox-dark) is not moved
// to the front; the picker can use DefaultName to mark it.
func ListGrouped() (Groups, error) {
	all, err := List()
	var g Groups
	for _, i := range all {
		switch {
		case i.Err != nil:
			g.Invalid = append(g.Invalid, i)
		case i.Dark:
			g.Dark = append(g.Dark, i)
		default:
			g.Light = append(g.Light, i)
		}
	}
	byTitle := func(s []Info) {
		sort.SliceStable(s, func(a, b int) bool {
			ta, tb := strings.ToLower(s[a].Title), strings.ToLower(s[b].Title)
			if ta != tb {
				return ta < tb
			}
			return s[a].Name < s[b].Name
		})
	}
	byTitle(g.Dark)
	byTitle(g.Light)
	sort.SliceStable(g.Invalid, func(a, b int) bool { return g.Invalid[a].Name < g.Invalid[b].Name })
	return g, err
}
