// Account color = --acct-N by position in the account list (1-based,
// wrapping after 6). Nothing is stored: reordering accounts recolors them.
export function acctColor(index: number) {
  return `var(--acct-${(index % 6) + 1})`;
}

export default function Swatch({ index }: { index: number }) {
  if (index < 0) return null;
  return <span className="swatch" style={{ background: acctColor(index) }} aria-hidden="true" />;
}
