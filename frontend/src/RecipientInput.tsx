import { KeyboardEvent, useMemo, useState } from "react";

export type Contact = { name: string; addr: string };

type Props = {
  value: string;
  onChange: (value: string) => void;
  contacts: Contact[];
};

const MAX = 6;

// "Name <a@b>" -> "a@b"; anything else is returned trimmed.
export function bareAddr(s: string) {
  const m = s.match(/<([^>]+)>/);
  return (m ? m[1] : s).trim();
}

// Comma/semicolon separated To field that suggests contacts for the part after
// the last separator. Arrows move, Tab or Enter accept, Esc closes only the list.
// Suggestions come from props only: no network, nothing stored.
export default function RecipientInput({ value, onChange, contacts }: Props) {
  const [open, setOpen] = useState(false);
  const [hi, setHi] = useState(0);

  const cut = Math.max(value.lastIndexOf(","), value.lastIndexOf(";")) + 1;
  const head = value.slice(0, cut);
  const part = value.slice(cut).trim().toLowerCase();

  const matches = useMemo(() => {
    if (!part) return [];
    const taken = new Set(head.split(/[,;]/).map((s) => bareAddr(s).toLowerCase()).filter(Boolean));
    const hits = contacts.filter((c) => {
      const a = c.addr.toLowerCase();
      return !taken.has(a) && (a.includes(part) || c.name.toLowerCase().includes(part));
    });
    // Prefix matches (address or any word of the name) first.
    const starts = (c: Contact) =>
      c.addr.toLowerCase().startsWith(part) ||
      c.name.toLowerCase().split(/\s+/).some((w) => w.startsWith(part));
    hits.sort((x, y) => Number(starts(y)) - Number(starts(x)));
    // Nothing to suggest if the only hit is exactly what was typed.
    if (hits.length === 1 && hits[0].addr.toLowerCase() === part) return [];
    return hits.slice(0, MAX);
  }, [contacts, head, part]);

  const show = open && matches.length > 0;
  const cur = Math.min(hi, matches.length - 1);

  const accept = (c: Contact) => {
    onChange(head + (head ? " " : "") + c.addr + ", ");
    setHi(0);
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (!show) return;
    switch (e.key) {
      case "ArrowDown": setHi(Math.min(matches.length - 1, cur + 1)); break;
      case "ArrowUp": setHi(Math.max(0, cur - 1)); break;
      case "Tab": case "Enter": accept(matches[cur]); break;
      // Closes the list only; the field keeps focus and compose stays open.
      case "Escape": setOpen(false); break;
      default: return;
    }
    e.preventDefault();
    e.stopPropagation();
  };

  return (
    <div className="picker">
      <input
        className="input"
        value={value}
        onChange={(e) => { onChange(e.target.value); setOpen(true); setHi(0); }}
        onKeyDown={onKeyDown}
        onBlur={() => setOpen(false)}
        placeholder="a@example.com, b@example.com"
        autoComplete="off"
        spellCheck={false}
        role="combobox"
        aria-expanded={show}
        aria-autocomplete="list"
      />
      {show && (
        <ul className="dropdown" role="listbox">
          {matches.map((c, i) => (
            <li
              key={c.addr}
              role="option"
              aria-selected={i === cur}
              className={i === cur ? "hi" : ""}
              onMouseEnter={() => setHi(i)}
              // mousedown + preventDefault keeps focus in the input.
              onMouseDown={(e) => { e.preventDefault(); accept(c); }}
            >
              {c.name && c.name !== c.addr ? (
                <>{c.name} <span className="muted small">{c.addr}</span></>
              ) : (
                c.addr
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
