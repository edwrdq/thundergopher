package mail

import (
	"fmt"
	"testing"

	"github.com/emersion/go-imap/v2"
)

func entries(spec ...string) []ListEntry {
	var out []ListEntry
	for _, s := range spec {
		e := ListEntry{Name: s}
		out = append(out, e)
	}
	return out
}

func withAttr(name string, attrs ...string) ListEntry { return ListEntry{Name: name, Attrs: attrs} }

func TestClassifyFolders(t *testing.T) {
	tests := []struct {
		name string
		in   []ListEntry
		want Folders
	}{
		{"special-use with odd names", []ListEntry{
			withAttr("INBOX"), withAttr("Entwürfe", `\Drafts`), withAttr("Gesendet", `\Sent`),
			withAttr("Papierkorb", `\Trash`), withAttr("Ablage", `\Archive`),
			withAttr("Werbung", `\Junk`), withAttr("Alle", `\All`),
		}, Folders{"Entwürfe", "Gesendet", "Papierkorb", "Ablage", "Werbung", "Alle"}},
		{"attribute case-insensitive, \\Spam alias", []ListEntry{
			withAttr("D", `\DRAFTS`), withAttr("S", `\spam`),
		}, Folders{Drafts: "D", Junk: "S"}},
		{"attribute beats name", []ListEntry{
			withAttr("Drafts"), withAttr("Mine", `\Drafts`),
		}, Folders{Drafts: "Mine"}},
		{"gmail", entries("INBOX", "[Gmail]/Drafts", "[Gmail]/Sent Mail", "[Gmail]/Trash",
			"[Gmail]/All Mail", "[Gmail]/Spam", "[Gmail]/Starred"),
			Folders{Drafts: "[Gmail]/Drafts", Sent: "[Gmail]/Sent Mail", Trash: "[Gmail]/Trash",
				Junk: "[Gmail]/Spam", All: "[Gmail]/All Mail"}},
		{"google mail, lower case", entries("[google mail]/drafts", "[Google Mail]/All Mail"),
			Folders{Drafts: "[google mail]/drafts", All: "[Google Mail]/All Mail"}},
		{"outlook", entries("INBOX", "Drafts", "Sent Items", "Deleted Items", "Junk Email", "Archive"),
			Folders{Drafts: "Drafts", Sent: "Sent Items", Trash: "Deleted Items", Junk: "Junk Email", Archive: "Archive"}},
		{"case-insensitive names", entries("DRAFTS", "sent", "TRASH", "spam", "archive"),
			Folders{Drafts: "DRAFTS", Sent: "sent", Trash: "TRASH", Junk: "spam", Archive: "archive"}},
		{"dovecot INBOX. prefix", entries("INBOX", "INBOX.Drafts", "INBOX.Sent", "INBOX.Trash"),
			Folders{Drafts: "INBOX.Drafts", Sent: "INBOX.Sent", Trash: "INBOX.Trash"}},
		{"deeper path is not a match", entries("Work/Drafts", "Old/Sent"), Folders{}},
		{"noselect never chosen", []ListEntry{
			withAttr("[Gmail]", `\Noselect`), withAttr("Drafts", `\Noselect`),
			withAttr("X", `\Drafts`, `\NonExistent`),
		}, Folders{}},
		{"empty", nil, Folders{}},
		{"first attribute wins", []ListEntry{withAttr("A", `\Sent`), withAttr("B", `\Sent`)}, Folders{Sent: "A"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyFolders(tc.in); got != tc.want {
				t.Fatalf("got %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestDiscoverFoldersFromServer(t *testing.T) {
	InvalidateAllFolders()
	t.Cleanup(InvalidateAllFolders)
	cert, _ := selfSignedFor(t, "localhost")
	f := startFakeIMAP(t, cert, false)
	f.list = []imap.ListData{
		{Mailbox: "INBOX", Delim: '/'},
		{Mailbox: "Entwürfe", Delim: '/', Attrs: []imap.MailboxAttr{imap.MailboxAttrDrafts}},
		{Mailbox: "[Gmail]/Sent Mail", Delim: '/'},
		{Mailbox: "Trash", Delim: '/', Attrs: []imap.MailboxAttr{imap.MailboxAttrTrash}},
	}
	a := imapAcct(f.addr, false)
	got, err := DiscoverFolders(a)
	if err != nil {
		t.Fatal(err)
	}
	want := Folders{Drafts: "Entwürfe", Sent: "[Gmail]/Sent Mail", Trash: "Trash"}
	if got != want {
		t.Fatalf("got %+v want %+v", got, want)
	}

	// Cached: no second connection.
	again, err := DiscoverFolders(a)
	if err != nil || again != want || f.logins.Load() != 1 {
		t.Fatalf("cache: %+v %v logins=%d", again, err, f.logins.Load())
	}
	// Invalidated: asks again.
	InvalidateFolders(a)
	if _, err := DiscoverFolders(a); err != nil || f.logins.Load() != 2 {
		t.Fatalf("after invalidate: %v logins=%d", err, f.logins.Load())
	}
}

func TestDiscoverFoldersWrongPasswordNotCached(t *testing.T) {
	InvalidateAllFolders()
	t.Cleanup(InvalidateAllFolders)
	cert, _ := selfSignedFor(t, "localhost")
	f := startFakeIMAP(t, cert, false, "Drafts")
	a := imapAcct(f.addr, false)
	a.Pass = "nope"
	if _, err := DiscoverFolders(a); err == nil {
		t.Fatal("want error")
	}
	a.Pass = fakePass
	got, err := DiscoverFolders(a)
	if err != nil || got.Drafts != "Drafts" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestFolderCacheIsBounded(t *testing.T) {
	InvalidateAllFolders()
	t.Cleanup(InvalidateAllFolders)
	for i := range 3 * maxFolderCache {
		cachePut(fmt.Sprint("acct", i), Folders{Drafts: "D"})
	}
	folderCache.mu.Lock()
	defer folderCache.mu.Unlock()
	if len(folderCache.m) != maxFolderCache || len(folderCache.order) != maxFolderCache {
		t.Fatalf("cache holds %d/%d accounts, want %d", len(folderCache.m), len(folderCache.order), maxFolderCache)
	}
	if _, ok := folderCache.m["acct0"]; ok {
		t.Fatal("oldest entry should have been dropped")
	}
	if _, ok := folderCache.m[fmt.Sprint("acct", 3*maxFolderCache-1)]; !ok {
		t.Fatal("newest entry missing")
	}
}

func TestFolderCacheKeyHasNoPassword(t *testing.T) {
	if k := folderKey(Account{Host: "h:1", User: "u", Pass: "secret"}); k != "h:1\x00u" {
		t.Fatalf("key %q", k)
	}
}
