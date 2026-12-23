//go:build memdrive

package screens

// Exports for the memory measurement driver (cmd/thundergopher,
// -tags memdrive). Read-only by construction: they open, scroll and close
// messages and report counts. No message content leaves this file.

import (
	"fmt"
	"math/rand"
	"strings"
	"time"
	"unsafe"

	"gioui.org/layout"

	"github.com/edwrdq/thundergopher/mail"
)

// MemDo runs fn on the frame goroutine and wakes the window.
func (a *App) MemDo(fn func()) { a.post(fn) }

// MemReady reports whether the accounts and the list have loaded.
func (a *App) MemReady() bool { return a.accountsLoaded && !a.loading }

func (a *App) memRow(n int) int {
	for i, it := range a.items {
		if !it.Divider {
			if n == 0 {
				return i
			}
			n--
		}
	}
	return -1
}

// MemCount is the number of messages in the list.
func (a *App) MemCount() int { return len(a.mails) }

// MemOpen opens the n-th message of the list (0-based).
func (a *App) MemOpen(n int) bool {
	i := a.memRow(n)
	if i < 0 || a.view != viewMail {
		return false
	}
	a.list.SetCursor(i)
	a.openItem(i)
	return true
}

// MemOpened reports whether the open finished and whether it failed.
func (a *App) MemOpened() (done, failed bool) {
	return !a.opening && (a.msg != nil || a.msgErr != ""), a.msgErr != ""
}

// MemSize is the plain-text size of the open message, in bytes and chunks.
func (a *App) MemSize() (bytes, chunks int) {
	if a.msg == nil {
		return 0, 0
	}
	return len(a.msg.Body), len(a.msg.blocks)
}

// MemScroll scrolls the reader to the given fraction of its rows.
func (a *App) MemScroll(frac float32) {
	n := len(a.reader.vis)
	if n == 0 {
		return
	}
	a.reader.list.Position = layout.Position{BeforeEnd: true, First: min(n-1, int(frac*float32(n)))}
}

// MemScrollBy scrolls the open message by px pixels.
func (a *App) MemScrollBy(px int) {
	if v := &a.reader.html; v.shown() {
		v.top += px
		return
	}
	a.reader.list.Position.Offset += px
}

// MemViewHTML switches the open message to the HTML view.
func (a *App) MemViewHTML() { a.toggleHTML() }

// MemHTMLShown reports whether the HTML view is drawn, with its pictures.
func (a *App) MemHTMLShown() bool {
	v := &a.reader.html
	return v.shown() && v.doc != nil && !v.images.Busy()
}

// MemScrollList scrolls the message list by px pixels.
func (a *App) MemScrollList(px int) { a.list.MemScrollBy(px) }

// MemBack leaves the open message.
func (a *App) MemBack() { a.closeMessage() }

// ---- list size ----

// summaryBytes is the memory a summary list holds: its array plus the string
// data each entry points at (shared strings counted each time).
func summaryBytes(m []mail.Summary) (array, text int) {
	array = cap(m) * int(unsafe.Sizeof(mail.Summary{}))
	for _, s := range m {
		text += len(s.Account) + len(s.From) + len(s.FromAddr) + len(s.Subject)
	}
	return array, text
}

// MemList reports the list the app holds now. Call it on the frame goroutine.
func (a *App) MemList() []string {
	array, text := summaryBytes(a.mails)
	items := cap(a.items) * int(unsafe.Sizeof(Item{}))
	return []string{fmt.Sprintf("list held n=%d array_B=%d strings_B=%d rows=%d rows_B=%d", len(a.mails), array, text, len(a.items), items)}
}

// MemInboxes fetches each account's inbox and reports its size. Accounts are
// numbered, never named. It blocks: not for the frame goroutine.
func (a *App) MemInboxes() []string {
	accts, err := a.be.Accounts()
	if err != nil {
		return []string{"list accounts_failed=1"}
	}
	var out []string
	for i, ac := range accts {
		m, err := a.be.Inbox(ac.Email)
		array, text := summaryBytes(m)
		out = append(out, fmt.Sprintf("list account=%d n=%d array_B=%d strings_B=%d failed=%t", i+1, len(m), array, text, err != nil))
	}
	return out
}

// ---- emoji and CJK text (demo only) ----

// MemUnicode adds emoji and CJK to the demo's subjects and opened bodies, so
// that the driver shows what the fallback fonts cost. It does nothing unless
// the backend is the demo. Call it before Start, after MemSynth.
func (a *App) MemUnicode() {
	switch a.be.(type) {
	case *Demo, memSynthBackend:
		a.be = memUniBackend{a.be}
	}
}

type memUniBackend struct{ Backend }

// memRunes returns n code points from first, step apart.
func memRunes(first rune, n, step int) string {
	out := make([]rune, n)
	for i := range out {
		out[i] = first + rune(i*step)
	}
	return string(out)
}

// memUni is a line of Han, kana, Hangul and emoji (with a flag, a ZWJ family
// and a skin tone) that differs with seed.
func memUni(seed int) string {
	return memRunes(0x4E00+rune(seed*97%8000), 6, 13) + " " + memRunes(0x3042+rune(seed%20), 3, 2) + " " +
		memRunes(0xAC00+rune(seed*53%2000), 3, 28) + " " + memRunes(0x1F600+rune(seed%60), 2, 3) + " " +
		string([]rune{0x1F389 + rune(seed%5), 0x1F1EB, 0x1F1F7, 0x1F468, 0x200D, 0x1F469, 0x200D, 0x1F467, 0x1F44D, 0x1F3FD})
}

