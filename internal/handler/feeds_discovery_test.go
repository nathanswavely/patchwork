package handler_test

import (
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// The quilt and tag feeds
// (docs/adr/2026-12-04-a-tag-and-the-quilt-keep-a-calendar.md) are the
// public events list as a signed-out reader gets it. These tests hold them
// to that list rather than to a second statement of the rules.

var icsSummary = regexp.MustCompile(`(?m)^SUMMARY:(.*)\r?$`)
var icsUID = regexp.MustCompile(`(?m)^UID:(.*)\r?$`)

func icsField(re *regexp.Regexp, body string) []string {
	unfolded := strings.ReplaceAll(body, "\r\n ", "")
	var out []string
	for _, m := range re.FindAllStringSubmatch(unfolded, -1) {
		out = append(out, strings.TrimSpace(m[1]))
	}
	sort.Strings(out)
	return out
}

func getFeed(t *testing.T, pattern, path string, h http.HandlerFunc) (int, string) {
	t.Helper()
	w := servePublicMux(t, "GET", pattern, h, authedRequest("GET", path, nil, ""))
	return w.Code, w.Body.String()
}

func setEventVisibility(t *testing.T, db *database.DB, id, visibility string) {
	t.Helper()
	if _, err := db.Exec(`UPDATE events SET visibility = ? WHERE id = ?`, visibility, id); err != nil {
		t.Fatal(err)
	}
}

func confirmFeedLink(t *testing.T, db *database.DB, eventID, nodeID, by string) {
	t.Helper()
	if _, err := db.Exec(
		`INSERT INTO event_links (id, event_id, node_id, status, initiated_by, requested_by, confirmed_at)
		 VALUES (?, ?, ?, 'confirmed', 'owner', ?, '2026-01-01T00:00:00Z')`,
		auth.NewUUIDv7(), eventID, nodeID, by,
	); err != nil {
		t.Fatal(err)
	}
}

type discoveryFixture struct {
	db      *database.DB
	adminID string
	venue   string // public, tagged music
	gallery string // public, untagged
	hidden  string // private, tagged music
	musicID string
}

func setupDiscoveryFixture(t *testing.T) discoveryFixture {
	t.Helper()
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "discoadmin", "member")
	f := discoveryFixture{db: db, adminID: admin.ID}
	f.venue = createTestNode(t, db, admin.ID, "Music Venue", "music-venue", "open")
	f.gallery = createTestNode(t, db, admin.ID, "Gallery", "gallery", "open")
	f.hidden = createTestNode(t, db, admin.ID, "Hidden Club", "hidden-club", "open")
	if _, err := db.Exec(`UPDATE nodes SET visibility = 'private' WHERE id = ?`, f.hidden); err != nil {
		t.Fatal(err)
	}
	f.musicID = createTestTag(t, db, "music")
	attachTestTag(t, db, f.venue, f.musicID)
	attachTestTag(t, db, f.hidden, f.musicID)

	future := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	seedEvent(t, db, f.venue, admin.ID, "Venue Public", future)
	setEventVisibility(t, db, seedEvent(t, db, f.venue, admin.ID, "Venue Members", future), "members")
	// The followers tier with the patch's ceiling left open: still nobody's
	// to read without a relationship, so still not in a feed with no reader.
	setEventVisibility(t, db, seedEvent(t, db, f.venue, admin.ID, "Venue Followers", future), "followers")
	pending := seedEvent(t, db, f.venue, admin.ID, "Venue Pending", future)
	if _, err := db.Exec(`UPDATE events SET status = 'pending_review' WHERE id = ?`, pending); err != nil {
		t.Fatal(err)
	}
	seedEvent(t, db, f.gallery, admin.ID, "Gallery Public", future)
	seedEvent(t, db, f.hidden, admin.ID, "Hidden Public", future)
	return f
}

