package handler_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// A cancelled event stays and says so
// (docs/adr/2026-12-23-a-cancelled-event-stays-and-says-so.md).

func cancelledAt(t *testing.T, db *database.DB, eventID string) string {
	t.Helper()
	var v *string
	if err := db.QueryRow(`SELECT cancelled_at FROM events WHERE id = ?`, eventID).Scan(&v); err != nil {
		t.Fatalf("read cancelled_at: %v", err)
	}
	if v == nil {
		return ""
	}
	return *v
}

func TestACancelledEventStaysListedAndSaysSo(t *testing.T) {
	f := confirmedCoHost(t)
	rows := seriesRows(t, f.db, f.series)
	date := rows[1].id

	if w := editEvent(t, f.db, f.token, date, map[string]any{"cancelled": "yes"}); w.Code != http.StatusBadRequest {
		t.Fatalf("a word for cancelled: %d, want 400", w.Code)
	}
	w := editEvent(t, f.db, f.token, date, map[string]any{"cancelled": true})
	if w.Code != http.StatusOK {
		t.Fatalf("cancel: %d — %s", w.Code, w.Body.String())
	}
	var answered map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &answered)
	if s, _ := answered["cancelled_at"].(string); s == "" {
		t.Errorf("the answer does not carry cancelled_at: %v", answered["cancelled_at"])
	}
	first := cancelledAt(t, f.db, date)
	if first == "" {
		t.Fatal("the mark was not stored")
	}

	// Marking again keeps the first time.
	if w := editEvent(t, f.db, f.token, date, map[string]any{"cancelled": true}); w.Code != http.StatusOK {
		t.Fatalf("cancel twice: %d", w.Code)
	}
	if got := cancelledAt(t, f.db, date); got != first {
		t.Errorf("a second mark moved the time: %q then %q", first, got)
	}

	// The row is still there, on the page and in the list, with the mark.
	r := authedRequest("GET", "/api/v1/events/"+date, nil, "")
	d := servePublicMux(t, "GET", "/api/v1/events/{id}", handler.GetEvent(f.db), r)
	var detail map[string]any
	_ = json.Unmarshal(d.Body.Bytes(), &detail)
	if d.Code != http.StatusOK || detail["cancelled_at"] != first {
		t.Errorf("the event page: %d, cancelled_at %v", d.Code, detail["cancelled_at"])
	}
	r = authedRequest("GET", "/api/v1/events?include_past=true&limit=100", nil, "")
	l := servePublicMux(t, "GET", "/api/v1/events", handler.ListEvents(f.db), r)
	var list struct {
		Items []map[string]any `json:"items"`
	}
	_ = json.Unmarshal(l.Body.Bytes(), &list)
	seen, others := false, 0
	for _, it := range list.Items {
		if it["id"] == date {
			seen = it["cancelled_at"] == first
			continue
		}
		if v, present := it["cancelled_at"]; !present || v != nil {
			others++
		}
	}
	if !seen {
		t.Error("the list dropped the cancelled date or its mark")
	}
	if others != 0 {
		t.Errorf("%d other rows do not say cancelled_at: null", others)
	}

	// The other dates of the series are on, and the series does not put
	// the cancelled date back as a fresh one.
	if n := len(seriesRows(t, f.db, f.series)); n != len(rows)-1 {
		t.Errorf("the series now has %d dates following it, want %d", n, len(rows)-1)
	}

	// Taking the mark back.
	if w := editEvent(t, f.db, f.token, date, map[string]any{"cancelled": false}); w.Code != http.StatusOK {
		t.Fatalf("uncancel: %d", w.Code)
	}
	if got := cancelledAt(t, f.db, date); got != "" {
		t.Errorf("the mark stayed: %q", got)
	}
}

func TestACoHostWithEditRightsCancelsOneDate(t *testing.T) {
	f := confirmedCoHost(t)
	rows := seriesRows(t, f.db, f.series)
	date := rows[1].id

	// A co-host without the pen cannot, and neither can its plain member.
	if w := editEvent(t, f.db, f.bandToken, date, map[string]any{"cancelled": true}); w.Code != http.StatusForbidden {
		t.Fatalf("a co-host without edit rights: %d, want 403", w.Code)
	}
	r := authedRequest("PATCH", "/api/v1/event-series/"+f.series+"/links/"+f.bandID, map[string]any{"can_edit": true}, f.token)
	if w := serveMux(t, f.db, "PATCH", "/api/v1/event-series/{id}/links/{nodeId}", handler.SetEventSeriesLinkEditRights(f.db), r); w.Code != http.StatusOK {
		t.Fatalf("grant: %d — %s", w.Code, w.Body.String())
	}
	if w := editEvent(t, f.db, f.bandMemberToken, date, map[string]any{"cancelled": true}); w.Code != http.StatusForbidden {
		t.Fatalf("a member of the co-host: %d, want 403", w.Code)
	}
	if w := editEvent(t, f.db, f.bandToken, date, map[string]any{"cancelled": true}); w.Code != http.StatusOK {
		t.Fatalf("a co-host with edit rights: %d — %s", w.Code, w.Body.String())
	}
	if cancelledAt(t, f.db, date) == "" {
		t.Fatal("the co-host's mark was not stored")
	}
	// The co-host is still on the date it called off, and on the rest.
	if !eventWears(t, f.db, date, f.bandID) {
		t.Error("cancelling took the co-host off the date")
	}
	if cancelledAt(t, f.db, rows[2].id) != "" {
		t.Error("another date was cancelled too")
	}
}

func TestACancelledEventIsMarkedInItsFeeds(t *testing.T) {
	f := confirmedCoHost(t)
	rows := seriesRows(t, f.db, f.series)
	if w := editEvent(t, f.db, f.token, rows[1].id, map[string]any{"cancelled": true}); w.Code != http.StatusOK {
		t.Fatalf("cancel: %d — %s", w.Code, w.Body.String())
	}
	var slug string
	if err := f.db.QueryRow(`SELECT n.slug FROM nodes n JOIN event_series s ON s.node_id = n.id WHERE s.id = ?`, f.series).Scan(&slug); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	cfg.Instance.Domain = "quilt.example"
	r := authedRequest("GET", "/api/v1/nodes/"+slug+"/events.ics", nil, "")
	w := servePublicMux(t, "GET", "/api/v1/nodes/{slug}/events.ics", handler.NodeICSFeed(f.db, cfg), r)
	if w.Code != http.StatusOK {
		t.Fatalf("feed: %d", w.Code)
	}
	if got := strings.Count(w.Body.String(), "SUMMARY:Cancelled: "); got != 1 {
		t.Errorf("the calendar feed marks %d events cancelled, want 1", got)
	}
}
