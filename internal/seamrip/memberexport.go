package seamrip

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/database"
)

type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

// memberQuery wraps a table's own query in the viewer's member view. The
// column list is the table's, in order, so the rows this returns are the
// same shape the admin export writes — a member seamrip is the same archive
// with fewer rows in it and some fields emptied.
func memberQuery(t Table, v MemberView) string {
	cols := make([]string, len(t.Columns))
	for i, col := range t.Columns {
		if expr, replaced := v.Cols[col.Name]; replaced {
			cols[i] = "(" + expr + ") AS " + col.Name
			continue
		}
		cols[i] = col.Name
	}
	q := fmt.Sprintf("SELECT %s FROM (%s) AS mv", strings.Join(cols, ", "), t.Query)
	if v.Where != "" {
		q += " WHERE " + v.Where
	}
	return q
}

// MemberExport writes the member seamrip: the same tables the admin export
// writes, narrowed to the rows viewerID may already read, with people
// reduced to stubs. sink is called once per table in Tables() order, so a
// consumer writing a zip or a directory of files needs no other knowledge.
//
// Two passes, and the second one is why. Every table but `users` is queried
// through its member view; while that happens, MemberExport collects the
// user ids those rows name, reading the columns from the schema's own
// foreign keys into `users` rather than from a hand-kept list. Then `users`
// is exported restricted to exactly that set.
//
// The closure is not a nicety. The import mints a new id for every value in
// a remapped column, so a membership naming a person the archive left out
// would arrive pointing at a users row that does not exist, and SQLite would
// refuse the insert — a silent row loss in the mechanism whose whole job is
// not to lose rows. Deriving the set from the FKs means a new
// user-referencing column joins the closure the day it is added.
func MemberExport(db *database.DB, viewerID string, sink func(t Table, items []map[string]any) error) error {
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("begin member export snapshot: %w", err)
	}
	defer tx.Rollback()

	tables := Tables()
	rows := make(map[string][]map[string]any, len(tables))

	// The viewer is always in the bundle: they are the person seeding the
	// fork, and a bundle whose own author is missing reads as a mistake.
	people := map[string]bool{viewerID: true}

	for _, t := range tables {
		if t.Name == "users" {
			continue
		}
		v, ok := t.View()
		if !ok {
			return fmt.Errorf("table %s has no member-view rule", t.Name)
		}
		if v.Never {
			rows[t.Name] = []map[string]any{}
			continue
		}
		items, err := queryMemberTable(tx, t, v, viewerID)
		if err != nil {
			return fmt.Errorf("member export %s: %w", t.Name, err)
		}
		rows[t.Name] = items

		refs, err := userRefColumns(tx, t.Name)
		if err != nil {
			return fmt.Errorf("member export %s: %w", t.Name, err)
		}
		for _, col := range refs {
			for _, item := range items {
				if s, ok := item[col].(string); ok && s != "" && s != SentinelUserID {
					people[s] = true
				}
			}
		}
	}

	for _, t := range tables {
		if t.Name != "users" {
			continue
		}
		v, _ := t.View()
		all, err := queryMemberTable(tx, t, v, viewerID)
		if err != nil {
			return fmt.Errorf("member export users: %w", err)
		}
		stubs := []map[string]any{}
		for _, item := range all {
			if s, ok := item["id"].(string); ok && people[s] {
				stubs = append(stubs, item)
			}
		}
		rows["users"] = stubs
	}

	// Release the read snapshot before streaming rows to the sink.
	tx.Rollback()

	for _, t := range tables {
		if err := sink(t, rows[t.Name]); err != nil {
			return err
		}
	}
	return nil
}

// queryMemberTable runs one table's member-view query. Every `?` in the
// wrapped SQL binds the viewer's id — the only parameter a member view has,
// which is what stops one from being written to reach another person's rows.
func queryMemberTable(q querier, t Table, v MemberView, viewerID string) ([]map[string]any, error) {
	qStr := memberQuery(t, v)
	args := make([]any, strings.Count(qStr, "?"))
	for i := range args {
		args[i] = viewerID
	}
	return scanRows(q, qStr, t.Columns, args)
}

// scanRows reads a result set into column-keyed maps, the shape Import
// reads back.
func scanRows(q querier, query string, columns []Column, args []any) ([]map[string]any, error) {
	rs, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rs.Close()

	items := []map[string]any{}
	for rs.Next() {
		values := make([]any, len(columns))
		ptrs := make([]any, len(columns))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rs.Scan(ptrs...); err != nil {
			return nil, err
		}
		item := make(map[string]any, len(columns))
		for i, col := range columns {
			if b, ok := values[i].([]byte); ok {
				item[col.Name] = string(b)
			} else {
				item[col.Name] = values[i]
			}
		}
		items = append(items, item)
	}
	return items, rs.Err()
}

// userRefColumns returns the columns of a table whose foreign key points at
// `users`. Read from the schema so the closure above cannot fall behind a
// migration: a column added with `REFERENCES users(id)` is in the answer the
// moment it exists.
func userRefColumns(q querier, table string) ([]string, error) {
	rs, err := q.Query(`SELECT "from" FROM pragma_foreign_key_list(?) WHERE "table" = 'users'`, table)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var cols []string
	for rs.Next() {
		var col string
		if err := rs.Scan(&col); err != nil {
			return nil, err
		}
		cols = append(cols, col)
	}
	return cols, rs.Err()
}

// MemberReadmeText documents a member seamrip for whoever opens the archive.
// It differs from ReadmeText where the bundles differ, and says so: this one
// is a view, it carries no addresses, and the fork re-invites its people.
const MemberReadmeText = `Patchwork Member Seamrip
========================

This archive is one member's view of a Patchwork quilt, in the same format
as a full seamrip, so a community can stand itself up again elsewhere
without waiting for an administrator. manifest.json says who took it, when,
and from where.

It carries what that person could already read: public patches and the
private ones they belong to, the member lists they can see, events,
charters, proposals with their votes and discussion, seats and the records
of what was decided elsewhere.

It does NOT carry other people's secrets. There are no email addresses in
it, so nobody can be signed in on the new quilt from this file alone.
People travel as stubs — a username, a display name, an avatar — which is
enough for the memberships to keep their shape, so the threads between
patches survive the move. The new quilt invites people back the way the
old one did, and each person re-joins by choice and sets their own
visibility again.

Also absent: hidden memberships outside the patches the person belongs to,
members-only charters and events from patches they are not in, every
patch's noticeboard, contact cards, calendar feed URLs for patches they do
not administer, claims, reports, and the audit log.

WHAT TO DO WITH THIS FILE

Any Patchwork can read it. Give it to whoever sets up the new quilt and
they can load your community into it: the patches, the people's names,
who was in what, and everything those patches had decided. You do not
need to do anything technical with it yourself, and it is no use to
anyone as a way into this quilt or into your account.

Keep it somewhere you will still have it later. It is a photograph of
the day it was taken and it does not update itself.

FOR WHOEVER SETS UP THE NEW QUILT

Unzip it anywhere. -in is the folder you unzipped it into, whatever it is
called; the JSON files sit directly inside it. From a Patchwork checkout:
  go run ./cmd/import -db ./new-patchwork.db -in ./that-folder/

Import rewrites every ID and writes the old-to-new mapping to id_map.json.
`
