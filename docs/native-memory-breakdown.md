# Native app: memory breakdown

Where the memory of one `thundergopher-native` process goes. Measured
2026-12-19 at commit 1d0ad76 plus measurement hooks in the `memdrive` build.
MB means 1,000,000 bytes (smaps kB x 1000). Every figure is the median of 3
runs, range in brackets where it matters.

## Summary

Fonts have since been changed; see section 6 for current totals.

- At the inbox, the real account uses **89.5 MB USS** and demo mode 62.8 MB.
  After 5 opens and 40 s idle: 108.5 and 63.4 MB.
- The largest thing that differs between the two is **fallback fonts**: about
  15 MB at the real inbox and 37 MB after 5 opens, against about 1 MB in demo.
- Go heap that holds no live object is the largest single row at the real
  inbox (25 MB).
- Shared libraries are about 11 MB of USS (37 MB of PSS).
- The mail list is about 14 KB.
- A larger window costs little in USS and more in GPU buffers outside it.

## Setup

- Intel Raptor Lake-P UHD (i915) renders; NVIDIA AD106M present. Linux 7.3.6,
  Go 1.27.4, Gio v0.10.3, Wayland (KDE).
- Both outputs are 1920x1080 at **scale 1**. No HiDPI scale is available on
  this machine, so none was measured, and the display settings were not
  changed.
- **Fixed window size:** 1280x800 windowed, unless a row says 1920x1080
  (fullscreen). The app reported those exact pixel sizes, at 1 px per dp.
- Fresh process per run, one at a time, window visible. Build
  `-tags novulkan,memdrive`, not stripped.
- Real account: one account on Proton Bridge. The driver only lists, opens and
  closes (`BODY.PEEK`). It writes numbers only.
- Checkpoints: **inbox** is 3 s after the list loads. **after 5** is about
  0.5 s after the fifth open. **idle** is 40 s later.
- `/proc/PID/smaps` was read from outside. Heap profiles were taken after each
  snapshot with `MemProfileRate` = 16 KiB. That forces a GC, so "after 5" and
  "idle" include one extra collection made at "inbox".
- USS counts only pages no other process maps. Library figures therefore
  depend on what else is running; PSS is given for them.

## 1. Window size

The blank window is a copy of `cmd/native-blank` with the size set, built
outside the repo.

| Case | USS at 1280x800 | USS at 1920x1080 | PSS 1280 / 1920 | GPU buffers 1280 | GPU buffers 1920 |
| --- | --- | --- | --- | --- | --- |
| Blank window | 36.8 (36.8-36.8) | 34.7 (34.6-36.8) | 63.3 / 61.2 | 19.8 (19.8-26.1) | 27.4 (27.4-27.4) |
| Demo, inbox | 62.8 (62.6-62.8) | 65.1 (64.9-66.9) | 89.2 / 91.6 | 38.1 (31.8-51.2) | 49.7 (49.7-60.7) |
| Real, inbox | 89.5 (81.9-91.6) | 100.2 (93.1-102.2) | 116.0 / 126.7 | 39.7 (33.4-40.3) | 54.1 (54.1-54.1) |

"GPU buffers" is `drm-resident` from `/proc/PID/fdinfo`, what the i915 driver
holds for this process. It is **not part of USS or PSS**: no GPU buffer is
mapped into the process (0.0 MB in every smaps). On an integrated GPU it is
still system RAM. It may include buffers shared with the compositor.

- Going from 1.02 to 2.07 million pixels adds 8 to 14 MB of GPU buffers.
- USS does not grow for the blank window (the small drop is Go heap timing,
  6.1 against 4.1 MB).
- With a UI, USS grows by 2 MB (demo) and 11 MB (real), almost all Go heap.
  That the taller list draws more rows, glyphs and emoji is inferred.

## 2. By memory region, inbox loaded at 1280x800

From `smaps`, USS. The group sums equal `smaps_rollup` exactly in every run.

| Region | Blank | Demo | Real | PSS (real) |
| --- | --- | --- | --- | --- |
| Go heap (`[anon: Go: heap]`) | 6.1 | 22.5 (22.5-22.5) | 47.1 (39.6-49.1) | 47.1 |
| App binary | 7.0 | 12.2 (12.1-12.3) | 13.1 (13.0-13.1) | 13.1 |
| C heap and unnamed anonymous | 12.2 | 12.7 (12.6-12.7) | 13.0 (12.4-13.1) | 13.0 |
| NVIDIA libraries | 6.0 | 6.0 | 6.1 (6.1-6.2) | 23.4 |
| Go runtime metadata | 0.4 | 4.2 (4.1-4.3) | 5.0 (4.9-5.1) | 5.0 |
| Mesa/GL libraries | 4.0 | 4.0 | 4.0 (4.0-4.6) | 12.7 |
| Other system libraries | 0.8 | 0.7 | 0.6 | 0.9 |
| Shared memory (Wayland cursor) | 0.3 | 0.4 | 0.4 | 0.5 |
| Thread stacks | 0.1 | 0.0 | 0.1 | 0.1 |
| GPU-mapped buffers | 0.0 | 0.0 | 0.0 | 0.0 |
| Font files mapped | 0.0 | 0.0 | 0.0 | 0.0 |

