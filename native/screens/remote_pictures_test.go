package screens

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
	"github.com/edwrdq/thundergopher/native/remoteimage"
)

// pictureLog is a loader that records what is asked for.
type pictureLog struct {
	mu    sync.Mutex
	asked []string
	load  PictureLoader
}

func (l *pictureLog) open(int64) PictureLoader { return l.get }

func (l *pictureLog) get(ctx context.Context, address string) ([]byte, error) {
	l.mu.Lock()
	l.asked = append(l.asked, address)
	l.mu.Unlock()
	return l.load(ctx, address)
}

func (l *pictureLog) list() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Sorted(slices.Values(l.asked))
}

// settleHTML waits for the page and for all pictures.
func (h *composeHarness) settleHTML() {
	h.t.Helper()
	v := &h.a.reader.html
	h.wait(func() bool { return !v.loading })
	h.frame()
	if v.remote != nil {
		v.remote.wait.Wait()
	}
	h.a.drain()
	h.frame()
	h.frame()
}

func TestMarkRemote(t *testing.T) {
	in := `<p title="<img src='https://no.example/1'>">a &amp; b</p><!-- <img src="https://no.example/2"> -->` +
		`<IMG alt="x &quot; y" SRC=http://a.example/1.png src="https://no.example/3">` +
		`<img src="https://a.example/1.png"/><img src=' //b.example/2.png?a=1&amp;b=2 '>` +
		`<img src="data:image/png;base64,AAAA"><img src="cid:x"><img src="https://a.example:99/x"><img alt="none">` +
		`<script><img src="https://no.example/4"></script><a href="https://c.example/">c</a><table background="https://no.example/5">`
	marked, remote := markRemote(in)
	var got []string
	for uri, address := range remote {
		got = append(got, address)
		if !dataImage.MatchString(uri) {
			t.Errorf("the sanitizer would drop %q", uri)
		}
	}
	slices.Sort(got)
	if want := []string{"https://a.example/1.png", "https://b.example/2.png?a=1&b=2"}; !slices.Equal(got, want) {
		t.Fatalf("pictures %q, want %q", got, want)
	}
	clean := cleanPage(marked)
	if n := strings.Count(clean, ` src="data:`); n != 4 {
		t.Errorf("%d pictures after the sanitizer, want 4:\n%s", n, clean)
	}
	for _, s := range []string{"a.example/", "b.example", "no.example/2", "no.example/3", "no.example/4", "no.example/5"} {
		if strings.Contains(clean, s) {
			t.Errorf("%s is in the page", s)
		}
	}
	// Apart from the pictures the page is the one it always was.
	for uri := range remote {
		clean = strings.ReplaceAll(clean, ` src="`+uri+`"`, "")
	}
	if want := cleanPage(in); clean != want {
		t.Errorf("the rest changed:\n%s\n%s", clean, want)
	}
	// Two runs have nothing in common that a sender could write down.
	_, again := markRemote(in)
	for uri := range again {
		if remote[uri] != "" {
			t.Error("what stands for a picture can be guessed")
		}
	}
}

func FuzzMarkRemote(f *testing.F) {
	f.Add(`<img src="https://a.example/x">`)
	f.Add(newsletterHTML)
	f.Add(`<svg><style><img src=//a.example/x></style></svg><img src=http://b.example/`)
	f.Fuzz(func(t *testing.T, in string) {
		marked, remote := markRemote(in)
		clean := cleanPage(marked)
		for uri := range remote {
			clean = strings.ReplaceAll(clean, uri, "")
		}
		if i := strings.Index(clean, ` src="http`); i >= 0 && !strings.Contains(cleanPage(in), ` src="http`) {
			t.Errorf("a remote address got through: %q", clean[i:])
		}
	})
}

