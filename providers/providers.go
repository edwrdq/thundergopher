// Package providers is a static table of mail provider presets. It performs
// no network discovery and does not import config; AccountValues returns
// plain values the caller copies into config.Account.
package providers

// Security is the transport security of one connection.
type Security int

const (
	// TLS is implicit TLS (the connection is encrypted from the first byte).
	TLS Security = iota
	// StartTLS upgrades a plain connection with STARTTLS.
	StartTLS
)

func (s Security) String() string {
	if s == StartTLS {
		return "STARTTLS"
	}
	return "TLS"
}

// AuthKind is how the account authenticates.
type AuthKind int

const (
	// AppPassword is a provider-issued app-specific password (no OAuth).
	AppPassword AuthKind = iota
)

// Tri is a yes/no/unknown answer.
type Tri int

const (
	Unknown Tri = iota
	Yes
	No
)

// Preset describes one provider.
type Preset struct {
	ID           string
	Name         string
	IMAPHost     string
	IMAPPort     int
	IMAPSecurity Security
	SMTPHost     string
	SMTPPort     int
	SMTPSecurity Security
	Auth         AuthKind
	// SavesSentCopy reports whether the SMTP server files a copy in Sent.
	SavesSentCopy Tri
	Help          string
	// HelpURL is the official app-password (or setup) help page.
	HelpURL           string
	Unsupported       bool
	UnsupportedReason string
}

// AccountValues are plain values for the matching config.Account fields.
type AccountValues struct {
	IMAPHost     string
	IMAPPort     int
	IMAPStartTLS bool
	SMTPHost     string
	SMTPPort     int
	SMTPStartTLS bool
}

// AccountValues returns the connection fields for config.Account.
func (p Preset) AccountValues() AccountValues {
	return AccountValues{
		IMAPHost:     p.IMAPHost,
		IMAPPort:     p.IMAPPort,
		IMAPStartTLS: p.IMAPSecurity == StartTLS,
		SMTPHost:     p.SMTPHost,
		SMTPPort:     p.SMTPPort,
		SMTPStartTLS: p.SMTPSecurity == StartTLS,
	}
}

// Preset IDs.
const (
	ProtonBridge = "proton-bridge"
	Gmail        = "gmail"
	ICloud       = "icloud"
	Fastmail     = "fastmail"
	Yahoo        = "yahoo"
	Custom       = "custom"
	Outlook      = "outlook"
)

var table = []Preset{
	// Source: https://proton.me/support/imap-smtp-and-pop3-setup (Bridge
	// values themselves are shown in the Bridge app; defaults 1143/1025).
	{
		ID: ProtonBridge, Name: "Proton Mail (Bridge)",
		IMAPHost: "127.0.0.1", IMAPPort: 1143, IMAPSecurity: StartTLS,
		SMTPHost: "127.0.0.1", SMTPPort: 1025, SMTPSecurity: StartTLS,
		Auth: AppPassword, SavesSentCopy: Yes,
		Help:    "Proton Mail Bridge must be running and signed in. Use the password Bridge generates for this client, not your Proton password. Bridge needs a paid Proton plan.",
		HelpURL: "https://proton.me/support/imap-smtp-and-pop3-setup",
	},
	// Source: https://developers.google.com/workspace/gmail/imap/imap-smtp
	// App passwords: https://support.google.com/accounts/answer/185833
	{
		ID: Gmail, Name: "Gmail",
		IMAPHost: "imap.gmail.com", IMAPPort: 993, IMAPSecurity: TLS,
		SMTPHost: "smtp.gmail.com", SMTPPort: 465, SMTPSecurity: TLS,
		Auth: AppPassword, SavesSentCopy: Yes,
		Help:    "Turn on 2-Step Verification, then create an app password and use it here. App passwords are unavailable for some work/school accounts and Advanced Protection.",
		HelpURL: "https://support.google.com/accounts/answer/185833",
	},
	// Source: https://support.apple.com/en-us/102525
	// App-specific passwords: https://support.apple.com/en-us/102654
	{
		ID: ICloud, Name: "iCloud Mail",
		IMAPHost: "imap.mail.me.com", IMAPPort: 993, IMAPSecurity: TLS,
		SMTPHost: "smtp.mail.me.com", SMTPPort: 587, SMTPSecurity: StartTLS,
		Auth: AppPassword, SavesSentCopy: Unknown,
		Help:    "Two-factor authentication is required. Create an app-specific password at account.apple.com. IMAP username is usually the name before @; SMTP username is the full address.",
		HelpURL: "https://support.apple.com/en-us/102654",
	},
	// Source: https://www.fastmail.com/help/articles/1500000278342
	// App passwords: https://www.fastmail.com/help/articles/360058752854
	{
		ID: Fastmail, Name: "Fastmail",
		IMAPHost: "imap.fastmail.com", IMAPPort: 993, IMAPSecurity: TLS,
		SMTPHost: "smtp.fastmail.com", SMTPPort: 465, SMTPSecurity: TLS,
		Auth: AppPassword, SavesSentCopy: Unknown,
		Help:    "Create an app password under Settings > Privacy & Security. Your normal password will not work. Basic plans have no IMAP/SMTP access.",
		HelpURL: "https://www.fastmail.com/help/articles/360058752854",
	},
	// Source: https://help.yahoo.com/kb/SLN4075.html
	// App passwords: https://help.yahoo.com/kb/SLN15241.html
	{
		ID: Yahoo, Name: "Yahoo Mail",
		IMAPHost: "imap.mail.yahoo.com", IMAPPort: 993, IMAPSecurity: TLS,
		SMTPHost: "smtp.mail.yahoo.com", SMTPPort: 465, SMTPSecurity: TLS,
		Auth: AppPassword, SavesSentCopy: Unknown,
		Help:    "Generate an app password on the Yahoo Account Security page (External connections) and use your full address as the username. Not every account is eligible.",
		HelpURL: "https://help.yahoo.com/kb/SLN15241.html",
	},
	// No source: the user supplies hosts, ports and security.
	{
		ID: Custom, Name: "Custom (other provider)",
		Auth: AppPassword, SavesSentCopy: Unknown,
		Help:    "Enter your provider's IMAP and SMTP hosts and ports. Use an app password if the provider offers one.",
		HelpURL: "",
	},
	// Source: https://support.microsoft.com/en-us/office/modern-authentication-methods-now-needed-to-continue-syncing-outlook-email-in-non-microsoft-email-apps-c5d65390-9676-4763-b41f-d7986499a90d
	{
		ID: Outlook, Name: "Outlook / Microsoft 365",
		Auth: AppPassword, SavesSentCopy: Unknown,
		Help:              "Not supported.",
		Unsupported:       true,
		UnsupportedReason: "Microsoft 365/Outlook.com need OAuth, which this app does not support.",
	},
}

// All returns a copy of the presets in stable order.
func All() []Preset {
	out := make([]Preset, len(table))
	copy(out, table)
	return out
}

// ByID returns the preset with the given id.
func ByID(id string) (Preset, bool) {
	for _, p := range table {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}
