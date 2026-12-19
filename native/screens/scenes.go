package screens

import (
	"fmt"
	"time"
)

// Scenes are the named states a headless render can show (see Prepare).
var Scenes = []string{"inbox", "accounts", "message", "message-html", "settings", "settings-form"}

// settle runs queued results until nothing is in flight or the timeout hits.
func (a *App) settle(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		a.drain()
		if a.accountsLoaded && !a.loading && !a.opening && (a.view != viewSettings || a.set.themesLoaded) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("scene did not settle in %v", timeout)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Prepare puts a started app into a named scene for a headless render, driving
// the same code paths the user would (no frame loop: results are drained by
// hand). Only meant for the demo backend.
//
//	inbox         one account, nothing open (idle reader)
//	accounts      the combined inbox of every account
//	message       a plain-text message open
//	message-html  an HTML-only message open (plain-view marker)
//	settings      the settings view
//	settings-form settings with an account being edited, a delete asked
//	              about and the theme picker open
func (a *App) Prepare(scene string) error {
	a.Start()
	if err := a.settle(5 * time.Second); err != nil {
		return err
	}
	open := func(mailIdx int) error {
		for i, it := range a.items {
			if !it.Divider && it.Index == mailIdx {
				a.list.SetCursor(i)
				a.openItem(i)
				return a.settle(5 * time.Second)
			}
		}
		return fmt.Errorf("no mail %d", mailIdx)
	}
	switch scene {
	case "inbox":
		if i := a.firstRow(); i >= 0 {
			a.list.SetCursor(i + 2) // somewhere inside the list
		}
	case "accounts":
		a.selectAll()
		if err := a.settle(5 * time.Second); err != nil {
			return err
		}
		a.list.SetCursor(a.firstRow())
	case "message":
		return open(1)
	case "message-html":
		return open(0)
	case "settings", "settings-form":
		a.view = viewSettings
		a.set.visible = true
		a.set.loadThemes()
		if err := a.settle(5 * time.Second); err != nil {
			return err
		}
		if scene == "settings-form" {
			if len(a.accounts) > 1 {
				a.set.startEdit(a.accounts[0])
				a.set.confirmDel = a.accounts[1].Email
			}
			a.set.picker.SetOpen(true)
			a.drain()
		}
	default:
		return fmt.Errorf("unknown scene %q (have %v)", scene, Scenes)
	}
	return nil
}
