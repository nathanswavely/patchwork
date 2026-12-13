package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// The home patch (docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md).

type homePatchJSON struct {
	Slug             string `json:"slug"`
	Name             string `json:"name"`
	MembershipPolicy string `json:"membership_policy"`
	Offered          bool   `json:"offered"`
	Reason           string `json:"reason"`
}

func publicHome(t *testing.T, db *database.DB) (present bool, hp *homePatchJSON) {
	t.Helper()
	w := httptest.NewRecorder()
	handler.Instance(db, testConfig())(w, httptest.NewRequest("GET", "/api/v1/instance", nil))
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatalf("instance: %v", err)
	}
	v, present := raw["home_patch"]
	if !present || string(v) == "null" {
		return present, nil
	}
	hp = &homePatchJSON{}
	if err := json.Unmarshal(v, hp); err != nil {
		t.Fatalf("home_patch: %v", err)
	}
	return present, hp
}

func adminHome(t *testing.T, db *database.DB, token string) *homePatchJSON {
	t.Helper()
	w := serveAdmin(db, "GET", "/api/v1/admin/settings", handler.AdminGetSettings(db, testConfig()),
		authedRequest("GET", "/api/v1/admin/settings", nil, token))
	var resp struct {
		HomePatch *homePatchJSON `json:"home_patch"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	return resp.HomePatch
}

func setHome(db *database.DB, token, slug string) *httptest.ResponseRecorder {
	return serveAdmin(db, "PATCH", "/api/v1/admin/settings", handler.AdminUpdateSettings(db, testConfig()),
		authedRequest("PATCH", "/api/v1/admin/settings", map[string]string{"home_patch": slug}, token))
}

// With nothing set, the key is there and says null: a client never has to
// read an absent key as "none".
func TestNoHomePatchByDefault(t *testing.T) {
	db := setupTestDB(t)
	_, token := createTestUser(t, db, "boss", "admin")
	present, hp := publicHome(t, db)
	if !present || hp != nil {
		t.Fatalf("instance home_patch: present=%v value=%+v, want present and null", present, hp)
	}
	if got := adminHome(t, db, token); got != nil {
		t.Fatalf("admin home_patch = %+v, want null", got)
	}
}

func TestAdminSetsAndClearsTheHomePatch(t *testing.T) {
	db := setupTestDB(t)
	boss, token := createTestUser(t, db, "boss", "admin")
	id := createTestNode(t, db, boss.ID, "Our Quilt", "our-quilt", "open")

	if w := setHome(db, token, " our-quilt "); w.Code != http.StatusOK {
		t.Fatalf("set: got %d: %s", w.Code, w.Body.String())
	}
	// The id is what is stored, so the setting never comes to mean another patch.
	if v, _ := settings.Get(db, settings.KeyHomePatch); v != id {
		t.Fatalf("stored %q, want the patch id %q", v, id)
	}
	_, hp := publicHome(t, db)
	if hp == nil || hp.Slug != "our-quilt" || hp.Name != "Our Quilt" || hp.MembershipPolicy != "open" {
		t.Fatalf("instance home_patch = %+v", hp)
	}
	if got := adminHome(t, db, token); got == nil || !got.Offered || got.Reason != "" {
		t.Fatalf("admin home_patch = %+v, want offered", got)
	}
	var audited int
	if err := db.QueryRow("SELECT COUNT(*) FROM audit_log WHERE action = 'admin.home_patch_set'").Scan(&audited); err != nil {
		t.Fatal(err)
	}
	if audited != 1 {
		t.Fatalf("audit lines = %d, want 1", audited)
	}

	// A settings write that does not mention it leaves it alone.
	serveAdmin(db, "PATCH", "/api/v1/admin/settings", handler.AdminUpdateSettings(db, testConfig()),
		authedRequest("PATCH", "/api/v1/admin/settings", map[string]any{"invite_only": false}, token))
	if _, hp := publicHome(t, db); hp == nil {
		t.Fatal("an unrelated settings write cleared the home patch")
	}

	if w := setHome(db, token, ""); w.Code != http.StatusOK {
		t.Fatalf("clear: got %d: %s", w.Code, w.Body.String())
	}
	if _, ok := settings.Get(db, settings.KeyHomePatch); ok {
		t.Fatal("clearing left the key behind")
	}
	if _, hp := publicHome(t, db); hp != nil {
		t.Fatalf("after clear, instance home_patch = %+v", hp)
	}
}

// Every state in the ADR's table: the write refuses it with the reason, and
// a patch that falls into it after being set stops being offered while the
// admin read says why.
func TestHomePatchIsOfferedOnlyWhenItWouldBeTrue(t *testing.T) {
	cases := []struct {
		reason string
		spoil  string // SQL run with the node id
		quilt  bool   // also turn on the quilt's hide-amended policy
	}{
		{"private", `UPDATE nodes SET visibility = 'private' WHERE id = ?`, false},
		{"unclaimed", `UPDATE nodes SET status = 'unclaimed' WHERE id = ?`, false},
		{"archived", `UPDATE nodes SET status = 'archived' WHERE id = ?`, false},
		{"gone", `UPDATE nodes SET removed_at = '2026-12-09T00:00:00Z' WHERE id = ?`, false},
		{"moved", `UPDATE nodes SET moved_to = 'https://elsewhere.example/' WHERE id = ?`, false},
		{"invite_only", `UPDATE nodes SET membership_policy = 'invite_only' WHERE id = ?`, false},
		{"amended_lining_hidden", `UPDATE governance_docs SET body = 'our own rules', version = 3 WHERE node_id = ? AND kind = 'lining'`, true},
	}
	for _, c := range cases {
		t.Run(c.reason, func(t *testing.T) {
			db := setupTestDB(t)
			boss, token := createTestUser(t, db, "boss", "admin")
			id := createTestNode(t, db, boss.ID, "Our Quilt", "our-quilt", "approval_required")
			handler.CreateDefaultLining(db, id, boss.ID)
			if w := setHome(db, token, "our-quilt"); w.Code != http.StatusOK {
				t.Fatalf("set while suitable: got %d: %s", w.Code, w.Body.String())
			}
			if _, hp := publicHome(t, db); hp == nil || hp.MembershipPolicy != "approval_required" {
				t.Fatalf("before: instance home_patch = %+v", hp)
			}

			if _, err := db.Exec(c.spoil, id); err != nil {
				t.Fatal(err)
			}
			if c.quilt {
				if err := settings.Set(db, settings.KeyHideAmendedLinings, "true"); err != nil {
					t.Fatal(err)
				}
			}

			if _, hp := publicHome(t, db); hp != nil {
				t.Fatalf("still offered publicly: %+v", hp)
			}
			got := adminHome(t, db, token)
			if got == nil || got.Offered || got.Reason != c.reason {
				t.Fatalf("admin home_patch = %+v, want reason %q", got, c.reason)
			}
			// The setting is kept, not cleared: it works again if the patch does.
			if v, _ := settings.Get(db, settings.KeyHomePatch); v != id {
				t.Fatalf("the setting was changed to %q", v)
			}

			// Naming it afresh in this state is refused, and nothing is written.
			if err := settings.Unset(db, settings.KeyHomePatch); err != nil {
				t.Fatal(err)
			}
			w := setHome(db, token, "our-quilt")
			if w.Code != http.StatusBadRequest {
				t.Fatalf("set while %s: got %d: %s", c.reason, w.Code, w.Body.String())
			}
			if _, ok := settings.Get(db, settings.KeyHomePatch); ok {
				t.Fatal("a refused write stored the setting")
			}
		})
	}
}

// An amended lining keeps a patch out only where the quilt hides those. A
// person's own switch is theirs, and the client reads it.
func TestAmendedHomePatchIsOfferedWhereTheQuiltShowsThem(t *testing.T) {
	db := setupTestDB(t)
	boss, token := createTestUser(t, db, "boss", "admin")
	id := createTestNode(t, db, boss.ID, "Our Quilt", "our-quilt", "open")
	handler.CreateDefaultLining(db, id, boss.ID)
	if _, err := db.Exec(`UPDATE governance_docs SET body = 'our own rules', version = 3 WHERE node_id = ? AND kind = 'lining'`, id); err != nil {
		t.Fatal(err)
	}
	if w := setHome(db, token, "our-quilt"); w.Code != http.StatusOK {
		t.Fatalf("got %d: %s", w.Code, w.Body.String())
	}
	if _, hp := publicHome(t, db); hp == nil {
		t.Fatal("not offered, though the quilt shows amended linings")
	}
}

func TestHomePatchUnknownSlugIsRefused(t *testing.T) {
	db := setupTestDB(t)
	_, token := createTestUser(t, db, "boss", "admin")
	if w := setHome(db, token, "nowhere"); w.Code != http.StatusBadRequest {
		t.Fatalf("got %d: %s", w.Code, w.Body.String())
	}
}

// A patch whose row is gone altogether offers nothing and breaks nothing.
func TestDanglingHomePatchOffersNothing(t *testing.T) {
	db := setupTestDB(t)
	_, token := createTestUser(t, db, "boss", "admin")
	if err := settings.Set(db, settings.KeyHomePatch, "01900000-0000-7000-8000-000000000000"); err != nil {
		t.Fatal(err)
	}
	if _, hp := publicHome(t, db); hp != nil {
		t.Fatalf("instance home_patch = %+v", hp)
	}
	if got := adminHome(t, db, token); got == nil || got.Offered || got.Reason != "gone" {
		t.Fatalf("admin home_patch = %+v, want gone", got)
	}
}

// How a new account stands with a patch, as "role/status", or "" for no row.
func standingOn(t *testing.T, db *database.DB, username, nodeID string) string {
	t.Helper()
	var role, status string
	err := db.QueryRow(
		`SELECT m.role, m.status FROM memberships m JOIN users u ON u.id = m.user_id
		 WHERE u.username = ? AND m.node_id = ?`, username, nodeID,
	).Scan(&role, &status)
	if err != nil {
		return ""
	}
	return role + "/" + status
}

func signUpByLink(t *testing.T, db *database.DB, email, username string) {
	t.Helper()
	link := requestSignInLink(t, db, email, "203.0.113.90:1", nil)
	_, got := openLink(t, db, link.token, false, link.cookie)
	token, _ := got["signup_token"].(string)
	if token == "" {
		t.Fatalf("no signup token: %v", got)
	}
	body := `{"token":` + strconv.Quote(token) + `,"username":` + strconv.Quote(username) + `}`
	w := httptest.NewRecorder()
	handler.CompleteSignup(db)(w, httptest.NewRequest(http.MethodPost, "/api/v1/auth/signup", strings.NewReader(body)))
	if w.Code != http.StatusOK && w.Code != http.StatusCreated {
		t.Fatalf("signup: got %d: %s", w.Code, w.Body.String())
	}
}

// A new account starts by following the home patch, through both doors an
// account is made by. A follow and never a membership: nobody is made a
// member of anything by signing up.
func TestNewAccountFollowsTheHomePatch(t *testing.T) {
	db := setupTestDB(t)
	token := inviteToken(t, db) // also makes the first account, an admin
	var bossID string
	if err := db.QueryRow(`SELECT id FROM users WHERE username = 'inviter'`).Scan(&bossID); err != nil {
		t.Fatal(err)
	}
	id := createTestNode(t, db, bossID, "Our Quilt", "our-quilt", "open")
	if err := settings.Set(db, settings.KeyHomePatch, id); err != nil {
		t.Fatal(err)
	}

	if code, out := redeemInvite(t, db, testConfig(), map[string]any{"token": token, "username": "by-invite"}); code != http.StatusOK && code != http.StatusCreated {
		t.Fatalf("invite: got %d: %v", code, out)
	}
	signUpByLink(t, db, "by-link@example.com", "by-link")

	for _, who := range []string{"by-invite", "by-link"} {
		if got := standingOn(t, db, who, id); got != "follower/active" {
			t.Errorf("%s stands as %q on the home patch, want follower/active", who, got)
		}
	}
	var members int
	if err := db.QueryRow(`SELECT COUNT(*) FROM memberships WHERE node_id = ? AND role != 'follower'`, id).Scan(&members); err != nil {
		t.Fatal(err)
	}
	if members != 0 {
		t.Errorf("signing up made %d member(s) of the home patch", members)
	}
	// The log tells a follow the quilt made from one a person made.
	var audited int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'membership.follow' AND metadata LIKE '%signup%'`).Scan(&audited); err != nil {
		t.Fatal(err)
	}
	if audited != 2 {
		t.Errorf("audit lines for the signup follow = %d, want 2", audited)
	}
}