// anonymousListTitles is GET /api/v1/events as a signed-out reader gets it.
func anonymousListTitles(t *testing.T, db *database.DB) []string {
	t.Helper()
	w := servePublicMux(t, "GET", "/api/v1/events", handler.ListEvents(db),
		authedRequest("GET", "/api/v1/events?limit=100", nil, ""))
	var resp struct {
		Items []struct {
			Title string `json:"title"`
		} `json:"items"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, e := range resp.Items {
		titles = append(titles, e.Title)
	}
	sort.Strings(titles)
	return titles
}

func TestQuiltFeedIsTheSignedOutEventsList(t *testing.T) {
	f := setupDiscoveryFixture(t)
	cfg := feedTestConfig()

	code, body := getFeed(t, "/api/v1/events.ics", "/api/v1/events.ics", handler.QuiltICSFeed(f.db, cfg))
	if code != http.StatusOK {
		t.Fatalf("quilt ics: %d %s", code, body)
	}
	got := icsField(icsSummary, body)
	want := []string{"Gallery Public", "Venue Public"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("quilt feed carries %v, want %v", got, want)
	}
	if list := anonymousListTitles(t, f.db); strings.Join(got, "|") != strings.Join(list, "|") {
		t.Errorf("quilt feed %v differs from the signed-out events list %v", got, list)
	}

	code, body = getFeed(t, "/api/v1/events.rss", "/api/v1/events.rss", handler.QuiltRSSFeed(f.db, cfg))
	if code != http.StatusOK || !strings.Contains(body, "Venue Public") || strings.Contains(body, "Hidden Public") ||
		strings.Contains(body, "Venue Members") {
		t.Errorf("quilt rss: %d\n%s", code, body)
	}
}

func TestTagFeedCarriesOnlyPublicPatchesWearingTheTag(t *testing.T) {
	f := setupDiscoveryFixture(t)
	cfg := feedTestConfig()

	code, body := getFeed(t, "/api/v1/tags/{name}/events.ics", "/api/v1/tags/music/events.ics", handler.TagICSFeed(f.db, cfg))
	if code != http.StatusOK {
		t.Fatalf("tag ics: %d %s", code, body)
	}
	// Not the members or followers tier, not a pending event, not the
	// gallery (untagged), and not the private club, which wears the tag.
	if got := icsField(icsSummary, body); strings.Join(got, "|") != "Venue Public" {
		t.Errorf("tag feed carries %v, want [Venue Public]", got)
	}
	if !strings.Contains(body, "Test Quilt: music") {
		t.Errorf("tag feed calendar name:\n%s", body)
	}

	// The path takes the tag as anyone might type it.
	if code, _ := getFeed(t, "/api/v1/tags/{name}/events.ics", "/api/v1/tags/Music/events.ics", handler.TagICSFeed(f.db, cfg)); code != http.StatusOK {
		t.Errorf("a differently cased tag: %d", code)
	}

	code, body = getFeed(t, "/api/v1/tags/{name}/events.rss", "/api/v1/tags/music/events.rss", handler.TagRSSFeed(f.db, cfg))
	if code != http.StatusOK || !strings.Contains(body, "Venue Public") || strings.Contains(body, "Gallery Public") {
		t.Errorf("tag rss: %d\n%s", code, body)
	}
}

func TestTagFeedOfAWordThatIsNotVocabularyIs404(t *testing.T) {
	f := setupDiscoveryFixture(t)
	cfg := feedTestConfig()

	pending := createTestTag(t, f.db, "noise")
	rejected := createTestTag(t, f.db, "drone")
	if _, err := f.db.Exec(`UPDATE tags SET status = 'pending' WHERE id = ?`, pending); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE tags SET status = 'rejected' WHERE id = ?`, rejected); err != nil {
		t.Fatal(err)
	}
	// Worn by a public patch with a public event, so a 404 is the status
	// talking and not an empty result.
	attachTestTag(t, f.db, f.venue, pending)
	attachTestTag(t, f.db, f.venue, rejected)

	for _, name := range []string{"noise", "drone", "never-used", "%20"} {
		for _, ext := range []string{"ics", "rss"} {
			h := handler.TagICSFeed(f.db, cfg)
			if ext == "rss" {
				h = handler.TagRSSFeed(f.db, cfg)
			}
			code, _ := getFeed(t, "/api/v1/tags/{name}/events."+ext, "/api/v1/tags/"+name+"/events."+ext, h)
			if code != http.StatusNotFound {
				t.Errorf("tag %q .%s: got %d, want 404", name, ext, code)
			}
		}
	}

	// An approved word nobody wears yet is a valid, empty calendar.
	createTestTag(t, f.db, "poetry")
	code, body := getFeed(t, "/api/v1/tags/{name}/events.ics", "/api/v1/tags/poetry/events.ics", handler.TagICSFeed(f.db, cfg))
	if code != http.StatusOK || !strings.Contains(body, "BEGIN:VCALENDAR") {
		t.Errorf("approved, unworn tag: %d %q", code, body)
	}
}

// A tag feed is the union of the tagged patches' own feeds, so a gig a
// tagged band co-hosts at an untagged venue is on it, but only through a
// co-host that discovery itself lists.
func TestTagFeedCarriesCoHostedEventsThroughPublicPatchesOnly(t *testing.T) {
	f := setupDiscoveryFixture(t)
	cfg := feedTestConfig()
	future := time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339)

	band := createTestNode(t, f.db, f.adminID, "Band", "band", "open")
	attachTestTag(t, f.db, band, f.musicID)
	viaBand := seedEvent(t, f.db, f.gallery, f.adminID, "Gallery With Band", future)
	confirmFeedLink(t, f.db, viaBand, band, f.adminID)

	// The private club wears the tag too; its link must not carry the
	// gallery's event into the music feed.
	viaHidden := seedEvent(t, f.db, f.gallery, f.adminID, "Gallery With Hidden Club", future)
	confirmFeedLink(t, f.db, viaHidden, f.hidden, f.adminID)

	// And a co-hosted event that is not public stays out, link or no link.
	membersOnly := seedEvent(t, f.db, f.gallery, f.adminID, "Gallery Members With Band", future)
	setEventVisibility(t, f.db, membersOnly, "members")
	confirmFeedLink(t, f.db, membersOnly, band, f.adminID)

	_, body := getFeed(t, "/api/v1/tags/{name}/events.ics", "/api/v1/tags/music/events.ics", handler.TagICSFeed(f.db, cfg))
	got := strings.Join(icsField(icsSummary, body), "|")
	if got != "Gallery With Band|Venue Public" {
		t.Errorf("tag feed carries %q, want Gallery With Band|Venue Public", got)
	}
}

