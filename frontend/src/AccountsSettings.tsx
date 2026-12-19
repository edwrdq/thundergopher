import { ChangeEvent, FormEvent, KeyboardEvent, useRef, useState } from "react";
import { SettingsService } from "../bindings/github.com/edwrdq/thundergopher";
import { Account } from "../bindings/github.com/edwrdq/thundergopher/config";
import Swatch from "./Swatch";

// Ports stay strings while typing; converted on save.
type Form = {
  name: string;
  email: string;
  imapHost: string;
  imapPort: string;
  imapStartTLS: boolean;
  smtpHost: string;
  smtpPort: string;
  smtpStartTLS: boolean;
};

// Proton Bridge defaults.
const blank: Form = {
  name: "",
  email: "",
  imapHost: "127.0.0.1",
  imapPort: "1143",
  imapStartTLS: true,
  smtpHost: "127.0.0.1",
  smtpPort: "1025",
  smtpStartTLS: true,
};

function toForm(a: Account): Form {
  return {
    name: a.name,
    email: a.email,
    imapHost: a.imap_host,
    imapPort: String(a.imap_port),
    imapStartTLS: a.imap_starttls,
    smtpHost: a.smtp_host,
    smtpPort: a.smtp_port ? String(a.smtp_port) : "",
    smtpStartTLS: a.smtp_starttls,
  };
}

type Props = {
  accounts: Account[];
  active: string | null;
  onUse: (email: string) => void;
  onSaved: (email: string) => Promise<void>;
  onDeleted: (email: string) => Promise<void> | void;
};

