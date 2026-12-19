# Performance audit (read-only)

Scope: `mail/imap.go`, `mail/message.go`, `mailservice.go`. Nothing in the app was changed; this file proposes changes only.
Benchmarks: `mail/perf_bench_test.go`. Reproduce with `go test -run '^$' -bench . -benchmem -count 3 ./mail`.

## Method and limits

- `go version go1.27.4-X:nodwarf5 linux/amd64`, CPU `13th Gen Intel(R) Core(TM) i7-13620H` (16 threads).
- IMAP benchmarks run against an in-process `imapserver` + `imapmemserver` (already in the module cache, no go.mod change) behind a TLS listener on 127.0.0.1 with a throwaway self-signed cert and a fake user/password. No real server, keyring or `~/.config` is touched.
- **Network RTT is about 0 in these runs.** They measure CPU, allocations, handshake crypto and bytes on the wire only. Anything that depends on real latency or a real provider's login cost is an explicitly labeled ESTIMATE below, not a measurement.
- Numbers are the median of `-count 3`; run-to-run spread was under 5%.
- `srv-bytes/op` is the number of TLS bytes the server wrote to the client (response size).

## Measured results

| Benchmark | ns/op (median) | B/op | allocs/op | extra |
|---|---|---|---|---|
| SanitizeHTML_PolicyBuiltOnce_40KB (what message.go does) | 736,064 | 466,677 | 13,630 | 56 MB/s |
| SanitizeHTML_PolicyBuiltPerCall_40KB | 987,068 | 700,985 | 14,463 | 42 MB/s |
| BuildPolicyOnly | 193,948 | 234,009 | 832 | |
| ParseMIME_AlternativeHTMLText_40KB_NoSanitize (same loop as Open) | 28,624 | 115,802 | 105 | |
| TLSHandshake_Localhost_LowerBoundOnly | 504,168 | 118,007 | 838 | lower bound only |
| IMAP_DialLoginLogout_InProcess | 635,700 | 143,892 | 1,010 | |
| Inbox_NewConnPerCall_200msgs (exported `Inbox`) | 3,660,000 | 5,684,559 | 80,535 | 68,303 srv-bytes |
| Inbox_ReusedConn_200msgs (same work, connection reused) | 3,105,363 | 5,540,831 | 79,543 | |
| FetchEnvelopes_All200 | 2,412,471 | 3,825,488 | 69,459 | 64,921 srv-bytes |
| FetchEnvelopes_Last50of200 | 633,990 | 957,876 | 17,448 | 16,347 srv-bytes |
| FetchOne_EnvelopeOnly | 59,314 | 21,528 | 391 | 372 srv-bytes |
| FetchOne_FullBodyPeek30KB (what `Open` fetches) | 140,016 | 163,838 | 493 | 32,537 srv-bytes |
| Open_NewConnPerCall_30KB (exported `Open`, end to end) | 1,694,024 | 888,215 | 12,059 | |
| InboxAll_3Accounts_Goroutines (exported `InboxAll`) | 4,572,677 | 17,075,986 | 241,600 | |
| InboxAll_3Accounts_SequentialLoop (reference loop) | 10,806,124 | 17,048,661 | 241,623 | |

Raw header of the run: `goos: linux goarch: amd64 pkg: github.com/edwrdq/thundergopher/mail cpu: 13th Gen Intel(R) Core(TM) i7-13620H`.

## Corrections to the brief

- `mail.InboxAll` is NOT sequential. `mail/imap.go:139-150` starts one goroutine per account and collects over a channel. The sequential comparison above is a reference loop, not the shipped code. Parallelism already gives 4.57 ms vs 10.8 ms (2.4x) for 3 local accounts. What is missing is a concurrency limit and cancellation, not parallelism (finding 6).
- The sanitizer policy is already built once: `htmlPolicy` is a package-level var (`mail/message.go:14-20`). No change needed. Building per call would cost +251 us and +234 KB per message (+34% time), so keep it as is.
- What IS sequential in `MailService.InboxAll` is the work before the goroutines: `config.Load()` and one keyring lookup per account (`mailservice.go:73-83`). Not measurable offline (touches the real keyring); the keyring is a D-Bus call on Linux, so treat as an unmeasured risk (finding 7).

