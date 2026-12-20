// Package seamrip defines the data-portability boundary of a Patchwork
// instance: which tables leave in an export and how they come back in an
// import. It is the single source of truth used by the admin zip endpoint
// (GET /api/v1/admin/export), the export CLI, and the import CLI.
//
// Scope: community data travels; instance identity does not.
//
//   - Included: user profiles (with email and instance role, so a fork can
//     re-authenticate its people), patches, memberships (the shared-member
//     overlap that threads and the quilt are inferred from), council seats
//     and their term ends, tags, events with their provenance, event sources
//     and their skip lists (feed URLs are quasi-secrets, but the admin
//     seamrip is already a custody transfer), proposals with the terms they
//     opened under and their raw votes — approval ballots and candidates
//     included, since an election's votes are no less raw for being shaped
//     differently — attestations of what was decided elsewhere, governance
//     docs, proposal comments / reactions / revisions, claim requests, and
//     notification preferences.
//   - Excluded: credentials, sessions, recovery codes, personal feed
//     secrets, magic/invite/signup links, ActivityPub
//     keypairs and ap_ids, remote followers and the delivery queue, audit
//     log, content reports, in-app notification rows, and reminder-dedup
//     state. A fresh instance regenerates its federation identity on first
//     boot (PopulateAPIds / BackfillKeypairs).
//
// That is the first axis: what travels. The boundary has a second one, in
// memberview.go — for each travelling table, which rows a given member may
// carry out (docs/adr/089). The member seamrip
// (GET /api/v1/users/me/seamrip) runs the queries below through it, so a
// column added here reaches both bundles or neither.
package seamrip

// Tables returns the full export/import specification in dependency order.
// The list is kept in three files, in the order they are joined here.
func Tables() []Table {
	var all []Table
	all = append(all, peopleAndPatchTables()...)
	all = append(all, eventTables()...)
	all = append(all, decisionTables()...)
	return all
}
