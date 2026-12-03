package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// A proposal's comment can be reported by anyone who can read it, the report
// lands in its patch's queue, and one nobody answers for a day also reaches
// the instance's stewards
// (docs/adr/2026-12-02-a-report-nobody-answers-goes-up-a-step.md).

type commentReports struct {
	*room
	proposalID, commentID, replyID string
	siteAdminID                    string
}

func newCommentReports(t *testing.T) *commentReports {
	t.Helper()
	rm := newRoom(t)
	openGovernanceRecord(t, rm.db, rm.nodeID)
	handler.SetNotifier(notifications.NewNotifier(rm.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })

	cr := &commentReports{room: rm}
	cr.proposalID = createTestProposal(t, rm.db, rm.nodeID, rm.adminID)
	cr.commentID = auth.NewUUIDv7()
	cr.replyID = auth.NewUUIDv7()
	if _, err := rm.db.Exec(`INSERT INTO proposal_comments (id, proposal_id, author_id, body) VALUES (?, ?, ?, 'this is the rude comment')`,
		cr.commentID, cr.proposalID, rm.otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := rm.db.Exec(`INSERT INTO proposal_comments (id, proposal_id, parent_id, author_id, body) VALUES (?, ?, ?, ?, 'a reply under it')`,
		cr.replyID, cr.proposalID, cr.commentID, rm.memberID); err != nil {
		t.Fatal(err)
	}
	if err := rm.db.QueryRow(`SELECT id FROM users WHERE username = 'nbsiteadmin'`).Scan(&cr.siteAdminID); err != nil {
		t.Fatal(err)
	}
	return cr
}

func (cr *commentReports) report(t *testing.T, token, typ, id string) *httptest.ResponseRecorder {
	t.Helper()
	return cr.do(t, "POST", "/api/v1/reports", "/api/v1/reports",
		map[string]interface{}{"entity_type": typ, "entity_id": id, "reason": "harassment"}, token, handler.CreateReport(cr.db))
}

func (cr *commentReports) reportComment(t *testing.T, token string) string {
	t.Helper()
	w := cr.report(t, token, "comment", cr.commentID)
	if w.Code != http.StatusCreated {
		t.Fatalf("report a comment: want 201, got %d: %s", w.Code, w.Body.String())
	}
	return decodeJSON(t, w)["id"].(string)
}

func (cr *commentReports) patchQueue(t *testing.T, token string) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("GET", "/api/v1/nodes/room/reports", nil, token)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/nodes/{slug}/reports", middleware.AuthRequired(cr.db, middleware.RequireNodeRole(cr.db, "admin")(handler.ListPatchReports(cr.db))))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func (cr *commentReports) patchAct(t *testing.T, token, reportID, action string) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("PATCH", "/api/v1/nodes/room/reports/"+reportID, map[string]string{"action": action}, token)
	mux := http.NewServeMux()
	mux.HandleFunc("PATCH /api/v1/nodes/{slug}/reports/{id}", middleware.AuthRequired(cr.db, middleware.RequireNodeRole(cr.db, "admin")(handler.UpdatePatchReport(cr.db))))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func (cr *commentReports) instanceList(t *testing.T) []interface{} {
	t.Helper()
	r := authedRequest("GET", "/api/v1/admin/reports?status=pending", nil, cr.siteAdminTok)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/reports", middleware.AdminRequired(cr.db, handler.ListReports(cr.db)))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("instance list: %d %s", w.Code, w.Body.String())
	}
	items, _ := decodeJSON(t, w)["items"].([]interface{})
	return items
}

