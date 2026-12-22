package screens

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
	"github.com/edwrdq/thundergopher/native/theme"
	"github.com/edwrdq/thundergopher/providers"
)

// This file is the first-run setup wizard as a state machine. It has no Gio
// in it: the view (setup_view.go) feeds it events and carries out the effects
// it returns, and the tests drive it the same way.
//
// Rules the wizard keeps:
//   - The password lives only in Setup.pw (and in the password input while
//     it is typed). It is wiped when the wizard is cancelled, when the
//     account is saved, and when the person goes back from the account step
//     to the provider list. It is never rendered, formatted or logged; every
//     printing path of Setup and secret is redacted.
//   - An account is saved only after a passing connection test, or after the
//     explicit "save anyway" key (ctrl-s on the failed test), which is shown
//     together with a warning. The save writes the keyring first, the config
//     last (core.SaveAccount); if the keyring is unavailable nothing is
//     saved and there is no plaintext fallback.
//   - Nothing here sends mail. The connection test logs in only.

// SetupStep is where the wizard is.
type SetupStep uint8

const (
	SetupWelcome SetupStep = iota
	SetupProvider
	SetupCredentials
	SetupTest
	SetupTheme
	SetupReading
	SetupMCP
	SetupSaving
	// SetupDone is the state after a finished or cancelled wizard.
	SetupDone
)

func (s SetupStep) String() string {
	return [...]string{"welcome", "provider", "account", "connection", "theme", "reading", "mcp", "saving", "done"}[min(int(s), 8)]
}

// SetupMode says why the wizard runs.
type SetupMode uint8

const (
	// SetupFirstRun: no account exists yet; starts with the welcome step.
	SetupFirstRun SetupMode = iota
	// SetupAdd: opened from settings; skips the welcome and Esc returns to
	// settings with the existing accounts untouched.
	SetupAdd
)

// SetupEvent is something the person did.
type SetupEvent uint8

const (
	EvNext       SetupEvent = iota // enter
	EvBack                         // escape
	EvUp                           // k
	EvDown                         // j
	EvToggle                       // x
	EvRetry                        // ctrl-r
	EvSaveAnyway                   // ctrl-s
	EvCancel                       // leave at once, from any step
)

// SetupField names a text field of the account step.
type SetupField uint8

const (
	FieldEmail SetupField = iota
	FieldIMAPHost
	FieldIMAPPort
	FieldSMTPHost
	FieldSMTPPort
	FieldPassword
)

// EffectKind is something the view must do after an event.
type EffectKind uint8

const (
	// EffStartTest: run the connection test for Gen (Setup.TestRequest).
	EffStartTest EffectKind = iota
	// EffCancelTest: stop waiting for the test; its result will be ignored.
	EffCancelTest
	// EffPreviewTheme: show theme Name now (not saved).
	EffPreviewTheme
	// EffRevertTheme: put theme Name back (the one from before the wizard).
	EffRevertTheme
	// EffStartSave: run the save for Gen (Setup.SaveRequest).
	EffStartSave
	// EffClearSecret: empty the password input.
	EffClearSecret
	// EffFocusField: focus the input of Setup.Field.
	EffFocusField
	// EffCancel: close the wizard, nothing saved.
	EffCancel
	// EffDone: close the wizard, the account is saved.
	EffDone
)

// SetupEffect is one thing for the view to do.
type SetupEffect struct {
	Kind EffectKind
	Name string // theme name for the theme effects
	Gen  int    // request generation for the test and save effects
}

type testState uint8

const (
	testIdle testState = iota
	testRunning
	testOK
	testFailed
)

// ThemeChoice is one entry of the theme list.
type ThemeChoice struct {
	Name, Title string
	Dark        bool
}

// ReadingChoice is the switches of the reading step, in the order shown.
type ReadingChoice struct {
	HTMLView, RemotePictures bool
}

// secret is a password. Every way of printing it is redacted.
type secret struct{ b []byte }

func (s *secret) set(v string) {
	s.wipe()
	s.b = append(s.b, v...)
}

func (s *secret) wipe() {
	clear(s.b)
	s.b = nil
}

func (s secret) len() int { return len(s.b) }

// reveal is for the one place the backend needs it.
func (s secret) reveal() string { return string(s.b) }

func (secret) String() string               { return "[password hidden]" }
func (secret) GoString() string             { return "[password hidden]" }
func (secret) Format(f fmt.State, _ rune)   { _, _ = f.Write([]byte("[password hidden]")) }
func (secret) MarshalText() ([]byte, error) { return []byte("[password hidden]"), nil }
func (secret) MarshalJSON() ([]byte, error) { return []byte(`"[password hidden]"`), nil }

