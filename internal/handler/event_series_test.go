package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/eventsource"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// Repeating events
// (docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md).
//
// The claim under test throughout is docs/adr/049's: what the form says
// is on the calendar is on the calendar. "Repeats weekly" used to be a
// word on one row. Here it is thirteen rows, and every test counts rows.

// seriesTestNow is "now" for every horizon these tests measure: the saves'
// (through handler.SetMaterializeNowForTest, below) and the hourly passes
// the tests run themselves.
//
// It is the real clock, stepped back off the hours where the answer depends
// on the minute. The horizon is 90 days, which is twelve weeks and six days,
// so on a Wednesday it ends on a Tuesday, the day the rehearsal is held. A
// run then counted thirteen dates or fourteen depending on whether it was
// before or after 7pm, and a test that moves the rehearsal to 8pm lost a
// date between 7 and 8. Three tests failed on main that way on the evening
// of 9 December 2026. Stepping back half a day at a time until the horizon
// ends on neither a Tuesday nor the small hours of a Wednesday (a rehearsal
// at 7pm Pacific is 10pm in New York, and a clock change moves the edge an
// hour) leaves every count the same at any hour of any day. The step is at
// most a day and a half, and every series here starts at least two days out,
// so nothing the tests make is ever in the past.
var seriesTestNow = horizonSafeNow(time.Now())

func horizonSafeNow(now time.Time) time.Time {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		panic(err)
	}
	for {
		edge := now.Add(eventsource.Horizon).In(ny)
		if edge.Weekday() == time.Tuesday || (edge.Weekday() == time.Wednesday && edge.Hour() < 6) {
			now = now.Add(-12 * time.Hour)
			continue
		}
		return now
	}
}

// For the whole test binary, not per test: any test that saves a repeating
// event counts its dates against the same horizon.
func init() {
	handler.SetMaterializeNowForTest(func() time.Time { return seriesTestNow })
}

// Every hour of a fortnight, which is every weekday at every hour twice
// and, in the right months, both clock changes.
func TestTheSeriesTestsMeasureFromASafeHour(t *testing.T) {
	ny, _ := time.LoadLocation("America/New_York")
	for _, from := range []time.Time{
		time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 1, 0, 30, 0, 0, time.UTC), // the horizon crosses the March change
		time.Date(2027, 7, 25, 0, 0, 0, 0, time.UTC),  // and the November one
	} {
		for h := 0; h < 14*24; h++ {
			real := from.Add(time.Duration(h) * time.Hour)
			safe := horizonSafeNow(real)
			if back := real.Sub(safe); back < 0 || back > 36*time.Hour {
				t.Fatalf("%s stepped back %s", real, back)
			}
			// The hourly passes the tests run are this many days later.
			for _, days := range []int{0, 7, 14, 21} {
				edge := safe.AddDate(0, 0, days).Add(eventsource.Horizon).In(ny)
				// A rehearsal is held between Tuesday 19:00 and, moved an
				// hour and read in Pacific, Tuesday 23:00 New York time.
				// Leave two hours clear on either side.
				tue := edge.Weekday() == time.Tuesday && edge.Hour() >= 17
				wed := edge.Weekday() == time.Wednesday && edge.Hour() < 1
				if tue || wed {
					t.Fatalf("measured from %s (really %s), a pass %d days on ends its horizon at %s, on top of the rehearsal", safe, real, days, edge)
				}
			}
		}
	}
}

// nextWeekday is the next given weekday at 19:00 in the zone, at least
// two days out, so every test runs against a rule whose dates are all
// still to come.
func nextWeekday(t *testing.T, zone string, day time.Weekday) time.Time {
	t.Helper()
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatalf("load zone: %v", err)
	}
	now := time.Now().In(loc)
	d := time.Date(now.Year(), now.Month(), now.Day(), 19, 0, 0, 0, loc).AddDate(0, 0, 2)
	for d.Weekday() != day {
		d = d.AddDate(0, 0, 1)
	}
	return d
}

type seriesFixture struct {
	db      *database.DB
	ownerID string
	nodeID  string
	token   string // the patch admin's
	start   time.Time
	firstID string
	series  string
}

