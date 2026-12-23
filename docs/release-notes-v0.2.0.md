# thundergopher v0.2.0

HTML mail inside the app, and an optional CPU renderer on Linux.

## What is new

- `H` shows the open message's HTML in the reader, drawn by the app without a browser engine. Plain text stays the default, a setting can change that, and `b` still opens the browser. Limits: one font, no text selection there, and pictures attached to a message (`cid:`) show their alt text. See `docs/html-view.md`.
- Pictures from the internet can be loaded in the HTML view. **Off by default:** loading them tells the sender that you opened the mail, when, and from which IP address. Junk folders never load them. Pictures the mail hides are left out, but not every tracking pixel can be recognised.
- The setup wizard has a new "reading" step with both switches. They are in the settings too.
- `THUNDERGOPHER_RENDERER=cpu` draws the window on the CPU instead of the GPU. Linux only, optional, off by default. It took less memory in our measurements, and more CPU time for scrolling a message at full screen. It has not been checked on a real screen yet. See `docs/cpu-renderer.md`.

## What changed

- The app keeps less text it no longer shows, so memory grows less when you open many messages.
- A reply or a stored draft no longer replaces a message you are writing that is not on screen.
- Two settings changed right after each other no longer undo one another.
- A message that finished loading could stay invisible until the next key or mouse event. Fixed.
- macOS: the installer and the archives now give you `thundergopher.app`, so Spotlight and Launchpad find it. Built for macOS 12 and newer. Run the installer again to fix an existing install.

## Files

- `thundergopher-linux-x86_64.tar.gz`, built on Arch (links your system libraries; older distributions may not run it).
- `thundergopher-darwin-arm64.tar.gz` and `thundergopher-darwin-x86_64.tar.gz`, built by GitHub Actions on macOS runners and not notarized by Apple. CI checks the install; no person has run it on a Mac.
- `thundergopher-windows-x86_64.zip`, cross-built, never run on Windows.
- Each has a `.sha256`. The checksum catches a bad download, not a tampered release.
