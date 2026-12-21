package theme

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Error is one problem found in a theme file.
type Error struct {
	File string // file path, or "builtin:<name>"
	Key  string // token or top-level key; empty if the problem is the file as a whole
	Msg  string
}

func (e *Error) Error() string {
	if e.Key == "" {
		return fmt.Sprintf("theme %s: %s", e.File, e.Msg)
	}
	return fmt.Sprintf("theme %s: key %q: %s", e.File, e.Key, e.Msg)
}

type kind int

const (
	kColor kind = iota
	kLength
	kFontSize // length in px only (no em)
	kDuration
	kWeight
	kNumber // positive unitless number
	kFamily
)

// tokenKinds lists every fixed token key. acct-N keys are handled separately.
var tokenKinds = map[string]kind{
	"bg-3": kColor, "bg-4": kColor, "hover": kColor, "active": kColor,
	"backdrop": kColor, "border": kColor, "border-hover": kColor,
	"label-color": kColor, "accent": kColor, "red": kColor,
	"text-1": kColor, "text-2": kColor, "text-3": kColor, "text-4": kColor, "text-5": kColor,

	"font":                    kFamily,
	"font-size":               kFontSize,
	"line-height":             kNumber,
	"gap":                     kLength,
	"border-thickness":        kLength,
	"border-hover-transition": kDuration,
	"label-font-weight":       kWeight,
	"fs-xs":                   kLength,
	"fs-sm":                   kLength,
	"row-pad":                 kLength,
	"panel-pad":               kLength,
	"label-pad":               kLength,
	"label-inset":             kLength,
}

var acctRe = regexp.MustCompile(`^acct-([1-9][0-9]*)$`)

const maxAccounts = 64

func keyKind(key string) (kind, bool) {
	if k, ok := tokenKinds[key]; ok {
		return k, true
	}
	if m := acctRe.FindStringSubmatch(key); m != nil {
		n, _ := strconv.Atoi(m[1])
		if n <= maxAccounts {
			return kColor, true
		}
	}
	return 0, false
}

// length is a parsed CSS-like length. em lengths are relative to font-size.
type length struct {
	v  float64
	em bool
}

// file is one parsed theme file, tokens already validated and typed.
type file struct {
	label   string // "builtin:name" or path
	path    string // empty for built-ins
	name    string
	title   string
	author  string
	version string
	base    string
	tokens  map[string]any // color.NRGBA, length, time.Duration, float64, string
}

type rawFile struct {
	Name    string                     `json:"name"`
	Title   string                     `json:"title"`
	Author  string                     `json:"author"`
	Version string                     `json:"version"`
	Base    string                     `json:"base"`
	Tokens  map[string]json.RawMessage `json:"tokens"`
}

// parseFile validates data. It returns the file (possibly partial) and all
// problems found. A non-nil error is an errors.Join of *Error values.
func parseFile(label, path string, data []byte) (*file, error) {
	f := &file{label: label, path: path, tokens: map[string]any{}}
	var errs []error
	add := func(key, format string, a ...any) {
		errs = append(errs, &Error{File: label, Key: key, Msg: fmt.Sprintf(format, a...)})
	}

	var raw rawFile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		var ute *json.UnmarshalTypeError
		var se *json.SyntaxError
		switch {
		case errors.As(err, &ute):
			add(ute.Field, "wrong JSON type: expected %s, got %s", jsonTypeName(ute.Type.Kind().String()), ute.Value)
		case errors.As(err, &se):
			add("", "invalid JSON at byte %d: %v", se.Offset, err)
		case strings.HasPrefix(err.Error(), "json: unknown field "):
			name := strings.TrimPrefix(err.Error(), "json: unknown field ")
			add(strings.Trim(name, `"`), "unknown top-level key (allowed: name, title, author, version, base, tokens)")
		default:
			add("", "invalid JSON: %v", err)
		}
		return f, errors.Join(errs...)
	}
	if _, err := dec.Token(); err != io.EOF {
		add("", "unexpected data after the top-level JSON object")
		return f, errors.Join(errs...)
	}

	f.name, f.title, f.author, f.version, f.base = raw.Name, raw.Title, raw.Author, raw.Version, raw.Base
	if strings.TrimSpace(f.name) == "" {
		add("name", "required, must be a non-empty string")
	}
	if f.base != "" {
		if err := checkName(f.base); err != nil {
			add("base", "%v", err)
			f.base = ""
		}
	}

	keys := make([]string, 0, len(raw.Tokens))
	for k := range raw.Tokens {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		k, ok := keyKind(key)
		if !ok {
			msg := "unknown token"
			if s := nearestKey(key); s != "" {
				msg += fmt.Sprintf(" (did you mean %q?)", s)
			}
			add("tokens."+key, "%s", msg)
			continue
		}
		var v any
		if err := json.Unmarshal(raw.Tokens[key], &v); err != nil {
			add("tokens."+key, "invalid JSON value: %v", err)
			continue
		}
		val, err := parseValue(k, v)
		if err != nil {
			add("tokens."+key, "%v", err)
			continue
		}
		f.tokens[key] = val
	}
	return f, errors.Join(errs...)
}

