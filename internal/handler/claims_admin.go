package handler

// Admin claim review, domain/owner assignment, startup backfill, and post-
// approval patch setup (docs/adr/030, docs/adr/039). Split out of claims.go
// to keep each file under the size ceiling.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// BackfillVerificationDomains runs once at startup: unclaimed patches created
// through admin paths before migration 031 get their verification_domain
// derived from their website. NULL means "never processed" — after this pass
// the row holds either a domain or the empty string and is never touched
// again, so an admin clearing the field later sticks.
func BackfillVerificationDomains(db *database.DB) {
	rows, err := db.Query(
		`SELECT id, COALESCE(website,'') FROM nodes
		 WHERE verification_domain IS NULL AND status = 'unclaimed'
		   AND submission_source IN ('admin','agent')`,
	)
	if err != nil {
		log.Printf("claims: verification domain backfill query: %v", err)
		return
	}
	type row struct{ id, website string }
	var pending []row
	for rows.Next() {
		var r row
		if rows.Scan(&r.id, &r.website) == nil {
			pending = append(pending, r)
		}
	}
	rows.Close()

	for _, r := range pending {
		if _, err := db.Exec("UPDATE nodes SET verification_domain = ? WHERE id = ?", deriveVerificationDomain(r.website), r.id); err != nil {
			log.Printf("claims: backfill verification domain for node %s: %v", r.id, err)
		}
	}
	if len(pending) > 0 {
		log.Printf("claims: backfilled verification domains for %d unclaimed patches", len(pending))
	}
}

// ListClaims handles GET /api/v1/admin/claims. Filtered by ?status, which
// defaults to the review queue. The panel also asks for 'approved' — the
// claims that cleared review and are waiting on their claimant to finish
// setup (docs/adr/039) — because approving used to drop a claim out of every
// admin surface at once, leaving the approval visible only in a toast.
func ListClaims(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		status := r.URL.Query().Get("status")
		if status == "" {
			status = "pending"
		}
		// A listed approval is a claim to be waited on, so it has to be one
		// that is actually still live.
		if status == "approved" {
			expireAllPastDueApprovedClaims(db)
		}
		after, limit := parsePaginationParams(r)

		query := `SELECT cr.id, cr.node_id, cr.user_id, cr.method, cr.evidence, cr.status, cr.created_at, COALESCE(cr.email,''),
			COALESCE(cr.setup_expires_at,''), n.name, n.slug, COALESCE(n.verification_domain,''), ` + usernameExpr("u") + `, ` + displayNameExpr("u") + `
			FROM claim_requests cr
			JOIN nodes n ON cr.node_id = n.id
			JOIN users u ON cr.user_id = u.id
			WHERE cr.status = ?`
		args := []interface{}{status}
		if status == "approved" {
			// Cleared review is not the same as still awaiting setup: the
			// claim row keeps saying 'approved' once the claimant has built
			// the patch, and only the node records that they did. Without
			// this the section asks admins to keep waiting on patches that
			// are already live — a claimed venue sat in the queue that way
			// on a running instance.
			query += " AND n.status = 'unclaimed' AND n.removed_at IS NULL"
		}
		// One patch's claims, for the patch's own verification settings,
		// which used to read the instance's first page of the queue and
		// count the rows that were theirs: a claim on page two was "No open
		// claims".
		if nodeID := r.URL.Query().Get("node_id"); nodeID != "" {
			query += " AND cr.node_id = ?"
			args = append(args, nodeID)
		}

		if sortKey, id, ok := decodeCursor(after); after != "" && ok {
			query += " AND " + keysetCondition("cr.created_at", "cr.id", true)
			args = append(args, sortKey, sortKey, id)
		}
		query += " ORDER BY cr.created_at DESC, cr.id DESC LIMIT ?"
		args = append(args, limit+1)

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to query claims"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		type claimItem struct {
			ID                 string `json:"id"`
			NodeID             string `json:"node_id"`
			UserID             string `json:"user_id"`
			Method             string `json:"method"`
			Evidence           string `json:"evidence"`
			Status             string `json:"status"`
			CreatedAt          string `json:"created_at"`
			Email              string `json:"email"`
			SetupExpiresAt     string `json:"setup_expires_at,omitempty"`
			NodeName           string `json:"node_name"`
			NodeSlug           string `json:"node_slug"`
			VerificationDomain string `json:"verification_domain"`
			ClaimantName       string `json:"claimant_username"`
			ClaimantDisplay    string `json:"claimant_display_name"`
		}

		var items []claimItem
		for rows.Next() {
			var c claimItem
			if err := rows.Scan(&c.ID, &c.NodeID, &c.UserID, &c.Method, &c.Evidence, &c.Status, &c.CreatedAt, &c.Email,
				&c.SetupExpiresAt, &c.NodeName, &c.NodeSlug, &c.VerificationDomain, &c.ClaimantName, &c.ClaimantDisplay); err != nil {
				continue
			}
			items = append(items, c)
		}

		hasMore := len(items) > limit
		if hasMore {
			items = items[:limit]
		}
		if items == nil {
			items = []claimItem{}
		}

		resp := map[string]interface{}{"items": items}
		if hasMore && len(items) > 0 {
			last := items[len(items)-1]
			resp["next_cursor"] = encodeCursor(last.CreatedAt, last.ID)
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			log.Printf("claims: encode list claims response: %v", err)
		}
	}
}