func (cr *commentReports) instanceAct(t *testing.T, reportID, action string) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("PATCH", "/api/v1/admin/reports/"+reportID, map[string]string{"action": action}, cr.siteAdminTok)
	mux := http.NewServeMux()
	mux.HandleFunc("PATCH /api/v1/admin/reports/{id}", middleware.AdminRequired(cr.db, handler.UpdateReport(cr.db)))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func (cr *commentReports) age(t *testing.T, reportID string, by time.Duration) {
	t.Helper()
	now, err := clock.Parse(clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cr.db.Exec(`UPDATE content_reports SET created_at = ? WHERE id = ?`, clock.Format(now.Add(-by)), reportID); err != nil {
		t.Fatal(err)
	}
}

func (cr *commentReports) commentExists(t *testing.T, id string) bool {
	t.Helper()
	var n int
	if err := cr.db.QueryRow(`SELECT COUNT(*) FROM proposal_comments WHERE id = ?`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

func TestAMemberAFollowerAndAnOutsiderCanEachReportAPublicProposalsComment(t *testing.T) {
	cr := newCommentReports(t)
	for name, tok := range map[string]string{"member": cr.memberTok, "follower": cr.followerTok, "signed-in non-member": cr.strangerTok} {
		if w := cr.report(t, tok, "comment", cr.commentID); w.Code != http.StatusCreated {
			t.Errorf("%s: want 201, got %d: %s", name, w.Code, w.Body.String())
		}
	}
	if w := cr.report(t, cr.memberTok, "comment", "no-such-comment"); w.Code != http.StatusNotFound {
		t.Errorf("a comment that does not exist: want 404, got %d", w.Code)
	}
}

func TestACommentUnderAProposalTheCallerCannotReadIsNotFound(t *testing.T) {
	cr := newCommentReports(t)
	if _, err := cr.db.Exec(`UPDATE nodes SET public_governance_record = 'nobody' WHERE id = ?`, cr.nodeID); err != nil {
		t.Fatal(err)
	}
	for name, tok := range map[string]string{"follower": cr.followerTok, "signed-in non-member": cr.strangerTok} {
		if w := cr.report(t, tok, "comment", cr.commentID); w.Code != http.StatusNotFound {
			t.Errorf("%s on a closed record: want 404, got %d: %s", name, w.Code, w.Body.String())
		}
	}
	// The room reads its own deliberation.
	if w := cr.report(t, cr.memberTok, "comment", cr.commentID); w.Code != http.StatusCreated {
		t.Errorf("member of a closed record: want 201, got %d: %s", w.Code, w.Body.String())
	}
}

func TestACommentReportLandsInThePatchQueueAndNotTheInstanceOne(t *testing.T) {
	cr := newCommentReports(t)
	id := cr.reportComment(t, cr.strangerTok)

	var node *string
	if err := cr.db.QueryRow(`SELECT node_id FROM content_reports WHERE id = ?`, id).Scan(&node); err != nil {
		t.Fatal(err)
	}
	if node == nil || *node != cr.nodeID {
		t.Fatalf("the report should carry the proposal's patch, got %v", node)
	}
	if items := cr.instanceList(t); len(items) != 0 {
		t.Errorf("an unescalated comment report must not be in the instance queue: %v", items)
	}

	w := cr.patchQueue(t, cr.adminTok)
	if w.Code != http.StatusOK {
		t.Fatalf("patch queue: %d %s", w.Code, w.Body.String())
	}
	items, _ := decodeJSON(t, w)["items"].([]interface{})
	if len(items) != 1 {
		t.Fatalf("patch queue should hold the report: %v", items)
	}
	row := items[0].(map[string]interface{})
	if row["entity_type"] != "comment" || row["target"] != "this is the rude comment" ||
		row["proposal_id"] != cr.proposalID || row["gone"] != false {
		t.Errorf("queue row should quote the comment and name its proposal: %v", row)
	}

	// Taken down by its author before the review: the row says so.
	if _, err := cr.db.Exec(`DELETE FROM proposal_comments WHERE id = ?`, cr.commentID); err != nil {
		t.Fatal(err)
	}
	items, _ = decodeJSON(t, cr.patchQueue(t, cr.adminTok))["items"].([]interface{})
	if row := items[0].(map[string]interface{}); row["gone"] != true {
		t.Errorf("a deleted comment should be gone: %v", row)
	}
}

func TestOnlyThePatchAdminsReadTheQueueThatQuotesAComment(t *testing.T) {
	cr := newCommentReports(t)
	cr.reportComment(t, cr.strangerTok)
	if w := cr.patchQueue(t, cr.siteAdminTok); w.Code != http.StatusNotFound {
		t.Errorf("instance admin with no role in the patch: want 404, got %d", w.Code)
	}
	if w := cr.patchQueue(t, cr.memberTok); w.Code != http.StatusForbidden {
		t.Errorf("member: want 403, got %d", w.Code)
	}
	if w := cr.patchQueue(t, cr.followerTok); w.Code != http.StatusForbidden {
		t.Errorf("follower: want 403, got %d", w.Code)
	}
}

func TestThePatchAdminsAreToldACommentWasReportedAndNotByWhom(t *testing.T) {
	cr := newCommentReports(t)
	cr.reportComment(t, cr.strangerTok)
	if got := countNotifications(t, cr.db, cr.adminID, notifications.CommentReported, 1); got != 1 {
		t.Fatalf("the patch's admin should be told once, got %d", got)
	}
	var title, body, link string
	if err := cr.db.QueryRow(`SELECT title, body, link FROM notifications WHERE user_id = ? AND type = ?`,
		cr.adminID, string(notifications.CommentReported)).Scan(&title, &body, &link); err != nil {
		t.Fatal(err)
	}
	if title != "A comment under a proposal was reported" || body != "harassment" || link != "/patches/room/settings/noticeboard" {
		t.Errorf("unexpected notification: %q %q %q", title, body, link)
	}
	if strings.Contains(title+body, "nbstranger") {
		t.Errorf("the reporter is named: %q %q", title, body)
	}
	if got := countNotifications(t, cr.db, cr.siteAdminID, notifications.CommentReported, 0); got != 0 {
		t.Errorf("an instance admin with no role in the patch is not told: %d", got)
	}
	if got := countNotifications(t, cr.db, cr.siteAdminID, notifications.AdminReport, 0); got != 0 {
		t.Errorf("a comment report is not an instance-queue report yet: %d", got)
	}
}

func TestRemovingAReportedCommentDeletesItAndItsRepliesAndIsAudited(t *testing.T) {
	cr := newCommentReports(t)
	id := cr.reportComment(t, cr.memberTok)
	w := cr.patchAct(t, cr.adminTok, id, "remove")
	if w.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", w.Code, w.Body.String())
	}
	if cr.commentExists(t, cr.commentID) || cr.commentExists(t, cr.replyID) {
		t.Error("the comment and the replies under it should be gone, as DeleteComment leaves them")
	}
	var meta string
	if err := cr.db.QueryRow(`SELECT metadata FROM audit_log WHERE action = 'comment.delete' AND entity_id = ?`, cr.commentID).Scan(&meta); err != nil {
		t.Fatalf("no audit line: %v", err)
	}
	if !strings.Contains(meta, id) || !strings.Contains(meta, cr.proposalID) {
		t.Errorf("the audit line should name the proposal and the report: %s", meta)
	}
	var status string
	if err := cr.db.QueryRow(`SELECT status FROM content_reports WHERE id = ?`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "resolved" {
		t.Errorf("status = %q", status)
	}
	if w := cr.patchAct(t, cr.adminTok, id, "dismiss"); w.Code != http.StatusBadRequest {
		t.Errorf("an answered report cannot be answered again: %d", w.Code)
	}
}

func TestDismissingAReportedCommentLeavesItAndOnlyDismissAndRemoveAreOffered(t *testing.T) {
	cr := newCommentReports(t)
	id := cr.reportComment(t, cr.memberTok)
	for _, bad := range []string{"close_replies", "label", "remove_content", "nonsense"} {
		if w := cr.patchAct(t, cr.adminTok, id, bad); w.Code != http.StatusBadRequest {
			t.Errorf("%s on a comment: want 400, got %d: %s", bad, w.Code, w.Body.String())
		}
	}
	if w := cr.patchAct(t, cr.memberTok, id, "dismiss"); w.Code != http.StatusForbidden {
		t.Errorf("a member cannot act: %d", w.Code)
	}
	if w := cr.patchAct(t, cr.siteAdminTok, id, "dismiss"); w.Code != http.StatusNotFound {
		t.Errorf("an instance admin with no role here cannot act in the patch queue: %d", w.Code)
	}
	if w := cr.patchAct(t, cr.adminTok, id, "dismiss"); w.Code != http.StatusOK {
		t.Fatalf("dismiss: %d %s", w.Code, w.Body.String())
	}
	if !cr.commentExists(t, cr.commentID) {
		t.Error("dismiss must leave the comment")
	}
	var status string
	if err := cr.db.QueryRow(`SELECT status FROM content_reports WHERE id = ?`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "dismissed" {
		t.Errorf("status = %q", status)
	}
	// The reporter hears what they hear for a notice report.
	if got := countNotifications(t, cr.db, cr.memberID, "report.resolved", 1); got != 1 {
		t.Errorf("the reporter should hear the report was reviewed: %d", got)
	}
}

func TestAReportOlderThanADayIsEscalatedOnceAndAYoungerOneIsLeftAlone(t *testing.T) {
	cr := newCommentReports(t)
	old := cr.reportComment(t, cr.memberTok)
	young := cr.reportComment(t, cr.followerTok)
	resolved := cr.reportComment(t, cr.strangerTok)
	cr.age(t, old, 25*time.Hour)
	cr.age(t, young, 23*time.Hour)
	cr.age(t, resolved, 30*time.Hour)
	if w := cr.patchAct(t, cr.adminTok, resolved, "dismiss"); w.Code != http.StatusOK {
		t.Fatalf("dismiss: %d", w.Code)
	}

	handler.SweepReports(cr.db)
	if got := countNotifications(t, cr.db, cr.siteAdminID, notifications.AdminReportEscalated, 1); got != 1 {
		t.Fatalf("the stewards should be told once, got %d", got)
	}
	handler.SweepReports(cr.db)
	time.Sleep(300 * time.Millisecond)
	if got := countNotifications(t, cr.db, cr.siteAdminID, notifications.AdminReportEscalated, 1); got != 1 {
		t.Errorf("a second sweep must not tell them again, got %d", got)
	}

	escalated := func(id string) bool {
		var at *string
		if err := cr.db.QueryRow(`SELECT escalated_at FROM content_reports WHERE id = ?`, id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at != nil
	}
	if !escalated(old) {
		t.Error("the 25-hour-old report should be escalated")
	}
	if escalated(young) {
		t.Error("the 23-hour-old report should be left alone")
	}
	if escalated(resolved) {
		t.Error("a resolved report should be left alone")
	}

	var title, link, body string
	if err := cr.db.QueryRow(`SELECT title, body, link FROM notifications WHERE user_id = ? AND type = ?`,
		cr.siteAdminID, string(notifications.AdminReportEscalated)).Scan(&title, &body, &link); err != nil {
		t.Fatal(err)
	}
	if title != "A reported comment has waited a day" || link != "/admin/review/reports" || strings.Contains(title+body, "nbmember") {
		t.Errorf("unexpected escalation notice: %q %q %q", title, body, link)
	}
}

func TestNoticeAndReplyReportsAreNeverEscalated(t *testing.T) {
	cr := newCommentReports(t)
	for _, typ := range []string{"notice", "reply"} {
		if _, err := cr.db.Exec(`INSERT INTO content_reports (id, reporter_id, entity_type, entity_id, reason, node_id, created_at)
			VALUES (?, ?, ?, 'x', 'spam', ?, ?)`, auth.NewUUIDv7(), cr.memberID, typ, cr.nodeID,
			clock.Format(time.Now().Add(-100*time.Hour))); err != nil {
			t.Fatal(err)
		}
	}
	handler.SweepReports(cr.db)
	var n int
	if err := cr.db.QueryRow(`SELECT COUNT(*) FROM content_reports WHERE escalated_at IS NOT NULL`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d notice/reply reports were escalated", n)
	}
	if got := countNotifications(t, cr.db, cr.siteAdminID, notifications.AdminReportEscalated, 0); got != 0 {
		t.Errorf("the stewards were told about a room: %d", got)
	}
}

func TestAnEscalatedCommentReportIsInTheInstanceQueueAndTheStewardsCanSettleIt(t *testing.T) {
	cr := newCommentReports(t)
	id := cr.reportComment(t, cr.memberTok)
	cr.age(t, id, 25*time.Hour)

	// Not theirs until it has gone up.
	if w := cr.instanceAct(t, id, "dismiss"); w.Code != http.StatusNotFound {
		t.Errorf("an unescalated report is not in the instance queue: want 404, got %d", w.Code)
	}
	handler.SweepReports(cr.db)

	items := cr.instanceList(t)
	if len(items) != 1 {
		t.Fatalf("the escalated report should be listed: %v", items)
	}
	row := items[0].(map[string]interface{})
	if row["entity_type"] != "comment" || row["target_name"] != "this is the rude comment" ||
		row["target_link"] != "/patches/room/governance/"+cr.proposalID || row["escalated_at"] == nil || row["escalated_at"] == "" {
		t.Errorf("unexpected instance row: %v", row)
	}

	// The overview counts what the tab lists.
	r := authedRequest("GET", "/api/v1/admin/overview", nil, cr.siteAdminTok)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/overview", middleware.AdminRequired(cr.db, handler.AdminOverview(cr.db, nil)))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), `"queue":"reports","count":1`) {
		t.Errorf("the overview should count the escalated report: %s", w.Body.String())
	}

	for _, bad := range []string{"warn", "suspend_user", "label", "reset_appearance", "remove_image", "remove", "nonsense"} {
		if w := cr.instanceAct(t, id, bad); w.Code != http.StatusBadRequest {
			t.Errorf("%s on a comment: want 400, got %d: %s", bad, w.Code, w.Body.String())
		}
	}
	if !cr.commentExists(t, cr.commentID) {
		t.Fatal("a refused action must leave the comment")
	}

	if w := cr.instanceAct(t, id, "remove_content"); w.Code != http.StatusOK {
		t.Fatalf("remove_content: %d %s", w.Code, w.Body.String())
	}
	if cr.commentExists(t, cr.commentID) || cr.commentExists(t, cr.replyID) {
		t.Error("remove_content should delete the comment and its replies")
	}
	var audits int
	if err := cr.db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'comment.delete' AND entity_id = ? AND user_id = ?`,
		cr.commentID, cr.siteAdminID).Scan(&audits); err != nil || audits != 1 {
		t.Errorf("the removal should be audited to the steward: %d %v", audits, err)
	}
	var status string
	if err := cr.db.QueryRow(`SELECT status FROM content_reports WHERE id = ?`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "resolved" {
		t.Errorf("status = %q", status)
	}
	if w := cr.patchAct(t, cr.adminTok, id, "dismiss"); w.Code != http.StatusBadRequest {
		t.Errorf("the patch's admin after the stewards: want 400, got %d", w.Code)
	}
}

func TestInstanceDismissLeavesTheComment(t *testing.T) {
	cr := newCommentReports(t)
	id := cr.reportComment(t, cr.memberTok)
	cr.age(t, id, 48*time.Hour)
	handler.SweepReports(cr.db)
	if w := cr.instanceAct(t, id, "dismiss"); w.Code != http.StatusOK {
		t.Fatalf("dismiss: %d %s", w.Code, w.Body.String())
	}
	if !cr.commentExists(t, cr.commentID) {
		t.Error("dismiss must leave the comment")
	}
	var status string
	if err := cr.db.QueryRow(`SELECT status FROM content_reports WHERE id = ?`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "dismissed" {
		t.Errorf("status = %q", status)
	}
}

func TestAPatchAdminActingAfterEscalationSettlesItAndTheStewardsAreRefused(t *testing.T) {
	cr := newCommentReports(t)
	id := cr.reportComment(t, cr.memberTok)
	cr.age(t, id, 25*time.Hour)
	handler.SweepReports(cr.db)

	if w := cr.patchAct(t, cr.adminTok, id, "dismiss"); w.Code != http.StatusOK {
		t.Fatalf("the patch's admin can still act: %d %s", w.Code, w.Body.String())
	}
	if w := cr.instanceAct(t, id, "remove_content"); w.Code != http.StatusBadRequest {
		t.Errorf("the stewards after the patch's admin: want 400, got %d: %s", w.Code, w.Body.String())
	}
	if !cr.commentExists(t, cr.commentID) {
		t.Error("the refused removal must leave the comment")
	}
	if items := cr.instanceList(t); len(items) != 0 {
		t.Errorf("a settled report leaves the pending list: %v", items)
	}
}

func TestAReportToTheInstanceQueueRingsTheStewardsAndAReportToARoomDoesNot(t *testing.T) {
	cr := newCommentReports(t)
	for typ, id := range map[string]string{
		"user":     cr.memberID,
		"node":     cr.nodeID,
		"proposal": cr.proposalID,
	} {
		if w := cr.report(t, cr.strangerTok, typ, id); w.Code != http.StatusCreated {
			t.Fatalf("report %s: %d %s", typ, w.Code, w.Body.String())
		}
	}
	var eventID string
	if err := cr.db.QueryRow(`SELECT id FROM events LIMIT 1`).Scan(&eventID); err != nil {
		eventID = createTestEvent(t, cr.db, cr.nodeID, cr.adminID, "Show")
	}
	if w := cr.report(t, cr.strangerTok, "event", eventID); w.Code != http.StatusCreated {
		t.Fatalf("report event: %d %s", w.Code, w.Body.String())
	}
	if got := countNotifications(t, cr.db, cr.siteAdminID, notifications.AdminReport, 4); got != 4 {
		t.Fatalf("the steward should hear all four, got %d", got)
	}
	var title, body, link string
	if err := cr.db.QueryRow(`SELECT title, body, link FROM notifications WHERE user_id = ? AND type = ? LIMIT 1`,
		cr.siteAdminID, string(notifications.AdminReport)).Scan(&title, &body, &link); err != nil {
		t.Fatal(err)
	}
	if title != "Something was reported" || body != "harassment" || link != "/admin/review/reports" || strings.Contains(title+body, "nbstranger") {
		t.Errorf("unexpected notification: %q %q %q", title, body, link)
	}

	// A notice report is a room's: the patch's admins, nobody at the instance.
	n := cr.post(t, cr.otherTok, map[string]interface{}{"title": "Rude", "body": "…"})
	if w := cr.report(t, cr.memberTok, "notice", n["id"].(string)); w.Code != http.StatusCreated {
		t.Fatalf("report notice: %d %s", w.Code, w.Body.String())
	}
	if got := countNotifications(t, cr.db, cr.adminID, notifications.NoticeReported, 1); got != 1 {
		t.Errorf("the patch's admin should hear the notice report: %d", got)
	}
	if got := countNotifications(t, cr.db, cr.siteAdminID, notifications.AdminReport, 4); got != 4 {
		t.Errorf("a notice report must send the stewards nothing new: %d", got)
	}
}
