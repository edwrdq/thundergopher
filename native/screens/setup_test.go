package screens

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
	"github.com/edwrdq/thundergopher/native/theme"
	"github.com/edwrdq/thundergopher/providers"
)

const testPW = "hunter2-app-password"

func kinds(fx []SetupEffect) []EffectKind {
	var k []EffectKind
	for _, e := range fx {
		k = append(k, e.Kind)
	}
	return k
}

func has(fx []SetupEffect, k EffectKind) bool {
	for _, e := range fx {
		if e.Kind == k {
			return true
		}
	}
	return false
}

func presetIndex(t *testing.T, id string) int {
	t.Helper()
	for i, p := range providers.All() {
		if p.ID == id {
			return i
		}
	}
	t.Fatalf("no preset %q", id)
	return -1
}

// toCredentials picks a provider and lands on the account step.
func toCredentials(t *testing.T, s *Setup, id string) {
	t.Helper()
	if s.Step() == SetupWelcome {
		s.Handle(EvNext)
	}
	for s.Cursor() < presetIndex(t, id) {
		s.Handle(EvDown)
	}
	s.Handle(EvNext)
	if s.Step() != SetupCredentials {
		t.Fatalf("step = %s, want account", s.Step())
	}
}

// toTest fills the account step and starts the test.
func toTest(t *testing.T, s *Setup, id string) []SetupEffect {
	t.Helper()
	toCredentials(t, s, id)
	s.SetField(FieldEmail, "Ada@Example.org")
	s.SetField(FieldPassword, testPW)
	var fx []SetupEffect
	for range s.Fields() {
		fx = s.Handle(EvNext)
	}
	if s.Step() != SetupTest || !has(fx, EffStartTest) {
		t.Fatalf("step = %s, effects %v", s.Step(), kinds(fx))
	}
	return fx
}

func testInfos() []theme.Info {
	return []theme.Info{
		{Name: "light-a", Title: "Light A"},
		{Name: "dark-a", Title: "Dark A", Dark: true},
		{Name: "dark-b", Title: "Dark B", Dark: true},
		{Name: "broken", Err: errors.New("bad")},
	}
}

func TestSetupHappyPathFirstRun(t *testing.T) {
	s := NewSetup(SetupFirstRun, "dark-a")
	s.SetThemes(testInfos())
	if s.Step() != SetupWelcome || s.Number() != 1 || s.Steps() != 7 {
		t.Fatalf("start: %s %d/%d", s.Step(), s.Number(), s.Steps())
	}
	fx := toTest(t, s, providers.Gmail)
	gen := fx[0].Gen
	acct, pw := s.TestRequest()
	if acct.Email != "ada@example.org" || acct.IMAPHost != "imap.gmail.com" || acct.IMAPPort != 993 || acct.IMAPStartTLS ||
		acct.SMTPHost != "smtp.gmail.com" || acct.SMTPPort != 465 || acct.ProviderID != providers.Gmail || pw != testPW {
		t.Fatalf("test request: %+v", acct)
	}
	if !s.TestRunning() {
		t.Fatal("test should be running")
	}
	s.Handle(EvNext) // enter while running does nothing
	if s.Step() != SetupTest {
		t.Fatal("left the test step while it runs")
	}
	s.TestFinished(gen, nil)
	if !s.TestOK() {
		t.Fatal("test should be ok")
	}
	s.Handle(EvNext)
	if s.Step() != SetupTheme {
		t.Fatalf("step = %s", s.Step())
	}
	if fx := s.Handle(EvDown); !has(fx, EffPreviewTheme) || fx[0].Name != "dark-b" {
		t.Fatalf("down: %+v", fx)
	}
	s.Handle(EvNext)
	if s.Step() != SetupReading || s.Reading() != (ReadingChoice{}) {
		t.Fatalf("reading step %s, %+v (must be off)", s.Step(), s.Reading())
	}
	s.Handle(EvNext)
	if s.Step() != SetupMCP || s.MCP() {
		t.Fatalf("mcp step %s, default on = %v (must be off)", s.Step(), s.MCP())
	}
	s.Handle(EvToggle)
	fx = s.Handle(EvNext)
	if s.Step() != SetupSaving || !has(fx, EffStartSave) {
		t.Fatalf("save not started: %s %v", s.Step(), kinds(fx))
	}
	req := s.SaveRequest()
	if req.Reading != nil {
		t.Error("saves reading settings nobody changed")
	}
	if req.Theme != "dark-b" || !req.MCP || req.Password != testPW || req.Account.ProviderID != providers.Gmail {
		t.Fatalf("save request: %+v", req.Account)
	}
	fx = s.SaveFinished(fx[0].Gen, nil, "")
	if s.Step() != SetupDone || !has(fx, EffDone) || !has(fx, EffClearSecret) {
		t.Fatalf("after save: %s %v", s.Step(), kinds(fx))
	}
	if s.PasswordLen() != 0 {
		t.Fatal("password kept after the save")
	}
}

