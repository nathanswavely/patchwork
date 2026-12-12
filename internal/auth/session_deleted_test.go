package auth

import (
	"testing"
	"time"
)

func TestValidateSession_RejectsDeletedUser(t *testing.T) {
	db := setupTestDB(t)

	userID := NewUUIDv7()
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := db.Exec(
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (?, ?, ?, 'member', ?, ?)`,
		userID, "deleted-sess-user", "Deleted Sess User", now, now,
	); err != nil {
		t.Fatalf("create user: %v", err)
	}

	rawToken, err := CreateSession(db, userID, "127.0.0.1", "test-agent")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	u, err := ValidateSession(db, rawToken)
	if err != nil || u == nil {
		t.Fatalf("expected active user session to validate, got user=%v err=%v", u, err)
	}

	// Mark the account deleted (tombstoned) while leaving the session row intact.
	if _, err := db.Exec(`UPDATE users SET deleted_at = ? WHERE id = ?`, now, userID); err != nil {
		t.Fatalf("mark user deleted: %v", err)
	}

	u, err = ValidateSession(db, rawToken)
	if err != nil {
		t.Fatalf("ValidateSession returned unexpected error for deleted user: %v", err)
	}
	if u != nil {
		t.Fatalf("ValidateSession accepted session belonging to deleted user %s", u.ID)
	}
}

func TestListUserSessions_ReturnsErrorOnDBFailure(t *testing.T) {
	db := setupTestDB(t)

	userID := NewUUIDv7()
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := db.Exec(
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (?, ?, ?, 'member', ?, ?)`,
		userID, "list-sess-user", "List Sess User", now, now,
	); err != nil {
		t.Fatalf("create user: %v", err)
	}

	rawToken, err := CreateSession(db, userID, "127.0.0.1", "test-agent")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	// Corrupt a row column type (NULL in NOT NULL-expected string scan) or drop
	// table to verify errors are surfaced rather than silently swallowed.
	_ = db.Close()
	if _, err := ListUserSessions(db, userID, rawToken); err == nil {
		t.Fatal("expected ListUserSessions to return error on closed DB")
	}
}