// By default nothing is asked for, in either view.
func TestRemotePicturesOff(t *testing.T) {
	h := newComposeHarness(t)
	log := &pictureLog{load: drawDemoBanner}
	h.a.SetPictureLoader(log.open)
	h.newsletter()
	h.keys("H")
	h.settleHTML()
	if v := &h.a.reader.html; !v.shown() || v.remote != nil || v.marker() != HTMLViewMarker {
		t.Errorf("shown %v, marker %q", v.shown(), v.marker())
	}
	if got := log.list(); len(got) != 0 {
		t.Errorf("asked for %q", got)
	}
}

func TestRemotePicturesOn(t *testing.T) {
	h := newComposeHarness(t)
	log := &pictureLog{load: drawDemoBanner}
	h.a.SetPictureLoader(log.open)
	h.a.settings.RemotePictures = true
	h.newsletter()
	if got := log.list(); len(got) != 0 {
		t.Fatalf("plain text asked for %q", got)
	}
	h.keys("H")
	h.settleHTML()
	v := &h.a.reader.html
	// Not the tracking pixel, which the newsletter has as well.
	if got := log.list(); !slices.Equal(got, []string{demoBannerURL}) {
		t.Fatalf("asked for %q", got)
	}
	if len(v.doc.Remote()) != 0 || v.stale || v.marker() != HTMLViewRemoteMarker {
		t.Errorf("still wants %q, stale %v, marker %q", v.doc.Remote(), v.stale, v.marker())
	}
	// Another width lays out again but asks for nothing again.
	v.width--
	h.settleHTML()
	if n := len(log.list()); n != 1 {
		t.Errorf("asked %d times", n)
	}
	// The page for the browser stays without them.
	if strings.Contains(cleanPage(h.a.msg.html), "images.example.org") {
		t.Error("the browser page has a remote address")
	}
}

func TestRemotePicturesFail(t *testing.T) {
	h := newComposeHarness(t)
	for name, load := range map[string]PictureLoader{
		"error":   func(context.Context, string) ([]byte, error) { return nil, errors.New("offline") },
		"no data": func(context.Context, string) ([]byte, error) { return nil, nil },
		"no picture": func(context.Context, string) ([]byte, error) {
			return []byte("<html>not found</html>"), nil
		},
	} {
		log := &pictureLog{load: load}
		h.a.SetPictureLoader(log.open)
		h.a.settings.RemotePictures = true
		h.newsletter()
		h.keys("H")
		h.settleHTML()
		h.frame()
		if v := &h.a.reader.html; !v.shown() || len(v.doc.Remote()) != 1 || len(log.list()) != 1 {
			t.Errorf("%s: shown %v, asked for %q", name, v.shown(), log.list())
		}
		h.keys("H")
	}
}

// Closing the message stops what is on its way, and a late answer is ignored.
func TestRemotePicturesClosed(t *testing.T) {
	h := newComposeHarness(t)
	started := make(chan struct{})
	h.a.SetPictureLoader((&pictureLog{load: func(ctx context.Context, address string) ([]byte, error) {
		close(started)
		<-ctx.Done()
		return drawDemoBanner(ctx, address)
	}}).open)
	h.a.settings.RemotePictures = true
	h.newsletter()
	h.keys("H")
	v := &h.a.reader.html
	h.wait(func() bool { return v.remote != nil })
	h.frame()
	<-started
	r := v.remote
	h.a.closeMessage()
	r.wait.Wait() // hangs when the request is not stopped
	h.a.drain()
	if v.page != nil || v.stale {
		t.Error("a late picture changed the view")
	}
}

func TestRemotePicturesNotInJunk(t *testing.T) {
	h := newComposeHarness(t)
	h.a.SetPictureLoader(DemoPictures)
	h.settleAll()
	h.a.folders = []mail.FolderInfo{{Name: "INBOX", Role: mail.RoleInbox}, {Name: "Bulk", Role: mail.RoleJunk}}
	h.a.settings.RemotePictures = true
	me := h.a.active
	if !h.a.mayFetch(&messageView{acct: me, folder: "INBOX"}) || h.a.mayFetch(&messageView{acct: me, folder: "Bulk"}) {
		t.Error("junk is not told apart")
	}
	h.a.settings.RemotePictures = false
	if h.a.mayFetch(&messageView{acct: me, folder: "INBOX"}) {
		t.Error("fetches though switched off")
	}
}

