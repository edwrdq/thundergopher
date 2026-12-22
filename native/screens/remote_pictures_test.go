package screens

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/edwrdq/thundergopher/mail"
)

// pictureLog is a loader that records what is asked for.
type pictureLog struct {
	mu    sync.Mutex
	asked []string
	load  PictureLoader
}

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
	log := &pictureLog{load: DemoPictures}
	h.a.SetPictureLoader(log.get)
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
	log := &pictureLog{load: DemoPictures}
	h.a.SetPictureLoader(log.get)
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
		h.a.SetPictureLoader(log.get)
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
	h.a.SetPictureLoader(func(ctx context.Context, address string) ([]byte, error) {
		close(started)
		<-ctx.Done()
		return DemoPictures(ctx, address)
	})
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
	if !h.a.mayFetch(&messageView{folder: "INBOX"}) || h.a.mayFetch(&messageView{folder: "Bulk"}) {
		t.Error("junk is not told apart")
	}
	h.a.settings.RemotePictures = false
	if h.a.mayFetch(&messageView{folder: "INBOX"}) {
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