## Findings, ranked by impact vs effort

| # | Finding | Impact | Effort | Risk |
|---|---|---|---|---|
| 1 | `Open` leaks a socket + 2 goroutines on every error path (confirmed) | Reliability, not speed | trivial (1 line) | none |
| 2 | New TCP+TLS+LOGIN on every Inbox/Search/Open | High (latency, est. 50% of an Inbox call) | medium | medium |
| 3 | `Open` downloads the whole message incl. attachments (`BODY[]`) | High for messages with attachments | medium | low-medium |
| 4 | `Inbox` fetches envelopes for every message in the window, keeps 50 | Medium: 3.8x CPU and 4x wire bytes for 200 msgs | low | low |
| 5 | Local envelope cache keyed on UIDVALIDITY/UID | High perceived speed (instant first paint) | high | medium |
| 6 | `InboxAll` unbounded goroutines, no ctx/timeout | Low now, matters with many accounts or a hung server | low | low |
| 7 | Sequential `config.Load` + keyring reads per call/account | Unmeasured; likely small | low | low |
| 8 | Search uses `TEXT` (full-body search on the server) | Server-side, provider dependent | low | low |

### 1. `Open` never closes the connection on error paths (confirmed leak)

- Evidence: `mail/message.go:33-62`. Unlike `Inbox`/`Search` (`mail/imap.go:53`, `:124`, `defer c.Close()`), `Open` has no `defer c.Close()`. Early returns on login failure, select failure, fetch failure and "not found" leave the client open.
- Measured (throwaway test, deleted): 30 `Open` calls with a wrong password raised goroutines from 3 to 63 (2 per call, plus an open socket each). The success path did not leak (3 -> 3) because the server closes after LOGOUT, but that relies on the server.
- Change: add `defer c.Close()` right after the `dial` error check, as in `Inbox`.
- Gain: no leaked fds/goroutines when the user re-tries a bad password or the network drops mid-open. Effort trivial. Risk none.
- Same function: `m.Envelope` is dereferenced at `message.go:57` without a nil check (`Inbox` checks at `imap.go:99`), and `io.ReadAll` errors are ignored (`message.go:81`), so a truncated part yields a silently partial body.

### 2. Dial + login on every call

- Evidence: `mail/imap.go:39-48` (`dial`), used by `Inbox` (`:53`), `Search` (`:124`), `Open` (`message.go:34`); each also does `Login` and `Logout`. `mailservice.go:48-67` calls them per UI action with no reuse.
- Measured (zero-latency, CPU only): dial+login+logout = 0.64 ms; a localhost TLS handshake alone = 0.50 ms (lower bound). End-to-end `Inbox` is 3.66 ms with a new connection vs 3.11 ms reused, so setup is 0.55 ms (15%) of CPU time here. In-process, setup is cheap; it is not where the local time goes.
- ESTIMATE (not measured; assumes nothing about any provider): over a real link the setup costs round trips, not CPU. A fresh call is TCP connect (1 RTT) + TLS 1.3 handshake (1 RTT) + LOGIN (1 RTT) before the first useful command, then SELECT, SEARCH, FETCH, LOGOUT (4 RTT). That is about 3 of 7 round trips (about 43%) of a call being pure setup, plus the server's own authentication time, which for large providers is commonly 100s of ms. At an assumed 50 ms RTT that is about 150 ms of setup per click, before server auth time. Re-measure against a real account in a manual session before committing to this.
- Change: a small per-account connection pool/session holder in `mail` (one `*imapclient.Client` per account, lazily dialed, mutex-guarded, re-dial on error, idle timeout around 5 min, `Close` on app shutdown and on account removal/password change). Optionally `IDLE`/`NOOP` keepalive later. Keep the public function signatures by having them take a session.
- Gain: removes about 3 RTT + server auth per call (estimate). Effort medium. Risk medium: stale connection handling, server-side idle disconnects (30 min typical, but some drop at 10), concurrent commands on one client (go-imap v2 client is not safe for concurrent `Select`, so serialize per account), credential change invalidation.

