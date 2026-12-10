package handler_test

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// The events embed (docs/adr/2026-12-09-a-patch-shows-its-events-on-its-own-site.md).
// What these pin is what the page promises a host site's visitors and what it
// refuses to say about a patch that may not be embedded.

const embedPattern = "/embed/patches/{slug}/events"

func getEmbed(t *testing.T, db *database.DB, target, token string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("GET", target, nil)
	if token != "" {
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	}
	return servePublicMux(t, "GET", embedPattern, handler.NodeEventsEmbed(db, feedTestConfig()), r)
}

func embedIn(d time.Duration) string {
	return time.Now().Add(d).UTC().Format(time.RFC3339)
}

func TestEmbed_ShowsWhatASignedOutReaderSees(t *testing.T) {
	db := setupTestDB(t)
	admin, token := createTestUser(t, db, "embedadmin", "member")
	nodeID := createTestNode(t, db, admin.ID, "Embed Hall", "embed-hall", "open")
	if _, err := db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status) VALUES (?, ?, ?, 'admin', 'active')`,
		auth.NewUUIDv7(), admin.ID, nodeID); err != nil {
		t.Fatal(err)
	}

	pub := seedEvent(t, db, nodeID, admin.ID, "Open Rehearsal", embedIn(48*time.Hour))
	if _, err := db.Exec(`UPDATE events SET location = 'The Back Room', event_url = 'https://www.tickets.example/show' WHERE id = ?`, pub); err != nil {
		t.Fatal(err)
	}
	for title, change := range map[string]string{
		"Members Night":   `visibility = 'members'`,
		"Followers Night": `visibility = 'followers'`,
		"Pending Night":   `status = 'pending_review'`,
		"Removed Night":   `removed_at = '2026-01-01T00:00:00.000Z'`,
	} {
		id := seedEvent(t, db, nodeID, admin.ID, title, embedIn(72*time.Hour))
		if _, err := db.Exec(`UPDATE events SET `+change+` WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
	}
	seedEvent(t, db, nodeID, admin.ID, "Last Week", embedIn(-7*24*time.Hour))
	bad := seedEvent(t, db, nodeID, admin.ID, "Odd Link", embedIn(96*time.Hour))
	if _, err := db.Exec(`UPDATE events SET event_url = 'javascript:alert(1)' WHERE id = ?`, bad); err != nil {
		t.Fatal(err)
	}

	w := getEmbed(t, db, "/embed/patches/embed-hall/events", "")
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{
		"Open Rehearsal", "The Back Room",
		`href="https://quilt.test/events/` + pub + `"`,
		`href="https://www.tickets.example/show"`, "details on tickets.example",
		`href="https://quilt.test/patches/embed-hall"`, "Embed Hall on Test Quilt",
		"Odd Link",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("embed is missing %q:\n%s", want, body)
		}
	}
	for _, leak := range []string{"Members Night", "Followers Night", "Pending Night", "Removed Night", "Last Week", "javascript:"} {
		if strings.Contains(body, leak) {
			t.Errorf("embed shows %q, which a signed-out reader never sees", leak)
		}
	}

	// A session changes nothing: the patch's own admin gets the same bytes.
	signedIn := getEmbed(t, db, "/embed/patches/embed-hall/events", token)
	if signedIn.Body.String() != body {
		t.Error("the embed answered a signed-in caller differently; it must never read a session")
	}
}

