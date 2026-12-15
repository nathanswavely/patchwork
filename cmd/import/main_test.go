package main

import (
	"io/fs"
	"path/filepath"
	"testing"

	patchwork "github.com/patchwork-toolkit/patchwork"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/seamrip"
)

func openTestDB(t *testing.T) *database.DB {
	t.Helper()
	migrations, err := fs.Sub(patchwork.MigrationsFS, "migrations")
	if err != nil {
		t.Fatalf("migrations fs: %v", err)
	}
	db, err := database.Open(filepath.Join(t.TempDir(), "test.db"), migrations)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestEnsureEmptyTargetDB(t *testing.T) {
	t.Run("fresh database with only sentinel user passes", func(t *testing.T) {
		db := openTestDB(t)
		if err := ensureEmptyTargetDB(db); err != nil {
			t.Fatalf("fresh db should pass: %v", err)
		}
	})

	t.Run("database with non-sentinel user is refused", func(t *testing.T) {
		db := openTestDB(t)
		if _, err := db.Exec(
			`INSERT INTO users (id, email, username, display_name, role, created_at, updated_at)
			 VALUES ('u-1', 'a@example.com', 'alice', 'Alice', 'member', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		); err != nil {
			t.Fatal(err)
		}
		if err := ensureEmptyTargetDB(db); err == nil {
			t.Fatal("expected non-empty db (with user) to be refused")
		}
	})

	t.Run("database with existing node is refused", func(t *testing.T) {
		db := openTestDB(t)
		if _, err := db.Exec(
			`INSERT INTO nodes (id, owner_id, name, slug, description, visibility, membership_policy, status, created_at, updated_at)
			 VALUES ('n-1', ?, 'Patch', 'patch', '', 'public', 'open', 'active', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
			seamrip.SentinelUserID,
		); err != nil {
			t.Fatal(err)
		}
		if err := ensureEmptyTargetDB(db); err == nil {
			t.Fatal("expected non-empty db (with patch) to be refused")
		}
	})
}
