package handler_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// The join sheet's listing choice
// (docs/adr/2026-12-07-joining-says-where-you-are-listed.md).
//
// A membership is listed on the member's profile unless they hide it
// (docs/adr/006), and until this the only place to hide it was a settings
// page somebody had to know existed. The join request carries the choice
// now, so these pin the three things that make it safe: it lands on every
// way of becoming a member, an older client that sends nothing changes
// nothing, and it is a member's choice that a follow or a refused join
// cannot use to move a row.

func joinWith(t *testing.T, db *database.DB, slug, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("POST", "/api/v1/nodes/"+slug+"/join", body, token)
	return serveMux(t, db, "POST", "/api/v1/nodes/{slug}/join", handler.JoinNode(db), r)
}

func membershipListing(t *testing.T, db *database.DB, userID, nodeID string) (role, status string, visible bool) {
	t.Helper()
	if err := db.QueryRow(
		"SELECT role, status, visible FROM memberships WHERE user_id = ? AND node_id = ?",
		userID, nodeID,
	).Scan(&role, &status, &visible); err != nil {
		t.Fatalf("read membership: %v", err)
	}
	return role, status, visible
}

func TestJoinCarriesTheListingChoice(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "jl-admin", "member")
	open := createTestNode(t, db, admin.ID, "Open", "jl-open", "open")
	approval := createTestNode(t, db, admin.ID, "Approval", "jl-approval", "approval_required")
	createTestMembership(t, db, admin.ID, open, "admin", "active")
	createTestMembership(t, db, admin.ID, approval, "admin", "active")

	t.Run("a new member who asked not to be listed is born hidden", func(t *testing.T) {
		u, token := createTestUser(t, db, "jl-new-hidden", "member")
		if w := joinWith(t, db, "jl-open", token, map[string]any{"visible": false}); w.Code != http.StatusCreated {
			t.Fatalf("join: expected 201, got %d: %s", w.Code, w.Body.String())
		}
		if role, status, visible := membershipListing(t, db, u.ID, open); role != "member" || status != "active" || visible {
			t.Errorf("expected a hidden active member, got role=%q status=%q visible=%v", role, status, visible)
		}
	})

	t.Run("a request carries the choice to the row an admin will approve", func(t *testing.T) {
		u, token := createTestUser(t, db, "jl-request-hidden", "member")
		if w := joinWith(t, db, "jl-approval", token, map[string]any{"visible": false, "message": "hello"}); w.Code != http.StatusCreated {
			t.Fatalf("join: expected 201, got %d: %s", w.Code, w.Body.String())
		}
		if _, status, visible := membershipListing(t, db, u.ID, approval); status != "pending" || visible {
			t.Errorf("expected a hidden pending request, got status=%q visible=%v", status, visible)
		}
	})

	t.Run("a follower becoming a member is hidden in the same act", func(t *testing.T) {
		u, token := createTestUser(t, db, "jl-follower", "member")
		createTestMembership(t, db, u.ID, open, "follower", "active")
		if w := joinWith(t, db, "jl-open", token, map[string]any{"visible": false}); w.Code != http.StatusCreated {
			t.Fatalf("join: expected 201, got %d: %s", w.Code, w.Body.String())
		}
		if role, _, visible := membershipListing(t, db, u.ID, open); role != "member" || visible {
			t.Errorf("expected a hidden member, got role=%q visible=%v", role, visible)
		}
	})

	t.Run("a follower's request is hidden while it waits", func(t *testing.T) {
		u, token := createTestUser(t, db, "jl-follower-req", "member")
		createTestMembership(t, db, u.ID, approval, "follower", "active")
		if w := joinWith(t, db, "jl-approval", token, map[string]any{"visible": false}); w.Code != http.StatusCreated {
			t.Fatalf("join: expected 201, got %d: %s", w.Code, w.Body.String())
		}
		if role, _, visible := membershipListing(t, db, u.ID, approval); role != "follower" || visible {
			t.Errorf("expected the follower row hidden ahead of approval, got role=%q visible=%v", role, visible)
		}
	})

	t.Run("somebody who left and hid nothing can come back hidden, and back listed", func(t *testing.T) {
		u, token := createTestUser(t, db, "jl-returning", "member")
		createTestMembership(t, db, u.ID, open, "member", "left")
		if w := joinWith(t, db, "jl-open", token, map[string]any{"visible": false}); w.Code != http.StatusCreated {
			t.Fatalf("rejoin: expected 201, got %d: %s", w.Code, w.Body.String())
		}
		if _, status, visible := membershipListing(t, db, u.ID, open); status != "active" || visible {
			t.Fatalf("expected a hidden active member, got status=%q visible=%v", status, visible)
		}
		if _, err := db.Exec("UPDATE memberships SET status = 'left' WHERE user_id = ? AND node_id = ?", u.ID, open); err != nil {
			t.Fatal(err)
		}
		if w := joinWith(t, db, "jl-open", token, map[string]any{"visible": true}); w.Code != http.StatusCreated {
			t.Fatalf("second rejoin: expected 201, got %d: %s", w.Code, w.Body.String())
		}
		if _, _, visible := membershipListing(t, db, u.ID, open); !visible {
			t.Error("expected the membership listed again after rejoining with visible: true")
		}
	})

	t.Run("a client that sends nothing gets what it always got", func(t *testing.T) {
		u, token := createTestUser(t, db, "jl-silent", "member")
		if w := joinWith(t, db, "jl-open", token, nil); w.Code != http.StatusCreated {
			t.Fatalf("join: expected 201, got %d: %s", w.Code, w.Body.String())
		}
		if _, _, visible := membershipListing(t, db, u.ID, open); !visible {
			t.Error("a join with no visible field must stay listed, as before")
		}

		// And it keeps a choice already made: somebody who hid, left, and
		// rejoins from a client that never heard of the field stays hidden.
		back, backToken := createTestUser(t, db, "jl-silent-back", "member")
		createTestMembership(t, db, back.ID, open, "member", "left")
		if _, err := db.Exec("UPDATE memberships SET visible = 0 WHERE user_id = ? AND node_id = ?", back.ID, open); err != nil {
			t.Fatal(err)
		}
		if w := joinWith(t, db, "jl-open", backToken, nil); w.Code != http.StatusCreated {
			t.Fatalf("rejoin: expected 201, got %d: %s", w.Code, w.Body.String())
		}
		if _, _, visible := membershipListing(t, db, back.ID, open); visible {
			t.Error("a rejoin with no visible field must not un-hide a membership its holder hid")
		}
	})
}