Libraries, USS (real run, parts under 0.05 MB left out):

| Group | Files |
| --- | --- |
| NVIDIA | gpucomp 3.80, eglcore 1.86, libEGL_nvidia 0.14-0.30, egl-wayland/xcb up to 0.19, glsi 0.06 |
| Mesa/GL | libLLVM 2.05, libgallium 1.68, libGLdispatch 0.12, libEGL_mesa 0.06 |
| Other | libstdc++ 0.08, libicuuc 0.08, about 40 more under 0.05 each |

- "Unnamed anonymous" next to a library is counted as that library's bss
  (NVIDIA 1.2 MB, Mesa 0.8 MB). This is inferred. In one demo 1920x1080 run it
  put 11 MB of driver allocation under Mesa.
- The C heap is named `[heap]` in some runs and unnamed in others, so the two
  are one row. The blank window already has 12 MB of it: it comes with Gio and
  the GPU driver, not with the UI (inferred).
- Fonts are never mapped. go-text reads font tables into the Go heap.

## 3. Go heap

### MemStats

MB, median (range). `Sys` is address space obtained, not resident memory.

| | HeapAlloc | HeapInuse | HeapIdle | HeapReleased | StackInuse | Sys |
| --- | --- | --- | --- | --- | --- | --- |
| Demo, inbox | 9.5 (9.5-9.7) | 12.5 (12.5-12.6) | 11.9 (11.9-12.0) | 6.5 (5.6-7.7) | 0.7 | 33.5 (32.9-33.7) |
| Demo, after 5 | 18.1 (18.0-18.1) | 20.4 (20.4-20.6) | 12.2 (8.2-12.4) | 6.7 (3.5-6.9) | 0.8 | 41.9 (38.5-42.9) |
| Demo, idle | 13.5 | 17.3 (17.2-17.5) | 15.3 (11.3-15.5) | 15.3 (11.1-15.5) | 0.8 | 41.9 (38.8-42.9) |
| Real, inbox | 32.9 (32.6-36.7) | 35.0 (34.8-38.7) | 14.7 (10.8-18.7) | 8.6 (6.1-13.8) | 0.8 | 59.5 (58.9-63.7) |
| Real, after 5 | 74.7 (73.1-84.0) | 78.5 (76.3-87.2) | 4.6 (4.2-10.9) | 4.1 (3.9-7.0) | 0.9 | 98.0 (94.2-102.5) |
| Real, idle | 53.5 | 60.7 (60.7-60.8) | 26.5 (26.5-34.8) | 26.3 (26.1-34.7) | 0.9 | 98.7 (98.0-106.8) |

### pprof `inuse_space` by package

Live objects at the last GC, sampled, MB. The package is that of the
allocating function. "After 5" and "idle" were identical to 0.1 MB.

| Package | Demo inbox | Demo after 5 | Real inbox | Real after 5 |
| --- | --- | --- | --- | --- |
| go-text `font/opentype` | 0.2 | 0.2 | 10.9 | 26.3 |
| gio `internal/ops` | 1.1 | 4.1 | 1.9 | 5.0 |
| gio `gpu` | 1.9 | 3.7 | 3.0 | 4.6 |
| go-text `font` | 0.1 | 0.1 | 0.4 | 3.1 |
| go-text `fontscan` | 0.1 | 0.1 | 2.9 | 3.1 |
| go-text `font/cff` | 0.0 | 0.0 | 0.0 | 2.8 |
| go-text `font/opentype/tables` | 0.5 | 0.5 | 0.8 | 1.7 |
| gio `text` | 0.3 | 0.9 | 0.3 | 0.8 |
| this repo `native/screens` | 0.0 | 0.0 | 0.0 | 0.1 |
| everything else | 0.7 | 0.6 | 0.7 | 1.8 |
| **Total** | **4.9** | **10.2** | **20.9** | **49.3** |

## 4. The mail list

The window is at most 50 messages from the last 14 days per account
(`core.inboxLimit`, `inboxDays`). Bytes are the slice's array (by capacity)
plus the string data of each entry, counted once per entry.

