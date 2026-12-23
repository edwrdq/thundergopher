# Native app: manual test checklist

A checklist for a person to run by hand in a real window. It covers the
Gio app in `cmd/thundergopher`. Automated tests cannot see a real
window, a real clipboard, a real input method or a real display, so most of
these steps need a person.

Each item is marked with one of two labels:

- **not verifiable automatically**: no test covers this. Only a person can check it.
- **has automated test (check feel only)**: a test in the repo covers the logic.
  The person still checks how it feels in a real window. The test name and file
  are given.

## Before you start

1. Build the app from the repo root:

   ```
   go build -tags novulkan ./cmd/thundergopher
   ```

   The `novulkan` tag is required. See `docs/native.md`.

2. Start in demo mode for safe testing:

   ```
   ./thundergopher -demo
   ```

   Demo mode has 3 fake accounts and 40 fake mails. Sending in demo mode
   only records the message in memory. Nothing goes to the network.

3. Steps marked **[real account]** need a real mail account. Run the app
   without `-demo` for those steps only.

4. **Warning: sending with a real account sends real mail.** In a
   **[real account]** step, send only to your own address. Do not send to
   anyone else.

5. Optional: `-size WxH` sets the window size (default `1280x800`). Use a
   small size, such as `800x360`, for the small-window steps. `-theme NAME`
   picks a theme at start.

6. The `-scale` flag only applies to `-png` renders. Do not use it for
   HiDPI checks. Set the display scale in your desktop settings instead.

7. The memory driver (`-tags novulkan,memdrive`, see `docs/native-memory.md`) needs a
   visible window. A covered or minimised Wayland window gets no frames, and the
   driver gives up after 60 s. It then writes `failed no frame for 60 s; keep the window visible` to its
   output file (or stderr). Keep the window visible while it runs.

Keys used below come from `native/screens/keymap.go`. Press `?` at any time
to see the full key list in the app.

## 1. Clipboard with another app

- [ ] Open a message. Select a few words in the body with
  the mouse. Press ctrl+C. Paste into a text editor in another app.
  Expected: the same words appear. Marker: **not verifiable automatically**.
- [ ] Copy a line of text from another app (for example a text editor).
  Open compose with `c`. Click the **To** or **Subject** field and press
  ctrl+V. Expected: the text appears. Marker: **not verifiable automatically**.
- [ ] Inside the app, in the compose body, type some text, press ctrl+A, then
  ctrl+C. Click the body again and press ctrl+V. Expected: the text is pasted
  back. Marker: **has automated test (check feel only)**: `TestTextAreaCopyCutPaste`
  in `native/ui/textarea_test.go`. This only checks in-app copy and paste, not
  the system clipboard.
- [ ] Middle-click paste. Expected: nothing is pasted. The source notes say
  middle-click paste is not implemented. Marker: **not verifiable automatically**.

## 2. Accented input, dead keys, compose key, CJK IME

- [ ] Open compose with `c`. In the **Subject** field, type accented letters
  (for example `é`, `ü`, `ñ`). Expected: they appear, and Backspace removes
  one whole letter. Marker: **has automated test (check feel only)**:
  `TestTextAreaNonASCII` in `native/ui/textarea_test.go`.
- [ ] With your keyboard layout set to one with dead keys, press a dead key
  and then a vowel. Expected: the accented letter appears once. Marker:
  **not verifiable automatically**.
- [ ] Use your compose key (if set) to type a sequence such as a compose
  character and two letters. Expected: the composed character appears. Marker:
  **not verifiable automatically**.
- [ ] Switch to a CJK input method (for example fcitx5 or ibus). In the
  **Subject** field, type a word and confirm it. Expected: the composed text
  is committed once. Expected: the candidate window appears near the caret.
  Marker: **not verifiable automatically**. Logic is covered by
  `TestTextAreaIMEComposition` in `native/ui/textarea_test.go`, but a real
  input method is not.
- [ ] On an X11 session, try the same CJK input. The source notes say there is
  no input method support on X11. Expected: CJK input may not work at all.
  Record what you see. Marker: **not verifiable automatically**.

## 3. CJK and emoji display

- [ ] Open a message or compose with Chinese, Japanese, and Korean text in
  the body. Expected: the glyphs draw, not empty boxes. Marker:
  **has automated test (check feel only)**: `TestSystemCJK` in
  `native/fonts/fallback_test.go` and `TestTextAreaNonASCII`.
- [ ] Type or paste colour emoji (for example a face and a family ZWJ
  sequence). Expected: they draw, and Backspace removes the whole emoji. Marker:
  **has automated test (check feel only)**: `TestSystemEmoji` in
  `native/fonts/fallback_test.go`. Colour-only emoji fonts are not checked
  by any test.
- [ ] Check that the status line and the list rows still line up with CJK
  text in the subject. Marker: **not verifiable automatically**.

## 4. HiDPI

- [ ] Set the desktop display scale to 200% (or use a HiDPI monitor). Start
  the app. Expected: text is sharp and the layout is the same size as on a
  1x display. Marker: **not verifiable automatically**.
- [ ] Drag the window from a 1x display to a HiDPI display, if you have
  both. Expected: text redraws at the right scale. Marker:
  **not verifiable automatically**.

## 5. Live theme reload

The theme folder is `~/.config/thundergopher/themes`. Themes are `*.json`
files. Built-in themes are `gruvbox-dark` and `gruvbox-light`.

- [ ] Open `g s` (settings). Find the **colour theme** picker in the theme
  panel. Pick `gruvbox-light`. Expected: colours change at once. Marker:
  **not verifiable automatically**.
- [ ] Copy a built-in theme into a new file, for example
  `~/.config/thundergopher/themes/test.json`, with `"name": "test"` and
  a changed `accent` token. Start the app with `-theme test` or pick it in the
  picker. Edit the file and change `accent` again, then save. Expected: the
  new colour appears within about half a second, with no restart. Marker:
  **has automated test (check feel only)**: `TestWatcher` in
  `native/theme/theme_test.go`.
