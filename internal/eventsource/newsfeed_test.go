package eventsource

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/safehttp"
)

// docs/adr/2026-12-08-a-news-feed-points-at-its-calendar.md

func TestNewsFeedSite(t *testing.T) {
	const feed = "https://venue.example/events/feed/"
	cases := []struct {
		name     string
		body     string
		wantSite string
		wantFeed bool
	}{
		{
			name: "RSS 2.0 with atom self link before its own",
			body: `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom"><channel>
<title>Shows &amp; more &mdash; The Venue</title>
<atom:link href="https://venue.example/events/feed/" rel="self" type="application/rss+xml" />
<link>https://venue.example/events/</link>
<item><title>Opening night</title><pubDate>Mon, 07 Dec 2026 12:00:00 +0000</pubDate></item>
</channel></rss>`,
			wantSite: "https://venue.example/events/",
			wantFeed: true,
		},
		{
			name: "RSS 1.0",
			body: `<?xml version="1.0"?>
<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns="http://purl.org/rss/1.0/">
<channel rdf:about="https://venue.example/feed.rdf"><title>Venue</title><link>https://venue.example/</link></channel>
</rdf:RDF>`,
			wantSite: "https://venue.example/",
			wantFeed: true,
		},
		{
			name: "Atom skips self and takes alternate",
			body: `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom"><title>Venue</title>
<link rel="self" href="https://venue.example/events/feed/"/>
<link rel="alternate" type="text/html" href="https://venue.example/calendar"/>
</feed>`,
			wantSite: "https://venue.example/calendar",
			wantFeed: true,
		},
		{
			name:     "a relative link resolves against the feed",
			body:     `<rss version="2.0"><channel><link>/events/</link></channel></rss>`,
			wantSite: "https://venue.example/events/",
			wantFeed: true,
		},
		{
			name:     "a feed naming only itself names no site",
			body:     `<rss version="2.0"><channel><link>https://venue.example/events/feed/</link></channel></rss>`,
			wantFeed: true,
		},
		{
			name:     "a link that is not http(s) is no site",
			body:     `<rss version="2.0"><channel><link>javascript:alert(1)</link></channel></rss>`,
			wantFeed: true,
		},
		{
			name: "an HTML page is not a feed",
			body: `<!doctype html><html><head><link rel="alternate" type="application/rss+xml" href="/feed/"></head><body></body></html>`,
		},
		{
			name: "an ICS document is not a feed",
			body: "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nEND:VCALENDAR\r\n",
		},
		{
			name: "nothing is not a feed",
			body: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			site, isFeed := newsFeedSite(feed, []byte(c.body))
			if isFeed != c.wantFeed || site != c.wantSite {
				t.Errorf("got (%q, %v), want (%q, %v)", site, isFeed, c.wantSite, c.wantFeed)
			}
		})
	}
}

