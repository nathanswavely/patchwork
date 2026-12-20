package handler_test

import (
	"encoding/json"
	"fmt"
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

type patchLocation struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Address   string   `json:"address"`
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

func readLocations(t *testing.T, db *database.DB, slug string) []patchLocation {
	t.Helper()
	r := httptest.NewRequest("GET", "/api/v1/nodes/"+slug, nil)
	w := serveOptionalMux(t, db, "GET", "/api/v1/nodes/{slug}", handler.GetNode(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("get node: %d %s", w.Code, w.Body.String())
	}
	var resp struct {
		Locations *[]patchLocation `json:"locations"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode node: %v", err)
	}
	if resp.Locations == nil {
		t.Fatalf("locations must always be an array, got none: %s", w.Body.String())
	}
	return *resp.Locations
}

// The list is the whole list. The first entry is written onto the patch
// itself, where older readers look, and reads back first; a row sent back
// with its id keeps it; moving a row to the top swaps what the patch
// carries; and an empty list leaves the patch with no location at all.
func TestLocationsAreOneOrderedList(t *testing.T) {
	db := setupTestDB(t)
	admin, token := createTestUser(t, db, "places-admin", "member")
	nodeID := createTestNode(t, db, admin.ID, "Print Co-op", "print-co-op", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	if got := readLocations(t, db, "print-co-op"); len(got) != 0 {
		t.Fatalf("a patch with no address starts with no locations, got %v", got)
	}
	// A location set the old way, through the patch's own fields, is the
	// first in the list.
	if _, err := db.Exec("UPDATE nodes SET address = 'Prince St', latitude = 40.04, longitude = -76.3 WHERE id = ?", nodeID); err != nil {
		t.Fatalf("place the patch: %v", err)
	}
	if got := readLocations(t, db, "print-co-op"); len(got) != 1 || got[0].Address != "Prince St" || got[0].ID != "" {
		t.Fatalf("the patch's own address should read as its one location, got %+v", got)
	}

	w := putLocations(t, db, "print-co-op", token, []map[string]interface{}{
		{"label": "Gallery", "address": "Prince St", "latitude": 40.04, "longitude": -76.3},
		{"label": "  Studio ", "address": "433 Ice Avenue", "latitude": 40.05, "longitude": -76.31},
		{"label": "Print shop", "address": "Above the record shop on Queen St"},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("set locations: %d %s", w.Code, w.Body.String())
	}
	got := readLocations(t, db, "print-co-op")
	if len(got) != 3 || got[0].Label != "Gallery" || got[1].Label != "Studio" || got[2].Label != "Print shop" {
		t.Fatalf("expected Gallery, Studio, Print shop, got %+v", got)
	}
	if got[1].Latitude == nil || *got[1].Latitude != 40.05 || got[2].Latitude != nil || got[2].Longitude != nil {
		t.Fatalf("markers: Studio placed and Print shop not, got %+v", got)
	}
	studioID, shopID := got[1].ID, got[2].ID
	if studioID == "" || shopID == "" {
		t.Fatalf("a later location is a row and has an id: %+v", got)
	}
	var label, address string
	if err := db.QueryRow("SELECT location_label, address FROM nodes WHERE id = ?", nodeID).Scan(&label, &address); err != nil {
		t.Fatalf("read patch: %v", err)
	}
	if label != "Gallery" || address != "Prince St" {
		t.Fatalf("the first location should be on the patch, got %q %q", label, address)
	}

	// Print shop moves to the top: the patch now carries it, the Gallery
	// becomes a row, and the Studio keeps its id.
	w = putLocations(t, db, "print-co-op", token, []map[string]interface{}{
		{"id": shopID, "label": "Print shop", "address": "Above the record shop on Queen St"},
		{"label": "Gallery", "address": "Prince St", "latitude": 40.04, "longitude": -76.3},
		{"id": studioID, "label": "Studio", "address": "433 Ice Avenue", "latitude": 40.05, "longitude": -76.31},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("reorder: %d %s", w.Code, w.Body.String())
	}
	got = readLocations(t, db, "print-co-op")
	if len(got) != 3 || got[0].Label != "Print shop" || got[0].ID != "" || got[1].Label != "Gallery" || got[2].ID != studioID {
		t.Fatalf("reorder: %+v", got)
	}
	var lat *float64
	if err := db.QueryRow("SELECT address, latitude FROM nodes WHERE id = ?", nodeID).Scan(&address, &lat); err != nil {
		t.Fatalf("read patch: %v", err)
	}
	if address != "Above the record shop on Queen St" || lat != nil {
		t.Fatalf("the patch should carry the new first location, got %q %v", address, lat)
	}
	var rows int
	if err := db.QueryRow("SELECT COUNT(*) FROM node_locations WHERE node_id = ?", nodeID).Scan(&rows); err != nil || rows != 2 {
		t.Fatalf("expected two rows behind the first, got %d (%v)", rows, err)
	}

	// The tree carries the whole list for the map, as an array on every row.
	tr := httptest.NewRequest("GET", "/api/v1/nodes/tree", nil)
	tw := servePublicMux(t, "GET", "/api/v1/nodes/tree", handler.NodeTree(db), tr)
	var treeResp struct {
		Tree struct {
			Children []struct {
				Slug      string           `json:"slug"`
				Locations *[]patchLocation `json:"locations"`
			} `json:"children"`
		} `json:"tree"`
	}
	if err := json.Unmarshal(tw.Body.Bytes(), &treeResp); err != nil {
		t.Fatalf("decode tree: %v", err)
	}
	found := false
	for _, c := range treeResp.Tree.Children {
		if c.Locations == nil {
			t.Fatalf("tree row %s has no locations array", c.Slug)
		}
		if c.Slug == "print-co-op" {
			found = true
			if len(*c.Locations) != 3 || (*c.Locations)[0].Label != "Print shop" || (*c.Locations)[2].ID != studioID {
				t.Fatalf("tree row carries %+v", *c.Locations)
			}
		}
	}
	if !found {
		t.Fatalf("print-co-op is not in the tree: %s", tw.Body.String())
	}

	// An empty list removes them all, the one on the patch included.
	if w = putLocations(t, db, "print-co-op", token, []map[string]interface{}{}); w.Code != http.StatusOK {
		t.Fatalf("clear: %d %s", w.Code, w.Body.String())
	}
	if got = readLocations(t, db, "print-co-op"); len(got) != 0 {
		t.Fatalf("expected none after clearing, got %+v", got)
	}
	if err := db.QueryRow("SELECT location_label || address FROM nodes WHERE id = ?", nodeID).Scan(&address); err != nil || address != "" {
		t.Fatalf("clearing should empty the patch's own location, got %q (%v)", address, err)
	}
}

// Only the patch's own admins keep the list. An instance admin holding no
// role there is refused like anyone else (docs/adr/115), and an unclaimed
// patch has no admin, so it keeps its one location until it is claimed.
func TestLocationsAreThePatchAdminsToSet(t *testing.T) {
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
func TestLocationsRefuseWhatCannotBeDrawn(t *testing.T) {
	db := setupTestDB(t)
	admin, token := createTestUser(t, db, "shape-admin", "member")
	nodeID := createTestNode(t, db, admin.ID, "Shapes", "shapes", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	other := createTestNode(t, db, admin.ID, "Elsewhere", "elsewhere", "open")
	createTestMembership(t, db, admin.ID, other, "admin", "active")

	if w := putLocations(t, db, "shapes", token, []map[string]interface{}{{"address": "First"}, {"address": "Kept"}}); w.Code != http.StatusOK {
		t.Fatalf("seed: %d %s", w.Code, w.Body.String())
	}
	if w := putLocations(t, db, "elsewhere", token, []map[string]interface{}{{"address": "Their first"}, {"address": "Theirs"}}); w.Code != http.StatusOK {
		t.Fatalf("seed other: %d %s", w.Code, w.Body.String())
	}
	foreign := readLocations(t, db, "elsewhere")[1].ID
	kept := readLocations(t, db, "shapes")[1].ID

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
	got := readLocations(t, db, "shapes")
	if len(got) != 2 || got[0].Address != "First" || got[1].ID != kept || got[1].Address != "Kept" {
		t.Fatalf("a refused write changed the list: %+v", got)
	}
	if theirs := readLocations(t, db, "elsewhere"); len(theirs) != 2 || theirs[1].Address != "Theirs" {
		t.Fatalf("another patch's location moved: %+v", theirs)
	}
}

// Concurrent PUT /locations requests must serialize existing-row deletion
// inside the transaction so stale rows are never left behind past maxLocations.
func TestConcurrentSetNodeLocationsLeavesNoStaleRows(t *testing.T) {
	db := setupTestDB(t)
	admin, token := createTestUser(t, db, "loc-race", "member")
	nodeID := createTestNode(t, db, admin.ID, "Race Venue", "race-venue", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	makeList := func(prefix string, count int) []map[string]interface{} {
		list := make([]map[string]interface{}, count)
		for i := 0; i < count; i++ {
			list[i] = map[string]interface{}{"address": fmt.Sprintf("%s-%d", prefix, i)}
		}
		return list
	}

	const workers = 6
	codes := make(chan int, workers)
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		prefix := fmt.Sprintf("batch-%d", i)
		go func(p string) {
			<-start
			w := putLocations(t, db, "race-venue", token, makeList(p, 10))
			codes <- w.Code
		}(prefix)
	}
	close(start)

	for i := 0; i < workers; i++ {
		if code := <-codes; code != http.StatusOK {
			t.Errorf("concurrent put %d: got status %d, want 200", i, code)
		}
	}
	got := readLocations(t, db, "race-venue")
	if len(got) != 10 {
		t.Fatalf("expected exactly 10 locations after concurrent PUTs, got %d", len(got))
	}
}
