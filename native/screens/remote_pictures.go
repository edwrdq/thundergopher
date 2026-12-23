package screens

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"maps"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/net/html"

	"github.com/edwrdq/thundergopher/native/htmlmail"
	"github.com/edwrdq/thundergopher/native/remoteimage"
)

// Pictures from the internet in the HTML view. Off unless the person switched
// them on (core.Settings.RemotePictures), and never in a junk folder.
//
// The sanitizer (cleanPage) stays as it is and lets no remote address through.
// Before it runs, markRemote puts a data: address that stands for the picture
// in the place of each remote one, and keeps the real addresses in a map
// outside the page.

// PictureLoader fetches one picture. It must be safe for concurrent use.
type PictureLoader func(ctx context.Context, address string) ([]byte, error)

// OpenPictures returns the loader for one message, which downloads at most
// limit bytes and then answers with remoteimage.ErrLimit.
type OpenPictures func(limit int64) PictureLoader

// SetPictureLoader sets how pictures are fetched. Without it none are.
func (a *App) SetPictureLoader(open OpenPictures) { a.pictures = open }

const (
	maxRemotePictures = 100      // fetched per message
	maxRemoteBytes    = 20 << 20 // downloaded per message, whatever comes of it
	remoteAtOnce      = 4
)

// mayFetch reports whether the pictures of m may be fetched.
func (a *App) mayFetch(m *messageView) bool {
	if a.pictures == nil || !a.settings.RemotePictures {
		return false
	}
	// Only in a folder known to be no junk folder. Without a list, or with one
	// that is being loaded again or belongs to another account, it is not known.
	// That is so for the list of all accounts, too.
	f, ok := a.folderInfo(m.folder)
	return ok && !a.foldersLoading && a.foldersOf != "" && sameAccount(m.acct, a.foldersOf) && !f.IsJunk()
}

// markRemote replaces the remote addresses of pictures in a message as
// received. The result still has to go through cleanPage. The map leads from
// what stands in their place to the https addresses, without those of pictures
// the message hides.
func markRemote(in string) (string, map[string]string) {
	var out []byte
	stands := map[string]string{} // by address
	remote := map[string]string{}
	// A message cannot guess what stands for a picture.
	id := rand.Text()
	z := html.NewTokenizer(strings.NewReader(in))
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			marked := string(append(out, z.Raw()...))
			if len(remote) > 0 {
				shown := shownPictures(marked)
				maps.DeleteFunc(remote, func(uri, _ string) bool { return !shown[uri] })
			}
			return marked, remote
		}
		start := len(out)
		out = append(out, z.Raw()...)
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		t := z.Token()
		if t.Data != "img" {
			continue
		}
		for i := range t.Attr {
			if t.Attr[i].Key != "src" {
				continue
			}
			// The first one counts, as in cleanPage.
			if address, ok := remoteimage.Address(t.Attr[i].Val); ok {
				uri := stands[address]
				if uri == "" {
					uri = "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte(id+strconv.Itoa(len(stands))))
					stands[address], remote[uri] = uri, address
				}
				t.Attr[i].Val = uri
				out = append(out[:start], t.String()...)
			}
			break
		}
	}
}

// remotePictures is the fetching for one page. The frame goroutine owns it.
type remotePictures struct {
	load   PictureLoader
	ctx    context.Context
	cancel context.CancelFunc
	asked  map[string]bool
	slots  chan struct{}
	wait   sync.WaitGroup
}

func newRemotePictures(load PictureLoader) *remotePictures {
	r := &remotePictures{load: load, asked: map[string]bool{}, slots: make(chan struct{}, remoteAtOnce)}
	r.ctx, r.cancel = context.WithCancel(context.Background())
	return r
}

// stopPictures ends the fetching for the open message for good. What is shown
// already stays.
func (a *App) stopPictures() {
	if r := a.reader.html.remote; r != nil {
		r.cancel()
	}
}

// fetchPictures starts fetching what the page has room for. Each picture is
// asked for once, whatever comes of it. It reports whether any was.
func (a *App) fetchPictures() (asked bool) {
	v := &a.reader.html
	r, page := v.remote, v.page
	if r == nil || r.ctx.Err() != nil || !a.mayFetch(a.msg) {
		return false
	}
	for _, address := range v.doc.Remote() {
		if r.asked[address] || len(r.asked) >= maxRemotePictures {
			continue
		}
		r.asked[address], asked = true, true
		r.wait.Add(1)
		go func() {
			defer r.wait.Done()
			select {
			case r.slots <- struct{}{}:
				defer func() { <-r.slots }()
			case <-r.ctx.Done():
				return
			}
			if r.ctx.Err() != nil {
				return
			}
			raw, err := r.load(r.ctx, address)
			if errors.Is(err, remoteimage.ErrLimit) {
				r.cancel() // no more for this message
			}
			if err != nil {
				return // the alternative text stays
			}
			pic, ok := htmlmail.NewPicture(raw)
			if !ok {
				return
			}
			a.post(func() {
				if v := &a.reader.html; v.page == page && a.settings.RemotePictures {
					page.SetPicture(address, pic)
					v.stale = true
				}
			})
		}()
	}
	return asked
}

// DemoPictures is for SetPictureLoader in demo mode. It uses no network: it
// draws the banner of the demo newsletter and knows no other picture.
func DemoPictures(int64) PictureLoader { return drawDemoBanner }

func drawDemoBanner(_ context.Context, address string) ([]byte, error) {
	if address != demoBannerURL {
		return nil, errNoPicture
	}
	m := image.NewNRGBA(image.Rect(0, 0, 560, 90))
	for y := range 90 {
		for x := range 560 {
			c := color.NRGBA{R: uint8(36 + x/8), G: uint8(71 + y/2), B: uint8(111 + x/6), A: 255}
			// A row of cog wheels.
			dx, dy := x%80-40, y-45
			if d := dx*dx + dy*dy; d < 30*30 && d > 12*12 {
				c = color.NRGBA{R: 214, G: 174, B: 92, A: 255}
			}
			m.SetNRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	err := png.Encode(&b, m)
	return b.Bytes(), err
}
