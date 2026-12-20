package screens

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updatePages = flag.Bool("update-pages", false, "rewrite testdata/htmlview/*.want.html")

// Synthetic table newsletter and inline-styled marketing mail: <name>.html is
// the message, <name>.want.html what the page keeps of it.
func TestPageFixtures(t *testing.T) {
	kept := map[string][]string{
		"newsletter": {
			`<div bgcolor="#f4f4f4" style="margin:0;padding:0">`,
			`<table width="600" cellpadding="0" cellspacing="0" border="0" style="width:600px;background-color:#ffffff;border-collapse:collapse">`,
			`<td bgcolor="#1a4d8f" style="background-color:#1a4d8f;padding:24px 32px">`,
			`<font size="5" color="#ffffff">`,
			`<img width="600" height="200" alt="Banner: spring issue" style="display:block;border:0">`,
			`<td width="50%" valign="top" bgcolor="#eef3fb" style="border-bottom:2px solid #1a4d8f">`,
			`font-family:georgia, &#39;times new roman&#39;, serif;font-size:16px;line-height:24px`,
			`<td width="50%" valign="top" style="background-color:#fff8e1">`,
			`<a href="mailto:reader@example.test" style="color:#ffffff" rel="noopener noreferrer">`,
		},
		"marketing": {
			`<div style="margin:0;background-color:#0f172a;font-family:helvetica,arial,sans-serif">`,
			`<div style="display:none">Preheader text`,
			`<div style="max-width:560px;margin:0 auto;padding:24px;background-color:#ffffff;border-radius:12px;border:1px solid #e2e8f0">`,
			`<div style="background-color:#6366f1;border-radius:8px;padding:32px;text-align:center">`,
			`color:rgb(51,65,85);font-size:16px;line-height:1.6;margin:24px 0`,
			`style="display:inline-block;background-color:#16a34a;color:#ffffff;padding:14px 28px;border-radius:6px;text-decoration:none;font-weight:bold"`,
			`<td style="width:50%;padding:12px;background-color:#f1f5f9;vertical-align:top">`,
			`<img alt="Shop logo" style="width:120px;height:auto">`,
			`<img src="data:image/png;base64,`,
		},
	}
	for name, parts := range kept {
		t.Run(name, func(t *testing.T) {
			in, err := os.ReadFile(filepath.Join("testdata", "htmlview", name+".html"))
			if err != nil {
				t.Fatal(err)
			}
			got := cleanPage(string(in))
			wantFile := filepath.Join("testdata", "htmlview", name+".want.html")
			if *updatePages {
				if err := os.WriteFile(wantFile, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(wantFile)
			if err != nil || got != string(want) {
				t.Errorf("output differs from %s (%v):\n%s", wantFile, err, got)
			}
			for _, p := range parts {
				if !strings.Contains(got, p) {
					t.Errorf("lost: %s", p)
				}
			}
			for _, gone := range []string{"x.invalid", "@media", "gradient", "position", "Synthetic newsletter"} {
				if strings.Contains(got, gone) {
					t.Errorf("still there: %s", gone)
				}
			}
			checkPage(t, wrapPage(string(in)))
		})
	}
}
