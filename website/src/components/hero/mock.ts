// Hero app preview: cursor movement, open, back. Small on purpose.
import { currentTheme, onThemeChange } from '../../scripts/theme';

for (const root of document.querySelectorAll<HTMLElement>('[data-mock]')) {
  const list = root.querySelector<HTMLElement>('[data-mock-list]');
  if (!list) continue;
  const rows = Array.from(list.querySelectorAll<HTMLElement>('[role="option"]'));
  const views = Array.from(root.querySelectorAll<HTMLElement>('[data-view]'));
  const readerLabel = root.querySelector('[data-reader-label]');
  const pos = root.querySelector('[data-mock-pos]');
  const themeSeg = root.querySelector('[data-mock-theme]');
  const total = rows.length;
  let cursor = 0;

  const unreadCount = () => rows.filter((r) => r.classList.contains('is-unread')).length;

  function paintCounts(): void {
    const n = String(unreadCount());
    root.querySelectorAll('[data-unread-count]').forEach((el) => (el.textContent = n));
    const badge = root.querySelector<HTMLElement>('[data-count="inbox"]');
    if (badge) {
      badge.textContent = n;
      badge.hidden = n === '0';
    }
  }

  function keepVisible(row: HTMLElement): void {
    const pad = 24;
    const top = row.offsetTop;
    const bottom = top + row.offsetHeight;
    if (top - pad < list!.scrollTop) list!.scrollTop = Math.max(0, top - pad);
    else if (bottom > list!.scrollTop + list!.clientHeight)
      list!.scrollTop = bottom - list!.clientHeight + 4;
  }

  function moveTo(i: number): void {
    cursor = Math.max(0, Math.min(total - 1, i));
    rows.forEach((r, j) => {
      const on = j === cursor;
      r.classList.toggle('is-cursor', on);
      r.setAttribute('aria-selected', on ? 'true' : 'false');
    });
    const row = rows[cursor]!;
    list!.setAttribute('aria-activedescendant', row.id);
    if (pos) pos.textContent = `${cursor + 1}/${total}`;
    keepVisible(row);
  }

  function show(viewId: string, subject?: string): void {
    views.forEach((v) => (v.hidden = v.dataset.view !== viewId));
    if (readerLabel) readerLabel.textContent = subject ? `message — ${subject}` : 'message';
  }

  function open(i: number): void {
    const row = rows[i];
    if (!row) return;
    rows.forEach((r) => r.classList.remove('is-open'));
    row.classList.add('is-open');
    if (row.classList.contains('is-unread')) {
      row.classList.remove('is-unread');
      row.querySelector('[data-unread-sr]')?.remove();
      paintCounts();
    }
    const id = row.id.replace(/^tgm-/, '');
    show(id, row.querySelector('.tgm__subject')?.textContent ?? '');
  }

  function back(): boolean {
    const wasOpen = rows.some((r) => r.classList.contains('is-open'));
    rows.forEach((r) => r.classList.remove('is-open'));
    show('help');
    return wasOpen;
  }

  list.addEventListener('keydown', (e) => {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    let handled = true;
    switch (e.key) {
      case 'j':
      case 'ArrowDown':
        moveTo(cursor + 1);
        break;
      case 'k':
      case 'ArrowUp':
        moveTo(cursor - 1);
        break;
      case 'Home':
        moveTo(0);
        break;
      case 'End':
        moveTo(total - 1);
        break;
      case 'Enter':
      case 'o':
        open(cursor);
        break;
      case 'Escape':
        handled = back();
        break;
      default:
        handled = false;
    }
    if (handled) {
      e.preventDefault();
      e.stopPropagation();
    }
  });

  list.addEventListener('click', (e) => {
    const row = (e.target as Element).closest<HTMLElement>('[role="option"]');
    if (!row) return;
    const i = rows.indexOf(row);
    moveTo(i);
    open(i);
  });

  const paintTheme = (t: string) => {
    if (themeSeg) themeSeg.textContent = t;
  };
  onThemeChange(paintTheme);
  paintTheme(currentTheme());
}
