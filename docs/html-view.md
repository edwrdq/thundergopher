# HTML view

`H` switches the open message between plain text and an HTML view drawn inside
the app. Plain text is the default, and `b` still opens the browser page. In the
web app nothing changes.

Two switches in the settings, and in the setup wizard, both off by default:

- **open HTML mail in the HTML view** opens every message that has HTML there.
  `H` still switches the open message.
- **load pictures from the internet** fetches the pictures a message only links
  to. See "Pictures from the internet".

Switched on they take effect with the next message, and are `html_view` and `remote_pictures`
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

- Only the HTML view fetches, only for the open message, and never in a junk
  folder: one the server marks as junk or spam, or whose name, or that of a
  folder it is in, says so. While it is not known which folders those are (the
  list is missing, being loaded again or failed to load), nothing is fetched. That
  is always so in the list of all accounts, which has no folder list. Open the
  message from its own account to see its pictures.
- Pictures the message hides are not asked for: `display:none`,
  `visibility:hidden`, `opacity:0`, the `hidden` attribute, or a width or height
  (also `max-width` and `max-height`) of at most 3 pixels or less than 1%, on the
  picture or on an element around it (`native/screens/remote_hidden.go`).
- **Not every tracking pixel can be told apart.** One that gives no size, or is
  hidden by a style sheet or in another way, looks like any other picture until
  it was loaded, and then the sender knows. A picture that is shown can track as
  well.
- Only `https` on port 443; `http` addresses are asked for with `https`. A server
  without it shows the alt text.
- Only public addresses, checked when the connection is made and again for every
  redirect, so a message cannot reach the router or a program on this computer.
- No cookies, no referrer, no language, and `Mozilla/5.0` as the only name.
- At most 5 MB and 20 seconds a picture, 100 pictures and 20 MB a message, four at
  a time. The 20 MB count every byte read from the network, also for what is
  thrown away: pictures that are too big, error pages, redirects. Once they are
  used up nothing more is asked for.
- Closing the message stops them, and so does switching the setting off: requests
  on their way are cancelled and no new ones begin. Pictures already shown stay
  until the message is closed.
- How much memory a picture takes to decode is worked out from its header first,
  as for pictures in the message: see "Limits".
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
- A picture, in the message or fetched, is not shown if it has more than 8 million
  pixels or would take more than 32 MB to decode (`native/htmlmail/decode.go`).
  That leaves out PNG with 16 bits a channel and progressive JPEG from about 4
  million pixels. One whose data is too short for its size is left out as well.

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

Measured as in `docs/cpu-renderer.md`, three runs per row, six for `inbox`.
Every message is a generated 20 KB newsletter with tables, links, some emoji and
Chinese and one 300x300 picture, opened in the HTML view. MB; **total** is private
memory, GPU buffers and wl_shm. `after20` is 20 messages opened, `back_idle40` 40 s
after the last was closed.

