# Native compose and send (phase 4)

Compose is the one screen that can send mail, so this phase is deliberately
conservative. This document covers how sending is fenced in, what the compose
view does and where it differs from `frontend/src/Compose.tsx`, and a text
editing report.

Evidence levels used below:

- **auto**: verified by an automated test in this repo (no GPU, no network).
  Editing tests drive a real `gioui.org/io/input.Router` with `key.Event`,
  `key.EditEvent`, `pointer.Event` and `transfer.DataEvent`, the way a window
  does.
- **source**: verified only by reading Gio v0.10.3 (`~/go/pkg/mod/gioui.org@v0.10.3`).
- **human**: needs a person in a real window. Not verified here.

No real mail was sent and no SMTP server was contacted while building this.

## How sending is fenced in

Call chain, and the only one:

```
native/screens/compose.go  composeEvents   confirm button Clicked (mouse, or Enter/Space on the focused button)
  -> compose_confirm.go    activateConfirm  gates: step, 600 ms, sending/done guard, local validation
  -> compose_confirm.go    doSend           goroutine
  -> core.Sender.Send      (interface)      core/send.go: (*Service).Send
  -> mail.SendCc           mail/smtp.go     SMTP
```

- `core.Sender` is `Send(email string, to, cc []string, subject, body string) error`.
  `*core.Service` implements it (resolves the account from its cache, calls
  `mail.SendCc`). Demo mode passes `screens.Demo`, which records the message in
  memory after 400 ms and never touches the network. Real mode passes
  `core.New()`.
- `mail.Send` keeps its signature (the Wails `MailService` uses it) and now
  delegates to `mail.SendCc(a, to, cc, ...)`. Cc is validated like To (CR/LF,
  address parsing), written as a `Cc:` header only when not empty, and added
  to RCPT TO. No Bcc.
- `core/sendguard_test.go` walks every non-test `.go` file from the module
  root (skipping `frontend`, `node_modules`, `.git`, `bin`, `build`, `docs`)
  and fails when a file outside this allowlist matches `\.Send\(|SendCc\(`:

  | File | Why |
  | --- | --- |
  | `core/send.go` | defines `Sender`/`Service.Send`, calls `mail.SendCc` |
  | `mail/smtp.go` | defines `mail.Send` and `mail.SendCc` |
  | `mailservice.go` | the Wails app's compose confirm path, unchanged |
  | `native/screens/compose_confirm.go` | the only native caller |
  | `cmd/smtptest/main.go` | manual SMTP smoke test, run by hand only; never by tests or the apps |

  A second test pins the native call to the function `doSend`, and checks the
  allowlist has no stale entries. `core.TestNoSendPath` (no `mail.Send` /
  `CheckSMTP` in `core/*.go` except `send.go`) and
  `screens.TestNoSendPath` (no `mail.Send`, `CheckSMTP`, `net/smtp` anywhere in
  `native/screens`, `native/ui`, the native command, and no send call outside
  `compose_confirm.go`) were updated, not loosened.
