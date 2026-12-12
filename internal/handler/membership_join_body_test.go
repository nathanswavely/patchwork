package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// A join's body is optional, and one that is there has to parse. JoinNode
// used to discard the decode error, so a body cut short read as no body at
// all, and a follow whose JSON did not arrive whole became a membership.

func TestJoinRefusesABodyThatDoesNotParse(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "jb-admin", "member")
	open := createTestNode(t, db, admin.ID, "Open", "jb-open", "open")
	createTestMembership(t, db, admin.ID, open, "admin", "active")

	rawJoin := func(token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/v1/nodes/jb-open/join", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Patchwork-Request", "true")
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
		return serveMux(t, db, "POST", "/api/v1/nodes/{slug}/join", handler.JoinNode(db), r)
	}
	rows := func(userID string) int {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM memberships WHERE user_id = ? AND node_id = ?", userID, open).Scan(&n); err != nil {
			t.Fatalf("count memberships: %v", err)
		}
		return n
	}

	t.Run("a follow cut short is refused and makes no row", func(t *testing.T) {
		u, token := createTestUser(t, db, "jb-cut", "member")
		if w := rawJoin(token, `{"role":"follower"`); w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
		}
		if n := rows(u.ID); n != 0 {
			t.Errorf("a refused join wrote %d membership rows", n)
		}
	})

	t.Run("no body at all is still a member join", func(t *testing.T) {
		u, token := createTestUser(t, db, "jb-empty", "member")
		if w := rawJoin(token, ""); w.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
		}
		if role, status, _ := membershipListing(t, db, u.ID, open); role != "member" || status != "active" {
			t.Errorf("expected an active member, got role=%q status=%q", role, status)
		}
	})
}
