# Native themes (JSON)

The native UI reads themes from JSON files. Token names are the CSS variable
names from `frontend/src/app.css` without the leading `--`, so a system24 or
`docs/themes.md` theme translates one to one. Code lives in `native/theme`.

## Where themes live

User themes are `*.json` files in `<user config dir>/thundergopher/themes`
(on Linux `~/.config/thundergopher/themes`). The Wails app uses `*.css` files
in the same folder; the two kinds do not interfere.

A theme is addressed by its file name without `.json`. The `title` field (or,
without one, `name`) is the display title. Built-in themes win over user files with the same
file name. Names must not contain `/`, `\` or `..`.

Built-ins: `gruvbox-dark` (exact values of the `:root` block in `app.css`, plus
`text-1`, the default and the fallback for everything), `gruvbox-light` and the
palette themes listed under [Built-in palette themes](#built-in-palette-themes).

## File layout

```json
{
  "name": "my-theme",
  "author": "me",
  "version": "1.0.0",
  "base": "gruvbox-dark",
  "tokens": { "accent": "#f5c2e7" }
}
```

| Key | Type | Required | Meaning |
|---|---|---|---|
| `name` | string | yes | identifier; for built-ins it equals the file name |
| `title` | string | no | display title for pickers (default: `name`) |
| `author` | string | no | |
| `version` | string | no | |
| `base` | string | no | theme to inherit from (built-in or user file name) |
| `tokens` | object | no | the values below; only the ones you give override the base |

Any other top-level key is an error.

## Tokens

Defaults are Gruvbox dark. "em" means a multiple of `font-size`.

### Colours

| Token | Default | Used for |
|---|---|---|
| `text-1` | `#FBF1C7` | brightest text (new; not in `app.css`) |
| `text-2` | `#EBDBB2` | emphasis: unread senders |
| `text-3` | `#DDC7A1` | main text |
| `text-4` | `#928374` | muted text, hints |
| `text-5` | `#7C6F64` | dim text |
| `bg-3` | `#5A524C` | page behind the panels |
| `bg-4` | `#32302F` | panel background |
| `hover` | `#3C3836` | hovered rows |
| `active` | `#45403D` | selected row, current folder, mode block |
| `backdrop` | `rgba(0, 0, 0, 0.5)` | dim layer behind overlays |
| `border` | `#928374` | panel borders, separators |
| `border-hover` | `#DDC7A1` | hovered or focused panel, cursor row |
| `label-color` | `#928374` | panel labels cut into the border |
| `accent` | `#D8A657` | unread markers, selection bar, badges |
| `red` | `#ea6962` | errors |
| `acct-1` .. `acct-N` | six Gruvbox colours | account colours |

Lower `text-N` is brighter, as in system24.

Account colours: account `i` (0-based) uses `acct-((i mod N)+1)`. `N` is the
highest `acct-` number after merging with the base. Numbers must have no gaps.
To get more than six colours, add `acct-7`, `acct-8` and so on (up to 64). A
child theme overrides single entries; it cannot remove entries it inherits.

### Type and layout

| Token | Type | Default | Used for |
|---|---|---|---|
| `font` | family list | `'DM Mono', ui-monospace, monospace` | all text |
| `font-size` | px only | `16` | base size (1em) |
| `line-height` | number | `1.3` | multiple of font size, rows and headings |
| `gap` | length | `12px` | space between panels |
| `border-thickness` | length | `2px` | panel borders |
| `border-hover-transition` | duration | `0.2s ease` | border and label colour fade |
| `label-font-weight` | 100-900 | `500` | panel labels, mode block |
| `fs-xs` | length | `0.75em` | section headers, dividers, badges |
| `fs-sm` | length | `0.85em` | dates, field labels, status line |
| `row-pad` | length | `5px` | vertical padding of mail rows |
| `panel-pad` | length | `12px` | inside a panel (`.panel-body` padding) |
| `label-pad` | length | `4px` | space around the label text on the border |
| `label-inset` | length | `8px` | label distance from the panel's left edge |

Choices to know about:

- `font-size` defaults to 16. `app.css` sets no size, so the browser default of
  16px was the base for every em value.
- `line-height`, `panel-pad`, `label-pad` and `label-inset` are new: the
  browser supplied them as fixed CSS values (`1.3`, `12px`, `4px`, `8px`).
- There is no `row-density` token. `row-pad` already controls row height.
- Body text weight 300 and the letter spacing of `-0.05ch` are fixed in the
  native UI and are not tokens.

## Value syntax

