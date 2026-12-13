package handler_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// PATCH /api/v1/proposals/{id} sets the AI answer and nothing else.
//
// It used to accept `status`, which let a patch admin write `approved` or
// `rejected` onto an open proposal on any template with no tally, and `title`
// and `body`, which rewrote the text under votes already cast with no record
// that it had changed. No page called either; the route was simply open.

// An admin of a voting patch cannot end a vote by writing its result.
func TestUpdateProposal_StatusIsNotSettable(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "statuswriter", "member")
	nodeID := createTestNode(t, db, admin.ID, "Status Writer", "status-writer", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	if _, err := db.Exec(`UPDATE nodes SET governance_config = ? WHERE id = ?`,
		`{"decision_method":"majority","quorum_percent":0,"default_vote_duration_hours":72,"amendment_threshold":"majority"}`, nodeID); err != nil {
		t.Fatal(err)
	}

	proposalID := seedStaleProposal(t, db, nodeID, admin.ID, "open", "voting", nil)

	// `withdrawn` too: withdrawing is DELETE, which also lifts an interim ban
	// and tells the members. A status write here did neither.
	for _, status := range []string{"approved", "rejected", "withdrawn", "open"} {
		r := authedRequest("PATCH", "/api/v1/proposals/"+proposalID, map[string]interface{}{"status": status}, adminToken)
		w := serveMux(t, db, "PATCH", "/api/v1/proposals/{id}", handler.UpdateProposal(db), r)

		if w.Code != http.StatusBadRequest {
			t.Errorf("status=%s: expected 400, got %d: %s", status, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "status is not settable") {
			t.Errorf("status=%s: expected the refusal to name the field, got %s", status, w.Body.String())
		}
		var got string
		if err := db.QueryRow("SELECT status FROM proposals WHERE id = ?", proposalID).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != "open" {
			t.Fatalf("status=%s: proposal status moved to %q; the refusal must not write", status, got)
		}
		if st := stateOf(t, db, proposalID); st != "voting" {
			t.Fatalf("status=%s: proposal state moved to %q", status, st)
		}
	}
}

// The text of a proposal changes through a revision or not at all, on an open
// proposal and on a settled one.
func TestUpdateProposal_TextIsNotSettable(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "textwriter", "member")
	nodeID := createTestNode(t, db, admin.ID, "Text Writer", "text-writer", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	open := seedStaleProposal(t, db, nodeID, admin.ID, "open", "voting", nil)
	settled := seedStaleProposal(t, db, nodeID, admin.ID, "approved", "in_effect", nil)

	for name, id := range map[string]string{"open": open, "settled": settled} {
		var before string
		if err := db.QueryRow("SELECT title || '|' || body FROM proposals WHERE id = ?", id).Scan(&before); err != nil {
			t.Fatal(err)
		}

		for _, body := range []map[string]interface{}{
			{"title": "Reworded after the votes"},
			{"body": "A different question"},
			// Beside an allowed field: refused whole, never half applied.
			{"title": "Reworded", "ai_use": "generated"},
		} {
			r := authedRequest("PATCH", "/api/v1/proposals/"+id, body, adminToken)
			w := serveMux(t, db, "PATCH", "/api/v1/proposals/{id}", handler.UpdateProposal(db), r)
			if w.Code != http.StatusBadRequest {
				t.Errorf("%s %v: expected 400, got %d: %s", name, body, w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), "revisions") {
				t.Errorf("%s %v: expected the refusal to point at revisions, got %s", name, body, w.Body.String())
			}
		}

		var after string
		if err := db.QueryRow("SELECT title || '|' || body FROM proposals WHERE id = ?", id).Scan(&after); err != nil {
			t.Fatal(err)
		}
		if after != before {
			t.Errorf("%s: text moved from %q to %q", name, before, after)
		}
		var aiUse *string
		if err := db.QueryRow("SELECT ai_use FROM proposals WHERE id = ?", id).Scan(&aiUse); err != nil {
			t.Fatal(err)
		}
		if aiUse != nil {
			t.Errorf("%s: ai_use was written by a refused request: %q", name, *aiUse)
		}
	}
}

// The one thing the route is still for.
func TestUpdateProposal_AIAnswerStillUpdates(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "aianswerer", "member")
	nodeID := createTestNode(t, db, admin.ID, "AI Answerer", "ai-answerer", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	proposalID := seedStaleProposal(t, db, nodeID, admin.ID, "open", "voting", nil)

	r := authedRequest("PATCH", "/api/v1/proposals/"+proposalID, map[string]interface{}{"ai_use": "generated"}, adminToken)
	w := serveMux(t, db, "PATCH", "/api/v1/proposals/{id}", handler.UpdateProposal(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var aiUse *string
	if err := db.QueryRow("SELECT ai_use FROM proposals WHERE id = ?", proposalID).Scan(&aiUse); err != nil {
		t.Fatal(err)
	}
	if aiUse == nil || *aiUse != "generated" {
		t.Errorf("expected ai_use=generated, got %v", aiUse)
	}
	if st := stateOf(t, db, proposalID); st != "voting" {
		t.Errorf("expected state to stay voting, got %q", st)
	}
}

// An election's named author is a stand-in for the calendar (docs/adr/051)
// and may not reword the contest, as they may not withdraw it.
func TestCreateRevision_RefusesAnElection(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "electionreviser", "member")
	nodeID := createTestNode(t, db, admin.ID, "Election Reviser", "election-reviser", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	proposalID := createTestProposal(t, db, nodeID, admin.ID)
	if _, err := db.Exec("UPDATE proposals SET seats_contested = 2 WHERE id = ?", proposalID); err != nil {
		t.Fatal(err)
	}

	r := authedRequest("POST", "/api/v1/proposals/"+proposalID+"/revisions",
		map[string]interface{}{"title": "A friendlier contest", "change_note": "Reworded"}, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/proposals/{id}/revisions", handler.CreateRevision(db), r)
	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", w.Code, w.Body.String())
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM proposal_revisions WHERE proposal_id = ?", proposalID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("a refused revision left %d snapshot rows", n)
	}
}

// A revision is the only way a title is written after creation, so it keeps
// creation's rule: a proposal has one.
func TestCreateRevision_RefusesAnEmptyTitleOrNote(t *testing.T) {
	db := setupTestDB(t)
	author, token := createTestUser(t, db, "emptyreviser", "member")
	nodeID := createTestNode(t, db, author.ID, "Empty Reviser", "empty-reviser", "open")
	createTestMembership(t, db, author.ID, nodeID, "admin", "active")
	proposalID := createTestProposal(t, db, nodeID, author.ID)

	var before string
	if err := db.QueryRow("SELECT title FROM proposals WHERE id = ?", proposalID).Scan(&before); err != nil {
		t.Fatal(err)
	}

	for _, body := range []map[string]interface{}{
		{"title": "   ", "change_note": "Cleared it"},
		{"title": "A real title", "change_note": "   "},
	} {
		r := authedRequest("POST", "/api/v1/proposals/"+proposalID+"/revisions", body, token)
		w := serveMux(t, db, "POST", "/api/v1/proposals/{id}/revisions", handler.CreateRevision(db), r)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%v: expected 400, got %d: %s", body, w.Code, w.Body.String())
		}
	}

	var after string
	if err := db.QueryRow("SELECT title FROM proposals WHERE id = ?", proposalID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Errorf("title moved from %q to %q", before, after)
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM proposal_revisions WHERE proposal_id = ?", proposalID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("refused revisions left %d snapshot rows", n)
	}
}
