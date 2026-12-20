package theme

import (
	"context"
	"os"
	"sync"
	"time"
)

// DefaultWatchInterval is how often a Watcher stats the theme files.
const DefaultWatchInterval = 500 * time.Millisecond

// Watcher reloads a theme when its file, or the file of any base theme, changes.
// It polls modification time and size, so it needs no extra dependency.
//
// Behaviour on a bad edit: if a good theme was loaded before, the callback gets
// that last good theme together with the error. If nothing good was ever
// loaded, it gets Default() together with the error. The callback is invoked
// once per detected change, not once per poll.
//
// The callback runs on the watcher goroutine. To hand the theme to the UI
// goroutine, store it in an atomic.Pointer[theme.Theme] and call
// window.Invalidate (which is safe from any goroutine), then Load() the
// pointer in the frame function.
type Watcher struct {
	// Interval is the polling period; zero means DefaultWatchInterval.
	// Set it before Start.
	Interval time.Duration

	cb func(*Theme, error)

	mu       sync.Mutex
	name     string
	good     *Theme
	paths    []string
	sig      []fileSig
	switched bool
}

type fileSig struct {
	exists bool
	size   int64
	mod    time.Time
}

// NewWatcher creates a watcher for the named theme. cb is called on changes
// only; Start returns the initial theme.
func NewWatcher(name string, cb func(*Theme, error)) *Watcher {
	return &Watcher{name: name, cb: cb}
}

// SetName switches to another theme. It is loaded and delivered through the
// callback on the next poll.
func (w *Watcher) SetName(name string) {
	w.mu.Lock()
	w.name = name
	w.switched = true
	w.mu.Unlock()
}

// Start loads the theme synchronously, returns it (Default() plus the error if
// loading failed) and then polls in a goroutine until ctx is done.
func (w *Watcher) Start(ctx context.Context) (*Theme, error) {
	w.mu.Lock()
	t, err := w.reload()
	w.mu.Unlock()
	iv := w.Interval
	if iv <= 0 {
		iv = DefaultWatchInterval
	}
	go func() {
		tick := time.NewTicker(iv)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			w.mu.Lock()
			changed := w.switched || !sameSig(w.sig, snapshot(w.paths))
			var t *Theme
			var err error
			if changed {
				t, err = w.reload()
			}
			w.mu.Unlock()
			if changed && w.cb != nil {
				w.cb(t, err)
			}
		}
	}()
	return t, err
}

// reload must be called with w.mu held. It updates the watch list and the
// signature before loading, so a file edited during the load is seen again.
func (w *Watcher) reload() (*Theme, error) {
	w.switched = false
	t, paths, err := (&loader{}).load(w.name)
	w.paths = paths
	w.sig = snapshot(paths)
	if err == nil && t != nil {
		w.good = t
		return t, nil
	}
	if w.good != nil {
		return w.good.clone(), err
	}
	return Default(), err
}

func snapshot(paths []string) []fileSig {
	out := make([]fileSig, len(paths))
	for i, p := range paths {
		if st, err := os.Stat(p); err == nil {
			out[i] = fileSig{true, st.Size(), st.ModTime()}
		}
	}
	return out
}

func sameSig(a, b []fileSig) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].exists != b[i].exists || a[i].size != b[i].size || !a[i].mod.Equal(b[i].mod) {
			return false
		}
	}
	return true
}
