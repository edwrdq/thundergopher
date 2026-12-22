package screens

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/core"
	"github.com/edwrdq/thundergopher/mail"
)

var _ Backend = (*Demo)(nil)

// Demo is an in-memory Backend with fake data (example.org addresses, made up
// names). It sleeps Latency before every call so loading states show up. It
// never touches the network, the keyring or the config file.
type Demo struct {
	// Latency is the artificial delay of every call.
	Latency time.Duration

	// SendDelay is how long the fake sender pretends to work.
	SendDelay time.Duration

	mu       sync.Mutex
	sent     []SentMail
	accounts []config.Account
	hasPW    map[string]bool
	mails    map[string][]mail.Summary // by account email, newest first
	settings core.Settings
	mcp      map[string]bool

	// NoKeyring makes SaveAccount fail like a machine without a keyring.
	NoKeyring bool

	// DownloadTo is the folder DownloadDir returns and SaveAttachment uses
	// when given none. Empty means attachment saving needs an explicit folder.
	// The demo only ever writes where the caller says (a test's temp dir).
	DownloadTo string

	other map[string][]mail.Summary // folders besides INBOX, by account\x00folder

	// Drafts saved with SaveDraft, by account\x00uid, and the clock they are
	// dated with. Memory only.
	drafts    map[string]mail.DraftMessage
	nextDraft uint32
	now       time.Time
}

