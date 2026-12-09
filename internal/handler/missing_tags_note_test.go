package handler_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// A suggestion can name a word the list lacks
// (docs/adr/2026-12-09-a-suggestion-can-name-a-word-the-list-lacks.md): a
// note for the reviewer, never a tag.

func missingTagsOf(t *testing.T, db *database.DB, nodeID string) string {
	t.Helper()
	var note string
	if err := db.QueryRow(`SELECT missing_tags FROM nodes WHERE id = ?`, nodeID).Scan(&note); err != nil {
		t.Fatalf("read missing_tags: %v", err)
	}
	return note
}

func queuedMissingTags(t *testing.T, db *database.DB, adminToken, nodeID string) string {
	t.Helper()
	r := authedRequest("GET", "/api/v1/admin/submissions", nil, adminToken)
	w := serveAdminMux(t, db, "GET", "/api/v1/admin/submissions", handler.ListSubmissions(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("list submissions: %d %s", w.Code, w.Body.String())
	}
	var resp struct {
		Items []struct {
			ID          string `json:"id"`
			MissingTags string `json:"missing_tags"`
		} `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode submissions: %v", err)
	}
	for _, it := range resp.Items {
		if it.ID == nodeID {
			return it.MissingTags
		}
	}
	t.Fatalf("submission %s not in the queue", nodeID)
	return ""
}

// The note reaches the reviewer as written, coins nothing, and is gone once
// the review ends.
func TestMissingTagsNoteReachesTheReviewerAndCoinsNothing(t *testing.T) {
	db := setupTestDB(t)
	_, token := createTestUser(t, db, "suggester", "member")
	_, adminToken := createTestUser(t, db, "siteadmin", "admin")

	w, id := submitSuggestion(t, db, token, map[string]interface{}{
		"name": "Risograph Club", "missing_tags": "  risograph, zines  ",
	})
	if w.Code != http.StatusCreated || id == "" {
		t.Fatalf("submit: %d %s", w.Code, w.Body.String())
	}
	if got := queuedMissingTags(t, db, adminToken, id); got != "risograph, zines" {
		t.Errorf("queue missing_tags = %q, want the trimmed note", got)
	}
	var tags int
	if err := db.QueryRow(`SELECT COUNT(*) FROM tags WHERE name IN ('risograph','zines','risograph, zines')`).Scan(&tags); err != nil {
		t.Fatalf("count tags: %v", err)
	}
	if tags != 0 {
		t.Errorf("tags rows coined by a note: %d, want 0", tags)
	}

	if w := reviewSubmission(t, db, adminToken, id, map[string]interface{}{"action": "approve"}); w.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", w.Code, w.Body.String())
	}
	if got := missingTagsOf(t, db, id); got != "" {
		t.Errorf("missing_tags after approval = %q, want cleared", got)
	}

	_, id2 := submitSuggestion(t, db, token, map[string]interface{}{
		"name": "Letterpress Corner", "missing_tags": "letterpress",
	})
	if w := reviewSubmission(t, db, adminToken, id2, map[string]interface{}{"action": "reject"}); w.Code != http.StatusOK {
		t.Fatalf("reject: %d %s", w.Code, w.Body.String())
	}
	if got := missingTagsOf(t, db, id2); got != "" {
		t.Errorf("missing_tags after rejection = %q, want cleared", got)
	}
}

// An unknown name in tags is still a 400: the note is the only way a word
// the list lacks travels, so a typo in the picker's field never becomes one.
func TestUnknownTagIsStillRefusedBesideTheNote(t *testing.T) {
	db := setupTestDB(t)
	_, token := createTestUser(t, db, "suggester", "member")
	w, _ := submitSuggestion(t, db, token, map[string]interface{}{
		"name": "Typo Hall", "tags": []string{"visualarts"}, "missing_tags": "visual arts",
	})
	if w.Code != http.StatusBadRequest || !bodyContains(w.Body.Bytes(), "unknown tag: visualarts") {
		t.Errorf("unknown tag: got %d %s, want 400", w.Code, w.Body.String())
	}
}

func TestMissingTagsNoteIsBounded(t *testing.T) {
	db := setupTestDB(t)
	_, token := createTestUser(t, db, "suggester", "member")
	w, _ := submitSuggestion(t, db, token, map[string]interface{}{
		"name": "Long Note Hall", "missing_tags": strings.Repeat("ø", 201),
	})
	if w.Code != http.StatusBadRequest {
		t.Errorf("201-character note: got %d, want 400", w.Code)
	}
	w, _ = submitSuggestion(t, db, token, map[string]interface{}{
		"name": "Just Right Hall", "missing_tags": strings.Repeat("ø", 200),
	})
	if w.Code != http.StatusCreated {
		t.Errorf("200-character note: got %d %s, want 201", w.Code, w.Body.String())
	}
}

// A listing that publishes at once has no reviewer, so it keeps no note.
func TestMissingTagsNoteIsNotKeptWhereNobodyReviews(t *testing.T) {
	db := setupTestDB(t)
	user, token := createTestUser(t, db, "trusted", "member")
	if _, err := db.Exec(`UPDATE users SET trusted_contributor = 1 WHERE id = ?`, user.ID); err != nil {
		t.Fatal(err)
	}
	w, id := submitSuggestion(t, db, token, map[string]interface{}{
		"name": "Published Now", "missing_tags": "risograph",
	})
	if w.Code != http.StatusCreated || id == "" {
		t.Fatalf("submit: %d %s", w.Code, w.Body.String())
	}
	if got := missingTagsOf(t, db, id); got != "" {
		t.Errorf("missing_tags on a published listing = %q, want empty", got)
	}
}
