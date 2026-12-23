#!/usr/bin/env bash
# check-spotlight.sh APP: does Spotlight list the app? Used by ci-macos-install.
set -uo pipefail
app="$1"
mdutil -s /
mdutil -s /System/Volumes/Data
for _ in $(seq 1 20); do
	found="$(mdfind 'kMDItemContentType == "com.apple.application-bundle"' | grep -Fx "$app")" && { echo "found: $found"; exit 0; }
	sleep 2
done
echo "not found; what Spotlight knows:"
mdls "$app"
mdfind 'kMDItemContentType == "com.apple.application-bundle"' | wc -l
mdfind 'kMDItemCFBundleIdentifier == "com.apple.Safari"'
mdfind -name thundergopher
exit 1
