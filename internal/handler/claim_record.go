package handler

// What the audit log and the instance admins' bell say about a claim.
//
// A claim can reach 'approved' five ways, and only one of them is an admin
// deciding anything: the claimant proves the vetted domain by email, DNS,
// meta tag or did:web, or follows the claim link an intro carried. Until
// these were written down in one place the admins heard "New claim request"
// for some of those paths, nothing at all for the rest, and then "has been
// claimed" a few days later, which read as an approval nobody remembered
// giving. The audit log was no better: node.claim_approved carried no
// method, and its IP address had been written into the metadata column.

import (
	"fmt"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// introClaimEvidence and assignedClaimEvidence mark the two claim rows that
// share a stored method with another path: an intro link lands as 'email'
// and an assignment as 'admin'. The evidence column is the only place the
// difference is kept, so these constants are both the writer's and the
// reader's spelling of it.
const (
	introClaimEvidence    = "intro link"
	assignedClaimEvidence = "Assigned by instance admin"
)

// How a claim reached 'approved', as written to the audit log's "approval".
const (
	claimSelfVerified  = "self_verified"
	claimAdminReviewed = "admin_review"
	claimAdminAssigned = "admin_assigned"
)

// claimFacts is one claim as the audit log and the admins' bell describe it.
type claimFacts struct {
	ID                 string
	NodeID             string
	NodeName           string
	NodeSlug           string
	ClaimantID         string
	ClaimantName       string
	StoredMethod       string
	Evidence           string
	Email              string
	VerificationDomain string
}

func loadClaimFacts(db *database.DB, claimID string) (claimFacts, error) {
	var c claimFacts
	err := db.QueryRow(
		`SELECT cr.id, cr.node_id, n.name, n.slug, cr.user_id, `+displayNameExpr("u")+`,
		        cr.method, COALESCE(cr.evidence,''), COALESCE(cr.email,''), COALESCE(n.verification_domain,'')
		 FROM claim_requests cr
		 JOIN nodes n ON n.id = cr.node_id
		 JOIN users u ON u.id = cr.user_id
		 WHERE cr.id = ?`, claimID,
	).Scan(&c.ID, &c.NodeID, &c.NodeName, &c.NodeSlug, &c.ClaimantID, &c.ClaimantName,
		&c.StoredMethod, &c.Evidence, &c.Email, &c.VerificationDomain)
	return c, err
}

// Method is the way the claim proves itself, with the two rows that share a
// stored method told apart: "intro" and "assigned" alongside dns, meta_tag,
// did, email and admin.
func (c claimFacts) Method() string {
	switch {
	case c.StoredMethod == "email" && c.Evidence == introClaimEvidence:
		return "intro"
	case c.StoredMethod == "admin" && c.Evidence == assignedClaimEvidence:
		return "assigned"
	}
	return c.StoredMethod
}

// selfVerifying reports whether the claim can approve itself without an
// admin, which is every method but admin review and assignment.
func (c claimFacts) selfVerifying() bool {
	switch c.Method() {
	case "admin", "assigned":
		return false
	}
	return true
}

// emailDomainOf is the domain of the address a claim proved, never the
// address: the claim row keeps that for the review queue, and the audit log
// is read by every instance admin for as long as it is kept.
func (c claimFacts) emailDomainOf() string {
	if c.Email == "" {
		return ""
	}
	return emailDomain(c.Email)
}

// auditPayload is the metadata every claim audit entry carries, with any
// fields particular to that entry merged over it.
func (c claimFacts) auditPayload(extra map[string]any) map[string]any {
	p := map[string]any{
		"claim_id": c.ID,
		"method":   c.Method(),
	}
	if c.VerificationDomain != "" {
		p["verification_domain"] = c.VerificationDomain
	}
	if d := c.emailDomainOf(); d != "" {
		p["email_domain"] = d
	}
	for k, v := range extra {
		p[k] = v
	}
	return p
}

// logClaimAudit writes one claim audit entry. actorID is whoever acted; when
// that is not the claimant (an admin reviewing or assigning), the claimant
// is named in the metadata so the entry still says whose claim it was.
func logClaimAudit(db *database.DB, c claimFacts, actorID, action string, extra map[string]any, ip string) {
	p := c.auditPayload(extra)
	if actorID != c.ClaimantID {
		p["claimant_id"] = c.ClaimantID
	}
	auth.LogAuditEventJSON(db, actorID, action, "node", c.NodeID, p, ip)
}

// auditClaim loads a claim's facts and writes its audit entry. A claim whose
// row cannot be read writes none.
func auditClaim(db *database.DB, claimID, actorID, action string, extra map[string]any, ip string) {
	if c, err := loadClaimFacts(db, claimID); err == nil {
		logClaimAudit(db, c, actorID, action, extra, ip)
	}
}

// proofPhrase says, in words for an admin, what the claimant is doing or
// did to prove the claim: "by email at @example.org". Empty for the methods
// an admin decides.
func (c claimFacts) proofPhrase() string {
	domain := c.VerificationDomain
	switch c.Method() {
	case "email":
		if d := c.emailDomainOf(); d != "" {
			domain = d
		}
		return "by email at @" + domain
	case "intro":
		if d := c.emailDomainOf(); d != "" {
			domain = d
		}
		return "through the intro link sent to @" + domain
	case "dns":
		return "with a DNS record on " + domain
	case "meta_tag":
		return "with a tag on " + domain + "’s website"
	case "did":
		return "with the handle " + domain
	}
	return ""
}

// claimStartedNotice is the admins' bell when a claim is opened. It says
// whether anything is waiting on them, because a claim that approves itself
// and one that waits for a review used to ring identically.
func claimStartedNotice(c claimFacts) notifications.Event {
	ev := notifications.Event{
		Type:     notifications.AdminClaimRequest,
		NodeID:   c.NodeID,
		NodeSlug: c.NodeSlug,
		NodeName: c.NodeName,
		ActorID:  c.ClaimantID,
		EntityID: c.ID,
		Link:     "/admin/review/claims",
	}
	if c.selfVerifying() {
		ev.Title = "Claim started: " + c.NodeName
		ev.Body = fmt.Sprintf("%s is verifying %s. It approves itself once that checks out, so there’s nothing for you to review.",
			c.ClaimantName, c.proofPhrase())
		return ev
	}
	ev.Title = "Claim waiting for your review: " + c.NodeName
	ev.Body = c.ClaimantName + " asked an admin to check it. Nothing happens until someone reviews it."
	return ev
}

// claimVerifiedNotice is the admins' bell when a claim approves itself.
// Without it the next thing an admin heard was the patch going live.
func claimVerifiedNotice(c claimFacts, expiresAt string) notifications.Event {
	return notifications.Event{
		Type:     notifications.AdminClaimVerified,
		NodeID:   c.NodeID,
		NodeSlug: c.NodeSlug,
		NodeName: c.NodeName,
		ActorID:  c.ClaimantID,
		EntityID: c.ID,
		Title:    "Claim approved: " + c.NodeName,
		Body: strings.TrimSpace(fmt.Sprintf("%s verified %s, so no review was needed. They have until %s to set the patch up.",
			c.ClaimantName, c.proofPhrase(), formatClaimDate(expiresAt))),
		Link: "/admin/review/claims",
	}
}
