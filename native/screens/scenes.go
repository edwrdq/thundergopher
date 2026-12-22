package screens

import (
	"fmt"
	"time"

	"gioui.org/layout"

	"github.com/edwrdq/thundergopher/mail"
)

// Scenes are the named states a headless render can show (see Prepare).
var Scenes = []string{"inbox", "accounts", "message", "message-html", "message-html-view", "message-html-pictures", "message-link", "settings", "settings-form",
	"compose", "compose-suggest", "compose-confirm", "compose-reply", "compose-discard", "compose-unicode", "help", "idle",
	"folders", "attachments", "batch-confirm", "move",
	"setup-welcome", "setup-provider", "setup-account", "setup-failed", "setup-theme", "setup-reading", "setup-mcp"}

// settle runs queued results until nothing is in flight or the timeout hits.
func (a *App) settle(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		a.drain()
		if a.accountsLoaded && !a.loading && !a.opening && !a.foldersLoading && !a.countsLoading && !a.acting && a.draftIdle() && !a.reader.html.loading && (a.view != viewSettings || a.set.themesLoaded) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("scene did not settle in %v", timeout)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Prepare puts a started app into a named scene for a headless render, driving
// the same code paths the user would (no frame loop: results are drained by
// hand). Only meant for the demo backend.
//
//	inbox         one account, nothing open (idle reader)
//	accounts      the combined inbox of every account
//	message       a plain-text message open
//	message-html  an HTML-only message open (plain-view marker)
//	message-html-view  a newsletter in the HTML view (the H key)
//	message-html-pictures  the same, opened there by the setting and with
//	              the pictures that are not in the message
//	message-link  a message with the open-link confirm bar showing
//	settings      the settings view
//	settings-form settings with an account being edited, a delete asked
//	              about and the theme picker open
//	compose          a half-written new message
//	compose-suggest  the same, typing in To with the autofill list open
//	compose-confirm  the "confirm send" step (the button is ready)
//	compose-reply    a reply to the plain-text message
//	compose-discard  a dirty draft with "discard draft?" asked
//	compose-unicode  accents, Cyrillic, Greek, CJK and emoji in the body
//	setup-welcome, setup-provider, setup-account, setup-failed,
//	              setup-theme, setup-reading, setup-mcp: the setup wizard at that step
//	              (setup-failed is a failed connection test)
//	folders       the folder panel with unread counts and a folder open
//	attachments   a message with attachments and the "save?" bar
//	batch-confirm several ticked messages and the "archive 3 messages?" bar
//	move          the move-to-folder picker
//	help          the keys overlay (?) over the inbox
//	idle          the idle reader (account, counts, key cheat sheet), cursor on the first mail
func (a *App) Prepare(scene string) error {
	a.Start()
	if err := a.settle(5 * time.Second); err != nil {
		return err
	}
	open := func(mailIdx int) error {
		for i, it := range a.items {
			if !it.Divider && it.Index == mailIdx {
				a.list.SetCursor(i)
				a.openItem(i)
				return a.settle(5 * time.Second)
			}
		}
		return fmt.Errorf("no mail %d", mailIdx)
	}
	switch scene {
	case "inbox":
		if i := a.firstRow(); i >= 0 {
			a.list.SetCursor(i + 2) // somewhere inside the list
		}
	case "idle":
		a.list.SetCursor(a.firstRow())
	case "folders":
		a.setFolder("Projects")
		if err := a.settle(5 * time.Second); err != nil {
			return err
		}
		a.list.SetCursor(a.firstRow())
	case "attachments":
		for i, m := range a.mails {
			if m.UID%5 == 2 {
				if err := open(i); err != nil {
					return err
				}
				a.reader.att = 1
				a.openSaveBar(a.msg, a.msg.atts[1], "/home/you/Downloads")
				return nil
			}
		}
		return fmt.Errorf("no demo message with attachments")
	case "batch-confirm":
		a.list.SetCursor(a.firstRow())
		a.tickRow()
		a.list.HandleKey("J", len(a.items))
		a.list.HandleKey("J", len(a.items))
		a.tickRow()
		a.list.HandleKey("J", len(a.items))
		a.tickRow()
		a.act(actArchive)
	case "move":
		a.list.SetCursor(a.firstRow())
		a.askMove()
	case "help":
		a.run(layout.Context{}, ActHelp)
	case "accounts":
		a.selectAll()
		if err := a.settle(5 * time.Second); err != nil {
			return err
		}
		a.list.SetCursor(a.firstRow())
	case "message":
		return open(1)
	case "message-html":
		return open(0)
	case "message-html-view", "message-html-pictures":
		if scene == "message-html-pictures" {
			a.settings.HTMLView, a.settings.RemotePictures = true, true
			a.SetPictureLoader(DemoPictures)
		}
		for i, m := range a.mails {
			if m.UID == demoNewsletterUID {
				if err := open(i); err != nil {
					return err
				}
				if !a.reader.html.on {
					a.toggleHTML()
				}
				return a.settle(5 * time.Second)
			}
		}
		return fmt.Errorf("no demo newsletter")
	case "message-link":
		if err := open(1); err != nil {
			return err
		}
		a.askLink("https://example.org/r/9f8e7d6c5b4a/redirect?campaign=weekly-digest&source=newsletter&medium=email&term=thursday-sync&content=header-link&session=4c1d2e3f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d")
	case "settings", "settings-form":
		a.view = viewSettings
		a.set.visible = true
		a.set.loadThemes()
		if err := a.settle(5 * time.Second); err != nil {
			return err
		}
		if scene == "settings-form" {
			if len(a.accounts) > 1 {
				a.set.startEdit(a.accounts[0])
				a.set.confirmDel = a.accounts[1].Email
			}
			a.set.picker.SetOpen(true)
			a.drain()
		}
	case "compose", "compose-suggest", "compose-confirm", "compose-discard":
		a.openCompose(nil)
		c := a.compose
		c.focus = focusNone
		c.to.SetTextEnd("grace@work.example.org")
		c.cc.SetTextEnd("alan@lists.example.org")
		c.subject.SetText("Lunch on Friday?")
		c.body.SetText("Hi Grace,\n\nAre you free for lunch on Friday? The new place near the lab has a quiet back room, so we can finally go through the cable lengths without shouting.\n\nAda")
		switch scene {
		case "compose-suggest":
			c.to.SetTextEnd("grace@work.example.org, ra")
			c.to.ShowFocus, c.to.ShowList = true, true
		case "compose-confirm":
			a.composeToConfirm()
			c.confirmAt = a.Now().Add(-time.Second)
		case "compose-discard":
			c.discarding = true
		}
	case "compose-unicode":
		a.openCompose(nil)
		c := a.compose
		c.focus = focusNone
		c.to.SetTextEnd("zoë@example.org")
		c.subject.SetText("Café ☕ 日本語")
		c.body.SetText("accents: café, Zoë, naïve, señor, Ångström, €5\nCyrillic: Привет, мир\nGreek: Καλημέρα κόσμε\nCJK: 日本語のテキスト, 中文, 한국어\nEmoji: 😀 🎉 👍\ncombining: e\u0301 n\u0303")
	case "setup-welcome", "setup-provider", "setup-account", "setup-failed", "setup-theme", "setup-reading", "setup-mcp":
		return a.prepareSetup(scene)
	case "compose-reply":
		if err := open(1); err != nil {
			return err
		}
		a.replyToOpen()
		if err := a.settle(2 * time.Second); err != nil {
			return err
		}
		if a.compose == nil {
			return fmt.Errorf("reply did not open")
		}
		a.compose.focus = focusNone
	default:
		return fmt.Errorf("unknown scene %q (have %v)", scene, Scenes)
	}
	return nil
}

// prepareSetup opens the wizard at a step by feeding its state machine the
// events a person would, with canned input and a canned failed test.
func (a *App) prepareSetup(scene string) error {
	a.startSetup(SetupFirstRun)
	u := a.setup
	if err := a.settle(5 * time.Second); err != nil {
		return err
	}
	// Wait for the theme list.
	for deadline := time.Now().Add(5 * time.Second); len(u.m.Themes()) == 0; a.drain() {
		if time.Now().After(deadline) {
			return fmt.Errorf("themes did not load")
		}
		time.Sleep(5 * time.Millisecond)
	}
	m := u.m
	if scene == "setup-welcome" {
		return nil
	}
	m.Handle(EvNext)
	if scene == "setup-provider" {
		m.Handle(EvDown) // Gmail
		return nil
	}
	m.Handle(EvDown)
	m.Handle(EvNext)
	m.SetField(FieldEmail, "ada@example.org")
	if scene == "setup-account" {
		return nil
	}
	m.SetField(FieldPassword, "scene-only")
	m.SetFocusField(1)
	fx := m.Handle(EvNext)
	if scene == "setup-failed" {
		m.TestFinished(fx[0].Gen, &mail.CheckError{Stage: "imap", Cause: mail.ErrAuth})
		m.SetField(FieldPassword, "")
		return nil
	}
	m.TestFinished(fx[0].Gen, nil)
	m.Handle(EvNext)
	if scene == "setup-theme" {
		m.Handle(EvDown)
		u.scrollTo = true
		return nil
	}
	m.Handle(EvNext)
	if scene == "setup-reading" {
		m.Handle(EvToggle)
		return nil
	}
	m.Handle(EvNext)
	return nil
}