- `core/core.go`'s package comment still says there is no send path in core.
  It was not edited (outside this phase's files); `core/send.go` carries the
  accurate note.

Confirm flow, as in `Compose.tsx`:

1. Edit step: `send` is disabled while To is empty. It only moves to the
   confirm step (after local validation: no recipients, invalid address,
   subject with a line break, account missing; the messages are written in
   the UI, never server text).
2. Confirm step "confirm send" shows from / to / cc / subject. The confirm
   `send` is disabled for 600 ms (`wait...`, injectable `App.Now`), then `send`.
   `back` returns to edit.
3. Activation sets a guard (`sending`) synchronously, before the goroutine
   starts: two activations in one frame, or click plus Enter, send once. While
   sending the label is `sending...` and both buttons are disabled.
4. Failure: `send failed · check the account and try again`. The error value is
   dropped (bool only), never printed or logged, never retried. The gate re-arms
   (600 ms) and the user may press send again by hand.
5. Success: the draft closes, view returns to mail, a status-line segment
   `sent to a@b, ...` shows for 10 s (not a modal), and the addresses join the
   autofill contacts for the session. The guard (`done`) stays set for that
   draft.
6. Nothing else can send: no key binding (tests press Enter, Space, ctrl+Enter,
   ctrl+S, c, r, y, Tab with nothing focused), no timer, retry, flag or demo
   path. Enter on the edit step's send button only opens the confirm step.

## Compose view

- Opens in the reader column. Panel label `compose`, `compose — reply`, or
  `confirm send`. Keys: `c` new, `r` reply (only from Normal mode; the key code
  is in `App.handleKeys`/`onKey`, kept together so the full keymap can move).
  While composing, j/k, Enter and `/` do nothing behind the draft.
- From: `ui.Picker` over accounts, `Name <email>`. Default is the active
  account, the first one in all-accounts mode. A reply defaults to the account
  the message is in (see deviations).
- To and Cc: `ui.RecipientInput`, autofill as in `RecipientInput.tsx` (part
  after the last `,` or `;`; contacts are senders of the loaded list plus
  addresses sent to this session, de-duplicated by lowercase address; entered
  addresses excluded; prefix matches first; max 6; hidden when the only hit
  equals the typed text; arrows move, Tab/Enter accept as `addr, `, Esc closes
  only the list). The list is drawn like the picker's list (`op.Defer`).
- Subject: `ui.Input`. Body: `ui.TextArea` (`widget.Editor`, not material), 1px
  Border, BorderHover when focused, wraps, scrolls.
- Reply: To = sender, Subject = `Re: ` + subject unless it already starts with
  `re:` (case-insensitive, spaces before the colon allowed), body = two blank
  lines, `On <date>, <name> <addr> wrote:` and the plain body with `> ` on every
  line. Caret at the top, body focused.
- Dirty rule: a reply is a draft only once To, Subject or the body differ from
  the prefill (whitespace-only body changes do not count) or Cc has text. A new
  message is dirty if To, Cc, Subject or body has non-whitespace.
- Leaving a dirty draft is blocked everywhere: opening a message, folders,
  accounts, all accounts, settings, a search, switching account, Escape
  (first Esc leaves the focused field, the next asks, Esc again keeps editing)
  and the window manager's close button. The inline question is
  `discard draft?  [discard] [keep editing]`. Not dirty: leaving just closes.
  While sending, leaving is refused.

### Window close button

The brief said Gio cannot veto it. In v0.10.3 it can: `app.ClosingEvent` is
delivered on the window event loop and `Abort()` keeps the window open
(`app/system.go`, `os_wayland.go` `requestClose`, `os_x11.go` WM_DELETE_WINDOW).
`cmd/thundergopher-native/main.go` handles it: with a dirty draft or a send in
flight it calls `Abort()`; "discard" then closes the window with
`Perform(system.ActionClose)`. Logic is **auto** (`CloseRequested`); the real
close button is **human** (not tried here). `DestroyEvent` itself cannot be
vetoed, so a killed process or `SIGTERM` loses the draft. No drafts are stored.

### Deviations from Compose.tsx

- Cc exists here (the web UI has none).
- Reply From: the account the message arrived in, not the active one. In
  all-accounts mode the active one would send from the wrong address.
- Reply body is prefilled with the quote; the web UI starts empty.
- Edit step also validates addresses locally before the confirm step.
- Esc on the confirm step goes back to edit (in the web UI it sets a flag
  that is invisible there).
- The body fills the rest of the panel (at least 6em) instead of a fixed
  14em, and there is no outer scroll: on a very short window the buttons can be
  clipped.
- Navigation while composing is blocked rather than discarding silently.
- No "sent" panel step: compose closes at once and the status segment says it.
- Not done: the folders-panel "compose" entry (only `c`), drafts, attachments,
  Bcc, the full keymap.

## Fixes found on the way

- `ui.Button.Clicked` lost every click when it was called after `Layout` in the
  same frame (`widget.Clickable.Layout` drains the click queue). All the
  settings buttons called it that way, so with the mouse they likely never
  fired. `Button` now keeps the activations from `Layout`; tested for both call
  orders (`TestButtonClickedWorksBeforeAndAfterLayout`). Compose calls
  `Clicked` before `Layout` anyway.
- ctrl+Backspace / ctrl+Delete do nothing in `widget.Editor` on Linux and
  Windows (see below). `ui.TextArea` and `ui.Input` now handle them.

## Text editing report

Machine: Linux, Wayland session with XWayland, Go 1.27. Timing numbers are from
a headless context (layout and event handling, no GPU painting).

| Area | Result | Evidence |
| --- | --- | --- |
| Typing, Enter inserts newline, arrows, Backspace/Delete | works | auto |
| Selection with shift+arrows, ctrl+shift+arrows, shift+Home | works; typing replaces the selection | auto |
| Selection with the mouse: drag, double click (word), triple click (line) | works | auto through pointer events; real pointer feel is human |
| Select all (ctrl+A), copy (ctrl+C), cut (ctrl+X) | writes `application/text` to the clipboard request | auto (`Router.WriteClipboard`) |
| Paste (ctrl+V) | editor requests the clipboard, a `transfer.DataEvent` inserts the text | auto |
| Clipboard on Wayland | `wl_data_device` selection, mime types `text/plain;charset=utf8`, `UTF8_STRING`, `text/plain`, `TEXT`, `STRING`. No primary-selection protocol | source; copying to and from other apps is human |
| Clipboard on X11 | owns `CLIPBOARD` and `PRIMARY` on write, reads `CLIPBOARD` as `UTF8_STRING`; answers TARGETS. Middle-click paste is not implemented | source; human |
| Undo / redo | exists: ctrl+Z, ctrl+shift+Z. **ctrl+Y does nothing.** Each typed edit event is its own history entry (undo goes back about one character at a time). A prefill (`SetText`, the reply quote) is in the history, so ctrl+Z can remove it; history cannot be cleared from outside | auto and source |
| Word movement ctrl+Left/Right | works | auto |
| ctrl+Backspace / ctrl+Delete | **broken in Gio v0.10.3 on Linux/Windows** (the editor's shortcut branch returns before the delete-word case, because `ModShortcut == ModShortcutAlt == ModCtrl`). Fixed in `native/ui/wordkeys.go`; same word rule as Gio (run of spaces or of non-spaces) | auto, found by a failing test |
| Home / End | line start / end (laid-out lines) | auto for hard newlines; wrapped-line behaviour by source |
| ctrl+Home / ctrl+End | text start / end | auto |
| Wrapping | wraps at the width at word boundaries, an unbroken 300-character word breaks across lines; content scrolls vertically, caret kept in view, wheel scroll supported | auto (wheel feel: human) |
| Tab | not text: the editor does not claim it, so the window moves focus (To, Cc, Subject, Body order). A literal tab cannot be typed; pasting one keeps it | auto |
| Non-ASCII text | accents, combining marks, CJK, emoji and a ZWJ family round-trip exactly; Backspace and arrows act on grapheme clusters (the ZWJ family is one step) | auto |
| Non-ASCII drawing | DM Mono has accented Latin and `€£¥` only. Cyrillic, Greek, CJK, emoji and most arrow glyphs come from system fonts. **In the render on this machine accents, Cyrillic and Greek draw, but CJK, Korean, emoji and `☕` draw as empty boxes** even though Noto CJK and Noto Color Emoji are installed. Cause not investigated (suspects: `.ttc` collections not used as fallback, colour bitmap emoji not drawable). The text itself is intact, only the display is wrong; the reader has the same limit | `compose-unicode.png`; coverage numbers by `TestDMMonoGlyphCoverage` |
| Long paste, 100 KB (108,740 runes, wrapped, about 450 lines) | paste plus first layout about 22 ms; a later frame about 30 microseconds; one keystroke at 100 KB (two frames) about 11 ms; ctrl+End under 0.1 ms; `Insert` without layout about 18 ms (3 runs, 16-core machine, no GPU painting) | auto, `TestTextAreaLongPasteTiming` |
| IME and compose key, logic | `key.CompositionEvent` + `key.EditEvent` replaces the composition range; the editor reports selection and snippet to the platform; `key.SelectionEvent` moves the caret | auto |
| IME on Wayland | text-input-v3 (preedit, commit, surrounding text, cursor rectangle) | source; a real IME (fcitx5, ibus) is human |
| IME on X11 | no XIM: `XFilterEvent` is called without an input method, so there is no preedit on X11. CJK input on X11 is likely not usable | source; human |
| Compose key and dead keys | handled in-process through xkbcommon compose tables on Wayland and X11 (needs a valid `LANG`/`LC_ALL` locale) | source; human |
| Context menu, spellcheck, drag-and-drop of text | none | source |
| Caret blink, text cursor shape | blinks for 10 s after the last input, then stays solid; I-beam cursor over the field | source; human |

### What is still painful

- CJK and emoji draw as boxes here (see above); needs an investigation of
  Gio's system-font fallback, or embedding a fallback font.
- No ctrl+Y, and undo is per keystroke. A reply quote can be undone away.
- No IME on X11; Wayland IME untested with a real input method.
- Clipboard with other apps, and the primary selection, untested in a real
  window; middle-click paste does not exist.
- No tab character, no context menu, no spellcheck, no text drag-and-drop.
- The window close veto is untested in a real window.
- The body fills the panel, so on a very short window the actions can be
  clipped; there is no outer scroll.
- Compose has no entry in the folders panel (only `c` and `r`), no drafts, no
  attachments, no Bcc.
- The Wails UI and `core/core.go` comments are not updated for the new
  `Cc`/`Sender` path.

## Renders

Headless, demo mode, `thundergopher-native -demo -png out.png -screen <scene>`
with scenes `compose`, `compose-suggest`, `compose-confirm`, `compose-reply`,
`compose-discard`, `compose-unicode`.