// NewDemo builds the fake mailboxes relative to now.
func NewDemo(now time.Time) *Demo {
	d := &Demo{
		Latency:   150 * time.Millisecond,
		SendDelay: 400 * time.Millisecond,
		hasPW:     map[string]bool{},
		mails:     map[string][]mail.Summary{},
		now:       now,
	}
	for _, a := range []struct{ name, email string }{
		{"personal", "ada@example.org"},
		{"work", "grace@work.example.org"},
		{"projects", "alan@lists.example.org"},
	} {
		d.accounts = append(d.accounts, config.Account{
			Name: a.name, Email: a.email,
			IMAPHost: "127.0.0.1", IMAPPort: 1143, IMAPStartTLS: true,
			SMTPHost: "127.0.0.1", SMTPPort: 1025, SMTPStartTLS: true,
		})
		d.hasPW[a.email] = true
	}
	d.mails["ada@example.org"] = demoMails(now, 1000, []demoSpec{
		{"Grace Hopper", "grace@work.example.org", "Re: nanosecond cable lengths for the new rack", 0, 9*60 + 41, true},
		{"Alan Turing", "alan@lists.example.org", "Re: Meeting moved to Thursday", 0, 8*60 + 15, true},
		{"Margaret Hamilton", "margaret@example.org", "Guidance software review: priority displays and a long tail of detail that must be cut off by the list", 0, 7*60 + 2, false},
		{"Ada Lovelace", "ada@example.org", "Notes to self: analytical engine reading list", 1, 22*60 + 10, false},
		{"Edsger Dijkstra", "edsger@example.org", "Re: structured programming, a short rebuttal", 1, 17*60 + 30, true},
		{"Barbara Liskov", "barbara@example.org", "Substitution examples for the talk", 1, 11*60 + 5, false},
		{"Katherine Johnson", "katherine@example.org", "Trajectory check", 2, 15*60 + 20, false},
		{"Donald Knuth", "don@example.org", "Re: reward check", 2, 9*60 + 45, false},
		{"Ken Thompson", "ken@example.org", "Fwd: notes on a small operating system", 3, 20*60 + 0, true},
		{"Rob Pike", "rob@example.org", "Re: a very long thread subject that goes on and on", 4, 13*60 + 12, false},
		{"Radia Perlman", "radia@example.org", "Spanning tree, again", 5, 10*60 + 40, false},
		{"Frances Allen", "frances@example.org", "Optimizing compilers reading list", 9, 16*60 + 1, false},
		{"John Backus", "john@example.org", "Notes", 10, 12*60 + 30, false},
		{"Niklaus Wirth", "niklaus@example.org", "Re: Wirth's law", 11, 9*60 + 9, false},
		{"Dennis Ritchie", "dennis@example.org", "Re: C draft", 12, 18*60 + 22, false},
		{"Leslie Lamport", "leslie@example.org", "Clock ordering", 13, 14*60 + 3, false},
		{"Tony Hoare", "tony@example.org", "Re: null references", 13, 8*60 + 50, false},
		{"Sophie Wilson", "sophie@example.org", "Instruction set sketch", 13, 7*60 + 15, false},
		{"Mary Shelley", "mary@example.org", "Draft chapter three", 2, 13*60 + 0, false},
		{"Charles Babbage", "charles@example.org", "Difference engine invoice", 6, 10*60 + 5, false},
		{"Vint Cerf", "vint@example.org", "Re: packet sizes", 9, 9*60 + 1, false},
		{"Lynn Conway", "lynn@example.org", "Layout rules", 14, 11*60 + 0, false},
	})
	d.mails["grace@work.example.org"] = demoMails(now, 2000, []demoSpec{
		{"Hedy Lamarr", "hedy@work.example.org", "Frequency hopping prototype", 0, 9*60 + 5, true},
		{"Annie Easley", "annie@work.example.org", "Re: battery review", 0, 6*60 + 30, false},
		{"Grace Hopper", "grace@work.example.org", "Standup notes", 1, 10*60 + 0, false},
		{"Mary Jackson", "mary@work.example.org", "Wind tunnel schedule", 1, 8*60 + 25, true},
		{"Dorothy Vaughan", "dorothy@work.example.org", "Fortran course sign-up", 3, 15*60 + 45, false},
		{"Evelyn Boyd", "evelyn@work.example.org", "Orbit determination, draft 2", 6, 11*60 + 11, false},
		{"Jean Bartik", "jean@work.example.org", "Re: plugboard diagram", 8, 9*60 + 30, false},
		{"Betty Holberton", "betty@work.example.org", "Sort routine review", 15, 14*60 + 0, false},
		{"Kay McNulty", "kay@work.example.org", "Lunch on Friday?", 16, 12*60 + 10, false},
		{"Ruth Teitelbaum", "ruth@work.example.org", "Table of contents", 20, 16*60 + 40, false},
		{"Radia Perlman", "radia@work.example.org", "Routing notes", 2, 9*60 + 15, false},
		{"Sophie Wilson", "sophie@work.example.org", "Re: instruction timing", 5, 15*60 + 5, true},
		{"Lynn Conway", "lynn@work.example.org", "Design rules for the new floor", 10, 10*60 + 30, false},
		{"Barbara Liskov", "barbara@work.example.org", "Seminar next week", 18, 13*60 + 45, false},
	})
	d.mails["alan@lists.example.org"] = demoMails(now, 3000, []demoSpec{
		{"Gio Announcements", "announce@lists.example.org", "Release notes for the next version", 0, 5*60 + 55, false},
		{"Weekly Digest", "digest@lists.example.org", "Your weekly digest: 12 new threads", 1, 6*60 + 0, false},
		{"Alan Turing", "alan@lists.example.org", "Draft: morphogenesis notes", 4, 21*60 + 15, false},
		{"Maintainers", "maintainers@lists.example.org", "Re: patch review queue", 12, 10*60 + 20, false},
	})
	// A few starred messages, and some mail in other folders of the first
	// account, so the folder panel and the flag marker have something to show.
	for _, i := range []int{2, 4, 9} {
		d.mails["ada@example.org"][i].Flagged = true
	}
	d.other = map[string][]mail.Summary{
		"ada@example.org\x00Sent": demoMails(now, 5000, []demoSpec{
			{"Ada Lovelace", "ada@example.org", "Re: nanosecond cable lengths for the new rack", 0, 9*60 + 50, false},
			{"Ada Lovelace", "ada@example.org", "Thursday works", 1, 16*60 + 5, false},
			{"Ada Lovelace", "ada@example.org", "Lunch on Friday?", 3, 11*60 + 30, false},
		}),
		"ada@example.org\x00Drafts": demoMails(now, 6000, []demoSpec{
			{"Ada Lovelace", "ada@example.org", "Draft: notes on the engine", 2, 21*60 + 0, false},
		}),
		"ada@example.org\x00Archive": demoMails(now, 7000, []demoSpec{
			{"Charles Babbage", "charles@example.org", "Difference engine invoice (paid)", 20, 10*60 + 0, false},
			{"Mary Shelley", "mary@example.org", "Draft chapter two", 30, 14*60 + 0, true},
		}),
		"ada@example.org\x00Projects": demoMails(now, 8000, []demoSpec{
			{"Alan Turing", "alan@lists.example.org", "Morphogenesis plots", 4, 9*60 + 20, true},
			{"Grace Hopper", "grace@work.example.org", "Compiler notes", 6, 15*60 + 10, true},
		}),
	}
	return d
}

