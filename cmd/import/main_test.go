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

func TestVerifyDatabaseDetectsFKViolations(t *testing.T) {
	db := openTestDB(t)

	integrity, fk, err := verifyDatabase(db)
	if err != nil {
		t.Fatalf("verify clean db: %v", err)
	}
	if integrity != "ok" || fk != 0 {
		t.Fatalf("clean db: integrity=%q fk=%d, want ok / 0", integrity, fk)
	}

	// Insert a broken FK row with foreign_keys temporarily off on a single
	// connection, then verify verifyDatabase actually catches it (the old
	// QueryRow(...).Scan(&int) silently reported 0 violations).
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA foreign_keys = OFF"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO nodes (id, owner_id, name, slug, description, visibility, membership_policy, status, created_at, updated_at)
		 VALUES ('n-bad', 'nonexistent-user', 'Broken', 'broken', '', 'public', 'open', 'active', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		t.Fatal(err)
	}

	integrity, fk, err = verifyDatabase(db)
	if err != nil {
		t.Fatalf("verify broken db: %v", err)
	}
	if integrity != "ok" {
		t.Fatalf("expected integrity ok, got %q", integrity)
	}
	if fk != 1 {
		t.Fatalf("expected 1 FK violation, got %d", fk)
	}
}
