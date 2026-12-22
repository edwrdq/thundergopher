// SPDX-License-Identifier: Unlicense OR MIT

package gpu

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"

	"gioui.org/internal/f32"
	"gioui.org/internal/f32color"
	"gioui.org/internal/ops"
	"gioui.org/internal/scene"
	"gioui.org/internal/stroke"
	"gioui.org/layout"
	"gioui.org/op"
	"golang.org/x/image/vector"
)

// Soft is a CPU renderer for Gio operations. It needs no GPU context and
// loads no driver.
//
// A frame takes three calls. Load decodes the operations. Damage compares them
// with what a pixel buffer already holds and returns the parts that differ.
// Draw paints those parts. Render does all three for a buffer with unknown
// content.
//
// Damage works on tiles. Every tile has a hash of the ordered list of
// operations that touch it, and a SoftTarget remembers the hashes of one
// buffer. A tile whose hash is unchanged already has the right pixels, however
// many frames ago the buffer was drawn, so buffer age needs no other tracking.
//
// Drawing goes through horizontal bands one tile high. Coverage masks are
// always computed for the same area, no matter which part of it is painted, so
// a partial redraw gives exactly the pixels of a full one.
type Soft struct {
	// BGR stores pixels as B, G, R, A instead of R, G, B, A.
	BGR bool

	size  image.Point
	clear color.NRGBA

	reader ops.Reader
	geom   drawOps // only for boundsForTransformedRect
	trans  []f32.Affine2D
	states []f32.Affine2D
	clips  []softClip
	items  []softItem
	open   []int // indices of open groups in items
	groups uint64

	tilesX, tilesY int
	tiles          []uint64

	gen       uint32
	paths     map[uint64]*softPath
	images    map[softImageKey]*softImage
	imageID   uint64
	maskBytes int

	z       vector.Rasterizer
	quads   []stroke.QuadSegment
	scratch []byte // an uncached small mask
	row     []byte
	bands   [softBands]softBand
	bandUse uint64
	layers  []softSurface // by group depth
	masks   []softMask
	blend   softBlend
	cols    []softCol // of the image being drawn
}

// SoftTarget records what a pixel buffer holds. The zero value is a buffer
// with unknown content.
type SoftTarget struct {
	size  image.Point
	tiles []uint64
}

const (
	softTileW = 64
	softTileH = 32

	// Paths covering at most this many pixels get a mask of their own, kept
	// while they stay on screen. Larger ones are rasterized band by band.
	softSmallPath = 1 << 16
	// softMaskBudget bounds the kept masks.
	softMaskBudget = 4 << 20
	// softBands is the number of large path bands kept while drawing.
	softBands = 8
	// softFlatness is how far a line may be from the curve it replaces.
	softFlatness = 0.01
	// softStates bounds the saved states of a frame.
	softStates = 1 << 20
	// softCoordMax bounds path coordinates, in pixels.
	softCoordMax = 1 << 20
)

type softKind uint8

const (
	softPaint softKind = iota
	softPush           // begin an opacity group
	softPop            // end an opacity group
)

type softItem struct {
	kind softKind
	// opaque is set for an opaque color without a path clip or group.
	opaque bool
	clip   int // index of the innermost path clip, or -1
	box    image.Rectangle
	mat    material
	img    *softImage
	// peer is the index of the matching softPop or softPush.
	peer int
}

type softShape uint8

const (
	softRect softShape = iota // pixel aligned rectangle, no mask
	softOutline
	softStroke
	softQuad // transformed rectangle
)

type softClip struct {
	parent    int
	pathClip  int // this clip or the nearest parent with a mask, or -1
	shape     softShape
	intersect f32.Rectangle // on screen, with all parents applied

	path   *softPath
	data   []byte
	hash   uint64 // of the path, with its transform
	width  float32
	rect   f32.Rectangle
	t      f32.Affine2D
	off    image.Point
	parMsk int // the next pathClip outwards, or -1
}

// softPath is the geometry shared by all uses of a path with the same
// commands and transform, up to a whole pixel offset.
type softPath struct {
	bounds f32.Rectangle
	gen    uint32
	small  bool
	mask   []byte          // nil until needed
	rect   image.Rectangle // area of mask, before the offset
}

type softBand struct {
	path *softPath
	off  image.Point
	row  int
	used uint64
	mask softMask
}

// softMask is coverage for an area of the screen.
type softMask struct {
	rect image.Rectangle
	pix  []byte
	// solid has the fully covered range of every row, if known.
	solid [][2]int32
}

type softImageKey struct {
	handle any
	filter byte
}

type softImage struct {
	id   uint64
	gen  uint32
	src  *image.RGBA
	mips []*image.RGBA // level 1 and up
}

type softSurface struct {
	pix    []byte
	stride int
	org    image.Point
}

func (s *softSurface) at(x, y int) []byte {
	return s.pix[(y-s.org.Y)*s.stride+(x-s.org.X)*4:]
}

var (
	// softLin maps sRGB to 16 bit linear.
	softLin [256]uint32
	// softSRGB maps the upper 14 bits of 16 bit linear to sRGB.
	softSRGB [1 << 14]uint8

	errSoftOps = errors.New("gpu: malformed operations")
)

func init() {
	for i := range softLin {
		c := float64(i) / 255
		if c <= .04045 {
			c /= 12.92
		} else {
			c = math.Pow((c+.055)/1.055, 2.4)
		}
		softLin[i] = uint32(c*65535 + .5)
	}
	for i := range softSRGB {
		c := (float64(i) + .5) * 4 / 65536
		if c <= .0031308 {
			c *= 12.92
		} else {
			c = 1.055*math.Pow(c, 1/2.4) - .055
		}
		softSRGB[i] = uint8(c*255 + .5)
	}
}

// Render draws all of root to dst, whose origin must be (0, 0).
func (s *Soft) Render(root *op.Ops, dst *image.RGBA, clear color.NRGBA) error {
	err := s.Load(root, dst.Rect.Size(), clear)
	s.Draw(dst, s.Damage(new(SoftTarget)))
	return err
}

