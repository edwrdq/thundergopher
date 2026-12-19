# Native themes (JSON)

The native UI reads themes from JSON files. Token names are the CSS variable
names from `frontend/src/app.css` without the leading `--`, so a system24 or
`docs/themes.md` theme translates one to one. Code lives in `native/theme`.

## Where themes live

User themes are `*.json` files in `<user config dir>/thundergopher/themes`
(on Linux `~/.config/thundergopher/themes`). The Wails app uses `*.css` files
in the same folder; the two kinds do not interfere.

A theme is addressed by its file name without `.json`. The `name` field inside
the file is a display title. Built-in themes win over user files with the same
file name. Names must not contain `/`, `\` or `..`.

Built-ins: `gruvbox-dark` (exact values of the `:root` block in `app.css`, plus
`text-1`) and `gruvbox-light`.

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
| `name` | string | yes | display title |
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
