// Day buckets for the mail list's date dividers.

export type Bucket = "today" | "yesterday" | "this week" | "older";

function startOfDay(d: Date) {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
}

const DAY = 24 * 60 * 60 * 1000;

// Local-calendar buckets: "today" and "yesterday" by date, "this week" for
// the 5 days before yesterday, "older" for anything earlier. Future dates
// (clock skew) count as today.
export function bucket(date: Date, now: Date): Bucket {
  // Round, so a 23- or 25-hour DST day still counts as one day.
  const days = Math.round((startOfDay(now) - startOfDay(date)) / DAY);
  if (days <= 0) return "today";
  if (days === 1) return "yesterday";
  if (days < 7) return "this week";
  return "older";
}

export type ListItem<T> =
  | { kind: "divider"; label: Bucket }
  | { kind: "row"; item: T; index: number };

// Interleaves a divider before each new bucket. `index` is the item's
// position in the ORIGINAL array: the cursor, j/k, gg/G and the "3/50"
// counter all use that, so dividers never shift them or take focus.
// Assumes items are sorted newest first (the backend sorts by date).
export function withDividers<T>(items: T[], dateOf: (t: T) => Date, now = new Date()): ListItem<T>[] {
  const out: ListItem<T>[] = [];
  let last: Bucket | null = null;
  items.forEach((item, index) => {
    const b = bucket(dateOf(item), now);
    if (b !== last) {
      out.push({ kind: "divider", label: b });
      last = b;
    }
    out.push({ kind: "row", item, index });
  });
  return out;
}
