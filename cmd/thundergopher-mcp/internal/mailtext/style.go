package mailtext

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// splitStyle cuts an inline style into declarations, dropping comments and
// decoding backslash escapes. An escaped character never acts as a delimiter.
func splitStyle(s string) []string {
	var (
		out   []string
		b     strings.Builder
		quote byte
		depth int
	)
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\\':
			i++
			n := 0
			for n < 6 && i+n < len(s) && isHex(s[i+n]) {
				n++
			}
			if n > 0 {
				v, _ := strconv.ParseUint(s[i:i+n], 16, 32)
				b.WriteRune(rune(v)) // out of range becomes U+FFFD
				i += n
				if strings.HasPrefix(s[i:], "\r\n") {
					i += 2
				} else if i < len(s) && strings.IndexByte(" \t\n\r\f", s[i]) >= 0 {
					i++
				}
			} else if i < len(s) {
				r, size := utf8.DecodeRuneInString(s[i:])
				if r != '\n' && r != '\r' && r != '\f' { // line continuation
					b.WriteRune(r)
				}
				i += size
			}
			continue
		case quote != 0:
			// A newline ends a broken string, as in CSS.
			if c == quote || c == '\n' || c == '\r' || c == '\f' {
				quote = 0
			}
		case strings.HasPrefix(s[i:], "/*"):
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				i = len(s)
			} else {
				i += end + 4
			}
			b.WriteByte(' ')
			continue
		case c == '"' || c == '\'':
			quote = c
		case c == '(':
			depth++
		case c == ')' && depth > 0:
			depth--
		case c == ';' && depth == 0:
			out = append(out, b.String())
			b.Reset()
			i++
			continue
		}
		b.WriteByte(c)
		i++
	}
	return append(out, b.String())
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

var reImportant = regexp.MustCompile(`\s*!\s*important$`)

// parseStyle returns the winning value, lower-cased, of each property that
// decides whether text shows. Invalid declarations are ignored, later ones
// override earlier ones and !important beats both.
func parseStyle(style string) map[string]string {
	if style == "" {
		return nil
	}
	values := map[string]string{}
	important := map[string]bool{}
	for _, d := range splitStyle(style) {
		name, value, found := strings.Cut(d, ":")
		if !found {
			continue
		}
		name = strings.ToLower(strings.TrimSpace(name))
		value = strings.ToLower(strings.TrimSpace(value))
		imp := reImportant.MatchString(value)
		value = reImportant.ReplaceAllString(value, "")
		if name == "font" { // the shorthand also sets the size
			name, value = "font-size", shorthandSize(value)
		}
		if !valid(name, value) || important[name] && !imp {
			continue
		}
		values[name], important[name] = value, imp
	}
	return values
}

var displayWords = map[string]bool{
	"none": true, "block": true, "inline": true, "inline-block": true,
	"flex": true, "inline-flex": true, "grid": true, "inline-grid": true,
	"table": true, "inline-table": true, "table-row": true, "table-cell": true,
	"table-row-group": true, "table-header-group": true,
	"table-footer-group": true, "table-column": true,
	"table-column-group": true, "table-caption": true, "list-item": true,
	"contents": true, "flow": true, "flow-root": true, "ruby": true,
	"run-in": true, "initial": true, "inherit": true, "unset": true,
	"revert": true, "revert-layer": true,
}

func valid(name, value string) bool {
	switch name {
	case "display":
		words := strings.Fields(value)
		for _, w := range words {
			if !displayWords[w] && !strings.HasPrefix(w, "-webkit-") &&
				!strings.HasPrefix(w, "-moz-") && !strings.HasPrefix(w, "-ms-") {
				return false
			}
		}
		// "none" is only valid on its own.
		return len(words) == 1 || len(words) > 1 && !strings.Contains(" "+value+" ", " none ")
	case "visibility":
		switch value {
		case "visible", "hidden", "collapse", "initial", "inherit", "unset", "revert", "revert-layer":
			return true
		}
	case "opacity":
		switch value {
		case "initial", "inherit", "unset", "revert", "revert-layer":
			return true
		}
		v, ok := number(value)
		return ok && (v.unit == "" || v.unit == "%")
	case "font-size":
		return fontSizeKind(value) != sizeUnknown
	}
	return false
}

type cssNumber struct {
	value float64
	unit  string
}

var reNumber = regexp.MustCompile(`^([+-]?(?:\d+(?:\.\d+)?|\.\d+)(?:e[+-]?\d+)?)(%|[a-z]*)$`)

func number(s string) (cssNumber, bool) {
	m := reNumber.FindStringSubmatch(s)
	if m == nil {
		return cssNumber{}, false
	}
	v, err := strconv.ParseFloat(m[1], 64)
	return cssNumber{v, m[2]}, err == nil
}

type sizeKind int

const (
	sizeUnknown      sizeKind = iota // unset or not a font size
	sizeZero                         // text takes no room
	sizeAbsolute                     // non-zero whatever the parent has
	sizeRootRelative                 // non-zero unless the root is zero
	sizeRelative                     // follows the parent
)

func fontSizeKind(s string) sizeKind {
	switch s {
	case "xx-small", "x-small", "small", "medium", "large", "x-large", "xx-large", "xxx-large", "initial":
		return sizeAbsolute
	case "larger", "smaller", "inherit", "unset", "revert", "revert-layer":
		return sizeRelative
	}
	n, ok := number(s)
	if !ok || n.value < 0 {
		return sizeUnknown
	}
	switch n.unit {
	case "px", "pt", "pc", "in", "cm", "mm", "q", "vw", "vh", "vmin", "vmax":
		if n.value == 0 {
			return sizeZero
		}
		return sizeAbsolute
	case "rem":
		if n.value == 0 {
			return sizeZero
		}
		return sizeRootRelative
	case "em", "ex", "ch", "lh", "rlh", "%":
		if n.value == 0 {
			return sizeZero
		}
		return sizeRelative
	case "":
		if n.value == 0 {
			return sizeZero
		}
	}
	return sizeUnknown
}

// shorthandSize picks the size out of a font shorthand such as
// "bold 14px/1.5 serif". It returns "" if there is none.
func shorthandSize(v string) string {
	for _, f := range strings.Fields(v) {
		f, _, _ = strings.Cut(f, "/")
		if fontSizeKind(f) != sizeUnknown {
			return f
		}
	}
	return ""
}
