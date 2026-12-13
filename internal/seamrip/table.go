package seamrip

// Column describes one exported field. Remap marks ID columns whose values
// must be rewritten through the old→new ID map on import. Nullable remap
// columns (parent_id, reviewed_by, ...) import as NULL when absent.
// Default fills the value when an archive row lacks the key entirely —
// how columns added after an archive was written stay importable (the
// INSERT names every column, so the table's own DEFAULT never applies).
type Column struct {
	Name    string
	Remap   bool
	Default any
	// Soft marks a nullable reference that is not worth losing the row over:
	// if the row only fails to insert because of it, the importer retries
	// with the column NULL. A reject's reason comment is one: the vote
	// counts, and dropping it could flip a consensus outcome on the fork.
	Soft bool
}

// Table binds an export file to the query that fills it and the insert that
// restores it. Import inserts happen in Tables() order, so parents precede
// children.
type Table struct {
	File    string
	Name    string // SQL table name for import
	Query   string
	Columns []Column
}

func cols(spec ...Column) []Column { return spec }
func c(name string) Column         { return Column{Name: name} }
func id(name string) Column        { return Column{Name: name, Remap: true} }

// def is c() with a fallback for rows from archives older than the column.
func def(name string, fallback any) Column {
	return Column{Name: name, Default: fallback}
}
