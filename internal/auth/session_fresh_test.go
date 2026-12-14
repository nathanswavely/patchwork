package auth

import (
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
)

func TestSessionIsFresh(t *testing.T) {
	db := setupTestDB(t)

	userID := NewUUIDv7()
	now := clock.Now()
	if _, err := db.Exec(
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (?, ?, ?, 'member', ?, ?)`,
		userID, "fresh-test", "Fresh Test", now, now,
	); err != nil {
		t.Fatalf("create user: %v", err)
	}

	rawToken, err := CreateSession(db, userID, "127.0.0.1", "test-agent")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	if !SessionIsFresh(db, rawToken, FreshSessionWindow) {
		t.Fatal("newly created session reported as stale")
	}

	if SessionIsFresh(db, rawToken, 0) {
		t.Fatal("non-positive window reported as fresh")
	}

	if SessionIsFresh(db, "", FreshSessionWindow) {
		t.Fatal("empty token reported as fresh")
	}

	if SessionIsFresh(db, "nonexistent-token", FreshSessionWindow) {
		t.Fatal("unknown token reported as fresh")
	}

	// Backdate session beyond FreshSessionWindow -> stale.
	staleAt := clock.Format(time.Now().UTC().Add(-(FreshSessionWindow + time.Minute)))
	if _, err := db.Exec(`UPDATE sessions SET created_at = ? WHERE token = ?`, staleAt, HashToken(rawToken)); err != nil {
		t.Fatalf("backdate session: %v", err)
	}
	if SessionIsFresh(db, rawToken, FreshSessionWindow) {
		t.Fatal("stale session (> 15m) reported as fresh")
	}

	// Malformed timestamp fails closed.
	if _, err := db.Exec(`UPDATE sessions SET created_at = ? WHERE token = ?`, "not-a-timestamp", HashToken(rawToken)); err != nil {
		t.Fatalf("corrupt created_at: %v", err)
	}
	if SessionIsFresh(db, rawToken, FreshSessionWindow) {
		t.Fatal("malformed created_at reported as fresh")
	}
}
