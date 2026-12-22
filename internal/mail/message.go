package mail

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"html"
	"mime"
	"mime/quotedprintable"
	netmail "net/mail"
	"strconv"
	"strings"
	"time"
)

// Message is one email in the quilt's own dress: the patch it is about on
// top, wearing its block, and the quilt signing off at the foot. An email
// about no patch is headed by the quilt instead.
//
// Colors and radii are Liquid Textile's light token values, written out
// because a mail client loads no stylesheet (the events embed does the
// same, internal/handler/embed.go). The layout is tables and inline styles
// for the same reason.
type Message struct {
	From     string // the configured sender address
	FromName string // shown beside it, usually the quilt's name
	To       string
	Subject  string
	Domain   string // for the Message-ID

	QuiltName    string
	QuiltIconURL string // a PNG; empty leaves the icon out

	PatchName    string // empty for an email about no patch
	PatchTileURL string // a PNG of the patch's block; empty leaves it out

	Title string
	Body  string

	LinkURL   string // the button; empty leaves it out
	LinkLabel string

	FooterURL   string // one quiet link at the foot; empty leaves it out
	FooterLabel string
}

const (
	msgBg      = "#f6f5f2"
	msgSurface = "#fcfbf9"
	msgBorder  = "#dedbd4"
	msgText    = "#2a2725"
	msgMuted   = "#67635e"
	msgPrimary = "#0272b5"
	msgFont    = "system-ui,-apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif"
)

// Build returns the whole RFC 5322 message, headers included, ready for
// Send: a text part and an HTML part saying the same thing.
func Build(m Message) []byte {
	var boundary [12]byte
	_, _ = rand.Read(boundary[:]) // crypto/rand does not fail on a supported platform
	bound := "pw-" + hex.EncodeToString(boundary[:])

	var b bytes.Buffer
	header := func(k, v string) {
		b.WriteString(k + ": " + SanitizeHeader(v) + "\r\n")
	}
	header("From", fromHeader(m.From, m.FromName))
	header("To", m.To)
	header("Subject", mime.QEncoding.Encode("utf-8", SanitizeHeader(m.Subject)))
	header("Date", time.Now().Format(time.RFC1123Z))
	if id := messageDomain(m.Domain); id != "" {
		header("Message-ID", "<"+hex.EncodeToString(boundary[:])+"@"+id+">")
	}
	header("MIME-Version", "1.0")
	header("Content-Type", `multipart/alternative; boundary="`+bound+`"`)
	b.WriteString("\r\n")

	part := func(contentType, body string) {
		b.WriteString("--" + bound + "\r\n")
		b.WriteString("Content-Type: " + contentType + "; charset=UTF-8\r\n")
		b.WriteString("Content-Transfer-Encoding: quoted-printable\r\n\r\n")
		w := quotedprintable.NewWriter(&b)
		_, _ = w.Write([]byte(body)) // a bytes.Buffer does not fail
		_ = w.Close()
		b.WriteString("\r\n")
	}
	part("text/plain", m.text())
	part("text/html", m.html())
	b.WriteString("--" + bound + "--\r\n")
	return b.Bytes()
}

// fromHeader puts the quilt's name in front of a bare sender address. A
// sender already written with a name is left as the admin wrote it.
func fromHeader(from, name string) string {
	from = SanitizeHeader(from)
	name = strings.TrimSpace(SanitizeHeader(name))
	if name == "" || strings.ContainsAny(from, "<> ") {
		return from
	}
	return (&netmail.Address{Name: name, Address: from}).String()
}

// messageDomain keeps a Message-ID to a plain host name.
func messageDomain(d string) string {
	for _, r := range d {
		if !(r == '.' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return ""
		}
	}
	return d
}

