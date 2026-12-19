import { KeyboardEvent, useEffect, useRef, useState } from "react";

export type PickerOption = { value: string; label: string };

type Props = {
  value: string;
  options: PickerOption[];
  onChange: (value: string) => void;
};

// A themeable stand-in for <select>: WebKitGTK draws a native select's popup
// as a GTK menu that CSS can't reach. Keyboard: Enter/Space/arrows open,
// arrows move, Enter/Space pick, Esc or Tab close.
export default function Picker({ value, options, onChange }: Props) {
  const [open, setOpen] = useState(false);
  const [hi, setHi] = useState(0);
  const rootRef = useRef<HTMLDivElement>(null);

  const current = options.find((o) => o.value === value);

  // Close when clicking anywhere outside.
  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (!rootRef.current?.contains(e.target as Node)) setOpen(false);
    };
    window.addEventListener("mousedown", onDown);
    return () => window.removeEventListener("mousedown", onDown);
  }, [open]);

  const show = () => {
    setHi(Math.max(0, options.findIndex((o) => o.value === value)));
    setOpen(true);
  };
  const pick = (i: number) => {
    const o = options[i];
    if (o) onChange(o.value);
    setOpen(false);
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (!open) {
      if (["Enter", " ", "ArrowDown", "ArrowUp"].includes(e.key)) {
        e.preventDefault();
        e.stopPropagation();
        show();
      }
      return;
    }
    switch (e.key) {
      case "ArrowDown": setHi((h) => Math.min(options.length - 1, h + 1)); break;
      case "ArrowUp": setHi((h) => Math.max(0, h - 1)); break;
      case "Home": setHi(0); break;
      case "End": setHi(options.length - 1); break;
      case "Enter": case " ": pick(hi); break;
      // Esc closes only the list, not compose.
      case "Escape": setOpen(false); break;
      case "Tab": setOpen(false); return; // let focus move on
      default: return;
    }
    e.preventDefault();
    e.stopPropagation();
  };

  return (
    <div className="picker" ref={rootRef}>
      <button
        type="button"
        className="input picker-button"
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => (open ? setOpen(false) : show())}
        onKeyDown={onKeyDown}
      >
        <span className="picker-value">{current?.label ?? value}</span>
        <span className="picker-arrow" aria-hidden>{open ? "▴" : "▾"}</span>
      </button>
      {open && (
        <ul className="dropdown" role="listbox">
          {options.map((o, i) => (
            <li
              key={o.value}
              role="option"
              aria-selected={o.value === value}
              className={(i === hi ? "hi" : "") + (o.value === value ? " picked" : "")}
              onMouseEnter={() => setHi(i)}
              // mousedown + preventDefault keeps focus on the button.
              onMouseDown={(e) => { e.preventDefault(); pick(i); }}
            >
              {o.label}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
