import { useEffect, useRef, useState } from "react";
import Panel from "./Panel";
import { MailService } from "../bindings/github.com/edwrdq/thundergopher";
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


function safeHtml(html: string) {
  const csp = `<meta http-equiv="Content-Security-Policy"
    content="default-src 'none'; img-src data: cid:; style-src 'unsafe-inline'">`;
  return csp + html;
}

export default function App() {
  const [query, setQuery] = useState("");
  const [mails, setMails] = useState<Summary[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);

  const [selected, setSelected] = useState<number | null>(null);
  const [msg, setMsg] = useState<Message | null>(null);
  const [msgError, setMsgError] = useState<string | null>(null);

  // Bumped on every load; a response only lands if its id is still the latest.
  const reqId = useRef(0);
  const q = query.trim();

  useEffect(() => {
    const id = ++reqId.current;
    setLoading(true);
    setError(null);

    const load = () =>
      (q ? MailService.Search(q) : MailService.Inbox())
        .then((m) => { if (id === reqId.current) { setMails(m ?? []); setLoading(false); } })
        .catch((e) => { if (id === reqId.current) { setError(String(e)); setLoading(false); } });

    if (!q) {
      load();
      return;
    }
    const t = setTimeout(load, 350);
    return () => clearTimeout(t);
  }, [q]);

  useEffect(() => {
    if (selected === null) return;
    setMsg(null);
    setMsgError(null);
    MailService.Open(selected)
      .then(setMsg)
      .catch((e) => setMsgError(String(e)));
  }, [selected]);

  return (
    <div className="layout">
      <Panel label="search" area="search">
        <input
          className="search"
          placeholder="search messages..."
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => { if (e.key === "Escape") setQuery(""); }}
        />
      </Panel>

      <Panel label="folders" area="folders">
        <button className="compose">compose</button>
        <ul className="list">
          {folders.map((f) => (
            <li
              key={f}
              className={f === "inbox" && !q ? "active" : ""}
              onClick={f === "inbox" ? () => setQuery("") : undefined}
            >
              {f}
            </li>
          ))}
        </ul>
      </Panel>

      <Panel label={q ? `results: ${q}` : "inbox"} area="mail">
        {loading && <p className="muted">{q ? "searching..." : "loading mail..."}</p>}
        {error && <p className="error">couldn't load mail: {error}</p>}
        {!loading && !error && q && mails.length === 0 && <p className="muted">no matches</p>}
        {!loading && mails.map((m) => (
          <div
            key={m.UID}
            className={"row" + (m.UID === selected ? " selected" : "")}
            onClick={() => setSelected(m.UID)}
          >
            <div className="row-top">
              <span className="from">{m.From}</span>
              <span className="date">{shortDate(String(m.Date))}</span>
            </div>
            <span className="subject">{m.Subject}</span>
          </div>
        ))}
      </Panel>

      <Panel label="message" area="reader">
        {msgError ? (
          <p className="error">couldn't open email: {msgError}</p>
        ) : !msg ? (
          <p className="muted">{selected !== null ? "loading..." : "select an email"}</p>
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
            {msg.HTML ? (
              <iframe
                className="body"
                title="email body"
                sandbox=""
                srcDoc={safeHtml(msg.HTML)}
              />
            ) : (
              <pre className="body text">{msg.Text}</pre>
            )}
          </div>
        )}
      </Panel>
    </div>
  );
}