package handler_test

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

func apRequest(method, path string) *http.Request {
	r := httptest.NewRequest(method, path, nil)
	r.Header.Set("Accept", "application/activity+json")
	return r
}

func createTestEvent(t *testing.T, db *database.DB, nodeID, createdBy, title string) string {
	t.Helper()
	id := auth.NewUUIDv7()
	_, err := db.Exec(
		`INSERT INTO events (id, node_id, created_by, title, description, location, starts_at, recurrence, visibility) VALUES (?, ?, ?, ?, '', '', '2025-06-01T12:00:00Z', '', 'public')`,
		id, nodeID, createdBy, title,
	)
	if err != nil {
		t.Fatalf("create event %s: %v", title, err)
	}
	return id
}

func TestAPNode_ReturnsOrganization(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "apowner1", "member")
	nodeID := createTestNode(t, db, owner.ID, "Test Patch", "test-patch", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")

	r := apRequest("GET", "/ap/nodes/"+nodeID)
	w := servePublicMux(t, "GET", "/ap/nodes/{id}", handler.APNode(db), r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	result := decodeJSON(t, w)

	if result["type"] != "Organization" {
		t.Errorf("expected type=Organization, got %v", result["type"])
	}
	if id, ok := result["id"].(string); !ok || !strings.Contains(id, nodeID) {
		t.Errorf("expected id to contain node ID %s, got %v", nodeID, result["id"])
	}
	if result["name"] != "Test Patch" {
		t.Errorf("expected name=Test Patch, got %v", result["name"])
	}
	if result["preferredUsername"] != "test-patch" {
		t.Errorf("expected preferredUsername=test-patch, got %v", result["preferredUsername"])
	}
	for _, field := range []string{"inbox", "outbox", "followers"} {
		val, ok := result[field].(string)
		if !ok || val == "" {
			t.Errorf("expected non-empty %s URL, got %v", field, result[field])
		}
	}

	ct := w.Header().Get("Content-Type")
	if ct != "application/activity+json" {
		t.Errorf("expected Content-Type application/activity+json, got %s", ct)
	}
}

func TestAPNode_RedirectsWithoutAcceptHeader(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "apowner2", "member")
	nodeID := createTestNode(t, db, owner.ID, "Redirect Patch", "redirect-patch", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")

	r := httptest.NewRequest("GET", "/ap/nodes/"+nodeID, nil)
	// No Accept: application/activity+json header set.
	w := servePublicMux(t, "GET", "/ap/nodes/{id}", handler.APNode(db), r)

	if w.Code != http.StatusSeeOther {
		t.Fatalf("expected 303, got %d: %s", w.Code, w.Body.String())
	}
	loc := w.Header().Get("Location")
	if !strings.Contains(loc, "/patches/redirect-patch") {
		t.Errorf("expected redirect to /patches/redirect-patch, got %s", loc)
	}
}

func TestAPNode_NotFound(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	r := apRequest("GET", "/ap/nodes/nonexistent-id-12345")
	w := servePublicMux(t, "GET", "/ap/nodes/{id}", handler.APNode(db), r)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAPUser_ReturnsPerson(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	user, _ := createTestUser(t, db, "apuser1", "member")

	r := apRequest("GET", "/ap/users/"+user.ID)
	w := servePublicMux(t, "GET", "/ap/users/{id}", handler.APUser(db), r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	result := decodeJSON(t, w)

	if result["type"] != "Person" {
		t.Errorf("expected type=Person, got %v", result["type"])
	}
	if result["name"] != "apuser1" {
		t.Errorf("expected name=apuser1, got %v", result["name"])
	}
	if result["preferredUsername"] != "apuser1" {
		t.Errorf("expected preferredUsername=apuser1, got %v", result["preferredUsername"])
	}
	if id, ok := result["id"].(string); !ok || !strings.Contains(id, user.ID) {
		t.Errorf("expected id to contain user ID %s, got %v", user.ID, result["id"])
	}
	for _, field := range []string{"inbox", "outbox", "followers", "following"} {
		val, ok := result[field].(string)
		if !ok || val == "" {
			t.Errorf("expected non-empty %s URL, got %v", field, result[field])
		}
	}
}

func TestAPUser_ReturnsPerson_WithPublicKey(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	user, _ := createTestUser(t, db, "apuserkey", "member")
	// Set a public key on the user.
	_, err := db.Exec("UPDATE users SET public_key = ? WHERE id = ?", "-----BEGIN PUBLIC KEY-----\ntest\n-----END PUBLIC KEY-----", user.ID)
	if err != nil {
		t.Fatalf("set public key: %v", err)
	}

	r := apRequest("GET", "/ap/users/"+user.ID)
	w := servePublicMux(t, "GET", "/ap/users/{id}", handler.APUser(db), r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	result := decodeJSON(t, w)
	pk, ok := result["publicKey"].(map[string]interface{})
	if !ok {
		t.Fatal("expected publicKey object in response")
	}
	if pk["publicKeyPem"] == nil || pk["publicKeyPem"] == "" {
		t.Error("expected publicKeyPem in publicKey object")
	}
	if pk["owner"] == nil || pk["owner"] == "" {
		t.Error("expected owner in publicKey object")
	}
}

func TestAPEvent_ReturnsEvent(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "eventowner1", "member")
	nodeID := createTestNode(t, db, owner.ID, "Event Patch", "event-patch", "open")
	eventID := createTestEvent(t, db, nodeID, owner.ID, "Summer Concert")

	r := apRequest("GET", "/ap/events/"+eventID)
	w := servePublicMux(t, "GET", "/ap/events/{id}", handler.APEvent(db), r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	result := decodeJSON(t, w)

	if result["type"] != "Event" {
		t.Errorf("expected type=Event, got %v", result["type"])
	}
	if result["name"] != "Summer Concert" {
		t.Errorf("expected name=Summer Concert, got %v", result["name"])
	}
	if id, ok := result["id"].(string); !ok || !strings.Contains(id, eventID) {
		t.Errorf("expected id to contain event ID %s, got %v", eventID, result["id"])
	}
}

func TestAPEvent_NotFound(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	r := apRequest("GET", "/ap/events/nonexistent-event-id")
	w := servePublicMux(t, "GET", "/ap/events/{id}", handler.APEvent(db), r)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAPNodeOutbox_ReturnsCollection(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "outboxowner1", "member")
	nodeID := createTestNode(t, db, owner.ID, "Outbox Patch", "outbox-patch", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")
	createTestEvent(t, db, nodeID, owner.ID, "Outbox Event 1")
	createTestEvent(t, db, nodeID, owner.ID, "Outbox Event 2")

	r := apRequest("GET", "/ap/nodes/"+nodeID+"/outbox")
	w := servePublicMux(t, "GET", "/ap/nodes/{id}/outbox", handler.APNodeOutbox(db), r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	result := decodeJSON(t, w)

	if result["type"] != "OrderedCollection" {
		t.Errorf("expected type=OrderedCollection, got %v", result["type"])
	}
	totalItems, ok := result["totalItems"].(float64)
	if !ok {
		t.Fatal("expected totalItems to be a number")
	}
	if int(totalItems) != 2 {
		t.Errorf("expected totalItems=2, got %v", totalItems)
	}
	items, ok := result["orderedItems"].([]interface{})
	if !ok {
		t.Fatal("expected orderedItems array")
	}
	if len(items) != 2 {
		t.Errorf("expected 2 ordered items, got %d", len(items))
	}
}

func TestAPNodeOutbox_NotFound(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	r := apRequest("GET", "/ap/nodes/nonexistent-node/outbox")
	w := servePublicMux(t, "GET", "/ap/nodes/{id}/outbox", handler.APNodeOutbox(db), r)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAPNodeFollowers_ReturnsCollection(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "followowner1", "member")
	follower, _ := createTestUser(t, db, "follower1", "member")
	nodeID := createTestNode(t, db, owner.ID, "Follow Patch", "follow-patch", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")
	createTestMembership(t, db, follower.ID, nodeID, "follower", "active")

	r := apRequest("GET", "/ap/nodes/"+nodeID+"/followers")
	w := servePublicMux(t, "GET", "/ap/nodes/{id}/followers", handler.APNodeFollowers(db), r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	result := decodeJSON(t, w)

	if result["type"] != "Collection" {
		t.Errorf("expected type=Collection, got %v", result["type"])
	}
	totalItems, ok := result["totalItems"].(float64)
	if !ok {
		t.Fatal("expected totalItems to be a number")
	}
	if int(totalItems) < 1 {
		t.Errorf("expected totalItems >= 1, got %v", totalItems)
	}
}

func TestAPNodeFollowers_NotFound(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	r := apRequest("GET", "/ap/nodes/nonexistent-node/followers")
	w := servePublicMux(t, "GET", "/ap/nodes/{id}/followers", handler.APNodeFollowers(db), r)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

// TestAPNode_PrivatePatch404: federation is public-only (docs/adr/024) — a
// private patch has no actor document, so it can't be discovered or followed
// from the fediverse. Both the AP branch and the browser redirect branch 404.
func TestAPNode_PrivatePatch404(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "apprivactor", "member")
	nodeID := createTestNode(t, db, owner.ID, "Private Actor Patch", "private-actor-patch", "open")
	if _, err := db.Exec("UPDATE nodes SET visibility = 'private' WHERE id = ?", nodeID); err != nil {
		t.Fatalf("set private: %v", err)
	}

	r := apRequest("GET", "/ap/nodes/"+nodeID)
	w := servePublicMux(t, "GET", "/ap/nodes/{id}", handler.APNode(db), r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for private patch's actor, got %d: %s", w.Code, w.Body.String())
	}

	r = httptest.NewRequest("GET", "/ap/nodes/"+nodeID, nil) // no AP Accept header
	w = servePublicMux(t, "GET", "/ap/nodes/{id}", handler.APNode(db), r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for private patch's actor redirect, got %d: %s", w.Code, w.Body.String())
	}
}

// TestAPNodeFollowers_PrivatePatch404: like the outbox, the followers
// collection is a fully public surface — a private patch doesn't serve one.
func TestAPNodeFollowers_PrivatePatch404(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "apprivfollow", "member")
	nodeID := createTestNode(t, db, owner.ID, "Private Followers Patch", "private-followers-patch", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")
	if _, err := db.Exec("UPDATE nodes SET visibility = 'private' WHERE id = ?", nodeID); err != nil {
		t.Fatalf("set private: %v", err)
	}

	r := apRequest("GET", "/ap/nodes/"+nodeID+"/followers")
	w := servePublicMux(t, "GET", "/ap/nodes/{id}/followers", handler.APNodeFollowers(db), r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for private patch's followers, got %d: %s", w.Code, w.Body.String())
	}
}

// TestAPEvent_PrivatePatch404: federation is public-only (docs/adr/024) — an
// event hosted by a private patch has no addressable AP object.
func TestAPEvent_PrivatePatch404(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "apprivowner", "member")
	nodeID := createTestNode(t, db, owner.ID, "Private AP Patch", "private-ap-patch", "open")
	eventID := createTestEvent(t, db, nodeID, owner.ID, "Hidden Concert")
	if _, err := db.Exec("UPDATE nodes SET visibility = 'private' WHERE id = ?", nodeID); err != nil {
		t.Fatalf("set private: %v", err)
	}

	r := apRequest("GET", "/ap/events/"+eventID)
	w := servePublicMux(t, "GET", "/ap/events/{id}", handler.APEvent(db), r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for private patch's event, got %d: %s", w.Code, w.Body.String())
	}
}

// TestAPNodeOutbox_PrivatePatch404: a private patch serves no public outbox.
func TestAPNodeOutbox_PrivatePatch404(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "apprivoutbox", "member")
	nodeID := createTestNode(t, db, owner.ID, "Private Outbox Patch", "private-outbox-patch", "open")
	createTestEvent(t, db, nodeID, owner.ID, "Hidden Event")
	if _, err := db.Exec("UPDATE nodes SET visibility = 'private' WHERE id = ?", nodeID); err != nil {
		t.Fatalf("set private: %v", err)
	}

	r := apRequest("GET", "/ap/nodes/"+nodeID+"/outbox")
	w := servePublicMux(t, "GET", "/ap/nodes/{id}/outbox", handler.APNodeOutbox(db), r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for private patch's outbox, got %d: %s", w.Code, w.Body.String())
	}
}

// TestAPNodeOutbox_OmitsNonPublicEvents: only public events federate — the
// outbox applies the same visibility rule broadcastEventCreate does.
func TestAPNodeOutbox_OmitsNonPublicEvents(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "apmixedoutbox", "member")
	nodeID := createTestNode(t, db, owner.ID, "Mixed Outbox Patch", "mixed-outbox-patch", "open")
	createTestEvent(t, db, nodeID, owner.ID, "Public Show")
	membersOnlyID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO events (id, node_id, created_by, title, description, location, starts_at, recurrence, visibility)
		 VALUES (?, ?, ?, 'Members Only', '', '', '2025-06-01T12:00:00Z', '', 'members')`,
		membersOnlyID, nodeID, owner.ID,
	); err != nil {
		t.Fatalf("insert members-only event: %v", err)
	}

	r := apRequest("GET", "/ap/nodes/"+nodeID+"/outbox")
	w := servePublicMux(t, "GET", "/ap/nodes/{id}/outbox", handler.APNodeOutbox(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	result := decodeJSON(t, w)
	if total, _ := result["totalItems"].(float64); int(total) != 1 {
		t.Fatalf("expected only the public event in the outbox, got totalItems=%v", result["totalItems"])
	}
}

func TestAPProposal_EnforcesPublicLiveOpenRecordNode(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "appropowner", "member")
	nodeID := createTestNode(t, db, owner.ID, "Prop Patch", "prop-patch", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")

	propID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, proposal_type, duration_hours, state, created_at, updated_at)
		 VALUES (?, ?, ?, 'Budget', 'Details', 'open', 'other', 72, 'voting', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		propID, nodeID, owner.ID,
	); err != nil {
		t.Fatalf("insert proposal: %v", err)
	}

	check := func(label string, want int) {
		t.Helper()
		r := apRequest("GET", "/ap/proposals/"+propID)
		w := servePublicMux(t, "GET", "/ap/proposals/{id}", handler.APProposal(db), r)
		if w.Code != want {
			t.Errorf("%s: got %d, want %d: %s", label, w.Code, want, w.Body.String())
		}
	}

	// Default closed record must return 404.
	check("default closed record", http.StatusNotFound)

	// Public live patch with open record returns 200.
	if _, err := db.Exec("UPDATE nodes SET public_governance_record = 'everyone' WHERE id = ?", nodeID); err != nil {
		t.Fatal(err)
	}
	check("public live open record", http.StatusOK)

	// Private patch with open record must return 404.
	if _, err := db.Exec("UPDATE nodes SET visibility = 'private' WHERE id = ?", nodeID); err != nil {
		t.Fatal(err)
	}
	check("private patch", http.StatusNotFound)

	// Archived patch with open record must return 404.
	if _, err := db.Exec("UPDATE nodes SET visibility = 'public', status = 'archived' WHERE id = ?", nodeID); err != nil {
		t.Fatal(err)
	}
	check("archived patch", http.StatusNotFound)

	// Removed patch with open record must return 404.
	if _, err := db.Exec("UPDATE nodes SET status = 'active', removed_at = '2026-02-01T00:00:00Z' WHERE id = ?", nodeID); err != nil {
		t.Fatal(err)
	}
	check("removed patch", http.StatusNotFound)
}

func TestAPGovernanceDoc_EnforcesPublicLiveNodeAndDocVisibility(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "apdocowner", "member")
	nodeID := createTestNode(t, db, owner.ID, "Doc Patch", "doc-patch", "open")

	pubDocID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO governance_docs (id, node_id, title, body, visibility, created_by) VALUES (?, ?, 'Public Charter', 'Public body', 'public', ?)`,
		pubDocID, nodeID, owner.ID,
	); err != nil {
		t.Fatalf("insert public doc: %v", err)
	}
	memDocID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO governance_docs (id, node_id, title, body, visibility, created_by) VALUES (?, ?, 'Members Charter', 'Secret body', 'members', ?)`,
		memDocID, nodeID, owner.ID,
	); err != nil {
		t.Fatalf("insert members doc: %v", err)
	}

	check := func(label, docID string, want int) {
		t.Helper()
		r := apRequest("GET", "/ap/governance/"+docID)
		w := servePublicMux(t, "GET", "/ap/governance/{id}", handler.APGovernanceDoc(db), r)
		if w.Code != want {
			t.Errorf("%s: got %d, want %d: %s", label, w.Code, want, w.Body.String())
		}
	}

	check("public doc on public live patch", pubDocID, http.StatusOK)
	check("members doc on public live patch", memDocID, http.StatusNotFound)

	if _, err := db.Exec("UPDATE nodes SET visibility = 'private' WHERE id = ?", nodeID); err != nil {
		t.Fatal(err)
	}
	check("public doc on private patch", pubDocID, http.StatusNotFound)

	if _, err := db.Exec("UPDATE nodes SET visibility = 'public', status = 'archived' WHERE id = ?", nodeID); err != nil {
		t.Fatal(err)
	}
	check("public doc on archived patch", pubDocID, http.StatusNotFound)

	if _, err := db.Exec("UPDATE nodes SET status = 'active', removed_at = '2026-02-01T00:00:00Z' WHERE id = ?", nodeID); err != nil {
		t.Fatal(err)
	}
	check("public doc on removed patch", pubDocID, http.StatusNotFound)
}

func TestAPUser_SuspendedRedirectReturns404(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	user, _ := createTestUser(t, db, "suspendedap", "member")
	if _, err := db.Exec("UPDATE users SET suspended_at = '2026-01-01T00:00:00Z' WHERE id = ?", user.ID); err != nil {
		t.Fatalf("suspend user: %v", err)
	}

	// Non-AP browser request must not redirect to /users/<username>.
	r := httptest.NewRequest("GET", "/ap/users/"+user.ID, nil)
	w := servePublicMux(t, "GET", "/ap/users/{id}", handler.APUser(db), r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for suspended user redirect, got %d (Location=%q)", w.Code, w.Header().Get("Location"))
	}
}

func TestAPNodeFollowers_OmitsLocalUsersAndCountsOnlyActiveNonSuspended(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "folprivowner", "member")
	activeLocal, _ := createTestUser(t, db, "folactive", "member")
	suspendedLocal, _ := createTestUser(t, db, "folsusp", "member")
	deletedLocal, _ := createTestUser(t, db, "foldel", "member")

	activeAPID := "https://test.example.com/ap/users/" + activeLocal.ID
	if _, err := db.Exec("UPDATE users SET ap_id = ? WHERE id = ?", activeAPID, activeLocal.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE users SET ap_id = ?, suspended_at = '2026-01-01T00:00:00Z' WHERE id = ?", "https://test.example.com/ap/users/"+suspendedLocal.ID, suspendedLocal.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE users SET ap_id = ?, deleted_at = '2026-01-01T00:00:00Z' WHERE id = ?", "https://test.example.com/ap/users/"+deletedLocal.ID, deletedLocal.ID); err != nil {
		t.Fatal(err)
	}

	nodeID := createTestNode(t, db, owner.ID, "Follower Privacy Patch", "follower-privacy-patch", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")
	createTestMembership(t, db, activeLocal.ID, nodeID, "follower", "active")
	createTestMembership(t, db, suspendedLocal.ID, nodeID, "follower", "active")
	createTestMembership(t, db, deletedLocal.ID, nodeID, "follower", "active")

	remoteActor := "https://remote.example/ap/users/public-remote"
	if _, err := db.Exec(
		`INSERT INTO ap_followers (id, local_actor_type, local_actor_id, remote_actor_id, remote_inbox, accepted) VALUES (?, 'node', ?, ?, ?, 1)`,
		auth.NewUUIDv7(), nodeID, remoteActor, remoteActor+"/inbox",
	); err != nil {
		t.Fatalf("insert remote follower: %v", err)
	}

	r := apRequest("GET", "/ap/nodes/"+nodeID+"/followers")
	w := servePublicMux(t, "GET", "/ap/nodes/{id}/followers", handler.APNodeFollowers(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	result := decodeJSON(t, w)
	if total, _ := result["totalItems"].(float64); int(total) != 2 {
		t.Errorf("expected totalItems=2 (1 active local + 1 remote), got %v", result["totalItems"])
	}
	items, _ := result["items"].([]interface{})
	if len(items) != 1 || items[0] != remoteActor {
		t.Errorf("expected items to contain only remote follower [%q], got %v", remoteActor, items)
	}
	if strings.Contains(w.Body.String(), activeLocal.ID) {
		t.Errorf("local follower ap_id leaked in followers collection: %s", w.Body.String())
	}
}

func TestCreateProposal_RedactsMembersOnlyCharterInAPBroadcast(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	oldDir := governance.GetDataDir()
	tmp := t.TempDir()
	governance.SetDataDir(tmp)
	t.Cleanup(func() {
		governance.SetDataDir(oldDir)
		// Ensure bare git objects are writable on Windows before TempDir cleanup.
		_ = filepath.WalkDir(tmp, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				_ = os.Chmod(p, 0666)
			}
			return nil
		})
	})

	owner, ownerToken := createTestUser(t, db, "charterowner", "member")
	nodeID := createTestNode(t, db, owner.ID, "Charter Patch", "charter-patch", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")
	if _, err := db.Exec("UPDATE nodes SET public_governance_record = 'everyone' WHERE id = ?", nodeID); err != nil {
		t.Fatalf("set public record: %v", err)
	}
	if err := governance.ForkForNode(tmp, nodeID, "casual"); err != nil {
		t.Fatalf("fork governance repo: %v", err)
	}
	// Seed a members-only charter doc.
	if _, err := db.Exec(
		`INSERT INTO governance_docs (id, node_id, title, body, visibility, created_by) VALUES (?, ?, 'Private Charter', 'Original private charter', 'members', ?)`,
		auth.NewUUIDv7(), nodeID, owner.ID,
	); err != nil {
		t.Fatalf("insert members doc: %v", err)
	}
	if _, err := governance.DirectEdit(tmp, nodeID, "private-charter.md", "Original private charter", "Owner", "owner@example.com", "init"); err != nil {
		t.Fatalf("direct edit: %v", err)
	}

	// Add a remote AP follower so CreateProposal queues a broadcast activity.
	if _, err := db.Exec(
		`INSERT INTO ap_followers (id, local_actor_type, local_actor_id, remote_actor_id, remote_inbox, accepted) VALUES (?, 'node', ?, 'https://remote.example/u/1', 'https://remote.example/u/1/inbox', 1)`,
		auth.NewUUIDv7(), nodeID,
	); err != nil {
		t.Fatalf("insert ap follower: %v", err)
	}

	secretText := "TOP SECRET MEMBERS ONLY CHARTER TEXT"
	r := authedRequest("POST", "/api/v1/nodes/charter-patch/proposals", map[string]interface{}{
		"title":         "Amend Private Charter",
		"body":          "Public rationale",
		"proposal_type": "amendment",
		"target_doc":    "private-charter.md",
		"proposed_body": secretText,
	}, ownerToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	if w.Code != http.StatusCreated {
		t.Fatalf("create proposal: got %d: %s", w.Code, w.Body.String())
	}
	// The creating member still gets the full proposed_body in the API response.
	if !strings.Contains(w.Body.String(), secretText) {
		t.Fatalf("expected API response to keep proposed_body for author")
	}

	// The queued AP broadcast must NOT leak the members-only charter text.
	var activityJSON string
	if err := db.QueryRow("SELECT activity_json FROM ap_outbox_queue ORDER BY created_at DESC LIMIT 1").Scan(&activityJSON); err != nil {
		t.Fatalf("query outbox: %v", err)
	}
	if strings.Contains(activityJSON, secretText) {
		t.Fatalf("members-only charter text leaked in AP broadcast: %s", activityJSON)
	}
	var act map[string]interface{}
	if err := json.Unmarshal([]byte(activityJSON), &act); err != nil {
		t.Fatalf("unmarshal broadcast: %v", err)
	}
	obj, _ := act["object"].(map[string]interface{})
	if _, hasProposedBody := obj["gv:proposedBody"]; hasProposedBody {
		t.Errorf("expected gv:proposedBody omitted for members-only target doc, got %v", obj["gv:proposedBody"])
	}
}
