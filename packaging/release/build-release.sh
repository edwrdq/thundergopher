#!/usr/bin/env bash
# Build the prebuilt archives that install.sh and install.ps1 download from a
# GitHub release. It publishes nothing.
#
#   packaging/release/build-release.sh [target] [outdir]
#
# target (default: the machine you are on):
#   linux     thundergopher-linux-x86_64.tar.gz   build on Linux x86_64
#   darwin    thundergopher-darwin-<arch>.tar.gz  build on a Mac (needs cgo and the
#                                                 Xcode command line tools; run it on each arch)
#   windows   thundergopher-windows-x86_64.zip    cross-built from any OS, no cgo
# outdir: default ./release-out. Each archive gets a .sha256 file next to it.
#
# Upload the files yourself, for example:
#   gh release upload vX.Y.Z release-out/*
# Linux and macOS binaries link system libraries dynamically; install.sh checks
# them and falls back to a source build. The macOS and Windows builds have not
# been run by anyone yet.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
target="${1:-}"
if [[ -z "$target" ]]; then
	case "$(uname -s)" in Linux) target=linux ;; Darwin) target=darwin ;; *) echo "pass a target" >&2; exit 1 ;; esac
fi
out="$(mkdir -p "${2:-release-out}" && cd "${2:-release-out}" && pwd)"
stage="$(mktemp -d)"
trap "rm -rf '$stage'" EXIT
mkdir -p "$stage/bin"
cd "$root"

sum() { ( cd "$out" && { sha256sum "$1" 2>/dev/null || shasum -a 256 "$1"; } > "$1.sha256" ); echo "wrote $out/$1 and $1.sha256"; }

# Named packages only: never "go build ./..." (it includes the legacy Wails app).
case "$target" in
linux)
	[[ "$(uname -s)-$(uname -m)" == "Linux-x86_64" ]] || { echo "build on Linux x86_64" >&2; exit 1; }
	go build -tags novulkan -trimpath -o "$stage/bin/thundergopher" ./cmd/thundergopher
	go build -trimpath -o "$stage/bin/thundergopher-mcp" ./cmd/thundergopher-mcp
	cp packaging/aur/thundergopher.desktop LICENSE THIRD_PARTY_LICENSES "$stage/"
	name=thundergopher-linux-x86_64.tar.gz
	tar -C "$stage" --owner=0 --group=0 -czf "$out/$name" bin thundergopher.desktop LICENSE THIRD_PARTY_LICENSES
	sum "$name"
	;;
darwin)
	[[ "$(uname -s)" == "Darwin" ]] || { echo "the macOS build needs cgo: run this on a Mac" >&2; exit 1; }
	arch="$(uname -m)"
	# Without this the program is marked as needing the macOS version of the build machine.
	export MACOSX_DEPLOYMENT_TARGET=12.0 CGO_CFLAGS="-O2 -g -mmacosx-version-min=12.0" CGO_LDFLAGS="-O2 -g -mmacosx-version-min=12.0"
	CGO_ENABLED=1 go build -trimpath -o "$stage/thundergopher" ./cmd/thundergopher
	# Spotlight and Launchpad only list .app bundles. bin/thundergopher links into it.
	./install.sh app "$stage/thundergopher" "$stage/thundergopher.app" "$(git describe --tags --abbrev=0 --match 'v*' 2>/dev/null || true)"
	ln -s ../thundergopher.app/Contents/MacOS/thundergopher "$stage/bin/thundergopher"
	go build -trimpath -o "$stage/bin/thundergopher-mcp" ./cmd/thundergopher-mcp
	cp LICENSE THIRD_PARTY_LICENSES "$stage/"
	name="thundergopher-darwin-$arch.tar.gz"
	tar -C "$stage" -czf "$out/$name" bin thundergopher.app LICENSE THIRD_PARTY_LICENSES
	sum "$name"
	;;
windows)
	# -H=windowsgui: no console window for the app. The MCP server stays a console program (stdio).
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags novulkan -trimpath -ldflags "-H=windowsgui" -o "$stage/thundergopher.exe" ./cmd/thundergopher
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o "$stage/thundergopher-mcp.exe" ./cmd/thundergopher-mcp
	cp LICENSE THIRD_PARTY_LICENSES "$stage/"
	name=thundergopher-windows-x86_64.zip
	python3 - "$stage" "$out/$name" <<'PY'
import sys, zipfile
stage, dest = sys.argv[1], sys.argv[2]
with zipfile.ZipFile(dest, "w", zipfile.ZIP_DEFLATED) as z:
    for f in ("thundergopher.exe", "thundergopher-mcp.exe", "LICENSE", "THIRD_PARTY_LICENSES"):
        z.write(f"{stage}/{f}", f)
PY
	sum "$name"
	;;
*) echo "unknown target: $target" >&2; exit 1 ;;
esac