// One event, one calendar entry, however it was subscribed to.
func TestDiscoveryFeedsShareThePatchFeedsUIDs(t *testing.T) {
	f := setupDiscoveryFixture(t)
	cfg := feedTestConfig()

	_, patchBody := getFeed(t, "/api/v1/nodes/{slug}/events.ics", "/api/v1/nodes/music-venue/events.ics", handler.NodeICSFeed(f.db, cfg))
	_, tagBody := getFeed(t, "/api/v1/tags/{name}/events.ics", "/api/v1/tags/music/events.ics", handler.TagICSFeed(f.db, cfg))
	_, quiltBody := getFeed(t, "/api/v1/events.ics", "/api/v1/events.ics", handler.QuiltICSFeed(f.db, cfg))

	patchUIDs := icsField(icsUID, patchBody)
	if len(patchUIDs) != 1 {
		t.Fatalf("patch feed UIDs: %v", patchUIDs)
	}
	if tag := icsField(icsUID, tagBody); strings.Join(tag, "|") != patchUIDs[0] {
		t.Errorf("tag feed UIDs %v, patch feed %v", tag, patchUIDs)
	}
	if quilt := icsField(icsUID, quiltBody); !strings.Contains(strings.Join(quilt, "|"), patchUIDs[0]) {
		t.Errorf("quilt feed UIDs %v do not include the patch feed's %v", quilt, patchUIDs)
	}

	_, patchRSS := getFeed(t, "/api/v1/nodes/{slug}/events.rss", "/api/v1/nodes/music-venue/events.rss", handler.NodeRSSFeed(f.db, cfg))
	_, tagRSS := getFeed(t, "/api/v1/tags/{name}/events.rss", "/api/v1/tags/music/events.rss", handler.TagRSSFeed(f.db, cfg))
	guid := "<guid>" + patchUIDs[0] + "</guid>"
	if !strings.Contains(patchRSS, guid) || !strings.Contains(tagRSS, guid) {
		t.Errorf("RSS GUID %s missing from patch or tag feed", guid)
	}
}

// The quilt's lining policy reaches a feed; nobody's personal switch can,
// because a feed has nobody signed in. A patch declaring AI work stays in
// for the same reason: there is no quilt-wide filter for it to obey.
func TestDiscoveryFeedsFollowTheQuiltsLiningPolicy(t *testing.T) {
	f := setupDiscoveryFixture(t)
	cfg := feedTestConfig()

	handler.CreateDefaultLining(f.db, f.venue, f.adminID)
	if _, err := f.db.Exec(`UPDATE governance_docs SET body = 'our own rules', version = 3 WHERE node_id = ? AND kind = 'lining'`, f.venue); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE nodes SET ai_work = 1 WHERE id = ?`, f.gallery); err != nil {
		t.Fatal(err)
	}

	_, body := getFeed(t, "/api/v1/events.ics", "/api/v1/events.ics", handler.QuiltICSFeed(f.db, cfg))
	if got := strings.Join(icsField(icsSummary, body), "|"); got != "Gallery Public|Venue Public" {
		t.Errorf("policy off: quilt feed carries %q", got)
	}

	if err := settings.Set(f.db, settings.KeyHideAmendedLinings, "true"); err != nil {
		t.Fatal(err)
	}
	_, body = getFeed(t, "/api/v1/events.ics", "/api/v1/events.ics", handler.QuiltICSFeed(f.db, cfg))
	if got := strings.Join(icsField(icsSummary, body), "|"); got != "Gallery Public" {
		t.Errorf("policy on: quilt feed carries %q, want only Gallery Public", got)
	}
	if list := strings.Join(anonymousListTitles(t, f.db), "|"); list != "Gallery Public" {
		t.Errorf("policy on: the signed-out list carries %q, and the feed must agree with it", list)
	}

	// The diverged venue is hidden as a host and as a co-host.
	future := time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339)
	viaVenue := seedEvent(t, f.db, f.gallery, f.adminID, "Gallery With Venue", future)
	confirmFeedLink(t, f.db, viaVenue, f.venue, f.adminID)
	code, body := getFeed(t, "/api/v1/tags/{name}/events.ics", "/api/v1/tags/music/events.ics", handler.TagICSFeed(f.db, cfg))
	if code != http.StatusOK {
		t.Fatalf("tag feed: %d", code)
	}
	if got := icsField(icsSummary, body); len(got) != 0 {
		t.Errorf("policy on: music feed carries %v, want nothing", got)
	}
}
