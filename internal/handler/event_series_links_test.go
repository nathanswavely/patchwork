package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/eventsource"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// A repeating event keeps its co-hosts
// (docs/adr/2026-12-22-a-repeating-event-keeps-its-co-hosts.md).
//
// What every test here counts is event_links rows on dates, because that
// is what a co-host's patch page, the feeds and the quilt read. A series
// link nobody's date wears is the bug this was built to end.

type seriesCoHostFixture struct {
	seriesFixture
	bandID, bandToken, bandMemberToken string
}

// rehearsalWithBand is the choir's weekly rehearsal plus a band with an
// admin and a plain member, not yet asked to co-host.
func rehearsalWithBand(t *testing.T) seriesCoHostFixture {
	t.Helper()
	f := rehearsalSeries(t)
	bandAdmin, bandToken := createTestUser(t, f.db, "series-band-admin", "member")
	bandMember, bandMemberToken := createTestUser(t, f.db, "series-band-member", "member")
	bandID := createTestNode(t, f.db, bandAdmin.ID, "Bad Hints", "bad-hints", "invite_only")
	createTestMembership(t, f.db, bandAdmin.ID, bandID, "admin", "active")
	createTestMembership(t, f.db, bandMember.ID, bandID, "member", "active")
	return seriesCoHostFixture{f, bandID, bandToken, bandMemberToken}
}

func askSeriesCoHost(t *testing.T, db *database.DB, token, seriesID, target string, canEdit bool) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("POST", "/api/v1/event-series/"+seriesID+"/links", map[string]any{"target": target, "can_edit": canEdit}, token)
	return serveMux(t, db, "POST", "/api/v1/event-series/{id}/links", handler.CreateEventSeriesLink(db, linksCfg()), r)
}

func confirmSeriesCoHost(t *testing.T, db *database.DB, token, seriesID, nodeID string) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("POST", "/api/v1/event-series/"+seriesID+"/links/"+nodeID+"/confirm", nil, token)
	return serveMux(t, db, "POST", "/api/v1/event-series/{id}/links/{nodeId}/confirm", handler.ConfirmEventSeriesLink(db), r)
}

func removeSeriesCoHost(t *testing.T, db *database.DB, token, seriesID, nodeID string) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("DELETE", "/api/v1/event-series/"+seriesID+"/links/"+nodeID, nil, token)
	return serveMux(t, db, "DELETE", "/api/v1/event-series/{id}/links/{nodeId}", handler.RemoveEventSeriesLink(db), r)
}

// confirmedCoHost is rehearsalWithBand after the choir asked and the band
// said yes.
func confirmedCoHost(t *testing.T) seriesCoHostFixture {
	t.Helper()
	f := rehearsalWithBand(t)
	if w := askSeriesCoHost(t, f.db, f.token, f.series, "bad-hints", false); w.Code != http.StatusCreated {
		t.Fatalf("ask: %d — %s", w.Code, w.Body.String())
	}
	if w := confirmSeriesCoHost(t, f.db, f.bandToken, f.series, f.bandID); w.Code != http.StatusOK {
		t.Fatalf("confirm: %d — %s", w.Code, w.Body.String())
	}
	return f
}

// datesWorn counts the dates of a series on which a patch is a confirmed
// co-host.
func datesWorn(t *testing.T, db *database.DB, seriesID, nodeID string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM event_links l JOIN events e ON e.id = l.event_id
		 WHERE e.series_id = ? AND l.node_id = ? AND l.status = 'confirmed'`, seriesID, nodeID).Scan(&n); err != nil {
		t.Fatalf("count links: %v", err)
	}
	return n
}

func eventWears(t *testing.T, db *database.DB, eventID, nodeID string) bool {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM event_links WHERE event_id = ? AND node_id = ? AND status = 'confirmed'`, eventID, nodeID).Scan(&n); err != nil {
		t.Fatalf("count link: %v", err)
	}
	return n == 1
}

