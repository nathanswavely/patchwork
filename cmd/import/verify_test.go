package main

import (
	"context"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	patchwork "github.com/patchwork-toolkit/patchwork"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/seamrip"
)

// A steward restoring a seamrip trusts the exit status, so only an import
// that wrote the whole archive and passed both checks may call itself
// complete (GitHub issue 645).

func freshDB(t *testing.T) *database.DB {
	t.Helper()
	migrations, err := fs.Sub(patchwork.MigrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(filepath.Join(t.TempDir(), "import.db"), migrations)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func archive(files map[string][]map[string]any) func(string) ([]map[string]any, error) {
	return func(name string) ([]map[string]any, error) { return files[name], nil }
}

func runImport(t *testing.T, db *database.DB, files map[string][]map[string]any) (verification, string) {
	t.Helper()
	_, results, err := seamrip.Import(db, archive(files), auth.NewUUIDv7)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	v := verify(db.DB, results)
	return v, v.report()
}

func TestImport_ACleanRestoreIsComplete(t *testing.T) {
	// A real archive: one person, exported the way a seamrip is.
	src := freshDB(t)
	if _, err := src.Exec(`INSERT INTO users (id, username, display_name) VALUES ('u1', 'ada', 'Ada')`); err != nil {
		t.Fatal(err)
	}
	files := map[string][]map[string]any{}
	if err := seamrip.Export(src, func(tb seamrip.Table, items []map[string]any) error {
		files[tb.File] = items
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(files["users.json"]) == 0 {
		t.Fatal("the export carried nobody; the test is not testing a restore")
	}

	v, out := runImport(t, freshDB(t), files)
	if !v.complete() {
		t.Fatalf("a clean restore should be complete:\n%s", out)
	}
	if !strings.Contains(out, "Import complete.") || strings.Contains(out, "INCOMPLETE") {
		t.Errorf("clean restore reported:\n%s", out)
	}
}

func TestImport_ARefusedRowIsNotComplete(t *testing.T) {
	db := freshDB(t)
	// A membership whose person and patch are not in the archive: the
	// foreign keys refuse it on every pass.
	v, out := runImport(t, db, map[string][]map[string]any{
		"memberships.json": {{"id": "m-old", "user_id": "nobody", "node_id": "nowhere",
			"role": "member", "status": "active", "joined_at": "2026-01-01T00:00:00Z"}},
	})
	if v.complete() {
		t.Fatalf("an archive with a refused row reported complete:\n%s", out)
	}
	if !strings.Contains(out, "Import INCOMPLETE") || !strings.Contains(out, "memberships") {
		t.Errorf("summary should name the table:\n%s", out)
	}
	if !strings.Contains(out, "FOREIGN KEY") {
		t.Errorf("summary should carry the database's reason:\n%s", out)
	}
	if strings.Contains(out, "Import complete.") {
		t.Errorf("an incomplete import must not also say it is complete:\n%s", out)
	}
}

func TestImport_AnOrphanedRowFailsTheForeignKeyCheck(t *testing.T) {
	db := freshDB(t)
	ctx := context.Background()
	// Write an orphan the way a pass with foreign keys off would, on one
	// connection so the pragma applies to the insert.
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO memberships (id, user_id, node_id, role, status, joined_at)
		VALUES ('m1', 'nobody', 'nowhere', 'member', 'active', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
		t.Fatal(err)
	}
	conn.Close()

	v := verify(db.DB, nil)
	out := v.report()
	if v.complete() {
		t.Fatalf("an orphaned row passed verification:\n%s", out)
	}
	if len(v.fk) < 2 { // both references name nothing
		t.Errorf("want a violation per broken reference, got %+v", v.fk)
	}
	if !strings.Contains(out, "FK check:    2 violations") ||
		!strings.Contains(out, "memberships → ") {
		t.Errorf("FK report should count and place the violations:\n%s", out)
	}
}
