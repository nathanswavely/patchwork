package notifications

import (
	"fmt"
	"log"
	"net/url"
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

	// The email wears the patch's block, which is served by slug. Most
	// events carry the slug; one that carries only the id is looked up.
	if event.NodeSlug == "" && event.NodeID != "" {
		_ = db.QueryRow("SELECT slug FROM nodes WHERE id = ?", event.NodeID).Scan(&event.NodeSlug) // no slug: the email goes without the block
	}

	sem := c.sem()
	go func() {
		sem <- struct{}{}
		defer func() { <-sem }()
		c.sendEmail(email, event)
	}()
}

// emailSubject is the event's title, led by the patch's name in brackets
// only when the title does not already say which patch it is about.
func emailSubject(event Event) string {
	if event.NodeName == "" || strings.Contains(event.Title, event.NodeName) {
		return event.Title
	}
	return fmt.Sprintf("[%s] %s", event.NodeName, event.Title)
}

func (c *EmailChannel) sendEmail(to string, event Event) {
	base := "https://" + c.Domain
	m := mail.Message{
		From:         c.SMTP.From,
		FromName:     c.InstanceName,
		To:           to,
		Subject:      emailSubject(event),
		Domain:       c.Domain,
		QuiltName:    c.InstanceName,
		QuiltIconURL: base + "/api/v1/instance/icon.png",
		PatchName:    event.NodeName,
		Title:        event.Title,
		Body:         event.Body,
		LinkLabel:    "View in Patchwork",
		FooterURL:    base + "/settings/notifications",
		FooterLabel:  "Notification settings",
	}
	if event.Link != "" {
		m.LinkURL = base + event.Link
	}
	if event.NodeName != "" && event.NodeSlug != "" {
		m.PatchTileURL = base + "/api/v1/nodes/" + url.PathEscape(event.NodeSlug) + "/tile.png"
	}

	if err := sendMail(*c.SMTP, []string{to}, mail.Build(m)); err != nil {
		log.Printf("notifications: email to %s failed: %v", to, err)
	}
}