func TestSetupAddModeSkipsWelcomeAndEscCancels(t *testing.T) {
	s := NewSetup(SetupAdd, "")
	if s.Step() != SetupProvider || s.Number() != 1 || s.Steps() != 6 {
		t.Fatalf("add mode starts at %s %d/%d", s.Step(), s.Number(), s.Steps())
	}
	if fx := s.Handle(EvBack); !has(fx, EffCancel) || s.Step() != SetupDone {
		t.Fatalf("esc: %v", kinds(fx))
	}
}

func TestSetupEscBackWalksBack(t *testing.T) {
	s := NewSetup(SetupFirstRun, "")
	toCredentials(t, s, providers.Fastmail)
	s.Handle(EvBack)
	if s.Step() != SetupProvider {
		t.Fatalf("step = %s", s.Step())
	}
	s.Handle(EvBack)
	if s.Step() != SetupWelcome {
		t.Fatalf("step = %s", s.Step())
	}
	if fx := s.Handle(EvBack); !has(fx, EffCancel) {
		t.Fatal("esc on welcome should cancel")
	}
}

func TestSetupUnsupportedProviderCannotContinue(t *testing.T) {
	s := NewSetup(SetupAdd, "")
	out := presetIndex(t, providers.Outlook)
	for s.Cursor() < out {
		s.Handle(EvDown)
	}
	for range 3 {
		s.Handle(EvNext)
		if s.Step() != SetupProvider {
			t.Fatalf("outlook let the wizard go on: %s", s.Step())
		}
	}
	p, _ := providers.ByID(providers.Outlook)
	if s.Notice() != p.UnsupportedReason || s.Notice() == "" {
		t.Fatalf("notice = %q", s.Notice())
	}
	s.Handle(EvUp)
	if s.Notice() != "" {
		t.Fatal("notice should go when the cursor moves")
	}
}

func TestSetupEveryProviderIsListed(t *testing.T) {
	s := NewSetup(SetupAdd, "")
	if len(s.Presets()) != len(providers.All()) {
		t.Fatal("provider list differs from providers.All")
	}
}

func TestSetupValidation(t *testing.T) {
	s := NewSetup(SetupAdd, "")
	toCredentials(t, s, providers.Gmail)
	s.SetField(FieldPassword, testPW)
	for _, bad := range []string{"", "ada", "ada@", "@example.org", "a b@example.org", "a@b@c"} {
		s.SetField(FieldEmail, bad)
		s.Handle(EvNext) // email -> password
		if fx := s.Handle(EvNext); s.Step() != SetupCredentials || s.FormError() == "" || has(fx, EffStartTest) {
			t.Fatalf("%q accepted", bad)
		}
		s.SetFocusField(0)
	}
	s.SetField(FieldEmail, "ada@example.org")
	s.SetField(FieldPassword, "")
	s.SetFocusField(1)
	if s.Handle(EvNext); s.Step() != SetupCredentials || !strings.Contains(s.FormError(), "password") {
		t.Fatalf("empty password: %s %q", s.Step(), s.FormError())
	}
}