export default function AccountsSettings({ accounts, active, onUse, onSaved, onDeleted }: Props) {
  const [form, setForm] = useState<Form>(blank);
  // Email of the account being edited; null means adding a new one.
  const [editing, setEditing] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  // The password is never React state: it lives only in this uncontrolled
  // input, is read once at save, and is wiped afterwards.
  const pwRef = useRef<HTMLInputElement>(null);

  // Email awaiting delete confirmation, and the state of the delete call.
  const [confirmDel, setConfirmDel] = useState<string | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [delError, setDelError] = useState<string | null>(null);

  const clearPassword = () => { if (pwRef.current) pwRef.current.value = ""; };

  const reset = () => {
    setForm(blank);
    setEditing(null);
    setError(null);
    clearPassword();
  };

  const edit = (a: Account) => {
    setForm(toForm(a));
    setEditing(a.email);
    setError(null);
    clearPassword();
  };

  const doDelete = async (email: string) => {
    if (deleting) return;
    setDelError(null);
    setDeleting(true);
    try {
      await SettingsService.DeleteAccount(email);
      setConfirmDel(null);
      if (editing === email) reset();
      await onDeleted(email);
    } catch (err) {
      setDelError(String(err));
    } finally {
      setDeleting(false);
    }
  };

  const text = (k: "name" | "email" | "imapHost" | "imapPort" | "smtpHost" | "smtpPort") =>
    (e: ChangeEvent<HTMLInputElement>) => setForm((f) => ({ ...f, [k]: e.target.value }));
  const check = (k: "imapStartTLS" | "smtpStartTLS") =>
    (e: ChangeEvent<HTMLInputElement>) => setForm((f) => ({ ...f, [k]: e.target.checked }));

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (saving) return;
    const account: Account = {
      name: form.name.trim(),
      email: form.email.trim(),
      imap_host: form.imapHost.trim(),
      imap_port: Number(form.imapPort) || 0,
      imap_starttls: form.imapStartTLS,
      smtp_host: form.smtpHost.trim(),
      smtp_port: Number(form.smtpPort) || 0,
      smtp_starttls: form.smtpStartTLS,
    };
    setError(null);
    setSaving(true);
    try {
      // Blank means "keep the current password" when editing; the backend
      // rejects a blank one for a new account.
      await SettingsService.SaveAccount(account, pwRef.current?.value ?? "");
      reset();
      await onSaved(account.email);
    } catch (err) {
      setError(String(err));
    } finally {
      setSaving(false);
    }
  };

  // Esc leaves "insert mode" so normal-mode keys work again.
  const blurOnEscape = (e: KeyboardEvent) => {
    if (e.key === "Escape" && e.target instanceof HTMLElement) e.target.blur();
  };

  return (
    <div className="settings">
      <section className="panel" data-label="accounts">
        <div className="panel-body">
          {accounts.length === 0 ? (
            <p className="muted">no accounts yet. add one below.</p>
          ) : (
            <ul className="list accounts">
              {accounts.map((a, i) => (
                <li key={a.email} className={a.email === active ? "active" : ""}>
                  <div className="account-info">
                    <span><Swatch index={i} /> {a.name || a.email}{a.email === active && <span className="muted small"> (active)</span>}</span>
                    <span className="muted small">{a.email} · {a.imap_host}:{a.imap_port}</span>
                  </div>
                  <div className="account-actions">
                    <button className="btn" disabled={a.email === active} onClick={() => onUse(a.email)}>use</button>
                    <button className="btn" onClick={() => edit(a)}>edit</button>
                    <button
                      className="btn"
                      onClick={() => { setConfirmDel(a.email); setDelError(null); }}
                    >
                      delete
                    </button>
                  </div>
                  {confirmDel === a.email && (
                    <div className="delete-confirm">
                      <span>delete {a.email}? this removes the saved password too.</span>
                      <button className="btn" disabled={deleting} onClick={() => doDelete(a.email)}>
                        {deleting ? "deleting..." : "delete"}
                      </button>
                      <button className="btn" disabled={deleting} onClick={() => setConfirmDel(null)}>cancel</button>
                      {delError && <p className="error">{delError}</p>}
                    </div>
                  )}
                </li>
              ))}
            </ul>
          )}
        </div>
      </section>

      <section className="panel" data-label={editing ? `edit: ${editing}` : "add account"}>
        <form className="panel-body account-form" onSubmit={submit} onKeyDown={blurOnEscape}>
          <label className="field">
            <span>name</span>
            <input className="input" value={form.name} onChange={text("name")} placeholder="personal" />
          </label>
          <label className="field">
            <span>email</span>
            <input
              className="input"
              type="email"
              value={form.email}
              onChange={text("email")}
              readOnly={editing !== null}
              placeholder="you@example.com"
              required
            />
          </label>

          <div className="field-row">
            <label className="field">
              <span>imap host</span>
              <input className="input" value={form.imapHost} onChange={text("imapHost")} required />
            </label>
            <label className="field">
              <span>port</span>
              <input className="input" inputMode="numeric" value={form.imapPort} onChange={text("imapPort")} required />
            </label>
            <label className="check">
              <input type="checkbox" checked={form.imapStartTLS} onChange={check("imapStartTLS")} />
              starttls
            </label>
          </div>

          <div className="field-row">
            <label className="field">
              <span>smtp host</span>
              <input className="input" value={form.smtpHost} onChange={text("smtpHost")} />
            </label>
            <label className="field">
              <span>port</span>
              <input className="input" inputMode="numeric" value={form.smtpPort} onChange={text("smtpPort")} />
            </label>
            <label className="check">
              <input type="checkbox" checked={form.smtpStartTLS} onChange={check("smtpStartTLS")} />
              starttls
            </label>
          </div>

          <label className="field">
            <span>password</span>
            <input
              ref={pwRef}
              className="input"
              type="password"
              autoComplete="off"
              placeholder={editing ? "leave blank to keep current password" : ""}
            />
          </label>

          {error && <p className="error">{error}</p>}

          <div className="form-actions">
            <button className="btn" type="submit" disabled={saving}>{saving ? "saving..." : "save"}</button>
            {editing && <button className="btn" type="button" onClick={reset}>cancel</button>}
          </div>
        </form>
      </section>
    </div>
  );
}
