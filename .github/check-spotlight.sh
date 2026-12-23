#!/usr/bin/env bash
# check-spotlight.sh APP: do Spotlight and Launchpad list the app? Used by ci-macos-install.
set -uo pipefail
app="$1"
# CI machines come with an old index that never picks up new files, whatever they
# are, so rebuild it first. A normal Mac does not need this.
sudo mdutil -E / /System/Volumes/Data
start=$SECONDS
while ((SECONDS - start < 300)); do # the slower Intel machines need more than a minute
	found="$(mdfind 'kMDItemContentType == "com.apple.application-bundle"' | grep -Fx "$app")" && break
	sleep 2
done
echo "waited $((SECONDS - start)) s; Spotlight knows $(mdfind 'kMDItemContentType == "com.apple.application-bundle"' | wc -l) apps"
[[ -n "$found" ]] || { echo "Spotlight does not list $app"; exit 1; }
echo "Spotlight: $found"
# Launchpad's own list. macOS 26 replaced Launchpad and has no such file.
db="$(getconf DARWIN_USER_DIR)com.apple.dock.launchpad/db/db"
if [[ -f "$db" ]]; then
	title="$(sqlite3 "$db" "select title from apps where bundleid = 'io.github.edwrdq.thundergopher'")"
	[[ "$title" == thundergopher ]] || { echo "Launchpad does not list it"; exit 1; }
	echo "Launchpad: $title"
fi
