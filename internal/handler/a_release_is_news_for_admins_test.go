package handler_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// docs/adr/2026-12-09-a-release-is-news-for-admins-and-a-page-for-everyone-else.md

// releaseSource stands in for the network and counts how often it is asked.
type releaseSource struct {
	calls   int
	version string
	err     error
}

func stubReleases(t *testing.T, running string) *releaseSource {
	t.Helper()
	src := &releaseSource{}
	restore := handler.StubReleaseSource(func(string) (*handler.ReleaseForTest, error) {
		src.calls++
		if src.err != nil {
			return nil, src.err
		}
		irreversible := true
		return &handler.ReleaseForTest{
			Version:                src.version,
			Summary:                "mentions and a name per patch",
			IrreversibleMigrations: &irreversible,
		}, nil
	})
	prev := handler.Version
	handler.Version = running
	t.Cleanup(func() {
		restore()
		handler.Version = prev
	})
	return src
}

func turnUpdateCheckOn(t *testing.T, db *database.DB) {
	t.Helper()
	if err := settings.Set(db, settings.KeyUpdateCheck, "true"); err != nil {
		t.Fatal(err)
	}
}

func updateBells(t *testing.T, db *database.DB, userID string) []string {
	t.Helper()
	rows, err := db.Query(`SELECT title FROM notifications WHERE user_id = ? AND type = 'admin.update_available' ORDER BY created_at`, userID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var titles []string
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			t.Fatal(err)
		}
		titles = append(titles, title)
	}
	return titles
}

type overviewUpdatePayload struct {
	Update struct {
		Running      string `json:"running"`
		CheckEnabled bool   `json:"check_enabled"`
		ReleasesURL  string `json:"releases_url"`
		CheckedAt    string `json:"checked_at"`
		CheckFailed  bool   `json:"check_failed"`
		Available    *struct {
			Version                string `json:"version"`
			Summary                string `json:"summary"`
			Breaking               *bool  `json:"breaking"`
			IrreversibleMigrations *bool  `json:"irreversible_migrations"`
			NotesURL               string `json:"notes_url"`
		} `json:"available"`
	} `json:"update"`
}

