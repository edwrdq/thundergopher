package screens

// The filter for style attributes on the browser page. It is an allowlist: the
// attribute is rebuilt from the declarations whose property is listed below and
// whose value matches that property's pattern. Nothing else is copied.
//
// Not listed on purpose: position, z-index, transform, opacity, float,
// visibility, filter, overflow, content and anything else that can lay one
// thing over another. No value can be negative.

import (
	"regexp"
	"strings"
)

const (
	maxStyleIn    = 16 << 10 // a longer attribute is dropped whole
	maxStyleOut   = 4 << 10  // declarations past this are dropped
	maxStyleValue = 256
)

// colorNames are the CSS colour keywords, used by style and by bgcolor/color.
const colorNames = "aliceblue antiquewhite aqua aquamarine azure beige bisque black " +
	"blanchedalmond blue blueviolet brown burlywood cadetblue chartreuse chocolate coral " +
	"cornflowerblue cornsilk crimson cyan darkblue darkcyan darkgoldenrod darkgray " +
	"darkgreen darkgrey darkkhaki darkmagenta darkolivegreen darkorange darkorchid " +
	"darkred darksalmon darkseagreen darkslateblue darkslategray darkslategrey " +
	"darkturquoise darkviolet deeppink deepskyblue dimgray dimgrey dodgerblue firebrick " +
	"floralwhite forestgreen fuchsia gainsboro ghostwhite gold goldenrod gray green " +
	"greenyellow grey honeydew hotpink indianred indigo ivory khaki lavender " +
	"lavenderblush lawngreen lemonchiffon lightblue lightcoral lightcyan " +
	"lightgoldenrodyellow lightgray lightgreen lightgrey lightpink lightsalmon " +
	"lightseagreen lightskyblue lightslategray lightslategrey lightsteelblue lightyellow " +
	"lime limegreen linen magenta maroon mediumaquamarine mediumblue mediumorchid " +
	"mediumpurple mediumseagreen mediumslateblue mediumspringgreen mediumturquoise " +
	"mediumvioletred midnightblue mintcream mistyrose moccasin navajowhite navy oldlace " +
	"olive olivedrab orange orangered orchid palegoldenrod palegreen paleturquoise " +
	"palevioletred papayawhip peachpuff peru pink plum powderblue purple rebeccapurple " +
	"red rosybrown royalblue saddlebrown salmon sandybrown seagreen seashell sienna " +
	"silver skyblue slateblue slategray slategrey snow springgreen steelblue tan teal " +
	"thistle tomato turquoise violet wheat white whitesmoke yellow yellowgreen"

var (
	cssColorName = "(?:" + strings.ReplaceAll(colorNames, " ", "|") + ")"

	styleRules = buildStyleRules()
)

