package imapx

import (
	"testing"

	"github.com/emersion/go-imap/v2"
)

func box(name string, attrs ...imap.MailboxAttr) *imap.ListData {
	return &imap.ListData{Mailbox: name, Delim: '/', Attrs: attrs}
}

func TestPickDrafts(t *testing.T) {
	for name, tc := range map[string]struct {
		in   []*imap.ListData
		want string
	}{
		"special-use any name":     {[]*imap.ListData{box("INBOX"), box("Entwürfe", imap.MailboxAttrDrafts)}, "Entwürfe"},
		"special-use beats gmail":  {[]*imap.ListData{box("[Gmail]/Drafts"), box("Mine", imap.MailboxAttrDrafts)}, "Mine"},
		"gmail attr":               {[]*imap.ListData{box("[Gmail]/Drafts", imap.MailboxAttrDrafts)}, "[Gmail]/Drafts"},
		"gmail name only":          {[]*imap.ListData{box("INBOX"), box("[Gmail]/Drafts")}, "[Gmail]/Drafts"},
		"google mail, any case":    {[]*imap.ListData{box("[google mail]/drafts")}, "[google mail]/drafts"},
		"plain Drafts not guessed": {[]*imap.ListData{box("INBOX"), box("Drafts")}, ""},
		"noselect skipped":         {[]*imap.ListData{box("[Gmail]/Drafts", imap.MailboxAttrNoSelect)}, ""},
		"nonexistent skipped":      {[]*imap.ListData{box("X", imap.MailboxAttrDrafts, imap.MailboxAttrNonExistent)}, ""},
		"none":                     {nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := pickDrafts(tc.in)
			if got != tc.want || ok != (tc.want != "") {
				t.Fatalf("got %q %v, want %q", got, ok, tc.want)
			}
		})
	}
}
