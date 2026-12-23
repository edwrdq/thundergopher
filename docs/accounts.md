# Accounts and provider presets

An account is an email address plus IMAP and SMTP connection settings
(`config.Account`: host, port and a STARTTLS flag for each protocol). The
password is never part of the config file; it lives in the OS keyring.

## Presets

Package `providers` is a static table of presets: Proton Mail (Bridge),
Gmail, iCloud Mail, Fastmail, Yahoo Mail, Custom and Outlook. There is no
network discovery or autoconfig lookup. A preset fills in hosts, ports and
security; `Preset.AccountValues()` returns plain values for the matching
`config.Account` fields. `Custom` has empty hosts that the user supplies.
`Outlook` is listed but marked unsupported (see below).

| Preset | IMAP | SMTP |
| --- | --- | --- |
| Proton (Bridge) | 127.0.0.1:1143 STARTTLS | 127.0.0.1:1025 STARTTLS |
| Gmail | imap.gmail.com:993 TLS | smtp.gmail.com:465 TLS |
| iCloud | imap.mail.me.com:993 TLS | smtp.mail.me.com:587 STARTTLS |
| Fastmail | imap.fastmail.com:993 TLS | smtp.fastmail.com:465 TLS |
| Yahoo | imap.mail.yahoo.com:993 TLS | smtp.mail.yahoo.com:465 TLS |

"TLS" is implicit TLS. Each preset records whether the provider saves a copy
of sent mail (yes / no / unknown); this is informational.

## App passwords

All supported providers authenticate with an app password. Do not use your
normal account password.

- **Gmail**: requires 2-Step Verification. Not available for some work or
  school accounts or with Advanced Protection.
  <https://support.google.com/accounts/answer/185833>
- **iCloud**: requires two-factor authentication; create an app-specific
  password at account.apple.com. <https://support.apple.com/en-us/102654>
  Server settings: <https://support.apple.com/en-us/102525>
- **Fastmail**: Settings > Privacy & Security, new app password. Basic plans
  have no IMAP/SMTP access.
  <https://www.fastmail.com/help/articles/360058752854>
  Server settings: <https://www.fastmail.com/help/articles/1500000278342>
- **Yahoo**: Account Security > External connections > Create app password.
  Not every account is eligible. <https://help.yahoo.com/kb/SLN15241.html>
  Server settings: <https://help.yahoo.com/kb/SLN4075.html>
- **Proton**: see Bridge below.
- **Other providers**: use an app password if the provider offers one.

## Proton Mail Bridge

Bridge is a local program that exposes your Proton mailbox on 127.0.0.1.

- Bridge must be running and signed in, or connections are refused.
- Use the password Bridge generates for the client, not your Proton password.
- Defaults are IMAP 1143 and SMTP 1025 with STARTTLS. Bridge can change
  ports; the Bridge app shows the actual values, so edit the account if they
  differ.
- Bridge uses a self-signed certificate (see TLS policy).
- Bridge requires a paid Proton plan.

Setup: <https://proton.me/support/imap-smtp-and-pop3-setup>

## TLS policy

- Certificate verification is on for every non-loopback host.
- It is relaxed only for loopback addresses (127.0.0.0/8, ::1), because
  Bridge's certificate is self-signed.
- There is no option to ignore certificate errors.
- Plaintext (no TLS, no STARTTLS) is refused for non-loopback hosts.
- PLAIN and LOGIN authentication are used only over TLS.

## No OAuth, so no Outlook

This app does not support OAuth. Outlook.com and Microsoft 365 no longer
accept basic authentication for third-party apps and require OAuth, so the
Outlook preset is unsupported.
<https://support.microsoft.com/en-us/office/modern-authentication-methods-now-needed-to-continue-syncing-outlook-email-in-non-microsoft-email-apps-c5d65390-9676-4763-b41f-d7986499a90d>

## Keyring requirement

Passwords are stored only in the OS keyring. There is no plaintext fallback:
if no keyring is available, adding an account fails rather than writing the
password to disk.

## Setup wizard

The native app adds accounts with a wizard: it opens by itself when there
are no accounts, and from settings (`a` or the "add account..." button).
Steps: welcome, provider, address and app password, connection test,
theme, reading (HTML view and pictures, both off by default), MCP access,
save. Details and keys are in `docs/native.md`.

- The provider list is the table in `providers/`. Outlook is listed but
  cannot be chosen (no OAuth). The provider's help text and help URL are
  shown as text; the app never opens a browser for it.
- The connection test only signs in to IMAP and SMTP. It never sends mail.
  Errors are shown in plain words and never include the password.
- The account is saved after a passing test. After a failed test you may
  continue anyway with `ctrl-s`; the account is then saved unverified and
  may not work until the details are right.
- The password goes to the OS keyring first and the config entry is written
  last. If the keyring is unavailable nothing is saved and the wizard says
  to start or unlock one (gnome-keyring, KWallet) and retry. If writing the
  config fails after the password was stored, the password is removed again,
  so there is never a config entry without a password.
- MCP access is off unless you turn it on in the wizard. Turning it on adds
  the account to `mcp.accounts` with drafts allowed (see `docs/mcp.md`).

