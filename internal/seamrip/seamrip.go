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

// Tables returns the full export/import specification in dependency order.
func Tables() []Table {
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
				address, website, image_url, image_alt, links, visibility, membership_policy, status, archived_from, appearance,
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
				c("timezone"), c("address"),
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
		{
			File: "aggregators.json",
			Name: "aggregators",
			// Ahead of event_sources: a crosswalk entry references its
			// aggregator, and Import retries only within a table.
			//
			// paused is exported as 1, not as it stands: a fork inherits
			// the crosswalk's labour but not the decision to let an
			// outside feed write onto its patches (docs/adr/056). The new
			// steward attaches it themselves, or it never fetches.
			Query: `SELECT id, name, type, url, added_by, 1 AS paused,
				created_at, updated_at FROM aggregators`,
			Columns: cols(id("id"), c("name"), c("type"), c("url"),
				id("added_by"), c("paused"), c("created_at"), c("updated_at")),
		},
		{
			File: "event_sources.json",
			Name: "event_sources",
			// Feed URLs (a Google Calendar secret address is one) are
			// quasi-secrets; the admin seamrip is already a custody
			// transfer (docs/adr/012), so they travel. Fetch state stays
			// behind — the fork re-syncs from scratch.
			Query: `SELECT id, node_id, type, url, added_by, aggregator_id, name_key,
				suggests, local_time_stamped_utc, visibility, created_at, updated_at FROM event_sources`,
			// aggregator_id + name_key make a row a crosswalk entry
			// (docs/adr/056). They travel because the crosswalk is dozens
			// of names mapped by hand — community labour, and the reason
			// seamrip exists. What does not travel is the standing to act
			// on them: the aggregator arrives paused.
			//
			// suggests travels with them and must: losing it would turn
			// every suggesting entry into a publishing one, and the fork
			// would publish onto patches that only ever agreed to be
			// asked.
			//
			// local_time_stamped_utc travels for the same shape of reason
			// (docs/adr/073). It is a finding about the publisher, not
			// about this instance — somebody read the feed's markup
			// against the page and established that it stamps local time
			// as UTC, and that stays true after a fork. Losing it would
			// have the fork re-import the same events hours off, with no
			// trace of the reason they were ever right here.
			//
			// visibility is the feed's default tier
			// (docs/adr/2026-09-19-an-event-says-who-it-is-for-within-what-
			// the-patch-allows.md). It travels beside the events it
			// stamped, so the fork's next sync keeps putting new rows
			// where the patch put the old ones. Defaulted to public for an
			// archive written before the column existed.
			Columns: cols(id("id"), id("node_id"), c("type"), c("url"),
				id("added_by"), id("aggregator_id"), c("name_key"),
				def("suggests", 0), def("local_time_stamped_utc", 0),
				def("visibility", "public"),
				c("created_at"), c("updated_at")),
		},
		{
			File: "aggregator_ignored_names.json",
			Name: "aggregator_ignored_names",
			// Judging that "PA" names no organization is the same act of
			// curation as judging that "Binns Park" does, so it travels
			// with the crosswalk (docs/adr/056). A fork that lost it
			// would re-derive the same list by hand.
			Query: `SELECT aggregator_id, name_key, ignored_by, created_at
				FROM aggregator_ignored_names`,
			Columns: cols(id("aggregator_id"), c("name_key"), id("ignored_by"),
				c("created_at")),
		},
		{
			File: "aggregator_programs.json",
			Name: "aggregator_programs",
			// Recognizing that a venue's listed tour is the historical
			// society's is knowledge the feed does not contain and a
			// machine cannot re-derive — the organization is named nowhere
			// in it (docs/adr/063). Losing this on a fork would mean
			// recognizing every program again from memory, which is the
			// same loss as losing the crosswalk and travels for the same
			// reason.
			//
			// backfilled_at stays behind, so the fork's first pass is
			// silent back-fill rather than a notification per offer. That
			// is docs/adr/056's rule read through a restore: nobody wants
			// the fork's opening act to be forty announcements.
			Query: `SELECT id, aggregator_id, name_key, title_key, display_title,
				node_id, credited_by, created_at FROM aggregator_programs`,
			Columns: cols(id("id"), id("aggregator_id"), c("name_key"),
				c("title_key"), c("display_title"), id("node_id"),
				id("credited_by"), c("created_at")),
		},
		{
			File: "event_source_skips.json",
			Name: "event_source_skips",
			Query: `SELECT source_id, uid, occurrence, created_at
				FROM event_source_skips`,
			Columns: cols(id("source_id"), c("uid"), c("occurrence"),
				c("created_at")),
		},
		{
			// A repeating event's rule (docs/adr/2026-12-04-a-repeating-
			// event-is-a-rule-that-makes-real-events.md). Ahead of events,
			// which point at it. It travels for the reason seats do: the
			// dates past the horizon exist nowhere but in this row, so a
			// fork that left it behind would keep ninety days of a weekly
			// rehearsal and then quietly stop having one.
			File: "event_series.json",
			Name: "event_series",
			Query: `SELECT id, node_id, created_by, rule, starts_at, duration_seconds,
				timezone, title, description, location, visibility, image_url, image_alt,
				event_url, ai_use, image_ai, admission, created_at, updated_at FROM event_series`,
			Columns: cols(id("id"), id("node_id"), id("created_by"), c("rule"),
				c("starts_at"), c("duration_seconds"), c("timezone"), c("title"),
				c("description"), c("location"), c("visibility"), c("image_url"),
				c("image_alt"), c("event_url"), c("ai_use"), c("image_ai"),
				// Whether its dates are paid ones, as on events below. An archive
				// written before the column existed imports as unsaid.
				def("admission", nil),
				c("created_at"), c("updated_at")),
		},
		{
			// The dates a series must not put back. Without it the fork's
			// first hourly pass would re-create every date somebody
			// deleted, and a second copy of every date somebody edited.
			File:    "event_series_skips.json",
			Name:    "event_series_skips",
			Query:   `SELECT series_id, occurrence, created_at FROM event_series_skips`,
			Columns: cols(id("series_id"), c("occurrence"), c("created_at")),
		},
		{
			File: "events.json",
			Name: "events",
			Query: `SELECT id, node_id, created_by, title, description, location,
				latitude, longitude, starts_at, ends_at, timezone, recurrence, visibility,
				image_url, image_alt, event_url, ai_use, image_ai, admission,
				source_id, source_uid, source_occurrence,
				series_id, series_occurrence,
				created_at, updated_at FROM events
				WHERE removed_at IS NULL AND status = 'active'`,
			Columns: cols(id("id"), id("node_id"), id("created_by"), c("title"),
				c("description"), c("location"), c("latitude"), c("longitude"),
				// starts_at is the instant; timezone is the wall clock it
				// encodes (docs/adr/045). Both travel, or the fork keeps
				// the encoding and loses the fact. Usually NULL, meaning
				// the event inherits its patch's zone — which travels too.
				c("starts_at"), c("ends_at"), c("timezone"), c("recurrence"), c("visibility"),
				def("image_url", ""), def("image_alt", ""),
				// The event's own page out on the web (docs/adr/079). Someone
				// else's URL, like the flyer above — the fork keeps pointing
				// at the venue's listing, which is still the venue's.
				def("event_url", ""),
				// The author's AI answers travel with the event, as with a
				// patch's above.
				def("ai_use", nil), def("image_ai", nil),
				// Whether the event is a paid one, as a person stated it
				// (docs/adr/2026-12-09-an-event-may-say-it-is-paid.md).
				// A fact about the event, so it travels with the row; an
				// archive written before the column imports as unsaid.
				def("admission", nil),
				id("source_id"), c("source_uid"), def("source_occurrence", ""),
				// Which series a date follows, and which of its dates it is.
				// Both or neither: the pair is what stops the fork's first
				// pass from adding a second row for a date it already has.
				id("series_id"), def("series_occurrence", ""),
				c("created_at"), c("updated_at")),
		},
		{
			// An event's other patches (docs/adr/032). A link is a mutual
			// association two sets of admins each consented to — community
			// data by the same argument memberships are, and both ends already
			// travel. Only confirmed links: a pending one is invisible
			// everywhere, and a fork cannot carry a handshake nobody finished.
			// Edit rights travel with the row they were granted on
			// (docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-
			// share-the-pen.md): who may edit a shared event is part of the
			// arrangement both patches made.
			File: "event_links.json",
			Name: "event_links",
			Query: `SELECT id, event_id, node_id, status, initiated_by, requested_by,
				absorb_event_id, can_edit, created_at, confirmed_at
				FROM event_links WHERE status = 'confirmed'`,
			Columns: cols(id("id"), id("event_id"), id("node_id"), c("status"),
				c("initiated_by"), id("requested_by"), id("absorb_event_id"),
				c("can_edit"), c("created_at"), c("confirmed_at")),
		},
		{
			// Offers a credited patch declined (docs/adr/063). After events,
			// because a dismissal points at one and Import retries only
			// within a table. A refusal is that patch's own judgement, and a
			// fork that dropped it would re-offer every declined event on its
			// first sync and owe the same refusal again.
			File: "aggregator_offer_dismissals.json",
			Name: "aggregator_offer_dismissals",
			// Only dismissals whose event survived the export cut — events
			// travel active-only, and a dismissal pointing at a dropped
			// event would arrive orphaned.
			Query: `SELECT d.program_id, d.event_id, d.dismissed_by, d.created_at
				FROM aggregator_offer_dismissals d
				JOIN events e ON e.id = d.event_id
				WHERE e.removed_at IS NULL AND e.status = 'active'`,
			Columns: cols(id("program_id"), id("event_id"), id("dismissed_by"),
				c("created_at")),
		},
		{
			// Doorways to patches on other quilts (docs/adr/032). Stored as
			// host and slug rather than ids, so they survive a fork pointing at
			// the same remote patches they always did.
			File: "event_mentions.json",
			Name: "event_mentions",
			Query: `SELECT id, event_id, host, slug, name, created_at
				FROM event_mentions`,
			Columns: cols(id("id"), id("event_id"), c("host"), c("slug"),
				c("name"), c("created_at")),
		},
		{
			File: "proposals.json",
			Name: "proposals",
			Query: `SELECT id, node_id, author_id, title, body, status, state,
				proposal_type, duration_hours, voting_ends_at, voting_terms,
				target_doc, target_user_id, seats_contested, nominations_close_at,
				proposed_title, proposed_body, applied_at, applied_by, declined_by,
				ai_use, removal, ban_days, interim_ban, sense_check, created_at, updated_at FROM proposals`,
			Columns: cols(id("id"), id("node_id"), id("author_id"), c("title"),
				c("body"), c("status"), c("state"), c("proposal_type"),
				c("duration_hours"), c("voting_ends_at"),
				// The rules a vote is judged by, fixed when it opened
				// (docs/adr/047). Without it a fork's in-flight votes fall back
				// to the new instance's live config — a vote finishing under
				// different rules than the ones people cast ballots under,
				// which is the exact failure the photograph was added to stop.
				c("voting_terms"),
				c("target_doc"),
				// The person a nomination is about travels remapped, like
				// every other user reference (docs/adr/051).
				id("target_user_id"),
				// What makes an election an election (docs/adr/051). A proposal
				// carrying candidates but `seats_contested = 0` is not read as
				// an election by anything — electionPhase returns empty, the
				// panel does not render, and the ballot below it becomes
				// orphaned rows. def(), because archives written before
				// migration 050 have neither key.
				def("seats_contested", 0), c("nominations_close_at"),
				c("proposed_title"), c("proposed_body"), c("applied_at"),
				id("applied_by"),
				// Who declined a proposal on an admin-decides patch
				// (docs/adr/092, migration 067). Remapped like applied_by;
				// NULL wherever the electorate decided.
				id("declined_by"),
				// Whether AI made the proposed text; NULL in older archives.
				def("ai_use", nil),
				// What makes a removal a removal rather than a nomination
				// (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
				// Left behind, an open removal vote would arrive on the fork
				// as a nomination of the same person, and carrying it would
				// promote them.
				def("removal", nil), def("ban_days", nil), def("interim_ban", 0),
				// A question that decides nothing, and which every guard that
				// reads an open proposal as an open vote must be told about
				// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
				// Left behind, an open one would arrive as a vote nobody can
				// cast. Archives before it have no key.
				def("sense_check", 0),
				c("created_at"), c("updated_at")),
		},
		{
			// The council's chairs (docs/adr/051). A seat outlives its holder,
			// and `term_ends_at` is the patch's election calendar: dueness is
			// derived from it rather than stored, so a fork arriving with no
			// seats never schedules another election — the safety valve would
			// have stripped the machinery that rotates leadership.
			//
			// A vacant seat travels too: holder_id NULL is a chair waiting to
			// be contested, which the next election needs to know about.
			//
			// After proposals, though a seat is a fact about a membership,
			// because `contested_in` points at the contest deciding this
			// chair (docs/adr/103) and Import retries only within a table —
			// a seat landing before its contest would fail its foreign key on
			// every pass and be dropped. The marking travels rather than being
			// left to the importing instance to reconstruct: a fork taken
			// mid-ballot has to empty exactly the chairs the electorate was
			// asked about, and on a staggered council that is not derivable
			// from the term ends alone.
			File: "seats.json",
			Name: "seats",
			// title_label is the chair's label and belongs to the seat
			// (GitHub issue 551), so it travels with it. NULL on older
			// archives.
			Query: `SELECT id, node_id, holder_id, term_ends_at, contested_in, created_at, title_label
				FROM seats`,
			Columns: cols(id("id"), id("node_id"), id("holder_id"),
				c("term_ends_at"), id("contested_in"), c("created_at"), def("title_label", nil)),
		},
		{
			// A community's record of what it decided elsewhere travels with
			// it (docs/adr/052) — it is community data in the plainest sense,
			// and a fork that lost its governance history would lose the only
			// account of how its leadership was chosen.
			File: "attestations.json",
			Name: "attestations",
			//
			// A record struck as entered in error travels struck: crossing a
			// line out is part of the book, and a fork that received the
			// struck record as live would hand the admin role back to the
			// duplicate or the mistake (F-078). struck_by is remapped like
			// recorded_by and is NULL from archives older than the column.
			Query: `SELECT id, node_id, kind, decided_at, term_ends_at, summary,
				recorded_by, created_at, supersedes_id, struck_at, struck_by FROM attestations`,
			Columns: cols(id("id"), id("node_id"), c("kind"), c("decided_at"),
				c("term_ends_at"), c("summary"), id("recorded_by"), c("created_at"),
				id("supersedes_id"), def("struck_at", nil),
				Column{Name: "struck_by", Remap: true, Default: nil}),
		},
		{
			// What a meeting adopted, and the text it adopted (docs/adr/053).
			// `adopted_body` travels because the fork's git repos do not: the
			// charter carries only its latest text, so without this the
			// record of an earlier adoption would arrive empty.
			File: "amendment_attestations.json",
			Name: "amendment_attestations",
			Query: `SELECT id, node_id, doc_id, target_doc, doc_title, decided_at,
				summary, adopted_body, git_sha, recorded_by, created_at
				FROM amendment_attestations`,
			// git_sha is plain, not remapped: it names a commit in the old
			// instance's repo, which the fork does not have. Kept as the
			// provenance it is rather than dropped.
			Columns: cols(id("id"), id("node_id"), id("doc_id"), c("target_doc"),
				c("doc_title"), c("decided_at"), c("summary"), c("adopted_body"),
				c("git_sha"), id("recorded_by"), c("created_at")),
		},
		{
			File: "attestation_names.json",
			Name: "attestation_names",
			Query: `SELECT id, attestation_id, user_id, display_name, position, effect
				FROM attestation_names`,
			// user_id is nullable and remapped: an unrealized name has none,
			// and a realized one must point at the imported person rather than
			// a stranger with the old instance's id. `effect` defaults to
			// 'seated', which is what every name meant before the column.
			Columns: cols(id("id"), id("attestation_id"), id("user_id"),
				c("display_name"), c("position"), def("effect", "seated")),
		},
		{
			// Who is standing in an election (docs/adr/051). Before
			// `election_ballots` below, because a ballot names a candidate and
			// the FK is enforced at insert.
			//
			// `seated` travels with them: it is the contest's own record of
			// who it put in the chairs, written once when the contest
			// resolved and never recomputed. A fork that lost it would have
			// a governance record that stops naming who was elected, which
			// is the half of ADR 002's promise about carrying the record.
			//
			// `statement` travels for the same reason the proposal body
			// does: it is what the candidate said, and a record of a contest
			// that keeps the names and drops the reasons is a worse record.
			File: "election_candidates.json",
			Name: "election_candidates",
			Query: `SELECT id, proposal_id, user_id, created_at, seated, statement
				FROM election_candidates`,
			Columns: cols(id("id"), id("proposal_id"), id("user_id"), c("created_at"), c("seated"), c("statement")),
		},
		{
			// Taking part without approving anybody (F-092). Travels with the
			// ballots and for the same reason: it is a vote cast. A fork that
			// kept the approvals and dropped these would recount every
			// contest's turnout lower than it was, and quorum is what decides
			// a contest — so the fork's record of why an election failed would
			// disagree with the one it forked from.
			File: "election_abstentions.json",
			Name: "election_abstentions",
			Query: `SELECT id, proposal_id, voter_id, created_at
				FROM election_abstentions`,
			Columns: cols(id("id"), id("proposal_id"), id("voter_id"), c("created_at")),
		},
		{
			// An approval ballot is rows rather than a value (docs/adr/051), so
			// it lives here instead of in `votes`. Same rule either way: ADR 002
			// travels "proposals with raw votes", and an election's votes are
			// no less raw for being shaped differently. Without them a forked
			// election shows a slate and no tally — a governance record that
			// says a contest happened and cannot say what it decided.
			File: "election_ballots.json",
			Name: "election_ballots",
			Query: `SELECT id, proposal_id, voter_id, candidate_id, created_at
				FROM election_ballots`,
			Columns: cols(id("id"), id("proposal_id"), id("voter_id"),
				id("candidate_id"), c("created_at")),
		},
		{
			File: "proposal_comments.json",
			Name: "proposal_comments",
			Query: `SELECT id, proposal_id, parent_id, author_id, body, created_at,
				updated_at FROM proposal_comments`,
			Columns: cols(id("id"), id("proposal_id"), id("parent_id"),
				id("author_id"), c("body"), c("created_at"), c("updated_at")),
		},
		{
			// After proposal_comments, because a reject's reason is a comment
			// and the FK is enforced at insert (docs/adr/2026-12-06-a-reject-under-consensus-says-why.md).
			// comment_id is nullable and remapped; an archive that predates
			// the column imports it as NULL.
			File:  "votes.json",
			Name:  "votes",
			Query: `SELECT id, proposal_id, user_id, value, created_at, comment_id FROM votes`,
			Columns: cols(id("id"), id("proposal_id"), id("user_id"), c("value"),
				c("created_at"), Column{Name: "comment_id", Remap: true, Soft: true}),
		},
		{
			// What a sense check was told (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
			// Travels with the question: a fork that kept the sense check and
			// dropped its answers would show a count of zero for a question
			// the community answered. After proposals, because of the FK.
			File:  "sense_answers.json",
			Name:  "sense_answers",
			Query: `SELECT id, proposal_id, user_id, answer, created_at FROM sense_answers`,
			Columns: cols(id("id"), id("proposal_id"), id("user_id"), c("answer"),
				c("created_at")),
		},
		{
			File: "comment_reactions.json",
			Name: "comment_reactions",
			Query: `SELECT id, comment_id, user_id, emoji, created_at
				FROM comment_reactions`,
			Columns: cols(id("id"), id("comment_id"), id("user_id"), c("emoji"),
				c("created_at")),
		},
		{
			// The noticeboard travels the way proposal comments do
			// (docs/adr/081, decision 7): it is where "the PA is broken"
			// and "the landlord called" live, and a fork arriving with its
			// charters and votes and an empty noticeboard would have lost
			// the community's working memory. The reply switch travels so
			// a locked argument stays locked; `members_told` travels as a
			// fact about the notice, and no notification is re-sent.
			File: "notices.json",
			Name: "notices",
			Query: `SELECT id, node_id, author_id, title, body, image_url, image_alt,
				replies_open, members_told, ai_use, pinned_at, created_at, updated_at FROM notices`,
			Columns: cols(id("id"), id("node_id"), id("author_id"), c("title"), c("body"),
				def("image_url", ""), def("image_alt", ""), def("replies_open", 1),
				def("members_told", 0), def("ai_use", nil), def("pinned_at", nil), c("created_at"), c("updated_at")),
		},
		{
			File: "notice_replies.json",
			Name: "notice_replies",
			Query: `SELECT id, notice_id, author_id, body, created_at, updated_at
				FROM notice_replies`,
			Columns: cols(id("id"), id("notice_id"), id("author_id"), c("body"),
				c("created_at"), c("updated_at")),
		},
		{
			File: "notice_reactions.json",
			Name: "notice_reactions",
			Query: `SELECT id, notice_id, user_id, emoji, created_at
				FROM notice_reactions`,
			Columns: cols(id("id"), id("notice_id"), id("user_id"), c("emoji"),
				c("created_at")),
		},
		{
			File: "notice_reply_reactions.json",
			Name: "notice_reply_reactions",
			Query: `SELECT id, reply_id, user_id, emoji, created_at
				FROM notice_reply_reactions`,
			Columns: cols(id("id"), id("reply_id"), id("user_id"), c("emoji"),
				c("created_at")),
		},
		{
			File: "proposal_revisions.json",
			Name: "proposal_revisions",
			Query: `SELECT id, proposal_id, title, body, proposed_body,
				revision_number, author_id, change_note, created_at
				FROM proposal_revisions`,
			Columns: cols(id("id"), id("proposal_id"), c("title"), c("body"),
				c("proposed_body"), c("revision_number"), id("author_id"),
				c("change_note"), c("created_at")),
		},
		{
			// What happens next, written after a proposal settled
			// (docs/adr/2026-12-06-a-decision-says-what-happens-next.md). It
			// travels with the proposal it answers: a fork that kept the
			// decision and dropped the plan would have a record that says a
			// thing carried and nothing about what followed. A struck note
			// travels struck (blank body, who and when), because the strike is
			// part of the record.
			File: "proposal_outcomes.json",
			Name: "proposal_outcomes",
			Query: `SELECT id, proposal_id, author_id, body, review_on, created_at,
				struck_at, struck_by FROM proposal_outcomes`,
			Columns: cols(id("id"), id("proposal_id"), id("author_id"), c("body"),
				c("review_on"), c("created_at"), c("struck_at"), id("struck_by")),
		},
		{
			File: "governance.json",
			Name: "governance_docs",
			Query: `SELECT id, node_id, title, body, kind, visibility, version, created_by,
				created_at, updated_at FROM governance_docs`,
			Columns: cols(id("id"), id("node_id"), c("title"), c("body"),
				c("kind"), c("visibility"), c("version"), id("created_by"),
				c("created_at"), c("updated_at")),
		},
		{
			File: "claim_requests.json",
			Name: "claim_requests",
			// verification_token is a secret and stays behind.
			Query: `SELECT id, node_id, user_id, method, evidence, status,
				reviewed_by, review_note, created_at, updated_at FROM claim_requests`,
			Columns: cols(id("id"), id("node_id"), id("user_id"), c("method"),
				c("evidence"), c("status"), id("reviewed_by"), c("review_note"),
				c("created_at"), c("updated_at")),
		},
		{
			File: "notification_preferences.json",
			Name: "notification_preferences",
			Query: `SELECT id, user_id, notification_type, channel, enabled,
				created_at, updated_at FROM notification_preferences`,
			Columns: cols(id("id"), id("user_id"), c("notification_type"),
				c("channel"), c("enabled"), c("created_at"), c("updated_at")),
		},
		{
			// Who a notice, reply or comment mentions
			// (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md).
			// The text carries a slot number and this row carries the
			// person, so the import remaps ids here and leaves prose alone.
			// After its three parents and after users.
			File: "mentions.json",
			Name: "mentions",
			Query: `SELECT id, notice_id, reply_id, comment_id, slot, user_id, created_at
				FROM mentions`,
			Columns: cols(id("id"), id("notice_id"), id("reply_id"), id("comment_id"),
				c("slot"), id("user_id"), c("created_at")),
		},
		{
			// A person's own level for one patch (issue #557). It travels
			// with an admin's export for the reason their account-wide
			// preferences do: a fork that forgot it would start ringing
			// people from a patch they had asked not to hear.
			File: "patch_notification_levels.json",
			Name: "patch_notification_levels",
			Query: `SELECT id, user_id, node_id, level, created_at, updated_at
				FROM patch_notification_levels`,
			Columns: cols(id("id"), id("user_id"), id("node_id"), c("level"),
				c("created_at"), c("updated_at")),
		},
		{
			File: "patch_notification_config.json",
			Name: "patch_notification_config",
			Query: `SELECT id, node_id, category, enabled, created_at, updated_at
				FROM patch_notification_config`,
			Columns: cols(id("id"), id("node_id"), c("category"), c("enabled"),
				c("created_at"), c("updated_at")),
		},
	}
}
