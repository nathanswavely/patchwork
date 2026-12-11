package database

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// TestOpen_WALImmediateTxLockPreventsBusySnapshot verifies that Open sets
// _txlock=immediate on the read-write pool so concurrent read-then-write
// transactions wait on _busy_timeout instead of failing immediately with
// SQLITE_BUSY_SNAPSHOT under WAL.
func TestOpen_WALImmediateTxLockPreventsBusySnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal_txlock.db")
	db, err := Open(path, nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = db.Close() }()

	if _, err := db.Exec(`CREATE TABLE counter (id INTEGER PRIMARY KEY, val INTEGER NOT NULL);
		INSERT INTO counter (id, val) VALUES (1, 0);`); err != nil {
		t.Fatalf("seed counter: %v", err)
	}

	const workers = 12
	var wg sync.WaitGroup
	errs := make(chan error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tx, err := db.Begin()
			if err != nil {
				errs <- err
				return
			}
			var v int
			if err := tx.QueryRow(`SELECT val FROM counter WHERE id = 1`).Scan(&v); err != nil {
				_ = tx.Rollback()
				errs <- err
				return
			}
			// Hold the read snapshot briefly before upgrading/writing; with
			// deferred BEGIN under WAL this triggers SQLITE_BUSY_SNAPSHOT.
			time.Sleep(3 * time.Millisecond)
			if _, err := tx.Exec(`UPDATE counter SET val = ? WHERE id = 1`, v+1); err != nil {
				_ = tx.Rollback()
				errs <- err
				return
			}
			if err := tx.Commit(); err != nil {
				errs <- err
				return
			}
		}()
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Fatalf("concurrent WAL read-then-write tx failed: %v", err)
	}

	var finalVal int
	if err := db.QueryRow(`SELECT val FROM counter WHERE id = 1`).Scan(&finalVal); err != nil {
		t.Fatalf("read final counter: %v", err)
	}
	if finalVal != workers {
		t.Fatalf("final counter = %d, want %d", finalVal, workers)
	}
}

// TestWipe_RestoresForeignKeysAfterCanceledContext verifies that when Wipe is
// canceled after disabling foreign keys on a pooled connection, PRAGMA
// foreign_keys = ON is still restored using a fresh background context so the
// connection is never returned to the pool with foreign keys disabled.
func TestWipe_RestoresForeignKeysAfterCanceledContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wipe_fk.db")
	db, err := Open(path, nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = db.Close() }()

	if _, err := db.Exec(`
		CREATE TABLE parents (id TEXT PRIMARY KEY);
		CREATE TABLE children (id TEXT PRIMARY KEY, parent_id TEXT NOT NULL REFERENCES parents(id));
		INSERT INTO parents (id) VALUES ('p1');
		INSERT INTO children (id, parent_id) VALUES ('c1', 'p1');
	`); err != nil {
		t.Fatalf("create schema: %v", err)
	}

	// Keep the pool small so the connection used by Wipe is definitely reused.
	db.SetMaxOpenConns(2)

	// Hold the SQLite write lock on connection 1 so Wipe's BeginTx blocks and
	// hits its context deadline right after executing PRAGMA foreign_keys = OFF
	// on connection 2.
	blockerTx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin blocker tx: %v", err)
	}
	if _, err := blockerTx.Exec(`INSERT INTO parents (id) VALUES ('p2')`); err != nil {
		_ = blockerTx.Rollback()
		t.Fatalf("blocker insert: %v", err)
	}

	wipeCtx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	wipeErr := db.Wipe(wipeCtx)
	if wipeErr == nil {
		_ = blockerTx.Rollback()
		t.Fatal("expected Wipe to fail when context times out while write lock is held")
	}

	if err := blockerTx.Rollback(); err != nil {
		t.Fatalf("rollback blocker tx: %v", err)
	}

	// Every pooled connection must still enforce foreign keys.
	for i := 0; i < 6; i++ {
		var fk int
		if err := db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
			t.Fatalf("check PRAGMA foreign_keys (iter %d): %v", i, err)
		}
		if fk != 1 {
			t.Fatalf("PRAGMA foreign_keys = %d on pooled conn after failed Wipe, want 1", fk)
		}
		if _, err := db.Exec(`INSERT INTO children (id, parent_id) VALUES (?, 'missing-parent')`, "orphan-"+string(rune('a'+i))); err == nil {
			t.Fatalf("iter %d: orphan FK insert succeeded — foreign keys were left OFF on pooled conn", i)
		}
	}
}
