package handler_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// A person's links are hrefs on a public page, as a patch's are
// (docs/adr/2026-12-06-a-short-domain-is-a-way-in.md), and until this they
// were stored exactly as sent: PATCH /api/v1/auth/me took `javascript:` and
// the profile page rendered it. These pin the patch rule on the person:
// http(s) only on write, nothing else on read, and a refused list writes
// nothing at all.

func TestProfileLinksAreHTTPOnly(t *testing.T) {
	db := setupTestDB(t)
	u, token := createTestUser(t, db, "pl-owner", "member")

	patch := func(body any) (int, string) {
		r := authedRequest("PATCH", "/api/v1/auth/me", body, token)
		w := serveMux(t, db, "PATCH", "/api/v1/auth/me", handler.UpdateMe(db), r)
		return w.Code, w.Body.String()
	}
	stored := func() string {
		var links string
		if err := db.QueryRow("SELECT COALESCE(links,'') FROM users WHERE id = ?", u.ID).Scan(&links); err != nil {
			t.Fatal(err)
		}
		return links
	}
	displayName := func() string {
		var name string
		if err := db.QueryRow("SELECT COALESCE(display_name,'') FROM users WHERE id = ?", u.ID).Scan(&name); err != nil {
			t.Fatal(err)
		}
		return name
	}

	before := displayName()
	for _, bad := range []string{"javascript:alert(1)", "data:text/html,<script>alert(1)</script>", "mailto:a@example.com"} {
		code, body := patch(map[string]any{
			"display_name": "Changed with a bad link",
			"links":        []map[string]string{{"url": bad, "label": "Click"}},
		})
		if code != http.StatusBadRequest {
			t.Errorf("%q: expected 400, got %d: %s", bad, code, body)
		}
		if strings.Contains(stored(), "alert") || strings.Contains(stored(), "mailto") {
			t.Errorf("%q reached the row: %s", bad, stored())
		}
	}
	// Checked before anything is written: the name sent beside a refused
	// list is not saved either.
	if got := displayName(); got != before {
		t.Errorf("a refused request must write nothing, display_name became %q", got)
	}

	// The way people type an address: no scheme. It gains https://, an
	// entry with no address is dropped, and the label is trimmed.
	code, body := patch(map[string]any{"links": []map[string]string{
		{"url": "example.com/me", "label": "  Site  "},
		{"url": "   ", "label": "empty"},
	}})
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", code, body)
	}
	if got := stored(); got != `[{"url":"https://example.com/me","label":"Site"}]` {
		t.Errorf("stored links = %s", got)
	}

	tooMany := make([]map[string]string, 21)
	for i := range tooMany {
		tooMany[i] = map[string]string{"url": "https://example.com"}
	}
	if code, body := patch(map[string]any{"links": tooMany}); code != http.StatusBadRequest || !strings.Contains(body, "a profile can have at most 20 links") {
		t.Errorf("21 links: expected a 400 naming a profile, got %d: %s", code, body)
	}
}

// Rows written before the check may hold anything. They are left out of
// every response rather than rewritten, exactly as a patch's are.
func TestOldProfileLinksNeverReachAResponse(t *testing.T) {
	db := setupTestDB(t)
	u, token := createTestUser(t, db, "pl-old", "member")
	if _, err := db.Exec(
		`UPDATE users SET links = ? WHERE id = ?`,
		`[{"url":"javascript:alert(1)","label":"Old"},{"url":"https://example.com","label":"Fine"}]`, u.ID,
	); err != nil {
		t.Fatal(err)
	}

	r := authedRequest("GET", "/api/v1/users/pl-old", nil, "")
	w := serveOptionalMux(t, db, "GET", "/api/v1/users/{username}", handler.GetUserProfile(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("profile: %d %s", w.Code, w.Body.String())
	}
	if body := w.Body.String(); strings.Contains(body, "javascript:") || !strings.Contains(body, "https://example.com") {
		t.Errorf("public profile must drop the old link and keep the good one: %s", body)
	}

	r = authedRequest("GET", "/api/v1/auth/me", nil, token)
	w = serveMux(t, db, "GET", "/api/v1/auth/me", handler.Me(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("auth/me: %d %s", w.Code, w.Body.String())
	}
	if body := w.Body.String(); strings.Contains(body, "javascript:") {
		t.Errorf("auth/me must drop the old link too, or the settings form sends it back: %s", body)
	}
}
