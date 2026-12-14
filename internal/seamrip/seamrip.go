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
func Tables() []Table {
	tables := coreTables()
	tables = append(tables, eventTables()...)
	tables = append(tables, governanceTables()...)
	return tables
}

// coreTables returns the export/import specification for users, tags, patches,
// memberships, and contact cards, in dependency order.
func coreTables() []Table {
	return []Table{
		{
			File: "users.json",
			Name: "users",
			Query: `SELECT id, email, username, display_name, bio, avatar_url, links, role,
				contact_phone, contact_email, contact_note, moved_to, credit_added_patches,
				suspended_at, deleted_at, created_at, updated_at FROM users WHERE username != '_system'`,
			// `links` is the same shape as a patch's, and a patch's travelled
			// while a person's did not (docs/adr/006). A profile arrived on
			// the fork with its bio and no way to reach anybody.
			// The contact card travels the way `email` does (docs/adr/080):
			// this export already moves other people's secrets and is
			// admin-gated for it. The card is only ever shown through
			// memberships.share_contact, which travels beside it, so the
			// fork shows each card to exactly the rooms the person chose.
			// `deleted_at` travels, and it has to. A tombstone that arrived on
			// the fork without it would be a live account again: blank, with
			// the old handle free to sign in under and a profile page back on
			// the web. The fork inherits the record and therefore inherits
			// the erasure that made the record safe to keep (docs/adr/086).
			// `moved_to` travels because a fork of a fork still has to know
			// where people went (docs/adr/090). Nothing sets it on import:
			// the pointer is a statement its owner made, and the instance
			// being left is the last one that should get to write it.
			Columns: cols(id("id"), c("email"), c("username"), c("display_name"),
				c("bio"), c("avatar_url"), def("links", "[]"), c("role"),
				def("contact_phone", ""), def("contact_email", ""), def("contact_note", ""),
				def("moved_to", nil),
				// Whether this person asked to be named on the patches they
				// added (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md).
				// It travels with nodes.submitted_by, which it governs the
				// display of: a fork that kept the fact and lost the answer
				// would silence everybody who had asked to be named. def()
				// so archives written before the column import as 0, the
				// default every person in them had.
				def("credit_added_patches", 0),
				c("suspended_at"), c("deleted_at"), c("created_at"), c("updated_at")),
		},
		{
			File: "tags.json",
			Name: "tags",
			// status and suggested_by travel: the review queue is instance
			// state and the admin export is a custody transfer (docs/adr/114).
			// Without status here every pending and rejected row would land on
			// the fork as approved vocabulary.
			Query: `SELECT id, name, motif, status, suggested_by, decided_by, decided_at, created_at FROM tags`,
			// status defaults to 'approved' so an archive written before
			// docs/adr/114 imports as ordinary vocabulary, which is what it
			// was. suggested_by and decided_by are user ids and so are
			// remapped like any other.
			Columns: cols(id("id"), c("name"), c("motif"), def("status", "approved"),
				Column{Name: "suggested_by", Remap: true, Default: nil},
				Column{Name: "decided_by", Remap: true, Default: nil},
				def("decided_at", nil), c("created_at")),
		},
		{
			File: "nodes.json",
			Name: "nodes",
			Query: `SELECT id, owner_id, name, slug, description, latitude, longitude, timezone,
				address, location_label, website, image_url, image_alt, links, visibility, membership_policy, status, archived_from, appearance,
				follower_permissions, governance_config, governance_setup_complete,
				designated_successor_id, accept_event_suggestions,
				submitted_by, submission_source, did, activated_at,
				notice_posting, notice_replies_default, public_member_list, public_governance_record, moved_to, founded_at, nonprofit, ai_use, image_ai, ai_work, added_by_hidden, created_at, updated_at
				FROM nodes WHERE removed_at IS NULL`,
			Columns: cols(id("id"), id("owner_id"), c("name"), c("slug"),
				c("description"), c("latitude"), c("longitude"),
				// Where the patch keeps time (docs/adr/045). It travels for
				// the same reason the coordinates do: a fork that lost it
				// would render every one of its events in the wrong zone,
				// and NULL here would silently mean "the new instance's",
				// which is a different place.
				c("timezone"), c("address"), def("location_label", ""),
				c("website"),
				// A patch's image is a URL it owns, so it travels like any
				// other field (docs/adr/007). The bytes were never ours to
				// move, which is what makes this the easy case.
				def("image_url", ""), def("image_alt", ""),
				c("links"), c("visibility"), c("membership_policy"),
				c("status"), c("archived_from"), c("appearance"), c("follower_permissions"),
				c("governance_config"), c("governance_setup_complete"),
				// A named successor is a governance fact about the patch and
				// travels with its memberships (docs/adr/051). id() so it is
				// remapped like every other user reference — a raw user id
				// from the old instance would point at a stranger here.
				id("designated_successor_id"),
				// Whether non-members may suggest events here (docs/adr/026):
				// an admin's choice about their own door, and a patch that had
				// closed it found it open again on the fork.
				def("accept_event_suggestions", 1),
				// The patch's did:web identity (docs/adr/062). It travels while
				// verification_domain beside it does not, and the asymmetry is
				// the point: verification_domain is the OLD instance's vetting
				// judgement, which a fork has no business inheriting, whereas a
				// did:web value names its own document's location. The fork can
				// re-prove it in one request against the community's own domain,
				// trusting nobody here. Being self-locating is what makes a DID
				// portable, and it is the second reason 062 refused did:plc:
				// that one needs plc.directory to say what it means.
				id("submitted_by"), c("submission_source"),
				def("did", ""),
				// When the patch joined the quilt (docs/adr/076). It travels
				// because it is a fact about the community, not about this
				// deployment: a fork that dropped it would date every patch to
				// the import and announce its whole history as new arrivals.
				// def() so archives written before the column exists import as
				// NULL - which reads correctly as "not recorded", the same
				// thing an unclaimed listing carries.
				def("activated_at", nil),
				// Who may put up a notice, and whether notices take replies
				// by default: rules the community set (docs/adr/081).
				def("notice_posting", "members"), def("notice_replies_default", 1),
				// Who the patch publishes (docs/adr/095). It travels because
				// a fork that lost it would put back up a member list the
				// original had deliberately taken down, which is the one
				// direction this setting must never move on its own. def()
				// so archives written before the column have a value at all.
				//
				// That fallback was "everyone", the behaviour every patch in
				// such an archive had. It is the closed value now
				// (docs/adr/2026-09-18-the-default-should-match-the-assumption.md):
				// importing a pre-069 archive would otherwise restore every
				// roster in it to public and undo the retraction with a file.
				// An archive written before a privacy control existed cannot
				// consent to the exposed side of it.
				def("public_member_list", "nobody"),
				// The deliberation control, closed for every archive that
				// predates it — which is all of them.
				def("public_governance_record", "nobody"),
				// Where this patch says it went (docs/adr/090). It travels
				// for the same reason a person's does: the fork is the thing
				// somebody followed the pointer to, and a chain of moves that
				// forgets its own last hop strands anyone reading it from the
				// far end. def() so archives written before the column import
				// as NULL, which is "hasn't moved".
				def("moved_to", nil),
				// When the group started (docs/adr/098). A fact about the
				// community, like activated_at, and it decides who may vote:
				// a fork that dropped it would drop the tenure bar a patch
				// had deliberately kept. def() so archives written before the
				// column import as NULL - "started with its row".
				def("founded_at", nil),
				// Whether the organisation says it is a nonprofit (#448). A
				// fact about the community, so it travels; def() so archives
				// written before the column import as 0, which is what every
				// patch in them said.
				def("nonprofit", 0),
				// Whether AI made the description and the image, and whether
				// the patch says its work relies on AI
				// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md).
				// The answer travels with its row; def() so archives written
				// before the columns import as NULL, "not stated", which is
				// what every row in them said.
				def("ai_use", nil), def("image_ai", nil), def("ai_work", nil),
				// Whether the patch's owners took its adder's credit off the
				// adder's profile (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md).
				// The owner's refusal travels with the submitted_by it
				// refuses, or a fork would put back up a name the patch had
				// taken down. def() so older archives import as 0, "not
				// hidden", which is what every patch in them said.
				def("added_by_hidden", 0),
				c("created_at"), c("updated_at")),
		},
		{
			// The other places a patch is
			// (docs/adr/2026-12-12-a-patch-may-be-in-more-than-one-place.md).
			// They travel for the reason nodes.address and the coordinates
			// do: a fork that kept one venue of three would be describing a
			// different community. Absent from older archives, which import
			// as patches with one location.
			File: "node_locations.json",
			Name: "node_locations",
			Query: `SELECT id, node_id, label, address, latitude, longitude, position, created_at, updated_at
				FROM node_locations WHERE node_id IN (SELECT id FROM nodes WHERE removed_at IS NULL)`,
			Columns: cols(id("id"), id("node_id"), c("label"), c("address"),
				c("latitude"), c("longitude"), c("position"), c("created_at"), c("updated_at")),
		},
		{
			File:    "node_tags.json",
			Name:    "node_tags",
			Query:   `SELECT node_id, tag_id, position FROM node_tags`,
			Columns: cols(id("node_id"), id("tag_id"), c("position")),
		},
		{
			File: "memberships.json",
			Name: "memberships",
			Query: `SELECT id, user_id, node_id, role, status, visible, share_contact, joined_at, role_since,
				invited_by, requested_at, invited_at, banned_until, patch_name, title_label, declines_title
				FROM memberships`,
			// `visible` is the member's own switch (docs/adr/006), and it
			// defaults to 1. Leaving it behind meant a fork re-exposed every
			// membership somebody had chosen to hide — on their profile and
			// in the patch's public member list at once, since one switch
			// drives both. A seamrip is the moment that choice matters most:
			// it is what a community does when its leadership goes sideways.
			// `share_contact` is the other switch the member owns
			// (docs/adr/080) and defaults to 0, so leaving it behind would
			// fail the other way: every card the person had chosen to
			// share would go silent on the fork. It travels with the card.
			// `role_since` travels because the inactivity clock hangs off it
			// (docs/adr/051, migration 072). Left behind, every admin would
			// arrive on the fork with their absence measured from when they
			// joined the patch, which is the floor that made a freshly
			// promoted admin vacatable on sight. NULL on archives older than
			// the column, which reads as "measure from joining" — the same
			// answer those archives already carried.
			// `invited_by` travels with the invitation it describes (F-044):
			// an invited row travels, and arriving without its inviter would
			// leave the person asking "invited by whom" on the fork. Remapped
			// like any person, and the member view's closure over user
			// references carries the inviter as a stub. It is set only while
			// an invitation is open, so it names nothing on any other row.
			// `requested_at` travels because a follower's open request lives
			// in it (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md):
			// left behind, a follower who had asked would arrive on the fork
			// following and no longer asking, and the fork's admins would
			// never see the request. NULL on archives older than the column,
			// where every request was a 'pending' row and still reads as one.
			// `invited_at` travels for the same reason, one verb over
			// (docs/adr/2026-12-02-an-invitation-sits-beside-a-follow.md): a
			// follower's open invitation lives in it, and without it they
			// would arrive on the fork following and no longer invited. NULL
			// on older archives, where every invitation was an 'invited' row.
			Columns: cols(id("id"), id("user_id"), id("node_id"), c("role"),
				c("status"), def("visible", 1), def("share_contact", 0), c("joined_at"),
				def("role_since", nil), Column{Name: "invited_by", Remap: true, Default: nil},
				def("requested_at", nil), def("invited_at", nil),
				// When a ban ends (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
				// Left behind, a ban with an end would arrive on the fork as
				// a ban with none.
				def("banned_until", nil),
				// The name a member goes by in this patch
				// (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md).
				// It travels with its row: a fork is the community going on
				// somewhere else, and its people should arrive called what
				// they were called. NULL on older archives, which reads as
				// the account's name.
				def("patch_name", nil),
				// A title the patch's admins gave this member (GitHub issue
				// 551). A label and nothing more, and it travels with the
				// membership it labels. NULL on older archives.
				def("title_label", nil),
				// The holder's own refusal of another title, set when they
				// removed one. It travels with the membership: left behind,
				// a fork's admins could put back a label its holder took
				// off. 0 on older archives.
				def("declines_title", 0)),
		},
		{
			// The contact card in the shape docs/adr/083 gives it: an ordered
			// set of typed items. It travels for the reason the three columns
			// it replaces travelled (docs/adr/080) — this export already moves
			// other people's secrets and is admin-gated for it, and an item
			// left behind is a person arriving on the fork unreachable by the
			// community that forked with them. Beside memberships, because
			// what an item means is decided by the shares below.
			File: "contact_items.json",
			Name: "contact_items",
			Query: `SELECT id, user_id, kind, value, label, position, created_at, updated_at
				FROM contact_items`,
			Columns: cols(id("id"), id("user_id"), c("kind"), c("value"),
				c("label"), c("position"), c("created_at"), c("updated_at")),
		},
		{
			// Which patch may read which item — the whole disclosure model,
			// one row per act (docs/adr/083). It has to travel with the items
			// and it has to travel *exactly*: carrying items without shares
			// would silence every choice a person had made, and inventing a
			// share would hand a phone number to a room that was never given
			// it. After contact_items and after nodes, since both FKs are
			// enforced at insert.
			File:    "contact_item_shares.json",
			Name:    "contact_item_shares",
			Query:   `SELECT item_id, node_id, created_at FROM contact_item_shares`,
			Columns: cols(id("item_id"), id("node_id"), c("created_at")),
		},
	}
}
