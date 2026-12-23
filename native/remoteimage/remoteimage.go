// Package remoteimage fetches the pictures of a message from the internet, for
// people who switched that on. It is the only code of the HTML view that uses
// the network.
//
// The addresses come from the sender of a message, so they are hostile input.
// Only https on its usual port is used, only public addresses are connected to
// (a message must not reach a router or a service on this computer), and
// nothing is sent along that says more than the request itself: no cookies, no
// referrer, no stored state. The size of a picture, the time it may take and
// what is downloaded for a message are limited. What comes back is bytes for a picture decoder and nothing else.
//
// What a sender still learns is that the message was opened, when, and from
// which IP address. That is why it is off by default.
package remoteimage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	// MaxBytes is the largest picture that is fetched.
	MaxBytes = 5 << 20

	maxAddress   = 8 << 10
	maxRedirects = 5
	timeout      = 20 * time.Second

	readBuffer = 256 << 10
	readMost   = 16 << 10
)

var (
	errAddress = errors.New("remoteimage: address not allowed")
	errTooBig  = errors.New("remoteimage: the picture is too big")

	// ErrLimit is what Get returns once the loader has used up its bytes.
	ErrLimit = errors.New("remoteimage: download limit reached")
)

// Loader fetches pictures. It is safe for concurrent use.
type Loader struct {
	client *http.Client
	// allowed decides on every connection, after the name was looked up.
	allowed func(netip.AddrPort) bool
	left    atomic.Int64 // bytes that may still be read
	spent   atomic.Bool
	dial    func(ctx context.Context, network, address string) (net.Conn, error)
}

// New returns a Loader that downloads at most limit bytes. It opens no
// connection.
func New(limit int64) *Loader {
	l := &Loader{allowed: func(a netip.AddrPort) bool { return a.Port() == 443 && public(a.Addr()) }}
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		// Checked here and not on the name, which may have any address by the
		// time of the connection.
		Control: func(_, address string, _ syscall.RawConn) error {
			a, err := netip.ParseAddrPort(address)
			if err != nil || !l.allowed(a) {
				return errAddress
			}
			return nil
		},
	}
	l.left.Store(limit)
	l.dial = dialer.DialContext
	l.client = &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:                  nil, // it would hide the address from the check
			DialContext:            l.connect,
			ForceAttemptHTTP2:      true,
			TLSHandshakeTimeout:    10 * time.Second,
			ResponseHeaderTimeout:  10 * time.Second,
			MaxResponseHeaderBytes: 64 << 10,
			MaxConnsPerHost:        4,
			IdleConnTimeout:        5 * time.Second,
			DisableCompression:     true,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return errors.New("remoteimage: too many redirects")
			}
			u, ok := Address(req.URL.String())
			if !ok {
				return errAddress
			}
			req.URL, _ = url.Parse(u)
			req.Host = ""
			req.Header.Del("Referer")
			return nil
		},
	}
	return l
}

// connect opens a connection whose bytes count towards the limit. Counting here
// and not in the pictures leaves nothing out: not what is thrown away, nor
// error pages, redirects and headers.
func (l *Loader) connect(ctx context.Context, network, address string) (net.Conn, error) {
	c, err := l.dial(ctx, network, address)
	if err != nil {
		return nil, err
	}
	// What the system takes in before it is read is not counted, so not much.
	if t, ok := c.(*net.TCPConn); ok {
		_ = t.SetReadBuffer(readBuffer)
	}
	return &conn{c, l}, nil
}

// conn is a connection of a Loader.
type conn struct {
	net.Conn
	l *Loader
}

// Read sets the bytes aside before it reads them, so that several connections
// together stay within the limit.
func (c *conn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return c.Conn.Read(p)
	}
	n := int64(min(len(p), readMost))
	for {
		left := c.l.left.Load()
		n = min(n, left)
		if n <= 0 {
			c.l.spent.Store(true)
			return 0, ErrLimit
		}
		if c.l.left.CompareAndSwap(left, left-n) {
			break
		}
	}
	got, err := c.Conn.Read(p[:n])
	c.l.left.Add(n - int64(got))
	return got, err
}

// Address returns the https address to fetch the picture with address s from.
// It is false for an address that is not fetched. Plain http becomes https.
func Address(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) > maxAddress {
		return "", false
	}
	if strings.HasPrefix(s, "//") {
		s = "https:" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.User != nil || u.Opaque != "" || u.Hostname() == "" {
		return "", false
	}
	switch port := u.Port(); u.Scheme {
	case "http":
		if port != "" && port != "80" {
			return "", false
		}
	case "https":
		if port != "" && port != "443" {
			return "", false
		}
	default:
		return "", false
	}
	u.Scheme = "https"
	u.Host = strings.TrimSuffix(strings.TrimSuffix(u.Host, ":80"), ":443")
	u.Fragment, u.RawFragment = "", ""
	return u.String(), true
}

// Get fetches the picture at address. When the bytes of the loader are used up
// it returns ErrLimit, and from then on it asks for nothing.
func (l *Loader) Get(ctx context.Context, address string) ([]byte, error) {
	if l.spent.Load() {
		return nil, ErrLimit
	}
	data, err := l.get(ctx, address)
	if err != nil && l.spent.Load() {
		return nil, ErrLimit
	}
	return data, err
}

func (l *Loader) get(ctx context.Context, address string) ([]byte, error) {
	u, ok := Address(address)
	if !ok {
		return nil, errAddress
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, errAddress
	}
	// Go's own name is refused by some servers. This one says nothing about the
	// app or the system.
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Accept", "image/png,image/jpeg,image/gif,image/webp")
	resp, err := l.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("remoteimage: status %d", resp.StatusCode)
	}
	if resp.ContentLength > MaxBytes {
		return nil, errTooBig
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxBytes {
		return nil, errTooBig
	}
	return data, nil
}

// notPublic are the ranges for special use that netip has no method for.
var notPublic = func() (l []netip.Prefix) {
	for _, s := range strings.Fields("0.0.0.0/8 100.64.0.0/10 192.0.0.0/24 192.0.2.0/24 192.88.99.0/24 " +
		"198.18.0.0/15 198.51.100.0/24 203.0.113.0/24 240.0.0.0/4 " +
		"::/96 64:ff9b:1::/48 100::/64 2001::/23 2001:db8::/32 2002::/16 3fff::/20 5f00::/16 fec0::/10") {
		l = append(l, netip.MustParsePrefix(s))
	}
	return l
}()

// nat64 addresses hold an IPv4 address in their last four bytes.
var nat64 = netip.MustParsePrefix("64:ff9b::/96")

// public reports whether a is an address on the internet.
func public(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	if nat64.Contains(a) {
		b := a.As16()
		a = netip.AddrFrom4([4]byte(b[12:]))
	}
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(a) {
			return false
		}
	}
	return true
}
