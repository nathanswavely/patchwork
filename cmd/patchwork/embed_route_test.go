package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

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

// A patch can change its address and every old one keeps leading to it
// (docs/adr/2026-12-07-a-patch-can-change-its-address.md). That is done once,
// by middleware.RetiredSlugs, for the path prefixes it knows, so a {slug}
// route registered anywhere else would 404 a renamed patch while every other
// page worked. The embed route was the first to land outside them.
func TestEverySlugRouteFollowsARename(t *testing.T) {
	f := newRouteFixture(t)
	prefixes := middleware.SlugPathPrefixes()
	for _, rt := range f.routes {
		if !strings.Contains(rt.Pattern, "{slug}") {
			continue
		}
		covered := false
		for _, p := range prefixes {
			if strings.HasPrefix(rt.Pattern, p+"{slug}") {
				covered = true
				break
			}
		}
		if !covered {
			t.Errorf("%s %s takes {slug} outside every prefix middleware.RetiredSlugs rewrites, so a renamed patch's old address 404s there; add its prefix to slugPathPrefixes", rt.Method, rt.Pattern)
		}
	}
}

// TestNoFramingWrapsSPAAndLeavesEmbedFrameable verifies that wiring
// middleware.NoFraming around the SPA applies the SPA CSP (including
// script-src 'self' and frame-ancestors 'none') to SPA pages and /theme-init.js
// while leaving /embed/* untouched with its own frameable CSP and no
// X-Frame-Options header.
func TestNoFramingWrapsSPAAndLeavesEmbedFrameable(t *testing.T) {
	db := routesTestDB(t)
	cfg := fixtureConfig()

	spaHTML := []byte(`<!doctype html><html><head><script src="/theme-init.js"></script></head><body></body></html>`)
	distFS := fstest.MapFS{
		"index.html":    {Data: spaHTML},
		"theme-init.js": {Data: []byte("(function(){})();\n")},
	}
	spa := middleware.NoFraming(middleware.SEO(db, cfg, spaHTML)(spaHandler{fs: http.FS(distFS)}))
	mux, _ := buildRoutes(serverDeps{db: db, cfg: cfg, spa: spa, assets: distFS})

	// SPA route gets the full SPA CSP and framing denial.
	spaRec := httptest.NewRecorder()
	mux.ServeHTTP(spaRec, httptest.NewRequest("GET", "/patches/the-selvage", nil))
	if spaRec.Code != http.StatusOK {
		t.Fatalf("SPA route status = %d, want 200", spaRec.Code)
	}
	if got := spaRec.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("SPA X-Frame-Options = %q, want DENY", got)
	}
	if got := spaRec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("SPA X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := spaRec.Header().Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
		t.Errorf("SPA Referrer-Policy = %q, want strict-origin-when-cross-origin", got)
	}
	spaCSP := spaRec.Header().Get("Content-Security-Policy")
	for _, want := range []string{"script-src 'self'", "worker-src 'self'", "object-src 'none'", "base-uri 'none'", "frame-ancestors 'none'"} {
		if !strings.Contains(spaCSP, want) {
			t.Errorf("SPA CSP missing %q: %q", want, spaCSP)
		}
	}

	// /theme-init.js is served verbatim as JavaScript (not rewritten by SEO or
	// fallen back to index.html) and carries nosniff.
	jsRec := httptest.NewRecorder()
	mux.ServeHTTP(jsRec, httptest.NewRequest("GET", "/theme-init.js", nil))
	if jsRec.Code != http.StatusOK {
		t.Fatalf("/theme-init.js status = %d, want 200", jsRec.Code)
	}
	if ct := jsRec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Errorf("/theme-init.js Content-Type = %q, want javascript MIME type", ct)
	}
	if got := jsRec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("/theme-init.js X-Content-Type-Options = %q, want nosniff", got)
	}
	if !strings.Contains(jsRec.Body.String(), "(function(){})();") {
		t.Errorf("/theme-init.js body = %q, want script content", jsRec.Body.String())
	}

	// /embed/* is outside the SPA and must stay frameable with its own CSP.
	embedRec := httptest.NewRecorder()
	mux.ServeHTTP(embedRec, httptest.NewRequest("GET", "/embed/patches/the-selvage/events", nil))
	if got := embedRec.Header().Get("X-Frame-Options"); got != "" {
		t.Errorf("embed X-Frame-Options = %q, want empty", got)
	}
	if got := embedRec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("embed Referrer-Policy = %q, want no-referrer", got)
	}
	embedCSP := embedRec.Header().Get("Content-Security-Policy")
	if !strings.Contains(embedCSP, "frame-ancestors *") || !strings.Contains(embedCSP, "default-src 'none'") {
		t.Errorf("embed CSP = %q, want frame-ancestors * and default-src 'none'", embedCSP)
	}
	if strings.Contains(embedCSP, "script-src") {
		t.Errorf("embed CSP must not inherit SPA script-src: %q", embedCSP)
	}
}
