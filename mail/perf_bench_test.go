package mail

// Offline benchmarks for docs/perf.md. Everything runs against an in-process
// IMAP server (imapmemserver) on 127.0.0.1 with a throwaway self-signed cert
// and a made-up user/password. No real server, keyring or config is touched.
// Network RTT is ~0 here, so these measure CPU/alloc/handshake cost only.

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"io"
	"math/big"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
	gomail "github.com/emersion/go-message/mail"
	"github.com/microcosm-cc/bluemonday"
)

const (
	benchUser = "bench@example.test"
	benchPass = "bench-only-not-a-secret"
)

type discardLogger struct{}

func (discardLogger) Printf(string, ...any) {}

type countConn struct {
	net.Conn
	n *atomic.Int64
}

func (c countConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.n.Add(int64(n))
	return n, err
}

type countListener struct {
	net.Listener
	n *atomic.Int64
}

func (l countListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return countConn{c, l.n}, nil
}

func selfSigned(tb testing.TB) tls.Certificate {
	tb.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		tb.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		tb.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// newsletterHTML builds a realistic marketing newsletter (tables, inline
// styles, <style>, links, images) of roughly targetKB kilobytes.
func newsletterHTML(targetKB int) string {
	var sb strings.Builder
	sb.WriteString(`<!DOCTYPE html><html><head><meta charset="utf-8"><title>Weekly digest</title>
<style>body{margin:0;font-family:Arial,sans-serif}.card{border:1px solid #ddd;padding:12px}a{color:#0a58ca}</style></head>
<body style="background:#f4f4f4"><table width="100%" cellpadding="0" cellspacing="0" style="max-width:640px;margin:auto;background:#fff">`)
	i := 0
	for sb.Len() < targetKB*1024 {
		i++
		fmt.Fprintf(&sb, `<tr><td class="card" style="padding:16px;border-bottom:1px solid #eee">
<h2 style="margin:0 0 8px;font-size:18px;color:#222">Story %d: lorem ipsum dolor sit amet</h2>
<img src="https://img.example.test/p/%d.jpg" width="600" height="300" alt="story %d" style="display:block;width:100%%">
<p style="font-size:14px;line-height:1.5;color:#444">Consectetur adipiscing elit, sed do eiusmod tempor incididunt ut labore et dolore magna aliqua. Ut enim ad minim veniam, quis nostrud exercitation <b>ullamco</b> laboris nisi ut aliquip ex ea commodo consequat.</p>
<ul><li><a href="https://example.test/r?id=%d&amp;utm_source=nl&amp;utm_medium=email">Read more</a></li><li><a href="https://example.test/share/%d" onclick="track(%d)">Share</a></li></ul>
<script>track(%d)</script></td></tr>`, i, i, i, i, i, i, i)
	}
	sb.WriteString(`</table></body></html>`)
	return sb.String()
}

func multipartMessage(from, subject string, date time.Time, html string) []byte {
	const b = "BOUNDARY-bench-0001"
	var m bytes.Buffer
	fmt.Fprintf(&m, "From: %s <sender@example.test>\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <%d@example.test>\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=%s\r\n\r\n",
		from, benchUser, subject, date.Format(time.RFC1123Z), date.UnixNano(), b)
	fmt.Fprintf(&m, "--%s\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nPlain text version of the newsletter.\r\n", b)
	fmt.Fprintf(&m, "--%s\r\nContent-Type: text/html; charset=utf-8\r\n\r\n%s\r\n--%s--\r\n", b, strings.ReplaceAll(html, "\n", "\r\n"), b)
	return m.Bytes()
}

type benchServer struct {
	acct  Account
	bytes *atomic.Int64 // server -> client bytes
}

// startServer starts a TLS IMAP server with nmsg messages of ~bodyKB HTML each.
func startServer(tb testing.TB, nmsg, bodyKB int) benchServer {
	tb.Helper()
	html := newsletterHTML(bodyKB)
	now := time.Now()
	raws := make([][]byte, nmsg)
	for i := range raws {
		// Arrival order: higher sequence number / UID = newer message.
		d := now.Add(-time.Duration(nmsg-1-i) * time.Minute).Truncate(time.Second)
		raws[i] = multipartMessage(fmt.Sprintf("Sender %d", i%7), fmt.Sprintf("Newsletter issue %d", i), d, html)
	}
	return startServerRaw(tb, raws...)
}

// startServerRaw starts a TLS IMAP server whose INBOX holds the given raw
// RFC 5322 messages, UIDs 1..n in order.
func startServerRaw(tb testing.TB, raws ...[]byte) benchServer {
	tb.Helper()
	mem := imapmemserver.New()
	u := imapmemserver.NewUser(benchUser, benchPass)
	if err := u.Create("INBOX", nil); err != nil {
		tb.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	for i, raw := range raws {
		d := now.Add(-time.Duration(len(raws)-1-i) * time.Minute)
		_, err := u.Append("INBOX", bytesLiteral{bytes.NewReader(raw), int64(len(raw))}, &imap.AppendOptions{Time: d})
		if err != nil {
			tb.Fatal(err)
		}
	}
	mem.AddUser(u)

	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		Caps:   imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapIMAP4rev2: {}},
		Logger: discardLogger{},
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		tb.Fatal(err)
	}
	var sent atomic.Int64
	tlsLn := tls.NewListener(countListener{ln, &sent}, &tls.Config{Certificates: []tls.Certificate{selfSigned(tb)}})
	go srv.Serve(tlsLn)
	tb.Cleanup(func() { srv.Close() })
	return benchServer{
		acct:  Account{Host: ln.Addr().String(), User: benchUser, Pass: benchPass},
		bytes: &sent,
	}
}