// Load decodes a frame. On an error the operations before the malformed one
// are still drawn.
func (s *Soft) Load(root *op.Ops, size image.Point, clear color.NRGBA) (err error) {
	s.gen++
	s.size, s.clear = size, clear
	if s.paths == nil {
		s.paths = make(map[uint64]*softPath)
		s.images = make(map[softImageKey]*softImage)
	}
	s.trans, s.states = s.trans[:0], s.states[:0]
	clearSlice(&s.clips)
	clearSlice(&s.items)
	s.open, s.groups = s.open[:0], 0
	s.tilesX = (size.X + softTileW - 1) / softTileW
	s.tilesY = (size.Y + softTileH - 1) / softTileH
	if n := s.tilesX * s.tilesY; cap(s.tiles) < n {
		s.tiles = make([]uint64, n)
	} else {
		s.tiles = s.tiles[:n]
	}
	h := softMix(softMix(1, uint64(clear.R)|uint64(clear.G)<<8|uint64(clear.B)<<16|uint64(clear.A)<<24), 0)
	for i := range s.tiles {
		s.tiles[i] = h
	}
	if root != nil && size.X > 0 && size.Y > 0 {
		err = s.collect(&root.Internal)
	}
	// Close groups that malformed operations left open.
	for len(s.open) > 0 {
		s.popGroup()
	}
	s.evict()
	return err
}

// clearSlice empties s without keeping references alive.
func clearSlice[T any](s *[]T) {
	clear(*s)
	*s = (*s)[:0]
}

// evict drops everything the current frame does not use.
func (s *Soft) evict() {
	for k, p := range s.paths {
		if p.gen != s.gen {
			s.maskBytes -= len(p.mask)
			delete(s.paths, k)
		}
	}
	for k, m := range s.images {
		if m.gen != s.gen {
			delete(s.images, k)
		}
	}
}

// Damage returns the parts of the loaded frame that differ from the content of
// t, and marks t as holding the frame.
func (s *Soft) Damage(t *SoftTarget) []image.Rectangle {
	all := t.size != s.size || len(t.tiles) != len(s.tiles)
	if all {
		t.size = s.size
		t.tiles = make([]uint64, len(s.tiles))
	}
	var rects []image.Rectangle
	view := image.Rectangle{Max: s.size}
	prev := 0 // start of the rectangles of the row above
	for y := range s.tilesY {
		start := len(rects)
		row, old := s.tiles[y*s.tilesX:][:s.tilesX], t.tiles[y*s.tilesX:][:s.tilesX]
		for x := 0; x < s.tilesX; x++ {
			x0 := x
			for x < s.tilesX && (all || row[x] != old[x]) {
				x++
			}
			if x == x0 {
				continue
			}
			r := image.Rect(x0*softTileW, y*softTileH, x*softTileW, (y+1)*softTileH).Intersect(view)
			rects = append(rects, r)
		}
		// Merge with an equal row above.
		if n := len(rects) - start; n > 0 && n == start-prev {
			same := true
			for i := range n {
				a, b := rects[prev+i], rects[start+i]
				same = same && a.Min.X == b.Min.X && a.Max.X == b.Max.X && a.Max.Y == b.Min.Y
			}
			if same {
				for i := range n {
					rects[prev+i].Max.Y = rects[start+i].Max.Y
				}
				rects = rects[:start]
				continue
			}
		}
		prev = start
	}
	copy(t.tiles, s.tiles)
	return rects
}

// Draw paints the areas of the loaded frame. The areas must come from Damage.
func (s *Soft) Draw(dst *image.RGBA, areas []image.Rectangle) {
	d := softSurface{pix: dst.Pix, stride: dst.Stride}
	view := image.Rectangle{Max: s.size}.Intersect(dst.Rect)
	for _, a := range areas {
		a = a.Intersect(view)
		for y := a.Min.Y; y < a.Max.Y; {
			next := min(a.Max.Y, (y/softTileH+1)*softTileH)
			s.drawBand(&d, image.Rect(a.Min.X, y, a.Max.X, next))
			y = next
		}
	}
	// The masks of large paths are cheap to make again.
	for i := range s.bands {
		s.bands[i].path = nil
	}
}

func softMix(h, v uint64) uint64 {
	h = (h ^ v) * 0x9e3779b97f4a7c15
	return h ^ h>>29
}

func softMixF(h uint64, v ...float32) uint64 {
	for _, f := range v {
		h = softMix(h, uint64(math.Float32bits(f)))
	}
	return h
}

func softMixT(h uint64, t f32.Affine2D) uint64 {
	a, b, c, d, e, f := t.Elems()
	return softMixF(h, a, b, c, d, e, f)
}

func (s *Soft) collect(root *ops.Ops) (err error) {
	// The reader trusts its input.
	defer func() {
		if e := recover(); e != nil {
			err = fmt.Errorf("%w: %v", errSoftOps, e)
		}
	}()
	s.reader.Reset(root)
	view := f32.Rectangle{Max: layout.FPt(s.size)}
	black := color.NRGBA{A: 0xff}
	st := drawState{t: f32.AffineId(), color: black}
	clip := -1
	var aux []byte
	var auxHash uint64
	var width float32
	for {
		e, ok := s.reader.Decode()
		if !ok {
			return nil
		}
		switch ops.OpType(e.Data[0]) {
		case ops.TypeTransform:
			t, push := ops.DecodeTransform(e.Data)
			if push {
				s.trans = append(s.trans, st.t)
			}
			st.t = st.t.Mul(t)
		case ops.TypePopTransform:
			n := len(s.trans) - 1
			if n < 0 {
				return errSoftOps
			}
			st.t, s.trans = s.trans[n], s.trans[:n]
		case ops.TypePushOpacity:
			s.pushGroup(ops.DecodeOpacity(e.Data))
		case ops.TypePopOpacity:
			if len(s.open) == 0 {
				return errSoftOps
			}
			s.popGroup()
		case ops.TypeStroke:
			width = decodeStrokeOp(e.Data)
		case ops.TypePath:
			// clip.Path has hashed the commands already.
			auxHash = binary.LittleEndian.Uint64(e.Data[1:])
			e, ok = s.reader.Decode()
			if !ok || ops.OpType(e.Data[0]) != ops.TypeAux {
				return errSoftOps
			}
			aux = e.Data[ops.TypeAuxLen:]
		case ops.TypeClip:
			var o ops.ClipOp
			o.Decode(e.Data)
			clip = s.addClip(clip, st.t, o, aux, auxHash, width)
			aux, width = nil, 0
		case ops.TypePopClip:
			if clip < 0 {
				return errSoftOps
			}
			clip = s.clips[clip].parent
		case ops.TypeColor:
			st.matType, st.color = materialColor, decodeColorOp(e.Data)
		case ops.TypeLinearGradient:
			g := decodeLinearGradientOp(e.Data)
			st.matType = materialLinearGradient
			st.stop1, st.stop2, st.color1, st.color2 = g.stop1, g.stop2, g.color1, g.color2
		case ops.TypeImage:
			st.matType, st.image = materialTexture, decodeImageOp(e.Data, e.Refs)
		case ops.TypePaint:
			s.addPaint(&st, clip, view)
		case ops.TypeSave:
			id := ops.DecodeSave(e.Data)
			if id > softStates {
				return errSoftOps
			}
			for len(s.states) <= id {
				s.states = append(s.states, f32.AffineId())
			}
			s.states[id] = st.t
		case ops.TypeLoad:
			id := ops.DecodeLoad(e.Data)
			if id >= len(s.states) {
				return errSoftOps
			}
			st = drawState{t: s.states[id], color: black}
			clip = -1
		}
	}
}

