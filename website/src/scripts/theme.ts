// Theme API shared by every island. The pre-paint script in Base.astro does
// the first read (same key, same fallback) before CSS paints.
import { DEFAULT_DARK, DEFAULT_LIGHT, THEMES, type ThemeInfo } from '../data/themes';

export const STORAGE_KEY = 'tg-theme';
/** Fired on document after every theme change. detail: { theme: string } */
export const THEME_EVENT = 'tg-themechange';

const NAME_RE = /^[a-z0-9-]+$/;

export function currentTheme(): string {
  return document.documentElement.getAttribute('data-theme') || DEFAULT_DARK;
}

export function themeInfo(name: string): ThemeInfo | undefined {
  return THEMES.find((t) => t.name === name);
}

/** Apply a theme, store it (best effort) and announce it. */
export function setTheme(name: string, persist = true): void {
  if (!NAME_RE.test(name)) return;
  document.documentElement.setAttribute('data-theme', name);
  if (persist) {
    try {
      localStorage.setItem(STORAGE_KEY, name);
    } catch {
      /* storage blocked: the choice lasts for this page view */
    }
  }
  document.dispatchEvent(new CustomEvent(THEME_EVENT, { detail: { theme: name } }));
}

/** Flip between the default dark and default light theme. */
export function toggleTheme(): void {
  const kind = themeInfo(currentTheme())?.kind ?? 'dark';
  setTheme(kind === 'dark' ? DEFAULT_LIGHT : DEFAULT_DARK);
}

export function onThemeChange(fn: (theme: string) => void): void {
  document.addEventListener(THEME_EVENT, (e) => {
    fn((e as CustomEvent<{ theme: string }>).detail.theme);
  });
}
