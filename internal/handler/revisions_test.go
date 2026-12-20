package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

func TestCreateRevision(t *testing.T) {
	db := setupTestDB(t)
	author, authorToken := createTestUser(t, db, "r_author1", "member")
	nodeID := createTestNode(t, db, author.ID, "Rev Node", "rev-node", "open")
	createTestMembership(t, db, author.ID, nodeID, "admin", "active")

	proposalID := createTestProposal(t, db, nodeID, author.ID)

	body := map[string]interface{}{
		"title":       "Updated Title",
		"body":        "Updated body text",
		"change_note": "Revised the wording",
	}
	r := authedRequest("POST", "/api/v1/proposals/"+proposalID+"/revisions", body, authorToken)
	w := serveMux(t, db, "POST", "/api/v1/proposals/{id}/revisions", handler.CreateRevision(db), r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	result := decodeJSON(t, w)
	if result["title"] != "Updated Title" {
		t.Errorf("expected title='Updated Title', got %v", result["title"])
	}
	if result["revision_number"].(float64) != 1 {
		t.Errorf("expected revision_number=1, got %v", result["revision_number"])
	}

	// Verify the proposal was updated.
	var title string
	db.QueryRow("SELECT title FROM proposals WHERE id = ?", proposalID).Scan(&title)
	if title != "Updated Title" {
		t.Errorf("expected proposal title='Updated Title', got %s", title)
	}

	// Verify revision was stored.
	var revCount int
	db.QueryRow("SELECT COUNT(*) FROM proposal_revisions WHERE proposal_id = ?", proposalID).Scan(&revCount)
	if revCount != 1 {
		t.Errorf("expected 1 revision, got %d", revCount)
	}
}

func TestCreateRevision_AuthorOnly(t *testing.T) {
	db := setupTestDB(t)
	author, authorToken := createTestUser(t, db, "r_author2", "member")
	other, otherToken := createTestUser(t, db, "r_other2", "member")
	nodeID := createTestNode(t, db, author.ID, "RevAuth Node", "revauth-node", "open")
	createTestMembership(t, db, author.ID, nodeID, "admin", "active")
	createTestMembership(t, db, other.ID, nodeID, "member", "active")

	proposalID := createTestProposal(t, db, nodeID, author.ID)

	body := map[string]interface{}{
		"title":       "Sneaky Update",
		"change_note": "Trying to revise someone else's proposal",
	}

	// Non-author should get 403.
	r := authedRequest("POST", "/api/v1/proposals/"+proposalID+"/revisions", body, otherToken)
	w := serveMux(t, db, "POST", "/api/v1/proposals/{id}/revisions", handler.CreateRevision(db), r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", w.Code, w.Body.String())
	}

	// Author should succeed.
	r = authedRequest("POST", "/api/v1/proposals/"+proposalID+"/revisions", body, authorToken)
	w = serveMux(t, db, "POST", "/api/v1/proposals/{id}/revisions", handler.CreateRevision(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestListRevisions(t *testing.T) {
	db := setupTestDB(t)
	author, authorToken := createTestUser(t, db, "r_author3", "member")
	nodeID := createTestNode(t, db, author.ID, "ListRev Node", "listrev-node", "open")
	createTestMembership(t, db, author.ID, nodeID, "admin", "active")

	proposalID := createTestProposal(t, db, nodeID, author.ID)

	// Create 2 revisions.
	for i, note := range []string{"First revision", "Second revision"} {
		body := map[string]interface{}{
			"title":       "Title v" + string(rune('1'+i)),
			"change_note": note,
		}
		r := authedRequest("POST", "/api/v1/proposals/"+proposalID+"/revisions", body, authorToken)
		w := serveMux(t, db, "POST", "/api/v1/proposals/{id}/revisions", handler.CreateRevision(db), r)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 for revision %d, got %d: %s", i+1, w.Code, w.Body.String())
		}
	}

	// A proposal's earlier drafts answer to its read gate: on a closed record
	// a visitor is told nothing exists.
	r := authedRequest("GET", "/api/v1/proposals/"+proposalID+"/revisions", nil, "")
	w := servePublicMux(t, "GET", "/api/v1/proposals/{id}/revisions", handler.ListRevisions(db), r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("closed record: expected 404, got %d: %s", w.Code, w.Body.String())
	}

	// List revisions on a public record.
	openGovernanceRecord(t, db, nodeID)
	r = authedRequest("GET", "/api/v1/proposals/"+proposalID+"/revisions", nil, "")
	w = servePublicMux(t, "GET", "/api/v1/proposals/{id}/revisions", handler.ListRevisions(db), r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	result := decodeJSON(t, w)
	items, ok := result["items"].([]interface{})
	if !ok {
		t.Fatal("expected items array")
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 revisions, got %d", len(items))
	}

	// Verify ordering (revision_number ASC).
	first := items[0].(map[string]interface{})
	second := items[1].(map[string]interface{})
	if first["revision_number"].(float64) != 1 {
		t.Errorf("expected first revision_number=1, got %v", first["revision_number"])
	}
	if second["revision_number"].(float64) != 2 {
		t.Errorf("expected second revision_number=2, got %v", second["revision_number"])
	}
	if first["change_note"] != "First revision" {
		t.Errorf("expected first change_note='First revision', got %v", first["change_note"])
	}
	if second["change_note"] != "Second revision" {
		t.Errorf("expected second change_note='Second revision', got %v", second["change_note"])
	}
}

// revisionRig is a patch with an author, a voter, a commenter and a bystander,
// and an open proposal the first three have taken part in.
type revisionRig struct {
	db                                  *database.DB
	nodeID, proposalID                  string
	authorTok                           string
	author, voter, commenter, bystander string
}

func newRevisionRig(t *testing.T, tag string) *revisionRig {
	t.Helper()
	db := setupTestDB(t)
	handler.SetNotifier(notifications.NewNotifier(db))
	t.Cleanup(func() { handler.SetNotifier(nil) })

	author, authorTok := createTestUser(t, db, tag+"_author", "member")
	voter, _ := createTestUser(t, db, tag+"_voter", "member")
	commenter, _ := createTestUser(t, db, tag+"_commenter", "member")
	bystander, _ := createTestUser(t, db, tag+"_bystander", "member")
	nodeID := createTestNode(t, db, author.ID, "Rev "+tag, "rev-"+tag, "open")
	createTestMembership(t, db, author.ID, nodeID, "admin", "active")
	for _, u := range []string{voter.ID, commenter.ID, bystander.ID} {
		createTestMembership(t, db, u, nodeID, "member", "active")
	}
	proposalID := createTestProposal(t, db, nodeID, author.ID)
	if _, err := db.Exec(`INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')`,
		auth.NewUUIDv7(), proposalID, voter.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO proposal_comments (id, proposal_id, author_id, body) VALUES (?, ?, ?, 'a thought')`,
		auth.NewUUIDv7(), proposalID, commenter.ID); err != nil {
		t.Fatal(err)
	}
	return &revisionRig{db: db, nodeID: nodeID, proposalID: proposalID, authorTok: authorTok,
		author: author.ID, voter: voter.ID, commenter: commenter.ID, bystander: bystander.ID}
}

func (rg *revisionRig) revise(t *testing.T, body map[string]interface{}) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("POST", "/api/v1/proposals/"+rg.proposalID+"/revisions", body, rg.authorTok)
	return serveMux(t, rg.db, "POST", "/api/v1/proposals/{id}/revisions", handler.CreateRevision(rg.db), r)
}

func (rg *revisionRig) revisionRows(t *testing.T) int {
	t.Helper()
	var n int
	if err := rg.db.QueryRow(`SELECT COUNT(*) FROM proposal_revisions WHERE proposal_id = ?`, rg.proposalID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestARevisionTellsVotersAndCommentersButNotItsAuthor(t *testing.T) {
	rg := newRevisionRig(t, "revn")
	w := rg.revise(t, map[string]interface{}{"title": "Sharper title", "change_note": "Added the time"})
	if w.Code != http.StatusOK {
		t.Fatalf("revise: %d %s", w.Code, w.Body.String())
	}
	for name, id := range map[string]string{"voter": rg.voter, "commenter": rg.commenter} {
		if n := countNotifications(t, rg.db, id, notifications.ProposalRevised, 1); n != 1 {
			t.Errorf("the %s should hear once, got %d", name, n)
		}
	}
	if n := countNotifications(t, rg.db, rg.author, notifications.ProposalRevised, 0); n != 0 {
		t.Errorf("the revising author should not be told, got %d", n)
	}
	if n := countNotifications(t, rg.db, rg.bystander, notifications.ProposalRevised, 0); n != 0 {
		t.Errorf("someone who took no part should not be told, got %d", n)
	}
	var title, body string
	if err := rg.db.QueryRow(`SELECT title, body FROM notifications WHERE user_id = ? AND type = ?`,
		rg.voter, string(notifications.ProposalRevised)).Scan(&title, &body); err != nil {
		t.Fatal(err)
	}
	if title != "Proposal revised: Sharper title" || body != "Added the time" {
		t.Errorf("title %q, body %q", title, body)
	}
}

func TestAnEmptyRevisionIsRefusedAndWritesAndTellsNothing(t *testing.T) {
	rg := newRevisionRig(t, "reve")
	w := rg.revise(t, map[string]interface{}{"change_note": "Nothing really"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d %s", w.Code, w.Body.String())
	}
	if got := decodeJSON(t, w)["error"]; got != "nothing to revise" {
		t.Errorf("error = %v", got)
	}
	if n := rg.revisionRows(t); n != 0 {
		t.Errorf("no snapshot should be written, got %d", n)
	}
	if n := countNotifications(t, rg.db, rg.voter, notifications.ProposalRevised, 0); n != 0 {
		t.Errorf("nobody should be told, got %d", n)
	}
}

func TestARevisedRemovalDoesNotReachAParticipantWhoLeftTheRoom(t *testing.T) {
	rg := newRevisionRig(t, "revr")
	if _, err := rg.db.Exec(`UPDATE proposals SET removal = 'remove', target_user_id = ? WHERE id = ?`,
		rg.bystander, rg.proposalID); err != nil {
		t.Fatal(err)
	}
	if _, err := rg.db.Exec(`UPDATE memberships SET status = 'left' WHERE user_id = ? AND node_id = ?`,
		rg.commenter, rg.nodeID); err != nil {
		t.Fatal(err)
	}
	if w := rg.revise(t, map[string]interface{}{"body": "New grounds", "change_note": "Reworded"}); w.Code != http.StatusOK {
		t.Fatalf("revise: %d %s", w.Code, w.Body.String())
	}
	if n := countNotifications(t, rg.db, rg.voter, notifications.ProposalRevised, 1); n != 1 {
		t.Errorf("a voter still in the room should hear, got %d", n)
	}
	if n := countNotifications(t, rg.db, rg.commenter, notifications.ProposalRevised, 0); n != 0 {
		t.Errorf("a commenter who left the room must not hear, got %d", n)
	}
}

// Having voted is not the same as still being able to read the proposal. On a
// patch whose governance record is closed, a participant who has left gets a
// 404 for the page, so neither a revision nor a comment may reach them.
func TestAParticipantWhoLeftAClosedRecordHearsNothingFurther(t *testing.T) {
	rg := newRevisionRig(t, "revc")
	if _, err := rg.db.Exec(`UPDATE memberships SET status = 'left' WHERE user_id = ? AND node_id = ?`,
		rg.voter, rg.nodeID); err != nil {
		t.Fatal(err)
	}
	if w := rg.revise(t, map[string]interface{}{"body": "A different question", "change_note": "Reworded"}); w.Code != http.StatusOK {
		t.Fatalf("revise: %d %s", w.Code, w.Body.String())
	}
	r := authedRequest("POST", "/api/v1/proposals/"+rg.proposalID+"/comments",
		map[string]interface{}{"body": "Something only the room should read"}, rg.authorTok)
	if w := serveMux(t, rg.db, "POST", "/api/v1/proposals/{id}/comments", handler.CreateComment(rg.db), r); w.Code != http.StatusCreated {
		t.Fatalf("comment: %d %s", w.Code, w.Body.String())
	}
	if n := countNotifications(t, rg.db, rg.commenter, notifications.ProposalRevised, 1); n != 1 {
		t.Errorf("a commenter still in the room should hear of the revision, got %d", n)
	}
	if n := countNotifications(t, rg.db, rg.commenter, notifications.ProposalComment, 1); n != 1 {
		t.Errorf("a commenter still in the room should hear of the comment, got %d", n)
	}
	for _, typ := range []notifications.NotificationType{notifications.ProposalRevised, notifications.ProposalComment} {
		if n := countNotifications(t, rg.db, rg.voter, typ, 0); n != 0 {
			t.Errorf("a voter who left a closed record must not get %s, got %d", typ, n)
		}
	}
}

// Where the record is public the page still opens for somebody who left, so
// they are still told.
func TestAParticipantWhoLeftAPublicRecordIsStillTold(t *testing.T) {
	rg := newRevisionRig(t, "revp")
	openGovernanceRecord(t, rg.db, rg.nodeID)
	if _, err := rg.db.Exec(`UPDATE memberships SET status = 'left' WHERE user_id = ? AND node_id = ?`,
		rg.voter, rg.nodeID); err != nil {
		t.Fatal(err)
	}
	if w := rg.revise(t, map[string]interface{}{"body": "A different question", "change_note": "Reworded"}); w.Code != http.StatusOK {
		t.Fatalf("revise: %d %s", w.Code, w.Body.String())
	}
	if n := countNotifications(t, rg.db, rg.voter, notifications.ProposalRevised, 1); n != 1 {
		t.Errorf("a voter who can still read the proposal should hear, got %d", n)
	}
}

// A deleted account keeps its vote and reads nothing.
func TestADeletedVoterIsNotNotified(t *testing.T) {
	rg := newRevisionRig(t, "revd")
	openGovernanceRecord(t, rg.db, rg.nodeID)
	if _, err := rg.db.Exec(`UPDATE users SET deleted_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, rg.voter); err != nil {
		t.Fatal(err)
	}
	if w := rg.revise(t, map[string]interface{}{"body": "A different question", "change_note": "Reworded"}); w.Code != http.StatusOK {
		t.Fatalf("revise: %d %s", w.Code, w.Body.String())
	}
	if n := countNotifications(t, rg.db, rg.voter, notifications.ProposalRevised, 0); n != 0 {
		t.Errorf("a tombstone must not be notified, got %d", n)
	}
}

// A client that posts the whole form back sends fields that have not moved.
// That is not a revision: no snapshot, and nobody is told.
func TestARevisionThatRepeatsTheCurrentTextIsRefused(t *testing.T) {
	rg := newRevisionRig(t, "revs")
	var title, body string
	if err := rg.db.QueryRow(`SELECT title, body FROM proposals WHERE id = ?`, rg.proposalID).Scan(&title, &body); err != nil {
		t.Fatal(err)
	}
	w := rg.revise(t, map[string]interface{}{"title": "  " + title + " ", "body": body, "change_note": "Saved again"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("want 400, got %d %s", w.Code, w.Body.String())
	}
	if n := rg.revisionRows(t); n != 0 {
		t.Errorf("no snapshot should be written, got %d", n)
	}
	if n := countNotifications(t, rg.db, rg.voter, notifications.ProposalRevised, 0); n != 0 {
		t.Errorf("nobody should be told, got %d", n)
	}
}

// The note goes into a row and an email per participant, so it is excerpted
// the way a comment is.
func TestARevisionNoticeExcerptsALongNote(t *testing.T) {
	rg := newRevisionRig(t, "revl")
	note := strings.Repeat("word ", 200)
	if w := rg.revise(t, map[string]interface{}{"title": "Sharper", "change_note": note}); w.Code != http.StatusOK {
		t.Fatalf("revise: %d %s", w.Code, w.Body.String())
	}
	if n := countNotifications(t, rg.db, rg.voter, notifications.ProposalRevised, 1); n != 1 {
		t.Fatalf("the voter should hear once, got %d", n)
	}
	var body string
	if err := rg.db.QueryRow(`SELECT body FROM notifications WHERE user_id = ? AND type = ?`,
		rg.voter, string(notifications.ProposalRevised)).Scan(&body); err != nil {
		t.Fatal(err)
	}
	if len(body) > 220 {
		t.Errorf("the notice carried %d characters of the note", len(body))
	}
}
