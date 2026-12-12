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

// ReadmeText documents the archive layout for humans opening the export.
const ReadmeText = `Patchwork Data Export (Seamrip)
===============================

This archive contains the portable data of a Patchwork instance: patches,
people, memberships, council seats and their terms, events (with the
patches they are linked to and the calendar feeds they were pulled from),
proposals with votes — election candidates and approval ballots included
— records of what was decided elsewhere, governance documents and
discussion, claims, and notification preferences.

Deliberately NOT included: credentials, sessions, recovery codes,
invite/magic/signup links, ActivityPub keys and identifiers, remote
followers, audit log, content reports, and the Label (the stewardship
disclosure — docs/adr/023: the fork has different stewards, a different
server, and a different bill, so it writes its own). A new instance mints
its own identity on first boot; import prefills the new Label with a
removable "seamripped from" line pointing back here.

To import into a fresh Patchwork database:
  go run ./cmd/import -db ./new-patchwork.db -in ./export/

Import rewrites every ID (relationships are preserved) and writes the
old-to-new mapping to id_map.json. People sign in again on the new instance
via magic link (same email) or a fresh invite link.
`
