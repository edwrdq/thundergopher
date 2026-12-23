package htmlmail

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"io"
	"math"
)

// maxDecode is the most memory a decoder may take for one picture. A decoder
// allocates by what the header says, before it knows whether the data is there,
// so this is worked out from the header.
const maxDecode = 32 << 20

// tooMuch is the memory of a picture that is not decoded whatever the limit.
const tooMuch = math.MaxInt64

// encoded is how many bytes the picture has in the message.
func (d *imageData) encoded() int64 {
	if d.raw != nil {
		return int64(len(d.raw))
	}
	return int64(len(d.b64)) * 3 / 4
}

// memory is what the decoder will allocate for a picture with config c, rounded
// up where the header leaves it open.
func (d *imageData) memory(c image.Config) int64 {
	head := make([]byte, 30)
	n, _ := io.ReadFull(d.reader(), head)
	head = head[:n]
	px := int64(c.Width) * int64(c.Height)
	switch {
	case bytes.HasPrefix(head, []byte("\x89PNG")) && n == len(head):
		return d.pngMemory(c, head[24], head[25], head[28] != 0)
	case bytes.HasPrefix(head, []byte("\xff\xd8")):
		return d.jpegMemory(px)
	case bytes.HasPrefix(head, []byte("GIF8")):
		return px
	case bytes.HasPrefix(head, []byte("RIFF")) && n > 16:
		switch {
		case c.ColorModel == color.NYCbCrAModel: // the alpha is a lossless picture of its own
			return px * 21 / 2
		case string(head[12:16]) == "VP8 ":
			return px * 3 / 2
		}
		return px * 8 // lossless, and once more to undo its last transform
	}
	return tooMuch
}

func (d *imageData) pngMemory(c image.Config, depth, kind byte, interlaced bool) int64 {
	w, h := int64(c.Width), int64(c.Height)
	channels := map[byte]int64{0: 1, 2: 3, 3: 1, 4: 2, 6: 4}[kind]
	// Deflate makes at most 1032 bytes of one. With less than that the data is
	// cut off, and the decoder would find out only after allocating.
	if data := ((w*channels*int64(depth)+7)/8 + 1) * h; channels == 0 || data/1032 > d.encoded() {
		return tooMuch
	}
	n := w * h * 4
	switch {
	case depth == 16:
		n *= 2
	case kind == 3:
		n /= 4
	}
	if interlaced { // the passes are pictures as well
		n *= 2
	}
	return n
}

// jpegMemory reads the frame header, which can come after a lot of metadata.
func (d *imageData) jpegMemory(px int64) int64 {
	r := bufio.NewReader(d.reader())
	skip := func(n int) bool { _, err := r.Discard(n); return err == nil }
	if !skip(2) {
		return tooMuch
	}
	jfif := false
	for {
		// The next marker. The decoder skips what is between two as well.
		if _, err := r.ReadSlice(0xff); err == bufio.ErrBufferFull {
			continue
		} else if err != nil {
			return tooMuch
		}
		m, err := r.ReadByte()
		for m == 0xff && err == nil {
			m, err = r.ReadByte()
		}
		switch {
		case err != nil || m == 0xd9 || m == 0xda:
			return tooMuch // the end or the data, without a header
		case m == 0 || m >= 0xd0 && m <= 0xd7:
			continue
		}
		var b [2]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return tooMuch
		}
		n := int(binary.BigEndian.Uint16(b[:])) - 2
		if n < 0 {
			return tooMuch
		}
		if m == 0xc0 || m == 0xc1 || m == 0xc2 {
			frame := make([]byte, n)
			if _, err := io.ReadFull(r, frame); err != nil {
				return tooMuch
			}
			return d.frameMemory(frame, px, m == 0xc2, jfif, r)
		}
		if m == 0xe0 {
			p, _ := r.Peek(4)
			jfif = jfif || string(p) == "JFIF"
		}
		if !skip(n) {
			return tooMuch
		}
	}
}

