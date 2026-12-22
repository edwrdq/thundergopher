# HTML view

`H` switches the open message between plain text and an HTML view drawn inside
the app. Plain text is the default, and `b` still opens the browser page. In the
web app nothing changes.

Two switches in the settings, and in the setup wizard, both off by default:

- **open HTML mail in the HTML view** opens every message that has HTML there.
  `H` still switches the open message.
- **load pictures from the internet** fetches the pictures a message only links
  to. See "Pictures from the internet".

They take effect with the next message, and are `html_view` and `remote_pictures`
in `~/.config/thundergopher/native.json`.

Code: `native/htmlmail` (the renderer), `native/screens/reader_html.go` (the
view in the reader), `native/screens/remote_pictures.go` and
`native/remoteimage` (pictures from the internet). No browser engine, no cgo, no new module: it uses
`golang.org/x/net/html` and `golang.org/x/image`, which were already in
`go.mod`.

## What it never does

- It makes no network request unless pictures from the internet are switched on.
  `native/htmlmail` imports nothing that can reach the network, a file or another
  program; `TestHTMLMailImports` holds the list.
- It never sees the message as received. Its input is the output of
  `cleanPage`, the sanitizer of the browser page (`docs/native.md`), unchanged.
- It opens nothing by itself. A click on a link shows the same confirm bar as in
  plain text, for `http`, `https` and `mailto` only.

## How it works

1. `NewPage` takes the sanitized HTML. Pictures in `data:` addresses are cut out
   and kept as they are; the rest is at most 1 MB.
2. `Page.Layout` parses it, builds a tree of boxes with their styles, places
   them for one width and writes a flat list of rectangles and pieces of text.
   The tree is dropped. A new width, scale or font does this again.
3. `Doc.Paint` draws what is on screen. Text is shaped only then, with the app's
   own shaper and fallback fonts.

Measuring text for the layout does not keep glyphs: the width of a character is
looked up once per font weight. Scripts whose letters join are measured by word.

Supported: blocks, inline text, `inline-block` buttons, headings, lists, `hr`,
`pre`, quotes, borders in every notation the sanitizer allows, rounded corners,
right-to-left text and tables with px, % and automatic column widths, `colspan`,
`rowspan`, `cellpadding`, `cellspacing`, `align`, `valign`, `bgcolor`,
collapsed borders and nesting.

A page that cannot get narrow enough is drawn smaller, down to half size, and
is cut at the right edge beyond that.

Pictures: png, jpeg, gif (first frame) and webp in `data:` addresses. The size
is read before anything is decoded: over 8 megapixels or 8192 px on a side is
refused. A picture is decoded in the background when it comes near the screen,
at the size it is shown, one at a time. All decoded pictures together stay under
16 MB and one takes at most 6 MB. A blocked or refused picture is a box with its
alt text; tracking pixels are not shown.

HTML that is over 1 MB or nested more than 512 deep (the limit of the parser) is
refused: the plain text stays and the status line says why.

## Pictures from the internet

Off by default, because loading a picture tells the sender that the message was
opened, when, and from which IP address. Newsletters count on it. When it is on,
the notice above the page says so.

What limits it:

- Only the HTML view fetches, only for the open message, and never in the junk
  folder. In search results and in the list of all accounts, which show the
  inbox, it works as in the inbox.
- Only pictures the page shows are asked for: not hidden ones, and not those the
  message itself makes at most a few pixels wide or high, which is what tracking
  pixels are. A picture that is shown can still track.
- Only `https` on port 443; `http` addresses are asked for with `https`. A server
  without it shows the alt text.
- Only public addresses, checked when the connection is made and again for every
  redirect, so a message cannot reach the router or a program on this computer.
- No cookies, no referrer, no language, and `Mozilla/5.0` as the only name.
- At most 5 MB and 20 seconds a picture, 100 pictures and 20 MB a message, four at
  a time. Closing the message stops them.
- Nothing is written to disk. Opening the message again asks again.
- The system's proxy settings are **not** used, as the check of addresses could not
  see past a proxy. If all your traffic has to go through one, leave this off.

The sanitizer is unchanged and lets no remote address through. Before it runs,
each remote address is replaced by a `data:` address with a random name, and the
page is told which picture that name stands for. The page for the browser (`b`)
never gets remote pictures.

