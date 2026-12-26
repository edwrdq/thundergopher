# thundergopher

[![AUR version](https://img.shields.io/aur/version/thundergopher?logo=archlinux)](https://aur.archlinux.org/packages/thundergopher)

light and native desktop email client for IMAP/SMTP 

made it because uhh i dont like thunderbirds ui, and i dont like doing reskins if im gonna do something (or ask claude to do it in this case) im just gonna do a whole new thing, and i did think thunderbird was too memory intensive . i wrote the initial go (i tried), but when it got close to more advanced stuff on the wails3, i did start working with ai since ive only been working with go for the past few weeks — i dont know crazy optimization tricks so .. 

## screenshots

all screenshots are fake mail from running it with `-demo` , none of it is real since im not trying to show off my emails (i would but like then i probably wouldve forgotten to crop something)

![inbox in gruvbox dark](docs/screenshots/inbox.png)
![reading a message](docs/screenshots/message.png)
![compose](docs/screenshots/compose.png)

more: [light theme](docs/screenshots/inbox-light.png), [nord](docs/screenshots/message-nord.png), [key list](docs/screenshots/help.png), [settings](docs/screenshots/settings.png), [setup wizard](docs/screenshots/setup-provider.png)

## install

### linux

```sh
curl -fsSL https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.sh | bash
```
prebuilt x86_64, checks sha256 has and installs locally , but it falls back to a source build IF that doesnt work, and for arch users (<3333) we also have a AUR install so you can install with yay, paru, or wtv aur helper u use

### macOS 12+ (experimental)

```sh
curl -fsSL https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.sh | bash
```

built from ci so it may or may not work i dont have a mac to test on . source build has normal dependencies (go, git, xcode-select packages)
browser download isnt notarized im not paying allat 
buy me dev license

### windows (experimental, untested)

```powershell
irm https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.ps1 | iex
```

installs it to programs in appdata file thingy i havent used windows in a whileeeeee but like yk where the minecraft mods go %appdata% this is just %localappdata% 
the usage of the b key and links has not been tried since i do not have a mac and it is too annoying to boot into windows for this ill try it next time i play fortnite 
checksums only stop bad downloads so pls read script 
if ur downloading my projects you dont deserve a virus <3333

force a source build (linux/mac): put `THUNDERGOPHER_FROM_SOURCE=1` before `bash`

### uninstall

linux/mac:

```sh
curl -fsSL https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.sh | bash -s -- uninstall
```

windows:

```powershell
$env:THUNDERGOPHER_UNINSTALL='1'; irm https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.ps1 | iex
```

## build from source

- Go 1.26+
- `gcc`, `pkg-config`
- EGL, Wayland and X11 dev headers
- a working EGL driver and an OS keyring

only some package names are verified do with that info what you will 

| pkg-config module | Arch | Debian/Ubuntu (unverified) | Fedora (unverified) |
| --- | --- | --- | --- |
| `egl` | libglvnd | libegl1-mesa-dev (or libglvnd-dev) | libglvnd-devel |
| `wayland-egl`, `wayland-client`, `wayland-cursor` | wayland | libwayland-dev | wayland-devel |
| `xkbcommon` | libxkbcommon | libxkbcommon-dev | libxkbcommon-devel |
| `xkbcommon-x11` | libxkbcommon-x11 | libxkbcommon-x11-dev | libxkbcommon-x11-devel |
| `x11`, `x11-xcb` | libx11 | libx11-dev, libx11-xcb-dev | libX11-devel, libxcb-devel |
| `xcursor` | libxcursor | libxcursor-dev | libXcursor-devel |
| `xfixes` | libxfixes | libxfixes-dev | libXfixes-devel |

```sh
go build -tags novulkan -trimpath -o thundergopher ./cmd/thundergopher
```

on mac, wrap it in an app:

```sh
./install.sh app thundergopher ~/Applications/thundergopher.app
```

MCP server (optional):

```sh
go build -trimpath -o thundergopher-mcp ./cmd/thundergopher-mcp
```

novulkan skips the need for vulkan headers, and dont do `go build ./...` since that compiles the old wails app too 

## try it without an account

```sh
./thundergopher -demo
```

other flags exist like `-size WxH`, `-theme NAME`, or `-undecorated`, these are practically useless just for testing purposes or like idk just resize the window be normal 
## setup

on your first run the setup wizard opens, use an app password for gmail pls, connection tests dont send mail and the passwords are saved in ur OS keyring 

| Provider | IMAP | SMTP | App password / setup help |
| --- | --- | --- | --- |
| Gmail | imap.gmail.com:993 TLS | smtp.gmail.com:465 TLS | <https://support.google.com/accounts/answer/185833> |
| iCloud Mail | imap.mail.me.com:993 TLS | smtp.mail.me.com:587 STARTTLS | <https://support.apple.com/en-us/102654> |
| Fastmail | imap.fastmail.com:993 TLS | smtp.fastmail.com:465 TLS | <https://www.fastmail.com/help/articles/360058752854> |
| Yahoo Mail | imap.mail.yahoo.com:993 TLS | smtp.mail.yahoo.com:465 TLS | <https://help.yahoo.com/kb/SLN15241.html> |
| Proton Mail (via Bridge) | 127.0.0.1:1143 STARTTLS | 127.0.0.1:1025 STARTTLS | <https://proton.me/support/imap-smtp-and-pop3-setup> |
| Custom | you enter it | you enter it | |

proton bridge works afaik, also gmail w app passwords

## themes

gruvbox dark is the default cuz its the best damn theme everywhere yay i love it i have it on my vscode my slack my discord my everything i love you gruvbox dark and soon a zen extension with system24 style theming and gruvbox dark colors :eyes:

- Dark: Gruvbox Dark, Catppuccin Frappé, Catppuccin Macchiato, Catppuccin Mocha, Dracula, Everforest Dark, Kanagawa Wave, Nord, One Dark, Rosé Pine, Rosé Pine Moon, Solarized Dark, Synthwave '84, Tokyo Night, Tokyo Night Storm
- Light: Gruvbox Light, Catppuccin Latte, Everforest Light, Kanagawa Lotus, Rosé Pine Dawn, Solarized Light, Tokyo Night Day
claude wrote those lists for me cuz i do not wanna forget one 
you can make custom json themes, more info in docs

## keys

| key | does |
| --- | --- |
| `j` / `k` | move |
| `Enter` | open |
| `/` | search |
| `c` | compose |
| `r` / `R` / `F` | reply, reply all, forward |
| `E` | edit draft |
| `ctrl-s` | save draft |
| `u` / `s` / `e` / `d` / `m` | read, star, archive, delete, move |
| `S` | save attachment |
| `H` | show HTML in app |
| `b` | open HTML in browser |
| `?` | full list |

## MCP (optional, its off by default)

lets a local ai read mail and make drafts , we have NO sending deleting moving or flagging for security, and drafts can only be written to a certain allowlist (and yourself) . pls be safe cuz emails can try to trick the agent 
only tested with opencode 
## security

only sends on send confirm 
passwords in os keyring (again) 
certs are checked 
no telemetry i hate telemetry ahhhhh

## whats janky or just like blows 

a lot

## roadmap

attachments, oauth, etc. a lot . 

## old Wails version

still in repo root, dropped due to memory usage, not maintained. use it at your own risk frankly i might just delete it idk 

## license

MIT. theme palette notices in [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES).