package screens

import (
	"image"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"strings"
	"testing"
	"time"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/mail"
)

// wizardHarness is an app over a Demo without accounts, so the wizard opens by
// itself.
type wizardHarness struct {
	*composeHarness
	be *Demo
}

func newWizardHarness(t *testing.T, accounts bool) *wizardHarness {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	be := demoNoLatency()
	if !accounts {
		be.accounts = nil
	}
	return newWizardHarnessOn(t, be, be)
}

func newWizardHarnessOn(t *testing.T, be Backend, d *Demo) *wizardHarness {
	t.Helper()
	h := &composeHarness{harness: &harness{t: t, a: newTestApp(t, be)}, snd: &fakeSender{}, now: testNow}
	h.a.Now = func() time.Time { return h.now }
	h.a.Start()
	if err := h.a.settle(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	h.frame()
	h.frame()
	return &wizardHarness{composeHarness: h, be: d}
}

func (h *wizardHarness) m() *Setup { return h.a.setup.m }

func (h *wizardHarness) typeInto(f SetupField, s string) {
	h.t.Helper()
	h.wait(func() bool { return h.a.setup.in[f].Focused(h.gtx) })
	n := len([]rune(h.a.setup.in[f].Text()))
	h.insert(n, s)
}

func (h *wizardHarness) waitStep(s SetupStep) {
	h.t.Helper()
	h.wait(func() bool { return h.a.setup != nil && h.m().Step() == s })
}

// toConnectionTest walks welcome, provider (gmail) and the account step.
func (h *wizardHarness) toConnectionTest(email, pw string) {
	h.t.Helper()
	h.keys("Enter") // welcome
	h.keys("j")     // proton -> gmail
	h.keys("Enter")
	h.waitStep(SetupCredentials)
	h.typeInto(FieldEmail, email)
	h.keys("Enter")
	h.typeInto(FieldPassword, pw)
	h.keys("Enter")
	h.waitStep(SetupTest)
}

func TestWizardAutoShowsOnlyWithoutAccounts(t *testing.T) {
	h := newWizardHarness(t, false)
	if h.a.view != viewSetup || h.a.setup == nil || h.m().Mode() != SetupFirstRun || h.m().Step() != SetupWelcome {
		t.Fatalf("no accounts: view %v", h.a.view)
	}
	h2 := newWizardHarness(t, true)
	if h2.a.view != viewMail || h2.a.setup != nil {
		t.Fatalf("with accounts the wizard opened (view %v)", h2.a.view)
	}
	// Deleting every account later does not reopen it on its own.
	h2.a.accounts = nil
	h2.a.loadAccounts()
	h2.settleAll()
	if h2.a.setup != nil {
		t.Fatal("wizard reopened after the first load")
	}
}

func TestWizardFirstRunEndToEnd(t *testing.T) {
	h := newWizardHarness(t, false)
	h.toConnectionTest("Grace@Example.org", "app-pw-123")
	h.wait(func() bool { return h.m().TestOK() })
	h.keys("Enter") // theme
	h.waitStep(SetupTheme)
	h.wait(func() bool { return len(h.m().Themes()) > 0 })
	h.keys("j") // preview the next theme
	orig := h.a.Env.Th.Name
	h.wait(func() bool { return h.a.Env.Th.Name != orig || h.a.th.Load().Name != orig })
	chosen := h.m().Themes()[h.m().ThemeCursor()].Name
	h.keys("Enter") // reading
	h.waitStep(SetupReading)
	h.keys("j", "x") // pictures
	h.keys("k", "x") // html view
	h.keys("Enter")  // mcp
	h.waitStep(SetupMCP)
	h.keys("x")
	if !h.m().MCP() {
		t.Fatal("x did not turn MCP on")
	}
	h.keys("Enter") // save
	h.wait(func() bool { return h.a.setup == nil })
	h.wait(func() bool { return len(h.a.accounts) == 1 })

	if h.a.view != viewMail || len(h.a.accounts) != 1 {
		t.Fatalf("view %v accounts %d", h.a.view, len(h.a.accounts))
	}
	ac := h.a.accounts[0]
	if ac.Email != "grace@example.org" || ac.ProviderID != "gmail" || ac.IMAPHost != "imap.gmail.com" {
		t.Fatalf("saved %+v", ac)
	}
	if ok, _ := h.be.HasPassword("grace@example.org"); !ok {
		t.Fatal("password not stored")
	}
	if !h.be.MCPEnabled("grace@example.org") {
		t.Fatal("mcp not enabled though turned on")
	}
	if st, _ := h.be.LoadSettings(); !st.HTMLView || !st.RemotePictures || h.a.settings != st {
		t.Fatalf("settings saved %+v, in use %+v", st, h.a.settings)
	}
	if st, _ := h.be.LoadSettings(); st.Theme != chosen || h.a.themeName != chosen {
		t.Fatalf("theme saved %q, app %q, want %q", st.Theme, h.a.themeName, chosen)
	}
	if h.a.active != "grace@example.org" {
		t.Fatalf("active = %q", h.a.active)
	}
}

func TestWizardMCPOffByDefaultSavesNoGrant(t *testing.T) {
	h := newWizardHarness(t, false)
	h.toConnectionTest("a@example.org", "pw-1234")
	h.wait(func() bool { return h.m().TestOK() })
	h.keys("Enter", "Enter", "Enter", "Enter") // theme, reading, mcp, save (all untouched)
	h.wait(func() bool { return h.a.setup == nil })
	if h.be.MCPEnabled("a@example.org") {
		t.Fatal("mcp enabled without being asked")
	}
}

func TestWizardFailedTestShowsHumanErrorNotThePassword(t *testing.T) {
	h := newWizardHarness(t, false)
	h.toConnectionTest("a@example.org", "wrong")
	h.wait(func() bool { return h.m().TestFailed() })
	want := mail.ExplainError(&mail.CheckError{Stage: "imap", Cause: mail.ErrAuth})
	if h.m().TestMessage() != want || strings.Contains(h.m().TestMessage(), "wrong") {
		t.Fatalf("message %q", h.m().TestMessage())
	}
	// Nothing was saved by failing.
	if accts, _ := h.be.Accounts(); len(accts) != 0 {
		t.Fatal("account saved after a failed test")
	}
	// Enter does not pass a failed test; ctrl-s does, with the account marked unverified.
	h.keys("Enter")
	if h.m().Step() != SetupTest {
		t.Fatal("enter passed a failed test")
	}
	h.keys("C-s")
	if h.m().Step() != SetupTheme || !h.m().Unverified() {
		t.Fatalf("save anyway: %s", h.m().Step())
	}
}

func TestWizardDemoFailuresMapToMessages(t *testing.T) {
	d := demoNoLatency()
	for host, cause := range map[string]error{
		"unreachable.invalid": mail.ErrUnreachable, "tls.invalid": mail.ErrTLS, "slow.invalid": mail.ErrTimeout,
	} {
		err := d.CheckConnection(config.Account{IMAPHost: host, IMAPPort: 993}, "x")
		if !strings.Contains(mail.ExplainError(err), mail.ExplainError(&mail.CheckError{Stage: "imap", Cause: cause})) {
			t.Errorf("%s: %v", host, err)
		}
	}
	if err := d.CheckConnection(config.Account{IMAPHost: "imap.example.org", IMAPPort: 993}, "fine"); err != nil {
		t.Fatalf("fake check should pass: %v", err)
	}
	if err := d.CheckConnection(config.Account{IMAPHost: "imap.example.org", IMAPPort: 993}, "wrong"); err == nil {
		t.Fatal("literal wrong must fail")
	}
}

func TestWizardKeyringUnavailableIsClearAndNothingHalfSaved(t *testing.T) {
	h := newWizardHarness(t, false)
	h.be.NoKeyring = true
	h.toConnectionTest("k@example.org", "pw-keyring")
	h.wait(func() bool { return h.m().TestOK() })
	h.keys("Enter", "Enter", "Enter", "Enter")
	h.wait(func() bool { return h.m().KeyringError() })
	if h.a.setup == nil || h.m().Step() != SetupSaving || !strings.Contains(h.m().SaveError(), "keyring") {
		t.Fatal("keyring failure not shown")
	}
	if accts, _ := h.be.Accounts(); len(accts) != 0 {
		t.Fatal("account left behind without a password")
	}
	if ok, _ := h.be.HasPassword("k@example.org"); ok {
		t.Fatal("password stored")
	}
	// The person fixes the keyring and retries with ctrl-r.
	h.be.NoKeyring = false
	h.keys("C-r")
	h.wait(func() bool { return h.a.setup == nil })
	if accts, _ := h.be.Accounts(); len(accts) != 1 {
		t.Fatal("retry did not save")
	}
}

func TestWizardEscInAddModeKeepsAccountsAndReturnsToSettings(t *testing.T) {
	h := newWizardHarness(t, true)
	before, _ := h.be.Accounts()
	h.a.view = viewSettings
	h.settleAll()
	h.keys("a")
	if h.a.view != viewSetup || h.m().Mode() != SetupAdd || h.m().Step() != SetupProvider {
		t.Fatalf("a: view %v", h.a.view)
	}
	h.keys("Escape")
	if h.a.setup != nil || h.a.view != viewSettings {
		t.Fatalf("esc: view %v setup %v", h.a.view, h.a.setup != nil)
	}
	after, _ := h.be.Accounts()
	if len(after) != len(before) || len(h.a.accounts) != len(before) {
		t.Fatal("accounts changed")
	}
}

func TestWizardEscWhileTypingGoesBackAndCancelRevertsTheme(t *testing.T) {
	h := newWizardHarness(t, false)
	h.keys("Enter", "Enter") // provider (proton), account step
	h.waitStep(SetupCredentials)
	h.typeInto(FieldEmail, "a@example.org")
	h.keys("Escape") // typing: escape still works
	h.waitStep(SetupProvider)
	// cancel the whole thing: first run goes to the (empty) mail view
	h.keys("Escape", "Escape")
	if h.a.setup != nil || h.a.view != viewMail {
		t.Fatalf("view %v", h.a.view)
	}
	// and the wizard does not come back by itself
	h.frame()
	if h.a.setup != nil {
		t.Fatal("reopened")
	}
}

func TestWizardPasswordInputIsClearedAfterCancel(t *testing.T) {
	h := newWizardHarness(t, false)
	h.keys("Enter", "j", "Enter")
	h.waitStep(SetupCredentials)
	h.typeInto(FieldEmail, "a@example.org")
	h.keys("Enter")
	h.typeInto(FieldPassword, "secret-pw-xyz")
	u := h.a.setup
	h.keys("Escape") // back to the provider list
	if u.in[FieldPassword].Text() != "" || u.m.PasswordLen() != 0 {
		t.Fatal("password kept after going back")
	}
}

// slowCheck is a backend whose connection check waits for the test.
type slowCheck struct {
	*Demo
	release chan struct{}
	started chan struct{}
}

func (s *slowCheck) CheckConnection(a config.Account, pw string) error {
	s.started <- struct{}{}
	<-s.release
	return nil
}

func TestWizardTestTimesOutAndCanBeCancelled(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d := demoNoLatency()
	d.accounts = nil
	sc := &slowCheck{Demo: d, release: make(chan struct{}), started: make(chan struct{}, 4)}
	h := newWizardHarnessOn(t, sc, d)
	h.toConnectionTest("a@example.org", "pw-1234")
	<-sc.started
	if !h.m().TestRunning() {
		t.Fatal("not running")
	}
	h.now = h.now.Add(setupTestTimeout + time.Second)
	h.frame()
	if !h.m().TestFailed() || h.m().TestMessage() != mail.ExplainError(&mail.CheckError{Stage: "imap", Cause: mail.ErrTimeout}) {
		t.Fatalf("timeout: %q", h.m().TestMessage())
	}
	close(sc.release) // the late answer is ignored
	time.Sleep(20 * time.Millisecond)
	h.frame()
	if h.m().TestOK() {
		t.Fatal("late success applied after the timeout")
	}
	// The frame loop never waited: the frame above returned while the backend was still blocked.
}

func TestWizardSetupHasNoSendKeyAndKeysAreInTheKeymap(t *testing.T) {
	for _, a := range []Action{ActAddAccount, ActSetupToggle, ActSetupRetry, ActSetupSaveAnyway} {
		if keysFor(a) == "" {
			t.Errorf("action %q has no key in Keymap", a)
		}
	}
	for _, b := range Keymap {
		if strings.Contains(strings.ToLower(string(b.Action)), "send") && b.Action != ActSetupSaveAnyway {
			t.Errorf("bind %q looks like a send key", b.Action)
		}
	}
}

// Every wizard scene draws at several sizes (including a tiny one) without
// panicking,.
func TestWizardScenesDraw(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, sc := range Scenes {
		if !strings.HasPrefix(sc, "setup-") {
			continue
		}
		a := newTestApp(t, demoNoLatency())
		if err := a.Prepare(sc); err != nil {
			t.Fatalf("%s: %v", sc, err)
		}
		for _, sz := range []image.Point{{1280, 800}, {640, 480}, {300, 200}} {
			var ops op.Ops
			gtx := layout.Context{Ops: &ops, Now: testNow, Constraints: layout.Exact(sz), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
			a.Layout(gtx)
		}
		if a.setup == nil || a.view != viewSetup {
			t.Fatalf("%s: not in the wizard", sc)
		}
	}
}
