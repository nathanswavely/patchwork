package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// CreateReport handles POST /api/v1/reports.
func CreateReport(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		var req struct {
			EntityType string `json:"entity_type"`
			EntityID   string `json:"entity_id"`
			Reason     string `json:"reason"`
			Details    string `json:"details"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.EntityType == "" || req.EntityID == "" || req.Reason == "" {
			http.Error(w, `{"error":"entity_type, entity_id, and reason are required"}`, http.StatusBadRequest)
			return
		}

		// Validate entity_type.
		switch req.EntityType {
		case "node", "event", "user", "notice", "reply", "proposal", "comment":
		default:
			http.Error(w, `{"error":"entity_type must be node, event, user, notice, reply, proposal, or comment"}`, http.StatusBadRequest)
			return
		}

		// Validate the target exists. A notice or a reply also resolves to
		// its patch: the report goes to that patch's admins, not the
		// instance's, who cannot read the room (docs/adr/081) — and only
		// someone in the room can have seen the thing they are reporting.
		var exists int
		var roomNodeID string
		// A comment is routed to its proposal's patch, like a notice, but is
		// not a room's: it is readable by whoever may read the proposal.
		var commentNodeID string
		switch req.EntityType {
		case "node":
			if err := db.QueryRow("SELECT COUNT(*) FROM nodes WHERE id = ?", req.EntityID).Scan(&exists); err != nil {
				log.Printf("reports: check node %s: %v", req.EntityID, err)
			}
		case "event":
			if err := db.QueryRow("SELECT COUNT(*) FROM events WHERE id = ?", req.EntityID).Scan(&exists); err != nil {
				log.Printf("reports: check event %s: %v", req.EntityID, err)
			}
		case "user":
			if err := db.QueryRow("SELECT COUNT(*) FROM users WHERE id = ?", req.EntityID).Scan(&exists); err != nil {
				log.Printf("reports: check user %s: %v", req.EntityID, err)
			}
		case "notice":
			if err := db.QueryRow("SELECT node_id FROM notices WHERE id = ?", req.EntityID).Scan(&roomNodeID); err != nil && !errors.Is(err, sql.ErrNoRows) {
				log.Printf("reports: check notice %s: %v", req.EntityID, err)
			}
		case "reply":
			if err := db.QueryRow("SELECT n.node_id FROM notice_replies r JOIN notices n ON n.id = r.notice_id WHERE r.id = ?", req.EntityID).Scan(&roomNodeID); err != nil && !errors.Is(err, sql.ErrNoRows) {
				log.Printf("reports: check reply %s: %v", req.EntityID, err)
			}
		case "proposal":
			// A proposal is reportable for what its text claims about AI
			// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md), by
			// anyone who can read it: the instance queue handles it, as it
			// does the patch it belongs to. A closed governance record is a
			// 404 here exactly as it is on the proposal itself.
			var proposalNodeID string
			if db.QueryRow("SELECT node_id FROM proposals WHERE id = ?", req.EntityID).Scan(&proposalNodeID) == nil &&
				canReadProposal(db, r, proposalNodeID, req.EntityID) {
				exists = 1
			}
		case "comment":
			// A proposal's comment is public wherever the proposal is
			// (docs/adr/2026-12-02-a-report-nobody-answers-goes-up-a-step.md,
			// decision 1): the check is the proposal's own, not membership.
			var nodeID string
			if db.QueryRow("SELECT p.node_id FROM proposal_comments c JOIN proposals p ON p.id = c.proposal_id WHERE c.id = ?", req.EntityID).Scan(&nodeID) == nil &&
				canReadGovernanceRecord(db, r, nodeID) {
				exists = 1
				commentNodeID = nodeID
			}
		}
		if roomNodeID != "" && inRoom(db, user, roomNodeID) {
			exists = 1
		}
		if exists == 0 {
			http.Error(w, `{"error":"target entity not found"}`, http.StatusNotFound)
			return
		}

		// One open report per person per thing (decision 8). Reporting it
		// again while the first is waiting is the same report: answered with
		// it, and ringing nobody's bell a second time. Checked before the
		// limiter so a repeat click costs nothing.
		var openID string
		if err := db.QueryRow(`SELECT id FROM content_reports
		                       WHERE reporter_id = ? AND entity_type = ? AND entity_id = ? AND status = 'pending'`,
			user.ID, req.EntityType, req.EntityID).Scan(&openID); err == nil {
			writeJSONStatus(w, http.StatusOK, map[string]interface{}{"id": openID, "status": "ok"})
			return
		}
		if !middleware.ReportRateLimit(r) {
			w.Header().Set("Retry-After", "360")
			writeJSONError(w, http.StatusTooManyRequests, "you have sent several reports just now. Try again in a few minutes")
			return
		}

		id := auth.NewUUIDv7()
		var nodeIDArg interface{}
		if roomNodeID != "" {
			nodeIDArg = roomNodeID
		} else if commentNodeID != "" {
			nodeIDArg = commentNodeID
		}
		_, err := db.Exec(
			`INSERT INTO content_reports (id, reporter_id, entity_type, entity_id, reason, details, node_id) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id, user.ID, req.EntityType, req.EntityID, req.Reason, req.Details, nodeIDArg,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to create report"}`, http.StatusInternalServerError)
			return
		}

		auth.LogAuditEventJSON(db, user.ID, "report.create", "report", id, map[string]any{"entity_type": req.EntityType, "entity_id": req.EntityID}, clientIP(r))

		if roomNodeID != "" {
			var slug, name string
			if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", roomNodeID).Scan(&slug, &name); err != nil {
				log.Printf("reports: lookup room node %s: %v", roomNodeID, err)
			}
			notify(notifications.Event{
				Type:     notifications.NoticeReported,
				NodeID:   roomNodeID,
				NodeSlug: slug,
				NodeName: name,
				ActorID:  user.ID,
				EntityID: req.EntityID,
				Title:    "A " + req.EntityType + " on the noticeboard was reported",
				Body:     reportReasonText(req.Reason),
				Link:     weblink.PatchNoticeboardReports(slug),
			})
		}

		if commentNodeID != "" {
			var slug, name string
			if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", commentNodeID).Scan(&slug, &name); err != nil {
				log.Printf("reports: patch %s of a reported comment: %v", commentNodeID, err)
			}
			notify(notifications.Event{
				Type:     notifications.CommentReported,
				NodeID:   commentNodeID,
				NodeSlug: slug,
				NodeName: name,
				ActorID:  user.ID,
				EntityID: req.EntityID,
				Title:    "A comment under a proposal was reported",
				Body:     reportReasonText(req.Reason),
				Link:     weblink.PatchNoticeboardReports(slug),
			})
		}

		// A report with no room reaches the instance queue, and the
		// stewards' bell rings for it as a room's rings for its admins
		// (docs/adr/2026-12-02-a-report-nobody-answers-goes-up-a-step.md,
		// decision 5). It names no reporter.
		if roomNodeID == "" && commentNodeID == "" {
			notify(notifications.Event{
				Type:     notifications.AdminReport,
				ActorID:  user.ID,
				EntityID: id,
				Title:    "Something was reported",
				Body:     reportReasonText(req.Reason),
				Link:     weblink.AdminReports(),
			})
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		encodeJSON(w, map[string]string{"id": id, "status": "ok"})
	}
}

