package server

import (
	"errors"
	"testing"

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
