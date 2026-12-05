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

// The cards list prints an upcoming figure off the tree, and the card opens
// the profile, which prints GetNode's. A card that says "2 upcoming" over a
// page that says one is the disagreement this guards: every patch here is
// asked both ways and the answers must match, as well as being right.

func treeUpcomingCounts(t *testing.T, db *database.DB) map[string]int {
	t.Helper()
	r, _ := http.NewRequest("GET", "/api/v1/nodes/tree", nil)
	w := servePublicMux(t, "GET", "/api/v1/nodes/tree", handler.NodeTree(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("tree: %d — %s", w.Code, w.Body.String())
	}
	var resp struct {
		Tree struct {
			Children []struct {
				Slug               string `json:"slug"`
				EventCount         int    `json:"event_count"`
				UpcomingEventCount *int   `json:"upcoming_event_count"`
			} `json:"children"`
		} `json:"tree"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode tree: %v", err)
	}
	out := map[string]int{}
	for _, c := range resp.Tree.Children {
		if c.UpcomingEventCount == nil {
			t.Fatalf("%s: upcoming_event_count missing from the tree", c.Slug)
		}
		out[c.Slug] = *c.UpcomingEventCount
	}
	return out
}

func TestTreeUpcomingCountMatchesTheProfile(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "tree-count-owner", "member")
	venue := createTestNode(t, db, owner.ID, "Venue", "venue", "open")
	guest := createTestNode(t, db, owner.ID, "Guest", "guest", "open")
	hidden := createTestNode(t, db, owner.ID, "Hidden", "hidden", "open")
	if _, err := db.Exec(`UPDATE nodes SET visibility = 'private' WHERE id = ?`, hidden); err != nil {
		t.Fatalf("make private: %v", err)
	}

	now := time.Now().UTC()
	link := func(eventID, nodeID, status string) {
		if _, err := db.Exec(
			`INSERT INTO event_links (id, event_id, node_id, status, initiated_by, requested_by)
			 VALUES (?, ?, ?, ?, 'owner', ?)`,
			auth.NewUUIDv7(), eventID, nodeID, status, owner.ID,
		); err != nil {
			t.Fatalf("insert event_link: %v", err)
		}
	}

	insertEvent(t, db, venue, owner.ID, "Last spring", now.Add(-90*24*time.Hour))
	insertEvent(t, db, venue, owner.ID, "Last week", now.Add(-7*24*time.Hour))
	insertEvent(t, db, venue, owner.ID, "Tonight", now.Add(2*time.Hour))
	shared := insertEvent(t, db, venue, owner.ID, "Shared bill", now.Add(48*time.Hour))
	proposed := insertEvent(t, db, venue, owner.ID, "Proposed bill", now.Add(72*time.Hour))
	insertEvent(t, db, venue, owner.ID, "Removed", now.Add(80*time.Hour), func(id string) {
		if _, err := db.Exec(`UPDATE events SET removed_at = ? WHERE id = ?`, now.Format(time.RFC3339), id); err != nil {
			t.Fatalf("soft-remove: %v", err)
		}
	})
	insertEvent(t, db, venue, owner.ID, "Members only", now.Add(90*time.Hour), func(id string) {
		if _, err := db.Exec(`UPDATE events SET visibility = 'members' WHERE id = ?`, id); err != nil {
			t.Fatalf("set visibility: %v", err)
		}
	})
	link(shared, guest, "confirmed")
	link(proposed, guest, "pending")
	secret := insertEvent(t, db, hidden, owner.ID, "Private host's night", now.Add(100*time.Hour))
	link(secret, guest, "confirmed")

	tree := treeUpcomingCounts(t, db)

	// Venue: tonight, the shared bill and the proposed bill. Not the past,
	// not the removed one, not the members-only one to a stranger.
	// Guest: the confirmed link only; a pending link is not on the bill and
	// a private host's event is not counted on another patch's card.
	want := map[string]int{"venue": 3, "guest": 1}
	for slug, n := range want {
		if _, ok := tree[slug]; !ok {
			t.Fatalf("%s is not on the tree", slug)
		}
		if tree[slug] != n {
			t.Errorf("%s: tree upcoming_event_count = %d, want %d", slug, tree[slug], n)
		}
		if profile := upcomingCount(t, db, slug); profile != tree[slug] {
			t.Errorf("%s: card says %d upcoming, the profile it opens says %d", slug, tree[slug], profile)
		}
	}
}
