#!/usr/bin/env bash
# Build thundergopher from source and install it. Linux only.
#
# One line, no checkout needed:
#   curl -fsSL https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.sh | bash
# Or from a checkout:
#   ./install.sh
#
#   ./install.sh uninstall            remove what a previous run installed
#   curl -fsSL <url> | bash -s -- uninstall
#
# Environment:
#   PREFIX=/usr/local   install system-wide (run as root); default ~/.local
#   THUNDERGOPHER_REF   git tag or branch to build; default is the newest v* tag
#   THUNDERGOPHER_YES=1 do not ask before installing build tools with sudo
#
# It installs bin/thundergopher, bin/thundergopher-mcp, a desktop entry and the
# licence files. It never touches your config or keyring. There are no prebuilt
# binaries: it compiles on your machine (the first build takes a minute or two).
# Everything is inside main(), which runs only on the last line, so a download
# cut short cannot run half a script.
set -euo pipefail

SELF="${BASH_SOURCE[0]:-}" # empty when piped from curl
REPO="${THUNDERGOPHER_REPO:-https://github.com/edwrdq/thundergopher.git}"

say() { printf '%s\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

# ask "question": yes/no on the terminal, even when the script comes from a pipe.
ask() {
	[[ "${THUNDERGOPHER_YES:-}" == "1" ]] && return 0
	[[ -r /dev/tty ]] || return 1
	local a
	printf '%s [y/N] ' "$1" >/dev/tty
	read -r a </dev/tty || return 1
	[[ "$a" == y || "$a" == Y ]]
}

mods=(egl wayland-egl wayland-client wayland-cursor xkbcommon xkbcommon-x11 x11 x11-xcb xcursor xfixes)
arch_pkgs=(git go gcc pkgconf libglvnd wayland libxkbcommon libxkbcommon-x11 libx11 libxcb libxcursor libxfixes)

# missing_tools prints every build tool that is not installed.
missing_tools() {
	local t
	for t in "$@"; do command -v "$t" >/dev/null 2>&1 || printf '%s\n' "$t"; done
}

# missing_headers prints every pkg-config module that is not found.
missing_headers() {
	command -v pkg-config >/dev/null 2>&1 || { printf '%s\n' "${mods[@]}"; return; }
	local m
	for m in "${mods[@]}"; do pkg-config --exists "$m" || printf '%s\n' "$m"; done
}

# ensure_deps checks tools and headers. On Arch it offers to install them.
ensure_deps() {
	local tools headers
	tools="$(missing_tools git go gcc pkg-config)"
	headers="$(missing_headers)"
	[[ -z "$tools$headers" ]] && return 0

	say "Missing:"
	[[ -n "$tools" ]] && say "  tools: $(tr '\n' ' ' <<<"$tools")"
	[[ -n "$headers" ]] && say "  development headers (pkg-config modules): $(tr '\n' ' ' <<<"$headers")"

	if command -v pacman >/dev/null 2>&1; then
		if ask "Run: sudo pacman -S --needed ${arch_pkgs[*]} ?"; then
			sudo pacman -S --needed "${arch_pkgs[@]}"
			[[ -z "$(missing_tools git go gcc pkg-config)$(missing_headers)" ]] || die "still missing something after pacman; see the README"
			return 0
		fi
		die "install them yourself: sudo pacman -S --needed ${arch_pkgs[*]}"
	fi
	say "This installer installs packages only on Arch. On other distributions install a C compiler,"
	say "git, Go, pkg-config and the headers above. The README has a table of package names"
	say "(Arch names are checked; Debian and Fedora names are not)."
	exit 1
}

# newest_tag prints the highest v* tag of the repository, or nothing.
newest_tag() {
	git ls-remote --tags --refs "$REPO" 'v*' 2>/dev/null | awk '{sub("refs/tags/","",$2); print $2}' | sort -V | tail -n1
}

main() {
	local PREFIX="${PREFIX:-$HOME/.local}" DESTDIR="${DESTDIR:-}"
	local bin="$DESTDIR$PREFIX/bin"
	local apps="$DESTDIR$PREFIX/share/applications"
	local lic="$DESTDIR$PREFIX/share/licenses/thundergopher"

	if [[ "${1:-}" == "uninstall" ]]; then
		rm -fv "$bin/thundergopher" "$bin/thundergopher-mcp" "$apps/thundergopher.desktop"
		rm -rfv "$lic"
		say "Removed. Your config (~/.config/thundergopher) and keyring entries are untouched."
		return 0
	fi
	if [[ $# -gt 0 ]]; then
		say "usage: install.sh [uninstall]" >&2
		return 2
	fi
	[[ "$(uname -s)" == "Linux" ]] || die "Linux only."
	[[ "$EUID" -ne 0 || "$PREFIX" != "$HOME/.local" ]] || say "Note: running as root installs into $PREFIX."

	ensure_deps

	local tmp src here=""
	tmp="$(mktemp -d)"
	trap "rm -rf '$tmp'" EXIT

	# Run from a checkout (go.mod next to this file) or fetch the source.
	if [[ -f "$SELF" && -f "$(dirname "$SELF")/go.mod" ]]; then
		here="$(cd "$(dirname "$SELF")" && pwd)"
		src="$here"
		say "Building from this checkout: $src"
	else
		local ref="${THUNDERGOPHER_REF:-}"
		[[ -n "$ref" ]] || ref="$(newest_tag)"
		[[ -n "$ref" ]] || ref="main"
		say "Fetching thundergopher $ref ..."
		git clone --quiet --depth 1 --branch "$ref" "$REPO" "$tmp/src" || die "could not fetch $ref from $REPO"
		src="$tmp/src"
	fi

	# Go version: go.mod says which one is needed.
	local need have
	need="$(awk '/^go /{print $2; exit}' "$src/go.mod")"
	have="$(go env GOVERSION | sed 's/^go//; s/[^0-9.].*//')"
	if [[ "$(printf '%s\n%s\n' "$need" "$have" | sort -V | head -n1)" != "$need" ]]; then
		die "Go $need or newer is needed (found $have)."
	fi

	say "Building (the first build takes a minute or two)..."
	# Named packages only: never "go build ./..." (it includes the legacy Wails app).
	( cd "$src"
	  go build -tags novulkan -trimpath -o "$tmp/thundergopher" ./cmd/thundergopher
	  go build -trimpath -o "$tmp/thundergopher-mcp" ./cmd/thundergopher-mcp )

	install -Dm755 "$tmp/thundergopher" "$bin/thundergopher"
	install -Dm755 "$tmp/thundergopher-mcp" "$bin/thundergopher-mcp"
	install -Dm644 "$src/packaging/aur/thundergopher.desktop" "$apps/thundergopher.desktop"
	install -Dm644 "$src/LICENSE" "$lic/LICENSE"
	install -Dm644 "$src/THIRD_PARTY_LICENSES" "$lic/THIRD_PARTY_LICENSES"

	say
	say "Installed to $DESTDIR$PREFIX:"
	say "  $bin/thundergopher"
	say "  $bin/thundergopher-mcp   (optional MCP server, off until you enable it)"
	case ":$PATH:" in
	*":$PREFIX/bin:"*) ;;
	*) say "Note: $PREFIX/bin is not on your PATH." ;;
	esac
	say "Run: thundergopher   (or thundergopher -demo to try it with fake mail)"
	say "Remove: curl -fsSL https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.sh | bash -s -- uninstall"
}

main "$@"
