package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// ListSubmissions handles GET /api/v1/admin/submissions.
// Returns nodes with status='pending_review' for admin moderation.
func ListSubmissions(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		after, limit := parsePaginationParams(r)

		query := `SELECT n.id, n.name, n.slug, n.description, n.website, COALESCE(n.links,'[]'), n.address, n.submitted_by, n.created_at,
			` + usernameExpr("u") + `, ` + displayNameExpr("u") + `,
			COALESCE(n.suggested_feed_url,''), COALESCE(n.suggested_feed_count,0), n.nonprofit,
			COALESCE(n.missing_tags,''),
			(SELECT COUNT(*) FROM nodes added WHERE added.submitted_by = n.submitted_by
				AND added.status IN ('unclaimed','active') AND added.removed_at IS NULL),
			COALESCE(u.trusted_contributor, 0)
			FROM nodes n LEFT JOIN users u ON n.submitted_by = u.id
			WHERE n.status = 'pending_review' AND n.removed_at IS NULL`
		args := []interface{}{}

		if search := searchParam(r); search != "" {
			query += " AND n.name LIKE ?" + likeEscape
			args = append(args, containsPattern(search))
		}

		if sortKey, id, ok := decodeCursor(after); after != "" && ok {
			query += " AND " + keysetCondition("n.created_at", "n.id", true)
			args = append(args, sortKey, sortKey, id)
		}
		query += " ORDER BY n.created_at DESC, n.id DESC LIMIT ?"
		args = append(args, limit+1)

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to query submissions"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		type submission struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Slug string `json:"slug"`
			// What the website would derive as a trust anchor — shown to the
			// reviewing admin as a suggestion, never applied automatically.
			SuggestedVerificationDomain string          `json:"suggested_verification_domain"`
			Description                 string          `json:"description"`
			Website                     string          `json:"website"`
			Links                       json.RawMessage `json:"links"`
			Address                     string          `json:"address"`
			SubmittedBy                 string          `json:"submitted_by"`
			CreatedAt                   string          `json:"created_at"`
			SubmitterName               string          `json:"submitter_username"`
			SubmitterDisplay            string          `json:"submitter_display_name"`
			// Tags the submitter picked, in priority order — shown so the
			// reviewer can see what the community suggested before approving
			// (docs/adr/021). Corrections happen after approval, once the
			// patch exists as a normal node with the usual tag editor.
			Tags []string `json:"tags"`
			// The calendar the suggestion carries, and what one fetch found
			// on it at submission time (docs/adr/2026-09-18-trust-has-a-
			// scope-and-a-suggestion-carries-its-calendar.md, decision 6).
			// The count is a snapshot, never kept current: it is here so the
			// reviewing admin can see whether the address holds anything
			// before deciding to attach it.
			FeedURL           string `json:"feed_url"`
			FeedUpcomingCount int    `json:"feed_upcoming_count"`
			// Whether the suggester says the place is a nonprofit (#448),
			// shown so the reviewer can see what was claimed and correct it
			// at approval.
			Nonprofit bool `json:"nonprofit"`
			// The word the suggester could not find in the tag list, in
			// their own words (docs/adr/2026-12-09-a-suggestion-can-name-a-
			// word-the-list-lacks.md). Empty when they named none. The
			// reviewer creates the tag, picks an existing one, or neither.
			MissingTags string `json:"missing_tags"`
			// The suggester's record, for the reviewer only
			// (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md,
			// decision 8): how many patches the same person added are on
			// the quilt now, and whether they hold the quilt-wide grant.
			// Nothing is granted at a threshold; the admin reading it is the
			// check. Derived on read, never stored.
			SubmitterAddedCount int  `json:"submitter_added_count"`
			SubmitterTrusted    bool `json:"submitter_trusted"`
		}

		var items []submission
		for rows.Next() {
			var s submission
			var linksStr string
			if err := rows.Scan(&s.ID, &s.Name, &s.Slug, &s.Description, &s.Website, &linksStr, &s.Address, &s.SubmittedBy, &s.CreatedAt, &s.SubmitterName, &s.SubmitterDisplay, &s.FeedURL, &s.FeedUpcomingCount, &s.Nonprofit, &s.MissingTags, &s.SubmitterAddedCount, &s.SubmitterTrusted); err != nil {
				continue
			}
			s.Links = json.RawMessage(linksStr)
			s.SuggestedVerificationDomain = deriveVerificationDomain(s.Website)
			s.Tags = nodeTagNames(db, s.ID)
			items = append(items, s)
		}

		hasMore := len(items) > limit
		if hasMore {
			items = items[:limit]
		}
		if items == nil {
			items = []submission{}
		}

		resp := map[string]interface{}{"items": items}
		if hasMore && len(items) > 0 {
			last := items[len(items)-1]
			resp["next_cursor"] = encodeCursor(last.CreatedAt, last.ID)
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			log.Printf("list submissions: writing the answer: %v", err)
		}
	}
}

