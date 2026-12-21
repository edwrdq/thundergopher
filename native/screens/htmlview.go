package screens

// "Open this email's HTML in the browser": the interim path until HTML is
// drawn inside the app (docs/native.md). It runs only from the ActOpenHTML key;
// nothing calls it on open, load, restore or from a timer.

import (
	"errors"
	"path/filepath"
	"runtime"
	"time"
)

// pageCSP is the Content-Security-Policy of the written page. Everything is off
// by default: no remote images, fonts, style sheets, frames, scripts, forms,
// connections, objects or media. Only style attributes and data: images work;
// style elements are off too. A browser too old to know style-src-attr shows
// the page unstyled.
const pageCSP = "default-src 'none'; img-src data:; style-src 'none'; " +
	"style-src-attr 'unsafe-inline'; font-src 'none'; script-src 'none'; connect-src 'none'; frame-src 'none'; " +
	"child-src 'none'; worker-src 'none'; object-src 'none'; media-src 'none'; " +
	"manifest-src 'none'; base-uri 'none'; form-action 'none'"

// pageHead is everything before the message. It is a constant: the policy is
// the first element of the document and no byte of the message comes before
// it, so the message cannot comment it out or get ahead of it. The charset
// declaration stays within the first 1024 bytes. The title is fixed (it lands
// in the browser history).
const pageHead = "<!DOCTYPE html>\n<html><head>" +
	`<meta http-equiv="Content-Security-Policy" content="` + pageCSP + `">` +
	`<meta charset="utf-8">` +
	`<meta name="referrer" content="no-referrer">` +
	`<meta http-equiv="x-dns-prefetch-control" content="off">` +
	"<title>mail</title></head><body>\n"

// wrapPage puts a message's HTML, as received (mail.Message.RawHTML), into its
// own document. cleanPage is what sanitizes it.
func wrapPage(raw string) string {
	return pageHead + cleanPage(raw) + "\n</body></html>\n"
}

// PageOpener shows a local HTML file outside the app. Tests use a fake.
type PageOpener interface {
	OpenFile(path string) error
}

// XDGPageOpener hands the path to the system opener (xdg-open, open or
// rundll32) as one argument (no shell). It is called off the frame goroutine and may block.
type XDGPageOpener struct{}

// OpenFile implements PageOpener.
func (XDGPageOpener) OpenFile(path string) error {
	if !filepath.IsAbs(path) { // never readable as an option
		return errPageDir
	}
	return openCmd(runtime.GOOS, path).Run()
}

// htmlBrowser is the app's side of the action.
type htmlBrowser struct {
	store  *PageStore
	opener PageOpener
	last   time.Time
}

// htmlRepeat swallows key repeat: a held key must not open a row of tabs.
const htmlRepeat = time.Second

// SetPageOpener enables the open-in-browser key. Without it (tests, headless
// renders) nothing is ever written or launched.
func (a *App) SetPageOpener(s *PageStore, o PageOpener) {
	a.browser.store, a.browser.opener = s, o
}

// openHTML is what ActOpenHTML does. Writing and launching happen on their own
// goroutine; the goroutine holds the HTML only until the file is written.
func (a *App) openHTML() {
	switch {
	case a.view != viewMail || a.msg == nil:
		a.say("E: no message open", true)
		return
	case a.msg.html == "":
		a.say("this message has no HTML part", false)
		return
	case a.browser.store == nil || a.browser.opener == nil:
		a.say("E: cannot open a browser here", true)
		return
	}
	now := a.Now()
	if !a.browser.last.IsZero() && now.Sub(a.browser.last) < htmlRepeat {
		return
	}
	a.browser.last = now
	a.say("opening HTML in browser (remote content blocked)", false)
	store, opener, html := a.browser.store, a.browser.opener, a.msg.html
	go func() {
		path, err := store.write(wrapPage(html))
		what := "E: could not write the temporary page"
		switch {
		case errors.Is(err, errPageDir):
			what = "E: temporary folder is not private; nothing written"
		case errors.Is(err, errNoPageDir):
			what = "E: no private folder for the page; nothing written"
		}
		if err == nil {
			what = "E: could not open the browser"
			err = opener.OpenFile(path)
		}
		if err != nil {
			a.post(func() { a.say(what, true) })
		}
	}()
}