- [ ] While the app runs, write broken JSON into that file (for example
  remove a closing brace) and save. Expected: the app keeps the last good
  colours. The status line shows `theme error:` followed by the first line of
  the error. The settings theme panel shows the full error in red. Marker:
  **has automated test (check feel only)**: `TestWatcher` and
  `TestWatcherBadFromTheStart` in `native/theme/theme_test.go`.
- [ ] Start the app with a broken theme file and no good one loaded.
  Expected: the app starts with the default theme, and the error shows in the
  status line. Marker: **has automated test (check feel only)**:
  `TestWatcherBadFromTheStart` in `native/theme/theme_test.go`.
- [ ] Delete the theme file while it is in use. Expected: the same as a broken
  file, the last good colours stay. Marker: **not verifiable automatically**
  in a real window (the watcher test covers the logic).

## 6. Compose, reply, discard draft, close window mid-draft

- [ ] Press `c`. Expected: a compose panel opens with the label `compose`.
  Type an address in **To**, a subject and a body. Press **send**. Expected:
  the panel label changes to `confirm send` and shows From, To, Cc and
  Subject. Do not confirm yet. Marker: **has automated test (check feel only)**:
  `TestConfirmGateAndSingleSend` in `native/screens/compose_test.go`.
- [ ] On the confirm step, press **back**. Expected: back to the edit step
  with the text still there. Marker: **has automated test (check feel only)**:
  `TestEditSendOnlyMovesToConfirm` in `native/screens/compose_test.go`.
- [ ] Open a message and press `r`. Expected: compose opens with the label
  `compose — reply`. **To** is the sender. **Subject** starts with `Re: `. The
  body has two blank lines, then `On <date>, <sender> wrote:` and the quoted
  text with `> ` at the start of each line. The caret is at the top of the
  body. Marker: **has automated test (check feel only)**:
  `TestReplyPrefillAndCursor` and `TestReplySubjectNoStacking` in
  `native/screens/compose_test.go`.
- [ ] Press `r` on a message whose subject already starts with `Re:`. Expected:
  the subject does not get a second `Re:`. Marker: **has automated test
  (check feel only)**: `TestReplySubjectNoStacking` in
  `native/screens/compose_test.go`.
- [ ] Open compose with `c` and type text. Press **Escape** once. Expected:
  the focus leaves the field. The draft stays. Press **Escape** again.
  Expected: the inline question `discard draft?` appears with the buttons
  **discard** and **keep editing**. Press **keep editing**. Expected: the
  draft stays and the question goes away. Marker: **has automated test (check
  feel only)**: `TestEscapeFlow` in `native/screens/compose_test.go`.
- [ ] With a dirty draft open, press `Escape` until `discard draft?` appears, then
  press **discard**. Expected:
  compose closes and the view returns to mail. Marker: **has automated test
  (check feel only)**: `TestDiscardRunsTheBlockedNavigation` in
  `native/screens/compose_test.go`.
- [ ] With a dirty draft open, try to open another message, switch folders,
  or press `g t`. Expected: the `discard draft?` question appears and nothing
  else happens. Marker: **has automated test (check feel only)**:
  `TestDirtyDraftBlocksEveryWayOut` in `native/screens/compose_test.go`.
- [ ] Open a new compose and leave it empty. Press **Escape**. Expected:
  compose closes at once with no question. Marker: **has automated test
  (check feel only)**: `TestCleanComposeLeavesFreely` in
  `native/screens/compose_test.go`.
- [ ] With a dirty draft open, click the window close button. Expected: the
  window stays open and the `discard draft?` question appears. Press
  **keep editing**. Click close again, then **discard**. Expected: the window
  closes. Marker: **not verifiable automatically** in a real window.
  `TestWindowCloseAfterDiscardCloses` covers the logic only.
- [ ] Note: a draft is not saved. Killing the process (for example with
  SIGTERM) loses the draft. Confirm this is what happens. Marker:
  **not verifiable automatically**.
- [ ] **[real account]** Open a new compose, fill in your own address in
  **To**, a subject and a body. Press **send**, then **send** on the confirm
  step. Expected: compose closes. The status line shows `sent to <address>` for
  about 10 seconds. This sends real mail. Send only to your own address.
  Marker: **not verifiable automatically** for the real send. Demo mode is
  covered by `TestDemoComposeEndToEnd` in `native/screens/compose_test.go`.
- [ ] In demo mode, repeat the send. Expected: the same flow, and no network
  traffic. Marker: **has automated test (check feel only)**:
  `TestDemoSenderRecordsAndNeverSendsAnywhere` and `TestDemoComposeEndToEnd`
  in `native/screens/`.
- [ ] While the **send** is in progress, click **send** twice quickly.
  Expected: one message is sent. The button shows `sending...`. Marker:
  **has automated test (check feel only)**: `TestMouseClickOnConfirmButtonSendsOnce`
  in `native/screens/compose_test.go`.

## 7. Link confirm and cancel

Clicking a link in a message body opens a bar above the status line. The bar
asks `open this link in your browser?`. It has the buttons **open in browser**
and **cancel**. The full address is shown under the question.

- [ ] In demo mode, open a message with a link (demo mail has links). Click
  the link. Expected: the bar appears above the status line. The full address
  is visible, not cut short. It wraps onto more lines if needed. Marker:
  **has automated test (check feel only)**: `TestLinkConfirmFlow` in
  `native/screens/links_test.go`, and `TestClickLinkInRenderedMessage` in
  `native/screens/body_test.go`.
- [ ] Click **cancel**. Expected: the bar closes. Nothing opens in a browser.
  Marker: **has automated test (check feel only)**: `TestLinkBarButtons` in
  `native/screens/reader_test.go`.
- [ ] Click a link again. Press **Escape**. Expected: the bar closes. Nothing
  opens. Marker: **has automated test (check feel only)**:
  `TestLinkBarShrinksPanelsAndEscapeCancels` in `native/screens/reader_test.go`.