In `-demo` mode nothing is fetched either: a picture for the newsletter is drawn
by the program, to show what the switch does.

## Keys

| Key | Action |
| --- | --- |
| `H` | plain text or HTML |
| arrows, PageUp, PageDown, Space, Shift+Space, Home, End | scroll |
| `C-d`, `C-u` | half a page |

## Limits

- No text selection and no copying in the HTML view. Use plain text for that.
- All text is DM Mono: `font-family` is ignored. Mail made for a narrower font
  wraps earlier than its sender meant.
- Italics are slanted, not a real italic face.
- The sanitizer drops style sheets, `float`, `position`, flex and background
  images, so a message that needs them looks plainer than in a browser.
- `cid:` pictures (attached to the message) show their alt text. **Follow-up.**
- Dashed and dotted borders are drawn solid.
- A word that is wider than its line is broken; a browser lets it stick out.
- Right-to-left and left-to-right text are ordered within a piece of one style,
  not across styles.
- Remote background images, `srcset` and SVG pictures are not loaded.

## Compared with Chromium

Nine messages were drawn by both at 640 px, from the same sanitized HTML and
with the same font, and the pictures compared by eye: the demo newsletter, a
page with every supported feature, the two fixtures in
`native/screens/testdata/htmlview`, and five open source mail templates (two
Mailgun, Lee Munroe's, two Cerberus). Line breaks, column widths, buttons and
borders are the same. What differs:

- Blocked pictures: a box of the picture's size with its alt text, where
  Chromium draws a broken picture icon as wide as the text. This moves what is
  below: about 20 px over the 2100 px of a Cerberus mail with nine pictures.
- Dark text on white looks lighter and white on dark bolder. Gio blends in
  linear light, with either renderer; the letters have the same shape.
- Text may sit 1 px higher or lower.
- `border="1"` tables have one grey, not Chromium's two.
- Table headings and `h1` are DM Mono Medium, the heaviest face the app has;
  Chromium makes them bolder.
- Superscripts are a little smaller and do not push the line down.

## Memory and time

Measured as in `docs/cpu-renderer.md`, on the same day, three runs per row, six
for `inbox`. Every message is a generated 20 KB newsletter with tables, links,
some emoji and Chinese and one 300x300 picture, opened in the HTML view. MB;
**total** is private memory, GPU buffers and wl_shm.

| window | state | renderer | private | USS | PSS | GPU buffers | wl_shm | **total** | CPU ms | GPU ms | frame median ms | frame p95 ms |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1280x800 | `inbox` | gpu | 47.5 (44.6-47.7) | 116.9 (114.0-117.1) | 120.1 (117.2-120.4) | 30.3 | 0.0 | **77.8** (74.9-78.0) | 98 (97-108) | 10 (7-11) | 1.76 (1.62-2.67) | 47.32 (37.95-53.96) |
| 1280x800 | `inbox` | cpu | 22.8 (20.6-24.9) | 37.6 (35.5-39.8) | 41.6 (39.4-43.7) | 0.0 | 8.2 | **31.0** (28.8-33.1) | 64 (62-69) | 0 | 1.51 (1.43-2.65) | 6.41 (6.33-6.93) |
| 1280x800 | `after5` | gpu | 103.0 (100.4-106.0) | 176.6 (174.0-179.5) | 180.0 (177.4-182.9) | 42.9 (42.8-42.9) | 0.0 | **145.9** (143.4-148.8) | 296 (283-318) | 121 (115-125) | 1.34 (1.10-1.40) | 19.60 (19.19-20.58) |
| 1280x800 | `after5` | cpu | 62.9 (62.4-65.4) | 82.0 (81.5-84.5) | 86.1 (85.6-88.6) | 0.0 | 8.2 | **71.1** (70.6-73.6) | 330 (325-330) | 0 | 1.12 (1.03-1.41) | 18.56 (18.21-18.59) |
| 1280x800 | `after5_idle40` | gpu | 79.0 (75.9-80.1) | 152.5 (149.3-153.7) | 155.9 (152.7-157.1) | 42.8 (42.7-42.9) | 0.0 | **121.8** (118.9-122.8) | 21 (20-22) | 0 |  |  |
| 1280x800 | `after5_idle40` | cpu | 48.4 (45.9-48.5) | 67.4 (65.1-67.6) | 71.5 (69.1-71.7) | 0.0 | 8.2 | **56.6** (54.1-56.7) | 18 (15-18) | 0 |  |  |
| 1280x800 | `scroll_list` | gpu | 49.7 (47.8-50.2) | 119.1 (117.1-119.5) | 122.3 (120.3-122.7) | 28.9 (28.9-29.1) | 0.0 | **78.5** (76.7-79.3) | 601 (599-653) | 929 (856-971) | 0.85 (0.85-0.92) | 1.14 (1.03-1.30) |
| 1280x800 | `scroll_list` | cpu | 27.1 (25.1-27.2) | 42.0 (39.9-42.0) | 46.0 (43.9-46.0) | 0.0 | 8.2 | **35.3** (33.3-35.4) | 430 (430-498) | 0 | 0.59 (0.58-0.81) | 0.98 (0.96-1.30) |
| 1280x800 | `scroll_message` | gpu | 79.4 (79.1-83.1) | 152.8 (152.7-156.6) | 156.2 (156.1-159.9) | 42.8 (42.5-42.8) | 0.0 | **122.2** (121.6-125.9) | 885 (849-991) | 1724 (1692-1965) | 1.11 (1.10-1.40) | 1.54 (1.53-1.84) |
| 1280x800 | `scroll_message` | cpu | 51.6 (51.2-53.0) | 70.6 (70.2-72.0) | 74.7 (74.3-76.1) | 0.0 | 8.2 | **59.8** (59.4-61.2) | 1216 (1214-1216) | 0 | 1.66 (1.65-1.67) | 4.47 (4.44-4.55) |
| full | `inbox` | gpu | 47.9 (45.4-49.9) | 117.2 (114.7-119.3) | 120.5 (117.9-122.5) | 36.4 (36.3-36.6) | 0.0 | **84.3** (81.7-86.5) | 104 (102-108) | 12 (5-15) | 2.13 (1.51-2.47) | 41.68 (37.63-54.80) |
| full | `inbox` | cpu | 22.8 (22.7-24.7) | 37.7 (37.6-39.6) | 45.4 (45.3-47.3) | 0.0 | 15.8 | **38.6** (38.5-40.5) | 67 (64-70) | 0 | 1.75 (1.57-2.22) | 7.90 (7.82-8.43) |
| full | `after5` | gpu | 130.9 (129.8-131.1) | 204.3 (203.4-204.6) | 207.7 (206.8-208.0) | 65.4 (65.2-65.5) | 0.0 | **196.1** (195.2-196.7) | 383 (383-399) | 194 (188-227) | 1.36 (1.36-1.43) | 20.87 (20.81-22.38) |
| full | `after5` | cpu | 82.6 (78.8-84.8) | 101.6 (97.8-103.8) | 109.5 (105.7-111.7) | 0.0 | 15.8 | **98.4** (94.6-100.6) | 430 (420-447) | 0 | 1.76 (1.39-1.76) | 27.59 (26.51-28.41) |
| full | `after5_idle40` | gpu | 97.7 (96.4-98.4) | 171.1 (170.0-171.8) | 174.5 (173.4-175.1) | 65.4 (0.0-65.5) | 0.0 | **161.8** (97.7-163.9) | 21 | 0 |  |  |
| full | `after5_idle40` | cpu | 60.6 (58.6-61.5) | 79.7 (77.7-80.6) | 87.6 (85.6-88.5) | 0.0 | 15.8 | **76.4** (74.4-77.4) | 19 (19-21) | 0 |  |  |
| full | `scroll_list` | gpu | 49.4 (47.9-50.1) | 118.8 (117.2-119.4) | 122.0 (120.4-122.7) | 37.1 | 0.0 | **86.5** (85.0-87.2) | 598 (595-610) | 1264 (1173-1284) | 0.88 (0.87-0.90) | 1.04 (1.00-1.25) |
| full | `scroll_list` | cpu | 27.1 (25.1-27.2) | 41.9 (40.0-42.1) | 49.7 (47.8-49.8) | 0.0 | 15.8 | **42.9** (40.9-43.0) | 443 (436-466) | 0 | 0.63 (0.62-0.65) | 1.20 (1.17-1.23) |
| full | `scroll_message` | gpu | 98.8 (95.3-100.3) | 172.2 (168.8-173.8) | 175.6 (172.2-177.2) | 46.0 (45.7-46.0) | 0.0 | **144.4** (141.2-146.2) | 1002 (991-1008) | 2290 (1914-2668) | 1.28 (1.27-1.28) | 1.60 (1.56-1.65) |
| full | `scroll_message` | cpu | 60.0 (58.2-61.4) | 79.0 (77.3-80.4) | 86.8 (85.3-88.4) | 0.0 | 15.8 | **75.8** (74.1-77.2) | 1528 (1500-1683) | 0 | 2.19 (2.14-2.69) | 5.07 (4.90-5.38) |

The same messages shown as plain text:

| window | state | renderer | private | USS | PSS | GPU buffers | wl_shm | **total** | CPU ms | GPU ms | frame median ms | frame p95 ms |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1280x800 | `inbox` | gpu | 45.6 (44.3-45.7) | 114.9 (113.6-114.9) | 118.1 (116.8-118.2) | 30.3 (30.3-36.3) | 0.0 | **75.9** (74.6-82.0) | 103 (100-104) | 9 (5-11) | 1.74 (1.63-2.50) | 46.69 (39.31-49.86) |
| 1280x800 | `inbox` | cpu | 19.3 (19.2-22.7) | 34.2 (34.1-37.6) | 38.2 (38.0-41.6) | 0.0 | 8.2 | **27.6** (27.4-30.9) | 66 (61-67) | 0 | 1.49 (1.36-2.16) | 6.73 (6.25-7.05) |
| 1280x800 | `after5` | gpu | 92.7 (90.3-97.1) | 165.1 (161.6-170.6) | 168.9 (165.9-174.0) | 47.6 (38.1-49.6) | 0.0 | **139.8** (130.8-144.6) | 266 (262-271) | 62 (41-75) | 1.37 (1.21-1.50) | 23.88 (21.96-24.68) |
| 1280x800 | `after5` | cpu | 52.0 (51.7-57.3) | 71.2 (70.9-75.4) | 75.2 (74.9-79.9) | 0.0 | 8.2 | **60.2** (59.9-65.5) | 265 (260-265) | 0 | 1.25 (1.04-1.26) | 20.30 (20.17-22.00) |
| 1280x800 | `after5_idle40` | gpu | 72.7 (72.6-73.0) | 145.4 (145.1-146.0) | 149.3 (148.8-149.4) | 38.1 (38.1-47.6) | 0.0 | **111.1** (110.7-120.2) | 19 (19-20) | 0 |  |  |
| 1280x800 | `after5_idle40` | cpu | 39.4 (39.3-42.8) | 58.6 (57.4-60.9) | 62.7 (61.9-65.4) | 0.0 | 8.2 | **47.6** (47.5-51.0) | 16 (14-16) | 0 |  |  |

So after five such messages and 40 idle seconds the HTML view has 6 MB (GPU) to
9 MB (CPU) more private memory than plain text, part of it garbage that Go has
not returned yet. Plain text was not measured at full screen. A good part of what both tables have over a demo message is the
emoji and Chinese fallback fonts.

In a test (`go test -tags novulkan ./native/htmlmail -run Heap -v`) the Go heap
grows by 0.2 MB when a 40 KB message is laid out and by 0.4 MB for 200 KB. After
closing, what stays is glyph outlines in the app's shared shaper (up to 0.7 MB
here), which plain text fills as well.

Laying out takes 0.2 ms for the demo newsletter and 6 ms for 200 KB
(`-bench .`); painting a screen of text that is already shaped, 0.04 ms.

## Tests

```
go test -tags novulkan ./native/htmlmail
go test -tags novulkan ./native/htmlmail -run Golden -update    # after a wanted change
go test -tags novulkan ./native/htmlmail -run xxx -bench .
go test -tags novulkan ./native/htmlmail -run xxx -fuzz FuzzLayout -fuzztime 60s -fuzzminimizetime 10x
go test -tags novulkan ./native/screens -run HTMLView
```

Without `-fuzzminimizetime` the Go fuzzer spends most of a short run shrinking
inputs instead of trying new ones.

The view as a picture, without a window:

```
go run -tags novulkan ./cmd/thundergopher -demo -png view.png -screen message-html-view   # or message-html-pictures
```
