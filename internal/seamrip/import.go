package seamrip

import (
	"fmt"
	"log"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// The two kinds of bundle, written into instance.json (and, for a member
// seamrip, manifest.json beside it) so an importer can tell them apart
// instead of assuming. They differ in one way that matters at the far end:
// a full seamrip carries email addresses and a member seamrip does not, so
// people re-join the fork of a member seamrip by invitation rather than by
// magic link. An archive written before this key existed has no `kind`; it
// is a full seamrip, and KindFor says so.
const (
	KindFull   = "seamrip"
	KindMember = "member-seamrip"
)

// KindFor normalizes the `kind` field of an archive's instance manifest.
func KindFor(kind string) string {
	if kind == KindMember {
		return KindMember
	}
	return KindFull
}

// SentinelUserID owns unclaimed patches. It exists in every database (created
// by migration 015) and is excluded from export, so it maps to itself.
const SentinelUserID = "00000000-0000-0000-0000-000000000000"

// ImportResult reports what happened per table.
type ImportResult struct {
	Table    string
	Imported int
	Skipped  int
	Errors   []string
	// Reason is the database's refusal of the last row it could not
	// insert, so a partial import can say why. It means something only
	// when Skipped is above zero: a row refused on one pass may go in on
	// the next.
	Reason string
}

// Import inserts previously exported data into db inside a single transaction,
// minting a new ID for every record while preserving relationships. read
// returns the decoded rows for an export file (nil for a missing file — the
// table is skipped). newID mints fresh IDs (auth.NewUUIDv7 in production;
// injected to avoid an import cycle). It returns the old→new ID map alongside
// per-table counts.
func Import(db *database.DB, read func(file string) ([]map[string]any, error), newID func() string) (map[string]string, []ImportResult, error) {
	tx, err := db.Begin()
	if err != nil {
		return nil, nil, fmt.Errorf("begin import: %w", err)
	}
	defer tx.Rollback()

	idMap := map[string]string{SentinelUserID: SentinelUserID}

	// remap rewrites an exported ID through the map, minting on first sight.
	// nil/empty stays nil so nullable FK columns import as NULL.
	remap := func(old any) any {
		s, ok := old.(string)
		if !ok || s == "" {
			return nil
		}
		if mapped, exists := idMap[s]; exists {
			return mapped
		}
		minted := newID()
		idMap[s] = minted
		return minted
	}

	var results []ImportResult
	for _, t := range Tables() {
		items, err := read(t.File)
		if err != nil {
			return nil, nil, fmt.Errorf("read %s: %w", t.File, err)
		}
		if items == nil {
			results = append(results, ImportResult{Table: t.Name})
			continue
		}

		names := make([]string, len(t.Columns))
		placeholders := make([]string, len(t.Columns))
		for i, col := range t.Columns {
			names[i] = col.Name
			placeholders[i] = "?"
		}
		insert := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
			t.Name, strings.Join(names, ", "), strings.Join(placeholders, ", "))

		res := ImportResult{Table: t.Name}
		// Rows can reference other rows in the same table (threaded comment
		// parent_id), so retry failures until a pass makes no progress.
		pending := items
		for len(pending) > 0 {
			var failed []map[string]any
			var failedErrs []error
			for _, item := range pending {
				args := make([]any, len(t.Columns))
				for i, col := range t.Columns {
					v, present := item[col.Name]
					if !present && col.Default != nil {
						// Archive predates this column (docs/adr/031 added
						// provenance to events): apply the schema default
						// rather than binding NULL into a NOT NULL column.
						v = col.Default
					}
					if col.Remap {
						args[i] = remap(v)
					} else {
						args[i] = v
					}
				}
				_, err := tx.Exec(insert, args...)
				if err != nil {
					// Retry once without the soft references, which are
					// the only thing this row can be missing that another
					// pass would not supply.
					softened := false
					for i, col := range t.Columns {
						if col.Soft && args[i] != nil {
							args[i] = nil
							softened = true
						}
					}
					if softened {
						_, err = tx.Exec(insert, args...)
					}
				}
				if err != nil {
					res.Reason = err.Error()
					failed = append(failed, item)
					failedErrs = append(failedErrs, err)
					continue
				}
				res.Imported++
			}
			if len(failed) == len(pending) {
				res.Skipped = len(failed)
				for i, item := range failed {
					msg := fmt.Sprintf("id=%v: %v", item["id"], failedErrs[i])
					res.Errors = append(res.Errors, msg)
					log.Printf("warning: seamrip import skipped %s row (%s)", t.Name, msg)
				}
				break
			}
			pending = failed
		}
		results = append(results, res)
	}

	// start_on_my_quilt stays behind, so an imported account would take the
	// column's SQL default, which is still migration 036's 0. A signed-in
	// person starts on their own quilt (docs/adr/2026-12-04-a-signed-in-
	// person-starts-on-their-own-quilt.md), and that default lives in code
	// because SQLite cannot change a column default without a table rebuild.
	if _, err := tx.Exec(`UPDATE users SET start_on_my_quilt = 1`); err != nil {
		return nil, nil, fmt.Errorf("set landing default: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("commit import: %w", err)
	}

	return idMap, results, nil
}