// buildStyleRules returns the value pattern of every allowed property. Values
// arrive in lower case with single spaces.
func buildStyleRules() map[string]*regexp.Regexp {
	const (
		num    = `(?:\d{1,4}(?:\.\d{1,4})?|\.\d{1,4})`
		length = `(?:0|` + num + `(?:px|pt|pc|em|rem|ex|cm|mm|in|%))`
		arg    = ` ?` + num + `%? ?`
		fn     = `(?:rgb|hsl)a?\(` + arg + `(?:[, ]` + arg + `){2,3}\)`
		bstyle = `(?:none|hidden|solid|dashed|dotted|double|groove|ridge|inset|outset)`
		bwidth = `(?:thin|medium|thick|` + length + `)`
		ident  = `-?[a-z_][a-z0-9_-]*`
		family = `(?:'[a-z0-9 _-]{1,64}'|"[a-z0-9 _-]{1,64}"|` + ident + `(?: ` + ident + `)*)`
	)
	color := `(?:#(?:[0-9a-f]{8}|[0-9a-f]{6}|[0-9a-f]{3,4})|transparent|currentcolor|inherit|` +
		cssColorName + `|` + fn + `)`
	// upTo is one to n of item, space separated.
	upTo := func(item string, n int) string {
		return item + strings.Repeat(`(?: `+item+`)?`, n-1)
	}
	side := upTo(`(?:`+bwidth+`|`+bstyle+`|`+color+`)`, 3)
	size := `(?:auto|inherit|` + length + `)`

	patterns := map[string]string{
		"color":            color,
		"background-color": color,
		"font-family":      family + `(?: ?, ?` + family + `){0,11}`,
		"font-size":        `(?:xx-small|x-small|small|medium|large|x-large|xx-large|smaller|larger|inherit|` + length + `)`,
		"font-weight":      `(?:normal|bold|bolder|lighter|inherit|[1-9]00)`,
		"font-style":       `(?:normal|italic|oblique|inherit)`,
		"text-align":       `(?:left|right|center|justify|start|end|inherit)`,
		"text-decoration":  upTo(`(?:none|underline|overline|line-through)`, 3),
		"line-height":      `(?:normal|inherit|` + num + `|` + length + `)`,
		"padding":          upTo(length, 4),
		"margin":           upTo(size, 4),
		"width":            size,
		"height":           size,
		"max-width":        `(?:none|inherit|` + length + `)`,
		"border":           side,
		"border-width":     upTo(bwidth, 4),
		"border-style":     upTo(bstyle, 4),
		"border-color":     upTo(color, 4),
		"border-radius":    upTo(length, 4),
		"border-collapse":  `(?:collapse|separate)`,
		"border-spacing":   upTo(length, 2),
		"vertical-align":   `(?:baseline|top|middle|bottom|sub|super|text-top|text-bottom)`,
		"white-space":      `(?:normal|nowrap|pre|pre-wrap|pre-line|break-spaces)`,
		// "none" hides preheader text; the rest is what mail layouts use.
		// Nothing here takes an element out of the flow.
		"display": `(?:none|block|inline|inline-block|table|inline-table|table-row|table-cell|` +
			`table-row-group|table-header-group|table-footer-group|table-column|` +
			`table-column-group|table-caption)`,
	}
	for _, s := range []string{"top", "right", "bottom", "left"} {
		patterns["padding-"+s] = length
		patterns["margin-"+s] = size
		patterns["border-"+s] = side
		patterns["border-"+s+"-width"] = bwidth
		patterns["border-"+s+"-style"] = bstyle
		patterns["border-"+s+"-color"] = color
	}
	rules := make(map[string]*regexp.Regexp, len(patterns))
	for name, p := range patterns {
		rules[name] = regexp.MustCompile(`^(?:` + p + `)$`)
	}
	return rules
}

// forbidden never appears in a written value. The patterns already exclude
// these; the check also covers quoted font names.
var forbidden = []string{`\`, "/*", "*/", "@", "url(", "expression", "javascript", "behavior", "binding"}

// gradientColor finds the first hex colour of a gradient.
var gradientColor = regexp.MustCompile(`^(?:linear|radial)-gradient\([^#]*(#(?:[0-9a-f]{6}|[0-9a-f]{3}))[ ,)]`)

// cleanStyle returns the allowed declarations of a style attribute as
// "property:value;property:value", or "" if none is left.
func cleanStyle(s string) string {
	if len(s) > maxStyleIn {
		return ""
	}
	var out strings.Builder
	for _, d := range splitDeclarations(s) {
		d, ok := cleanDeclaration(d)
		if !ok || out.Len()+len(d)+1 > maxStyleOut {
			continue
		}
		if out.Len() > 0 {
			out.WriteByte(';')
		}
		out.WriteString(d)
	}
	return out.String()
}

// splitDeclarations splits at semicolons that are outside quotes and
// parentheses.
func splitDeclarations(s string) []string {
	var parts []string
	var quote byte
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '(':
			depth++
		case c == ')' && depth > 0:
			depth--
		case c == ';' && depth == 0:
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	return append(parts, s[start:])
}

var important = regexp.MustCompile(` ?! ?important$`)

func cleanDeclaration(d string) (string, bool) {
	// Printable ASCII and CSS white space only. This comes before any case
	// folding, so no other letter can turn into an ASCII one.
	for i := 0; i < len(d); i++ {
		if c := d[i]; (c < ' ' || c > '~') && c != '\t' && c != '\n' && c != '\r' && c != '\f' {
			return "", false
		}
	}
	name, value, ok := strings.Cut(strings.ToLower(d), ":")
	if !ok {
		return "", false
	}
	name = strings.Trim(name, " \t\r\n\f")
	value = strings.Join(strings.Fields(value), " ")
	suffix := ""
	if m := important.FindString(value); m != "" {
		value, suffix = strings.TrimSuffix(value, m), " !important"
	}
	if value == "" || len(value) > maxStyleValue {
		return "", false
	}
	for _, bad := range forbidden {
		if strings.Contains(value, bad) {
			return "", false
		}
	}
	// The background shorthand stays only as a plain colour. A gradient
	// becomes its first colour, or light text on it would be invisible.
	if name == "background" {
		name = "background-color"
		if m := gradientColor.FindStringSubmatch(value); m != nil {
			value = m[1]
		}
	}
	rule, ok := styleRules[name]
	if !ok || !rule.MatchString(value) {
		return "", false
	}
	return name + ":" + value + suffix, true
}
