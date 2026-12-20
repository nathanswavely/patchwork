package handler

// Claiming an unclaimed patch (docs/adr/030). A claim is an assertion of
// ownership pending proof, never a reservation: claims on the same patch run
// concurrently, one open claim per user per patch, first proof wins. All
// self-service verification (dns, meta_tag, email) anchors on the node's
// verification_domain — a domain vetted through admin/trusted paths — never
// on the cosmetic website field.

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

// MyClaim handles GET /api/v1/nodes/{slug}/claims/mine.
// Returns the caller's open claim on this patch (with its verification
// instructions) plus which methods the patch currently supports — everything
// the claim page needs to survive a reload.
func MyClaim(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		var nodeID, nodeStatus, verificationDomain string
		err := db.QueryRow(
			"SELECT id, status, COALESCE(verification_domain,'') FROM nodes WHERE slug = ? AND removed_at IS NULL", slug,
		).Scan(&nodeID, &nodeStatus, &verificationDomain)
		if err != nil {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// A reload must never show a stale approved claim as still actionable.
		expirePastDueApprovedClaims(db, nodeID)

		resp := map[string]interface{}{
			"claim":               nil,
			"methods":             claimMethodsFor(verificationDomain, cfg),
			"verification_domain": verificationDomain,
			"node_status":         nodeStatus,
		}

		var c model.ClaimRequest
		var setupExpiresAt sql.NullString
		err = db.QueryRow(
			`SELECT id, method, evidence, status, verification_token, COALESCE(email,''), created_at, setup_expires_at
			 FROM claim_requests WHERE node_id = ? AND user_id = ? AND status IN ('pending','approved')
			 ORDER BY created_at DESC LIMIT 1`, nodeID, user.ID,
		).Scan(&c.ID, &c.Method, &c.Evidence, &c.Status, &c.VerificationToken, &c.Email, &c.CreatedAt, &setupExpiresAt)
		if err == nil {
			claim := map[string]interface{}{
				"id":         c.ID,
				"method":     c.Method,
				"evidence":   c.Evidence,
				"status":     c.Status,
				"email":      c.Email,
				"created_at": c.CreatedAt,
			}
			if setupExpiresAt.Valid {
				claim["setup_expires_at"] = setupExpiresAt.String
			}
			claimInstructions(c.Method, c.VerificationToken, verificationDomain, c.Email, claim)
			resp["claim"] = claim
		} else if err != sql.ErrNoRows {
			http.Error(w, `{"error":"failed to load claim"}`, http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			log.Printf("my claim: writing the answer: %v", err)
		}
	}
}

// MyClaims handles GET /api/v1/users/me/claims — every open claim the
// caller holds, across patches. My Patches is built from memberships, and an
// approved claimant holds none until setup activates the patch
// (activateClaimedNode), so a claim waiting on its claimant had no standing
// surface anywhere: the approval notification was push-only, and missing it
// left the setup window closing in silence. This is the caller reading their
// own claims, so it is not the "awaiting setup" badge docs/adr/039 forbids —
// that rule is about what *visitors* see on the patch, which still reads
// unclaimed to everyone including this person.
//
// Scoped like the expiry reminder (notifications/reminders.go): only claims
// on a patch that is still unclaimed and present, because a claim on a patch
// somebody else already activated is not something the claimant can act on.
func MyClaims(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		// Honest at the moment something reads it — a lapsed approval must
		// never be listed as a right still held.
		expireAllPastDueApprovedClaims(db)

		rows, err := db.Query(
			`SELECT cr.id, cr.method, cr.status, cr.created_at, cr.setup_expires_at, n.slug, n.name
			 FROM claim_requests cr
			 JOIN nodes n ON n.id = cr.node_id AND n.status = 'unclaimed' AND n.removed_at IS NULL
			 WHERE cr.user_id = ? AND cr.status IN ('pending','approved')
			 ORDER BY cr.created_at DESC`, user.ID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to load claims"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		items := []map[string]interface{}{}
		for rows.Next() {
			var id, method, status, createdAt, slug, name string
			var setupExpiresAt sql.NullString
			if err := rows.Scan(&id, &method, &status, &createdAt, &setupExpiresAt, &slug, &name); err != nil {
				continue
			}
			item := map[string]interface{}{
				"id":         id,
				"method":     method,
				"status":     status,
				"created_at": createdAt,
				"node_slug":  slug,
				"node_name":  name,
			}
			if setupExpiresAt.Valid && setupExpiresAt.String != "" {
				item["setup_expires_at"] = setupExpiresAt.String
			}
			items = append(items, item)
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{"items": items}); err != nil {
			log.Printf("my claims: writing the answer: %v", err)
		}
	}
}

// WithdrawClaim handles POST /api/v1/claims/{id}/withdraw.
// A claimant rescinds their own pending claim. Distinct from rejection:
// nobody reviewed anything (docs/adr/030).
func WithdrawClaim(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		claimID := r.PathValue("id")

		var claimUserID, claimStatus, nodeID string
		err := db.QueryRow(
			"SELECT user_id, status, node_id FROM claim_requests WHERE id = ?", claimID,
		).Scan(&claimUserID, &claimStatus, &nodeID)
		if err != nil {
			http.Error(w, `{"error":"claim not found"}`, http.StatusNotFound)
			return
		}
		if claimUserID != user.ID {
			http.Error(w, `{"error":"not your claim"}`, http.StatusForbidden)
			return
		}
		if claimStatus != "pending" {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("claim is already %s", claimStatus))
			return
		}

		now := clock.Now()
		res, err := db.Exec("UPDATE claim_requests SET status = 'withdrawn', updated_at = ? WHERE id = ? AND status = 'pending'", now, claimID)
		if err != nil {
			http.Error(w, `{"error":"database error"}`, http.StatusInternalServerError)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			http.Error(w, `{"error":"claim is not pending"}`, http.StatusConflict)
			return
		}
		auditClaim(db, claimID, user.ID, "node.claim_withdrawn", nil, r.RemoteAddr)

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "withdrawn"}); err != nil {
			log.Printf("withdraw claim: writing the answer: %v", err)
		}
	}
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
			log.Printf("resend claim email: writing the answer: %v", err)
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
			log.Printf("email claim info: writing the answer: %v", err)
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
			log.Printf("complete email claim: writing the answer: %v", err)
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
				log.Printf("verify claim: writing the answer: %v", err)
			}
		} else {
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(map[string]interface{}{
				"status":   "pending",
				"verified": false,
				"error":    verifyError,
			}); err != nil {
				log.Printf("verify claim: writing the answer: %v", err)
			}
		}
	}
}
