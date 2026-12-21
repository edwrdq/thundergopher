# v0.1.0 release checklist (manual)

A numbered runbook for the maintainer, to run by hand with real accounts before
tagging. Nothing here is covered by automated tests: the tests use in-process
servers and never touch a real account. `docs/native-manual-test.md` is the longer
UI feel checklist; this one is the release gate.

Rules for yourself while testing:

- Use test messages with obvious subjects (for example `tg-test 1`). Do not paste
  real mail content, addresses or passwords into issues, logs or commits.
- Each item is **PASS** only if every listed criterion holds. Write down the
  item number of any failure and what you saw.
- Needed: Proton Mail Bridge running and signed in, a second address of yours
  (call it ADDR2) that you can read, and optionally a throwaway Gmail account.

## 0. Build

Build from a clean checkout of the release branch:

```sh
go build -tags novulkan -trimpath -o thundergopher ./cmd/thundergopher
go build -trimpath -o thundergopher-mcp ./cmd/thundergopher-mcp
```

- PASS: both commands finish with no error and both binaries exist.

## 1. Fresh-config first run (wizard)

```sh
XDG_CONFIG_HOME=$(mktemp -d) ./thundergopher
```

Keep that temporary directory path; items 2 to 9 can reuse it (export the same
`XDG_CONFIG_HOME`) or use your normal config.

1. The setup wizard opens by itself (no accounts).
2. Choose **Proton Mail (via Bridge)**; enter your Bridge address and the
   **Bridge-generated password**.
3. The connection test runs and passes for IMAP and SMTP, and no mail is sent
   (check the Sent folder afterwards).
4. Pick a theme: it previews live; Esc restores the old one; Enter keeps it.
5. Leave MCP off for now. Save.

- PASS: the inbox shows your real messages. The password is not in
  `$XDG_CONFIG_HOME/thundergopher/` (run `grep -ril '<part of password>'` on
  that directory; it should find nothing) and is in the OS keyring.
- PASS: with the keyring locked or absent, saving shows a plain error and no
  account is written.
- FAIL: a plaintext password anywhere in the config directory.

## 2. Send with Bcc (Bridge)

Compose (`c`) a message: To = your own Bridge address, Cc = (leave empty or use
a third address you can read), Bcc = ADDR2, subject `tg-test bcc`. Confirm with
the compose confirm button.

- PASS: the message arrives in the inbox of the To address and in ADDR2's inbox.
- PASS: open the **raw source** of the copy received at the To address (and Cc,
  if used): it has **no `Bcc:` header** and ADDR2 appears nowhere in it.
- PASS: the Bcc recipient's copy also has no `Bcc:` header (it was delivered by
  envelope only).
- Note: a saved **draft** is allowed to contain a `Bcc:` header (it is only used
  to refill the form). Only the sent message must not.
- FAIL: ADDR2 visible in any header of a delivered copy.

## 3. Drafts: save, close, reopen, replace

1. Start a compose, type a subject `tg-test draft` and a body line. Press
   `ctrl-s`.
2. Press Esc and answer the prompt (keep or discard as offered). If asked, keep
   the draft.
3. Go to the Drafts folder (`g n` until Drafts). Move the cursor to the draft
   and press `E`.
4. Check the fields (To, Cc, Bcc, subject, body) came back as you left them.
5. Edit the body, press `ctrl-s` again, close compose.
6. Look at Drafts (and the web/other client if you have one).

- PASS: after step 6 **exactly one** draft with that subject exists, containing
  the edited body (the first version was replaced, not duplicated).
- PASS: nothing was sent (Sent folder unchanged, no mail arrived).
- Also: type, wait several seconds without pressing anything (autosave), and
  check that still no duplicate appears.
- FAIL: two drafts with the same subject, or a lost body.

## 4. Exactly one Sent copy

Send a message `tg-test sent 1` to yourself. Wait about 10 seconds. Refresh the
Sent folder (switch folders and back).

- PASS: exactly **one** copy of `tg-test sent 1` in Sent.
- PASS: the stored draft for that message (if any) is gone from Drafts after the
  send.
- Repeat once with a message that had a Bcc.
- FAIL: zero copies, or two. Record which provider/server you used (Bridge
  itself may file a Sent copy; the app must not add a second one).

## 5. Reply, reply all and forward

Use a message you sent to yourself with another address of yours in Cc.

- `r` (reply): To is the sender only; the subject starts with `Re: ` (once, even
  when replying to a reply); the body quotes the original with a visible quote
  marker and an attribution line; nothing is sent.
- `R` (reply all): To/Cc contain the sender and everyone else, **not your own
  address**; no Bcc.
- `F` (forward): the subject starts with `Fwd: `; recipients are empty; the
  original body is included; nothing is sent.
