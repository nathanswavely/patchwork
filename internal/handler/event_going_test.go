package handler_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// Going (docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md): a
// private mark, a blunt count for the host, and no list of names anywhere.

func markGoing(t *testing.T, db *database.DB, eventID, token string) int {
	t.Helper()
	r := authedRequest("PUT", "/api/v1/events/"+eventID+"/going", nil, token)
	return serveMux(t, db, "PUT", "/api/v1/events/{id}/going", handler.MarkGoing(db), r).Code
}

func unmarkGoing(t *testing.T, db *database.DB, eventID, token string) int {
	t.Helper()
	r := authedRequest("DELETE", "/api/v1/events/"+eventID+"/going", nil, token)
	return serveMux(t, db, "DELETE", "/api/v1/events/{id}/going", handler.UnmarkGoing(db), r).Code
}

// eventPayload reads GET /api/v1/events/{id} as a raw map, so a test can ask
// whether a key is present at all.
func eventPayload(t *testing.T, db *database.DB, eventID, token string) map[string]interface{} {
	t.Helper()
	var r *http.Request
	if token == "" {
		r, _ = http.NewRequest("GET", "/api/v1/events/"+eventID, nil)
	} else {
		r = authedRequest("GET", "/api/v1/events/"+eventID, nil, token)
	}
	w := serveOptionalAuthMux(t, db, "GET", "/api/v1/events/{id}", handler.GetEvent(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("get event: %d %s", w.Code, w.Body.String())
	}
	var out map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func personalFeedBody(t *testing.T, db *database.DB, token string) string {
	t.Helper()
	cfg := feedTestConfig()
	r := authedRequest("POST", "/api/v1/users/me/feed-secret", nil, token)
	w := serveMux(t, db, "POST", "/api/v1/users/me/feed-secret", handler.GenerateFeedSecret(db, cfg), r)
	if w.Code != http.StatusOK {
		t.Fatalf("generate feed secret: %d %s", w.Code, w.Body.String())
	}
	feedURL, _ := decodeJSON(t, w)["url"].(string)
	secret := strings.TrimSuffix(feedURL[strings.Index(feedURL, "/feeds/")+len("/feeds/"):], "/events.ics")
	r = authedRequest("GET", "/api/v1/feeds/"+secret+"/events.ics", nil, "")
	w = servePublicMux(t, "GET", "/api/v1/feeds/{secret}/events.ics", handler.PersonalICSFeed(db, cfg), r)
	if w.Code != http.StatusOK {
		t.Fatalf("personal feed: %d %s", w.Code, w.Body.String())
	}
	return w.Body.String()
}

// The whole of the person's side: mark, see it on the event, on My Quilt's
// events and in the personal feed for a patch they hold no relationship
// with; take it back and it is gone from all three.
func TestGoingPutsAStrangersEventOnYourOwnCalendar(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "going-owner", "member")
	_, token := createTestUser(t, db, "going-person", "member")
	venue := createTestNode(t, db, owner.ID, "Venue", "going-venue", "open")
	createTestMembership(t, db, owner.ID, venue, "admin", "active")
	show := insertEvent(t, db, venue, owner.ID, "Unfollowed Show", soon(48))

	mine := func() map[string]bool {
		return listScopedEventIDs(t, db, authedRequest("GET", "/api/v1/events?scope=my&limit=100", nil, token))
	}
	if mine()[show] {
		t.Fatal("an unmarked event on a patch I do not follow must not be on my quilt")
	}
	if eventPayload(t, db, show, token)["viewer_going"] != false {
		t.Error("viewer_going should be false before marking")
	}

	if code := markGoing(t, db, show, token); code != http.StatusOK {
		t.Fatalf("mark: %d", code)
	}
	if code := markGoing(t, db, show, token); code != http.StatusOK {
		t.Fatalf("marking twice should be idempotent: %d", code)
	}
	if eventPayload(t, db, show, token)["viewer_going"] != true {
		t.Error("viewer_going should be true after marking")
	}
	if !mine()[show] {
		t.Error("a marked event must be on my quilt's events")
	}
	if !strings.Contains(personalFeedBody(t, db, token), "Unfollowed Show") {
		t.Error("a marked event must be in the personal feed")
	}

	// The list row says so too, for the viewer only.
	w := serveOptionalAuthMux(t, db, "GET", "/api/v1/events", handler.ListEvents(db),
		authedRequest("GET", "/api/v1/events?limit=100", nil, token))
	if !strings.Contains(w.Body.String(), `"viewer_going":true`) {
		t.Error("the list row should carry the viewer's own mark")
	}
	anon, _ := http.NewRequest("GET", "/api/v1/events?limit=100", nil)
	w = serveOptionalAuthMux(t, db, "GET", "/api/v1/events", handler.ListEvents(db), anon)
	if strings.Contains(w.Body.String(), `"viewer_going":true`) {
		t.Error("a signed-out reader must never see a mark")
	}

	if code := unmarkGoing(t, db, show, token); code != http.StatusOK {
		t.Fatalf("unmark: %d", code)
	}
	if mine()[show] {
		t.Error("an unmarked event must leave my quilt")
	}
	if strings.Contains(personalFeedBody(t, db, token), "Unfollowed Show") {
		t.Error("an unmarked event must leave the personal feed")
	}
}

// Decision 11: when the tier closes the event to the person, the mark stops
// showing and stops counting, without anything deleting it; it comes back
// if the door reopens, and they can still take it back meanwhile.
func TestGoingStopsShowingAndCountingWhenTheEventIsHidden(t *testing.T) {
	db := setupTestDB(t)
	owner, ownerToken := createTestUser(t, db, "going-tier-owner", "member")
	venue := createTestNode(t, db, owner.ID, "Venue", "going-tier-venue", "open")
	createTestMembership(t, db, owner.ID, venue, "admin", "active")
	show := insertEvent(t, db, venue, owner.ID, "Tiered Show", soon(48))

	var tokens []string
	for _, name := range []string{"going-tier-a", "going-tier-b", "going-tier-c"} {
		_, tok := createTestUser(t, db, name, "member")
		tokens = append(tokens, tok)
		if code := markGoing(t, db, show, tok); code != http.StatusOK {
			t.Fatalf("mark: %d", code)
		}
	}
	host := eventPayload(t, db, show, ownerToken)
	if host["going_count"] != float64(3) {
		t.Fatalf("host should read 3, got %v", host["going_count"])
	}

	if _, err := db.Exec(`UPDATE events SET visibility = 'members' WHERE id = ?`, show); err != nil {
		t.Fatal(err)
	}
	if listScopedEventIDs(t, db, authedRequest("GET", "/api/v1/events?scope=my&limit=100", nil, tokens[0]))[show] {
		t.Error("an event the tier has closed must leave the marker's quilt")
	}
	if strings.Contains(personalFeedBody(t, db, tokens[0]), "Tiered Show") {
		t.Error("an event the tier has closed must leave the marker's feed")
	}
	if host := eventPayload(t, db, show, ownerToken); host["going_count"] != float64(0) {
		t.Errorf("marks from people who can no longer read the event must not count, got %v", host["going_count"])
	}
	if code := markGoing(t, db, show, tokens[0]); code != http.StatusNotFound {
		t.Errorf("marking an event you cannot read: want 404, got %d", code)
	}
	if code := unmarkGoing(t, db, show, tokens[0]); code != http.StatusOK {
		t.Errorf("taking a mark back must work on an event that has since been hidden, got %d", code)
	}

	if _, err := db.Exec(`UPDATE events SET visibility = 'public' WHERE id = ?`, show); err != nil {
		t.Fatal(err)
	}
	if host := eventPayload(t, db, show, ownerToken); host["going_count"] != float64(2) {
		t.Errorf("two marks left should read as 2, got %v", host["going_count"])
	}
}

// Decisions 3 to 5: who reads the count, and how bluntly.
func TestGoingCountIsTheHostsAndExactFromOne(t *testing.T) {
	db := setupTestDB(t)
	owner, ownerToken := createTestUser(t, db, "going-host", "member")
	_, memberToken := createTestUser(t, db, "going-member", "member")
	member2, _ := createTestUser(t, db, "going-member-2", "member")
	_, instanceAdminToken := createTestUser(t, db, "going-instance-admin", "admin")
	coHost, coHostToken := createTestUser(t, db, "going-cohost", "member")
	plainCoHost, plainCoHostToken := createTestUser(t, db, "going-plain-cohost", "member")

	venue := createTestNode(t, db, owner.ID, "Venue", "going-count-venue", "open")
	createTestMembership(t, db, owner.ID, venue, "admin", "active")
	createTestMembership(t, db, member2.ID, venue, "member", "active")
	band := createTestNode(t, db, coHost.ID, "Band", "going-count-band", "open")
	createTestMembership(t, db, coHost.ID, band, "admin", "active")
	opener := createTestNode(t, db, plainCoHost.ID, "Opener", "going-count-opener", "open")
	createTestMembership(t, db, plainCoHost.ID, opener, "admin", "active")

	// Posted by a member, so "the creator" and "the host" are two people.
	show := insertEvent(t, db, venue, member2.ID, "Counted Show", soon(48))
	linkEvent(t, db, show, band, "confirmed", owner.ID)
	if _, err := db.Exec(`UPDATE event_links SET can_edit = 1 WHERE event_id = ? AND node_id = ?`, show, band); err != nil {
		t.Fatal(err)
	}
	linkEvent(t, db, show, opener, "confirmed", owner.ID)

	// Zero is sent as zero: a host must be able to tell "nobody yet" from
	// "not yours to read", which is the field being absent.
	if got, ok := eventPayload(t, db, show, ownerToken)["going_count"]; !ok || got != float64(0) {
		t.Fatalf("nobody yet: want 0, got %v (present=%v)", got, ok)
	}

	var markers []string
	for _, name := range []string{"going-m1", "going-m2", "going-m3", "going-m4"} {
		_, tok := createTestUser(t, db, name, "member")
		markers = append(markers, tok)
	}
	// Exact from the first mark: the owner's decision, replacing "a few"
	// below three.
	for i := range markers {
		if code := markGoing(t, db, show, markers[i]); code != http.StatusOK {
			t.Fatalf("mark %d: %d", i, code)
		}
		p := eventPayload(t, db, show, ownerToken)
		if p["going_count"] != float64(i+1) {
			t.Errorf("after %d marks: want %d, got %v", i+1, i+1, p["going_count"])
		}
		if _, ok := p["going"]; ok {
			t.Errorf("the band field is gone; the host was sent going=%v", p["going"])
		}
	}

	if p := eventPayload(t, db, show, coHostToken); p["going_count"] != float64(4) {
		t.Errorf("a co-host with edit rights is on the host side, got %v", p["going_count"])
	}

	for who, token := range map[string]string{
		"a signed-out reader":                   "",
		"a member of the patch":                 memberToken,
		"a person who is going":                 markers[0],
		"an instance admin with no role":        instanceAdminToken,
		"a co-host the pen was not shared with": plainCoHostToken,
	} {
		p := eventPayload(t, db, show, token)
		if _, ok := p["going"]; ok {
			t.Errorf("%s must not be sent going", who)
		}
		if _, ok := p["going_count"]; ok {
			t.Errorf("%s must not be sent going_count", who)
		}
		for key := range p {
			if strings.Contains(key, "going") && key != "viewer_going" {
				t.Errorf("%s was sent %q", who, key)
			}
		}
	}

	// And nobody, the host included, is sent a name or an id of a marker.
	raw, _ := json.Marshal(eventPayload(t, db, show, ownerToken))
	for _, name := range []string{"going-m1", "going-m2", "going-m3", "going-m4"} {
		if strings.Contains(string(raw), name) {
			t.Errorf("the host's payload names %s", name)
		}
	}
}

func TestGoingRefusesWhatItShould(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "going-refuse-owner", "member")
	_, token := createTestUser(t, db, "going-refuse-person", "member")
	venue := createTestNode(t, db, owner.ID, "Venue", "going-refuse-venue", "open")
	createTestMembership(t, db, owner.ID, venue, "admin", "active")

	past := insertEvent(t, db, venue, owner.ID, "Last Week", soon(-24*7))
	if code := markGoing(t, db, past, token); code != http.StatusConflict {
		t.Errorf("an event that is over: want 409, got %d", code)
	}

	pending := insertEvent(t, db, venue, owner.ID, "Not Yet Reviewed", soon(48))
	if _, err := db.Exec(`UPDATE events SET status = 'pending_review' WHERE id = ?`, pending); err != nil {
		t.Fatal(err)
	}
	if code := markGoing(t, db, pending, token); code != http.StatusNotFound {
		t.Errorf("an unpublished event: want 404, got %d", code)
	}

	members := insertEvent(t, db, venue, owner.ID, "Members Night", soon(48))
	if _, err := db.Exec(`UPDATE events SET visibility = 'members' WHERE id = ?`, members); err != nil {
		t.Fatal(err)
	}
	if code := markGoing(t, db, members, token); code != http.StatusNotFound {
		t.Errorf("an event the caller cannot read: want 404, got %d", code)
	}
	if code := markGoing(t, db, "no-such-event", token); code != http.StatusNotFound {
		t.Errorf("an unknown event: want 404, got %d", code)
	}
	// Taking back answers the same for all of them, so it cannot be used
	// to ask which of these exist.
	for _, id := range []string{past, pending, members, "no-such-event"} {
		if code := unmarkGoing(t, db, id, token); code != http.StatusOK {
			t.Errorf("unmark %s: want 200, got %d", id, code)
		}
	}
	if n := goingTableCount(t, db, "event_going"); n != 0 {
		t.Errorf("no refused mark may leave a row, found %d", n)
	}
}