- [ ] Click a link, then click **open in browser**. Expected: the link opens in
  your browser once. Marker: **not verifiable automatically** (it starts a real
  browser).
- [ ] Use a small window (for example `-size 800x360`). Click a link with a
  long address. Expected: the bar shows the question and the address, but no
  **open in browser** button. A red message says the window is too small to
  show the whole address, and asks you to enlarge the window to open the link.
  Marker: **has automated test (check feel only)**:
  `TestLinkBarNeverOffersAHiddenAddress` in `native/screens/reader_test.go`.
- [ ] Enlarge the small window. Expected: the **open in browser** button
  returns. Marker: **has automated test (check feel only)**:
  `TestLinkBarNeverOffersAHiddenAddress` in `native/screens/reader_test.go`.
- [ ] Drag across a link (press on the link, move, release). Expected: the bar
  does not open. Marker: **has automated test (check feel only)**:
  `TestDragFromLinkDoesNotAskToOpen` in `native/screens/reader_test.go`.
- [ ] Open the link bar, then move to another message with `j`. Expected: the
  bar closes. Marker: **has automated test (check feel only)**:
  `TestLinkBarClearedWhenReaderLeft` in `native/screens/reader_test.go`.

## 8. Undo and redo

Undo and redo work in the compose body and the compose fields. Undo groups
steps by word or by a pause of about 1 second.

- [ ] In compose, type `one two three`. Press ctrl+Z. Expected: the last word
  goes. Press ctrl+Z again. Expected: the next word goes. Marker:
  **has automated test (check feel only)**: `TestUndoByWordAndRedo` in
  `native/ui/history_test.go`.
- [ ] Press ctrl+shift+Z. Expected: the last undone word comes back. Marker:
  **has automated test (check feel only)**: `TestTextAreaUndoRedo` in
  `native/ui/textarea_test.go`.
- [ ] Press ctrl+Y. Expected: redo works the same way. Marker: **has automated
  test (check feel only)**: `TestTextAreaUndoRedo` in
  `native/ui/textarea_test.go`.
- [ ] Open a reply. Press ctrl+Z many times. Expected: the quoted text stays.
  Undo cannot take away the prefill. Marker: **has automated test (check feel
  only)**: `TestUndoCannotRemovePrefill` in `native/ui/history_test.go`.
- [ ] Type a long run of text, then pause for about 2 seconds, then type more.
  Press ctrl+Z once. Expected: only the text after the pause goes. Marker:
  **not verifiable automatically** for the feel of the pause timing.

## 9. Body selection across long messages

Open a long message (for example one with more lines than the window shows).
Selection works in the reader body.

- [ ] Press the mouse on a word and drag down past the bottom of the window.
  Expected: the view scrolls automatically and the selection grows. Marker:
  **has automated test (check feel only)**: `TestSelectionAutoScroll` in
  `native/screens/reader_test.go`.
- [ ] Click once at the start of a line, then shift-click further down. Expected:
  the text between them is selected. Marker: **has automated test (check feel
  only)**: `TestSelectionWordLineAndShiftClick` in `native/screens/reader_test.go`.
  For the compose body, see `TestTextAreaShiftSelection` in
  `native/ui/textarea_test.go`.
- [ ] Double-click a word. Expected: the word is selected. Marker: **has
  automated test (check feel only)**: `TestSelectionWordLineAndShiftClick` in
  `native/screens/reader_test.go`.
- [ ] Triple-click a line. Expected: the whole line is selected, even when it
  wraps. Marker: **has automated test (check feel only)**:
  `TestSelectionWordLineAndShiftClick` in `native/screens/reader_test.go`.
- [ ] Select text that crosses a paragraph or a styled link. Expected: the
  selection covers both parts. Marker: **has automated test (check feel only)**:
  `TestSelectionCrossesChunks` in `native/screens/reader_test.go`.
- [ ] Press ctrl+A. Expected: the whole body is selected. Press ctrl+C. Paste
  into another place. Expected: the copied text matches. Marker: **has
  automated test (check feel only)**: `TestTextAreaCopyCutPaste` in
  `native/ui/textarea_test.go` (compose body). For the reader body, marker:
  **not verifiable automatically**.
- [ ] Scroll with `C-d` and `C-u` (ctrl-d and ctrl-u). Expected: the message
  scrolls half a page. These keys work on plain text messages only. Marker:
  **has automated test (check feel only)**: `TestHalfPageScroll` in
  `native/screens/keymap_test.go`.

## 10. Search

- [ ] Press `/`. Expected: the search field takes focus. Its placeholder reads
  `search messages... (/)`. Type a word and press Enter. Expected: the status
  line reads `searching...`, then the list shows results. The label reads
  `results`. Marker: **has automated test (check feel only)**: `TestSearchFlow`
  in `native/screens/screens_test.go`.
- [ ] Type a second search quickly, before the first one finishes. Expected:
  only the latest results show. Marker: **has automated test (check feel only)**:
  `TestStaleSearchResultIsDropped` in `native/screens/screens_test.go`.
- [ ] Press **Escape** in the search field. Expected: the field loses focus
  and the list is back. Marker: **not verifiable automatically** for the feel.
- [ ] In compose, press `/`. Expected: the `/` is typed into the field and
  nothing is searched. Marker: **has automated test (check feel only)**:
  `TestComposeTypingDoesNotTriggerGlobalKeys` in `native/screens/compose_test.go`.
- [ ] **[real account]** Search in an account. Expected: results from that
  account only. Marker: **not verifiable automatically**.

## 11. Account switching

- [ ] Press `g` then `t` (next account). Expected: the status line account
  segment changes to the next account name, with its `n/N` count. Marker:
  **has automated test (check feel only)**: `TestAccountKeys` in
  `native/screens/keymap_test.go`.
