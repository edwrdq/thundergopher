# thundergopher site: design system and build contract

Phase 1 (this document, the shell and the hero) is done. Phase 2 builds the
other sections from this document without making new design decisions. When
this document does not cover something, ask the orchestrator; do not invent.

Nothing here has been checked in a real browser. Layout was reasoned out,
not seen. See "Not verified".

## 0. Commands and layout of the folder

```sh
cd website
bun install          # one lockfile: bun.lock
bun run dev          # local dev server
bun run build        # static output in dist/
bun run check        # astro check (types + templates); must stay 0/0/0
python3 design/tools/build_art.py                                # wordmarks, favicon, og.svg, wordmark-path.ts
rsvg-convert -w 1200 -h 630 design/og.svg -o public/og.png       # OG image
python3 design/tools/contrast.py [theme ...]                     # WCAG ratios
```

```
website/
  DESIGN.md                    this file
  astro.config.mjs             static, site https://thundergopher.edwrdq.com, sitemap
  design/wordmarks/            wordmark-a/b/c.svg (outlined, currentColor)
  design/og.svg                source of public/og.png
  design/tools/                build_art.py, contrast.py
  public/                      favicon.svg, og.png, fonts/ (DM Mono woff2 + OFL.txt)
  src/layouts/Base.astro       <head>, pre-paint theme script, header/main/footer/status line
  src/styles/themes.css        colour tokens per theme (phase 2 regenerates)
  src/styles/global.css        fonts, layout tokens, reset, type, focus, motion, utilities
  src/styles/components.css    .panel, .keycap, .wordmark (global classes)
  src/components/shell/        Panel, Section, Keycap, Nav, Footer, StatusLine,
                               ThemeToggle, SkipLink, Wordmark (+ wordmark-path.ts, generated)
  src/components/hero/         Hero, AppMock, mock-data.ts, mock.ts
  src/components/sections/     one file per section (placeholders, phase 2 fills)
  src/data/site.ts             SITE facts, SECTIONS (ids, nav names, order)
  src/data/themes.ts           theme list (phase 2 regenerates)
  src/scripts/theme.ts         theme API (setTheme, toggleTheme, events)
  src/scripts/site-keys.ts     site keyboard shortcuts + status line tracking
  src/pages/index.astro, 404.astro
```

## 1. Honesty rules (read first)

Every sentence must be true of the repository. Use only these facts; for
anything else ask the orchestrator.

- Go + Gio native desktop app. No Electron, no webview, no browser engine.
- IMAP/SMTP. Keyboard driven. system24-style labeled panels.
- 22 built-in themes: 15 dark, 7 light. Gruvbox dark is the default. User
  JSON themes in `~/.config/thundergopher/themes` can inherit with `"base"`.
- First-run wizard: welcome, provider, account (app password), connection
  test (never sends), theme preview, MCP opt-in, save (password to the OS
  keyring).
- MCP server: optional, off by default. Reads mail and creates drafts; designed
  never to send. Tools: `list_accounts`, `list_inbox`, `search`,
  `read_message`, `create_draft`. Guarded and tested. docs/mcp.md also lists
  what it does NOT protect against. README: no MCP client has been tested with
  it yet (say so).
- HTML mail is not rendered in the app; `b` opens a sanitised page in the
  browser.
- Compose: Cc/Bcc, reply, reply all, forward, drafts. NO attachments when
  composing yet (attachments can be saved from the reader).
- Only Proton Mail via Bridge is tested by the maintainer on a real account.
  Gmail, iCloud, Fastmail, Yahoo presets exist but are untested. No OAuth, so
  no Outlook / Microsoft 365.
- Linux first; Windows and macOS untested. MIT licence. v0.1.0 tagged. AUR
  package not published yet (README: "planned").

