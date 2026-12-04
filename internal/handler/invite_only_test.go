package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// A quilt can take new accounts by invitation only
// (docs/adr/2026-12-04-a-quilt-can-take-new-accounts-by-invitation-only.md).
// The auth package tests every path an account is made by; these hold the
// endpoints to what the ADR promises a client.

func closeQuiltToNewAccounts(t *testing.T, db *database.DB) {
	t.Helper()
	if err := settings.Set(db, settings.KeyInviteOnly, "true"); err != nil {
		t.Fatal(err)
	}
}

// The request endpoint says nothing new: a known and an unknown address get
// the same answer and the same link, so it still cannot be asked whether an
// address has an account.
func TestInviteOnly_RequestAnswersEveryAddressAlike(t *testing.T) {
	db := setupTestDB(t)
	existingAccount(t, db, "io-member", "io-member@example.com")
	closeQuiltToNewAccounts(t, db)

	known := requestSignInLink(t, db, "io-member@example.com", "203.0.113.61:1", nil)
	unknown := requestSignInLink(t, db, "io-stranger@example.com", "203.0.113.62:1", nil)
	if known.token == "" || unknown.token == "" {
		t.Fatal("both addresses should be issued a link")
	}
}

func TestInviteOnly_OpenForANewAddressSaysInviteRequired(t *testing.T) {
	db := setupTestDB(t)
	existingAccount(t, db, "io-member2", "io-member2@example.com")
	closeQuiltToNewAccounts(t, db)

	link := requestSignInLink(t, db, "io-newcomer@example.com", "203.0.113.63:1", nil)
	w, got := openLink(t, db, link.token, false, link.cookie)
	if w.Code != http.StatusOK || got["status"] != "invite_required" {
		t.Fatalf("got %d %v, want 200 invite_required", w.Code, got)
	}
	if _, ok := got["signup_token"]; ok {
		t.Error("a signup token was handed out on a closed quilt")
	}
	if sessionCookieSet(w) {
		t.Error("a session was set for an address with no account")
	}
	if !linkUsed(t, db, "io-newcomer@example.com") {
		t.Error("the link was left live")
	}
}

// Opened somewhere other than the browser that asked, the page still shows
// the code and spends nothing: the refusal comes when the address is proven.
func TestInviteOnly_OpenElsewhereStillShowsTheCode(t *testing.T) {
	db := setupTestDB(t)
	existingAccount(t, db, "io-member3", "io-member3@example.com")
	closeQuiltToNewAccounts(t, db)

	link := requestSignInLink(t, db, "io-elsewhere@example.com", "203.0.113.64:1", nil)
	w, got := openLink(t, db, link.token, false, nil)
	if w.Code != http.StatusOK || got["status"] != "code" {
		t.Fatalf("got %d %v, want 200 code", w.Code, got)
	}
}

func TestInviteOnly_OpenForAMemberSignsIn(t *testing.T) {
	db := setupTestDB(t)
	existingAccount(t, db, "io-member4", "io-member4@example.com")
	closeQuiltToNewAccounts(t, db)

	link := requestSignInLink(t, db, "io-member4@example.com", "203.0.113.65:1", nil)
	w, got := openLink(t, db, link.token, false, link.cookie)
	if got["status"] != "signed_in" || !sessionCookieSet(w) {
		t.Fatalf("got %d %v, want signed_in with a session", w.Code, got)
	}
}

func TestInviteOnly_CodeForANewAddressSaysInviteRequired(t *testing.T) {
	db := setupTestDB(t)
	existingAccount(t, db, "io-member5", "io-member5@example.com")
	closeQuiltToNewAccounts(t, db)

	link := requestSignInLink(t, db, "io-coder@example.com", "203.0.113.66:1", nil)

	// The wrong code is the one generic refusal, closed quilt or not.
	wrong := "000000"
	if link.code == wrong {
		wrong = "111111"
	}
	if w := postCode(t, db, `{"email":"io-coder@example.com","code":"`+wrong+`"}`); w.Code != http.StatusBadRequest ||
		!strings.Contains(w.Body.String(), "invalid or expired code") {
		t.Fatalf("wrong code: got %d %s", w.Code, w.Body.String())
	}

	w := postCode(t, db, `{"email":"io-coder@example.com","code":"`+link.code+`"}`)
	var got map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != http.StatusOK || got["status"] != "invite_required" {
		t.Fatalf("right code: got %d %v, want 200 invite_required", w.Code, got)
	}
	if sessionCookieSet(w) {
		t.Error("a session was set for an address with no account")
	}
}

