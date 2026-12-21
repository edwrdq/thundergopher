package providers

import (
	"net"
	"strings"
	"testing"
)

func TestTableComplete(t *testing.T) {
	want := []string{ProtonBridge, Gmail, ICloud, Fastmail, Yahoo, Custom, Outlook}
	got := All()
	if len(got) != len(want) {
		t.Fatalf("len=%d want %d", len(got), len(want))
	}
	for i, id := range want {
		if got[i].ID != id {
			t.Errorf("index %d: %q want %q", i, got[i].ID, id)
		}
		if got[i].Name == "" {
			t.Errorf("%s: empty name", id)
		}
	}
}

func TestIDsUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range All() {
		if p.ID == "" || seen[p.ID] {
			t.Errorf("bad or duplicate id %q", p.ID)
		}
		seen[p.ID] = true
		if q, ok := ByID(p.ID); !ok || q.ID != p.ID {
			t.Errorf("ByID(%q) failed", p.ID)
		}
	}
	if _, ok := ByID("nope"); ok {
		t.Error("ByID found unknown id")
	}
}

func supported(p Preset) bool { return !p.Unsupported && p.ID != Custom }

func TestSupportedPresets(t *testing.T) {
	for _, p := range All() {
		if !supported(p) {
			continue
		}
		if p.IMAPHost == "" || p.SMTPHost == "" || p.Help == "" {
			t.Errorf("%s: missing host or help", p.ID)
		}
		for _, port := range []int{p.IMAPPort, p.SMTPPort} {
			if port < 1 || port > 65535 {
				t.Errorf("%s: bad port %d", p.ID, port)
			}
		}
		if !strings.HasPrefix(p.HelpURL, "https://") {
			t.Errorf("%s: HelpURL %q not https", p.ID, p.HelpURL)
		}
		if p.Unsupported || p.UnsupportedReason != "" {
			t.Errorf("%s: unexpected unsupported", p.ID)
		}
		// Non-loopback presets must use real TLS ports, never plaintext 143/25.
		if p.ID != ProtonBridge && (p.IMAPPort == 143 || p.SMTPPort == 25) {
			t.Errorf("%s: plaintext port", p.ID)
		}
	}
}

func TestProtonLoopback(t *testing.T) {
	p, _ := ByID(ProtonBridge)
	for _, h := range []string{p.IMAPHost, p.SMTPHost} {
		if ip := net.ParseIP(h); ip == nil || !ip.IsLoopback() {
			t.Errorf("host %q not loopback", h)
		}
	}
	if p.IMAPPort != 1143 || p.SMTPPort != 1025 || p.IMAPSecurity != StartTLS || p.SMTPSecurity != StartTLS || p.SavesSentCopy != Yes {
		t.Errorf("unexpected proton preset %+v", p)
	}
	v := p.AccountValues()
	if !v.IMAPStartTLS || !v.SMTPStartTLS || v.IMAPPort != 1143 || v.SMTPPort != 1025 {
		t.Errorf("values %+v", v)
	}
	g, _ := ByID(Gmail)
	if gv := g.AccountValues(); gv.IMAPStartTLS || gv.SMTPStartTLS || gv.SMTPPort != 465 {
		t.Errorf("gmail values %+v", gv)
	}
}

func TestUnsupportedHasReason(t *testing.T) {
	n := 0
	for _, p := range All() {
		if p.Unsupported {
			n++
			if p.UnsupportedReason == "" {
				t.Errorf("%s: no reason", p.ID)
			}
		}
	}
	if o, _ := ByID(Outlook); !o.Unsupported || n != 1 {
		t.Errorf("outlook unsupported=%v count=%d", o.Unsupported, n)
	}
}

func TestCustomEmpty(t *testing.T) {
	p, ok := ByID(Custom)
	if !ok {
		t.Fatal("no custom")
	}
	if p.IMAPHost != "" || p.SMTPHost != "" || p.IMAPPort != 0 || p.SMTPPort != 0 || p.SavesSentCopy != Unknown || p.Unsupported {
		t.Errorf("custom not blank: %+v", p)
	}
}

func TestAllReturnsCopy(t *testing.T) {
	a := All()
	a[0].IMAPHost = "evil.example"
	a[0].ID = "x"
	b := All()
	if b[0].ID != ProtonBridge || b[0].IMAPHost != "127.0.0.1" {
		t.Error("table mutated through All()")
	}
}
