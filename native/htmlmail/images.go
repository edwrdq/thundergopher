package htmlmail

import (
	"bytes"
	"encoding/base64"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"strings"
	"sync"

	"gioui.org/op/paint"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	// maxPixels and maxSide bound a picture before it is decoded.
	maxPixels = 8 << 20
	maxSide   = 8192
	// imageBudget is the most decoded pictures may take together, and
	// imageMax what one may.
	imageBudget = 16 << 20
	imageMax    = 6 << 20
)

// imageData is a picture in the message, still encoded. w is 0 for one that is
// refused or unreadable.
type imageData struct {
	b64  string
	raw  []byte // instead of b64, for one that was fetched
	w, h int
	// remote is the address of a picture that is not in the message.
	remote string
}

func newImageData(uri string) imageData {
	_, b64, ok := strings.Cut(uri, ";base64,")
	if !ok {
		return imageData{}
	}
	return imageData{b64: strings.Clone(b64)}.checked()
}

// checked fills in the size, or returns nothing for a picture that is refused.
func (d imageData) checked() imageData {
	c, ok := readConfig(d.reader())
	if !ok || c.Width <= 0 || c.Height <= 0 || c.Width > maxSide || c.Height > maxSide || c.Width*c.Height > maxPixels {
		return imageData{}
	}
	d.w, d.h = c.Width, c.Height
	return d
}

func (d *imageData) reader() io.Reader {
	if d.raw != nil {
		return bytes.NewReader(d.raw)
	}
	return base64.NewDecoder(base64.RawStdEncoding, strings.NewReader(strings.TrimRight(d.b64, "=")))
}

// Picture is a fetched picture whose header was read and accepted.
type Picture struct{ data imageData }

// NewPicture checks the bytes of a picture. It can be called from any
// goroutine. The bytes must not change afterwards.
func NewPicture(raw []byte) (*Picture, bool) {
	d := imageData{raw: raw}.checked()
	return &Picture{d}, d.w > 0
}

// SetPicture gives the page the picture it has at address. It shows with the
// next Layout. Call it where Layout is called.
func (p *Page) SetPicture(address string, pic *Picture) {
	for i := range p.images {
		if d := &p.images[i]; d.remote == address && d.w == 0 {
			d.raw, d.w, d.h = pic.data.raw, pic.data.w, pic.data.h
		}
	}
}

// readConfig and decode do not let a fault in a decoder end the program.
func readConfig(r io.Reader) (c image.Config, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	c, _, err := image.DecodeConfig(r)
	return c, err == nil
}

func (d *imageData) decode(size image.Point) (out *image.RGBA) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	src, _, err := image.Decode(d.reader())
	// The size was checked on the header; check what came of it too.
	if err != nil || src.Bounds().Dx() > d.w || src.Bounds().Dy() > d.h || src.Bounds().Empty() {
		return nil
	}
	dst := image.NewRGBA(image.Rectangle{Max: size})
	draw.BiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	linearAlpha(dst)
	return dst
}

// linearAlpha premultiplies translucent pixels in linear light, which is how
// Gio blends them. Without it the soft edges of a picture come out dark.
func linearAlpha(m *image.RGBA) {
	for i := 0; i < len(m.Pix); i += 4 {
		p := m.Pix[i : i+4 : i+4]
		a := float64(p[3]) / 255
		if p[3] == 0 || p[3] == 255 {
			continue
		}
		for c := range 3 {
			v := min(1, float64(p[c])/255/a)
			p[c] = uint8(255*math.Pow(a*math.Pow(v, 2.2), 1/2.2) + .5)
		}
	}
}

// Images holds the decoded pictures of one page: those near the screen, at the
// size they are shown. They are decoded one at a time on a goroutine.
type Images struct {
	page *Page
	wake func()

	mu     sync.Mutex
	pics   map[int32]*picture
	total  int
	frame  uint64
	busy   chan struct{} // closed when the picture being decoded is done
	fresh  bool          // one was finished after the last frame began
	closed bool
}

type picture struct {
	op    paint.ImageOp
	size  image.Point
	bytes int
	used  uint64
	ready bool
	bad   bool
}

// NewImages returns the pictures of p. wake is called, from another goroutine,
// when one is ready to be drawn.
func NewImages(p *Page, wake func()) *Images {
	return &Images{page: p, wake: wake, pics: map[int32]*picture{}}
}

// Close drops the pictures.
func (im *Images) Close() {
	im.mu.Lock()
	im.closed, im.pics, im.total = true, nil, 0
	im.mu.Unlock()
}

// Wait waits for the picture being decoded and reports whether the page should
// be painted again to show one. For renders without a window.
func (im *Images) Wait() bool {
	im.mu.Lock()
	done, fresh := im.busy, im.fresh
	im.mu.Unlock()
	if done != nil {
		<-done
	}
	return done != nil || fresh
}

// Busy reports whether a picture is being decoded or waits to be painted.
func (im *Images) Busy() bool {
	im.mu.Lock()
	defer im.mu.Unlock()
	return im.busy != nil || im.fresh
}

// Bytes is the memory of the decoded pictures.
func (im *Images) Bytes() int {
	im.mu.Lock()
	defer im.mu.Unlock()
	return im.total
}

func (im *Images) begin() {
	im.mu.Lock()
	im.frame++
	im.fresh = false
	im.mu.Unlock()
}

// bounded shrinks size until the picture takes no more than imageMax, and
// never beyond its own size.
func (d *imageData) bounded(size image.Point) image.Point {
	size.X, size.Y = max(1, min(size.X, d.w)), max(1, min(size.Y, d.h))
	for size.X*size.Y*4 > imageMax {
		size.X, size.Y = max(1, size.X*3/4), max(1, size.Y*3/4)
	}
	return size
}

// get returns picture i for size, starting to decode it if need be.
func (im *Images) get(i int32, size image.Point) (paint.ImageOp, bool) {
	im.mu.Lock()
	defer im.mu.Unlock()
	if im.closed {
		return paint.ImageOp{}, false
	}
	data := im.page.images[i-1] // a copy: SetPicture may change it meanwhile
	size = data.bounded(size)
	p := im.pics[i]
	if p != nil && (p.bad || p.size == size) {
		p.used = im.frame
		return p.op, p.ready
	}
	if im.busy == nil && im.makeRoom(size.X*size.Y*4, i) {
		done := make(chan struct{})
		im.busy = done
		frame := im.frame
		go func() {
			img := data.decode(size)
			im.mu.Lock()
			im.busy, im.fresh = nil, true
			if !im.closed {
				if old := im.pics[i]; old != nil {
					im.total -= old.bytes
				}
				n := &picture{size: size, used: frame, bad: img == nil}
				if img != nil {
					n.op, n.ready, n.bytes = paint.NewImageOp(img), true, len(img.Pix)
				}
				im.pics[i] = n
				im.total += n.bytes
			}
			im.mu.Unlock()
			close(done)
			im.wake()
		}()
	}
	if p != nil { // the old size will do until then
		p.used = im.frame
		return p.op, p.ready
	}
	return paint.ImageOp{}, false
}

// makeRoom drops pictures that are off screen, longest unused first, until n
// more bytes fit the budget. It reports false when what is on screen fills it.
func (im *Images) makeRoom(n int, except int32) bool {
	for im.total+n > imageBudget {
		var old int32
		for i, p := range im.pics {
			if i != except && p.bytes > 0 && p.used+1 < im.frame && (old == 0 || p.used < im.pics[old].used) {
				old = i
			}
		}
		if old == 0 {
			return false
		}
		im.total -= im.pics[old].bytes
		delete(im.pics, old)
	}
	return true
}