// The setting opens HTML mail in the HTML view; H still switches, and mail
// without HTML stays plain text.
func TestHTMLViewSetting(t *testing.T) {
	h := newComposeHarness(t)
	h.a.settings.HTMLView = true
	h.newsletter()
	h.settleHTML()
	v := &h.a.reader.html
	if !v.shown() || v.doc == nil {
		t.Fatal("not in the HTML view")
	}
	if h.r.Source().Focused(v) {
		t.Error("took the keyboard from the list")
	}
	h.keys("H")
	h.frame()
	if v.on {
		t.Error("H did not go back to plain text")
	}
	for i, it := range h.a.items {
		if !it.Divider && h.a.mails[it.Index].UID != demoNewsletterUID {
			h.a.openItem(i)
			h.settleAll()
			h.settleHTML()
			if h.a.msg.html == "" {
				if v.on {
					t.Error("mail without HTML opened in the HTML view")
				}
				return
			}
		}
	}
	t.Error("no mail without HTML")
}

func TestReadingSwitches(t *testing.T) {
	h := newComposeHarness(t)
	h.settleAll()
	h.a.view = viewSettings
	h.settleAll()
	h.frame()
	s := &h.a.set
	if s.markRead.Checked || s.htmlView.Checked || s.pictures.Checked {
		t.Fatal("a switch is on by default")
	}
	s.htmlView.Checked, s.pictures.Checked = true, true
	h.frame()
	h.wait(func() bool {
		st, _ := h.a.be.LoadSettings()
		return st.HTMLView && st.RemotePictures && !st.MarkReadOnOpen
	})
	s.pictures.Checked = false
	h.frame()
	h.wait(func() bool {
		st, _ := h.a.be.LoadSettings()
		return st.HTMLView && !st.RemotePictures
	})
}

// Every spam folder counts, not only the one with the role.
func TestRemotePicturesEveryJunkFolder(t *testing.T) {
	h := newComposeHarness(t)
	h.a.SetPictureLoader(DemoPictures)
	h.settleAll()
	h.a.settings.RemotePictures = true
	h.wait(func() bool { return len(h.a.folders) > 0 })
	may := func(f mail.FolderInfo) bool {
		h.a.folders = []mail.FolderInfo{{Name: "INBOX", Role: mail.RoleInbox}, {Name: "Junk", Role: mail.RoleJunk}, f}
		return h.a.mayFetch(&messageView{acct: h.a.active, folder: f.Name})
	}
	for _, name := range []string{"Spam", "spam", "INBOX.Spam", "INBOX/Junk E-mail", "Spam/2024", "Old/Bulk Mail", "[Gmail]/Spam", "SpamBox", "Courrier indésirable"} {
		if may(mail.FolderInfo{Name: name}) {
			t.Errorf("fetches in %q", name)
		}
	}
	if may(mail.FolderInfo{Name: "Verdacht", Junk: true}) {
		t.Error("fetches in a folder the server marks as junk")
	}
	for _, name := range []string{"Projects", "Receipts/2024", "Newsletters"} {
		if !may(mail.FolderInfo{Name: name}) {
			t.Errorf("does not fetch in %q", name)
		}
	}
}

