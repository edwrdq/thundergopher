#!/usr/bin/env python3
"""Generate the thundergopher wordmarks, favicon and Open Graph SVG.

All text is converted to outlines from DM Mono (SIL OFL) with fontTools, so
the SVGs render without the font installed. Run from anywhere:

    python3 website/design/tools/build_art.py
    rsvg-convert -w 1200 -h 630 website/design/og.svg -o website/public/og.png

Outputs:
    website/design/wordmarks/wordmark-{a,b,c}.svg   (fill="currentColor")
    website/public/favicon.svg                       (light/dark inside the SVG)
    website/design/og.svg                            (1200x630, gruvbox dark)
    website/src/components/shell/wordmark-path.ts    (path data of the default
                                                      wordmark for inline use)
"""
import re
from pathlib import Path

from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.pens.transformPen import TransformPen
from fontTools.ttLib import TTFont

HERE = Path(__file__).resolve().parent
WEB = HERE.parent.parent
REPO = WEB.parent
FONTS = REPO / "native" / "fonts" / "fontdata"

_fonts = {}


def font(weight):
    if weight not in _fonts:
        f = TTFont(FONTS / f"DMMono-{weight}.ttf")
        _fonts[weight] = (f, f.getGlyphSet(), f.getBestCmap())
    return _fonts[weight]


def fmt(v):
    s = f"{v:.1f}".rstrip("0").rstrip(".")
    return "0" if s in ("-0", "") else s


class RoundPen(SVGPathPen):
    """SVGPathPen with short number formatting."""

    def __init__(self, glyphSet):
        super().__init__(glyphSet, ntos=fmt)


def text_path(text, x, y, size, weight="Medium"):
    """Return SVG path data for text, baseline at (x, y), font size in px.

    DM Mono is monospaced (600/1000 em advance), no kerning is applied.
    """
    f, gs, cm = font(weight)
    upm = f["head"].unitsPerEm
    s = size / upm
    pen = RoundPen(gs)
    cx = x
    for ch in text:
        if ch == " ":
            cx += 600 * s
            continue
        name = cm[ord(ch)]
        tp = TransformPen(pen, (s, 0, 0, -s, cx, y))
        gs[name].draw(tp)
        cx += gs[name].width * s
    return pen.getCommands()


def text_width(text, size):
    return len(text) * 0.6 * size


# Lightning bolt, unit box (x right, y down). Original shape.
BOLT = [(0.60, 0.00), (0.16, 0.57), (0.46, 0.57), (0.32, 1.00),
        (0.86, 0.38), (0.55, 0.38), (0.80, 0.00)]


def bolt(x, y, w, h):
    pts = [(x + px * w, y + py * h) for px, py in BOLT]
    return "M" + "L".join(f"{fmt(a)} {fmt(b)}" for a, b in pts) + "Z"


def rect(x, y, w, h):
    return f"M{fmt(x)} {fmt(y)}h{fmt(w)}v{fmt(h)}h{fmt(-w)}Z"


def rrect(x, y, w, h, r):
    """Rounded rectangle, clockwise."""
    return (f"M{fmt(x + r)} {fmt(y)}H{fmt(x + w - r)}"
            f"Q{fmt(x + w)} {fmt(y)} {fmt(x + w)} {fmt(y + r)}V{fmt(y + h - r)}"
            f"Q{fmt(x + w)} {fmt(y + h)} {fmt(x + w - r)} {fmt(y + h)}H{fmt(x + r)}"
            f"Q{fmt(x)} {fmt(y + h)} {fmt(x)} {fmt(y + h - r)}V{fmt(y + r)}"
            f"Q{fmt(x)} {fmt(y)} {fmt(x + r)} {fmt(y)}Z")


