# thundergopher

A light, native desktop email client for IMAP/SMTP, written in Go with [Gio](https://gioui.org). No Electron, no webview, no browser engine. It is driven from the keyboard and uses labeled panels in the style of system24.

Status: **v0.1.0, first release**. See [Known limits](#known-limits) before you rely on it.

## Screenshots

> TODO: no screenshots yet. Add real ones here before the release is published (inbox, reader, compose, setup wizard, a light theme). Headless renders can be made in demo mode: `thundergopher -demo -png out.png -screen <scene>`.

## Install and build

There are no prebuilt packages yet. Build from source. One line: `curl -fsSL https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.sh | bash` fetches the newest tagged release, builds it on your machine and installs it to `~/.local` (on Arch it offers to install the build tools with pacman; elsewhere it tells you what is missing). Read the script first if you like. Or run `./install.sh` in a checkout (`PREFIX=/usr/local sudo ./install.sh` for system-wide, `./install.sh uninstall` to remove), or build by hand as shown below. An AUR package is planned.

Requirements:

- Go 1.26 or newer (`go 1.26.0` in `go.mod`).
- `gcc` and `pkg-config` (Gio uses cgo on Linux).
- Development headers for EGL, Wayland and X11. Package names, from `docs/native.md`. **Only the Arch names have been checked. The Debian/Ubuntu and Fedora names are from memory and unverified;** if a build fails on a missing header, search your distribution for the pkg-config module in the first column.

| pkg-config module | Arch | Debian/Ubuntu (unverified) | Fedora (unverified) |
| --- | --- | --- | --- |
| `egl` | libglvnd | libegl1-mesa-dev (or libglvnd-dev) | libglvnd-devel |
| `wayland-egl`, `wayland-client`, `wayland-cursor` | wayland | libwayland-dev | wayland-devel |
| `xkbcommon` | libxkbcommon | libxkbcommon-dev | libxkbcommon-devel |
| `xkbcommon-x11` | libxkbcommon-x11 | libxkbcommon-x11-dev | libxkbcommon-x11-devel |
| `x11`, `x11-xcb` | libx11 | libx11-dev, libx11-xcb-dev | libX11-devel, libxcb-devel |
| `xcursor` | libxcursor | libxcursor-dev | libXcursor-devel |
| `xfixes` | libxfixes | libxfixes-dev | libXfixes-devel |

- At run time a working EGL driver (Mesa or NVIDIA) and an OS keyring (for example gnome-keyring or KWallet) are needed. No GTK, GLib or WebKit is needed.

Build the app:

```sh
go build -tags novulkan -trimpath -o thundergopher ./cmd/thundergopher
```

Build the MCP server (optional, see [MCP](#mcp-optional-off-by-default)):

```sh
go build -trimpath -o thundergopher-mcp ./cmd/thundergopher-mcp
```

Why `-tags novulkan`: Gio compiles a Vulkan backend by default, which needs `vulkan/vulkan.h` (package `vulkan-headers`) or the build fails. The tag drops that backend, so the header is not needed. Gio renders through EGL/OpenGL ES.

**Never run `go build ./...`.** The repository root still holds the legacy Wails app (see [Legacy Wails app](#legacy-wails-app)), and `./...` includes it. `docs/native.md` says `./...` would pull in frontend tooling; the Wails app has its own toolchain and WebKit dependencies that the native app does not need. Build the two `./cmd/...` packages named above instead.

Try it without an account: `./thundergopher -demo` (fake accounts and mail; sending only records the message in memory). Other flags: `-size WxH`, `-theme NAME`, `-undecorated` (no title bar of our own). When the window system draws no title bar (some Wayland setups), the app draws a slim themed one with minimise, maximise and close; drag it to move the window.

## First run

With no accounts configured the setup wizard opens by itself. You can open it again from settings (`a`). Steps:

1. **Welcome**
2. **Provider**: pick a preset or Custom (IMAP/SMTP host, port, STARTTLS).
3. **Account**: your address and an **app password** (masked; never your normal password).
4. **Connection test**: signs in to IMAP and SMTP. It never sends mail. Failures are shown in plain words.
5. **Theme**: the highlighted theme previews live; Enter keeps it, Esc restores the old one.
6. **MCP**: off by default; optional (see below).
7. **Save**: the password goes to the OS keyring, then the config entry is written. If no keyring is available nothing is saved and the wizard tells you to start or unlock one.

The account is saved after a passing test. After a failed test, `ctrl-s` continues anyway; the account may then not work.

## Providers and app passwords

All presets use an app password. Presets only fill in hosts and ports; there is no autodiscovery. **Only the Proton Bridge preset has been tried by the maintainer against a real account.** The Gmail, iCloud, Fastmail and Yahoo rows, including their SMTP ports and security modes, come from each provider's published settings and are untested; check them against your provider's current help page if a connection test fails.

| Provider | IMAP | SMTP | App password / setup help |
| --- | --- | --- | --- |
| Gmail | imap.gmail.com:993 TLS | smtp.gmail.com:465 TLS | <https://support.google.com/accounts/answer/185833> |
| iCloud Mail | imap.mail.me.com:993 TLS | smtp.mail.me.com:587 STARTTLS | <https://support.apple.com/en-us/102654> |
| Fastmail | imap.fastmail.com:993 TLS | smtp.fastmail.com:465 TLS | <https://www.fastmail.com/help/articles/360058752854> |
| Yahoo Mail | imap.mail.yahoo.com:993 TLS | smtp.mail.yahoo.com:465 TLS | <https://help.yahoo.com/kb/SLN15241.html> |
| Proton Mail (**via Bridge**) | 127.0.0.1:1143 STARTTLS | 127.0.0.1:1025 STARTTLS | <https://proton.me/support/imap-smtp-and-pop3-setup> |
| Custom | you enter it | you enter it | use an app password if your provider offers one |
| Outlook / Microsoft 365 | **not supported** (needs OAuth) | | |

- **Proton does not work directly.** It goes through Proton Mail Bridge, a local program that must be running and signed in. Use the password Bridge generates, not your Proton password. Bridge needs a paid Proton plan, and its ports may differ from the defaults.
- **Outlook.com and Microsoft 365 are unsupported** because they require OAuth, which this app does not implement.
- **Not yet verified against a live account:** the Gmail, iCloud, Fastmail and Yahoo presets (hosts, ports and SMTP security modes). They are tested only against local test servers. The only real account the project's docs record testing is one Proton Bridge account.

## Themes

Gruvbox dark is the default. 22 built-in themes, picked in the wizard or settings:

- **Dark:** Gruvbox Dark, Catppuccin Frappé, Catppuccin Macchiato, Catppuccin Mocha, Dracula, Everforest Dark, Kanagawa Wave, Nord, One Dark, Rosé Pine, Rosé Pine Moon, Solarized Dark, Synthwave '84, Tokyo Night, Tokyo Night Storm.
- **Light:** Gruvbox Light, Catppuccin Latte, Everforest Light, Kanagawa Lotus, Rosé Pine Dawn, Solarized Light, Tokyo Night Day.

Your own themes are `*.json` files in `~/.config/thundergopher/themes` and can inherit from a built-in with `"base"`. Format: `docs/themes-native.md`. Palette licences: `THIRD_PARTY_LICENSES`.

## Keyboard

Press `?` in the app for the full key list; it is generated from the one key table in `native/screens/keymap.go`. Documentation of the keys is in `docs/native.md` and `docs/native-compose.md`. A few: `j`/`k` move, `Enter` opens, `/` searches, `c` compose, `r` reply, `R` reply all, `F` forward, `E` edit the draft under the cursor (in a Drafts folder), `ctrl-s` save a draft, `u`/`s`/`e`/`d`/`m` read/star/archive/delete/move, `S` save an attachment, `b` open the HTML in your browser. No key sends mail.

## MCP (optional, off by default)

`thundergopher-mcp` is a Model Context Protocol server over stdio that lets a local AI assistant read mail and create drafts.

- Off by default: it reaches only accounts you list under `mcp` in the config (the wizard can add one).
- Read and create-draft only. It **never sends**, and cannot delete, move or flag mail. Drafts are limited to your own address plus an allowlist you set.
- Five tools: `list_accounts`, `list_inbox`, `search`, `read_message`, `create_draft`.
- Mail is untrusted input to the agent. Read the **Threat model** section of [docs/mcp.md](docs/mcp.md) before connecting a client. No MCP client has been tested with it yet.

## Security stance

- Mail is sent only when you press the confirm button in compose. No key, timer, autosave, MCP tool or flag sends.
- Certificates are verified for every non-loopback host; verification is relaxed only for loopback addresses (Proton Bridge's self-signed certificate). Plaintext IMAP/SMTP is refused for non-loopback hosts.
- Passwords live only in the OS keyring. There is no plaintext fallback: without a keyring, adding an account fails.
- No telemetry: the Go code imports no `net/http` package (checked with a grep of the repository's Go files). The app talks to your mail servers over IMAP/SMTP and, only when you press `b`, hands a local temporary page to your browser.

## Known limits

- **HTML mail** is not rendered in the app. The reader shows plain text; `b` opens the message in your browser (in-app rendering is planned). The page is sanitised and blocks remote content and scripts (residual risks: `docs/native.md`). Snap-packaged browsers likely cannot read the temporary page (untested).
- **No attachments when composing.** Attachments can be saved from the reader (`n`/`N`/`S`), but you cannot attach files to a message you write.
- **No OAuth**, so no Outlook.com or Microsoft 365.
- **Windows and macOS are untested.** Only Linux is documented.
- **No input method on X11** (no XIM); CJK input there is likely unusable. Wayland text-input is untested with a real input method.
- **Memory use** has not been re-measured since the latest features. Earlier measurements (one machine, with caveats) are in `docs/native-memory.md`; treat them as indicative only.
- **Drafts and Sent-copy behaviour** (saving, replacing, filing a Sent copy) has only been tested against in-memory servers, not real providers.
- The window close veto, clipboard with other apps, and several layouts need a person in a real window; see `docs/native-manual-test.md`.

## Roadmap

Not promises, in rough order: in-app HTML rendering, attachments when composing, OAuth (Outlook / Microsoft 365), Windows and macOS support, packaging.

## Legacy Wails app

The repository root still contains the earlier Wails v3 + web-frontend app (`main.go`, `frontend/`, `*service.go`). It is legacy, is not maintained for this release, and is not built by the instructions above. The native app in `cmd/thundergopher` is the main app.

**Output path clash:** the repository's `Taskfile.yml` builds the native app (`task native:build`) and the legacy Wails build (`task build` on Linux) to the same file, `bin/thundergopher`. Whichever runs last overwrites the other. If you use both, build the native app with `go build ... -o` to a different path (as in the build command above), or copy `bin/thundergopher` away before running the other task.

## Licence

MIT. Third-party notices (theme palettes) are in [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES).