// rehearsalSeries is a choir in Lancaster whose admin has just said the
// rehearsal repeats every Tuesday at 7pm for two hours.
func rehearsalSeries(t *testing.T) seriesFixture {
	t.Helper()
	db := setupTestDB(t)
	owner, token := createTestUser(t, db, "series-owner", "member")
	nodeID := createTestNode(t, db, owner.ID, "Choir", "series-choir", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")
	if _, err := db.Exec(`UPDATE nodes SET timezone = 'America/New_York' WHERE id = ?`, nodeID); err != nil {
		t.Fatalf("set zone: %v", err)
	}
	start := nextWeekday(t, "America/New_York", time.Tuesday)
	ends := clock.Format(start.Add(2 * time.Hour))
	w := postSeriesEvent(t, db, token, map[string]interface{}{
		"node_id": nodeID, "title": "Rehearsal", "starts_at": clock.Format(start), "ends_at": ends,
		"repeat": map[string]interface{}{"freq": "weekly"},
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("create series: got %d — %s", w.Code, w.Body.String())
	}
	var first struct {
		ID       string `json:"id"`
		SeriesID string `json:"series_id"`
		StartsAt string `json:"starts_at"`
	}
	if err := json.NewDecoder(w.Body).Decode(&first); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if first.SeriesID == "" || first.StartsAt != clock.Format(start) {
		t.Fatalf("first date = %+v, want a series_id and the start that was asked for", first)
	}
	return seriesFixture{db: db, ownerID: owner.ID, nodeID: nodeID, token: token, start: start, firstID: first.ID, series: first.SeriesID}
}

func postSeriesEvent(t *testing.T, db *database.DB, token string, body map[string]interface{}) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("POST", "/api/v1/events", body, token)
	return serveMux(t, db, "POST", "/api/v1/events", handler.CreateEvent(db, testConfig()), r)
}

func patchSeries(t *testing.T, f seriesFixture, token string, body map[string]interface{}) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("PATCH", "/api/v1/event-series/"+f.series, body, token)
	return serveMux(t, f.db, "PATCH", "/api/v1/event-series/{id}", handler.UpdateEventSeries(f.db), r)
}

type seriesRow struct{ id, key, title, startsAt string }

