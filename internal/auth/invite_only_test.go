package auth

import (
	"errors"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// A quilt can take new accounts by invitation only
// (docs/adr/2026-12-04-a-quilt-can-take-new-accounts-by-invitation-only.md).
// These walk every way an account is made: the link, the code, a signup
// token already issued, an invite, and the first account.

func closeQuilt(t *testing.T, db *database.DB) {
	t.Helper()
	if err := settings.Set(db, settings.KeyInviteOnly, "true"); err != nil {
		t.Fatal(err)
	}
}

func signupTokenCount(t *testing.T, db *database.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM signup_tokens`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestInviteOnly_LinkForANewAddressIsRefusedAndSpent(t *testing.T) {
	db := setupTestDB(t)
	insertUserWithEmail(t, db, "member@example.com", "member")
	closeQuilt(t, db)

	raw := insertMagicLinkDB(t, db, "stranger@example.com")
	user, signup, err := VerifyMagicLink(db, raw)
	if !errors.Is(err, ErrInviteRequired) {
		t.Fatalf("err = %v, want ErrInviteRequired", err)
	}
	if user != nil || signup != "" {
		t.Fatalf("got user %v / signup token %q, want neither", user, signup)
	}
	if n := signupTokenCount(t, db); n != 0 {
		t.Errorf("signup tokens = %d, want 0", n)
	}
	// Spent: opening it again is an ordinary dead link.
	if _, _, err := VerifyMagicLink(db, raw); err == nil || errors.Is(err, ErrInviteRequired) {
		t.Errorf("second open: err = %v, want a spent-link error", err)
	}
}

func TestInviteOnly_ExistingAccountSignsInByLink(t *testing.T) {
	db := setupTestDB(t)
	id := insertUserWithEmail(t, db, "member@example.com", "member")
	closeQuilt(t, db)

	user, signup, err := VerifyMagicLink(db, insertMagicLinkDB(t, db, "member@example.com"))
	if err != nil {
		t.Fatalf("VerifyMagicLink: %v", err)
	}
	if user == nil || user.ID != id || signup != "" {
		t.Fatalf("got user %v / signup %q, want the existing account", user, signup)
	}
}

func TestInviteOnly_OpenMagicLinkPassesTheRefusalThrough(t *testing.T) {
	db := setupTestDB(t)
	insertUserWithEmail(t, db, "member@example.com", "member")
	closeQuilt(t, db)

	raw := insertMagicLinkDB(t, db, "stranger@example.com")
	// here: true is the same path the asking browser takes.
	if _, err := OpenMagicLink(db, raw, "", true); !errors.Is(err, ErrInviteRequired) {
		t.Fatalf("err = %v, want ErrInviteRequired", err)
	}
}

func TestInviteOnly_CodeForANewAddressIsRefusedOnlyWithTheRightCode(t *testing.T) {
	db := setupTestDB(t)
	insertUserWithEmail(t, db, "member@example.com", "member")
	closeQuilt(t, db)

	_, code, err := GenerateMagicLinkLocal(db, "stranger@example.com", "")
	if err != nil {
		t.Fatal(err)
	}

	// A wrong code is the generic refusal, never the invitation answer: the
	// invitation answer is for somebody who has proven the address.
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	if _, _, err := VerifyMagicCode(db, "stranger@example.com", wrong); !errors.Is(err, ErrInvalidMagicCode) {
		t.Fatalf("wrong code: err = %v, want ErrInvalidMagicCode", err)
	}

	user, signup, err := VerifyMagicCode(db, "stranger@example.com", code)
	if !errors.Is(err, ErrInviteRequired) {
		t.Fatalf("right code: err = %v, want ErrInviteRequired", err)
	}
	if user != nil || signup != "" || signupTokenCount(t, db) != 0 {
		t.Fatal("a refused code must issue no signup token")
	}
	if _, _, err := VerifyMagicCode(db, "stranger@example.com", code); !errors.Is(err, ErrInvalidMagicCode) {
		t.Errorf("reused code: err = %v, want ErrInvalidMagicCode (row spent)", err)
	}
}

func TestInviteOnly_ExistingAccountSignsInByCode(t *testing.T) {
	db := setupTestDB(t)
	id := insertUserWithEmail(t, db, "member@example.com", "member")
	closeQuilt(t, db)

	_, code, err := GenerateMagicLinkLocal(db, "member@example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	user, _, err := VerifyMagicCode(db, "member@example.com", code)
	if err != nil || user == nil || user.ID != id {
		t.Fatalf("got %v, %v; want the existing account", user, err)
	}
}

func TestInviteOnly_SignupTokenIssuedBeforeClosingStopsWorking(t *testing.T) {
	db := setupTestDB(t)
	insertUserWithEmail(t, db, "member@example.com", "member")

	_, signup, err := VerifyMagicLink(db, insertMagicLinkDB(t, db, "early@example.com"))
	if err != nil || signup == "" {
		t.Fatalf("open quilt should issue a signup token: %v", err)
	}
	closeQuilt(t, db)

	if _, err := CompleteSignup(db, signup, "early", "", ""); !errors.Is(err, ErrInviteRequired) {
		t.Fatalf("err = %v, want ErrInviteRequired", err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM users WHERE email = 'early@example.com'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Error("an account was created on a closed quilt")
	}
}

func TestInviteOnly_InviteStillCreatesAnAccount(t *testing.T) {
	db := setupTestDB(t)
	adminID := createTestAdmin(t, db)
	closeQuilt(t, db)

	raw, err := GenerateInviteLink(db, adminID, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	user, err := RedeemInviteLink(db, raw, "invited", "", "invited@example.com")
	if err != nil {
		t.Fatalf("RedeemInviteLink: %v", err)
	}
	if user.Username != "invited" || user.Role != "member" {
		t.Errorf("got %q (%s), want invited (member)", user.Username, user.Role)
	}
}

// A quilt provisioned closed is still claimed by its operator: with no
// accounts the switch does not apply, and the bootstrap token is the lock.
func TestInviteOnly_FirstAccountIsClaimedWithTheBootstrapToken(t *testing.T) {
	db := setupTestDB(t)
	boot := useBootstrapToken(t)
	closeQuilt(t, db)

	_, signup, err := VerifyMagicLink(db, insertMagicLinkDB(t, db, "operator@example.com"))
	if err != nil || signup == "" {
		t.Fatalf("fresh closed quilt should still issue a signup token: %v", err)
	}
	if _, err := CompleteSignup(db, signup, "operator", "", ""); !errors.Is(err, ErrBootstrapToken) {
		t.Fatalf("without the bootstrap token: err = %v, want ErrBootstrapToken", err)
	}
	first, err := CompleteSignup(db, signup, "operator", "", boot)
	if err != nil {
		t.Fatalf("CompleteSignup with the bootstrap token: %v", err)
	}
	if first.Role != "admin" {
		t.Errorf("first account role = %q, want admin", first.Role)
	}

	// From the first account on, the switch applies.
	if _, _, err := VerifyMagicLink(db, insertMagicLinkDB(t, db, "second@example.com")); !errors.Is(err, ErrInviteRequired) {
		t.Errorf("second address: err = %v, want ErrInviteRequired", err)
	}
}

func TestInviteOnly_OffByDefault(t *testing.T) {
	db := setupTestDB(t)
	insertUserWithEmail(t, db, "member@example.com", "member")
	if settings.InviteOnly(db) {
		t.Fatal("a fresh quilt should take new accounts")
	}
	if _, signup, err := VerifyMagicLink(db, insertMagicLinkDB(t, db, "new@example.com")); err != nil || signup == "" {
		t.Fatalf("open quilt: signup %q, err %v", signup, err)
	}
}