| window | state | renderer | private | USS | PSS | GPU buffers | wl_shm | **total** | CPU ms | GPU ms | frame median ms | frame p95 ms |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1280x800 | `inbox` | gpu | 49.8 (49.6-63.3) | 119.9 (117.8-121.8) | 123.2 (121.7-125.2) | 30.3 (30.3-36.3) | 0.0 | **81.0** (79.9-93.7) | 106 (102-135) | 17 (17-18) | 1.73 (1.68-13.04) | 41.44 (37.95-195.57) |
| 1280x800 | `inbox` | cpu | 24.9 (24.8-26.8) | 39.3 (39.0-41.3) | 43.3 (43.0-45.2) | 0.0 | 8.2 | **33.1** (33.0-35.0) | 65 (64-68) | 0 | 1.04 (0.80-1.28) | 6.92 (6.55-7.46) |
| 1280x800 | `after5` | gpu | 97.7 (95.6-115.1) | 168.9 (167.0-175.1) | 172.3 (170.5-179.1) | 47.1 (43.1-47.1) | 0.0 | **142.7** (140.7-162.2) | 319 (296-320) | 156 (128-157) | 1.12 (1.10-1.21) | 17.58 (15.62-18.83) |
| 1280x800 | `after5` | cpu | 59.5 (56.2-59.8) | 75.0 (71.8-79.8) | 79.1 (75.9-84.0) | 0.0 | 8.2 | **67.7** (64.4-68.0) | 320 (315-329) | 0 | 0.76 (0.70-0.78) | 16.31 (15.07-17.01) |
| 1280x800 | `after5_idle40` | gpu | 67.3 (66.2-75.2) | 137.7 (137.6-142.5) | 141.2 (141.0-146.5) | 43.1 (42.7-47.1) | 0.0 | **113.3** (110.3-117.9) | 20 | 0 |  |  |
| 1280x800 | `after5_idle40` | cpu | 41.1 (36.6-41.2) | 56.8 (52.3-61.1) | 60.9 (56.4-65.2) | 0.0 | 8.2 | **49.3** (44.8-49.4) | 17 (16-17) | 0 |  |  |
| 1280x800 | `after20` | gpu | 97.8 (95.5-98.3) | 169.6 (166.1-171.4) | 173.0 (169.6-175.4) | 44.5 (44.3-44.6) | 0.0 | **142.3** (139.8-142.9) | 564 (553-573) | 478 (462-482) | 1.17 (1.10-1.24) | 13.26 (12.84-13.37) |
| 1280x800 | `after20` | cpu | 60.4 (56.4-61.5) | 77.1 (72.1-80.5) | 81.2 (76.2-84.6) | 0.0 | 8.2 | **68.6** (64.7-69.7) | 635 (634-651) | 0 | 0.79 (0.78-0.91) | 16.12 (16.04-16.18) |
| 1280x800 | `back_idle40` | gpu | 73.2 (73.2-73.3) | 144.5 (143.9-146.9) | 148.0 (147.4-150.8) | 44.6 (44.3-44.6) | 0.0 | **117.7** (117.6-117.8) | 14 (12-14) | 0 |  |  |
| 1280x800 | `back_idle40` | cpu | 42.0 (39.8-43.5) | 59.1 (55.4-62.1) | 63.1 (59.5-66.2) | 0.0 | 8.2 | **50.2** (48.0-51.7) | 9 (9-11) | 0 |  |  |
| 1280x800 | `scroll_list` | gpu | 52.1 (49.0-52.1) | 122.4 (119.1-122.7) | 125.8 (122.4-125.9) | 28.9 (28.9-29.1) | 0.0 | **81.0** (77.8-81.2) | 629 (602-715) | 1145 (1077-1151) | 0.87 (0.85-1.19) | 1.24 (1.09-1.32) |
| 1280x800 | `scroll_list` | cpu | 28.7 (27.7-29.3) | 43.3 (42.0-43.7) | 47.2 (46.0-47.7) | 0.0 | 8.2 | **36.9** (35.9-37.5) | 389 (386-456) | 0 | 0.49 (0.49-0.66) | 0.86 (0.83-1.12) |
| 1280x800 | `scroll_message` | gpu | 82.3 (79.8-83.3) | 153.8 (151.1-159.3) | 157.3 (154.5-162.7) | 43.1 (42.8-44.8) | 0.0 | **125.2** (122.9-128.1) | 932 (911-1049) | 2146 (2112-2269) | 1.20 (1.09-1.42) | 1.79 (1.54-2.01) |
| 1280x800 | `scroll_message` | cpu | 53.4 (52.9-54.8) | 70.5 (68.4-73.4) | 74.5 (72.4-77.4) | 0.0 | 8.2 | **61.7** (61.1-63.0) | 967 (925-1008) | 0 | 1.35 (1.32-1.45) | 1.90 (1.79-2.10) |
| full | `inbox` | gpu | 51.7 (49.9-54.0) | 121.8 (119.5-124.4) | 125.1 (123.1-127.8) | 36.5 (36.3-46.6) | 0.0 | **88.1** (86.4-100.5) | 106 (104-109) | 22 (22-23) | 1.65 (1.48-1.98) | 39.36 (38.04-57.19) |
| full | `inbox` | cpu | 25.0 (19.1-26.9) | 39.5 (33.2-41.3) | 47.2 (41.0-49.0) | 0.0 | 15.8 | **40.8** (34.9-42.8) | 69 (67-75) | 0 | 1.21 (0.87-1.38) | 8.02 (7.46-8.69) |
| full | `after5` | gpu | 115.3 (114.6-116.2) | 187.5 (186.6-190.6) | 191.0 (190.1-194.0) | 61.9 (61.6-66.4) | 0.0 | **176.9** (176.5-182.6) | 384 (382-414) | 215 (170-227) | 1.24 (1.19-1.37) | 20.97 (19.68-23.50) |
| full | `after5` | cpu | 59.8 (59.5-60.0) | 75.3 (75.0-75.7) | 83.3 (82.9-83.7) | 0.0 | 15.8 | **75.6** (75.3-75.9) | 427 (427-439) | 0 | 1.02 (1.01-1.08) | 27.28 (26.12-28.02) |
| full | `after5_idle40` | gpu | 78.6 (76.9-82.8) | 149.3 (148.3-154.0) | 152.7 (151.8-157.4) | 0.0 (0.0-66.4) | 0.0 | **78.6** (76.9-149.2) | 21 (21-23) | 0 |  |  |
| full | `after5_idle40` | cpu | 38.4 (38.2-39.5) | 54.0 (53.7-55.1) | 61.9 (61.7-63.0) | 0.0 | 15.8 | **54.2** (54.0-55.4) | 16 (15-17) | 0 |  |  |
| full | `scroll_list` | gpu | 53.2 (50.4-53.3) | 123.5 (120.0-123.7) | 126.8 (123.6-127.0) | 37.1 (36.9-37.1) | 0.0 | **90.2** (87.5-90.4) | 596 (589-654) | 1490 (899-1502) | 0.88 (0.87-0.93) | 1.09 (0.96-1.36) |
| full | `scroll_list` | cpu | 29.2 (23.7-29.3) | 43.7 (37.9-43.8) | 51.4 (45.7-51.5) | 0.0 | 15.8 | **45.0** (39.5-45.2) | 419 (378-419) | 0 | 0.55 (0.51-0.63) | 1.11 (1.03-1.11) |
| full | `scroll_message` | gpu | 104.0 (102.1-106.2) | 175.5 (173.2-176.9) | 179.0 (176.7-180.6) | 43.9 (43.1-43.9) | 0.0 | **148.0** (146.0-149.2) | 1048 (1015-1054) | 2356 (1818-2460) | 1.26 (1.17-1.33) | 1.79 (1.62-1.83) |
| full | `scroll_message` | cpu | 55.8 (51.7-58.7) | 71.5 (66.8-74.4) | 79.4 (74.8-82.2) | 0.0 | 15.8 | **71.6** (67.5-74.5) | 1178 (1124-1259) | 0 | 1.69 (1.65-1.96) | 2.37 (2.17-2.73) |