// Setup is the wizard state. Not safe for concurrent use: the frame goroutine
// owns it, results come back through App.post.
type Setup struct {
	mode SetupMode
	step SetupStep

	// provider step
	presets []providers.Preset
	cursor  int
	notice  string
	preset  providers.Preset
	chosen  bool

	// account step
	email, imapHost, imapPort, smtpHost, smtpPort string
	imapStartTLS, smtpStartTLS                    bool
	pw                                            secret
	field                                         int
	formErr                                       string

	// connection test
	testGen    int
	test       testState
	testMsg    string
	unverified bool

	// theme step
	themes     []ThemeChoice
	themeAt    int
	origTheme  string
	previewing bool

	// reading step: the settings as they were and as they are now
	readingAt  int
	wasReading ReadingChoice
	reading    ReadingChoice

	// mcp step
	mcp bool

	// save
	saveGen    int
	saving     bool
	saveMsg    string
	keyringErr bool
	warning    string
}

// NewSetup starts a wizard. current is the name of the theme in use now, which
// a cancel puts back.
func NewSetup(mode SetupMode, current string) *Setup {
	s := &Setup{mode: mode, step: SetupWelcome, presets: providers.All(), origTheme: current}
	if mode == SetupAdd {
		s.step = SetupProvider
	}
	return s
}

// ---- reading the state ----

func (s *Setup) Step() SetupStep             { return s.step }
func (s *Setup) Mode() SetupMode             { return s.mode }
func (s *Setup) Presets() []providers.Preset { return s.presets }
func (s *Setup) Cursor() int                 { return s.cursor }
func (s *Setup) Notice() string              { return s.notice }
func (s *Setup) Preset() providers.Preset    { return s.preset }
func (s *Setup) Field() int                  { return s.field }
func (s *Setup) FormError() string           { return s.formErr }
func (s *Setup) TestRunning() bool           { return s.test == testRunning }
func (s *Setup) TestOK() bool                { return s.test == testOK }
func (s *Setup) TestFailed() bool            { return s.test == testFailed }
func (s *Setup) TestMessage() string         { return s.testMsg }
func (s *Setup) Unverified() bool            { return s.unverified }
func (s *Setup) Themes() []ThemeChoice       { return s.themes }
func (s *Setup) ThemeCursor() int            { return s.themeAt }
func (s *Setup) Reading() ReadingChoice      { return s.reading }
func (s *Setup) ReadingCursor() int          { return s.readingAt }
func (s *Setup) MCP() bool                   { return s.mcp }
func (s *Setup) Saving() bool                { return s.saving }
func (s *Setup) SaveError() string           { return s.saveMsg }
func (s *Setup) KeyringError() bool          { return s.keyringErr }
func (s *Setup) Warning() string             { return s.warning }
func (s *Setup) PasswordLen() int            { return s.pw.len() }
func (s *Setup) Email() string               { return config.Normalize(s.email) }

// Custom reports whether the account step also asks for server settings.
func (s *Setup) Custom() bool { return s.chosen && s.preset.ID == providers.Custom }

// Fields are the text fields of the account step, in tab order.
func (s *Setup) Fields() []SetupField {
	if s.Custom() {
		return []SetupField{FieldEmail, FieldIMAPHost, FieldIMAPPort, FieldSMTPHost, FieldSMTPPort, FieldPassword}
	}
	return []SetupField{FieldEmail, FieldPassword}
}

// Servers are the server values of the account step as the person sees them.
func (s *Setup) Servers() (imapHost, imapPort, smtpHost, smtpPort string, imapStartTLS, smtpStartTLS bool) {
	return s.imapHost, s.imapPort, s.smtpHost, s.smtpPort, s.imapStartTLS, s.smtpStartTLS
}

// Steps is how many steps the person sees, and Number which one this is
// (1-based), for "step 3/7".
func (s *Setup) Steps() int {
	if s.mode == SetupAdd {
		return 6
	}
	return 7
}

func (s *Setup) Number() int {
	n := int(min(s.step, SetupMCP)) + 1
	if s.mode == SetupAdd {
		n--
	}
	return n
}

// Redacted printing: the whole struct prints as a one-line summary, never its
// fields (see TestNothingPrintsThePassword).
func (s Setup) String() string {
	return fmt.Sprintf("Setup{step: %s, provider: %q}", s.step, s.preset.ID)
}
func (s Setup) GoString() string           { return s.String() }
func (s Setup) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(s.String())) }

// ---- feeding it ----

