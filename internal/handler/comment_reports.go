package handler

import (
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// A proposal's comment can be reported and the report goes up a step when
// nobody answers it (docs/adr/2026-12-02-a-report-nobody-answers-goes-up-a-step.md).
// What both queues share about a comment lives here: where it sits, and the
// one way a report takes it down.

// reportedComment is a comment as a report queue sees it.
type reportedComment struct {
	ProposalID string
	Body       string
	NodeSlug   string
}

// loadReportedComment reads a reported comment and the proposal it sits
// under. ok is false when the comment no longer exists.
func loadReportedComment(db *database.DB, commentID string) (c reportedComment, ok bool) {
	err := db.QueryRow(
		`SELECT c.proposal_id, c.body, n.slug FROM proposal_comments c
		 JOIN proposals p ON p.id = c.proposal_id
		 JOIN nodes n ON n.id = p.node_id
		 WHERE c.id = ?`, commentID,
	).Scan(&c.ProposalID, &c.Body, &c.NodeSlug)
	return c, err == nil
}

// removeReportedComment takes a reported comment down exactly as
// DeleteComment does for an admin: one DELETE, whose cascade removes the
// replies under it, and a comment.delete audit line. The line also names the
// report, as the noticeboard's remove does. A comment already gone is not an
// error — whoever deleted it did the work. Reports whether the delete failed.
func removeReportedComment(db *database.DB, r *http.Request, actorID, commentID, reportID string) (failed bool) {
	var proposalID string
	if db.QueryRow("SELECT proposal_id FROM proposal_comments WHERE id = ?", commentID).Scan(&proposalID) != nil {
		return false
	}
	if _, err := db.Exec("DELETE FROM proposal_comments WHERE id = ?", commentID); err != nil {
		return true
	}
	auth.LogAuditEventJSON(db, actorID, "comment.delete", "comment", commentID,
		map[string]any{"proposal_id": proposalID, "report_id": reportID}, clientIP(r))
	return false
}

// escalatedCommentReport is the instance queue's predicate for a row it
// shows although the row has a patch: a comment report that has gone up a
// step. ListReports and the overview's count share it.
const escalatedCommentReport = `(entity_type = 'comment' AND escalated_at IS NOT NULL)`
