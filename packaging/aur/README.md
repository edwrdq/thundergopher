# AUR package: thundergopher

Builds `thundergopher` (native UI) and `thundergopher-mcp` from the GitHub tag
tarball `v$pkgver`. Not published yet.

## Checksums

`sha256sums` holds `SKIP` placeholders. The tarball does not exist until the
tag `v0.1.0` is pushed. After that, in this directory:

```sh
updpkgsums                      # from pacman-contrib; rewrites sha256sums in PKGBUILD
# or by hand:
curl -L https://github.com/edwrdq/thundergopher/archive/refs/tags/v0.1.0.tar.gz | sha256sum
```

Replace the `SKIP` with that hash. The second entry is the hash of the local
`thundergopher.desktop` and is already filled in (recompute it with
`sha256sum thundergopher.desktop` if you edit that file). Then:

```sh
makepkg --printsrcinfo > .SRCINFO
```

Do not submit to the AUR while any `SKIP` remains. `LICENSE` and
`THIRD_PARTY_LICENSES` must be in the tagged tree or `package()` fails.

## Notes

- `prepare()` runs `go mod download -x` (needs network), per the Arch Go
  package guidelines. `build()` then runs with `-mod=readonly`.
- Vulkan is disabled (`-tags novulkan`), so `vulkan-headers` is not needed.
- An EGL driver (mesa or nvidia-utils) is an optdepend.
- Test locally: `makepkg -s` in a scratch copy. Do not run `makepkg -i` on a
  machine you care about unless you mean to install.