// frameMemory is for a JPEG with this frame header. rest is what follows it.
func (d *imageData) frameMemory(frame []byte, px int64, progressive, jfif bool, rest *bufio.Reader) int64 {
	if len(frame) < 6 || len(frame) < 6+3*int(frame[5]) {
		return tooMuch
	}
	height, width := int64(binary.BigEndian.Uint16(frame[1:])), int64(binary.BigEndian.Uint16(frame[3:]))
	n := int(frame[5])
	if n != 1 && n != 3 && n != 4 {
		return tooMuch
	}
	type comp struct{ h, v int64 }
	comps := make([]comp, n)
	maxH, maxV, sum := int64(1), int64(1), int64(0)
	ids := ""
	for i := range comps {
		p := frame[6+3*i:]
		comps[i] = comp{int64(p[1] >> 4), int64(p[1] & 15)}
		if n == 1 {
			comps[i] = comp{1, 1} // one component is not subsampled
		}
		ids += string(rune(p[0]))
		maxH, maxV = max(maxH, comps[i].h), max(maxV, comps[i].v)
		sum += comps[i].h * comps[i].v
	}
	units := ((width + 8*maxH - 1) / (8 * maxH)) * ((height + 8*maxV - 1) / (8 * maxV))
	blocks := units * sum
	// Every block takes a bit at the very least. With less than that the data
	// is cut off, and the decoder would find out only after allocating.
	if blocks/8 > d.encoded() {
		return tooMuch
	}
	total := blocks * 64
	if n >= 3 {
		usual := comps[0] == comp{maxH, maxV} && comps[1] == comps[2] && comps[1].h > 0 && comps[1].v > 0
		if usual {
			switch (maxH/comps[1].h)<<4 | maxV/comps[1].v {
			case 0x11, 0x12, 0x21, 0x22, 0x41, 0x42:
			default:
				usual = false
			}
		}
		if !usual { // the decoder keeps every component at full size then
			total = units * 64 * (3*maxH*maxV + sum)
		}
	}
	if progressive { // the coefficients, four bytes each
		total += blocks * 256
	}
	// CMYK and RGB are converted. RGB is told by the names of the components
	// or by an Adobe segment, which may come anywhere.
	if n == 4 || n == 3 && !jfif && (ids == "RGB" || hasAdobe(rest) || hasAdobe(bufio.NewReader(d.reader()))) {
		total += px * 4
	}
	return total
}

// hasAdobe looks for the marker of an APP14 segment. In picture data a 0xff is
// followed by other bytes.
func hasAdobe(r *bufio.Reader) bool {
	for {
		_, err := r.ReadSlice(0xff)
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			return false
		}
		if p, _ := r.Peek(1); len(p) == 1 && p[0] == 0xee {
			return true
		}
	}
}

// scaled returns src at the given size. The result is that of draw.BiLinear in
// golang.org/x/image, but that one takes 32 bytes for every column of the
// result times every row of the source: more than the picture itself. This
// goes row by row.
func scaled(src image.Image, size image.Point) *image.RGBA {
	b := src.Bounds()
	cols, rows := weights(size.X, b.Dx()), weights(size.Y, b.Dy())
	dst := image.NewRGBA(image.Rectangle{Max: size})
	row := image.NewRGBA64(image.Rect(0, 0, b.Dx(), 1))
	line := make([]float64, 4*size.X)
	sums := make([][]float64, size.Y) // of the rows being added up
	var free [][]float64
	first := 0
	for y := range b.Dy() {
		draw.Draw(row, row.Rect, src, image.Pt(b.Min.X, b.Min.Y+y), draw.Src)
		for x, c := range cols {
			var s [4]float64
			for i, w := range c.w {
				p := row.Pix[8*(c.from+i):][:8:8]
				s[0] += w * float64(uint(p[0])<<8|uint(p[1]))
				s[1] += w * float64(uint(p[2])<<8|uint(p[3]))
				s[2] += w * float64(uint(p[4])<<8|uint(p[5]))
				s[3] += w * float64(uint(p[6])<<8|uint(p[7]))
			}
			copy(line[4*x:], s[:])
		}
		for t := first; t < size.Y && rows[t].from <= y; t++ {
			c := rows[t]
			if i := y - c.from; i < len(c.w) {
				if sums[t] == nil {
					if n := len(free); n > 0 {
						sums[t], free = free[n-1], free[:n-1]
						clear(sums[t])
					} else {
						sums[t] = make([]float64, len(line))
					}
				}
				for k, v := range line {
					sums[t][k] += c.w[i] * v
				}
				if i < len(c.w)-1 {
					continue
				}
				out := dst.Pix[t*dst.Stride:]
				for k := 0; k < len(line); k += 4 {
					a := min(sums[t][k+3], 0xffff)
					for j := range 3 {
						out[k+j] = uint8(uint32(min(sums[t][k+j], a)+.5) >> 8)
					}
					out[k+3] = uint8(uint32(a+.5) >> 8)
				}
				free, sums[t] = append(free, sums[t]), nil
			}
			if t == first {
				first++
			}
		}
	}
	return dst
}

// weight is what one column or row of the result takes from the source.
type weight struct {
	from int
	w    []float64
}

func weights(dst, src int) []weight {
	scale := float64(src) / float64(dst)
	reach := max(1, scale)
	out := make([]weight, dst)
	for i := range out {
		center := (float64(i)+.5)*scale - .5
		total := 0.
		c := &out[i]
		for k := max(0, int(math.Floor(center-reach))); k < min(src, int(math.Ceil(center+reach))); k++ {
			w := 1 - math.Abs(center-float64(k))/reach
			if w <= 0 {
				continue
			}
			if c.w == nil {
				c.from = k
				c.w = make([]float64, 0, int(2*reach)+2)
			}
			c.w = append(c.w, w)
			total += w
		}
		for k := range c.w {
			c.w[k] /= total
		}
	}
	return out
}
