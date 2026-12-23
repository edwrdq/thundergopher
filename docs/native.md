# Native UI (Gio) plan and Phase 0 baseline

## Goal

Replace the Wails v3 + WebKitGTK frontend with a native Gio UI, if it is
clearly lighter. The Wails app stays working on `main`. This branch
(`native`) only adds new packages and commands. The current Wails app idles
at about 345 MB PSS.

## Architecture

- The Gio frame loop runs on one goroutine (`app.Main` plus one window loop).
- Nothing in the frame loop blocks. No network, disk or keyring calls there.
- Every IMAP/SMTP/keyring call runs on its own goroutine.
- A goroutine writes its result into UI state (guarded by a mutex, or sent on
  a channel that the frame loop drains), then calls `window.Invalidate()`.
- The frame loop only reads state and draws. Loading and error states are
  plain values in that state.
- Existing hard deadlines in `mail/` (inbox, search, open) stay in force.

## Package layout

| Path | Purpose |
| --- | --- |
| `core/` | Thin glue over `config`, `mail` and the keyring. `Accounts`, `Inbox`, `Search`, `Open`, `InboxAll`, `SaveAccount`, `DeleteAccount`, a plain-text body helper, and native settings (theme, reading switches, download folder) in `~/.config/thundergopher/native.json`. No send path in this phase. |
| `native/theme/` | JSON theme engine. |
| `native/fonts/` | Embedded OFL monospace font. |
| `native/ui/` | Widgets: Panel, StatusLine, Keycap, Row, Picker, Input, List. |
| `native/screens/` | Inbox, message, search, settings. |
| `cmd/thundergopher/` | The app. |
| `cmd/native-gallery/` | Widget gallery. |
| `cmd/native-blank/` | Phase 0 baseline: one empty Gio window. |

## Later cleanup

`core/` will duplicate the account resolution and cache that live in package
main (`mailservice.go`, `accounts.go`, `settingsService.go`). Later,
`MailService` should be refactored onto `core/`. Not done in this phase.

## Building

Every native build, vet and test uses `-tags novulkan`. Gio renders through
EGL/OpenGL ES; the tag drops its Vulkan backend, so `vulkan-headers` is not
needed. The Wails app (`.`) does not import Gio, so the tag changes nothing
for it.

```
go build -tags novulkan . ./mail ./config ./cmd/... ./core ./native/...
go vet   -tags novulkan . ./mail ./config ./cmd/... ./core ./native/...
go test  -tags novulkan -race . ./mail ./config ./cmd/... ./core ./native/...
```

Or `task native:check`; `task native:build` writes `bin/thundergopher`
and `bin/native-gallery`. Never `./...` (it would pull in frontend tooling).

## Setup wizard (first run and "add account")

A keyboard-driven wizard that adds a mail account. It opens by itself when
the first accounts load finds none (once per run), and from settings with
the "add account..." button or the `a` key, in add mode (no welcome step;
Esc backs out and no existing account is touched).

Code: `native/screens/setup.go` is the state machine (`Setup`: steps,
events, effects; no Gio), `native/screens/setup_view.go` is the view and the
glue to the `Backend`. Tests drive the machine with events
(`setup_test.go`) and the app with real key events (`setup_app_test.go`).

Steps: welcome, provider, account, connection test, theme, reading, MCP, save.

- **Provider** lists `providers.All()`. Outlook is shown as "not supported"
  with its reason and cannot be chosen. Custom adds IMAP/SMTP host, port and
  STARTTLS fields.
- **Account**: address and app password. The provider's help text and help
  URL are shown as plain text; no browser is opened. The password input is
  masked and only the mask is drawn. The password is held in a byte slice
  that is zeroed when the wizard is cancelled, when going back from the
  account step to the provider list, and after the save. `Setup`, its
  password type and its JSON/format output are redacted. Error text passes
  through `mail.ExplainError` and is scrubbed of the password again.
