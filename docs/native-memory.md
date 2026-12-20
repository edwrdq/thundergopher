# Native UI: NVIDIA EGL libraries on a hybrid laptop

Question: why do the NVIDIA EGL libraries get mapped when Mesa does the
rendering, and what supported ways exist to stop it?

Short answer: libglvnd (`libEGL.so.1`) loads every installed EGL vendor
library at the first EGL call. Gio does not choose a vendor. The cost is
about 26 MB PSS. Setting `__EGL_VENDOR_LIBRARY_FILENAMES` to the Mesa json,
before Gio's first EGL call, removes it. It is safe only where Mesa is the
GPU driver that actually works.

All numbers below are measured on this machine (Intel Raptor Lake-P UHD on
i915 plus NVIDIA AD106M, nvidia-utils 620.73.04, mesa 26.3.1, libglvnd
1.7.0, Wayland session with XWayland). Idle 8 s, 3 runs, median by PSS. No
window contents were read.

## Mechanism

1. Gio (`internal/egl/egl.go`, v0.10.3) calls the legacy `eglGetDisplay`
   with the native display pointer: a `wl_display*` on Wayland, an X11
   `Display*` on X11. If that returns `EGL_NO_DISPLAY` it retries with
   `EGL_DEFAULT_DISPLAY`. It never calls `eglGetPlatformDisplay`, never
   passes `EGL_PLATFORM_WAYLAND_KHR`/`EGL_PLATFORM_X11_KHR`, and never
   queries `EGL_EXTENSIONS` with `EGL_NO_DISPLAY`. It only queries
   extensions on the initialized display.
2. `libEGL.so.1` is libglvnd, not a driver. It is linked at build time, so
   it is mapped at process start. But it has only two init-array entries
   and loads no vendor then. It reads the vendor list lazily, at the first
   EGL call that needs a vendor. The env vars `__EGL_VENDOR_LIBRARY_FILENAMES`
   and `__EGL_VENDOR_LIBRARY_DIRS` are read at that moment (see
   "Env var timing"). Default dirs are `/etc/glvnd/egl_vendor.d` and
   `/usr/share/glvnd/egl_vendor.d` (strings in `libEGL.so.1`).
3. At that point glvnd `dlopen`s every `*.json` ICD it finds, to learn each
   vendor's function table. Here that is `libEGL_mesa.so.0` (from
   `50_mesa.json`, package `mesa`) and `libEGL_nvidia.so.0` (from
   `10_nvidia.json`, package `nvidia-utils`). Loading `libEGL_nvidia`
   pulls its dependencies: `libnvidia-eglcore`, `libnvidia-glsi`,
   `libnvidia-gpucomp`, `libnvidia-egl-gbm`, `-wayland`, `-wayland2`,
   `-xcb`, `-xlib`. That is about 26 MB PSS.
4. Then glvnd picks the vendor for the display. `libEGL.so.1` contains the
   string `wl_display_interface`, so it guesses the platform from the
   pointer (a `wl_display` starts with a pointer to that interface). It
   asks the vendors in order. Mesa answers, so Mesa renders. NVIDIA stays
   mapped but unused.

So the extra load is a side effect of "load all vendors, then pick", not of
anything Gio asks for. NVIDIA's library is loaded because it is listed, not
because the display is on NVIDIA.

Not verified from source: I have no libglvnd source on this machine. Steps 3
and 4 are from the binary (strings, `readelf`) plus behaviour. Whether
glvnd also loads all vendors to build the client extension string is not
tested. It does not matter here: the first call already loads them.

### Env var timing (measured)

Throwaway variant of `native-blank` that calls `os.Setenv` at different
points. Go's `os.Setenv` also calls C `setenv` under cgo, so glvnd sees it.

| Where `__EGL_VENDOR_LIBRARY_FILENAMES` is set | NVIDIA libs mapped |
| --- | --- |
| not set | yes |
| Go `init()` | no |
| start of `main()` | no |
| after `app.Window` creation, in the window goroutine | no |
| in the first `FrameEvent`, before `e.Frame()` | no |
| after the first `e.Frame()` returned | yes (too late) |

Conclusion: glvnd reads the variable lazily at the first EGL call, which in
Gio is inside the first `e.Frame()` (the context is created then). Setting
it in `main()` before `app.Main()` is safe and has margin.

