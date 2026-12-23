# Changelog

All notable changes are documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

## [0.2.0] - 2026-12-22

### Added

- `H` shows the open message's HTML inside the app, without a browser engine and without any network request. Plain text stays the default and `b` still opens the browser. Limits are in `docs/html-view.md`.
- Two switches in the settings and in a new step of the setup wizard, both off by default: open HTML mail in the HTML view, and load its pictures from the internet. Loading pictures tells the sender that you opened the mail; nothing is fetched in junk folders, and pictures the mail hides are left out, but not every tracking pixel can be told apart before it is loaded. Details are in `docs/html-view.md`.
- Pictures in a message are checked for how much memory they take before they are decoded, and scaling them takes much less.
- `THUNDERGOPHER_RENDERER=cpu` draws the UI on the CPU instead of the GPU, on Linux. It is off by default. Measurements are in `docs/cpu-renderer.md`.

### Changed

- Gio v0.10.3 is built from a copy in `third_party/gio` that has the CPU renderer. `third_party/gio/CHANGES.md` lists every change.
- The native app no longer sanitizes the HTML of a message that has plain text.
- The native app keeps less text it no longer shows. Its cache of drawn text had no limit in bytes and grew with every message that was opened.

### Fixed

- A reply or a stored draft no longer takes the place of a message being written that is not on screen.
- Two settings changed right after each other no longer undo one another.
- A result that arrived while the window was being drawn, such as a message that finished loading, could stay invisible until the next key or mouse event. This was a bug in Gio, fixed in the copy.
- macOS: Spotlight and Launchpad could not find the app, because only a bare program was installed. `install.sh` now installs `~/Applications/thundergopher.app` (`/Applications` as root), and the macOS release archives contain `thundergopher.app`. Running the installer again fixes an existing install.
- macOS: release programs were marked as needing the macOS of the build machine (26 on Apple silicon, 15 on Intel), so an app made from them did not open on older versions. They are now built for macOS 12 and newer, and `install.sh` corrects the mark when it installs v0.1.2.

## [0.1.2] - 2026-12-21

### Changed

- The `b` key and link opening now use `open` on macOS and `rundll32` on Windows (still `xdg-open` elsewhere). The Windows page folder check no longer needs Unix owner and mode bits. Compiled on macOS in CI and unit-tested for the command line only; never run on a Mac or on Windows. Not in v0.1.1. The install scripts and the site say so.

## [0.1.1] - 2026-12-21

### Added

- Demo-mode screenshots in `docs/screenshots/`, linked from the README.
- `install.sh` works from `curl ... | bash`: it downloads the prebuilt release for your machine and checks its sha256, and builds from source when there is none (on Arch it offers to install the build tools with pacman).
- Experimental, untested: macOS support in `install.sh` and a Windows `install.ps1` (`irm ... | iex`). The `b` key and links do not open on either yet.
- `packaging/release/build-release.sh` builds the Linux, macOS and Windows release archives.

### Changed

- The README was rewritten.
- `docs/mcp.md` records that the MCP server was tested with one client (opencode) and created a real draft.

## [0.1.0] - 2026-12-20

First release of the native app.

### Added

- **Native app** (`cmd/thundergopher`, binary `thundergopher`): Gio UI, no webview, keyboard driven, labeled panels. Demo mode (`-demo`) with fake accounts and mail.
- **Accounts and providers**: provider presets (Proton Bridge, Gmail, iCloud, Fastmail, Yahoo, Custom; Outlook listed as unsupported; only Proton Bridge has been tried by the maintainer on a real account, the other presets and their SMTP ports are untested), provider id stored per account, app-password help text and links, special-use folder discovery per account.
- **Setup wizard**: first-run and "add account" flow with provider choice, masked app password, a connection test that never sends, live theme preview, optional MCP access, and a save that rolls back keyring and config together if either fails.
- **Themes**: 22 built-in themes grouped dark and light (official palettes with contrast tests), loaded lazily; Gruvbox dark stays the default; user JSON themes.
- **Folders and actions**: folder panel with lazy unread counts, read/unread, star, archive, delete (to Trash; permanent delete only in Trash and after asking), move, multi-select, confirm bars, UIDVALIDITY checks.
- **Attachments**: list attachments in the reader and save one to disk safely (sanitised name, no overwrite without asking, symlinks refused). Nothing is opened or run.
- **Compose**: Bcc (SMTP envelope only), reply, reply all and forward with threading headers, stored drafts over IMAP (ctrl-s and autosave, replace-one-UID semantics, `E` to edit a draft), panel labels for replies, forwards and drafts, stale drafts removed after send, sent copies filed per provider policy.
- **Per-account SMTP and TLS policy**: certificates verified for every non-loopback host (relaxed only for loopback, for Bridge), plaintext IMAP refused, stricter outgoing header checks.
- **MCP server** (`thundergopher-mcp`): read and create-draft only, off by default; drafts land in the right folder across providers (SPECIAL-USE, Gmail names, a mailbox named `Drafts` as the last resort).
- Open an email's HTML in the browser with `b` (sanitised page, remote content blocked).

- `install.sh`: build from source and install to `~/.local` (or `PREFIX`), with `uninstall`.
- A slim themed title bar (minimise, maximise, close, drag to move) is drawn when the window system draws none; `-undecorated` turns it off.

### Changed

- The native app moved from `cmd/thundergopher-native` to `cmd/thundergopher`. The earlier Wails app stays in the repository root as legacy and is not part of this release.
- Saving the config now keeps keys it does not know (including inside `mcp`).

### Known limits

See the README: no attachments when composing (you can only save them from the reader), memory not re-measured, HTML opens in the browser, no OAuth, Windows and macOS untested, and drafts/sent copies only tested against in-memory servers.
