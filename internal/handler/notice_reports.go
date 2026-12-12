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
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// The patch's own report queue (docs/adr/081, tool 3): reports about
// notices and replies go to the patch's admins, who are the only people
// besides its members who can read the room. This is the first patch-level
// report queue in the codebase; the instance panel never lists these rows
// (ListReports filters node_id IS NULL), and these handlers never list
// anything else.
//
// Both routes are mounted behind RequireNodeRole(admin), which lets an
// instance admin through; patchAdminOnly below does not. An instance admin
// with no role in the patch cannot read the room (docs/adr/080 drew the
// same line for the contact card), and a queue that quotes the room is the
// room. The queries also scope by node_id so a report id from another
// patch is not found rather than acted on.

// patchAdminOnly resolves the slug and insists the caller holds an active
// admin role in that patch. Writes 404 and returns "" otherwise.
func patchAdminOnly(db *database.DB, w http.ResponseWriter, r *http.Request) string {
	user := middleware.UserFromContext(r.Context())
	nodeID := NodeIDFromSlug(db, r.PathValue("slug"))
	if nodeID == "" || user == nil || !userHasNodeRole(db, user.ID, nodeID, "admin") {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return ""
	}
	return nodeID
}

// The queue quotes the reported notice or reply in full, whoever wrote it and
// whoever the admin has blocked: an admin's duty reads everything, and the
// queue is the job (docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md,
// decision 9). Nothing in ListPatchReports consults blocked_people.

// patchReport is a queue row, with the reported thing quoted so the admin
// can judge it without leaving the queue.
type patchReport struct {
	model.ContentReport
	ReporterName string `json:"reporter_name"`
	// Target is what was reported: a notice's title, or a reply's or a
	// proposal comment's body.
	Target string `json:"target"`
	// NoticeID is the notice the report is about, or the notice the
	// reported reply sits under — the page the admin opens to see it.
	NoticeID string `json:"notice_id"`
	// ProposalID is the proposal a reported comment sits under — the page
	// the admin opens to read it in place. Empty for a notice or a reply.
	ProposalID string `json:"proposal_id,omitempty"`
	// Gone is set when the reported thing no longer exists: its author took
	// it down, or another admin did, before this report was reviewed.
	Gone bool `json:"gone"`
	// AboutYou is set on a report about the viewing admin's own comment.
	// The reporter is withheld from them, and the actions refuse them:
	// another admin answers it, or the instance's admins a day later.
	AboutYou bool `json:"about_you,omitempty"`
}

// ListPatchReports handles GET /api/v1/nodes/{slug}/reports.
func ListPatchReports(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodeID := patchAdminOnly(db, w, r)
		if nodeID == "" {
			return
		}
		after, limit := parsePaginationParams(r)
		status := r.URL.Query().Get("status")
		if status == "" {
			status = "pending"
		}

		query := `SELECT id, reporter_id, entity_type, entity_id, reason, details, status, reviewed_by, resolution_note, created_at, updated_at
			FROM content_reports WHERE node_id = ? AND status = ?`
		args := []interface{}{nodeID, status}
		if after != "" {
			query += " AND id > ?"
			args = append(args, after)
		}
		query += " ORDER BY id ASC LIMIT ?"
		args = append(args, limit+1)

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to list reports"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		items := []patchReport{}
		for rows.Next() {
			var rpt patchReport
			if err := rows.Scan(&rpt.ID, &rpt.ReporterID, &rpt.EntityType, &rpt.EntityID, &rpt.Reason, &rpt.Details,
				&rpt.Status, &rpt.ReviewedBy, &rpt.ResolutionNote, &rpt.CreatedAt, &rpt.UpdatedAt); err != nil {
				continue
			}
			rpt.ReporterName = nameInPatch(db, rpt.ReporterID, nodeID)
			switch rpt.EntityType {
			case "notice":
				rpt.NoticeID = rpt.EntityID
				if db.QueryRow("SELECT title FROM notices WHERE id = ?", rpt.EntityID).Scan(&rpt.Target) != nil {
					rpt.Gone = true
				}
			case "reply":
				if db.QueryRow("SELECT notice_id, body FROM notice_replies WHERE id = ?", rpt.EntityID).Scan(&rpt.NoticeID, &rpt.Target) != nil {
					rpt.Gone = true
				}
				rpt.Target = quoteWithMentions(db, replyMentions(rpt.EntityID), rpt.Target)
			case "comment":
				if c, ok := loadReportedComment(db, rpt.EntityID); ok {
					rpt.Target, rpt.ProposalID = c.Body, c.ProposalID
					if viewer := middleware.UserFromContext(r.Context()); viewer != nil && c.AuthorID == viewer.ID {
						rpt.AboutYou = true
						rpt.ReporterID, rpt.ReporterName = "", ""
					}
				} else {
					rpt.Gone = true
				}
			}
			items = append(items, rpt)
		}

		var next string
		if len(items) > limit {
			next = items[limit-1].ID
			items = items[:limit]
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"items": items, "next_cursor": next})
	}
}

