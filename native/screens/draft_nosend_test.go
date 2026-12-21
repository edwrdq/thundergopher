package screens

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Drafts, replies and the autosave only fill the form or store a draft over
// IMAP. This scan fails if any of their source files could reach a send: a
// call whose name starts with Send, an SMTP import or dial helper, or the
// compose confirm path.
func TestDraftAndReplySourcesNeverSend(t *testing.T) {
	var files []string
	for _, pat := range []string{
		"draft*.go", "reply*.go", "../../core/drafts.go", "../../core/sentcopy.go",
		"../../mail/draft*.go", "../../mail/sentcopy*.go",
	} {
		m, err := filepath.Glob(pat)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range m {
			if !strings.HasSuffix(f, "_test.go") {
				files = append(files, f)
			}
		}
	}
	for _, must := range []string{"draft_save.go", "draft_edit.go", "reply.go", "reply_open.go", "draft_demo.go", "draft_state.go"} {
		found := false
		for _, f := range files {
			found = found || f == must
		}
		if !found {
			t.Errorf("%s is not covered by the scan", must)
		}
	}
	bad := regexp.MustCompile(`\bSend\w*\(|net/smtp|go-smtp|smtpConnect|(?i)doSend|activateConfirm|composeToConfirm|confirmBtn|confirmAt|stepConfirm|layoutConfirm|sendBtn|\.sender\b|SetSender`)
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			code := line
			if j := strings.Index(code, "//"); j >= 0 {
				code = code[:j]
			}
			if m := bad.FindString(code); m != "" {
				t.Errorf("%s:%d reaches a send path (%q): %s", f, i+1, m, strings.TrimSpace(line))
			}
		}
	}
}