- **Connection test** calls `Backend.CheckConnection` on a goroutine (IMAP
  login and SMTP AUTH, never a send). Esc cancels it (the call itself runs
  on until its own timeout and its answer is dropped). After 45 s the view
  shows "did not answer in time". Failures show the human text
  (wrong password, unreachable, TLS refused, timed out).
- **Saving only after a pass, or an explicit override.** The account is
  saved after a passing test. After a failed test, `ctrl-s` continues
  without a working connection; the screen warns that the account may not
  receive or send mail. Nothing is written before the final step either way.
- **Theme** lists `theme.List()` grouped dark then light. The highlighted
  theme is applied live (`theme.LoadOrDefault`, newest request wins) and not
  saved; Esc (or going back) puts the previous theme back; Enter keeps it.
- **MCP** is off by default. The screen says it lets a local assistant read
  mail and create drafts and can never send. Turning it on calls
  `Backend.EnableMCP`, which adds the account to `mcp.accounts` (drafts
  allowed, `read_only` untouched) and writes nothing else.
- **Save** runs `SaveAccount` (with `ProviderID`), then the theme (loaded
  settings, only `Theme` changed), then MCP. A failure of the last two is a
  warning in the status line; the account stays saved. If the OS keyring is
  unavailable (`core.ErrKeyring`), nothing is saved, the screen says so and
  names the next step (start or unlock gnome-keyring or KWallet), and ctrl-r
  or Enter retries. There is no plaintext fallback anywhere.

Keys (all in `Keymap`; Enter, Esc, j and k are the existing open, close,
down and up actions): `a` add an account, `x` toggle the option of the reading and MCP steps, `ctrl-r`
retry the test or the save, `ctrl-s` continue after a failed test. The mail
keys are off while the wizard is open.

Demo (`-demo`): `Demo.CheckConnection` is fake. It succeeds unless the
password is the literal `wrong` (auth fails) or the IMAP host is
`unreachable.invalid`, `tls.invalid` or `slow.invalid`. `Demo.NoKeyring`
makes the save fail like a machine without a keyring.

Memory: the wizard's widgets and state live in one `setupUI` that exists only
while the wizard runs (`App.setup` is nil before and after), so they are
released at the end. It adds no cache, and the theme list is read once when
the wizard opens.

Scenes (`screens.Scenes`): `setup-welcome`, `setup-provider`, `setup-account`,
`setup-failed`, `setup-theme`, `setup-reading`, `setup-mcp`.

## Folders, message actions and attachments (phase B)

Code: `native/screens/folderlist.go` (folder list, lazy counts, switching),
`actions.go` (actions, ticking, the question bar, the move picker, settings
copy), `actionview.go` (bar and picker drawing), `attach.go` (attachments),
the folder panel in `folders.go`, the row marks in `native/ui/row.go`.

**Folder panel.** For the one selected account it lists the folders that
`ListFolders` found: inbox, drafts, sent, archive, all mail, junk, trash, then
the other folders. Unread counts (total, dimmed, when nothing is unread) come
from `FolderStatus`, fetched on a goroutine when the account is selected and
after every action, for the first 40 folders only (special folders sort
first). Results carry a generation and the account; a late answer for another
account or an older request is dropped. Folders and counts belong to one
account and are dropped when it changes or when "all accounts" is shown (that
view lists nothing per folder and asks for nothing). Clicking a folder, or
`gn` / `gp` / `gi`, loads `FolderMessages` (newest 50) instead of the inbox;
search still searches the inbox. The panel scrolls if there are many folders.

**Keys** (all in the keymap table, so the help overlay and the idle cheat sheet
show them; no key sends mail):

| key | does |
|---|---|
| `u` | mark read / unread (read if any is unread) |
| `s` | star / unstar (a `*` in the row, theme Accent) |
| `e` | archive (Archive folder, or All Mail) |
| `d` | delete: move to Trash, status `moved to Trash`, no question. Inside Trash it deletes for good and asks first, naming the count |
| `m` | move to a folder (the themed picker in a small modal; enter picks, esc cancels) |
| `v` | multi-select mode on/off (status mode `SELECT`) |
| `t` / `A` | tick the row under the cursor / tick all or none |
| `y` | yes to the question bar (esc, or the cancel button, says no) |
| `n` / `N` / `S` | reader: next / previous attachment, save the chosen one |
| `gn` / `gp` / `gi` | next folder, previous folder, inbox |
| `E` | in a Drafts folder: edit the draft under the cursor (or the open one) in compose; saving replaces that draft. Nothing is sent. |
| `R` / `F` | reply all / forward the open message (they only fill compose) |
| `ctrl-s` | in compose: save the draft now (autosave runs a few seconds after you stop typing) |

