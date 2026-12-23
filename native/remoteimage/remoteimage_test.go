package remoteimage

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAddress(t *testing.T) {
	for in, want := range map[string]string{
		"https://a.example/x.png?u=1#top": "https://a.example/x.png?u=1",
		"http://a.example/x.png":          "https://a.example/x.png",
		"http://a.example:80/x.png":       "https://a.example/x.png",
		"https://a.example:443/x.png":     "https://a.example/x.png",
		"//a.example/x.png":               "https://a.example/x.png",
		" https://a.example/x.png\n":      "https://a.example/x.png",
		"https://[2606:4700::1111]/x.png": "https://[2606:4700::1111]/x.png",
		"https://a.example:8443/x.png":    "",
		"http://a.example:443/x.png":      "",
		"https://me:pw@a.example/x.png":   "",
		"ftp://a.example/x.png":           "",
		"file:///etc/passwd":              "",
		"javascript:alert(1)":             "",
		"data:image/png;base64,AAAA":      "",
		"cid:logo":                        "",
		"/x.png":                          "",
		"x.png":                           "",
		"https:///x.png":                  "",
		"":                                "",
		"https://a.example/" + strings.Repeat("x", maxAddress): "",
	} {
		got, ok := Address(in)
		if got != want || ok != (want != "") {
			t.Errorf("Address(%.60q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

func TestPublic(t *testing.T) {
	for _, s := range strings.Fields("1.1.1.1 93.184.216.34 2606:4700:4700::1111 ::ffff:1.1.1.1 64:ff9b::101:101") {
		if !public(netip.MustParseAddr(s)) {
			t.Errorf("%s is refused", s)
		}
	}
	for _, s := range strings.Fields("127.0.0.1 127.9.9.9 0.0.0.0 0.1.2.3 10.0.0.1 172.16.0.1 192.168.1.1 169.254.169.254 " +
		"100.64.0.1 192.0.2.1 198.18.0.1 203.0.113.9 224.0.0.1 240.0.0.1 255.255.255.255 " +
		"::1 :: fe80::1 fe80::1%eth0 fc00::1 fd12::1 ff02::1 2001:db8::1 fec0::1 2002:7f00:1:: " +
		"::ffff:127.0.0.1 ::ffff:192.168.1.1 64:ff9b::7f00:1 64:ff9b::c0a8:101 ::7f00:1") {
		if public(netip.MustParseAddr(s)) {
			t.Errorf("%s is allowed", s)
		}
	}
}

// testLoader talks to a TLS server on this computer, whatever the host name.
func testLoader(t *testing.T, limit int64, h http.HandlerFunc) *Loader {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	l := New(limit)
	tr := l.client.Transport.(*http.Transport)
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	l.dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	t.Cleanup(tr.CloseIdleConnections)
	return l
}

func TestGet(t *testing.T) {
	l := testLoader(t, 1<<30, func(w http.ResponseWriter, r *http.Request) {
		for _, name := range []string{"Cookie", "Referer", "Authorization", "Accept-Language"} {
			if v := r.Header.Get(name); v != "" {
				t.Errorf("%s: sends %s: %q", r.URL.Path, name, v)
			}
		}
		if ua := r.UserAgent(); ua != "Mozilla/5.0" {
			t.Errorf("sends user agent %q", ua)
		}
		http.SetCookie(w, &http.Cookie{Name: "id", Value: "1"})
		switch r.URL.Path {
		case "/ok":
			w.Write([]byte("picture"))
		case "/moved":
			http.Redirect(w, r, "http://b.example/ok", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/port":
			http.Redirect(w, r, "https://b.example:8443/ok", http.StatusFound)
		case "/file":
			http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
		case "/big":
			w.Write(make([]byte, MaxBytes+1))
		case "/endless":
			w.(http.Flusher).Flush()
			for b := make([]byte, 1<<20); ; {
				if _, err := w.Write(b); err != nil {
					return
				}
			}
		default:
			http.NotFound(w, r)
		}
	})
	for range 2 { // the second time with whatever the first left
		for path, ok := range map[string]bool{
			"/ok": true, "/moved": true, "/loop": false, "/port": false, "/file": false, "/big": false, "/endless": false, "/none": false,
		} {
			data, err := l.Get(t.Context(), "https://a.example"+path)
			if ok != (err == nil) || ok && !bytes.Equal(data, []byte("picture")) {
				t.Errorf("%s: %d bytes, %v", path, len(data), err)
			}
		}
	}
}

// Without the test's own dialer nothing on this computer is reached, neither by
// address, nor by name, nor after a redirect.
func TestGetPrivate(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()
	l := New(1 << 20)
	for _, a := range []string{"https://127.0.0.1/x", "https://localhost/x", "https://[::1]/x", "https://0.0.0.0/x"} {
		if _, err := l.Get(t.Context(), a); err == nil || !strings.Contains(err.Error(), errAddress.Error()) {
			t.Errorf("%s: %v", a, err)
		}
	}
	// The port is checked with the connection as well.
	port := netip.MustParseAddrPort(srv.Listener.Addr().String())
	if l.allowed(port) || l.allowed(netip.MustParseAddrPort("1.1.1.1:80")) || !l.allowed(netip.MustParseAddrPort("1.1.1.1:443")) {
		t.Error("wrong connections are allowed")
	}
	if hits.Load() != 0 {
		t.Error("the server was reached")
	}
}

func TestGetCancelled(t *testing.T) {
	stop := make(chan struct{})
	l := testLoader(t, 1<<30, func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-stop:
		}
	})
	defer close(stop)
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(20*time.Millisecond, cancel)
	start := time.Now()
	if _, err := l.Get(ctx, "https://a.example/x"); err == nil || time.Since(start) > 5*time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
}

// countedConn counts what was read from it.
type countedConn struct {
	net.Conn
	n *atomic.Int64
}

func (c countedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.n.Add(int64(n))
	return n, err
}

// Every byte counts, whatever comes of the request: a picture that is too big,
// an error page, a redirect. Once they are used up nothing is asked for.
func TestLimit(t *testing.T) {
	const limit = 12 << 20
	for _, path := range []string{"/endless", "/toobig", "/missing", "/moved", "/ok"} {
		t.Run(path[1:], func(t *testing.T) {
			var hits atomic.Int32
			var read atomic.Int64
			chunk := make([]byte, 256<<10)
			send := func(w http.ResponseWriter, n int) {
				for ; n > 0; n -= len(chunk) {
					if _, err := w.Write(chunk); err != nil {
						return
					}
				}
			}
			l := testLoader(t, limit, func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				switch r.URL.Path {
				case "/endless":
					w.(http.Flusher).Flush()
					send(w, 1<<40)
				case "/toobig":
					w.Header().Set("Content-Length", strconv.Itoa(64<<20))
					send(w, 64<<20)
				case "/missing":
					w.WriteHeader(http.StatusNotFound)
					send(w, 4<<20)
				case "/moved":
					w.Header().Set("Location", "/x")
					w.WriteHeader(http.StatusFound)
					send(w, 4<<20)
				default:
					send(w, 1<<20)
				}
			})
			dial := l.dial
			l.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
				c, err := dial(ctx, network, address)
				return countedConn{c, &read}, err
			}
			reached := false
			for range 400 {
				if _, err := l.Get(t.Context(), "https://a.example"+path); errors.Is(err, ErrLimit) {
					reached = true
					break
				}
			}
			before := hits.Load()
			_, err := l.Get(t.Context(), "https://b.example/ok")
			if n := read.Load(); n > limit || !reached && n > limit/2 {
				t.Errorf("read %d bytes of %d, limit reached: %v", n, limit, reached)
			}
			if !reached && (path == "/endless" || path == "/ok") {
				t.Error("the limit was never reached")
			}
			if reached && (!errors.Is(err, ErrLimit) || hits.Load() != before) {
				t.Errorf("asked again after the limit: %v", err)
			}
		})
	}
}

// Several at once share the limit.
func TestLimitShared(t *testing.T) {
	const limit = 6 << 20
	var read atomic.Int64
	l := testLoader(t, limit, func(w http.ResponseWriter, _ *http.Request) { w.Write(make([]byte, 3<<20)) })
	dial := l.dial
	l.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		c, err := dial(ctx, network, address)
		return countedConn{c, &read}, err
	}
	var wg sync.WaitGroup
	var got atomic.Int32
	for i := range 8 {
		wg.Go(func() {
			if _, err := l.Get(t.Context(), "https://a.example/"+strconv.Itoa(i)); err == nil {
				got.Add(1)
			} else if !errors.Is(err, ErrLimit) {
				t.Errorf("%v", err)
			}
		})
	}
	wg.Wait()
	if read.Load() > limit || got.Load() > 1 {
		t.Errorf("read %d bytes of %d, %d pictures", read.Load(), limit, got.Load())
	}
}