| Kind | Accepted | Notes |
|---|---|---|
| Colour | `#RGB` `#RGBA` `#RRGGBB` `#RRGGBBAA` `rgb(r,g,b)` `rgba(r,g,b,a)` `transparent` | r,g,b are 0-255; a is 0-1 |
| Length | `12px`, `12`, `12dp`, `0.75em` | bare numbers and px are dp; negative is an error; JSON numbers allowed |
| Duration | `0.2s`, `200ms`, `0`, with an optional trailing `ease`, `ease-in`, `ease-out`, `ease-in-out` or `linear` | the easing word is accepted and ignored |
| Weight | `300` or `"300"` | whole number 100-900 |
| Font list | `"'DM Mono', ui-monospace, monospace"` | comma separated; single or double quotes; no empty entries |

`font-size` takes px only (em would be circular) and must be above 0.

## Inheritance

`base` names another theme. The chain is resolved as: Gruvbox dark, then the
base-most theme, then each child, then your file. Tokens you leave out come from
the nearest ancestor that sets them, and finally from Gruvbox dark, so a theme
is always complete.

Errors: a missing base, a cycle (`a -> b -> a`) and more than 8 levels of
bases. Bases are looked up as built-ins first, then in the same theme folder.

## Live reload

`theme.NewWatcher(name, cb)` then `Start(ctx)` polls the theme file and all its
base files every 500 ms (size and modification time; no extra dependency).
`Start` returns the initial theme. `cb(theme, err)` is called once per change.

| Situation | What `cb` gets |
|---|---|
| good edit | the new theme, nil |
| bad edit, a good theme was loaded before | the last good theme, and the error |
| bad edit, nothing good was ever loaded | `Default()`, and the error |
| file deleted | same as a bad edit |

`cb` runs on the watcher goroutine. Store the theme in an
`atomic.Pointer[theme.Theme]`, call `window.Invalidate()` (safe from any
goroutine) and read the pointer in the frame function. `SetName` switches to a
different theme.

## Fallback and errors

`LoadOrDefault(name)` returns `Default()` plus the error on any failure, so the
app never starts blank. All problems in a file are reported together. Each
message names the file and the key:

```
theme ~/.config/thundergopher/themes/x.json: key "tokens.accent": bad colour "#12": wrong number of hex digits (use #RGB, #RRGGBB, #RRGGBBAA, rgb(r,g,b) or rgba(r,g,b,a))
theme ~/.config/thundergopher/themes/x.json: key "tokens.hovr": unknown token (did you mean "hover"?)
theme ~/.config/thundergopher/themes/x.json: key "tokens.gap": bad unit "rem" in length "2rem": only px, dp and em are supported
theme ~/.config/thundergopher/themes/x.json: key "name": required, must be a non-empty string
theme ~/.config/thundergopher/themes/x.json: key "base": base theme "ghost" not found
theme ~/.config/thundergopher/themes/a.json: key "base": inheritance cycle: a -> b -> a
```

## Built-in palette themes

