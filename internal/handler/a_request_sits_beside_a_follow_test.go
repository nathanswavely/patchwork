package handler_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// A membership request sits beside a follow instead of replacing it
// (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md).
//
// Found in use: a person following a patch asked to join, and the Follow
// control vanished. Asking had rewritten their follower row into a pending
// one, so they stopped following while they waited, and a withdrawal or a
// rejection set the row to 'left' and never gave the follow back.

type besideRow struct {
	role, status string
	requested    sql.NullString
	message      sql.NullString
}

func readBeside(t *testing.T, db *database.DB, userID, nodeID string) besideRow {
	t.Helper()
	var r besideRow
	if err := db.QueryRow(
		"SELECT role, status, requested_at, join_message FROM memberships WHERE user_id = ? AND node_id = ?",
		userID, nodeID,
	).Scan(&r.role, &r.status, &r.requested, &r.message); err != nil {
		t.Fatalf("read membership: %v", err)
	}
	return r
}

func besideJoin(t *testing.T, db *database.DB, slug, token string, body map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("POST", "/api/v1/nodes/"+slug+"/join", body, token)
	return serveMux(t, db, "POST", "/api/v1/nodes/{slug}/join", handler.JoinNode(db), r)
}

func besideLeave(t *testing.T, db *database.DB, slug, token string) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("POST", "/api/v1/nodes/"+slug+"/leave", nil, token)
	return serveMux(t, db, "POST", "/api/v1/nodes/{slug}/leave", handler.LeaveNode(db), r)
}