The same messages shown as plain text:

| window | state | renderer | private | USS | PSS | GPU buffers | wl_shm | **total** | CPU ms | GPU ms | frame median ms | frame p95 ms |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1280x800 | `inbox` | gpu | 49.2 (47.2-50.3) | 116.3 (113.8-118.8) | 119.6 (117.0-120.6) | 30.3 | 0.0 | **79.5** (77.5-80.6) | 112 (104-128) | 13 (10-15) | 1.89 (1.61-5.28) | 58.31 (43.12-187.60) |
| 1280x800 | `inbox` | cpu | 24.9 (22.8-26.8) | 38.6 (36.8-40.7) | 42.6 (40.8-44.6) | 0.0 | 8.2 | **33.1** (31.1-35.0) | 68 (64-70) | 0 | 1.18 (0.83-1.27) | 7.28 (6.53-9.03) |
| 1280x800 | `after5` | gpu | 99.8 (97.3-101.2) | 168.0 (167.7-168.4) | 171.8 (170.4-172.4) | 43.5 (42.7-47.6) | 0.0 | **143.9** (143.3-144.9) | 293 (281-295) | 73 (61-76) | 1.42 (1.16-1.44) | 24.39 (23.72-26.35) |
| 1280x800 | `after5` | cpu | 50.1 (49.3-51.1) | 65.9 (64.0-70.1) | 70.7 (68.8-74.2) | 0.0 | 8.2 | **58.3** (57.5-59.3) | 281 (276-289) | 0 | 0.82 (0.78-1.08) | 20.59 (19.76-23.45) |
| 1280x800 | `after5_idle40` | gpu | 70.2 (69.3-72.4) | 136.2 (134.6-143.3) | 140.6 (138.6-145.4) | 11.4 (0.0-43.5) | 0.0 | **81.6** (69.3-115.9) | 22 | 0 |  |  |
| 1280x800 | `after5_idle40` | cpu | 35.0 (33.7-36.2) | 49.7 (48.4-55.3) | 54.8 (53.3-59.3) | 0.0 | 8.2 | **43.2** (41.9-44.4) | 16 (16-19) | 0 |  |  |
| 1280x800 | `scroll_list` | gpu | 53.2 (49.9-53.3) | 120.1 (115.8-121.8) | 123.3 (119.5-124.4) | 28.8 (28.8-28.9) | 0.0 | **82.0** (78.8-82.2) | 618 (610-626) | 874 (598-924) | 0.87 (0.87-0.89) | 1.11 (1.07-1.26) |
| 1280x800 | `scroll_list` | cpu | 29.3 (29.2-29.6) | 43.3 (43.2-43.5) | 47.3 (47.2-47.5) | 0.0 | 8.2 | **37.5** (37.4-37.8) | 396 (390-396) | 0 | 0.50 (0.50-0.51) | 0.88 (0.88-0.91) |
| 1280x800 | `scroll_message` | gpu | 100.5 (100.3-102.2) | 168.0 (167.0-173.3) | 172.0 (171.5-177.1) | 41.0 (40.8-41.1) | 0.0 | **141.6** (141.3-143.1) | 939 (937-994) | 1503 (1205-1629) | 1.10 (1.10-1.17) | 1.81 (1.68-1.91) |
| 1280x800 | `scroll_message` | cpu | 53.8 (52.9-54.9) | 68.5 (67.6-73.5) | 73.2 (72.4-77.6) | 0.0 | 8.2 | **62.0** (61.1-63.2) | 990 (982-1016) | 0 | 1.39 (1.36-1.42) | 1.96 (1.87-2.15) |
| full | `inbox` | gpu | 50.0 (46.6-51.9) | 116.1 (113.9-118.3) | 119.5 (116.9-121.5) | 36.3 (36.3-36.5) | 0.0 | **86.3** (82.9-88.2) | 112 (105-120) | 18 (14-20) | 1.72 (1.52-2.03) | 58.49 (38.90-97.96) |
| full | `inbox` | cpu | 24.1 (22.9-26.8) | 37.9 (36.8-40.8) | 45.7 (44.5-48.5) | 0.0 | 15.8 | **40.0** (38.7-42.7) | 74 (68-78) | 0 | 1.27 (0.94-1.57) | 9.09 (8.00-10.56) |
| full | `after5` | gpu | 114.8 (113.0-116.0) | 181.3 (180.4-188.0) | 185.8 (184.4-191.1) | 65.5 (61.5-66.3) | 0.0 | **179.4** (176.4-181.5) | 331 (321-338) | 124 (120-128) | 1.57 (1.50-1.61) | 38.67 (38.55-39.43) |
| full | `after5` | cpu | 59.4 (51.8-60.5) | 73.9 (67.7-75.3) | 82.6 (76.2-83.9) | 0.0 | 15.8 | **75.2** (67.7-76.3) | 341 (340-348) | 0 | 1.05 (0.81-1.15) | 28.07 (27.20-28.22) |
| full | `after5_idle40` | gpu | 78.3 (77.6-79.0) | 144.9 (144.7-147.9) | 149.3 (148.9-151.0) | 61.5 (61.1-61.5) | 0.0 | **139.8** (138.8-140.5) | 22 (20-22) | 0 |  |  |
| full | `after5_idle40` | cpu | 40.8 (34.9-42.9) | 55.6 (50.8-57.4) | 64.3 (59.4-66.1) | 0.0 | 15.8 | **56.6** (50.7-58.7) | 17 (16-18) | 0 |  |  |
| full | `scroll_list` | gpu | 50.8 (50.2-51.3) | 118.2 (116.8-119.0) | 121.2 (120.0-121.8) | 36.9 (36.9-37.0) | 0.0 | **87.9** (87.1-88.1) | 656 (654-657) | 986 (925-996) | 0.93 (0.92-0.94) | 1.33 (1.32-1.33) |
| full | `scroll_list` | cpu | 27.1 (26.8-29.2) | 41.2 (40.8-43.2) | 48.9 (48.6-51.0) | 0.0 | 15.8 | **43.0** (42.6-45.0) | 393 (384-399) | 0 | 0.52 (0.51-0.52) | 1.07 (1.02-1.08) |
| full | `scroll_message` | gpu | 110.4 (109.2-112.3) | 178.5 (176.6-179.6) | 183.2 (180.6-183.4) | 59.2 (58.4-59.2) | 0.0 | **169.6** (168.4-170.7) | 1095 (1081-1162) | 2213 (1811-2244) | 1.27 (1.26-1.33) | 2.21 (2.07-2.33) |
| full | `scroll_message` | cpu | 59.9 (59.3-61.4) | 74.7 (74.0-77.3) | 83.3 (82.5-85.8) | 0.0 | 15.8 | **75.7** (75.1-77.2) | 1527 (1486-1554) | 0 | 2.38 (2.29-2.40) | 3.36 (3.10-3.45) |

