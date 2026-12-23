// Fake demo data for the hero's app preview. Synthetic only: names in the
// style of the app's demo mode, every address on example.org.

export interface MockMessage {
  id: string;
  from: string;
  addr: string;
  time: string;
  date: string;
  subject: string;
  unread: boolean;
  starred: boolean;
  group: 'today' | 'yesterday' | 'this week';
  body: string[];
  quote?: string[];
}

export const MOCK_ACCOUNT = { name: 'personal', addr: 'ada@example.org', index: 1, total: 3 };

export const MOCK_FOLDERS = [
  { name: 'inbox', count: 4, badge: true },
  { name: 'drafts', count: 1, badge: false },
  { name: 'sent', count: 3, badge: false },
  { name: 'archive', count: 1, badge: true },
  { name: 'junk', count: 0, badge: false },
  { name: 'trash', count: 0, badge: false },
];

export const MOCK_ACCOUNTS = [
  { name: 'personal', acct: 1 },
  { name: 'work', acct: 2 },
  { name: 'projects', acct: 3 },
];

export const MOCK_MESSAGES: MockMessage[] = [
  {
    id: 'm1',
    from: 'Grace Hopper',
    addr: 'grace@work.example.org',
    time: '9:41 AM',
    date: 'Mon, Dec 21, 2026, 9:41 AM',
    subject: 'Re: nanosecond cable lengths for the next talk',
    unread: true,
    starred: false,
    group: 'today',
    body: [
      'Hi Ada,',
      'I will bring the wire again. Eleven and three quarter inches: about as far as light gets in a nanosecond.',
      'Grace',
    ],
  },
  {
    id: 'm2',
    from: 'Alan Turing',
    addr: 'alan@lists.example.org',
    time: '8:15 AM',
    date: 'Mon, Dec 21, 2026, 8:15 AM',
    subject: 'Re: Meeting moved to Thursday',
    unread: true,
    starred: false,
    group: 'today',
    body: ['Hi Ada,', 'Thursday works for me. Same room, one hour later.', 'Alan'],
    quote: ['Can we move it to Thursday? The room is', 'taken on Wednesday.'],
  },
  {
    id: 'm3',
    from: 'Margaret Hamilton',
    addr: 'margaret@example.org',
    time: '7:02 AM',
    date: 'Mon, Dec 21, 2026, 7:02 AM',
    subject: 'Guidance software review: priority displays',
    unread: false,
    starred: true,
    group: 'today',
    body: [
      'The review is at ten.',
      'Bring the priority display notes; we will walk through what happens when the load is too high.',
      'Margaret',
    ],
  },
  {
    id: 'm4',
    from: 'Edsger Dijkstra',
    addr: 'ewd@example.org',
    time: 'Dec 20',
    date: 'Sun, Dec 20, 2026, 6:30 PM',
    subject: 'Re: structured programming, a short rebuttal',
    unread: true,
    starred: true,
    group: 'yesterday',
    body: ['Ada,', 'The rebuttal is three pages. The short version is in the subject line.', 'EWD'],
  },
  {
    id: 'm5',
    from: 'Barbara Liskov',
    addr: 'barbara@example.org',
    time: 'Dec 20',
    date: 'Sun, Dec 20, 2026, 11:05 AM',
    subject: 'Substitution examples for the talk',
    unread: false,
    starred: false,
    group: 'yesterday',
    body: ['Two examples for the slides: one that keeps the contract and one that breaks it.', 'Barbara'],
  },
  {
    id: 'm6',
    from: 'Katherine Johnson',
    addr: 'katherine@example.org',
    time: 'Dec 19',
    date: 'Sat, Dec 19, 2026, 4:12 PM',
    subject: 'Trajectory check',
    unread: false,
    starred: false,
    group: 'this week',
    body: ['I ran the numbers again by hand. They match.', 'Katherine'],
  },
  {
    id: 'm7',
    from: 'Donald Knuth',
    addr: 'don@example.org',
    time: 'Dec 19',
    date: 'Sat, Dec 19, 2026, 9:58 AM',
    subject: 'Re: reward check',
    unread: false,
    starred: false,
    group: 'this week',
    body: ['Thank you for the report on page 112. A small check is on its way.', 'Don'],
  },
  {
    id: 'm8',
    from: 'Ken Thompson',
    addr: 'ken@example.org',
    time: 'Dec 18',
    date: 'Fri, Dec 18, 2026, 2:40 PM',
    subject: 'Fwd: notes on a small operating system',
    unread: true,
    starred: false,
    group: 'this week',
    body: ['Forwarding my notes. It is small on purpose.', 'Ken'],
  },
];

/** Keys shown in the reader's start view. Real app keys (native/screens/keymap.go). */
export const MOCK_HELP: [string, string][] = [
  ['j', 'next'],
  ['k', 'previous'],
  ['Enter / o', 'open'],
  ['r', 'reply'],
  ['c', 'compose'],
  ['/', 'search'],
  ['u', 'read / unread'],
  ['s', 'star'],
  ['e', 'archive'],
  ['d', 'delete'],
  ['H', 'HTML view'],
  ['b', 'HTML in browser'],
  ['?', 'all keys'],
];
