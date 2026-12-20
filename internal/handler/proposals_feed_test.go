package handler_test

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

type feedItemXML struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	Description string `xml:"description"`
	PubDate     string `xml:"pubDate"`
}

type feedXML struct {
	Channel struct {
		Title string        `xml:"title"`
		Link  string        `xml:"link"`
		Items []feedItemXML `xml:"item"`
	} `xml:"channel"`
}

func getProposalsFeed(t *testing.T, db *database.DB, slug string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("GET", "/api/v1/nodes/"+slug+"/proposals.rss", nil, "")
	for k, v := range header {
		r.Header.Set(k, v)
	}
	return servePublicMux(t, "GET", "/api/v1/nodes/{slug}/proposals.rss", handler.ProposalsRSSFeed(db, feedTestConfig()), r)
}

type proposalFeedFixture struct {
	db     *database.DB
	nodeID string
	titles map[string]string // title -> id
}

// newProposalFeedFixture seeds one public patch with a proposal in every
// shape the feed has to handle, including the two it must not leak: a
// removal, and an amendment whose proposed text belongs to a members-only
// charter.
func newProposalFeedFixture(t *testing.T) *proposalFeedFixture {
	t.Helper()
	db := setupTestDB(t)
	t.Cleanup(func() { _ = db.Close() })
	admin, _ := createTestUser(t, db, "feedadmin", "member")
	voter, _ := createTestUser(t, db, "feedvoter", "member")
	subject, _ := createTestUser(t, db, "feedsubject", "member")
	nodeID := createTestNode(t, db, admin.ID, "Feed Co-op", "feed-coop", "open")
	openGovernanceRecord(t, db, nodeID)
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, voter.ID, nodeID, "member", "active")

	if _, err := db.Exec(`INSERT INTO governance_docs (id, node_id, title, body, visibility, created_by) VALUES (?, ?, 'Operating Agreement', 'MEMBERS-ONLY-CHARTER', 'members', ?)`,
		auth.NewUUIDv7(), nodeID, admin.ID); err != nil {
		t.Fatalf("seed charter: %v", err)
	}

	f := &proposalFeedFixture{db: db, nodeID: nodeID, titles: map[string]string{}}
	seed := func(title, body, status, state string, extra string, args ...any) string {
		t.Helper()
		id := auth.NewUUIDv7()
		all := append([]any{id, nodeID, admin.ID, title, body, status, state}, args...)
		if _, err := db.Exec(`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, proposal_type,
		         duration_hours, created_at, updated_at`+extra, all...); err != nil {
			t.Fatalf("seed %s: %v", title, err)
		}
		f.titles[title] = id
		return id
	}
	const ordinary = `) VALUES (?, ?, ?, ?, ?, ?, ?, 'other', 72, '2026-08-01T10:00:00.000Z', '2026-08-02T10:00:00.000Z')`

	seed("Move the meetup", "Tuesdays work better for most of us.", "open", "voting", ordinary)
	carried := seed("Buy a PA", "A second speaker.", "approved", "in_effect", ordinary)
	if _, err := db.Exec(`INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')`,
		auth.NewUUIDv7(), carried, voter.ID); err != nil {
		t.Fatalf("seed vote: %v", err)
	}
	seed("Raise dues", "", "rejected", "lapsed", ordinary)
	seed("Paint the hall", "", "withdrawn", "withdrawn", ordinary)
	seed("Changed the hours", "", "approved", "in_effect", ordinary)
	seed("Council election", "Two seats.", "open", "voting",
		`, seats_contested, nominations_close_at) VALUES (?, ?, ?, ?, ?, ?, ?, 'membership', 72, '2026-08-01T10:00:00.000Z', '2026-08-02T10:00:00.000Z', 2, ?)`,
		time.Now().Add(72*time.Hour).UTC().Format("2006-01-02T15:04:05.000Z"))
	seed("Amend the operating agreement", "Rewording section two.", "open", "voting",
		`, target_doc, proposed_body, proposed_title) VALUES (?, ?, ?, ?, ?, ?, ?, 'amendment', 72, '2026-08-01T10:00:00.000Z', '2026-08-02T10:00:00.000Z', 'Operating Agreement', 'PROPOSED-CHARTER-TEXT', 'Operating Agreement')`)
	// A sense check, open and closed: the feed lists both, where the record is
	// public, and counts neither (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
	senseSuffix := `, sense_check) VALUES (?, ?, ?, ?, ?, ?, ?, 'other', 72, '2026-08-01T10:00:00.000Z', '2026-08-02T10:00:00.000Z', 1)`
	openQuestion := seed("Is Tuesday right", "Would a Tuesday suit you?", "open", "sounding", senseSuffix)
	// Still being asked: a sense check with no end is closed, and the feed
	// closes what is past its window before it reads.
	if _, err := db.Exec(`UPDATE proposals SET voting_ends_at = ? WHERE id = ?`, time.Now().Add(72*time.Hour).UTC().Format("2006-01-02T15:04:05.000Z"), openQuestion); err != nil {
		t.Fatalf("seed window: %v", err)
	}
	seed("Is the hall right", "Is the hall the right size?", "withdrawn", "sounded", senseSuffix)
	seed("Remove Sam", "A removal belongs to the room.", "open", "voting",
		`, removal, target_user_id) VALUES (?, ?, ?, ?, ?, ?, ?, 'membership', 72, '2026-08-01T10:00:00.000Z', '2026-08-02T10:00:00.000Z', 'remove', ?)`,
		subject.ID)
	// A decided proposal says when; a direct change was applied the moment
	// it was made, which is how the server tells one from an approval.
	settle := func(title, appliedAt string) {
		t.Helper()
		if _, err := db.Exec(`UPDATE proposals SET applied_at = ? WHERE id = ?`, appliedAt, f.titles[title]); err != nil {
			t.Fatalf("settle %s: %v", title, err)
		}
	}
	settle("Buy a PA", "2026-08-03T10:00:00.000Z")
	settle("Raise dues", "2026-08-04T10:00:00.000Z")
	settle("Paint the hall", "2026-08-05T10:00:00.000Z")
	settle("Changed the hours", "2026-08-01T10:00:00.000Z")
	return f
}

