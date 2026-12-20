package handler_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// A list row may say it repeats
// (docs/adr/2026-12-09-a-list-row-may-say-it-repeats.md).
//
// The claim is narrow on purpose: a row says how often, only while it
// still follows a rule a patch wrote, and a list still hands out nothing
// a rule could be addressed or rebuilt from.

type repeatsRow struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Repeats *struct {
		Freq     string `json:"freq"`
		Interval int    `json:"interval"`
	} `json:"repeats"`
}

func listWithRepeats(t *testing.T, db *database.DB, slug string) (map[string]repeatsRow, string) {
	t.Helper()
	r, _ := http.NewRequest("GET", "/api/v1/events?node_slug="+slug+"&limit=100", nil)
	w := servePublicMux(t, "GET", "/api/v1/events", handler.ListEvents(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("list events: %d — %s", w.Code, w.Body.String())
	}
	raw := w.Body.String()
	var resp struct {
		Items []repeatsRow `json:"items"`
	}
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	out := map[string]repeatsRow{}
	for _, it := range resp.Items {
		out[it.ID] = it
	}
	return out, raw
}

func TestAListRowSaysItRepeatsAndNothingMoreAboutTheRule(t *testing.T) {
	f := rehearsalSeries(t)
	rows, raw := listWithRepeats(t, f.db, "series-choir")
	dates := seriesRows(t, f.db, f.series)
	if len(dates) < 3 {
		t.Fatalf("fixture has %d dates", len(dates))
	}
	for _, d := range dates {
		got := rows[d.id].Repeats
		if got == nil || got.Freq != "weekly" || got.Interval != 1 {
			t.Fatalf("%s: repeats = %+v, want weekly every 1", d.key, got)
		}
	}
	// The ADR's line holds: a list still cannot address a rule or rebuild
	// one. `"repeat":` with its colon is the detail page's field.
	for _, leak := range []string{"series_id", `"repeat":`, "weekdays", "until", "series_rule", f.series} {
		if strings.Contains(raw, leak) {
			t.Errorf("the list carries %q", leak)
		}
	}
}

func TestADateTakenOutOfItsSeriesIsNoLongerARepeat(t *testing.T) {
	f := rehearsalSeries(t)
	dates := seriesRows(t, f.db, f.series)
	moved := dates[1]
	r := authedRequest("PATCH", "/api/v1/events/"+moved.id, map[string]interface{}{"title": "Rehearsal (church hall)"}, f.token)
	if w := serveMux(t, f.db, "PATCH", "/api/v1/events/{id}", handler.UpdateEvent(f.db), r); w.Code != http.StatusOK {
		t.Fatalf("edit one date: %d — %s", w.Code, w.Body.String())
	}
	rows, _ := listWithRepeats(t, f.db, "series-choir")
	if rows[moved.id].Repeats != nil {
		t.Errorf("the date edited on its own still says it repeats")
	}
	if rows[dates[2].id].Repeats == nil {
		t.Errorf("a date still following the series stopped saying so")
	}
}

func TestOnlyARuleAPatchWroteMakesARowSayItRepeats(t *testing.T) {
	f := rehearsalSeries(t)
	soon := clock.Format(time.Now().Add(72 * time.Hour))

	// An imported event: a feed has no rule here, whatever its RRULE was.
	source := seedEventSource(t, f.db, f.nodeID, f.ownerID, "https://example.org/cal.ics")
	imported := seedImportedEvent(t, f.db, f.nodeID, f.ownerID, source, "uid-weekly", "Weekly jam (imported)", soon)
	// An old row still carrying the retired recurrence word (docs/adr/101).
	legacy := createTestEvent(t, f.db, f.nodeID, f.ownerID, "Old weekly word")
	if _, err := f.db.Exec(`UPDATE events SET recurrence = 'weekly', starts_at = ? WHERE id = ?`, soon, legacy); err != nil {
		t.Fatalf("set recurrence: %v", err)
	}

	rows, _ := listWithRepeats(t, f.db, "series-choir")
	for name, id := range map[string]string{"imported": imported, "legacy word": legacy} {
		row, ok := rows[id]
		if !ok {
			t.Fatalf("%s event is not in the list", name)
		}
		if row.Repeats != nil {
			t.Errorf("%s event says it repeats: %+v", name, row.Repeats)
		}
	}
}

func TestMonthlyShapesReadAsMonthlyWithTheirInterval(t *testing.T) {
	db := setupTestDB(t)
	owner, token := createTestUser(t, db, "monthly-owner", "member")
	nodeID := createTestNode(t, db, owner.ID, "Guild", "monthly-guild", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")
	if _, err := db.Exec(`UPDATE nodes SET timezone = 'America/New_York' WHERE id = ?`, nodeID); err != nil {
		t.Fatalf("set zone: %v", err)
	}
	start := nextWeekday(t, "America/New_York", time.Thursday)
	make := func(title string, repeat map[string]interface{}) {
		w := postSeriesEvent(t, db, token, map[string]interface{}{
			"node_id": nodeID, "title": title, "starts_at": clock.Format(start), "repeat": repeat,
		})
		if w.Code != http.StatusCreated {
			t.Fatalf("create %s: %d — %s", title, w.Code, w.Body.String())
		}
	}
	make("By weekday", map[string]interface{}{"freq": "monthly_weekday"})
	make("By date", map[string]interface{}{"freq": "monthly_date"})
	make("Fortnightly", map[string]interface{}{"freq": "weekly", "interval": 2})

	rows, _ := listWithRepeats(t, db, "monthly-guild")
	want := map[string][2]interface{}{
		"By weekday": {"monthly", 1}, "By date": {"monthly", 1}, "Fortnightly": {"weekly", 2},
	}
	seen := map[string]bool{}
	for _, row := range rows {
		w, ok := want[row.Title]
		if !ok {
			continue
		}
		seen[row.Title] = true
		if row.Repeats == nil || row.Repeats.Freq != w[0] || row.Repeats.Interval != w[1] {
			t.Errorf("%s: repeats = %+v, want %v", row.Title, row.Repeats, w)
		}
	}
	if len(seen) != len(want) {
		t.Errorf("saw %v, want every one of %v", seen, want)
	}
}