// No audit line: instance admins read that log, and a line per mark would be
// the list of names by another route.
func TestGoingWritesNoAuditLine(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "going-audit-owner", "member")
	_, token := createTestUser(t, db, "going-audit-person", "member")
	venue := createTestNode(t, db, owner.ID, "Venue", "going-audit-venue", "open")
	show := insertEvent(t, db, venue, owner.ID, "Quiet Show", soon(48))

	before := goingTableCount(t, db, "audit_log")
	markGoing(t, db, show, token)
	unmarkGoing(t, db, show, token)
	if after := goingTableCount(t, db, "audit_log"); after != before {
		t.Errorf("marking and unmarking wrote %d audit lines", after-before)
	}
	if notes := goingTableCount(t, db, "notifications"); notes != 0 {
		t.Errorf("going notified somebody: %d notifications", notes)
	}
}

// Decision 13: marks are not kept past the reach of the personal feed, and
// deleting an event takes its marks with it.
func TestGoingMarksAreNotKept(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "going-sweep-owner", "member")
	person, token := createTestUser(t, db, "going-sweep-person", "member")
	venue := createTestNode(t, db, owner.ID, "Venue", "going-sweep-venue", "open")

	old := insertEvent(t, db, venue, owner.ID, "Long Ago", soon(48))
	recent := insertEvent(t, db, venue, owner.ID, "Last Week", soon(48))
	doomed := insertEvent(t, db, venue, owner.ID, "Cancelled", soon(48))
	for _, id := range []string{old, recent, doomed} {
		if code := markGoing(t, db, id, token); code != http.StatusOK {
			t.Fatalf("mark: %d", code)
		}
	}
	for id, hoursAgo := range map[string]int{old: 24 * 40, recent: 24 * 7} {
		if _, err := db.Exec(`UPDATE events SET starts_at = ? WHERE id = ?`, soon(-hoursAgo).Format(time.RFC3339), id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`DELETE FROM events WHERE id = ?`, doomed); err != nil {
		t.Fatal(err)
	}
	handler.SweepGoing(db)

	// One mark should be left, and it should be the recent event's.
	var left string
	if err := db.QueryRow(`SELECT event_id FROM event_going WHERE user_id = ?`, person.ID).Scan(&left); err != nil {
		t.Fatalf("reading the mark that should be kept: %v", err)
	}
	if n := goingTableCount(t, db, "event_going"); n != 1 || left != recent {
		t.Errorf("want only the recent event's mark kept, got %d row(s), first %s", n, left)
	}
}

