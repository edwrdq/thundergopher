import Panel from "./Panel";
import "./app.css";

type Mail = { from: string; subject: string; date: string; unread: boolean };

const mails: Mail[] = [
  { from: "Voyage", subject: "argue is approved!", date: "Dec 14", unread: true },
  { from: "<333", subject: "cute femboys in your area", date: "Dec 14", unread: false },
  { from: "Warby Parker", subject: "glasses", date: "Dec 14", unread: true },
  { from: "Wikipedia", subject: "wikipedia!!", date: "Dec 14", unread: true },
];

const folders = ["inbox", "drafts", "sent", "starred", "trash"]

export default function App() {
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
        {mails.map((m, i) => (
          <div key={i} className={m.unread ? "row unread" : "row"}>
            <span className="from">{m.from}</span>
            <span className="subject">{m.subject}</span>
            <span className="date">{m.date}</span>
          </div>
        ))}
      </Panel>

    </div>
  );
}