// ReviewClaim handles PATCH /api/v1/admin/claims/{id}.
func ReviewClaim(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin := middleware.UserFromContext(r.Context())
		claimID := r.PathValue("id")

		var req struct {
			Action string `json:"action"` // "approve" or "reject"
			Note   string `json:"note"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		var claim model.ClaimRequest
		err := db.QueryRow(
			"SELECT id, node_id, user_id, status FROM claim_requests WHERE id = ?", claimID,
		).Scan(&claim.ID, &claim.NodeID, &claim.UserID, &claim.Status)
		if err != nil {
			http.Error(w, `{"error":"claim not found"}`, http.StatusNotFound)
			return
		}
		if claim.Status != "pending" {
			http.Error(w, `{"error":"claim is not pending"}`, http.StatusBadRequest)
			return
		}

		now := clock.Now()
		resp := map[string]interface{}{"status": "ok"}

		switch req.Action {
		case "approve":
			if err := approveClaimWithReview(db, claimID, admin.ID, req.Note, r.RemoteAddr); err != nil {
				if errors.Is(err, errClaimNotPending) {
					http.Error(w, `{"error":"claim is not pending"}`, http.StatusConflict)
					return
				}
				http.Error(w, `{"error":"failed to approve claim"}`, http.StatusInternalServerError)
				return
			}
			resp["setup_required"] = true

		case "reject":
			res, err := db.Exec("UPDATE claim_requests SET status = 'rejected', reviewed_by = ?, review_note = ?, updated_at = ? WHERE id = ? AND status = 'pending'",
				admin.ID, req.Note, now, claimID)
			if err != nil {
				http.Error(w, `{"error":"database error"}`, http.StatusInternalServerError)
				return
			}
			if n, _ := res.RowsAffected(); n != 1 {
				http.Error(w, `{"error":"claim is not pending"}`, http.StatusConflict)
				return
			}
			auditClaim(db, claimID, admin.ID, "node.claim_rejected", map[string]any{"has_note": req.Note != ""}, r.RemoteAddr)

		default:
			http.Error(w, `{"error":"action must be 'approve' or 'reject'"}`, http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			log.Printf("claims: encode review claim response: %v", err)
		}
	}
}

// AdminSetVerificationDomain handles PATCH /api/v1/admin/nodes/{slug}/verification-domain.
// Instance admins set or clear the trust anchor for an unclaimed patch.
func AdminSetVerificationDomain(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		var req struct {
			Domain string `json:"domain"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		domain, err := validateExplicitDomain(req.Domain)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}

		var nodeID, nodeStatus string
		if err := db.QueryRow("SELECT id, status FROM nodes WHERE slug = ? AND removed_at IS NULL", slug).Scan(&nodeID, &nodeStatus); err != nil {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}
		if nodeStatus != "unclaimed" {
			http.Error(w, `{"error":"verification domains only apply to unclaimed patches"}`, http.StatusBadRequest)
			return
		}

		now := clock.Now()
		res, err := db.Exec("UPDATE nodes SET verification_domain = ?, updated_at = ? WHERE id = ? AND status = 'unclaimed' AND removed_at IS NULL", domain, now, nodeID)
		if err != nil {
			http.Error(w, `{"error":"database error"}`, http.StatusInternalServerError)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			http.Error(w, `{"error":"verification domains only apply to unclaimed patches"}`, http.StatusBadRequest)
			return
		}
		// Metadata/ip were swapped here; see the note on node.claim_requested above.
		auth.LogAuditEventJSON(db, admin.ID, "node.verification_domain_set", "node", nodeID, map[string]any{"domain": domain}, r.RemoteAddr)

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok", "verification_domain": domain}); err != nil {
			log.Printf("claims: encode verification domain response: %v", err)
		}
	}
}