// The line the record draws, held structurally: the table is touched by a
// short, named set of files, and the one that serves it never selects a
// person out of it for somebody else. A new file reaching into event_going
// fails here until it is listed with what it does, the way the seamrip
// boundary keeps its stays-behind list.
func TestNoEndpointNamesWhoIsGoing(t *testing.T) {
	allowed := map[string]string{
		"internal/handler/event_going.go":       "the two verbs, the viewer's own state, the host's count, the sweep",
		"internal/handler/deletion_boundary.go": "purged on account deletion",
		"internal/handler/personal_export.go":   "the person's own rows in their own export",
	}
	var found []string
	for _, root := range []string{"../../internal", "../../cmd"} {
		err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			src, _ := os.ReadFile(path)
			if strings.Contains(string(src), "event_going") {
				found = append(found, strings.TrimPrefix(filepath.ToSlash(path), "../../"))
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walking %s: %v", root, err)
		}
	}
	sort.Strings(found)
	for _, f := range found {
		if _, ok := allowed[f]; !ok {
			t.Errorf("%s reads or writes event_going. Nothing may list who is going to an event "+
				"(docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md); if this file does not, add it here with what it does", f)
		}
	}

	src, err := os.ReadFile("event_going.go")
	if err != nil {
		t.Fatal(err)
	}
	code := string(src)
	for _, banned := range []string{"SELECT user_id", "SELECT eg.user_id", "eg.user_id,", "username", "display_name"} {
		if strings.Contains(code, banned) {
			t.Errorf("event_going.go contains %q: it must never select a person out of the table", banned)
		}
	}
}

