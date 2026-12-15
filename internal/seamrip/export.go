package seamrip

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// Export runs every table query inside a read-only snapshot transaction and
// hands the rows to sink, one call per table, in Tables() order.
func Export(db *database.DB, sink func(t Table, items []map[string]any) error) error {
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("begin export snapshot: %w", err)
	}
	defer tx.Rollback()

	for _, t := range Tables() {
		items, err := queryTable(tx, t)
		if err != nil {
			return err
		}
		if err := sink(t, items); err != nil {
			return err
		}
	}
	return nil
}

func queryTable(q querier, t Table) ([]map[string]any, error) {
	return scanRows(q, t.Query, t.Columns, nil)
}
