// Theme list for scripts (toggle, status line, phase 2 gallery).
// PHASE 2 REGENERATES THIS FILE for all 22 themes in native/theme/themes,
// in the same shape, together with src/styles/themes.css.

export type ThemeKind = 'dark' | 'light';

export interface ThemeInfo {
  /** file name without .json; also the value of html[data-theme] */
  name: string;
  /** display name, as in the README theme list */
  label: string;
  kind: ThemeKind;
}

export const THEMES: readonly ThemeInfo[] = [
  { name: 'gruvbox-dark', label: 'Gruvbox Dark', kind: 'dark' },
  { name: 'gruvbox-light', label: 'Gruvbox Light', kind: 'light' },
];

export const DEFAULT_DARK = 'gruvbox-dark';
export const DEFAULT_LIGHT = 'gruvbox-light';
