package core

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The draft and sent-copy code stores mail over IMAP only. This scan fails if
// any of those files could reach a send: a call whose name starts with Send,
// an SMTP import, the SMTP dial helper, or the compose confirm path.
func TestDraftAndSentCopySourcesNeverSend(t *testing.T) {
	var files []string
	for _, pat := range []string{
		"../mail/draft*.go", "../mail/sentcopy*.go", "drafts.go", "sentcopy.go",
		"../native/screens/draft*.go", "../native/screens/reply*.go",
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
	if len(files) < 4 {
		t.Fatalf("only %d files scanned: %v", len(files), files)
	}
	bad := regexp.MustCompile(`\bSend\w*\(|net/smtp|go-smtp|smtpConnect|(?i)doSend|activateConfirm|composeToConfirm|confirmBtn|confirmAt|stepConfirm|layoutConfirm|sendBtn`)
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			code := line
			if j := strings.Index(code, "//"); j >= 0 {
				code = code[:j] // comments may name what the file does not do
			}
			if m := bad.FindString(code); m != "" {
				t.Errorf("%s:%d reaches a send path: %q", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}
