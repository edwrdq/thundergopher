import { useEffect, useState } from "react";
import Panel from "./Panel";
import { MailService } from "../bindings/github.com/edwrdq/thundergopher";
import { Summary } from "../bindings/github.com/edwrdq/thundergopher/mail";
import "./app.css";

const folders = ["inbox", "drafts", "sent", "starred", "trash"]

function shortDate(iso: string) {
  return new Date(iso).toLocaleDateString(undefined, { month: "short", day: "numeric" });
}


export default function App() {

  const [mails, setMails] = useState<Summary[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    MailService.Inbox()
      .then((m) => setMails(m ?? []))
      .catch((e) => setError(String(e)))
      .finally(() => setLoading(false));
  }, []);

  return (
    <div className="layout">
      <Panel label="search" area="search">
        <input className="search" placeholder="search messages..." />
      </Panel>

      <Panel label="folders" area="folders">
        <button className="compose">compose</button>
        <ul className="list">
          {folders.map((f) => (
            <li key={f} className={f === "inbox" ? "active" : ""}>
              {f}
            </li>
          ))}
        </ul>
      </Panel>

      <Panel label="inbox" area="mail">
        {loading && <p className="muted">loading mail...</p>}
        {error && <p className="error">couldn't load mail: {error}</p>}
        {mails.map((m, i) => (
          <div key={i} className="row">
            <span className="from">{m.From}</span>
            <span className="subject">{m.Subject}</span>
            <span className="date">{shortDate(m.Date)}</span>
          </div>
        ))}
      </Panel>

    </div>
  );
}