package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

func factorMux(t *testing.T, db *database.DB) http.Handler {
	t.Helper()
	wa, err := auth.NewWebAuthnService(db, testConfig())
	if err != nil {
		t.Fatalf("NewWebAuthnService: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/webauthn/register/begin", middleware.AuthRequired(db, handler.WebAuthnRegisterBegin(db, wa)))
	mux.HandleFunc("POST /api/v1/auth/webauthn/register/finish", middleware.AuthRequired(db, handler.WebAuthnRegisterFinish(db, wa)))
	mux.HandleFunc("DELETE /api/v1/auth/credentials/{id}", middleware.AuthRequired(db, handler.DeleteCredential(db)))
	mux.HandleFunc("POST /api/v1/auth/recovery-codes", middleware.AuthRequired(db, handler.GenerateRecoveryCodes(db)))
	return mux
}

func insertFactorCred(t *testing.T, db *database.DB, userID string) string {
	t.Helper()
	credID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO credentials (id, user_id, credential_id, public_key, attestation_type, aaguid, sign_count) VALUES (?, ?, ?, ?, 'none', ?, 0)`,
		credID, userID, []byte("cred-"+credID), []byte("key-"+credID), make([]byte, 16),
	); err != nil {
		t.Fatalf("insert credential: %v", err)
	}
	return credID
}

func ageSession(t *testing.T, db *database.DB, token string, age time.Duration) {
	t.Helper()
	at := clock.Format(time.Now().UTC().Add(-age))
	if _, err := db.Exec(`UPDATE sessions SET created_at = ? WHERE token = ?`, at, auth.HashToken(token)); err != nil {
		t.Fatalf("age session: %v", err)
	}
}

func decodeErrorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %q: %v", w.Body.String(), err)
	}
	return body.Code
}

func TestFactorManagement_FreshSessionAllowed(t *testing.T) {
	db := setupTestDB(t)
	mux := factorMux(t, db)
	user, token := createTestUser(t, db, "factor-fresh", "member")
	credID := insertFactorCred(t, db, user.ID)

	// 1. WebAuthnRegisterBegin allowed on fresh session.
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, authedRequest("POST", "/api/v1/auth/webauthn/register/begin", nil, token))
	if w.Code != http.StatusOK {
		t.Fatalf("register/begin on fresh session: got %d %s, want 200", w.Code, w.Body.String())
	}

	// 2. WebAuthnRegisterFinish passes freshness gate (returns 400 on empty payload, not 403).
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, authedRequest("POST", "/api/v1/auth/webauthn/register/finish", map[string]any{}, token))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("register/finish on fresh session: got %d %s, want 400 (past gate)", w.Code, w.Body.String())
	}

	// 3. DeleteCredential allowed on fresh session.
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, authedRequest("DELETE", "/api/v1/auth/credentials/"+credID, nil, token))
	if w.Code != http.StatusOK {
		t.Fatalf("delete credential on fresh session: got %d %s, want 200", w.Code, w.Body.String())
	}

	// 4. GenerateRecoveryCodes allowed on fresh session.
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, authedRequest("POST", "/api/v1/auth/recovery-codes", nil, token))
	if w.Code != http.StatusOK {
		t.Fatalf("generate recovery codes on fresh session: got %d %s, want 200", w.Code, w.Body.String())
	}
}

func TestFactorManagement_StaleSessionWithoutSudoRefused(t *testing.T) {
	db := setupTestDB(t)
	mux := factorMux(t, db)

	// User WITH passkey -> 403 sudo_required on all four endpoints.
	withKey, tokenWithKey := createTestUser(t, db, "factor-stale-key", "admin")
	credID := insertFactorCred(t, db, withKey.ID)
	ageSession(t, db, tokenWithKey, auth.FreshSessionWindow+time.Minute)

	cases := []struct {
		name   string
		method string
		path   string
		body   any
	}{
		{"register begin", "POST", "/api/v1/auth/webauthn/register/begin", nil},
		{"register finish", "POST", "/api/v1/auth/webauthn/register/finish", map[string]any{}},
		{"delete credential", "DELETE", "/api/v1/auth/credentials/" + credID, nil},
		{"generate recovery codes", "POST", "/api/v1/auth/recovery-codes", nil},
	}

	for _, tc := range cases {
		t.Run("with_passkey/"+tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, authedRequest(tc.method, tc.path, tc.body, tokenWithKey))
			if w.Code != http.StatusForbidden {
				t.Fatalf("got %d %s, want 403", w.Code, w.Body.String())
			}
			if code := decodeErrorCode(t, w); code != "sudo_required" {
				t.Errorf("code = %q, want sudo_required", code)
			}
		})
	}

	// Confirm the refused requests had no side effects.
	var credCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM credentials WHERE id = ?`, credID).Scan(&credCount); err != nil {
		t.Fatalf("count credentials: %v", err)
	}
	if credCount != 1 {
		t.Errorf("credential count = %d, want 1 (refused delete must not remove it)", credCount)
	}
	var codeCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM recovery_codes WHERE user_id = ?`, withKey.ID).Scan(&codeCount); err != nil {
		t.Fatalf("count recovery codes: %v", err)
	}
	if codeCount != 0 {
		t.Errorf("recovery code count = %d, want 0 (refused generate must not mint codes)", codeCount)
	}

	// User WITHOUT passkey but holding unused recovery codes -> 403
	// passkey_required on a stale session, so the dialog offers a code.
	noKey, tokenNoKey := createTestUser(t, db, "factor-stale-nokey", "member")
	if _, err := auth.GenerateRecoveryCodes(db, noKey.ID); err != nil {
		t.Fatalf("GenerateRecoveryCodes: %v", err)
	}
	ageSession(t, db, tokenNoKey, auth.FreshSessionWindow+time.Minute)

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, authedRequest("POST", "/api/v1/auth/webauthn/register/begin", nil, tokenNoKey))
	if w.Code != http.StatusForbidden {
		t.Fatalf("stale no-passkey register/begin: got %d %s, want 403", w.Code, w.Body.String())
	}
	if code := decodeErrorCode(t, w); code != "passkey_required" {
		t.Errorf("code = %q, want passkey_required", code)
	}
	var body struct {
		Minutes int `json:"fresh_signin_minutes"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Minutes != int(auth.FreshSessionWindow.Minutes()) {
		t.Errorf("fresh_signin_minutes = %d, want %d", body.Minutes, int(auth.FreshSessionWindow.Minutes()))
	}
}