func parseFeed(t *testing.T, body string) feedXML {
	t.Helper()
	var doc feedXML
	if err := xml.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatalf("feed is not XML: %v\n%s", err, body)
	}
	return doc
}

// The feed and the anonymous list are one set: a divergence in either
// direction is a leak or a hole.
func TestProposalsFeed_IsExactlyWhatAnAnonymousReaderListed(t *testing.T) {
	f := newProposalFeedFixture(t)

	w := getProposalsFeed(t, f.db, "feed-coop", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	doc := parseFeed(t, w.Body.String())

	lr := authedRequest("GET", "/api/v1/nodes/feed-coop/proposals?status=all", nil, "")
	lw := servePublicMux(t, "GET", "/api/v1/nodes/{slug}/proposals", handler.ListProposals(f.db), lr)
	if lw.Code != http.StatusOK {
		t.Fatalf("list: expected 200, got %d", lw.Code)
	}
	var listed []string
	items, _ := decodeJSON(t, lw)["items"].([]interface{})
	for _, it := range items {
		m, _ := it.(map[string]interface{})
		id, _ := m["id"].(string)
		listed = append(listed, id)
	}

	// The proposals the feed speaks of, by id, ignoring the outcome items
	// that only restate one. The feed is newest event first, the list newest
	// proposal first, so compare as sets.
	fedSet := map[string]bool{}
	for _, it := range doc.Channel.Items {
		id := strings.TrimSuffix(strings.TrimSuffix(it.GUID, "@quilt.test"), ":outcome")
		fedSet[id] = true
	}
	if len(listed) != 9 {
		t.Fatalf("fixture drifted: the list has %d rows, want 9 (ten proposals less the removal)", len(listed))
	}
	if len(fedSet) != len(listed) {
		t.Errorf("feed speaks of %d proposals, the anonymous list has %d", len(fedSet), len(listed))
	}
	for _, id := range listed {
		if !fedSet[id] {
			t.Errorf("listed proposal %s is missing from the feed", id)
		}
	}
}

func TestProposalsFeed_NeverCarriesTheRoomsMaterial(t *testing.T) {
	f := newProposalFeedFixture(t)
	body := getProposalsFeed(t, f.db, "feed-coop", nil).Body.String()

	for _, leak := range []string{"Remove Sam", "feedsubject", "PROPOSED-CHARTER-TEXT", "MEMBERS-ONLY-CHARTER", "feedadmin", "feedvoter"} {
		if strings.Contains(body, leak) {
			t.Errorf("feed leaked %q:\n%s", leak, body)
		}
	}
	if !strings.Contains(body, "Amend the operating agreement") {
		t.Errorf("the amendment's own title is public, as on the list:\n%s", body)
	}
}

func TestProposalsFeed_ItemShape(t *testing.T) {
	f := newProposalFeedFixture(t)
	doc := parseFeed(t, getProposalsFeed(t, f.db, "feed-coop", nil).Body.String())

	if doc.Channel.Title != "Feed Co-op: proposals" {
		t.Errorf("channel title = %q", doc.Channel.Title)
	}
	if doc.Channel.Link != "https://quilt.test/patches/feed-coop/governance" {
		t.Errorf("channel link = %q", doc.Channel.Link)
	}

	byTitle := map[string]feedItemXML{}
	for _, it := range doc.Channel.Items {
		byTitle[it.Title] = it
	}
	for _, want := range []string{
		"Proposed: Move the meetup",
		"Proposed: Buy a PA", "Approved: Buy a PA",
		"Proposed: Raise dues", "Not decided: Raise dues",
		"Proposed: Paint the hall", "Withdrawn: Paint the hall",
		"Applied: Changed the hours",
		"Proposed: Council election",
		"Proposed: Amend the operating agreement",
		"Sense check: Is Tuesday right",
		"Sense check: Is the hall right", "Sense check closed: Is the hall right",
	} {
		if _, ok := byTitle[want]; !ok {
			t.Errorf("no item titled %q in %v", want, doc.Channel.Items)
		}
	}
	if len(doc.Channel.Items) != 13 {
		t.Errorf("got %d items, want 13", len(doc.Channel.Items))
	}
	// A direct change is one event, not a proposal and a decision.
	if _, ok := byTitle["Proposed: Changed the hours"]; ok {
		t.Error("a direct change was announced as a proposal")
	}

	it := byTitle["Proposed: Move the meetup"]
	id := f.titles["Move the meetup"]
	if it.Link != "https://quilt.test/patches/feed-coop/governance/"+id {
		t.Errorf("link = %q", it.Link)
	}
	if it.GUID != id+"@quilt.test" {
		t.Errorf("guid = %q", it.GUID)
	}
	if it.Description != "Tuesdays work better for most of us." {
		t.Errorf("description = %q", it.Description)
	}
	if it.PubDate != "Sat, 01 Aug 2026 10:00:00 +0000" {
		t.Errorf("pubDate = %q", it.PubDate)
	}
	out := byTitle["Approved: Buy a PA"]
	if out.GUID != f.titles["Buy a PA"]+":outcome@quilt.test" || out.PubDate != "Mon, 03 Aug 2026 10:00:00 +0000" {
		t.Errorf("outcome item = %+v", out)
	}
	// Newest event first.
	var prev time.Time
	for i, it := range doc.Channel.Items {
		at, err := time.Parse(time.RFC1123Z, it.PubDate)
		if err != nil {
			t.Fatalf("pubDate %q: %v", it.PubDate, err)
		}
		if i > 0 && at.After(prev) {
			t.Errorf("item %d (%s) is newer than the one before it", i, it.Title)
		}
		prev = at
	}
}

func TestProposalsFeed_SettlingAddsAnItemAndKeepsTheFirst(t *testing.T) {
	f := newProposalFeedFixture(t)
	id := f.titles["Move the meetup"]
	itemsFor := func() []feedItemXML {
		var mine []feedItemXML
		for _, it := range parseFeed(t, getProposalsFeed(t, f.db, "feed-coop", nil).Body.String()).Channel.Items {
			if strings.HasPrefix(it.GUID, id) {
				mine = append(mine, it)
			}
		}
		return mine
	}
	before := itemsFor()
	if len(before) != 1 {
		t.Fatalf("an open proposal should be one item, got %d", len(before))
	}
	if _, err := f.db.Exec(`UPDATE proposals SET status = 'rejected', state = 'rejected', applied_at = '2026-08-09T10:00:00.000Z' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	after := itemsFor()
	if len(after) != 2 {
		t.Fatalf("a settled proposal should be two items, got %d", len(after))
	}
	byGUID := map[string]feedItemXML{}
	for _, it := range after {
		byGUID[it.GUID] = it
	}
	if first := byGUID[before[0].GUID]; first.Title != before[0].Title || first.PubDate != before[0].PubDate {
		t.Errorf("the first item changed when the proposal settled: %+v then %+v", before[0], first)
	}
	second := byGUID[id+":outcome@quilt.test"]
	if second.Title != "Rejected: Move the meetup" {
		t.Errorf("outcome title = %q", second.Title)
	}
	a, _ := time.Parse(time.RFC1123Z, before[0].PubDate)
	b, _ := time.Parse(time.RFC1123Z, second.PubDate)
	if !b.After(a) {
		t.Errorf("the outcome (%s) should be later than the proposal (%s)", second.PubDate, before[0].PubDate)
	}

	// A maintainer's decline is not worded as a vote that failed.
	voter, _ := createTestUser(t, f.db, "declinerx", "member")
	if _, err := f.db.Exec(`UPDATE proposals SET declined_by = ? WHERE id = ?`, voter.ID, id); err != nil {
		t.Fatal(err)
	}
	for _, it := range itemsFor() {
		if strings.HasSuffix(strings.SplitN(it.GUID, "@", 2)[0], ":outcome") && it.Title != "Declined: Move the meetup" {
			t.Errorf("a decline reads %q", it.Title)
		}
	}
}

func TestProposalsFeed_DescriptionIsPlainText(t *testing.T) {
	f := newProposalFeedFixture(t)
	if _, err := f.db.Exec(`UPDATE proposals SET body = '**bold** [link](https://example.com)' WHERE id = ?`, f.titles["Move the meetup"]); err != nil {
		t.Fatal(err)
	}
	for _, it := range parseFeed(t, getProposalsFeed(t, f.db, "feed-coop", nil).Body.String()).Channel.Items {
		if it.Title == "Proposed: Move the meetup" && it.Description != "bold link" {
			t.Errorf("description = %q", it.Description)
		}
	}
}

func TestProposalsFeed_IsCappedAtFiftyNewestEventsFirst(t *testing.T) {
	f := newProposalFeedFixture(t)
	admin, _ := createTestUser(t, f.db, "feedfiller", "member")
	for i := 0; i < 60; i++ {
		day := fmt.Sprintf("2026-09-%02dT10:00:00.000Z", i%28+1)
		if _, err := f.db.Exec(`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, proposal_type, duration_hours, created_at, updated_at, applied_at)
		         VALUES (?, ?, ?, 'Filler', '', 'approved', 'in_effect', 'other', 72, '2026-08-01T10:00:00.000Z', ?, ?)`,
			auth.NewUUIDv7(), f.nodeID, admin.ID, day, day); err != nil {
			t.Fatal(err)
		}
	}
	doc := parseFeed(t, getProposalsFeed(t, f.db, "feed-coop", nil).Body.String())
	if len(doc.Channel.Items) != 50 {
		t.Fatalf("got %d items, want 50", len(doc.Channel.Items))
	}
	var prev time.Time
	for i, it := range doc.Channel.Items {
		at, err := time.Parse(time.RFC1123Z, it.PubDate)
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 && at.After(prev) {
			t.Errorf("item %d is newer than the one before it", i)
		}
		prev = at
	}
	// The cap drops the oldest events, never the newest.
	if !strings.Contains(doc.Channel.Items[0].PubDate, "Sep 2026") {
		t.Errorf("newest item is %q", doc.Channel.Items[0].PubDate)
	}
}

func TestProposalsFeed_ConditionalGet(t *testing.T) {
	f := newProposalFeedFixture(t)
	w := getProposalsFeed(t, f.db, "feed-coop", nil)
	etag := w.Header().Get("ETag")
	if etag == "" {
		t.Fatal("no ETag")
	}
	if cc := w.Header().Get("Cache-Control"); cc != "public, max-age=300" {
		t.Errorf("Cache-Control = %q", cc)
	}
	if got := getProposalsFeed(t, f.db, "feed-coop", map[string]string{"If-None-Match": etag}); got.Code != http.StatusNotModified {
		t.Errorf("expected 304, got %d", got.Code)
	}
	// A revised title moves the validator, whatever else did or did not.
	if _, err := f.db.Exec(`UPDATE proposals SET title = 'Move the meetup to Tuesday' WHERE id = ?`, f.titles["Move the meetup"]); err != nil {
		t.Fatal(err)
	}
	if got := getProposalsFeed(t, f.db, "feed-coop", map[string]string{"If-None-Match": etag}); got.Code != http.StatusOK {
		t.Errorf("a revised title must not answer 304, got %d", got.Code)
	}
	etag = getProposalsFeed(t, f.db, "feed-coop", nil).Header().Get("ETag")
	// A state change with no edit to the row still moves the validator.
	if _, err := f.db.Exec(`UPDATE proposals SET status = 'rejected', state = 'rejected' WHERE id = ?`, f.titles["Move the meetup"]); err != nil {
		t.Fatal(err)
	}
	if got := getProposalsFeed(t, f.db, "feed-coop", map[string]string{"If-None-Match": etag}); got.Code != http.StatusOK {
		t.Errorf("a changed state must not answer 304, got %d", got.Code)
	}
}

// Every way a feed can fail to exist is the same answer, byte for byte, as a
// patch that was never there.
func TestProposalsFeed_AbsentIsAlwaysTheSameNotFound(t *testing.T) {
	f := newProposalFeedFixture(t)
	owner, _ := createTestUser(t, f.db, "feedowner", "member")

	createTestNode(t, f.db, owner.ID, "Closed Record", "closed-record", "open")
	private := createTestNode(t, f.db, owner.ID, "Private Patch", "private-patch", "open")
	openGovernanceRecord(t, f.db, private)
	if _, err := f.db.Exec(`UPDATE nodes SET visibility = 'private' WHERE id = ?`, private); err != nil {
		t.Fatal(err)
	}
	unclaimed := createTestNode(t, f.db, owner.ID, "Unclaimed Patch", "unclaimed-patch", "open")
	openGovernanceRecord(t, f.db, unclaimed)
	if _, err := f.db.Exec(`UPDATE nodes SET status = 'unclaimed' WHERE id = ?`, unclaimed); err != nil {
		t.Fatal(err)
	}

	removed := createTestNode(t, f.db, owner.ID, "Removed Patch", "removed-patch", "open")
	openGovernanceRecord(t, f.db, removed)
	if _, err := f.db.Exec(`UPDATE nodes SET removed_at = '2026-08-01T10:00:00.000Z' WHERE id = ?`, removed); err != nil {
		t.Fatal(err)
	}

	missing := getProposalsFeed(t, f.db, "no-such-patch", nil)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("unknown slug: got %d", missing.Code)
	}
	for _, slug := range []string{"closed-record", "private-patch", "unclaimed-patch", "removed-patch"} {
		w := getProposalsFeed(t, f.db, slug, nil)
		if !reflect.DeepEqual(w.Header(), missing.Header()) {
			t.Errorf("%s: headers %v differ from the unknown slug's %v", slug, w.Header(), missing.Header())
		}
		if w.Code != missing.Code || w.Body.String() != missing.Body.String() {
			t.Errorf("%s: got %d %q, want the unknown slug's %d %q", slug, w.Code, w.Body.String(), missing.Code, missing.Body.String())
		}
	}
}

// Unauthenticated GET /proposals.rss for a private patch or closed governance
// record must not trigger closeExpiredSenseChecks DB writes before returning 404.
func TestProposalsFeed_PrivateOrClosedPatchDoesNotCloseSenseChecks(t *testing.T) {
	f := newProposalFeedFixture(t)
	owner, _ := createTestUser(t, f.db, "senseowner", "member")

	privateID := createTestNode(t, f.db, owner.ID, "Private Sense", "private-sense", "open")
	openGovernanceRecord(t, f.db, privateID)
	if _, err := f.db.Exec(`UPDATE nodes SET visibility = 'private' WHERE id = ?`, privateID); err != nil {
		t.Fatal(err)
	}
	closedID := createTestNode(t, f.db, owner.ID, "Closed Sense", "closed-sense", "open")

	past := time.Now().Add(-2 * time.Hour).UTC().Format("2006-01-02T15:04:05.000Z")
	seedExpired := func(nodeID string) string {
		id := auth.NewUUIDv7()
		if _, err := f.db.Exec(
			`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, proposal_type, duration_hours, created_at, updated_at, voting_ends_at, sense_check)
			 VALUES (?, ?, ?, 'Expired question', '', 'open', 'sounding', 'other', 24, '2026-08-01T10:00:00.000Z', '2026-08-01T10:00:00.000Z', ?, 1)`,
			id, nodeID, owner.ID, past,
		); err != nil {
			t.Fatalf("seed expired sense check: %v", err)
		}
		return id
	}
	privProp := seedExpired(privateID)
	closedProp := seedExpired(closedID)

	for _, tc := range []struct {
		slug   string
		propID string
	}{
		{"private-sense", privProp},
		{"closed-sense", closedProp},
	} {
		w := getProposalsFeed(t, f.db, tc.slug, nil)
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s: got %d, want 404", tc.slug, w.Code)
		}
		var status, state string
		if err := f.db.QueryRow(`SELECT status, state FROM proposals WHERE id = ?`, tc.propID).Scan(&status, &state); err != nil {
			t.Fatal(err)
		}
		if status != "open" || state != "sounding" {
			t.Errorf("%s: sense check mutated to status=%q state=%q on 404 feed request", tc.slug, status, state)
		}
	}
}
