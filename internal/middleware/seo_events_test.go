package middleware

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	patchwork "github.com/patchwork-toolkit/patchwork"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// A filtered events list is a link people post (#507). Its preview names the
// list, and only with what the server can vouch for.

func TestEventsListPreviewNamesTheList(t *testing.T) {
	known := map[string]bool{"live-music": true, "folk": true, "jazz": true}
	exists := func(name string) bool { return known[name] }

	cases := []struct {
		query     string
		my        bool
		title     string
		canonical string
	}{
		{"", false, "Events", ""},
		{"", true, "My Quilt events", ""},
		{"when=today", false, "Events today", "when=today"},
		{"when=weekend&tags=live-music", false, "Events this weekend tagged live-music", "tags=live-music&when=weekend"},
		{"when=nextweek", true, "My Quilt events next week", "when=nextweek"},
		{"when=yesterday", false, "Events", ""},
		{"from=2026-12-10&to=2026-12-12", false, "Events from 2026-12-10 to 2026-12-12", "from=2026-12-10&to=2026-12-12"},
		{"from=2026-12-12&to=2026-12-10", false, "Events from 2026-12-10 to 2026-12-12", "from=2026-12-10&to=2026-12-12"},
		{"from=2026-12-10&to=soon", false, "Events from 2026-12-10", "from=2026-12-10"},
		{"from=2026-02-30", false, "Events", ""},
		{"to=2026-12-12", false, "Events", ""},
		{"tags=folk,Jazz,folk", false, "Events tagged folk or jazz", "tags=folk,jazz"},
		{"tags=folk,jazz,live-music", false, "Events tagged folk, jazz or live-music", "tags=folk,jazz,live-music"},
	}
	for _, c := range cases {
		q, _ := url.ParseQuery(c.query)
		title, canonical := eventsListPreview(q, c.my, exists)
		if title != c.title || canonical != c.canonical {
			t.Errorf("%q (my=%v): got (%q, %q), want (%q, %q)", c.query, c.my, title, canonical, c.title, c.canonical)
		}
	}
}

func TestEventsListPreviewTitlesOnlyWhatTheServerVouchesFor(t *testing.T) {
	exists := func(name string) bool { return name == "folk" }

	q, _ := url.ParseQuery("tags=folk,free-crypto-giveaway&q=official+statement")
	title, canonical := eventsListPreview(q, false, exists)
	if title != "Events tagged folk" {
		t.Errorf("title = %q: a tag outside the vocabulary or search text reached the preview", title)
	}
	// The search text still rides in the canonical URL, which is where the
	// link goes rather than words shown under the quilt's name.
	if canonical != "q=official+statement&tags=folk" {
		t.Errorf("canonical = %q", canonical)
	}

	lookups := 0
	many, _ := url.ParseQuery("tags=a,b,c,d,e,f,g,h,i,j")
	eventsListPreview(many, false, func(string) bool { lookups++; return false })
	if lookups > eventsPreviewMaxTags {
		t.Errorf("looked up %d tags for one request, want at most %d", lookups, eventsPreviewMaxTags)
	}
}

func TestSEOTitlesAFilteredEventsLink(t *testing.T) {
	tmp, err := os.CreateTemp("", "patchwork-seo-test-*.db")
	if err != nil {
		t.Fatal(err)
	}
	tmp.Close()
	t.Cleanup(func() { os.Remove(tmp.Name()) })
	migrations, err := fs.Sub(patchwork.MigrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(tmp.Name(), migrations)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	if _, err := db.Exec(`INSERT INTO tags (id, name, status) VALUES ('t1', 'live-music', 'approved'), ('t2', 'pending-word', 'pending')`); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{}
	cfg.Instance.Name = "Test Quilt"
	cfg.Instance.Domain = "quilt.example"
	spa := []byte("<html><head></head><body></body></html>")
	h := SEO(db, cfg, spa)(http.NotFoundHandler())

	get := func(target string) string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", target, nil))
		return rec.Body.String()
	}

	body := get("/events?when=weekend&tags=live-music,pending-word")
	if !strings.Contains(body, `og:title" content="Events this weekend tagged live-music | Test Quilt"`) {
		t.Errorf("filtered link title missing; page head:\n%s", body)
	}
	if strings.Contains(body, "pending-word") {
		t.Error("a tag still awaiting review reached the preview")
	}
	if !strings.Contains(body, `og:url" content="https://quilt.example/events?tags=live-music&amp;when=weekend"`) {
		t.Errorf("og:url dropped the filter; page head:\n%s", body)
	}

	if body := get("/events/my?when=today"); !strings.Contains(body, `content="My Quilt events today | Test Quilt"`) {
		t.Errorf("My Quilt link title missing; page head:\n%s", body)
	}
}
