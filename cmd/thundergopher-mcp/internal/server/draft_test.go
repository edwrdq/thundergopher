package server

import (
	"errors"
	"io"
	"slices"
	"sort"
	"strings"
	"testing"

	gomail "github.com/emersion/go-message/mail"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	keyring "github.com/zalando/go-keyring"

	"github.com/edwrdq/thundergopher/config"
)

// draftSetup grants drafts with the given allowlist.
func draftSetup(t *testing.T, allowlist ...string) (*env, *imapFake, config.Account, *mcp.ClientSession) {
	t.Helper()
	e := isolate(t)
	f := startIMAP(t, imapSetup{})
	a := account(t, f.addr)
	m := grant(true)
	m.DraftRecipients = allowlist
	e.save(a, m)
	return e, f, a, e.connect(Options{})
}

func withArg(name string, value any) args {
	in := draftArgs()
	in[name] = value
	return in
}

// parseDraft returns the header and body of a stored draft.
func parseDraft(t *testing.T, raw []byte) (gomail.Header, string) {
	t.Helper()
	r, err := gomail.CreateReader(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	part, err := r.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(part.Body)
	if err != nil {
		t.Fatal(err)
	}
	return r.Header, string(body)
}

func headerKeys(h gomail.Header) []string {
	var keys []string
	for f := h.Fields(); f.Next(); {
		keys = append(keys, f.Key())
	}
	sort.Strings(keys)
	return keys
}

var draftHeaders = []string{
	"Content-Transfer-Encoding", "Content-Type", "Date", "From", "Message-Id",
	"Mime-Version", "Subject", "To", "X-Thundergopher-Draft",
}

func TestDraftDefaultRecipientIsOwnAddressOnly(t *testing.T) {
	_, f, _, cs := draftSetup(t)
	// Any keyring access now fails with a different message.
	keyring.MockInitWithError(errors.New("keyring touched"))
	for _, to := range []string{
		"friend@example.test",
		testUser + ", friend@example.test",
		"friend@example.test, " + testUser,
		"group: " + testUser + ", friend@example.test;",
		`"` + testUser + `" <friend@example.test>`,
		`"` + testUser + `"@evil.test`,
		`"owner@example.test, friend"@example.test`,
		`"owner@example.test> <friend"@example.test`,
		"owner+tag@example.test",
		"owner@sub.example.test",
		"ownér@example.test",
	} {
		if text, isErr := call(t, cs, "create_draft", withArg("to", to)); !isErr || text != string(errRecipient) {
			t.Errorf("to %q: error=%v %q", to, isErr, text)
		}
	}
	if n := f.conns.Load(); n != 0 {
		t.Fatalf("refused drafts made %d connections", n)
	}
	// Control: a permitted draft gets as far as the keyring.
	refused(t, cs, "create_draft", withArg("to", testUser), errCredentials)
}

func TestDraftOwnAddressAllowed(t *testing.T) {
	_, f, _, cs := draftSetup(t)
	for _, to := range []string{testUser, "Any Name <OWNER@Example.TEST>", "me: " + testUser + ";"} {
		ok(t, cs, "create_draft", withArg("to", to))
	}
	if got := f.contents(t, draftsName); len(got) != 3 {
		t.Fatalf("%d drafts", len(got))
	}
}

func TestDraftAllowlist(t *testing.T) {
	_, f, _, cs := draftSetup(t,
		"  Friend@Example.test\t", "kate@example.test", "friend@example.test",
		// None of these grant anything.
		"", "  ", "@example.test", "*", "*.example.test", "example.test",
		"Named <named@example.test>", "<angle@example.test>",
		"one@example.test, two@example.test", "group: in@example.test;")
	for _, to := range []string{
		"named@example.test", "angle@example.test", "one@example.test", "two@example.test",
		"in@example.test", "anyone@example.test", "x@sub.example.test",
		"\u212Aate@example.test", // Kelvin sign, which strings.ToLower maps to k
		"kate@examp\u017Fe.test",
		"friend@example.test, stranger@example.test",
	} {
		refused(t, cs, "create_draft", withArg("to", to), errRecipient)
	}
	if n := f.conns.Load(); n != 0 {
		t.Fatalf("refused drafts made %d connections", n)
	}
	ok(t, cs, "create_draft", withArg("to", "FRIEND@example.test, Kate <kate@EXAMPLE.test>, "+testUser))
}

func TestDraftAllowlistRevocation(t *testing.T) {
	e, f, a, cs := draftSetup(t, "friend@example.test")
	ok(t, cs, "create_draft", draftArgs())
	m := grant(true)
	m.DraftRecipients = nil
	e.save(a, m)
	before := f.conns.Load()
	refused(t, cs, "create_draft", draftArgs(), errRecipient)
	if f.conns.Load() != before {
		t.Error("a revoked recipient reached the server")
	}
}

// An allowlist grants no access, and every entry of a twice listed account
// must allow drafts.
func TestDraftAllowlistGrantsNoAccess(t *testing.T) {
	e, f, a, cs := draftSetup(t)
	m := grant(true)
	m.Accounts = append(m.Accounts, config.MCPAccount{Email: testUser, Label: "work", Drafts: false})
	e.save(a, m)
	for _, name := range []string{"work", testUser} {
		refused(t, cs, "create_draft", withArg("account", name), errDenied)
	}
	e.save(a, grant(false))
	refused(t, cs, "create_draft", draftArgs(), errDenied)
	refused(t, cs, "create_draft", withArg("account", "friend@example.test"), errDenied)
	if f.conns.Load() != 0 {
		t.Error("a refused draft reached the server")
	}
}

func TestDraftNoExtraArguments(t *testing.T) {
	_, f, _, cs := draftSetup(t, "friend@example.test")
	for _, name := range []string{
		"cc", "bcc", "Cc", "Bcc", "To", "Subject", "from", "sender", "reply_to",
		"in_reply_to", "headers", "attachments", "flags", "mailbox",
	} {
		for _, v := range []any{"x@evil.test", "a\r\nBcc: x@evil.test", nil} {
			refused(t, cs, "create_draft", withArg(name, v), errArgs)
		}
	}
	if f.conns.Load() != 0 {
		t.Error("a refused draft reached the server")
	}
}

func TestDraftHeaderInjection(t *testing.T) {
	_, f, _, cs := draftSetup(t, "friend@example.test")
	bad := []string{
		"\r", "\n", "\r\n", "\x00", "\r\n ", "\r\nBcc: x@evil.test",
		"\t", "\v", "\f", "\x1b", "\x7f", "\u0085", "\u009b", "\u2028", "\u2029",
		"\u202e", "\u2066", "\u200b", "\u200d", "\u200f", "\ufeff", "\u00ad",
		"\u034f", "\u3164", "\U000E0041", "\U000E0100",
	}
	check := func(field, value string) {
		t.Helper()
		if text, isErr := call(t, cs, "create_draft", withArg(field, value)); !isErr || text != string(errArgs) {
			t.Errorf("%s %q: error=%v %q", field, value, isErr, text)
		}
	}
	for _, s := range bad {
		for _, v := range []string{"work" + s, s + "work", testUser + s} {
			check("account", v)
		}
		check("to", "friend@example.test"+s)
		check("to", s+"friend@example.test")
		check("to", `"a`+s+`b" <friend@example.test>`)
		check("subject", "a"+s+"b")
		check("subject", "Hello"+s)
	}
	for _, to := range []string{
		"=?utf-8?q?a=0D?= <friend@example.test>",
		"=?utf-8?q?a=0A?= <friend@example.test>",
		"=?utf-8?q?a=00?= <friend@example.test>",
		"=?utf-8?b?YQ0KQmNjOiB4QGV2aWwudGVzdA==?= <friend@example.test>",
		"=?utf-8?q?a=E2=80=AE?= <friend@example.test>",
		"=?utf-8?q?a=E2=80=A8?= <friend@example.test>",
		`"=?utf-8?q?a=0D=0A?=" <friend@example.test>`,
		"=?utf-8?q?=3D=3Futf-8=3Fq=3Fa=3D0D=3F=3D?= <friend@example.test>",
		`"friend@example.test> Bcc: <x"@evil.test` + "\r\n",
	} {
		check("to", to)
	}
	for _, subject := range []string{
		"=?utf-8?q?a=0D=0ABcc:_x@evil.test?=",
		"Hello =?utf-8?b?DQo=?=",
		"é =?utf-8?q?x?=",
		"=?",
	} {
		check("subject", subject)
	}
	// A quoted local part cannot smuggle in another address.
	for _, to := range []string{
		`"friend@example.test"@evil.test`,
		`"friend@example.test, x@evil.test"@example.test`,
		`"x@evil.test> <friend"@example.test`,
	} {
		refused(t, cs, "create_draft", withArg("to", to), errRecipient)
	}
	if f.conns.Load() != 0 {
		t.Error("a refused draft reached the server")
	}
}

// A display name cannot add recipients or headers to the stored draft.
func TestDraftDisplayNameStaysAName(t *testing.T) {
	_, f, _, cs := draftSetup(t, "friend@example.test")
	for _, to := range []string{
		`"x@evil.test, y" <friend@example.test>`,
		"=?utf-8?q?x=40evil.test=3E=2C=3Cy=40evil.test?= <friend@example.test>",
		"=?utf-8?q?=C3=A9=3E=2C=3Cy=40evil.test?= <friend@example.test>",
	} {
		ok(t, cs, "create_draft", withArg("to", to))
	}
	got := f.contents(t, draftsName)
	if len(got) != 3 {
		t.Fatalf("%d drafts", len(got))
	}
	for _, d := range got {
		h, _ := parseDraft(t, d.raw)
		to, err := h.AddressList("To")
		if err != nil || len(to) != 1 || to[0].Address != "friend@example.test" {
			t.Errorf("to %v %v", to, err)
		}
		if keys := headerKeys(h); !slices.Equal(keys, draftHeaders) {
			t.Errorf("headers %v", keys)
		}
	}
}

func TestDraftBodyCannotAddHeaders(t *testing.T) {
	_, f, _, cs := draftSetup(t, "friend@example.test")
	bodies := []string{
		"Bcc: x@evil.test\r\nSubject: other\r\n\r\ntext",
		"\r\nBcc: x@evil.test",
		"\nTo: x@evil.test\n\n.\nMAIL",
		"\rBcc: x@evil.test",
	}
	for _, body := range bodies {
		ok(t, cs, "create_draft", withArg("body", body))
	}
	got := f.contents(t, draftsName)
	if len(got) != len(bodies) {
		t.Fatalf("%d drafts", len(got))
	}
	for i, d := range got {
		h, body := parseDraft(t, d.raw)
		if keys := headerKeys(h); !slices.Equal(keys, draftHeaders) {
			t.Errorf("headers %v", keys)
		}
		to, err := h.AddressList("To")
		subject, _ := h.Subject()
		if err != nil || len(to) != 1 || to[0].Address != "friend@example.test" || subject != "[AI draft] Hello" {
			t.Errorf("to %v %v subject %q", to, err, subject)
		}
		norm := strings.NewReplacer("\r\n", "\n", "\r", "\n")
		if strings.TrimRight(norm.Replace(body), "\n") != norm.Replace(bodies[i]) {
			t.Errorf("body %q, want %q", body, bodies[i])
		}
	}
}

func TestDraftSubjectPrefix(t *testing.T) {
	_, f, _, cs := draftSetup(t, "friend@example.test")
	long := strings.Repeat("é", maxSubjectRunes)
	cases := []struct{ in, want string }{
		{"Hello", "[AI draft] Hello"},
		{"[AI draft] Hello", "[AI draft] Hello"},
		{"Re: [AI draft] Hello", "[AI draft] Re: [AI draft] Hello"},
		{long, "[AI draft] " + long},
	}
	for _, c := range cases {
		ok(t, cs, "create_draft", withArg("subject", c.in))
	}
	refused(t, cs, "create_draft", withArg("subject", long+"é"), errArgs)
	got := f.contents(t, draftsName)
	if len(got) != len(cases) {
		t.Fatalf("%d drafts", len(got))
	}
	for i, d := range got {
		h, _ := parseDraft(t, d.raw)
		if subject, err := h.Subject(); err != nil || subject != cases[i].want {
			t.Errorf("subject %q %v, want %q", subject, err, cases[i].want)
		}
		if h.Get("X-Thundergopher-Draft") != "1" {
			t.Error("draft header is missing")
		}
	}
}

// Gmail lists its drafts as "[Gmail]/Drafts"; a plain "Drafts" next to it must
// not be used.
func TestGmailDraftsMailbox(t *testing.T) {
	for name, setup := range map[string]imapSetup{
		"with attribute": {gmail: true},
		"name only":      {gmail: true, gmailNoAttr: true},
	} {
		t.Run(name, func(t *testing.T) {
			e := isolate(t)
			f := startIMAP(t, setup)
			e.save(account(t, f.addr), grant(true))
			cs := e.connect(Options{})
			ok(t, cs, "create_draft", draftArgs())
			if got := f.contents(t, "[Gmail]/Drafts"); len(got) != 1 {
				t.Fatalf("%d drafts in [Gmail]/Drafts", len(got))
			}
			if got := f.contents(t, "Drafts"); len(got) != 0 {
				t.Fatalf("%d drafts in plain Drafts", len(got))
			}
		})
	}
}
