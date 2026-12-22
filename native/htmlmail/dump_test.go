package htmlmail

import (
	"fmt"
	"strings"
)

// dump writes the display list as text, for golden tests.
func (d *Doc) dump() string {
	var b strings.Builder
	fmt.Fprintf(&b, "page %.0f x %.0f zoom %.2f\n", d.Width, d.Height, d.Zoom)
	for _, r := range d.rects {
		fmt.Fprintf(&b, "rect %.0f,%.0f %.0fx%.0f #%02x%02x%02x%02x", r.x, r.y, r.w, r.h, r.c.R, r.c.G, r.c.B, r.c.A)
		if r.radius != (corners{}) {
			fmt.Fprintf(&b, " radius %d", r.radius)
		}
		if r.ring > 0 {
			fmt.Fprintf(&b, " ring %.0f", r.ring)
		}
		if r.img > 0 {
			fmt.Fprintf(&b, " image %d", r.img)
		}
		b.WriteByte('\n')
	}
	for _, r := range d.runs {
		l := d.looks[r.look]
		fmt.Fprintf(&b, "text %.0f,%.0f w%.0f %gpx #%02x%02x%02x", r.x, r.base, r.w, l.size, l.fg.R, l.fg.G, l.fg.B)
		for _, f := range []struct {
			on   bool
			name string
		}{{l.bold, "bold"}, {l.italic, "italic"}, {l.under, "under"}, {l.strike, "strike"}, {l.rtl, "rtl"}} {
			if f.on {
				b.WriteString(" " + f.name)
			}
		}
		fmt.Fprintf(&b, " %q\n", d.text[r.off:r.off+r.n])
	}
	for _, h := range d.hits {
		fmt.Fprintf(&b, "link %.0f,%.0f %.0fx%.0f %s\n", h.x, h.y, h.w, h.h, d.links[h.href-1])
	}
	return b.String()
}