// SetField stores what the person typed. The view calls it before every Handle.
func (s *Setup) SetField(f SetupField, v string) {
	switch f {
	case FieldEmail:
		s.email = v
	case FieldIMAPHost:
		s.imapHost = v
	case FieldIMAPPort:
		s.imapPort = v
	case FieldSMTPHost:
		s.smtpHost = v
	case FieldSMTPPort:
		s.smtpPort = v
	case FieldPassword:
		s.pw.set(v)
	}
}

// SetSecurity stores the STARTTLS choices of a custom provider.
func (s *Setup) SetSecurity(imapStartTLS, smtpStartTLS bool) {
	s.imapStartTLS, s.smtpStartTLS = imapStartTLS, smtpStartTLS
}

// SetFocusField follows the input the person tabbed or clicked into.
func (s *Setup) SetFocusField(i int) {
	if s.step == SetupCredentials && i >= 0 && i < len(s.Fields()) {
		s.field = i
	}
}

// SetCursor moves the cursor of the list on the current step (a click).
func (s *Setup) SetCursor(i int) []SetupEffect {
	switch s.step {
	case SetupProvider:
		if i >= 0 && i < len(s.presets) {
			s.cursor, s.notice = i, ""
		}
	case SetupTheme:
		if i >= 0 && i < len(s.themes) && i != s.themeAt {
			s.themeAt = i
			return s.preview()
		}
	}
	return nil
}

// SetThemes gives the wizard the theme list (grouped dark first, then light;
// invalid themes left out) and puts the cursor on the theme in use.
func (s *Setup) SetThemes(infos []theme.Info) {
	var dark, light []ThemeChoice
	for _, in := range infos {
		if in.Err != nil {
			continue
		}
		t := ThemeChoice{Name: in.Name, Title: in.Title, Dark: in.Dark}
		if t.Title == "" {
			t.Title = in.Name
		}
		if in.Dark {
			dark = append(dark, t)
		} else {
			light = append(light, t)
		}
	}
	s.themes = append(dark, light...)
	s.themeAt = 0
	for i, t := range s.themes {
		if t.Name == s.origTheme {
			s.themeAt = i
		}
	}
}

func (s *Setup) preview() []SetupEffect {
	if s.themeAt < 0 || s.themeAt >= len(s.themes) {
		return nil
	}
	s.previewing = true
	return []SetupEffect{{Kind: EffPreviewTheme, Name: s.themes[s.themeAt].Name}}
}

func (s *Setup) revert() []SetupEffect {
	if !s.previewing {
		return nil
	}
	s.previewing = false
	return []SetupEffect{{Kind: EffRevertTheme, Name: s.origTheme}}
}

// Wipe forgets the password. The view calls it when the wizard is dropped.
func (s *Setup) Wipe() { s.pw.wipe() }

func (s *Setup) cancel() []SetupEffect {
	fx := []SetupEffect{}
	if s.test == testRunning {
		fx = append(fx, SetupEffect{Kind: EffCancelTest})
	}
	fx = append(fx, s.revert()...)
	s.pw.wipe()
	s.step = SetupDone
	return append(fx, SetupEffect{Kind: EffClearSecret}, SetupEffect{Kind: EffCancel})
}

// Handle applies one event and returns what the view must do.
func (s *Setup) Handle(ev SetupEvent) []SetupEffect {
	if ev == EvCancel {
		if s.step == SetupDone || s.saving {
			return nil
		}
		return s.cancel()
	}
	switch s.step {
	case SetupWelcome:
		switch ev {
		case EvNext:
			s.step = SetupProvider
		case EvBack:
			return s.cancel()
		}
	case SetupProvider:
		return s.handleProvider(ev)
	case SetupCredentials:
		return s.handleCredentials(ev)
	case SetupTest:
		return s.handleTest(ev)
	case SetupTheme:
		return s.handleTheme(ev)
	case SetupReading:
		s.handleReading(ev)
	case SetupMCP:
		switch ev {
		case EvToggle:
			s.mcp = !s.mcp
		case EvNext:
			return s.startSave()
		case EvBack:
			s.step = SetupReading
		}
	case SetupSaving:
		if s.saving {
			return nil // a save in flight cannot be taken back
		}
		switch ev {
		case EvNext, EvRetry:
			return s.startSave()
		case EvBack:
			s.step, s.saveMsg, s.keyringErr = SetupMCP, "", false
		}
	}
	return nil
}