// goingTableCount counts a table whose name the test itself wrote.
func goingTableCount(t *testing.T, db *database.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// Absorbing a duplicate deletes its row, but the night goes on as the event
// it duplicated. Whoever said they were going to the duplicate is carried
// over; somebody marked on both keeps one mark, not an error.
func TestGoingMarksFollowAnAbsorbedDuplicate(t *testing.T) {
	db := setupTestDB(t)
	venueAdmin, venueToken := createTestUser(t, db, "absorb-venue-admin", "member")
	bandAdmin, bandToken := createTestUser(t, db, "absorb-band-admin", "member")
	onDup, onDupToken := createTestUser(t, db, "absorb-on-dup", "member")
	onBoth, _ := createTestUser(t, db, "absorb-on-both", "member")

	venue := createTestNode(t, db, venueAdmin.ID, "Venue", "absorb-venue", "open")
	createTestMembership(t, db, venueAdmin.ID, venue, "admin", "active")
	band := createTestNode(t, db, bandAdmin.ID, "Band", "absorb-band", "open")
	createTestMembership(t, db, bandAdmin.ID, band, "admin", "active")

	show := insertEvent(t, db, venue, venueAdmin.ID, "Friday Gig", soon(48))
	dup := insertEvent(t, db, band, bandAdmin.ID, "Friday Gig (our listing)", soon(48))

	for _, m := range []struct{ event, user string }{{dup, onDup.ID}, {dup, onBoth.ID}, {show, onBoth.ID}} {
		if _, err := db.Exec(
			`INSERT INTO event_going (event_id, user_id, created_at) VALUES (?, ?, ?)`,
			m.event, m.user, clock.Now(),
		); err != nil {
			t.Fatal(err)
		}
	}

	if w, _ := requestLink(t, db, venueToken, show, "absorb-band", ""); w.Code != http.StatusCreated {
		t.Fatalf("propose link: %d %s", w.Code, w.Body.String())
	}
	if w := confirmLink(t, db, bandToken, show, band, dup); w.Code != http.StatusOK {
		t.Fatalf("confirm and absorb: %d %s", w.Code, w.Body.String())
	}

	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM events WHERE id = ?`, dup).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the duplicate should be gone: n=%d err=%v", n, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM event_going WHERE event_id = ?`, show).Scan(&n); err != nil || n != 2 {
		t.Fatalf("both people should be going to the surviving event, once each: n=%d err=%v", n, err)
	}
	if got := eventPayload(t, db, show, onDupToken)["viewer_going"]; got != true {
		t.Errorf("a person marked on the duplicate must still be going, got %v", got)
	}
	if got := goingTableCount(t, db, "event_going"); got != 2 {
		t.Errorf("no mark should be left on the deleted row: %d rows", got)
	}
}