func TestOneYesPutsTheCoHostOnEveryDate(t *testing.T) {
	f := rehearsalWithBand(t)
	dates := len(seriesRows(t, f.db, f.series))

	w := askSeriesCoHost(t, f.db, f.token, f.series, "bad-hints", false)
	if w.Code != http.StatusCreated {
		t.Fatalf("ask: %d — %s", w.Code, w.Body.String())
	}
	var asked struct {
		Status     string `json:"status"`
		ViewerSide string `json:"viewer_side"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &asked); err != nil || asked.Status != "pending" || asked.ViewerSide != "owner" {
		t.Fatalf("asked = %+v (%v), want a pending link read from the owner's side", asked, err)
	}
	if got := datesWorn(t, f.db, f.series, f.bandID); got != 0 {
		t.Fatalf("a request nobody answered is on %d dates, want none", got)
	}
	// Asking twice is refused, not doubled.
	if w := askSeriesCoHost(t, f.db, f.token, f.series, "bad-hints", false); w.Code != http.StatusConflict {
		t.Errorf("asking again: %d, want 409", w.Code)
	}

	// The asking side cannot answer its own request.
	if w := confirmSeriesCoHost(t, f.db, f.token, f.series, f.bandID); w.Code != http.StatusNotFound {
		t.Errorf("the owner confirming its own request: %d, want 404", w.Code)
	}
	if w := confirmSeriesCoHost(t, f.db, f.bandToken, f.series, f.bandID); w.Code != http.StatusOK {
		t.Fatalf("confirm: %d — %s", w.Code, w.Body.String())
	}
	if got := datesWorn(t, f.db, f.series, f.bandID); got != dates {
		t.Fatalf("after one yes the band is on %d dates, want all %d", got, dates)
	}
	if w := confirmSeriesCoHost(t, f.db, f.bandToken, f.series, f.bandID); w.Code != http.StatusConflict {
		t.Errorf("confirming twice: %d, want 409", w.Code)
	}
}

func TestADateTheSeriesAddsLaterWearsItsCoHosts(t *testing.T) {
	f := confirmedCoHost(t)
	before := len(seriesRows(t, f.db, f.series))

	eventsource.MaterializeAllSeries(f.db, seriesTestNow.AddDate(0, 0, 7))
	rows := seriesRows(t, f.db, f.series)
	if len(rows) != before+1 {
		t.Fatalf("a week later the series holds %d rows, want %d", len(rows), before+1)
	}
	if !eventWears(t, f.db, rows[len(rows)-1].id, f.bandID) {
		t.Error("the date the hourly pass added has no co-host")
	}
}

func TestSteppingOffOneDateStaysOffIt(t *testing.T) {
	f := confirmedCoHost(t)
	rows := seriesRows(t, f.db, f.series)
	off := rows[2]

	r := authedRequest("DELETE", "/api/v1/events/"+off.id+"/links/"+f.bandID, nil, f.bandToken)
	if w := serveMux(t, f.db, "DELETE", "/api/v1/events/{id}/links/{nodeId}", handler.RemoveEventLink(f.db), r); w.Code != http.StatusOK {
		t.Fatalf("step off one date: %d — %s", w.Code, w.Body.String())
	}
	// The hourly pass, now and a week on, never revisits a row it made.
	eventsource.MaterializeAllSeries(f.db, seriesTestNow)
	eventsource.MaterializeAllSeries(f.db, seriesTestNow.AddDate(0, 0, 7))
	if eventWears(t, f.db, off.id, f.bandID) {
		t.Error("the hourly pass put the co-host back on a date they stepped off")
	}
	if got, want := datesWorn(t, f.db, f.series, f.bandID), len(rows); got != want {
		t.Errorf("the band is on %d dates, want %d: every date but the one, plus the new one", got, want)
	}
}

func TestEndingTheArrangementClearsUpcomingDatesOnly(t *testing.T) {
	f := confirmedCoHost(t)
	rows := seriesRows(t, f.db, f.series)

	// One date is edited on its own, which takes it out of the series. It
	// keeps the co-hosts it had.
	alone := rows[3]
	if w := editEvent(t, f.db, f.token, alone.id, map[string]any{"location": "The other hall"}); w.Code != http.StatusOK {
		t.Fatalf("edit one date: %d — %s", w.Code, w.Body.String())
	}
	// One date already happened.
	past := rows[0]
	if _, err := f.db.Exec(`UPDATE events SET starts_at = ? WHERE id = ?`, clock.Format(time.Now().Add(-48*time.Hour)), past.id); err != nil {
		t.Fatalf("age a date: %v", err)
	}

	// A plain member of the band speaks for nobody.
	if w := removeSeriesCoHost(t, f.db, f.bandMemberToken, f.series, f.bandID); w.Code != http.StatusNotFound {
		t.Fatalf("a member removing the co-host: %d, want 404", w.Code)
	}
	// Either side ends it; here the co-host steps off.
	if w := removeSeriesCoHost(t, f.db, f.bandToken, f.series, f.bandID); w.Code != http.StatusOK {
		t.Fatalf("step off every date: %d — %s", w.Code, w.Body.String())
	}
	if got := datesWorn(t, f.db, f.series, f.bandID); got != 1 {
		t.Errorf("the band is still on %d dates of the series, want only the one that happened", got)
	}
	if !eventWears(t, f.db, past.id, f.bandID) {
		t.Error("the date that already happened lost its co-host")
	}
	if !eventWears(t, f.db, alone.id, f.bandID) {
		t.Error("the date edited on its own lost its co-host")
	}
	// And the series stops handing it to new dates.
	eventsource.MaterializeAllSeries(f.db, seriesTestNow.AddDate(0, 0, 7))
	if got := datesWorn(t, f.db, f.series, f.bandID); got != 1 {
		t.Errorf("a new date wears a co-host who stepped off: %d", got)
	}
}

func TestCoHostsCarryOverWhenLaterDatesChange(t *testing.T) {
	f := confirmedCoHost(t)
	before := seriesRows(t, f.db, f.series)
	from := before[4]
	fromAt, _ := clock.Parse(from.startsAt)

	w := patchSeries(t, f.seriesFixture, f.token, map[string]interface{}{
		"from": from.key, "starts_at": clock.Format(fromAt.AddDate(0, 0, 1)), "ends_at": clock.Format(fromAt.AddDate(0, 0, 1).Add(2 * time.Hour)),
		"repeat": map[string]interface{}{"freq": "weekly"},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("move the later dates to Wednesday: %d — %s", w.Code, w.Body.String())
	}
	var made struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(w.Body).Decode(&made); err != nil || made.ID == "" || made.ID == f.series {
		t.Fatalf("the answer names series %q, want a new one", made.ID)
	}
	later := seriesRows(t, f.db, made.ID)
	if len(later) == 0 {
		t.Fatal("the new series holds no dates")
	}
	if got := datesWorn(t, f.db, made.ID, f.bandID); got != len(later) {
		t.Errorf("the band is on %d of the %d later dates, want all: the weekday moved, so every one is a new row", got, len(later))
	}
	if got := datesWorn(t, f.db, f.series, f.bandID); got != 4 {
		t.Errorf("the band is on %d of the earlier dates, want 4", got)
	}
	// The new series holds the arrangement itself, so the co-host can step
	// off it and the hourly pass keeps handing it on.
	if w := removeSeriesCoHost(t, f.db, f.bandToken, made.ID, f.bandID); w.Code != http.StatusOK {
		t.Fatalf("step off the new series: %d — %s", w.Code, w.Body.String())
	}
	if got := datesWorn(t, f.db, made.ID, f.bandID); got != 0 {
		t.Errorf("after stepping off, the band is on %d later dates", got)
	}
}

func TestSeriesEditRightsReachEveryDateAndNeverTheRule(t *testing.T) {
	f := confirmedCoHost(t)
	rows := seriesRows(t, f.db, f.series)

	patch := func(token string, canEdit bool) *httptest.ResponseRecorder {
		r := authedRequest("PATCH", "/api/v1/event-series/"+f.series+"/links/"+f.bandID, map[string]any{"can_edit": canEdit}, token)
		return serveMux(t, f.db, "PATCH", "/api/v1/event-series/{id}/links/{nodeId}", handler.SetEventSeriesLinkEditRights(f.db), r)
	}
	// The co-host does not grant itself the pen.
	if w := patch(f.bandToken, true); w.Code != http.StatusNotFound {
		t.Fatalf("the co-host granting itself edit rights: %d, want 404", w.Code)
	}
	if w := patch(f.token, true); w.Code != http.StatusOK {
		t.Fatalf("grant: %d — %s", w.Code, w.Body.String())
	}
	var n int
	if err := f.db.QueryRow(
		`SELECT COUNT(*) FROM event_links l JOIN events e ON e.id = l.event_id
		 WHERE e.series_id = ? AND l.node_id = ? AND l.can_edit = 1`, f.series, f.bandID).Scan(&n); err != nil || n != len(rows) {
		t.Fatalf("edit rights are on %d dates (%v), want %d", n, err, len(rows))
	}
	// The pen is over single dates. The rule stays the owner's.
	if w := patchSeries(t, f.seriesFixture, f.bandToken, map[string]interface{}{"title": "Band practice"}); w.Code != http.StatusNotFound {
		t.Errorf("a co-host with edit rights changing every date: %d, want 404", w.Code)
	}
	if w := editEvent(t, f.db, f.bandToken, rows[1].id, map[string]any{"location": "Upstairs"}); w.Code != http.StatusOK {
		t.Errorf("a co-host with edit rights editing one date: %d — %s", w.Code, w.Body.String())
	}
}

func TestOnlyTheTwoSidesReachASeriesCoHosts(t *testing.T) {
	f := rehearsalWithBand(t)
	_, stranger := createTestUser(t, f.db, "series-stranger", "member")
	_, instanceAdmin := createTestUser(t, f.db, "series-instance-admin", "admin")

	list := func(token string) *httptest.ResponseRecorder {
		r := authedRequest("GET", "/api/v1/event-series/"+f.series+"/links", nil, token)
		return serveMux(t, f.db, "GET", "/api/v1/event-series/{id}/links", handler.ListEventSeriesLinks(f.db), r)
	}
	listed := func(token string) int {
		w := list(token)
		var got struct {
			Links []json.RawMessage `json:"links"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != http.StatusOK || err != nil {
			t.Fatalf("listing: %d %s", w.Code, w.Body.String())
		}
		return len(got.Links)
	}
	// Both patches have admins of their own, so an instance admin holding
	// no role in either speaks for neither (docs/adr/115).
	for name, token := range map[string]string{"a stranger": stranger, "an instance admin with no role": instanceAdmin, "a member of the band": f.bandMemberToken} {
		if w := askSeriesCoHost(t, f.db, token, f.series, "bad-hints", false); w.Code != http.StatusNotFound {
			t.Errorf("%s asking: %d, want 404", name, w.Code)
		}
		if n := listed(token); n != 0 {
			t.Errorf("%s listing reads %d rows, want none", name, n)
		}
	}
	// The band's admin reads nothing until the band is asked.
	if n := listed(f.bandToken); n != 0 {
		t.Errorf("the band's admin listing before being asked reads %d rows, want none", n)
	}
	if w := askSeriesCoHost(t, f.db, f.token, f.series, "bad-hints", false); w.Code != http.StatusCreated {
		t.Fatalf("ask: %d — %s", w.Code, w.Body.String())
	}
	for name, token := range map[string]string{"a stranger": stranger, "an instance admin with no role": instanceAdmin} {
		if n := listed(token); n != 0 {
			t.Errorf("%s reads %d rows of a pending request, want none", name, n)
		}
		if w := confirmSeriesCoHost(t, f.db, token, f.series, f.bandID); w.Code != http.StatusNotFound {
			t.Errorf("%s confirming: %d, want 404", name, w.Code)
		}
		if w := removeSeriesCoHost(t, f.db, token, f.series, f.bandID); w.Code != http.StatusNotFound {
			t.Errorf("%s removing: %d, want 404", name, w.Code)
		}
	}
	w := list(f.bandToken)
	var got struct {
		Links []struct {
			NodeID     string `json:"node_id"`
			ViewerSide string `json:"viewer_side"`
		} `json:"links"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != http.StatusOK || err != nil || len(got.Links) != 1 || got.Links[0].ViewerSide != "linked" {
		t.Fatalf("the band's admin listing: %d %s, want its own row from the linked side", w.Code, w.Body.String())
	}
}

func TestOnlyAPublicSeriesTakesCoHosts(t *testing.T) {
	f := rehearsalWithBand(t)
	if w := patchSeries(t, f.seriesFixture, f.token, map[string]interface{}{"visibility": "members"}); w.Code != http.StatusOK {
		t.Fatalf("make the series members-only: %d — %s", w.Code, w.Body.String())
	}
	if w := askSeriesCoHost(t, f.db, f.token, f.series, "bad-hints", false); w.Code != http.StatusConflict {
		t.Errorf("a co-host on a members-only series: %d, want 409", w.Code)
	}
}

// One person who runs both patches needs nobody else's yes.
func TestAnAdminOfBothSidesConfirmsByAsking(t *testing.T) {
	f := rehearsalWithBand(t)
	createTestMembership(t, f.db, f.ownerID, f.bandID, "admin", "active")
	if w := askSeriesCoHost(t, f.db, f.token, f.series, "bad-hints", false); w.Code != http.StatusCreated {
		t.Fatalf("ask: %d — %s", w.Code, w.Body.String())
	}
	if got, want := datesWorn(t, f.db, f.series, f.bandID), len(seriesRows(t, f.db, f.series)); got != want {
		t.Errorf("the band is on %d dates, want %d", got, want)
	}
}
