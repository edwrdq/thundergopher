package remoteimage

import (
	"bytes"
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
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
func testLoader(t *testing.T, h http.HandlerFunc) *Loader {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	l := New()
	tr := l.client.Transport.(*http.Transport)
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	t.Cleanup(tr.CloseIdleConnections)
	return l
}

func TestGet(t *testing.T) {
	l := testLoader(t, func(w http.ResponseWriter, r *http.Request) {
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
	l := New()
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
	l := testLoader(t, func(_ http.ResponseWriter, r *http.Request) {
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
