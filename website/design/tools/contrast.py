#!/usr/bin/env python3
"""Print WCAG contrast ratios for the site's text/background pairs.

Reads the theme JSON files from native/theme/themes. Usage:
    python3 website/design/tools/contrast.py [theme ...]
Default: gruvbox-dark gruvbox-light.

    python3 website/design/tools/contrast.py --check
Checks every theme (all pairs in USED, with the effective --label-ink that
build_themes.py emits). Exit 1 if a site-derived pair (label-ink) is below its
minimum; pairs made only of official palette tokens are listed as "palette
limits" and do not change the exit code.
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

def all_themes():
    return sorted(p.stem for p in THEMES.glob("*.json"))


def lerp(a, b, t):
    """Channel-wise sRGB interpolation, t=0 -> a, t=1 -> b."""
    a, b = a.lstrip("#"), b.lstrip("#")
    return "#" + "".join(
        f"{round(int(a[i:i + 2], 16) * (1 - t) + int(b[i:i + 2], 16) * t):02X}"
        for i in (0, 2, 4))


LABEL_INK_MIN = 4.6  # generator target; AA is 4.5


def label_ink(t):
    """(value, overridden). Base value is the site CSS mix; if it is below
    LABEL_INK_MIN on bg-4 or hover, mix further toward text-2, then text-1."""
    base = mix(t["label-color"], t["text-3"])
    def ok(c):
        return min(ratio(c, t["bg-4"]), ratio(c, t["hover"])) >= LABEL_INK_MIN
    if ok(base):
        return base, False
    best = base
    for target in (t["text-2"], t["text-1"]):
        for step in range(1, 101):
            c = lerp(base, target, step / 100)
            if ok(c):
                return c, True
        best = target
    return best, True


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


def effective(name):
    t = load(name)
    t["label-ink"], t["_overridden"] = label_ink(t)
    return t


def report(names):
    for name in names:
        t = effective(name)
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


def check():
    derived, limits = [], []
    rows = []
    for name in all_themes():
        t = effective(name)
        worst = {}
        for fg, bg, where, need in USED:
            r = ratio(t[fg], t[bg])
            key = f"{fg} on {bg}"
            worst[key] = r
            if r < need:
                # label-ink is site-derived, unless even text-1 (the strongest
                # colour the palette offers) fails on that background.
                is_derived = fg == "label-ink" and ratio(t["text-1"], t[bg]) >= need
                item = (name, f"{key}" + ("" if fg != "label-ink" else " (text-1 too)"), r, need)
                target = derived if is_derived else limits
                if item not in target:
                    target.append(item)
        rows.append((name, t, worst))
    cols = ["text-1 on bg-4", "text-2 on bg-4", "text-3 on bg-4", "label-ink on bg-4",
            "label-ink on hover", "text-2 on bg-3", "text-3 on bg-3", "text-1 on active",
            "border-hover on bg-3"]
    short = ["t1/b4", "t2/b4", "t3/b4", "ink/b4", "ink/hov", "t2/b3", "t3/b3", "t1/act", "ring/b3"]
    print(f"{'theme':22}" + "".join(f"{c:>8}" for c in short) + "  label-ink")
    for name, t, worst in rows:
        note = f"override {t['label-ink']}" if t["_overridden"] else "css mix"
        print(f"{name:22}" + "".join(f"{worst[c]:8.2f}" for c in cols) + f"  {note}")
    print("\nminimums: 4.5 text, 3.0 ring/graphics (ink needs >= 4.5; generator targets 4.6)")
    if limits:
        print(f"\nPALETTE LIMITS ({len(limits)}): official tokens only, not changed")
        for name, key, r, need in limits:
            print(f"  {name:22} {key:28} {r:5.2f} < {need}")
    if derived:
        print(f"\nSITE-DERIVED FAILURES ({len(derived)})")
        for name, key, r, need in derived:
            print(f"  {name:22} {key:28} {r:5.2f} < {need}")
        return 1
    print("\nsite-derived pairs: all pass")
    return 0


if __name__ == "__main__":
    args = sys.argv[1:]
    if "--check" in args:
        sys.exit(check())
    report(args or ["gruvbox-dark", "gruvbox-light"])