func TestSetupCustomProviderFields(t *testing.T) {
	s := NewSetup(SetupAdd, "")
	toCredentials(t, s, providers.Custom)
	if got := len(s.Fields()); got != 6 || !s.Custom() {
		t.Fatalf("custom fields = %d", got)
	}
	s.SetField(FieldEmail, "me@mail.example")
	s.SetField(FieldPassword, testPW)
	s.SetField(FieldIMAPHost, "")
	s.SetFocusField(5)
	if s.Handle(EvNext); s.Step() != SetupCredentials || !strings.Contains(s.FormError(), "IMAP server") {
		t.Fatalf("no host: %q", s.FormError())
	}
	s.SetField(FieldIMAPHost, "imap.mail.example")
	s.SetField(FieldIMAPPort, "99999")
	if s.Handle(EvNext); !strings.Contains(s.FormError(), "port") {
		t.Fatalf("bad port: %q", s.FormError())
	}
	s.SetField(FieldIMAPPort, "143")
	s.SetField(FieldSMTPHost, "smtp.mail.example")
	s.SetField(FieldSMTPPort, "587")
	s.SetSecurity(true, true)
	fx := s.Handle(EvNext)
	if !has(fx, EffStartTest) {
		t.Fatalf("not accepted: %q", s.FormError())
	}
	a := s.Account()
	if a.IMAPHost != "imap.mail.example" || a.IMAPPort != 143 || !a.IMAPStartTLS || a.SMTPPort != 587 || !a.SMTPStartTLS || a.ProviderID != providers.Custom {
		t.Fatalf("account = %+v", a)
	}
}

func TestSetupTestErrorsAreExplainedWithoutThePassword(t *testing.T) {
	causes := []error{mail.ErrAuth, mail.ErrUnreachable, mail.ErrTLS, mail.ErrTimeout, mail.ErrServer}
	for _, c := range causes {
		s := NewSetup(SetupAdd, "")
		fx := toTest(t, s, providers.Gmail)
		err := &mail.CheckError{Stage: "smtp", Cause: c}
		s.TestFinished(fx[0].Gen, err)
		if !s.TestFailed() || s.TestMessage() != mail.ExplainError(err) || s.TestMessage() == "" {
			t.Fatalf("%v: %q", c, s.TestMessage())
		}
		if strings.Contains(s.TestMessage(), testPW) {
			t.Fatalf("message shows the password: %q", s.TestMessage())
		}
	}
	// Even a raw error that carries the password is scrubbed.
	s := NewSetup(SetupAdd, "")
	fx := toTest(t, s, providers.Gmail)
	s.TestFinished(fx[0].Gen, fmt.Errorf("login %s refused", testPW))
	if strings.Contains(s.TestMessage(), testPW) {
		t.Fatalf("leaked: %q", s.TestMessage())
	}
	if !strings.Contains(mail.ExplainError(&mail.CheckError{Stage: "imap", Cause: mail.ErrAuth}), "app password") {
		t.Fatal("auth message should mention app passwords")
	}
}

func TestSetupStaleAndCancelledTestResultsAreIgnored(t *testing.T) {
	s := NewSetup(SetupAdd, "")
	fx := toTest(t, s, providers.Gmail)
	first := fx[0].Gen
	// Esc cancels the running test and goes back to the account step.
	fx = s.Handle(EvBack)
	if !has(fx, EffCancelTest) || s.Step() != SetupCredentials {
		t.Fatalf("esc: %v %s", kinds(fx), s.Step())
	}
	s.TestFinished(first, nil)
	if s.TestOK() {
		t.Fatal("a cancelled test's result was applied")
	}
	// Run again; the old generation must not touch the new run.
	s.SetFocusField(1)
	fx = s.Handle(EvNext)
	second := fx[0].Gen
	if second == first {
		t.Fatal("generation did not advance")
	}
	s.TestFinished(first, nil)
	if !s.TestRunning() {
		t.Fatal("stale result applied")
	}
	s.TestFinished(second, nil)
	if !s.TestOK() {
		t.Fatal("current result ignored")
	}
}

