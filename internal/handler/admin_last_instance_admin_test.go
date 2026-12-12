package handler_test

import (
	"net/http"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

func TestUpdateUser_LastInstanceAdminGuard(t *testing.T) {
	db := setupTestDB(t)
	soleAdmin, soleToken := createTestUser(t, db, "sole-inst-admin", "admin")

	// Also seed a suspended admin and a deleted admin — neither counts as an
	// active instance admin that can take over.
	suspAdmin, _ := createTestUser(t, db, "susp-inst-admin", "admin")
	if _, err := db.Exec(`UPDATE users SET suspended_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ?`, suspAdmin.ID); err != nil {
		t.Fatalf("suspend admin: %v", err)
	}
	delAdmin, _ := createTestUser(t, db, "del-inst-admin", "admin")
	if _, err := db.Exec(`UPDATE users SET deleted_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ?`, delAdmin.ID); err != nil {
		t.Fatalf("delete admin: %v", err)
	}

	// Refuses demoting the last active instance admin.
	r := authedRequest("PATCH", "/api/v1/admin/users/"+soleAdmin.ID, map[string]any{"role": "member"}, soleToken)
	w := serveAdmin(db, "PATCH", "/api/v1/admin/users/{id}", handler.UpdateUser(db), r)
	if w.Code != http.StatusConflict {
		t.Fatalf("demote sole instance admin returned %d, want 409: %s", w.Code, w.Body.String())
	}

	// Refuses suspending the last active instance admin.
	r = authedRequest("PATCH", "/api/v1/admin/users/"+soleAdmin.ID, map[string]any{"suspended_at": "now"}, soleToken)
	w = serveAdmin(db, "PATCH", "/api/v1/admin/users/{id}", handler.UpdateUser(db), r)
	if w.Code != http.StatusConflict {
		t.Fatalf("suspend sole instance admin returned %d, want 409: %s", w.Code, w.Body.String())
	}

	// Adding a second active instance admin lifts the floor for one of them.
	secondAdmin, secondToken := createTestUser(t, db, "second-inst-admin", "admin")
	r = authedRequest("PATCH", "/api/v1/admin/users/"+soleAdmin.ID, map[string]any{"role": "member"}, secondToken)
	w = serveAdmin(db, "PATCH", "/api/v1/admin/users/{id}", handler.UpdateUser(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("demote first admin with second present returned %d, want 200: %s", w.Code, w.Body.String())
	}

	// Now secondAdmin is the last active instance admin and cannot be suspended or demoted.
	r = authedRequest("PATCH", "/api/v1/admin/users/"+secondAdmin.ID, map[string]any{"suspended_at": "now"}, secondToken)
	w = serveAdmin(db, "PATCH", "/api/v1/admin/users/{id}", handler.UpdateUser(db), r)
	if w.Code != http.StatusConflict {
		t.Fatalf("suspend remaining sole admin returned %d, want 409: %s", w.Code, w.Body.String())
	}
}
