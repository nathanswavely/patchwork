package database_test

import (
	"path/filepath"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// The two trust rebuilds, run against a database that already holds grants
// and requests
// (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md).
//
// A fresh migrate cannot show either working: it has no grant to carry
// across and no named patch to lose. trust_request_nodes is the half a
// rebuild of trust_requests gets wrong quietly, because the runner wraps the
// file in a transaction, foreign keys cannot be turned off inside one, and
// DROP TABLE cascades.

const patchTrustMigration = "20261208T042533_patch_granted_trust"

func TestTrustRebuildsKeepEveryRow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "patchwork.db")

	old, err := database.Open(path, migrationsBefore(t, patchTrustMigration))
	if err != nil {
		t.Fatalf("open pre-migration database: %v", err)
	}
	mustExec(t, old, `INSERT INTO users (id, username) VALUES ('u1', 'ada'), ('u2', 'steward')`)
	mustExec(t, old, `INSERT INTO nodes (id, owner_id, name, slug) VALUES ('n1', 'u2', 'One', 'one'), ('n2', 'u2', 'Two', 'two')`)
	mustExec(t, old, `INSERT INTO node_trusted_contributors (user_id, node_id, granted_by, granted_at, source)
		VALUES ('u1', 'n1', 'u2', '2026-10-01T00:00:00Z', 'suggestion'), ('u1', 'n2', 'u2', '2026-10-02T00:00:00Z', 'admin')`)
	mustExec(t, old, `INSERT INTO trust_requests (id, user_id, scope, message, status, note, granted_scope, decided_by, decided_at, created_at)
		VALUES ('r1', 'u1', 'patches', 'I book shows', 'declined', 'not yet', NULL, 'u2', '2026-10-03T00:00:00Z', '2026-10-01T00:00:00Z')`)
	mustExec(t, old, `INSERT INTO trust_requests (id, user_id, scope, created_at) VALUES ('r2', 'u1', 'patches', '2026-11-20T00:00:00Z')`)
	mustExec(t, old, `INSERT INTO trust_request_nodes (request_id, node_id) VALUES ('r1', 'n1'), ('r2', 'n1'), ('r2', 'n2')`)

	// The old CHECKs are still the old CHECKs.
	if _, err := old.Exec(`INSERT INTO node_trusted_contributors (user_id, node_id, granted_by, granted_at, source)
		VALUES ('u2', 'n1', 'u2', '2026-10-01T00:00:00Z', 'patch')`); err == nil {
		t.Fatal("the pre-migration schema accepted source 'patch'; this test is not testing what it says it is")
	}
	if _, err := old.Exec(`UPDATE trust_requests SET status = 'withdrawn' WHERE id = 'r2'`); err == nil {
		t.Fatal("the pre-migration schema accepted status 'withdrawn'; this test is not testing what it says it is")
	}
	if err := old.Close(); err != nil {
		t.Fatalf("close pre-migration database: %v", err)
	}

	db, err := database.Open(path, migrationsFS(t))
	if err != nil {
		t.Fatalf("run the migrations: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})

	count := func(query string) int {
		t.Helper()
		var n int
		if err := db.QueryRow(query).Scan(&n); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return n
	}

	// 1. Every grant crossed, with the source it was written with.
	if n := count(`SELECT COUNT(*) FROM node_trusted_contributors`); n != 2 {
		t.Errorf("grants after the rebuild = %d, want 2", n)
	}
	if n := count(`SELECT COUNT(*) FROM node_trusted_contributors WHERE user_id = 'u1' AND node_id = 'n1' AND source = 'suggestion' AND granted_by = 'u2'`); n != 1 {
		t.Error("the suggestion grant did not cross intact")
	}

	// 2. Every request crossed, answered ones with their answer.
	if n := count(`SELECT COUNT(*) FROM trust_requests`); n != 2 {
		t.Errorf("requests after the rebuild = %d, want 2", n)
	}
	if n := count(`SELECT COUNT(*) FROM trust_requests WHERE id = 'r1' AND status = 'declined' AND note = 'not yet' AND decided_by = 'u2' AND message = 'I book shows'`); n != 1 {
		t.Error("the declined request did not cross intact")
	}
	if n := count(`SELECT COUNT(*) FROM trust_requests WHERE id = 'r2' AND status = 'pending'`); n != 1 {
		t.Error("the pending request did not cross intact")
	}

	// 3. The patches each request names are still named. This is the row a
	//    plain DROP TABLE takes.
	if n := count(`SELECT COUNT(*) FROM trust_request_nodes`); n != 3 {
		t.Errorf("named patches after the rebuild = %d, want 3", n)
	}

	// 4. The cascade still works afterwards: the child table points at the
	//    rebuilt parent, not at a table that no longer exists.
	mustExec(t, db, `DELETE FROM trust_requests WHERE id = 'r1'`)
	if n := count(`SELECT COUNT(*) FROM trust_request_nodes WHERE request_id = 'r1'`); n != 0 {
		t.Error("deleting a request left its named patches behind; the foreign key did not survive the rebuild")
	}

	// 5. The new words are accepted, and a wrong one still is not.
	mustExec(t, db, `INSERT INTO node_trusted_contributors (user_id, node_id, granted_by, granted_at, source)
		VALUES ('u2', 'n1', 'u2', '2026-12-08T00:00:00Z', 'patch')`)
	mustExec(t, db, `UPDATE trust_requests SET status = 'withdrawn' WHERE id = 'r2'`)
	if _, err := db.Exec(`UPDATE trust_requests SET status = 'gone' WHERE id = 'r2'`); err == nil {
		t.Error("the rebuilt CHECK accepts any status")
	}
	if _, err := db.Exec(`INSERT INTO node_trusted_contributors (user_id, node_id, granted_by, granted_at, source)
		VALUES ('u2', 'n2', 'u2', '2026-12-08T00:00:00Z', 'elsewhere')`); err == nil {
		t.Error("the rebuilt CHECK accepts any source")
	}

	// 6. Both indexes were put back.
	for _, idx := range []string{"idx_node_trusted_contributors_node", "idx_trust_requests_user_status", "idx_trust_request_nodes_node"} {
		if n := count(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = '` + idx + `'`); n != 1 {
			t.Errorf("index %s is missing after the rebuild", idx)
		}
	}
}