func seriesRows(t *testing.T, db *database.DB, seriesID string) []seriesRow {
	t.Helper()
	rows, err := db.Query(`SELECT id, series_occurrence, title, starts_at FROM events WHERE series_id = ? ORDER BY starts_at`, seriesID)
	if err != nil {
		t.Fatalf("list occurrences: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []seriesRow
	for rows.Next() {
		var r seriesRow
		if err := rows.Scan(&r.id, &r.key, &r.title, &r.startsAt); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, r)
	}
	return out
}

func TestARepeatingEventIsEveryDateOnTheCalendar(t *testing.T) {
	f := rehearsalSeries(t)
	rows := seriesRows(t, f.db, f.series)
	// Ninety days of Tuesdays is thirteen, and the first is at least two
	// days out, so at least twelve fit whatever day this runs on.
	if len(rows) < 12 || len(rows) > 13 {
		t.Fatalf("got %d occurrences, want 12 or 13", len(rows))
	}
	ny, _ := time.LoadLocation("America/New_York")
	for _, r := range rows {
		at, err := clock.Parse(r.startsAt)
		if err != nil {
			t.Fatalf("starts_at %q: %v", r.startsAt, err)
		}
		local := at.In(ny)
		if local.Weekday() != time.Tuesday || local.Hour() != 19 {
			t.Errorf("%s is %s %02d:00 in Lancaster, want Tuesday 19:00", r.key, local.Weekday(), local.Hour())
		}
		if r.key != local.Format("2006-01-02") {
			t.Errorf("key %s does not name its own local date %s", r.key, local.Format("2006-01-02"))
		}
	}

	// Each one ends two hours after it starts, and reads as an event.
	var ends string
	if err := f.db.QueryRow(`SELECT ends_at FROM events WHERE id = ?`, rows[3].id).Scan(&ends); err != nil {
		t.Fatalf("read: %v", err)
	}
	start, _ := clock.Parse(rows[3].startsAt)
	if end, _ := clock.Parse(ends); end.Sub(start) != 2*time.Hour {
		t.Errorf("fourth date lasts %s, want 2h", end.Sub(start))
	}

	// The public list counts them all: nothing downstream learned a new
	// concept, which is the whole design.
	r := httptest.NewRequest("GET", "/api/v1/events?node_slug=series-choir&limit=100", nil)
	w := servePublicMux(t, "GET", "/api/v1/events", handler.ListEvents(f.db), r)
	var listed struct {
		Items []map[string]interface{} `json:"items"`
	}
	if err := json.NewDecoder(w.Body).Decode(&listed); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(listed.Items) != len(rows) {
		t.Errorf("the events list shows %d, the series holds %d", len(listed.Items), len(rows))
	}

	// And the event page can say how it repeats.
	r = httptest.NewRequest("GET", "/api/v1/events/"+f.firstID, nil)
	w = servePublicMux(t, "GET", "/api/v1/events/{id}", handler.GetEvent(f.db), r)
	var detail struct {
		SeriesID string            `json:"series_id"`
		Repeat   *eventsource.Rule `json:"repeat"`
	}
	if err := json.NewDecoder(w.Body).Decode(&detail); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if detail.SeriesID != f.series || detail.Repeat == nil || detail.Repeat.Freq != "weekly" ||
		len(detail.Repeat.Weekdays) != 1 || detail.Repeat.Weekdays[0] != "tu" {
		t.Errorf("event page payload = %+v / %+v, want the weekly-on-tu rule", detail.SeriesID, detail.Repeat)
	}
}

// The hourly pass adds what has come inside the horizon and nothing
// else. Run a week later, that is one more Tuesday.
func TestTheHourlyPassAddsOnlyTheDatesThatCameIntoView(t *testing.T) {
	f := rehearsalSeries(t)
	before := len(seriesRows(t, f.db, f.series))

	eventsource.MaterializeAllSeries(f.db, seriesTestNow)
	if got := len(seriesRows(t, f.db, f.series)); got != before {
		t.Fatalf("a second pass at the same moment changed %d rows into %d", before, got)
	}
	eventsource.MaterializeAllSeries(f.db, seriesTestNow.AddDate(0, 0, 7))
	if got := len(seriesRows(t, f.db, f.series)); got != before+1 {
		t.Errorf("a week later the series holds %d rows, want %d", got, before+1)
	}
}

func TestOnlyThePatchsOwnPeopleMakeAnEventRepeat(t *testing.T) {
	f := rehearsalSeries(t)
	start := clock.Format(f.start)
	repeat := map[string]interface{}{"freq": "weekly"}

	// A stranger may suggest an event; a suggestion is one date.
	_, stranger := createTestUser(t, f.db, "series-stranger", "member")
	// A follower stands exactly where a stranger does (docs/adr/026).
	follower, followerToken := createTestUser(t, f.db, "series-follower", "member")
	createTestMembership(t, f.db, follower.ID, f.nodeID, "follower", "active")
	// An instance admin posts single events anywhere today, but holds no
	// role here, and this patch has an admin of its own (docs/adr/115).
	_, instanceAdmin := createTestUser(t, f.db, "series-instance-admin", "admin")

	for who, token := range map[string]string{"stranger": stranger, "follower": followerToken, "instance admin": instanceAdmin} {
		w := postSeriesEvent(t, f.db, token, map[string]interface{}{
			"node_id": f.nodeID, "title": "Not theirs to schedule", "starts_at": start, "repeat": repeat,
		})
		if w.Code != http.StatusForbidden {
			t.Errorf("%s made an event repeat: %d — %s", who, w.Code, w.Body.String())
		}
		// And none of them can read, change or end the one that exists.
		r := authedRequest("GET", "/api/v1/event-series/"+f.series, nil, token)
		if w := serveMux(t, f.db, "GET", "/api/v1/event-series/{id}", handler.GetEventSeries(f.db), r); w.Code != http.StatusNotFound {
			t.Errorf("%s read the rule: %d", who, w.Code)
		}
		if w := patchSeries(t, f, token, map[string]interface{}{"title": "Mine now"}); w.Code != http.StatusNotFound {
			t.Errorf("%s changed the rule: %d", who, w.Code)
		}
		r = authedRequest("DELETE", "/api/v1/event-series/"+f.series, nil, token)
		if w := serveMux(t, f.db, "DELETE", "/api/v1/event-series/{id}", handler.EndEventSeries(f.db), r); w.Code != http.StatusNotFound {
			t.Errorf("%s ended the series: %d", who, w.Code)
		}
	}
	var n int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM event_series`).Scan(&n); err != nil {
		t.Fatalf("read: %v", err)
	}
	if n != 1 {
		t.Errorf("there are %d series, want the one the admin made", n)
	}

	// A member makes one, and it is theirs to change; another member's is not.
	member, memberToken := createTestUser(t, f.db, "series-member", "member")
	createTestMembership(t, f.db, member.ID, f.nodeID, "member", "active")
	w := postSeriesEvent(t, f.db, memberToken, map[string]interface{}{
		"node_id": f.nodeID, "title": "Sectional", "starts_at": start, "repeat": repeat,
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("a member's repeating event: %d — %s", w.Code, w.Body.String())
	}
	if w := patchSeries(t, f, memberToken, map[string]interface{}{"title": "Mine now"}); w.Code != http.StatusNotFound {
		t.Errorf("a member changed a series they did not make: %d", w.Code)
	}
}

func TestARuleThatPutsNothingOnTheCalendarIsRefused(t *testing.T) {
	f := rehearsalSeries(t)
	past := time.Now().AddDate(-1, 0, 0)
	for name, body := range map[string]map[string]interface{}{
		"ended a year ago":           {"starts_at": clock.Format(past), "repeat": map[string]interface{}{"freq": "weekly", "until": past.AddDate(0, 1, 0).Format("2006-01-02")}},
		"a day it does not start on": {"starts_at": clock.Format(f.start), "repeat": map[string]interface{}{"freq": "weekly", "weekdays": []string{"th"}}},
		"ends before it starts":      {"starts_at": clock.Format(f.start), "ends_at": clock.Format(f.start.Add(-time.Hour)), "repeat": map[string]interface{}{"freq": "weekly"}},
		"no start anyone can read":   {"starts_at": "next Tuesday", "repeat": map[string]interface{}{"freq": "weekly"}},
	} {
		body["node_id"], body["title"] = f.nodeID, "Never"
		if w := postSeriesEvent(t, f.db, f.token, body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d — %s", name, w.Code, w.Body.String())
		}
	}
	var series, events int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM event_series`).Scan(&series); err != nil {
		t.Fatalf("read: %v", err)
	}
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM events WHERE title = 'Never'`).Scan(&events); err != nil {
		t.Fatalf("read: %v", err)
	}
	if series != 1 || events != 0 {
		t.Errorf("a refused rule left %d series and %d events behind", series, events)
	}
}

// Editing one date is how the week the rehearsal moves is told apart
// from the rule. That date leaves the series, so the rule neither puts a
// second copy beside it nor overwrites it later.
func TestEditingOneDateTakesItOutOfTheSeries(t *testing.T) {
	f := rehearsalSeries(t)
	rows := seriesRows(t, f.db, f.series)
	moved := rows[2]

	r := authedRequest("PATCH", "/api/v1/events/"+moved.id, map[string]interface{}{"title": "Rehearsal (church hall)"}, f.token)
	if w := serveMux(t, f.db, "PATCH", "/api/v1/events/{id}", handler.UpdateEvent(f.db), r); w.Code != http.StatusOK {
		t.Fatalf("edit one date: %d — %s", w.Code, w.Body.String())
	}
	var seriesID *string
	if err := f.db.QueryRow(`SELECT series_id FROM events WHERE id = ?`, moved.id).Scan(&seriesID); err != nil {
		t.Fatalf("read: %v", err)
	}
	if seriesID != nil {
		t.Fatalf("the edited date still follows the series")
	}

	// The series changes its name. Every date still following it takes
	// the new one; the hand-edited date keeps what its editor wrote.
	if w := patchSeries(t, f, f.token, map[string]interface{}{"title": "Tuesday rehearsal"}); w.Code != http.StatusOK {
		t.Fatalf("rename series: %d — %s", w.Code, w.Body.String())
	}
	after := seriesRows(t, f.db, f.series)
	if len(after) != len(rows)-1 {
		t.Errorf("the series holds %d dates, want %d: the edited date's slot must stay empty", len(after), len(rows)-1)
	}
	for _, r := range after {
		if r.title != "Tuesday rehearsal" {
			t.Errorf("%s is still called %q", r.key, r.title)
		}
		if r.key == moved.key {
			t.Errorf("the series put a second %s beside the edited one", moved.key)
		}
	}
	var title string
	if err := f.db.QueryRow(`SELECT title FROM events WHERE id = ?`, moved.id).Scan(&title); err != nil {
		t.Fatalf("read: %v", err)
	}
	if title != "Rehearsal (church hall)" {
		t.Errorf("the hand-edited date was renamed to %q", title)
	}
}

func TestDeletingOneDateDoesNotLetTheRulePutItBack(t *testing.T) {
	f := rehearsalSeries(t)
	rows := seriesRows(t, f.db, f.series)
	gone := rows[1]

	r := authedRequest("DELETE", "/api/v1/events/"+gone.id, nil, f.token)
	if w := serveMux(t, f.db, "DELETE", "/api/v1/events/{id}", handler.DeleteEvent(f.db), r); w.Code != http.StatusOK {
		t.Fatalf("delete one date: %d — %s", w.Code, w.Body.String())
	}
	eventsource.MaterializeAllSeries(f.db, seriesTestNow)
	for _, r := range seriesRows(t, f.db, f.series) {
		if r.key == gone.key {
			t.Fatalf("the hourly pass put %s back", gone.key)
		}
	}
}

// Moving a series from 7pm to 8pm rewrites its dates in place. Their
// addresses and their calendar UIDs are the event ids, so a delete and
// re-create would break every link and duplicate every subscribed entry.
func TestChangingTheTimeKeepsEveryDatesAddress(t *testing.T) {
	f := rehearsalSeries(t)
	before := seriesRows(t, f.db, f.series)

	later := f.start.Add(time.Hour)
	w := patchSeries(t, f, f.token, map[string]interface{}{"starts_at": clock.Format(later)})
	if w.Code != http.StatusOK {
		t.Fatalf("move to 8pm: %d — %s", w.Code, w.Body.String())
	}
	after := seriesRows(t, f.db, f.series)
	if len(after) != len(before) {
		t.Fatalf("%d dates became %d", len(before), len(after))
	}
	ny, _ := time.LoadLocation("America/New_York")
	for i, r := range after {
		if r.id != before[i].id {
			t.Errorf("%s got a new id", r.key)
		}
		at, _ := clock.Parse(r.startsAt)
		if at.In(ny).Hour() != 20 {
			t.Errorf("%s is at %02d:00, want 20:00", r.key, at.In(ny).Hour())
		}
	}
	// The two-hour length was not sent, so it was not changed.
	var ends string
	if err := f.db.QueryRow(`SELECT ends_at FROM events WHERE id = ?`, after[0].id).Scan(&ends); err != nil {
		t.Fatalf("read: %v", err)
	}
	start, _ := clock.Parse(after[0].startsAt)
	if end, _ := clock.Parse(ends); end.Sub(start) != 2*time.Hour {
		t.Errorf("the dates now last %s, want the 2h they had", end.Sub(start))
	}
}

func TestChangingTheRuleRemovesTheDatesItNoLongerMeans(t *testing.T) {
	f := rehearsalSeries(t)
	before := seriesRows(t, f.db, f.series)

	w := patchSeries(t, f, f.token, map[string]interface{}{
		"repeat": map[string]interface{}{"freq": "weekly", "interval": 2},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("every other week: %d — %s", w.Code, w.Body.String())
	}
	after := seriesRows(t, f.db, f.series)
	if want := (len(before) + 1) / 2; len(after) != want {
		t.Fatalf("every other week holds %d dates, want %d of the %d", len(after), want, len(before))
	}
	for i, r := range after {
		if r.id != before[i*2].id {
			t.Errorf("%s is not the row that was already there", r.key)
		}
	}

	// A rule its own first date does not fit is refused and changes nothing.
	w = patchSeries(t, f, f.token, map[string]interface{}{
		"repeat": map[string]interface{}{"freq": "weekly", "weekdays": []string{"fr"}},
	})
	if w.Code != http.StatusBadRequest {
		t.Errorf("Fridays, starting on a Tuesday: got %d", w.Code)
	}
	if got := seriesRows(t, f.db, f.series); len(got) != len(after) {
		t.Errorf("a refused rule changed %d dates into %d", len(after), len(got))
	}
}

// Ending a series takes the dates that have not happened off the
// calendar and leaves the ones that have, as ordinary events: they
// happened.
func TestEndingASeriesKeepsWhatAlreadyHappened(t *testing.T) {
	f := rehearsalSeries(t)
	upcoming := len(seriesRows(t, f.db, f.series))
	lastWeek := f.start.AddDate(0, 0, -14)
	held := insertZonedEvent(t, f.db, f.nodeID, f.ownerID, "Rehearsal", clock.Format(lastWeek), "", "")
	if _, err := f.db.Exec(`UPDATE events SET series_id = ?, series_occurrence = ? WHERE id = ?`,
		f.series, lastWeek.Format("2006-01-02"), held); err != nil {
		t.Fatalf("seed a held rehearsal: %v", err)
	}

	r := authedRequest("DELETE", "/api/v1/event-series/"+f.series, nil, f.token)
	w := serveMux(t, f.db, "DELETE", "/api/v1/event-series/{id}", handler.EndEventSeries(f.db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("end series: %d — %s", w.Code, w.Body.String())
	}
	var resp struct {
		Removed int `json:"removed"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Removed != upcoming {
		t.Errorf("removed %d, want the %d upcoming dates", resp.Removed, upcoming)
	}
	var left, series int
	var seriesID *string
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM events WHERE node_id = ?`, f.nodeID).Scan(&left); err != nil {
		t.Fatalf("read: %v", err)
	}
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM event_series`).Scan(&series); err != nil {
		t.Fatalf("read: %v", err)
	}
	if err := f.db.QueryRow(`SELECT series_id FROM events WHERE id = ?`, held).Scan(&seriesID); err != nil {
		t.Fatalf("read: %v", err)
	}
	if left != 1 || series != 0 || seriesID != nil {
		t.Errorf("after ending: %d events, %d series, held date's series %v; want 1, 0, none", left, series, seriesID)
	}
	// Nothing is left for the hourly pass to revive.
	eventsource.MaterializeAllSeries(f.db, seriesTestNow)
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM events WHERE node_id = ?`, f.nodeID).Scan(&left); err != nil {
		t.Fatalf("read: %v", err)
	}
	if left != 1 {
		t.Errorf("the hourly pass revived an ended series: %d events", left)
	}
}

// A patch that moves and keeps its clock takes its rule along. Without
// that, this month's rehearsals would be re-anchored and next month's,
// not yet materialized, would be produced on the old clock.
func TestKeepClockMovesTheSeriesWithItsDates(t *testing.T) {
	f := rehearsalSeries(t)
	w := patchNodeZone(t, f.db, "series-choir", f.token, map[string]interface{}{
		"timezone": "America/Los_Angeles", "timezone_events": "keep_clock",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("keep_clock: got %d — %s", w.Code, w.Body.String())
	}
	// A pass far enough on to bring in dates that did not exist at the move.
	eventsource.MaterializeAllSeries(f.db, seriesTestNow.AddDate(0, 0, 21))
	la, _ := time.LoadLocation("America/Los_Angeles")
	rows := seriesRows(t, f.db, f.series)
	if len(rows) < 15 {
		t.Fatalf("only %d dates after three more weeks", len(rows))
	}
	for _, r := range rows {
		at, _ := clock.Parse(r.startsAt)
		if local := at.In(la); local.Hour() != 19 || local.Weekday() != time.Tuesday {
			t.Errorf("%s is %s %02d:00 Pacific, want Tuesday 19:00", r.key, local.Weekday(), local.Hour())
		}
	}
	s, err := eventsource.LoadSeries(f.db, f.series, settings.EffectiveTimezone(f.db))
	if err != nil {
		t.Fatalf("load series: %v", err)
	}
	if first, _ := clock.Parse(s.StartsAt); first.In(la).Hour() != 19 {
		t.Errorf("the rule's own start reads %02d:00 Pacific, want 19:00", first.In(la).Hour())
	}
}

// The retired label is still refused, and now says what replaced it.
func TestTheRetiredRecurrenceWordPointsAtRepeat(t *testing.T) {
	f := rehearsalSeries(t)
	w := postSeriesEvent(t, f.db, f.token, map[string]interface{}{
		"node_id": f.nodeID, "title": "Rehearsal", "starts_at": clock.Format(f.start), "recurrence": "weekly",
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("recurrence=weekly: got %d", w.Code)
	}
	var resp struct {
		Error string `json:"error"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !strings.Contains(resp.Error, "repeat") {
		t.Errorf("the refusal does not name repeat: %s", resp.Error)
	}
}