type demoSpec struct {
	from, addr, subject string
	daysAgo             int
	minutes             int // minutes after local midnight
	unread              bool
}

func demoMails(now time.Time, uid0 uint32, specs []demoSpec) []mail.Summary {
	out := make([]mail.Summary, 0, len(specs))
	for i, s := range specs {
		day := startOfDay(now).AddDate(0, 0, -s.daysAgo)
		t := day.Add(time.Duration(s.minutes) * time.Minute)
		out = append(out, mail.Summary{
			UID: uid0 + uint32(i), From: s.from, FromAddr: s.addr,
			Subject: s.subject, Date: t, Unread: s.unread, UIDValidity: demoValidity,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date.After(out[j].Date) })
	return out
}

func (d *Demo) wait() { time.Sleep(d.Latency) }

// Accounts lists the fake accounts.
func (d *Demo) Accounts() ([]config.Account, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]config.Account{}, d.accounts...), nil
}

func (d *Demo) hasAccount(email string) bool {
	for _, a := range d.accounts {
		if config.Normalize(a.Email) == config.Normalize(email) {
			return true
		}
	}
	return false
}

// Inbox returns the fake inbox of one account.
func (d *Demo) Inbox(email string) ([]mail.Summary, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.hasAccount(email) {
		return nil, fmt.Errorf("account %q: %w", email, config.ErrAccountNotFound)
	}
	return append([]mail.Summary{}, d.mails[config.Normalize(email)]...), nil
}

// Search filters the inbox by a case-insensitive substring of sender or subject.
func (d *Demo) Search(email, query string) ([]mail.Summary, error) {
	all, err := d.Inbox(email)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := []mail.Summary{}
	for _, m := range all {
		if strings.Contains(strings.ToLower(m.Subject), q) || strings.Contains(strings.ToLower(m.From), q) {
			out = append(out, m)
		}
	}
	return out, nil
}

// InboxAll merges every account's inbox, newest first, setting Account.
func (d *Demo) InboxAll() ([]mail.Summary, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []mail.Summary
	for _, a := range d.accounts {
		for _, m := range d.mails[config.Normalize(a.Email)] {
			m.Account = a.Email
			out = append(out, m)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date.After(out[j].Date) })
	return out, nil
}

// Open returns a fake message. Every fourth one has only an HTML part.
func (d *Demo) Open(email string, uid uint32) (*mail.Message, error) {
	return d.OpenIn(email, "INBOX", uid)
}

// OpenIn is Open for any demo folder. It never marks the message read unless
// the MarkReadOnOpen setting is on, like the real backend.
func (d *Demo) OpenIn(email, folder string, uid uint32) (*mail.Message, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, m := range d.boxLocked(email, folder) {
		if m.UID != uid {
			continue
		}
		msg := &mail.Message{From: m.From, FromAddr: m.FromAddr, Subject: m.Subject, Date: m.Date,
			UIDValidity: demoValidity, Attachments: demoAttachments(uid)}
		d.fillHeadersLocked(msg, email, uid)
		if dr, ok := d.drafts[draftKey(email, uid)]; ok && folder == "Drafts" {
			msg.Text, msg.Attachments = dr.Body, nil
			msg.To, msg.Cc = dr.To, dr.Cc
		} else if uid == demoThreadUID {
			msg.Text = demoThread()
		} else if uid == demoNewsletterUID {
			msg.HTML = demoNewsletter()
		} else if uid%4 == 0 {
			msg.HTML = demoHTML(m.From)
		} else {
			msg.Text = demoText(m.From)
		}
		if d.settings.MarkReadOnOpen {
			d.setBoxLocked(email, folder, mapSummaries(d.boxLocked(email, folder), []uint32{uid}, func(m *mail.Summary) { m.Unread = false }))
		}
		return msg, nil
	}
	return nil, errors.New("message not found")
}

