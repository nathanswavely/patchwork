package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// One account as the admin screens read it
// (docs/adr/2026-12-03-an-account-is-administered-on-its-profile.md). The
// read exists for the profile page's Administration card, and every test
// here is a way that card could strand an admin or tell a stranger something.

const adminUserPattern = "/api/v1/admin/users/by-username/{username}"

// The suspended person is the one the public profile will not show, and the
// one an admin most needs to open: lifting a suspension happens on this page.
func TestAdminUserReadAnswersForASuspendedAccount(t *testing.T) {
	db := setupTestDB(t)
	_, adminToken := createTestUser(t, db, "instance-boss", "admin")
	target, _ := createTestUser(t, db, "sat-out", "member")
	if _, err := db.Exec(`UPDATE users SET email = ?, suspended_at = '2026-11-01T00:00:00.000Z' WHERE id = ?`,
		"sat-out@example.com", target.ID); err != nil {
		t.Fatalf("suspend the account: %v", err)
	}

	// The public profile is gone for everybody.
	pub := authedRequest("GET", "/api/v1/users/sat-out", nil, adminToken)
	pubMux := http.NewServeMux()
	pubMux.HandleFunc("GET /api/v1/users/{username}", handler.GetUserProfile(db))
	pw := httptest.NewRecorder()
	pubMux.ServeHTTP(pw, pub)
	if w := pw; w.Code != http.StatusNotFound {
		t.Fatalf("public profile of a suspended account returned %d, want 404", w.Code)
	}

	r := authedRequest("GET", "/api/v1/admin/users/by-username/sat-out", nil, adminToken)
	w := serveAdmin(db, "GET", adminUserPattern, handler.GetAdminUser(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("admin read returned %d: %s", w.Code, w.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got["id"] != target.ID || got["email"] != "sat-out@example.com" {
		t.Errorf("admin read = %v, want the account with its email", got)
	}
	if got["suspended_at"] == nil {
		t.Errorf("admin read does not say the account is suspended: %v", got)
	}
	// The card spreads this list; a missing key would read as "not loaded".
	if nodes, ok := got["trusted_nodes"].([]any); !ok || len(nodes) != 0 {
		t.Errorf("trusted_nodes = %v, want an empty list", got["trusted_nodes"])
	}
}

func TestAdminUserReadCarriesThePerPatchGrants(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "instance-boss", "admin")
	target, _ := createTestUser(t, db, "helper", "member")
	nodeID := createTestNode(t, db, admin.ID, "Corner Stage", "corner-stage", "open")
	if _, err := db.Exec(`UPDATE nodes SET status = 'unclaimed' WHERE id = ?`, nodeID); err != nil {
		t.Fatalf("mark the patch unclaimed: %v", err)
	}

	body := map[string]string{"node_id": nodeID}
	gr := authedRequest("POST", "/api/v1/admin/users/"+target.ID+"/trusted-patches", body, adminToken)
	if w := serveAdmin(db, "POST", "/api/v1/admin/users/{id}/trusted-patches", handler.GrantTrustedPatch(db), gr); w.Code >= 300 {
		t.Fatalf("grant returned %d: %s", w.Code, w.Body.String())
	}

	r := authedRequest("GET", "/api/v1/admin/users/by-username/helper", nil, adminToken)
	w := serveAdmin(db, "GET", adminUserPattern, handler.GetAdminUser(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("admin read returned %d: %s", w.Code, w.Body.String())
	}
	var got struct {
		TrustedNodes []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"trusted_nodes"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.TrustedNodes) != 1 || got.TrustedNodes[0].ID != nodeID || got.TrustedNodes[0].Name != "Corner Stage" {
		t.Errorf("trusted_nodes = %+v, want the one grant", got.TrustedNodes)
	}
}

// Neither is an account to administer: the list leaves both out, and a read
// that answered for them would put controls on nobody.
func TestAdminUserReadRefusesATombstoneAndTheSystemUser(t *testing.T) {
	db := setupTestDB(t)
	_, adminToken := createTestUser(t, db, "instance-boss", "admin")
	_, token := createTestUser(t, db, "gone-now", "member")
	if w := deleteMe(t, db, token, "gone-now"); w.Code != http.StatusOK {
		t.Fatalf("delete returned %d: %s", w.Code, w.Body.String())
	}

	for _, name := range []string{"gone-now", "_system", "nobody-by-this-name"} {
		r := authedRequest("GET", "/api/v1/admin/users/by-username/"+name, nil, adminToken)
		w := serveAdmin(db, "GET", adminUserPattern, handler.GetAdminUser(db), r)
		if w.Code != http.StatusNotFound {
			t.Errorf("admin read of %q returned %d, want 404: %s", name, w.Code, w.Body.String())
		}
	}
}

// The email is the reason this is not on the public profile.
func TestAdminUserReadIsForInstanceAdminsOnly(t *testing.T) {
	db := setupTestDB(t)
	createTestUser(t, db, "instance-boss", "admin")
	target, memberToken := createTestUser(t, db, "curious", "member")
	if _, err := db.Exec(`UPDATE users SET email = 'curious@example.com' WHERE id = ?`, target.ID); err != nil {
		t.Fatalf("set the email: %v", err)
	}

	// Even about themselves: the role is the gate, not the subject.
	r := authedRequest("GET", "/api/v1/admin/users/by-username/curious", nil, memberToken)
	if w := serveAdmin(db, "GET", adminUserPattern, handler.GetAdminUser(db), r); w.Code != http.StatusForbidden {
		t.Errorf("a member's read returned %d, want 403: %s", w.Code, w.Body.String())
	}

	anon := authedRequest("GET", "/api/v1/admin/users/by-username/curious", nil, "")
	if w := serveAdmin(db, "GET", adminUserPattern, handler.GetAdminUser(db), anon); w.Code != http.StatusUnauthorized {
		t.Errorf("an anonymous read returned %d, want 401: %s", w.Code, w.Body.String())
	}
}
