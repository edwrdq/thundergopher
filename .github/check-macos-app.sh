#!/usr/bin/env bash
# check-macos-app.sh APP: is this a valid app bundle that opens? Used by ci-macos-install.
set -euxo pipefail
app="$1"
plutil -lint "$app/Contents/Info.plist"
plutil -p "$app/Contents/Info.plist"
codesign --verify --deep --strict "$app"
test "$(readlink ~/.local/bin/thundergopher)" = "$app/Contents/MacOS/thundergopher"
help="$(~/.local/bin/thundergopher -h 2>&1)" # captured first: grep -q would close the pipe early
grep -q -- -demo <<<"$help"
vtool -show-build "$app/Contents/MacOS/thundergopher"
# Open it the way Finder, Launchpad and Spotlight do. It must still run after 5 s.
open -a "$app" --args -demo
sleep 5
pgrep -fl "$app/Contents/MacOS/thundergopher"
screencapture -x window.png || true
pkill -f "$app/Contents/MacOS/thundergopher"
