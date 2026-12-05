package auth

import (
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// A signed-in person starts on their own quilt
// (docs/adr/2026-12-04-a-signed-in-person-starts-on-their-own-quilt.md).
// The column's SQL default is still migration 036's 0, because SQLite cannot
// change a default without rebuilding users, so every door that makes an
// account has to say 1 itself. A new door that forgets would quietly put its
// people back on the whole quilt; this is where it shows.
func TestNewAccountsStartOnMyQuilt(t *testing.T) {
	db := setupTestDB(t)
	boot := useBootstrapToken(t)

	_, signup, err := VerifyMagicLink(db, insertMagicLinkDB(t, db, "first@example.com"))
	if err != nil {
		t.Fatalf("VerifyMagicLink: %v", err)
	}
	byMagicLink, err := CompleteSignup(db, signup, "first-person", "", boot)
	if err != nil {
		t.Fatalf("CompleteSignup: %v", err)
	}
	assertStartsOnMyQuilt(t, db, byMagicLink.ID, "magic-link signup")

	invite, err := GenerateInviteLink(db, byMagicLink.ID, 1, nil)
	if err != nil {
		t.Fatalf("GenerateInviteLink: %v", err)
	}
	byInvite, err := RedeemInviteLink(db, invite, "invited-person", "", "")
	if err != nil {
		t.Fatalf("RedeemInviteLink: %v", err)
	}
	assertStartsOnMyQuilt(t, db, byInvite.ID, "invite redemption")
}

func assertStartsOnMyQuilt(t *testing.T, db *database.DB, userID, door string) {
	t.Helper()
	var v int
	if err := db.QueryRow(`SELECT start_on_my_quilt FROM users WHERE id = ?`, userID).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != 1 {
		t.Errorf("account made by %s: start_on_my_quilt = %d, want 1", door, v)
	}
}