func overviewUpdate(t *testing.T, db *database.DB, token string) overviewUpdatePayload {
	t.Helper()
	r := authedRequest("GET", "/api/v1/admin/overview", nil, token)
	w := serveAdmin(db, "GET", "/api/v1/admin/overview", handler.AdminOverview(db, testConfig()), r)
	if w.Code != http.StatusOK {
		t.Fatalf("overview: got %d: %s", w.Code, w.Body.String())
	}
	var p overviewUpdatePayload
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// Decision 1: the server makes no outside call an operator did not choose.
func TestNothingIsFetchedWhileTheSwitchIsOff(t *testing.T) {
	db := setupTestDB(t)
	_, token := createTestUser(t, db, "boss", "admin")
	src := stubReleases(t, "v0.40.0")
	src.version = "v0.41.0"

	handler.CheckForUpdate(db, testConfig(), true)
	handler.CheckForUpdate(db, testConfig(), false)
	if src.calls != 0 {
		t.Fatalf("the release source was asked %d times with the switch off", src.calls)
	}

	// Decision 7: Overview still says what is running, and where releases
	// are published, without having asked anybody.
	p := overviewUpdate(t, db, token)
	if p.Update.Running != "v0.40.0" || p.Update.CheckEnabled || p.Update.Available != nil {
		t.Errorf("switch off: %+v", p.Update)
	}
	if p.Update.ReleasesURL != "https://github.com/nathanswavely/patchwork/releases" {
		t.Errorf("releases link: %q", p.Update.ReleasesURL)
	}
}

// Decisions 4 and 5: Overview states it, and the instance admins hear once.
func TestANewerReleaseRingsTheAdminsOnce(t *testing.T) {
	db := setupTestDB(t)
	boss, token := createTestUser(t, db, "boss", "admin")
	plain, _ := createTestUser(t, db, "plain", "member")
	handler.SetNotifier(notifications.NewNotifier(db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	src := stubReleases(t, "v0.40.0")
	src.version = "v0.41.0"
	turnUpdateCheckOn(t, db)

	handler.CheckForUpdate(db, testConfig(), true)
	handler.CheckForUpdate(db, testConfig(), true)

	if got := updateBells(t, db, boss.ID); len(got) != 1 || !strings.Contains(got[0], "v0.41.0") {
		t.Fatalf("the admin's bell: %v", got)
	}
	if got := updateBells(t, db, plain.ID); len(got) != 0 {
		t.Fatalf("a member was told about a release: %v", got)
	}

	p := overviewUpdate(t, db, token)
	a := p.Update.Available
	if a == nil || a.Version != "v0.41.0" || a.Summary == "" {
		t.Fatalf("overview does not state the release: %+v", p.Update)
	}
	if a.IrreversibleMigrations == nil || !*a.IrreversibleMigrations {
		t.Errorf("the irreversible flag should reach the page")
	}
	// The stub's file carries no breaking flag, and absence is not false
	// (docs/adr/085).
	if a.Breaking != nil {
		t.Errorf("a missing breaking flag was reported as %v", *a.Breaking)
	}
	if a.NotesURL != "https://github.com/nathanswavely/patchwork/releases/tag/v0.41.0" {
		t.Errorf("notes link: %q", a.NotesURL)
	}
}

// Decision 5: a newer release replaces an unread bell; one already read stays.
func TestANewerReleaseReplacesAnUnreadBell(t *testing.T) {
	db := setupTestDB(t)
	boss, _ := createTestUser(t, db, "boss", "admin")
	handler.SetNotifier(notifications.NewNotifier(db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	src := stubReleases(t, "v0.40.0")
	turnUpdateCheckOn(t, db)

	src.version = "v0.41.0"
	handler.CheckForUpdate(db, testConfig(), true)
	src.version = "v0.42.0"
	handler.CheckForUpdate(db, testConfig(), true)

	got := updateBells(t, db, boss.ID)
	if len(got) != 1 || !strings.Contains(got[0], "v0.42.0") {
		t.Fatalf("want one bell, for the newest release: %v", got)
	}

	if _, err := db.Exec(`UPDATE notifications SET read_at = created_at WHERE user_id = ?`, boss.ID); err != nil {
		t.Fatal(err)
	}
	src.version = "v0.43.0"
	handler.CheckForUpdate(db, testConfig(), true)
	if got := updateBells(t, db, boss.ID); len(got) != 2 {
		t.Fatalf("a bell already read should be left alone: %v", got)
	}
}

func TestTheCheckWaitsADay(t *testing.T) {
	db := setupTestDB(t)
	src := stubReleases(t, "v0.40.0")
	src.version = "v0.40.0"
	turnUpdateCheckOn(t, db)

	for i := 0; i < 5; i++ {
		handler.CheckForUpdate(db, testConfig(), false)
	}
	if src.calls != 1 {
		t.Fatalf("five sweeps inside a day asked the release source %d times", src.calls)
	}
}

func TestAFailedCheckKeepsTheLastAnswer(t *testing.T) {
	db := setupTestDB(t)
	_, token := createTestUser(t, db, "boss", "admin")
	src := stubReleases(t, "v0.40.0")
	src.version = "v0.41.0"
	turnUpdateCheckOn(t, db)

	handler.CheckForUpdate(db, testConfig(), true)
	src.err = errors.New("no route to host")
	handler.CheckForUpdate(db, testConfig(), true)

	p := overviewUpdate(t, db, token)
	if !p.Update.CheckFailed {
		t.Errorf("overview should say the last check failed")
	}
	if p.Update.Available == nil || p.Update.Available.Version != "v0.41.0" {
		t.Errorf("a source that is down has not withdrawn its release: %+v", p.Update)
	}
}

// A development build has no version to compare, and a release older than
// or equal to the one running is not news.
func TestOnlyANewerReleaseIsNews(t *testing.T) {
	for _, c := range []struct{ running, latest string }{
		{"dev", "v0.41.0"},
		{"v0.41.0", "v0.41.0"},
		{"v0.42.0", "v0.41.0"},
		{"v0.9.0", "v0.10.0-not-a-version"},
	} {
		db := setupTestDB(t)
		boss, token := createTestUser(t, db, "boss", "admin")
		handler.SetNotifier(notifications.NewNotifier(db))
		src := stubReleases(t, c.running)
		src.version = c.latest
		turnUpdateCheckOn(t, db)

		handler.CheckForUpdate(db, testConfig(), true)
		if got := updateBells(t, db, boss.ID); len(got) != 0 {
			t.Errorf("running %s, latest %s: rang %v", c.running, c.latest, got)
		}
		if p := overviewUpdate(t, db, token); p.Update.Available != nil {
			t.Errorf("running %s, latest %s: overview offers %+v", c.running, c.latest, p.Update.Available)
		}
		handler.SetNotifier(nil)
	}
	// Numbers, not strings: 0.10 is later than 0.9.
	db := setupTestDB(t)
	_, token := createTestUser(t, db, "boss", "admin")
	src := stubReleases(t, "v0.9.0")
	src.version = "v0.10.0"
	turnUpdateCheckOn(t, db)
	handler.CheckForUpdate(db, testConfig(), true)
	if p := overviewUpdate(t, db, token); p.Update.Available == nil {
		t.Errorf("v0.10.0 is newer than v0.9.0")
	}
}

// Decision 2: the request carries nothing about the instance.
func TestTheRequestSaysNothingAboutTheInstance(t *testing.T) {
	prev := handler.Version
	handler.Version = "v0.40.0"
	defer func() { handler.Version = prev }()

	req, err := handler.ReleaseRequestForTest("https://releases.example/release.json")
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != http.MethodGet || req.Body != nil || req.URL.RawQuery != "" {
		t.Errorf("want a plain GET with no query and no body: %s %s", req.Method, req.URL)
	}
	for name, values := range req.Header {
		if name != "User-Agent" && name != "Accept" {
			t.Errorf("unexpected header %s", name)
		}
		for _, v := range values {
			for _, tell := range []string{"v0.40.0", "0.40", "quilt.example.com", "Yaml Quilt"} {
				if strings.Contains(v, tell) {
					t.Errorf("header %s carries %q", name, tell)
				}
			}
		}
	}
	if got := req.Header.Get("User-Agent"); got != "Patchwork" {
		t.Errorf("user agent %q", got)
	}
}

// release.json is somebody else's input.
func TestAReleaseFileIsReadCarefully(t *testing.T) {
	for _, bad := range []string{`not json`, `{}`, `{"version":"latest"}`, `{"version":"<script>"}`} {
		if _, err := handler.ParseReleaseForTest([]byte(bad)); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	info, err := handler.ParseReleaseForTest([]byte(`{"version":"v0.41.0","summary":"` + strings.Repeat("long ", 100) + `","breaking":false}`))
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(info.Summary)) > 200 {
		t.Errorf("summary not cut: %d", len([]rune(info.Summary)))
	}
	if info.Breaking == nil || *info.Breaking || info.IrreversibleMigrations != nil {
		t.Errorf("flags: breaking %v, irreversible %v", info.Breaking, info.IrreversibleMigrations)
	}
}

// Decision 5: never an email by default, for any release.
func TestTheUpdateBellIsNeverEmailedByDefault(t *testing.T) {
	meta, ok := notifications.TypeRegistry[notifications.AdminUpdateAvailable]
	if !ok {
		t.Fatal("admin.update_available is not registered")
	}
	if meta.Priority != notifications.PriorityNormal {
		t.Errorf("priority %v: high priority is emailed by default", meta.Priority)
	}
	if meta.Audience != notifications.AudienceSiteAdmins {
		t.Errorf("audience %v: only instance admins hold the relationship that makes this theirs", meta.Audience)
	}
	src, err := os.ReadFile("update_check.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "PriorityHigh") || strings.Contains(string(src), "mail.") {
		t.Errorf("update_check.go reaches for email or high priority")
	}
}

// Turning the switch on answers on that request; turning it off forgets.
func TestTheSwitchChecksAtOnceAndForgetsWhenOff(t *testing.T) {
	db := setupTestDB(t)
	_, token := createTestUser(t, db, "boss", "admin")
	src := stubReleases(t, "v0.40.0")
	src.version = "v0.41.0"

	patch := func(on bool) {
		t.Helper()
		r := authedRequest("PATCH", "/api/v1/admin/settings", map[string]bool{"update_check": on}, token)
		w := serveAdmin(db, "PATCH", "/api/v1/admin/settings", handler.AdminUpdateSettings(db, testConfig()), r)
		if w.Code != http.StatusOK {
			t.Fatalf("PATCH update_check=%v: got %d: %s", on, w.Code, w.Body.String())
		}
	}

	patch(true)
	if src.calls != 1 {
		t.Fatalf("turning the switch on asked %d times", src.calls)
	}
	if p := overviewUpdate(t, db, token); p.Update.Available == nil || !p.Update.CheckEnabled {
		t.Fatalf("overview after turning it on: %+v", p.Update)
	}

	patch(false)
	if p := overviewUpdate(t, db, token); p.Update.Available != nil || p.Update.CheckEnabled || p.Update.CheckedAt != "" {
		t.Errorf("overview after turning it off: %+v", p.Update)
	}
	if _, ok := settings.Get(db, settings.KeyUpdateState); ok {
		t.Errorf("the last answer was kept after the switch went off")
	}

	var audits int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'admin.update_check_set'`).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 2 {
		t.Errorf("want two audit lines for the switch, got %d", audits)
	}
}

// ---- The What's new page ----

func getWhatsNew(db *database.DB) (int, map[string]interface{}) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/whats-new", handler.WhatsNewPage(db))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/whats-new", nil))
	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return w.Code, resp
}

func putWhatsNew(db *database.DB, token string, body map[string]interface{}) *httptest.ResponseRecorder {
	r := authedRequest("PUT", "/api/v1/admin/whats-new", body, token)
	return serveAdmin(db, "PUT", "/api/v1/admin/whats-new", handler.AdminSetWhatsNew(db), r)
}

func instanceSaysWhatsNew(t *testing.T, db *database.DB) bool {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/instance", handler.Instance(db, testConfig()))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/instance", nil))
	var resp struct {
		WhatsNew bool `json:"whats_new"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("instance: %v: %s", err, w.Body.String())
	}
	return resp.WhatsNew
}

// Decisions 8 and 10: one document, absent until written.
func TestWhatsNewIsAbsentUntilWritten(t *testing.T) {
	db := setupTestDB(t)
	_, admin := createTestUser(t, db, "boss", "admin")
	_, member := createTestUser(t, db, "plain", "member")

	if code, _ := getWhatsNew(db); code != http.StatusNotFound {
		t.Fatalf("a quilt that has written nothing: got %d, want 404", code)
	}
	if instanceSaysWhatsNew(t, db) {
		t.Fatalf("the footer would link to a page that is not there")
	}

	if w := putWhatsNew(db, member, map[string]interface{}{"markdown": "mine now"}); w.Code != http.StatusForbidden {
		t.Errorf("non-admin PUT: got %d, want 403", w.Code)
	}
	if w := putWhatsNew(db, admin, map[string]interface{}{"markdown": "   "}); w.Code != http.StatusBadRequest {
		t.Errorf("empty text: got %d, want 400", w.Code)
	}

	text := "## 9 December 2026\n\nYou can now pin three notices."
	if w := putWhatsNew(db, admin, map[string]interface{}{"markdown": "  " + text + "  "}); w.Code != http.StatusOK {
		t.Fatalf("PUT: got %d: %s", w.Code, w.Body.String())
	}
	code, page := getWhatsNew(db)
	if code != http.StatusOK || page["markdown"] != text {
		t.Fatalf("page not served back: %d %v", code, page)
	}
	if at, _ := page["updated_at"].(string); at == "" {
		t.Errorf("the page should say when it last changed")
	}
	if !instanceSaysWhatsNew(t, db) {
		t.Errorf("the instance payload should say the page exists")
	}

	// Decision 11: signed by the quilt. Nothing in the answer names a person.
	for key := range page {
		if key != "markdown" && key != "updated_at" && key != "ai_use" {
			t.Errorf("unexpected field %q on a page that names no author", key)
		}
	}

	r := authedRequest("DELETE", "/api/v1/admin/whats-new", nil, admin)
	if w := serveAdmin(db, "DELETE", "/api/v1/admin/whats-new", handler.AdminClearWhatsNew(db), r); w.Code != http.StatusOK {
		t.Fatalf("DELETE: got %d: %s", w.Code, w.Body.String())
	}
	if code, _ := getWhatsNew(db); code != http.StatusNotFound {
		t.Errorf("after removal: got %d, want 404", code)
	}
	if instanceSaysWhatsNew(t, db) {
		t.Errorf("the footer link should go with the page")
	}

	var sets, clears int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'admin.whats_new_set'`).Scan(&sets); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'admin.whats_new_clear'`).Scan(&clears); err != nil {
		t.Fatal(err)
	}
	if sets != 1 || clears != 1 {
		t.Errorf("audit: %d set, %d clear", sets, clears)
	}
}

// Decision 9: nobody is told. No bell, for anyone, on any write.
func TestWhatsNewTellsNobody(t *testing.T) {
	db := setupTestDB(t)
	_, admin := createTestUser(t, db, "boss", "admin")
	createTestUser(t, db, "second", "admin")
	createTestUser(t, db, "plain", "member")
	handler.SetNotifier(notifications.NewNotifier(db))
	t.Cleanup(func() { handler.SetNotifier(nil) })

	putWhatsNew(db, admin, map[string]interface{}{"markdown": "First entry."})
	putWhatsNew(db, admin, map[string]interface{}{"markdown": "Second entry.\n\nFirst entry."})

	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM notifications`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("writing the page rang %d bells", n)
	}

	// And nothing in the file can: a notification added here is a second
	// broadcast (docs/adr/076) and wants its own record.
	src, err := os.ReadFile("whats_new.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, reach := range []string{"notify(", "notifyNow(", "notifications.", "mail."} {
		if strings.Contains(string(src), reach) {
			t.Errorf("whats_new.go reaches for %s", reach)
		}
	}
}

// Decision 12: one answer for the document, under the quilt's own switch.
func TestWhatsNewSaysWhetherAIMadeIt(t *testing.T) {
	db := setupTestDB(t)
	_, admin := createTestUser(t, db, "boss", "admin")
	if err := settings.Set(db, settings.KeyAIDisclosure, settings.AIDisclosureRequired); err != nil {
		t.Fatal(err)
	}

	if w := putWhatsNew(db, admin, map[string]interface{}{"markdown": "An entry."}); w.Code != http.StatusBadRequest {
		t.Fatalf("a first write with no answer on a quilt that requires one: got %d, want 400", w.Code)
	}
	if w := putWhatsNew(db, admin, map[string]interface{}{"markdown": "An entry.", "ai_use": "sometimes"}); w.Code != http.StatusBadRequest {
		t.Fatalf("an answer that is not one of the three: got %d, want 400", w.Code)
	}
	if w := putWhatsNew(db, admin, map[string]interface{}{"markdown": "An entry.", "ai_use": "generated"}); w.Code != http.StatusOK {
		t.Fatalf("PUT with an answer: got %d: %s", w.Code, w.Body.String())
	}
	if _, page := getWhatsNew(db); page["ai_use"] != "generated" {
		t.Fatalf("answer not served: %v", page["ai_use"])
	}

	// A later save that leaves the answer out keeps it.
	if w := putWhatsNew(db, admin, map[string]interface{}{"markdown": "An entry, edited."}); w.Code != http.StatusOK {
		t.Fatalf("an edit with no answer: got %d: %s", w.Code, w.Body.String())
	}
	if _, page := getWhatsNew(db); page["ai_use"] != "generated" || page["markdown"] != "An entry, edited." {
		t.Fatalf("after the edit: %v", page)
	}

	// Removing the page removes its answer: a page written later starts clean.
	r := authedRequest("DELETE", "/api/v1/admin/whats-new", nil, admin)
	serveAdmin(db, "DELETE", "/api/v1/admin/whats-new", handler.AdminClearWhatsNew(db), r)
	if err := settings.Set(db, settings.KeyAIDisclosure, settings.AIDisclosureOptional); err != nil {
		t.Fatal(err)
	}
	putWhatsNew(db, admin, map[string]interface{}{"markdown": "A new page."})
	if _, page := getWhatsNew(db); page["ai_use"] != nil {
		t.Errorf("a new page inherited the removed one's answer: %v", page["ai_use"])
	}
}