func (m Message) text() string {
	var s strings.Builder
	line := func(v string) {
		if v != "" {
			s.WriteString(v + "\r\n\r\n")
		}
	}
	line(m.PatchName)
	line(m.Title)
	line(m.Body)
	line(m.LinkURL)
	s.WriteString("-- \r\n" + m.QuiltName + "\r\n")
	if m.FooterURL != "" {
		s.WriteString(m.FooterLabel + ": " + m.FooterURL + "\r\n")
	}
	return s.String()
}

func (m Message) html() string {
	e := html.EscapeString
	img := func(url string, size int, alt string) string {
		px := strconv.Itoa(size)
		return `<img src="` + e(url) + `" width="` + px + `" height="` + px + `" alt="` + e(alt) +
			`" style="display:block;border:0;width:` + px + `px;height:` + px + `px;">`
	}
	var s strings.Builder
	s.WriteString(`<!DOCTYPE html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"></head>` + "\n")
	s.WriteString(`<body style="margin:0;padding:0;background:` + msgBg + `;">` + "\n")
	s.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:` + msgBg + `;"><tr><td align="center" style="padding:24px 16px;">` + "\n")
	s.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:520px;font-family:` + msgFont + `;color:` + msgText + `;">` + "\n")

	// An email about no patch is headed by the quilt.
	if m.PatchName == "" {
		s.WriteString(`<tr><td style="padding:0 4px 14px;"><table role="presentation" cellpadding="0" cellspacing="0"><tr>`)
		if m.QuiltIconURL != "" {
			s.WriteString(`<td style="padding-right:10px;">` + img(m.QuiltIconURL, 32, "") + `</td>`)
		}
		s.WriteString(`<td style="font-size:16px;font-weight:700;color:` + msgText + `;">` + e(m.QuiltName) + `</td></tr></table></td></tr>` + "\n")
	}

	s.WriteString(`<tr><td style="background:` + msgSurface + `;border:1px solid ` + msgBorder + `;border-radius:10px;padding:22px 20px;">` + "\n")
	if m.PatchName != "" {
		if m.PatchTileURL != "" {
			s.WriteString(`<div style="margin:0 0 12px;">` + img(m.PatchTileURL, 56, "") + `</div>` + "\n")
		}
		s.WriteString(`<div style="font-size:14px;font-weight:700;margin:0 0 6px;color:` + msgText + `;">` + e(m.PatchName) + `</div>` + "\n")
	}
	s.WriteString(`<h1 style="margin:0;font-size:21px;line-height:1.3;font-weight:700;color:` + msgText + `;">` + e(m.Title) + `</h1>` + "\n")
	if m.Body != "" {
		s.WriteString(`<p style="margin:10px 0 0;font-size:15px;line-height:1.5;color:` + msgText + `;">` + e(m.Body) + `</p>` + "\n")
	}
	if m.LinkURL != "" {
		s.WriteString(`<div style="margin:18px 0 0;"><a href="` + e(m.LinkURL) + `" style="display:inline-block;padding:11px 20px;background:` + msgPrimary +
			`;color:#ffffff;text-decoration:none;border-radius:6px;font-size:15px;font-weight:600;">` + e(m.LinkLabel) + `</a></div>` + "\n")
	}
	s.WriteString(`</td></tr>` + "\n")

	s.WriteString(`<tr><td style="padding:16px 4px 0;"><table role="presentation" cellpadding="0" cellspacing="0"><tr>`)
	if m.PatchName != "" && m.QuiltIconURL != "" {
		s.WriteString(`<td style="padding-right:8px;">` + img(m.QuiltIconURL, 20, "") + `</td>`)
	}
	s.WriteString(`<td style="font-size:12px;line-height:1.5;color:` + msgMuted + `;">` + e(m.QuiltName))
	if m.FooterURL != "" {
		s.WriteString(` &middot; <a href="` + e(m.FooterURL) + `" style="color:` + msgMuted + `;">` + e(m.FooterLabel) + `</a>`)
	}
	s.WriteString(`</td></tr></table></td></tr>` + "\n")
	s.WriteString(`</table></td></tr></table></body></html>` + "\n")
	return s.String()
}
