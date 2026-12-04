package handler_test

import (
	"database/sql"
	"net/http"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// What answers a report
// (docs/adr/2026-12-02-a-report-nobody-answers-goes-up-a-step.md,
// decisions 6 to 8): taking the comment down, never the person it is about,
// and one report per person per thing, within a limit.

func (cr *commentReports) deleteComment(t *testing.T, token, id string) {
	t.Helper()
	w := cr.do(t, "DELETE", "/api/v1/comments/{id}", "/api/v1/comments/"+id, nil, token, handler.DeleteComment(cr.db))
	if w.Code != http.StatusOK {
		t.Fatalf("delete comment: want 200, got %d: %s", w.Code, w.Body.String())
	}
}

func (cr *commentReports) reportRow(t *testing.T, id string) (status string, reviewedBy sql.NullString, escalated bool) {
	t.Helper()
	if err := cr.db.QueryRow(`SELECT status, reviewed_by, escalated_at IS NOT NULL FROM content_reports WHERE id = ?`, id).
		Scan(&status, &reviewedBy, &escalated); err != nil {
		t.Fatal(err)
	}
	return
}

// The finding that asked for decision 6: the admin answered the report the
// ordinary way, with Delete on the thread, and a day later every steward was
// told nobody had answered it. The reply's report goes with the reply.
func TestDeletingAReportedCommentAnswersItsReportAndItsRepliesReports(t *testing.T) {
	cr := newCommentReports(t)
	onComment := cr.reportComment(t, cr.memberTok)
	w := cr.report(t, cr.followerTok, "comment", cr.replyID)
	if w.Code != http.StatusCreated {
		t.Fatalf("report the reply: %d %s", w.Code, w.Body.String())
	}
	onReply := decodeJSON(t, w)["id"].(string)

	cr.deleteComment(t, cr.adminTok, cr.commentID)

	for name, id := range map[string]string{"the comment's": onComment, "the reply's": onReply} {
		status, by, _ := cr.reportRow(t, id)
		if status != "resolved" || by.String != cr.adminID {
			t.Errorf("%s report after the admin's delete: %q by %q, want resolved by the admin", name, status, by.String)
		}
		cr.age(t, id, 25*time.Hour)
	}
	handler.SweepReports(cr.db)
	for _, id := range []string{onComment, onReply} {
		if _, _, escalated := cr.reportRow(t, id); escalated {
			t.Errorf("report %s went up a step after its comment was deleted", id)
		}
	}
}

// An author withdrawing their own comment answers the report too, and nobody
// is recorded as having reviewed anything.
func TestAnAuthorDeletingTheirOwnReportedCommentAnswersItWithNoReviewer(t *testing.T) {
	cr := newCommentReports(t)
	id := cr.reportComment(t, cr.memberTok)
	cr.deleteComment(t, cr.otherTok, cr.commentID)
	if status, by, _ := cr.reportRow(t, id); status != "resolved" || by.Valid {
		t.Errorf("after the author's delete: %q reviewed by %v, want resolved with no reviewer", status, by)
	}
}

// A comment can go some other way (with its proposal, or before this rule):
// the sweep answers its report rather than escalating it.
func TestTheSweepAnswersAReportWhoseCommentIsGoneRatherThanEscalatingIt(t *testing.T) {
	cr := newCommentReports(t)
	id := cr.reportComment(t, cr.memberTok)
	if _, err := cr.db.Exec(`DELETE FROM proposal_comments WHERE id = ?`, cr.commentID); err != nil {
		t.Fatal(err)
	}
	cr.age(t, id, 25*time.Hour)
	handler.SweepReports(cr.db)
	if status, _, escalated := cr.reportRow(t, id); status != "resolved" || escalated {
		t.Errorf("a report on a gone comment after the sweep: %q escalated=%v, want resolved and not escalated", status, escalated)
	}
}

// Decision 7. The only admin wrote the comment: they are not shown who
// reported it, cannot dismiss it, and a day later it goes up a step to the
// stewards, who can settle it.
func TestAnAdminDoesNotAnswerAReportAboutTheirOwnComment(t *testing.T) {
	cr := newCommentReports(t)
	own := auth.NewUUIDv7()
	if _, err := cr.db.Exec(`INSERT INTO proposal_comments (id, proposal_id, author_id, body) VALUES (?, ?, ?, 'the admin wrote this')`,
		own, cr.proposalID, cr.adminID); err != nil {
		t.Fatal(err)
	}
	w := cr.report(t, cr.strangerTok, "comment", own)
	if w.Code != http.StatusCreated {
		t.Fatalf("report the admin's comment: %d %s", w.Code, w.Body.String())
	}
	id := decodeJSON(t, w)["id"].(string)

	q := cr.patchQueue(t, cr.adminTok)
	if q.Code != http.StatusOK {
		t.Fatalf("queue: %d %s", q.Code, q.Body.String())
	}
	var row map[string]interface{}
	for _, it := range decodeJSON(t, q)["items"].([]interface{}) {
		if m := it.(map[string]interface{}); m["id"] == id {
			row = m
		}
	}
	if row == nil {
		t.Fatal("the report is not in the queue at all; it should be listed, marked as about the admin")
	}
	if row["about_you"] != true || row["reporter_name"] != "" || row["reporter_id"] != "" {
		t.Errorf("the reported admin's row: about_you=%v reporter_name=%q reporter_id=%q; want true and both blank",
			row["about_you"], row["reporter_name"], row["reporter_id"])
	}

	if a := cr.patchAct(t, cr.adminTok, id, "dismiss"); a.Code != http.StatusForbidden {
		t.Errorf("the reported admin dismissing it: want 403, got %d: %s", a.Code, a.Body.String())
	}
	if status, _, _ := cr.reportRow(t, id); status != "pending" {
		t.Fatalf("after the refused dismiss the report is %q, want pending", status)
	}

	cr.age(t, id, 25*time.Hour)
	handler.SweepReports(cr.db)
	if _, _, escalated := cr.reportRow(t, id); !escalated {
		t.Fatal("a report the only admin may not answer did not go up a step")
	}
	if a := cr.instanceAct(t, id, "dismiss"); a.Code != http.StatusOK {
		t.Errorf("a steward settling it: want 200, got %d: %s", a.Code, a.Body.String())
	}
}

// Decision 8: reporting the same thing again while it waits is the same
// report, answered with the open one's id.
func TestReportingTheSameThingTwiceIsOneReport(t *testing.T) {
	cr := newCommentReports(t)
	first := cr.reportComment(t, cr.memberTok)
	w := cr.report(t, cr.memberTok, "comment", cr.commentID)
	if w.Code != http.StatusOK {
		t.Fatalf("the repeat: want 200, got %d: %s", w.Code, w.Body.String())
	}
	if got := decodeJSON(t, w)["id"]; got != first {
		t.Errorf("the repeat answered with %v, want the open report %s", got, first)
	}
	var n int
	if err := cr.db.QueryRow(`SELECT COUNT(*) FROM content_reports WHERE entity_id = ?`, cr.commentID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("%d report rows for one person's one comment, want 1", n)
	}

	// Somebody else reporting it is a second report.
	if w := cr.report(t, cr.followerTok, "comment", cr.commentID); w.Code != http.StatusCreated {
		t.Errorf("a second person's report: want 201, got %d", w.Code)
	}
}

// Decision 8: ten, then the account waits.
func TestReportingIsLimitedPerAccount(t *testing.T) {
	cr := newCommentReports(t)
	var last int
	for i := 0; i < 11; i++ {
		u, _ := createTestUser(t, cr.db, "reportee"+itoaT(i), "member")
		last = cr.report(t, cr.strangerTok, "user", u.ID).Code
		if i < 10 && last != http.StatusCreated {
			t.Fatalf("report %d of 10: want 201, got %d", i+1, last)
		}
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("the eleventh report in a row: want 429, got %d", last)
	}
	// The limit is the account's: somebody else is unaffected.
	if w := cr.report(t, cr.memberTok, "comment", cr.commentID); w.Code != http.StatusCreated {
		t.Errorf("another account's report: want 201, got %d", w.Code)
	}
}