// An account with no factor at all keeps enrolling its first one on the
// session it holds, however old: on a quilt with no mail relay that session
// may be the only door, and there is nothing yet for a thief to take over.
func TestFactorManagement_FirstFactorNeedsOnlyTheSession(t *testing.T) {
	db := setupTestDB(t)
	mux := factorMux(t, db)
	_, token := createTestUser(t, db, "factor-first", "member")
	ageSession(t, db, token, 30*24*time.Hour)

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, authedRequest("POST", "/api/v1/auth/webauthn/register/begin", nil, token))
	if w.Code != http.StatusOK {
		t.Fatalf("first passkey on an old session: got %d %s, want 200", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, authedRequest("POST", "/api/v1/auth/recovery-codes", nil, token))
	if w.Code != http.StatusOK {
		t.Fatalf("first recovery codes on an old session: got %d %s, want 200", w.Code, w.Body.String())
	}

	// Now the account holds codes, so replacing them needs presence.
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, authedRequest("POST", "/api/v1/auth/recovery-codes", nil, token))
	if w.Code != http.StatusForbidden {
		t.Fatalf("second set on an old session: got %d %s, want 403", w.Code, w.Body.String())
	}
}

func TestFactorManagement_StaleSessionWithActiveSudoAllowed(t *testing.T) {
	db := setupTestDB(t)
	mux := factorMux(t, db)
	user, token := createTestUser(t, db, "factor-stale-sudo", "admin")
	credID := insertFactorCred(t, db, user.ID)
	ageSession(t, db, token, 24*time.Hour)

	if _, err := auth.GrantSudo(db, token); err != nil {
		t.Fatalf("GrantSudo: %v", err)
	}

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, authedRequest("POST", "/api/v1/auth/webauthn/register/begin", nil, token))
	if w.Code != http.StatusOK {
		t.Fatalf("register/begin with sudo: got %d %s, want 200", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, authedRequest("POST", "/api/v1/auth/webauthn/register/finish", map[string]any{}, token))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("register/finish with sudo: got %d %s, want 400 (past gate)", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, authedRequest("DELETE", "/api/v1/auth/credentials/"+credID, nil, token))
	if w.Code != http.StatusOK {
		t.Fatalf("delete credential with sudo: got %d %s, want 200", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, authedRequest("POST", "/api/v1/auth/recovery-codes", nil, token))
	if w.Code != http.StatusOK {
		t.Fatalf("generate recovery codes with sudo: got %d %s, want 200", w.Code, w.Body.String())
	}
}
