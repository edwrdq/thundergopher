package screens

import (
	"runtime"
	"sync"
	"time"
	"weak"
)

// draftUI is the little state the draft and reply features keep: the
// debounce of the autosave, whether one save is in flight, and the open
// generations that drop stale answers. It holds no message text (only a
// 64-bit fingerprint of the draft), so it never grows.
//
// It lives in a side table keyed weakly by the App because App itself (app.go)
// is outside the files this feature may edit; moving it into a field is a one
// line change (see dx).
type draftUI struct {
	// Opening a reply or a stored draft: the newest request wins.
	replyGen, editGen int
	replying, editing bool

	// Autosave of the open compose c.
	c         *composeState
	cur       uint64    // fingerprint of the content seen last frame
	saved     uint64    // fingerprint of the content last stored (or opened)
	changedAt time.Time // when cur last changed
	inflight  bool      // a save is running: never more than one
	again     bool      // a manual save was asked for while one ran
	saveGen   int       // changes with the compose; drops stale results
	backoff   time.Time // no autosave before this, after a failure
	off       bool      // autosave is off for this compose (no Drafts folder)
}

var (
	dxMu  sync.Mutex
	dxMap = map[weak.Pointer[App]]*draftUI{}
)

// dx returns the draft state of a (frame goroutine, or tests).
func (a *App) dx() *draftUI {
	wp := weak.Make(a)
	dxMu.Lock()
	defer dxMu.Unlock()
	if d, ok := dxMap[wp]; ok {
		return d
	}
	d := &draftUI{}
	dxMap[wp] = d
	runtime.AddCleanup(a, func(k weak.Pointer[App]) {
		dxMu.Lock()
		delete(dxMap, k)
		dxMu.Unlock()
	}, wp)
	return d
}

// draftIdle says no reply, stored draft or draft save is being worked on.
func (a *App) draftIdle() bool {
	ds := a.dx()
	return !ds.replying && !ds.editing && !ds.inflight
}