func jsonTypeName(goKind string) string {
	switch goKind {
	case "string":
		return "string"
	case "map", "struct":
		return "object"
	}
	return goKind
}

func jsonKind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	case []any:
		return "array"
	default:
		return "object"
	}
}

// parseValue converts a decoded JSON value (string or float64) for a token of
// kind k. CSS text from app.css goes through the same path as a JSON string.
func parseValue(k kind, v any) (any, error) {
	s, isStr := v.(string)
	n, isNum := v.(float64)
	if !isStr && !isNum {
		return nil, fmt.Errorf("wrong JSON type: expected string or number, got %s", jsonKind(v))
	}
	switch k {
	case kColor:
		if !isStr {
			return nil, fmt.Errorf(`wrong JSON type: expected a colour string such as "#RRGGBB", got number`)
		}
		return parseColor(s)
	case kLength, kFontSize:
		var l length
		var err error
		if isNum {
			l = length{v: n}
		} else if l, err = parseLength(s); err != nil {
			return nil, err
		}
		if l.v < 0 {
			return nil, fmt.Errorf("negative length %v", l.v)
		}
		if k == kFontSize {
			if l.em {
				return nil, fmt.Errorf("em is not allowed here (it is relative to this value); use px")
			}
			if l.v <= 0 {
				return nil, fmt.Errorf("must be greater than 0")
			}
		}
		return l, nil
	case kDuration:
		if !isStr {
			return nil, fmt.Errorf(`wrong JSON type: expected a duration string such as "0.2s" or "200ms", got number`)
		}
		return parseDuration(s)
	case kWeight:
		w := n
		if isStr {
			f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
			if err != nil {
				return nil, fmt.Errorf("bad weight %q: expected a number 100-900", s)
			}
			w = f
		}
		if w < 100 || w > 900 || w != math.Trunc(w) {
			return nil, fmt.Errorf("bad weight %v: expected a whole number 100-900", w)
		}
		return w, nil
	case kNumber:
		f := n
		if isStr {
			var err error
			f, err = strconv.ParseFloat(strings.TrimSpace(s), 64)
			if err != nil {
				return nil, fmt.Errorf("bad number %q", s)
			}
		}
		if f <= 0 {
			return nil, fmt.Errorf("must be greater than 0")
		}
		return f, nil
	case kFamily:
		if !isStr {
			return nil, fmt.Errorf(`wrong JSON type: expected a font family list string, got number`)
		}
		if err := checkFamilies(s); err != nil {
			return nil, err
		}
		return strings.TrimSpace(s), nil
	}
	return nil, fmt.Errorf("internal: unknown kind")
}