func (b memUniBackend) Inbox(email string) ([]mail.Summary, error) {
	in, err := b.Backend.Inbox(email)
	out := append([]mail.Summary(nil), in...)
	for i := range out {
		out[i].Subject = memUni(i) + " " + out[i].Subject
	}
	return out, err
}

func (b memUniBackend) OpenIn(email, folder string, uid uint32) (*mail.Message, error) {
	in, err := b.Backend.OpenIn(email, folder, uid)
	if err != nil || in == nil {
		return in, err
	}
	m := *in
	var lines []string
	for i := range 12 {
		lines = append(lines, memUni(int(uid)*12+i))
	}
	if m.HTML != "" {
		m.HTML = "<p>" + strings.Join(lines, "</p><p>") + "</p>" + m.HTML
	}
	m.Text = strings.Join(lines, "\n") + "\n" + m.Text
	return &m, nil
}

// ---- synthetic bodies (demo only) ----

// MemSynth replaces the demo inbox with 20 generated messages of about kb KB
// each, because the demo bodies are too small to measure anything. It does
// nothing unless the backend is the demo. Call it before Start.
// With html every message is an HTML newsletter with a picture in it.
func (a *App) MemSynth(kb int, html bool) {
	if d, ok := a.be.(*Demo); ok {
		a.be = memSynthBackend{d, kb, html}
	}
}

type memSynthBackend struct {
	*Demo
	kb   int
	html bool
}

func (s memSynthBackend) Inbox(string) ([]mail.Summary, error) {
	now := time.Now()
	out := make([]mail.Summary, 20)
	for i := range out {
		out[i] = mail.Summary{UID: uint32(i + 1), From: "Sender", FromAddr: "s@example.test", Subject: "synthetic " + itoa(i), Date: now.Add(-time.Duration(i) * time.Minute), Unread: true}
	}
	return out, nil
}

func (s memSynthBackend) OpenIn(_, _ string, uid uint32) (*mail.Message, error) {
	if s.html {
		m := memSynth(2*uid, s.kb)
		m.HTML = strings.Replace(m.HTML, "<body>", `<body><img alt="picture" width="300" height="300" src="`+demoPicture()+`">`, 1)
		return m, nil
	}
	return memSynth(uid, s.kb), nil
}

var (
	memWords = strings.Fields("the report meeting schedule update account invoice please review attached thanks team project release build status offer limited shipping order")
)

// memUniWords are non-ASCII words (accents, Cyrillic, CJK, emoji, symbols),
// written as code points so the source needs no fallback font.
var memUniWords = [][]rune{
	{'c', 'a', 'f', 0xE9}, {'n', 'a', 0xEF, 'v', 'e'}, {'s', 'e', 0xF1, 'o', 'r'},
	{0x41F, 0x440, 0x438, 0x432, 0x435, 0x442}, {0x43C, 0x438, 0x440},
	{0x65E5, 0x672C, 0x8A9E}, {0x4E2D, 0x6587}, {0x1F600}, {0x1F389},
	{0x2192}, {0x2713}, {0x2014}, {0x201C, 'q', 0x201D}, {0x20AC, '5'},
}

func memText(r *rand.Rand, n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte(' ')
		}
		if r.Intn(25) == 0 {
			b.WriteString(string(memUniWords[r.Intn(len(memUniWords))]))
		} else {
			b.WriteString(memWords[r.Intn(len(memWords))])
		}
		if r.Intn(9) == 0 {
			fmt.Fprintf(&b, " %d", r.Intn(100000))
		}
	}
	return b.String()
}

func memLink(r *rand.Rand) string {
	return fmt.Sprintf("https://click.example.test/t/%x%x?u=%x", r.Uint64(), r.Uint64(), r.Uint64())
}

// memSynth builds one message of about kb KB: even UIDs are newsletter HTML,
// odd ones plain text with long lines, links and quotes. Same UID, same text.
func memSynth(uid uint32, kb int) *mail.Message {
	r := rand.New(rand.NewSource(int64(uid)))
	m := &mail.Message{From: "Sender", FromAddr: "s@example.test", Subject: memText(r, 6), Date: time.Now()}
	var b strings.Builder
	if uid%2 == 0 {
		b.WriteString("<html><head><style>.a{color:#333;font-family:Arial}</style></head><body>")
		for b.Len() < kb<<10 {
			fmt.Fprintf(&b, `<table width="600" cellpadding="0" style="border-collapse:collapse"><tr><td style="padding:16px;font-size:14px;line-height:20px"><h2>%s</h2><p>%s <a href="%s">%s</a> %s</p><ul><li>%s</li><li>%s</li></ul></td></tr></table>`+"\n",
				memText(r, 4), memText(r, 40+r.Intn(60)), memLink(r), memText(r, 3), memText(r, 20), memText(r, 8), memText(r, 8))
		}
		b.WriteString("</body></html>")
		m.HTML = b.String()
		return m
	}
	for b.Len() < kb<<10 {
		switch r.Intn(5) {
		case 0:
			for i := 0; i < 2+r.Intn(8); i++ {
				b.WriteString("> " + memText(r, 12) + "\n")
			}
		case 1:
			b.WriteString("see " + memLink(r) + " and " + memLink(r) + "\n")
		case 2:
			b.WriteString(memText(r, 60+r.Intn(120)) + "\n") // long line
		default:
			b.WriteString(memText(r, 12) + "\n\n")
		}
	}
	m.Text = b.String()
	return m
}
