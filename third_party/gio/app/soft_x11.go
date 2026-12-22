// SPDX-License-Identifier: Unlicense OR MIT

//go:build ((linux && !android) || freebsd || openbsd) && !nox11

package app

/*
#include <stdlib.h>
#include <X11/Xlib.h>
#include <X11/Xutil.h>

// gio_soft_visual reports whether the window takes 32 bit B, G, R, X pixels.
static int gio_soft_visual(Display *d, Window w) {
	XWindowAttributes a;
	if (!XGetWindowAttributes(d, w, &a)) {
		return 0;
	}
	Visual *v = a.visual;
	return (a.depth == 24 || a.depth == 32) && ImageByteOrder(d) == LSBFirst &&
		v->red_mask == 0xff0000 && v->green_mask == 0xff00 && v->blue_mask == 0xff;
}

static XImage *gio_soft_image(Display *d, Window w, char *data, int width, int height) {
	XWindowAttributes a;
	if (!XGetWindowAttributes(d, w, &a)) {
		return NULL;
	}
	return XCreateImage(d, a.visual, a.depth, ZPixmap, 0, data, width, height, 32, width*4);
}

static void gio_soft_free(XImage *im) {
	im->data = NULL;
	XDestroyImage(im);
}
*/
import "C"

import (
	"errors"
	"fmt"
	"image"
	"math"
	"time"
	"unsafe"

	"gioui.org/gpu"
)

// x11Soft shows frames drawn by the CPU through XPutImage.
type x11Soft struct {
	mem   unsafe.Pointer
	size  image.Point
	shown gpu.SoftTarget
	last  time.Time
}

func (w *x11Window) softPresent(r *gpu.Soft, size image.Point, sync bool) error {
	s := &w.soft
	if s.size != size {
		if C.gio_soft_visual(w.x, w.xw) == 0 {
			return errors.New("x11: unsupported visual")
		}
		s.release()
		n := int64(size.X) * int64(size.Y) * 4
		if n <= 0 || n > math.MaxInt32 {
			return fmt.Errorf("x11: no buffer of %v pixels", size)
		}
		// Never nil, see the documentation of C.malloc.
		s.mem, s.size = C.malloc(C.size_t(n)), size
		sync = true
	}
	// Nothing else limits the rate of animations.
	const interval = time.Second / 60
	if d := interval - time.Since(s.last); !sync && d > 0 {
		time.Sleep(d)
	}
	s.last = time.Now()

	r.BGR = true
	damage := r.Damage(&s.shown)
	img := &image.RGBA{Pix: unsafe.Slice((*byte)(s.mem), size.X*size.Y*4), Stride: size.X * 4, Rect: image.Rectangle{Max: size}}
	r.Draw(img, damage)
	if sync {
		// The server does not keep the content of hidden windows.
		damage = []image.Rectangle{img.Rect}
	}
	if len(damage) == 0 {
		return nil
	}
	im := C.gio_soft_image(w.x, w.xw, (*C.char)(s.mem), C.int(size.X), C.int(size.Y))
	if im == nil {
		return errors.New("x11: XCreateImage failed")
	}
	defer C.gio_soft_free(im)
	gc := C.XCreateGC(w.x, C.Drawable(w.xw), 0, nil)
	defer C.XFreeGC(w.x, gc)
	for _, d := range damage {
		C.XPutImage(w.x, C.Drawable(w.xw), gc, im, C.int(d.Min.X), C.int(d.Min.Y), C.int(d.Min.X), C.int(d.Min.Y), C.uint(d.Dx()), C.uint(d.Dy()))
	}
	C.XFlush(w.x)
	return nil
}

func (s *x11Soft) release() {
	C.free(s.mem)
	*s = x11Soft{}
}
