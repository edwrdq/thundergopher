//go:build linux

package fonts

// go-text reads every font table it parses into a new heap slice, and keeps
// sub-slices of them for as long as the Font lives: the outlines of a CJK font
// (CFF, about 18 MB) and the bitmaps of a colour emoji font (CBDT, about
// 10 MB). It has no option to use the bytes of a mapped file instead, but it
// reads them through a caller-supplied ot.Resource. So the font is loaded
// through a reader that remembers which heap buffer was filled from which file
// offset, and afterwards every []byte in the Font that points into such a
// buffer is pointed at the same bytes of a mapping of the file. The buffers
// become garbage, and only the pages of glyphs that are drawn become resident,
// as clean file pages the kernel can drop again.
//
// The price is that the font now depends on the file. Replacing it by rename
// (as package managers do) is harmless: the mapping keeps the old inode. But
// writing into it in place (cp over it) changes the bytes under the parsed
// font, and truncating it makes the next glyph drawn from a lost page a SIGBUS
// on the goroutine that shapes or paints. That cannot sensibly be recovered
// from in the middle of a frame, so it is prevented: only files that the user
// running the app cannot write are mapped (see rootOwned), and any other font
// stays on the heap.
//
// Upgrading go-text: see upgrade_test.go.

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"sync"
	"syscall"
	"unsafe"

	tfont "github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
)

// minMapped is the smallest read worth re-pointing; smaller tables stay on the
// heap.
const minMapped = 16 << 10

type tableRead struct {
	buf []byte
	off int64
}

// readRecorder is an ot.Resource that notes where each large read went.
type readRecorder struct {
	*os.File
	reads []tableRead
}

func (r *readRecorder) ReadAt(p []byte, off int64) (int, error) {
	n, err := r.File.ReadAt(p, off)
	if n == len(p) && n >= minMapped {
		r.reads = append(r.reads, tableRead{p, off})
	}
	return n, err
}

// mappings holds one mapping per font file. They are never unmapped: a Font
// that points into one may be referenced by any shaper or layout.
var mappings struct {
	sync.Mutex
	m map[string]mapping
}

type mapping struct {
	data []byte
	info os.FileInfo
}

// mayMap decides from the open file whether it may be mapped. It is a variable
// so that tests, which do not run as root, can map their own files.
var mayMap = rootOwned

// rootOwned reports whether info is a regular file owned by root that neither
// its group nor others can write (with a POSIX ACL the group bits are the ACL
// mask, so a named writer is refused too). The directory does not matter:
// whoever can write it can rename or delete the file, which leaves a mapping
// intact, but cannot change its contents.
func rootOwned(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode().IsRegular() && st.Uid == 0 && info.Mode().Perm()&0o022 == 0
}

// mapFile maps f, reusing an earlier mapping of the same file. The mapping is
// private and writable so that a write through one of the slices (go-text does
// none) would copy the page instead of crashing.
func mapFile(f *os.File, path string) ([]byte, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !mayMap(info) {
		return nil, fmt.Errorf("fonts: %s can be changed in place, not mapping it", path)
	}
	mappings.Lock()
	defer mappings.Unlock()
	if old, ok := mappings.m[path]; ok && os.SameFile(old.info, info) && old.info.ModTime().Equal(info.ModTime()) {
		return old.data, nil
	}
	if info.Size() <= 0 || int64(int(info.Size())) != info.Size() {
		return nil, fmt.Errorf("fonts: cannot map %d bytes", info.Size())
	}
	data, err := syscall.Mmap(int(f.Fd()), 0, int(info.Size()), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_PRIVATE)
	if err != nil {
		return nil, err
	}
	// Glyphs are read in no particular order: no readahead.
	_ = syscall.Madvise(data, syscall.MADV_RANDOM)
	if mappings.m == nil {
		mappings.m = map[string]mapping{}
	}
	mappings.m[path] = mapping{data, info}
	return data, nil
}

// loadMapped loads face index of the font file at path with its large tables
// backed by the file, if the file may be mapped, and on the heap if not.
func loadMapped(path string, index int) (*tfont.Font, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	rec := &readRecorder{File: file}
	loaders, err := ot.NewLoaders(rec)
	if err != nil {
		return nil, err
	}
	if index < 0 || index >= len(loaders) {
		return nil, fmt.Errorf("fonts: no face %d in %s", index, path)
	}
	ft, err := tfont.NewFont(loaders[index])
	if err != nil {
		return nil, err
	}
	data, err := mapFile(file, path)
	if err != nil {
		return ft, nil // the heap copy works as well
	}
	rebase(ft, rec.reads, data, file)
	return ft, nil
}

