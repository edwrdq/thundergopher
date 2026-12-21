package screens

import (
	"strings"
	"testing"
	"time"
)

var replyDate = time.Date(2026, 12, 18, 9, 30, 0, 0, time.Local)

func origMsg() replySource {
	return replySource{
		Subject: "Lunch on Friday?", From: "Grace Hopper", FromAddr: "grace@work.example.org", Date: replyDate,
		MessageID:  "<m3@work.example.org>",
		References: []string{"<m1@work.example.org>", "<m2@work.example.org>"},
		To:         []string{"Ada <ada@example.org>", "bob@example.net"},
		Cc:         []string{"Cy <cy@example.net>", "ADA@example.org"},
		Body:       "Noon?\nBring the cable.\n",
	}
}

var ownAddrs = []string{"ada@example.org", "Work@Example.org"}

func TestReplyOne(t *testing.T) {
	p := buildReply(replyOne, origMsg(), ownAddrs)
	if p.to != "grace@work.example.org" || p.cc != "" {
		t.Errorf("to %q cc %q", p.to, p.cc)
	}
	if p.subject != "Re: Lunch on Friday?" {
		t.Errorf("subject %q", p.subject)
	}
	if p.inReplyTo != "<m3@work.example.org>" {
		t.Errorf("in-reply-to %q", p.inReplyTo)
	}
	if strings.Join(p.references, " ") != "<m1@work.example.org> <m2@work.example.org> <m3@work.example.org>" {
		t.Errorf("references %q", p.references)
	}
	want := "\n\nOn " + FullDate(replyDate) + ", Grace Hopper <grace@work.example.org> wrote:\n> Noon?\n> Bring the cable."
	if p.body != want {
		t.Errorf("body %q, want %q", p.body, want)
	}
}

func TestReplyHonorsReplyTo(t *testing.T) {
	s := origMsg()
	s.ReplyTo = []string{"Team List <list@work.example.org>", "boss@work.example.org"}
	p := buildReply(replyOne, s, ownAddrs)
	if p.to != "list@work.example.org, boss@work.example.org" {
		t.Errorf("to %q", p.to)
	}
	all := buildReply(replyAll, s, ownAddrs)
	if all.to != "list@work.example.org, boss@work.example.org" || all.cc != "bob@example.net, cy@example.net" {
		t.Errorf("reply-all to %q cc %q", all.to, all.cc)
	}
	// Blank Reply-To entries fall back to From.
	s.ReplyTo = []string{" ", ""}
	if p := buildReply(replyOne, s, ownAddrs); p.to != "grace@work.example.org" {
		t.Errorf("blank reply-to: %q", p.to)
	}
}

func TestReplyAll(t *testing.T) {
	p := buildReply(replyAll, origMsg(), ownAddrs)
	// Own addresses (any case, the second account too) are gone, no repeats.
	if p.to != "grace@work.example.org" {
		t.Errorf("to %q", p.to)
	}
	if p.cc != "bob@example.net, cy@example.net" {
		t.Errorf("cc %q", p.cc)
	}
	if p.subject != "Re: Lunch on Friday?" || p.inReplyTo != "<m3@work.example.org>" {
		t.Errorf("%+v", p)
	}
	// The sender who is also in To is not repeated in Cc.
	s := origMsg()
	s.To = append(s.To, "Grace <GRACE@work.example.org>")
	if p := buildReply(replyAll, s, ownAddrs); p.cc != "bob@example.net, cy@example.net" {
		t.Errorf("sender repeated: cc %q", p.cc)
	}
	// Nobody else: Cc stays empty.
	s = origMsg()
	s.To, s.Cc = []string{"ada@example.org"}, nil
	if p := buildReply(replyAll, s, ownAddrs); p.cc != "" || p.to != "grace@work.example.org" {
		t.Errorf("to %q cc %q", p.to, p.cc)
	}
}

func TestReplyAllToOwnMessageGoesToItsRecipients(t *testing.T) {
	s := origMsg()
	s.From, s.FromAddr = "Ada", "ada@example.org"
	s.To, s.Cc = []string{"bob@example.net", "grace@work.example.org"}, []string{"cy@example.net", "ada@example.org"}
	p := buildReply(replyAll, s, ownAddrs)
	if p.to != "bob@example.net, grace@work.example.org" || p.cc != "cy@example.net" {
		t.Errorf("to %q cc %q", p.to, p.cc)
	}
	// A plain reply stays literal: To is the sender.
	if p := buildReply(replyOne, s, ownAddrs); p.to != "ada@example.org" {
		t.Errorf("reply to own: %q", p.to)
	}
}