// reportWithPreview is a report enriched with reporter and target preview info.
type reportWithPreview struct {
	model.ContentReport
	ReporterName string `json:"reporter_name"`
	TargetName   string `json:"target_name"`
	// TargetLink is where the reported thing lives in the SPA, so the admin
	// can look at it before deciding. Empty when there is nowhere to point:
	// the target is gone, or it is a deleted account.
	TargetLink string `json:"target_link,omitempty"`
	// EscalatedAt is set on a comment report that went up from its patch's
	// queue after a day unanswered; it is how such a row is in this list at
	// all.
	EscalatedAt *string `json:"escalated_at,omitempty"`
}

// ListReports handles GET /api/v1/admin/reports.
func ListReports(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		after, limit := parsePaginationParams(r)
		status := r.URL.Query().Get("status")

		query := `SELECT id, reporter_id, entity_type, entity_id, reason, details, status, reviewed_by, resolution_note, created_at, updated_at, escalated_at FROM content_reports`
		// A report routed to a patch's admins is theirs, not the instance's
		// (docs/adr/081): the instance panel cannot read the room it is about.
		// The one exception is a comment report that has waited a day
		// (docs/adr/2026-12-02-a-report-nobody-answers-goes-up-a-step.md).
		conditions := []string{"(node_id IS NULL OR " + escalatedCommentReport + ")"}
		var args []interface{}

		if status != "" {
			conditions = append(conditions, "status = ?")
			args = append(args, status)
		}
		if search := searchParam(r); search != "" {
			conditions = append(conditions, "(reason LIKE ?"+likeEscape+" OR details LIKE ?"+likeEscape+")")
			p := containsPattern(search)
			args = append(args, p, p)
		}
		if after != "" {
			conditions = append(conditions, "id > ?")
			args = append(args, after)
		}

		if len(conditions) > 0 {
			query += " WHERE " + strings.Join(conditions, " AND ")
		}
		query += " ORDER BY id ASC LIMIT ?"
		args = append(args, limit+1)

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to list reports"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		var reports []reportWithPreview
		for rows.Next() {
			var rpt reportWithPreview
			if err := rows.Scan(&rpt.ID, &rpt.ReporterID, &rpt.EntityType, &rpt.EntityID, &rpt.Reason, &rpt.Details, &rpt.Status, &rpt.ReviewedBy, &rpt.ResolutionNote, &rpt.CreatedAt, &rpt.UpdatedAt, &rpt.EscalatedAt); err != nil {
				continue
			}

			// Look up reporter name.
			// A reporter who cannot be read leaves the name empty, as it
			// always has; the report itself still lists.
			var reporterName string
			if db.QueryRow("SELECT "+displayNameExpr("u")+" FROM users u WHERE u.id = ?", rpt.ReporterID).Scan(&reporterName) != nil {
				reporterName = ""
			}
			rpt.ReporterName = reporterName

			// Look up target preview name.
			switch rpt.EntityType {
			case "node":
				var slug string
				if db.QueryRow("SELECT name, slug FROM nodes WHERE id = ?", rpt.EntityID).Scan(&rpt.TargetName, &slug) == nil {
					rpt.TargetLink = weblink.Patch(slug)
				}
			case "event":
				if db.QueryRow("SELECT title FROM events WHERE id = ?", rpt.EntityID).Scan(&rpt.TargetName) == nil {
					rpt.TargetLink = weblink.Event(rpt.EntityID)
				}
			case "user":
				// A tombstone keeps its row, so it is found; its name is the
				// neutral label and its username blank, which leaves no link.
				var username string
				if db.QueryRow("SELECT "+displayNameExpr("u")+", "+usernameExpr("u")+" FROM users u WHERE u.id = ?", rpt.EntityID).Scan(&rpt.TargetName, &username) == nil && username != "" {
					rpt.TargetLink = weblink.User(username)
				}
			case "notice":
				if err := db.QueryRow("SELECT title FROM notices WHERE id = ?", rpt.EntityID).Scan(&rpt.TargetName); err != nil && !errors.Is(err, sql.ErrNoRows) {
					log.Printf("reports: lookup notice %s title: %v", rpt.EntityID, err)
				}
			case "reply":
				if err := db.QueryRow("SELECT body FROM notice_replies WHERE id = ?", rpt.EntityID).Scan(&rpt.TargetName); err != nil && !errors.Is(err, sql.ErrNoRows) {
					log.Printf("reports: lookup reply %s body: %v", rpt.EntityID, err)
				}
				rpt.TargetName = quoteWithMentions(db, replyMentions(rpt.EntityID), rpt.TargetName)
				rpt.TargetName = excerpt(rpt.TargetName, 120)
			case "comment":
				if c, ok := loadReportedComment(db, rpt.EntityID); ok {
					rpt.TargetName = excerpt(c.Body, 120)
					rpt.TargetLink = weblink.Proposal(c.NodeSlug, c.ProposalID)
					// Nobody is shown who reported their own comment (decision 7).
					if viewer := middleware.UserFromContext(r.Context()); viewer != nil && c.AuthorID == viewer.ID {
						rpt.ReporterID, rpt.ReporterName = "", ""
					}
				}
			case "proposal":
				var slug string
				if db.QueryRow("SELECT p.title, n.slug FROM proposals p JOIN nodes n ON n.id = p.node_id WHERE p.id = ?", rpt.EntityID).Scan(&rpt.TargetName, &slug) == nil {
					rpt.TargetLink = weblink.Proposal(slug, rpt.EntityID)
				}
			}

			reports = append(reports, rpt)
		}

		var nextCursor string
		if len(reports) > limit {
			nextCursor = reports[limit-1].ID
			reports = reports[:limit]
		}
		if reports == nil {
			reports = []reportWithPreview{}
		}

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]interface{}{
			"items":       reports,
			"next_cursor": nextCursor,
		})
	}
}