def rrect_ccw(x, y, w, h, r):
    """Rounded rectangle, counter-clockwise (a hole under nonzero fill)."""
    return (f"M{fmt(x + r)} {fmt(y)}Q{fmt(x)} {fmt(y)} {fmt(x)} {fmt(y + r)}"
            f"V{fmt(y + h - r)}Q{fmt(x)} {fmt(y + h)} {fmt(x + r)} {fmt(y + h)}"
            f"H{fmt(x + w - r)}Q{fmt(x + w)} {fmt(y + h)} {fmt(x + w)} {fmt(y + h - r)}"
            f"V{fmt(y + r)}Q{fmt(x + w)} {fmt(y)} {fmt(x + w - r)} {fmt(y)}Z")


def svg(w, h, body, title, extra=""):
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {fmt(w)} {fmt(h)}" '
            f'width="{fmt(w)}" height="{fmt(h)}" role="img" aria-label="{title}"{extra}>\n'
            f"<title>{title}</title>\n{body}\n</svg>\n")


# ---------------------------------------------------------------- wordmarks
# Common scale: font size 100 => x-height 50, ascender 72, descender -23.
SIZE = 100
WORD = "thundergopher"


def wordmark_a():
    """Labeled panel: the word is the label cut into a panel's top border."""
    t = 9            # border thickness (about one DM Mono Medium stem)
    line_y = 25      # border centre, at mid x-height (baseline is y=0)
    pad = 14         # gap between border and the label text
    inset = 22       # border run before the label (the app's label inset)
    drop = 64        # how far the side ticks run below the border
    tx = t + inset + pad
    tw = text_width(WORD, SIZE)
    W = tx + tw + pad + inset + t
    top = 74         # ascender clearance
    by = top  # baseline in SVG coords
    ly = by - line_y - t / 2  # top of border stroke
    H = ly + drop + t + 1
    parts = [
        text_path(WORD, tx - 4, by, SIZE),
        rect(0, ly, t + inset, t),                    # border, left run
        rect(0, ly, t, drop + t),                     # left side tick
        rect(tx + tw + pad - 4, ly, inset + t + 4, t),  # border, right run
        rect(W - t, ly, t, drop + t),                 # right side tick
    ]
    d = "".join(parts)
    return W, H, f'<path fill="currentColor" d="{d}"/>'


def wordmark_b():
    """Keycap: a bolt on a keycap, then the word."""
    k = 80           # keycap size
    top = 74
    by = top
    ky = by - 72 + 1  # keycap top aligned to the ascender
    kx = 0
    wall, lip, r = 7, 14, 14
    outer = rrect(kx, ky, k, k, r)
    inner = rrect_ccw(kx + wall, ky + wall, k - 2 * wall, k - wall - lip, r - 6)
    b = bolt(kx + 18, ky + 14, 44, 46)
    tx = k + 26
    tw = text_width(WORD, SIZE)
    W = tx + tw - 4
    H = top + 27
    d = outer + inner + b + text_path(WORD, tx - 6, by, SIZE)
    return W, H, f'<path fill="currentColor" d="{d}"/>'


def wordmark_c_parts():
    """Ligature: a bolt takes one monospace cell between thunder and gopher.

    Returns (width, height, word_path, bolt_path). The bolt is separate so
    the site can colour it with --accent.
    """
    top = 74
    by = top
    first, second = "thunder", "gopher"
    cell = 0.6 * SIZE
    word = text_path(first, -6, by, SIZE)
    bx = -6 + len(first) * cell
    b = bolt(bx + 4, by - 72, cell - 8, 72 + 23)
    word += text_path(second, bx + cell, by, SIZE)
    W = bx + cell + len(second) * cell - 6
    H = top + 27
    return W, H, word, b


def wordmark_c():
    W, H, word, b = wordmark_c_parts()
    body = (f'<path class="tg-word" fill="currentColor" d="{word}"/>\n'
            f'<path class="tg-bolt" fill="currentColor" d="{b}"/>')
    return W, H, body