func TestReplySubjects(t *testing.T) {
	for in, want := range map[string]string{
		"Lunch": "Re: Lunch", "Re: Lunch": "Re: Lunch", "RE: Lunch": "RE: Lunch", "re:lunch": "re:lunch",
		"Fwd: Lunch": "Re: Fwd: Lunch", "": "Re:",
	} {
		s := origMsg()
		s.Subject = in
		if got := buildReply(replyOne, s, nil).subject; got != want {
			t.Errorf("reply %q -> %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"Lunch": "Fwd: Lunch", "Fwd: Lunch": "Fwd: Lunch", "FWD: Lunch": "FWD: Lunch", "Fw: Lunch": "Fw: Lunch",
		"fwd :x": "fwd :x", "Re: Lunch": "Fwd: Re: Lunch", "Forward plan": "Fwd: Forward plan", "": "Fwd:",
	} {
		s := origMsg()
		s.Subject = in
		if got := buildReply(replyForward, s, nil).subject; got != want {
			t.Errorf("forward %q -> %q, want %q", in, got, want)
		}
	}
}

func TestForward(t *testing.T) {
	p := buildReply(replyForward, origMsg(), ownAddrs)
	if p.to != "" || p.cc != "" || p.inReplyTo != "" || len(p.references) != 0 {
		t.Errorf("a forward has no recipients and no thread: %+v", p)
	}
	want := "\n\n---------- Forwarded message ----------\n" +
		"From: Grace Hopper <grace@work.example.org>\n" +
		"Date: " + FullDate(replyDate) + "\n" +
		"Subject: Lunch on Friday?\n" +
		"To: Ada <ada@example.org>, bob@example.net\n\n" +
		"Noon?\nBring the cable."
	if p.body != want {
		t.Errorf("body\n%q\nwant\n%q", p.body, want)
	}
	if p.subject != "Fwd: Lunch on Friday?" {
		t.Errorf("subject %q", p.subject)
	}
}

func TestReplyReferencesAreDedupedAndBounded(t *testing.T) {
	s := origMsg()
	s.References = []string{"<a>", "<b>", "<a>", "", "<c> <d>", "<m3@work.example.org>"}
	_, refs := s.threadIDs()
	if strings.Join(refs, " ") != "<a> <b> <m3@work.example.org>" {
		t.Errorf("refs %q", refs)
	}
	s.References = nil
	for i := 0; i < 60; i++ {
		s.References = append(s.References, "<r"+string(rune('a'+i%26))+string(rune('a'+i/26))+">")
	}
	_, refs = s.threadIDs()
	if len(refs) != maxReferences || refs[0] != s.References[0] || refs[len(refs)-1] != "<m3@work.example.org>" {
		t.Errorf("%d refs, first %q last %q", len(refs), refs[0], refs[len(refs)-1])
	}
	// No Message-ID: nothing to answer, nothing invented.
	s = origMsg()
	s.MessageID = ""
	if id, refs := s.threadIDs(); id != "" || len(refs) != 2 {
		t.Errorf("%q %q", id, refs)
	}
}

func TestReplyStripsLineBreaksFromHeaders(t *testing.T) {
	s := origMsg()
	s.Subject = "x\r\nBcc: evil@example.net"
	s.From = "G\nrace"
	s.ReplyTo = []string{"a@example.net\r\nBcc: e@example.net"}
	p := buildReply(replyAll, s, ownAddrs)
	for _, f := range []string{p.subject, p.to, p.cc, p.inReplyTo} {
		if strings.ContainsAny(f, "\r\n") {
			t.Errorf("line break in %q", f)
		}
	}
	if f := buildReply(replyForward, s, ownAddrs); strings.ContainsAny(f.subject, "\r\n") ||
		strings.Contains(strings.SplitN(f.body, "\n\n", 3)[1], "\r") {
		t.Errorf("forward: %q", f.subject)
	}
}

func TestReplyWithoutBodyHasNoQuote(t *testing.T) {
	s := origMsg()
	s.Body = " \n"
	if p := buildReply(replyOne, s, nil); strings.Contains(p.body, "\n>") {
		t.Errorf("%q", p.body)
	}
}

func TestReplyOnlyAddressWithoutName(t *testing.T) {
	s := origMsg()
	s.From = ""
	p := buildReply(replyOne, s, nil)
	if !strings.Contains(p.body, ", grace@work.example.org wrote:") {
		t.Errorf("%q", p.body)
	}
}