func (s *Soft) pushGroup(opacity float32) {
	if !(opacity > 0) {
		opacity = 0
	}
	s.groups++
	s.open = append(s.open, len(s.items))
	it := softItem{kind: softPush}
	it.mat.opacity = min(opacity, 1)
	s.items = append(s.items, it)
}

func (s *Soft) popGroup() {
	n := len(s.open) - 1
	i := s.open[n]
	s.open = s.open[:n]
	if len(s.items) == i+1 {
		s.items = s.items[:i] // empty
		return
	}
	push := &s.items[i]
	push.peer = len(s.items)
	if n > 0 {
		up := &s.items[s.open[n-1]]
		up.box = up.box.Union(push.box)
	}
	pop := *push
	pop.kind, pop.peer = softPop, i
	s.items = append(s.items, pop)
}

func (s *Soft) addClip(parent int, t f32.Affine2D, o ops.ClipOp, aux []byte, auxHash uint64, width float32) int {
	trans, off := transformOffset(t)
	c := softClip{parent: parent, pathClip: -1, parMsk: -1, t: trans}
	if len(aux) > 0 {
		c.data, c.hash = aux, auxHash
		switch {
		case width > 0:
			c.shape, c.width = softStroke, width
		case o.Outline:
			c.shape = softOutline
		default:
			// Neither filled nor stroked: covers nothing.
			c.shape, c.data = softOutline, nil
		}
	} else {
		c.rect = f32.FRect(o.Bounds)
		if trans != f32.AffineId() {
			c.shape = softQuad
		}
	}
	return s.pushClip(c, off)
}

// pushClip completes c, whose path is offset by off, and returns its index.
func (s *Soft) pushClip(c softClip, off f32.Point) int {
	bounds := c.rect
	if c.shape != softRect {
		h := softMixF(softMixT(softMix(2, uint64(c.shape)), c.t), c.width)
		if c.shape == softQuad {
			h = softMixF(h, c.rect.Min.X, c.rect.Min.Y, c.rect.Max.X, c.rect.Max.Y)
		} else {
			h = softMix(softMix(h, uint64(len(c.data))), c.hash)
		}
		c.hash = h
		p, ok := s.paths[h]
		if !ok {
			p = s.newPath(&c)
			s.paths[h] = p
		}
		p.gen = s.gen
		c.path = p
		bounds = p.bounds
	}
	c.off = image.Pt(softInt(off.X), softInt(off.Y))
	c.intersect = bounds.Add(off)
	if c.parent >= 0 {
		up := &s.clips[c.parent]
		c.intersect = up.intersect.Intersect(c.intersect)
		c.pathClip = up.pathClip
	}
	n := len(s.clips)
	if c.path != nil {
		c.parMsk, c.pathClip = c.pathClip, n
	}
	s.clips = append(s.clips, c)
	return n
}

// softInt converts to int, with a defined result for every input.
func softInt(v float32) int {
	if !(v > -(1 << 30)) {
		return -(1 << 30)
	}
	return int(min(v, 1<<30))
}

func (s *Soft) newPath(c *softClip) *softPath {
	s.flatten(c)
	p := &softPath{bounds: quadBounds(s.quads)}
	b := p.bounds
	if b.Empty() {
		return p
	}
	p.rect = image.Rect(
		int(math.Floor(float64(b.Min.X))), int(math.Floor(float64(b.Min.Y))),
		int(math.Ceil(float64(b.Max.X))), int(math.Ceil(float64(b.Max.Y))),
	)
	p.small = p.rect.Dx()*p.rect.Dy() <= softSmallPath
	return p
}

// flatten decodes the path of c to s.quads, transformed.
func (s *Soft) flatten(c *softClip) {
	s.quads = s.quads[:0]
	add := func(q stroke.QuadSegment) {
		q = q.Transform(c.t)
		s.quads = append(s.quads, stroke.QuadSegment{
			From: softPoint(q.From), Ctrl: softPoint(q.Ctrl), To: softPoint(q.To),
		})
	}
	line := func(a, b f32.Point) {
		add(stroke.QuadSegment{From: a, Ctrl: a.Add(b).Mul(.5), To: b})
	}
	switch c.shape {
	case softQuad:
		r := c.rect
		ne, sw := f32.Pt(r.Max.X, r.Min.Y), f32.Pt(r.Min.X, r.Max.Y)
		line(r.Min, ne)
		line(ne, r.Max)
		line(r.Max, sw)
		line(sw, r.Min)
	case softStroke:
		// Whole commands only.
		data := c.data[:len(c.data)/(scene.CommandSize+4)*(scene.CommandSize+4)]
		for _, q := range stroke.StrokePathCommands(stroke.StrokeStyle{Width: c.width}, data) {
			add(q.Quad)
		}
	case softOutline:
		for d := c.data; len(d) >= scene.CommandSize+4; d = d[scene.CommandSize+4:] {
			switch cmd := ops.DecodeCommand(d[4:]); cmd.Op() {
			case scene.OpLine:
				line(scene.DecodeLine(cmd))
			case scene.OpGap:
				line(scene.DecodeGap(cmd))
			case scene.OpQuad:
				from, ctrl, to := scene.DecodeQuad(cmd)
				add(stroke.QuadSegment{From: from, Ctrl: ctrl, To: to})
			case scene.OpCubic:
				from, c0, c1, to := scene.DecodeCubic(cmd)
				s.geom.qs.scratch = stroke.SplitCubic(from, c0, c1, to, s.geom.qs.scratch[:0])
				for _, q := range s.geom.qs.scratch {
					add(q)
				}
			default:
				panic("unsupported scene command")
			}
		}
	}
}

