// Provider facts, shared by the home page table and the /setup page.
// Source: README "providers and app passwords" (hosts, ports, status, notes).
// Only Proton Bridge has been tried on a real account, by the maintainer.

export type ProviderKind = 'tested' | 'preset' | 'custom' | 'no';

export interface Provider {
  id: string;
  name: string;
  help?: string;
  imap: string;
  smtp: string;
  status: string;
  kind: ProviderKind;
  detail?: string;
}

export const PROVIDERS: Provider[] = [
  { id: 'gmail', name: 'Gmail', help: 'https://support.google.com/accounts/answer/185833', imap: 'imap.gmail.com:993 TLS', smtp: 'smtp.gmail.com:465 TLS', status: 'preset, untested', kind: 'preset' },
  { id: 'icloud', name: 'iCloud Mail', help: 'https://support.apple.com/en-us/102654', imap: 'imap.mail.me.com:993 TLS', smtp: 'smtp.mail.me.com:587 STARTTLS', status: 'preset, untested', kind: 'preset' },
  { id: 'fastmail', name: 'Fastmail', help: 'https://www.fastmail.com/help/articles/360058752854', imap: 'imap.fastmail.com:993 TLS', smtp: 'smtp.fastmail.com:465 TLS', status: 'preset, untested', kind: 'preset' },
  { id: 'yahoo', name: 'Yahoo Mail', help: 'https://help.yahoo.com/kb/SLN15241.html', imap: 'imap.mail.yahoo.com:993 TLS', smtp: 'smtp.mail.yahoo.com:465 TLS', status: 'preset, untested', kind: 'preset' },
  {
    id: 'proton',
    name: 'Proton Mail via Bridge',
    help: 'https://proton.me/support/imap-smtp-and-pop3-setup',
    imap: '127.0.0.1:1143 STARTTLS',
    smtp: '127.0.0.1:1025 STARTTLS',
    status: 'tested by the maintainer',
    kind: 'tested',
    detail: 'Needs Proton Mail Bridge running and signed in. Use the password Bridge generates, not your Proton password. Bridge needs a paid Proton plan.',
  },
  { id: 'custom', name: 'Custom', imap: 'you enter it', smtp: 'you enter it', status: 'you enter it', kind: 'custom', detail: 'Use an app password if your provider offers one.' },
  { id: 'outlook', name: 'Outlook / Microsoft 365', imap: '-', smtp: '-', status: 'not supported (needs OAuth)', kind: 'no' },
];