// AdminAssignOwner handles POST /api/v1/admin/nodes/{slug}/assign.
// An admin directly names who setup is reserved for — consent still can't
// be assigned, so this opens the same 14-day setup window a self-service
// claim would (docs/adr/039), it just skips proof.
func AdminAssignOwner(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		var req struct {
			UserID string `json:"user_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.UserID == "" {
			http.Error(w, `{"error":"user_id is required"}`, http.StatusBadRequest)
			return
		}

		// Verify node is unclaimed.
		var nodeID, nodeStatus, nodeName string
		err := db.QueryRow("SELECT id, status, name FROM nodes WHERE slug = ? AND removed_at IS NULL", slug).Scan(&nodeID, &nodeStatus, &nodeName)
		if err != nil {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}
		if nodeStatus != "unclaimed" {
			http.Error(w, `{"error":"patch is not unclaimed"}`, http.StatusBadRequest)
			return
		}

		// Verify target user exists.
		var userExists int
		if err := db.QueryRow("SELECT COUNT(*) FROM users WHERE id = ?", req.UserID).Scan(&userExists); err != nil || userExists == 0 {
			http.Error(w, `{"error":"user not found"}`, http.StatusNotFound)
			return
		}

		claimID := auth.NewUUIDv7()
		now := time.Now().UTC()
		nowStr := clock.Format(now)
		expiresAt := clock.Format(now.Add(setupWindow))
		tx, err := db.Begin()
		if err != nil {
			http.Error(w, `{"error":"failed to assign owner"}`, http.StatusInternalServerError)
			return
		}
		defer func() { _ = tx.Rollback() }()

		_, err = tx.Exec(
			// verification_token is unused for the admin method but given an
			// empty string rather than left NULL: model.ClaimRequest scans it
			// into a plain string everywhere claims are read back.
			`INSERT INTO claim_requests (id, node_id, user_id, method, evidence, status, verification_token, setup_expires_at, created_at, updated_at)
			 VALUES (?, ?, ?, 'admin', ?, 'approved', '', ?, ?, ?)`,
			claimID, nodeID, req.UserID, assignedClaimEvidence, expiresAt, nowStr, nowStr,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to assign owner"}`, http.StatusInternalServerError)
			return
		}
		if err := rejectSiblingPendingClaims(tx, claimID, nodeID, nowStr); err != nil {
			http.Error(w, `{"error":"failed to assign owner"}`, http.StatusInternalServerError)
			return
		}
		if err := tx.Commit(); err != nil {
			http.Error(w, `{"error":"failed to assign owner"}`, http.StatusInternalServerError)
			return
		}
		notifyClaimApproved(claimID, nodeID, slug, nodeName, req.UserID, expiresAt)

		// Metadata/ip were swapped here; see the note on node.claim_requested above.
		if facts, err := loadClaimFacts(db, claimID); err == nil {
			logClaimAudit(db, facts, admin.ID, "node.owner_assigned", map[string]any{
				"assigned_to": req.UserID,
				"approval":    claimAdminAssigned,
			}, r.RemoteAddr)
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{"status": "ok", "slug": slug, "setup_required": true}); err != nil {
			log.Printf("claims: encode assign owner response: %v", err)
		}
	}
}