func softPoint(p f32.Point) f32.Point {
	lim := func(v float32) float32 {
		if !(v > -softCoordMax) {
			return -softCoordMax
		}
		return min(v, softCoordMax)
	}
	return f32.Pt(lim(p.X), lim(p.Y))
}

// quadBounds is the tight bounds of quads, or an empty rectangle.
func quadBounds(quads []stroke.QuadSegment) f32.Rectangle {
	if len(quads) == 0 {
		return f32.Rectangle{}
	}
	inf := float32(math.Inf(+1))
	b := f32.Rectangle{Min: f32.Pt(inf, inf), Max: f32.Pt(-inf, -inf)}
	extreme := func(from, ctrl, to float32) (float32, float32) {
		lo, hi := min(from, to), max(from, to)
		if ctrl < lo || ctrl > hi {
			t := (from - ctrl) / (from - 2*ctrl + to)
			v := (1-t)*(1-t)*from + 2*(1-t)*t*ctrl + t*t*to
			lo, hi = min(lo, v), max(hi, v)
		}
		return lo, hi
	}
	for _, q := range quads {
		x0, x1 := extreme(q.From.X, q.Ctrl.X, q.To.X)
		y0, y1 := extreme(q.From.Y, q.Ctrl.Y, q.To.Y)
		b.Min.X, b.Max.X = min(b.Min.X, x0), max(b.Max.X, x1)
		b.Min.Y, b.Max.Y = min(b.Min.Y, y0), max(b.Max.Y, y1)
	}
	return b
}

func (s *Soft) addPaint(st *drawState, clip int, view f32.Rectangle) {
	t, off := transformOffset(st.t)
	inf := float32(1e6)
	dst := f32.Rect(-inf, -inf, inf, inf)
	tex := st.matType == materialTexture
	if tex {
		if st.image.src == nil || st.image.src.Rect.Empty() {
			return
		}
		dst = f32.Rectangle{Max: layout.FPt(st.image.src.Rect.Size())}
	}
	s.geom.vertCache = s.geom.vertCache[:0]
	aux, bnd, partial := s.geom.boundsForTransformedRect(dst, t)
	cl := view.Intersect(bnd.Add(off))
	if clip >= 0 {
		cl = s.clips[clip].intersect.Intersect(cl)
	}
	// Written so that NaNs are skipped too.
	if !(cl.Min.X < cl.Max.X && cl.Min.Y < cl.Max.Y) {
		return
	}
	box := cl.Round().Intersect(image.Rectangle{Max: s.size})
	if box.Empty() {
		return
	}
	it := softItem{clip: -1, box: box}
	it.mat = st.materialFor(bnd, off, partial, box)
	if clip >= 0 {
		it.clip = s.clips[clip].pathClip
	}
	if tex && aux != nil {
		// The edges of a transformed image are antialiased.
		it.clip = s.pushClip(softClip{parent: clip, pathClip: -1, parMsk: -1, shape: softQuad, rect: dst, t: t}, off)
	}
	it.opaque = it.clip < 0 && len(s.open) == 0 && it.mat.opaque && it.mat.material == materialColor

	// The hash has everything that decides the pixels of the item.
	h := softMix(softMix(3, uint64(it.mat.material)), uint64(box.Min.X)|uint64(box.Min.Y)<<32)
	h = softMix(h, uint64(box.Max.X)|uint64(box.Max.Y)<<32)
	switch it.mat.material {
	case materialColor:
		c := st.color
		h = softMix(h, uint64(c.R)|uint64(c.G)<<8|uint64(c.B)<<16|uint64(c.A)<<24)
	case materialLinearGradient:
		for _, c := range [...]color.NRGBA{st.color1, st.color2} {
			h = softMix(h, uint64(c.R)|uint64(c.G)<<8|uint64(c.B)<<16|uint64(c.A)<<24)
		}
		h = softMixT(h, it.mat.uvTrans)
	case materialTexture:
		key := softImageKey{st.image.handle, st.image.filter}
		img, ok := s.images[key]
		if !ok {
			s.imageID++
			img = &softImage{id: s.imageID, src: st.image.src}
			s.images[key] = img
		}
		img.gen = s.gen
		it.img = img
		it.mat.data = imageOpData{filter: st.image.filter}
		h = softMixT(softMix(h, img.id), it.mat.uvTrans)
	}
	for i := it.clip; i >= 0; i = s.clips[i].parMsk {
		c := &s.clips[i]
		h = softMix(h, uint64(uint32(c.off.X))|uint64(uint32(c.off.Y))<<32)
		h = softMix(h, c.hash)
	}
	if n := len(s.open); n > 0 {
		h = softMix(h, s.groups)
		for _, g := range s.open {
			h = softMixF(h, s.items[g].mat.opacity)
		}
		g := &s.items[s.open[n-1]]
		g.box = g.box.Union(box)
	}
	s.items = append(s.items, it)

	view2 := image.Rectangle{Max: s.size}
	for y := box.Min.Y / softTileH; y <= (box.Max.Y-1)/softTileH; y++ {
		for x := box.Min.X / softTileW; x <= (box.Max.X-1)/softTileW; x++ {
			tile := &s.tiles[y*s.tilesX+x]
			if it.opaque && image.Rect(x*softTileW, y*softTileH, (x+1)*softTileW, (y+1)*softTileH).Intersect(view2).In(box) {
				// Nothing below shows.
				*tile = 4
			}
			*tile = softMix(*tile, h)
		}
	}
}

// drawBand draws r, which lies within one row of tiles.
func (s *Soft) drawBand(dst *softSurface, r image.Rectangle) {
	start := -1
	for i := len(s.items) - 1; i >= 0; i-- {
		if s.items[i].opaque && r.In(s.items[i].box) {
			start = i
			break
		}
	}
	if start < 0 {
		start = 0
		c := s.solid(f32color.LinearFromSRGB(s.clear))
		// Replace, including a transparent clear color.
		fillRect(dst, r, c.srgb())
	}
	cur, depth := dst, 0
	for i := start; i < len(s.items); i++ {
		it := &s.items[i]
		box := it.box.Intersect(r)
		switch it.kind {
		case softPaint:
			if !box.Empty() {
				s.paint(cur, it, box)
			}
		case softPush:
			if box.Empty() || it.mat.opacity == 0 {
				i = it.peer
				continue
			}
			if depth == len(s.layers) {
				s.layers = append(s.layers, softSurface{})
			}
			l := &s.layers[depth]
			depth++
			l.org, l.stride = r.Min, r.Dx()*4
			if n := l.stride * r.Dy(); cap(l.pix) < n {
				l.pix = make([]byte, n)
			} else {
				l.pix = l.pix[:n]
				clear(l.pix)
			}
			cur = l
		case softPop:
			l := cur
			depth--
			cur = dst
			if depth > 0 {
				cur = &s.layers[depth-1]
			}
			op := uint32(it.mat.opacity*65025 + .5)
			for y := box.Min.Y; y < box.Max.Y; y++ {
				src, d := l.at(box.Min.X, y), cur.at(box.Min.X, y)
				for x := 0; x < box.Dx()*4; x += 4 {
					p := src[x : x+4 : x+4]
					if p[3] != 0 {
						over(d[x:x+4:x+4], softLin[p[0]], softLin[p[1]], softLin[p[2]], uint32(p[3])*0x101, op)
					}
				}
			}
		}
	}
}

