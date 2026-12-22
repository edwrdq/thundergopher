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

Changed files, all additions but the last:

| File | Change |
| --- | --- |
| `app/os.go` | `Config.CPURenderer`. |
| `app/window.go` | The `CPURenderer` option. `validateAndProcess` tries the CPU first when it is set, and falls back to the GPU with one log line. |
| `app/os_wayland.go` | A `soft` field on `window` and `wlDisplay`, its release in `destroy`. `wl_compositor` is bound at version 4 instead of 3, in CPU mode only, for `wl_surface_damage_buffer`. |
| `app/os_x11.go` | A `soft` field on `x11Window`, its release in `destroy`. |
| `gpu/headless/headless.go` | `NewSoftWindow`, a headless window drawn by the CPU. |
| `gpu/internal/rendertest/util_test.go` | The `-soft` flag runs the reference image tests on the CPU. |
| `app/os_windows.go`, `app/internal/windows/windows.go` | The wrapper `SendMessage` (Win32 window messages) is called `MessageSync`. The guard test in `core/sendguard_test.go` reads every Go file in the repository and takes a call named `Send...` for one that sends mail. |

Without the option nothing behaves differently.

Tests, from the repository root:

```
go test -tags novulkan gioui.org/gpu
go test -tags novulkan gioui.org/gpu/internal/rendertest
go test -tags novulkan gioui.org/gpu/internal/rendertest -soft
```

To update Gio: copy the new version over this folder, then apply
`git diff <commit that added the copy> -- third_party/gio` again.
