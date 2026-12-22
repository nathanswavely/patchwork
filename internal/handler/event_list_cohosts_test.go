package handler_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// A list row names an event's confirmed co-hosts, as the event page's
// "Hosted by" line does (docs/adr/032), and never a pending link.
func TestAListRowNamesConfirmedCoHostsOnly(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "ev-ch-owner", "member")
	venue := createTestNode(t, db, owner.ID, "Venue", "ev-ch-venue", "open")
	band := createTestNode(t, db, owner.ID, "Band", "ev-ch-band", "open")
	asked := createTestNode(t, db, owner.ID, "Asked", "ev-ch-asked", "open")

	gig := insertEvent(t, db, venue, owner.ID, "The Gig", soon(6))
	solo := insertEvent(t, db, venue, owner.ID, "Solo", soon(8))
	linkEvent(t, db, gig, band, "confirmed", owner.ID)
	linkEvent(t, db, gig, asked, "pending", owner.ID)

	r, _ := http.NewRequest("GET", "/api/v1/events?node_slug=ev-ch-venue&limit=100", nil)
	w := servePublicMux(t, "GET", "/api/v1/events", handler.ListEvents(db), r)
	var resp struct {
		Items []struct {
			ID      string `json:"id"`
			CoHosts []struct {
				Name string `json:"name"`
				Slug string `json:"slug"`
			} `json:"co_hosts"`
		} `json:"items"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	seen := 0
	for _, it := range resp.Items {
		switch it.ID {
		case gig:
			seen++
			if len(it.CoHosts) != 1 || it.CoHosts[0].Name != "Band" || it.CoHosts[0].Slug != "ev-ch-band" {
				t.Errorf("co_hosts = %+v, want Band alone", it.CoHosts)
			}
		case solo:
			seen++
			if it.CoHosts == nil || len(it.CoHosts) != 0 {
				t.Errorf("an event with no co-hosts sends %+v, want an empty array", it.CoHosts)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("saw %d of the 2 events", seen)
	}
}
