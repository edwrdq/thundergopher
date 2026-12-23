package screens

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
)

// demoNewsletterUID is the demo message with a table-built newsletter, for the
// HTML view. Like the other HTML demo messages it has no plain text part.
const demoNewsletterUID = 1004

// demoPicture is a small picture carried in the message itself.
func demoPicture() string {
	img := image.NewNRGBA(image.Rect(0, 0, 120, 120))
	for y := range 120 {
		for x := range 120 {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(40 + x), G: uint8(80 + y), B: 190, A: 255})
			if dx, dy := x-60, y-60; dx*dx+dy*dy < 32*32 {
				img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 214, B: 102, A: 255})
			}
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

// demoBannerURL is a picture of the newsletter that is not in the message.
const demoBannerURL = "https://images.example.org/banner.png"

func demoNewsletter() string { return strings.Replace(newsletterHTML, "{picture}", demoPicture(), 1) }

const newsletterHTML = `<html><head><style>.x{color:red}</style></head>
<body style="margin:0;padding:0;background-color:#eef1f6">
<div style="display:none;font-size:1px">Preview text that stays hidden.</div>
<table width="100%" cellpadding="0" cellspacing="0" border="0" bgcolor="#eef1f6"><tr><td align="center" style="padding:16px 8px">
<table width="560" cellpadding="0" cellspacing="0" border="0" style="width:560px;background-color:#ffffff;border:1px solid #d5dbe6;border-radius:8px">
<tr><td style="background-color:#24476f;padding:18px 24px;border-radius:8px 8px 0 0">
<span style="color:#ffffff;font-size:22px;font-weight:bold">The Analytical Weekly</span><br>
<span style="color:#b9cbe2;font-size:13px">Issue 42 &middot; engines, cables and proofs</span></td></tr>
<tr><td><img src="https://images.example.org/banner.png" width="560" height="90" alt="Banner: the difference engine in the workshop" style="display:block"></td></tr>
<tr><td style="padding:20px 24px">
<h2 style="margin:0 0 8px 0;font-size:20px;color:#24476f">Why a nanosecond is a foot long</h2>
<table cellpadding="0" cellspacing="0"><tr>
<td width="120" valign="top"><img src="{picture}" width="110" height="110" alt="A yellow disc" style="border-radius:8px"></td>
<td valign="top" style="font-size:15px;line-height:22px;color:#333333">Light covers about <b>thirty centimetres</b> in one nanosecond. Cut the wire to that length and you can <i>hold</i> the delay in your hand. <a href="https://example.org/nanosecond">Read the story</a>.</td>
</tr></table>
<p style="font-size:15px;line-height:22px;color:#333333">Also in this issue:</p>
<ul style="font-size:15px;line-height:22px;color:#333333"><li>Structured programming, <s>a rebuttal</s> <u>an appreciation</u></li><li>Substitution, by example</li><li>How to read a <code>core dump</code></li></ul>
<table align="center" cellpadding="0" cellspacing="0"><tr><td style="background-color:#2f7d4f;border-radius:6px">
<a href="https://example.org/issue/42" style="display:inline-block;padding:12px 26px;color:#ffffff;text-decoration:none;font-weight:bold">Open the issue</a></td></tr></table>
</td></tr>
<tr><td style="padding:0 24px 20px 24px">
<table width="100%" cellpadding="8" cellspacing="0" style="border-collapse:collapse;font-size:14px">
<tr bgcolor="#f3f5f9"><th align="left" style="border:1px solid #d5dbe6">Machine</th><th align="right" style="border:1px solid #d5dbe6">Cycle</th><th align="right" style="border:1px solid #d5dbe6">Year</th></tr>
<tr><td style="border:1px solid #d5dbe6">EDSAC</td><td align="right" style="border:1px solid #d5dbe6">1.5 ms</td><td align="right" rowspan="2" style="border:1px solid #d5dbe6">1949</td></tr>
<tr><td style="border:1px solid #d5dbe6">BINAC</td><td align="right" style="border:1px solid #d5dbe6">0.8 ms</td></tr>
</table></td></tr>
<tr><td align="center" style="padding:14px 24px;background-color:#f3f5f9;color:#6b7587;font-size:12px;line-height:18px;border-radius:0 0 8px 8px">
You get this because you asked for it. <a href="https://example.org/unsubscribe" style="color:#6b7587">Unsubscribe</a> &middot; <a href="mailto:editor@example.org" style="color:#6b7587">Write to us</a>
<img src="https://track.example.org/o.gif?u=1" width="1" height="1" alt=""></td></tr>
</table></td></tr></table></body></html>`