## Measurements: native-blank

PSS of "NVIDIA libs" is the sum over mappings whose file name contains
"nvidia". "Mesa/GL" is libgallium, libLLVM, libEGL, libGLdispatch,
libGLESv2, libdrm and friends. Sizes in MB (kB / 1000, rounded).

| Case | RSS | PSS | USS | NVIDIA libs PSS | Mesa/GL PSS | Result |
| --- | --- | --- | --- | --- | --- | --- |
| 1. Wayland, default | 209.0 | 70.4 | 43.3 | 26.2 | 15.0 | works |
| 1. X11 (unset `WAYLAND_DISPLAY`), default | 206.8 | 67.7 | 40.5 | 26.2 | 15.0 | works |
| 2. Wayland, `__EGL_VENDOR_LIBRARY_FILENAMES`=mesa json | 110.2 | 44.2 | 38.0 | 0 | 15.0 | works |
| 2. X11, same | 105.8 | 39.4 | 33.1 | 0 | 15.0 | works |
| 3. Wayland, `__EGL_VENDOR_LIBRARY_DIRS` = dir with only mesa json | 108.2 | 42.2 | 36.0 | 0 | 15.0 | works |
| 3. X11, same | 105.9 | 39.4 | 33.1 | 0 | 15.0 | works |
| 4. Wayland, `os.Setenv` in `init()` | 106.8 | 40.9 | 34.8 | 0 | 15.0 | works |
| 4. X11, `os.Setenv` in `init()` | 105.9 | 39.5 | 33.2 | 0 | 15.1 | works |
| 4. Wayland, `os.Setenv` at start of `main()` | 108.0 | 42.1 | 35.9 | 0 | 15.0 | works |
| 4. X11, same | 105.9 | 39.5 | 33.1 | 0 | 15.0 | works |
| 4. Wayland, set after window creation | 108.0 | 42.1 | 35.9 | 0 | 15.0 | works |
| 4. Wayland, set in first `FrameEvent` | 107.9 | 42.0 | 35.8 | 0 | 15.0 | works |
| 4. Wayland, set after first `e.Frame()` | 209.1 | 70.4 | 43.2 | 26.2 | 15.1 | no effect |
| 5. Wayland, `__GLX_VENDOR_LIBRARY_NAME=mesa` | 207.9 | 69.5 | 42.4 | 26.2 | 15.0 | no effect |
| 5. Wayland, `DRI_PRIME=0` | 209.0 | 70.4 | 43.3 | 26.2 | 15.0 | no effect |
| 5. Wayland, `__NV_PRIME_RENDER_OFFLOAD=1` | 183.4 | 67.3 | 42.6 | 32.0 | 12.7 | changes the renderer, see below |
| 5. Wayland, mesa json + `DRI_PRIME=1` | 140.6 | 80.7 | 73.4 | 0 | 35.7 | works, but llvmpipe |
| 5. Wayland, mesa json + `DRI_PRIME=pci-0000_01_00_0` | 138.7 | 78.8 | 71.4 | 0 | 35.7 | works, but llvmpipe |
| 6. Wayland, `LIBGL_ALWAYS_SOFTWARE=1` | 241.3 | 108.8 | 80.6 | 26.2 | 35.6 | works (llvmpipe), NVIDIA still mapped |
| 6. X11, `LIBGL_ALWAYS_SOFTWARE=1` | 215.4 | 84.2 | 57.8 | 26.2 | 18.8 | works (llvmpipe), NVIDIA still mapped |
| 6. Wayland, software + mesa json | 140.6 | 80.7 | 73.3 | 0 | 35.6 | works (llvmpipe) |
| Risk. Wayland, nvidia json only | - | - | - | - | - | fails: `eglGetDisplay failed: 0x3000` |
| Risk. X11, nvidia json only | - | - | - | - | - | fails: `eglGetDisplay failed: 0x3000` |
| Risk. Wayland, json path missing | - | - | - | - | - | fails: `eglGetDisplay failed: 0x300c` |
| `EGL_PLATFORM=wayland` | 209.1 | 70.5 | 43.4 | 26.2 | 15.1 | no effect |