func TestSetupSaveAnywayOnlyAfterFailure(t *testing.T) {
	s := NewSetup(SetupAdd, "")
	fx := toTest(t, s, providers.Gmail)
	s.Handle(EvSaveAnyway)
	if s.Step() != SetupTest {
		t.Fatal("save anyway worked while the test runs")
	}
	s.TestFinished(fx[0].Gen, &mail.CheckError{Stage: "imap", Cause: mail.ErrAuth})
	s.Handle(EvNext)
	if s.Step() != SetupTest {
		t.Fatal("enter passed a failed test")
	}
	// Retry runs the test again.
	if fx := s.Handle(EvRetry); !has(fx, EffStartTest) || !s.TestRunning() {
		t.Fatal("retry")
	}
	s.TestFinished(s.testGen, &mail.CheckError{Stage: "imap", Cause: mail.ErrTimeout})
	s.Handle(EvSaveAnyway)
	if s.Step() != SetupTheme || !s.Unverified() {
		t.Fatalf("step %s unverified %v", s.Step(), s.Unverified())
	}
	// Nothing is saved before the end: the account is only handed over by SaveRequest.
}

func TestSetupNothingPrintsThePassword(t *testing.T) {
	s := NewSetup(SetupAdd, "")
	toTest(t, s, providers.Gmail)
	req := s.SaveRequest() // carries the password by design; not printed here
	_ = req
	for _, v := range []any{s, *s, &s.pw, s.pw} {
		for _, f := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
			if out := fmt.Sprintf(f, v); strings.Contains(out, testPW) || strings.Contains(out, "104 117") {
				t.Fatalf("%s of %T prints the password: %s", f, v, out)
			}
		}
	}
	if b, err := json.Marshal(struct{ P secret }{s.pw}); err != nil || strings.Contains(string(b), testPW) {
		t.Fatalf("json: %s %v", b, err)
	}
	if strings.Contains(fmt.Sprint(s.Account()), testPW) {
		t.Fatal("account holds the password")
	}
}

func TestSetupPasswordIsWipedOnCancelBackAndSave(t *testing.T) {
	// cancel from the test step
	s := NewSetup(SetupAdd, "")
	toTest(t, s, providers.Gmail)
	if fx := s.Handle(EvCancel); !has(fx, EffClearSecret) || !has(fx, EffCancel) || s.PasswordLen() != 0 {
		t.Fatal("cancel did not wipe")
	}
	// back from the account step to the provider list
	s = NewSetup(SetupAdd, "")
	toCredentials(t, s, providers.Gmail)
	s.SetField(FieldPassword, testPW)
	if fx := s.Handle(EvBack); !has(fx, EffClearSecret) || s.PasswordLen() != 0 {
		t.Fatal("back did not wipe")
	}
	// the buffer itself is zeroed, not just dropped
	var sec secret
	sec.set(testPW)
	buf := sec.b
	sec.wipe()
	for _, c := range buf {
		if c != 0 {
			t.Fatal("secret buffer not zeroed")
		}
	}
}

func TestSetupKeyringUnavailableSavesNothingAndCanRetry(t *testing.T) {
	s := NewSetup(SetupAdd, "")
	fx := toTest(t, s, providers.Gmail)
	s.TestFinished(fx[0].Gen, nil)
	s.Handle(EvNext) // theme
	s.Handle(EvNext) // reading
	s.Handle(EvNext) // mcp
	fx = s.Handle(EvNext)
	fx = s.SaveFinished(fx[0].Gen, fmt.Errorf("%w: dbus down", core.ErrKeyring), "")
	if has(fx, EffDone) || s.Step() != SetupSaving || !s.KeyringError() {
		t.Fatalf("keyring failure ended the wizard: %v", kinds(fx))
	}
	msg := s.SaveError()
	for _, want := range []string{"keyring", "Nothing was saved", "gnome-keyring", "KWallet", "retry"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q: %s", want, msg)
		}
	}
	if strings.Contains(msg, testPW) || strings.Contains(strings.ToLower(msg), "plaintext file") {
		t.Fatalf("message: %s", msg)
	}
	if s.PasswordLen() == 0 {
		t.Fatal("password gone: a retry would need typing it again")
	}
	// esc goes back; enter/ctrl-r try again.
	if fx := s.Handle(EvRetry); !has(fx, EffStartSave) || !s.Saving() {
		t.Fatal("retry did not save again")
	}
	if fx := s.Handle(EvBack); fx != nil || s.Step() != SetupSaving {
		t.Fatal("esc must not leave a save in flight")
	}
	fx = s.SaveFinished(s.saveGen, nil, "theme not saved: x")
	if !has(fx, EffDone) || s.Warning() == "" {
		t.Fatal("success after retry")
	}
}