- [ ] Press `g` then `T` (shift-t, previous account). Expected: the previous
  account is shown. Marker: **has automated test (check feel only)**:
  `TestAccountKeys` in `native/screens/keymap_test.go`.
- [ ] With a dirty draft open, press `g` `t`. Expected: the `discard draft?`
  question appears. The account does not change until you press **discard**.
  Marker: **has automated test (check feel only)**: `TestDirtyDraftBlocksEveryWayOut`
  in `native/screens/compose_test.go`.
- [ ] Press `g` then wait more than one second, then press `t`. Expected: the
  `g` is forgotten and `t` does nothing as a sequence. Marker: **has automated
  test (check feel only)**: `TestSequenceTimeoutThroughKeys` in
  `native/screens/keymap_test.go`.
- [ ] **[real account]** Switch between two real accounts. Expected: the inbox
  reloads for the new account and shows `loading...` while it does. Marker:
  **not verifiable automatically**.

## 12. Settings: add, edit, delete

Press `g` then `s` to open settings. Press **Escape** to close it.

- [ ] **[real account]** Open settings. In the **add account** form, fill
  in **name**, **email**, the IMAP and SMTP hosts and ports, and the password.
  Press **save**. Expected: the status line shows `account saved: <email>`.
  The account appears in the **accounts** list. Marker: **not verifiable
  automatically** against a real server.
- [ ] Use the form with a blank **email**. Press **save**. Expected: an error
  shows in red under the form. Marker: **not verifiable automatically** for the
  look of the error. `TestSaveAndDeleteFlow` in `native/screens/screens_test.go`
  covers the save path only.
- [ ] In the **accounts** list, press **edit** on an account. Expected: the
  panel label becomes `edit: <email>`. The **email** box cannot be changed.
  The password hint reads `leave blank to keep current password` (or
  `no saved password: enter one`). Press **cancel**. Expected: the form clears.
  Marker: **has automated test (check feel only)**: `TestSaveAndDeleteFlow` in
  `native/screens/screens_test.go`.
- [ ] Press **use** on an account that is not active. Expected: the account
  becomes active, marked `(active)` in the list. Marker: **not verifiable
  automatically** in a real window.
- [ ] Press **delete** on an account. Expected: the question
  `delete <email>? this removes the saved password too.` appears with
  **yes** and **no**. Press **no**. Expected: nothing is deleted. Marker:
  **has automated test (check feel only)**: `TestSaveAndDeleteFlow` in
  `native/screens/screens_test.go`.
- [ ] Press **delete**, then **yes**. Expected: the account disappears and the
  status line reads `deleted <email>`. Marker: **has automated test (check feel
  only)**: `TestSaveAndDeleteFlow` in `native/screens/screens_test.go`.
- [ ] Try to delete while a draft is open. Expected: the draft question appears
  first. Marker: **has automated test (check feel only)**:
  `TestDirtyDraftBlocksEveryWayOut` in `native/screens/compose_test.go`.
- [ ] Press `Escape` in settings. Expected: settings closes. Marker: **has
  automated test (check feel only)**: `TestEscapeClosesSettingsAndOtherKeysDoNothing`
  in `native/screens/screens_test.go`.

## 13. Help and status line

- [ ] Press `?`. Expected: the help overlay lists the keys. Press `?` or
  **Escape** to close it. Marker: **has automated test (check feel only)**:
  `TestHelpToggleAndClose` in `native/screens/keymap_test.go`.
- [ ] Click `? keys` in the status line. Expected: the help overlay opens.
  Marker: **has automated test (check feel only)**: `TestStatusKeysSegmentOpensHelp`
  in `native/screens/keymap_test.go`.
- [ ] Check the status line mode block. It reads `NORMAL` normally and
  `INSERT` while typing in a field. Marker: **not verifiable automatically**
  for the feel.

## 14. Long messages

Use a message with a very long line or long paragraphs. Demo mode may not have
one, so use a **[real account]** message if needed.

- [ ] Open a message whose body is one very long line with no line breaks.
  Scroll to the end of that line. Expected: the whole line is shown, and its
  last word is visible, not cut off at the window edge. Marker: **has automated
  test (check feel only)**: `TestWholeBodySingleLongLineWithSpaces` and
  `TestWholeBodySingleLongLineWithoutSpaces` in `native/screens/longline_test.go`.
- [ ] Open a message with several very long paragraphs, mixed with short lines
  and quoted lines. Expected: every paragraph is shown in full, to its last
  word, in order. Marker: **has automated test (check feel only)**:
  `TestWholeBodyLongParagraphsMixedWithLinesAndQuotes` in
  `native/screens/longline_test.go`.
- [ ] Scroll to the bottom of the same message. Expected: the last words of
  the message are there, matching another mail client. Marker: **has automated
  test (check feel only)**: `TestWholeBodyEndMarkerIsDisplayed` in
  `native/screens/longline_test.go`.

## 15. HTML in the browser (`b`)

Press `b` in the message view. It writes the message HTML to a temporary page
and opens it in your browser. The steps below use **[real account]** only
where the demo mail cannot show the case. The demo HTML mail has a link but no
image.

- [ ] Open a demo message with no HTML part (a text-only demo mail). Press `b`.
  Expected: the status line reads `this message has no HTML part`. No browser
  opens and no file is written. Marker: **has automated test (check feel only)**:
  `TestHTMLKeyOpensPage` in `native/screens/htmlview_test.go`.
- [ ] Open a demo message that has HTML (every fourth demo mail). Press `b`.
  Expected: the status line reads `opening HTML in browser (remote content
  blocked)`, and your browser opens the page once. Marker: **not verifiable
  automatically** (it starts a real browser). `TestHTMLKeyOpensPage` covers the
  logic with a fake opener.
- [ ] Open a message with HTML. Wait a few seconds, move to another message
  with `j`, then come back. Expected: no browser opens unless you press `b`.
  Marker: **has automated test (check feel only)**: `TestHTMLOnlyOnKey` in
  `native/screens/htmlview_test.go`.