// ReviewSubmission handles PATCH /api/v1/admin/submissions/{id}.
func ReviewSubmission(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID := r.PathValue("id")

		var req struct {
			Action string `json:"action"` // "approve" or "reject"
			Note   string `json:"note"`
			// Trust anchor for self-service claims, vetted here by the
			// reviewing admin (docs/adr/030). The submitter's website never
			// becomes one on its own.
			VerificationDomain string `json:"verification_domain"`
			// Reviewer's correction of the submitted tags: when present,
			// replaces them wholesale on approval (empty array clears);
			// absent keeps what the submitter picked. Same curated
			// vocabulary as every other tag-writing path (docs/adr/021).
			Tags []string `json:"tags"`
			// The two things the approval carries besides the listing
			// itself (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-
			// carries-its-calendar.md, decisions 3 and 6). Both default to
			// on — nil is yes — because the form offers them checked and the
			// admin unchecks what they don't mean. They are pointers so
			// "unchecked" and "this client doesn't know about the field" stay
			// different answers.
			//
			// Approving a listing is a judgement about the place; letting its
			// suggester keep its calendar unreviewed is a second judgement.
			// The checked line is what the admin reads before clicking, which
			// is what keeps ADR 026's "given explicitly" true.
			GrantTrust *bool `json:"grant_trust"`
			AttachFeed *bool `json:"attach_feed"`
			// Reviewer's correction of the suggester's nonprofit answer
			// (#448), the way Tags above corrects their tags: absent keeps
			// what was submitted.
			Nonprofit *bool `json:"nonprofit"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		// Verify node exists and is pending_review.
		var status, slug, name, suggestedFeed string
		var submittedBy *string
		err := db.QueryRow(
			`SELECT status, slug, name, submitted_by, COALESCE(suggested_feed_url,'')
			 FROM nodes WHERE id = ?`, nodeID,
		).Scan(&status, &slug, &name, &submittedBy, &suggestedFeed)
		if err != nil || status != "pending_review" {
			http.Error(w, `{"error":"submission not found"}`, http.StatusNotFound)
			return
		}

		now := clock.Now()

		switch req.Action {
		case "approve":
			verificationDomain, derr := validateExplicitDomain(req.VerificationDomain)
			if derr != nil {
				writeJSONError(w, http.StatusBadRequest, derr.Error())
				return
			}
			// Validate the tag override before touching the node, so a typo
			// rejects the request instead of half-approving.
			tagIDs, unknownTag := resolveTagIDs(db, req.Tags)
			if unknownTag != "" {
				writeJSONError(w, http.StatusBadRequest, "unknown tag: "+unknownTag)
				return
			}
			// The reviewer's nonprofit correction lands before the approval
			// does, so a failed write leaves the submission pending rather
			// than approved with an answer the reviewer meant to change.
			if req.Nonprofit != nil {
				if _, err := db.Exec(`UPDATE nodes SET nonprofit = ? WHERE id = ?`, *req.Nonprofit, nodeID); err != nil {
					http.Error(w, `{"error":"failed to update node"}`, http.StatusInternalServerError)
					return
				}
			}
			// The review is over either way, so the parked feed goes either
			// way: attached below, or dropped here. Leaving it on the row
			// would make an approved listing look like it still had a
			// pending decision on it.
			if _, err := db.Exec(
				`UPDATE nodes SET status = 'unclaimed', verification_domain = ?, updated_at = ?,
				 suggested_feed_url = '', suggested_feed_count = 0, missing_tags = '' WHERE id = ?`,
				verificationDomain, now, nodeID,
			); err != nil {
				http.Error(w, `{"error":"failed to update node"}`, http.StatusInternalServerError)
				return
			}
			if req.Tags != nil {
				if err := setNodeTags(db, nodeID, tagIDs); err != nil {
					log.Printf("approve submission: setting tags on %s: %v", nodeID, err)
				}
			}
			auth.LogAuditEvent(db, user.ID, "node.submission_approved", "node", nodeID, "", clientIP(r))

			// The per-patch grant (decision 3). Skipped where there is
			// nobody to grant it to, and where the person already holds the
			// quilt-wide grant — a narrower row under a wider one decides
			// nothing and would outlive the wider one's revocation.
			grantTrust := req.GrantTrust == nil || *req.GrantTrust
			granted, quiltWide := false, false
			if submittedBy != nil {
				// The approval is already made, so a failed read cannot fail
				// the request; it fails closed instead and grants nothing.
				if err := db.QueryRow(`SELECT trusted_contributor FROM users WHERE id = ?`, *submittedBy).Scan(&quiltWide); err != nil && !errors.Is(err, sql.ErrNoRows) {
					log.Printf("approve submission: reading the quilt-wide grant: %v", err)
					quiltWide, grantTrust = false, false
				}
			}
			if grantTrust && submittedBy != nil && !quiltWide {
				if _, gerr := db.Exec(
					`INSERT OR IGNORE INTO node_trusted_contributors (user_id, node_id, granted_by, granted_at, source)
					 VALUES (?, ?, ?, ?, 'suggestion')`,
					*submittedBy, nodeID, user.ID, now,
				); gerr == nil {
					granted = true
					// On the person, not on the patch: what changed is what
					// they may do, and Admin → Users is where it is revoked.
					auth.LogAuditEventJSON(db, user.ID, "trust.granted", "user", *submittedBy,
						map[string]any{"scope": "patch", "node_id": nodeID, "source": "suggestion"}, clientIP(r))
				}
			}
			holdsTrust := granted || quiltWide

			// The feed (decision 6). added_by is whoever held standing at
			// this moment: the suggester where the grant reached them, the
			// reviewing admin otherwise.
			attachFeed := (req.AttachFeed == nil || *req.AttachFeed) && suggestedFeed != ""
			attached := false
			if attachFeed {
				addedBy := user.ID
				if holdsTrust && submittedBy != nil {
					addedBy = *submittedBy
				}
				attached = attachSuggestedFeed(db, r, nodeID, suggestedFeed, addedBy)
			}

			notifySubmissionApproved(submittedBy, user.ID, nodeID, slug, name, holdsTrust, attached)
		case "reject":
			if _, err := db.Exec("UPDATE nodes SET archived_from = status, status = 'archived', removed_at = ?, updated_at = ?, missing_tags = '' WHERE id = ?", now, now, nodeID); err != nil {
				http.Error(w, `{"error":"failed to reject submission"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEventJSON(db, user.ID, "node.submission_rejected", "node", nodeID, map[string]any{"note": req.Note}, clientIP(r))

			// The note the review form already collected, said to the person
			// it is about. Until now it only ever reached the audit log
			// (decision 8).
			if submittedBy != nil {
				notify(notifications.Event{
					Type:     notifications.SubmissionRejected,
					ActorID:  user.ID,
					TargetID: *submittedBy,
					EntityID: nodeID,
					Title:    name + " was not added",
					Body:     req.Note,
					Link:     weblink.SubmitPatch(),
				})
			}
		default:
			http.Error(w, `{"error":"action must be 'approve' or 'reject'"}`, http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok"}); err != nil {
			log.Printf("review submission: writing the answer: %v", err)
		}
	}
}