// demoThreadUID is the demo message with a long quoted thread and links: the
// second one in the first account, the one the "message" scene opens.
const demoThreadUID = 1001

// demoThread is a reply with nested quotes, an attribution line and several
// links (fake domains only).
func demoThread() string {
	return `Hi Ada,

Thursday works for me. The agenda and the notes are here:

  - agenda: https://example.org/meetings/2026/thursday-sync
  - status page: http://status.example.net/overview
  - write me at mailto:alan@lists.example.org or ask Grace.
  - the draft (see https://example.org/drafts/cable-lengths.html).
  - docs at www.example.com/docs/getting-started, and
  - the tracking link https://example.org/r/9f8e7d6c5b4a/redirect?campaign=weekly-digest&source=newsletter&medium=email&term=thursday-sync&content=header-link&session=4c1d2e3f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d

Short version: same room, one hour later.

On Tue, 12 May 2026 at 16:40, Grace Hopper <grace@work.example.org> wrote:
> Can we move it to Thursday? The room is taken on Wednesday.
> Same time is fine for me.

On Mon, 11 May 2026 at 09:12, Ada Lovelace <ada@example.org> wrote:
> Meeting is on Wednesday at 10, in the usual room.
>
> Please read the notes beforehand:
> https://example.org/notes/engine-reading-list
>
> > On Fri, 8 May 2026 at 17:05, Alan Turing <alan@lists.example.org> wrote:
> > > Is anyone free next week to go through the machine
> > > tables? I would like a second pair of eyes on page 12.
> > >
> > > Thanks,
> > > Alan
> >
> > I can do Wednesday or Thursday, mornings are better.
> > The cable lengths are in the shared folder.
> >
> Great, Wednesday it is.

Best,
Alan
`
}

func demoText(from string) string {
	first, _, _ := strings.Cut(from, " ")
	var b strings.Builder
	fmt.Fprintf(&b, "Hi,\n\nThanks for the quick reply. Here is where things stand, %s.\n\n", first)
	b.WriteString("The first draft is done and the numbers match what we expected. The long line below checks that wrapping works when a sentence keeps going without any natural break for a good while, past the width of the reader panel.\n\n")
	for i := 1; i <= 8; i++ {
		fmt.Fprintf(&b, "%d. Item number %d: a short note about something that needs a decision before Friday.\n", i, i)
	}
	b.WriteString("\n")
	for i := 1; i <= 6; i++ {
		b.WriteString("This paragraph is filler text so the message is tall enough to scroll in the reader. It says nothing and wraps over several lines when the panel is narrow.\n\n")
	}
	b.WriteString("  indented line kept as is\n  another indented line\n\nhttps://example.org/a/very/long/link/that/does/not/contain/any/spaces/at/all/and/keeps/going/and/going\n\n")
	b.WriteString("Best,\n" + from + "\n")
	return b.String()
}

func demoHTML(from string) string {
	return `<html><head><style>p{color:red}</style></head><body>
<h1>Weekly update</h1>
<p>Hello from <b>` + from + `</b>. This message only has an HTML part.</p>
<ul><li>First item with <a href="https://example.org/x">a link</a></li><li>Second item</li><li>Third item</li></ul>
<p>The plain view drops the markup and keeps the text, so it reads like a normal mail.</p>
<p>Thanks,<br>` + from + `</p></body></html>`
}