// UpdatePatchReport handles PATCH /api/v1/nodes/{slug}/reports/{id}. Four
// actions, and they are the moderation kit (docs/adr/081, decision 2):
// `dismiss` leaves the thing up; `remove` takes it down (hard delete,
// audited); `close_replies` switches replies off on the notice — the
// report's own, or the one the reported reply sits under; `label` marks a
// notice as made with AI, the first remedy for unlabelled AI content
// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). Anything else is
// a forum tool and is refused.
func UpdatePatchReport(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID := patchAdminOnly(db, w, r)
		reportID := r.PathValue("id")
		if nodeID == "" {
			return
		}

		var req struct {
			Action         string `json:"action"`
			ResolutionNote string `json:"resolution_note"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		var rpt model.ContentReport
		err := db.QueryRow(
			"SELECT id, reporter_id, entity_type, entity_id, status FROM content_reports WHERE id = ? AND node_id = ?",
			reportID, nodeID,
		).Scan(&rpt.ID, &rpt.ReporterID, &rpt.EntityType, &rpt.EntityID, &rpt.Status)
		if err != nil {
			http.Error(w, `{"error":"report not found"}`, http.StatusNotFound)
			return
		}
		if rpt.Status != "pending" {
			http.Error(w, `{"error":"this report has already been reviewed"}`, http.StatusBadRequest)
			return
		}

		// A comment has two tools, the two the instance's queue has for it
		// (docs/adr/2026-12-02-a-report-nobody-answers-goes-up-a-step.md):
		// it is not a notice to close replies on, and carries no AI answer.
		if rpt.EntityType == "comment" && req.Action != "dismiss" && req.Action != "remove" {
			http.Error(w, `{"error":"action must be dismiss or remove for a comment"}`, http.StatusBadRequest)
			return
		}
		if reportIsAboutViewer(db, rpt.EntityType, rpt.EntityID, user.ID) {
			http.Error(w, `{"error":"this report is about your own comment, so another admin answers it"}`, http.StatusForbidden)
			return
		}
		switch req.Action {
		case "dismiss", "remove", "close_replies", "label":
		default:
			http.Error(w, `{"error":"action must be dismiss, remove, close_replies, or label"}`, http.StatusBadRequest)
			return
		}
		if req.Action == "label" && rpt.EntityType != "notice" {
			// A reply carries no answer to correct: replies are covered by
			// the written policy and asked nothing.
			http.Error(w, `{"error":"only a notice can be labelled"}`, http.StatusBadRequest)
			return
		}

		newStatus := "resolved"
		if req.Action == "dismiss" {
			newStatus = "dismissed"
		}

		// Claim the report before acting on it. A comment report can be in
		// two queues at once once it has gone up a step, and "whoever acts
		// first settles it" has to be one write that only one of them wins,
		// not a read of the status followed by a write either can make.
		claim, err := db.Exec(
			`UPDATE content_reports SET status = ?, resolution_note = ?, reviewed_by = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			 WHERE id = ? AND status = 'pending'`,
			newStatus, req.ResolutionNote, user.ID, reportID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to update report"}`, http.StatusInternalServerError)
			return
		}
		if n, _ := claim.RowsAffected(); n == 0 {
			http.Error(w, `{"error":"this report has already been reviewed"}`, http.StatusBadRequest)
			return
		}
		// An action that fails after the claim hands the report back, so it
		// can still be answered here or, for a comment, go up a step.
		reopen := func() {
			if _, err := db.Exec(`UPDATE content_reports SET status = 'pending', reviewed_by = NULL, resolution_note = '' WHERE id = ?`, reportID); err != nil {
				log.Printf("report %s: reopen after a failed action: %v", reportID, err)
			}
		}

		switch req.Action {
		case "remove":
			switch rpt.EntityType {
			case "notice":
				if _, err := db.Exec("DELETE FROM notices WHERE id = ? AND node_id = ?", rpt.EntityID, nodeID); err != nil {
					reopen()
					http.Error(w, `{"error":"failed to update report"}`, http.StatusInternalServerError)
					return
				}
				auth.LogAuditEventJSON(db, user.ID, "notice.delete", "notice", rpt.EntityID,
					map[string]any{"node_id": nodeID, "report_id": reportID}, clientIP(r))
			case "reply":
				if _, err := db.Exec("DELETE FROM notice_replies WHERE id = ? AND notice_id IN (SELECT id FROM notices WHERE node_id = ?)", rpt.EntityID, nodeID); err != nil {
					reopen()
					http.Error(w, `{"error":"failed to update report"}`, http.StatusInternalServerError)
					return
				}
				auth.LogAuditEventJSON(db, user.ID, "notice.reply_delete", "notice_reply", rpt.EntityID,
					map[string]any{"node_id": nodeID, "report_id": reportID}, clientIP(r))
			case "comment":
				if removeReportedComment(db, r, user, rpt.EntityID, reportID) {
					reopen()
					http.Error(w, `{"error":"failed to remove comment"}`, http.StatusInternalServerError)
					return
				}
			}
		case "close_replies":
			noticeID := rpt.EntityID
			haveNotice := true
			if rpt.EntityType == "reply" {
				if err := db.QueryRow("SELECT notice_id FROM notice_replies WHERE id = ?", rpt.EntityID).Scan(&noticeID); err != nil {
					if errors.Is(err, sql.ErrNoRows) {
						haveNotice = false
					} else {
						reopen()
						http.Error(w, `{"error":"failed to update report"}`, http.StatusInternalServerError)
						return
					}
				}
			}
			if haveNotice {
				if _, err := db.Exec("UPDATE notices SET replies_open = 0 WHERE id = ? AND node_id = ?", noticeID, nodeID); err != nil {
					reopen()
					http.Error(w, `{"error":"failed to update report"}`, http.StatusInternalServerError)
					return
				}
				auth.LogAuditEventJSON(db, user.ID, "notice.replies", "notice", noticeID,
					map[string]any{"node_id": nodeID, "replies_open": false, "report_id": reportID}, clientIP(r))
			}
		case "label":
			if _, err := db.Exec("UPDATE notices SET ai_use = 'generated', updated_at = ? WHERE id = ? AND node_id = ?", clock.Now(), rpt.EntityID, nodeID); err != nil {
				reopen()
				http.Error(w, `{"error":"failed to label notice"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEventJSON(db, user.ID, "notice.ai_label", "notice", rpt.EntityID,
				map[string]any{"node_id": nodeID, "report_id": reportID}, clientIP(r))
		}

		// The reporter hears the same thing they would from the instance
		// panel: reviewed, and no more. What was decided is the room's.
		CreateNotification(db, rpt.ReporterID, "report.resolved", "Report reviewed",
			"Your report was reviewed by the patch's admins.", "")
		auth.LogAuditEventJSON(db, user.ID, "report.resolve", "report", reportID,
			map[string]any{"action": req.Action, "node_id": nodeID}, clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": newStatus})
	}
}
