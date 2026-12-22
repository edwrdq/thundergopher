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
the memory: 33 MB instead of 83 MB with the inbox open, 40 instead of 92 at full
screen, buffers counted for both. Starting and scrolling the list take less CPU
time, opening mail about the same, and none of it takes GPU time. The price is
scrolling a message at full screen: 16% more CPU time for plain text and about
50% more for the HTML view (`docs/html-view.md`), 3.8 ms a frame instead of 2.6
and 2.2 instead of 1.3, of the 16.7 ms a 60 Hz screen allows.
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
| 1280x800 | `inbox` | gpu | 53.9 (51.8-70.0) | 123.2 (121.2-125.2) | 126.5 (124.3-128.3) | 29.1 (29.0-29.1) | 0.0 | **82.9** (80.8-99.0) | 109 (105-112) | 11 (8-13) | 1.39 (1.16-1.70) | 38.96 (37.52-50.38) |
| 1280x800 | `inbox` | cpu | 24.9 (23.6-25.0) | 39.8 (38.4-39.8) | 43.8 (42.4-43.8) | 0.0 | 8.2 | **33.1** (31.8-33.2) | 68 (68-69) | 0 | 0.93 (0.90-0.94) | 8.75 (8.64-8.98) |
| 1280x800 | `after5` | gpu | 60.7 (59.6-74.8) | 130.0 (129.0-130.1) | 133.1 (132.1-133.4) | 37.5 (33.5-37.5) | 0.0 | **98.3** (93.1-112.4) | 79 (76-80) | 66 (53-73) | 1.11 (1.07-1.17) | 7.76 (7.62-8.25) |
| 1280x800 | `after5` | cpu | 33.3 (31.6-33.5) | 48.2 (46.5-48.4) | 52.2 (50.6-52.4) | 0.0 | 8.2 | **41.6** (39.8-41.7) | 78 (75-79) | 0 | 0.90 (0.85-0.93) | 9.16 (9.08-9.23) |
| 1280x800 | `after5_idle40` | gpu | 52.4 (50.2-52.5) | 121.8 (119.5-122.0) | 125.0 (122.7-125.2) | 33.5 (33.5-37.5) | 0.0 | **86.0** (83.6-89.9) | 16 (16-18) | 0 |  |  |
| 1280x800 | `after5_idle40` | cpu | 27.1 (25.4-27.6) | 42.0 (40.3-42.5) | 46.0 (44.4-46.5) | 0.0 | 8.2 | **35.3** (33.6-35.8) | 12 (11-13) | 0 |  |  |
| full | `inbox` | gpu | 56.1 (56.0-60.1) | 125.6 (125.5-129.4) | 128.8 (128.6-132.7) | 35.8 | 0.0 | **92.0** (91.8-96.0) | 110 (108-110) | 20 (13-25) | 1.65 (1.49-1.81) | 38.05 (37.18-42.76) |
| full | `inbox` | cpu | 24.5 (23.1-25.0) | 39.3 (38.0-39.8) | 47.1 (45.7-47.6) | 0.0 | 15.8 | **40.3** (38.9-40.8) | 73 (70-75) | 0 | 0.72 (0.71-0.77) | 10.00 (9.21-10.40) |
| full | `after5` | gpu | 64.3 (61.8-67.3) | 133.6 (131.3-136.8) | 136.8 (134.5-139.9) | 47.5 (47.5-47.6) | 0.0 | **111.8** (109.4-114.8) | 81 (81-89) | 94 (77-110) | 1.10 (1.09-1.19) | 7.49 (7.22-9.06) |
| full | `after5` | cpu | 31.5 (31.0-33.5) | 46.5 (45.9-48.4) | 54.3 (53.8-56.3) | 0.0 | 15.8 | **47.4** (46.8-49.3) | 86 (86-87) | 0 | 1.03 (0.96-1.09) | 9.56 (9.29-9.81) |
| full | `after5_idle40` | gpu | 52.9 (50.5-52.9) | 122.1 (119.7-122.4) | 125.3 (123.0-125.5) | 47.5 (0.0-47.6) | 0.0 | **98.1** (52.9-100.5) | 17 (15-17) | 0 |  |  |
| full | `after5_idle40` | cpu | 26.6 (25.3-27.4) | 41.5 (40.1-42.3) | 49.4 (48.0-50.1) | 0.0 | 15.8 | **42.4** (41.2-43.2) | 12 (12-13) | 0 |  |  |

