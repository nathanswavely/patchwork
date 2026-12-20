package handler_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// A patch can change its address, and every address it gave up keeps
// leading to it (docs/adr/2026-12-07-a-patch-can-change-its-address.md).

// slugServer is the slice of the real server these tests need: the
// routes that read a slug, behind the middleware that answers old ones.
func slugServer(db *database.DB) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/nodes/{slug}", middleware.AuthOptional(db, handler.GetNode(db)))
	mux.HandleFunc("PATCH /api/v1/nodes/{slug}", middleware.AuthRequired(db, handler.UpdateNode(db)))
	mux.HandleFunc("POST /api/v1/nodes", middleware.AuthRequired(db, handler.CreateNode(db)))
	mux.HandleFunc("GET /embed/patches/{slug}/events", handler.NodeEventsEmbed(db, feedTestConfig()))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK) // the SPA
	})
	return middleware.RetiredSlugs(db, mux)
}

func serveSlug(db *database.DB, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	slugServer(db).ServeHTTP(w, r)
	return w
}

func currentSlug(t *testing.T, db *database.DB, nodeID string) string {
	t.Helper()
	var slug string
	if err := db.QueryRow("SELECT slug FROM nodes WHERE id = ?", nodeID).Scan(&slug); err != nil {
		t.Fatalf("read slug: %v", err)
	}
	return slug
}