func parseColor(s string) (color.NRGBA, error) {
	in := strings.TrimSpace(s)
	low := strings.ToLower(in)
	bad := func(why string) (color.NRGBA, error) {
		return color.NRGBA{}, fmt.Errorf("bad colour %q: %s (use #RGB, #RRGGBB, #RRGGBBAA, rgb(r,g,b) or rgba(r,g,b,a))", s, why)
	}
	if low == "transparent" {
		return color.NRGBA{}, nil
	}
	if strings.HasPrefix(low, "#") {
		h := low[1:]
		for _, c := range h {
			if !strings.ContainsRune("0123456789abcdef", c) {
				return bad("non-hex digit")
			}
		}
		x := func(i, n int) uint8 {
			v, _ := strconv.ParseUint(h[i:i+n], 16, 8)
			if n == 1 {
				v = v*16 + v
			}
			return uint8(v)
		}
		switch len(h) {
		case 3:
			return color.NRGBA{x(0, 1), x(1, 1), x(2, 1), 255}, nil
		case 4:
			return color.NRGBA{x(0, 1), x(1, 1), x(2, 1), x(3, 1)}, nil
		case 6:
			return color.NRGBA{x(0, 2), x(2, 2), x(4, 2), 255}, nil
		case 8:
			return color.NRGBA{x(0, 2), x(2, 2), x(4, 2), x(6, 2)}, nil
		}
		return bad("wrong number of hex digits")
	}
	var args string
	hasAlpha := false
	switch {
	case strings.HasPrefix(low, "rgba(") && strings.HasSuffix(low, ")"):
		args, hasAlpha = low[5:len(low)-1], true
	case strings.HasPrefix(low, "rgb(") && strings.HasSuffix(low, ")"):
		args = low[4 : len(low)-1]
	default:
		return bad("unrecognised format")
	}
	parts := strings.Split(args, ",")
	want := 3
	if hasAlpha {
		want = 4
	}
	if len(parts) != want {
		return bad(fmt.Sprintf("expected %d components, got %d", want, len(parts)))
	}
	var c [3]uint8
	for i := 0; i < 3; i++ {
		v, err := strconv.Atoi(strings.TrimSpace(parts[i]))
		if err != nil || v < 0 || v > 255 {
			return bad(fmt.Sprintf("component %q is not an integer 0-255", strings.TrimSpace(parts[i])))
		}
		c[i] = uint8(v)
	}
	a := uint8(255)
	if hasAlpha {
		f, err := strconv.ParseFloat(strings.TrimSpace(parts[3]), 64)
		if err != nil || f < 0 || f > 1 {
			return bad(fmt.Sprintf("alpha %q is not a number 0-1", strings.TrimSpace(parts[3])))
		}
		a = uint8(math.Round(f * 255))
	}
	return color.NRGBA{c[0], c[1], c[2], a}, nil
}

var lengthRe = regexp.MustCompile(`^(-?(?:\d+\.?\d*|\.\d+))\s*([a-z%]*)$`)

func parseLength(s string) (length, error) {
	m := lengthRe.FindStringSubmatch(strings.ToLower(strings.TrimSpace(s)))
	if m == nil {
		return length{}, fmt.Errorf("bad length %q: expected a number with px or em, e.g. \"12px\" or \"0.75em\"", s)
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return length{}, fmt.Errorf("bad length %q", s)
	}
	switch m[2] {
	case "", "px", "dp":
		return length{v: v}, nil
	case "em":
		return length{v: v, em: true}, nil
	}
	return length{}, fmt.Errorf("bad unit %q in length %q: only px, dp and em are supported", m[2], s)
}

var durationRe = regexp.MustCompile(`^(\d+\.?\d*|\.\d+)(ms|s)$`)

var easings = map[string]bool{"ease": true, "ease-in": true, "ease-out": true, "ease-in-out": true, "linear": true}

func parseDuration(s string) (time.Duration, error) {
	fields := strings.Fields(strings.ToLower(s))
	if len(fields) == 2 && easings[fields[1]] {
		fields = fields[:1]
	}
	if len(fields) == 1 && fields[0] == "0" {
		return 0, nil
	}
	if len(fields) != 1 {
		return 0, fmt.Errorf("bad duration %q: expected e.g. \"0.2s\", \"200ms\" or \"0.2s ease\"", s)
	}
	m := durationRe.FindStringSubmatch(fields[0])
	if m == nil {
		return 0, fmt.Errorf("bad duration %q: expected a number with unit s or ms, e.g. \"0.2s\"", s)
	}
	v, _ := strconv.ParseFloat(m[1], 64)
	unit := time.Second
	if m[2] == "ms" {
		unit = time.Millisecond
	}
	return time.Duration(v * float64(unit)), nil
}

// checkFamilies verifies the list has balanced quotes and no empty entries.
func checkFamilies(s string) error {
	var quote rune
	cur := strings.Builder{}
	var names []string
	esc := false
	for _, r := range s {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case r == '\\' && quote != 0:
			esc = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
		case r == ',':
			names = append(names, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	if quote != 0 {
		return fmt.Errorf("bad font list %q: unterminated quote", s)
	}
	names = append(names, cur.String())
	for _, n := range names {
		if strings.TrimSpace(n) == "" {
			return fmt.Errorf("bad font list %q: empty family name", s)
		}
	}
	return nil
}

func nearestKey(key string) string {
	k := strings.ToLower(strings.TrimPrefix(key, "--"))
	best, bestD := "", 3
	cands := make([]string, 0, len(tokenKinds)+1)
	for c := range tokenKinds {
		cands = append(cands, c)
	}
	cands = append(cands, "acct-1")
	sort.Strings(cands)
	for _, c := range cands {
		if c == k {
			return c
		}
		if d := editDistance(k, c); d < bestD {
			best, bestD = c, d
		}
	}
	return best
}

func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			c := 1
			if a[i-1] == b[j-1] {
				c = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+c)
		}
		prev = cur
	}
	return prev[len(b)]
}
