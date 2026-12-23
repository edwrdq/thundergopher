// Site-wide facts and the section list. Every claim on the site must be true
// of the repository; see website/DESIGN.md "Honesty rules".

export const SITE = {
  name: 'thundergopher',
  url: 'https://thundergopher.edwrdq.com',
  repo: 'https://github.com/edwrdq/thundergopher',
  // The latest published GitHub release. design/og.svg reads it from here too
  // (design/tools/build_art.py); regenerate public/og.png after a change.
  version: 'v0.1.2',
  licence: 'MIT',
  // Approved phrasing. Never write an unqualified "the lightest".
  tagline: 'aiming to be the lightest fully themeable email client',
  description:
    'thundergopher is a light, themeable desktop email client for IMAP and SMTP, ' +
    'written in Go with Gio. Keyboard driven, 22 built-in themes, no browser engine.',
} as const;

/**
 * The ordered sections of the landing page. `id` is the anchor and the
 * <Section id>; `nav` is the short lowercase name used in the header nav and
 * the status line. Phase 2 fills each section; do not reorder or rename ids.
 */
export const SECTIONS = [
  { id: 'top', nav: 'home', title: 'hero' },
  { id: 'screens', nav: 'screens', title: 'screenshots' },
  { id: 'lightness', nav: 'lightness', title: 'lightness and memory' },
  { id: 'themes', nav: 'themes', title: 'themes gallery' },
  { id: 'keys', nav: 'keys', title: 'keyboard' },
  { id: 'mcp', nav: 'mcp', title: 'MCP and agents' },
  { id: 'setup', nav: 'setup', title: 'providers and setup' },
  { id: 'install', nav: 'install', title: 'install' },
  { id: 'limits', nav: 'limits', title: 'honest limits and roadmap' },
] as const;

export type SectionId = (typeof SECTIONS)[number]['id'];
