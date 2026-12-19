import { KeyboardEvent, MutableRefObject, useEffect, useRef, useState } from "react";
import { MailService } from "../bindings/github.com/edwrdq/thundergopher";
import { Account } from "../bindings/github.com/edwrdq/thundergopher/config";

type Props = {
  accounts: Account[];
  active: string | null;
  // Filled with this component's close request, so the global Esc action can
  // route through the discard check.
  closeRef: MutableRefObject<(() => void) | null>;
  onSent: (to: string) => void;
  onClose: () => void;
};

export default function Compose({ accounts, active, closeRef, onSent, onClose }: Props) {
  const [from, setFrom] = useState(active ?? accounts[0]?.email ?? "");
  const [to, setTo] = useState("");
  const [subject, setSubject] = useState("");
  const [body, setBody] = useState("");
  const [step, setStep] = useState<"edit" | "confirm" | "sent">("edit");
  const [sending, setSending] = useState(false);
  // Synchronous double-send guard. State updates are async, so two clicks in
  // the same frame could both see sending === false; a ref flips immediately.
  const sendingRef = useRef(false);
  // The confirm step's send button stays disabled briefly, so a double-click
  // on the edit step's send can't land on it.
  const [confirmReady, setConfirmReady] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [discarding, setDiscarding] = useState(false);

  const dirty = !!(to.trim() || subject.trim() || body.trim());

  // Re-registered every render so it always sees the current draft.
  closeRef.current = () => {
    if (sending) return;
    if (!dirty) return onClose();
    setDiscarding((d) => !d);
  };
  useEffect(() => () => { closeRef.current = null; }, [closeRef]);

  useEffect(() => {
    if (step !== "confirm") return;
    setConfirmReady(false);
    const t = setTimeout(() => setConfirmReady(true), 600);
    return () => clearTimeout(t);
  }, [step]);

  // After a successful send, show "sent" for a moment, then close.
  useEffect(() => {
    if (step !== "sent") return;
    const t = setTimeout(onClose, 900);
    return () => clearTimeout(t);
  }, [step]);

  if (accounts.length === 0) {
    return <p className="muted">add an account in settings first</p>;
  }

  const recipients = to.split(/[,;]/).map((s) => s.trim()).filter(Boolean);

  const send = async () => {
    // Checked and set before any await, so a second call can never pass.
    if (sendingRef.current || !confirmReady) return;
    sendingRef.current = true;
    setError(null);
    setSending(true);
    try {
      // Only call site of MailService.Send. Never call it from keybinds, effects, plugins or agents.
      await MailService.Send(from, to, subject, body);
      // sendingRef stays true: this draft is done and must not send again.
      setStep("sent");
      onSent(recipients.join(", "));
    } catch (err) {
      sendingRef.current = false;
      setError(String(err));
      setSending(false);
    }
  };

  // Esc leaves the field first; the global close action handles the rest.
  const blurOnEscape = (e: KeyboardEvent) => {
    if (e.key === "Escape" && e.target instanceof HTMLElement) e.target.blur();
  };

  if (step === "sent") {
    return (
      <div className="compose-view">
        <section className="panel" data-label="sent">
          <div className="panel-body compose-confirm">
            <p>sent to {recipients.join(", ")}</p>
          </div>
        </section>
      </div>
    );
  }

  if (step === "confirm") {
    return (
      <div className="compose-view">
        <section className="panel" data-label="confirm send">
          <div className="panel-body compose-confirm">
            <div><span className="muted">from</span> {from}</div>
            <div>
              <span className="muted">to</span>{" "}
              {recipients.length ? recipients.join(", ") : <span className="error">(none)</span>}
            </div>
            <div><span className="muted">subject</span> {subject || "(no subject)"}</div>
            {error && <p className="error">{error}</p>}
            <div className="form-actions">
              <button type="button" className="btn" disabled={sending || !confirmReady} onClick={send}>
                {sending ? "sending..." : confirmReady ? "send" : "wait..."}
              </button>
              <button type="button" className="btn" disabled={sending} onClick={() => setStep("edit")}>
                back
              </button>
            </div>
          </div>
        </section>
      </div>
    );
  }

  return (
    <div className="compose-view" onKeyDown={blurOnEscape}>
      <section className="panel" data-label="new message">
        <div className="panel-body compose-form">
          <label className="field">
            <span>from</span>
            <select className="input" value={from} onChange={(e) => setFrom(e.target.value)}>
              {accounts.map((a) => (
                <option key={a.email} value={a.email}>{a.name ? `${a.name} <${a.email}>` : a.email}</option>
              ))}
            </select>
          </label>
          <label className="field">
            <span>to</span>
            <input className="input" value={to} onChange={(e) => setTo(e.target.value)} placeholder="a@example.com, b@example.com" />
          </label>
          <label className="field">
            <span>subject</span>
            <input className="input" value={subject} onChange={(e) => setSubject(e.target.value)} />
          </label>
          <label className="field">
            <span>body</span>
            <textarea className="input compose-body" value={body} onChange={(e) => setBody(e.target.value)} />
          </label>

          {error && <p className="error">{error}</p>}

          {discarding ? (
            <div className="form-actions">
              <span>discard draft?</span>
              <button type="button" className="btn" onClick={onClose}>discard</button>
              <button type="button" className="btn" onClick={() => setDiscarding(false)}>keep editing</button>
            </div>
          ) : (
            <div className="form-actions">
              <button
                type="button"
                className="btn"
                disabled={!to.trim()}
                onClick={() => { setError(null); setStep("confirm"); }}
              >
                send
              </button>
            </div>
          )}
        </div>
      </section>
    </div>
  );
}