// softColor is a color with its channels in buffer order.
type softColor struct {
	// c is linear and not premultiplied, a is 8 bit.
	c [3]uint32
	a uint32
}

func (s *Soft) solid(c f32color.RGBA) softColor {
	if s.BGR {
		c.R, c.B = c.B, c.R
	}
	a := c.A
	if a == 0 {
		return softColor{}
	}
	conv := func(v float32) uint32 { return uint32(min(v/a, 1)*65535 + .5) }
	return softColor{c: [3]uint32{conv(c.R), conv(c.G), conv(c.B)}, a: uint32(a*255 + .5)}
}

// srgb is the premultiplied, encoded pixel.
func (c softColor) srgb() [4]byte {
	e := func(v uint32) byte { return softSRGB[v*c.a/255>>2] }
	return [4]byte{e(c.c[0]), e(c.c[1]), e(c.c[2]), byte(c.a)}
}

func fillRect(dst *softSurface, r image.Rectangle, p [4]byte) {
	n := r.Dx() * 4
	first := dst.at(r.Min.X, r.Min.Y)[:n]
	fillRow(first, p)
	for y := r.Min.Y + 1; y < r.Max.Y; y++ {
		copy(dst.at(r.Min.X, y)[:n], first)
	}
}

func fillRow(row []byte, p [4]byte) {
	if len(row) == 0 {
		return
	}
	copy(row, p[:])
	for n := 4; n < len(row); n *= 2 {
		copy(row[n:], row[:n])
	}
}

// over blends a premultiplied linear color, scaled by k/65025, over the pixel p.
func over(p []byte, r, g, b, a, k uint32) {
	_ = p[3]
	scale := func(v uint32) uint32 { return uint32(uint64(v) * uint64(k) / 65025) }
	ia := 65535 - min(scale(a), 65535)
	mix := func(d byte, v uint32) byte {
		return softSRGB[min(scale(v)+(softLin[d]*ia+32767)/65535, 65535)>>2]
	}
	p[0], p[1], p[2] = mix(p[0], r), mix(p[1], g), mix(p[2], b)
	p[3] = byte((scale(a) + uint32(p[3])*0x101*ia/65535 + 128) / 0x101)
}

func (s *Soft) paint(dst *softSurface, it *softItem, box image.Rectangle) {
	s.masks = s.masks[:0]
	for i := it.clip; i >= 0; i = s.clips[i].parMsk {
		m, ok := s.maskFor(&s.clips[i], box, len(s.masks) > 0)
		if !ok {
			return
		}
		s.masks = append(s.masks, m)
	}
	var span func(row, m []byte, y int)
	switch it.mat.material {
	case materialColor:
		c := s.solid(it.mat.color)
		if c.a == 0 {
			return
		}
		if len(s.masks) == 0 && c.a == 255 {
			fillRect(dst, box, c.srgb())
			return
		}
		px := c.srgb()
		span = func(row, m []byte, _ int) { s.blend.color(row, m, &c, px) }
	case materialLinearGradient:
		span = s.gradientSpan(it, box)
	case materialTexture:
		span = s.imageSpan(it, box)
	}
	w := box.Dx()
	for y := box.Min.Y; y < box.Max.Y; y++ {
		span(dst.at(box.Min.X, y)[:w*4], s.maskRow(box.Min.X, w, y), y)
	}
}

// maskRow multiplies the current masks for one row. A nil result is full
// coverage.
func (s *Soft) maskRow(x0, w, y int) []byte {
	var out []byte
	owned := false
	for i := range s.masks {
		m := &s.masks[i]
		if m.solid != nil {
			if sp := m.solid[y-m.rect.Min.Y]; int(sp[0]) <= x0 && x0+w <= int(sp[1]) {
				continue
			}
		}
		row := m.pix[(y-m.rect.Min.Y)*m.rect.Dx()+x0-m.rect.Min.X:][:w]
		if out == nil {
			out = row
			continue
		}
		if !owned {
			owned = true
			s.row = append(s.row[:0], out...)
			out = s.row
		}
		for i, v := range row {
			out[i] = byte((uint32(out[i])*uint32(v) + 127) / 255)
		}
	}
	return out
}

// maskFor returns coverage of c for at least box. keep is set when the scratch
// mask is already in use.
func (s *Soft) maskFor(c *softClip, box image.Rectangle, keep bool) (softMask, bool) {
	p := c.path
	rect := p.rect.Add(c.off)
	if !box.In(rect) {
		return softMask{}, false
	}
	if p.small {
		m := softMask{rect: rect, pix: p.mask}
		if m.pix == nil {
			n := p.rect.Dx() * p.rect.Dy()
			if cached := s.maskBytes+n <= softMaskBudget; cached || keep {
				m.pix = make([]byte, n)
				if cached {
					p.mask = m.pix
					s.maskBytes += n
				}
			} else {
				if cap(s.scratch) < n {
					s.scratch = make([]byte, n)
				}
				m.pix = s.scratch[:n]
			}
			s.raster(c, p.rect, m.pix)
		}
		return m, true
	}

	// One band of a large path.
	row := box.Min.Y / softTileH
	s.bandUse++
	b := &s.bands[0]
	for i := range s.bands {
		e := &s.bands[i]
		if e.path == p && e.off == c.off && e.row == row {
			e.used = s.bandUse
			return e.mask, true
		}
		if e.used < b.used {
			b = e
		}
	}
	area := image.Rect(0, row*softTileH, s.size.X, min(s.size.Y, (row+1)*softTileH))
	area.Min.X, area.Max.X = max(area.Min.X, rect.Min.X), min(area.Max.X, rect.Max.X)
	n := area.Dx() * area.Dy()
	pix := b.mask.pix
	if cap(pix) < n {
		pix = make([]byte, n)
	}
	pix = pix[:n]
	s.raster(c, area.Sub(c.off), pix)
	solid := b.mask.solid[:0]
	for y := range area.Dy() {
		lo, hi := solidRange(pix[y*area.Dx():][:area.Dx()])
		solid = append(solid, [2]int32{int32(area.Min.X + lo), int32(area.Min.X + hi)})
	}
	*b = softBand{path: p, off: c.off, row: row, used: s.bandUse, mask: softMask{rect: area, pix: pix, solid: solid}}
	return b.mask, true
}