// reportedParty resolves the person a report is about, and names the thing of
// theirs that was reported. A report names content; moderation lands on the
// account behind it — the patch's owner, the event's creator, or, for a report
// about an account, that account.
//
// suspend_user resolved this inline first. The warning uses it too, and the
// two must agree: a warning that reaches somebody a suspension would not is a
// warning delivered to the wrong person.
//
// `what` and `link` describe only the reported party's own content, so they
// are safe to put in front of them. Nothing the reporter wrote — the reason,
// the details, the admin's resolution note — belongs in a message to the
// person reported: those are written for moderators, and can name the
// reporter.
func reportedParty(db *database.DB, rpt model.ContentReport) (userID, what, link string, err error) {
	switch rpt.EntityType {
	case "user":
		return rpt.EntityID, "your account", "/settings", nil
	case "node":
		var owner, name, slug string
		if qerr := db.QueryRow("SELECT owner_id, name, slug FROM nodes WHERE id = ?", rpt.EntityID).
			Scan(&owner, &name, &slug); qerr != nil {
			if errors.Is(qerr, sql.ErrNoRows) {
				return "", "", "", nil
			}
			return "", "", "", qerr
		}
		if owner == "" {
			return "", "", "", nil
		}
		return owner, fmt.Sprintf("your patch %q", name), weblink.Patch(slug), nil
	case "event":
		var creator, title string
		if qerr := db.QueryRow("SELECT created_by, title FROM events WHERE id = ?", rpt.EntityID).
			Scan(&creator, &title); qerr != nil {
			if errors.Is(qerr, sql.ErrNoRows) {
				return "", "", "", nil
			}
			return "", "", "", qerr
		}
		if creator == "" {
			return "", "", "", nil
		}
		return creator, fmt.Sprintf("your event %q", title), weblink.Event(rpt.EntityID), nil
	}
	return "", "", "", nil
}

