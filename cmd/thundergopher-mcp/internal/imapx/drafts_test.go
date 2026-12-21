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
		"special-use any name":          {[]*imap.ListData{box("INBOX"), box("Entwürfe", imap.MailboxAttrDrafts)}, "Entwürfe"},
		"special-use beats gmail":       {[]*imap.ListData{box("[Gmail]/Drafts"), box("Mine", imap.MailboxAttrDrafts)}, "Mine"},
		"gmail attr":                    {[]*imap.ListData{box("[Gmail]/Drafts", imap.MailboxAttrDrafts)}, "[Gmail]/Drafts"},
		"gmail name only":               {[]*imap.ListData{box("INBOX"), box("[Gmail]/Drafts")}, "[Gmail]/Drafts"},
		"google mail, any case":         {[]*imap.ListData{box("[google mail]/drafts")}, "[google mail]/drafts"},
		"plain Drafts last resort":      {[]*imap.ListData{box("INBOX"), box("Drafts")}, "Drafts"},
		"plain Drafts any case":         {[]*imap.ListData{box("INBOX"), box("DRAFTS")}, "DRAFTS"},
		"attribute beats plain Drafts":  {[]*imap.ListData{box("Drafts"), box("Entwürfe", imap.MailboxAttrDrafts)}, "Entwürfe"},
		"gmail beats plain Drafts":      {[]*imap.ListData{box("Drafts"), box("[Gmail]/Drafts")}, "[Gmail]/Drafts"},
		"prefix is not Drafts":          {[]*imap.ListData{box("INBOX"), box("My Drafts"), box("Old Drafts")}, ""},
		"child is not Drafts":           {[]*imap.ListData{box("INBOX"), box("Drafts/Old"), box("INBOX/Drafts")}, ""},
		"similar names not guessed":     {[]*imap.ListData{box("Draft"), box("Entwürfe"), box("Brouillons")}, ""},
		"plain Drafts noselect skipped": {[]*imap.ListData{box("Drafts", imap.MailboxAttrNoSelect)}, ""},
		"noselect skipped":              {[]*imap.ListData{box("[Gmail]/Drafts", imap.MailboxAttrNoSelect)}, ""},
		"nonexistent skipped":           {[]*imap.ListData{box("X", imap.MailboxAttrDrafts, imap.MailboxAttrNonExistent)}, ""},
		"none":                          {nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := pickDrafts(tc.in)
			if got != tc.want || ok != (tc.want != "") {
				t.Fatalf("got %q %v, want %q", got, ok, tc.want)
			}
		})
	}
}
