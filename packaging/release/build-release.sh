#!/usr/bin/env bash
# Build the prebuilt tarball that install.sh downloads from a GitHub release.
#
#   packaging/release/build-release.sh [outdir]      default outdir: ./release-out
#
# Makes thundergopher-linux-x86_64.tar.gz and its .sha256 there. It publishes
# nothing: upload the two files yourself, for example
#   gh release upload vX.Y.Z release-out/thundergopher-linux-x86_64.tar.gz release-out/thundergopher-linux-x86_64.tar.gz.sha256
# The binary links the system's libraries dynamically, so it only runs on
# systems with compatible ones; install.sh checks and falls back to a source build.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
out="$(mkdir -p "${1:-release-out}" && cd "${1:-release-out}" && pwd)"
[[ "$(uname -s)-$(uname -m)" == "Linux-x86_64" ]] || { echo "build on Linux x86_64" >&2; exit 1; }

stage="$(mktemp -d)"
trap "rm -rf '$stage'" EXIT
mkdir -p "$stage/bin"
cd "$root"
# Named packages only: never "go build ./..." (it includes the legacy Wails app).
go build -tags novulkan -trimpath -o "$stage/bin/thundergopher" ./cmd/thundergopher
go build -trimpath -o "$stage/bin/thundergopher-mcp" ./cmd/thundergopher-mcp
cp packaging/aur/thundergopher.desktop LICENSE THIRD_PARTY_LICENSES "$stage/"

name=thundergopher-linux-x86_64.tar.gz
tar -C "$stage" --owner=0 --group=0 -czf "$out/$name" bin thundergopher.desktop LICENSE THIRD_PARTY_LICENSES
( cd "$out" && sha256sum "$name" > "$name.sha256" )
echo "wrote $out/$name and $out/$name.sha256"
