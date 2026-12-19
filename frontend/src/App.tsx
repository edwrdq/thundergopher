import { useEffect, useMemo, useRef, useState } from "react";
import Panel from "./Panel";
import AccountsSettings from "./AccountsSettings";
import Compose from "./Compose";
import Idle from "./Idle";
import Swatch from "./Swatch";
import { withDividers } from "./dates";
import { Contact, bareAddr } from "./RecipientInput";
import { keymap, formatKeys, useKeybinds } from "./keys";
import { MailService, SettingsService } from "../bindings/github.com/edwrdq/thundergopher";
import { Account } from "../bindings/github.com/edwrdq/thundergopher/config";
import { Summary, Message } from "../bindings/github.com/edwrdq/thundergopher/mail";
import "./app.css";

const folders = ["inbox", "drafts", "sent", "starred", "trash"];


function shortDate(iso: string) {
  const d = new Date(iso);
  const now = new Date();
  if (d.toDateString() === now.toDateString()) {
    return d.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
  }
  return d.toLocaleDateString([], { month: "short", day: "numeric" });
}


function fullDate(iso: string) {
  return new Date(iso).toLocaleString([], {
    weekday: "short", year: "numeric", month: "short", day: "numeric",
    hour: "numeric", minute: "2-digit",
  });
}


// Remote URLs in src=, srcset=, background= or CSS url(...). Detection only
// decides whether to show the banner; the CSP is what actually blocks loads, so
// a miss here just means no banner, never a leak.
const remoteRe =
  /\b(?:src|srcset|background)\s*=\s*["']?[^"'>]*?https?:\/\/|url\(\s*(?:["']|&quot;|&#0*39;)?\s*https?:\/\//i;

function hasRemoteContent(html: string) {
  return remoteRe.test(html);
}

// Comes before the email's own markup, so the email's styles win on equal
// specificity; only the width caps use !important, since newsletters often set
// fixed widths inline. Defaults like the font only matter for bare HTML mail.
const fitStyle = `<style>
:root { color-scheme: light; }
html { overflow-x: auto; }
body {
  margin: 0; padding: 16px; box-sizing: border-box;
  font-family: system-ui, sans-serif; line-height: 1.4;
  overflow-wrap: break-word;
}
img { max-width: 100% !important; height: auto; }
table { max-width: 100% !important; }
pre { white-space: pre-wrap; }
</style>`;

// Remote content stays blocked unless the user allowed it for this one message.
// Even then: default-src 'none', and no scripts, frames or connect-src.
function safeHtml(html: string, allowRemote: boolean) {
  const policy = allowRemote
    ? "default-src 'none'; img-src data: cid: https:; style-src 'unsafe-inline' https:; font-src https:"
    : "default-src 'none'; img-src data: cid:; style-src 'unsafe-inline'";
  return `<meta http-equiv="Content-Security-Policy" content="${policy}">` + fitStyle + html;
}

// Panel labels are drawn by CSS from data-label and can't ellipsize, so
// long text is cut here.
function clip(s: string, n = 40) {
  return s.length > n ? s.slice(0, n - 1) + "…" : s;
}

const isField = (t: EventTarget) =>
  t instanceof HTMLInputElement || t instanceof HTMLTextAreaElement || t instanceof HTMLSelectElement;

// Readable text for a failed mail call, plus the raw error for .muted.small.
function mailErrorText(err: string) {
  return /connection refused|dial/i.test(err)
    ? "couldn't reach the mail server (is Proton Bridge running?)"
    : "couldn't load mail";
}

