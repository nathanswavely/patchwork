package handler_test

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// An invitation sits beside a follow instead of being refused by it
// (docs/adr/2026-12-02-an-invitation-sits-beside-a-follow.md).
//
// docs/adr/117 refuses promoting a follower and tells the admin to invite
// them instead, and InviteMember answered that invitation with "already in
// this patch". The advice could not be followed. These hold the shape that
// replaced it: the follower is invited without losing the follow, declining
// or a rescind leaves them following, and accepting makes them a member.

type invitedRow struct {
	role, status string
	invitedAt    sql.NullString
	invitedBy    sql.NullString
	joinedAt     string
}

func readInvited(t *testing.T, db *database.DB, userID, nodeID string) invitedRow {
	t.Helper()
	var r invitedRow
	if err := db.QueryRow(
		"SELECT role, status, invited_at, invited_by, joined_at FROM memberships WHERE user_id = ? AND node_id = ?",
		userID, nodeID,
	).Scan(&r.role, &r.status, &r.invitedAt, &r.invitedBy, &r.joinedAt); err != nil {
		t.Fatalf("read membership: %v", err)
	}
	return r
}

// followerFixture is a patch of the given policy with one admin and one
// follower, the follower having followed through the ordinary route.
type followerFixture struct {
	nodeID, slug         string
	adminID, adminToken  string
	followerID, follower string
	followerToken        string
}

func newFollowerFixture(t *testing.T, db *database.DB, prefix, policy string) followerFixture {
	t.Helper()
	admin, adminToken := createTestUser(t, db, prefix+"-admin", "member")
	slug := prefix + "-patch"
	nodeID := createTestNode(t, db, admin.ID, "Invite "+prefix, slug, policy)
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	fol, folToken := createTestUser(t, db, prefix+"-follower", "member")
	if w := besideJoin(t, db, slug, folToken, map[string]string{"role": "follower"}); w.Code != http.StatusCreated {
		t.Fatalf("follow: %d %s", w.Code, w.Body.String())
	}
	return followerFixture{
		nodeID: nodeID, slug: slug,
		adminID: admin.ID, adminToken: adminToken,
		followerID: fol.ID, follower: fol.Username, followerToken: folToken,
	}
}