After 40 idle seconds the driver reported 0 bytes of GPU buffers in some runs
(in two of three at full screen above), so compare **private** in those rows.

### Compared with plain text

Five of the same messages opened, then 40 s idle:

| window | renderer | HTML view | plain text | difference |
| --- | --- | ---: | ---: | ---: |
| 1280x800 | cpu, total | 49.3 | 43.2 | +6.1 |
| full | cpu, total | 54.2 | 56.6 | -2.4 |
| 1280x800 | gpu, private | 67.3 | 70.2 | -2.9 |
| full | gpu, private | 78.6 | 78.3 | +0.3 |

Runs of one row differ by up to 8 MB, so the small and negative differences mean
"about the same". The small demo messages end at 34 MB (CPU, 1280x800): most of
what the newsletters have over them is the emoji and Chinese fonts, which plain
text needs as well.

### Where the memory was

Before the caches had a limit, the CPU renderer kept 56.6 MB in this state with
the HTML view and 47.6 with plain text. Of the 9 MB between them:

| what | HTML view | plain text |
| --- | ---: | ---: |
| Go heap, resident | 39.8 | 31.2 |
| of it live objects | 28.0 | 23.7 |
| of those, outlines of text (profile) | 10.8 | 8.9 |
| private memory outside the Go heap | 8.6 | 8.2 |
| decoded pictures | 0.2 | 0 |
| font files (mapped, not counted as private) | 4.2 | 3.2 |