Wording: never an unqualified "the lightest". Use `SITE.tagline` ("aiming to
be the lightest fully themeable email client") or "a light, themeable email
client". No testimonials, user counts, stars, logos of other products, or
numbers not in the repo docs. No real mail or real addresses: demo names on
example.org / example.com only. No Go gopher image, no Hack Club logo (the
footer's plain text "built for Hack Club" is allowed).

## 2. Page structure

Order and ids are fixed (`SECTIONS` in `src/data/site.ts`). Each section is
one file in `src/components/sections/` and renders one `<Section>`. Headings
below are the current placeholders; phase 2 may refine copy within the rules.
"band" = `<Section band>` (full-bleed `--bg-4` band; gives the page its
alternating rhythm: page, band, page, page, band, page, page, page).

| # | id | file | band | heading (h2 + sub) | body layout |
|---|----|------|------|--------------------|-------------|
| 1 | `top` | hero/Hero.astro | no | h1 = wordmark | done in phase 1 |
| 2 | `lightness` | LightnessSection | yes | How light is it? / Measured, with the caveats. | `.split`: text left, BenchPanel right |
| 3 | `themes` | ThemesSection | no | 22 themes. / Or write your own. | ThemeGallery full width, then `.split` with the JSON example |
| 4 | `keys` | KeysSection | no | Driven from the keyboard. / No key sends mail. | KeyTabs full width, then ValueCards `.grid --min:220px` |
| 5 | `mcp` | McpSection | yes | Agents can read and draft. / Designed never to send. | `.split--reverse`: McpPanel left (visual), text right |
| 6 | `setup` | SetupSection | no | A guided first run. / App passwords, OS keyring. | SetupSteps row, then ProviderTable |
| 7 | `install` | InstallSection | no | Install. / Build from source, for now. | `.split`: requirements left, InstallPanel right |
| 8 | `limits` | LimitsSection | no | Honest limits. / And what comes next. | `.grid --min:300px` of two panels: "limits", "roadmap" |
| - | footer | shell/Footer.astro | - | - | done |

Section specs for phase 2 (components go in `src/components/sections/`
next to the section file, named as below; one Astro file each, CSS in a
`<style>` block of that file, classes prefixed with the component's short
name):

### #lightness: BenchPanel (`bench-`)
- `<Panel as="figure" label="memory · lower is better" labelAs="figcaption">`.
- Optional scenario tabs on top (Keycap buttons, see KeyTabs pattern) only if
  the docs give more than one scenario.
- Rows: `<div class="bench-row">` = name (text-1, 500) + context line
  (label-ink, `--fs-sm`), a bar track (`--hover` background, height 0.9em)
  with a fill (`--accent` for thundergopher, `--text-4` for others) whose width
  is `value / max * 100%` set inline as `--w`, and a right-aligned value with
  unit (tabular numbers). Bars are static (no animation).
- Under the rows: methodology in `--fs-sm`, `--text-3`: machine, date or
  commit, what was measured (PSS/USS), "median of N", and the README caveat
  that memory was not re-measured since the latest features. Link
  "source: docs/native-memory.md" to the repo file.
- Data ONLY from `docs/native-memory.md` / `docs/native-memory-breakdown.md`.
  The docs compare with the project's own legacy Wails app; other email
  clients were never measured, so no other client appears. Get the chosen
  numbers approved by the orchestrator before shipping.
- Left column text: 2 short paragraphs (`.prose`): why native Go + Gio and no
  browser engine; that numbers are indicative, one machine.

### #themes: ThemeGallery (`tg-gal-`) + ThemeJson
- Phase 2 first writes a generator (`website/design/tools/build_themes.py`,
  python3, stdlib only) that reads `native/theme/themes/*.json`, resolves
  `"base"`, and regenerates BOTH `src/styles/themes.css` (selector scheme in
  that file's header; `color-scheme` from the README dark/light lists) and
  `src/data/themes.ts` (same shape: name, label, kind). Default stays
  gruvbox-dark on `:root`. Run `contrast.py` for all 22 and list failures in
  the report (some themes' `--label-ink` mixes are under 4.5).
- Filter: a `role="tablist"` of three Keycap buttons: `all 22`, `dark 15`,
  `light 7`.
- Grid `.grid` with `--min: 170px`. Each card is a `<button type="button"
  class="tg-gal-card" data-set-theme="<name>" aria-pressed="true|false">`
  whose inner preview is wrapped in `<span data-theme="<name>">` so it shows
  that theme's own colours (subtree theming works: every theme block is an
  attribute selector, and `[data-theme]:not(html)` paints `--bg-3`). Preview
  = a tiny panel (`.panel`, label = theme label) with 3 fake mail rows (one
  unread bar, one `--active` row) and a strip of 6 `--acct-*` swatches.
- Click: `setTheme(name)` from `src/scripts/theme.ts`; update `aria-pressed`
  on `tg-themechange`. The hero mock, status line and toggle follow
  automatically.
- ThemeJson: `<Panel label="~/.config/thundergopher/themes/mine.json">` with a
  `<pre><code>` of a minimal theme using `"base": "gruvbox-dark"` and two
  overridden tokens; format per `docs/themes-native.md`. Text beside it: user
  themes are JSON files, inherit with `base`, link the format doc.

### #keys: KeyTabs (`keytabs-`) + ValueCards
- Tabs = groups from `native/screens/keymap.go` (only real keys): `move` (j,
  k, g g, G, C-d, C-u), `read` (Enter/o, b, n, N, S), `act` (u, s, e, d, m,
  v, t, A), `write` (c, r, R, F, E, C-s), `go` (g t, g T, g s, g n, /, ?).
  Check each key against keymap.go and the README before shipping.
- Markup: `<div role="tablist" aria-label="key groups">` of `<Keycap as="button"
  k="j" role="tab" aria-selected id aria-controls>`, each with a text caption
  under it (`move`...). Roving tabindex: selected tab `tabindex="0"`, others
  `-1`; Left/Right/Home/End move between tabs, activation on focus. One
  `role="tabpanel"` Panel per group (`hidden` when not selected) with a
  `<dl>` of key -> description, keys drawn as `<Keycap size="sm">`.
- Without JS all panels are visible (render all, hide with JS on load).
- ValueCards: 4 `.panel`s in `.grid --min:220px`, each a big Keycap
  (`size="lg"`) + a 500-weight line + one `--text-3` line. Content only from
  facts: "no key sends mail", "? lists every key (one key table)", "vim-style
  j / k", "works the same in every theme".

### #mcp: McpPanel (`mcp-`)
- Left (visual): `<Panel label="thundergopher-mcp · stdio">` with two lists:
  `can` = the five tool names in `<code>`, `never` = send, delete, move, flag.
  `never` items get a `--red` left bar (graphic only; text stays `--text-2`).
- Under it a small Panel "off by default": accounts must be listed under
  `mcp` in the config; drafts limited to your own address plus an allowlist.
- Right (text): what it is (local AI assistant reads mail, creates drafts),
  "mail is untrusted input to the agent", "no MCP client has been tested with
  it yet", link "read the threat model" to docs/mcp.md#threat-model.

### #setup: SetupSteps (`steps-`) + ProviderTable (`prov-`)
- SetupSteps: `<ol role="list">` of 7 Panels in `.grid --min:150px`, label =
  `01`..`07`, body = step name (500) + one line. Steps and lines from README
  "First run". The connection-test card says it never sends mail.
- ProviderTable: `<Panel label="providers" flush>` containing a real
  `<table>` (caption sr-only) with columns provider | imap | smtp | status.
  Status values: `tested` (Proton via Bridge, `--accent` swatch), `untested
  preset` (Gmail, iCloud, Fastmail, Yahoo), `you enter it` (Custom), `not
  supported, needs OAuth` (Outlook / Microsoft 365, `--red` swatch). Hosts and
  ports copied from the README table. Below 720px the table scrolls
  horizontally inside the panel (`overflow-x: auto` on a wrapper with
  `tabindex="0"` and an aria-label).

### #install: InstallPanel (`install-`) + CopyButton
- Left: requirements list from the README (Go 1.26+, gcc, pkg-config, EGL /
  Wayland / X11 headers; run time: EGL driver, OS keyring). Say "Linux first;
  Windows and macOS untested", "no prebuilt packages yet; an AUR package is
  planned".
- Right: `<Panel label="build">` with keycap-style tabs `install.sh` /
  `by hand` (same tab pattern as KeyTabs) and a `<pre><code>` per tab with
  the exact README commands (`./install.sh`; `go build -tags novulkan
  -trimpath -o thundergopher ./cmd/thundergopher`; the MCP build line). Each
  `<pre>` has a CopyButton: `<button class="btn" data-copy>copy</button>`
  that copies the code text with `navigator.clipboard.writeText` and shows
  "copied" for 1.5 s (text change only, `aria-live="polite"`). Hidden without
  JS (`data-requires-js`). Also show `./thundergopher -demo` (try with fake
  mail).
- Code blocks: `--hover` background, `--text-1`, weight 400, `overflow-x:
  auto`, `tabindex="0"`, padding `--panel-pad`, prompt `$ ` in `--label-ink`
  via a `<span aria-hidden="true">`.

### #limits: LimitsList (`limits-`)
- Two Panels in `.grid --min:300px`: `limits` and `roadmap`.
- limits: one `<li>` per README "Known limits" item, each line starting with a
  short bold name (HTML mail, compose attachments, OAuth, Windows/macOS,
  X11 input method, memory numbers, drafts/sent copies) and a plain sentence.
- roadmap: ONLY items the repo calls planned: in-app HTML rendering, AUR
  package. Anything else needs orchestrator approval. Write "planned", never
  dates.

## 3. Grid and breakpoints

- Container: `.wrap` = max 1200px content + `--wrap-pad` (clamp 12..32px).
- Breakpoints (min-width unless noted; CSS variables cannot be used in media
  queries, so use these literal values):
  - `560px` small: below it everything stacks; hero mock stacks its panels.
  - `720px` medium: footer 2 columns; hero mock shows the folders panel;
    header source link appears.
  - `960px` large: `.split`, section heading aside, hero 7/5 grid.
  - `1024px` header shows the inline nav instead of the menu.
  - Write max-width queries as `max-width: 559.98px` / `719.98px`.
- Layout helpers (global.css): `.grid` (auto-fit, `--min` default 280px),
  `.split` (5/7 from 960px), `.split--reverse` (7/5, first child visually
  second), `.stack` (vertical `--gap` rhythm), `.bars` (inline items split by
  1px `--border` bars, like the status line).
- Minimum supported width: 360px. Nothing may cause horizontal page scroll;
  wide things (tables, code) scroll inside their panel.

## 4. Type

DM Mono only (self-hosted woff2, `font-display: swap`, only Light is
preloaded). Weights: 300 body, 400 controls/emphasis/code, 500 headings,
labels, unread senders. DM Mono has no arrows, box-drawing or ■ glyphs: draw
separators and swatches in CSS (`.bars`, `.swatch`), never type them.

| token | value | use |
|-------|-------|-----|
| `--fs-h1` | clamp(1.75rem, 1.2rem + 2.4vw, 2.75rem) | hero tagline (the h1 is the wordmark) |
| `--fs-h2` | clamp(1.5rem, 1.1rem + 1.7vw, 2.375rem) | section h2 |
| `--fs-h3` | 1.125rem | card / panel headings |
| `--fs-hero-lead` | clamp(1.0625rem, 0.95rem + 0.5vw, 1.3125rem) | hero lead, section lead |
| `--fs-body` | 1rem (16px) | body |
| `--fs-small` / `--fs-tiny` | 0.875rem / 0.75rem | page-level small text |
| `--fs-sm` / `--fs-xs` | 0.85em / 0.75em | the app's relative sizes, inside panels |
| `--lh` / `--lh-prose` / `--lh-tight` | 1.3 / 1.5 / 1.1 | base / paragraphs over 2 lines / headings |

Headings use sentence case; labels, nav and kickers are
lowercase like the app. h2 pattern: main clause in `--text-1`, second clause
in `.section__sub` (`--text-3`). Measure: `--measure` 68ch.

## 5. Spacing

`--space-1` 4px, `--space-2` 8px, `--space-3` 12px (= `--gap`), `--space-4`
24px, `--space-5` 48px, `--space-6` clamp(64px, 9vw, 120px) (section
padding). Inside panels use the app tokens: `--panel-pad` 12px, `--gap`
12px, `--row-pad` 5px, `--label-pad` 4px, `--label-inset` 8px. Between a
section head and body: `--space-5` (built into Section).

## 6. Theme-variable contract

- Colour tokens (themes.css, exactly the app's names): `--text-1..5` (1 is
  brightest), `--bg-3` (page), `--bg-4` (panel), `--hover`, `--active`,
  `--backdrop`, `--border`, `--border-hover`, `--label-color`, `--accent`,
  `--red`, `--acct-1..6`, plus `color-scheme`.
- Layout tokens (global.css, same names as the app): `--font`, `--gap`,
  `--border-thickness`, `--border-hover-transition`, `--label-font-weight`,
  `--fs-xs`, `--fs-sm`, `--row-pad`, `--panel-pad`, `--label-pad`,
  `--label-inset`.
- Derived (global.css, recomputed on every `[data-theme]`): `--label-ink` =
  `color-mix(in srgb, var(--label-color) 50%, var(--text-3))`.
- Component variables: `--panel-bg` (Panel/label background; unset =
  `--bg-4`), `--swatch` (`.swatch` colour), `--min` (`.grid`).
- Selector scheme: `:root, [data-theme="gruvbox-dark"]` default;
  `[data-theme="<file-name>"]` for each theme; light fallback in
  `@media (prefers-color-scheme: light) { :root:not([data-theme]) }`. Any
  element with `data-theme` re-themes its subtree.
- Rules: no literal colours anywhere in `src/` except themes.css. Text
  colours allowed: `--text-1`, `--text-2`, `--text-3`, `--label-ink`.
  `--text-4` only for borders/graphics/bar fills; `--text-5` never for text;
  `--accent` and `--red` never as text colour (graphics: bars, swatches,
  underlines, the bolt). Text directly on `--bg-3` uses `--text-1..3` only.
- Runtime: the pre-paint script in Base.astro reads localStorage `tg-theme`
  (try/catch), falls back to prefers-color-scheme, and sets
  `html[data-theme]` before CSS. Change themes only through
  `src/scripts/theme.ts`: `setTheme(name)`, `toggleTheme()`,
  `currentTheme()`, `onThemeChange(fn)`; event `tg-themechange` on
  `document` with `detail.theme`.

## 7. Components (contracts)

All shared classes are global (components.css / `is:global`) so they also
work on raw markup.

**Panel** `shell/Panel.astro`
- Props: `label?: string`, `labelAs?: 'span'|'p'|'h2'|'h3'|'h4'|'figcaption'|'legend'`
  (default span), `as?: 'div'|'section'|'article'|'aside'|'figure'|'nav'|'form'|'header'|'footer'|'li'|'ul'|'ol'`
  (default div), `id?`, `class?`, `active?` (border-hover look), `still?`
  (no hover change), `flush?` (no padding), plus any HTML attribute.
- Slots: default; `label` (rich label, overrides `label`).
- Output: `.panel` (+ `.panel--labeled`, `--active`, `--still`, `--flush`),
  label `.panel__label` with id `<id>-label`; landmark tags get
  `aria-labelledby` to the label automatically.
- Look: 2px `--border` border, `--panel-bg` fill, 12px padding; label 8px
  in, on the border, `--label-ink` 500; hover/focus-within turns border and
  label `--border-hover` over 0.2s. Labeled panels add 0.5em top margin.
- Use `labelAs="h3"` when the label is the only heading of a card.

**Section** `shell/Section.astro`
- Props: `id` (SECTIONS id), `title`, `sub?`, `lead?`, `kicker?` (default
  `NN / nav`), `band?`, `class?`. Slots: default (body), `aside` (right of the
  heading at >= 960px).
- Output: `<section id aria-labelledby data-section>` > `.wrap` >
  `.section__head` (`.section__kicker`, `h2.section__title#<id>-title
  tabindex=-1`, `.section__sub`, `.section__lead`, `.section__aside`) +
  `.section__body`. Band: `--bg-4` background, 2px borders top and bottom,
  inner panels get `--panel-bg: var(--hover)`.

**Keycap** `shell/Keycap.astro`
- Props: `k` (text on the cap), `label?` (spoken name, e.g. "question mark";
  rendered as sr-only text), `size?: 'sm'|'md'|'lg'`, `as?: 'kbd'|'button'|'span'`
  (default kbd), `pressed?`, `class?`, any attribute (role, aria-*, id...).
- Classes `.keycap`, `.keycap--sm|md|lg`, `.is-pressed`; `[aria-selected=true]`
  and `[aria-pressed=true]` look pressed (3px down, `--active`,
  `--border-hover`). One Keycap per key; sequences are two caps.

**Wordmark** `shell/Wordmark.astro` - props `class?`, `decorative?`. Inline
SVG, word = currentColor, bolt = `--accent`. Size with CSS `height` or
`width` (aspect ratio is set).

**ThemeToggle** - dark/light switch, `[data-theme-toggle]`; hidden without
JS. **Nav**, **Footer**, **SkipLink**, **StatusLine** - shell, used by
Base only. Nav links have `[data-nav-link=<id>]`; the status script sets
`aria-current`.

**Buttons**: `.btn` and `.btn--primary` only (44px min height). Links:
`--text-1` with a 2px `--accent` underline.

**Base layout**: props `title?`, `description?`, `ogImage?`, `ogImageAlt?`,
`noindex?`. Exactly one `<h1>` per page, from the page (home: the hero).

**AppMock** (hero): see the file header. Its keys are local
(`data-keys="local"`): site keys are suspended while it has focus.

## 8. Interactions

1. Theme toggle button (header) and key `t`: gruvbox-dark <-> gruvbox-light,
   stored in localStorage `tg-theme`.
2. Site keys (`site-keys.ts`, ignored in inputs, with modifiers, and in
   `[data-keys="local"]`): `j`/`k` next/previous section (scroll + focus the
   h2), `g g` top, `G` last section, `t` theme, `?` keys dialog, `Esc` close.
3. Status line (sticky bottom): mode block, current section `name n/8`
   (scroll position), theme name, `? keys` button. Hidden without JS.
4. Hero mock: focus the list; `j`/`k`/arrows move the cursor, `Enter`/`o`
   open (marks read, counts update), `Esc` back to the key list,
   `Home`/`End`; click opens.
5. Header menu (< 1024px): `<details>`, works without JS; closes on link
   click and Esc.
6. Panel hover/focus-within border change.
7. Phase 2: theme gallery (re-themes the page), keycap tabs (keys, install),
   copy buttons. No other interactions without orchestrator approval.

## 9. Motion

- Only colour, border-colour and background transitions, `--dur` 0.2s
  `ease`; keycap press moves 3px. Smooth in-page scrolling only under
  `prefers-reduced-motion: no-preference`.
- No entrance animations, parallax, autoplay, scroll-jacking, looping or
  animated bars. Under reduced motion, global.css cuts every transition.

## 10. Accessibility rules

- One h1; landmarks header/nav/main/footer; skip link first; every section
  `aria-labelledby` its h2; Keycap name via `label` when the glyph is unclear.
- Focus: `:focus-visible` 2px `--border-hover` outline, 2px offset. Never
  remove it on interactive elements.
- Contrast (AA): run `python3 design/tools/contrast.py`; every used pair
  passes in gruvbox dark and light (table in the phase 1 report). Do not
  add pairs not in its `USED` list without adding them there and checking.
- Targets: buttons/links in controls >= 36px high (`.btn` 44px).
- Everything works without JS except the toggle, status line, copy buttons
  and the mock's keys (all hidden or inert without JS).

## 11. Weight budget

Landing page HTML + CSS + JS + fonts (no images) must stay under 300 KB
transferred. Phase 1 measured about 78 KB (see report). No new
dependencies, no images heavier than needed (SVG or optimised PNG/WebP with
width/height set, `loading="lazy"` below the fold). No screenshots are used
in phase 1; if phase 2 adds the app's own screenshots (docs/screenshots),
ask first.

## 12. Wordmark

Three original options in `design/wordmarks/`, all DM Mono Medium outlines,
`fill="currentColor"`:
- **a, labeled panel**: the word is the label cut into the top border of a
  panel, with short side ticks. Most literal link to the app's look, but the
  thin frame gets busy at small sizes and needs more height.
- **b, keycap**: a keycap holding a bolt, then the word. Clear, but reads as
  "icon + name" more than as a wordmark.
- **c, bolt ligature (DEFAULT)**: a bolt takes exactly one monospace cell
  between "thunder" and "gopher", running from ascender to descender like a
  slash. Chosen because it keeps the monospace grid (13 cells -> 14), reads as
  one word at 17-20px, needs no frame, and splits into word + bolt so the bolt
  can carry `--accent` in every theme. The favicon reuses the bolt as the
  label of a tiny labeled panel (with dark/light colours inside the SVG).

## 13. What we take from the references (ideas, in our own words)

Reference screenshots are third-party; never copy, trace or embed them.

- **Kelvin**: let the wordmark itself be the hero, big and confident, with a
  quiet motif from the product's own world around it (for us: panel borders
  and labels, not decoration from elsewhere). Put measured numbers in a
  contrasting band with the measuring conditions written right next to them.
  For the agent story: one short claim, a couple of checked facts, and a small
  concrete illustration of what the agent does. Interactions are few and
  purposeful.
- **Raycast**: one clear headline and one primary action, then show the
  product in a frame straight away. Keys as physical keycaps that act as tabs
  and switch what the frame shows. Product values laid out as key-sized
  cards, short and scannable. Generous dark space between ideas.
- **Bun**: a benchmark as a compact panel: tabs for scenarios, one row per
  contender, bars plus exact numbers and units, "lower is better", a
  methodology footnote and a link to reproduce. Install command in a code
  block with a copy button near the top. A list-plus-detail layout for
  several related tools.
- Pacing we follow: hero, then alternate dense panels with calm text, one
  band for the numbers and one for agents, end with honest limits before the
  footer.

## 14. File ownership (suggested for phase 2)

- Themes agent: `design/tools/build_themes.py`, `src/styles/themes.css`,
  `src/data/themes.ts`, `sections/ThemesSection.astro` (+ ThemeGallery,
  ThemeJson).
- Numbers + limits agent: `sections/LightnessSection.astro` (+ BenchPanel),
  `sections/LimitsSection.astro` (+ LimitsList).
- Keys + MCP agent: `sections/KeysSection.astro` (+ KeyTabs, ValueCards),
  `sections/McpSection.astro` (+ McpPanel).
- Setup + install agent: `sections/SetupSection.astro` (+ SetupSteps,
  ProviderTable), `sections/InstallSection.astro` (+ InstallPanel,
  CopyButton).
- Shared, change only with orchestrator approval: everything in
  `src/components/shell/`, `src/layouts/`, `src/styles/global.css`,
  `components.css`, `src/scripts/`, `src/data/site.ts`, `pages/`, hero.
  The last agent to finish removes the `.todo` rule from global.css.

## 15. Not verified

No browser was available. Not checked: actual rendering, font loading,
sticky header/status line behaviour, the hero mock at real widths, the
`<details>` menu, dialog, focus order, `color-mix()` output, mobile touch
behaviour, screen-reader output. Checked: `bun run build`, `bun run check`,
gzip sizes, contrast maths, SVG/PNG art rendered with rsvg-convert.