// Two passes over the same calendar add nothing the second time. The
// hourly pass and a save can land together, and a rule holds one event a
// date however many times it is asked.
func TestASecondPassAddsNothing(t *testing.T) {
	f := rehearsalSeries(t)
	before := len(seriesRows(t, f.db, f.series))
	now := seriesTestNow
	eventsource.MaterializeAllSeries(f.db, now)
	eventsource.MaterializeAllSeries(f.db, now)
	if after := len(seriesRows(t, f.db, f.series)); after != before {
		t.Errorf("a repeated pass changed %d dates into %d", before, after)
	}
	// And the index refuses a second event for a date outright, whoever asks.
	rows := seriesRows(t, f.db, f.series)
	_, err := f.db.Exec(
		`INSERT INTO events (id, node_id, created_by, title, starts_at, status, ap_id, series_id, series_occurrence)
		 SELECT 'dup-1', node_id, created_by, title, starts_at, status, 'dup-1', series_id, series_occurrence
		 FROM events WHERE id = ?`, rows[0].id)
	if err == nil {
		t.Error("a second event was accepted for a date the series already holds")
	}
}

// A date still following its series has no time of its own, so when it
// is found sitting somewhere the rule does not put it (the zone's own
// rules changed under it), the hourly pass moves it back. A date that
// left the series keeps whatever time it was given.
func TestTheHourlyPassPutsADriftedDateBackOnTheRulesClock(t *testing.T) {
	f := rehearsalSeries(t)
	rows := seriesRows(t, f.db, f.series)
	drifted, right := rows[2], rows[2].startsAt
	at, _ := clock.Parse(right)
	if _, err := f.db.Exec(`UPDATE events SET starts_at = ? WHERE id = ?`, clock.Format(at.Add(time.Hour)), drifted.id); err != nil {
		t.Fatalf("drift: %v", err)
	}
	eventsource.MaterializeAllSeries(f.db, seriesTestNow)
	var got string
	if err := f.db.QueryRow(`SELECT starts_at FROM events WHERE id = ?`, drifted.id).Scan(&got); err != nil {
		t.Fatalf("read back: %v", err)
	}
	if got != right {
		t.Errorf("the drifted date reads %s, want %s", got, right)
	}
}