// Without a folder list nobody knows whether a message is junk.
func TestRemotePicturesNoFolderList(t *testing.T) {
	setup := func(t *testing.T) (*composeHarness, *recBackend, *pictureLog) {
		h, be := newRecHarness(t)
		log := &pictureLog{load: drawDemoBanner}
		h.a.SetPictureLoader(log.open)
		h.a.settings.RemotePictures = true
		return h, be, log
	}
	open := func(h *composeHarness) {
		h.newsletter()
		h.keys("H")
		h.settleHTML()
		if !h.a.reader.html.shown() {
			h.t.Error("no HTML view")
		}
	}
	t.Run("there", func(t *testing.T) {
		h, _, log := setup(t)
		if open(h); len(log.list()) != 1 {
			t.Errorf("asked for %q", log.list())
		}
	})
	t.Run("missing", func(t *testing.T) {
		h, _, log := setup(t)
		h.a.dropFolders()
		if open(h); len(log.list()) != 0 {
			t.Errorf("asked for %q", log.list())
		}
	})
	t.Run("failed", func(t *testing.T) {
		h, be, log := setup(t)
		be.errs["ListFolders"] = []error{errors.New("offline")}
		h.a.loadFolders()
		h.idle()
		if open(h); len(log.list()) != 0 {
			t.Errorf("asked for %q", log.list())
		}
	})
	t.Run("reloading", func(t *testing.T) {
		h, _, log := setup(t)
		h.a.foldersLoading = true // and the old list is still there
		if open(h); len(log.list()) != 0 {
			t.Errorf("asked for %q", log.list())
		}
	})
	t.Run("not in it", func(t *testing.T) {
		h, _, log := setup(t)
		h.a.folders = []mail.FolderInfo{{Name: "Projects"}}
		if open(h); len(log.list()) != 0 {
			t.Errorf("asked for %q", log.list())
		}
	})
	t.Run("other account", func(t *testing.T) {
		h, _, log := setup(t)
		h.a.foldersOf = "someone@example.org"
		if open(h); len(log.list()) != 0 {
			t.Errorf("asked for %q", log.list())
		}
	})
}

// wanted shows a message with pictures on and returns the names of those asked
// for. In parts %s is a picture's src attribute.
func (h *composeHarness) wanted(parts []string) (names []string) {
	h.t.Helper()
	log := &pictureLog{load: func(context.Context, string) ([]byte, error) { return nil, errNoPicture }}
	h.a.SetPictureLoader(log.open)
	h.a.settings.RemotePictures = true
	h.wait(func() bool { return len(h.a.folders) > 0 })
	var b strings.Builder
	for i, p := range parts {
		b.WriteString(strings.ReplaceAll(p, "%s", `src="https://a.example/`+strconv.Itoa(i)+`"`))
	}
	h.showHTML(b.String())
	h.settleHTML()
	for i := range parts {
		if slices.Contains(log.list(), "https://a.example/"+strconv.Itoa(i)) {
			names = append(names, parts[i])
		}
	}
	return names
}

// What the message itself hides is never asked for, whichever element does it.
func TestRemotePicturesHidden(t *testing.T) {
	hidden := []string{
		`<img %s style="visibility:hidden">`,
		`<img %s style="visibility: collapse">`,
		`<img %s style="VISIBILITY : Hidden ! important; color:red">`,
		`<img %s style="visi/**/bility:hidden;visibility:/* x */hidden">`,
		`<img %s style="v\69sibility:hidden">`,
		`<img %s style="opacity:0">`,
		`<img %s style="opacity:0.0">`,
		`<img %s style="opacity:0%">`,
		`<img %s style="opacity:.01">`,
		`<img %s hidden>`,
		`<img %s HIDDEN="hidden" width="50" height="50">`,
		`<img %s style="max-width:1px">`,
		`<img %s style="max-width:0">`,
		`<img %s style="max-height:1px">`,
		`<img %s style="width:0%">`,
		`<img %s style="width:0.1em">`,
		`<img %s width="0%">`,
		`<img %s width="0">`,
		`<img %s style="height:0%">`,
		`<img %s width="80" height="80" style="max-width:.5pt">`,
		`<div style="visibility:hidden"><p><img %s></p></div>`,
		`<div style="opacity:0"><p><img %s style="opacity:1"></p></div>`,
		`<div hidden><p><img %s></p></div>`,
		`<div style="max-width:1px"><img %s></div>`,
		`<div style="width:0%"><img %s></div>`,
		`<div style="max-height:0;overflow:hidden"><a href="https://b.example/"><img %s></a></div>`,
		`<table style="visibility:hidden"><tr><td><img %s></td></tr></table>`,
		`<table><tr style="opacity:0"><td><img %s></td></tr></table>`,
		`<table><tr><td style="max-width:1px"><img %s></td></tr></table>`,
		`<table width="0%"><tr><td><img %s></td></tr></table>`,
		`<div style="visibility:hidden"><p>an open paragraph<img %s></div>`,
		`<div style="display:none"><img %s style="display:block"></div>`,
	}
	h := newComposeHarness(t)
	h.settleAll()
	for _, p := range h.wanted(hidden) {
		t.Errorf("asked for %s", p)
	}
}

