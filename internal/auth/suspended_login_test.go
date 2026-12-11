package auth

import (
	"errors"
	"testing"
	"time"
)

// TestSuspendedUserCannotSignInViaMagicLinkOrCode verifies Finding #5:
// a suspended account cannot re-authenticate via magic link or 6-digit code,
// and refusing it must NOT treat the email as unknown and mint a signup token.
func TestSuspendedUserCannotSignInViaMagicLinkOrCode(t *testing.T) {
	db := setupTestDB(t)
	userID := NewUUIDv7()
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := db.Exec(
		`INSERT INTO users (id, email, username, display_name, role, suspended_at, created_at, updated_at)
		 VALUES (?, 'suspended@example.com', 'suspended-magic', 'Suspended', 'member', ?, ?, ?)`,
		userID, now, now, now,
	); err != nil {
		t.Fatalf("insert suspended user: %v", err)
	}

	// 1. Magic link (direct VerifyMagicLink and OpenMagicLink).
	rawToken, _, err := GenerateMagicLinkLocal(db, "suspended@example.com", "")
	if err != nil {
		t.Fatalf("GenerateMagicLinkLocal: %v", err)
	}
	user, signupToken, err := VerifyMagicLink(db, rawToken)
	if err == nil {
		t.Fatalf("VerifyMagicLink succeeded for suspended user: user=%v signupToken=%q", user, signupToken)
	}
	if signupToken != "" {
		t.Fatalf("VerifyMagicLink minted signup token %q for suspended user", signupToken)
	}

	rawToken2, code, err := GenerateMagicLinkLocal(db, "suspended@example.com", "")
	if err != nil {
		t.Fatalf("GenerateMagicLinkLocal #2: %v", err)
	}
	if _, err := OpenMagicLink(db, rawToken2, "", true); !errors.Is(err, ErrInvalidMagicLink) {
		t.Fatalf("OpenMagicLink for suspended user returned %v, want ErrInvalidMagicLink", err)
	}

	// 2. Magic code.
	user, signupToken, err = VerifyMagicCode(db, "suspended@example.com", code)
	if !errors.Is(err, ErrInvalidMagicCode) {
		t.Fatalf("VerifyMagicCode for suspended user returned (%v, %q, %v), want ErrInvalidMagicCode", user, signupToken, err)
	}
	if signupToken != "" {
		t.Fatalf("VerifyMagicCode minted signup token %q for suspended user", signupToken)
	}

	var signupTokens int
	if err := db.QueryRow(`SELECT COUNT(*) FROM signup_tokens WHERE email = 'suspended@example.com'`).Scan(&signupTokens); err != nil {
		t.Fatal(err)
	}
	if signupTokens != 0 {
		t.Errorf("signup_tokens rows for suspended email = %d, want 0", signupTokens)
	}
}

// TestSuspendedUserCannotRedeemRecoveryCode verifies Finding #5: a suspended
// user cannot sign back in via recovery code, and the refusal does not burn
// the code.
func TestSuspendedUserCannotRedeemRecoveryCode(t *testing.T) {
	db := setupTestDB(t)
	userID := insertRecoveryUser(t, db, "suspended-rec")
	codes, err := GenerateRecoveryCodes(db, userID)
	if err != nil {
		t.Fatalf("GenerateRecoveryCodes: %v", err)
	}
	if _, err := db.Exec(`UPDATE users SET suspended_at = '2026-12-01T00:00:00.000Z' WHERE id = ?`, userID); err != nil {
		t.Fatal(err)
	}

	if _, err := RedeemRecoveryCode(db, "suspended-rec", codes[0]); err == nil {
		t.Fatal("RedeemRecoveryCode succeeded for a suspended account, want error")
	}

	_, remaining, err := CountRecoveryCodes(db, userID)
	if err != nil {
		t.Fatal(err)
	}
	if remaining != RecoveryCodeCount {
		t.Errorf("remaining = %d, want %d (refused redemption must not burn code)", remaining, RecoveryCodeCount)
	}
}