func TestPatchAddressChangesAndTheOldOneStillLeadsThere(t *testing.T) {
	db := setupTestDB(t)
	admin, token := createTestUser(t, db, "slug-admin", "member")
	nodeID := createTestNode(t, db, admin.ID, "Torn Do", "torn-do-torn-do", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	w := patchNode(t, db, "torn-do-torn-do", token, map[string]interface{}{"slug": "  Torn-Do "})
	if w.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", w.Code, w.Body.String())
	}
	var body struct {
		Slug string `json:"slug"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Slug != "torn-do" {
		t.Fatalf("the answer names %q, want torn-do", body.Slug)
	}
	if got := currentSlug(t, db, nodeID); got != "torn-do" {
		t.Fatalf("slug is %q, want torn-do", got)
	}

	var owner string
	if err := db.QueryRow("SELECT node_id FROM node_slug_history WHERE slug = 'torn-do-torn-do'").Scan(&owner); err != nil || owner != nodeID {
		t.Fatalf("old address not kept for this patch: owner=%q err=%v", owner, err)
	}
	var meta string
	if err := db.QueryRow(`SELECT metadata FROM audit_log WHERE action = 'node.slug_changed' AND entity_id = ?`, nodeID).Scan(&meta); err != nil {
		t.Fatalf("no audit line: %v", err)
	}
	var detail map[string]any
	if err := json.Unmarshal([]byte(meta), &detail); err != nil {
		t.Fatalf("audit metadata: %v", err)
	}
	if detail["from"] != "torn-do-torn-do" || detail["to"] != "torn-do" {
		t.Errorf("audit says %v", detail)
	}

	// The API answers the old address for the patch, and the body names
	// the new one.
	w = serveSlug(db, authedRequest("GET", "/api/v1/nodes/torn-do-torn-do", nil, ""))
	if w.Code != http.StatusOK {
		t.Fatalf("GET on the old address: %d %s", w.Code, w.Body.String())
	}
	var got struct {
		Node struct {
			ID   string `json:"id"`
			Slug string `json:"slug"`
		} `json:"node"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Node.ID != nodeID || got.Node.Slug != "torn-do" {
		t.Errorf("old address answered %+v", got.Node)
	}

	// A write on the old address lands on the patch.
	w = serveSlug(db, authedRequest("PATCH", "/api/v1/nodes/torn-do-torn-do", map[string]any{"description": "still here"}, token))
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH on the old address: %d %s", w.Code, w.Body.String())
	}
	var desc string
	if err := db.QueryRow("SELECT description FROM nodes WHERE id = ?", nodeID).Scan(&desc); err != nil || desc != "still here" {
		t.Errorf("write on the old address: desc=%q err=%v", desc, err)
	}

	// A page load on the old address is sent to the new one, deeper path
	// and query kept, and temporarily: the patch may take it back.
	w = serveSlug(db, httptest.NewRequest("GET", "/patches/torn-do-torn-do/events?view=month", nil))
	if w.Code != http.StatusFound {
		t.Fatalf("page on the old address: %d, want 302", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/patches/torn-do/events?view=month" {
		t.Errorf("redirected to %q", loc)
	}
	// The current address is served as it is.
	w = serveSlug(db, httptest.NewRequest("GET", "/patches/torn-do", nil))
	if w.Code != http.StatusOK {
		t.Errorf("page on the current address: %d", w.Code)
	}
}

func TestPatchAddressRefusesWhatCannotBeAnAddress(t *testing.T) {
	db := setupTestDB(t)
	admin, token := createTestUser(t, db, "slug-refuse", "member")
	nodeID := createTestNode(t, db, admin.ID, "The Selvage", "the-selvage", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	other := createTestNode(t, db, admin.ID, "Gallery Row", "gallery-row", "open")
	if _, err := db.Exec(`INSERT INTO node_slug_history (slug, node_id) VALUES ('old-gallery', ?)`, other); err != nil {
		t.Fatal(err)
	}
	createTestUser(t, db, "somebody", "member")

	cases := []struct {
		slug any
		code int
	}{
		{"a", http.StatusBadRequest},
		{"has space", http.StatusBadRequest},
		{"under_score", http.StatusBadRequest},
		{"-leading", http.StatusBadRequest},
		{"double--hyphen", http.StatusBadRequest},
		{"café", http.StatusBadRequest},
		{fmt.Sprintf("%061d", 0), http.StatusBadRequest},
		{7, http.StatusBadRequest},
		{"new", http.StatusConflict},
		{"tree", http.StatusConflict},
		{"admin", http.StatusConflict},
		{"moderator", http.StatusConflict},
		{"security", http.StatusConflict},
		{"support", http.StatusConflict},
		{"instance", http.StatusConflict},
		{"gallery-row", http.StatusConflict},
		{"old-gallery", http.StatusConflict},
		{"somebody", http.StatusConflict},
	}
	for _, c := range cases {
		w := patchNode(t, db, "the-selvage", token, map[string]interface{}{"slug": c.slug, "description": "changed"})
		if w.Code != c.code {
			t.Errorf("%v: got %d %s, want %d", c.slug, w.Code, w.Body.String(), c.code)
		}
	}
	if got := currentSlug(t, db, nodeID); got != "the-selvage" {
		t.Fatalf("a refused address was taken: %q", got)
	}
	// A refused address refuses the whole edit.
	var desc string
	if err := db.QueryRow("SELECT description FROM nodes WHERE id = ?", nodeID).Scan(&desc); err != nil {
		t.Fatal(err)
	}
	if desc == "changed" {
		t.Error("an edit carrying a refused address was saved")
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM node_slug_history WHERE node_id = ?", nodeID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("refusals retired %d addresses", n)
	}
}

// The settings form may send the slug it loaded back with an unrelated
// save. That is not a rename and retires nothing.
func TestPatchAddressUnchangedIsNotARename(t *testing.T) {
	db := setupTestDB(t)
	admin, token := createTestUser(t, db, "slug-same", "member")
	nodeID := createTestNode(t, db, admin.ID, "Loom", "loom", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	w := patchNode(t, db, "loom", token, map[string]interface{}{"slug": "loom", "description": "x"})
	if w.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", w.Code, w.Body.String())
	}
	var retired, logged int
	if err := db.QueryRow("SELECT COUNT(*) FROM node_slug_history").Scan(&retired); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM audit_log WHERE action = 'node.slug_changed'").Scan(&logged); err != nil {
		t.Fatal(err)
	}
	if retired != 0 || logged != 0 {
		t.Errorf("an unchanged slug was recorded as a rename: %d retired, %d logged", retired, logged)
	}
}

func TestPatchCanTakeBackAnOldAddress(t *testing.T) {
	db := setupTestDB(t)
	admin, token := createTestUser(t, db, "slug-back", "member")
	nodeID := createTestNode(t, db, admin.ID, "Bobbin", "bobbin", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	if w := patchNode(t, db, "bobbin", token, map[string]interface{}{"slug": "bobbin-club"}); w.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", w.Code, w.Body.String())
	}
	if w := patchNode(t, db, "bobbin-club", token, map[string]interface{}{"slug": "bobbin"}); w.Code != http.StatusOK {
		t.Fatalf("take back: %d %s", w.Code, w.Body.String())
	}
	if got := currentSlug(t, db, nodeID); got != "bobbin" {
		t.Fatalf("slug is %q", got)
	}
	rows, err := db.Query("SELECT slug FROM node_slug_history WHERE node_id = ?", nodeID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var held []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		held = append(held, s)
	}
	if len(held) != 1 || held[0] != "bobbin-club" {
		t.Errorf("history holds %v, want [bobbin-club]", held)
	}
	// And the address it gave up the second time leads back.
	if got := middleware.CurrentSlugFor(db, "bobbin-club"); got != "bobbin" {
		t.Errorf("bobbin-club leads to %q", got)
	}
}

func TestPatchAddressesInReserveAreCapped(t *testing.T) {
	db := setupTestDB(t)
	admin, token := createTestUser(t, db, "slug-cap", "member")
	nodeID := createTestNode(t, db, admin.ID, "Spool", "spool", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	for i := 0; i < 10; i++ {
		if _, err := db.Exec(`INSERT INTO node_slug_history (slug, node_id) VALUES (?, ?)`, fmt.Sprintf("spool-%d", i), nodeID); err != nil {
			t.Fatal(err)
		}
	}
	if w := patchNode(t, db, "spool", token, map[string]interface{}{"slug": "spool-new"}); w.Code != http.StatusConflict {
		t.Fatalf("a new address past the cap: %d %s", w.Code, w.Body.String())
	}
	// Going back to one it holds frees a row, so it is still allowed.
	if w := patchNode(t, db, "spool", token, map[string]interface{}{"slug": "spool-3"}); w.Code != http.StatusOK {
		t.Fatalf("taking one back at the cap: %d %s", w.Code, w.Body.String())
	}
}

func TestOnlyAPatchAdminChangesItsAddress(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "slug-owner", "member")
	member, memberToken := createTestUser(t, db, "slug-member", "member")
	nodeID := createTestNode(t, db, admin.ID, "Thimble", "thimble", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, member.ID, nodeID, "member", "active")

	if w := patchNode(t, db, "thimble", memberToken, map[string]interface{}{"slug": "thimble-two"}); w.Code != http.StatusForbidden {
		t.Fatalf("a member renamed the patch: %d %s", w.Code, w.Body.String())
	}
	if got := currentSlug(t, db, nodeID); got != "thimble" {
		t.Errorf("slug is %q", got)
	}
}

// A retired address belongs to its patch for good: a new patch is given
// another one, a person cannot take it as a username, and its fediverse
// handle still finds the patch.
func TestARetiredAddressIsNobodyElses(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")
	admin, token := createTestUser(t, db, "slug-keep", "member")
	nodeID := createTestNode(t, db, admin.ID, "Weft", "weft", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	if w := patchNode(t, db, "weft", token, map[string]interface{}{"slug": "weft-collective"}); w.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", w.Code, w.Body.String())
	}

	w := serveSlug(db, authedRequest("POST", "/api/v1/nodes", map[string]string{"name": "Weft"}, token))
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	var created struct {
		ID   string `json:"id"`
		Slug string `json:"slug"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if created.Slug == "weft" || created.Slug == "" {
		t.Errorf("a new patch was given the retired address %q", created.Slug)
	}

	if err := auth.CheckUsernameAvailable(db, "weft"); err == nil {
		t.Error("a person may take a retired address as a username")
	}

	r := httptest.NewRequest("GET", "/.well-known/webfinger?resource=acct:weft@test.example.com", nil)
	w = servePublicMux(t, "GET", "/.well-known/webfinger", handler.WebFinger(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("webfinger on the old handle: %d %s", w.Code, w.Body.String())
	}
	if want := "https://test.example.com/ap/nodes/" + nodeID; !strings.Contains(w.Body.String(), want) {
		t.Errorf("old handle answered %s, want the actor %s", w.Body.String(), want)
	}
}

// A history row can only ever fail to redirect: an address some patch holds
// today answers for that patch, whatever the history says.
func TestALiveAddressBeatsAStrayHistoryRow(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "slug-stray", "member")
	createTestNode(t, db, admin.ID, "Hem", "hem", "open")
	other := createTestNode(t, db, admin.ID, "Hem Two", "hem-two", "open")
	if _, err := db.Exec(`INSERT INTO node_slug_history (slug, node_id) VALUES ('hem', ?)`, other); err != nil {
		t.Fatal(err)
	}
	if got := middleware.CurrentSlugFor(db, "hem"); got != "" {
		t.Errorf("a live address was redirected to %q", got)
	}
	w := serveSlug(db, httptest.NewRequest("GET", "/patches/hem", nil))
	if w.Code != http.StatusOK {
		t.Errorf("the live patch's page answered %d", w.Code)
	}
}

// An embed is pasted into somebody else's website, so its address is the one
// a patch can least go round and change. A rename must leave it working, and
// the framed page links to the address the patch uses now.
func TestAnEmbedOnSomebodysSiteFollowsARename(t *testing.T) {
	db := setupTestDB(t)
	admin, token := createTestUser(t, db, "embed-renamer", "member")
	nodeID := createTestNode(t, db, admin.ID, "Old Hall", "old-hall", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	if w := patchNode(t, db, "old-hall", token, map[string]interface{}{"slug": "new-hall"}); w.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", w.Code, w.Body.String())
	}

	w := serveSlug(db, httptest.NewRequest("GET", "/embed/patches/old-hall/events", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("the old embed address answered %d, want 200", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "/patches/new-hall") {
		t.Errorf("the framed page does not link to the new address")
	}
	if strings.Contains(body, "/patches/old-hall") {
		t.Errorf("the framed page still links to the old address")
	}
}

// Creating a patch named after a reserved route word, a reserved authority
// handle, or an existing user's username appends a suffix rather than
// shadowing static routes or WebFinger handles.
func TestCreateNodeUniqueSlugAvoidsReservedHandlesAndUsernames(t *testing.T) {
	db := setupTestDB(t)
	_, token := createTestUser(t, db, "slug-creator", "member")
	createTestUser(t, db, "riverbend", "member")

	for _, tc := range []struct {
		name      string
		forbidden string
	}{
		{"Tree", "tree"},
		{"New", "new"},
		{"Admin", "admin"},
		{"Security", "security"},
		{"Riverbend", "riverbend"},
	} {
		w := serveSlug(db, authedRequest("POST", "/api/v1/nodes", map[string]string{"name": tc.name}, token))
		if w.Code != http.StatusCreated {
			t.Fatalf("create %q: %d %s", tc.name, w.Code, w.Body.String())
		}
		var created struct {
			Slug string `json:"slug"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
			t.Fatalf("decode %q: %v", tc.name, err)
		}
		if created.Slug == tc.forbidden || !strings.HasPrefix(created.Slug, tc.forbidden+"-") {
			t.Errorf("create %q: got slug %q, want suffixed %s-xxxx", tc.name, created.Slug, tc.forbidden)
		}
	}
}

