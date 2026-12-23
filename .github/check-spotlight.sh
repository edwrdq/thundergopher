#!/usr/bin/env bash
# check-spotlight.sh APP: do Spotlight and Launchpad list the app? Used by ci-macos-install.
set -uo pipefail
app="$1"
# CI machines come with an old index that never picks up new files, whatever they
# are, so rebuild it first. A normal Mac does not need this.
sudo mdutil -E / /System/Volumes/Data
# The control is one of Apple's own apps, copied next to ours. If Spotlight misses
# that too, the machine's index is at fault and says nothing about our app.
control="$(dirname "$app")/SpotlightControl.app"
cp -R /System/Applications/Calculator.app "$control"
apps() { mdfind 'kMDItemContentType == "com.apple.application-bundle"'; }
start=$SECONDS found=""
while ((SECONDS - start < 150)); do
	found="$(apps | grep -Fx "$app")" && break
	sleep 2
done
echo "waited $((SECONDS - start)) s; Spotlight knows $(apps | wc -l) apps"
if [[ -z "$found" ]]; then
	if apps | grep -Fxq "$control"; then echo "Spotlight lists the control but not $app"; exit 1; fi
	echo "::warning::Spotlight check inconclusive: this machine's index misses Apple's own app in the same folder"
	exit 0
fi
echo "Spotlight: $found"
# Launchpad's own list. macOS 26 replaced Launchpad and has no such file.
db="$(getconf DARWIN_USER_DIR)com.apple.dock.launchpad/db/db"
if [[ -f "$db" ]]; then
	title="$(sqlite3 "$db" "select title from apps where bundleid = 'io.github.edwrdq.thundergopher'")"
	[[ "$title" == thundergopher ]] || { echo "Launchpad does not list it"; exit 1; }
	echo "Launchpad: $title"
fi