The anonymous (Go plus driver heap) share also drops by about 2 MB with
Mesa only, and USS drops from 43 to 35 MB. The PSS saving is 26 to 28 MB
on Wayland and 28 MB on X11.

Notes on option 5:

- `__GLX_VENDOR_LIBRARY_NAME` is for GLX vendor selection. It has no effect
  on EGL. Confirmed, no change.
- `DRI_PRIME=0` has no effect on vendor loading. With only Mesa allowed,
  `DRI_PRIME=1` makes Mesa try the NVIDIA device. There is no Mesa driver
  for it (no nouveau here), Mesa prints "failed to create dri2 screen"
  and falls back to llvmpipe (`libLLVM` is mapped). PSS goes up by 37 MB.
- `__NV_PRIME_RENDER_OFFLOAD=1` shifted things (more NVIDIA, less Mesa
  heap, lower RSS). It likely makes NVIDIA the renderer. I did not confirm
  the active renderer with a GL query. Not a way to save memory.

## Measurements: full app (`thundergopher-native -demo`)

Wayland, 3 runs, median.

| Case | RSS | PSS | USS | NVIDIA libs PSS |
| --- | --- | --- | --- | --- |
| Default | 237.2 | 98.5 | 71.4 | 26.2 |
| `__EGL_VENDOR_LIBRARY_FILENAMES`=mesa json | 136.0 | 69.8 | 63.6 | 0 |

Saving: 28.6 MB PSS (29%), 101 MB RSS. Against the 345 MB PSS Wails app
(not re-measured): 3.5x lighter by default, 4.9x with Mesa only.

## Gio build tags

`nowayland` and `nox11` only remove a windowing driver. They do not touch
EGL vendor selection: both paths call the same `egl.NewContext` and the
same `eglGetDisplay`. The earlier baseline in `docs/native.md` shows
`nowayland` at the same PSS as unset `WAYLAND_DISPLAY`. `novulkan` and
`noopengl` only remove a renderer backend. There is no Gio API or tag to
pick an EGL vendor, and no `GIORENDERER` in v0.10.3.

## Risks of forcing Mesa

- NVIDIA-only desktop (proprietary driver): the mesa package is still
  installed on most distros (here `libglvnd` depends on `mesa`). Mesa's EGL
  would be forced, find no usable GPU driver, and fall back to llvmpipe
  (software, +PSS and CPU) or fail. This is a regression for those users.
- Forcing NVIDIA only fails here with `eglGetDisplay failed: 0x3000` on
  both Wayland and X11. Cause not investigated. Likely the NVIDIA vendor
  does not accept the legacy `eglGetDisplay` pointer on this setup. Do not
  use it, and note that a pure-NVIDIA machine may rely on glvnd trying
  both vendors in order.
- A bad path (missing json) fails with 0x300c. Always check the file exists.
- Hybrid laptop where the compositor runs on NVIDIA (rare, dGPU-only mode):
  Mesa-only would give llvmpipe.
- `DRI_PRIME=1` plus Mesa only gives llvmpipe on this machine (no nouveau).
- Setting the variable in the app also overrides a value the user set. The
  code below respects an existing value.
- Child processes inherit it. The app starts none that use GL.

## What a normal machine does by default

Package facts from this machine (`pacman -Qo`): `50_mesa.json` is owned by
`mesa`; `10_nvidia.json` is owned by `nvidia-utils`; `libEGL.so.1` is
owned by `libglvnd`.

(a) Intel or AMD only: only `50_mesa.json` exists (no nvidia-utils). glvnd
loads `libEGL_mesa` only. No NVIDIA libs. This is the "Mesa only" row, so
the app costs about 40 MB PSS for a blank window and about 65 to 70 MB for
the full app (estimate: same Mesa stack as measured here; iris/radeonsi
drivers differ slightly in size).

(b) NVIDIA-only desktop: `10_nvidia.json` exists, and `50_mesa.json` also
exists if mesa is installed (it usually is, as a glvnd dependency on Arch,
and commonly elsewhere). glvnd loads both; NVIDIA renders. The Mesa stack
is mapped but mostly unused. Expected cost: similar to the default row
here, with NVIDIA doing the work (estimate, not measured: no such machine
here). The saving there would be the Mesa libs, but forcing NVIDIA-only
failed on this machine, so there is no safe cheap fix.

