# CPU renderer

```
THUNDERGOPHER_RENDERER=cpu thundergopher -demo
```

draws the window on the CPU and loads no graphics driver. Any other value, or
none, uses the GPU as before. It works on Linux, on Wayland and X11; on macOS
and Windows the variable is ignored with one log line. If the CPU path cannot
start, the app says so in the log and uses the GPU.

**Is it worth making the default?** On this laptop, yes, on Linux, once a person
has checked the points under "Not checked" on a real desktop. It needs less than half
the memory: 34 MB instead of 84 MB with the inbox open, 43 instead of 94 at full
screen, buffers counted for both. Starting and scrolling the list take less CPU
time, opening mail about the same, and none of it takes GPU time. The price is
scrolling a message at full screen: 39% more CPU time for plain text and 12% more
for the HTML view (`docs/html-view.md`), 2.4 and 1.7 ms a frame instead of 1.3, of
the 16.7 ms a 60 Hz screen allows. In a 1280x800 window it is 4 to 5% more.
The default was not changed.

## How it works

Gio draws with OpenGL. `third_party/gio` is a copy of Gio v0.10.3 with a second
way to draw the same operations; `third_party/gio/CHANGES.md` lists every
change.

- `gpu/soft.go` turns a frame's operations into pixels: rectangles, paths,
  strokes, colours, gradients, images and opacity groups. Blending is in linear
  light, as on the GPU.
- The window is split into tiles of 64 by 32 px. Each has a hash of what is
  drawn in it. Only tiles whose hash changed since that buffer was last drawn are
  painted, and only they are reported to the compositor as damage. An idle window
  costs nothing.
- On Wayland a frame goes into one of two `wl_shm` buffers, which the compositor
  reads. A buffer is not written before the compositor has released it. On X11 it
  is sent with `XPutImage`.

It draws the same picture: `native/screens` renders every scene both ways and
compares them, and Gio's own reference images pass on the CPU.

## Method

Measured on 2026-12-22 on a laptop with Linux 7.3.6, an Intel integrated GPU
(Mesa 26.3.1) and an NVIDIA GPU with driver 620.73.04 that Gio does not draw
with, demo mode only.

The windows were not on the desktop, which was in use. They were in a second
KWin 6.8.3 without a screen (`kwin_wayland --virtual`, 1920x1080 at 60 Hz, scale
1, on the same Intel GPU). To the app this is an ordinary Wayland session:
frames are paced and buffers handed over as on a screen. Other work ran on the
laptop at the same time, so times are less certain than sizes.

Each run was a new process, one at a time, three rounds, the order of the two
renderers alternating. Tables show the median and, in brackets, the range.
Window size 1280x800 plus the app's title bar, and full screen 1920x1080.

- **private**: memory only this process has that is not a page of a mapped file
  (`Private_Dirty`). The fairest number, because the others move with what
  else is running.
- **USS** and **PSS** from `/proc/PID/smaps_rollup`. A driver library counts as
  the app's own while no other program has it open.
- **GPU buffers**: `drm-resident` in `/proc/PID/fdinfo`.
- **wl_shm**: the full size of the CPU renderer's buffers. They are shared with
  the compositor, so USS and private leave them out.
- **total**: private, GPU buffers and wl_shm together. Neither side's buffers
  are left out.
- **CPU ms** and **GPU ms** (`drm-engine`) are for the phase in that row.
- **frame**: from the start of a frame to its hand-over. On the GPU the drawing
  itself goes on after that; its cost is in GPU ms.

States: `inbox` 3 s after the start; `after5` when five messages were opened;
`after5_idle40` 40 s later; `scroll_list` and `scroll_message` 8 s of scrolling,
12 px every frame, with generated 20 KB messages.

## Memory

MB, demo messages, three runs per row.

