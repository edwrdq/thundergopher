> Legacy: this describes the Wails app, kept in the repository root for now; the native app in cmd/thundergopher is the main app.

# UI plan

A proposal only: nothing here is built yet. Pick items by number.

Constraints for every item: no UI libraries or icon fonts, every color is a
theme variable, keyboard-first, and the bundle stays small (CSS plus a few
lines of TSX per item). References are the images in `docs/reference/`.

## What feels blank or flat in current.png

1. **The reader is a big empty box.** About 45% of the window says only
   "select an email". This is the largest dead area.
2. **Every mail row looks the same.** There's no unread marker and no weight
   difference, and the subject (`--text-4` at font weight 300) is low contrast.
   Self-sent mail shows a truncated address ("edwardquintero@in…") where a name
   would fit. Rows are about 60 px, so only 8 fit.
3. **Selected and cursor states are hard to read.** The cursor is a 2 px left
   border and "selected" is the same `--active` background as hover, so it's
   hard to tell what j/k is on versus what is open.
4. **Panels have no hierarchy.** All five panels share one background and one
   border color, and nothing shows which panel the keyboard is driving.
5. **The folders panel is a plain list.** No icons, no counts, and nothing marks
   that drafts, sent, starred and trash aren't wired up yet. Below "settings"
   the panel is mostly empty.
6. **The status line carries little information.** It shows NORMAL plus hints,
   with no counts and no position ("3/50").
7. **Panel labels are static** ("inbox", "message"). The system24 references
   put live context in them ("Online — 812", "THE ALMIGHTY — 2").
8. **Spacing rhythm is uneven.** The compose button is a heavy bordered box, the
   gap before "settings" is arbitrary, and type sizes are ad hoc (0.8, 0.85,
   0.9 em).

## Ranked items

