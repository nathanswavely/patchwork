package handler

// Claim verification handlers and email verification helpers (docs/adr/030,
// docs/adr/062): DNS TXT, HTML meta_tag, atproto did:web, and email-link
// verification. Split out of claims.go to keep each file under the size
// ceiling.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/atproto"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// claimResolver wires the atproto resolver to the same swappable seams the
// other claim methods use, so a test that stubs DNS stubs this too.
func claimResolver() atproto.Resolver {
	return atproto.Resolver{
		LookupTXT: func(domain string) ([]string, error) { return ClaimLookupTXT(domain) },
		Get:       ClaimHTTPClient.Get,
	}
}

// claimEmailURL builds the SPA link mailed (or logged) for email claims.
// Same shape as magicLinkURL: public domain when configured, localhost in dev.
func claimEmailURL(domain, port, token string) string {
	if domain != "" {
		return fmt.Sprintf("https://%s/claims/verify-email?token=%s", domain, token)
	}
	if port == "" {
		port = "8080"
	}
	return fmt.Sprintf("http://localhost:%s/claims/verify-email?token=%s", port, token)
}

// sendClaimEmail delivers the verification link. Without SMTP the link is
// printed to the server log, mirroring magic links (the UI hides the email
// method on SMTP-less instances, so this path is dev and operators only).
func sendClaimEmail(cfg *config.Config, to, nodeName, token string) {
	link := claimEmailURL(cfg.Instance.Domain, cfg.Server.Port, token)

	if !cfg.SMTP.Configured() {
		log.Printf("\n\033[1;36m✉  Claim verification link for %s (%s):\033[0m\n   \033[4m%s\033[0m\n", to, nodeName, link)
		return
	}

	subject := fmt.Sprintf("Verify your claim of %s", nodeName)
	body := fmt.Sprintf(
		`<!DOCTYPE html><html><body style="font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif; max-width: 560px; margin: 0 auto; padding: 20px;">`+
			`<h2 style="margin: 0 0 12px; font-size: 18px; color: #1a1a1a;">Verify your claim of %s</h2>`+
			`<p style="color: #444; font-size: 14px; line-height: 1.5;">Someone (hopefully you) is claiming this listing on %s. If that's you, confirm with the button below. The link expires in 24 hours.</p>`+
			`<p><a href="%s" style="display: inline-block; padding: 10px 20px; background: #5B21B6; color: #fff; text-decoration: none; border-radius: 4px; font-size: 14px;">Confirm claim</a></p>`+
			`<p style="font-size: 12px; color: #999;">If you didn't expect this email, you can ignore it — nothing happens without the confirmation.</p>`+
			`</body></html>`,
		escapeHTMLClaims(nodeName), escapeHTMLClaims(cfg.Instance.Name), link,
	)
	msg := fmt.Sprintf(
		"From: %s\r\nTo: %s\r\nSubject: %s\r\nContent-Type: text/html; charset=UTF-8\r\nMIME-Version: 1.0\r\n\r\n%s",
		cfg.SMTP.From, to, subject, body,
	)
	if err := ClaimSendMail(cfg.SMTP, []string{to}, []byte(msg)); err != nil {
		log.Printf("claims: verification email to %s failed: %v", to, err)
	}
}