// SaveAccount stores an account in memory. Like core.Service, a blank
// password keeps the existing one and is an error for a new account.
func (d *Demo) SaveAccount(a config.Account, password string) error {
	d.wait()
	a.Email = config.Normalize(a.Email)
	if a.Email == "" {
		return errors.New("email is required")
	}
	if a.IMAPHost == "" {
		return errors.New("IMAP host is required")
	}
	if a.IMAPPort < 1 || a.IMAPPort > 65535 {
		return fmt.Errorf("invalid IMAP port %d", a.IMAPPort)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if password != "" && d.NoKeyring {
		return fmt.Errorf("%w: demo", core.ErrKeyring)
	}
	if password == "" && !d.hasPW[a.Email] {
		return errors.New("password is required for a new account")
	}
	if password != "" {
		d.hasPW[a.Email] = true
	}
	for i := range d.accounts {
		if config.Normalize(d.accounts[i].Email) == a.Email {
			d.accounts[i] = a
			return nil
		}
	}
	d.accounts = append(d.accounts, a)
	return nil
}

// DeleteAccount removes an account.
func (d *Demo) DeleteAccount(email string) error {
	d.wait()
	want := config.Normalize(email)
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.accounts {
		if config.Normalize(d.accounts[i].Email) == want {
			d.accounts = append(d.accounts[:i], d.accounts[i+1:]...)
			delete(d.hasPW, want)
			return nil
		}
	}
	return fmt.Errorf("delete account %q: %w", email, config.ErrAccountNotFound)
}

// HasPassword reports whether a (fake) password is stored.
func (d *Demo) HasPassword(email string) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.hasPW[config.Normalize(email)], nil
}

// Invalidate does nothing.
func (d *Demo) Invalidate() {}

// LoadSettings returns the in-memory settings.
func (d *Demo) LoadSettings() (core.Settings, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.settings, nil
}

// SaveSettings stores settings in memory.
func (d *Demo) SaveSettings(s core.Settings) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.settings = s
	return nil
}

// SentMail is one message the demo "sent". Nothing leaves the process.
type SentMail struct {
	From, Subject, Body string
	To, Cc, Bcc         []string
	InReplyTo           string
	References          []string
}

var _ core.Sender = (*Demo)(nil)

// Send is the demo's stand-in for core.Service: it records the message in
// memory after SendDelay and reports success. It never touches the network,
// the config or the keyring. Like the real one, it is only ever called by the
// compose confirm handler.
func (d *Demo) Send(email string, m core.Message) error {
	time.Sleep(d.SendDelay)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.sent = append(d.sent, SentMail{
		From: email, To: append([]string(nil), m.To...), Cc: append([]string(nil), m.Cc...),
		Bcc: append([]string(nil), m.Bcc...), Subject: m.Subject, Body: m.Body,
		InReplyTo: m.InReplyTo, References: append([]string(nil), m.References...),
	})
	return nil
}

// Sent returns what the demo "sent" so far.
func (d *Demo) Sent() []SentMail {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]SentMail(nil), d.sent...)
}

// CheckConnection is a FAKE: no network, no keyring. It waits Latency and
// succeeds, unless the password is the literal "wrong" (authentication
// fails), or the IMAP host is "unreachable.invalid" (cannot be reached),
// "tls.invalid" (certificate refused) or "slow.invalid" (timed out). That
// lets every failure of the setup wizard be shown without a server.
func (d *Demo) CheckConnection(a config.Account, password string) error {
	d.wait()
	fail := func(cause error) error { return &mail.CheckError{Stage: "imap", Cause: cause} }
	switch {
	case a.IMAPHost == "":
		return fail(mail.ErrIncomplete)
	case a.IMAPHost == "unreachable.invalid":
		return fail(mail.ErrUnreachable)
	case a.IMAPHost == "tls.invalid":
		return fail(mail.ErrTLS)
	case a.IMAPHost == "slow.invalid":
		return fail(mail.ErrTimeout)
	case password == "wrong":
		return fail(mail.ErrAuth)
	}
	return nil
}

// EnableMCP records the grant in memory.
func (d *Demo) EnableMCP(email string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.hasAccount(email) {
		return fmt.Errorf("account %q: %w", email, config.ErrAccountNotFound)
	}
	if d.mcp == nil {
		d.mcp = map[string]bool{}
	}
	d.mcp[config.Normalize(email)] = true
	return nil
}