// "This and every later date": the dates before keep what they said, the
// ones from that day on take the change, and nobody's link breaks.
func TestChangingThisAndLaterDatesLeavesTheEarlierOnesAlone(t *testing.T) {
	f := rehearsalSeries(t)
	before := seriesRows(t, f.db, f.series)
	from := before[4]
	fromAt, _ := clock.Parse(from.startsAt)

	// A date removed on each side of the line stays removed.
	for _, r := range []seriesRow{before[1], before[6]} {
		req := authedRequest("DELETE", "/api/v1/events/"+r.id, nil, f.token)
		if w := serveMux(t, f.db, "DELETE", "/api/v1/events/{id}", handler.DeleteEvent(f.db), req); w.Code != http.StatusOK {
			t.Fatalf("delete one date: got %d — %s", w.Code, w.Body.String())
		}
	}

	w := patchSeries(t, f, f.token, map[string]interface{}{
		"from": from.key, "location": "The new hall",
		"starts_at": clock.Format(fromAt.Add(time.Hour)), "ends_at": clock.Format(fromAt.Add(3 * time.Hour)),
	})
	if w.Code != http.StatusOK {
		t.Fatalf("change this and later: got %d — %s", w.Code, w.Body.String())
	}
	var made struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(w.Body).Decode(&made); err != nil || made.ID == "" || made.ID == f.series {
		t.Fatalf("the answer names series %q, want a new one", made.ID)
	}

	earlier, later := seriesRows(t, f.db, f.series), seriesRows(t, f.db, made.ID)
	if len(earlier) != 3 {
		t.Errorf("the old rule keeps %d dates, want the 3 before the line that were not removed", len(earlier))
	}
	for _, r := range earlier {
		if r.key >= from.key {
			t.Errorf("%s is still on the old rule", r.key)
		}
		var location string
		if err := f.db.QueryRow(`SELECT location FROM events WHERE id = ?`, r.id).Scan(&location); err != nil || location != "" {
			t.Errorf("%s reads %q, want it left alone (%v)", r.key, location, err)
		}
	}
	if len(later) == 0 || later[0].id != from.id {
		t.Fatalf("the first later date is not the event it was: %+v", later)
	}
	ids := map[string]string{}
	for _, r := range before {
		ids[r.key] = r.id
	}
	for _, r := range later {
		if r.key == before[6].key {
			t.Errorf("%s was removed and came back", r.key)
		}
		if was, ok := ids[r.key]; ok && was != r.id {
			t.Errorf("%s changed address", r.key)
		}
		at, _ := clock.Parse(r.startsAt)
		if at.In(f.start.Location()).Hour() != 20 {
			t.Errorf("%s is at %02d:00, want 20:00", r.key, at.In(f.start.Location()).Hour())
		}
	}

	// The old rule has a last date now, so no later pass brings its
	// dates back beside the new ones.
	eventsource.MaterializeAllSeries(f.db, seriesTestNow.AddDate(0, 0, 14))
	if again := seriesRows(t, f.db, f.series); len(again) != len(earlier) {
		t.Errorf("a later pass grew the old rule from %d dates to %d", len(earlier), len(again))
	}
	var onTheDay int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM events WHERE node_id = ? AND substr(starts_at, 1, 10) = substr(?, 1, 10)`,
		f.nodeID, later[1].startsAt).Scan(&onTheDay); err != nil || onTheDay != 1 {
		t.Errorf("%d events on one later date, want 1 (%v)", onTheDay, err)
	}
}

// A patch that changes zone and keeps its instants still has one
// rehearsal a week, at the instants it had. Read from Tokyo, 7pm Tuesday
// in New York is Wednesday morning, so a rule that simply inherited the
// new zone would stop describing its own dates and the next pass would
// add a second set. The rule keeps the zone it was written in instead.
func TestKeepInstantDoesNotDoubleTheCalendar(t *testing.T) {
	f := rehearsalSeries(t)
	before := seriesRows(t, f.db, f.series)

	w := patchNodeZone(t, f.db, "series-choir", f.token, map[string]interface{}{
		"timezone": "Asia/Tokyo", "timezone_events": "keep_instant",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("keep_instant: got %d — %s", w.Code, w.Body.String())
	}
	// Far enough on to bring in dates that did not exist at the move.
	eventsource.MaterializeAllSeries(f.db, seriesTestNow.AddDate(0, 0, 21))

	after := seriesRows(t, f.db, f.series)
	if len(after) != len(before)+3 {
		t.Fatalf("%d dates after the move and three more weeks, want %d", len(after), len(before)+3)
	}
	ny, _ := time.LoadLocation("America/New_York")
	was := map[string]string{}
	for _, r := range before {
		was[r.id] = r.startsAt
	}
	for _, r := range after {
		if old, ok := was[r.id]; ok && old != r.startsAt {
			t.Errorf("%s moved from %s to %s", r.key, old, r.startsAt)
		}
		at, _ := clock.Parse(r.startsAt)
		if local := at.In(ny); local.Hour() != 19 || local.Weekday() != time.Tuesday {
			t.Errorf("%s is %s %02d:00 in New York, want Tuesday 19:00", r.key, local.Weekday(), local.Hour())
		}
		var zone string
		if err := f.db.QueryRow(`SELECT COALESCE(timezone,'') FROM events WHERE id = ?`, r.id).Scan(&zone); err != nil || zone != "America/New_York" {
			t.Errorf("%s says it is on %q, want the clock its rule was written on (%v)", r.key, zone, err)
		}
	}
}
