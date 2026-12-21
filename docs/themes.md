> Legacy: this describes the Wails app, kept in the repository root for now; the native app in cmd/thundergopher is the main app.

# Theme variables

A theme is a CSS file that overrides these variables on `:root`. Every color
in the app comes from one of them. The defaults are the Gruvbox dark theme in
`frontend/src/app.css`. Names follow system24: a lower `--text-N` is brighter,
so most system24 color themes work as-is.

```css
:root {
    --bg-4: #1e1e2e;
    --accent: #f5c2e7;
}
```

## Layout and type

| Variable | Default | Used for |
|---|---|---|
| `--font` | `'DM Mono', ui-monospace, monospace` | all text |
| `--gap` | `12px` | space between panels |
| `--border-thickness` | `2px` | panel borders |
| `--border-hover-transition` | `0.2s ease` | border, color and background transitions |
| `--label-font-weight` | `500` | panel labels, mode block |
| `--fs-xs` | `0.75em` | section headers, dividers, badges |
| `--fs-sm` | `0.85em` | secondary text (dates, field labels, status line) |
| `--row-pad` | `5px` | vertical padding of mail rows |

## Text

| Variable | Default | Used for |
|---|---|---|
| `--text-2` | `#EBDBB2` | emphasis: unread senders |
| `--text-3` | `#DDC7A1` | main text |
| `--text-4` | `#928374` | muted text, hints |
| `--text-5` | `#7C6F64` | dim text: not-yet-available folders |

Mail subjects use a mix of `--text-3` and `--text-4`, so they follow the theme
without a variable of their own.

## Surfaces

| Variable | Default | Used for |
|---|---|---|
| `--bg-3` | `#5A524C` | page background behind the panels |
| `--bg-4` | `#32302F` | panel background |
| `--hover` | `#3C3836` | hovered rows and list items |
| `--active` | `#45403D` | the open message, current folder, mode block |
| `--backdrop` | `rgba(0, 0, 0, 0.5)` | dimmed backdrop behind the key help |

## Lines

| Variable | Default | Used for |
|---|---|---|
| `--border` | `#928374` | panel borders, separators |
| `--border-hover` | `#DDC7A1` | hovered or keyboard-focused panel, cursor row |
| `--label-color` | `#928374` | panel labels cut into the border |

## Accents

| Variable | Default | Used for |
|---|---|---|
| `--accent` | `#D8A657` | unread markers, selected row bar, unread badge |
| `--red` | `#ea6962` | errors |
| `--acct-1` … `--acct-6` | `#EA6962` `#A9B665` `#D8A657` `#7DAEA3` `#D3869B` `#89B482` | account colors, by position in the account list (the 7th account reuses `--acct-1`) |
