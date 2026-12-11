package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// TestSuspendedInstanceAdminLosesPatchReadAndGitBypasses verifies Finding #5:
// a suspended instance admin holding a live session cookie loses every
// instance-admin bypass across RequireNodeRole, inline read handlers, and
// GovernanceRepoNodeID (git smart-HTTP).
func TestSuspendedInstanceAdminLosesPatchReadAndGitBypasses(t *testing.T) {
	db := setupTestDB(t)

	// Patch owner & active patch with private/members-only content.
	owner, _ := createTestUser(t, db, "patch-owner-s5", "member")
	member, _ := createTestUser(t, db, "patch-member-s5", "member")
	pendingUser, _ := createTestUser(t, db, "patch-pending-s5", "member")
	admin, adminToken := createTestUser(t, db, "susp-inst-admin", "admin")

	nodeID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO nodes (id, owner_id, name, slug, visibility, membership_policy, status, public_member_list, public_governance_record)
		 VALUES (?, ?, 'Closed Patch', 'closed-patch-s5', 'public', 'approval_required', 'active', 'nobody', 'nobody')`,
		nodeID, owner.ID,
	); err != nil {
		t.Fatalf("insert active node: %v", err)
	}
	// Owner is patch admin; member is hidden active member; pendingUser has a pending request.
	if _, err := db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status, visible) VALUES (?, ?, ?, 'admin', 'active', 1)`,
		auth.NewUUIDv7(), owner.ID, nodeID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status, visible) VALUES (?, ?, ?, 'member', 'active', 0)`,
		auth.NewUUIDv7(), member.ID, nodeID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status, join_message) VALUES (?, ?, ?, 'member', 'pending', 'secret join note')`,
		auth.NewUUIDv7(), pendingUser.ID, nodeID); err != nil {
		t.Fatal(err)
	}

	// Members-only governance doc.
	docID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO governance_docs (id, node_id, title, body, visibility, created_by)
		 VALUES (?, ?, 'Secret Charter', 'members-only text', 'members', ?)`,
		docID, nodeID, owner.ID,
	); err != nil {
		t.Fatal(err)
	}

	// Pending event submission.
	pendingEventID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO events (id, node_id, created_by, title, starts_at, visibility, status)
		 VALUES (?, ?, ?, 'Pending Talk', '2027-01-01T18:00:00Z', 'public', 'pending_review')`,
		pendingEventID, nodeID, pendingUser.ID,
	); err != nil {
		t.Fatal(err)
	}

	// Unclaimed patch with private intro contact_email.
	unclaimedID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO nodes (id, owner_id, name, slug, visibility, status, contact_email, contact_url)
		 VALUES (?, ?, 'Unclaimed Patch', 'unclaimed-patch-s5', 'public', 'unclaimed', 'private@org.test', 'https://org.test/contact')`,
		unclaimedID, owner.ID,
	); err != nil {
		t.Fatal(err)
	}

	// Suspend the instance admin (leaving their session row intact to verify
	// defense-in-depth at middleware and handlers).
	if _, err := db.Exec(`UPDATE users SET suspended_at = '2026-12-01T00:00:00.000Z' WHERE id = ?`, admin.ID); err != nil {
		t.Fatal(err)
	}

	// 1. RequireNodeRole must reject suspended instance admin (e.g. GET notification-config).
	{
		r := authedRequest("GET", "/api/v1/nodes/closed-patch-s5/notification-config", nil, adminToken)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/nodes/{slug}/notification-config",
			middleware.AuthRequired(db, middleware.RequireNodeRole(db, "admin")(handler.GetPatchNotifConfig(db))))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Errorf("RequireNodeRole GET notification-config for suspended admin = %d, want 403: %s", w.Code, w.Body.String())
		}
	}

	// 2. GetNode must NOT set is_admin=true and must NOT return unclaimed contact_email.
	{
		r := authedRequest("GET", "/api/v1/nodes/closed-patch-s5", nil, adminToken)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/nodes/{slug}", middleware.AuthOptional(db, handler.GetNode(db)))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("GetNode active = %d: %s", w.Code, w.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if body["is_admin"] == true {
			t.Errorf("GetNode set is_admin=true for suspended instance admin")
		}
	}
	{
		r := authedRequest("GET", "/api/v1/nodes/unclaimed-patch-s5", nil, adminToken)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/nodes/{slug}", middleware.AuthOptional(db, handler.GetNode(db)))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if ce, ok := body["contact_email"]; ok && ce != "" {
			t.Errorf("GetNode exposed unclaimed contact_email %q to suspended instance admin", ce)
		}
	}

	// 3. ListMembers must NOT expose pending requests or hidden members.
	{
		r := authedRequest("GET", "/api/v1/nodes/closed-patch-s5/members?status=pending", nil, adminToken)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/nodes/{slug}/members", middleware.AuthOptional(db, handler.ListMembers(db)))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("ListMembers = %d: %s", w.Code, w.Body.String())
		}
		var body struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(body.Items) != 0 {
			t.Errorf("ListMembers?status=pending exposed %d rows to suspended admin: %v", len(body.Items), body.Items)
		}
	}

	// 4. ListGovernanceDocs must NOT expose members-only charters.
	{
		r := authedRequest("GET", "/api/v1/nodes/closed-patch-s5/governance", nil, adminToken)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/nodes/{slug}/governance", middleware.AuthOptional(db, handler.ListGovernanceDocs(db)))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		// The listing is {"items": [...]}; a refusal is fine too. Only a
		// members-only document in a 200 is the leak.
		if w.Code == http.StatusOK {
			var body struct {
				Items []map[string]any `json:"items"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode: %v", err)
			}
			for _, d := range body.Items {
				if d["visibility"] != "public" {
					t.Errorf("ListGovernanceDocs exposed members-only doc %v to suspended admin", d["title"])
				}
			}
		}
	}

	// 5. GovernanceRepoNodeID must refuse a suspended instance admin. A suspended member keeps reading, as AuthRequired lets them.
	{
		authorize := handler.GovernanceRepoNodeID(db)
		checkGit := func(label, tok string) {
			t.Helper()
			r := authedRequest("POST", "/api/v1/nodes/closed-patch-s5/governance.git/git-upload-pack", nil, tok)
			var gotID string
			middleware.AuthOptional(db, func(_ http.ResponseWriter, req *http.Request) {
				gotID = authorize(req, "closed-patch-s5")
			})(httptest.NewRecorder(), r)
			if gotID != "" {
				t.Errorf("GovernanceRepoNodeID allowed %s (returned %q)", label, gotID)
			}
		}
		checkGit("suspended instance admin", adminToken)
	}

	// 6. Event sources, event submissions, crosswalk, and pending events must refuse suspended admin.
	{
		r := authedRequest("GET", "/api/v1/nodes/closed-patch-s5/event-sources", nil, adminToken)
		w := serveMux(t, db, "GET", "/api/v1/nodes/{slug}/event-sources", handler.ListEventSources(db), r)
		if w.Code != http.StatusForbidden {
			t.Errorf("ListEventSources for suspended admin = %d, want 403", w.Code)
		}
	}
	{
		r := authedRequest("GET", "/api/v1/nodes/closed-patch-s5/event-submissions", nil, adminToken)
		w := serveMux(t, db, "GET", "/api/v1/nodes/{slug}/event-submissions", handler.ListNodeEventSubmissions(db), r)
		if w.Code != http.StatusForbidden {
			t.Errorf("ListNodeEventSubmissions for suspended admin = %d, want 403", w.Code)
		}
	}
	{
		r := authedRequest("GET", "/api/v1/nodes/closed-patch-s5/crosswalk", nil, adminToken)
		w := serveMux(t, db, "GET", "/api/v1/nodes/{slug}/crosswalk", handler.ListCrosswalk(db), r)
		if w.Code != http.StatusForbidden {
			t.Errorf("ListCrosswalk for suspended admin = %d, want 403", w.Code)
		}
	}
	{
		r := authedRequest("GET", "/api/v1/events/"+pendingEventID, nil, adminToken)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/events/{id}", middleware.AuthOptional(db, handler.GetEvent(db)))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Errorf("GetEvent pending_review for suspended admin = %d, want 404", w.Code)
		}
	}
}
