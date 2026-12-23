// Every memory number on the site, with where it comes from. One group = one
// set of conditions. Never mix numbers from different tables in a group.

export interface MemoryBar {
  name: string;
  /** what the app was doing, when the name alone does not say it */
  ctx?: string;
  mb: number;
  /** false draws the bar in grey: it is there to compare with */
  own: boolean;
}
export interface MemoryGroup {
  id: string;
  title: string;
  /** the conditions all bars of the group share */
  conditions: string;
  bars: MemoryBar[];
  note?: string;
}

const DOCS = 'https://github.com/edwrdq/thundergopher/blob/main/docs';

export const MEMORY_GROUPS: MemoryGroup[] = [
  {
    // docs/native.md, "Comparison (phase 6, measured 2026-12-19)", PSS column.
    id: 'versions',
    title: 'Inbox open: the old version and the new one',
    conditions: 'one real account, PSS',
    bars: [
      { name: 'earlier Wails version', ctx: 'web view, never released', mb: 338, own: false },
      { name: 'native app, v0.1', ctx: 'no web view', mb: 98, own: true },
    ],
  },
  {
    // docs/native-memory-breakdown.md, section 6, PSS rows, "After" column
    // (97.3 and 106.0). The 194 is docs/native-memory.md, "Real account,
    // numbers only", Wayland, "after 20 opens", PSS after.
    id: 'opened',
    title: 'Native app: after opening mail',
    conditions: 'one real account, PSS, a separate set of runs',
    bars: [
      { name: 'inbox open', mb: 97, own: true },
      { name: '5 messages opened', ctx: 'then 40 seconds idle', mb: 106, own: true },
    ],
    note: 'It takes more while you are opening mail, and more after many messages. A slightly older build reached 194 MB right after 20 messages. The Wails version was not measured after opening mail.',
  },
];

export const MEMORY_SOURCES = [
  { label: 'docs/native.md', href: `${DOCS}/native.md#comparison-phase-6-measured-2026-12-19` },
  { label: 'docs/native-memory-breakdown.md', href: `${DOCS}/native-memory-breakdown.md` },
  { label: 'docs/native-memory.md', href: `${DOCS}/native-memory.md` },
];