func escapeHTMLClaims(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

// ResendClaimEmail handles POST /api/v1/claims/{id}/resend-email.
// Re-sends the verification link with a fresh 24h expiry, limited to 3 sends
// per rolling 24h window per claim.
func ResendClaimEmail(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		claimID := r.PathValue("id")

		var claim struct {
			userID, status, method, token, email, nodeName string
			sendCount                                      int
			windowStart                                    sql.NullString
		}
		err := db.QueryRow(
			`SELECT cr.user_id, cr.status, cr.method, cr.verification_token, COALESCE(cr.email,''), cr.email_send_count, cr.email_window_start, n.name
			 FROM claim_requests cr JOIN nodes n ON cr.node_id = n.id
			 WHERE cr.id = ?`, claimID,
		).Scan(&claim.userID, &claim.status, &claim.method, &claim.token, &claim.email, &claim.sendCount, &claim.windowStart, &claim.nodeName)
		if err != nil {
			http.Error(w, `{"error":"claim not found"}`, http.StatusNotFound)
			return
		}
		if claim.userID != user.ID {
			http.Error(w, `{"error":"not your claim"}`, http.StatusForbidden)
			return
		}
		if claim.status != "pending" || claim.method != "email" {
			http.Error(w, `{"error":"this claim has no email verification to resend"}`, http.StatusBadRequest)
			return
		}

		now := time.Now().UTC()
		sendCount := claim.sendCount
		if claim.windowStart.Valid {
			if ws, err := clock.Parse(claim.windowStart.String); err != nil || now.Sub(ws) >= claimEmailSendWindow {
				sendCount = 0
			}
		} else {
			sendCount = 0
		}
		if sendCount >= claimEmailSendLimit {
			http.Error(w, `{"error":"resend limit reached"}`, http.StatusTooManyRequests)
			return
		}

		nowStr := clock.Format(now)
		expiry := clock.Format(now.Add(claimEmailTokenTTL))
		cutoff := clock.Format(now.Add(-claimEmailSendWindow))
		res, err := db.Exec(
			`UPDATE claim_requests
			 SET email_token_expires_at = ?,
			     email_send_count = CASE WHEN email_window_start IS NULL OR email_window_start <= ? THEN 1 ELSE email_send_count + 1 END,
			     email_window_start = CASE WHEN email_window_start IS NULL OR email_window_start <= ? THEN ? ELSE email_window_start END,
			     updated_at = ?
			 WHERE id = ? AND status = 'pending' AND method = 'email'
			   AND (email_window_start IS NULL OR email_window_start <= ? OR email_send_count < ?)`,
			expiry, cutoff, cutoff, nowStr, nowStr, claimID, cutoff, claimEmailSendLimit,
		)
		if err != nil {
			http.Error(w, `{"error":"database error"}`, http.StatusInternalServerError)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			var curStatus string
			if db.QueryRow("SELECT status FROM claim_requests WHERE id = ?", claimID).Scan(&curStatus) == nil && curStatus != "pending" {
				http.Error(w, `{"error":"claim is not pending"}`, http.StatusConflict)
				return
			}
			http.Error(w, `{"error":"resend limit reached"}`, http.StatusTooManyRequests)
			return
		}

		sendClaimEmail(cfg, claim.email, claim.nodeName, claim.token)

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "sent"}); err != nil {
			log.Printf("claims: encode resend response: %v", err)
		}
	}
}

// lookupEmailClaim finds a pending email claim by its token.
func lookupEmailClaim(db *database.DB, token string) (claimID, nodeID, userID, nodeName, slug, expiresAt string, ok bool) {
	if token == "" {
		return "", "", "", "", "", "", false
	}
	err := db.QueryRow(
		`SELECT cr.id, cr.node_id, cr.user_id, n.name, n.slug, COALESCE(cr.email_token_expires_at,'')
		 FROM claim_requests cr JOIN nodes n ON cr.node_id = n.id
		 WHERE cr.verification_token = ? AND cr.method = 'email' AND cr.status = 'pending'`, token,
	).Scan(&claimID, &nodeID, &userID, &nodeName, &slug, &expiresAt)
	return claimID, nodeID, userID, nodeName, slug, expiresAt, err == nil
}

func emailClaimExpired(expiresAt string) bool {
	exp, err := clock.Parse(expiresAt)
	return err != nil || time.Now().UTC().After(exp)
}