### 3. `Open` fetches the entire raw message

- Evidence: `mail/message.go:44-49` fetches `BODY.PEEK[]` (empty section = whole RFC 5322 message), then parses and discards everything except text/html and text/plain parts (`:70-86`).
- Measured: envelope-only fetch 372 wire bytes / 59 us; full body 32,537 wire bytes / 140 us for a 30 KB message (87x the bytes, 2.4x the CPU; the fixture has no attachments). With a 5 MB attachment the wire cost is dominated by the attachment, which `Open` never uses. Parsing itself is cheap (28.6 us); sanitizing 40 KB HTML is 736 us and is the dominant CPU part of `Open` locally, so do not expect CPU gains from parse changes.
- Change: fetch `BODYSTRUCTURE` first, then `BODY.PEEK[n]` for only the `text/html` and `text/plain` parts (decode by the part's transfer encoding and charset; `go-imap` exposes `FetchItemBodySection{Part: []int{...}}`). Fallback to `BODY.PEEK[]` capped with `Partial` (e.g. first 1 MB) if structure is unusual. This adds one round trip, so combine with finding 2 or fetch `BODYSTRUCTURE` together with the envelope in the Inbox fetch and cache it.
- Gain: proportional to attachment size (ESTIMATE: a message with a 5 MB attachment goes from about 5 MB to tens of KB on the wire). Effort medium. Risk low-medium: nested multiparts, inline images referenced by `cid:`, and charset decoding must keep working (the current code relies on `go-message/charset` import).
- Related, in `Open`: `Peek: true` is already used (does not set `\Seen`); good. Sanitizer runs on the full HTML each open: caching the sanitized result per (account, UIDVALIDITY, UID) would save about 0.7 ms per 40 KB, only worth it as part of the cache in finding 5.

### 4. Envelope fetch covers the whole window, then truncates to 50

- Evidence: `mail/imap.go:77-97` SEARCH SINCE `days` returns all matching sequence numbers, `summaries` fetches ENVELOPE for all of them, sorts, then slices to `n` (`:110-116`).
- Measured on 200 messages in the window: all 200 = 2.41 ms, 3.83 MB allocated, 64.9 KB wire; newest 50 only = 0.63 ms, 0.96 MB, 16.3 KB wire (3.8x less CPU, 4x less wire). Cost is linear (about 12 us and 19 KB alloc per envelope), so a busy inbox (2000 messages in 14 days) would be roughly 10x worse (ESTIMATE by linear extrapolation).
- Change: SEARCH results are in ascending sequence order; take the last `n` of `found.AllSeqNums()` (highest sequence numbers are the newest in practice) before fetching, and sort only those. If strict date ordering matters (sent-date vs arrival order can differ), fetch `INTERNALDATE` only for all, pick top n, then fetch envelopes for those; or use `SORT`/`ESEARCH MAX` when the server advertises it. Also drop the `Since` filter in favor of "last n" if the UI really wants the newest 50.
- Gain: 3.8x CPU and 4x wire for a 200-message window, scaling with window size. Effort low. Risk low: ordering is by arrival rather than Date header unless the two-step variant is used.

### 5. Local envelope cache

- What is cached: `Summary` rows (UID, From, Subject, Date) plus, later, `BODYSTRUCTURE` and sanitized bodies, per account per mailbox.
- Key: `(account email, mailbox, UIDVALIDITY, UID)`. UIDs are only stable while `UIDVALIDITY` is unchanged; envelopes are immutable per UID, so entries never need updating, only adding and pruning.
- Invalidation: on `SELECT` read `UIDVALIDITY` and `UIDNEXT` (already returned in `box` at `imap.go:63`, currently ignored). If `UIDVALIDITY` differs from the stored value, drop that mailbox's cache. Otherwise fetch only UIDs `>= storedUIDNEXT` (`UID FETCH stored:*`), which turns a refresh into a tiny delta. Deletions: either a `UID SEARCH` of the cached range (cheap, UIDs only) or `CONDSTORE`/`QRESYNC` when advertised; flag changes do not affect the summary fields shown.
- Storage: one file per account under `os.UserCacheDir()/thundergopher/<account-hash>/INBOX.json` (or a single SQLite file if `modernc.org/sqlite` is acceptable as a new dependency; do not add it without a decision). Not in `~/.config` (that is for settings and holds no secrets either way). Never store passwords; consider that cached subjects and senders are personal data on disk, so use mode 0600 and a "clear cache" action in settings.
- Gain (ESTIMATE): first paint from disk in about 1 ms instead of dial+login+select+search+fetch (3.7 ms CPU plus at least 7 RTT over a real link), with the network refresh happening in the background; the delta fetch after that is usually 0-5 envelopes. Effort high (new storage layer, background refresh events to the frontend, cache bounds). Risk medium: stale/incorrect data if invalidation is wrong; schema versioning.
- Sequence: do findings 1, 4 first; the cache is most valuable once findings 2 and 4 exist.

### 6. `InboxAll` has no concurrency limit, context or per-account timeout

- Evidence: `mail/imap.go:139-150` spawns one goroutine per account; `dial` uses the default dialer with no timeout (`imapclient.DialTLS`), so one unreachable host blocks the whole `InboxAll` until the OS gives up (minutes).
- Measured: concurrency already works (4.57 ms vs 10.8 ms sequential for 3 accounts; 2.4x).
- Proposal only (do not add a dependency without approval; `golang.org/x/sync` is not in go.mod today): `errgroup.Group` with `g.SetLimit(4)` and a `context.WithTimeout(ctx, 15s)` per account, collecting results into a pre-sized slice indexed by account (no channel, deterministic order), and returning partial results plus joined errors as today. A stdlib alternative with zero new deps is a `chan struct{}` semaphore plus `sync.WaitGroup`. The go-imap v2 dial helpers take no context, so the timeout needs `net.Dialer{Timeout}` + `imapclient.New(conn, opts)` (wrap with `tls.Client` for implicit TLS).
- Gain: bounded resource use and a hard worst-case latency; no gain in the happy path. Effort low. Risk low.

### 7. Config and keyring work happens on every call, serially

- Evidence: `mailservice.go:31-33` (`config.Load()` per `acct`), `:73-83` (one `config.Password` per account in a loop, before any goroutine starts).
- Not measured offline (the benchmarks must not touch the real keyring/config). On Linux the keyring goes through Secret Service over D-Bus, typically about 1-10 ms per lookup (ESTIMATE, from general experience, not this machine). Fix when connection reuse lands (finding 2): resolve the `mail.Account` once per account and cache it in the service, invalidated when settings change. Effort low, risk low (must invalidate on password change).

### 8. `Search` uses `TEXT`

- Evidence: `mail/imap.go:136` `SearchCriteria{Text: ...}` makes the server scan headers and bodies, which is slowest on large mailboxes and varies per provider; results are then envelope-fetched in full and truncated (same issue as finding 4, apply the same cap). Not measurable offline (the in-memory server's search is not representative). Consider `Header`/`Subject`/`From` criteria for the type-ahead case and `TEXT` on explicit submit, and debounce in the frontend. Effort low, risk low (behaviour change for users).

## Suggested order

1. Add `defer c.Close()` (and nil check) in `Open` - trivial, fixes a real leak.
2. Cap the envelope fetch to the newest `n` - low effort, 3.8x on CPU/wire in a 200-message window.
3. Add per-account timeouts and a concurrency limit to `InboxAll`.
4. Connection reuse (needs real-server validation of the RTT estimate first).
5. `BODYSTRUCTURE` + partial fetches in `Open`.
6. Envelope cache.

## Decisions for a reviewer

- Is adding `golang.org/x/sync` acceptable, or use stdlib `sync.WaitGroup` + semaphore?
- Cache storage format: JSON files (no deps) vs SQLite (new dependency).
- Is ordering by arrival (sequence number) acceptable for the Inbox, or must it be by `Date` header?
- Should connection reuse be validated against a real account first (the RTT numbers above are estimates)?