In one of the three full screen GPU runs the driver reported 0 bytes of buffers
after 40 idle seconds; that is the low end of that range.

## Scrolling

From an earlier build of the same day, before the HTML view and before the
private column existed; here **total** is USS plus buffers.

| window | state | renderer | USS | PSS | GPU buffers | wl_shm | **total** | CPU ms | GPU ms | frame median ms | frame p95 ms |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 1280x800 | `scroll_list` | gpu | 57.6 (54.7-57.8) | 87.2 (85.0-87.3) | 28.7 | 0.0 | **86.3** (83.3-86.4) | 646 (606-673) | 632 (585-739) | 0.89 (0.85-0.93) | 1.26 (1.04-1.42) |
| 1280x800 | `scroll_list` | cpu | 33.9 (33.8-34.0) | 38.0 (38.0-38.1) | 0.0 | 8.2 | **42.1** (42.0-42.2) | 467 (426-498) | 0 | 0.76 (0.58-0.80) | 1.22 (0.94-1.26) |
| 1280x800 | `scroll_message` | gpu | 118.1 (115.5-120.4) | 147.8 (146.0-149.8) | 51.4 (49.8-55.6) | 0.0 | **169.6** (165.3-175.9) | 1370 (1355-1721) | 1541 (1502-1718) | 1.90 (1.87-3.01) | 2.87 (2.72-4.22) |
| 1280x800 | `scroll_message` | cpu | 65.0 (64.8-67.3) | 69.2 (69.0-71.5) | 0.0 | 8.2 | **73.2** (73.0-75.5) | 1352 (1348-1429) | 0 | 2.10 (2.09-2.22) | 2.75 (2.75-3.08) |
| full | `scroll_list` | gpu | 57.3 (56.6-59.4) | 86.7 (86.6-89.1) | 36.8 (36.8-36.9) | 0.0 | **94.1** (93.4-96.2) | 649 (618-716) | 1039 (992-1278) | 0.93 (0.90-1.17) | 1.30 (1.15-1.38) |
| full | `scroll_list` | cpu | 36.1 (34.0-36.1) | 43.8 (41.9-44.0) | 0.0 | 15.8 | **51.9** (49.8-51.9) | 478 (447-499) | 0 | 0.72 (0.62-0.85) | 1.33 (1.16-1.40) |
| full | `scroll_message` | gpu | 130.8 (127.8-131.4) | 160.2 (157.9-161.1) | 75.9 (75.7-75.9) | 0.0 | **206.6** (203.6-207.1) | 1851 (1791-1886) | 2839 (2364-2841) | 2.62 (2.54-2.73) | 5.59 (5.55-5.93) |
| full | `scroll_message` | cpu | 79.4 (77.8-82.5) | 87.3 (85.8-90.6) | 0.0 | 15.8 | **95.2** (93.6-98.4) | 2154 (2107-2256) | 0 | 3.75 (3.60-3.83) | 4.76 (4.24-5.30) |

Every run drew about 480 frames in 8 s, so neither renderer missed the 60 Hz
pace. The same for HTML messages is in `docs/html-view.md`.

## USS depends on what else runs

The GPU rows above show 123 MB of USS for the inbox. An earlier series the same
day, same laptop and same settings, had 58 MB (54-62), and the one run on the
real desktop 119 MB. The CPU renderer had 32 MB and 40 MB in the two series.

The difference is pages of the drivers' files: a look at `/proc/PID/smaps` during
a high run showed 25 MB of `libnvidia-gpucomp` and 22 MB of `libLLVM` as "private
clean". The kernel counts such a page as private when no other process has that
page mapped at the moment, and as shared otherwise, so the number follows the
other programs. (That this is why the first series was low is a conclusion, not
something that was measured then.) The kernel can drop those pages when memory is
short, which is why the total here uses private memory only.

By USS plus buffers the GPU renderer took 84 to 154 MB with the inbox open, by
the total above 81 to 99 MB; the CPU renderer took 38 to 48 MB and 32 to 33 MB.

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
- A real screen: only one complete GPU run was made there.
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

grep buffers cpu.txt gpu.txt
```

Tests: `task native:check` runs all of them, or

```
go test -tags novulkan ./native/screens -run CPU
go test -tags novulkan gioui.org/gpu
go test -tags novulkan gioui.org/gpu/internal/rendertest -soft
```