func TestSetupThemePreviewGroupsAndRevert(t *testing.T) {
	s := NewSetup(SetupAdd, "dark-b")
	s.SetThemes(testInfos())
	th := s.Themes()
	if len(th) != 3 || !th[0].Dark || !th[1].Dark || th[2].Dark {
		t.Fatalf("not grouped dark first, invalid dropped: %+v", th)
	}
	if s.ThemeCursor() != 1 {
		t.Fatalf("cursor %d, want the current theme", s.ThemeCursor())
	}
	fx := toTest(t, s, providers.Gmail)
	s.TestFinished(fx[0].Gen, nil)
	s.Handle(EvNext)
	if fx := s.Handle(EvUp); len(fx) != 1 || fx[0].Kind != EffPreviewTheme || fx[0].Name != "dark-a" {
		t.Fatalf("up: %+v", fx)
	}
	if fx := s.Handle(EvUp); fx != nil {
		t.Fatalf("up at the top previewed again: %+v", fx)
	}
	// going back puts the old theme back
	if fx := s.Handle(EvBack); len(fx) < 1 || fx[0].Kind != EffRevertTheme || fx[0].Name != "dark-b" {
		t.Fatalf("back: %+v", fx)
	}
	// so does cancelling
	s.SetFocusField(1)
	fx = s.Handle(EvNext)
	s.TestFinished(fx[0].Gen, nil)
	s.Handle(EvNext)
	s.Handle(EvDown)
	fx = s.Handle(EvCancel)
	found := false
	for _, e := range fx {
		if e.Kind == EffRevertTheme && e.Name == "dark-b" {
			found = true
		}
	}
	if !found {
		t.Fatalf("cancel did not revert: %v", kinds(fx))
	}
	// An untouched theme step saves no theme.
	s2 := NewSetup(SetupAdd, "dark-b")
	s2.SetThemes(testInfos())
	if s2.SaveRequest().Theme != "" {
		t.Fatal("theme saved without a choice")
	}
}

func TestSetupMCPDefaultsOffAndNeedsToggle(t *testing.T) {
	s := NewSetup(SetupAdd, "")
	fx := toTest(t, s, providers.Gmail)
	s.TestFinished(fx[0].Gen, nil)
	s.Handle(EvNext)
	s.Handle(EvNext)
	s.Handle(EvNext)
	if s.Step() != SetupMCP || s.SaveRequest().MCP {
		t.Fatal("mcp must default to off")
	}
	s.Handle(EvToggle)
	s.Handle(EvToggle)
	if s.MCP() {
		t.Fatal("toggle twice should be off")
	}
	if s.Handle(EvBack); s.Step() != SetupReading {
		t.Fatal("esc from mcp goes to reading")
	}
	if s.Handle(EvBack); s.Step() != SetupTheme {
		t.Fatal("esc from reading goes to theme")
	}
}

func TestSetupReading(t *testing.T) {
	s := NewSetup(SetupAdd, "")
	s.SetReading(ReadingChoice{HTMLView: true}) // as it is in the settings
	fx := toTest(t, s, providers.Gmail)
	s.TestFinished(fx[0].Gen, nil)
	s.Handle(EvNext)
	s.Handle(EvNext)
	if s.Step() != SetupReading || s.SaveRequest().Reading != nil {
		t.Fatalf("%s, %+v", s.Step(), s.SaveRequest().Reading)
	}
	s.Handle(EvUp)
	s.Handle(EvToggle)
	s.Handle(EvDown)
	s.Handle(EvDown)
	s.Handle(EvToggle)
	if c := s.SaveRequest().Reading; c == nil || *c != (ReadingChoice{RemotePictures: true}) {
		t.Fatalf("saves %+v", c)
	}
	s.ToggleReading(0)
	s.ToggleReading(1)
	if c := s.SaveRequest().Reading; c != nil {
		t.Fatalf("saves %+v though all is as before", c)
	}
}
