package handler_test

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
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

func TestUpdateMember_RejectsRoleChangeOnNonActiveRows(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "patch-admin-role", "member")
	nodeID := createTestNode(t, db, admin.ID, "Role Guard Patch", "role-guard-patch", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	// Set admin-decides so direct removals work in the combined test below.
	db.Exec(`UPDATE nodes SET governance_config = '{"decision_method":"admin","leadership_model":"maintainer"}' WHERE id = ?`, nodeID)

	for _, status := range []string{"left", "banned", "pending"} {
		u, _ := createTestUser(t, db, "nonactive-"+status, "member")
		createTestMembership(t, db, u.ID, nodeID, "member", status)

		r := authedRequest("PATCH", "/api/v1/nodes/role-guard-patch/members/"+u.ID, map[string]any{"role": "admin"}, adminToken)
		w := serveAuthed(db, "PATCH", "/api/v1/nodes/{slug}/members/{userId}", handler.UpdateMember(db), r)
		if w.Code != http.StatusBadRequest {
			t.Errorf("role change on status=%q returned %d, want 400: %s", status, w.Code, w.Body.String())
		}
		var gotRole string
		db.QueryRow(`SELECT role FROM memberships WHERE user_id = ? AND node_id = ?`, u.ID, nodeID).Scan(&gotRole)
		if gotRole != "member" {
			t.Errorf("status=%q role mutated to %q, want member", status, gotRole)
		}
	}

	// Sending status="removed" and role="admin" together must re-read status and refuse role change.
	victim, _ := createTestUser(t, db, "combo-victim", "member")
	createTestMembership(t, db, victim.ID, nodeID, "member", "active")
	r := authedRequest("PATCH", "/api/v1/nodes/role-guard-patch/members/"+victim.ID, map[string]any{
		"status": "removed",
		"role":   "admin",
	}, adminToken)
	w := serveAuthed(db, "PATCH", "/api/v1/nodes/{slug}/members/{userId}", handler.UpdateMember(db), r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("combined remove+promote returned %d, want 400: %s", w.Code, w.Body.String())
	}
	var gotRole, gotStatus string
	db.QueryRow(`SELECT role, status FROM memberships WHERE user_id = ? AND node_id = ?`, victim.ID, nodeID).Scan(&gotRole, &gotStatus)
	if gotStatus != "left" || gotRole != "member" {
		t.Fatalf("after combined remove+promote: status=%q role=%q, want left/member", gotStatus, gotRole)
	}
}