type bytesLiteral struct {
	io.Reader
	n int64
}

func (l bytesLiteral) Size() int64 { return l.n }

// ---- sanitizer ----

func BenchmarkSanitizeHTML_PolicyBuiltOnce_40KB(b *testing.B) {
	html := newsletterHTML(40)
	b.SetBytes(int64(len(html)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = htmlPolicy.Sanitize(html) // package-level policy from message.go
	}
}

func BenchmarkSanitizeHTML_PolicyBuiltPerCall_40KB(b *testing.B) {
	html := newsletterHTML(40)
	b.SetBytes(int64(len(html)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p := bluemonday.UGCPolicy() // same config as message.go, rebuilt each call
		p.AllowStyling()
		p.AllowDataURIImages()
		p.AllowUnsafe(true)
		p.AllowElements("style")
		_ = p.Sanitize(html)
	}
}

func BenchmarkBuildPolicyOnly(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p := bluemonday.UGCPolicy()
		p.AllowStyling()
		p.AllowDataURIImages()
		p.AllowUnsafe(true)
		p.AllowElements("style")
	}
}

// ---- MIME parse (same loop as Open, minus the network fetch) ----

func BenchmarkParseMIME_AlternativeHTMLText_40KB_NoSanitize(b *testing.B) {
	raw := multipartMessage("Sender", "subj", time.Now(), newsletterHTML(40))
	b.SetBytes(int64(len(raw)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		mr, err := gomail.CreateReader(bytes.NewReader(raw))
		if err != nil {
			b.Fatal(err)
		}
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				b.Fatal(err)
			}
			if _, ok := p.Header.(*gomail.InlineHeader); ok {
				_, _ = io.ReadAll(p.Body)
			}
		}
	}
}

// ---- connection setup ----

func BenchmarkTLSHandshake_Localhost_LowerBoundOnly(b *testing.B) {
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{selfSigned(b)}})
	if err != nil {
		b.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { c.(*tls.Conn).Handshake(); c.Close() }()
		}
	}()
	cfg := &tls.Config{InsecureSkipVerify: true}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c, err := tls.Dial("tcp", ln.Addr().String(), cfg)
		if err != nil {
			b.Fatal(err)
		}
		c.Close()
	}
}

func BenchmarkIMAP_DialLoginLogout_InProcess(b *testing.B) {
	s := startServer(b, 1, 1)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c, err := dial(s.acct)
		if err != nil {
			b.Fatal(err)
		}
		if err := c.Login(s.acct.User, s.acct.Pass).Wait(); err != nil {
			b.Fatal(err)
		}
		c.Logout().Wait()
		c.Close()
	}
}

// ---- Inbox paths ----

// BenchmarkInbox_NewConnPerCall_200msgs times the real exported Inbox
// (dial+login+select+search+fetch envelopes+logout) against 200 messages.
func BenchmarkInbox_NewConnPerCall_200msgs(b *testing.B) {
	s := startServer(b, 200, 30)
	b.ReportAllocs()
	before := s.bytes.Load()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Inbox(s.acct, 50, 14); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(s.bytes.Load()-before)/float64(b.N), "srv-bytes/op")
}

// BenchmarkInbox_ReusedConn_200msgs: same work as Inbox but on an already
// logged-in, already-connected client (Select+Search+summaries only).
func BenchmarkInbox_ReusedConn_200msgs(b *testing.B) {
	s := startServer(b, 200, 30)
	c, err := dial(s.acct)
	if err != nil {
		b.Fatal(err)
	}
	defer c.Close()
	if err := c.Login(s.acct.User, s.acct.Pass).Wait(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := c.Select("INBOX", nil).Wait(); err != nil {
			b.Fatal(err)
		}
		found, err := c.Search(&imap.SearchCriteria{Since: time.Now().AddDate(0, 0, -14)}, nil).Wait()
		if err != nil {
			b.Fatal(err)
		}
		if _, err := summaries(c, found.AllSeqNums(), 50); err != nil {
			b.Fatal(err)
		}
	}
}