func (s *Setup) handleProvider(ev SetupEvent) []SetupEffect {
	switch ev {
	case EvDown:
		s.cursor, s.notice = min(s.cursor+1, len(s.presets)-1), ""
	case EvUp:
		s.cursor, s.notice = max(s.cursor-1, 0), ""
	case EvBack:
		if s.mode == SetupAdd {
			return s.cancel()
		}
		s.step, s.notice = SetupWelcome, ""
	case EvNext:
		p := s.presets[s.cursor]
		if p.Unsupported {
			// It cannot be chosen: say why and stay.
			s.notice = p.UnsupportedReason
			return nil
		}
		if !s.chosen || s.preset.ID != p.ID {
			s.preset, s.chosen = p, true
			v := p.AccountValues()
			s.imapHost, s.smtpHost = v.IMAPHost, v.SMTPHost
			s.imapPort, s.smtpPort = strconv.Itoa(v.IMAPPort), strconv.Itoa(v.SMTPPort)
			s.imapStartTLS, s.smtpStartTLS = v.IMAPStartTLS, v.SMTPStartTLS
			if p.ID == providers.Custom {
				s.imapHost, s.smtpHost, s.imapPort, s.smtpPort = "", "", "993", "465"
			}
		}
		s.step, s.field, s.formErr, s.notice = SetupCredentials, 0, "", ""
		return []SetupEffect{{Kind: EffFocusField}}
	}
	return nil
}

func (s *Setup) handleCredentials(ev SetupEvent) []SetupEffect {
	switch ev {
	case EvBack:
		// Back to the list forgets the password; the address stays.
		s.pw.wipe()
		s.step, s.formErr = SetupProvider, ""
		return []SetupEffect{{Kind: EffClearSecret}}
	case EvNext:
		if s.field < len(s.Fields())-1 {
			s.field++
			s.formErr = ""
			return []SetupEffect{{Kind: EffFocusField}}
		}
		if msg := s.validate(); msg != "" {
			s.formErr = msg
			return nil
		}
		s.formErr = ""
		return s.startTest()
	}
	return nil
}

// validate checks the account step; "" means fine.
func (s *Setup) validate() string {
	e := config.Normalize(s.email)
	at := strings.IndexByte(e, '@')
	if at < 1 || at == len(e)-1 || strings.ContainsAny(e, " \t") || strings.Count(e, "@") != 1 {
		return "Enter your full address, like you@example.com."
	}
	if s.Custom() {
		if strings.TrimSpace(s.imapHost) == "" {
			return "Enter the IMAP server (incoming mail)."
		}
		if !validPort(s.imapPort) {
			return "The IMAP port must be a number from 1 to 65535."
		}
		if strings.TrimSpace(s.smtpHost) != "" && !validPort(s.smtpPort) {
			return "The SMTP port must be a number from 1 to 65535."
		}
	}
	if s.pw.len() == 0 {
		return "Enter the app password."
	}
	return ""
}

func validPort(v string) bool {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	return err == nil && n >= 1 && n <= 65535
}

// Account is the account the wizard has collected.
func (s *Setup) Account() config.Account {
	email := config.Normalize(s.email)
	name, _, _ := strings.Cut(email, "@")
	a := config.Account{
		Name: name, Email: email, ProviderID: s.preset.ID,
		IMAPHost: strings.TrimSpace(s.imapHost), IMAPStartTLS: s.imapStartTLS,
		SMTPHost: strings.TrimSpace(s.smtpHost), SMTPStartTLS: s.smtpStartTLS,
	}
	a.IMAPPort, _ = strconv.Atoi(strings.TrimSpace(s.imapPort))
	if a.SMTPHost != "" {
		a.SMTPPort, _ = strconv.Atoi(strings.TrimSpace(s.smtpPort))
	}
	return a
}

// TestRequest is what the connection test needs. The password is copied out
// for the one backend call.
func (s *Setup) TestRequest() (config.Account, string) { return s.Account(), s.pw.reveal() }

func (s *Setup) startTest() []SetupEffect {
	s.step = SetupTest
	s.testGen++
	s.test, s.testMsg, s.unverified = testRunning, "", false
	return []SetupEffect{{Kind: EffStartTest, Gen: s.testGen}}
}

// TestFinished delivers the result of the test for gen. A result of an
// older run, or one that arrives after the person left the step, is ignored.
func (s *Setup) TestFinished(gen int, err error) {
	if gen != s.testGen || s.step != SetupTest || s.test != testRunning {
		return
	}
	if err == nil {
		s.test, s.testMsg = testOK, ""
		return
	}
	s.test = testFailed
	s.testMsg = s.redact(mail.ExplainError(err))
}