- Send one reply to yourself, then view the raw source of what arrived:
  `In-Reply-To` is the Message-ID of the original, and `References` ends with
  that Message-ID (and keeps the earlier chain when replying to a reply).
- PASS: all of the above. In another mail client the reply threads under the
  original.
- FAIL: wrong recipients, doubled `Re: Re:`, missing threading headers.

## 6. Folders and actions

1. Switch folders with `g n`, `g p`, `g i`; unread counts show and the list
   follows the folder.
2. `u` toggles read/unread on a message; check in another client.
3. `s` stars; `e` archives (message leaves the inbox and appears in Archive or
   the provider's equivalent); `m` moves to a chosen folder; `d` moves to Trash
   (message appears in Trash).
4. In Trash, `d` asks for confirmation before deleting permanently; Esc cancels
   and nothing is deleted; `y` deletes.
5. Multi-select: `v`, tick with `t`, act; a confirm bar appears first.
6. **Open an unread message** (Enter) and then check it in another client or
   after refresh.

- PASS: every action takes effect once and only after its confirmation where
  one is described.
- PASS: item 6: the message is **still unread** after opening (default
  settings; the `mark_read_on_open` setting is off).
- FAIL: opening marks the message read, or a delete happens without asking.

## 7. Saving attachments

Open a message with an attachment (send yourself one from another client).

1. `n`/`N` select an attachment, `S` starts the save.
2. A confirm bar asks where/whether to save; choose a folder you control.
3. Confirm. Then save the same attachment again to the same folder.

- PASS: the file is written in the chosen folder with a sanitised name, and
  opens as the original (compare checksums with `sha256sum`).
- PASS: the second save does not silently overwrite (it asks or picks a new
  name).
- PASS: the app never opens or runs the file.
- FAIL: file written without confirmation, or outside the chosen folder.

## 8. Layouts

Look at, at the default size and at a narrow size (`./thundergopher -size 900x600`):

- The wizard (every step, including the failed-test screen: enter a wrong
  password on purpose).
- The settings panel (`g s`).
- The help overlay (`?`).

- PASS: no clipped or overlapping text, panel labels visible, the focused field
  clear, and every colour follows the theme (try one dark and one light theme).
- FAIL: unreadable contrast, text running outside a panel, a screen you cannot
  leave with Esc.

## 9. HTML mail in the browser (`b`)

Open a real newsletter (one with images and links), press `b`.

1. The browser opens a local page. Images from the sender do not load (remote
   content is blocked) and no script runs.
2. While the page is open, list the temp directory:
   `ls -la "$XDG_RUNTIME_DIR"` (look for a file the app created recently).
3. Close the browser tab, then wait a few seconds, quit the app, and list again.

- PASS: the page shows the layout without remote content.
- PASS: the temporary file is **gone** after the tab is closed (or at the latest
  when the app quits).
- NOTE: if your browser is a Snap or Flatpak package it may be unable to read
  the file; that is a known, untested limit, not a failure of this item.
- FAIL: the temp file remains after quitting.

## 10. MCP (create-draft, read, never send)

Enable MCP for **one** account (wizard step or `mcp` in the config), and register
`./thundergopher-mcp` with an MCP client (or drive it by hand over stdio).

1. `list_accounts` returns only the account you enabled.
2. `list_inbox` and `read_message` return real messages. Afterwards, check that
   the message you read is **still unread**.
3. `create_draft` with To = your own address: a draft appears in Drafts with a
   subject beginning `[AI draft] `.
4. `create_draft` with To = an address that is **not** yours and not in
   `draft_recipients`: the call is refused with an error and **no** draft is
   created.
5. Watch the Sent folder during all of this.

- PASS: items 1 to 4 behave as described and nothing new appears in Sent that
  you did not confirm yourself.
- PASS: the tool list is exactly `list_accounts`, `list_inbox`, `search`,
  `read_message`, `create_draft` (no send, delete or move tool).
- Remember: no MCP client has been tested with this server yet; note which
  client you used and any protocol problems.
- FAIL: any mail sent, a draft to a foreign address, or a missing `[AI draft]`
  prefix.

## 11. Optional: Gmail with a throwaway account

Use a throwaway Gmail account with an app password (not your real one).

1. Add it through the wizard, choosing the Gmail preset.
2. The connection test passes for IMAP and SMTP.
3. Send a message to yourself; check for exactly one Sent copy (Gmail files its
   own; the app must not add a second).
4. Save and reopen a draft (item 3 criteria).

- PASS: all of the above. Any failure here means the Gmail preset (or the
  Sent-copy policy for it) is wrong; fix or caveat it before release.
- Same applies to iCloud, Fastmail and Yahoo if you ever test them. They stay
  documented as untested until you do.

## Sign-off

Release only when items 0 to 10 are PASS. Record the date, the commit hash
(`git rev-parse --short HEAD`) and any failure in the release PR or notes. Do not
include any message content or address in that record.