They act on the ticked messages if any; else on the open message when the
keyboard is on the reader panel (click it); else on the message under the
list cursor. They are off in settings, the wizard and compose, and while a
question or the picker is up only `y`, esc and `?` work.

**Confirms.** Any action on ticked messages (even one) asks first ("archive 3
messages?"). A permanent delete always asks ("delete 1 message permanently?",
button "delete forever"). Esc cancels without calling the backend.

**UIDVALIDITY and errors.** Each action sends the UIDVALIDITY of the list row
(`Summary.UIDValidity`; the open message's own for a save). On
`ErrUIDValidity` nothing was changed: the folder list and the message list are
refreshed and the status line says so. The other mail errors have a plain
sentence each (`actionErrText` in `actions.go`); anything else says
"couldn't <verb>". Raw errors, addresses and message content are never shown.
After a success the list is updated in place (read and star flags; removed
rows are dropped) and the cursor stays on the message that took the removed
one's place; the counts are refreshed. A batch across "all accounts" makes one
call per account and UIDVALIDITY.

**Reading never marks read** unless the setting is on. `OpenIn` is used for
every open; the UI never calls `SetSeen` for it. Settings has a checkbox "mark
messages read when I open them" (default off) and a "download folder" field
(enter saves; empty = default; must be an absolute path). Both load, change
and save through `LoadSettings`/`SaveSettings`, so other fields (theme)
survive; choosing a theme now does the same (it used to overwrite the file).

**Attachments.** The reader shows a labeled "attachments" block (name, type,
size; names are `mail.SanitizeFilename`d, at most 6 rows shown, `n`/`N` or a
click choose). `S` opens a bar with the file name, size and the destination
folder in an editable field (default: the backend's download folder).
Confirming calls `SaveAttachment(..., overwrite=false)` on a goroutine. If the
file exists a second bar asks to overwrite; a symbolic link is a final error.
The saved path goes to the status line. Nothing is opened or run.

**Memory.** Per account: one folder list and at most 40 counts, replaced on
every refresh and dropped on account change. Ticks are a map of at most the
50 listed messages. No cache grows with the mailbox.

Scenes for `-png -screen`: `folders`, `attachments`, `batch-confirm`, `move`.

## HTML inside the app

`H` shows the open message's HTML in the reader. See `docs/html-view.md`.

## Open HTML in the browser

`b`
writes the open message's HTML to a temporary page and runs `xdg-open` on it.
`b` is the `Native` entry in the one key table, `Keymap` in
`native/screens/keymap.go`. Code: `native/screens/htmlview.go` (the page) and
`native/screens/htmlview_store.go` (where the page is written and removed),
`native/screens/htmlview_clean.go` (the sanitizer) and
`native/screens/htmlview_css.go` (the style filter).

It runs only on that key press: never on open, load, timer or restore. A
message without HTML gets a status-line note and nothing is written. Presses
within 1 s of the last one are ignored, so a held key opens one tab.

**Snap-packaged browsers likely cannot read the temp page**: they cannot open
files under the runtime directory, where the page is normally written. Use
`H` there. Not tested with a real Snap browser.

The page is built from `mail.Message.RawHTML`: the unsanitized `text/html`
part. It is kept in memory only and never serialized (`json:"-"`), so the Wails
frontend cannot receive it. The shared bluemonday policy, which the Wails app
uses, is unchanged and the page does not use it. `wrapPage` puts the message
into our own document after `cleanPage` (`native/screens/htmlview_clean.go`)
has sanitized it with its own allowlist:

- Elements: text, layout and table tags such as `div`, `p`, `span`, `table`,
  `td`, `font` and `img`. `body` becomes a `div`. `style`, `script`, `form`,
  `meta`, `base`, `link`, `iframe`, `svg`, `math`, `template`, `object`,
  `select` and the other tags in `hiddenTags` are removed with their content.
  Any other unknown tag is removed and its text stays.
- Links: only absolute `http`, `https` and `mailto` addresses, written with
  `rel="noopener noreferrer"`. Relative links (`#anchor` too) and every other
  scheme lose their address; the text stays.
- Images: only base64 `data:image/` sources of type png, jpeg, gif or webp.
  Remote images are removed. The in-app HTML view can show them when the person
  switched that on, without a change here: see `docs/html-view.md`.
- Attributes: `title`, `alt`, `align`, `valign`, `dir`, `lang`, `width`,
  `height`, `bgcolor`, `border`, `cellpadding`, `cellspacing`, `colspan` and
  `rowspan` (values checked by pattern), `style`, and `color` and `size` on
  `font`. Event handlers, `face` and everything else are dropped.
- Style attributes are rebuilt by `cleanStyle` (`native/screens/htmlview_css.go`).
  Only the properties below survive, each with its own value pattern. A
  declaration that does not match is dropped. An attribute over 16 KiB is
  dropped whole, and output is capped at 4 KiB.

Allowed style properties: `color`, `background-color` (and `background` as a
plain colour), `font-family`, `font-size`, `font-weight`, `font-style`,
`text-align`, `text-decoration`, `line-height`, `padding`, `margin` (both with
`-top`, `-right`, `-bottom`, `-left`), `width`, `height`, `max-width`,
`border`, `border-width`, `border-style`, `border-color`, `border-radius`,
`border-collapse`, `border-spacing`, `vertical-align`, `white-space` and
`display`. The `display` values are `none`, `block`, `inline`,
`inline-block`, `table`, `inline-table`, `table-row`, `table-cell`,
`table-row-group`, `table-header-group`, `table-footer-group`,
`table-column`, `table-column-group` and `table-caption`. `display:none` is
allowed so that preheader text can be hidden; no value takes an element out
of the flow. Values with `url(`, `expression`, `javascript`, `behavior`,
`binding`, `@`, a backslash or a comment are dropped, and no value can be
negative. A `background` linear or radial gradient is replaced by its first
hex colour, so that light text on it stays readable; without one it is
dropped. `position`, `z-index`, `transform`, `opacity`, `float`,
`visibility`, `filter`, `overflow`, `content` and `clip-path` are not allowed.

The first element in `<head>` is the Content-Security-Policy, so no byte of the
message comes before it. The policy also sets `referrer: no-referrer` and DNS
prefetch off:

```
default-src 'none'; img-src data:; style-src 'none'; style-src-attr 'unsafe-inline'; font-src 'none'; script-src 'none'; connect-src 'none'; frame-src 'none'; child-src 'none'; worker-src 'none'; object-src 'none'; media-src 'none'; manifest-src 'none'; base-uri 'none'; form-action 'none'
```

Style elements are blocked; style attributes and `data:` images are the only
styling and images allowed. Remote images, fonts, style sheets, frames,
scripts, forms, connections, objects, media and `<base>` are blocked. So
newsletters look broken where they rely on remote content, and there is no
button to load it. A browser without `style-src-attr` support shows the page
unstyled, which fails closed.

Residual risks, which the policy and the sanitizer do not stop:

- Meta refresh is not blocked by the policy, only by the sanitizer. In a
  headless check (Zen, which is Firefox-based) of an earlier version of the
  policy, a meta refresh reached a local server, while CSS `url()`, font,
  `@import`, image and iframe requests were blocked. A headless check of the
  current policy blocked a style element, a style attribute `url()`, an image
  and a style sheet link (0 requests, 4 without the policy) and applied style
  attributes. The hostile fixtures are in `native/screens/htmlview_hostile_test.go`
  (`TestHostileHTML`).
- Clicking a link goes straight to the site, with no confirm box as in the
  reader. Link text can differ from the address. The site then learns your IP
  address and anything encoded in the link.
- Extensions can ignore or bypass the policy. DNS prefetch off is a request a
  browser may not honour. `sandbox`, `frame-ancestors` and reporting are
  ignored in a meta tag.

`<style>` elements are removed, not rewritten. `TestRawPageHasNoActiveTags`
(`htmlview_test.go`) parses the finished page from hostile input, and
`TestHostileHTML` (`htmlview_hostile_test.go`) and `TestPageHostileStyles`
(`htmlview_style_test.go`) cover the style filter. The before and after
fixtures of synthetic newsletters and marketing mail are in
`native/screens/testdata/htmlview/`, checked by `TestPageFixtures`.

Known layout limits. The page keeps the look of the mail, but it is not a full
rendering engine:

- `<font face>` is dropped, so the browser's default font is used.
- A preheader hidden only with `max-height:0` or `opacity:0` (not
  `display:none`) is still shown.
- `height:0` or `line-height:0` can make a message's own content overlap its
  later content, since nothing leaves the flow.
- An unclosed `<svg>`, `<template>` or `<object>` drops the rest of the message.
- Flex and grid layouts stack vertically, and CSS background images are gone.
- A removed remote image keeps its declared size, leaving a blank space.

Files:

- The page folder is `thundergopher-html-<uid>` in the first of these that
  qualifies: `$XDG_RUNTIME_DIR`, then `/run/user/<uid>`. Each base must be a
  real directory (not a symlink), ours, mode 0700. Otherwise the folder is
  `<user cache>/thundergopher/html`. The `html` folder must be 0700. An
  existing `<cache>/thundergopher` may be 0755, but not group or world
  writable.
- Nothing is ever written to a shared temp directory. If no folder qualifies,
  nothing is written and the status line says so. A folder with the wrong
  owner, mode or type is refused, not repaired.
- Files are 0600, named `p<pid>-<process start time>-<random>.html`. The name
  holds nothing from the message.
- The message is on disk unencrypted until the page is removed.
- Removed when the window closes, and on SIGINT, SIGTERM and SIGHUP. Reloading
  the browser tab after the app exits fails.
- After SIGKILL or a crash the file stays until the next start. In the cache
  folder it also stays across reboots. The startup sweep deletes pages of
  instances that are gone, in every folder, including the old shared temp-dir
  location.
- A second running instance keeps its own files. Startup removes only files
  whose process is gone (checked in `/proc`, by pid and start time), and exit
  removes only its own. A reused process id does not keep an old page alive,
  because the start time differs. Names from earlier builds
  (`p<pid>-<random>.html`) are kept only while that pid is still a
  thundergopher process.
- Flatpak and Snap: from documentation only, neither was tested with a real
  browser.
  - A Flatpak browser whose desktop entry uses `--file-forwarding` gets the
    file through the document portal
    (https://man7.org/linux/man-pages/man1/flatpak-run.1.html,
    https://docs.flatpak.org/en/latest/sandbox-permissions.html).
  - A Snap browser likely cannot read any of these locations (see above)
    (https://snapcraft.io/docs/reference/interfaces/home-interface/).
  - No extra location was added, because none known is equally private.

## Linux build requirements

Gio uses cgo and pkg-config on Linux. Names below were checked on this
machine with `pacman -Qo`. Debian and Fedora names are from memory and
should be verified.

Build time (headers + pkg-config files):

| pkg-config module | Arch | Debian/Ubuntu | Fedora |
| --- | --- | --- | --- |
| `egl` | libglvnd | libegl1-mesa-dev (or libglvnd-dev) | libglvnd-devel |
| `wayland-egl`, `wayland-client`, `wayland-cursor` | wayland | libwayland-dev | wayland-devel |
| `xkbcommon` | libxkbcommon | libxkbcommon-dev | libxkbcommon-devel |
| `xkbcommon-x11` | libxkbcommon-x11 | libxkbcommon-x11-dev | libxkbcommon-x11-devel |
| `x11`, `x11-xcb` | libx11 | libx11-dev, libx11-xcb-dev | libX11-devel, libxcb-devel |
| `xcursor` | libxcursor | libxcursor-dev | libXcursor-devel |
| `xfixes` | libxfixes | libxfixes-dev | libXfixes-devel |
| `vulkan/vulkan.h` | vulkan-headers | libvulkan-dev | vulkan-headers |

Important: Gio compiles its Vulkan backend by default (`-Werror`). Without
`vulkan/vulkan.h` the build fails in `gioui.org/internal/vk`. On this machine
`vulkan-headers` is NOT installed (only `vulkan-icd-loader`). Either install
`vulkan-headers`, or build with `-tags novulkan`. Also needed: `gcc`.

Run time (linked, from `ldd`): `libEGL.so.1`, `libwayland-egl`,
`libwayland-client`, `libwayland-cursor`, `libxkbcommon`, `libxkbcommon-x11`,
`libX11`, `libX11-xcb`, `libXcursor`, `libXfixes` and their dependencies
(`libxcb`, `libXrender`, `libXau`, `libXdmcp`, `libGLdispatch`, `libffi`).

Loaded at run time with `dlopen` (not in `ldd`):

| Library | Where in Gio | Notes |
| --- | --- | --- |
| `libGLESv2.so.3.0`, then `libGLESv2.so.2` | `internal/gl/gl_unix.go` | OpenGL ES entry points. Provided by libglvnd. |
| `libvulkan.so.1` | `internal/vk/vulkan.go` | Only tried when EGL fails (Wayland) and when not built with `novulkan`. |
| GPU driver libs (via libEGL/GLVND) | Mesa `libgallium`, `libEGL_mesa`, `libLLVM`, NVIDIA `libEGL_nvidia` etc. | Pulled in by GLVND, not by Gio directly. A Mesa or NVIDIA EGL driver must be installed. |

No GTK, GLib or WebKit is needed.

## How Gio picks the display server and renderer (read from source v0.10.3)

- Display: Wayland driver is tried first, then X11 (`app/os_unix.go`). If
  `WAYLAND_DISPLAY` is unset or the connection fails, X11 is used. Build tags
  `nowayland` / `nox11` remove one. No runtime env var.
- Renderer on Wayland: EGL (OpenGL ES) first, then Vulkan (`app/os_wayland.go`).
- Renderer on X11: EGL only. Vulkan is hard-disabled (`vulkanBuggy = true`,
  `app/os_x11.go`).
- No `GIORENDERER` variable exists in this version. Tags `noopengl` and
  `novulkan` remove a backend.
- Gio has no CPU renderer. Its `gpu/` package needs OpenGL, Vulkan, Metal or
  D3D11. Software rendering means Mesa llvmpipe through EGL
  (`LIBGL_ALWAYS_SOFTWARE=1`).

## Baseline numbers

Binary: `cmd/native-blank`, built with `-tags novulkan` (see above). Machine:
Intel Raptor Lake-P UHD (i915, Mesa) plus NVIDIA AD106M RTX 4070 Max-Q
(proprietary driver), Wayland session with XWayland. Sizes are measured.

| Build | Size |
| --- | --- |
| normal | 11.2 MB (11216144 B) |
| stripped (`-s -w`) | 7.7 MB (7713160 B) |
| stripped, `nowayland` | 7.4 MB |
| stripped, `nox11` | 6.8 MB |

`ldd` of the stripped binary (full output):

```
	linux-vdso.so.1
	libEGL.so.1 => /usr/lib/libEGL.so.1
	libwayland-egl.so.1 => /usr/lib/libwayland-egl.so.1
	libwayland-cursor.so.0 => /usr/lib/libwayland-cursor.so.0
	libwayland-client.so.0 => /usr/lib/libwayland-client.so.0
	libm.so.6 => /usr/lib/libm.so.6
	libxkbcommon-x11.so.0 => /usr/lib/libxkbcommon-x11.so.0
	libxkbcommon.so.0 => /usr/lib/libxkbcommon.so.0
	libX11-xcb.so.1 => /usr/lib/libX11-xcb.so.1
	libXcursor.so.1 => /usr/lib/libXcursor.so.1
	libXfixes.so.3 => /usr/lib/libXfixes.so.3
	libX11.so.6 => /usr/lib/libX11.so.6
	libxcb.so.1 => /usr/lib/libxcb.so.1
	libresolv.so.2 => /usr/lib/libresolv.so.2
	libc.so.6 => /usr/lib/libc.so.6
	libGLdispatch.so.0 => /usr/lib/libGLdispatch.so.0
	libffi.so.8 => /usr/lib/libffi.so.8
	/lib64/ld-linux-x86-64.so.2
	libxcb-xkb.so.1, libXrender.so.1, libXau.so.6, libXdmcp.so.6
```

GTK, GLib and WebKit do not appear. Confirmed by `ldd` and by
`/proc/PID/maps`.

### Idle memory (measured)

Window open, 8 s idle, `/proc/PID/smaps_rollup`. Median of 3 runs. USS is
Private_Clean + Private_Dirty. Idle CPU was 0 ticks over 5 s in every case.

| Case | RSS | PSS | USS |
| --- | --- | --- | --- |
| Wayland, default (all EGL vendors visible) | 203.9 MB | 68.6 MB | 42.1 MB |
| X11 via unset `WAYLAND_DISPLAY` | 201.9 MB | 66.0 MB | 39.3 MB |
| X11 via `-tags nowayland` | 201.5 MB | 65.6 MB | 39.0 MB |
| Wayland, Mesa EGL only (Intel) | 105.5 MB | 41.0 MB | 35.0 MB |
| X11, Mesa EGL only (Intel) | 103.0 MB | 38.2 MB | 32.0 MB |
| Wayland, software (Mesa llvmpipe) | 138.1 MB | 79.6 MB | 72.4 MB |
| X11, software (Mesa llvmpipe) | 109.5 MB | 52.3 MB | 47.0 MB |
| NVIDIA EGL only (Wayland and X11) | fails: `eglGetDisplay failed: 0x3000` | | |

"Mesa EGL only" uses `__EGL_VENDOR_LIBRARY_FILENAMES=/usr/share/glvnd/egl_vendor.d/50_mesa.json`.
Software adds `LIBGL_ALWAYS_SOFTWARE=1`.

Comparison with Wails (345 MB PSS, from the earlier baseline, not re-measured
here): Gio default is about 5x lower in PSS (68.6 vs 345). Mesa-only is about
8x lower (41 vs 345).

Not measured:

- Vulkan backend. `vulkan-headers` is missing, so a Vulkan-enabled binary
  cannot be built here. Vulkan runs on Wayland only, and only if EGL fails.
- CPU while resizing. Idle CPU is 0, resize was not driven.
- Any real UI. This is an empty window; real screens will add Go heap,
  glyph atlas and font memory.

### GPU driver share (measured, from `/proc/PID/smaps`, one run each)

Mappings grouped by file name. "Mesa/GL stack" is libgallium, libLLVM,
libEGL, libGLdispatch, libGLESv2, libdrm, libgbm, SPIRV-Tools and their
helper libs. "Anon" is Go heap plus driver heap; they cannot be separated
from smaps.

| Group | Wayland default PSS | Wayland Mesa-only PSS | Wayland software PSS |
| --- | --- | --- | --- |
| NVIDIA libs | 25.6 MB | 0 | 0 |
| Mesa/GL stack libs | 14.8 MB | 14.8 MB | 40.0 MB |
| Anonymous (Go + driver heap) | 16.6 MB | 12.1 MB | 31.8 MB |
| Go binary | 6.7 MB | 6.7 MB | 6.7 MB |
| Other (libc, X, wayland, misc) | 7.3 MB | 9.3 MB | 9.4 MB |
| shm | 0.3 MB | 0.3 MB | 2.3 MB |

Findings:

- About 40 MB of the 68.6 MB default PSS is GPU driver libraries (25.6 NVIDIA
  + 14.8 Mesa). That is roughly 60%.
- GLVND loads every installed EGL vendor, so NVIDIA libs get mapped even
  though they are not the ones that render. This hybrid-GPU machine pays about
  25 MB for that. A machine with one vendor will not.
- No `/dev/dri` or `/dev/nvidia*` mappings were present.
- Software rendering is not cheaper. llvmpipe pulls in LLVM and uses more heap
  (+39 MB PSS vs Mesa hardware on Wayland).

## Open items for later phases

- Decided: `-tags novulkan` everywhere (see Building).
- Consider setting `__EGL_VENDOR_LIBRARY_FILENAMES` at start to cut about
  25 MB on hybrid machines. Needs care: it must be set before the first EGL
  call and can break NVIDIA-only systems.
- Measure again against a real account with a full inbox (done here only
  with demo data, see below).

## Comparison (phase 6, measured 2026-12-19)

Idle, Wayland unless noted, summed over the whole process tree (Wails runs 8
processes: app, WebKitWebProcess, WebKitNetworkProcess, bwrap sandboxes,
xdg-dbus-proxy). USS is the headline: memory only this app uses. Real account
= one Proton Bridge account on localhost. Stripped binaries, `-tags novulkan`.
Medians of 2-3 runs.

| App | USS | PSS | RSS |
|---|---|---|---|
| Wails app, real account, inbox loaded | 254 MB | 338 MB | 752 MB |
| Blank Wails window (floor, empty page) | 211 MB | 294 MB | 702 MB |
| Native app, real account, inbox loaded | 72 MB | 98 MB | 233 MB |
| Native app, real account, after opening 5 messages (X11) | 116-158 MB | 142-185 MB | 278-320 MB |
| Native app, demo data | 72 MB | 99 MB | 234 MB |
| Blank Gio window | 43 MB | 69 MB | 204 MB |

- Inbox loaded: native uses about 3.5x less USS than Wails, and less than a
  third of the Wails floor before any app code runs.
- The jump after opening messages is Go heap (`[anon: Go: heap]`), not GPU
  memory, and it was still held after 40 s idle. Likely text shaping and
  `widget.Selectable` caches for the bodies. Not profiled yet: next step is
  pprof heap profiles and dropping caches of closed messages.
- About 26 MB of every native number on this hybrid laptop is NVIDIA EGL
  libraries that do not render; see docs/native-memory.md (Intel/AMD-only
  machines never load them).
- The 5-open run drove the window with `xdotool key --window` on X11 (j and
  Enter only). Numbers only; no window contents were captured.

## Full app (phase 3, demo mode)

`thundergopher -demo`: all screens, embedded DM Mono, 3 fake accounts
and 40 fake mails loaded, inbox shown. Stripped binary 13.5 MB
(`-tags novulkan`). Idle 8 s on Wayland, 3 runs each, measured.

| Case | RSS | PSS | USS |
|---|---|---|---|
| Wayland, default GLVND | 230 MB | 95 MB | 69 MB |
| Wayland, Mesa only | 132 MB | 64 MB | 58 MB |

- Against the 345 MB PSS Wails app: about 3.6x lighter by default, about
  5.4x with Mesa only.
- Compared with the blank window, the real UI adds about 27 MB PSS (fonts,
  shaper caches, ops, demo data).
- Not measured: a real account, many opened messages, long scrolling, resize
  CPU. Real mail adds summaries and bodies to the Go heap; expect a few MB.

## Verdict (phase 3, superseded by the comparison above)

- Memory: clearly lighter, by a large margin, and idle CPU is zero.
- Look: the headless renders match the system24 layout (labels on the
  borders, row states, status line). Gaps: no letter-spacing in Gio, small
  caps are synthesized, a few glyphs (`▾` `›`) come from a fallback font.
- Missing before it can replace Wails: HTML rendering (litehtml spike); `b` opens HTML in a browser meanwhile.
  Compose and the full keymap landed in phases 4-5.
- Needs a hands-on check in a real window: key routing, mouse, picker,
  text selection, HiDPI, theme live reload.