// redact removes the password from text before it is shown. ExplainError
// never includes it; this is the belt to that pair of braces.
func (s *Setup) redact(msg string) string {
	if pw := s.pw.reveal(); len(pw) >= 3 {
		msg = strings.ReplaceAll(msg, pw, "***")
	}
	return msg
}

func (s *Setup) handleTest(ev SetupEvent) []SetupEffect {
	switch ev {
	case EvBack:
		var fx []SetupEffect
		if s.test == testRunning {
			fx = append(fx, SetupEffect{Kind: EffCancelTest})
		}
		s.step, s.test, s.testMsg = SetupCredentials, testIdle, ""
		return append(fx, SetupEffect{Kind: EffFocusField})
	case EvNext:
		if s.test == testOK {
			return s.toTheme()
		}
	case EvRetry:
		if s.test == testFailed {
			return s.startTest()
		}
	case EvSaveAnyway:
		if s.test == testFailed {
			s.unverified = true
			return s.toTheme()
		}
	}
	return nil
}

func (s *Setup) toTheme() []SetupEffect {
	s.step = SetupTheme
	return nil
}

func (s *Setup) handleTheme(ev SetupEvent) []SetupEffect {
	switch ev {
	case EvDown:
		if s.themeAt < len(s.themes)-1 {
			s.themeAt++
			return s.preview()
		}
	case EvUp:
		if s.themeAt > 0 {
			s.themeAt--
			return s.preview()
		}
	case EvNext:
		s.step = SetupReading
	case EvBack:
		fx := s.revert()
		s.step, s.test, s.unverified = SetupCredentials, testIdle, false
		return append(fx, SetupEffect{Kind: EffFocusField})
	}
	return nil
}

// SetReading sets the switches of the reading step to the settings in use.
func (s *Setup) SetReading(c ReadingChoice) { s.wasReading, s.reading = c, c }

// ToggleReading flips switch i of the reading step and moves the cursor there.
func (s *Setup) ToggleReading(i int) {
	s.readingAt = i
	s.handleReading(EvToggle)
}

func (s *Setup) handleReading(ev SetupEvent) {
	switch ev {
	case EvDown:
		s.readingAt = 1
	case EvUp:
		s.readingAt = 0
	case EvToggle:
		if s.readingAt == 0 {
			s.reading.HTMLView = !s.reading.HTMLView
		} else {
			s.reading.RemotePictures = !s.reading.RemotePictures
		}
	case EvNext:
		s.step = SetupMCP
	case EvBack:
		s.step = SetupTheme
	}
}

// SaveData is what the save step writes.
type SaveData struct {
	Account  config.Account
	Password string
	// Theme is the chosen theme, "" when the person did not move off the
	// current one.
	Theme string
	// Reading is nil when the person changed nothing there.
	Reading *ReadingChoice
	MCP     bool
}

// SaveRequest is what the save needs. The password is copied out for the one
// backend call.
func (s *Setup) SaveRequest() SaveData {
	d := SaveData{Account: s.Account(), Password: s.pw.reveal(), MCP: s.mcp}
	if s.previewing && s.themeAt >= 0 && s.themeAt < len(s.themes) {
		d.Theme = s.themes[s.themeAt].Name
	}
	if s.reading != s.wasReading {
		c := s.reading
		d.Reading = &c
	}
	return d
}

func (s *Setup) startSave() []SetupEffect {
	s.step = SetupSaving
	s.saveGen++
	s.saving, s.saveMsg, s.keyringErr = true, "", false
	return []SetupEffect{{Kind: EffStartSave, Gen: s.saveGen}}
}

// keyringHelp is shown when the OS keyring cannot store the password.
const keyringHelp = "The password could not be saved: the OS keyring is not available. " +
	"Nothing was saved, and the password is never stored anywhere else. " +
	"Start or unlock a keyring (gnome-keyring or KWallet; on KDE or GNOME log in again or unlock it), " +
	"then retry."

// SaveFinished delivers the result of the save for gen. warn is a note about
// a part that failed after the account was saved (settings, MCP).
func (s *Setup) SaveFinished(gen int, err error, warn string) []SetupEffect {
	if gen != s.saveGen || s.step != SetupSaving || !s.saving {
		return nil
	}
	s.saving = false
	if err != nil {
		s.keyringErr = errors.Is(err, core.ErrKeyring)
		if s.keyringErr {
			s.saveMsg = keyringHelp
		} else {
			s.saveMsg = s.redact(err.Error())
		}
		return nil
	}
	s.warning = warn
	s.pw.wipe()
	s.step = SetupDone
	return []SetupEffect{{Kind: EffClearSecret}, {Kind: EffDone}}
}