func myInvitations(t *testing.T, db *database.DB, token string) []map[string]interface{} {
	t.Helper()
	r := authedRequest("GET", "/api/v1/users/me/invitations", nil, token)
	w := serveMux(t, db, "GET", "/api/v1/users/me/invitations", handler.ListMyInvitations(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("invitations: %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Items []map[string]interface{} `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Items
}

func followerCount(t *testing.T, db *database.DB, nodeID string) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM memberships WHERE node_id = ? AND role = 'follower' AND status = 'active'", nodeID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The case ADR 117 sends an admin to: the dropdown refuses, and the
// invitation it points at now lands.
func TestAFollowerTheDropdownRefusesCanBeInvited(t *testing.T) {
	db := setupTestDB(t)
	f := newFollowerFixture(t, db, "ibf-117", "approval_required")

	r := authedRequest("PATCH", "/api/v1/nodes/"+f.slug+"/members/"+f.followerID, map[string]string{"role": "member"}, f.adminToken)
	w := serveMux(t, db, "PATCH", "/api/v1/nodes/{slug}/members/{userId}", handler.UpdateMember(db), r)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "invite them") {
		t.Fatalf("promotion: expected the 409 that says to invite, got %d %s", w.Code, w.Body.String())
	}

	before := readInvited(t, db, f.followerID, f.nodeID)
	if w := invite(t, db, f.slug, f.follower, f.adminToken); w.Code != http.StatusCreated {
		t.Fatalf("invite a follower: expected 201, got %d %s", w.Code, w.Body.String())
	}
	row := readInvited(t, db, f.followerID, f.nodeID)
	if row.role != "follower" || row.status != "active" {
		t.Errorf("the follow must stay: got %s/%s", row.role, row.status)
	}
	if !row.invitedAt.Valid || row.invitedBy.String != f.adminID {
		t.Errorf("invitation not recorded beside the follow: invited_at=%v invited_by=%v", row.invitedAt, row.invitedBy)
	}
	if row.joinedAt != before.joinedAt {
		t.Errorf("joined_at is the day they followed and must not move: %s -> %s", before.joinedAt, row.joinedAt)
	}
	if n := followerCount(t, db, f.nodeID); n != 1 {
		t.Errorf("follower count moved to %d", n)
	}
	var detail string
	if err := db.QueryRow("SELECT metadata FROM audit_log WHERE user_id = ? AND action = 'membership.invite'", f.adminID).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(detail, `"from":"follower"`) {
		t.Errorf("audit should say the invitation went to a follower, got %s", detail)
	}

	// Asked once is asked.
	if w := invite(t, db, f.slug, f.follower, f.adminToken); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "already invited") {
		t.Errorf("second invite: expected 409 already invited, got %d %s", w.Code, w.Body.String())
	}
}

// Both readers of an open invitation find the follower's, and say it sits
// beside a follow. me/nodes still serves the row as a follow.
func TestAFollowersInvitationIsListedBesideTheFollow(t *testing.T) {
	db := setupTestDB(t)
	f := newFollowerFixture(t, db, "ibf-list", "invite_only")
	if w := invite(t, db, f.slug, f.follower, f.adminToken); w.Code != http.StatusCreated {
		t.Fatalf("invite: %d %s", w.Code, w.Body.String())
	}

	items := myInvitations(t, db, f.followerToken)
	if len(items) != 1 || items[0]["node_slug"] != f.slug || items[0]["status"] != "invited" || items[0]["following"] != true {
		t.Errorf("users/me/invitations: expected one invitation marked following, got %v", items)
	}
	if items[0]["invited_at"] == "" {
		t.Error("invited_at is blank")
	}

	payload := membersPayload(t, db, "/api/v1/nodes/"+f.slug+"/members", f.adminToken)
	invited, _ := payload["invited"].([]interface{})
	if len(invited) != 1 {
		t.Fatalf("admin's invited list: expected 1, got %v", payload["invited"])
	}
	if p := invited[0].(map[string]interface{}); p["user_id"] != f.followerID || p["following"] != true {
		t.Errorf("admin's invited list: expected the follower marked following, got %v", p)
	}

	found := false
	for _, m := range myNodes(t, db, f.followerToken) {
		if m["node_slug"] == f.slug {
			found = true
			if m["role"] != "follower" || m["status"] != "active" {
				t.Errorf("me/nodes: expected the follow, got %v/%v", m["role"], m["status"])
			}
		}
	}
	if !found {
		t.Error("me/nodes lost the follow")
	}
}

// Declining answers the invitation and nothing else.
func TestDecliningLeavesThemFollowing(t *testing.T) {
	db := setupTestDB(t)
	f := newFollowerFixture(t, db, "ibf-decline", "invite_only")
	if w := invite(t, db, f.slug, f.follower, f.adminToken); w.Code != http.StatusCreated {
		t.Fatalf("invite: %d %s", w.Code, w.Body.String())
	}
	if w := answerInvitation(t, db, f.slug, "decline", f.followerToken); w.Code != http.StatusOK {
		t.Fatalf("decline: %d %s", w.Code, w.Body.String())
	}
	row := readInvited(t, db, f.followerID, f.nodeID)
	if row.role != "follower" || row.status != "active" || row.invitedAt.Valid || row.invitedBy.Valid {
		t.Errorf("expected a plain follow, got %s/%s invited_at=%v invited_by=%v", row.role, row.status, row.invitedAt, row.invitedBy)
	}
	if items := myInvitations(t, db, f.followerToken); len(items) != 0 {
		t.Errorf("the invitation outlived the decline: %v", items)
	}
	if n := auditCount(t, db, f.followerID, "membership.decline_invite"); n != 1 {
		t.Errorf("expected 1 decline audit row, got %d", n)
	}
	// And can be asked again.
	if w := invite(t, db, f.slug, f.follower, f.adminToken); w.Code != http.StatusCreated {
		t.Errorf("re-invite after a decline: expected 201, got %d %s", w.Code, w.Body.String())
	}
}

// A rescind is the admin's decline, and is no quieter a way to unfollow
// somebody.
func TestRescindingLeavesThemFollowing(t *testing.T) {
	db := setupTestDB(t)
	f := newFollowerFixture(t, db, "ibf-rescind", "invite_only")
	if w := invite(t, db, f.slug, f.follower, f.adminToken); w.Code != http.StatusCreated {
		t.Fatalf("invite: %d %s", w.Code, w.Body.String())
	}
	if w := rescind(t, db, f.slug, f.followerID, f.adminToken); w.Code != http.StatusOK {
		t.Fatalf("rescind: %d %s", w.Code, w.Body.String())
	}
	row := readInvited(t, db, f.followerID, f.nodeID)
	if row.role != "follower" || row.status != "active" || row.invitedAt.Valid {
		t.Errorf("expected a plain follow, got %s/%s invited_at=%v", row.role, row.status, row.invitedAt)
	}
	// With nothing open, there is nothing more to rescind: the follow is
	// not reachable through this route.
	if w := rescind(t, db, f.slug, f.followerID, f.adminToken); w.Code != http.StatusNotFound {
		t.Errorf("rescind with no invitation: expected 404, got %d", w.Code)
	}
	if n := followerCount(t, db, f.nodeID); n != 1 {
		t.Errorf("follower count is %d after a rescind", n)
	}
}

// Accepting, by either button, makes the follower a member on the same row,
// and on an approval-required patch that is not a request: the admin
// already asked.
func TestAcceptingMakesTheFollowerAMember(t *testing.T) {
	for _, via := range []string{"accept", "join"} {
		t.Run(via, func(t *testing.T) {
			db := setupTestDB(t)
			f := newFollowerFixture(t, db, "ibf-acc-"+via, "approval_required")
			rowID := ""
			if err := db.QueryRow("SELECT id FROM memberships WHERE user_id = ? AND node_id = ?", f.followerID, f.nodeID).Scan(&rowID); err != nil {
				t.Fatal(err)
			}
			if w := invite(t, db, f.slug, f.follower, f.adminToken); w.Code != http.StatusCreated {
				t.Fatalf("invite: %d %s", w.Code, w.Body.String())
			}
			// They followed a while ago; the test runs inside one
			// millisecond otherwise, and could not see joined_at move.
			if _, err := db.Exec("UPDATE memberships SET joined_at = '2026-01-01T00:00:00.000Z' WHERE id = ?", rowID); err != nil {
				t.Fatal(err)
			}
			before := readInvited(t, db, f.followerID, f.nodeID)

			if via == "accept" {
				if w := answerInvitation(t, db, f.slug, "accept", f.followerToken); w.Code != http.StatusOK {
					t.Fatalf("accept: %d %s", w.Code, w.Body.String())
				}
			} else {
				w := besideJoin(t, db, f.slug, f.followerToken, nil)
				if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"active"`) {
					t.Fatalf("Become a member while invited: expected 201 active, got %d %s", w.Code, w.Body.String())
				}
			}

			row := readInvited(t, db, f.followerID, f.nodeID)
			if row.role != "member" || row.status != "active" || row.invitedAt.Valid || row.invitedBy.Valid {
				t.Errorf("expected member/active with the invitation cleared, got %s/%s invited_at=%v invited_by=%v",
					row.role, row.status, row.invitedAt, row.invitedBy)
			}
			if row.joinedAt == before.joinedAt {
				t.Error("joined_at should move to the day they became a member")
			}
			var id string
			if err := db.QueryRow("SELECT id FROM memberships WHERE user_id = ? AND node_id = ?", f.followerID, f.nodeID).Scan(&id); err != nil {
				t.Fatal(err)
			}
			if id != rowID {
				t.Errorf("expected the same row, got %s (was %s)", id, rowID)
			}
			if n := auditCount(t, db, f.followerID, "membership.accept_invite"); n != 1 {
				t.Errorf("expected one accept_invite audit row, got %d", n)
			}
			if n := auditCount(t, db, f.followerID, "membership.request"); n != 0 {
				t.Errorf("an invited follower pressing Become a member asked instead of accepting")
			}
		})
	}
}

// Unfollowing does not answer the invitation, and following does not need
// one answered: each verb ends or starts the one thing it names.
func TestUnfollowingKeepsTheInvitationAndFollowingKeepsItToo(t *testing.T) {
	db := setupTestDB(t)
	f := newFollowerFixture(t, db, "ibf-unfollow", "invite_only")
	if w := invite(t, db, f.slug, f.follower, f.adminToken); w.Code != http.StatusCreated {
		t.Fatalf("invite: %d %s", w.Code, w.Body.String())
	}
	invitedAt := readInvited(t, db, f.followerID, f.nodeID).invitedAt.String

	if w := besideLeave(t, db, f.slug, f.followerToken); w.Code != http.StatusOK {
		t.Fatalf("unfollow: %d %s", w.Code, w.Body.String())
	}
	row := readInvited(t, db, f.followerID, f.nodeID)
	if row.status != "invited" || row.role != "member" || row.invitedAt.String != invitedAt {
		t.Errorf("unfollowing should leave the invitation in its no-standing shape, got %s/%s invited_at=%v", row.role, row.status, row.invitedAt)
	}
	if n := followerCount(t, db, f.nodeID); n != 0 {
		t.Errorf("still counted as a follower: %d", n)
	}
	if items := myInvitations(t, db, f.followerToken); len(items) != 1 || items[0]["following"] != false {
		t.Errorf("expected the invitation, not following, got %v", items)
	}

	// Following again puts the follow back beside it.
	if w := besideJoin(t, db, f.slug, f.followerToken, map[string]string{"role": "follower"}); w.Code != http.StatusCreated {
		t.Fatalf("follow while invited: %d %s", w.Code, w.Body.String())
	}
	row = readInvited(t, db, f.followerID, f.nodeID)
	if row.role != "follower" || row.status != "active" || row.invitedAt.String != invitedAt {
		t.Errorf("expected follower with the same invitation, got %s/%s invited_at=%v", row.role, row.status, row.invitedAt)
	}
	if items := myInvitations(t, db, f.followerToken); len(items) != 1 || items[0]["following"] != true {
		t.Errorf("expected the invitation beside the follow, got %v", items)
	}
}

// A ban ends the invitation with the follow, so it cannot come back as an
// un-ban nobody decided.
func TestBanningAnInvitedFollowerEndsTheInvitation(t *testing.T) {
	db := setupTestDB(t)
	f := newFollowerFixture(t, db, "ibf-ban", "invite_only")
	if w := invite(t, db, f.slug, f.follower, f.adminToken); w.Code != http.StatusCreated {
		t.Fatalf("invite: %d %s", w.Code, w.Body.String())
	}
	r := authedRequest("PATCH", "/api/v1/nodes/"+f.slug+"/members/"+f.followerID, map[string]string{"status": "banned"}, f.adminToken)
	if w := serveMux(t, db, "PATCH", "/api/v1/nodes/{slug}/members/{userId}", handler.UpdateMember(db), r); w.Code != http.StatusOK {
		t.Fatalf("ban: %d %s", w.Code, w.Body.String())
	}
	row := readInvited(t, db, f.followerID, f.nodeID)
	if row.status != "banned" || row.invitedAt.Valid || row.invitedBy.Valid {
		t.Errorf("expected banned with no invitation, got %s invited_at=%v invited_by=%v", row.status, row.invitedAt, row.invitedBy)
	}
	if items := myInvitations(t, db, f.followerToken); len(items) != 0 {
		t.Errorf("a banned person still holds an invitation: %v", items)
	}
	if w := answerInvitation(t, db, f.slug, "accept", f.followerToken); w.Code != http.StatusBadRequest {
		t.Errorf("accept after a ban: expected 400, got %d %s", w.Code, w.Body.String())
	}
}

// A follower who has asked is answered by Approve, not crossed by an
// invitation, exactly as before.
func TestAFollowerWhoAskedIsStillPointedAtTheirRequest(t *testing.T) {
	db := setupTestDB(t)
	f := newFollowerFixture(t, db, "ibf-asked", "approval_required")
	if w := besideJoin(t, db, f.slug, f.followerToken, nil); w.Code != http.StatusCreated {
		t.Fatalf("request: %d %s", w.Code, w.Body.String())
	}
	w := invite(t, db, f.slug, f.follower, f.adminToken)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "approve their request") {
		t.Errorf("expected 409 pointing at the request, got %d %s", w.Code, w.Body.String())
	}
	if row := readInvited(t, db, f.followerID, f.nodeID); row.invitedAt.Valid {
		t.Error("an invitation was written beside a request")
	}
}

// Somebody who is a member already is still refused: there is nothing to
// invite them into.
func TestInvitingAMemberIsStillRefused(t *testing.T) {
	db := setupTestDB(t)
	f := newFollowerFixture(t, db, "ibf-member", "open")
	if w := besideJoin(t, db, f.slug, f.followerToken, nil); w.Code != http.StatusCreated {
		t.Fatalf("become a member: %d %s", w.Code, w.Body.String())
	}
	w := invite(t, db, f.slug, f.follower, f.adminToken)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "already in this patch") {
		t.Errorf("expected 409 already in this patch, got %d %s", w.Code, w.Body.String())
	}
}
