#!/usr/bin/env bash
# Build thundergopher from this source tree and install it.
#
#   ./install.sh              install to ~/.local (no root needed)
#   PREFIX=/usr/local ./install.sh      system-wide (run as root, e.g. with sudo)
#   ./install.sh uninstall    remove what a previous run installed
#
# Installs: bin/thundergopher, bin/thundergopher-mcp, a desktop entry and the
# licence files. It never touches your config or keyring. Linux only.
set -euo pipefail

PREFIX="${PREFIX:-$HOME/.local}"
DESTDIR="${DESTDIR:-}"
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

bin="$DESTDIR$PREFIX/bin"
apps="$DESTDIR$PREFIX/share/applications"
lic="$DESTDIR$PREFIX/share/licenses/thundergopher"

if [[ "${1:-}" == "uninstall" ]]; then
	rm -fv "$bin/thundergopher" "$bin/thundergopher-mcp" "$apps/thundergopher.desktop"
	rm -rfv "$lic"
	echo "Removed. Your config (~/.config/thundergopher) and keyring entries are untouched."
	exit 0
fi
if [[ $# -gt 0 ]]; then
	echo "usage: $0 [uninstall]" >&2
	exit 2
fi

if [[ "$(uname -s)" != "Linux" ]]; then
	echo "install.sh supports Linux only." >&2
	exit 1
fi

missing=()
for tool in go gcc pkg-config; do
	command -v "$tool" >/dev/null 2>&1 || missing+=("$tool")
done
if ((${#missing[@]})); then
	echo "Missing tools: ${missing[*]}. See the README (Install and build)." >&2
	exit 1
fi

# Go version: go.mod says which one is needed.
need="$(awk '/^go /{print $2; exit}' "$here/go.mod")"
have="$(go env GOVERSION | sed 's/^go//; s/[^0-9.].*//')"
if [[ "$(printf '%s\n%s\n' "$need" "$have" | sort -V | head -n1)" != "$need" ]]; then
	echo "Go $need or newer is needed (found $have)." >&2
	exit 1
fi

mods=(egl wayland-egl wayland-client wayland-cursor xkbcommon xkbcommon-x11 x11 x11-xcb xcursor xfixes)
lost=()
for m in "${mods[@]}"; do
	pkg-config --exists "$m" || lost+=("$m")
done
if ((${#lost[@]})); then
	echo "Missing development headers (pkg-config modules): ${lost[*]}" >&2
	echo "The README lists the packages (Arch names verified; Debian and Fedora names are not)." >&2
	exit 1
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

cd "$here"
echo "Building (the first build takes a minute)..."
# Named packages only: never "go build ./..." (it includes the legacy Wails app).
go build -tags novulkan -trimpath -o "$tmp/thundergopher" ./cmd/thundergopher
go build -trimpath -o "$tmp/thundergopher-mcp" ./cmd/thundergopher-mcp

install -Dm755 "$tmp/thundergopher" "$bin/thundergopher"
install -Dm755 "$tmp/thundergopher-mcp" "$bin/thundergopher-mcp"
install -Dm644 "$here/packaging/aur/thundergopher.desktop" "$apps/thundergopher.desktop"
install -Dm644 "$here/LICENSE" "$lic/LICENSE"
install -Dm644 "$here/THIRD_PARTY_LICENSES" "$lic/THIRD_PARTY_LICENSES"

echo
echo "Installed to $DESTDIR$PREFIX:"
echo "  $bin/thundergopher"
echo "  $bin/thundergopher-mcp   (optional MCP server, off until you enable it)"
case ":$PATH:" in
*":$PREFIX/bin:"*) ;;
*) echo "Note: $PREFIX/bin is not on your PATH." ;;
esac
echo "Run: thundergopher   (or thundergopher -demo to try it with fake mail)"
