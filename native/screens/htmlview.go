package screens

// "Open this email's HTML in the browser": the interim path until HTML is
// drawn inside the app (docs/native.md). It runs only from the ActOpenHTML key;
// nothing calls it on open, load, restore or from a timer.

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"sync"
	"time"
)

// pageCSP is the Content-Security-Policy of the written page. Everything is off
// by default: no remote images, fonts, style sheets, frames, scripts, forms,
// connections, objects or media. Only inline styles and data: images work.
const pageCSP = "default-src 'none'; img-src data:; style-src 'unsafe-inline'; " +
	"font-src 'none'; script-src 'none'; connect-src 'none'; frame-src 'none'; " +
	"child-src 'none'; worker-src 'none'; object-src 'none'; media-src 'none'; " +
	"manifest-src 'none'; base-uri 'none'; form-action 'none'"

// pageHead is everything before the message. It is a constant: no byte of the
// message comes before the policy, so the message cannot comment it out or
// get ahead of it. The title is fixed (it lands in the browser history).
const pageHead = "<!DOCTYPE html>\n<html><head>" +
	`<meta charset="utf-8">` +
	`<meta http-equiv="Content-Security-Policy" content="` + pageCSP + `">` +
	`<meta name="referrer" content="no-referrer">` +
	`<meta http-equiv="x-dns-prefetch-control" content="off">` +
	"<title>mail</title></head><body>\n"

// wrapPage puts the sanitized HTML of mail.Message.HTML into its own document.
// It does no sanitizing of its own.
func wrapPage(sanitized string) string {
	return pageHead + sanitized + "\n</body></html>\n"
}

// pageFileRe matches the files a PageStore writes: p<pid>-<random>.html. The
// name carries nothing from the message.
var pageFileRe = regexp.MustCompile(`^p([0-9]+)-[0-9]+\.html$`)

var (
	errPageDir    = errors.New("temporary folder is not private")
	errPageClosed = errors.New("app is closing")
)

// PageStore writes the pages into a private folder and removes them again.
// Its methods are safe from any goroutine.
type PageStore struct {
	mu     sync.Mutex
	dir    string
	pid    int
	closed bool
}

// NewPageStore picks the folder, in $XDG_RUNTIME_DIR if that is a directory,
// else in os.TempDir. Nothing is created until the first write.
func NewPageStore() *PageStore {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if fi, err := os.Stat(base); !filepath.IsAbs(base) || err != nil || !fi.IsDir() {
		base = os.TempDir()
	}
	// The uid keeps users apart in a shared /tmp.
	dir := filepath.Join(base, "thundergopher-html-"+strconv.Itoa(os.Getuid()))
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return &PageStore{dir: dir, pid: os.Getpid()}
}

// ownedBy says whether fi belongs to user uid. Unknown ownership is "no".
func ownedBy(fi fs.FileInfo, uid int) bool {
	v := reflect.ValueOf(fi.Sys())
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return false
	}
	f := v.Elem().FieldByName("Uid")
	return f.IsValid() && f.CanUint() && f.Uint() == uint64(uid)
}

// checkDir refuses anything but a real directory (not a symlink) that is ours
// and mode 0700. It never repairs one it did not make.
func (s *PageStore) checkDir() error {
	fi, err := os.Lstat(s.dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() || fi.Mode().Perm() != 0o700 || !ownedBy(fi, os.Getuid()) {
		return errPageDir
	}
	return nil
}

// write stores one page in a new 0600 file and returns its path.
func (s *PageStore) write(page string) (path string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", errPageClosed
	}
	switch err := os.Mkdir(s.dir, 0o700); {
	case err == nil:
		// Only for a folder made just now: undo a strict umask.
		if err := os.Chmod(s.dir, 0o700); err != nil {
			return "", err
		}
	case !errors.Is(err, fs.ErrExist):
		return "", err
	}
	if err := s.checkDir(); err != nil {
		return "", err
	}
	// CreateTemp opens with O_EXCL, so it never follows a planted link.
	f, err := os.CreateTemp(s.dir, "p"+strconv.Itoa(s.pid)+"-*.html")
	if err != nil {
		return "", err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(f.Name())
			path = ""
		}
	}()
	if err := f.Chmod(0o600); err != nil {
		return "", err
	}
	if _, err := f.WriteString(page); err != nil {
		return "", err
	}
	return f.Name(), nil
}

// remove deletes the store's files whose owning pid satisfies drop. A folder
// that fails the check is left alone.
func (s *PageStore) remove(drop func(pid int) bool) {
	if s.checkDir() != nil {
		return
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		m := pageFileRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		if pid, err := strconv.Atoi(m[1]); err == nil && drop(pid) {
			os.Remove(filepath.Join(s.dir, e.Name()))
		}
	}
}

// running says whether process pid exists (Linux: /proc).
func running(pid int) bool {
	_, err := os.Stat("/proc/" + strconv.Itoa(pid))
	return err == nil
}

// Sweep is the startup cleanup: it deletes pages left by instances that are
// gone (a crash, a kill). A second running instance keeps its files.
func (s *PageStore) Sweep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.remove(func(pid int) bool { return pid == s.pid || !running(pid) })
}

// Close is the exit cleanup: it deletes this instance's pages and refuses any
// later write, including one already on its way.
func (s *PageStore) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.remove(func(pid int) bool { return pid == s.pid })
}

// PageOpener shows a local HTML file outside the app. Tests use a fake.
type PageOpener interface {
	OpenFile(path string) error
}

// XDGPageOpener runs `xdg-open <path>` with the path as one argument (no
// shell). It is called off the frame goroutine and may block.
type XDGPageOpener struct{}

// OpenFile implements PageOpener.
func (XDGPageOpener) OpenFile(path string) error {
	if !filepath.IsAbs(path) { // never readable as an option
		return errPageDir
	}
	return exec.Command("xdg-open", path).Run()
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
		if errors.Is(err, errPageDir) {
			what = "E: temporary folder is not private; nothing written"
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
