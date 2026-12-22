package handler_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// A repeating event is one thing a patch does, and its dates are ordinary
// rows. Counted by row, one weekly night sized a tile like thirteen events
// (docs/adr/2026-12-20-a-repeating-event-sizes-a-tile-once.md).

type treeSizing struct{ Events, Sizing int }

func treeSizingCounts(t *testing.T, db *database.DB) map[string]treeSizing {
	t.Helper()
	r, _ := http.NewRequest("GET", "/api/v1/nodes/tree", nil)
	w := servePublicMux(t, "GET", "/api/v1/nodes/tree", handler.NodeTree(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("tree: %d — %s", w.Code, w.Body.String())
	}
	var resp struct {
		Tree struct {
			Children []struct {
				Slug       string `json:"slug"`
				EventCount int    `json:"event_count"`
				Sizing     *int   `json:"sizing_event_count"`
			} `json:"children"`
		} `json:"tree"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode tree: %v", err)
	}
	out := map[string]treeSizing{}
	for _, c := range resp.Tree.Children {
		if c.Sizing == nil {
			t.Fatalf("%s: sizing_event_count missing from the tree", c.Slug)
		}
		out[c.Slug] = treeSizing{c.EventCount, *c.Sizing}
	}
	return out
}

func TestARepeatingEventSizesATileOnce(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "sizing-owner", "member")
	bar := createTestNode(t, db, owner.ID, "Bar", "bar", "open")
	hall := createTestNode(t, db, owner.ID, "Hall", "hall", "open")
	guest := createTestNode(t, db, owner.ID, "Guest", "guest", "open")
	createTestNode(t, db, owner.ID, "Quiet", "quiet", "open")

	now := time.Now().UTC()
	event := func(nodeID, title string, days int) string {
		t.Helper()
		id := createTestEvent(t, db, nodeID, owner.ID, title)
		if _, err := db.Exec(`UPDATE events SET starts_at = ? WHERE id = ?`,
			now.Add(time.Duration(days)*24*time.Hour).Format(time.RFC3339), id); err != nil {
			t.Fatalf("date event: %v", err)
		}
		return id
	}

	// The bar: one weekly night with eight dates behind it and thirteen
	// ahead, a date that was taken out of the series, and a one-off.
	series := "series-karaoke"
	if _, err := db.Exec(
		`INSERT INTO event_series (id, node_id, created_by, rule, starts_at, title)
		 VALUES (?, ?, ?, '{"freq":"weekly","interval":1,"weekdays":["mo"]}', ?, 'Karaoke')`,
		series, bar, owner.ID, now.Format(time.RFC3339)); err != nil {
		t.Fatalf("series: %v", err)
	}
	for i := -8; i < 13; i++ {
		id := event(bar, "Karaoke", i*7+1)
		if _, err := db.Exec(`UPDATE events SET series_id = ?, series_occurrence = ? WHERE id = ?`,
			series, now.Add(time.Duration(i*7+1)*24*time.Hour).Format("2006-01-02"), id); err != nil {
			t.Fatalf("attach to series: %v", err)
		}
	}
	event(bar, "Karaoke, moved", 100)
	event(bar, "Anniversary", 20)

	// The hall: five events of its own, none repeating, one linked to guest.
	var linked string
	for i := 0; i < 5; i++ {
		linked = event(hall, "Show", i+2)
	}
	if _, err := db.Exec(
		`INSERT INTO event_links (id, event_id, node_id, status, initiated_by, requested_by)
		 VALUES (?, ?, ?, 'confirmed', 'owner', ?)`,
		auth.NewUUIDv7(), linked, guest, owner.ID); err != nil {
		t.Fatalf("link: %v", err)
	}

	got := treeSizingCounts(t, db)
	want := map[string]treeSizing{
		"bar":   {Events: 23, Sizing: 3},
		"hall":  {Events: 5, Sizing: 5},
		"guest": {Events: 1, Sizing: 1},
		"quiet": {Events: 0, Sizing: 0},
	}
	for slug, w := range want {
		if got[slug] != w {
			t.Errorf("%s: got %+v, want %+v", slug, got[slug], w)
		}
	}
}