# ---------------------------------------------------------------- favicon
def favicon():
    # 32x32: a labeled panel whose label is a bolt cut into the top border.
    frame = (rect(3, 8, 6, 3) + rect(21, 8, 8, 3) + rect(3, 8, 3, 21)
             + rect(26, 8, 3, 21) + rect(3, 26, 26, 3))
    body = (
        "<style>"
        ".f{fill:#DDC7A1}.b{fill:#D8A657}.p{fill:#32302F}"
        "@media (prefers-color-scheme: light){"
        ".f{fill:#654735}.b{fill:#B47109}.p{fill:#FBF1C7}}"
        "</style>\n"
        f'<path class="p" d="{rect(6, 11, 20, 15)}"/>\n'
        f'<path class="f" d="{frame}"/>\n'
        # two mail rows with an unread bar
        f'<path class="b" d="{rect(8, 15, 2, 3)}"/>\n'
        f'<path class="f" d="{rect(12, 15, 11, 1.5) + rect(12, 20, 8, 1.5)}"/>\n'
        f'<path class="b" d="{bolt(9.5, 1, 11, 14)}"/>'
    )
    return svg(32, 32, body, "thundergopher")


# ---------------------------------------------------------------- og image
G = {
    "text1": "#FBF1C7", "text2": "#EBDBB2", "text3": "#DDC7A1",
    "text4": "#928374", "bg3": "#5A524C", "bg4": "#32302F",
    "active": "#45403D", "border": "#928374", "borderh": "#DDC7A1",
    "accent": "#D8A657", "a1": "#EA6962", "a2": "#A9B665", "a4": "#7DAEA3",
}


def labeled_panel(x, y, w, h, label, color, label_color, t=3, size=22,
                  inset=16, pad=8, bg=None):
    """A panel border with a text label cut into the top edge."""
    lw = text_width(label, size)
    out = []
    if bg:
        out.append(f'<path fill="{bg}" d="{rect(x, y, w, h)}"/>')
    gap_l = x + inset
    gap_r = gap_l + pad * 2 + lw
    border = (rect(x, y, gap_l - x, t) + rect(gap_r, y, x + w - gap_r, t)
              + rect(x, y, t, h) + rect(x + w - t, y, t, h)
              + rect(x, y + h - t, w, t))
    out.append(f'<path fill="{color}" d="{border}"/>')
    out.append(f'<path fill="{label_color}" d="'
               f'{text_path(label, gap_l + pad, y + t / 2 + size * 0.25, size)}"/>')
    return "\n".join(out)


def site_version():
    """The version in src/data/site.ts, so the card cannot fall behind."""
    m = re.search(r"version: '(v[\d.]+)'", (WEB / "src" / "data" / "site.ts").read_text())
    if not m:
        raise SystemExit("build_art.py: no version in src/data/site.ts")
    return m[1]


