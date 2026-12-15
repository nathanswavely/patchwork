package database

import (
	"context"
	"fmt"
	"log"
	"time"
)

// Wipe deletes every row from every data table, returning the database to
// first-run state while keeping the schema and migration history
// (docs/adr/014: wiping the quilt's data is not tearing down the
// deployment).
//
// All deletes happen in one transaction on a dedicated connection with
// foreign keys disabled — the pragma is per-connection and must be set
// outside a transaction, so the pool's other connections keep enforcing
// FKs throughout.
func (db *DB) Wipe(ctx context.Context) (retErr error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master
		WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name != 'schema_migrations'`)
	if err != nil {
		return fmt.Errorf("list tables: %w", err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		tables = append(tables, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire conn: %w", err)
	}
	defer func() {
		if err := conn.Close(); err != nil {
			log.Printf("database: wipe: close conn: %v", err)
		}
	}()

	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return fmt.Errorf("disable foreign keys: %w", err)
	}
	// The connection goes back to the pool afterwards, so always restore
	// foreign_keys = ON using a fresh background context (the caller's ctx may
	// have been canceled mid-wipe) and never silently swallow a restore error.
	restore := func() error {
		restoreCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := conn.ExecContext(restoreCtx, "PRAGMA foreign_keys = ON"); err != nil {
			log.Printf("database: wipe: failed to restore foreign_keys = ON: %v", err)
			return fmt.Errorf("restore foreign keys: %w", err)
		}
		return nil
	}
	restored := false
	defer func() {
		if !restored {
			if err := restore(); err != nil && retErr == nil {
				retErr = err
			}
		}
	}()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin wipe tx: %w", err)
	}
	for _, t := range tables {
		// Table names come from sqlite_master (our own schema), quoted
		// defensively anyway.
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM %q`, t)); err != nil {
			tx.Rollback()
			return fmt.Errorf("wipe %s: %w", t, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit wipe: %w", err)
	}
	restored = true
	if err := restore(); err != nil {
		return err
	}

	// Reclaim the space; best effort.
	if _, err := conn.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		log.Printf("database: wipe: wal_checkpoint(TRUNCATE): %v", err)
	}
	return nil
}