export default function App() {
  // null while the first load is in flight.
  const [accounts, setAccounts] = useState<Account[] | null>(null);
  const [accountsError, setAccountsError] = useState<string | null>(null);
  // Email of the account the mail panels show.
  const [active, setActive] = useState<string | null>(null);
  const [view, setView] = useState<"mail" | "settings" | "compose">("mail");
  // Set by Compose; routes Esc through its discard-draft check.
  const composeClose = useRef<(() => void) | null>(null);
  // Prefill for the next compose (a reply), and a counter that remounts
  // Compose so each reply starts fresh.
  const [composeInit, setComposeInit] = useState<{ to: string; subject: string } | null>(null);
  const [composeSeq, setComposeSeq] = useState(0);
  // Addresses sent to in this session, for To autofill. Memory only.
  const [sentTo, setSentTo] = useState<string[]>([]);
  // Bumped to reload the inbox without changing query or account.
  const [reload, setReload] = useState(0);

  const [query, setQuery] = useState("");
  const [mails, setMails] = useState<Summary[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);

  const [selected, setSelected] = useState<number | null>(null);
  const [msg, setMsg] = useState<Message | null>(null);
  const [msgError, setMsgError] = useState<string | null>(null);
  const [opening, setOpening] = useState(false);
  // Account the current list belongs to; the list is cleared only when it changes.
  const listOwner = useRef<string | null>(null);
  // Per-message permission to load remote content; reset on every open.
  const [allowRemote, setAllowRemote] = useState(false);
  const hasRemote = useMemo(() => !!msg?.HTML && hasRemoteContent(msg.HTML), [msg]);

  // Keyboard cursor in the mail list; separate from the opened email.
  const [cursor, setCursor] = useState(0);
  const [mode, setMode] = useState<"NORMAL" | "SEARCH" | "INSERT">("NORMAL");
  // Vim-style one-line message in the status bar; clears itself.
  const [status, setStatus] = useState<{ text: string; error: boolean } | null>(null);
  const statusTimer = useRef<number | undefined>(undefined);
  const [help, setHelp] = useState(false);
  // Grid area of the panel holding keyboard focus; "mail" when nothing is
  // focused, since normal-mode keys then drive the mail list.
  const [focusArea, setFocusArea] = useState("mail");
  const searchRef = useRef<HTMLInputElement>(null);
  const textBodyRef = useRef<HTMLPreElement>(null);
  const rowRefs = useRef<(HTMLDivElement | null)[]>([]);

  // Bumped on every load; a response only lands if its id is still the latest.
  const reqId = useRef(0);
  const q = query.trim();

  useEffect(() => { setCursor(0); }, [mails]);
  useEffect(() => { rowRefs.current[cursor]?.scrollIntoView({ block: "nearest" }); }, [cursor]);

  const say = (text: string, error = false) => {
    setStatus({ text, error });
    clearTimeout(statusTimer.current);
    statusTimer.current = window.setTimeout(() => setStatus(null), 4000);
  };
  useEffect(() => () => clearTimeout(statusTimer.current), []);

  const refreshAccounts = () =>
    SettingsService.Accounts()
      .then((a) => {
        const list = a ?? [];
        setAccounts(list);
        setAccountsError(null);
        setActive((cur) => (cur && list.some((x) => x.email === cur) ? cur : list[0]?.email ?? null));
      })
      .catch((e) => {
        setAccounts((cur) => cur ?? []);
        setAccountsError(String(e));
      });

  const switchAccount = (email: string) => {
    if (email === active) return;
    setActive(email);
    setSelected(null);
    setMsg(null);
    setMsgError(null);
    const list = accounts ?? [];
    say(`switched to ${email} [${list.findIndex((a) => a.email === email) + 1}/${list.length}]`);
  };

  const cycleAccount = (dir: number) => {
    const list = accounts ?? [];
    if (list.length === 0) return say("E: no accounts (gs opens settings)", true);
    if (list.length === 1) return say(`E: only one account (${list[0].email})`, true);
    const i = list.findIndex((a) => a.email === active);
    switchAccount(list[(i + dir + list.length) % list.length].email);
  };

  const onAccountSaved = async (email: string) => {
    await refreshAccounts();
    setReload((n) => n + 1);
    say(`account saved: ${email}`);
  };

  const onAccountDeleted = async (email: string) => {
    await refreshAccounts();
    // refreshAccounts already moved `active` off the deleted account.
    if (email === active) {
      setSelected(null);
      setMsg(null);
      setMsgError(null);
      setMails([]);
    }
    say(`deleted ${email}`);
  };

  // To autofill: senders in the loaded list plus addresses sent to this
  // session, one entry per address (keeping a display name when there is one).
  const contacts = useMemo(() => {
    const byAddr = new Map<string, Contact>();
    for (const a of sentTo) {
      const addr = bareAddr(a);
      if (addr) byAddr.set(addr.toLowerCase(), { name: "", addr });
    }
    for (const m of mails) {
      if (!m.FromAddr) continue;
      const key = m.FromAddr.toLowerCase();
      const name = m.From !== m.FromAddr ? m.From : "";
      if (!byAddr.get(key)?.name) byAddr.set(key, { name, addr: m.FromAddr });
    }
    return [...byAddr.values()];
  }, [mails, sentTo]);

  // Only fills the compose form; sending still needs the Send button + confirm.
  const openCompose = (init: { to: string; subject: string } | null = null) => {
    if (view === "compose" && !init) return; // keep the current draft
    setComposeInit(init);
    setComposeSeq((n) => n + 1);
    setView("compose");
  };

  const activeIndex = accounts?.findIndex((a) => a.email === active) ?? -1;
  const activeAccount = activeIndex >= 0 ? accounts?.[activeIndex] : undefined;
  const listItems = useMemo(() => withDividers(mails, (m) => new Date(String(m.Date))), [mails]);
  const unreadCount = useMemo(() => mails.filter((m) => m.Unread).length, [mails]);

  // Live panel labels, system24 style ("Online — 812").
  const listLabel = (() => {
    const base = q ? `results: ${clip(q, 24)}` : "inbox";
    if (!active || (loading && mails.length === 0)) return base;
    return `${base} — ${mails.length}` + (unreadCount ? ` · ${unreadCount} new` : "");
  })();
  const readerLabel = msg ? `message — ${clip(msg.Subject || "(no subject)")}` : "message";

  const busyText = opening ? "opening..." : loading ? (q ? "searching..." : "loading...") : "";

  const move = (i: number) => setCursor(Math.max(0, Math.min(mails.length - 1, i)));
  // HTML bodies live in a sandboxed (opaque-origin) iframe we can't script, so
  // only plain-text bodies can be scrolled from here.
  const scrollBody = (dir: number) => {
    const el = textBodyRef.current;
    if (el) el.scrollBy({ top: (dir * el.clientHeight) / 2 });
  };

  useKeybinds({
    down: () => move(cursor + 1),
    up: () => move(cursor - 1),
    first: () => move(0),
    last: () => move(mails.length - 1),
    open: () => { const m = mails[cursor]; if (m) { setSelected(m.UID); setView("mail"); } },
    search: () => searchRef.current?.focus(),
    halfDown: () => scrollBody(1),
    halfUp: () => scrollBody(-1),
    loadRemote: () => { if (msg && hasRemote) setAllowRemote(true); },
    help: () => setHelp((h) => !h),
    close: () => {
      if (help) setHelp(false);
      else if (view === "compose" && composeClose.current) composeClose.current();
      else setView("mail");
    },
    nextAccount: () => cycleAccount(1),
    prevAccount: () => cycleAccount(-1),
    settings: () => setView((v) => (v === "settings" ? "mail" : "settings")),
    compose: () => openCompose(),
    reply: () => {
      if (view !== "mail" || !msg) return say("E: open an email first to reply", true);
      const subj = (msg.Subject ?? "").trim();
      // Keep an existing "Re:" (any case) instead of doubling it.
      const subject = /^re\s*:/i.test(subj) ? subj : `Re: ${subj}`.trim();
      openCompose({ to: msg.FromAddr, subject });
    },
  });

  useEffect(() => { refreshAccounts(); }, []);

  useEffect(() => {
    const id = ++reqId.current;
    setError(null);
    if (listOwner.current !== active) {
      listOwner.current = active;
      setMails([]);
    }
    if (!active) {
      setMails([]);
      setLoading(false);
      return;
    }
    setLoading(true);

    const load = () =>
      (q ? MailService.Search(active, q) : MailService.Inbox(active))
        .then((m) => { if (id === reqId.current) { setMails(m ?? []); setLoading(false); } })
        .catch((e) => { if (id === reqId.current) { setError(String(e)); setLoading(false); } });

    if (!q) {
      load();
      return;
    }
    const t = setTimeout(load, 350);
    return () => clearTimeout(t);
  }, [q, active, reload]);

  useEffect(() => {
    if (selected === null || !active) return;
    let stale = false;
    setMsg(null);
    setMsgError(null);
    setAllowRemote(false);
    setOpening(true);
    MailService.Open(active, selected)
      .then((m) => { if (!stale) { setMsg(m); setOpening(false); } })
      .catch((e) => { if (!stale) { setMsgError(String(e)); setOpening(false); } });
    return () => { stale = true; };
  }, [selected, active]);

  // One mail row; `i` is the message's index in `mails` (dividers excluded).
  const renderRow = (m: Summary, i: number) => (
    <div
      key={m.UID}
      ref={(el) => { rowRefs.current[i] = el; }}
      className={"row" + (m.Unread ? " unread" : "") + (m.UID === selected ? " selected" : "") + (i === cursor ? " cursor" : "")}
      onClick={() => { setCursor(i); setSelected(m.UID); setView("mail"); }}
    >
      <div className="row-top">
        <span className="from">
          {active && m.FromAddr.toLowerCase() === active.toLowerCase() ? "me" : m.From}
        </span>
        <span className="date">{shortDate(String(m.Date))}</span>
      </div>
      <span className="subject">{m.Subject}</span>
    </div>
  );

  return (
    <div
      className="layout"
      onFocus={(e) => {
        const area = (e.target as HTMLElement).closest<HTMLElement>("[data-area]")?.dataset.area;
        setFocusArea(area ?? "mail");
      }}
      onBlur={(e) => {
        // Focus left the app's panels entirely (e.g. a field was blurred).
        if (!e.relatedTarget) setFocusArea("mail");
      }}
    >
      <Panel label="search" area="search" focused={focusArea === "search"}>
        <input
          ref={searchRef}
          className="search"
          placeholder="search messages... (/)"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onFocus={() => setMode("SEARCH")}
          onBlur={() => setMode("NORMAL")}
          onKeyDown={(e) => {
            if (e.key !== "Escape") return;
            if (!q) setQuery("");
            e.currentTarget.blur();
          }}
        />
      </Panel>

      <Panel label="folders" area="folders">
        <button className="compose-entry" onClick={() => openCompose()}>
          <span className="plus">+</span>
          <span className="folder-name">compose</span>
          <span className="key-hint">c</span>
        </button>
        <div className="section-head">mailboxes</div>
        <ul className="list folders">
          {folders.map((f) =>
            f === "inbox" ? (
              <li key={f} className={!q ? "active" : ""} onClick={() => { setQuery(""); setView("mail"); }}>
                <span className="glyph">#</span>
                <span className="folder-name">{f}</span>
                {!q && mails.length > 0 && (unreadCount > 0
                  ? <span className="badge" title={`${unreadCount} unread`}>{unreadCount}</span>
                  : <span className="count">{mails.length}</span>)}
              </li>
            ) : (
              // Not implemented yet: dimmed, no click handler.
              <li key={f} className="soon" title="not yet" aria-disabled="true">
                <span className="glyph">#</span>
                <span className="folder-name">{f}</span>
              </li>
            ),
          )}
        </ul>
        <div className="section-head">account</div>
        <ul className="list settings-link">
          <li
            className={view === "settings" ? "active" : ""}
            onClick={() => setView((v) => (v === "settings" ? "mail" : "settings"))}
          >
            settings
          </li>
        </ul>
      </Panel>

      <Panel label={listLabel} area="mail" focused={focusArea === "mail"}>
        {accounts === null && <p className="muted">loading accounts...</p>}
        {accountsError && <p className="error">couldn't load accounts: {accountsError}</p>}
        {accounts !== null && !accountsError && accounts.length === 0 && (
          <p className="muted">
            no accounts yet ·{" "}
            <button className="btn" onClick={() => setView("settings")}>open settings (gs)</button>
          </p>
        )}
        {error && (
          <p className="error">
            {mailErrorText(error)}
            <br />
            <span className="muted small">{error}</span>
          </p>
        )}
        {loading && mails.length === 0 && <p className="muted">{q ? "searching..." : "loading mail..."}</p>}
        {!loading && !error && active && mails.length === 0 && (
          <p className="muted">
            {q ? `no matches for '${clip(q, 30)}' · / edits the search` : "no mail in the last 14 days"}
          </p>
        )}
        {listItems.map((x) => x.kind === "divider"
          // Not focusable and not in `mails`, so j/k, gg/G and n/total skip it.
          ? <div key={`d-${x.label}`} className="divider" role="separator" aria-hidden="true">{x.label}</div>
          : renderRow(x.item, x.index))}
      </Panel>

      {view === "compose" ? (
        <Panel label={composeInit ? "compose — reply" : "compose"} area="reader" focused={focusArea === "reader"}>
          <div
            onFocusCapture={(e) => { if (isField(e.target)) setMode("INSERT"); }}
            onBlurCapture={() => setMode("NORMAL")}
          >
            <Compose
              key={composeSeq}
              initial={composeInit}
              accounts={accounts ?? []}
              active={active}
              closeRef={composeClose}
              contacts={contacts}
              onSent={(to) => {
                setSentTo((s) => [...s, ...to]);
                say(`sent: message to ${to.join(", ")}`);
              }}
              onClose={() => { setView("mail"); setMode("NORMAL"); }}
            />
          </div>
        </Panel>
      ) : view === "settings" ? (
        <Panel label="settings" area="reader" focused={focusArea === "reader"}>
          <div
            onFocusCapture={(e) => { if (e.target instanceof HTMLInputElement) setMode("INSERT"); }}
            onBlurCapture={() => setMode("NORMAL")}
          >
            <AccountsSettings
              accounts={accounts ?? []}
              active={active}
              onUse={switchAccount}
              onSaved={onAccountSaved}
              onDeleted={onAccountDeleted}
            />
          </div>
        </Panel>
      ) : (
        <Panel label={readerLabel} area="reader">
          {msgError ? (
            <p className="error">
              {mailErrorText(msgError).replace("load mail", "open email")}
              <br />
              <span className="muted small">{msgError}</span>
            </p>
          ) : !msg ? (
            selected !== null ? (
              <p className="muted">opening...</p>
            ) : (
              <Idle
                account={activeAccount}
                accountIndex={activeIndex}
                scope={q ? `results: ${q}` : "inbox"}
                total={mails.length}
                unread={unreadCount}
                loading={loading}
              />
            )
          ) : (
            <div className="reader">
              <header className="reader-head">
                <h2>{msg.Subject || "(no subject)"}</h2>
                <div className="meta">
                  <span className="meta-from">
                    {msg.From || msg.FromAddr}
                    {msg.From && <span className="muted small"> &lt;{msg.FromAddr}&gt;</span>}
                  </span>
                  <span className="muted small">{fullDate(String(msg.Date))}</span>
                </div>
              </header>
              {hasRemote && !allowRemote && (
                <div className="remote-banner">
                  <span>Remote content blocked to protect your privacy</span>
                  <button onClick={() => setAllowRemote(true)}>load remote content (i)</button>
                </div>
              )}
              {msg.HTML ? (
                <iframe
                  className="body"
                  title="email body"
                  sandbox=""
                  srcDoc={safeHtml(msg.HTML, allowRemote)}
                />
              ) : (
                <pre ref={textBodyRef} className="body text">{msg.Text}</pre>
              )}
            </div>
          )}
        </Panel>
      )}

      <div className="status" style={{ gridArea: "status" }}>
        <span className="status-left">
          <span className="mode">{mode}</span>
          {status ? (
            <span className={status.error ? "error" : ""}>{status.text}</span>
          ) : (
            busyText && <span className="muted">{busyText}</span>
          )}
        </span>
        <span className="status-right">
          {mails.length > 0 && (
            <span className="seg">{q ? "results" : "inbox"} {Math.min(cursor, mails.length - 1) + 1}/{mails.length}</span>
          )}
          <span className="seg">
            <Swatch index={activeIndex} /> {active ?? "no account"}
            {active && accounts && accounts.length > 1 && (
              <span className="muted"> {accounts.findIndex((a) => a.email === active) + 1}/{accounts.length}</span>
            )}
          </span>
          <span className="seg muted">? keys</span>
        </span>
      </div>

      {help && (
        <div className="help-backdrop" onClick={() => setHelp(false)}>
          <div className="help" onClick={(e) => e.stopPropagation()}>
            <h2>keys</h2>
            <table>
              <tbody>
                {keymap.map((b) => (
                  <tr key={b.keys}>
                    <td className="help-keys">{formatKeys(b.keys)}</td>
                    <td>{b.desc}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            <p className="muted small">mail is only ever sent by clicking send; no key sends mail.</p>
          </div>
        </div>
      )}
    </div>
  );
}