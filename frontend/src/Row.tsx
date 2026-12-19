import { memo, useCallback } from "react";
import { Summary } from "../bindings/github.com/edwrdq/thundergopher/mail";

type Props = {
  m: Summary;
  // m's index in `mails` (dividers excluded).
  index: number;
  active: string | null;
  isCursor: boolean;
  isSelected: boolean;
  // Both must be referentially stable, or memo is defeated.
  onPick: (index: number, uid: number) => void;
  register: (index: number, el: HTMLDivElement | null) => void;
  dateText: (iso: string) => string;
};

// One mail row. Memoized so a cursor move re-renders only the rows whose
// cursor/selected state changed, not the whole list.
function Row({ m, index, active, isCursor, isSelected, onPick, register, dateText }: Props) {
  const ref = useCallback((el: HTMLDivElement | null) => register(index, el), [register, index]);
  return (
    <div
      ref={ref}
      className={"row" + (m.Unread ? " unread" : "") + (isSelected ? " selected" : "") + (isCursor ? " cursor" : "")}
      onClick={() => onPick(index, m.UID)}
    >
      <div className="row-top">
        <span className="from">
          {active && m.FromAddr.toLowerCase() === active.toLowerCase() ? "me" : m.From}
        </span>
        <span className="date">{dateText(String(m.Date))}</span>
      </div>
      <span className="subject">{m.Subject}</span>
    </div>
  );
}

export default memo(Row);