// MCPEnabled reports whether EnableMCP was called for email.
func (d *Demo) MCPEnabled(email string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.mcp[config.Normalize(email)]
}

// demoValidity is the UIDVALIDITY of every demo folder.
const demoValidity = 4242

// demoFolders are the demo's folders, in picker order.
var demoFolders = []mail.FolderInfo{
	{Name: "INBOX", Role: mail.RoleInbox},
	{Name: "Drafts", Role: mail.RoleDrafts},
	{Name: "Sent", Role: mail.RoleSent},
	{Name: "Archive", Role: mail.RoleArchive},
	{Name: "Junk", Role: mail.RoleJunk},
	{Name: "Trash", Role: mail.RoleTrash},
	{Name: "Projects"},
}

func demoHasFolder(name string) bool {
	for _, f := range demoFolders {
		if f.Name == name {
			return true
		}
	}
	return false
}

func (d *Demo) boxLocked(email, folder string) []mail.Summary {
	key := config.Normalize(email)
	if folder == "INBOX" {
		return d.mails[key]
	}
	return d.other[key+"\x00"+folder]
}

func (d *Demo) setBoxLocked(email, folder string, v []mail.Summary) {
	key := config.Normalize(email)
	if folder == "INBOX" {
		d.mails[key] = v
		return
	}
	if d.other == nil {
		d.other = map[string][]mail.Summary{}
	}
	d.other[key+"\x00"+folder] = v
}

// mapSummaries returns a copy of in with f applied to the messages in uids.
func mapSummaries(in []mail.Summary, uids []uint32, f func(*mail.Summary)) []mail.Summary {
	out := append([]mail.Summary{}, in...)
	for i := range out {
		for _, u := range uids {
			if out[i].UID == u {
				f(&out[i])
			}
		}
	}
	return out
}

// check validates account, folder and validity under d.mu.
func (d *Demo) checkLocked(email, folder string, validity uint32) error {
	if !d.hasAccount(email) {
		return fmt.Errorf("account %q: %w", email, config.ErrAccountNotFound)
	}
	if !demoHasFolder(folder) {
		return fmt.Errorf("folder %q: %w", folder, mail.ErrNoFolder)
	}
	if validity != demoValidity {
		return mail.ErrUIDValidity
	}
	return nil
}

// ListFolders returns the fixed demo folders.
func (d *Demo) ListFolders(email string) ([]mail.FolderInfo, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.hasAccount(email) {
		return nil, fmt.Errorf("account %q: %w", email, config.ErrAccountNotFound)
	}
	return append([]mail.FolderInfo{}, demoFolders...), nil
}