// The choice is about being listed as a member. A follow is never listed
// anywhere, and a hidden row counts toward no placement on the quilt
// (docs/adr/2026-09-18-a-hidden-membership-does-not-place.md), so a follow
// that honoured the field would be a way to drop out of the quilt's layout
// by accident.
func TestAFollowIgnoresTheListingChoice(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "jlf-admin", "member")
	nodeID := createTestNode(t, db, admin.ID, "Open", "jlf-open", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	u, token := createTestUser(t, db, "jlf-follower", "member")
	if w := joinWith(t, db, "jlf-open", token, map[string]any{"role": "follower", "visible": false}); w.Code != http.StatusCreated {
		t.Fatalf("follow: expected 201, got %d: %s", w.Code, w.Body.String())
	}
	if role, _, visible := membershipListing(t, db, u.ID, nodeID); role != "follower" || !visible {
		t.Errorf("expected an ordinary follow, got role=%q visible=%v", role, visible)
	}
}

// A join that is refused changes nothing, the listing included. Without
// this an existing member could be un-hidden, or hidden, by a request that
// answered 409.
func TestARefusedJoinLeavesTheListingAlone(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "jlr-admin", "member")
	nodeID := createTestNode(t, db, admin.ID, "Open", "jlr-open", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	u, token := createTestUser(t, db, "jlr-member", "member")
	createTestMembership(t, db, u.ID, nodeID, "member", "active")
	if _, err := db.Exec("UPDATE memberships SET visible = 0 WHERE user_id = ? AND node_id = ?", u.ID, nodeID); err != nil {
		t.Fatal(err)
	}

	if w := joinWith(t, db, "jlr-open", token, map[string]any{"visible": true}); w.Code != http.StatusConflict {
		t.Fatalf("expected 409 for an existing member, got %d: %s", w.Code, w.Body.String())
	}
	if _, _, visible := membershipListing(t, db, u.ID, nodeID); visible {
		t.Error("a refused join must not change a membership's visibility")
	}
}