def og():
    W, H = 1200, 630
    o = [f'<path fill="{G["bg3"]}" d="{rect(0, 0, W, H)}"/>']
    # main panel
    px, py, pw, ph = 48, 52, 1104, 470
    o.append(labeled_panel(px, py, pw, ph, f"{site_version()} · MIT", G["borderh"],
                           G["borderh"], bg=G["bg4"]))
    # default wordmark (C), scaled, bolt in the accent colour
    ww, wh, word, bd = wordmark_c_parts()
    scale = round(900 / ww, 4)
    o.append(f'<g transform="translate(100 120) scale({scale})">'
             f'<path fill="{G["text1"]}" d="{word}"/>'
             f'<path fill="{G["accent"]}" d="{bd}"/></g>')
    ty = 120 + wh * scale + 70
    o.append(f'<path fill="{G["text2"]}" d="'
             f'{text_path("aiming to be the lightest", 100, ty, 40, "Light")}"/>')
    o.append(f'<path fill="{G["text2"]}" d="'
             f'{text_path("fully themeable email client", 100, ty + 52, 40, "Light")}"/>')
    # facts row, separated by thin bars
    facts = ["native go + gio", "imap / smtp", "keyboard driven", "22 themes"]
    fx, fy, fs = 100, ty + 128, 22
    for i, f in enumerate(facts):
        o.append(f'<path fill="{G["text3"]}" d="{text_path(f, fx, fy, fs, "Regular")}"/>')
        fx += text_width(f, fs)
        if i < len(facts) - 1:
            o.append(f'<path fill="{G["border"]}" d="{rect(fx + 16, fy - 18, 2, 24)}"/>')
            fx += 34
    # mail-row motif on the right: three rows with unread bars
    rx, ry = 884, ty - 34
    rows = [("Grace Hopper", True), ("Alan Turing", True), ("Ada Lovelace", False)]
    for i, (name, unread) in enumerate(rows):
        yy = ry + i * 50
        if i == 1:
            o.append(f'<path fill="{G["active"]}" d="{rect(rx - 14, yy - 26, 236, 44)}"/>')
        if unread:
            o.append(f'<path fill="{G["accent"]}" d="{rect(rx - 14, yy - 26, 4, 44)}"/>')
        o.append(f'<path fill="{G["text1"] if unread else G["text3"]}" d="'
                 f'{text_path(name, rx + 6, yy - 4, 18, "Medium" if unread else "Light")}"/>')
        o.append(f'<path fill="{G["text4"]}" d="{rect(rx + 6, yy + 6, 180 - i * 30, 3)}"/>')
    # status line
    sy = 552
    o.append(f'<path fill="{G["active"]}" d="{rect(48, sy, 112, 36)}"/>')
    o.append(f'<path fill="{G["text2"]}" d="{text_path("NORMAL", 64, sy + 25, 22, "Medium")}"/>')
    segs = ["inbox 3/22", "ada@example.org", "gruvbox-dark", "? keys"]
    sx = W - 48
    for i, s in enumerate(reversed(segs)):
        w = text_width(s, 20)
        sx -= w
        col = G["text4"] if s == "? keys" else G["text3"]
        o.append(f'<path fill="{col}" d="{text_path(s, sx, sy + 25, 20, "Regular")}"/>')
        if s == "ada@example.org":
            o.append(f'<path fill="{G["a1"]}" d="{rect(sx - 22, sy + 11, 12, 12)}"/>')
            sx -= 22
        if i < len(segs) - 1:
            sx -= 18
            o.append(f'<path fill="{G["border"]}" d="{rect(sx, sy + 6, 2, 26)}"/>')
            sx -= 18
    return svg(W, H, "\n".join(o), "thundergopher, a light, themeable email client")


def main():
    out = WEB / "design" / "wordmarks"
    out.mkdir(parents=True, exist_ok=True)
    for name, fn in (("a", wordmark_a), ("b", wordmark_b), ("c", wordmark_c)):
        w, h, body = fn()
        (out / f"wordmark-{name}.svg").write_text(svg(w, h, body, "thundergopher"))
    (WEB / "public" / "favicon.svg").write_text(favicon())
    (WEB / "design" / "og.svg").write_text(og())
    # inline paths for the site's header (default wordmark: C)
    w, h, word, b = wordmark_c_parts()
    ts = (
        "// Generated by website/design/tools/build_art.py. Do not edit by hand.\n"
        "// Default wordmark (option C, bolt ligature), DM Mono Medium outlines.\n"
        f"export const WORDMARK_VIEWBOX = '0 0 {fmt(w)} {fmt(h)}';\n"
        f"export const WORDMARK_WIDTH = {fmt(w)};\n"
        f"export const WORDMARK_HEIGHT = {fmt(h)};\n"
        f"export const WORDMARK_WORD_PATH =\n  '{word}';\n"
        f"export const WORDMARK_BOLT_PATH = '{b}';\n"
    )
    (WEB / "src" / "components" / "shell").mkdir(parents=True, exist_ok=True)
    (WEB / "src" / "components" / "shell" / "wordmark-path.ts").write_text(ts)


if __name__ == "__main__":
    main()
