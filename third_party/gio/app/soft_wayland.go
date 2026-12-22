// SPDX-License-Identifier: Unlicense OR MIT

//go:build ((linux && !android) || freebsd) && !nowayland

package app

import (
	"errors"
	"fmt"
	"image"
	"math"
	"unsafe"

	syscall "golang.org/x/sys/unix"

	"gioui.org/gpu"
)

/*
#include <sys/types.h>
#include <wayland-client.h>

extern const struct wl_buffer_listener gio_buffer_listener;
int gio_shm_open(off_t size);
*/
import "C"

// wlSoft shows frames drawn by the CPU through wl_shm.
type wlSoft struct {
	// shown is the content of the surface.
	shown gpu.SoftTarget
	// bufs are the pixel buffers. The second one is created only when a frame
	// is due while the compositor still reads the first.
	bufs [2]*wlSoftBuffer
	// waiting is set when a frame was skipped because both were in use.
	waiting bool
}

type wlSoftBuffer struct {
	win  *window
	buf  *C.struct_wl_buffer
	mem  []byte
	size image.Point
	// busy is set from commit until the compositor releases the buffer.
	busy bool
	held gpu.SoftTarget
}

func (w *window) softPresent(r *gpu.Soft, size image.Point, sync bool) error {
	s := &w.soft
	r.BGR = true
	damage := r.Damage(&s.shown)
	if len(damage) == 0 {
		// Nothing new to show. Commit pending state, such as a frame callback.
		C.wl_surface_commit(w.surf)
		return nil
	}
	b, err := s.next(w, size)
	if err != nil {
		return err
	}
	if b == nil {
		// Draw when a buffer is released. The surface keeps its content.
		s.shown = gpu.SoftTarget{}
		s.waiting = true
		C.wl_surface_commit(w.surf)
		return nil
	}
	img := &image.RGBA{Pix: b.mem, Stride: size.X * 4, Rect: image.Rectangle{Max: size}}
	r.Draw(img, r.Damage(&b.held))
	C.wl_surface_attach(w.surf, b.buf, 0, 0)
	buffer := C.wl_proxy_get_version((*C.struct_wl_proxy)(unsafe.Pointer(w.surf))) >= C.WL_SURFACE_DAMAGE_BUFFER_SINCE_VERSION
	for _, d := range damage {
		if buffer {
			C.wl_surface_damage_buffer(w.surf, C.int32_t(d.Min.X), C.int32_t(d.Min.Y), C.int32_t(d.Dx()), C.int32_t(d.Dy()))
			continue
		}
		// Surface coordinates, rounded outwards.
		x, y := d.Min.X/w.scale, d.Min.Y/w.scale
		x1, y1 := (d.Max.X+w.scale-1)/w.scale, (d.Max.Y+w.scale-1)/w.scale
		C.wl_surface_damage(w.surf, C.int32_t(x), C.int32_t(y), C.int32_t(x1-x), C.int32_t(y1-y))
	}
	b.busy = true
	C.wl_surface_commit(w.surf)
	return nil
}

// next returns a free buffer, or nil if the compositor uses both.
func (s *wlSoft) next(w *window, size image.Point) (*wlSoftBuffer, error) {
	for i, b := range s.bufs {
		if b != nil && b.size != size {
			// The compositor has its own mapping, so this is fine for a busy
			// buffer as well.
			b.release()
			s.bufs[i] = nil
		}
	}
	for _, b := range s.bufs {
		if b != nil && !b.busy {
			return b, nil
		}
	}
	for i, b := range s.bufs {
		if b == nil {
			b, err := newWLSoftBuffer(w, size)
			if err != nil {
				return nil, err
			}
			s.bufs[i] = b
			return b, nil
		}
	}
	return nil, nil
}

func (s *wlSoft) release() {
	for _, b := range s.bufs {
		if b != nil {
			b.release()
		}
	}
	*s = wlSoft{}
}

func newWLSoftBuffer(w *window, size image.Point) (*wlSoftBuffer, error) {
	n := int64(size.X) * int64(size.Y) * 4
	if n <= 0 || n > math.MaxInt32 {
		return nil, fmt.Errorf("wayland: no buffer of %v pixels", size)
	}
	fd, err := C.gio_shm_open(C.off_t(n))
	if fd < 0 {
		return nil, fmt.Errorf("wayland: no shared memory: %w", err)
	}
	defer syscall.Close(int(fd))
	mem, err := syscall.Mmap(int(fd), 0, int(n), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		return nil, fmt.Errorf("wayland: mmap: %w", err)
	}
	b := &wlSoftBuffer{win: w, mem: mem, size: size}
	pool := C.wl_shm_create_pool(w.disp.shm, fd, C.int32_t(n))
	if pool != nil {
		b.buf = C.wl_shm_pool_create_buffer(pool, 0, C.int32_t(size.X), C.int32_t(size.Y), C.int32_t(size.X*4), C.WL_SHM_FORMAT_XRGB8888)
		C.wl_shm_pool_destroy(pool)
	}
	if b.buf == nil {
		syscall.Munmap(mem)
		return nil, errors.New("wayland: wl_shm buffer creation failed")
	}
	callbackStore(unsafe.Pointer(b.buf), b)
	C.wl_buffer_add_listener(b.buf, &C.gio_buffer_listener, unsafe.Pointer(b.buf))
	return b, nil
}

func (b *wlSoftBuffer) release() {
	callbackDelete(unsafe.Pointer(b.buf))
	C.wl_buffer_destroy(b.buf)
	syscall.Munmap(b.mem)
	b.buf, b.mem = nil, nil
}

//export gio_onBufferRelease
func gio_onBufferRelease(data unsafe.Pointer, buf *C.struct_wl_buffer) {
	b := callbackLoad(data).(*wlSoftBuffer)
	b.busy = false
	if s := &b.win.soft; s.waiting {
		s.waiting = false
		b.win.draw(true)
	}
}
