package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// The events embed is drawn on other people's websites, so the visitor
// counter must never see it
// (docs/adr/2026-12-09-a-patch-shows-its-events-on-its-own-site.md). The
// counter wraps the SPA handler and nothing else, so the property is that
// the route table sends the embed's address somewhere other than the SPA,
// for a patch that exists and for one that does not.
func TestEmbedNeverReachesTheVisitorCounter(t *testing.T) {
	db := routesTestDB(t)
	f := newRouteFixture(t)

	counter := middleware.NewUsageCounter(db, func() bool { return true })
	reachedSPA := 0
	spa := counter.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reachedSPA++
		_, _ = w.Write([]byte("spa"))
	}))
	mux, _ := buildRoutes(serverDeps{db: f.db, cfg: fixtureConfig(), usage: counter, spa: spa})

	browser := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) Firefox/140.0")
		r.Header.Set("Sec-Fetch-Dest", "iframe")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}

	for _, path := range []string{
		"/embed/patches/" + f.ids["slug"] + "/events",
		"/embed/patches/nobody-has-this-slug/events",
	} {
		w := browser(path)
		if reachedSPA != 0 || strings.TrimSpace(w.Body.String()) == "spa" {
			t.Fatalf("%s was served by the SPA handler, which is the one the visitor counter wraps", path)
		}
		if w.Header().Get("Set-Cookie") != "" {
			t.Errorf("%s set a cookie", path)
		}
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors *") {
			t.Errorf("%s does not allow itself to be framed", path)
		}
	}

	counter.Flush()
	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM usage_days`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Errorf("loading the embed wrote %d visitor-count rows", rows)
	}
}