// No home patch, or one that would not be offered: signing up follows nothing.
func TestNewAccountFollowsNothingWithoutAnOfferedHomePatch(t *testing.T) {
	db := setupTestDB(t)
	boss, _ := createTestUser(t, db, "boss", "admin")
	id := createTestNode(t, db, boss.ID, "Our Quilt", "our-quilt", "open")

	signUpByLink(t, db, "unset@example.com", "unset-person")

	if err := settings.Set(db, settings.KeyHomePatch, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE nodes SET visibility = 'private' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	signUpByLink(t, db, "private@example.com", "private-person")

	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM memberships WHERE node_id = ?`, id).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatalf("%d membership row(s) on a patch nobody should have been given", rows)
	}
}

// Every new account follows the home patch, so those follows say nothing
// about a shared audience, and the quilt's layout leaves them out. A shared
// member of the home patch still places, like any patch's.
func TestHomePatchFollowsDoNotPlace(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "hp-owner", "member")
	fan, _ := createTestUser(t, db, "hp-fan", "member")
	home := createTestNode(t, db, owner.ID, "Our Quilt", "our-quilt", "open")
	other := createTestNode(t, db, owner.ID, "Other", "other", "open")
	createTestMembership(t, db, fan.ID, home, "follower", "active")
	createTestMembership(t, db, fan.ID, other, "follower", "active")

	if got := treeAffinity(t, db, home, other); got != 1 {
		t.Fatalf("before it is the home patch: strength %v, want 1", got)
	}
	if err := settings.Set(db, settings.KeyHomePatch, home); err != nil {
		t.Fatal(err)
	}
	if got := treeAffinity(t, db, home, other); got != 0 {
		t.Errorf("shared follower of the home patch placed it: strength %v, want 0", got)
	}

	if _, err := db.Exec(`UPDATE memberships SET role = 'member' WHERE user_id = ?`, fan.ID); err != nil {
		t.Fatal(err)
	}
	if got := treeAffinity(t, db, home, other); got != 3 {
		t.Errorf("shared member of the home patch: strength %v, want 3", got)
	}
}

// The home patch is an ordinary patch: the setting changes what first-run
// surfaces offer and nothing else. A handler that reads it to decide
// anything is the patch-above-the-others this project does not have, so
// the key is read in the files listed here and no others.
func TestOnlyTheSettingsReadsConsultTheHomePatch(t *testing.T) {
	// The helpers built on it are held the same way: the two signup doors
	// (the first follow) and the layout (which only ever subtracts).
	helperCallers := map[string]bool{"home_patch.go": true, "settings.go": true, "instance.go": true, "auth.go": true, "auth_magic_link.go": true, "tree.go": true}
	here, _ := filepath.Glob("*.go")
	for _, f := range here {
		if strings.HasSuffix(f, "_test.go") || helperCallers[f] {
			continue
		}
		src, _ := os.ReadFile(f)
		if strings.Contains(string(src), "HomePatch") {
			t.Errorf("%s names the home patch; see docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md before giving it another effect", f)
		}
	}
	allowed := map[string]bool{"home_patch.go": true, "settings.go": true}
	for _, dir := range []string{".", "../middleware", "../auth", "../ap", "../notifications", "../governance", "../eventsource"} {
		files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(src), "KeyHomePatch") && !(dir == "." && allowed[filepath.Base(f)]) {
				t.Errorf("%s reads the home patch setting; it gives a patch no power, see docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md", f)
			}
		}
	}
}
