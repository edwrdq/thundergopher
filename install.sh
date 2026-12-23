#!/usr/bin/env bash
# Install thundergopher. Linux is the supported platform; macOS is experimental
# and untested (see below). Windows has its own script, install.ps1.
#
# One line, no checkout needed:
#   curl -fsSL https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.sh | bash
# Or from a checkout:
#   ./install.sh
#
#   ./install.sh uninstall            remove what a previous run installed
#   curl -fsSL <url> | bash -s -- uninstall
#   ./install.sh app BINARY OUT.app [VERSION]   macOS: only wrap a built binary in an app
#
# Environment:
#   PREFIX=/usr/local   install system-wide (run as root); default ~/.local
#   THUNDERGOPHER_REF   git tag or branch to build from source; default is the newest v* tag
#   THUNDERGOPHER_YES=1 do not ask before installing build tools with sudo
#
# It installs bin/thundergopher, bin/thundergopher-mcp, a desktop entry and the
# licence files. It never touches your config or keyring.
# On macOS there is no desktop entry. Spotlight and Launchpad only list .app
# bundles, so the program goes in ~/Applications/thundergopher.app
# (/Applications when run as root) and bin/thundergopher is a link into it.
#
# Piped from curl it first tries the prebuilt tarball for your machine
# (linux x86_64, macOS arm64 or x86_64) from the latest GitHub release (no Go or
# compiler needed) and checks its sha256. If there is none, or it will not run
# here, it builds from source (a minute or two).
# macOS: the maintainer has no Mac, so only CI checks this there. Building needs
# Go and the Xcode command line tools (xcode-select --install). The app opens
# links and HTML with
# xdg-open on Linux and `open` on macOS (v0.1.2 or newer); the macOS path has
# compiled in CI but nobody has tried it on a Mac.
# Run from a checkout it always builds that checkout.
#   THUNDERGOPHER_FROM_SOURCE=1   skip the prebuilt tarball
# Everything is inside main(), which runs only on the last line, so a download
# cut short cannot run half a script.
set -euo pipefail

SELF="${BASH_SOURCE[0]:-}" # empty when piped from curl
RELEASE_URL="${THUNDERGOPHER_RELEASE_URL:-https://github.com/edwrdq/thundergopher/releases/latest/download}"
OS="$(uname -s)"
case "$OS-$(uname -m)" in
Linux-x86_64) ASSET="thundergopher-linux-x86_64.tar.gz" ;;
Darwin-arm64) ASSET="thundergopher-darwin-arm64.tar.gz" ;;
Darwin-x86_64) ASSET="thundergopher-darwin-x86_64.tar.gz" ;;
*) ASSET="" ;;
esac
REPO="${THUNDERGOPHER_REPO:-https://github.com/edwrdq/thundergopher.git}"