// A suspended account cannot sign in and reads nothing, so its mark is not
// part of what the host is told. It returns when the suspension is lifted.
func TestGoingDoesNotCountASuspendedAccount(t *testing.T) {
	db := setupTestDB(t)
	owner, ownerToken := createTestUser(t, db, "susp-host", "member")
	venue := createTestNode(t, db, owner.ID, "Venue", "susp-venue", "open")
	createTestMembership(t, db, owner.ID, venue, "admin", "active")
	show := insertEvent(t, db, venue, owner.ID, "Suspended Show", soon(48))

	var last string
	for _, name := range []string{"susp-m1", "susp-m2", "susp-m3"} {
		u, tok := createTestUser(t, db, name, "member")
		if code := markGoing(t, db, show, tok); code != http.StatusOK {
			t.Fatalf("mark: %d", code)
		}
		last = u.ID
	}
	if p := eventPayload(t, db, show, ownerToken); p["going_count"] != float64(3) {
		t.Fatalf("three marks: got %v", p["going_count"])
	}

	if _, err := db.Exec(`UPDATE users SET suspended_at = ? WHERE id = ?`, clock.Now(), last); err != nil {
		t.Fatal(err)
	}
	if p := eventPayload(t, db, show, ownerToken); p["going_count"] != float64(2) {
		t.Errorf("a suspended person's mark must not count: got %v", p["going_count"])
	}

	if _, err := db.Exec(`UPDATE users SET suspended_at = NULL WHERE id = ?`, last); err != nil {
		t.Fatal(err)
	}
	if p := eventPayload(t, db, show, ownerToken); p["going_count"] != float64(3) {
		t.Errorf("the mark counts again once the suspension is lifted: got %v", p["going_count"])
	}
}