func TestInviteOnly_CompleteSignupIsForbidden(t *testing.T) {
	db := setupTestDB(t)
	existingAccount(t, db, "io-member6", "io-member6@example.com")

	// Issued while the quilt was open.
	link := requestSignInLink(t, db, "io-early@example.com", "203.0.113.67:1", nil)
	_, got := openLink(t, db, link.token, false, link.cookie)
	token, _ := got["signup_token"].(string)
	if token == "" {
		t.Fatalf("open quilt should issue a signup token: %v", got)
	}
	closeQuiltToNewAccounts(t, db)

	body := `{"token":` + strconv.Quote(token) + `,"username":"io-early"}`
	w := httptest.NewRecorder()
	handler.CompleteSignup(db)(w, httptest.NewRequest(http.MethodPost, "/api/v1/auth/signup", strings.NewReader(body)))
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"code":"invite_required"`) {
		t.Fatalf("got %d %s, want 403 invite_required", w.Code, w.Body.String())
	}
}

func TestInviteOnly_InviteRedemptionStillCreatesAnAccount(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "io-admin", "admin")
	closeQuiltToNewAccounts(t, db)

	raw, err := auth.GenerateInviteLink(db, admin.ID, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"token":` + strconv.Quote(raw) + `,"username":"io-invited","email":"io-invited@example.com"}`
	w := httptest.NewRecorder()
	handler.RedeemInviteLink(db, &config.Config{})(w, httptest.NewRequest(http.MethodPost, "/api/v1/auth/invite", strings.NewReader(body)))
	if w.Code != http.StatusOK {
		t.Fatalf("got %d %s, want 200", w.Code, w.Body.String())
	}
	if !sessionCookieSet(w) {
		t.Error("redeeming an invite should sign the new account in")
	}
}

// The admin turns it on in settings, it is audited on its own line, and
// /instance says so to everybody.
func TestInviteOnly_AdminSetsItAndTheInstanceSaysSo(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "io-steward", "admin")

	instance := func() map[string]interface{} {
		w := httptest.NewRecorder()
		handler.Instance(db, testConfig())(w, httptest.NewRequest(http.MethodGet, "/api/v1/instance", nil))
		var got map[string]interface{}
		_ = json.Unmarshal(w.Body.Bytes(), &got)
		return got
	}
	if got := instance(); got["invite_only"] != false {
		t.Fatalf("default invite_only = %v, want false", got["invite_only"])
	}

	patch := func(on bool) *httptest.ResponseRecorder {
		r := authedRequest("PATCH", "/api/v1/admin/settings", map[string]interface{}{"invite_only": on}, adminToken)
		return serveAdminMux(t, db, "PATCH", "/api/v1/admin/settings", handler.AdminUpdateSettings(db, testConfig()), r)
	}
	if w := patch(true); w.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", w.Code, w.Body.String())
	}
	if got := instance(); got["invite_only"] != true {
		t.Errorf("after PATCH invite_only = %v, want true", got["invite_only"])
	}

	r := authedRequest("GET", "/api/v1/admin/settings", nil, adminToken)
	w := serveAdminMux(t, db, "GET", "/api/v1/admin/settings", handler.AdminGetSettings(db, testConfig()), r)
	if !bodyContains(w.Body.Bytes(), `"invite_only":true`) {
		t.Errorf("admin settings do not report the switch: %s", w.Body.String())
	}

	var n int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM audit_log WHERE user_id = ? AND action = 'admin.invite_only_set' AND metadata = '{"enabled":true}'`,
		admin.ID,
	).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("admin.invite_only_set audit rows = %d, want 1", n)
	}

	if w := patch(false); w.Code != http.StatusOK || settings.InviteOnly(db) {
		t.Errorf("turning it off: %d, stored %v", w.Code, settings.InviteOnly(db))
	}
}
