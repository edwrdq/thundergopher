# MCP server

`thundergopher-mcp` is a Model Context Protocol (MCP) server. An AI agent
can use it to read your mail and to save drafts. It runs over stdio only.
It opens no network listener.

It is off by default. It can reach only the accounts you list in the
`mcp` section of the config.

## What it does

The server has five tools:

| Tool | Arguments | What it does |
| --- | --- | --- |
| `list_accounts` | none | Lists the accounts the agent may use, by label and address. |
| `list_inbox` | `account`, `limit` (optional) | Lists the newest messages in INBOX. |
| `search` | `account`, `query`, `limit` (optional) | Searches the text of INBOX messages. |
| `read_message` | `account`, `uid` | Reads one INBOX message as plain text. |
| `create_draft` | `account`, `to`, `subject`, `body` | Saves a plain-text draft for you to review. |

`account` is a label or an address, as `list_accounts` returns it.
`uid` comes from `list_inbox` or `search`. `to` takes comma separated
addresses.

Limits of the server:

- It reads INBOX only.
- It cannot send, delete, move or flag mail.
- It does not list folders or label messages.
- Its search tool is named `search`. The tool table in `spec.md` differs
  from this list. The server follows this document.

## Build

```sh
go build -tags novulkan -o bin/thundergopher-mcp ./cmd/thundergopher-mcp
```

## Configuration

The server reads the `mcp` section of `~/.config/thundergopher/config.json`
(in `$XDG_CONFIG_HOME` if that is set). Keep the `accounts` list in the
same file. Add `mcp` next to it. Do not replace the file.

```json
"mcp": {
  "read_only": false,
  "accounts": [
    { "email": "alice@example.com", "label": "work", "drafts": true },
    { "email": "bob@example.com", "label": "home", "drafts": false }
  ]
}
```

- `read_only`: when `true`, no account can create drafts.
- `accounts`: the accounts the agent may use. An entry whose `email` is
  not in `accounts` grants nothing.
- `label`: the name the agent uses for the account.
- `drafts`: when `true`, the agent may create drafts in that account.

If an email is listed twice, drafts are allowed only when every entry
allows them.

Label rules:

- A label is used when it is 1 to 32 characters from `A-Z a-z 0-9`,
  space, `_`, `.` and `-`, has no outer spaces, and is unique
  (case-insensitive) in the list.
- Otherwise the label is `account-N`. `N` is the entry's 1-based position
  in `mcp.accounts`.
- A label shaped like `account-N` is used only when it matches its own
  position.
- The account's display name is never used as a label.

The server reads the config on every call. A change applies on the next
call. No restart is needed.

The `-read-only` flag also blocks drafts. It can only make access
narrower. It cannot grant more than the config does.

Important: older builds of the thundergopher apps drop the `mcp` section
when they save the config. After that, MCP access is off. Rebuild the
apps before you use them with the server.

## Connecting a client

With Claude Code:

```sh
claude mcp add thundergopher -- /absolute/path/to/thundergopher-mcp -read-only
```

With a client that reads a JSON file:

```json
{
  "mcpServers": {
    "thundergopher": {
      "command": "/absolute/path/to/thundergopher-mcp",
      "args": ["-read-only"]
    }
  }
}
```

Remove `-read-only` to allow drafts.

The server must run in your login session. It needs the session's D-Bus
connection to reach the system keyring for account passwords.

No MCP client has been tested with this server yet.

## Drafts

`create_draft` appends a plain-text message to the mailbox marked
`\Drafts`. The message has the `\Draft` flag and the header
`X-Thundergopher-Draft: 1`.

The thundergopher apps show only the inbox. The drafts entry in their
folders panel is dimmed and cannot be clicked.
Review drafts in your mail provider's client.

Whether Proton Bridge keeps the custom header is not verified.

## Limits

| Limit | Value |
| --- | --- |
| Calls | 30 per minute, burst of 10, per server process |
| Time per call | 30 seconds |
| `list_inbox` and `search` results | default 20, at most 50 |
| `search` query | at most 256 characters, no line breaks or NUL |
| Message text returned by `read_message` | at most 20,000 characters |
| Message bytes fetched for `read_message` | at most 1 MiB |
| Draft recipients | at most 20 |
| Draft `to` field | at most 8 KiB |
| Draft subject | at most 500 characters |
| Draft body | at most 64 KiB |
| `read_message` uid | 1 to 4294967295 |
| Summary fields shown | from name 200 characters, from address 254, subject 300 |

Each tool error is a fixed short message. Error text does not include mail
content, addresses or config values.

## Audit log

Every call to one of the five tools writes one line to `mcp-audit.log` in the thundergopher
config directory (`~/.config/thundergopher/mcp-audit.log`). The file is
created with mode `0600`. The server refuses to write to a symlink or to a
file that is not regular.

Each line is JSON with these fields:

- `time`: start time, UTC.
- `tool`: tool name.
- `account`: the account label, or `-` when no account was involved.
- `count`: number of results, or 1 for a saved draft or a read message.
- `ok`: whether the call succeeded.
- `duration_ms`: duration in milliseconds.

The log holds no message content, addresses or arguments. Refused calls
are logged too.

The server only appends to the log. It is not tamper-proof: any process
that runs as you can edit it. The log is not rotated. It grows until you
remove it.

## Threat model

Mail is written by outside parties. The server treats it as untrusted.

What a malicious email might try, and what stops it:

- **Prompt injection asking the agent to send, forward or delete mail.**
  The server has no tool that does these. Tool descriptions and output say
  that mail text is untrusted data. This is guidance to the model, not a
  hard rule.
- **Forging the end marker.** Each result is fenced with markers that carry
  a fresh random 128-bit value. A message cannot guess it.
- **Hidden or bidi text.** Control and format characters are removed from
  bodies and headers. This includes bidi controls, zero-width characters
  and tag characters.
- **Tracking links and remote images.** HTML is reduced to text. Link and
  image addresses are dropped. Nothing is fetched.
- **A draft addressed to an attacker.** The draft is not sent. You must
  check the recipients before you send it.
- **Header injection.** `to` and `subject` reject CR, LF and NUL. Each
  address is parsed and checked.
- **Huge messages.** The limits above apply.
- **Flooding.** The rate limit applies.
- **Leaks through logs or errors.** The audit log holds no content. Errors
  are fixed messages. The IMAP library's logging is discarded.

What the server does not protect against:

- **An agent with shell or file access.** It can edit `config.json` to
  grant itself access. It can read the keyring. It can send mail by other
  means.
- **Data sent to the model provider.** Anything the server returns goes to
  the model provider of the client.
- **Injected instructions that leak data through other tools.** An injected
  agent can put text it read into a draft. It can also leak that text
  through other tools it has, such as web access.
- **Hidden HTML text.** Text hidden with `display:none` is still included.
  The server does not apply CSS.
- **URLs in plain text mail.** They are passed through as text.

## Smoke test status

One Proton Bridge account was tested in read-only mode:

- `list_accounts`, `list_inbox`, `search` and `read_message` succeeded.
- An unread message stayed unread after `read_message`.
- `create_draft` was refused in read-only mode.
- Bridge marks one mailbox `\Drafts` in a plain `LIST` response.

Creating a real draft has not been tested.