say() { printf '%s\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

# inst MODE SRC DST: like install -Dm (macOS install has no -D).
inst() { mkdir -p "$(dirname "$3")" && install -m "$1" "$2" "$3"; }

# lower_min_macos BINARY: the v0.1.1 and v0.1.2 programs are marked as needing the
# macOS of the machine that built them (15 or 26), so an app made from them would
# not open on anything older. Mark them for macOS 12, like later releases are.
lower_min_macos() {
	perl -e '
		open(my $f, "+<:raw", $ARGV[0]) or die "open: $!\n";
		read($f, my $head, 32) == 32 or die "short file\n";
		my ($magic, $ncmds) = (unpack("V5", $head))[0, 4];
		$magic == 0xfeedfacf or die "not a 64-bit Mach-O file\n";
		for (my $at = 32; $ncmds > 0; $ncmds--) {
			seek($f, $at, 0);
			read($f, my $cmd, 16) == 16 or die "short file\n";
			my ($type, $size, $platform, $min) = unpack("V4", $cmd);
			if ($type == 0x32 && $platform == 1 && $min > 0xc0000) { # LC_BUILD_VERSION, macOS, 12.0
				seek($f, $at + 12, 0);
				print $f pack("V", 0xc0000);
			}
			$at += $size;
		}
		close($f) or die "close: $!\n";
	' "$1"
}

# make_app BINARY OUT.app [VERSION]: wrap the program in a macOS app bundle.
make_app() {
	local binary="$1" out="$2" version="${3:-}"
	version="${version#v}"
	[[ "$version" =~ ^[0-9]+(\.[0-9]+)*$ ]] || version="0"
	rm -rf "$out"
	inst 755 "$binary" "$out/Contents/MacOS/thundergopher"
	cat >"$out/Contents/Info.plist" <<-EOF
	<?xml version="1.0" encoding="UTF-8"?>
	<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
	<plist version="1.0">
	<dict>
		<key>CFBundlePackageType</key><string>APPL</string>
		<key>CFBundleName</key><string>thundergopher</string>
		<key>CFBundleExecutable</key><string>thundergopher</string>
		<key>CFBundleIdentifier</key><string>io.github.edwrdq.thundergopher</string>
		<key>CFBundleShortVersionString</key><string>$version</string>
		<key>CFBundleVersion</key><string>$version</string>
		<key>LSMinimumSystemVersion</key><string>12.0</string>
		<key>NSHighResolutionCapable</key><true/>
	</dict>
	</plist>
	EOF
	# Ad-hoc signature (no Apple account): it covers the bundle, not just the binary.
	codesign --force --sign - "$out" 2>/dev/null || say "Note: could not sign $out; macOS may refuse to open it."
}

# install_program BINARY [APP] [VERSION]: put the program in place. On macOS that
# is an app bundle (APP if the release has one, else made here) plus a link in bin.
install_program() {
	local binary="$1" app="${2:-}" version="${3:-}"
	if [[ "$OS" != "Darwin" ]]; then
		inst 755 "$binary" "$bin/thundergopher"
		return
	fi
	local out="$DESTDIR$macapp"
	mkdir -p "$(dirname "$out")" "$bin"
	if [[ -n "$app" && -d "$app" ]]; then
		rm -rf "$out"
		cp -R "$app" "$out"
	else
		lower_min_macos "$binary" || say "Note: the app may not open on this version of macOS."
		make_app "$binary" "$out" "$version"
	fi
	ln -sfn "$macapp/Contents/MacOS/thundergopher" "$bin/thundergopher"
	# Spotlight finds new apps by itself; this only makes it quicker.
	if [[ -z "$DESTDIR" ]]; then
		/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -f "$out" >/dev/null 2>&1 || true
		mdimport "$out" >/dev/null 2>&1 || true
	fi
}

# sha_check FILE.sha256: verify, inside the file's own directory.
sha_check() {
	if command -v sha256sum >/dev/null 2>&1; then sha256sum --quiet -c "$1"
	else shasum -a 256 -c "$1" >/dev/null; fi
}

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
	if [[ "$OS" == "Darwin" ]]; then
		local m
		m="$(missing_tools git go)"
		[[ -z "$m" ]] || die "missing: $(tr '\n' ' ' <<<"$m"). Install Go (https://go.dev/dl) and git, then run this again."
		xcode-select -p >/dev/null 2>&1 || die "the Xcode command line tools are needed: run xcode-select --install, then this again."
		return 0
	fi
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
	[[ -n "$ASSET" ]] || { say "No prebuilt binary for $OS $(uname -m); building from source."; return 1; }
	command -v curl >/dev/null 2>&1 || { say "curl not found; building from source."; return 1; }
	command -v sha256sum >/dev/null 2>&1 || command -v shasum >/dev/null 2>&1 || { say "no sha256 tool found; building from source."; return 1; }

	say "Downloading the latest release ..."
	curl -fsSL -o "$dir/$ASSET" "$RELEASE_URL/$ASSET" 2>/dev/null \
		&& curl -fsSL -o "$dir/$ASSET.sha256" "$RELEASE_URL/$ASSET.sha256" 2>/dev/null \
		|| { say "No prebuilt release found; building from source."; return 1; }
	# The checksum comes from the same place as the file: it catches a damaged
	# download, not a compromised release.
	( cd "$dir" && sha_check "$ASSET.sha256" ) 2>/dev/null \
		|| { say "Checksum did not match; building from source."; return 1; }

	mkdir "$dir/rel" && tar -xzf "$dir/$ASSET" -C "$dir/rel" --no-same-owner \
		|| { say "Could not unpack the release; building from source."; return 1; }
	local f
	for f in bin/thundergopher bin/thundergopher-mcp LICENSE THIRD_PARTY_LICENSES; do
		[[ -f "$dir/rel/$f" ]] || { say "Release tarball is missing $f; building from source."; return 1; }
	done
	# A prebuilt binary needs the system libraries it was linked against.
	if [[ "$OS" == "Linux" ]] && command -v ldd >/dev/null 2>&1 && ldd "$dir/rel/bin/thundergopher" 2>&1 | grep -q "not found"; then
		say "The prebuilt binary needs libraries this system lacks:"
		ldd "$dir/rel/bin/thundergopher" 2>&1 | grep "not found" | sed 's/^/  /'
		say "Building from source instead."
		return 1
	fi
	chmod +x "$dir/rel/bin/thundergopher" "$dir/rel/bin/thundergopher-mcp"
	install_program "$dir/rel/bin/thundergopher" "$dir/rel/thundergopher.app"
	inst 755 "$dir/rel/bin/thundergopher-mcp" "$bin/thundergopher-mcp"
	[[ "$OS" != "Linux" ]] || inst 644 "$dir/rel/thundergopher.desktop" "$apps/thundergopher.desktop"
	inst 644 "$dir/rel/LICENSE" "$lic/LICENSE"
	inst 644 "$dir/rel/THIRD_PARTY_LICENSES" "$lic/THIRD_PARTY_LICENSES"
	return 0
}