// The export carries every mark, and an event's title only while the person
// could still open it: the same answer GetEvent gives, which turns away an
// unpublished event and one whose patch is archived or removed as well as
// one the tier hides.
func TestGoingExportNamesOnlyEventsStillReadable(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "exp-host", "member")
	person, token := createTestUser(t, db, "exp-person", "member")

	open := createTestNode(t, db, owner.ID, "Open", "exp-open", "open")
	archived := createTestNode(t, db, owner.ID, "Archived", "exp-archived", "open")
	removed := createTestNode(t, db, owner.ID, "Removed", "exp-removed", "open")

	events := map[string]string{
		"Readable Show":      insertEvent(t, db, open, owner.ID, "Readable Show", soon(48)),
		"Unpublished Show":   insertEvent(t, db, open, owner.ID, "Unpublished Show", soon(48)),
		"Archived Patch Gig": insertEvent(t, db, archived, owner.ID, "Archived Patch Gig", soon(48)),
		"Removed Patch Gig":  insertEvent(t, db, removed, owner.ID, "Removed Patch Gig", soon(48)),
	}
	for _, id := range events {
		if _, err := db.Exec(
			`INSERT INTO event_going (event_id, user_id, created_at) VALUES (?, ?, ?)`, id, person.ID, clock.Now(),
		); err != nil {
			t.Fatal(err)
		}
	}
	for _, stmt := range []struct{ sql, arg string }{
		{`UPDATE events SET status = 'pending_review' WHERE id = ?`, events["Unpublished Show"]},
		{`UPDATE nodes SET status = 'archived' WHERE id = ?`, archived},
		{`UPDATE nodes SET removed_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, removed},
	} {
		if _, err := db.Exec(stmt.sql, stmt.arg); err != nil {
			t.Fatalf("%s: %v", stmt.sql, err)
		}
	}

	w := requestExport(t, db, token)
	if w.Code != http.StatusOK {
		t.Fatalf("export: %d %s", w.Code, w.Body.String())
	}
	var doc map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	rows := exportSection(t, doc, "events_going")
	if len(rows) != len(events) {
		t.Fatalf("every mark is the person's and travels: want %d rows, got %d", len(events), len(rows))
	}
	titled := 0
	for _, r := range rows {
		row := r.(map[string]interface{})
		if row["title"] == nil {
			continue
		}
		titled++
		if row["title"] != "Readable Show" {
			t.Errorf("the export names %q, which no read endpoint would hand over", row["title"])
		}
	}
	if titled != 1 {
		t.Errorf("want exactly the readable event named, got %d titles", titled)
	}
}
