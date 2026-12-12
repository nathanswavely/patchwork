package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// A patch may be in more than one place
// (docs/adr/2026-12-12-a-patch-may-be-in-more-than-one-place.md).

func putLocations(t *testing.T, db *database.DB, slug, token string, locations interface{}) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("PUT", "/api/v1/nodes/"+slug+"/locations", map[string]interface{}{"locations": locations}, token)
	return serveMux(t, db, "PUT", "/api/v1/nodes/{slug}/locations", handler.SetNodeLocations(db), r)
}

type otherLocation struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Address   string   `json:"address"`
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

func readOtherLocations(t *testing.T, db *database.DB, slug string) []otherLocation {
	t.Helper()
	r := httptest.NewRequest("GET", "/api/v1/nodes/"+slug, nil)
	w := serveOptionalMux(t, db, "GET", "/api/v1/nodes/{slug}", handler.GetNode(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("get node: %d %s", w.Code, w.Body.String())
	}
	var resp struct {
		OtherLocations *[]otherLocation `json:"other_locations"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode node: %v", err)
	}
	if resp.OtherLocations == nil {
		t.Fatalf("other_locations must always be an array, got none: %s", w.Body.String())
	}
	return *resp.OtherLocations
}

// The list is kept in the order sent, a row sent back with its id keeps it,
// and a row left out is removed. The patch's own address and marker are a
// different field and are never touched.
func TestOtherLocationsAreSetReadAndReordered(t *testing.T) {
	db := setupTestDB(t)
	admin, token := createTestUser(t, db, "places-admin", "member")
	nodeID := createTestNode(t, db, admin.ID, "Print Co-op", "print-co-op", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	if _, err := db.Exec("UPDATE nodes SET address = 'Prince St', latitude = 40.04, longitude = -76.3 WHERE id = ?", nodeID); err != nil {
		t.Fatalf("place the patch: %v", err)
	}

	if got := readOtherLocations(t, db, "print-co-op"); len(got) != 0 {
		t.Fatalf("a patch starts with no other locations, got %v", got)
	}

	w := putLocations(t, db, "print-co-op", token, []map[string]interface{}{
		{"label": "  Studio ", "address": "433 Ice Avenue", "latitude": 40.05, "longitude": -76.31},
		{"label": "Print shop", "address": "Above the record shop on Queen St"},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("set locations: %d %s", w.Code, w.Body.String())
	}
	got := readOtherLocations(t, db, "print-co-op")
	if len(got) != 2 || got[0].Label != "Studio" || got[1].Label != "Print shop" {
		t.Fatalf("expected Studio then Print shop, got %+v", got)
	}
	if got[0].Latitude == nil || *got[0].Latitude != 40.05 || got[1].Latitude != nil || got[1].Longitude != nil {
		t.Fatalf("markers: Studio placed and Print shop not, got %+v", got)
	}
	studioID, shopID := got[0].ID, got[1].ID

	// Reorder, rename one, add one, and leave nothing out.
	w = putLocations(t, db, "print-co-op", token, []map[string]interface{}{
		{"id": shopID, "label": "Shop", "address": "Above the record shop on Queen St"},
		{"id": studioID, "label": "Studio", "address": "433 Ice Avenue", "latitude": 40.05, "longitude": -76.31},
		{"address": "Binns Park"},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("reorder: %d %s", w.Code, w.Body.String())
	}
	got = readOtherLocations(t, db, "print-co-op")
	if len(got) != 3 || got[0].ID != shopID || got[0].Label != "Shop" || got[1].ID != studioID || got[2].Address != "Binns Park" {
		t.Fatalf("reorder kept neither ids nor order: %+v", got)
	}

	// The tree carries them for the map, as an array on every patch row.
	tr := httptest.NewRequest("GET", "/api/v1/nodes/tree", nil)
	tw := servePublicMux(t, "GET", "/api/v1/nodes/tree", handler.NodeTree(db), tr)
	var treeResp struct {
		Tree struct {
			Children []struct {
				Slug           string           `json:"slug"`
				OtherLocations *[]otherLocation `json:"other_locations"`
			} `json:"children"`
		} `json:"tree"`
	}
	tree := &treeResp.Tree
	if err := json.Unmarshal(tw.Body.Bytes(), &treeResp); err != nil {
		t.Fatalf("decode tree: %v", err)
	}
	found := false
	for _, c := range tree.Children {
		if c.OtherLocations == nil {
			t.Fatalf("tree row %s has no other_locations array", c.Slug)
		}
		if c.Slug == "print-co-op" {
			found = true
			if len(*c.OtherLocations) != 3 || (*c.OtherLocations)[0].ID != shopID {
				t.Fatalf("tree row carries %+v", *c.OtherLocations)
			}
		}
	}
	if !found {
		t.Fatalf("print-co-op is not in the tree: %s", tw.Body.String())
	}

	// An empty list removes them all.
	if w = putLocations(t, db, "print-co-op", token, []map[string]interface{}{}); w.Code != http.StatusOK {
		t.Fatalf("clear: %d %s", w.Code, w.Body.String())
	}
	if got = readOtherLocations(t, db, "print-co-op"); len(got) != 0 {
		t.Fatalf("expected none after clearing, got %+v", got)
	}

	var address string
	var lat float64
	if err := db.QueryRow("SELECT address, latitude FROM nodes WHERE id = ?", nodeID).Scan(&address, &lat); err != nil {
		t.Fatalf("read patch: %v", err)
	}
	if address != "Prince St" || lat != 40.04 {
		t.Fatalf("the patch's own location moved: %q %v", address, lat)
	}
}

// Only the patch's own admins keep the list. An instance admin holding no
// role there is refused like anyone else (docs/adr/115), and an unclaimed
// patch has no admin, so it keeps its one location until it is claimed.
func TestOtherLocationsAreThePatchAdminsToSet(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "venue-admin", "member")
	member, memberToken := createTestUser(t, db, "venue-member", "member")
	_, strangerToken := createTestUser(t, db, "venue-stranger", "member")
	_, stewardToken := createTestUser(t, db, "venue-steward", "admin")
	nodeID := createTestNode(t, db, admin.ID, "Two Rooms", "two-rooms", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, member.ID, nodeID, "member", "active")

	one := []map[string]interface{}{{"label": "Annex", "address": "Water St"}}
	for name, token := range map[string]string{"member": memberToken, "stranger": strangerToken, "instance admin": stewardToken} {
		if w := putLocations(t, db, "two-rooms", token, one); w.Code != http.StatusForbidden {
			t.Errorf("%s: expected 403, got %d %s", name, w.Code, w.Body.String())
		}
	}

	unclaimedID := createTestNode(t, db, admin.ID, "Nobody's Yet", "nobodys-yet", "open")
	if _, err := db.Exec("UPDATE nodes SET status = 'unclaimed' WHERE id = ?", unclaimedID); err != nil {
		t.Fatalf("unclaim: %v", err)
	}
	for name, token := range map[string]string{"instance admin": stewardToken, "former owner": adminToken} {
		if w := putLocations(t, db, "nobodys-yet", token, one); w.Code != http.StatusForbidden {
			t.Errorf("unclaimed, %s: expected 403, got %d %s", name, w.Code, w.Body.String())
		}
	}
	if w := putLocations(t, db, "no-such-patch", adminToken, one); w.Code != http.StatusNotFound {
		t.Errorf("unknown patch: expected 404, got %d", w.Code)
	}

	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM node_locations").Scan(&n); err != nil || n != 0 {
		t.Fatalf("a refused write stored %d rows (%v)", n, err)
	}
}

// A refused list changes nothing, including the rows already there.
func TestOtherLocationsRefuseWhatCannotBeDrawn(t *testing.T) {
	db := setupTestDB(t)
	admin, token := createTestUser(t, db, "shape-admin", "member")
	nodeID := createTestNode(t, db, admin.ID, "Shapes", "shapes", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	other := createTestNode(t, db, admin.ID, "Elsewhere", "elsewhere", "open")
	createTestMembership(t, db, admin.ID, other, "admin", "active")

	if w := putLocations(t, db, "shapes", token, []map[string]interface{}{{"address": "Kept"}}); w.Code != http.StatusOK {
		t.Fatalf("seed: %d %s", w.Code, w.Body.String())
	}
	if w := putLocations(t, db, "elsewhere", token, []map[string]interface{}{{"address": "Theirs"}}); w.Code != http.StatusOK {
		t.Fatalf("seed other: %d %s", w.Code, w.Body.String())
	}
	foreign := readOtherLocations(t, db, "elsewhere")[0].ID
	kept := readOtherLocations(t, db, "shapes")[0].ID

	long := make([]byte, 201)
	for i := range long {
		long[i] = 'a'
	}
	eleven := make([]map[string]interface{}, 11)
	for i := range eleven {
		eleven[i] = map[string]interface{}{"address": "somewhere"}
	}
	refused := map[string]interface{}{
		"half a marker":        []map[string]interface{}{{"address": "x", "latitude": 40.0}},
		"latitude off the map": []map[string]interface{}{{"address": "x", "latitude": 91.0, "longitude": 0.0}},
		"a marker in words":    []map[string]interface{}{{"address": "x", "latitude": "north", "longitude": 0.0}},
		"nothing to show":      []map[string]interface{}{{"label": "Studio"}},
		"an address too long":  []map[string]interface{}{{"address": string(long)}},
		"another patch's row":  []map[string]interface{}{{"id": foreign, "address": "Mine now"}},
		"the same row twice":   []map[string]interface{}{{"id": kept, "address": "a"}, {"id": kept, "address": "b"}},
		"eleven":               eleven,
		"not a list":           "Water St",
	}
	for name, body := range refused {
		if w := putLocations(t, db, "shapes", token, body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: expected 400, got %d %s", name, w.Code, w.Body.String())
		}
	}
	got := readOtherLocations(t, db, "shapes")
	if len(got) != 1 || got[0].ID != kept || got[0].Address != "Kept" {
		t.Fatalf("a refused write changed the list: %+v", got)
	}
	if theirs := readOtherLocations(t, db, "elsewhere"); len(theirs) != 1 || theirs[0].Address != "Theirs" {
		t.Fatalf("another patch's location moved: %+v", theirs)
	}
}