(c) Hybrid laptop (this machine, and typical Optimus laptops): both json
files exist, Mesa renders on the iGPU, NVIDIA libs are mapped for nothing.
This is the only case where the 26 MB is wasted and the fix is safe.

## Recommendation

Do nothing by default. Do not set the variable unconditionally: it breaks
or slows NVIDIA-only machines. Document it for hybrid-laptop users:

```
__EGL_VENDOR_LIBRARY_FILENAMES=/usr/share/glvnd/egl_vendor.d/50_mesa.json thundergopher-native
```

(The path can differ per distro. Debian uses the same dir.) A `.desktop`
file `Exec=env __EGL_VENDOR_LIBRARY_FILENAMES=... thundergopher-native`
works too.

If the saving is wanted automatically, use an opt-in or a conservative
guard. The guard below sets it only when all of these hold: the user has
not set either vendor variable, the Mesa json exists, and the primary
(first) DRM card is Intel or AMD. It is a heuristic. It cannot see which
GPU the compositor uses, so a user in dGPU-only mode would get llvmpipe.
That is why I recommend opt-in (environment variable
`THUNDERGOPHER_MESA_ONLY=1`), not automatic. Exact code for either, to put
at the top of `main()` in `cmd/thundergopher-native/main.go`, before
`app.Main()` and before any window is created:

```go
// preferMesaEGL stops libglvnd from mapping the NVIDIA EGL libraries
// (about 26 MB PSS) on hybrid Intel/AMD + NVIDIA laptops. It must run
// before Gio's first EGL call (the first e.Frame). Opt-in only.
func preferMesaEGL() {
	if os.Getenv("THUNDERGOPHER_MESA_ONLY") != "1" {
		return
	}
	if os.Getenv("__EGL_VENDOR_LIBRARY_FILENAMES") != "" ||
		os.Getenv("__EGL_VENDOR_LIBRARY_DIRS") != "" {
		return // the user already chose
	}
	const mesa = "/usr/share/glvnd/egl_vendor.d/50_mesa.json"
	if _, err := os.Stat(mesa); err != nil {
		return
	}
	os.Setenv("__EGL_VENDOR_LIBRARY_FILENAMES", mesa)
}
```

Automatic variant (not recommended): drop the opt-in check, and add a
check that `/sys/class/drm/card0/device/vendor` reads `0x8086` (Intel) or
`0x1002` (AMD). Card numbering is not guaranteed to match the compositor's
GPU, so this stays a guess.

## Uncertain

- libglvnd internals (vendor-load timing, platform guess, order of vendor
  tries) are inferred from the binary and measured behaviour, not read from
  source.
- Why the NVIDIA-only case fails on X11 too is not known.
- The active renderer under `__NV_PRIME_RENDER_OFFLOAD=1` was not queried.
- Cases (a) and (b) are reasoning plus package facts, not measured.
- The numbers are for the blank window and the demo app, on one machine.

Scratch artifacts (throwaway, not in the repo):
`/tmp/claude-1000/s/075776306902/scratchpad/egl/` (variant `main.go`,
`m.py` measurement script, raw output `all2.out`).

## Memory growth after opening mail

Real account, at c7eb23b: USS went from 72 MB (inbox) to 116-158 MB after 5
opens and stayed there after 40 s idle. Everything below is synthetic or demo
data on the machine described above.

### Cause

Heap profiles showed no body cache and no unbounded cache in the app. The
growth is memory kept after drawing:

- A visible chunk of the body is shaped and painted whole, off-screen lines
  included. With a 24-line limit and long lines, one chunk was many screens.
  That sets the size of Gio's glyph path cache (bounded by entry count, not
  bytes), its layout cache and its GPU vertex buffer.
- The vertex buffer (`gpu.(*drawOps).writeVertCache`) is on the Go heap, is
  only ever truncated, and so keeps the size of the largest frame drawn. An
  app cannot shrink it.
- An idle app allocates nothing, so no collection runs and freed memory stays
  resident.
- System fallback fonts (CJK, emoji) stay loaded once used.

### Changes, and what each one did