func TestEmbed_HeadersAndNothingThatRuns(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "embedhdr", "member")
	nodeID := createTestNode(t, db, admin.ID, "Header Hall", "header-hall", "open")
	seedEvent(t, db, nodeID, admin.ID, "A Show", embedIn(48*time.Hour))

	w := getEmbed(t, db, "/embed/patches/header-hall/events?accent=B5523A", "")
	h := w.Header()
	if got := h.Get("Set-Cookie"); got != "" {
		t.Errorf("the embed set a cookie: %q", got)
	}
	if got := h.Get("X-Frame-Options"); got != "" {
		t.Errorf("X-Frame-Options %q would stop the frame this page is for", got)
	}
	csp := h.Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "font-src 'self'", "frame-ancestors *", "base-uri 'none'", "form-action 'none'", "sandbox allow-popups allow-popups-to-escape-sandbox"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP lacks %q: %s", want, csp)
		}
	}
	for _, never := range []string{"script-src", "unsafe-inline", "allow-scripts", "allow-same-origin", "connect-src", "img-src"} {
		if strings.Contains(csp, never) {
			t.Errorf("CSP opens %q: %s", never, csp)
		}
	}
	if h.Get("Referrer-Policy") != "no-referrer" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("referrer policy %q, content type options %q", h.Get("Referrer-Policy"), h.Get("X-Content-Type-Options"))
	}
	if h.Get("Cache-Control") != "public, max-age=300" {
		t.Errorf("cache control: %q", h.Get("Cache-Control"))
	}
	if !strings.HasPrefix(h.Get("Content-Type"), "text/html") {
		t.Errorf("content type: %q", h.Get("Content-Type"))
	}

	body := w.Body.String()
	// The stylesheet the CSP names is the one in the page.
	m := regexp.MustCompile(`(?s)<style>(.*?)</style>`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no stylesheet in the page")
	}
	sum := sha256.Sum256([]byte(m[1]))
	if want := "style-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"; !strings.Contains(csp, want) {
		t.Errorf("CSP does not carry the page's style hash %s: %s", want, csp)
	}
	if !strings.Contains(m[1], "--acc:#b5523a") {
		t.Errorf("accent not applied: %s", m[1])
	}
	lower := strings.ToLower(body)
	for _, never := range []string{"<script", "<form", "<img", "<iframe", "<link", "<input", "<button", " style=", "onclick", "onload", "/api/", "border-left"} {
		if strings.Contains(lower, never) {
			t.Errorf("the embed carries %q; it is markup and one stylesheet", never)
		}
	}
	// Every link leaves the frame.
	links := regexp.MustCompile(`<a [^>]*>`).FindAllString(body, -1)
	if len(links) == 0 {
		t.Fatal("no links in the page")
	}
	for _, a := range links {
		if !strings.Contains(a, `target="_blank"`) || !strings.Contains(a, "noopener") {
			t.Errorf("link does not open a new tab safely: %s", a)
		}
	}

	etag := h.Get("ETag")
	r := httptest.NewRequest("GET", "/embed/patches/header-hall/events?accent=B5523A", nil)
	r.Header.Set("If-None-Match", etag)
	again := servePublicMux(t, "GET", embedPattern, handler.NodeEventsEmbed(db, feedTestConfig()), r)
	if etag == "" || again.Code != http.StatusNotModified {
		t.Errorf("conditional GET: etag %q, status %d", etag, again.Code)
	}
}

func TestEmbed_APatchThatMayNotBeEmbeddedIsIndistinguishableFromNone(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "embedhide", "member")
	for slug, change := range map[string]string{
		"embed-private":   `visibility = 'private'`,
		"embed-unclaimed": `status = 'unclaimed'`,
		"embed-archived":  `archived_from = status, status = 'archived'`,
		"embed-removed":   `removed_at = '2026-01-01T00:00:00.000Z'`,
	} {
		id := createTestNode(t, db, admin.ID, "Secret "+slug, slug, "open")
		seedEvent(t, db, id, admin.ID, "Secret Show", embedIn(48*time.Hour))
		if _, err := db.Exec(`UPDATE nodes SET `+change+` WHERE id = ?`, id); err != nil {
			t.Fatal(err)
		}
	}

	none := getEmbed(t, db, "/embed/patches/nobody-has-this-slug/events?limit=3&accent=B5523A", "")
	if none.Code != http.StatusNotFound {
		t.Fatalf("unknown slug: expected 404, got %d", none.Code)
	}
	if strings.Contains(none.Body.String(), "nobody-has-this-slug") {
		t.Error("the refusal echoes the slug")
	}
	if none.Header().Get("Set-Cookie") != "" || !strings.Contains(none.Header().Get("Content-Security-Policy"), "frame-ancestors *") {
		t.Error("the refusal does not carry the embed's headers")
	}
	for _, slug := range []string{"embed-private", "embed-unclaimed", "embed-archived", "embed-removed"} {
		w := getEmbed(t, db, "/embed/patches/"+slug+"/events?limit=3&accent=B5523A", "")
		if w.Code != none.Code {
			t.Errorf("%s: status %d, an unknown slug gets %d", slug, w.Code, none.Code)
		}
		if w.Body.String() != none.Body.String() {
			t.Errorf("%s: body differs from an unknown slug's:\n%s", slug, w.Body.String())
		}
		for k := range none.Header() {
			if w.Header().Get(k) != none.Header().Get(k) {
				t.Errorf("%s: header %s is %q, an unknown slug gets %q", slug, k, w.Header().Get(k), none.Header().Get(k))
			}
		}
		if len(w.Header()) != len(none.Header()) {
			t.Errorf("%s: header set differs from an unknown slug's", slug)
		}
	}
}

func TestEmbed_MovedPatchStillShowsItsEvents(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "embedmoved", "member")
	nodeID := createTestNode(t, db, admin.ID, "Moved Hall", "moved-hall", "open")
	if _, err := db.Exec(`UPDATE nodes SET moved_to = 'https://elsewhere.example/patches/moved-hall' WHERE id = ?`, nodeID); err != nil {
		t.Fatal(err)
	}
	seedEvent(t, db, nodeID, admin.ID, "Farewell Show", embedIn(48*time.Hour))
	w := getEmbed(t, db, "/embed/patches/moved-hall/events", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Farewell Show") {
		t.Errorf("moved patch: status %d\n%s", w.Code, w.Body.String())
	}
}

