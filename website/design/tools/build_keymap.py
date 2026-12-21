#!/usr/bin/env python3
"""Generate src/data/keymap.generated.json from native/screens/keymap.go.

Run from website/:  python3 design/tools/build_keymap.py

Reads the `Keymap = []Bind{ {Keys: "j", Action: ActDown, Desc: "...", Native: true}, ... }`
table. Each bind becomes
  {id, keys, display, action, desc, native}
where `display` is the list of caps to draw ("g g" -> ["g","g"], "C-d" ->
["ctrl","d"]) and `id` is `keys`, with "#2", "#3"... appended when the same
`keys` string is bound more than once (C-s is: wizard, then compose).
Exits nonzero if fewer than MIN_BINDS binds are found or a line inside the
table cannot be read, so the site never ships a half-parsed key list.
"""
import json
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]  # repo root (website/design/tools/..)
SRC = ROOT / "native" / "screens" / "keymap.go"
OUT = Path(__file__).resolve().parents[2] / "src" / "data" / "keymap.generated.json"
MIN_BINDS = 30

# Go string literal (interpreted): "..." with \" and \\ escapes only.
STR = r'"((?:[^"\\]|\\.)*)"'
BIND = re.compile(
    r"^\s*\{\s*Keys:\s*" + STR + r"\s*,\s*Action:\s*(Act\w+)\s*,\s*Desc:\s*" + STR
    + r"\s*(?:,\s*Native:\s*(true|false)\s*)?\}\s*,\s*$"
)

NAMED = {"Enter": "Enter", "Escape": "Esc"}


def die(msg: str) -> None:
    print(f"build_keymap.py: ERROR: {msg}", file=sys.stderr)
    sys.exit(1)


def unquote(s: str) -> str:
    return s.replace('\\"', '"').replace("\\\\", "\\")


def display(keys: str) -> list[str]:
    caps: list[str] = []
    for k in keys.split(" "):
        if k.startswith("C-") and len(k) > 2:
            caps += ["ctrl", k[2:]]
        else:
            caps.append(NAMED.get(k, k))
    return caps


def main() -> None:
    if not SRC.is_file():
        die(f"{SRC} not found")
    lines = SRC.read_text(encoding="utf-8").splitlines()
    start = next((i for i, l in enumerate(lines) if re.match(r"^var Keymap = \[\]Bind\{", l)), None)
    if start is None:
        die("`var Keymap = []Bind{` not found")
    binds = []
    seen: dict[str, int] = {}
    closed = False
    for n, line in enumerate(lines[start + 1 :], start + 2):
        if line.strip() == "}":
            closed = True
            break
        if not line.strip() or line.strip().startswith("//"):
            continue
        m = BIND.match(line)
        if not m:
            die(f"{SRC.name}:{n}: cannot read bind: {line.strip()!r}")
        keys, action, desc, native = unquote(m[1]), m[2], unquote(m[3]), m[4] == "true"
        if not keys or not desc:
            die(f"{SRC.name}:{n}: empty keys or desc")
        seen[keys] = seen.get(keys, 0) + 1
        ident = keys if seen[keys] == 1 else f"{keys}#{seen[keys]}"
        binds.append(
            {"id": ident, "keys": keys, "display": display(keys), "action": action, "desc": desc, "native": native}
        )
    if not closed:
        die("end of the Keymap table not found")
    if len(binds) < MIN_BINDS:
        die(f"only {len(binds)} binds found, expected at least {MIN_BINDS}")
    OUT.parent.mkdir(parents=True, exist_ok=True)
    OUT.write_text(json.dumps(binds, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    print(f"build_keymap.py: {len(binds)} binds -> {OUT.relative_to(OUT.parents[2])}")


if __name__ == "__main__":
    main()