// EmailClaimInfo handles GET /api/v1/claims/verify-email?token=...
// The SPA link page uses this to show what's being confirmed. Read-only —
// mail scanners prefetch GETs, so nothing may change here.
func EmailClaimInfo(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, _, _, nodeName, slug, expiresAt, ok := lookupEmailClaim(db, r.URL.Query().Get("token"))
		if !ok {
			http.Error(w, `{"error":"invalid or already-used verification link"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"node_name": nodeName,
			"slug":      slug,
			"expired":   emailClaimExpired(expiresAt),
		}); err != nil {
			log.Printf("claims: encode email claim info response: %v", err)
		}
	}
}

// CompleteEmailClaim handles POST /api/v1/claims/verify-email with {token}.
// Possessing the link is the proof: no login required, and ownership
// transfers to the claimant's account regardless of who clicks.
func CompleteEmailClaim(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Token string `json:"token"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		claimID, _, userID, _, slug, expiresAt, ok := lookupEmailClaim(db, req.Token)
		if !ok {
			http.Error(w, `{"error":"invalid or already-used verification link"}`, http.StatusNotFound)
			return
		}
		if emailClaimExpired(expiresAt) {
			http.Error(w, `{"error":"this verification link has expired. Request a new email from the claim page"}`, http.StatusBadRequest)
			return
		}

		if err := approveClaim(db, claimID, userID, r.RemoteAddr); err != nil {
			if errors.Is(err, errClaimNotPending) {
				http.Error(w, `{"error":"invalid or already-used verification link"}`, http.StatusNotFound)
				return
			}
			http.Error(w, `{"error":"failed to approve claim"}`, http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"status":         "approved",
			"slug":           slug,
			"setup_required": true,
		}); err != nil {
			log.Printf("claims: encode complete email claim response: %v", err)
		}
	}
}

// VerifyClaim handles POST /api/v1/claims/{id}/verify — the "check now"
// button for dns and meta_tag. Both prove control of the verification
// domain, never of the cosmetic website field.
func VerifyClaim(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		claimID := r.PathValue("id")

		var claim model.ClaimRequest
		var nodeSlug, verificationDomain string
		err := db.QueryRow(
			`SELECT cr.id, cr.node_id, cr.user_id, cr.method, cr.verification_token, cr.status, n.slug, COALESCE(n.verification_domain,'')
			 FROM claim_requests cr JOIN nodes n ON cr.node_id = n.id
			 WHERE cr.id = ?`, claimID,
		).Scan(&claim.ID, &claim.NodeID, &claim.UserID, &claim.Method, &claim.VerificationToken, &claim.Status, &nodeSlug, &verificationDomain)
		if err != nil {
			http.Error(w, `{"error":"claim not found"}`, http.StatusNotFound)
			return
		}

		if claim.UserID != user.ID {
			http.Error(w, `{"error":"not your claim"}`, http.StatusForbidden)
			return
		}
		if claim.Status != "pending" {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("claim is already %s", claim.Status))
			return
		}

		verified := false
		var verifyError string
		var verifiedDID string

		switch claim.Method {
		case "dns":
			if verificationDomain == "" {
				verifyError = "this patch no longer has a verified domain"
				break
			}
			records, err := ClaimLookupTXT(verificationDomain)
			if err != nil {
				verifyError = "DNS lookup failed — make sure the TXT record is published"
				break
			}
			target := "patchwork-verify=" + claim.VerificationToken
			for _, rec := range records {
				if strings.TrimSpace(rec) == target {
					verified = true
					break
				}
			}
			if !verified {
				verifyError = "TXT record not found — it may take a few minutes to propagate"
			}

		case "meta_tag":
			if verificationDomain == "" {
				verifyError = "this patch no longer has a verified domain"
				break
			}
			body, err := fetchClaimPage(verificationDomain)
			if err != nil {
				verifyError = "could not fetch https://" + verificationDomain
				break
			}
			if hasVerificationMetaTag(body, claim.VerificationToken) {
				verified = true
			} else {
				verifyError = "verification tag not found on the site"
			}

		// docs/adr/062. Unlike the three above, this proves a binding rather
		// than possession of a token we issued: the handle must name the DID
		// and the DID document must name the handle back. Either direction
		// alone is forgeable.
		case "did":
			if verificationDomain == "" {
				verifyError = "this patch no longer has a verified domain"
				break
			}
			did, err := claimResolver().Verify(verificationDomain)
			switch {
			case errors.Is(err, atproto.ErrNotDIDWeb):
				// Named explicitly. "Verification failed" would send someone
				// hunting a DNS typo that isn't there.
				verifyError = "that handle resolves to a DID this instance does not accept — only did:web is, because it is served from your own domain"
			case err != nil:
				verifyError = "could not verify the handle: " + err.Error()
			default:
				verifiedDID = did
				verified = true
			}

		case "admin":
			verifyError = "admin claims are reviewed manually — you'll be notified"

		case "email":
			verifyError = "check your inbox — email claims are completed via the emailed link"
		}

		if verified {
			if err := approveClaim(db, claimID, user.ID, r.RemoteAddr); err != nil {
				if errors.Is(err, errClaimNotPending) {
					http.Error(w, `{"error":"claim is not pending"}`, http.StatusConflict)
					return
				}
				http.Error(w, `{"error":"failed to approve claim"}`, http.StatusInternalServerError)
				return
			}
			// Recorded only on the path that proved it (docs/adr/062). A
			// failure here must not un-approve a claim that verified, so it
			// is logged rather than surfaced.
			if verifiedDID != "" {
				if _, err := db.Exec(`UPDATE nodes SET did = ? WHERE id = ?`, verifiedDID, claim.NodeID); err != nil {
					log.Printf("claims: verified %s for node %s but could not store it: %v", verifiedDID, claim.NodeID, err)
				}
			}
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(map[string]interface{}{
				"status":         "approved",
				"verified":       true,
				"slug":           nodeSlug,
				"setup_required": true,
			}); err != nil {
				log.Printf("claims: encode verify claim response: %v", err)
			}
		} else {
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(map[string]interface{}{
				"status":   "pending",
				"verified": false,
				"error":    verifyError,
			}); err != nil {
				log.Printf("claims: encode verify claim response: %v", err)
			}
		}
	}
}