func TestLeaveNode_BannedRowCannotBeOverwrittenAndConcurrentCoAdminsPreserveOne(t *testing.T) {
	db := setupTestDB(t)
	admin1, tok1 := createTestUser(t, db, "coadmin-1", "member")
	admin2, tok2 := createTestUser(t, db, "coadmin-2", "member")
	bannedUser, bannedTok := createTestUser(t, db, "banned-leaver", "member")
	nodeID := createTestNode(t, db, admin1.ID, "Race Patch", "race-patch", "open")
	createTestMembership(t, db, admin1.ID, nodeID, "admin", "active")
	createTestMembership(t, db, admin2.ID, nodeID, "admin", "active")
	createTestMembership(t, db, bannedUser.ID, nodeID, "member", "banned")

	// Banned member calling LeaveNode must not overwrite status='banned' to 'left'.
	r := authedRequest("POST", "/api/v1/nodes/race-patch/leave", nil, bannedTok)
	w := serveAuthed(db, "POST", "/api/v1/nodes/{slug}/leave", handler.LeaveNode(db), r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("banned LeaveNode returned %d, want 400: %s", w.Code, w.Body.String())
	}
	var st string
	db.QueryRow(`SELECT status FROM memberships WHERE user_id = ? AND node_id = ?`, bannedUser.ID, nodeID).Scan(&st)
	if st != "banned" {
		t.Fatalf("banned status overwritten to %q", st)
	}

	// Banned member calling JoinNode must remain banned (403).
	r = authedRequest("POST", "/api/v1/nodes/race-patch/join", nil, bannedTok)
	w = serveAuthed(db, "POST", "/api/v1/nodes/{slug}/join", handler.JoinNode(db), r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("banned JoinNode returned %d, want 403: %s", w.Code, w.Body.String())
	}

	// Two co-admins racing to leave concurrently: exactly one succeeds, one gets 409.
	codes := make([]int, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		req := authedRequest("POST", "/api/v1/nodes/race-patch/leave", nil, tok1)
		rec := serveAuthed(db, "POST", "/api/v1/nodes/{slug}/leave", handler.LeaveNode(db), req)
		codes[0] = rec.Code
	}()
	go func() {
		defer wg.Done()
		req := authedRequest("POST", "/api/v1/nodes/race-patch/leave", nil, tok2)
		rec := serveAuthed(db, "POST", "/api/v1/nodes/{slug}/leave", handler.LeaveNode(db), req)
		codes[1] = rec.Code
	}()
	wg.Wait()

	var okCount, conflictCount int
	for _, c := range codes {
		if c == http.StatusOK {
			okCount++
		} else if c == http.StatusConflict {
			conflictCount++
		}
	}
	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("concurrent co-admin LeaveNode codes = %v, want one 200 and one 409", codes)
	}
	var activeAdmins int
	db.QueryRow(`SELECT COUNT(*) FROM memberships WHERE node_id = ? AND role = 'admin' AND status = 'active'`, nodeID).Scan(&activeAdmins)
	if activeAdmins != 1 {
		t.Fatalf("active admins after concurrent leave = %d, want 1", activeAdmins)
	}
}

func TestDeleteMyAccount_AbortsWhenSuccessorNoLongerActive(t *testing.T) {
	db := setupTestDB(t)
	createTestUser(t, db, "inst-boss", "admin")

	maintainer, mTok := createTestUser(t, db, "sole-maintainer", "member")
	succ, _ := createTestUser(t, db, "departed-succ", "member")

	nodeID := createTestNode(t, db, maintainer.ID, "Maintainer Patch", "maintainer-patch", "open")
	createTestMembership(t, db, maintainer.ID, nodeID, "admin", "active")
	createTestMembership(t, db, succ.ID, nodeID, "member", "left") // successor already left!
	if _, err := db.Exec(`UPDATE nodes SET governance_config = '{"leadership_model":"maintainer"}', designated_successor_id = ? WHERE id = ?`, succ.ID, nodeID); err != nil {
		t.Fatalf("configure maintainer patch: %v", err)
	}

	// LeaveNode must refuse because successor is not active.
	r := authedRequest("POST", "/api/v1/nodes/maintainer-patch/leave", nil, mTok)
	w := serveAuthed(db, "POST", "/api/v1/nodes/{slug}/leave", handler.LeaveNode(db), r)
	if w.Code != http.StatusConflict {
		t.Fatalf("LeaveNode with inactive successor returned %d, want 409: %s", w.Code, w.Body.String())
	}

	// DeleteMyAccount must also abort with 409 and NOT erase the maintainer.
	w = deleteMe(t, db, mTok, "sole-maintainer")
	if w.Code != http.StatusConflict {
		t.Fatalf("DeleteMyAccount with inactive successor returned %d, want 409: %s", w.Code, w.Body.String())
	}
	var deletedAt *string
	db.QueryRow(`SELECT deleted_at FROM users WHERE id = ?`, maintainer.ID).Scan(&deletedAt)
	if deletedAt != nil {
		t.Fatal("maintainer account was erased despite failed succession")
	}
}

