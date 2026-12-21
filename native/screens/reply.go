package screens

import (
	"maps"
	"regexp"
	"strings"
	"time"

	"github.com/edwrdq/thundergopher/native/ui"
)

// Reply, reply-all and forward as pure functions: they turn the original
// message into the prefill of a compose. Nothing here touches the network or
// can send; the person still has to click send and confirm.

type replyKind uint8

const (
	replyOne replyKind = iota
	replyAll
	replyForward
)

// replySource is what a reply needs to know about the original message. The
// address lists hold "Name <addr>" or bare addresses.
type replySource struct {
	Subject    string
	From       string // display name of the sender, may be empty
	FromAddr   string
	Date       time.Time
	MessageID  string
	References []string
	To, Cc     []string
	ReplyTo    []string
	Body       string // plain text
}

// replyPlan is the prefill: the fields of composeInit that a reply decides.
type replyPlan struct {
	to, cc     string
	subject    string
	body       string
	inReplyTo  string
	references []string
}

// maxReferences bounds the References header of a long thread: the first id
// (the root) and the newest ones are kept.
const maxReferences = 20

var reFwdSubject = regexp.MustCompile(`(?i)^(fwd?|fw)\s*:`)

// oneLine drops line breaks and other control characters, so text from a
// received message can never add a header line.
func oneLine(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == 0x85 || r == 0x2028 || r == 0x2029 {
			return -1
		}
		return r
	}, s))
}

// forwardSubject is "Fwd: " + subject, unless it already starts with fwd:,
// fw: (any case), so forwards never stack.
func forwardSubject(subject string) string {
	s := oneLine(subject)
	if reFwdSubject.MatchString(s) {
		return s
	}
	return strings.TrimSpace("Fwd: " + s)
}

// addrKey is the comparison key of an address: bare, lower case.
func addrKey(s string) string { return strings.ToLower(ui.BareAddr(oneLine(s))) }

// dedupAddrs removes empty entries, entries whose address is in skip, and
// repeats (case-insensitive); skip gains every address kept. Order is kept.
// The entries are returned bare: no display names, which keeps a comma in a
// name from splitting an address in the compose field.
func dedupAddrs(list []string, skip map[string]bool) []string {
	var out []string
	for _, s := range list {
		k := addrKey(s)
		if k == "" || skip[k] {
			continue
		}
		skip[k] = true
		out = append(out, ui.BareAddr(oneLine(s)))
	}
	return out
}

// attribution is "On <date>, <name> <addr> wrote:".
func (s replySource) attribution() string {
	from := oneLine(s.FromAddr)
	name := oneLine(s.From)
	switch {
	case name != "" && from != "" && name != from:
		from = name + " <" + from + ">"
	case from == "":
		from = name
	}
	return "On " + FullDate(s.Date) + ", " + from + " wrote:"
}

// quoted is the plain body quoted with "> ", or "" when there is none.
func (s replySource) quoted() string {
	if strings.TrimSpace(s.Body) == "" {
		return ""
	}
	return quoteLines(strings.TrimRight(strings.ReplaceAll(s.Body, "\r\n", "\n"), "\n"))
}

// threadIDs is In-Reply-To and References for a reply: the original's
// References followed by its Message-ID, without repeats, bounded.
func (s replySource) threadIDs() (string, []string) {
	id := oneLine(s.MessageID)
	var refs []string
	seen := map[string]bool{}
	for _, r := range append(append([]string{}, s.References...), id) {
		r = oneLine(r)
		if r == "" || strings.ContainsAny(r, " \t") || seen[r] {
			continue
		}
		seen[r] = true
		refs = append(refs, r)
	}
	if len(refs) > maxReferences {
		refs = append([]string{refs[0]}, refs[len(refs)-(maxReferences-1):]...)
	}
	return id, refs
}

// buildReply makes the prefill of a reply, reply-all or forward. own are the
// addresses of the person's own accounts (any case): they never end up in To
// or Cc of a reply-all.
func buildReply(kind replyKind, src replySource, own []string) replyPlan {
	subject := oneLine(src.Subject)
	switch kind {
	case replyForward:
		return replyPlan{
			subject: forwardSubject(subject),
			body:    "\n\n---------- Forwarded message ----------\n" + src.forwardHeader() + "\n\n" + strings.TrimRight(strings.ReplaceAll(src.Body, "\r\n", "\n"), "\n"),
		}
	}
	p := replyPlan{subject: replySubject(subject)}
	p.inReplyTo, p.references = src.threadIDs()
	p.body = "\n\n" + src.attribution()
	if q := src.quoted(); q != "" {
		p.body += "\n" + q
	}

	// Reply-To wins over From.
	target := src.ReplyTo
	if len(dedupAddrs(target, map[string]bool{})) == 0 {
		target = []string{src.FromAddr}
	}
	seen := map[string]bool{}
	if kind == replyOne {
		p.to = strings.Join(dedupAddrs(target, seen), ", ")
		return p
	}

	mine := map[string]bool{}
	for _, o := range own {
		if k := addrKey(o); k != "" {
			mine[k] = true
		}
	}
	for k := range mine {
		seen[k] = true
	}
	to := dedupAddrs(target, seen)
	rest := dedupAddrs(append(append([]string{}, src.To...), src.Cc...), seen)
	if len(to) == 0 {
		// Replying to a message the person wrote: the people it went to are
		// who the reply is for.
		skip := maps.Clone(mine)
		to = dedupAddrs(src.To, skip)
		rest = dedupAddrs(src.Cc, skip)
	}
	p.to, p.cc = strings.Join(to, ", "), strings.Join(rest, ", ")
	return p
}

// forwardHeader is the From, Date, Subject and To lines of a forward.
func (s replySource) forwardHeader() string {
	from := oneLine(s.FromAddr)
	if name := oneLine(s.From); name != "" && from != "" && name != from {
		from = name + " <" + from + ">"
	} else if from == "" {
		from = name
	}
	var to []string
	for _, t := range s.To {
		if t = oneLine(t); t != "" {
			to = append(to, t)
		}
	}
	return "From: " + from + "\nDate: " + FullDate(s.Date) + "\nSubject: " + oneLine(s.Subject) + "\nTo: " + strings.Join(to, ", ")
}