// Concurrent renames at maxRetiredSlugs - 1 cannot push a patch past the cap.
func TestConcurrentPatchRenamesRespectRetiredSlugCap(t *testing.T) {
	db := setupTestDB(t)
	admin, token := createTestUser(t, db, "slug-race", "member")
	nodeID := createTestNode(t, db, admin.ID, "Shuttle", "shuttle", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	for i := 0; i < 9; i++ {
		if _, err := db.Exec(`INSERT INTO node_slug_history (slug, node_id) VALUES (?, ?)`, fmt.Sprintf("shuttle-%d", i), nodeID); err != nil {
			t.Fatal(err)
		}
	}

	const n = 5
	codes := make(chan int, n)
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		target := fmt.Sprintf("shuttle-new-%d", i)
		go func(slug string) {
			<-start
			w := patchNode(t, db, "shuttle", token, map[string]interface{}{"slug": slug})
			codes <- w.Code
		}(target)
	}
	close(start)

	okCount := 0
	for i := 0; i < n; i++ {
		if <-codes == http.StatusOK {
			okCount++
		}
	}
	if okCount != 1 {
		t.Errorf("expected exactly 1 concurrent rename to succeed, got %d", okCount)
	}
	var retired int
	if err := db.QueryRow(`SELECT COUNT(*) FROM node_slug_history WHERE node_id = ?`, nodeID).Scan(&retired); err != nil {
		t.Fatal(err)
	}
	if retired > 10 {
		t.Errorf("retired slugs = %d, exceeded cap 10", retired)
	}
}