After a message was closed no page, picture, raw HTML or sanitizer data was left in
the profile, only the plain text of pages, which cached pieces of it hold on to
(0.3 MB after 20 messages). The cause was the text cache of Gio's shaper,
which counts entries (1000) and not bytes. The outline of a line takes 30 to 60 KB,
so it grew with every message, in plain text too, to 40 MB after 20 messages. Now
each cache keeps what is on screen and at most 1 MB more (`Shaper.Trim` in
`third_party/gio`, `Fallback.EndFrame`). Total at 1280x800:

| state | CPU before | CPU now | GPU before | GPU now |
| --- | ---: | ---: | ---: | ---: |
| 5 opened, 40 s idle | 56.6 (54.1-56.7) | 49.3 (44.8-49.4) | 121.8 (118.9-122.8) | 113.3 (110.3-117.9) |
| 20 opened | 142.4 (141.7-145.8) | 68.6 (64.7-69.7) | 219.0 (218.1-221.4) | 142.3 (139.8-142.9) |
| closed, 40 s idle | 98.9 (97.4-102.0) | 50.2 (48.0-51.7) | 122.7 (116.8-122.7) | 117.7 (117.6-117.8) |

In the last row the "before" runs of the GPU renderer reported no buffers. What
still stays after the change is mostly fonts: the tables of the Chinese font (2.6
MB), the index of the system's fonts (2.1 MB, a global of go-text) and font faces
(1.6 MB).

In a test (`go test -tags novulkan ./native/htmlmail -run Heap -v`) the Go heap
grows by 0.2 MB when a 40 KB message is laid out and by 0.4 MB for 200 KB. After
closing, what stays is glyph outlines in the app's shared shaper, which plain text
fills as well.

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
