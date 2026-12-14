package main

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/seamrip"
)

// exitIncomplete is the status of an import that wrote a database but cannot
// vouch for it: rows were refused, or the checks afterwards found a problem
// or could not run. It is apart from log.Fatalf's 1, which means nothing
// usable was written, so a script restoring a seamrip can tell "stopped"
// from "finished with gaps" without reading the output.
const exitIncomplete = 2

// fkViolation is one row of PRAGMA foreign_key_check: a row in Table whose
// reference into Parent names nothing. RowID is invalid for a table declared
// WITHOUT ROWID.
type fkViolation struct {
	Table  string
	RowID  sql.NullInt64
	Parent string
}

// checkIntegrity runs PRAGMA integrity_check and returns its findings, or
// nil when the database is sound. SQLite answers a single row "ok" for a
// sound database and one row per problem otherwise.
func checkIntegrity(db *sql.DB) ([]string, error) {
	rows, err := db.Query("PRAGMA integrity_check")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return nil, err
		}
		found = append(found, line)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(found) == 1 && found[0] == "ok" {
		return nil, nil
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("integrity_check returned no rows")
	}
	return found, nil
}

// checkForeignKeys returns every row whose reference names nothing. The
// import runs with foreign keys on, so a broken reference is normally
// refused at insert and counted as skipped; this is the second look that
// catches anything a pass let through.
func checkForeignKeys(db *sql.DB) ([]fkViolation, error) {
	rows, err := db.Query("PRAGMA foreign_key_check")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []fkViolation
	for rows.Next() {
		var v fkViolation
		var fkid int64
		if err := rows.Scan(&v.Table, &v.RowID, &v.Parent, &fkid); err != nil {
			return nil, err
		}
		found = append(found, v)
	}
	return found, rows.Err()
}

// verification is what the import can say about the database it wrote.
type verification struct {
	skipped   []seamrip.ImportResult
	integrity []string
	fk        []fkViolation
	errs      []string // a check that could not run, or an output not written
}

// verify gathers the import's own refusals and the two checks afterwards.
func verify(db *sql.DB, results []seamrip.ImportResult) verification {
	var v verification
	for _, r := range results {
		if r.Skipped > 0 {
			v.skipped = append(v.skipped, r)
		}
	}
	var err error
	if v.integrity, err = checkIntegrity(db); err != nil {
		v.errs = append(v.errs, "integrity check could not run: "+err.Error())
	}
	if v.fk, err = checkForeignKeys(db); err != nil {
		v.errs = append(v.errs, "foreign key check could not run: "+err.Error())
	}
	return v
}

func (v verification) complete() bool {
	return len(v.skipped) == 0 && len(v.integrity) == 0 && len(v.fk) == 0 && len(v.errs) == 0
}

// report returns the verification lines and the closing verdict. Only a
// complete import is called complete.
func (v verification) report() string {
	var b strings.Builder
	say := func(format string, a ...any) { b.WriteString(fmt.Sprintf(format, a...)) }
	if len(v.integrity) == 0 {
		say("\n  Integrity:   ok\n")
	} else {
		say("\n  Integrity:   %d problems\n", len(v.integrity))
		for _, line := range v.integrity {
			say("    %s\n", line)
		}
	}
	if len(v.fk) == 0 {
		say("  FK check:    ok\n")
	} else {
		say("  FK check:    %d violations\n", len(v.fk))
		byTable := map[string][]string{}
		var order []string
		for _, f := range v.fk {
			key := f.Table + " → " + f.Parent
			if _, seen := byTable[key]; !seen {
				order = append(order, key)
			}
			id := "?"
			if f.RowID.Valid {
				id = fmt.Sprint(f.RowID.Int64)
			}
			byTable[key] = append(byTable[key], id)
		}
		for _, key := range order {
			say("    %s: rowid %s\n", key, strings.Join(byTable[key], ", "))
		}
	}
	for _, e := range v.errs {
		say("  Error:       %s\n", e)
	}

	if v.complete() {
		say("\nImport complete.\n")
		return b.String()
	}
	say("\nImport INCOMPLETE. The database was written, but it is not the whole archive:\n")
	for _, r := range v.skipped {
		say("  %-28s %d rows refused", r.Table, r.Skipped)
		if r.Reason != "" {
			say(" (last: %s)", r.Reason)
		}
		say("\n")
	}
	if len(v.integrity) > 0 || len(v.fk) > 0 {
		say("  the checks above found problems\n")
	}
	if len(v.errs) > 0 {
		say("  something could not be checked or written; see Error above\n")
	}
	return b.String()
}