func besideQueue(t *testing.T, db *database.DB, slug, adminToken string) (count int, items []interface{}) {
	t.Helper()
	r := authedRequest("GET", "/api/v1/nodes/"+slug+"/members?status=pending", nil, adminToken)
	w := serveMux(t, db, "GET", "/api/v1/nodes/{slug}/members", handler.ListMembers(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("queue: %d %s", w.Code, w.Body.String())
	}
	res := decodeJSON(t, w)
	items, _ = res["items"].([]interface{})
	return int(res["member_count"].(float64)), items
}

// besideFixture is an approval-required patch, its admin, and a follower.
type besideFixture struct {
	nodeID, slug           string
	adminToken             string
	followerID, followerTk string
}

func newBesideFixture(t *testing.T, db *database.DB, prefix string) besideFixture {
	t.Helper()
	admin, adminToken := createTestUser(t, db, prefix+"-admin", "member")
	slug := prefix + "-patch"
	nodeID := createTestNode(t, db, admin.ID, "Beside "+prefix, slug, "approval_required")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	follower, followerTk := createTestUser(t, db, prefix+"-follower", "member")
	if w := besideJoin(t, db, slug, followerTk, map[string]string{"role": "follower"}); w.Code != http.StatusCreated {
		t.Fatalf("follow: %d %s", w.Code, w.Body.String())
	}
	return besideFixture{nodeID: nodeID, slug: slug, adminToken: adminToken, followerID: follower.ID, followerTk: followerTk}
}

func (f besideFixture) ask(t *testing.T, db *database.DB) {
	t.Helper()
	w := besideJoin(t, db, f.slug, f.followerTk, map[string]string{"message": "I print the flyers."})
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"pending"`) {
		t.Fatalf("ask: %d %s", w.Code, w.Body.String())
	}
}

func TestAFollowerWhoAsksIsStillFollowing(t *testing.T) {
	db := setupTestDB(t)
	f := newBesideFixture(t, db, "bs1")
	f.ask(t, db)

	row := readBeside(t, db, f.followerID, f.nodeID)
	if row.role != "follower" || row.status != "active" {
		t.Errorf("asking rewrote the follow: role=%q status=%q", row.role, row.status)
	}
	if !row.requested.Valid || !row.message.Valid {
		t.Errorf("the request was not recorded beside the follow: requested_at=%v message=%v", row.requested, row.message)
	}

	// The admin's queue finds the request even though the row is an
	// active follower row, and counts it as one request.
	count, items := besideQueue(t, db, f.slug, f.adminToken)
	if count != 1 || len(items) != 1 {
		t.Fatalf("queue: count=%d items=%d, want 1 and 1", count, len(items))
	}
	if msg := items[0].(map[string]interface{})["join_message"]; msg != "I print the flyers." {
		t.Errorf("the queue lost the join note: %v", msg)
	}

	// Asking twice is still a conflict, and so is following again.
	if w := besideJoin(t, db, f.slug, f.followerTk, nil); w.Code != http.StatusConflict {
		t.Errorf("a second request: %d, want 409", w.Code)
	}
	if w := besideJoin(t, db, f.slug, f.followerTk, map[string]string{"role": "follower"}); w.Code != http.StatusConflict {
		t.Errorf("following again: %d, want 409", w.Code)
	}
}

func TestMyMembershipsSaysAFollowerHasAsked(t *testing.T) {
	db := setupTestDB(t)
	f := newBesideFixture(t, db, "bs2")
	f.ask(t, db)

	r := authedRequest("GET", "/api/v1/users/me/memberships", nil, f.followerTk)
	w := serveMux(t, db, "GET", "/api/v1/users/me/memberships", handler.ListMyMemberships(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("me/memberships: %d %s", w.Code, w.Body.String())
	}
	items, _ := decodeJSON(t, w)["items"].([]interface{})
	if len(items) != 1 {
		t.Fatalf("expected one row, got %d", len(items))
	}
	m := items[0].(map[string]interface{})
	if m["role"] != "follower" || m["status"] != "active" || m["requested"] != true {
		t.Errorf("want follower/active/requested, got role=%v status=%v requested=%v", m["role"], m["status"], m["requested"])
	}
}

func TestWithdrawingLeavesTheFollowerFollowing(t *testing.T) {
	db := setupTestDB(t)
	f := newBesideFixture(t, db, "bs3")
	f.ask(t, db)

	if w := withdraw(t, db, f.slug, f.followerTk); w.Code != http.StatusOK {
		t.Fatalf("withdraw: %d %s", w.Code, w.Body.String())
	}
	row := readBeside(t, db, f.followerID, f.nodeID)
	if row.role != "follower" || row.status != "active" {
		t.Errorf("withdrawing took the follow too: role=%q status=%q", row.role, row.status)
	}
	if row.requested.Valid || row.message.Valid {
		t.Errorf("the request outlived its withdrawal: requested_at=%v message=%v", row.requested, row.message)
	}
	if count, _ := besideQueue(t, db, f.slug, f.adminToken); count != 0 {
		t.Errorf("queue still holds %d after withdrawal", count)
	}
	// And they can ask again.
	f.ask(t, db)
}

func TestARejectedFollowerIsStillFollowing(t *testing.T) {
	db := setupTestDB(t)
	f := newBesideFixture(t, db, "bs4")
	f.ask(t, db)

	answerRequest(t, db, f.slug, f.followerID, "left", f.adminToken)
	row := readBeside(t, db, f.followerID, f.nodeID)
	if row.role != "follower" || row.status != "active" || row.requested.Valid {
		t.Errorf("rejection should end only the request: role=%q status=%q requested=%v", row.role, row.status, row.requested)
	}
}

func TestAnApprovedFollowerIsAMember(t *testing.T) {
	db := setupTestDB(t)
	f := newBesideFixture(t, db, "bs5")
	f.ask(t, db)

	answerRequest(t, db, f.slug, f.followerID, "active", f.adminToken)
	row := readBeside(t, db, f.followerID, f.nodeID)
	if row.role != "member" || row.status != "active" || row.requested.Valid || row.message.Valid {
		t.Errorf("approval: role=%q status=%q requested=%v message=%v", row.role, row.status, row.requested, row.message)
	}

	// A Withdraw from a page loaded before the approval finds nothing to
	// withdraw and resigns nothing (docs/adr/088's stale page).
	if w := withdraw(t, db, f.slug, f.followerTk); w.Code != http.StatusBadRequest {
		t.Errorf("stale withdraw: %d, want 400", w.Code)
	}
	if row := readBeside(t, db, f.followerID, f.nodeID); row.role != "member" || row.status != "active" {
		t.Errorf("a stale withdraw changed the membership: %q/%q", row.role, row.status)
	}
}

func TestUnfollowingKeepsTheRequest(t *testing.T) {
	db := setupTestDB(t)
	f := newBesideFixture(t, db, "bs6")
	f.ask(t, db)

	if w := besideLeave(t, db, f.slug, f.followerTk); w.Code != http.StatusOK {
		t.Fatalf("unfollow: %d %s", w.Code, w.Body.String())
	}
	row := readBeside(t, db, f.followerID, f.nodeID)
	if row.status != "pending" || !row.requested.Valid || !row.message.Valid {
		t.Errorf("unfollowing should leave the request standing alone: status=%q requested=%v message=%v", row.status, row.requested, row.message)
	}
	if count, _ := besideQueue(t, db, f.slug, f.adminToken); count != 1 {
		t.Errorf("queue: %d, want the request still there", count)
	}
	// And the plain pending row still withdraws to nothing.
	if w := withdraw(t, db, f.slug, f.followerTk); w.Code != http.StatusOK {
		t.Fatalf("withdraw: %d %s", w.Code, w.Body.String())
	}
	if row := readBeside(t, db, f.followerID, f.nodeID); row.status != "left" || row.requested.Valid {
		t.Errorf("withdraw from a pending row: status=%q requested=%v", row.status, row.requested)
	}
}

func TestARequesterCanFollowWhileTheyWait(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "bs7-admin", "member")
	nodeID := createTestNode(t, db, admin.ID, "Beside 7", "bs7-patch", "approval_required")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	asker, askerTk := createTestUser(t, db, "bs7-asker", "member")

	if w := besideJoin(t, db, "bs7-patch", askerTk, nil); w.Code != http.StatusCreated {
		t.Fatalf("ask: %d %s", w.Code, w.Body.String())
	}
	if row := readBeside(t, db, asker.ID, nodeID); row.status != "pending" || !row.requested.Valid {
		t.Fatalf("a request with no standing: status=%q requested=%v", row.status, row.requested)
	}

	// Following used to be a 409 here.
	if w := besideJoin(t, db, "bs7-patch", askerTk, map[string]string{"role": "follower"}); w.Code != http.StatusCreated {
		t.Fatalf("follow while waiting: %d %s", w.Code, w.Body.String())
	}
	row := readBeside(t, db, asker.ID, nodeID)
	if row.role != "follower" || row.status != "active" || !row.requested.Valid {
		t.Errorf("follow should sit beside the request: role=%q status=%q requested=%v", row.role, row.status, row.requested)
	}
	if count, _ := besideQueue(t, db, "bs7-patch", adminToken); count != 1 {
		t.Errorf("queue: %d, want 1", count)
	}
}

// A pending row written before requested_at existed is still a request.
func TestAPendingRowWithoutTheColumnIsStillARequest(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "bs8-admin", "member")
	nodeID := createTestNode(t, db, admin.ID, "Beside 8", "bs8-patch", "approval_required")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	old, oldTk := createTestUser(t, db, "bs8-old", "member")
	createTestMembership(t, db, old.ID, nodeID, "member", "pending")

	if count, _ := besideQueue(t, db, "bs8-patch", adminToken); count != 1 {
		t.Errorf("queue: %d, want the old pending row", count)
	}
	if w := withdraw(t, db, "bs8-patch", oldTk); w.Code != http.StatusOK {
		t.Errorf("withdraw an old pending row: %d %s", w.Code, w.Body.String())
	}
}

// A stale requested_at on a row that has since gone is not a request.
func TestARequestedAtOnALeftRowIsNotARequest(t *testing.T) {
	db := setupTestDB(t)
	f := newBesideFixture(t, db, "bs9")
	if _, err := db.Exec("UPDATE memberships SET status = 'left', requested_at = '2026-01-01T00:00:00.000Z' WHERE user_id = ? AND node_id = ?", f.followerID, f.nodeID); err != nil {
		t.Fatal(err)
	}
	if count, _ := besideQueue(t, db, f.slug, f.adminToken); count != 0 {
		t.Errorf("queue: %d, want 0", count)
	}
}

func TestBanningAFollowerEndsTheirRequest(t *testing.T) {
	db := setupTestDB(t)
	f := newBesideFixture(t, db, "bs10")
	f.ask(t, db)

	answerRequest(t, db, f.slug, f.followerID, "banned", f.adminToken)
	row := readBeside(t, db, f.followerID, f.nodeID)
	if row.status != "banned" || row.requested.Valid || row.message.Valid {
		t.Errorf("ban: status=%q requested=%v message=%v", row.status, row.requested, row.message)
	}
	if count, _ := besideQueue(t, db, f.slug, f.adminToken); count != 0 {
		t.Errorf("queue: %d, want 0 after the ban", count)
	}
}

func TestInvitingAFollowerWhoAskedPointsAtTheRequest(t *testing.T) {
	db := setupTestDB(t)
	f := newBesideFixture(t, db, "bs11")
	f.ask(t, db)

	w := invite(t, db, f.slug, "bs11-follower", f.adminToken)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "approve their request") {
		t.Errorf("invite: %d %s, want 409 pointing at the request", w.Code, w.Body.String())
	}
}
