package seamrip

import "github.com/patchwork-toolkit/patchwork/internal/database"

// Export runs every table query and hands the rows to sink, one call per
// table, in Tables() order.
func Export(db *database.DB, sink func(t Table, items []map[string]any) error) error {
	for _, t := range Tables() {
		items, err := queryTable(db, t)
		if err != nil {
			return err
		}
		if err := sink(t, items); err != nil {
			return err
		}
	}
	return nil
}

func queryTable(db *database.DB, t Table) ([]map[string]any, error) {
	return scanRows(db, t.Query, t.Columns, nil)
}
