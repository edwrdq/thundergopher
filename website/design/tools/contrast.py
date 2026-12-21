#!/usr/bin/env python3
"""Print WCAG contrast ratios for the site's text/background pairs.

Reads the theme JSON files from native/theme/themes. Usage:
    python3 website/design/tools/contrast.py [theme ...]
Default: gruvbox-dark gruvbox-light.
"""
import json
import sys
from pathlib import Path

THEMES = Path(__file__).resolve().parents[3] / "native" / "theme" / "themes"


def lum(hexv):
    h = hexv.lstrip("#")
    r, g, b = (int(h[i:i + 2], 16) / 255 for i in (0, 2, 4))
    f = lambda c: c / 12.92 if c <= 0.03928 else ((c + 0.055) / 1.055) ** 2.4
    return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b)


def ratio(a, b):
    la, lb = sorted((lum(a), lum(b)), reverse=True)
    return (la + 0.05) / (lb + 0.05)


def load(name):
    t = json.loads((THEMES / f"{name}.json").read_text())
    toks = dict(t.get("tokens", {}))
    if "base" in t:
        base = load(t["base"])
        base.update(toks)
        toks = base
    return toks


FG = ["text-1", "text-2", "text-3", "text-4", "text-5", "label-color",
      "accent", "red", "border", "border-hover"]
BG = ["bg-4", "bg-3", "hover", "active"]

def mix(a, b, p=0.5):
    """color-mix(in srgb, a p, b): channel-wise on gamma-encoded values."""
    a, b = a.lstrip("#"), b.lstrip("#")
    return "#" + "".join(
        f"{round(int(a[i:i + 2], 16) * p + int(b[i:i + 2], 16) * (1 - p)):02X}"
        for i in (0, 2, 4))


# The pairs the site actually uses: (fg, bg, where, minimum)
USED = [
    ("text-1", "bg-4", "headings, strong text in panels", 4.5),
    ("text-2", "bg-4", "body text in panels", 4.5),
    ("text-3", "bg-4", "dim text in panels (subjects, quotes)", 4.5),
    ("label-ink", "bg-4", "panel labels, times, key names", 4.5),
    ("text-1", "bg-3", "headings on the page", 4.5),
    ("text-2", "bg-3", "page copy, nav, status line", 4.5),
    ("text-3", "bg-3", "heading second clause, footer meta", 4.5),
    ("text-1", "active", "mode block, current nav, primary button", 4.5),
    ("text-2", "hover", "body text in band panels / hovered rows", 4.5),
    ("text-3", "hover", "dim text in band panels", 4.5),
    ("label-ink", "hover", "labels of panels inside band sections", 4.5),
    ("text-1", "active", "unread badge number (mock)", 4.5),
    ("bg-4", "text-1", "text selection", 4.5),
    ("accent", "bg-4", "unread bar, star, bolt: graphics only (3:1)", 3.0),
    ("border-hover", "bg-3", "focus ring on the page (non-text, 3:1)", 3.0),
    ("border-hover", "bg-4", "focus ring / active border in panels (3:1)", 3.0),
]

for name in sys.argv[1:] or ["gruvbox-dark", "gruvbox-light"]:
    t = load(name)
    t["label-ink"] = mix(t["label-color"], t["text-3"])
    print(f"\n{name}  (AA: 4.5 normal text, 3.0 large text / UI borders)")
    print(f"{'':14}" + "".join(f"{b:>9}" for b in BG))
    for f in FG:
        cells = []
        for b in BG:
            r = ratio(t[f], t[b])
            mark = "" if r >= 4.5 else ("~" if r >= 3 else "!")
            cells.append(f"{r:7.2f}{mark:<2}")
        print(f"{f:14}" + "".join(cells))
    print("\n  pairs used by the site:")
    for fg, bg, where, need in USED:
        r = ratio(t[fg], t[bg])
        ok = "ok  " if r >= need else "FAIL"
        print(f"  {ok} {r:5.2f}  {fg:>12} on {bg:<7} {where}")
print("\n'~' = passes 3:1 only (large text, UI); '!' = below 3:1")