| window | state | renderer | private | USS | PSS | GPU buffers | wl_shm | **total** | CPU ms | GPU ms | frame median ms | frame p95 ms |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1280x800 | `inbox` | gpu | 54.7 (52.0-55.5) | 119.8 (117.1-120.4) | 123.8 (121.3-124.6) | 29.0 | 0.0 | **83.7** (81.0-84.5) | 111 (109-118) | 14 (13-19) | 1.48 (1.29-1.48) | 52.26 (41.90-53.66) |
| 1280x800 | `inbox` | cpu | 25.4 (23.8-27.0) | 39.3 (37.8-40.9) | 43.3 (41.8-44.9) | 0.0 | 8.2 | **33.6** (32.0-35.2) | 70 | 0 | 0.52 (0.52-0.87) | 7.92 (7.72-8.43) |
| 1280x800 | `after5` | gpu | 60.6 (60.1-62.1) | 125.7 (125.4-127.4) | 129.9 (129.5-131.6) | 33.2 (31.7-33.5) | 0.0 | **94.1** (91.7-95.4) | 97 (91-100) | 76 (62-77) | 1.13 (1.10-1.19) | 8.32 (8.02-9.69) |
| 1280x800 | `after5` | cpu | 33.5 (31.1-33.5) | 47.5 (45.3-47.5) | 51.6 (49.3-51.6) | 0.0 | 8.2 | **41.7** (39.3-41.8) | 83 (81-84) | 0 | 0.62 (0.59-0.68) | 10.07 (9.64-10.75) |
| 1280x800 | `after5_idle40` | gpu | 48.8 (48.6-50.6) | 113.8 (113.8-116.1) | 118.0 (118.0-120.2) | 0.1 (0.0-31.7) | 0.0 | **48.8** (48.7-82.3) | 16 (16-17) | 0 |  |  |
| 1280x800 | `after5_idle40` | cpu | 25.8 (24.6-25.8) | 39.9 (38.9-40.0) | 44.0 (42.9-44.0) | 0.0 | 8.2 | **34.0** (32.8-34.1) | 13 (11-13) | 0 |  |  |
| full | `inbox` | gpu | 58.3 (56.0-60.2) | 123.5 (121.0-125.2) | 127.6 (125.2-129.4) | 35.8 | 0.0 | **94.1** (91.8-96.0) | 119 (113-122) | 25 (24-26) | 1.83 (1.55-2.53) | 52.40 (42.43-57.11) |
| full | `inbox` | cpu | 27.2 (25.1-27.2) | 41.1 (39.2-41.2) | 48.9 (46.9-49.0) | 0.0 | 15.8 | **43.0** (41.0-43.0) | 74 (72-81) | 0 | 0.55 (0.54-0.57) | 10.88 (10.04-14.81) |
| full | `after5` | gpu | 65.8 (61.9-70.6) | 130.9 (127.3-135.7) | 135.1 (131.4-139.9) | 47.5 (47.3-47.5) | 0.0 | **113.0** (109.5-118.1) | 94 (93-106) | 133 (110-137) | 1.15 (1.12-1.27) | 7.68 (7.62-8.04) |
| full | `after5` | cpu | 31.3 (29.8-33.0) | 45.5 (43.8-47.2) | 53.4 (51.7-55.0) | 0.0 | 15.8 | **47.2** (45.6-48.8) | 93 (89-96) | 0 | 0.69 (0.67-0.78) | 10.08 (10.00-12.05) |
| full | `after5_idle40` | gpu | 50.8 (49.2-50.8) | 116.1 (114.5-116.3) | 120.3 (118.7-120.3) | 47.5 (11.8-47.5) | 0.0 | **96.7** (62.6-98.3) | 16 (16-20) | 0 |  |  |
| full | `after5_idle40` | cpu | 25.5 (24.8-25.6) | 39.7 (38.9-39.9) | 47.6 (46.8-47.8) | 0.0 | 15.8 | **41.3** (40.6-41.4) | 13 (13-14) | 0 |  |  |

After 40 idle seconds the driver reported 0 bytes of GPU buffers in some runs,
which makes the low end of those totals, and one median, too low. Compare
**private** there.

## Scrolling

The messages are the generated 20 KB newsletters of `docs/html-view.md`, shown as
plain text.