// Hiding stops where its element ends, and usual mail is not mistaken for it.
func TestRemotePicturesNotHidden(t *testing.T) {
	shown := []string{
		`<img %s>`,
		`<div style="visibility:hidden">x</div><img %s>`,
		`<div hidden>x</div><p><img %s></p>`,
		`<div style="visibility:hidden"><img %s style="visibility:visible"></div>`,
		`<img %s style="opacity:0.9">`,
		`<img %s style="width:100%;max-width:600px" width="600">`,
		`<img %s width="1" style="width:100%;height:auto">`,
		`<table style="width:1px;min-width:100%"><tr><td><img %s></td></tr></table>`,
		`<table><tr><td width="1"><img %s width="24" height="24"></td></tr></table>`,
		`<table width="100%" height="0"><tr><td style="width:1%"><img %s></td></tr></table>`,
		`<div style="font-size:0;line-height:0"><img %s></div>`,
		`<p title="visibility:hidden" style="font-family:'opacity:0'"><img %s></p>`,
	}
	h := newComposeHarness(t)
	h.settleAll()
	got := h.wanted(shown)
	for _, p := range shown {
		if !slices.Contains(got, p) {
			t.Errorf("did not ask for %s", p)
		}
	}
}

// manyPictures is a page with n pictures.
func manyPictures(n int) (parts []string) {
	for range n {
		parts = append(parts, `<img %s>`)
	}
	return parts
}

// When the loader has used up its bytes, nothing more is asked for.
func TestRemotePicturesLimit(t *testing.T) {
	h := newComposeHarness(t)
	h.settleAll()
	h.wait(func() bool { return len(h.a.folders) > 0 })
	var limit int64
	var asked atomic.Int32
	h.a.SetPictureLoader(func(n int64) PictureLoader {
		limit = n
		return func(context.Context, string) ([]byte, error) {
			// Each is too big, so it is thrown away, but it was downloaded.
			if int64(asked.Add(1))*remoteimage.MaxBytes > n {
				return nil, remoteimage.ErrLimit
			}
			return nil, errors.New("too big")
		}
	})
	h.a.settings.RemotePictures = true
	h.showHTML(strings.Join(func() (l []string) {
		for i := range 60 {
			l = append(l, `<img src="https://a.example/`+strconv.Itoa(i)+`">`)
		}
		return l
	}(), ""))
	h.settleHTML()
	if limit != 20<<20 {
		t.Errorf("the limit is %d bytes", limit)
	}
	if n := asked.Load(); n < 4 || n > 4+remoteAtOnce {
		t.Errorf("asked for %d pictures, want it to end after 5", n)
	}
}