// solidRange finds the first run of full coverage.
func solidRange(row []byte) (int, int) {
	lo := 0
	for lo < len(row) && row[lo] != 0xff {
		lo++
	}
	hi := lo
	for hi+8 <= len(row) && binary.LittleEndian.Uint64(row[hi:]) == math.MaxUint64 {
		hi += 8
	}
	for hi < len(row) && row[hi] == 0xff {
		hi++
	}
	return lo, hi
}

// raster computes the coverage of c in area, which excludes the offset of c.
func (s *Soft) raster(c *softClip, area image.Rectangle, pix []byte) {
	s.flatten(c)
	w, h := area.Dx(), area.Dy()
	// The rasterizer uses fixed point numbers up to 512 pixels. They overflow
	// for coordinates far outside the area, so make it use floating point
	// numbers when the path is larger.
	rw := w
	if w <= 512 && h <= 512 {
		b := quadBounds(s.quads)
		if r := f32.FRect(area); b.Min.X < r.Min.X || b.Min.Y < r.Min.Y || b.Max.X > r.Max.X || b.Max.Y > r.Max.Y {
			rw = 513
		}
	}
	s.z.Reset(rw, h)
	s.z.DrawOp = draw.Src
	org := layout.FPt(area.Min)
	bottom := float32(h)
	for _, q := range s.quads {
		a, k, b := q.From.Sub(org), q.Ctrl.Sub(org), q.To.Sub(org)
		if max(a.Y, k.Y, b.Y) <= 0 || min(a.Y, k.Y, b.Y) >= bottom {
			continue
		}
		if k == a.Add(b).Mul(.5) {
			// Cut lines to size; the rasterizer visits every row above.
			if a.Y < -1 || b.Y < -1 {
				a, b = cutTop(a, b)
			}
			s.z.MoveTo(a.X, a.Y)
			s.z.LineTo(b.X, b.Y)
			continue
		}
		// Rasterizer.QuadTo is off by up to 0.15 pixels, which makes round
		// shapes visibly thin. n lines are at most dev/(4n²) off.
		s.z.MoveTo(a.X, a.Y)
		dev := a.Sub(k.Mul(2)).Add(b)
		n := 1 + int(math.Sqrt(math.Hypot(float64(dev.X), float64(dev.Y))/(4*softFlatness)))
		for i := 1; i < n; i++ {
			t := float32(i) / float32(n)
			p := a.Mul((1 - t) * (1 - t)).Add(k.Mul(2 * t * (1 - t))).Add(b.Mul(t * t))
			s.z.LineTo(p.X, p.Y)
		}
		s.z.LineTo(b.X, b.Y)
	}
	if rw == w {
		m := image.Alpha{Pix: pix, Stride: w, Rect: image.Rect(0, 0, w, h)}
		s.z.Draw(&m, m.Rect, image.Opaque, image.Point{})
		return
	}
	if cap(s.scratch) < rw*h {
		s.scratch = make([]byte, rw*h)
	}
	m := image.Alpha{Pix: s.scratch[:rw*h], Stride: rw, Rect: image.Rect(0, 0, rw, h)}
	s.z.Draw(&m, m.Rect, image.Opaque, image.Point{})
	for y := range h {
		copy(pix[y*w:][:w], m.Pix[y*rw:])
	}
}

// cutTop moves the upper end of a line down to y = -1.
func cutTop(a, b f32.Point) (f32.Point, f32.Point) {
	if a.Y < -1 {
		a = f32.Pt(a.X+(b.X-a.X)*(-1-a.Y)/(b.Y-a.Y), -1)
	}
	if b.Y < -1 {
		b = f32.Pt(b.X+(a.X-b.X)*(-1-b.Y)/(a.Y-b.Y), -1)
	}
	return a, b
}

// softBlend remembers the results of blending one color over one background,
// by coverage. Nearly all text is on a plain background.
type softBlend struct {
	c     softColor
	d     uint32      // the background pixel
	known [4]uint64   // bit set of the coverages in px
	px    [256]uint32 // the results
}

// color blends c over row with coverage m, or full coverage if m is nil. px is
// the pixel for full coverage of an opaque color.
func (b *softBlend) color(row, m []byte, c *softColor, px [4]byte) {
	c0, c1, c2 := c.c[0], c.c[1], c.c[2]
	if b.c != *c {
		b.c, b.known = *c, [4]uint64{}
	}
	for i, n := 0, len(row)/4; i < n; {
		end := n
		if m != nil {
			// Most of a mask is empty or full.
			end = min(i+8, n)
			if end == i+8 {
				v := binary.LittleEndian.Uint64(m[i:])
				if v == 0 {
					i = end
					continue
				}
				if v == math.MaxUint64 && c.a == 255 {
					fillRow(row[i*4:end*4], px)
					i = end
					continue
				}
			}
		}
		for ; i < end; i++ {
			cov := uint32(255)
			if m != nil {
				cov = uint32(m[i])
				if cov == 0 {
					continue
				}
			}
			p := row[i*4 : i*4+4 : i*4+4]
			a := c.a * cov
			if a == 65025 {
				p[0], p[1], p[2], p[3] = px[0], px[1], px[2], px[3]
				continue
			}
			d := binary.LittleEndian.Uint32(p)
			if d != b.d {
				b.d, b.known = d, [4]uint64{}
			} else if b.known[cov/64]>>(cov%64)&1 != 0 {
				binary.LittleEndian.PutUint32(p, b.px[cov&0xff])
				continue
			}
			ia := 65025 - a
			p[0] = softSRGB[(softLin[p[0]]*ia+c0*a+32512)/65025>>2]
			p[1] = softSRGB[(softLin[p[1]]*ia+c1*a+32512)/65025>>2]
			p[2] = softSRGB[(softLin[p[2]]*ia+c2*a+32512)/65025>>2]
			if p[3] != 255 {
				p[3] = byte((uint32(p[3])*ia + 255*a + 32512) / 65025)
			}
			b.known[cov/64] |= 1 << (cov % 64)
			b.px[cov&0xff] = binary.LittleEndian.Uint32(p)
		}
	}
}

