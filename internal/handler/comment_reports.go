package handler

import (
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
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
	AuthorID   string
}

// loadReportedComment reads a reported comment and the proposal it sits
// under. ok is false when the comment no longer exists.
func loadReportedComment(db *database.DB, commentID string) (c reportedComment, ok bool) {
	err := db.QueryRow(
		`SELECT c.proposal_id, c.body, n.slug, c.author_id FROM proposal_comments c
		 JOIN proposals p ON p.id = c.proposal_id
		 JOIN nodes n ON n.id = p.node_id
		 WHERE c.id = ?`, commentID,
	).Scan(&c.ProposalID, &c.Body, &c.NodeSlug, &c.AuthorID)
	c.Body = quoteWithMentions(db, commentMentions(commentID), c.Body)
	return c, err == nil
}

// A report about an admin's own comment is not that admin's to answer
// (docs/adr/2026-12-02-a-report-nobody-answers-goes-up-a-step.md, decision 7).
// They could dismiss it, and a dismissed report never goes up a step, so the
// one person the report is about would be the one who ended it; and the queue
// would show them who reported them, who may be somebody outside the room.
// Another admin answers it, or, if nobody does within a day, the instance's
// admins: the step up is exactly what a patch with one admin needs here.
func reportIsAboutViewer(db *database.DB, entityType, entityID, viewerID string) bool {
	if entityType != "comment" || viewerID == "" {
		return false
	}
	c, ok := loadReportedComment(db, entityID)
	return ok && c.AuthorID == viewerID
}

// removeReportedComment takes a reported comment down exactly as
// DeleteComment does for an admin: one DELETE, whose cascade removes the
// replies under it, and a comment.delete audit line. The line also names the
// report, as the noticeboard's remove does. A comment already gone is not an
// error — whoever deleted it did the work. Reports whether the delete failed.
//
// An instance admin answering an escalated report while holding no admin
// role in the patch is marked acting_without_role on the line, as every other
// reach is (audit_reach.go), so the patch's moderation log can say an
// instance admin acted without naming one (docs/adr/023).
func removeReportedComment(db *database.DB, r *http.Request, actor *model.User, commentID, reportID string) (failed bool) {
	actorID := actor.ID
	var proposalID, nodeID string
	if db.QueryRow("SELECT c.proposal_id, p.node_id FROM proposal_comments c JOIN proposals p ON p.id = c.proposal_id WHERE c.id = ?", commentID).Scan(&proposalID, &nodeID) != nil {
		return false
	}
	if err := settleReportsOnDeletedThread(db, commentID, actorID); err != nil {
		return true
	}
	if _, err := db.Exec("DELETE FROM proposal_comments WHERE id = ?", commentID); err != nil {
		return true
	}
	auth.LogAuditEventJSON(db, actorID, "comment.delete", "comment", commentID,
		reachDetail(map[string]any{"proposal_id": proposalID, "report_id": reportID}, actingWithoutRole(db, actor, nodeID)), clientIP(r))
	return false
}

// settleReportsOnDeletedThread closes every pending report on a comment and
// on each reply under it, before the delete whose cascade takes the replies
// with it. A deleted comment is answered: left pending, its report would sit
// in the patch's queue pointing at nothing and go up a step a day later,
// telling every instance admin that nobody had answered a report the patch
// already had. Run before the DELETE, because afterwards the thread cannot
// be walked.
//
// Resolved rather than dismissed: the thing was taken down. reviewed_by is
// the person who deleted it when that was an admin acting on the room, and
// empty when the author withdrew their own comment, since nobody reviewed
// anything. The reporter is not told, as nobody is told when an author
// deletes their own words.
func settleReportsOnDeletedThread(db *database.DB, commentID, actorID string) error {
	var authorID string
	if err := db.QueryRow("SELECT author_id FROM proposal_comments WHERE id = ?", commentID).Scan(&authorID); err != nil {
		return nil // already gone: nothing left to settle from here
	}
	var reviewer interface{}
	if actorID != authorID {
		reviewer = actorID
	}
	_, err := db.Exec(`WITH RECURSIVE thread(id) AS (
	                       SELECT ?
	                       UNION ALL
	                       SELECT c.id FROM proposal_comments c JOIN thread t ON c.parent_id = t.id
	                   )
	                   UPDATE content_reports
	                      SET status = 'resolved', reviewed_by = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
	                    WHERE entity_type = 'comment' AND status = 'pending'
	                      AND entity_id IN (SELECT id FROM thread)`, commentID, reviewer)
	return err
}

// escalatedCommentReport is the instance queue's predicate for a row it
// shows although the row has a patch: a comment report that has gone up a
// step. ListReports and the overview's count share it.
const escalatedCommentReport = `(entity_type = 'comment' AND escalated_at IS NOT NULL)`