# report prints where things went.
report() {
	local prefix="$1" bin="$2"
	say
	say "Installed to $DESTDIR$prefix:"
	[[ "$OS" != "Darwin" ]] || say "  $DESTDIR$macapp   (open it from Spotlight or Launchpad)"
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
	local macapp="$HOME/Applications/thundergopher.app"
	[[ "$EUID" -ne 0 ]] || macapp="/Applications/thundergopher.app"

	if [[ "${1:-}" == "app" ]]; then
		[[ "$OS" == "Darwin" ]] || die "app bundles are made on macOS."
		[[ $# -ge 3 && -f "$2" && "$3" == *.app ]] || die "usage: install.sh app BINARY OUT.app [VERSION]"
		make_app "$2" "$3" "${4:-}"
		return 0
	fi

	if [[ "${1:-}" == "uninstall" ]]; then
		rm -fv "$bin/thundergopher" "$bin/thundergopher-mcp" "$apps/thundergopher.desktop"
		rm -rfv "$lic"
		if [[ "$OS" == "Darwin" && -d "$DESTDIR$macapp" ]]; then
			rm -rf "$DESTDIR$macapp"
			say "$DESTDIR$macapp"
		fi
		say "Removed. Your config (~/.config/thundergopher) and keyring entries are untouched."
		return 0
	fi
	if [[ $# -gt 0 ]]; then
		say "usage: install.sh [uninstall | app BINARY OUT.app [VERSION]]" >&2
		return 2
	fi
	[[ "$OS" == "Linux" || "$OS" == "Darwin" ]] || die "Linux and macOS only here; on Windows use install.ps1."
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

	install_program "$tmp/thundergopher" "" "$(git -C "$src" describe --tags --abbrev=0 --match 'v*' 2>/dev/null || true)"
	inst 755 "$tmp/thundergopher-mcp" "$bin/thundergopher-mcp"
	[[ "$OS" != "Linux" ]] || inst 644 "$src/packaging/aur/thundergopher.desktop" "$apps/thundergopher.desktop"
	inst 644 "$src/LICENSE" "$lic/LICENSE"
	inst 644 "$src/THIRD_PARTY_LICENSES" "$lic/THIRD_PARTY_LICENSES"

	report "$PREFIX" "$bin"
}

main "$@"