Every theme below is a small file with `"base": "gruvbox-dark"` that sets all
colour tokens itself and inherits only type and layout. Colours are official
palette values, copied from each project's own repository. Sources, licences and
copyright notices are in `THIRD_PARTY_LICENSES` (section "Theme palettes").
Gruvbox stays the default. Only the selected theme is read from the binary; see
[Picker API](#picker-api).

| File name (`name`) | Title | Group |
|---|---|---|
| `catppuccin-latte` | Catppuccin Latte | light |
| `catppuccin-frappe` | Catppuccin Frappé | dark |
| `catppuccin-macchiato` | Catppuccin Macchiato | dark |
| `catppuccin-mocha` | Catppuccin Mocha | dark |
| `dracula` | Dracula | dark |
| `nord` | Nord | dark |
| `tokyo-night` | Tokyo Night | dark |
| `tokyo-night-storm` | Tokyo Night Storm | dark |
| `tokyo-night-day` | Tokyo Night Day | light |
| `rose-pine` | Rosé Pine | dark |
| `rose-pine-moon` | Rosé Pine Moon | dark |
| `rose-pine-dawn` | Rosé Pine Dawn | light |
| `solarized-dark` | Solarized Dark | dark |
| `solarized-light` | Solarized Light | light |
| `one-dark` | One Dark | dark |
| `everforest-dark` | Everforest Dark | dark |
| `everforest-light` | Everforest Light | light |
| `kanagawa-wave` | Kanagawa Wave | dark |
| `kanagawa-lotus` | Kanagawa Lotus | light |
| `synthwave-84` | Synthwave '84 | dark |

Not shipped: Monokai (no clearly permissive licence or palette source), Tokyo
Night variants other than Night, Storm and Day, Dracula's light variant
Alucard, and Everforest's hard and soft contrast levels (medium is used).

### Role to token mapping

The same recipe is used for every palette. `text-1` is the brightest
(highest contrast against `bg-4`) and `text-5` the dimmest.

| Token | Palette role |
|---|---|
| `text-1` | the strongest foreground the palette has (its main foreground, or its darkest ink in light themes) |
| `text-2` | emphasis, unread senders: the next tone down, or the main foreground again if the palette has only one |
| `text-3` | main text: a secondary foreground tone, or the main foreground when the next tone would fall below 4.5:1 |
| `text-4` | muted text, hints: the palette's "comment" or mid-grey tone |
| `text-5` | dim text: the next lower tone that still reaches 3:1, else the same as `text-4` |
| `bg-4` | panel background: the palette's main background |
| `bg-3` | page behind the panels: the palette's recessed ("dim", "mantle", "crust") background, or the next surface up when the palette has nothing darker than its main background |
| `hover` | the first raised surface (Catppuccin `surface0`, Tokyo Night `bg_highlight`, ...) |
| `active` | the second raised surface or the palette's selection colour |
| `backdrop` | dark themes inherit `rgba(0, 0, 0, 0.5)`; light themes use `text-1` at 35% |
| `border`, `label-color` | `text-4` |
| `border-hover` | `text-3` |
| `accent` | the palette's signature accent (Catppuccin mauve, Nord frost `nord8`, ...), or the nearest accent that reaches 3:1 on `bg-4` |
| `red` | the palette's red |
| `acct-1` .. `acct-6` | red, green, yellow, blue, purple or magenta, aqua or teal, in that order (as in Gruvbox) |

Palettes with fewer tones than the recipe needs repeat a tone instead of
inventing one, so `text-1`, `text-2` and `text-3` are the same colour in
Dracula, and `text-4` and `text-5` are the same in several themes.

Exact role per theme (palette names are the ones used by each project):

| Theme | text-1 / 2 / 3 / 4 / 5 | bg-3 / bg-4 / hover / active | accent, red |
|---|---|---|---|
| Catppuccin dark (Frappé, Macchiato, Mocha) | text / subtext1 / subtext0 / overlay2 / overlay1 | crust / base / surface0 / surface1 | mauve, red |
| Catppuccin Latte | text / text / subtext1 / subtext0 / overlay2 | crust / base / surface0 / surface1 | mauve, red |
| Dracula | Foreground x3 / Comment x2 | bgdark `#21222C` / Background / bglight `#343746` / Current Line (= Selection) | Purple, Red |
| Nord | nord6 / nord5 / nord4 / nord9 / nord10 | nord1 / nord0 / nord1 / nord2 | nord8, nord11 |
| Tokyo Night, Storm | fg / fg / fg_dark / dark5 / dark5 | bg_dark / bg / bg_highlight / bg_visual | blue, red |
| Tokyo Night Day | fg / fg / fg / dark5 / fg_dark | bg_dark / bg / bg_highlight / bg_visual | blue, red |
| Rosé Pine, Moon | text / text / subtle / muted / muted | surface / base / overlay / highlightMed | iris, love |
| Rosé Pine Dawn | text / text / text / subtle / subtle | surface / base / overlay / highlightMed | iris, love |
| Solarized Dark | base3 / base2 / base1 / base0 / base00 | base02 / base03 / base02 / base01 at alpha 0.35 | blue, red |
| Solarized Light | base03 / base02 / base01 / base00 / base00 | base2 / base3 / base2 / base1 at alpha 0.35 | blue, red |
| One Dark | foreground x3 / mono-2 `#828997` x2 | visual_grey / background / cursor_grey / special_grey | blue, red |
| Everforest Dark | fg / fg / grey2 / grey1 / grey0 | bg_dim / bg0 / bg1 / bg2 | green, red |
| Everforest Light | fg x3 / grey2 x2 | bg_dim / bg0 / bg1 / bg3 | blue, red |
| Kanagawa Wave | fujiWhite / fujiWhite / oldWhite / katanaGray / fujiGray | sumiInk1 / sumiInk3 / sumiInk4 / sumiInk5 | crystalBlue, waveRed |
| Kanagawa Lotus | lotusInk2 / lotusInk1 / lotusInk1 / lotusGray2 / lotusViolet2 | lotusWhite0 / lotusWhite3 / lotusWhite2 / lotusWhite5 | lotusBlue4, lotusRed |
| Synthwave '84 | `#FFFFFF` / `#FFFFFF` / `#FFFFFFCC` / `#FFFFFF99` / `#FFFFFF73` | activityBar / editor background / input background / `#34294F` | `#FF7EDB`, `#FE4450` |

Two deliberate departures from the plain recipe, both forced by the official
palette:

- Solarized has only two background tones, so `active` is a Solarized base
  colour at 35% opacity (`#586E7559` or `#93A1A159`); the alpha is this
  project's choice, the colour is official. `hover` is `base02` / `base2`.
- One Dark's official dim greys (`comment_grey` `#5C6370`, 2.3:1) are below the
  3:1 limit, so `text-5` is mono-2 (`#828997`, from Atom's One Dark syntax
  colours converted from HSL), the same as `text-4`.

Other palettes that fell short with the obvious role were fixed the same way,
by using the nearest official colour that passes: Tokyo Night `text-5` and Rosé
Pine Moon's `bg-4` (`base` instead of `surface`), Rosé Pine Dawn `text-3` and
`text-5`, Everforest Light `accent` (blue instead of green) and `text-5`, and
Solarized Light `text-5`.

### Contrast rules (checked by tests)

WCAG 2.x contrast ratio, text on the panel background `bg-4`; translucent
colours are composited over what is below them.

| Check | Minimum |
|---|---|
| `text-1`, `text-2`, `text-3` on `bg-4` (main text, emphasis) | 4.5 |
| `text-4`, `text-5` on `bg-4` (muted, dim) | 3.0 |
| `accent` on `bg-4` | 3.0 |
| `text-3` on `hover` and on `active` | 3.0 |
| `text-N` never has more contrast than `text-(N-1)` | |

`go test ./native/theme` fails with the theme name and token for any palette
theme that breaks them. The two Gruvbox themes keep their original values and
have a recorded exception for `text-5` on `bg-4` (2.70 and 2.45).

### Picker API

`native/theme` offers what a settings picker needs, without loading themes:

```go
g, err := theme.ListGrouped() // theme.Groups{Dark, Light, Invalid []theme.Info}
for _, i := range g.Dark {    // sorted by Title, case-insensitive
    i.Name    // pass to theme.Load / LoadOrDefault / Watcher.SetName
    i.Title   // display title
    i.Dark    // true: panel background (bg-4) luminance < 0.179
    i.Builtin
}
```

`theme.List()` returns the same entries ungrouped (built-ins first, then user
files). `Dark` is derived from the resolved `bg-4`, so user themes that inherit
from a built-in are grouped correctly. User files that fail to parse land in
`Invalid` with `Err` set.

Memory: the built-in files are embedded JSON of about 1 KB each. Names come from
the directory listing of the embedded file system. `List` parses one file at a
time and drops it. Selecting a theme reads and keeps only that file and
`gruvbox-dark`, which supplies the layout defaults for every theme.

## Translating a CSS theme

Copy each `--name: value;` line into `tokens` as `"name": "value"`. Drop the
leading `--`. Values keep their CSS text. Variables that are not in the table
above are reported as unknown.

## Example

`~/.config/thundergopher/themes/rose.json`:

```json
{
  "name": "rose",
  "author": "me",
  "version": "1.0.0",
  "base": "gruvbox-dark",
  "tokens": {
    "accent": "#f5c2e7",
    "bg-4": "#1e1e2e",
    "hover": "#262637",
    "active": "#313244",
    "border-thickness": "1px",
    "gap": "16px",
    "fs-sm": "0.8em",
    "border-hover-transition": "150ms ease",
    "acct-1": "#f38ba8",
    "acct-2": "#a6e3a1",
    "acct-3": "#f9e2af"
  }
}
```

`acct-4` .. `acct-6` still come from Gruvbox dark.

## Font

The embedded font is DM Mono (Light 300, Regular 400, Medium 500), licensed
under the SIL Open Font License 1.1; the licence text is
`native/fonts/OFL.txt`. Copyright 2020 The DM Mono Project Authors.

Gio treats the `font` token as a CSS-like family list: it tries the families in
order, expands generic names such as `monospace`, skips unknown names such as
`ui-monospace`, and falls back to system fonts for missing glyphs.
`fonts.NewShaper()` registers the embedded faces and keeps system fonts, so
`Theme.Typeface` can be used directly as `font.Font.Typeface`. If the list
names none of the embedded family, DM Mono is not used. There is no italic
face; Gio uses the upright one.

Embedding adds about 170 KB to a stripped binary.