type span struct {
	start, end uintptr
	off        int64
}

type rebaser struct {
	spans []span // sorted by start
	data  []byte
	seen  map[uintptr]bool // pointers already followed
	has   map[reflect.Type]bool
	moved int // bytes re-pointed, counting shared ones each time
}

// rebase re-points every []byte reachable from root that lies in one of reads
// to the same file offset in data. A buffer that no longer matches the file
// (a parser changed it in place) is left alone. It compares through file, not
// data, so that no mapped page is touched.
func rebase(root any, reads []tableRead, data []byte, file io.ReaderAt) int {
	r := &rebaser{data: data, seen: map[uintptr]bool{}, has: map[reflect.Type]bool{}}
	scratch := make([]byte, 64<<10)
	for _, t := range reads {
		if t.off < 0 || t.off+int64(len(t.buf)) > int64(len(data)) || !unchanged(t, file, scratch) {
			continue
		}
		start := uintptr(unsafe.Pointer(unsafe.SliceData(t.buf)))
		r.spans = append(r.spans, span{start, start + uintptr(len(t.buf)), t.off})
	}
	slices.SortFunc(r.spans, func(a, b span) int {
		switch {
		case a.start < b.start:
			return -1
		case a.start > b.start:
			return 1
		}
		return 0
	})
	r.walk(reflect.ValueOf(root).Elem())
	return r.moved
}

func unchanged(t tableRead, file io.ReaderAt, scratch []byte) bool {
	for done := 0; done < len(t.buf); {
		n := min(len(scratch), len(t.buf)-done)
		if _, err := file.ReadAt(scratch[:n], t.off+int64(done)); err != nil {
			return false
		}
		if !bytes.Equal(scratch[:n], t.buf[done:done+n]) {
			return false
		}
		done += n
	}
	return true
}

// holdsBytes reports whether a value of type t can reach a []byte.
func (r *rebaser) holdsBytes(t reflect.Type) bool {
	if v, ok := r.has[t]; ok {
		return v
	}
	r.has[t] = false // cuts recursive types; fixed below
	v := false
	switch t.Kind() {
	case reflect.Slice:
		v = t.Elem().Kind() == reflect.Uint8 || r.holdsBytes(t.Elem())
	case reflect.Array, reflect.Pointer, reflect.Map:
		v = r.holdsBytes(t.Elem())
	case reflect.Struct:
		for i := range t.NumField() {
			if r.holdsBytes(t.Field(i).Type) {
				v = true
			}
		}
	case reflect.Interface:
		v = true
	}
	r.has[t] = v
	return v
}

// walk re-points what v reaches and reports whether it changed v itself (not
// just something v points to). v must be settable.
func (r *rebaser) walk(v reflect.Value) (changed bool) {
	if !r.holdsBytes(v.Type()) {
		return false
	}
	switch v.Kind() {
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return r.move(v)
		}
		for i := range v.Len() {
			r.walk(v.Index(i))
		}
	case reflect.Array:
		for i := range v.Len() {
			changed = r.walk(v.Index(i)) || changed
		}
	case reflect.Struct:
		for i := range v.NumField() {
			f := v.Field(i)
			if !f.CanSet() { // unexported
				f = reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
			}
			changed = r.walk(f) || changed
		}
	case reflect.Pointer:
		if p := v.Pointer(); p != 0 && !r.seen[p] {
			r.seen[p] = true
			r.walk(v.Elem())
		}
	case reflect.Interface:
		if !v.IsNil() {
			c := reflect.New(v.Elem().Type()).Elem()
			c.Set(v.Elem())
			if r.walk(c) {
				v.Set(c)
				return true
			}
		}
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			c := reflect.New(v.Type().Elem()).Elem()
			c.Set(it.Value())
			if r.walk(c) {
				v.SetMapIndex(it.Key(), c)
			}
		}
	}
	return changed
}

func (r *rebaser) move(v reflect.Value) bool {
	p := v.Pointer()
	i, found := slices.BinarySearchFunc(r.spans, p, func(s span, p uintptr) int {
		switch {
		case s.start < p:
			return -1
		case s.start > p:
			return 1
		}
		return 0
	})
	if !found {
		i--
	}
	if i < 0 || p >= r.spans[i].end {
		return false
	}
	n := v.Len()
	if n == 0 {
		v.SetBytes([]byte{}) // still non-nil, no longer pins the buffer
		return true
	}
	off := r.spans[i].off + int64(p-r.spans[i].start)
	v.SetBytes(r.data[off : off+int64(n) : off+int64(n)])
	r.moved += n
	return true
}