| # | Item | Borrowed from | Impact | Effort | Needs Go? |
|---|------|---------------|:------:|:------:|:---------:|
| 1 | Reader idle view instead of "select an email" | system24 member-panel counts | High | S | no |
| 2 | Denser, two-weight mail rows | monochrome, screenshot | High | S | no |
| 3 | Unread marker + bold unread rows | monochrome / screenshot left-edge bars, rosepine bright-vs-dim | High | S | **yes, small** |
| 4 | Clear selected vs cursor vs focused-panel states | screenshot (selected bg + edge marker), system24 hover border | High | S | no |
| 5 | Live panel labels ("inbox — 50 · 3 new") | gruv-material / screenshot "Online — 812" | Med | S | no (unread count needs #3) |
| 6 | Status line segments with counts and position | gruv-material bottom bar | Med | S | no |
| 7 | Date dividers in the mail list (today, yesterday, this week, older) | rosepine date dividers | Med | S | no |
| 8 | Folder glyphs, counts, and dimmed not-yet-wired folders | gruv-material `#` prefixes, screenshot count badges, rosepine dim channels | Med | S | counts: inbox only without Go |
| 9 | Type scale and spacing variables | all refs (consistent small-caps headers) | Med | S | no |
| 10 | Hover / focus polish (transitions, focus-visible on rows and list items) | system24 hover | Low-Med | S | no |
| 11 | Consistent empty-state and error copy with key hints | — | Low-Med | S | no |
| 12 | Account color swatch (status line, settings list, later unified inbox rows) | colored server squares in all refs | Low now, High with a unified inbox | S | no |
| 13 | Lighter compose entry ("+ compose  c" row instead of a boxed button) | gruv-material "Browse Channels" row | Low | S | no |
| 14 | "N new since 11:05 PM — mark read" banner | monochrome, rosepine, screenshot | Med | M | yes (needs refresh/IDLE + seen flags) |
| 15 | Header bar: "inbox · account" title with search on the right, replacing the full-width search row | channel header bar in all refs | Med | M | no, but changes the grid |

My suggested first batch: **1, 2, 4, 6, 9**. All are frontend-only, together
they fix most of the "blank and flat" list, and they don't touch the layout
grid. Add **3** as soon as a small Go change is fine.

## Details

### 1. Reader idle view
When no message is open, the reader shows a quiet dashboard instead of one
muted line:
- the active account, with its color swatch (#12),
- "inbox — 50 messages · 3 unread" (unread needs #3),
- a short key cheat sheet in two columns (`j/k` move, `o` open, `r` reply,
  `c` compose, `/` search, `gt` switch account, `?` all keys), generated from
  `keymap` so it can't drift.

Muted text, `.help-keys` styling reused. No new components beyond a small
`Idle.tsx`.

### 2. Denser mail rows
- Padding 8 → 5 px with a tighter line height, so about 11 rows fit instead
  of 8 at the same window size.
- Sender at `--text-3`, subject one step dimmer but brighter than today
  (new `--text-2`-style variable, or `--text-3` at reduced opacity, so themes
  still control it).
- Self-sent mail shows "me" instead of the truncated address (compare
  `FromAddr` with the active account).
- Date stays right-aligned with tabular numbers (`font-variant-numeric`).

### 3. Unread marker (small Go change)
`summaries()` already fetches envelopes. Adding `Flags: true` to the fetch
options and `Unread bool` to `mail.Summary` costs a few bytes per message.
Frontend: unread rows get weight 500 plus a 2 px `--accent` bar at the panel's
left edge, like the white bars in monochrome.png and screenshot.png; read rows
stay at weight 300. Opening a message uses `BODY.PEEK[]`, so it stays unread;
"mark read on open" is a separate decision.

### 4. Selected vs cursor vs focused panel
- **Selected** (the open message): `--active` background plus a 2 px
  `--accent` left bar, as in screenshot.png's selected channel.
- **Cursor** (j/k position): left border in `--border-hover` without a
  background, so cursor and selected can differ visibly.
- **Hover:** a lighter background tint, separate from `--active`, so
  hovering never looks like selecting.
- **Focused panel:** the panel the keyboard drives (mail list in NORMAL,
  compose or settings while typing) keeps its border and label in
  `--border-hover`, the system24 hover look made persistent.

### 5. Live panel labels
`inbox — 50 · 3 new`, `results: foo — 4`, `message — Re: hello`,
`compose — reply`. Text only, through the existing `data-label` attribute.

### 6. Status line segments
`NORMAL │ sent: message to x │ … │ inbox 3/50 │ ■ edward@… 1/2 │ ? keys`.
- Mode is a small block with `--active` background, like vim and the
  gruv-material bar.
- "3/50" is the cursor position.
- The account segment uses the account swatch.
- Separators are `--border` colored.

### 7. Date dividers
Group rows under small muted headers ("today", "yesterday", "this week",
"older") with a 1 px `--active` line, as in rosepine.png. They don't take
keyboard focus: j/k skips them. Pure render-time grouping, no extra state.

### 8. Folders panel
- One-character glyph prefixes from the font itself: `#`-style, or `›` for
  the active folder, matching the references' `#` channels. No icon font.
- An inbox count right-aligned in `--text-4`, and a screenshot.png-style
  badge (`--accent` background) when unread > 0 (needs #3).
- drafts, sent, starred and trash aren't implemented, so dim them like
  rosepine's read channels, with a `title` hint "not yet". Better than looking
  clickable and doing nothing.
- A small section header ("mailboxes") above the list and "account" above
  settings, like gruv-material's `/BOOT/` headers.

Real counts for other folders need IMAP STATUS per folder plus folder support
in Go. That's out of scope here.

### 9. Type scale and spacing
New variables, documented in the `:root` list:
- `--fs-xs: 0.75em`, `--fs-sm: 0.85em`
- `--row-pad: 5px`
- `--accent` (Gruvbox default `#d8a657`)
- `--text-2` (between `--text-3` and `--text-4`)
- `--hover` (a tint below `--active`)
- `--acct-1` … `--acct-6`, defaulting to Gruvbox Material red, green,
  yellow, blue, purple and aqua

Replace the ad-hoc 0.8/0.85/0.9 em sizes in new and touched rules with these
variables. Section headers use `--fs-xs` in small caps, the common pattern
across all references.

### 10. Hover and focus polish
`transition: background var(--border-hover-transition)` on rows and list
items, `:focus-visible` outlines in `--border-hover` on clickable list items
and buttons, and the `--hover` tint from #9.

### 11. Empty states and errors
One tone across the app:
- "no mail in the last 14 days"
- "no matches for 'foo' · esc clears"
- "no accounts yet · gs opens settings"

Each pairs with its key hint. Errors keep the existing readable-first,
raw-error-second format.

### 12. Account colors
Swatch color = `--acct-N`, where N is the account's position in the list
(theme-controlled, no stored setting). Shown in the status line, the settings
list and the reader idle view. It becomes really useful once there is a
unified inbox (`InboxAll`), where each row would get a 3 px swatch.

### 13. Compose entry
Replace the boxed full-width button with a list-style row `+ compose  c`
(key hint in `--text-4`), as in gruv-material's "Browse Channels". It frees
vertical space and matches the list rhythm.

### 14 and 15: later
- **14** needs periodic refresh or IMAP IDLE plus seen flags, and a decision
  about when mail counts as read. Worth doing after #3.
- **15** changes the grid (it removes the search row), so it's a bigger visual
  change. Earlier you asked not to change the UI too much, so it's listed but
  not recommended yet.

## Deliberately not proposed
- Avatars or sender images: network fetches, a tracking risk, and bundle weight.
- Icon fonts or SVG icon sets: bundle size. Glyphs from the existing font cover it.
- Animations beyond the existing border/color transitions.
- Background images: the references use them, but they fight readability
  of mail, and a user theme can still add one.

## Bundle impact
Items 1–13 together: an estimated 4–6 KB of CSS and TSX before gzip, no new
dependencies.
