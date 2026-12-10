package handler_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// An event may say it is a paid one
// (docs/adr/2026-12-09-an-event-may-say-it-is-paid.md).
//
// Paid, or unsaid, and unsaid never means free. The tests below walk every door that writes an
// event and every read that hands one back, because a field that one door
// forgets is a field an unrelated edit resets.

// admissionOf reads the stored answer; "" stands for NULL.
func admissionOf(t *testing.T, db *database.DB, eventID string) string {
	t.Helper()
	var v *string
	if err := db.QueryRow(`SELECT admission FROM events WHERE id = ?`, eventID).Scan(&v); err != nil {
		t.Fatalf("read admission: %v", err)
	}
	if v == nil {
		return ""
	}
	return *v
}

func admissionVenue(t *testing.T, db *database.DB, slug string) (nodeID, token string) {
	t.Helper()
	admin, token := createTestUser(t, db, slug+"-admin", "member")
	nodeID = createTestNode(t, db, admin.ID, "Venue "+slug, slug, "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	return nodeID, token
}

func TestAnEventSaysItIsPaidOnlyWhenSomebodySaid(t *testing.T) {
	db := setupTestDB(t)
	cfg := submissionsCfg(true)
	nodeID, token := admissionVenue(t, db, "door")

	for _, tc := range []struct {
		name string
		send interface{} // absent when nil
		want string
		code int
	}{
		{"left out", nil, "", http.StatusCreated},
		{"empty", "", "", http.StatusCreated},
		{"paid", " Paid ", "paid", http.StatusCreated},
		{"a price", "$10", "", http.StatusBadRequest},
		// There is no "free": unsaid is the only other answer.
		{"free", "free", "", http.StatusBadRequest},
		{"a word from the wider proposal", "donation", "", http.StatusBadRequest},
	} {
		body := eventBody(nodeID, "Show "+tc.name)
		if tc.send != nil {
			body["admission"] = tc.send
		}
		e, code := createEventVia(t, db, cfg, token, body)
		if code != tc.code {
			t.Fatalf("%s: got %d, want %d", tc.name, code, tc.code)
		}
		if code != http.StatusCreated {
			continue
		}
		if got := admissionOf(t, db, e.ID); got != tc.want {
			t.Errorf("%s: stored %q, want %q", tc.name, got, tc.want)
		}
		// The create response, the detail read and the list all state it,
		// and state null rather than dropping the key, so a form that
		// spreads what it loaded always has the field to send back.
		r := authedRequest("GET", "/api/v1/events/"+e.ID, nil, "")
		w := servePublicMux(t, "GET", "/api/v1/events/{id}", handler.GetEvent(db), r)
		var detail map[string]interface{}
		_ = json.Unmarshal(w.Body.Bytes(), &detail)
		got, present := detail["admission"]
		if !present {
			t.Fatalf("%s: GET /events/{id} has no admission key", tc.name)
		}
		if tc.want == "" && got != nil || tc.want != "" && got != tc.want {
			t.Errorf("%s: GET says %v, want %q", tc.name, got, tc.want)
		}
		if tc.want == "" && e.Admission != nil || tc.want != "" && (e.Admission == nil || *e.Admission != tc.want) {
			t.Errorf("%s: create response says %v", tc.name, e.Admission)
		}
	}

	r, _ := http.NewRequest("GET", "/api/v1/events?node_slug=door&include_past=true&limit=100", nil)
	w := servePublicMux(t, "GET", "/api/v1/events", handler.ListEvents(db), r)
	var list struct {
		Items []map[string]interface{} `json:"items"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	said := map[string]interface{}{}
	for _, it := range list.Items {
		v, present := it["admission"]
		if !present {
			t.Fatalf("a list row has no admission key: %v", it["title"])
		}
		said[it["title"].(string)] = v
	}
	if said["Show paid"] != "paid" || said["Show left out"] != nil || said["Show empty"] != nil {
		t.Errorf("list rows say %v", said)
	}
}

func TestAnEditKeepsChangesAndTakesBackTheAnswer(t *testing.T) {
	db := setupTestDB(t)
	cfg := submissionsCfg(true)
	nodeID, token := admissionVenue(t, db, "edit-door")
	body := eventBody(nodeID, "Open mic")
	e, code := createEventVia(t, db, cfg, token, body)
	if code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}
	w := editEvent(t, db, token, e.ID, map[string]any{"admission": "paid"})
	if w.Code != 200 || admissionOf(t, db, e.ID) != "paid" {
		t.Fatalf("say paid: %d, stored %q", w.Code, admissionOf(t, db, e.ID))
	}
	if !strings.Contains(w.Body.String(), `"admission":"paid"`) {
		t.Errorf("the edit's response does not state the new answer: %s", w.Body.String())
	}
	// An edit that does not mention it leaves it alone.
	if w := editEvent(t, db, token, e.ID, map[string]any{"title": "Open mic night"}); w.Code != 200 {
		t.Fatalf("unrelated edit: %d — %s", w.Code, w.Body.String())
	}
	if got := admissionOf(t, db, e.ID); got != "paid" {
		t.Fatalf("an unrelated edit left admission %q", got)
	}
	for _, word := range []string{"cheap", "free"} {
		if w := editEvent(t, db, token, e.ID, map[string]any{"admission": word}); w.Code != 400 {
			t.Fatalf("%q is not an answer: %d, want 400", word, w.Code)
		}
	}
	if w := editEvent(t, db, token, e.ID, map[string]any{"admission": 5}); w.Code != 400 {
		t.Fatalf("a number: %d, want 400", w.Code)
	}
	if got := admissionOf(t, db, e.ID); got != "paid" {
		t.Fatalf("a refused edit changed admission to %q", got)
	}
	// Unsaid is an answer a person may go back to, by null or by "".
	for _, clear := range []any{nil, ""} {
		if _, err := db.Exec(`UPDATE events SET admission = 'paid' WHERE id = ?`, e.ID); err != nil {
			t.Fatal(err)
		}
		if w := editEvent(t, db, token, e.ID, map[string]any{"admission": clear}); w.Code != 200 {
			t.Fatalf("clear with %v: %d — %s", clear, w.Code, w.Body.String())
		}
		if got := admissionOf(t, db, e.ID); got != "" {
			t.Errorf("clearing with %v left %q", clear, got)
		}
	}
}

// The form spreads every field it loaded, so a co-host's edit sends
// admission back. It passes, and a co-host may also answer it: it is a
// fact about the event, not about who may read it.
func TestACoHostsEditRoundTripsAndMayAnswerIt(t *testing.T) {
	db := setupTestDB(t)
	f := newCoHostFixture(t, db)
	setEditRights(t, db, f.venueToken, f.eventID, f.bandID, true)
	if _, err := db.Exec(`UPDATE events SET admission = 'paid' WHERE id = ?`, f.eventID); err != nil {
		t.Fatal(err)
	}
	w := editEvent(t, db, f.bandToken, f.eventID, map[string]any{
		"title": "Doors at 7", "visibility": "public", "admission": "paid",
	})
	if w.Code != 200 || admissionOf(t, db, f.eventID) != "paid" {
		t.Fatalf("co-host round trip: %d, stored %q — %s", w.Code, admissionOf(t, db, f.eventID), w.Body.String())
	}
	if w := editEvent(t, db, f.bandToken, f.eventID, map[string]any{"admission": nil}); w.Code != 200 {
		t.Fatalf("co-host takes it back: %d — %s", w.Code, w.Body.String())
	}
	if got := admissionOf(t, db, f.eventID); got != "" {
		t.Errorf("after the co-host unticked it, stored %q", got)
	}
	// Somebody with no edit rights still cannot.
	if w := editEvent(t, db, f.bandMemberTk, f.eventID, map[string]any{"admission": "paid"}); w.Code != 403 {
		t.Errorf("a band member without the pen: %d, want 403", w.Code)
	}
}

func TestTheSpreadsheetDoorTakesAnOptionalColumn(t *testing.T) {
	db := setupTestDB(t)
	_, token := admissionVenue(t, db, "sheet-door")
	post := func(rows ...map[string]interface{}) int {
		r := authedRequest("POST", "/api/v1/nodes/sheet-door/events/bulk",
			map[string]interface{}{"events": rows}, token)
		return serveMux(t, db, "POST", "/api/v1/nodes/{slug}/events/bulk", handler.BulkCreateEvents(db), r).Code
	}
	if code := post(
		map[string]interface{}{"title": "Blank cell night", "starts_at": daysOut(20), "admission": ""},
		map[string]interface{}{"title": "Ticketed night", "starts_at": daysOut(21), "admission": "Paid"},
		// A sheet with no such column, and a description that shouts a
		// price: nothing reads it.
		map[string]interface{}{"title": "FREE SHOW $0", "starts_at": daysOut(22), "description": "Free entry! $0"},
	); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("bulk upload: %d", code)
	}
	for title, want := range map[string]string{"Blank cell night": "", "Ticketed night": "paid", "FREE SHOW $0": ""} {
		var id string
		if err := db.QueryRow(`SELECT id FROM events WHERE title = ?`, title).Scan(&id); err != nil {
			t.Fatalf("%s: %v", title, err)
		}
		if got := admissionOf(t, db, id); got != want {
			t.Errorf("%s: admission %q, want %q", title, got, want)
		}
	}
	for _, cell := range []string{"$5", "free"} {
		if code := post(map[string]interface{}{"title": "Bad cell", "starts_at": daysOut(23), "admission": cell}); code != http.StatusBadRequest {
			t.Fatalf("%q in the column: %d, want 400", cell, code)
		}
	}
}

func TestASeriesCarriesTheAnswerToItsDates(t *testing.T) {
	db := setupTestDB(t)
	owner, token := createTestUser(t, db, "paid-series-owner", "member")
	nodeID := createTestNode(t, db, owner.ID, "Jam", "paid-jam", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")
	if _, err := db.Exec(`UPDATE nodes SET timezone = 'America/New_York' WHERE id = ?`, nodeID); err != nil {
		t.Fatal(err)
	}
	start := nextWeekday(t, "America/New_York", 3)
	w := postSeriesEvent(t, db, token, map[string]interface{}{
		"node_id": nodeID, "title": "Jam", "starts_at": start.UTC().Format("2006-01-02T15:04:05.000Z"),
		"admission": "paid", "repeat": map[string]interface{}{"freq": "weekly"},
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d — %s", w.Code, w.Body.String())
	}
	var first struct {
		ID        string  `json:"id"`
		SeriesID  string  `json:"series_id"`
		Admission *string `json:"admission"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &first)
	if first.Admission == nil || *first.Admission != "paid" {
		t.Fatalf("the first date says %v", first.Admission)
	}
	f := seriesFixture{db: db, nodeID: nodeID, token: token, series: first.SeriesID}
	dates := seriesRows(t, db, f.series)
	if len(dates) < 4 {
		t.Fatalf("%d dates", len(dates))
	}
	for _, d := range dates {
		if got := admissionOf(t, db, d.id); got != "paid" {
			t.Fatalf("%s: admission %q, want paid", d.key, got)
		}
	}

	// The form reads the series back and spreads it: the read must state it.
	r := authedRequest("GET", "/api/v1/event-series/"+f.series, nil, token)
	g := serveMux(t, db, "GET", "/api/v1/event-series/{id}", handler.GetEventSeries(db), r)
	if !strings.Contains(g.Body.String(), `"admission":"paid"`) {
		t.Fatalf("GET /event-series/{id} does not state it: %s", g.Body.String())
	}

	// One date is edited on its own and leaves the series with its answer.
	own := dates[1]
	if w := editEvent(t, db, token, own.id, map[string]any{"title": "Jam (benefit)"}); w.Code != 200 {
		t.Fatalf("edit one date: %d", w.Code)
	}
	// A series edit that does not mention it keeps it.
	if w := patchSeries(t, f, token, map[string]interface{}{"title": "Wednesday jam"}); w.Code != 200 {
		t.Fatalf("rename: %d — %s", w.Code, w.Body.String())
	}
	for _, d := range seriesRows(t, db, f.series) {
		if got := admissionOf(t, db, d.id); got != "paid" {
			t.Fatalf("after an unrelated series edit %s says %q", d.key, got)
		}
	}
	// A series edit reaches the dates that still follow it, and only those.
	if w := patchSeries(t, f, token, map[string]interface{}{"admission": nil}); w.Code != 200 {
		t.Fatalf("take the answer back: %d — %s", w.Code, w.Body.String())
	}
	for _, d := range seriesRows(t, db, f.series) {
		if got := admissionOf(t, db, d.id); got != "" {
			t.Fatalf("%s still says %q", d.key, got)
		}
	}
	if got := admissionOf(t, db, own.id); got != "paid" {
		t.Errorf("the date edited on its own was changed to %q", got)
	}
	if w := patchSeries(t, f, token, map[string]interface{}{"admission": "sometimes"}); w.Code != 400 {
		t.Errorf("a word that is not an answer: %d, want 400", w.Code)
	}

	// "This and later dates" makes a new series; the template's answer
	// goes with it.
	rows := seriesRows(t, db, f.series)
	from := rows[len(rows)-2].key
	w = patchSeries(t, f, token, map[string]interface{}{"from": from, "admission": "paid"})
	if w.Code != 200 {
		t.Fatalf("split: %d — %s", w.Code, w.Body.String())
	}
	var split struct {
		ID        string  `json:"id"`
		Admission *string `json:"admission"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &split)
	if split.ID == f.series || split.Admission == nil || *split.Admission != "paid" {
		t.Fatalf("the new series: %+v", split)
	}
	for _, d := range seriesRows(t, db, split.ID) {
		if got := admissionOf(t, db, d.id); got != "paid" {
			t.Errorf("later date %s says %q, want paid", d.key, got)
		}
	}
	for _, d := range seriesRows(t, db, f.series) {
		if got := admissionOf(t, db, d.id); got != "" {
			t.Errorf("earlier date %s says %q, want unsaid", d.key, got)
		}
	}
}

func TestThePersonalExportCarriesTheAnswer(t *testing.T) {
	db := setupTestDB(t)
	cfg := submissionsCfg(true)
	nodeID, token := admissionVenue(t, db, "export-door")
	body := eventBody(nodeID, "Exported show")
	body["admission"] = "paid"
	if _, code := createEventVia(t, db, cfg, token, body); code != http.StatusCreated {
		t.Fatalf("create: %d", code)
	}
	w := requestExport(t, db, token)
	if w.Code != http.StatusOK {
		t.Fatalf("export: %d", w.Code)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	rows := exportSection(t, doc, "events_created")
	if len(rows) != 1 || rows[0].(map[string]interface{})["admission"] != "paid" {
		t.Errorf("events_created = %v", rows)
	}
}