func TestEmbed_NoUpcomingEvents(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "embedquiet", "member")
	nodeID := createTestNode(t, db, admin.ID, "Quiet Hall", "quiet-hall", "open")
	seedEvent(t, db, nodeID, admin.ID, "Long Ago", embedIn(-72*time.Hour))
	w := getEmbed(t, db, "/embed/patches/quiet-hall/events", "")
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, "No upcoming events.") || !strings.Contains(body, "Quiet Hall on Test Quilt") {
		t.Errorf("quiet patch: status %d\n%s", w.Code, body)
	}
	if strings.Contains(body, "Long Ago") || strings.Contains(body, "More events") {
		t.Errorf("quiet patch shows a past event or offers more:\n%s", body)
	}
}

func TestEmbed_LimitMoreAndParametersThatDoNotParse(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "embedlimit", "member")
	nodeID := createTestNode(t, db, admin.ID, "Busy Hall", "busy-hall", "open")
	for i := 1; i <= 7; i++ {
		seedEvent(t, db, nodeID, admin.ID, "Night "+string(rune('A'+i-1)), embedIn(time.Duration(i)*24*time.Hour))
	}
	count := func(target string) (int, string) {
		w := getEmbed(t, db, target, "")
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status %d", target, w.Code)
		}
		return strings.Count(w.Body.String(), "<li>"), w.Body.String()
	}
	if n, body := count("/embed/patches/busy-hall/events"); n != 5 || !strings.Contains(body, `href="https://quilt.test/patches/busy-hall/events"`) {
		t.Errorf("default: %d rows, want 5 and a link to the rest\n%s", n, body)
	}
	if n, body := count("/embed/patches/busy-hall/events?limit=20"); n != 7 || strings.Contains(body, "More events") {
		t.Errorf("limit=20: %d rows, want all 7 and no more link", n)
	}
	if n, _ := count("/embed/patches/busy-hall/events?limit=2"); n != 2 {
		t.Errorf("limit=2: %d rows", n)
	}
	for _, q := range []string{"limit=0", "limit=999", "limit=abc"} {
		if n, _ := count("/embed/patches/busy-hall/events?" + q); n != 5 {
			t.Errorf("%s: %d rows, want the default 5", q, n)
		}
	}
	_, body := count("/embed/patches/busy-hall/events?theme=dark&accent=red;}body{display:none")
	if !strings.Contains(body, `data-theme="dark"`) || strings.Contains(body, "display:none") {
		t.Errorf("theme not applied, or an accent that is not six hex digits reached the stylesheet:\n%s", body)
	}
	if _, body := count("/embed/patches/busy-hall/events?theme=%3Cscript%3E"); !strings.Contains(body, `<html lang="en">`) {
		t.Error("an unknown theme reached the page")
	}
}

func TestEmbed_WallClockOfWhereItHappens(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "embedzone", "member")
	nodeID := createTestNode(t, db, admin.ID, "Zone Hall", "zone-hall", "open")
	if _, err := db.Exec(`UPDATE nodes SET timezone = 'America/New_York' WHERE id = ?`, nodeID); err != nil {
		t.Fatal(err)
	}
	ny, _ := time.LoadLocation("America/New_York")
	day := time.Now().In(ny).AddDate(0, 0, 3)
	at := func(h, m int) string {
		return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, ny).UTC().Format(time.RFC3339)
	}
	home := seedEvent(t, db, nodeID, admin.ID, "Home Show", at(19, 30))
	if _, err := db.Exec(`UPDATE events SET ends_at = ? WHERE id = ?`, at(21, 0), home); err != nil {
		t.Fatal(err)
	}
	away := seedEvent(t, db, nodeID, admin.ID, "Away Show", at(22, 0))
	if _, err := db.Exec(`UPDATE events SET timezone = 'America/Chicago' WHERE id = ?`, away); err != nil {
		t.Fatal(err)
	}
	// Under way now, with an end still to come: it stays.
	running := seedEvent(t, db, nodeID, admin.ID, "Running Now", embedIn(-time.Hour))
	if _, err := db.Exec(`UPDATE events SET ends_at = ? WHERE id = ?`, embedIn(time.Hour), running); err != nil {
		t.Fatal(err)
	}
	// Started an hour ago and names no end: it is over as far as a list knows.
	seedEvent(t, db, nodeID, admin.ID, "Started Earlier", embedIn(-time.Hour))

	body := getEmbed(t, db, "/embed/patches/zone-hall/events?limit=20", "").Body.String()
	if !strings.Contains(body, `<span class="h">7:30 PM</span>`) {
		t.Errorf("home event not at the patch's wall clock:\n%s", body)
	}
	if !regexp.MustCompile(`9:00 PM C[SD]T`).MatchString(body) {
		t.Errorf("an event in another zone should read at its own clock and name it:\n%s", body)
	}
	if !strings.Contains(body, "Running Now") || strings.Contains(body, "Started Earlier") {
		t.Errorf("an event under way with an end to come stays, one with no end does not:\n%s", body)
	}
}

