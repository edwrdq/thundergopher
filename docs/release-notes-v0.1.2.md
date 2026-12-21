# thundergopher v0.1.2

Small release: the `b` key (open the message's HTML in your browser) and link opening now have a path on macOS and Windows.

## What changed

- On macOS the app runs `open`, on Windows `rundll32 url.dll,FileProtocolHandler`, on Linux still `xdg-open`. The address or file is always one argument, with no shell, and opening still needs your confirmation.
- On Windows the temp-page folder check no longer needs Unix owner and mode bits.
- **Untested:** the macOS build compiles in CI and the command lines are unit-tested, but nobody has tried this on a Mac or on Windows.

## Files

- `thundergopher-linux-x86_64.tar.gz`, built on Arch (links your system libraries; older distributions may not run it).
- `thundergopher-darwin-arm64.tar.gz` and `thundergopher-darwin-x86_64.tar.gz`, built by GitHub Actions on macOS runners. Never run by a person on a Mac.
- `thundergopher-windows-x86_64.zip`, cross-built, never run on Windows.
- Each has a `.sha256`. The checksum catches a bad download, not a tampered release.