// FolderStatus counts the demo folders.
func (d *Demo) FolderStatus(email string, names []string) ([]mail.FolderCount, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.hasAccount(email) {
		return nil, fmt.Errorf("account %q: %w", email, config.ErrAccountNotFound)
	}
	out := make([]mail.FolderCount, 0, len(names))
	for _, n := range names {
		c := mail.FolderCount{Name: n}
		if !demoHasFolder(n) {
			c.Err = errors.New("no such folder")
			out = append(out, c)
			continue
		}
		box := d.boxLocked(email, n)
		c.Total, c.UIDValidity = uint32(len(box)), demoValidity
		for _, m := range box {
			if m.Unread {
				c.Unread++
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// FolderMessages lists one demo folder, newest first.
func (d *Demo) FolderMessages(email, folder string) ([]mail.Summary, error) {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkLocked(email, folder, demoValidity); err != nil {
		return nil, err
	}
	return append([]mail.Summary{}, d.boxLocked(email, folder)...), nil
}

// SetSeen marks demo messages read or unread.
func (d *Demo) SetSeen(email, folder string, validity uint32, uids []uint32, seen bool) error {
	return d.edit(email, folder, validity, uids, func(m *mail.Summary) { m.Unread = !seen })
}

// SetFlagged stars or unstars demo messages.
func (d *Demo) SetFlagged(email, folder string, validity uint32, uids []uint32, flagged bool) error {
	return d.edit(email, folder, validity, uids, func(m *mail.Summary) { m.Flagged = flagged })
}

func (d *Demo) edit(email, folder string, validity uint32, uids []uint32, f func(*mail.Summary)) error {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkLocked(email, folder, validity); err != nil {
		return err
	}
	d.setBoxLocked(email, folder, mapSummaries(d.boxLocked(email, folder), uids, f))
	return nil
}

// Move moves demo messages between folders.
func (d *Demo) Move(email, from, to string, validity uint32, uids []uint32) error {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.moveLocked(email, from, to, validity, uids)
}

func (d *Demo) moveLocked(email, from, to string, validity uint32, uids []uint32) error {
	if err := d.checkLocked(email, from, validity); err != nil {
		return err
	}
	if !demoHasFolder(to) {
		return fmt.Errorf("folder %q: %w", to, mail.ErrNoFolder)
	}
	if from == to {
		return mail.ErrSameFolder
	}
	var keep, moved []mail.Summary
	for _, m := range d.boxLocked(email, from) {
		if slices.Contains(uids, m.UID) {
			moved = append(moved, m)
		} else {
			keep = append(keep, m)
		}
	}
	dst := append(append([]mail.Summary{}, d.boxLocked(email, to)...), moved...)
	sort.SliceStable(dst, func(i, j int) bool { return dst[i].Date.After(dst[j].Date) })
	d.setBoxLocked(email, from, keep)
	d.setBoxLocked(email, to, dst)
	return nil
}

// Archive moves demo messages to Archive.
func (d *Demo) Archive(email, from string, validity uint32, uids []uint32) error {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.moveLocked(email, from, "Archive", validity, uids)
}

// Delete moves demo messages to Trash; from Trash it returns mail.ErrInTrash.
func (d *Demo) Delete(email, from string, validity uint32, uids []uint32) error {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	if from == "Trash" {
		return mail.ErrInTrash
	}
	return d.moveLocked(email, from, "Trash", validity, uids)
}

// PermanentDelete erases demo messages, only from Trash.
func (d *Demo) PermanentDelete(email, folder string, validity uint32, uids []uint32) error {
	d.wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	if folder != "Trash" {
		return mail.ErrNotTrash
	}
	if err := d.checkLocked(email, folder, validity); err != nil {
		return err
	}
	var keep []mail.Summary
	for _, m := range d.boxLocked(email, folder) {
		if !slices.Contains(uids, m.UID) {
			keep = append(keep, m)
		}
	}
	d.setBoxLocked(email, folder, keep)
	return nil
}

// demoAttachments gives every fifth demo message two attachments (one with a
// hostile name, shown sanitized like the real backend does).
func demoAttachments(uid uint32) []mail.Attachment {
	if uid%5 != 2 {
		return nil
	}
	return []mail.Attachment{
		{Index: 0, Filename: mail.SanitizeFilename("quarterly report.pdf"), ContentType: "application/pdf", Size: 182_400},
		{Index: 1, Filename: mail.SanitizeFilename("../../etc/cron.d/notes.txt"), ContentType: "text/plain", Size: 1_200},
	}
}

// DownloadDir returns DownloadTo, or an error when it is not set.
func (d *Demo) DownloadDir() (string, error) {
	if d.DownloadTo == "" {
		return "", errors.New("no download folder")
	}
	return d.DownloadTo, nil
}

// SaveAttachment writes a small fake file with the real safe writer, into
// destDir (or DownloadTo) only. Nothing else on disk is touched.
func (d *Demo) SaveAttachment(email, folder string, validity, uid uint32, index int, destDir string, overwrite bool) (string, error) {
	d.wait()
	d.mu.Lock()
	err := d.checkLocked(email, folder, validity)
	d.mu.Unlock()
	if err != nil {
		return "", err
	}
	atts := demoAttachments(uid)
	if index < 0 || index >= len(atts) {
		return "", mail.ErrNoAttachment
	}
	if destDir == "" {
		destDir = d.DownloadTo
	}
	return mail.WriteFileSafe(destDir, atts[index].Filename, strings.NewReader("demo attachment "+atts[index].Filename+"\n"), overwrite)
}