// uvStep returns the texture coordinate of the center of the first pixel of
// the item and the change per pixel in x and y.
func uvStep(it *softItem) (org, dx, dy f32.Point) {
	sx, hx, ox, hy, sy, oy := it.mat.uvTrans.Elems()
	w, h := float32(it.box.Dx()), float32(it.box.Dy())
	dx, dy = f32.Pt(sx/w, hy/w), f32.Pt(hx/h, sy/h)
	org = f32.Pt(ox, oy).Add(dx.Mul(.5)).Add(dy.Mul(.5))
	return org, dx, dy
}

func (s *Soft) gradientSpan(it *softItem, box image.Rectangle) func(row, m []byte, y int) {
	org, dx, dy := uvStep(it)
	c1, c2 := it.mat.color1, it.mat.color2
	if s.BGR {
		c1.R, c1.B = c1.B, c1.R
		c2.R, c2.B = c2.B, c2.R
	}
	return func(row, m []byte, y int) {
		base := org.X + dy.X*float32(y-it.box.Min.Y)
		for i := range len(row) / 4 {
			k := uint32(65025)
			if m != nil {
				if m[i] == 0 {
					continue
				}
				k = uint32(m[i]) * 255
			}
			t := base + dx.X*float32(box.Min.X-it.box.Min.X+i)
			if !(t > 0) {
				t = 0
			}
			t = min(t, 1)
			mix := func(a, b float32) uint32 { return uint32((a+(b-a)*t)*65535 + .5) }
			over(row[i*4:i*4+4:i*4+4], mix(c1.R, c2.R), mix(c1.G, c2.G), mix(c1.B, c2.B), mix(c1.A, c2.A), k)
		}
	}
}

func (s *Soft) imageSpan(it *softItem, box image.Rectangle) func(row, m []byte, y int) {
	org, dx, dy := uvStep(it)
	img := it.img
	size := layout.FPt(img.src.Rect.Size())
	// Choose the levels of detail like a GPU does for trilinear filtering.
	lod := float32(0)
	nearest := it.mat.data.filter == filterNearest
	if !nearest {
		if at, ok := unscaled(it, org, dx, dy); ok {
			return s.copySpan(it, box, at)
		}
		scale := max(
			math.Hypot(float64(dx.X*size.X), float64(dx.Y*size.Y)),
			math.Hypot(float64(dy.X*size.X), float64(dy.Y*size.Y)),
		)
		if scale > 1 && !math.IsInf(scale, 0) {
			lod = float32(math.Log2(scale))
		}
	}
	if !nearest && lod == 0 && dx.Y == 0 && dy.X == 0 {
		return s.enlargeSpan(it, box, org, dx, dy)
	}
	level := int(lod)
	frac := lod - float32(level)
	tex0 := img.level(level)
	tex1 := tex0
	if frac > 0 {
		tex1 = img.level(level + 1)
	}
	ri, bi := 0, 2
	if s.BGR {
		ri, bi = 2, 0
	}
	return func(row, m []byte, y int) {
		base := org.Add(dy.Mul(float32(y - it.box.Min.Y)))
		for i := range len(row) / 4 {
			k := uint32(65025)
			if m != nil {
				if m[i] == 0 {
					continue
				}
				k = uint32(m[i]) * 255
			}
			uv := base.Add(dx.Mul(float32(box.Min.X - it.box.Min.X + i)))
			var c [4]float32
			switch {
			case nearest:
				b := tex0.Rect.Size()
				x := min(max(softInt(uv.X*float32(b.X)), 0), b.X-1)
				y := min(max(softInt(uv.Y*float32(b.Y)), 0), b.Y-1)
				c = texel(tex0, x, y)
			case frac == 0:
				c = bilinear(tex0, uv)
			default:
				c = bilinear(tex0, uv)
				d := bilinear(tex1, uv)
				for j := range c {
					c[j] += (d[j] - c[j]) * frac
				}
			}
			if c[3] == 0 {
				continue
			}
			over(row[i*4:i*4+4:i*4+4], uint32(c[ri]+.5), uint32(c[1]+.5), uint32(c[bi]+.5), uint32(c[3]+.5), k)
		}
	}
}

// unscaled reports whether every pixel of the item shows exactly one pixel of
// its image, and which one the first shows. It looks at the item and not at the
// part being drawn, so that a partial redraw takes the same path as a full one.
func unscaled(it *softItem, org, dx, dy f32.Point) (image.Point, bool) {
	const eps = 1. / 512 // of a pixel, over the whole item
	near := func(a, b float32) bool { return a-b < eps && b-a < eps }
	size := it.img.src.Rect.Size()
	w, h := float32(size.X), float32(size.Y)
	bw, bh := float32(it.box.Dx()), float32(it.box.Dy())
	if !near(dx.X*w*bw, bw) || !near(dy.Y*h*bh, bh) || !near(dx.Y*h*bw, 0) || !near(dy.X*w*bh, 0) {
		return image.Point{}, false
	}
	x, y := org.X*w-.5, org.Y*h-.5
	at := image.Pt(softInt(x+.5), softInt(y+.5))
	if !near(x, float32(at.X)) || !near(y, float32(at.Y)) ||
		!(image.Rectangle{Min: at, Max: at.Add(it.box.Size())}).In(image.Rectangle{Max: size}) {
		return image.Point{}, false
	}
	return at, true
}

// copySpan draws an image that needs no filtering, from at on.
func (s *Soft) copySpan(it *softItem, box image.Rectangle, at image.Point) func(row, m []byte, y int) {
	src := it.img.level(0)
	at = at.Add(box.Min).Sub(it.box.Min)
	return func(row, m []byte, y int) {
		pix := src.Pix[(at.Y+y-box.Min.Y)*src.Stride+at.X*4:][:len(row)]
		for i := 0; i+4 <= len(row); i += 4 {
			k := uint32(65025)
			if m != nil {
				if m[i/4] == 0 {
					continue
				}
				k = uint32(m[i/4]) * 255
			}
			v := binary.LittleEndian.Uint32(pix[i:])
			if s.BGR {
				v = v&0xff00ff00 | v>>16&0xff | v&0xff<<16
			}
			switch a := v >> 24; {
			case a == 0:
			case a == 255 && k == 65025:
				binary.LittleEndian.PutUint32(row[i:], v)
			default:
				over(row[i:i+4:i+4], softLin[v&0xff], softLin[v>>8&0xff], softLin[v>>16&0xff], a*0x101, k)
			}
		}
	}
}

