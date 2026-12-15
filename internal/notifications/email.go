package notifications

import (
	"fmt"
	"html"
	"log"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/mail"
)

const maxConcurrentEmails = 8

// emailSem bounds concurrent SMTP deliveries so bulk notifications do not
// spawn unbounded simultaneous relay connections.
var emailSem = make(chan struct{}, maxConcurrentEmails)

// sendMail is the SMTP delivery function, injectable for tests.
var sendMail = mail.Send

// EmailChannel sends notifications via SMTP. Only available when SMTP is configured.
type EmailChannel struct {
	SMTP         *config.SMTP
	Domain       string
	InstanceName string
	semCh        chan struct{}
}

func (c *EmailChannel) Name() string { return "email" }

func (c *EmailChannel) Available() bool {
	return c.SMTP != nil && c.SMTP.Configured()
}

func (c *EmailChannel) sem() chan struct{} {
	if c.semCh != nil {
		return c.semCh
	}
	return emailSem
}

func (c *EmailChannel) Send(db *database.DB, recipientID string, event Event) {
	if !c.Available() {
		return
	}

	// Look up recipient email, excluding deleted accounts universally and
	// suspended accounts for everything except LabelReply (suspension appeals).
	query := "SELECT COALESCE(email, '') FROM users WHERE id = ? AND deleted_at IS NULL AND suspended_at IS NULL"
	if allowsSuspended(event.Type) {
		query = "SELECT COALESCE(email, '') FROM users WHERE id = ? AND deleted_at IS NULL"
	}
	var email string
	if err := db.QueryRow(query, recipientID).Scan(&email); err != nil || email == "" {
		return
	}

	sem := c.sem()
	go func() {
		sem <- struct{}{}
		defer func() { <-sem }()
		c.sendEmail(email, event)
	}()
}

func (c *EmailChannel) sendEmail(to string, event Event) {
	subject := event.Title
	if event.NodeName != "" {
		subject = fmt.Sprintf("[%s] %s", event.NodeName, event.Title)
	}

	linkURL := ""
	if event.Link != "" {
		linkURL = fmt.Sprintf("https://%s%s", c.Domain, event.Link)
	}

	prefsURL := fmt.Sprintf("https://%s/settings/notifications", c.Domain)

	body := buildEmailBody(emailData{
		Subject:      subject,
		Title:        event.Title,
		Body:         event.Body,
		LinkURL:      linkURL,
		PatchName:    event.NodeName,
		InstanceName: c.InstanceName,
		PrefsURL:     prefsURL,
	})

	msg := fmt.Sprintf(
		"From: %s\r\nTo: %s\r\nSubject: %s\r\nContent-Type: text/html; charset=UTF-8\r\nMIME-Version: 1.0\r\n\r\n%s",
		mail.SanitizeHeader(c.SMTP.From), mail.SanitizeHeader(to), mail.SanitizeHeader(subject), body,
	)

	if err := sendMail(*c.SMTP, []string{to}, []byte(msg)); err != nil {
		log.Printf("notifications: email to %s failed: %v", to, err)
	}
}

type emailData struct {
	Subject      string
	Title        string
	Body         string
	LinkURL      string
	PatchName    string
	InstanceName string
	PrefsURL     string
}

func buildEmailBody(d emailData) string {
	var sb strings.Builder
	sb.WriteString(`<!DOCTYPE html><html><body style="font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif; max-width: 560px; margin: 0 auto; padding: 20px;">`)

	if d.PatchName != "" {
		sb.WriteString(fmt.Sprintf(`<p style="color: #666; font-size: 13px; margin: 0 0 4px;">%s</p>`, html.EscapeString(d.PatchName)))
	}

	sb.WriteString(fmt.Sprintf(`<h2 style="margin: 0 0 12px; font-size: 18px; color: #1a1a1a;">%s</h2>`, html.EscapeString(d.Title)))

	if d.Body != "" {
		sb.WriteString(fmt.Sprintf(`<p style="color: #444; font-size: 14px; line-height: 1.5; margin: 0 0 16px;">%s</p>`, html.EscapeString(d.Body)))
	}

	if d.LinkURL != "" {
		sb.WriteString(fmt.Sprintf(
			`<p><a href="%s" style="display: inline-block; padding: 10px 20px; background: #5B21B6; color: #fff; text-decoration: none; border-radius: 4px; font-size: 14px;">View in Patchwork</a></p>`,
			html.EscapeString(d.LinkURL),
		))
	}

	sb.WriteString(`<hr style="border: none; border-top: 1px solid #eee; margin: 24px 0;">`)
	sb.WriteString(fmt.Sprintf(
		`<p style="font-size: 12px; color: #999;">You received this because you're a member of %s on %s. <a href="%s" style="color: #999;">Manage notification preferences</a></p>`,
		html.EscapeString(d.PatchName), html.EscapeString(d.InstanceName), html.EscapeString(d.PrefsURL),
	))

	sb.WriteString(`</body></html>`)
	return sb.String()
}