| window | state | renderer | private | USS | PSS | GPU buffers | wl_shm | **total** | CPU ms | GPU ms | frame median ms | frame p95 ms |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1280x800 | `scroll_list` | gpu | 53.2 (49.9-53.3) | 120.1 (115.8-121.8) | 123.3 (119.5-124.4) | 28.8 (28.8-28.9) | 0.0 | **82.0** (78.8-82.2) | 618 (610-626) | 874 (598-924) | 0.87 (0.87-0.89) | 1.11 (1.07-1.26) |
| 1280x800 | `scroll_list` | cpu | 29.3 (29.2-29.6) | 43.3 (43.2-43.5) | 47.3 (47.2-47.5) | 0.0 | 8.2 | **37.5** (37.4-37.8) | 396 (390-396) | 0 | 0.50 (0.50-0.51) | 0.88 (0.88-0.91) |
| 1280x800 | `scroll_message` | gpu | 100.5 (100.3-102.2) | 168.0 (167.0-173.3) | 172.0 (171.5-177.1) | 41.0 (40.8-41.1) | 0.0 | **141.6** (141.3-143.1) | 939 (937-994) | 1503 (1205-1629) | 1.10 (1.10-1.17) | 1.81 (1.68-1.91) |
| 1280x800 | `scroll_message` | cpu | 53.8 (52.9-54.9) | 68.5 (67.6-73.5) | 73.2 (72.4-77.6) | 0.0 | 8.2 | **62.0** (61.1-63.2) | 990 (982-1016) | 0 | 1.39 (1.36-1.42) | 1.96 (1.87-2.15) |
| full | `scroll_list` | gpu | 50.8 (50.2-51.3) | 118.2 (116.8-119.0) | 121.2 (120.0-121.8) | 36.9 (36.9-37.0) | 0.0 | **87.9** (87.1-88.1) | 656 (654-657) | 986 (925-996) | 0.93 (0.92-0.94) | 1.33 (1.32-1.33) |
| full | `scroll_list` | cpu | 27.1 (26.8-29.2) | 41.2 (40.8-43.2) | 48.9 (48.6-51.0) | 0.0 | 15.8 | **43.0** (42.6-45.0) | 393 (384-399) | 0 | 0.52 (0.51-0.52) | 1.07 (1.02-1.08) |
| full | `scroll_message` | gpu | 110.4 (109.2-112.3) | 178.5 (176.6-179.6) | 183.2 (180.6-183.4) | 59.2 (58.4-59.2) | 0.0 | **169.6** (168.4-170.7) | 1095 (1081-1162) | 2213 (1811-2244) | 1.27 (1.26-1.33) | 2.21 (2.07-2.33) |
| full | `scroll_message` | cpu | 59.9 (59.3-61.4) | 74.7 (74.0-77.3) | 83.3 (82.5-85.8) | 0.0 | 15.8 | **75.7** (75.1-77.2) | 1527 (1486-1554) | 0 | 2.38 (2.29-2.40) | 3.36 (3.10-3.45) |

Every run drew about 480 frames in 8 s, so neither renderer missed the 60 Hz
pace. The same messages in the HTML view are in `docs/html-view.md`.

## What was made faster

A CPU profile of scrolling an HTML message at full screen showed three things that
stood out. Median of three runs, CPU time for 8 s:

| what | share of the profile | change |
| --- | ---: | --- |
| filtering pictures | 21% | a picture at its own size is copied; an enlarged one works out its columns once and not for every row |
| blending text | 27% | the result for a coverage is remembered per colour and background |
| hashing glyph outlines, twice a frame | 9% | the hash `clip.Path` has made already is used |

| full screen, `scroll_message` | CPU ms before | after | GPU renderer | frame p95 ms before | after |
| --- | ---: | ---: | ---: | ---: | ---: |
| HTML view | 1528 | 1178 | 1048 | 5.07 | 2.37 |
| plain text | 1847 | 1527 | 1095 | 3.81 | 3.36 |

What is left is drawing text. A partial redraw still gives the pixels of a full
one (`TestSoftPartialEqualsFull`, `TestCPURendererPartialRedraw`).