// SetupClaim handles POST /api/v1/claims/{id}/setup — the creation moment
// (docs/adr/039). An approved claim is a single-use, expiring right to enter
// the patch creation flow prepopulated with the listing's data: this
// activates the node, grants the claimant admin, and adopts the
// then-current lining out loud, exactly as at ordinary patch creation.
func SetupClaim(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		claimID := r.PathValue("id")

		// The setup form reuses the creation form, template picker included —
		// setup allows everything creation allows (docs/adr/039). The body is
		// optional; an empty one keeps the default template, same as before.
		var req struct {
			Template         string `json:"template"`
			MembershipPolicy string `json:"membership_policy"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err != io.EOF {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.MembershipPolicy != "" && !oneOf(req.MembershipPolicy, membershipPolicies) {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("membership_policy must be one of %s",
				strings.Join(membershipPolicies, ", ")))
			return
		}
		if req.Template != "" {
			valid := false
			for _, t := range governance.ValidTemplates {
				if t == req.Template {
					valid = true
					break
				}
			}
			if !valid {
				http.Error(w, `{"error":"unknown governance template"}`, http.StatusBadRequest)
				return
			}
		}

		var claimUserID, claimStatus, nodeID, nodeSlug, nodeStatus string
		var setupExpiresAt sql.NullString
		err := db.QueryRow(
			`SELECT cr.user_id, cr.status, cr.setup_expires_at, n.id, n.slug, n.status
			 FROM claim_requests cr JOIN nodes n ON cr.node_id = n.id
			 WHERE cr.id = ?`, claimID,
		).Scan(&claimUserID, &claimStatus, &setupExpiresAt, &nodeID, &nodeSlug, &nodeStatus)
		if err != nil {
			http.Error(w, `{"error":"claim not found"}`, http.StatusNotFound)
			return
		}
		if claimUserID != user.ID {
			http.Error(w, `{"error":"not your claim"}`, http.StatusForbidden)
			return
		}
		if claimStatus != "approved" {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("claim is %s, not approved", claimStatus))
			return
		}

		now := time.Now().UTC()
		nowStr := clock.Format(now)
		if setupExpiresAt.Valid && setupExpiresAt.String != "" {
			if exp, perr := clock.Parse(setupExpiresAt.String); perr == nil && now.After(exp) {
				if _, err := db.Exec("UPDATE claim_requests SET status = 'expired', updated_at = ? WHERE id = ?", nowStr, claimID); err != nil {
					log.Printf("claims: expire claim %s: %v", claimID, err)
				}
				http.Error(w, `{"error":"this claim's setup window has expired. The patch is claimable again"}`, http.StatusGone)
				return
			}
		}
		// No "awaiting setup" state exists — a claim that hasn't finished
		// setup leaves the patch unclaimed to everyone (docs/adr/039). If it
		// isn't unclaimed anymore, either this claim already consumed the
		// window or someone else's did.
		if nodeStatus != "unclaimed" {
			http.Error(w, `{"error":"this patch is no longer unclaimed"}`, http.StatusConflict)
			return
		}

		if err := activateClaimedNode(db, nodeID, user.ID, nowStr); err != nil {
			if err == errNodeNotUnclaimed {
				http.Error(w, `{"error":"this patch is no longer unclaimed"}`, http.StatusConflict)
				return
			}
			http.Error(w, `{"error":"failed to complete setup"}`, http.StatusInternalServerError)
			return
		}

		// Who can join, settled here rather than inherited. A listing carries
		// a membership policy nobody picked — it is written at submission and
		// means nothing while unclaimed, because an unclaimed patch takes
		// followers only (memberships.go). The moment this claim activates it,
		// that unchosen value goes live and decides the door. Creation refuses
		// to proceed without an answer to this question and setup is the same
		// moment (docs/adr/039), so it asks too; the fallback is the template's
		// own policy, never the row's, because a claimant who picked Minimal
		// asked for an invite-only patch even through a client that sends no
		// policy of its own. Written before the absorb below, which reads the
		// row back into the rules file.
		policy := req.MembershipPolicy
		if policy == "" {
			// ForkForNode's own fallback for an unnamed template, so the
			// policy and the documents come from one template.
			tmpl := req.Template
			if tmpl == "" {
				tmpl = "casual"
			}
			if tr, terr := governance.TemplateRules(tmpl); terr == nil {
				policy = tr.MembershipPolicy
			}
		}
		if policy != "" {
			if _, err := db.Exec("UPDATE nodes SET membership_policy = ? WHERE id = ?", policy, nodeID); err != nil {
				log.Printf("claims: set membership policy for node %s: %v", nodeID, err)
			}
		}

		// Governance is created here, not at claim approval — an unclaimed
		// patch carries none (docs/adr/039). Best-effort like every other
		// governance write; a missing data dir (gitless test/dev runs) is
		// tolerated, same as the startup backfill.
		forked := false
		if dataDir := governance.GetDataDir(); dataDir != "" {
			if err := governance.ForkForNode(dataDir, nodeID, req.Template); err != nil {
				log.Printf("claims: governance fork for node %s: %v", nodeID, err)
			} else {
				forked = true
			}
		}
		if forked {
			// Absorb the row's live membership settings into the template's
			// rules file, then sync the rules into the DB cache — the same
			// treatment as ordinary creation (docs/adr/041). Without the
			// absorb, the rules file holds the template's membership policy,
			// and a later amendment sync would clobber the enforced value.
			// The row now carries the policy chosen just above, so what
			// travels into the rules file is the claimant's answer.
			dataDir := governance.GetDataDir()
			var membershipPolicy, fpJSON string
			if err := db.QueryRow(`SELECT membership_policy, COALESCE(follower_permissions,'') FROM nodes WHERE id = ?`, nodeID).
				Scan(&membershipPolicy, &fpJSON); err != nil {
				log.Printf("claims: read membership settings for node %s: %v", nodeID, err)
			}
			if rules, err := governance.ReadRules(dataDir, nodeID); err == nil {
				if membershipPolicy != "" {
					rules.MembershipPolicy = membershipPolicy
				}
				if fpJSON != "" && fpJSON != "{}" {
					if err := json.Unmarshal([]byte(fpJSON), &rules.FollowerPermissions); err != nil {
						log.Printf("claims: parse follower permissions for node %s: %v", nodeID, err)
					}
				}
				if _, err := governance.WriteRules(dataDir, nodeID, rules, "Membership settings from claim setup"); err != nil {
					log.Printf("claims: absorb setup settings for node %s: %v", nodeID, err)
				}
			}
			if err := governance.SyncRulesToDB(db, dataDir, nodeID); err != nil {
				log.Printf("claims: sync governance rules for node %s: %v", nodeID, err)
			}
		} else {
			// Cache the rules on the row anyway — the unclaimed row carries
			// the pre-leadership column default (migration 041); gitless runs
			// get complete defaults.
			if err := governance.SyncConfigToDB(db, governance.GetDataDir(), nodeID); err != nil {
				log.Printf("claims: governance config sync for node %s: %v", nodeID, err)
			}
		}
		CreateDefaultLining(db, nodeID, user.ID)
		CreateTemplateDocs(db, nodeID, req.Template, user.ID)

		// The claim row stays 'approved' — a second setup attempt is refused
		// because the node is no longer unclaimed, not because the claim
		// changed state (docs/adr/039).
		auditClaim(db, claimID, user.ID, "node.claimed", nil, r.RemoteAddr)
		// The person who added the listing hears that its owner came
		// (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md,
		// decision 7). After activation, because setup is the moment the
		// patch went live; a setup refused above never reaches this.
		notifySubmissionClaimed(db, nodeID, user.ID)

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{"status": "ok", "slug": nodeSlug}); err != nil {
			log.Printf("claims: encode setup claim response: %v", err)
		}
	}
}
