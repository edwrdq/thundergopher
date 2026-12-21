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
| `read_message` | `account`, `uid` | Reads one INBOX message as plain text. It also says whether the message's two text parts differ. |
| `create_draft` | `account`, `to`, `subject`, `body` | Saves a plain-text draft for you to review. |

`account` is a label or an address, as `list_accounts` returns it.
`uid` comes from `list_inbox` or `search`. `to` takes comma separated
addresses.

`read_message` reads the first `text/plain` part and the first `text/html`
part of the message. Attachments are skipped. It picks the body the same
way the thundergopher native reader does. It uses the plain part unless
that part is blank. Then it uses the HTML part. The reply starts with
these header lines:

- `body_part`: `text/plain`, `text/html` or `none`.
- `parts_differ`: `true`, `false` or `unknown`. See
  [Parts check](#parts-check).

When `parts_differ` is `true`, the reply also carries a static warning.
Only the part named in `body_part` is returned. The other part is never
returned.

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
  ],
  "draft_recipients": ["carol@example.com"]
}
```

- `read_only`: when `true`, no account can create drafts.
- `accounts`: the accounts the agent may use. An entry whose `email` is
  not in `accounts` grants nothing.
- `label`: the name the agent uses for the account.
- `drafts`: when `true`, the agent may create drafts in that account.
- `draft_recipients`: optional. Bare addresses that drafts in any account
  may be addressed to, besides that account's own address. See
  [Recipient policy](#recipient-policy).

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

Saving the config keeps keys the app does not know. Builds that include
this change keep such keys when they save, including keys inside
`accounts` entries and inside `mcp`. Builds made before this change still
erase the `mcp` section when they save. After such a save, MCP access is
off. Rebuild the apps before you use them with the server.

Clearing a section the app knows still removes it. Saving also refuses to
overwrite a config file that is not a JSON object. Two processes that save
at the same time can still lose one update.

## Recipient policy

Mail is untrusted, so a draft can only go to a short list of addresses:

- The account's own address. This is the default. It is the only address
  allowed when `draft_recipients` is absent or empty.
- The addresses in `draft_recipients`.

Rules:

- An address matches only exactly. Letters match without regard to ASCII
  case. Spaces around an entry are trimmed.
- There are no wildcards and no domain rules. `example.com` grants nothing.
- An entry such as `Name <a@b>` grants nothing. Entries must be bare
  addresses.
- If one recipient is not allowed, the whole draft is refused. Nothing is
  saved. The refusal happens before the keyring or the network is used.
- Changes apply on the next call, as for the rest of the config.

Why: mail content is untrusted. An injected agent could otherwise prepare
a draft to an attacker who holds private text. A hasty user might then
send it. Limiting drafts to your own address, plus addresses you choose,
closes that route for every other address. It does not stop an injected
agent from drafting to an address on your list. The cost of the limit is
that an agent cannot draft to a new person until you add them.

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

The maintainer has tested this server with one client, opencode. No
other client has been tested.

## Drafts

`create_draft` appends a plain-text message to the mailbox marked
`\Drafts`. The message has the `\Draft` flag and the header
`X-Thundergopher-Draft: 1`.

The subject gets `[AI draft] ` in front, unless it already starts with
`[AI draft]`. The 500-character limit applies to the subject the agent
sends, not to the prefix. Before you send a draft, remove the prefix.

The tools have no `cc` or `bcc` argument. A draft has only the `to`
addresses.

Where the draft goes: the mailbox marked `\Drafts` (RFC 6154 SPECIAL-USE),
and, only when no mailbox carries that attribute, `[Gmail]/Drafts` or
`[Google Mail]/Drafts`, and, only when neither exists, a mailbox named exactly
`Drafts` (any letter case; `Old Drafts` and `Drafts/Old` do not count). So
drafts work the same on Gmail, iCloud, Fastmail, Yahoo, Dovecot and Proton
Bridge, whichever way the server names the folder. Nothing else is guessed:
if none of these exist the tool refuses rather than put a draft somewhere the
user did not mean.

The native app now opens that folder: pick Drafts in the folders panel, put
the cursor on the draft (or open it to read it) and press `E` to edit it in
compose. The app's own draft saving (ctrl-s, and the autosave a few seconds
after you stop typing) uses the same folder and the same `\Draft` flag, and
finds it by the same SPECIAL-USE attribute first. A saved draft replaces the
earlier version of itself: the new one is stored first and then only the old
UID is removed (never a plain `EXPUNGE`; a server without UIDPLUS keeps the old
copy instead).

A draft the agent created and you then edit and save in the app is stored as a
new message: it no longer has the `X-Thundergopher-Draft: 1` header, and the
`[AI draft] ` prefix stays in the subject until you remove it. Drafts written by
the app carry a `Bcc:` header if you filled Bcc (see `native-compose.md`);
drafts from the MCP server never do, because the tool has no `bcc` argument.
The MCP server still cannot send, edit or delete anything.

Whether Proton Bridge keeps the custom header is not verified.

## Parts check

`read_message` compares the visible text of the two parts. For HTML, the
hidden text is removed first. See the threat model below. Then the check
works like this:

- URLs are dropped.
- Words are lowercased. Word order is ignored.
- In Han, kana, Thai, Lao, Khmer and Myanmar text, each character is a
  word. These scripts do not put spaces between words.

`parts_differ` is `true` when at least 8 words in one text have no match
in the other. It is also `true` when at least 3 words have no match and
they are more than a quarter of the longer text's words. It is `true`
when one text has no words and the other has some.

`parts_differ` is `unknown` when a part is over 1 MiB or cannot be
decoded. A blank plain part is not flagged as different.

## Limits

| Limit | Value |
| --- | --- |
| Calls | 30 per minute, burst of 10, per server process |
| Time per call | 30 seconds |
| `list_inbox` and `search` results | default 20, at most 50 |
| `search` query | at most 256 characters, no line breaks or NUL |
| Message text returned by `read_message` | at most 20,000 characters |
| Message bytes fetched for `read_message` | at most 1 MiB for each text part |
| Draft recipients | at most 20 |
| Draft `to` field | at most 8 KiB |
| Draft subject | at most 500 characters, from the agent, before the prefix |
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
  bodies and headers. This includes bidi controls, zero-width characters,
  tag characters, soft hyphens and variation selectors. Other default-ignorable
  code points are removed too.
  Zero width non-joiners (ZWNJ) and zero width joiners (ZWJ) are kept only
  where a script needs one. A ZWNJ is kept after a virama. A ZWJ is kept
  after a virama too. A ZWJ is also kept before a virama that follows a
  letter, as in Bengali. A ZWNJ is kept between two cursive-script letters,
  such as in Persian. A ZWJ is kept after a cursive letter. Elsewhere they
  are removed, so emoji joiner sequences break apart. A ZWNJ after a digit
  or a Latin letter inside Persian text is removed. `create_draft` still
  rejects ZWNJ and ZWJ in `to` and `subject`.
- **Hidden HTML text.** Before HTML is turned into text, these are left
  out: elements with the `hidden` attribute, `aria-hidden="true"`, and
  inline style `display:none`, `visibility:hidden`, `font-size:0` and
  `opacity:0`. A descendant that resets the size or the visibility is kept.
  HTML that cannot be parsed yields no text.
- **Tracking links and remote images.** HTML is reduced to text. Link and
  image addresses are dropped. Nothing is fetched.
- **A draft addressed to an attacker.** Recipients are limited by the
  [recipient policy](#recipient-policy). The draft is not sent. You must
  still check it before you send it.
- **Header injection.** The account, `to` and `subject` reject control,
  bidi and invisible characters. The subject and recipient names also
  reject `=?`, which would start an encoded word. Each address is parsed
  and checked.
- **Huge messages.** The limits above apply.
- **Flooding.** The rate limit applies.
- **Leaks through logs or errors.** The audit log holds no content. Errors
  are fixed messages. The IMAP library's logging is discarded.

What the server does not protect against:

- **An agent with shell or file access.** It can edit `config.json` to
  grant itself access, including the `draft_recipients` allowlist. It can
  read the keyring. It can send mail by other means.
- **Data sent to the model provider.** Anything the server returns goes to
  the model provider of the client.
- **Injected instructions that leak data through other tools.** An injected
  agent can put text it read into a draft. It can also leak that text
  through other tools it has, such as web access.
- **Hidden text the server does not remove.** The server does not apply
  stylesheets, such as `<style>` rules and classes. It does not remove:
  - white or transparent text colours;
  - zero height, width or `max-height` with `overflow:hidden`, `line-height:0`,
    `clip`, or `transform`;
  - off-screen positioning;
  - tiny non-zero sizes, or opacity above 0;
  - values using `calc()`, `var()`, `content-visibility` or `mso-hide`;
  - presentational attributes;
  - closed `<details>` content.
- **The two text parts.** `read_message` reads both parts and warns when they
  differ. That is a warning, not a block. The plain part is still what the
  agent gets, unless it is blank. Its text can reach the agent even when
  you never see it. Other mail clients, such as webmail, usually show the
  HTML part. The native reader's open-in-browser key also shows the HTML
  part, without the hidden-text removal. The native reader's own HTML-to-text
  view does not remove hidden text either. The check also misses:
  - one or two changed words, such as an account number or an inserted
    "not";
  - reordered words;
  - text written inside a URL, which is not compared.

  Legitimate mail whose two versions differ, such as mail with footers or
  image alt text, may be flagged.
- **Look-alike characters and URLs.** Homoglyphs are not detected. URLs in
  plain text mail are passed through as text.

## Smoke test status

One Proton Bridge account was tested in read-only mode:

- `list_accounts`, `list_inbox`, `search` and `read_message` succeeded.
- An unread message stayed unread after `read_message`.
- `create_draft` was refused in read-only mode.
- Bridge marks one mailbox `\Drafts` in a plain `LIST` response.

With opencode, `create_draft` made a real draft. The maintainer then
deleted it, and which mailbox it landed in was not recorded. The recipient
policy, the hidden-text handling and the subject prefix have only been
tested against an in-memory IMAP server.

The two-part reading has only been tested against an in-memory IMAP server.