## USS depends on what else runs

In one series the GPU renderer had 123 MB of USS with the inbox open. An earlier one the same
day, same laptop and same settings, had 58 MB (54-62), and the one run on the
real desktop 119 MB. The CPU renderer had 32 MB and 40 MB in the two series.

The difference is pages of the drivers' files: a look at `/proc/PID/smaps` during
a high run showed 25 MB of `libnvidia-gpucomp` and 22 MB of `libLLVM` as "private
clean". The kernel counts such a page as private when no other process has that
page mapped at the moment, and as shared otherwise, so the number follows the
other programs. (That this is why the first series was low is a conclusion, not
something that was measured then.) The kernel can drop those pages when memory is
short, which is why the total here uses private memory only.

In those series, by USS plus buffers the GPU renderer took 84 to 154 MB with the
inbox open, by the total as counted here 81 to 99 MB; the CPU renderer took 38 to
48 MB and 32 to 33 MB.

## Limits

- Scrolling a full screen of text costs more CPU time than with the GPU, and all
  of it is on one core.
- Buffers grow with the window: 8 MB at 1280x800, 16 MB at 1920x1080, about 63 MB
  at 3840x2160.
- On X11 a frame may tear.
- `THUNDERGOPHER_RENDERER` is read once, at the start.
- The program still links to `libEGL`; the library is loaded but never started.

## Not checked

- Input methods, clipboard and drag selection with the CPU renderer. They do not
  touch drawing, so a difference would be a surprise.
- Several monitors with different scales. Scales 1, 1.5 and 2 were compared in
  the hidden session and match.
- Measurements on a real screen: only one complete GPU run was made there. The
  maintainer has used the CPU renderer on a real screen.
- X11 was run through Xwayland only.
- 4K windows.
- macOS and Windows: Windows compiles; nothing was run on either.

## Commands

A build that reports numbers only (see `cmd/thundergopher/memdrive.go`). Keep the
file on a disk, not on a tmpfs, or its own pages count as private.

```
go build -tags novulkan,memdrive -o tgmem ./cmd/thundergopher

# a hidden Wayland session; leave it running
mkdir -m 700 /tmp/hidden
env -u WAYLAND_DISPLAY -u DISPLAY XDG_RUNTIME_DIR=/tmp/hidden \
  KWIN_RENDER_NODES=/dev/dri/renderD128 dbus-run-session \
  kwin_wayland --virtual --width 1920 --height 1080 --no-lockscreen --socket hidden &

# one run: inbox, after5, after5_idle40. Leave the first line out for the real desktop
export XDG_RUNTIME_DIR=/tmp/hidden WAYLAND_DISPLAY=hidden
THUNDERGOPHER_RENDERER=cpu THUNDERGOPHER_MEMDRIVE=cpu.txt THUNDERGOPHER_MEMDRIVE_EXIT=1 ./tgmem -demo
THUNDERGOPHER_RENDERER=gpu THUNDERGOPHER_MEMDRIVE=gpu.txt THUNDERGOPHER_MEMDRIVE_EXIT=1 ./tgmem -demo

# add for full screen
THUNDERGOPHER_MEMDRIVE_FULLSCREEN=1
# add for scrolling
THUNDERGOPHER_MEMDRIVE_SCROLLTEST=8s THUNDERGOPHER_MEMDRIVE_BODYKB=20
# add for HTML messages in the HTML view, or the same ones as "plain" text
THUNDERGOPHER_MEMDRIVE_BODYKB=20 THUNDERGOPHER_MEMDRIVE_HTML=view

# add for heap profiles at every state and CPU profiles of scrolling
THUNDERGOPHER_MEMDRIVE_PROF=<dir>

grep buffers cpu.txt gpu.txt
```

Tests: `task native:check` runs all of them, or

```
go test -tags novulkan ./native/screens -run CPU
go test -tags novulkan gioui.org/app gioui.org/gpu
go test -tags novulkan gioui.org/gpu/internal/rendertest -soft
```
