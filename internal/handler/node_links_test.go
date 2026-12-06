package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// A patch's website and links are hrefs on its public page, and the
// buttons a visitor off a short link presses
// (docs/adr/2026-12-06-a-short-domain-is-a-way-in.md). Before that record
// the PATCH stored whatever JSON it was sent.

func TestPatchLinksRefuseAnythingButHTTP(t *testing.T) {
	db := setupTestDB(t)
	admin, token := createTestUser(t, db, "links-admin", "member")
	nodeID := createTestNode(t, db, admin.ID, "The Selvage", "the-selvage", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	refused := []map[string]interface{}{
		{"links": []map[string]string{{"url": "javascript:alert(1)", "label": "x"}}},
		{"links": []map[string]string{{"url": "data:text/html,hi", "label": "x"}}},
		{"links": []map[string]string{{"url": "mailto:someone@example.com", "label": "x"}}},
		{"links": "https://not-a-list.example"},
		{"links": []interface{}{"https://not-an-object.example"}},
		{"website": "javascript:alert(2)"},
		{"website": 7},
	}
	for _, body := range refused {
		if w := patchNode(t, db, "the-selvage", token, body); w.Code != http.StatusBadRequest {
			t.Errorf("%v: expected 400, got %d %s", body, w.Code, w.Body.String())
		}
	}
	var links, website string
	if err := db.QueryRow("SELECT COALESCE(links,'[]'), website FROM nodes WHERE id = ?", nodeID).Scan(&links, &website); err != nil {
		t.Fatalf("read links: %v", err)
	}
	if links != "[]" || website != "" {
		t.Fatalf("a refused write stored something: links=%s website=%q", links, website)
	}
}

// What people type is accepted the way they type it: a bare domain gains
// https://, order is kept (it is the order of the buttons), a blank row is
// dropped and a label is trimmed.
func TestPatchLinksNormalizeAndKeepOrder(t *testing.T) {
	db := setupTestDB(t)
	admin, token := createTestUser(t, db, "links-admin2", "member")
	nodeID := createTestNode(t, db, admin.ID, "Red Rose Radio", "red-rose-radio", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	w := patchNode(t, db, "red-rose-radio", token, map[string]interface{}{
		"website": " redroseradio.example ",
		"links": []map[string]string{
			{"url": "instagram.example/redrose", "label": "  Instagram "},
			{"url": "   ", "label": "nothing"},
			{"url": "http://plain.example/tickets", "label": ""},
		},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", w.Code, w.Body.String())
	}
	r := authedRequest("GET", "/api/v1/nodes/red-rose-radio", nil, "")
	w = servePublicMux(t, "GET", "/api/v1/nodes/{slug}", handler.GetNode(db), r)
	var detail struct {
		Node model.Node `json:"node"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if detail.Node.Website != "https://redroseradio.example" {
		t.Errorf("website: %q", detail.Node.Website)
	}
	want := []model.NodeLink{
		{URL: "https://instagram.example/redrose", Label: "Instagram"},
		{URL: "http://plain.example/tickets", Label: ""},
	}
	if len(detail.Node.Links) != len(want) {
		t.Fatalf("links: %+v", detail.Node.Links)
	}
	for i := range want {
		if detail.Node.Links[i] != want[i] {
			t.Errorf("link %d: got %+v want %+v", i, detail.Node.Links[i], want[i])
		}
	}
}

func TestPatchLinksAreCapped(t *testing.T) {
	db := setupTestDB(t)
	admin, token := createTestUser(t, db, "links-admin3", "member")
	nodeID := createTestNode(t, db, admin.ID, "Tinkers", "tinkers", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	many := make([]map[string]string, 21)
	for i := range many {
		many[i] = map[string]string{"url": "https://a.example/" + string(rune('a'+i))}
	}
	if w := patchNode(t, db, "tinkers", token, map[string]interface{}{"links": many}); w.Code != http.StatusBadRequest {
		t.Errorf("21 links: expected 400, got %d", w.Code)
	}
	long := make([]byte, 61)
	for i := range long {
		long[i] = 'x'
	}
	if w := patchNode(t, db, "tinkers", token, map[string]interface{}{
		"links": []map[string]string{{"url": "https://a.example", "label": string(long)}},
	}); w.Code != http.StatusBadRequest {
		t.Errorf("61-character label: expected 400, got %d", w.Code)
	}
	if w := patchNode(t, db, "tinkers", token, map[string]interface{}{"links": many[:20]}); w.Code != http.StatusOK {
		t.Errorf("20 links: expected 200, got %d %s", w.Code, w.Body.String())
	}
}

// A row written before the check existed is not served: the read drops a
// link that would be refused today, so it never reaches an href.
func TestStoredBadLinkIsNotServed(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "links-admin4", "member")
	nodeID := createTestNode(t, db, admin.ID, "Old Row", "old-row", "open")
	if _, err := db.Exec(`UPDATE nodes SET links = ? WHERE id = ?`,
		`[{"url":"javascript:alert(1)","label":"bad"},{"url":"https://fine.example","label":"Fine"}]`, nodeID); err != nil {
		t.Fatal(err)
	}
	r := authedRequest("GET", "/api/v1/nodes/old-row", nil, "")
	w := servePublicMux(t, "GET", "/api/v1/nodes/{slug}", handler.GetNode(db), r)
	var detail struct {
		Node model.Node `json:"node"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(detail.Node.Links) != 1 || detail.Node.Links[0].URL != "https://fine.example" {
		t.Fatalf("links served: %+v", detail.Node.Links)
	}
}

// The instance says its short domain, and says nothing when it has none: a
// client prints the short link only where one will resolve.
func TestInstanceStatesItsShortDomain(t *testing.T) {
	db := setupTestDB(t)
	read := func(short string) string {
		cfg := testConfig()
		cfg.Instance.ShortDomain = short
		w := httptest.NewRecorder()
		handler.Instance(db, cfg)(w, httptest.NewRequest(http.MethodGet, "/api/v1/instance", nil))
		var got struct {
			ShortDomain *string `json:"short_domain"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if got.ShortDomain == nil {
			t.Fatalf("short_domain missing from the payload: %s", w.Body.String())
		}
		return *got.ShortDomain
	}
	if got := read("short.example"); got != "short.example" {
		t.Errorf("short_domain: %q", got)
	}
	if got := read(""); got != "" {
		t.Errorf("unset short_domain: %q", got)
	}
}
