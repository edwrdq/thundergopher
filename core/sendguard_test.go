package core

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// sendCall matches a call of any method named Send (Sender.Send, mail.Send,
// Service.Send) or of SendCc. It is deliberately broad: a new match anywhere
// else in the repository must be looked at by a person and added below.
var sendCall = regexp.MustCompile(`\.Send\w*\(|\bSendCc\(|\bSendMsg\(`)

// sendAllowlist maps module-relative, slash-separated paths of non-test Go
// files to the reason they may contain a send call. Keep it short.
var sendAllowlist = map[string]string{
	"core/send.go":                      "defines Sender and Service.Send, which calls mail.SendCc",
	"mail/smtp.go":                      "defines mail.Send and mail.SendCc",
	"mailservice.go":                    "the Wails app's compose confirm path (MailService.Send), unchanged",
	"native/screens/compose_confirm.go": "the only native caller: the compose confirm handler",
	"cmd/smtptest/main.go":              "manual SMTP smoke-test tool, run by hand only (go run ./cmd/smtptest); never run by tests or the apps",
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			t.Fatal("go.mod not found above " + dir)
		}
	}
}

func TestSendOnlyFromAllowlistedFiles(t *testing.T) {
	root := moduleRoot(t)
	skipDirs := map[string]bool{"frontend": true, "node_modules": true, ".git": true, "bin": true, "build": true, "docs": true}
	seen := map[string]bool{}
	scanned := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		scanned++
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !sendCall.Match(data) {
			return nil
		}
		seen[rel] = true
		if _, ok := sendAllowlist[rel]; !ok {
			t.Errorf("%s contains a send call (%s) but is not on the allowlist", rel, sendCall)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if scanned < 20 {
		t.Fatalf("only %d Go files scanned: the walk is broken", scanned)
	}
	// The allowlist must not rot: every entry has to still contain a call
	// (compose_confirm.go may not exist yet when this test is first added).
	for rel := range sendAllowlist {
		if !seen[rel] {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil {
				t.Errorf("allowlist entry %s no longer contains a send call; remove it", rel)
			}
		}
	}
}

// TestSendCallInNativeIsInsideConfirmHandler pins the call site further: in
// native/screens/compose_confirm.go the call must sit in the function named
// doSend, the one the confirm button handler reaches.
func TestSendCallInNativeIsInsideConfirmHandler(t *testing.T) {
	root := moduleRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "native", "screens", "compose_confirm.go"))
	if err != nil {
		t.Skip("compose_confirm.go does not exist yet")
	}
	src := string(data)
	n := len(sendCall.FindAllString(src, -1))
	if n != 1 {
		t.Fatalf("compose_confirm.go has %d send calls, want exactly 1", n)
	}
	loc := sendCall.FindStringIndex(src)
	fn := regexp.MustCompile(`(?m)^func .*$`)
	var last string
	for _, m := range fn.FindAllStringIndex(src, -1) {
		if m[0] < loc[0] {
			last = src[m[0]:m[1]]
		}
	}
	if !strings.Contains(last, "doSend") {
		t.Fatalf("send call is inside %q, want doSend", last)
	}
}