- [ ] Hold `b` down for about a second. Expected: only one browser tab opens.
  Marker: **has automated test (check feel only)**: `TestHTMLKeyOpensPage` in
  `native/screens/htmlview_test.go`.
- [ ] **[real account]** Open a newsletter with a remote image (an `<img>` with
  an `https://` address). Press `b`. Expected: the image does not load in the
  browser; its place is empty or broken. Marker: **not verifiable automatically**.
  `TestPageCSPAndHead` in `native/screens/htmlview_test.go` checks the policy text only.
- [ ] In the browser page from a demo HTML mail, click its link. Expected: the browser goes to the address directly. The
  app's **open this link in your browser?** bar does not appear. Marker:
  **not verifiable automatically**.
- [ ] **[real account]** From another mail client, send yourself an HTML mail
  with two links: `<a href="page.html">relative</a>` and
  `<a href="https://example.com/">web</a>`. Open it, press `b`, and click both
  links in the browser page. Expected: only the `web` link works; `relative` is
  plain text and does nothing. Marker: **not verifiable automatically** (a real
  browser). `TestPageLinks` in `native/screens/htmlview_clean_test.go` covers
  the page's markup.
- [ ] Press `b` on a demo HTML message. Expected: the file is in the page
  folder, named `p<pid>-<start time>-<random>.html`, with mode `0600` (check
  with `ls -l` and `stat -c %a`). The folder is the first of these that
  qualifies: `$XDG_RUNTIME_DIR/thundergopher-html-<uid>` (for example
  `/run/user/1000/thundergopher-html-1000`), else
  `/run/user/<uid>/thundergopher-html-<uid>`, else
  `$XDG_CACHE_HOME/thundergopher/html` (or `~/.cache/thundergopher/html`). The
  system temp directory is never used. Marker: **has automated test (check feel
  only)**: `TestPageFilePermissionsAndName` in `native/screens/htmlview_test.go`.
- [ ] Press `b`, then close the window. Expected: the file from the step above
  is gone. Marker: **not verifiable automatically** (a real window close).
  `TestPageCleanup` in `native/screens/htmlview_test.go` covers the cleanup
  logic.
- [ ] Start the app and press `b`. Find its pid (`pgrep -f thundergopher`)
  and run `kill <pid>` (SIGTERM). Expected: the process exits and its page file
  is gone. Marker: **has automated test (check feel only)**:
  `TestPageRemovedOnSignal` in `native/screens/htmlview_signal_test.go`.
- [ ] Start the app and press `b`. Run `kill -9 <pid>`. Expected: the page
  file stays. Start the app again (no `b`). Expected: the old file is gone.
  Marker: **has automated test (check feel only)**: `TestPageSweptAfterKill` in
  `native/screens/htmlview_signal_test.go`.
- [ ] Note whether a Flatpak or Snap browser can open the page. Its sandbox may
  not see the page folder. Record the browser name, the install type, and
  what you see. Expected: unknown. Marker: **not verifiable automatically**.
  `docs/native.md` says this is unverified.
- [ ] Press `b` on a synthetic table newsletter or inline-styled marketing mail
  (a demo HTML mail, or one sent from another client). Expected: colours,
  background colours, buttons (coloured cells or links) and table widths look
  as they do in the sender's mail; table columns stay side by side (flex
  layouts stack). Marker:
  **not verifiable automatically** (a real browser). `TestPageFixtures` in
  `native/screens/htmlview_fixtures_test.go` checks the markup against
  `native/screens/testdata/htmlview/`, and `TestPageHostileStyles` in
  `native/screens/htmlview_style_test.go` checks the style filter.
- [ ] In the same mail, look at the top of the page. Expected: preheader text
  (a `display:none` element at the start of the message) is not shown. Marker: **not
  verifiable automatically** (a real browser). `TestPageFixtures` checks that
  the `display:none` markup is kept.
- [ ] Press `b` on a mail with a remote image and a remote style sheet link.
  Open the page's developer tools, network panel, and reload. Expected: no
  request leaves the machine except the page itself. Marker: **not verifiable
  automatically** (a real browser). `TestPageCSPAndHead` in
  `native/screens/htmlview_test.go` checks the policy text only.

## 16. Keyboard selection in the message view

Open a message with several lines, and press keys in the body (not in a
field). Keys are from `native/screens/selectkeys_test.go` and
`native/screens/body.go`. On Linux, `ctrl` is the word modifier.

- [ ] Press `shift` + `Left` or `Right`. Expected: the selection grows or
  shrinks by one character (one accented or emoji cluster at a time). Marker:
  **has automated test (check feel only)**: `TestShiftArrowsByClusterAndWord` in
  `native/screens/selectkeys_test.go`.
- [ ] Press `shift` + `Up` or `Down`. Expected: the selection grows by one line,
  and the moving end keeps its column. Marker: **has automated test (check feel
  only)**: `TestShiftUpDownKeepsTheColumn` in `native/screens/selectkeys_test.go`.
- [ ] Press `ctrl` + `shift` + `Left` or `Right`. Expected: the selection grows or
  shrinks by one word. Marker: **has automated test (check feel only)**:
  `TestShiftArrowsByClusterAndWord` in `native/screens/selectkeys_test.go`.
- [ ] Press `shift` + `End`, then `shift` + `Home`. Expected: the selection
  runs to the end or start of the visual line, including a wrapped line. Marker:
  **has automated test (check feel only)**: `TestHomeEnd` and
  `TestHomeEndOnWrappedLines` in `native/screens/selectkeys_test.go`.
- [ ] Press `ctrl` + `shift` + `End`, then `ctrl` + `shift` + `Home`. Expected:
  the selection runs to the end or start of the whole body, across paragraphs.
  Marker: **has automated test (check feel only)**: `TestShiftKeysCrossChunks` in
  `native/screens/selectkeys_test.go`.