Headless GPU harness, 20 messages of 60 KB, USS in MB, "no scroll / scroll".
The "chunks", "both" and "both and `GOGC=50`" rows are medians of 3 runs, the
other rows one run each. The harness trimmed 300 ms after the last open; the app waits 2 s.

| Variant | after 5 | after 20 | back, idle | p95 frame, ms |
| --- | --- | --- | --- | --- |
| unchanged | 218 / 317 | 282 / 339 | 202 / 243 | 53 / 75 |
| chunks of at most 800 bytes | 161 / 226 | 220 / 282 | 177 / 204 | 22 / 23 |
| `FreeOSMemory` after open and close | 147 / 202 | 188 / 226 | 187 / 226 | 56 / 80 |
| both | 120 / 167 | 166 / 192 | 166 / 191 | 22 / 24 |
| reset reader state on close | 216 / 317 | 280 / 338 | 200 / 243 | 57 / 76 |
| `GOGC=50` | 183 / 264 | 223 / 277 | 192 / 241 | 58 / 77 |
| both and `GOGC=50` | 117 / 163 | 161 / 184 | 161 / 184 | 23 / 24 |

- Kept: the chunk limit (`chunkBytes`, body.go). It also cut CPU time of the
  run (1.5 to 0.9 s, 4.6 to 2.2 s with scrolling) and the first frame of a
  message from about 48 to 19 ms.
- Kept: `debug.FreeOSMemory` 2 s after the last open or close, on a timer
  goroutine (`trimLater`, app.go). One call took about 3 ms.
- Dropped: resetting the reader on close (no effect) and `GOGC=50` (3-7 MB on
  top of the two kept changes, more collections).
- Do not use `GOMEMLIMIT`: below the live heap it makes the collector run
  continuously (up to 20 times the CPU).
- A one-line chunk is copied out of the body, or the shaper's cache would keep
  the whole body after the message is closed.

`native/screens/memory_test.go` covers bounded heap growth, release of the
body on close, the trim and the chunk limit.

### Before and after, real window

`thundergopher-native -demo` built with the driver below, 60 KB synthetic
bodies, fresh process per run, median of 3 (range), USS in MB. "Before" is
c7eb23b; "unfixed" is 2331d86 (fallback fonts, own selection) without the two
changes.

Wayland:

| Checkpoint | Before | Unfixed | After |
| --- | --- | --- | --- |
| inbox | 65 (62-65) | 58 (56-58) | 54 (53-58) |
| after 5 opens | 241 (238-241) | 219 (209-245) | 171 (165-173) |
| 40 s idle | 241 (238-241) | 219 (212-244) | 113 (113-114) |
| after 20 opens | 249 (247-256) | 292 (291-293) | 206 (204-208) |
| back at inbox | 250 (248-257) | 292 (291-293) | 206 (206-208) |
| back, 40 s idle | 251 (249-258) | 293 (292-295) | 160 (159-160) |

X11:

| Checkpoint | Before | Unfixed | After |
| --- | --- | --- | --- |
| inbox | 63 (62-63) | 56 (55-182) | 53 (53-57) |
| after 5 opens | 240 (239-240) | 211 (208-221) | 163 (161-171) |
| 40 s idle | 240 (239-240) | 211 (208-221) | 113 (113-114) |
| after 20 opens | 257 (251-262) | 289 (287-291) | 206 (204-214) |
| back at inbox | 258 (253-264) | 291 (287-291) | 206 (204-218) |
| back, 40 s idle | 259 (253-264) | 291 (289-291) | 161 (160-161) |

PSS is 26 to 29 MB above USS in every run. The 182 MB in the X11 "unfixed"
inbox range is a single outlier. Wayland with the ordinary (tiny) demo
bodies, before and after: inbox 66 and 64, 5 opens 89 and 69, 40 s idle 89
and 61, back and idle 92 and 67.

"after 5", "after 20" and "back at inbox" are read before the 2 s trim has
run; the idle rows are after it.

### Measurement driver

Build with `-tags novulkan,memdrive`. It only opens and closes messages and
writes numbers. Options are listed in
`cmd/thundergopher-native/memdrive.go`. A covered Wayland window gets no
frames and the driver gives up after 60 s.