| | n | Array B | Strings B | Total B |
| --- | --- | --- | --- | --- |
| Real, account 1 (the only one) | 50 | 8,112 | 4,536 | 12,648 |
| Demo, account 1 | 22 | 2,288 | 1,298 | 3,586 |
| Demo, account 2 | 14 | 1,456 | 766 | 2,222 |
| Demo, account 3 | 4 | 416 | 269 | 685 |
| Demo, all three | 40 | 4,160 | 2,333 | 6,493 |

The app holds one list at a time (the active account), plus its rows: 52 rows,
1,728 B for the real account; 26 rows, 832 B in demo. The list is not a
memory concern.

## 5. Ranked: what the USS is made of

One table, four states, 1280x800. Each column is the run with the median USS
and **adds up to that process's USS** (to rounding). Ranked by the real inbox.

- **measured**: read from smaps or MemStats.
- **inferred**: the Go heap region is measured, but its split comes from the
  sampled heap profile, and the last heap row is what remains after it.

| What | Kind | Real inbox | Real idle after 5 | Demo inbox | Demo idle after 5 | Basis |
| --- | --- | --- | --- | --- | --- | --- |
| Go heap with no live object: free spans, garbage, slack | Go runtime | 25.4 | 15.2 | 16.9 | 10.6 | inferred |
| Fallback and embedded fonts, font index | fonts | 15.1 | 36.7 | 1.0 | 0.9 | inferred |
| App binary, resident pages | code | 13.1 | 13.4 | 12.3 | 12.8 | measured |
| C heap and unnamed anonymous (C and GPU driver) | driver | 13.1 | 13.0 | 12.6 | 12.8 | size measured, owner inferred |
| NVIDIA libraries (do not render) | shared libraries | 6.2 | 6.1 | 6.0 | 5.9 | measured |
| Go runtime metadata | Go runtime | 5.0 | 6.2 | 4.1 | 5.0 | measured |
| Mesa/GL libraries | shared libraries | 4.0 | 4.0 | 4.0 | 4.0 | measured |
| GPU vertex and render buffers on the Go heap | GPU buffers | 3.0 | 4.6 | 2.0 | 3.7 | inferred |
| Text layout and glyph caches | Gio | 2.1 | 6.6 | 1.4 | 5.0 | inferred |
| Goroutine stacks | Go runtime | 0.8 | 0.9 | 0.8 | 0.8 | size measured, residency inferred |
| Other system libraries | shared libraries | 0.7 | 0.6 | 0.7 | 0.8 | measured |
| Shared memory | driver | 0.4 | 0.4 | 0.5 | 0.4 | measured |
| Go runtime and library init | Go runtime | 0.3 | 0.3 | 0.2 | 0.2 | inferred |
| Gio ops, window, input | Gio | 0.2 | 0.2 | 0.3 | 0.2 | inferred |
| Our UI and mail code, heap | our code | 0.2 | 0.3 | 0.1 | 0.1 | inferred |
| Thread stacks | runtime | 0.0 | 0.1 | 0.0 | 0.0 | measured |
| GPU-mapped buffers | GPU buffers | 0.0 | 0.0 | 0.0 | 0.0 | measured |
| **Total (process USS)** | | **89.5** | **108.5** | **62.8** | **63.4** | measured |

### Shared libraries, our code, fonts, GPU

Real account, inbox and idle after 5:

| | Inbox | Idle after 5 |
| --- | --- | --- |
| Shared libraries | 10.9 | 10.7 |
| Fonts | 15.1 | 36.7 |
| GPU buffers inside USS (all on the Go heap) | 3.0 | 4.6 |
| GPU buffers outside USS (driver, section 1) | 39.7 | not measured |
| Our code, heap | 0.2 | 0.3 |
| App binary (all code, ours and dependencies) | 13.1 | 13.4 |

Inside the binary (`go tool nm -size`, symbol bytes, not resident pages):
this repo 0.42 MB, Gio 0.64, go-text 1.25, everything else (standard library,
IMAP, type data) 5.92. So our own code is roughly 5% of the binary's symbols.
That its share of resident pages is similar is inferred. The embedded DM Mono
files are 150 KB.

## 6. Fonts mapped from the file (after the tables above)

Sections 1 to 5 describe the build before this change.

go-text copies every font table onto the Go heap. The app now points the large
tables at a mapping of the font file instead (`native/fonts/mapped.go`, Linux
only), and calls `debug.FreeOSMemory` once, after the first background font load.

Real account, Wayland, 1280x800, median of 3 runs (range), MB:

| | Before | After |
| --- | --- | --- |
| USS, inbox loaded | 89.7 (85.5-91.8) | 70.8 (70.0-72.7) |
| USS, 5 opens + 40 s idle | 107.4 (107.1-109.2) | 79.4 (78.4-79.6) |
| PSS, inbox loaded | 116.2 (112.0-118.3) | 97.3 (96.5-99.3) |
| PSS, 5 opens + 40 s idle | 133.9 (133.6-135.7) | 106.0 (105.1-106.3) |

Each half measured alone (a separate set of runs):

| Variant | Inbox USS | 5 opens + idle USS |
| --- | --- | --- |
| Before | 91.2 (83.5-91.8) | 107.2 (106.6-108.7) |
| Free once, heap font copies | 86.8 (83.5-88.6) | 107.0 (106.6-107.5) |
| Mapped, never freed | 93.5 (84.0-97.3) | 80.7 (77.2-81.2) |
| Mapped, free once (2 runs) | 73.7 (71.4-76.0) | 80.7 (79.3-82.1) |
| Mapped, free after each load | 73.3 (72.3-75.1) | 80.7 (78.2-81.1) |

- One `Mapped, free once` run of the three did not reach the inbox. Its output
  was empty. The same symptom reproduces when the window gets no frames (a
  minimised or covered Wayland window): the memdrive driver gives up after
  60 s and wrote the reason only to stderr. Whether that was the cause of
  this run is not proven. The driver now writes `failed <reason>` to the
  output file too. 11 later launches of the shipped build all got through.
  A later check at 7360f4c: 17 of 20 real-account Wayland launches reached the
  inbox and 3 got no frames. On XWayland 20 of 20 real and 100 of 100 demo
  launches (50 of them `-race`) reached it. 100 demo launches of the shipped
  build (50 of them `-race`) stayed up with empty stderr.
- The free took about 1 ms on the loader goroutine. The longest GC pause seen
  was 0.25 ms.
- Emoji and CJK look the same: the `compose-unicode` gallery PNG is byte
  identical to the previous build's.
- First load of CJK plus emoji takes about 23 ms instead of 8, in the
  background (demo mode). Each font is parsed twice.
- Font pages that another program also maps are not counted in USS. On the real
  account the app had no private font file pages; demo mode showed about 2 MB.
- The mapping depends on go-text internals and on font files staying
  unchanged. See "Mapped fonts: version and limits" in `native-memory.md`.

Options not taken (demo mode and parse sizes, not real-account runs):
monochrome emoji (costs more than the mapped colour font and covers fewer
emoji), parsing fewer tables (the large tables, CFF and CBDT, are the ones
needed), unloading idle faces (at most about 4 MB, and shapers keep them),
monochrome emoji in list rows (adds a face).

Parse garbage was not reduced. That needs a fork of go-text or replacing its
font selection.

### The "everything else" 11.9 MB (real account, inbox, before the change)

| Part | MB | Kind |
| --- | --- | --- |
| Go runtime metadata | 5.0 | measured |
| GPU vertex and render buffers on the Go heap | 3.0 | inferred |
| Text layout and glyph caches | 2.1 | inferred |
| Goroutine stacks | 0.8 | size measured, residency inferred |
| Shared memory | 0.4 | measured |
| Go runtime and library init | 0.3 | inferred |
| Gio ops, window, input | 0.2 | inferred |
| Our UI and mail code, heap | 0.2 | inferred |
| Thread stacks, GPU-mapped buffers | 0.0 | measured |

The parts add to 12.0 because of rounding. In demo mode the runtime metadata was
mostly `immortal metadata` (3.3 MB) and `profiler hash buckets` (1.3 MB); the
second is probably larger here than in a normal run, because the measurement
samples the heap more finely. Thread arenas of the C allocator are inside the
"C heap" row of section 5, not here.

## Not measured

- HiDPI or any scale other than 1.
- X11 (see [native-memory.md](native-memory.md) for X11 totals).
- GPU buffers after opening mail.
- Which fonts the real account loads. Only sizes were recorded.
- A second real account.
- Release (stripped) binaries. Stripping changes the file size; its effect on
  resident pages was not measured.

## Reproducing

Build with `-tags novulkan,memdrive` and set `THUNDERGOPHER_MEMDRIVE=<file>`.
The options used here are `THUNDERGOPHER_MEMDRIVE_PAUSE`, `_PROF`,
`_FULLSCREEN` and `_LIST`, described in
`cmd/thundergopher-native/memdrive.go`. The scripts that read smaps and build
these tables were run from a temporary directory and are not in the repo.