- [ ] Press `End` and `Home` with no modifier. Expected: the selection
  clears (no caret is drawn). Then `shift` +
  `Right` starts a new selection from there. Marker: **has automated test (check
  feel only)**: `TestHomeEnd` in `native/screens/selectkeys_test.go`.
- [ ] Press `ctrl` + `End` with no shift. Expected: nothing moves, because the
  app does not take that key here. Marker: **has automated test (check feel
  only)**: `TestHomeEnd` in `native/screens/selectkeys_test.go`.
- [ ] Open the **Subject** field of compose, or the search field, and press
  `shift` + `Left`. Expected: the field handles the key, not the message body.
  Marker: **has automated test (check feel only)**: `TestShiftKeysNeedBodyFocus`
  in `native/screens/selectkeys_test.go`.

## 17. Reader scroll and caret keys

Open a long message, and click in its body so the body has focus. These keys
are from `native/screens/readernav_test.go` and `native/screens/body.go`.

- [ ] Press `Down`, then `Up`. Expected: the message scrolls one line each
  way. A selection on screen stays. Marker: **has automated test (check feel
  only)**: `TestArrowsAndPagesScroll` in `native/screens/readernav_test.go`.
- [ ] Press `PageDown`, then `PageUp`. Expected: the message scrolls about one
  screen each way. Marker: **has automated test (check feel only)**:
  `TestArrowsAndPagesScroll` in `native/screens/readernav_test.go`.
- [ ] With a selection on screen, press `Left` or `Right` (no shift).
  Expected: the selection collapses. No caret is drawn. Marker: **has automated
  test (check feel only)**: `TestArrowsMoveTheCaret` in
  `native/screens/readernav_test.go`.
- [ ] Open the **Subject** field of compose, or the search field, and press
  `Up`, `Down`, `PageUp` or `PageDown`. Expected: the field handles the key, and
  the message body does not scroll. Marker: **has automated test (check feel
  only)**: `TestScrollKeysNeedBodyFocus` in `native/screens/readernav_test.go`.

## 18. Font replaced while the app runs

Only a font that the app maps is affected: a font file owned by root and not
writable by group or others (for example a CJK or emoji font from a system
package). Other fonts stay on the heap. This step is only meaningful with such a
font.

- [ ] While the app shows text that uses that font (CJK or colour emoji, for
  example CJK and emoji pasted into a compose body), replace the font file by
  rename, as a package update does (as root: copy the new file to a temporary
  name next to it, then `mv` it over the old one). Expected: the app keeps
  drawing text. Marker: **not verifiable automatically**. The mechanism is
  covered by `TestReplacingByRenameKeepsTheMapping` in
  `native/fonts/mapped_fault_test.go` (a test that exists; not run for this
  checklist).
- [ ] Do not overwrite or truncate a system font while the app runs. Writing in
  place changes the glyphs under the app, and truncating it crashes the app with
  SIGBUS. Marker: **not verifiable automatically**. Do not do this on a machine
  you use. The cases are in `native/fonts/mapped_fault_test.go`
  (`TestOverwritingInPlaceChangesMappedBytes`, `TestTruncatingAMappedFont`).

## 19. Compose from the folders panel

- [ ] Click the `+ compose` row at the top of the folders panel. Expected:
  compose opens in the reader column, labelled `compose`. Nothing is sent.
  Marker: **has automated test (check feel only)**:
  `TestComposeEntryOnlyOpensCompose` in `native/screens/keymap_test.go`.
- [ ] Click the folders panel (on a mailbox or in its empty area), then press
  `c`. Expected: compose opens. Marker: **has automated test (check feel only)**:
  `TestComposeKeyAfterFoldersClick` in `native/screens/keymap_test.go`.
- [ ] Type some text in compose, then click `+ compose` in the folders panel.
  Expected: the draft stays, and no discard question appears. Marker: **has
  automated test (check feel only)**: `TestComposeEntryKeepsADirtyDraft` in
  `native/screens/keymap_test.go`.

## 20. Folders, actions and attachments

Use a throwaway account or the demo (`-demo`). Nothing here can send mail.

- [ ] Folder panel: select an account. Expected: its folders appear with
  unread counts a moment later (the list never freezes). Click `sent`: the
  list shows that folder. `gn`/`gp`/`gi` walk the folders and go to the inbox.
  Marker: **has automated test (check feel only)**:
  `TestFolderPanelListsFoldersWithLazyCounts`, `TestSwitchingFoldersLoadsThatFolder`.
- [ ] Switch accounts quickly several times. Expected: counts shown are always
  the selected account's. Marker: **has automated test**:
  `TestStaleFolderCountsAreDropped`.
- [ ] Press `u`, `s` on a message: unread marker / `*` flips and the counts
  follow. Marker: **has automated test (check feel only)**:
  `TestEachActionCallsBackendWithValidityAndUIDs`.
- [ ] Press `d`: `moved to Trash`, the cursor stays at the same place, no
  question. Open `trash`, press `d`: a bar asks to delete permanently, naming
  the count; esc cancels, `y` deletes. Marker: **has automated test**:
  `TestPermanentDeleteInTrashNeedsConfirm`, `TestDeleteKeepsTheCursorOnTheNextMessage`.
- [ ] `m` opens the folder picker; pick one; the message moves. Esc cancels.
  Marker: **has automated test**: `TestMoveEscapeCancelsWithoutCalling`.
- [ ] `v`, then `t` on three rows, then `e`: the bar says `archive 3
  messages?`. Esc: nothing changes. Marker: **has automated test**:
  `TestBatchActionsAskAndNameTheCount`.
- [ ] On a real server, delete a message that another client already removed or
  after the mailbox was recreated: expected a plain message about the folder
  having changed, and a refreshed list. Marker: **needs a real server**
  (automated with a fake: `TestUIDValidityErrorRefreshesAndExplains`).
- [ ] Open an unread message. Expected: it stays unread. Settings, tick "mark
  messages read when I open them": opening now marks it read. Marker: **has
  automated test**: `TestMarkReadOnOpenDefaultOffAndOnlyBySetting`,
  `TestSettingsToggleKeepsOtherSettings`.