// Switching the setting off stops the open message too: what is on its way is
// cancelled and what waits is never asked for.
func TestRemotePicturesSwitchedOff(t *testing.T) {
	setup := func(t *testing.T) (*composeHarness, *recBackend, *pictureLog, chan error) {
		h, be := newRecHarness(t)
		ended := make(chan error, 100)
		log := &pictureLog{load: func(ctx context.Context, address string) ([]byte, error) {
			select {
			case <-ctx.Done():
				ended <- ctx.Err()
			case <-time.After(300 * time.Millisecond):
				ended <- nil
			}
			return drawDemoBanner(ctx, demoBannerURL)
		}}
		h.a.SetPictureLoader(log.open)
		h.a.updateSettings(func(st *core.Settings) { st.RemotePictures = true }, nil)
		h.wait(func() bool { return h.a.settings.RemotePictures })
		return h, be, log, ended
	}
	page := func() string {
		return strings.ReplaceAll(strings.Join(manyPictures(12), "#"), "%s", `src="https://a.example/#"`)
	}
	number := func(s string) string {
		for i := 0; strings.Contains(s, "/#"); i++ {
			s = strings.Replace(s, "/#", "/"+strconv.Itoa(i), 1)
		}
		return s
	}
	check := func(t *testing.T, h *composeHarness, r *remotePictures, log *pictureLog, ended chan error) {
		t.Helper()
		r.wait.Wait()
		h.a.drain()
		h.frame()
		h.frame()
		if n := len(log.list()); n != remoteAtOnce {
			t.Errorf("asked for %d pictures, want the %d that had begun", n, remoteAtOnce)
		}
		for range len(ended) {
			if err := <-ended; err == nil {
				t.Error("a request was not cancelled")
			}
		}
		v := &h.a.reader.html
		v.width-- // laid out again
		h.frame()
		r.wait.Wait()
		if n := len(log.list()); n != remoteAtOnce {
			t.Errorf("asked for %d after another layout", n)
		}
	}
	start := func(h *composeHarness, log *pictureLog) *remotePictures {
		h.showHTML(number(page()))
		h.wait(func() bool { return len(log.list()) == remoteAtOnce })
		return h.a.reader.html.remote
	}
	t.Run("settings", func(t *testing.T) {
		h, _, log, ended := setup(t)
		r := start(h, log)
		h.a.view = viewSettings
		h.frame()
		h.a.set.pictures.Checked = false
		h.frame()
		check(t, h, r, log, ended)
	})
	t.Run("save fails", func(t *testing.T) {
		h, be, log, ended := setup(t)
		r := start(h, log)
		be.errs["SaveSettings"] = []error{errors.New("disk full")}
		h.a.view = viewSettings
		h.frame()
		h.a.set.pictures.Checked = false
		h.frame()
		check(t, h, r, log, ended)
	})
	t.Run("elsewhere", func(t *testing.T) { // the wizard, or another load
		h, _, log, ended := setup(t)
		r := start(h, log)
		h.a.updateSettings(func(st *core.Settings) { st.RemotePictures = false }, nil)
		h.wait(func() bool { return !h.a.settings.RemotePictures })
		check(t, h, r, log, ended)
	})
	t.Run("while the page is made", func(t *testing.T) {
		h, _, log, _ := setup(t)
		h.a.msg = newMessageView(&mail.Message{RawHTML: number(page())})
		h.a.msg.acct, h.a.msg.folder = h.a.active, inboxName
		h.a.reader.reset()
		h.a.showHTML(false)
		h.a.updateSettings(func(st *core.Settings) { st.RemotePictures = false }, nil)
		time.Sleep(50 * time.Millisecond) // both answers are waiting now
		h.settleHTML()
		if n := len(log.list()); n != 0 {
			t.Errorf("asked for %d pictures", n)
		}
	})
}

// Two changes at once must not undo each other: an older one could switch the
// pictures on again.
func TestSettingsChangesDoNotCross(t *testing.T) {
	h, _ := newRecHarness(t)
	for i := range 100 {
		on := i%2 == 0
		h.a.updateSettings(func(st *core.Settings) { time.Sleep(time.Millisecond); st.MarkReadOnOpen = on }, nil)
		h.a.updateSettings(func(st *core.Settings) { st.RemotePictures = on }, nil)
		want := func(st core.Settings) bool { return st.MarkReadOnOpen == on && st.RemotePictures == on }
		if !h.eventually(func() bool { st, _ := h.a.be.LoadSettings(); return want(st) && want(h.a.settings) }) {
			t.Fatalf("round %d: %+v", i, h.a.settings)
		}
	}
}
