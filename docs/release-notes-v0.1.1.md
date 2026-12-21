# thundergopher v0.1.1

Install scripts, screenshots and a rewritten README. The app itself is the same as v0.1.0 apart from the slim title bar added just before.

## What is new

- **Quick install on Linux:** `curl -fsSL https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.sh | bash` downloads the prebuilt x86_64 binary from this release, checks its sha256 and installs to `~/.local`. If it cannot use the binary it builds from source.
- **Experimental, untested:** macOS in `install.sh` and a Windows `install.ps1` (`irm ... | iex`). Nobody has run them on those systems, and the `b` key and links do not open there yet.
- Demo-mode screenshots in the README.
- `docs/mcp.md` records one tested MCP client (opencode) and a real draft created with it.

## Files

- `thundergopher-linux-x86_64.tar.gz` (built on Arch; it links your system libraries, so older distributions may not run it) and its `.sha256`.
- `thundergopher-windows-x86_64.zip` (cross-built, never run on Windows) and its `.sha256`.
- There is no macOS binary: the Mac build needs a Mac. `install.sh` builds from source there.

The checksum catches a bad download, not a tampered release. See the README for the limits.