- [ ] Open a message with attachments. Expected: a labeled block with name,
  type and size. `n`/`N` choose, `S` asks with the file name and the folder;
  `y` saves and the status shows the path. Save the same one again: a second
  question offers overwrite. Look in the folder: the file is there, mode 0600,
  and was not opened. Marker: **has automated test (check feel and the file)**:
  `TestAttachmentsSaveAndOverwriteFlow`, `TestAttachmentTypedFolderAndSymlinkError`.
- [ ] Put a symbolic link with the attachment's name in the download folder and
  save to it: expected an error, the link target untouched. Marker: **needs a
  real file system check** (writer is tested in `mail`).
- [ ] The help overlay (`?`) has many rows now: on a short window it scrolls
  with the mouse wheel. Marker: **manual only**.

## 21. Drafts, reply all, forward, sent copies

Needs a real account (use a throwaway mailbox) and a mail client or webmail
to look at the folders. Never use an account whose mail matters.

- [ ] Press `c`, type To, a subject and a body, then wait 4 seconds without
  typing. Expected: the status line says `draft saved`. In the webmail the
  message is in Drafts with the `\Draft` flag. Marker: **has automated test
  (check against a real server)**: `TestAutosaveWaitsForTheDebounce`,
  `TestAppendDraftFlagsAndUID`.
- [ ] Keep typing for 10 seconds without a 3-second pause. Expected: nothing is
  saved until you pause. Marker: **has automated test**:
  `TestAutosaveEachChangeRestartsTheDebounce`.
- [ ] Edit the body and press ctrl-s while the cursor is in the body. Expected:
  `draft saved`; Drafts still holds **one** copy, with the new text. Other
  messages in Drafts (and any you flagged deleted in another client) are
  untouched. Marker: **has automated test**:
  `TestCtrlSSavesAtOnceFromInsideAField`, `TestReplaceDraftRemovesOnlyTheOldUID`.
- [ ] Fill Bcc with a second address of yours and save. Expected: the stored
  draft shows the Bcc recipient. Then send a different message with a Bcc: the
  recipient's copy has no `Bcc:` header. Marker: **needs a real server**.
- [ ] Press Escape in a saved reply you did not touch afterwards. Expected: no
  discard question. In a saved **new** message the question still appears
  (known limitation). Marker: **has automated test**:
  `TestSavingDoesNotAskToDiscardAReplyUntouchedSince`.
- [ ] Stop the network (or the Bridge) and edit a draft for 5 seconds.
  Expected: a short error on the status line, no repeated errors every few
  seconds (30-second backoff), nothing typed is lost; restore the network and
  the next change saves. Marker: **has automated test**:
  `TestAutosaveFailureBacksOff`.
- [ ] Go to the Drafts folder (`gn`/`gp`, or click it), put the cursor on a
  draft and press `E`. Expected: compose opens with every field filled. Change
  it, press ctrl-s: still one copy in Drafts. Marker: **has automated test**:
  `TestEditDraftOpensItAndSavesReplaceIt`.
- [ ] Edit a draft that another client made with an attachment. Expected: a note
  that attachments are not kept; decide whether you can live with that.
  Marker: **needs a real file system/server check**.
- [ ] Open a message with several recipients and press `R`. Expected: To is the
  sender (or Reply-To), Cc holds everyone else except your own addresses; the
  subject starts with `Re: `. Marker: **has automated test (check feel only)**:
  `TestReplyAllAndForwardKeys`, `TestReplyAll`.
- [ ] Press `F`. Expected: To empty and focused, subject `Fwd: ...`, body with
  `---------- Forwarded message ----------` and From, Date, Subject, To.
  Marker: **has automated test (check feel only)**: `TestForward`.
- [ ] Send a reply (explicitly, with the confirm step) and look at it in the
  recipient's client. Expected: it is threaded under the original
  (`In-Reply-To` and `References`). Marker: **needs a real server**.
- [ ] With Fastmail, iCloud or Yahoo: send a message and check Sent after about
  10 seconds. Expected: exactly one copy. With Gmail or Proton Bridge: exactly
  one copy and the app made no extra IMAP connection for it. Marker: **needs a
  real server** (logic: `TestEnsureSentCopy*` in `core/sentcopy_test.go`). This
  is wired by the send path, not by these steps alone.
- [ ] Nothing in this section may send mail by itself: no key and no timer.
  Watch the Sent folder and the recipient's inbox while you do the steps above
  with a recipient that is yourself. Marker: **has automated test**:
  `TestSaveNeverCallsTheSender`, `TestDraftAndReplySourcesNeverSend`.

## 22. HTML view (`H`)

Real newsletters are what the automated tests cannot judge.

- [ ] **[real account]** Open 20 real newsletters. In each press `H`, then `b`,
  and compare. Expected: the same order, columns, buttons and colours; pictures
  from the network are boxes with their description in both. Marker: **not
  verifiable automatically**.
- [ ] Press `H` on a demo HTML message, then scroll with the arrows, PageDown,
  Space, Home, End, `C-d` and the wheel. Marker: **has automated test (check feel
  only)**: `TestHTMLViewKeys` in `native/screens/reader_html_test.go`.
- [ ] Click a link in the HTML view. Expected: the **open this link in your
  browser?** bar with the whole address; nothing opens before you confirm.
  Marker: **has automated test (check feel only)**: `TestHTMLViewLinks`.
- [ ] Resize the window with the HTML view open. Expected: the text wraps again
  and stays at about the same place. Marker: **not verifiable automatically**.

## 23. CPU renderer (`THUNDERGOPHER_RENDERER=cpu`)

- [ ] Start with `THUNDERGOPHER_RENDERER=cpu` and use the app for a while: open,
  scroll, resize, full screen, a second monitor, fractional scaling. Expected: it
  looks and behaves as without it. Marker: **not verifiable automatically**.