// newsFeedVenue serves a Squarespace events collection that also publishes
// an RSS feed of itself, which is what Squarespace does: the feed is at
// ?format=rss and names the collection's page as its link.
func newsFeedVenue(t *testing.T, siteHasCalendar bool) *httptest.Server {
	t.Helper()
	now := time.Now().UTC()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("format") {
		case "rss":
			w.Header().Set("Content-Type", "application/rss+xml")
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel>` +
				`<title>Events</title><link>` + srv.URL + `/events</link>` +
				`<item><title>Big Show</title><pubDate>Mon, 07 Dec 2026 12:00:00 +0000</pubDate></item>` +
				`</channel></rss>`))
		case "json":
			if !siteHasCalendar {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(ssFixture(now)))
		default:
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<!doctype html><html><body>events</body></html>"))
		}
	}))
	t.Cleanup(srv.Close)
	prev := safehttp.SetAllowPrivateAddresses(true)
	t.Cleanup(func() { safehttp.SetAllowPrivateAddresses(prev) })
	return srv
}

// A pasted news feed is followed to its site, the site's calendar is read,
// and the site becomes the source's address — so the admin sees what is
// actually fetched, and later syncs go straight to it.
func TestSync_NewsFeedIsFollowedToItsSitesCalendar(t *testing.T) {
	db := setupTestDB(t)
	srv := newsFeedVenue(t, true)
	sourceID := seedSource(t, db, srv.URL+"/events?format=rss")

	if err := Sync(context.Background(), db, nil, sourceID); err != nil {
		t.Fatalf("sync: %v", err)
	}
	var typ, url string
	if err := db.QueryRow(`SELECT type, url FROM event_sources WHERE id = ?`, sourceID).Scan(&typ, &url); err != nil {
		t.Fatal(err)
	}
	if typ != "squarespace" || url != srv.URL+"/events" {
		t.Errorf("source after following the feed: type=%q url=%q, want squarespace and %s/events", typ, url, srv.URL)
	}
	if n := countEvents(t, db, sourceID); n != 3 {
		t.Errorf("imported events: %d, want 3", n)
	}
	if status, lastError := sourceState(t, db, sourceID); status != "ok" || lastError != nil {
		t.Errorf("source state: %s / %v", status, lastError)
	}

	// The second sync reads the site by its detected type and changes nothing.
	if err := Sync(context.Background(), db, nil, sourceID); err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if n := countEvents(t, db, sourceID); n != 3 {
		t.Errorf("second sync changed the set: %d", n)
	}
}

// A news feed whose site has no calendar says what it is, rather than
// reporting the ICS parse failure, and nothing about the source moves.
func TestSync_NewsFeedWithoutACalendarSaysSo(t *testing.T) {
	db := setupTestDB(t)
	srv := newsFeedVenue(t, false)
	feedURL := srv.URL + "/events?format=rss"
	sourceID := seedSource(t, db, feedURL)

	err := Sync(context.Background(), db, nil, sourceID)
	var newsFeed *NewsFeedError
	if !errors.As(err, &newsFeed) || newsFeed.Site != srv.URL+"/events" {
		t.Fatalf("error: %v, want a NewsFeedError naming %s/events", err, srv.URL)
	}
	status, lastError := sourceState(t, db, sourceID)
	if status != "error" || lastError == nil || !strings.Contains(*lastError, "news feed (RSS or Atom), not a calendar") {
		t.Errorf("source state: %s / %v", status, lastError)
	}
	var typ, url string
	if err := db.QueryRow(`SELECT type, url FROM event_sources WHERE id = ?`, sourceID).Scan(&typ, &url); err != nil {
		t.Fatal(err)
	}
	if typ != "ics" || url != feedURL {
		t.Errorf("a failed follow moved the source: type=%q url=%q", typ, url)
	}
}

// Following a feed to a site the patch already reads would make two rows
// claim one address. The sync says so and leaves both alone.
func TestSync_NewsFeedToAnAlreadyAttachedSite(t *testing.T) {
	db := setupTestDB(t)
	srv := newsFeedVenue(t, true)
	feedURL := srv.URL + "/events?format=rss"
	sourceID := seedSource(t, db, feedURL)

	var nodeID, userID string
	if err := db.QueryRow(`SELECT node_id, added_by FROM event_sources WHERE id = ?`, sourceID).Scan(&nodeID, &userID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO event_sources (id, node_id, type, url, added_by) VALUES (?, ?, 'squarespace', ?, ?)`,
		auth.NewUUIDv7(), nodeID, srv.URL+"/events", userID,
	); err != nil {
		t.Fatalf("seed the site's own source: %v", err)
	}

	err := Sync(context.Background(), db, nil, sourceID)
	if err == nil || !strings.Contains(err.Error(), "already attached to this patch") {
		t.Fatalf("error: %v, want the already-attached message", err)
	}
	if n := countEvents(t, db, sourceID); n != 0 {
		t.Errorf("events imported under the duplicate: %d, want 0", n)
	}
	var url string
	if err := db.QueryRow(`SELECT url FROM event_sources WHERE id = ?`, sourceID).Scan(&url); err != nil {
		t.Fatal(err)
	}
	if url != feedURL {
		t.Errorf("url moved: %q", url)
	}
}

// The suggestion probe answers the address worth keeping.
func TestProbe_AnswersTheSiteANewsFeedPointedAt(t *testing.T) {
	srv := newsFeedVenue(t, true)
	n, resolved, err := Probe(context.Background(), srv.URL+"/events?format=rss")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if resolved != srv.URL+"/events" || n != 2 {
		t.Errorf("probe: count=%d url=%q, want 2 and %s/events", n, resolved, srv.URL)
	}
}
