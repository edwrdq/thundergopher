# thundergopher v0.1.0

First release of the native thundergopher: a light desktop email client (IMAP/SMTP) built with Gio. No Electron, no webview. Keyboard driven, with system24-style labeled panels.

## Highlights

- Setup wizard with a connection test that never sends, and app-password help for each provider.
- 22 built-in themes (dark and light), Gruvbox dark by default.
- Folders with unread counts; read, star, archive, delete and move, with confirm bars for risky actions.
- Save attachments from the reader.
- Compose with Cc, Bcc, reply, reply all, forward, saved drafts (autosave, edit with `E`) and sent copies.
- Optional MCP server (`thundergopher-mcp`): off by default, read and create-draft only, never sends.
- Certificates verified (except Proton Bridge on loopback); passwords only in the OS keyring.

## Install

No prebuilt packages yet; build from source. Needs Go 1.26+, gcc, pkg-config and the EGL/Wayland/X11 headers. See the README for the package list.

```sh
go build -tags novulkan -trimpath -o thundergopher ./cmd/thundergopher
go build -trimpath -o thundergopher-mcp ./cmd/thundergopher-mcp
```

Never use `go build ./...`: it includes the legacy Wails app. Note that `task native:build` and the legacy Wails `task build` both write `bin/thundergopher`; the last one run wins.

## Known limits

- HTML mail is not rendered in the app; press `b` to open it in your browser.
- No attachments when composing yet (you can save them from the reader).
- No OAuth: Outlook.com and Microsoft 365 are not supported. Proton works only through Proton Mail Bridge.
- Windows and macOS are untested. No input method on X11.
- Plain text only when composing.

## Upgrade note

Old configs that only had Proton Bridge accounts still work. Accounts without a provider id are handled as before: a loopback SMTP host is treated as Proton Bridge. The native app is now `cmd/thundergopher` (it was `cmd/thundergopher-native` during development). Rebuild the MCP server too: older builds erase the `mcp` section when they save the config.

## Verified and not verified

Verified (automated tests against local in-process servers; no real mail account is used in tests):

- Account, TLS, connection-test, folder, action, attachment, draft and sent-copy logic.
- That no key or background path can send mail (send-guard tests).

Verified by hand on one real account: Proton Bridge, MCP in read-only mode (list, search, read; reading does not mark mail read).

Not verified:

- The Gmail, iCloud, Fastmail and Yahoo presets (including SMTP ports and security modes) against live accounts.
- Memory use after the latest features (not re-measured; see `docs/native-memory.md` for earlier numbers).
- The Debian/Ubuntu and Fedora development-package names in the README.
- Drafts and Sent-copy behaviour against any real provider; creating a real MCP draft.
- Any MCP client.
- Windows, macOS, Snap/Flatpak browsers, X11 input methods, a real Wayland input method.
- Several window behaviours (clipboard with other apps, close-button veto): see `docs/native-manual-test.md`.
