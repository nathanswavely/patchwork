package handler_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

func insertDummyCredential(t *testing.T, db *database.DB, userID, credID string) string {
	t.Helper()
	rowID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO credentials (id, user_id, credential_id, public_key, attestation_type, aaguid, sign_count)
		 VALUES (?, ?, ?, ?, 'none', ?, 0)`,
		rowID, userID, []byte(credID), []byte("pk"), make([]byte, 16),
	); err != nil {
		t.Fatalf("insert credential: %v", err)
	}
	return rowID
}

// TestWebAuthnRegisterRequiresSudoWhenFactorExists verifies Finding #2 (Path A):
// enrolling a first passkey works without sudo, but once an account holds any
// passkey or unused recovery codes, both register/begin and register/finish
// require a live step-up window.
func TestWebAuthnRegisterRequiresSudoWhenFactorExists(t *testing.T) {
	db := setupTestDB(t)
	cfg := testConfig()
	wa, err := auth.NewWebAuthnService(db, cfg)
	if err != nil {
		t.Fatalf("NewWebAuthnService: %v", err)
	}

	t.Run("first passkey enrollment allowed without sudo", func(t *testing.T) {
		_, token := createTestUser(t, db, "first-enroll", "member")
		r := authedRequest("POST", "/api/v1/auth/webauthn/register/begin", nil, token)
		w := serveMux(t, db, "POST", "/api/v1/auth/webauthn/register/begin", handler.WebAuthnRegisterBegin(db, wa), r)
		if w.Code != http.StatusOK {
			t.Fatalf("first register/begin status = %d, want 200: %s", w.Code, w.Body.String())
		}
	})

	t.Run("second passkey enrollment requires sudo when passkey exists", func(t *testing.T) {
		user, token := createTestUser(t, db, "second-enroll", "member")
		insertDummyCredential(t, db, user.ID, "existing-cred")

		rBegin := authedRequest("POST", "/api/v1/auth/webauthn/register/begin", nil, token)
		wBegin := serveMux(t, db, "POST", "/api/v1/auth/webauthn/register/begin", handler.WebAuthnRegisterBegin(db, wa), rBegin)
		if wBegin.Code != http.StatusForbidden {
			t.Fatalf("register/begin without sudo status = %d, want 403: %s", wBegin.Code, wBegin.Body.String())
		}
		if code := bodyCode(t, wBegin); code != "sudo_required" {
			t.Errorf("code = %q, want sudo_required", code)
		}

		rFinish := authedRequest("POST", "/api/v1/auth/webauthn/register/finish", map[string]string{}, token)
		wFinish := serveMux(t, db, "POST", "/api/v1/auth/webauthn/register/finish", handler.WebAuthnRegisterFinish(db, wa), rFinish)
		if wFinish.Code != http.StatusForbidden {
			t.Fatalf("register/finish without sudo status = %d, want 403: %s", wFinish.Code, wFinish.Body.String())
		}
		if code := bodyCode(t, wFinish); code != "sudo_required" {
			t.Errorf("finish code = %q, want sudo_required", code)
		}

		// With a live step-up window, begin succeeds and finish passes the sudo gate.
		if _, err := auth.GrantSudo(db, token); err != nil {
			t.Fatalf("GrantSudo: %v", err)
		}
		rBegin2 := authedRequest("POST", "/api/v1/auth/webauthn/register/begin", nil, token)
		wBegin2 := serveMux(t, db, "POST", "/api/v1/auth/webauthn/register/begin", handler.WebAuthnRegisterBegin(db, wa), rBegin2)
		if wBegin2.Code != http.StatusOK {
			t.Fatalf("register/begin with sudo status = %d, want 200: %s", wBegin2.Code, wBegin2.Body.String())
		}
		rFinish2 := authedRequest("POST", "/api/v1/auth/webauthn/register/finish", map[string]string{}, token)
		wFinish2 := serveMux(t, db, "POST", "/api/v1/auth/webauthn/register/finish", handler.WebAuthnRegisterFinish(db, wa), rFinish2)
		if wFinish2.Code == http.StatusForbidden {
			t.Fatalf("register/finish with sudo still got 403: %s", wFinish2.Body.String())
		}
	})

	t.Run("passkey enrollment requires sudo when unused recovery codes exist", func(t *testing.T) {
		user, token := createTestUser(t, db, "rec-then-passkey", "member")
		if _, err := auth.GenerateRecoveryCodes(db, user.ID); err != nil {
			t.Fatalf("GenerateRecoveryCodes: %v", err)
		}

		rBegin := authedRequest("POST", "/api/v1/auth/webauthn/register/begin", nil, token)
		wBegin := serveMux(t, db, "POST", "/api/v1/auth/webauthn/register/begin", handler.WebAuthnRegisterBegin(db, wa), rBegin)
		if wBegin.Code != http.StatusForbidden {
			t.Fatalf("register/begin with recovery codes and no sudo status = %d, want 403: %s", wBegin.Code, wBegin.Body.String())
		}

		if _, err := auth.GrantSudo(db, token); err != nil {
			t.Fatalf("GrantSudo: %v", err)
		}
		rBegin2 := authedRequest("POST", "/api/v1/auth/webauthn/register/begin", nil, token)
		wBegin2 := serveMux(t, db, "POST", "/api/v1/auth/webauthn/register/begin", handler.WebAuthnRegisterBegin(db, wa), rBegin2)
		if wBegin2.Code != http.StatusOK {
			t.Fatalf("register/begin with sudo status = %d, want 200: %s", wBegin2.Code, wBegin2.Body.String())
		}
	})
}

// TestDeleteCredentialRequiresSudo verifies Finding #2: deleting an enrolled
// passkey requires a live step-up window.
func TestDeleteCredentialRequiresSudo(t *testing.T) {
	db := setupTestDB(t)
	user, token := createTestUser(t, db, "del-cred-user", "member")
	credRowID := insertDummyCredential(t, db, user.ID, "cred-to-delete")

	r := authedRequest("DELETE", "/api/v1/auth/credentials/"+credRowID, nil, token)
	w := serveMux(t, db, "DELETE", "/api/v1/auth/credentials/{id}", handler.DeleteCredential(db), r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("delete credential without sudo status = %d, want 403: %s", w.Code, w.Body.String())
	}
	if code := bodyCode(t, w); code != "sudo_required" {
		t.Errorf("code = %q, want sudo_required", code)
	}
	if !auth.HasCredential(db, user.ID) {
		t.Fatal("credential was deleted despite 403")
	}

	if _, err := auth.GrantSudo(db, token); err != nil {
		t.Fatalf("GrantSudo: %v", err)
	}
	r2 := authedRequest("DELETE", "/api/v1/auth/credentials/"+credRowID, nil, token)
	w2 := serveMux(t, db, "DELETE", "/api/v1/auth/credentials/{id}", handler.DeleteCredential(db), r2)
	if w2.Code != http.StatusOK {
		t.Fatalf("delete credential with sudo status = %d, want 200: %s", w2.Code, w2.Body.String())
	}
	if auth.HasCredential(db, user.ID) {
		t.Fatal("credential still exists after authorized delete")
	}
}

// TestGenerateRecoveryCodesRequiresSudoWhenFactorExists verifies Finding #2
// (Path B): initial generation works without sudo, but regenerating codes once
// passkeys or unused recovery codes already exist requires a live step-up window.
func TestGenerateRecoveryCodesRequiresSudoWhenFactorExists(t *testing.T) {
	db := setupTestDB(t)

	t.Run("first batch allowed, regeneration blocked without sudo", func(t *testing.T) {
		user, token := createTestUser(t, db, "rec-gen-user", "member")

		r1 := authedRequest("POST", "/api/v1/auth/recovery-codes", nil, token)
		w1 := serveMux(t, db, "POST", "/api/v1/auth/recovery-codes", handler.GenerateRecoveryCodes(db), r1)
		if w1.Code != http.StatusOK {
			t.Fatalf("first generation status = %d, want 200: %s", w1.Code, w1.Body.String())
		}
		var body1 struct {
			Codes []string `json:"codes"`
		}
		if err := json.Unmarshal(w1.Body.Bytes(), &body1); err != nil || len(body1.Codes) != auth.RecoveryCodeCount {
			t.Fatalf("unexpected first batch response: %s", w1.Body.String())
		}

		// Attempting to regenerate with only the stolen session cookie must be blocked.
		r2 := authedRequest("POST", "/api/v1/auth/recovery-codes", nil, token)
		w2 := serveMux(t, db, "POST", "/api/v1/auth/recovery-codes", handler.GenerateRecoveryCodes(db), r2)
		if w2.Code != http.StatusForbidden {
			t.Fatalf("regeneration without sudo status = %d, want 403: %s", w2.Code, w2.Body.String())
		}

		// Original batch must remain intact.
		if _, err := auth.RedeemRecoveryCode(db, user.Username, body1.Codes[0]); err != nil {
			t.Fatalf("original code was replaced despite 403: %v", err)
		}

		// After step-up, regeneration succeeds.
		if _, err := auth.GrantSudo(db, token); err != nil {
			t.Fatalf("GrantSudo: %v", err)
		}
		r3 := authedRequest("POST", "/api/v1/auth/recovery-codes", nil, token)
		w3 := serveMux(t, db, "POST", "/api/v1/auth/recovery-codes", handler.GenerateRecoveryCodes(db), r3)
		if w3.Code != http.StatusOK {
			t.Fatalf("regeneration with sudo status = %d, want 200: %s", w3.Code, w3.Body.String())
		}
	})

	t.Run("generation blocked without sudo when user already has a passkey", func(t *testing.T) {
		user, token := createTestUser(t, db, "passkey-then-rec", "member")
		insertDummyCredential(t, db, user.ID, "cred-1")

		r := authedRequest("POST", "/api/v1/auth/recovery-codes", nil, token)
		w := serveMux(t, db, "POST", "/api/v1/auth/recovery-codes", handler.GenerateRecoveryCodes(db), r)
		if w.Code != http.StatusForbidden {
			t.Fatalf("generate codes with passkey and no sudo status = %d, want 403: %s", w.Code, w.Body.String())
		}
		if code := bodyCode(t, w); code != "sudo_required" {
			t.Errorf("code = %q, want sudo_required", code)
		}
	})
}

// TestRedeemRecoveryCodeNormalizesUsernameForRateLimit verifies Finding #24:
// varying case and surrounding whitespace in the username cannot bypass the
// per-account recovery-code rate limiter.
func TestRedeemRecoveryCodeNormalizesUsernameForRateLimit(t *testing.T) {
	db := setupTestDB(t)
	user, _ := createTestUser(t, db, "normrateuser", "member")
	if _, err := auth.GenerateRecoveryCodes(db, user.ID); err != nil {
		t.Fatalf("GenerateRecoveryCodes: %v", err)
	}

	h := handler.RedeemRecoveryCode(db)
	variants := []string{
		"normrateuser",
		"NORMRATEUSER",
		"  NormRateUser  ",
		"normRateUser",
		" NORMrateUSER ",
		"normrateuser ",
	}

	var got429 bool
	for i, variant := range variants {
		r := authedRequest("POST", "/api/v1/auth/recovery", map[string]string{
			"username": variant,
			"code":     "zzzz-zzzz-zzzz",
		}, "")
		// Distinct client IP per attempt so only the per-username bucket can trip.
		r.RemoteAddr = fmt.Sprintf("198.51.100.%d:12345", i+10)
		w := httptest.NewRecorder()
		h(w, r)
		if w.Code == http.StatusTooManyRequests {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("expected 429 after 5 attempts with case/whitespace username variants sharing one bucket")
	}
	_ = middleware.ClientIP
}