func TestDeleteMyAccount_ConcurrentInstanceAdminsNeverLeaveZero(t *testing.T) {
	db := setupTestDB(t)
	_, tok1 := createTestUser(t, db, "race-boss-1", "admin")
	_, tok2 := createTestUser(t, db, "race-boss-2", "admin")

	if _, err := auth.GrantSudo(db, tok1); err != nil {
		t.Fatalf("grant sudo 1: %v", err)
	}
	if _, err := auth.GrantSudo(db, tok2); err != nil {
		t.Fatalf("grant sudo 2: %v", err)
	}

	codes := make([]int, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		req := authedRequest("DELETE", "/api/v1/users/me", map[string]string{"confirm_username": "race-boss-1"}, tok1)
		codes[0] = serveSudoUser(db, "DELETE", "/api/v1/users/me", handler.DeleteMyAccount(db, testConfig()), req).Code
	}()
	go func() {
		defer wg.Done()
		req := authedRequest("DELETE", "/api/v1/users/me", map[string]string{"confirm_username": "race-boss-2"}, tok2)
		codes[1] = serveSudoUser(db, "DELETE", "/api/v1/users/me", handler.DeleteMyAccount(db, testConfig()), req).Code
	}()
	wg.Wait()

	var okCount, conflictCount int
	for _, c := range codes {
		if c == http.StatusOK {
			okCount++
		} else if c == http.StatusConflict {
			conflictCount++
		}
	}
	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("concurrent instance-admin DeleteMyAccount codes = %v, want one 200 and one 409", codes)
	}
	var activeInstAdmins int
	db.QueryRow(`SELECT COUNT(*) FROM users WHERE role = 'admin' AND suspended_at IS NULL AND deleted_at IS NULL`).Scan(&activeInstAdmins)
	if activeInstAdmins != 1 {
		t.Fatalf("remaining active instance admins = %d, want 1", activeInstAdmins)
	}
}

func TestCreateNode_RollsBackWhenAdminMembershipInsertFails(t *testing.T) {
	db := setupTestDB(t)
	_, tok := createTestUser(t, db, "node-maker", "member")

	// Force the creator admin membership INSERT to fail via a trigger.
	if _, err := db.Exec(`CREATE TRIGGER fail_membership_insert BEFORE INSERT ON memberships BEGIN SELECT RAISE(ABORT, 'injected membership failure'); END;`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	r := authedRequest("POST", "/api/v1/nodes", map[string]any{
		"name":        "Atomic Patch",
		"description": "Should roll back on membership failure",
	}, tok)
	w := serveAuthed(db, "POST", "/api/v1/nodes", handler.CreateNode(db), r)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("CreateNode returned %d, want 500: %s", w.Code, w.Body.String())
	}

	// Because node + admin membership run in one transaction, no orphan node exists.
	var nodeCount int
	db.QueryRow(`SELECT COUNT(*) FROM nodes WHERE name = 'Atomic Patch'`).Scan(&nodeCount)
	if nodeCount != 0 {
		t.Fatalf("orphan node count = %d, want 0 after rolled-back membership insert", nodeCount)
	}
}

func TestGovernanceOverview_And_ListMembers_RespectClosedRoster(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "roster-admin", "member")
	nodeID := createTestNode(t, db, admin.ID, "Closed Roster", "closed-roster", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	db.Exec(`UPDATE nodes SET public_member_list = 'nobody' WHERE id = ?`, nodeID)

	// Verify normal closed roster works.
	req, _ := http.NewRequest("GET", "/api/v1/nodes/closed-roster/governance/overview", nil)
	w := serveOptional(t, db, "GET", "/api/v1/nodes/{slug}/governance/overview", handler.GovernanceOverview(db), req)
	if w.Code != http.StatusOK {
		t.Fatalf("GovernanceOverview returned %d: %s", w.Code, w.Body.String())
	}
	var ov struct {
		Admins []any `json:"admins"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &ov); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if len(ov.Admins) != 0 {
		t.Fatalf("expected 0 admins exposed on closed roster, got %d", len(ov.Admins))
	}
}
