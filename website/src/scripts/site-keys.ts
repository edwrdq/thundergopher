// Site-wide keyboard shortcuts and the status line's "where am I" segment.
//
// Keys (ignored while typing, with modifiers, or inside [data-keys="local"]):
//   j / k   next / previous section     g g  top     G  last section
//   t       dark / light theme           ?    keys dialog
// Sections are `main section[id]` in document order (see SECTIONS).
import { currentTheme, onThemeChange, toggleTheme } from './theme';

const reduceMotion = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches;

function sections(): HTMLElement[] {
  return Array.from(document.querySelectorAll<HTMLElement>('main section[id]'));
}

/** Index of the section whose top has passed 35% of the viewport. */
function currentIndex(list: HTMLElement[]): number {
  const line = window.innerHeight * 0.35;
  let idx = 0;
  list.forEach((s, i) => {
    if (s.getBoundingClientRect().top <= line) idx = i;
  });
  return idx;
}

function goTo(list: HTMLElement[], i: number): void {
  const target = list[Math.max(0, Math.min(list.length - 1, i))];
  if (!target) return;
  target.scrollIntoView({ behavior: reduceMotion() ? 'auto' : 'smooth', block: 'start' });
  // Move focus for keyboard and screen-reader users, without a second scroll.
  const heading = target.querySelector<HTMLElement>('h1, h2');
  (heading ?? target).focus({ preventScroll: true });
  if (target.id) history.replaceState(null, '', `#${target.id}`);
}

// ------------------------------------------------------------ status line
const secName = document.querySelector('[data-status-section]');
const secCount = document.querySelector('[data-status-count]');
const themeName = document.querySelector('[data-status-theme]');
let lastIdx = -1;

function updateSection(): void {
  const list = sections();
  if (!list.length) return;
  const i = currentIndex(list);
  if (i === lastIdx) return;
  lastIdx = i;
  const s = list[i]!;
  const name = s.dataset.section ?? s.id;
  if (secName) secName.textContent = name;
  if (secCount) secCount.textContent = `${i + 1}/${list.length}`;
  document.querySelectorAll<HTMLAnchorElement>('[data-nav-link]').forEach((a) => {
    if (a.dataset.navLink === s.id) a.setAttribute('aria-current', 'true');
    else a.removeAttribute('aria-current');
  });
}

let ticking = false;
window.addEventListener(
  'scroll',
  () => {
    if (ticking) return;
    ticking = true;
    requestAnimationFrame(() => {
      ticking = false;
      updateSection();
    });
  },
  { passive: true },
);
window.addEventListener('resize', () => {
  lastIdx = -1;
  updateSection();
});
updateSection();

const paintTheme = (t: string) => {
  if (themeName) themeName.textContent = t;
};
onThemeChange(paintTheme);
paintTheme(currentTheme());

// ------------------------------------------------------------- keys dialog
const dialog = document.getElementById('site-keys') as HTMLDialogElement | null;
function openKeys(): void {
  if (dialog && !dialog.open && typeof dialog.showModal === 'function') dialog.showModal();
}
document.querySelectorAll('[data-open-keys]').forEach((b) => b.addEventListener('click', openKeys));
// click on the backdrop closes
dialog?.addEventListener('click', (e) => {
  if (e.target === dialog) dialog.close();
});

// -------------------------------------------------------------------- keys
let pendingG = 0;

function isTyping(el: Element | null): boolean {
  if (!el) return false;
  const h = el as HTMLElement;
  return (
    h.isContentEditable ||
    ['INPUT', 'TEXTAREA', 'SELECT'].includes(h.tagName) ||
    Boolean(h.closest('[data-keys="local"]'))
  );
}

document.addEventListener('keydown', (e) => {
  if (e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey) return;
  if (isTyping(e.target as Element) || (dialog?.open && e.key !== "?")) return;
  const list = sections();
  const now = Date.now();
  switch (e.key) {
    case 'j':
      goTo(list, currentIndex(list) + 1);
      break;
    case 'k':
      goTo(list, currentIndex(list) - 1);
      break;
    case 'g':
      if (now - pendingG < 600) {
        pendingG = 0;
        goTo(list, 0);
      } else {
        pendingG = now;
        return;
      }
      break;
    case 'G':
      goTo(list, list.length - 1);
      break;
    case 't':
      toggleTheme();
      break;
    case '?':
      if (dialog?.open) dialog.close();
      else openKeys();
      break;
    default:
      return;
  }
  pendingG = 0;
  e.preventDefault();
});
