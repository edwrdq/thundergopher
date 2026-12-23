# thundergopher

[![AUR version](https://img.shields.io/aur/version/thundergopher?logo=archlinux)](https://aur.archlinux.org/packages/thundergopher)

a light, native desktop email client for IMAP/SMTP, written in Go with Gio, no electron nor webview YET

## screenshots

all fake mail from `-demo`, nothing here is a real inbox

![inbox in gruvbox dark](docs/screenshots/inbox.png)
![reading a message](docs/screenshots/message.png)
![compose](docs/screenshots/compose.png)

more: [light theme](docs/screenshots/inbox-light.png), [nord](docs/screenshots/message-nord.png), [key list](docs/screenshots/help.png), [settings](docs/screenshots/settings.png), [setup wizard](docs/screenshots/setup-provider.png)

## install and build

reqs:

- Go 1.26 or newer (`go 1.26.0` in `go.mod`).
- `gcc` and `pkg-config` (Gio uses cgo on Linux).
- Development headers for EGL, Wayland and X11. Package names, from `docs/native.md`. only some of those have been verified so

| pkg-config module | Arch | Debian/Ubuntu (unverified) | Fedora (unverified) |
| --- | --- | --- | --- |
| `egl` | libglvnd | libegl1-mesa-dev (or libglvnd-dev) | libglvnd-devel |
| `wayland-egl`, `wayland-client`, `wayland-cursor` | wayland | libwayland-dev | wayland-devel |
| `xkbcommon` | libxkbcommon | libxkbcommon-dev | libxkbcommon-devel |
| `xkbcommon-x11` | libxkbcommon-x11 | libxkbcommon-x11-dev | libxkbcommon-x11-devel |
| `x11`, `x11-xcb` | libx11 | libx11-dev, libx11-xcb-dev | libX11-devel, libxcb-devel |
| `xcursor` | libxcursor | libxcursor-dev | libXcursor-devel |
| `xfixes` | libxfixes | libxfixes-dev | libXfixes-devel |

### install (fast)

linux (the one i care abt):

    curl -fsSL https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.sh | bash

grabs the prebuilt x86_64 binary from the latest release, checks its sha256 and installs to `~/.local`. no go or compiler needed. if theres no release for your machine, it wont run here (missing libs) or the checksum is off, it builds from source instead (a minute or two, needs go, gcc and the headers below, and on arch it offers to pacman them for you). built on arch so older distros might not run the prebuilt one, the script checks and falls back

macos 12 or newer (experimental, i dont have a mac so only ci tests it, if something is off pls open an issue):

    curl -fsSL https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.sh | bash

same line. it uses a prebuilt mac binary if one is on the release, otherwise it builds from source and needs go, git and the xcode command line tools (`xcode-select --install`)

the app goes in `~/Applications/thundergopher.app`, so spotlight (cmd + space) and launchpad find it, and `~/.local/bin/thundergopher` links to it. installed it before and spotlight cant find it? run the same line again, your accounts and settings stay

if you download the mac archive from the releases page in a browser instead, drag `thundergopher.app` to Applications. its not notarized by apple, so macos blocks the first open until you allow it in System Settings > Privacy & Security

windows (experimental, untested, nobody has run it on windows, same policy as macos if you test pls add an issue or pr <333), in powershell:

    irm https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.ps1 | iex

installs to `%LOCALAPPDATA%\Programs\thundergopher`, adds it to your user PATH and makes a start menu shortcut. no admin needed. builds from source if theres no release and you have go and git

on mac and windows the `b` key and links use `open` / `rundll32` as of v0.1.2. that code compiles on a mac in ci but nobody has tried it for real, and the v0.1.1 release doesnt have it

the checksum only catches a bad download, it doesnt prove the release wasnt tampered with. read the scripts first if you dont trust piping the internet into your shell (fair)

force a source build on linux/mac: put `THUNDERGOPHER_FROM_SOURCE=1` before `bash`

remove it:

- linux/mac: `curl -fsSL https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.sh | bash -s -- uninstall`
- windows: `$env:THUNDERGOPHER_UNINSTALL='1'; irm https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.ps1 | iex`

- you need a working EGL driver and an OS keyring 

build the app:

```sh
go build -tags novulkan -trimpath -o thundergopher ./cmd/thundergopher
```

on a mac, wrap it in an app so spotlight and launchpad can find it:

```sh
./install.sh app thundergopher ~/Applications/thundergopher.app
```

build the MCP server (optional, see [MCP](#mcp-optional-off-by-default)):

```sh
go build -trimpath -o thundergopher-mcp ./cmd/thundergopher-mcp
```

gio runs a vulkan backend by default but that requires vulkans header files so we dont use that one

never run `go build ./...`. the repository root has the legacy Wails app (see [Legacy Wails app](#legacy-wails-app)), and `./...` includes it, `docs/native.md` also says `./...` would pull in frontend tooling. the Wails app has its own toolchain and WebKit dependencies that the native app does not need, so build the two `./cmd/...` packages named above instead.

try it without an account: `./thundergopher -demo` (fake accounts and mail; sending only records the message in memory). other flags: `-size WxH`, `-theme NAME`, `-undecorated` (no title bar of our own). when the window system draws no title bar (some Wayland setups), the app draws a slim themed one with minimise, maximise and close; drag it to move the window.

## first run

with no accounts set up, the setup wizard opens on its own. you can reopen it from settings (`a`). steps:

1. welcome
2. provider: pick a preset or Custom (IMAP/SMTP host, port, STARTTLS)
3. account: your address and an app password (masked, never your normal password)
4. connection test: signs in to IMAP and SMTP, never sends mail, and shows failures in plain words
5. theme: the highlighted one previews live, Enter keeps it, esc puts the old one back
6. reading: open HTML mail in the HTML view, and load pictures from the internet. both off by default, both also in settings
7. MCP: off by default, optional (below)
8. save: the password goes to the OS keyring, then the config entry is written. no keyring means nothing is saved and the wizard tells you to start or unlock one

the account saves after a passing test. after a failed test, `ctrl-s` continues anyway, but the account might not work

## providers and app passwords

every preset uses an app password. presets only fill in hosts and ports, there's no autodiscovery. only the Proton Bridge preset has been tried on a real account, by me. the Gmail, iCloud, Fastmail and Yahoo rows (SMTP ports and security modes included) come from each provider's published settings and are untested. if a connection test fails, check them against your provider's current help page


| Provider | IMAP | SMTP | App password / setup help |
| --- | --- | --- | --- |
| Gmail | imap.gmail.com:993 TLS | smtp.gmail.com:465 TLS | <https://support.google.com/accounts/answer/185833> |
| iCloud Mail | imap.mail.me.com:993 TLS | smtp.mail.me.com:587 STARTTLS | <https://support.apple.com/en-us/102654> |
| Fastmail | imap.fastmail.com:993 TLS | smtp.fastmail.com:465 TLS | <https://www.fastmail.com/help/articles/360058752854> |
| Yahoo Mail | imap.mail.yahoo.com:993 TLS | smtp.mail.yahoo.com:465 TLS | <https://help.yahoo.com/kb/SLN15241.html> |
| Proton Mail (via Bridge) | 127.0.0.1:1143 STARTTLS | 127.0.0.1:1025 STARTTLS | <https://proton.me/support/imap-smtp-and-pop3-setup> |
| Custom | you enter it | you enter it | use an app password if your provider offers one |
| Outlook / Microsoft 365 | not supported (needs OAuth) | | |

- Proton doesn't work directly. it goes through Proton Mail Bridge, a local program that has to be running and signed in. use the password Bridge generates, not your Proton one. Bridge needs a paid Proton plan and its ports may not match the defaults
- Outlook.com and Microsoft 365 aren't supported because they need OAuth and this app doesn't do OAuth YET
- not yet checked against a live account: Gmail, iCloud, Fastmail and Yahoo. they've only been tested against local test servers, and the only real account in the docs is one Proton Bridge account


## themes

Gruvbox dark is the default because its my fav and i love it and yea, but there are 22 built-in themes that can be picked in the wizard or settings:

- Dark: Gruvbox Dark, Catppuccin Frappé, Catppuccin Macchiato, Catppuccin Mocha, Dracula, Everforest Dark, Kanagawa Wave, Nord, One Dark, Rosé Pine, Rosé Pine Moon, Solarized Dark, Synthwave '84, Tokyo Night, Tokyo Night Storm.
- Light: Gruvbox Light, Catppuccin Latte, Everforest Light, Kanagawa Lotus, Rosé Pine Dawn, Solarized Light, Tokyo Night Day.

your own themes are `*.json` files in `~/.config/thundergopher/themes` and can inherit from a built-in with `"base"`. format: `docs/themes-native.md`. palette licences: `THIRD_PARTY_LICENSES`.

## keyboard

press `?` in the app for the full list (it's generated from the one key table in `native/screens/keymap.go`). docs are in `docs/native.md` and `docs/native-compose.md`. a few to start:

- `j` / `k`: move
- `Enter`: open
- `/`: search
- `c`: compose
- `r` / `R` / `F`: reply, reply all, forward
- `E`: edit the draft under the cursor (in a Drafts folder)
- `ctrl-s`: save a draft
- `u` / `s` / `e` / `d` / `m`: read, star, archive, delete, move
- `S`: save an attachment
- `H`: show the HTML in the app (again for plain text)
- `b`: open the HTML in your browser

no key sends mail

## MCP (optional, off by default)

`thundergopher-mcp` is an MCP server over stdio so a local AI assistant can read your mail and create drafts

- off by default, and it only reaches accounts you list under `mcp` in the config (the wizard can add one)
- read and create-draft only. it never sends, and it can't delete, move or flag mail. drafts only go to your own address plus an allowlist you set
- five tools: `list_accounts`, `list_inbox`, `search`, `read_message`, `create_draft`
- mail counts as untrusted input to the agent. read the threat model in [docs/mcp.md](docs/mcp.md) before you connect a client. tested only with opencode so far 


## security stuff

- mail only goes out when you press the confirm button in compose. no key, timer, autosave, MCP tool or flag sends
- certificates are checked for every non-loopback host, and only loopback gets relaxed (Proton Bridge's self-signed cert). plaintext IMAP/SMTP is refused for anything non-loopback
- passwords live only in the OS keyring, no plaintext fallback, so with no keyring, adding an account fails
- no telemetry. it talks to your mail servers over IMAP/SMTP and, only when you press `b`, hands a local temp page to your browser. the one other thing that can reach the internet is loading pictures in the HTML view, which is off until you turn it on (`native/remoteimage` is the only native code that imports `net/http`, you can check). also, idk why id have telemetry .

## known limits

- HTML mail shows as plain text first. `H` draws it in the app, or always with a setting: one font, no text selection there (`docs/html-view.md`). pictures from the internet stay out unless you turn them on in settings, since loading them tells the sender you opened the mail. `b` opens the message in your browser. the page is sanitised and blocks remote content and scripts (leftover risks are in `docs/native.md`). snap-packaged browsers probably can't read the temp page (untested)
- no attachments when composing. you can save them from the reader (`n` / `N` / `S`), but you can't attach files to a message you write
- no OAuth, so no Outlook.com or Microsoft 365
- Windows and macOS are untested. only Linux is documented
- no input method on X11 (no XIM), so CJK input there is probably unusable. Wayland text-input is untested with a real input method
- memory use hasn't been re-measured since the latest features. earlier numbers (one machine, with caveats) are in `docs/native-memory.md`, so treat them as a rough guide
- drafts and sent-copy behavior (saving, replacing, filing a Sent copy) has only been tested against in-memory servers, not real providers
- the window close veto, clipboard with other apps, and several layouts need a person in a real window, see `docs/native-manual-test.md`

## roadmap

roughly in this order: attachments when composing, OAuth (Outlook / Microsoft 365), Windows and macOS support, packaging

## legacy Wails app

the repo root still has the earlier Wails v3 + web-frontend app (`main.go`, `frontend/`, `*service.go`). it's legacy, not maintained for this release, and not built by anything above. the native app in `cmd/thundergopher` is the main one . it was what i worked on before realizing its memory footprint was too large considering the goal we were trying to achieve

output path clash:* `taskfile.yml` builds the native app (`task native:build`) and the slegacy Wails build (`task build` on Linux) to the same file, `bin/thundergopher`, so whichever runs last overwrites the other. if you use both, build the native app with `go build ... -o` to a different path (like the command above) or copy `bin/thundergopher` away before running the other task


## license

MIT. Third-party notices (theme palettes) are in [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES).