- [ ] In the same session type with an input method (accents, CJK) in compose and
  copy and paste to another program. Marker: **not verifiable automatically**.

## Tests cited

These test names were found by reading the `*_test.go` files in the repo.
They were not run for this checklist.

- `native/screens/compose_test.go`: `TestConfirmGateAndSingleSend`, `TestEditSendOnlyMovesToConfirm`,
  `TestMouseClickOnConfirmButtonSendsOnce`, `TestReplyPrefillAndCursor`, `TestReplySubjectNoStacking`,
  `TestEscapeFlow`, `TestDiscardRunsTheBlockedNavigation`, `TestDirtyDraftBlocksEveryWayOut`,
  `TestCleanComposeLeavesFreely`, `TestWindowCloseAfterDiscardCloses`, `TestDemoComposeEndToEnd`,
  `TestDemoSenderRecordsAndNeverSendsAnywhere`, `TestComposeTypingDoesNotTriggerGlobalKeys`
- `native/screens/keymap_test.go`: `TestAccountKeys`, `TestHelpToggleAndClose`,
  `TestSequenceTimeoutThroughKeys`, `TestStatusKeysSegmentOpensHelp`, `TestHalfPageScroll`
- `native/screens/links_test.go`: `TestLinkConfirmFlow`
- `native/screens/reader_test.go`: `TestLinkBarButtons`, `TestLinkBarShrinksPanelsAndEscapeCancels`,
  `TestLinkBarNeverOffersAHiddenAddress`, `TestDragFromLinkDoesNotAskToOpen`,
  `TestLinkBarClearedWhenReaderLeft`, `TestSelectionAutoScroll`, `TestSelectionCrossesChunks`,
  `TestSelectionWordLineAndShiftClick`
- `native/screens/screens_test.go`: `TestSearchFlow`, `TestStaleSearchResultIsDropped`,
  `TestSaveAndDeleteFlow`, `TestEscapeClosesSettingsAndOtherKeysDoNothing`, `TestDemoSanity`
- `native/screens/body_test.go`: `TestClickLinkInRenderedMessage`
- `native/ui/history_test.go`: `TestUndoByWordAndRedo`, `TestUndoCannotRemovePrefill`
- `native/ui/textarea_test.go`: `TestTextAreaUndoRedo`, `TestTextAreaCopyCutPaste`,
  `TestTextAreaIMEComposition`, `TestTextAreaNonASCII`, `TestTextAreaMouseDragSelectsAndDoubleClickSelectsWord`,
  `TestTextAreaTripleClickSelectsLine`, `TestTextAreaShiftSelection`
- `native/ui/recipient_test.go`: `TestCtrlBackspaceInInput`
- `native/theme/theme_test.go`: `TestWatcher`, `TestWatcherBadFromTheStart`, `TestLoadOrDefault`
- `native/fonts/fallback_test.go`: `TestSystemCJK`, `TestSystemEmoji`
- `native/screens/longline_test.go`: `TestWholeBodySingleLongLineWithSpaces`,
  `TestWholeBodySingleLongLineWithoutSpaces`, `TestWholeBodyLongParagraphsMixedWithLinesAndQuotes`,
  `TestWholeBodyEndMarkerIsDisplayed`
- `native/screens/htmlview_test.go`: `TestPageCSPAndHead`, `TestPageFilePermissionsAndName`,
  `TestPageCleanup`, `TestHTMLOnlyOnKey`, `TestHTMLKeyOpensPage`
- `native/screens/htmlview_clean_test.go`: `TestPageLinks`, `TestPageNoMetaRefresh`, `TestPageStripsBaseFormLink`,
  `TestPageCSPAllowsNoSource`, `TestPageKeepsContent`, `TestPageElements`
- `native/screens/htmlview_style_test.go`: `TestPageHostileStyles`, `TestPageManyDeclarations`
- `native/screens/htmlview_fixtures_test.go`: `TestPageFixtures`
- `native/screens/htmlview_hostile_test.go`: `TestHostileHTML`
- `native/screens/htmlview_signal_test.go`: `TestPageRemovedOnSignal`, `TestPageSweptAfterKill`
- `native/screens/reader_html_test.go`: `TestHTMLViewKeys`, `TestHTMLViewLinks`
- `native/screens/readernav_test.go`: `TestArrowsAndPagesScroll`, `TestArrowsMoveTheCaret`, `TestScrollKeysNeedBodyFocus`
- `native/screens/actions_test.go`: `TestFolderPanelListsFoldersWithLazyCounts`, `TestStaleFolderCountsAreDropped`,
  `TestSwitchingFoldersLoadsThatFolder`, `TestEachActionCallsBackendWithValidityAndUIDs`,
  `TestPermanentDeleteInTrashNeedsConfirm`, `TestBatchActionsAskAndNameTheCount`, `TestAttachmentsSaveAndOverwriteFlow`,
  `TestMarkReadOnOpenDefaultOffAndOnlyBySetting`, `TestUIDValidityErrorRefreshesAndExplains`
- `native/screens/keymap_test.go` (compose entry): `TestComposeEntryOnlyOpensCompose`, `TestComposeKeyAfterFoldersClick`,
  `TestComposeEntryKeepsADirtyDraft`
- `native/fonts/mapped_fault_test.go`: `TestReplacingByRenameKeepsTheMapping`, `TestOverwritingInPlaceChangesMappedBytes`,
  `TestTruncatingAMappedFont`
- `cmd/thundergopher/memdrive_test.go`: `TestDriveReportsNoFrame`
- `native/screens/selectkeys_test.go`: `TestShiftArrowsByClusterAndWord`, `TestShiftUpDownKeepsTheColumn`,
  `TestHomeEnd`, `TestHomeEndOnWrappedLines`, `TestShiftKeysCrossChunks`, `TestShiftKeysNeedBodyFocus`

`TestSaveAccountValidation` was looked for and not found, so it is not cited.
The settings validation item is marked as not verifiable instead.
