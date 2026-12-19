import { Action, formatKeys, keymap } from "./keys";
import { Account } from "../bindings/github.com/edwrdq/thundergopher/config";
import Swatch from "./Swatch";

// The keys worth seeing at a glance; the full list is behind `?`.
const shown: [Action, string][] = [
  ["down", "next"],
  ["up", "previous"],
  ["open", "open"],
  ["reply", "reply"],
  ["compose", "compose"],
  ["search", "search"],
  ["nextAccount", "next account"],
  ["settings", "settings"],
  ["help", "all keys"],
];

// Every bind for an action, from keymap, so this can't drift from the real keys.
function keysFor(action: Action) {
  return keymap.filter((b) => b.action === action).map((b) => formatKeys(b.keys)).join(" / ");
}

type Props = {
  account: Account | undefined;
  accountIndex: number;
  // "inbox", or "results: foo" while searching.
  scope: string;
  total: number;
  unread: number;
  loading: boolean;
};

// Shown in the reader when no message is open.
export default function Idle({ account, accountIndex, scope, total, unread, loading }: Props) {
  return (
    <div className="idle">
      {account ? (
        <div className="idle-account">
          <span><Swatch index={accountIndex} /> {account.name || account.email}</span>
          {account.name && <span className="muted small">{account.email}</span>}
        </div>
      ) : (
        <p className="muted">no accounts yet · gs opens settings</p>
      )}
      {account && (
        <p className="muted idle-counts">
          {loading && total === 0
            ? "loading..."
            : `${scope} — ${total} message${total === 1 ? "" : "s"} · ${unread} unread`}
        </p>
      )}
      <div className="idle-keys">
        {shown.map(([action, label]) => (
          <div key={action} className="idle-key">
            <span className="help-keys">{keysFor(action)}</span>
            <span>{label}</span>
          </div>
        ))}
      </div>
    </div>
  );
}