func TestEmbed_CoHostedEventNamesItsOwnerAndPrivateOwnersStayOut(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "embedlink", "member")
	venue := createTestNode(t, db, admin.ID, "Link Venue", "link-venue", "open")
	band := createTestNode(t, db, admin.ID, "The Band", "the-band", "open")
	hidden := createTestNode(t, db, admin.ID, "Hidden Band", "hidden-band", "open")
	if _, err := db.Exec(`UPDATE nodes SET visibility = 'private' WHERE id = ?`, hidden); err != nil {
		t.Fatal(err)
	}
	link := func(owner, title string) {
		id := seedEvent(t, db, owner, admin.ID, title, embedIn(48*time.Hour))
		if _, err := db.Exec(`INSERT INTO event_links (id, event_id, node_id, status, initiated_by, requested_by) VALUES (?, ?, ?, 'confirmed', 'owner', ?)`,
			auth.NewUUIDv7(), id, venue, admin.ID); err != nil {
			t.Fatal(err)
		}
	}
	link(band, "Band Night")
	link(hidden, "Hidden Night")

	body := getEmbed(t, db, "/embed/patches/link-venue/events", "").Body.String()
	if !strings.Contains(body, "Band Night") || !strings.Contains(body, "With The Band") {
		t.Errorf("a confirmed co-hosted event should show and name its owner:\n%s", body)
	}
	if strings.Contains(body, "Hidden Night") || strings.Contains(body, "Hidden Band") {
		t.Errorf("a private patch's event reached the embed through a link:\n%s", body)
	}
}

func TestEmbedFont_ServedForTheSandboxedFrameAndNothingMore(t *testing.T) {
	r := httptest.NewRequest("GET", "/embed/font.woff2", nil)
	w := httptest.NewRecorder()
	handler.EmbedFont(nil)(w, r)
	if w.Code != http.StatusNotFound {
		t.Errorf("no bundle: expected 404, got %d", w.Code)
	}

	assets := fstest.MapFS{"assets/space-grotesk-latin-wght-normal-AbC123.woff2": {Data: []byte("wOF2font")}}
	w = httptest.NewRecorder()
	handler.EmbedFont(assets)(w, r)
	if w.Code != http.StatusOK || w.Body.String() != "wOF2font" {
		t.Fatalf("font: status %d, body %q", w.Code, w.Body.String())
	}
	h := w.Header()
	if h.Get("Access-Control-Allow-Origin") != "*" || h.Get("Content-Type") != "font/woff2" {
		t.Errorf("a sandboxed frame cannot use this font: %v", h)
	}
	if h.Get("Set-Cookie") != "" {
		t.Error("the font set a cookie")
	}
}

// A row says Paid only when a person said so, and says nothing otherwise:
// there is no "free" (docs/adr/2026-12-09-an-event-may-say-it-is-paid.md).
func TestEmbed_RowSaysPaidOnlyWhenSomebodySaidSo(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "embedpaid", "member")
	nodeID := createTestNode(t, db, admin.ID, "Paid Hall", "paid-hall", "open")
	paid := seedEvent(t, db, nodeID, admin.ID, "Ticketed Night", embedIn(48*time.Hour))
	if _, err := db.Exec(`UPDATE events SET admission = 'paid' WHERE id = ?`, paid); err != nil {
		t.Fatal(err)
	}
	seedEvent(t, db, nodeID, admin.ID, "Unsaid Night", embedIn(72*time.Hour))
	// A word the set does not hold is not shown as anything.
	odd := seedEvent(t, db, nodeID, admin.ID, "Odd Night", embedIn(96*time.Hour))
	if _, err := db.Exec(`UPDATE events SET admission = 'free' WHERE id = ?`, odd); err != nil {
		t.Fatal(err)
	}

	body := getEmbed(t, db, "/embed/patches/paid-hall/events", "").Body.String()
	if n := strings.Count(body, `<span class="p">Paid</span>`); n != 1 {
		t.Errorf("want exactly one Paid, on the event that said so; got %d:\n%s", n, body)
	}
	if !regexp.MustCompile(`Ticketed Night</a> <span class="p">Paid</span>`).MatchString(body) {
		t.Errorf("Paid is not beside the event that said so:\n%s", body)
	}
	if strings.Contains(strings.ToLower(strings.SplitN(body, "</style>", 2)[1]), "free") {
		t.Errorf("the embed said an event is free:\n%s", body)
	}
}