// The content_reports.status CHECK from migrations/001. A value added there
// must be added here.
var reportStatuses = []string{"pending", "reviewed", "resolved", "dismissed"}

// Every action this queue accepts. Two of them — dismiss and warn — carry no
// side effect beyond the status the caller sends with them, so they have no
// case in the switch below and are easy to mistake for typos. They are not:
// the admin panel's action menu offers both, and dismiss is its default. A
// value dropped from this list is an admin button that stops working.
var reportActions = []string{
	"dismiss", "warn", "remove_content", "reset_appearance", "suspend_user", "remove_image",
	"label", "label_image",
}

// UpdateReport handles PATCH /api/v1/admin/reports/{id}.
func UpdateReport(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		reportID := r.PathValue("id")

		var req struct {
			Status         *string `json:"status"`
			ResolutionNote *string `json:"resolution_note"`
			Action         *string `json:"action"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		// Load the report to get entity info for action execution.
		// Scoped to the instance queue (node_id IS NULL) plus escalated comment
		// reports, matching ListReports — patch-scoped noticeboard reports stay
		// inside their patch's queue (docs/adr/081).
		var rpt model.ContentReport
		err := db.QueryRow(
			`SELECT id, reporter_id, entity_type, entity_id, status FROM content_reports WHERE id = ? AND (node_id IS NULL OR `+escalatedCommentReport+`)`, reportID,
		).Scan(&rpt.ID, &rpt.ReporterID, &rpt.EntityType, &rpt.EntityID, &rpt.Status)
		if err != nil {
			http.Error(w, `{"error":"report not found"}`, http.StatusNotFound)
			return
		}

		// A comment report is the patch's first and the stewards' once it has
		// gone up a step. The stewards' tools for it are the two the patch
		// has, and whoever answers first settles it
		// (docs/adr/2026-12-02-a-report-nobody-answers-goes-up-a-step.md).
		if rpt.EntityType == "comment" {
			var escalated bool
			if err := db.QueryRow("SELECT escalated_at IS NOT NULL FROM content_reports WHERE id = ?", reportID).Scan(&escalated); err != nil || !escalated {
				// Not the instance's yet: the patch's admins have it.
				http.Error(w, `{"error":"report not found"}`, http.StatusNotFound)
				return
			}
			if rpt.Status != "pending" {
				http.Error(w, `{"error":"this report has already been reviewed"}`, http.StatusBadRequest)
				return
			}
			if req.Action == nil || (*req.Action != "dismiss" && *req.Action != "remove_content") {
				writeJSONError(w, http.StatusBadRequest, "action must be dismiss or remove_content for a comment")
				return
			}
			if reportIsAboutViewer(db, rpt.EntityType, rpt.EntityID, user.ID) {
				http.Error(w, `{"error":"this report is about your own comment, so another admin answers it"}`, http.StatusForbidden)
				return
			}
			// The action decides the status, as it does in the patch's queue,
			// so a request that sends only an action cannot leave the report
			// pending and still escalated.
			status := "resolved"
			if *req.Action == "dismiss" {
				status = "dismissed"
			}
			req.Status = &status
		}

		// status is CHECK-constrained, so an unrecognized value is refused
		// here rather than by the database — the constraint would reject it
		// too, but as a 500 the caller cannot act on. The patch-side queue
		// (notice_reports.go) never had this hole: it maps an action to a
		// status itself and never takes one from the request.
		if req.Status != nil && !oneOf(*req.Status, reportStatuses) {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("status must be one of %s",
				strings.Join(reportStatuses, ", ")))
			return
		}

		// An unrecognized action used to fall through the switch below in
		// silence: the report was marked resolved, the moderation the admin
		// asked for never happened, and the response said it had. Refused
		// here rather than in the switch because the status is written first,
		// and a refusal after that write would leave the half of the request
		// that did land in place.
		if req.Action != nil && !oneOf(*req.Action, reportActions) {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("action must be one of %s",
				strings.Join(reportActions, ", ")))
			return
		}

		var setClauses []string
		var args []interface{}

		if req.Status != nil {
			setClauses = append(setClauses, "status = ?")
			args = append(args, *req.Status)
		}
		if req.ResolutionNote != nil {
			setClauses = append(setClauses, "resolution_note = ?")
			args = append(args, *req.ResolutionNote)
		}
		setClauses = append(setClauses, "reviewed_by = ?")
		args = append(args, user.ID)
		setClauses = append(setClauses, "updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')")

		args = append(args, reportID)
		// A comment report can be answered from the patch's queue too, so its
		// write here is a claim only one of the two can win: whoever acts
		// first settles it, and the other is told it already was.
		where := "id = ? AND (node_id IS NULL OR " + escalatedCommentReport + ")"
		if rpt.EntityType == "comment" {
			where += " AND status = 'pending'"
		}
		res, err := db.Exec(
			fmt.Sprintf("UPDATE content_reports SET %s WHERE %s", strings.Join(setClauses, ", "), where),
			args...,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to update report"}`, http.StatusInternalServerError)
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			http.Error(w, `{"error":"this report has already been reviewed"}`, http.StatusBadRequest)
			return
		}

		// Helper to revert the report back to pending if a moderation action
		// fails after the claim, so failed actions never leave a resolved
		// report or write false audit logs.
		reopenReport := func() {
			if _, rerr := db.Exec(`UPDATE content_reports SET status = 'pending', reviewed_by = NULL WHERE id = ?`, reportID); rerr != nil {
				log.Printf("report %s: reopen after a failed action: %v", reportID, rerr)
			}
		}

		// Execute action if provided.
		if req.Action != nil {
			switch *req.Action {
			case "dismiss":
				// Nothing to carry out: dismissing is a decision about the
				// report rather than an action on what was reported, and the
				// status the caller sent alongside records it.

			case "warn":
				warnedID, what, link, perr := reportedParty(db, rpt)
				if perr != nil {
					reopenReport()
					http.Error(w, `{"error":"failed to update report"}`, http.StatusInternalServerError)
					return
				}
				if warnedID != "" {
					CreateNotification(db, warnedID, "account.warned",
						"A moderator reviewed a report about "+what,
						"An instance admin reviewed a report about "+what+" and issued a warning. "+
							"Nothing was changed or removed.", link)
					auth.LogAuditEventJSON(db, user.ID, "admin.user_warn", "user", warnedID,
						map[string]any{"report_id": reportID, "entity_type": rpt.EntityType}, clientIP(r))
				}

			case "suspend_user":
				// The account behind the reported content: for a user report
				// the user, otherwise the patch's owner or the event's creator.
				targetUserID, _, _, perr := reportedParty(db, rpt)
				if perr != nil {
					reopenReport()
					http.Error(w, `{"error":"failed to update report"}`, http.StatusInternalServerError)
					return
				}
				if targetUserID != "" {
					if _, err := db.Exec(
						`UPDATE users SET suspended_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
						targetUserID,
					); err != nil {
						reopenReport()
						http.Error(w, `{"error":"failed to update report"}`, http.StatusInternalServerError)
						return
					}
					// Revoke live sessions so the suspension takes effect now.
					if err := auth.DestroyUserSessions(db, targetUserID); err != nil {
						log.Printf("reports: revoke sessions for suspended user %s: %v", targetUserID, err)
					}
					CreateNotification(db, targetUserID, "account.suspended", "Account Suspended",
						"Your account has been suspended due to a policy violation.", "/settings")
					auth.LogAuditEvent(db, user.ID, "admin.user_update", "user", targetUserID, `{"action":"suspend"}`, clientIP(r))
				}

			case "remove_content":
				switch rpt.EntityType {
				case "comment":
					if removeReportedComment(db, r, user, rpt.EntityID, reportID) {
						reopenReport()
						http.Error(w, `{"error":"the comment could not be removed"}`, http.StatusInternalServerError)
						return
					}
				case "node":
					if _, err := db.Exec(
						`UPDATE nodes SET removed_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
						rpt.EntityID,
					); err != nil {
						reopenReport()
						http.Error(w, `{"error":"failed to update report"}`, http.StatusInternalServerError)
						return
					}
				case "event":
					if _, err := db.Exec(
						`UPDATE events SET removed_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
						rpt.EntityID,
					); err != nil {
						reopenReport()
						http.Error(w, `{"error":"failed to update report"}`, http.StatusInternalServerError)
						return
					}
				}

			case "reset_appearance":
				// The proportionate response to an offensive tile (docs/adr/029):
				// null the appearance so the quilt decides again. Touches only the
				// patch's face on the shared quilt — never its content.
				if rpt.EntityType == "node" {
					if _, err := db.Exec(
						`UPDATE nodes SET appearance = NULL, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
						rpt.EntityID,
					); err != nil {
						reopenReport()
						http.Error(w, `{"error":"failed to update report"}`, http.StatusInternalServerError)
						return
					}
					auth.LogAuditEvent(db, user.ID, "admin.node_update", "node", rpt.EntityID, `{"action":"reset_appearance"}`, clientIP(r))
				}

			case "label", "label_image":
				column := "ai_use"
				if *req.Action == "label_image" {
					column = "image_ai"
				}
				if table, ok := labelTable(rpt.EntityType, column); ok {
					if _, err := db.Exec(`UPDATE `+table+` SET `+column+` = 'generated', updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, rpt.EntityID); err != nil {
						http.Error(w, `{"error":"the report was marked, but the label could not be applied"}`, http.StatusInternalServerError)
						return
					}
					auth.LogAuditEventJSON(db, user.ID, "admin.ai_label", rpt.EntityType, rpt.EntityID,
						map[string]any{"report_id": reportID, "field": column}, clientIP(r))
				}

			case "remove_image":
				switch rpt.EntityType {
				case "node":
					if _, err := db.Exec(`UPDATE nodes SET image_url = '', image_alt = '', updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, rpt.EntityID); err != nil {
						reopenReport()
						http.Error(w, `{"error":"failed to update report"}`, http.StatusInternalServerError)
						return
					}
					auth.LogAuditEvent(db, user.ID, "admin.node_update", "node", rpt.EntityID, `{"action":"remove_image"}`, clientIP(r))
				case "event":
					if _, err := db.Exec(`UPDATE events SET image_url = '', image_alt = '', updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, rpt.EntityID); err != nil {
						reopenReport()
						http.Error(w, `{"error":"failed to update report"}`, http.StatusInternalServerError)
						return
					}
					auth.LogAuditEvent(db, user.ID, "admin.event_update", "event", rpt.EntityID, `{"action":"remove_image"}`, clientIP(r))
				}
			}
		}

		// Notify the reporter that their report was reviewed.
		CreateNotification(db, rpt.ReporterID, "report.resolved", "Report Reviewed",
			"Your report has been reviewed by an admin.", "")

		auth.LogAuditEvent(db, user.ID, "report.resolve", "report", reportID, "{}", clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]string{"status": "ok"})
	}
}