```
env THUNDERGOPHER_MEMDRIVE=out.txt THUNDERGOPHER_MEMDRIVE_EXIT=1 thundergopher-native
```

### Real account, numbers only

Same two builds and driver against the real Bridge account, 3 runs each, 20
opens of small messages (35 KB of text in all). MB, median (range). Wayland and
X11 were run separately. "Before" is c7eb23b, "after" is 3eb6478.

| Wayland | USS before | USS after | PSS before | PSS after |
| --- | --- | --- | --- | --- |
| inbox | 73 (71-75) | 93 (92-94) | 103 (97-105) | 122 (121-123) |
| after 5 opens | 209 (209-211) | 149 (143-151) | 239 (235-240) | 179 (169-181) |
| 40 s idle | 211 (205-212) | 109 (106-115) | 237 (232-242) | 139 (132-145) |
| after 20 opens | 204 (203-213) | 164 (160-168) | 230 (230-243) | 194 (186-198) |
| back at inbox | 205 (203-214) | 164 (160-169) | 231 (230-244) | 194 (186-198) |
| back, 40 s idle | 206 (203-215) | 136 (129-137) | 232 (230-244) | 166 (156-166) |

| X11 | USS before | USS after | PSS before | PSS after |
| --- | --- | --- | --- | --- |
| inbox | 75 (70-77) | 92 (90-96) | 105 (100-107) | 122 (120-126) |
| after 5 opens | 195 (191-219) | 148 (148-148) | 225 (221-249) | 178 (178-178) |
| 40 s idle | 195 (193-220) | 109 (108-110) | 225 (223-249) | 139 (138-140) |
| after 20 opens | 208 (202-213) | 166 (163-168) | 238 (232-243) | 196 (193-198) |
| back at inbox | 209 (202-213) | 166 (163-168) | 239 (232-243) | 196 (193-198) |
| back, 40 s idle | 210 (202-213) | 136 (135-136) | 240 (232-243) | 166 (165-166) |

The inbox is about 20 MB **higher** than before. One heap profile of the
"after" build shows why: fallback fonts. At the inbox, 10 MB of 22 MB live heap
is the colour emoji bitmap table. After 5 opens and 40 s idle, font tables
loaded by `fonts.(*Fallback).work` are about 36 MB of 54 MB live heap (CFF
outlines 18 MB, emoji bitmaps 10 MB). go-text copies these tables onto the Go
heap and they stay for the session. This is the price of drawing CJK and emoji
instead of boxes.

## Mapped fonts: version and limits

`native/fonts/mapped.go` (Linux only) points go-text's large font tables at a
mapping of the font file. It reaches into go-text internals with reflect and
unsafe, so go-text is pinned:

- `github.com/go-text/typesetting` is pinned at v0.3.5
  (`typesettingVersion` in `native/fonts/upgrade_test.go`). `TestTypesettingIsPinned`
  fails if go.mod names another version.
- `TestFontLayoutIsAsReviewed` fails when the fields of `font.Font` that can
  reach a `[]byte` change. Its output lists the fields that are gone or new,
  and points to the steps at the top of `upgrade_test.go`.

Limits:

- Only font files owned by root and not writable by group or others are
  mapped (`rootOwned`). Other fonts, for example under the home directory,
  stay on the heap and do not get the saving.
- Replacing a font by rename is safe: the mapping keeps the old file.
- Writing a font in place (needs root) silently changes the glyph data under
  the parsed font.
- Truncating a mapped font crashes the app with SIGBUS during text layout.
  `debug.SetPanicOnFault` could recover only on the goroutine that set it. The
  fault happens on the frame goroutine in the middle of layout, so it is not
  recovered. The cases are in `native/fonts/mapped_fault_test.go`
  (`TestTruncatingAMappedFont`, `TestOverwritingInPlaceChangesMappedBytes`,
  `TestReplacingByRenameKeepsTheMapping`).
- The CFF and CBDT savings are tested only where such fonts are installed.
  `TestSystemFontTablesAreMapped` skips otherwise.
- A sandbox that shows system fonts as not owned by root would lose the
  saving. This is expected, and not tested.
- Other platforms: `GOOS=windows` and `GOOS=darwin` `go vet` and `go build`
  of `native/fonts` passed with CGO off. No tests were run there.
