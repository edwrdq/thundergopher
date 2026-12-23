# Changes to Gio

A copy of gioui.org v0.10.3 with a CPU renderer. `go.mod` points at it with a
`replace`. The licence is unchanged (`LICENSE`). See `docs/cpu-renderer.md` for
how the renderer works.

Left out of the copy: `.builds`, `flake.nix`, `flake.lock`.

New files:

| File | Purpose |
| --- | --- |
| `gpu/soft.go` | The renderer: `gpu.Soft` and `gpu.SoftTarget`. |
| `gpu/soft_test.go` | Its tests. |
| `app/soft.go` | Hands a frame to the window driver. |
| `app/soft_wayland.go`, `app/soft_wayland.c` | Shows frames with `wl_shm`. |
| `app/soft_x11.go` | Shows frames with `XPutImage`. |
| `app/wakeup_test.go` | Tests `Window.Invalidate` with a driver that has no window system. |

Changed files, all additions but the last three:

| File | Change |
| --- | --- |
| `app/os.go` | `Config.CPURenderer`. |
| `app/window.go` | The `CPURenderer` option. `validateAndProcess` tries the CPU first when it is set, and falls back to the GPU with one log line. |
| `app/os_wayland.go` | A `soft` field on `window` and `wlDisplay`, its release in `destroy`. `wl_compositor` is bound at version 4 instead of 3, in CPU mode only, for `wl_surface_damage_buffer`. |
| `app/os_x11.go` | A `soft` field on `x11Window`, its release in `destroy`. |
| `gpu/headless/headless.go` | `NewSoftWindow`, a headless window drawn by the CPU. |
| `gpu/internal/rendertest/util_test.go` | The `-soft` flag runs the reference image tests on the CPU. |
| `app/window.go` | **Bug fix, for both renderers.** `nextEvent` lets `Invalidate` through again after every event, not only when the loop is about to wait. Before, a call from another goroutine during the frame that an earlier call had caused was dropped, and what it announced stayed off screen until the next input. Test: `app/wakeup_test.go`. |
| `text/lru.go`, `text/shaper.go`, `text/gotext.go`, `internal/ops/ops.go` | New `Shaper.Trim`, which limits the caches of a shaper by size. They hold 1000 entries each, and the outline of one line of text takes 30 to 60 KB. A cached outline has no spare room. Replacing a cache entry no longer leaves the old one in the list. Tests: `text/lru_test.go`. |
| `app/os_windows.go`, `app/internal/windows/windows.go` | The wrapper `SendMessage` (Win32 window messages) is called `MessageSync`. The guard test in `core/sendguard_test.go` reads every Go file in the repository and takes a call named `Send...` for one that sends mail. |

Without the option only the fix of `Invalidate` behaves differently.

Tests, from the repository root:

```
go test -tags novulkan gioui.org/app
(cd third_party/gio && go test ./text)
go test -tags novulkan gioui.org/gpu
go test -tags novulkan gioui.org/gpu/internal/rendertest
go test -tags novulkan gioui.org/gpu/internal/rendertest -soft
```

To update Gio: copy the new version over this folder, then apply
`git diff <commit that added the copy> -- third_party/gio` again.
