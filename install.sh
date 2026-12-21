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
#   THUNDERGOPHER_REF   git tag or branch to build from source; default is the newest v* tag
#   THUNDERGOPHER_YES=1 do not ask before installing build tools with sudo
#
# It installs bin/thundergopher, bin/thundergopher-mcp, a desktop entry and the
# licence files. It never touches your config or keyring.
#
# Piped from curl on x86_64 it first tries the prebuilt tarball from the latest
# GitHub release (no Go or compiler needed) and checks its sha256. If there is
# none, or it will not run here, it builds from source (a minute or two).
# Run from a checkout it always builds that checkout.
#   THUNDERGOPHER_FROM_SOURCE=1   skip the prebuilt tarball
# Everything is inside main(), which runs only on the last line, so a download
# cut short cannot run half a script.
set -euo pipefail

SELF="${BASH_SOURCE[0]:-}" # empty when piped from curl
RELEASE_URL="${THUNDERGOPHER_RELEASE_URL:-https://github.com/edwrdq/thundergopher/releases/latest/download}"
ASSET="thundergopher-linux-x86_64.tar.gz"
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

# try_release installs the prebuilt tarball. Returns non-zero (after saying why)
# when it cannot, and the caller then builds from source.
try_release() {
	local dir="$1" bin="$2" apps="$3" lic="$4"
	[[ "$(uname -m)" == "x86_64" ]] || { say "No prebuilt binary for $(uname -m); building from source."; return 1; }
	command -v curl >/dev/null 2>&1 || { say "curl not found; building from source."; return 1; }
	command -v sha256sum >/dev/null 2>&1 || { say "sha256sum not found; building from source."; return 1; }

	say "Downloading the latest release ..."
	curl -fsSL -o "$dir/$ASSET" "$RELEASE_URL/$ASSET" 2>/dev/null \
		&& curl -fsSL -o "$dir/$ASSET.sha256" "$RELEASE_URL/$ASSET.sha256" 2>/dev/null \
		|| { say "No prebuilt release found; building from source."; return 1; }
	# The checksum comes from the same place as the file: it catches a damaged
	# download, not a compromised release.
	( cd "$dir" && sha256sum --quiet -c "$ASSET.sha256" ) 2>/dev/null \
		|| { say "Checksum did not match; building from source."; return 1; }

	mkdir "$dir/rel" && tar -xzf "$dir/$ASSET" -C "$dir/rel" --no-same-owner \
		|| { say "Could not unpack the release; building from source."; return 1; }
	local f
	for f in bin/thundergopher bin/thundergopher-mcp thundergopher.desktop LICENSE THIRD_PARTY_LICENSES; do
		[[ -f "$dir/rel/$f" ]] || { say "Release tarball is missing $f; building from source."; return 1; }
	done
	# A prebuilt binary needs the system libraries it was linked against.
	if command -v ldd >/dev/null 2>&1 && ldd "$dir/rel/bin/thundergopher" 2>&1 | grep -q "not found"; then
		say "The prebuilt binary needs libraries this system lacks:"
		ldd "$dir/rel/bin/thundergopher" 2>&1 | grep "not found" | sed 's/^/  /'
		say "Building from source instead."
		return 1
	fi
	chmod +x "$dir/rel/bin/thundergopher" "$dir/rel/bin/thundergopher-mcp"
	install -Dm755 "$dir/rel/bin/thundergopher" "$bin/thundergopher"
	install -Dm755 "$dir/rel/bin/thundergopher-mcp" "$bin/thundergopher-mcp"
	install -Dm644 "$dir/rel/thundergopher.desktop" "$apps/thundergopher.desktop"
	install -Dm644 "$dir/rel/LICENSE" "$lic/LICENSE"
	install -Dm644 "$dir/rel/THIRD_PARTY_LICENSES" "$lic/THIRD_PARTY_LICENSES"
	return 0
}

# report prints where things went.
report() {
	local prefix="$1" bin="$2"
	say
	say "Installed to $DESTDIR$prefix:"
	say "  $bin/thundergopher"
	say "  $bin/thundergopher-mcp   (optional MCP server, off until you enable it)"
	case ":$PATH:" in
	*":$prefix/bin:"*) ;;
	*) say "Note: $prefix/bin is not on your PATH." ;;
	esac
	say "Run: thundergopher   (or thundergopher -demo to try it with fake mail)"
	say "Remove: curl -fsSL https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.sh | bash -s -- uninstall"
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

	local tmp src here=""
	tmp="$(mktemp -d)"
	trap "rm -rf '$tmp'" EXIT

	local checkout=0
	[[ -f "$SELF" && -f "$(dirname "$SELF")/go.mod" ]] && checkout=1
	if ((checkout == 0)) && [[ "${THUNDERGOPHER_FROM_SOURCE:-}" != "1" ]]; then
		if try_release "$tmp" "$bin" "$apps" "$lic"; then
			report "$PREFIX" "$bin"
			return 0
		fi
	fi

	ensure_deps

	# Run from a checkout (go.mod next to this file) or fetch the source.
	if ((checkout)); then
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

	report "$PREFIX" "$bin"
}

main "$@"