func loggedIn(b *testing.B, s benchServer) *imapclient.Client {
	c, err := dial(s.acct)
	if err != nil {
		b.Fatal(err)
	}
	if err := c.Login(s.acct.User, s.acct.Pass).Wait(); err != nil {
		b.Fatal(err)
	}
	if _, err := c.Select("INBOX", nil).Wait(); err != nil {
		b.Fatal(err)
	}
	return c
}

// Envelope fetch of every matching message (what Inbox does today) vs only
// the newest 50 sequence numbers. Reused connection, so only fetch cost shows.
func BenchmarkFetchEnvelopes_All200(b *testing.B)      { benchFetchEnv(b, 1, 200) }
func BenchmarkFetchEnvelopes_Last50of200(b *testing.B) { benchFetchEnv(b, 151, 200) }

func benchFetchEnv(b *testing.B, lo, hi uint32) {
	s := startServer(b, 200, 30)
	c := loggedIn(b, s)
	defer c.Close()
	var seq imap.SeqSet
	seq.AddRange(lo, hi)
	b.ReportAllocs()
	before := s.bytes.Load()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := c.Fetch(seq, &imap.FetchOptions{Envelope: true, UID: true}).Collect(); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(s.bytes.Load()-before)/float64(b.N), "srv-bytes/op")
}

// Open() fetches BODY.PEEK[] (whole RFC822 message). Compare wire bytes and
// time of envelope-only vs full body for one 30KB message, reused conn.
func BenchmarkFetchOne_EnvelopeOnly(b *testing.B)     { benchFetchOne(b, false) }
func BenchmarkFetchOne_FullBodyPeek30KB(b *testing.B) { benchFetchOne(b, true) }

func benchFetchOne(b *testing.B, body bool) {
	s := startServer(b, 5, 30)
	c := loggedIn(b, s)
	defer c.Close()
	sec := &imap.FetchItemBodySection{Peek: true}
	opts := &imap.FetchOptions{Envelope: true}
	if body {
		opts.BodySection = []*imap.FetchItemBodySection{sec}
	}
	b.ReportAllocs()
	before := s.bytes.Load()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := c.Fetch(imap.UIDSetNum(1), opts).Collect(); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(s.bytes.Load()-before)/float64(b.N), "srv-bytes/op")
}

// BenchmarkOpen_NewConnPerCall_30KB times exported Open end to end
// (dial+login+select+fetch full body+MIME parse+sanitize+logout).
func BenchmarkOpen_NewConnPerCall_30KB(b *testing.B) {
	s := startServer(b, 5, 30)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m, err := Open(s.acct, 1)
		if err != nil {
			b.Fatal(err)
		}
		_ = m
	}
}

// ---- multi-account ----

func multiAccounts(b *testing.B, n int) []Account {
	var out []Account
	for i := 0; i < n; i++ {
		out = append(out, startServer(b, 200, 30).acct)
	}
	return out
}

// Exported InboxAll (one goroutine per account).
func BenchmarkInboxAll_3Accounts_Goroutines(b *testing.B) {
	accts := multiAccounts(b, 3)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := InboxAll(accts, 50, 14); err != nil {
			b.Fatal(err)
		}
	}
}

// Reference only: a plain sequential loop over Inbox, for comparison.
func BenchmarkInboxAll_3Accounts_SequentialLoop(b *testing.B) {
	accts := multiAccounts(b, 3)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, a := range accts {
			if _, err := Inbox(a, 50, 14); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// ---- end to end through the exported API (covers summaries) ----

func benchInboxE2E(b *testing.B, nmsg, bodyKB int) {
	s := startServer(b, nmsg, bodyKB)
	b.ReportAllocs()
	before := s.bytes.Load()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Inbox(s.acct, 50, 14); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(s.bytes.Load()-before)/float64(b.N), "srv-bytes/op")
}

func BenchmarkInbox_EndToEnd_200msgs_n50(b *testing.B)  { benchInboxE2E(b, 200, 1) }
func BenchmarkInbox_EndToEnd_2000msgs_n50(b *testing.B) { benchInboxE2E(b, 2000, 1) }

// Search matches every message (all contain "Newsletter"), so summaries sees
// the whole mailbox.
func benchSearchE2E(b *testing.B, nmsg, bodyKB int) {
	s := startServer(b, nmsg, bodyKB)
	b.ReportAllocs()
	before := s.bytes.Load()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r, err := Search(s.acct, "Newsletter", 50)
		if err != nil {
			b.Fatal(err)
		}
		if len(r) != 50 {
			b.Fatalf("got %d results", len(r))
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(s.bytes.Load()-before)/float64(b.N), "srv-bytes/op")
}

func BenchmarkSearch_EndToEnd_200msgs_n50(b *testing.B)  { benchSearchE2E(b, 200, 1) }
func BenchmarkSearch_EndToEnd_2000msgs_n50(b *testing.B) { benchSearchE2E(b, 2000, 1) }