// softCol is the two columns of an image that a column of pixels shows, and how
// much of the second.
type softCol struct {
	x0, x1 int32
	f      float32
}

// enlargeSpan draws an image that is not turned and not made smaller. It does
// what bilinear does, but the columns are the same for every row, and
// neighbouring pixels share them.
func (s *Soft) enlargeSpan(it *softItem, box image.Rectangle, org, dx, dy f32.Point) func(row, m []byte, y int) {
	src := it.img.level(0)
	size := src.Rect.Size()
	split := func(v float32, n int) softCol {
		v = v*float32(n) - .5
		lo := float32(math.Floor(float64(v)))
		x := softInt(lo)
		return softCol{x0: int32(min(max(x, 0), n-1)), x1: int32(min(max(x+1, 0), n-1)), f: v - lo}
	}
	s.cols = s.cols[:0]
	for x := box.Min.X; x < box.Max.X; x++ {
		s.cols = append(s.cols, split(org.X+dx.X*float32(x-it.box.Min.X), size.X))
	}
	cols := s.cols
	ri, bi := 0, 2
	if s.BGR {
		ri, bi = 2, 0
	}
	return func(row, m []byte, y int) {
		r := split(org.Y+dy.Y*float32(y-it.box.Min.Y), size.Y)
		rows := [2][]byte{src.Pix[int(r.x0)*src.Stride:], src.Pix[int(r.x1)*src.Stride:]}
		column := func(x int32) [4]float32 {
			a, b := rows[0][x*4:x*4+4:x*4+4], rows[1][x*4:x*4+4:x*4+4]
			mix := func(a, b uint32) float32 { return float32(a) + (float32(b)-float32(a))*r.f }
			return [4]float32{
				mix(softLin[a[0]], softLin[b[0]]), mix(softLin[a[1]], softLin[b[1]]), mix(softLin[a[2]], softLin[b[2]]),
				mix(uint32(a[3])*0x101, uint32(b[3])*0x101),
			}
		}
		x0, x1 := int32(-1), int32(-1)
		var c0, c1 [4]float32
		for i := range cols {
			k := uint32(65025)
			if m != nil {
				if m[i] == 0 {
					continue
				}
				k = uint32(m[i]) * 255
			}
			c := &cols[i]
			if c.x0 != x0 {
				if c.x0 == x1 {
					c0 = c1
				} else {
					c0 = column(c.x0)
				}
				x0 = c.x0
			}
			if c.x1 != x1 {
				c1, x1 = column(c.x1), c.x1
			}
			// Both ends are in range and f is in [0, 1), so this is too, but
			// for rounding.
			mix := func(j int) uint32 { return min(uint32(c0[j]+(c1[j]-c0[j])*c.f+.5), 65535) }
			a := mix(3)
			if a == 0 {
				continue
			}
			p := row[i*4 : i*4+4 : i*4+4]
			if a == 65535 && k == 65025 {
				p[0], p[1], p[2], p[3] = softSRGB[mix(ri)>>2], softSRGB[mix(1)>>2], softSRGB[mix(bi)>>2], 255
				continue
			}
			over(p, mix(ri), mix(1), mix(bi), a, k)
		}
	}
}

// texel returns a pixel as 16 bit linear values.
func texel(m *image.RGBA, x, y int) [4]float32 {
	p := m.Pix[y*m.Stride+x*4:]
	_ = p[3]
	return [4]float32{float32(softLin[p[0]]), float32(softLin[p[1]]), float32(softLin[p[2]]), float32(p[3]) * 0x101}
}

func bilinear(m *image.RGBA, uv f32.Point) [4]float32 {
	b := m.Rect.Size()
	u, v := uv.X*float32(b.X)-.5, uv.Y*float32(b.Y)-.5
	fu, fv := float32(math.Floor(float64(u))), float32(math.Floor(float64(v)))
	x0, y0 := softInt(fu), softInt(fv)
	fx, fy := u-fu, v-fv
	x1, y1 := min(max(x0+1, 0), b.X-1), min(max(y0+1, 0), b.Y-1)
	x0, y0 = min(max(x0, 0), b.X-1), min(max(y0, 0), b.Y-1)
	c00 := texel(m, x0, y0)
	if fx == 0 && fy == 0 {
		return c00
	}
	c10, c01, c11 := texel(m, x1, y0), texel(m, x0, y1), texel(m, x1, y1)
	for i := range c00 {
		top := c00[i] + (c10[i]-c00[i])*fx
		bot := c01[i] + (c11[i]-c01[i])*fx
		c00[i] = min(max(top+(bot-top)*fy, 0), 65535)
	}
	return c00
}

// level returns the image halved n times, or the smallest size there is.
func (m *softImage) level(n int) *image.RGBA {
	src := m.src
	if src.Rect.Min != (image.Point{}) {
		c := *src
		c.Pix = src.Pix[src.PixOffset(src.Rect.Min.X, src.Rect.Min.Y):]
		c.Rect = image.Rectangle{Max: src.Rect.Size()}
		src = &c
	}
	for i := range n {
		if i == len(m.mips) {
			if src.Rect.Dx() == 1 && src.Rect.Dy() == 1 {
				break
			}
			m.mips = append(m.mips, halve(src))
		}
		src = m.mips[i]
	}
	return src
}

// halve averages blocks of pixels in linear light.
func halve(src *image.RGBA) *image.RGBA {
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, max(sw/2, 1), max(sh/2, 1)))
	for y := range dst.Rect.Dy() {
		y0, y1 := y*2, min(y*2+1, sh-1)
		for x := range dst.Rect.Dx() {
			x0, x1 := x*2, min(x*2+1, sw-1)
			var sum [4]float32
			for _, c := range [...][4]float32{texel(src, x0, y0), texel(src, x1, y0), texel(src, x0, y1), texel(src, x1, y1)} {
				for i := range sum {
					sum[i] += c[i]
				}
			}
			p := dst.Pix[y*dst.Stride+x*4:]
			for i := range 3 {
				p[i] = softSRGB[uint32(sum[i]/4+.5)>>2]
			}
			p[3] = byte(sum[3]/4/0x101 + .5)
		}
	}
	return dst
}
