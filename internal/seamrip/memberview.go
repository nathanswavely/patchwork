package seamrip

import (
	"fmt"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// The member seamrip (docs/adr/089, docs/adr/012 affordance 2).
//
// The portability boundary has two axes, and this file is the second one.
// Tables() says what TRAVELS — community data leaves, instance identity does
// not (docs/adr/002). memberViews() says, for each travelling table, WHICH
// ROWS A GIVEN VIEWER MAY CARRY OUT. It is one boundary with two questions
// asked of every table, not two boundaries:
// TestEveryTableHasAMemberViewRule fails the build when a table answers the
// first and not the second, the way TestEveryTableHasABoundaryDecision fails
// when a table answers neither.
//
// The rule the two axes implement together is ADR 012's: a member can take
// what they can already see. Nothing here widens a read — every predicate
// below is the SQL form of a check that already gates an API response, and
// where the two could drift the narrower answer wins.
//
// The export runs the SAME queries the admin seamrip runs, wrapped:
//
//	SELECT <columns, some replaced by an expression> FROM ( <the table's own
//	query> ) WHERE <the member-view predicate>
//
// so a column added to Tables() is exported by both paths or by neither.
// There is no second set of queries to keep in step, which is the failure
// mode ADR 002 was written about.

// MemberView states which rows of a travelling table a member may carry out
// of the instance, and which of its columns are emptied when they do.
//
// Rule is prose and is required: it is what the boundary test checks for,
// and what a reader comes here to find.
type MemberView struct {
	// Rule says, in one sentence, which rows this viewer may carry.
	Rule string

	// Never marks a table that travels in the admin seamrip and never in a
	// member's. The file is still written, empty, so the archive has the
	// same shape either way and the absence is visible rather than implied.
	Never bool

	// Where is a SQL predicate over the columns the table's own query
	// selects. Every `?` in it binds the viewer's user id.
	Where string

	// Cols replaces a column's value with a SQL expression, for the fields
	// that are readable in some rows and not others — a charter's mirrored
	// text, a foreign key whose target did not travel. Keys must name
	// columns the table exports.
	Cols map[string]string
}

// The four sets every rule is written in terms of. Each is the SQL form of a
// check that already gates a read path, named here once so the rules below
// read as sentences rather than as joins.

// sqlVisibleNodes: the patches this viewer may carry. Public ones, plus
// private ones they hold an active membership on — private is unlisted, not
// locked, and this is the same set ListNodes serves under scope=my. Archived
// and pending_review patches are admin-only and never travel in a member export.
const sqlVisibleNodes = `SELECT vn.id FROM nodes vn
	WHERE vn.removed_at IS NULL AND vn.status IN ('active','unclaimed')
	AND (vn.visibility = 'public'
		OR EXISTS (SELECT 1 FROM memberships vm
			WHERE vm.node_id = vn.id AND vm.user_id = ? AND vm.status = 'active'))`

// sqlInsiderNodes: the patches this viewer is inside — an active admin or
// member on a live patch. The line ADR 006 draws for hidden memberships,
// ADR 036 for members-only charters, and ListEvents for members-only events.
const sqlInsiderNodes = `SELECT im.node_id FROM memberships im
	JOIN nodes in_n ON in_n.id = im.node_id
	WHERE im.user_id = ? AND im.status = 'active' AND im.role IN ('member','admin')
	AND in_n.removed_at IS NULL AND in_n.status IN ('active','unclaimed')`

// sqlAdminNodes: the patches this viewer administers (live patches only).
// Only an admin sees a calendar feed's URL, which can carry a token, or
// non-active membership rows (invited, pending, banned, left).
const sqlAdminNodes = `SELECT am.node_id FROM memberships am
	JOIN nodes an ON an.id = am.node_id
	WHERE am.user_id = ? AND am.status = 'active' AND am.role = 'admin'
	AND an.removed_at IS NULL AND an.status IN ('active','unclaimed')`

// sqlOpenRosterNodes / sqlAdminRosterNodes: the patches that publish their
// member list, and the ones that publish only their admins (docs/adr/095).
// The line ListMembers draws for an outsider, in the shape a Where clause
// can take. Neither takes a `?`; both are uncorrelated, so they compose
// with the unaliased predicate below without depending on how SQLite
// resolves a bare column name inside a subquery.
const sqlOpenRosterNodes = `SELECT rn.id FROM nodes rn WHERE rn.public_member_list = 'everyone'`
const sqlAdminRosterNodes = `SELECT rn.id FROM nodes rn WHERE rn.public_member_list = 'admins'`

// sqlFollowerEventNodes: the patches where a follower gets the followers
// tier — the ones this viewer follows whose `follower_permissions.events`
// is on. Absent or malformed means on, the same defaults the handler's
// followerEventsAllowedSQL reads, for the same reason: the shipped default
// is the box ticked, and a query that aborts on one patch's bad rules blob
// takes the whole export with it.
const sqlFollowerEventNodes = `SELECT fm.node_id FROM memberships fm
	JOIN nodes fn ON fn.id = fm.node_id
	WHERE fm.user_id = ? AND fm.status = 'active' AND fm.role = 'follower'
	AND CASE WHEN json_valid(COALESCE(fn.follower_permissions, ''))
		THEN COALESCE(json_extract(fn.follower_permissions, '$.events'), 1)
		ELSE 1 END = 1`

// sqlVisibleEvents: the events on those patches this viewer may read
// (docs/adr/2026-09-19-an-event-says-who-it-is-for-within-what-the-patch-allows.md).
// A non-public event only inside its own patch — a confirmed link to
// another patch never widens visibility, which is the rule ListEvents
// enforces in the same shape — and only as far as its tier reaches the
// relationship this viewer holds there.
const sqlVisibleEvents = `SELECT ve.id FROM events ve
	WHERE ve.removed_at IS NULL AND ve.status = 'active'
	AND ve.node_id IN (` + sqlVisibleNodes + `)
	AND (ve.visibility = 'public'
		OR ve.node_id IN (` + sqlInsiderNodes + `)
		OR (ve.visibility = 'followers' AND ve.node_id IN (` + sqlFollowerEventNodes + `)))`

// sqlVisibleProposals: proposals on a patch this viewer may carry — from a
// patch that publishes its deliberation, plus every patch the viewer is
// actually inside
// (docs/adr/2026-09-18-the-default-should-match-the-assumption.md).
//
// This used to read "a proposal is public deliberation", which was true when
// every patch's record was world-readable and is the assumption that ADR
// overturns. Left alone it would have been the seamrip's version of the
// federation hole: a patch closes its record, and any member of any other
// patch exports its proposals wholesale. Note that
// TestEveryTableHasAMemberViewRule cannot catch that — `proposals` has a
// rule; it would simply have been the wrong one.
//
// The charter text mirrored into an amendment still follows the charter's own
// visibility on top of this (docs/adr/036): two gates, because a finished
// statement and the argument about it are different things.
const sqlOpenRecordNodes = `SELECT rec.id FROM nodes rec WHERE rec.public_governance_record = 'everyone'`

// sqlRecordNodes: the patches whose deliberation this viewer may carry — one
// that publishes its record, or one they are inside. Every table that IS the
// deliberation composes this on top of sqlVisibleNodes: proposals, the
// discussion under them, and both kinds of attestation. Seeing a patch and
// reading what it argued about are two different permissions now.
const sqlRecordNodes = `SELECT rn2.id FROM nodes rn2
	WHERE rn2.id IN (` + sqlVisibleNodes + `)
	AND (rn2.id IN (` + sqlOpenRecordNodes + `)
		OR rn2.id IN (` + sqlInsiderNodes + `))`

// A removal is the room's even on an open record
// (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md), so
// it travels only out of a patch the viewer is inside.
const sqlVisibleProposals = `SELECT vp.id FROM proposals vp
	WHERE vp.node_id IN (` + sqlRecordNodes + `)
	AND (vp.removal IS NULL OR vp.node_id IN (` + sqlInsiderNodes + `))`

// sqlVisibleSources: the calendar feeds this viewer may carry — theirs to
// see because they administer the patch, and never a crosswalk entry, whose
// aggregator is instance-level curation that does not travel at all.
const sqlVisibleSources = `SELECT vs.id FROM event_sources vs
	WHERE vs.aggregator_id IS NULL AND vs.node_id IN (` + sqlAdminNodes + `)`

// sqlVisibleSeries: the repeating events this viewer may carry. A series
// holds a template for dates that do not exist yet, at whatever tier the
// patch gave it, so it is read by the people who could edit it — the
// patch's admins — and the dates already on the calendar travel on their
// own under the events rule.
const sqlVisibleSeries = `SELECT vr.id FROM event_series vr
	WHERE vr.node_id IN (` + sqlAdminNodes + `)`

// sqlLinkSide: this viewer speaks for one side of an event link: an
// active admin of the event's own patch or of the patch it is linked to.
// The membership half of the handler's userSpeaksForNode; the instance-wide
// halves (an instance admin, a trusted contributor on an unclaimed patch)
// are left out, so where the two differ this is the narrower answer. A
// predicate over event_links' own columns, for the fields only those two
// sides read.
const sqlLinkSide = `(node_id IN (` + sqlAdminNodes + `)
	OR event_id IN (SELECT le.id FROM events le WHERE le.node_id IN (` + sqlAdminNodes + `)))`

// sqlVisibleDocs: the charters this viewer may read (docs/adr/036).
const sqlVisibleDocs = `SELECT vd.id FROM governance_docs vd
	WHERE vd.node_id IN (` + sqlVisibleNodes + `)
	AND (vd.visibility = 'public' OR vd.node_id IN (` + sqlInsiderNodes + `))`

// charterText wraps a column holding a charter's mirrored body so it empties
// for a viewer who could not open that charter. Deliberately coarser than
// the API's per-document check (hiddenDocRedactor joins target_doc to a
// filename derived in Go): here a non-member of a patch that keeps ANY
// members-only charter loses the mirrored text on all of them. Reproducing
// the filename function in SQL would be a second copy of a rule that only
// has to be right once, and the cost of the coarse version falls on the
// safe side — text withheld, never text leaked.
func charterText(col string) string {
	return `CASE WHEN COALESCE(` + col + `,'') = ''
		OR node_id IN (` + sqlInsiderNodes + `)
		OR NOT EXISTS (SELECT 1 FROM governance_docs hg
			WHERE hg.node_id = mv.node_id AND hg.visibility = 'members')
		THEN ` + col + ` ELSE '' END`
}

// memberViews maps a table name to its member-view rule. It lives beside
// Tables() rather than inside it only because the travel decisions are
// already long enough to read; the boundary test treats the two as one
// specification and fails on a table missing from either.
func memberViews() map[string]MemberView {
	return map[string]MemberView{
		"users": {
			// The stub rule, and the one decision in this file that is
			// derived rather than declared. The row set is the closure of
			// everything else that travelled: MemberExport reads the
			// schema's own foreign keys into users and carries exactly the
			// people the other tables name — which is authorship, a
			// membership the viewer can read, a seat, an attestation. It has
			// to be the closure, or a row arrives on the fork pointing at
			// nobody and the import drops it.
			//
			// What each person carries is four fields: id, username,
			// display name, avatar. Everything else is emptied here.
			// Emails never travel — that is the line between this and the
			// admin seamrip (docs/adr/012), and the reason the fork
			// re-invites people out of band. Bio, links, contact card and
			// instance role are absent for a plainer reason: nobody asked
			// this person whether their profile should be copied to a new
			// server, and a stub is enough for the fork to re-invite them
			// and for the threads to survive.
			//
			// A tombstone travels as the tombstone it is (docs/adr/086):
			// deleted_at comes along, and the identity columns it already
			// emptied stay empty. Losing deleted_at would resurrect the
			// account on the fork with its handle free to sign in under.
			Rule: "every person another travelling row names, as a stub: id, username, display name, avatar, and a tombstone's deleted_at. Never an email.",
			Cols: map[string]string{
				"email":         "NULL",
				"bio":           "''",
				"links":         "'[]'",
				"role":          "'member'",
				"contact_phone": "''",
				"contact_email": "''",
				"contact_note":  "''",
				// The old instance's moderation judgement, not a fact the
				// fork inherits. A suspension is a decision its stewards
				// made, and they are not the fork's stewards.
				"suspended_at": "NULL",
				// Where this person says they went (docs/adr/090). Public on
				// their profile, and emptied here for the same reason `bio`
				// and `links` are: the stub rule is about consent rather than
				// publicity, and nobody asked this person whether their
				// profile should be copied to a new server. It travels whole
				// in the admin seamrip, which is a custody transfer.
				"moved_to": "NULL",
				// Whether this person asked to be named on the patches they
				// added (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md).
				// A stub carries no preferences, and the fact it would
				// govern, nodes.submitted_by, does not travel here either.
				"credit_added_patches": "0",
			},
		},
		"tags": {
			// Approved only. The old rule here carried every row on the
			// grounds that the tag list is a public read; that is true of the
			// vocabulary and false of the two states docs/adr/114 added. A
			// pending word is one patch admin's request and a rejected one is
			// the instance's review record, neither of which is the quilt's
			// language.
			Rule:  "the approved vocabulary: the public tag list. A suggested or declined word is the instance's review record, not the quilt's language.",
			Where: "status = 'approved'",
			Cols: map[string]string{
				// Who coined a word is attribution the coiner was never asked
				// about, and the same stub-rule reasoning the users table
				// gets applies here.
				"suggested_by": "NULL",
			},
		},
		"nodes": {
			Rule:  "live public patches, plus private ones the viewer holds an active membership on; withheld owner and successor identities are blanked for outsiders.",
			Where: "id IN (" + sqlVisibleNodes + ")",
			Cols: map[string]string{
				// owner_id is NOT NULL REFERENCES users(id), so outsiders get
				// the sentinel system user when the patch withholds its roster
				// or the owner hid their membership (matching event_links.requested_by).
				"owner_id": `CASE WHEN owner_id = '` + SentinelUserID + `'
					OR id IN (` + sqlInsiderNodes + `)
					OR (public_member_list != 'nobody'
						AND NOT EXISTS (SELECT 1 FROM memberships om
							WHERE om.node_id = mv.id AND om.user_id = mv.owner_id
							AND (om.visible = 0 OR (mv.public_member_list = 'admins' AND om.role != 'admin'))))
					THEN owner_id ELSE '` + SentinelUserID + `' END`,
				// Nullable FK into users(id): blanked to NULL for outsiders when
				// withheld by public_member_list or memberships.visible = 0 so FK
				// closure never exports a hidden/withheld user stub.
				"designated_successor_id": `CASE WHEN designated_successor_id IS NULL
					OR id IN (` + sqlInsiderNodes + `)
					OR (public_member_list != 'nobody'
						AND NOT EXISTS (SELECT 1 FROM memberships sm
							WHERE sm.node_id = mv.id AND sm.user_id = mv.designated_successor_id
							AND (sm.visible = 0 OR (mv.public_member_list = 'admins' AND sm.role != 'admin'))))
					THEN designated_successor_id ELSE NULL END`,
				// Who put an unclaimed listing up is the instance's review
				// record (docs/adr/026), not the patch's. No read path
				// shows it outside the admin queue.
				"submitted_by": "NULL",
				// The owner's refusal of an adder's credit has nothing to
				// refuse once submitted_by is blank, so it goes back to its
				// default with it
				// (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md).
				"added_by_hidden": "0",
			},
		},
		"node_tags": {
			// Attachments to a suggested tag stay behind with the word
			// (docs/adr/114): carrying one would point at a tag that did not
			// travel, which is a dangling reference on import.
			Rule:  "the approved tags of a patch that travelled.",
			Where: "node_id IN (" + sqlVisibleNodes + ") AND tag_id IN (SELECT id FROM tags WHERE status = 'approved')",
		},
		"memberships": {
			// The public member list rule of docs/adr/006, read as an
			// export: visible member and admin rows are public, hidden ones
			// and every follower row belong to the room. The viewer's own
			// rows come along whatever they say, because those are theirs.
			//
			// And the patch's own answer on top of the member's
			// (docs/adr/095). Without the last clause this export is a way
			// around a withheld roster: a member of one patch could carry
			// out the member list of an unrelated patch that had taken its
			// list down, which is precisely the drift between two copies of
			// the boundary that docs/adr/089 exists to prevent. Inside the
			// room nothing changes — a member of a patch exports the room
			// they can already see.
			//
			// The public branch also pins status = 'active', as ListMembers
			// does for an outsider. Without it an invited row (docs/adr/098)
			// — role 'member', visible by default, nobody's decision yet —
			// would leave as a member of a patch the person never agreed
			// to join, and a pending request or a departed member would
			// travel the same way.
			Rule: "on a patch that travelled: the viewer's own rows, every row on a patch they administer, active rows on a patch they are inside, and otherwise only visible active member/admin rows that the patch itself publishes.",
			Where: `node_id IN (` + sqlVisibleNodes + `) AND (user_id = ? OR node_id IN (` + sqlAdminNodes + `) OR (status = 'active' AND node_id IN (` + sqlInsiderNodes + `)) OR (visible = 1 AND status = 'active' AND (` +
				`(role IN ('member','admin') AND node_id IN (` + sqlOpenRosterNodes + `))` +
				` OR (role = 'admin' AND node_id IN (` + sqlAdminRosterNodes + `)))))`,
		},
		"contact_items": {
			// The users rule above already decided this, for the reason it
			// gives about bio and links: nobody asked this person whether
			// their profile should be copied to a new server. A contact item
			// is the sharper case. Sharing a number into a patch says the
			// people in that room may reach you; it does not say any one of
			// them may carry it to an instance you have never heard of, whose
			// admins you did not choose and whose members you will never meet
			// (docs/adr/083).
			//
			// A person's own card is not lost by this: the personal export
			// (docs/adr/012) carries their items with the patches each is
			// shared into, which is the mechanism for leaving with what is
			// yours. The member seamrip is for standing up a fork of a
			// community, and a fork can re-invite people out of band the same
			// way it must for their email.
			Rule:  "never: shared into a room is not licensed to a new server, and the admin seamrip is the only export that moves other people's reachability (docs/adr/083, matching the contact card's absence from the users stub).",
			Never: true,
		},
		"contact_item_shares": {
			Rule:  "never, with the items they disclose.",
			Never: true,
		},
		"node_locations": {
			// Where a patch is, is on its page for anyone who can open it.
			Rule:  "the other locations of a patch that travelled.",
			Where: "node_id IN (" + sqlVisibleNodes + ")",
		},
		"seats": {
			// A council's structure is public (docs/adr/051), while holder
			// identities follow the roster gate and member visibility switch
			// (docs/adr/006, docs/adr/095), matching withholdSeatHolders.
			Rule:  "the council of a patch that travelled; holder_id is blanked for outsiders when withheld by the patch's roster setting or the member's visibility switch.",
			Where: "node_id IN (" + sqlVisibleNodes + ")",
			Cols: map[string]string{
				"holder_id": `CASE WHEN holder_id IS NULL
					OR node_id IN (` + sqlInsiderNodes + `)
					OR (node_id IN (SELECT rn.id FROM nodes rn WHERE rn.public_member_list != 'nobody')
						AND NOT EXISTS (SELECT 1 FROM memberships hm
							WHERE hm.node_id = mv.node_id AND hm.user_id = mv.holder_id AND hm.visible = 0))
					THEN holder_id ELSE NULL END`,
			},
		},
		"aggregators": {
			Rule:  "never: an aggregator is instance-level crosswalk curation read only in the admin panel (docs/adr/056), and its URL is a quasi-secret.",
			Never: true,
		},
		"event_sources": {
			Rule:  "only feeds on a patch the viewer administers, and never a crosswalk entry — a feed URL can carry a token, and the aggregator a crosswalk row belongs to does not travel.",
			Where: "id IN (" + sqlVisibleSources + ")",
		},
		"aggregator_ignored_names": {
			Rule:  "never, with its aggregator.",
			Never: true,
		},
		"aggregator_programs": {
			Rule:  "never, with its aggregator.",
			Never: true,
		},
		"event_source_skips": {
			Rule:  "the skip list of a feed that travelled.",
			Where: "source_id IN (" + sqlVisibleSources + ")",
		},
		"event_series": {
			Rule:  "only on a patch the viewer administers: a rule is a template for dates not yet on the calendar, at a tier the patch chose, and the dates that exist travel as events.",
			Where: "id IN (" + sqlVisibleSeries + ")",
		},
		"event_series_skips": {
			Rule:  "the skipped dates of a series that travelled.",
			Where: "series_id IN (" + sqlVisibleSeries + ")",
		},
		"events": {
			Rule:  "on a patch that travelled: public events, plus members-only ones where the viewer is a member or admin of the event's own patch, plus followers ones where they follow it and its Follower Permissions still grant events.",
			Where: "id IN (" + sqlVisibleEvents + ")",
			Cols: map[string]string{
				// A date whose rule stayed behind arrives as an ordinary
				// event. Left pointing at a series the archive does not
				// carry, the import would mint an id for nothing and the
				// row would fail its foreign key.
				"series_id":         "CASE WHEN series_id IN (" + sqlVisibleSeries + ") THEN series_id ELSE NULL END",
				"series_occurrence": "CASE WHEN series_id IN (" + sqlVisibleSeries + ") THEN series_occurrence ELSE '' END",
				// Provenance points at a feed row, and most viewers carry
				// no feeds. Blanked rather than dropped: the event is the
				// community's, the feed it came through is the admin's.
				"source_id": "CASE WHEN source_id IN (" + sqlVisibleSources + ") THEN source_id ELSE NULL END",
			},
		},
		"event_links": {
			Rule:  "confirmed links where both ends travelled — the event and the patch it is linked to; who asked for the link and whether the co-host may edit travel only with an admin of either side.",
			Where: "event_id IN (" + sqlVisibleEvents + ") AND node_id IN (" + sqlVisibleNodes + ")",
			Cols: map[string]string{
				"absorb_event_id": "CASE WHEN absorb_event_id IN (" + sqlVisibleEvents + ") THEN absorb_event_id ELSE NULL END",
				// Handshake bookkeeping (docs/adr/2026-10-19-co-hosts-read-
				// as-equals-and-the-owner-can-share-the-pen.md). The API
				// states edit rights only to the two sides of a link, and
				// requested_by to nobody once the link is confirmed, so a
				// member who speaks for neither side carries neither.
				//
				// requested_by is NOT NULL (migration 034), and Import skips a
				// row its schema refuses, so NULL here would lose the link on
				// the fork. It blanks to the system user instead, which every
				// database has, maps to itself on import, and names nobody.
				"can_edit":     "CASE WHEN " + sqlLinkSide + " THEN can_edit ELSE 0 END",
				"requested_by": "CASE WHEN " + sqlLinkSide + " THEN requested_by ELSE '" + SentinelUserID + "' END",
			},
		},
		"aggregator_offer_dismissals": {
			Rule:  "never, with its aggregator.",
			Never: true,
		},
		"event_mentions": {
			Rule:  "the cross-quilt doorways of an event that travelled.",
			Where: "event_id IN (" + sqlVisibleEvents + ")",
		},
		"proposals": {
			Rule:  "on a patch whose record this viewer may read, and a removal only from a patch they are inside; the mirrored charter text follows the charter's visibility (docs/adr/036).",
			Where: "id IN (" + sqlVisibleProposals + ")",
			Cols:  map[string]string{"proposed_body": charterText("proposed_body")},
		},
		"attestations": {
			Rule:  "on a patch whose record this viewer may read: what a community decided elsewhere was a public read (docs/adr/052) until the record could be closed.",
			Where: "node_id IN (" + sqlRecordNodes + ")",
		},
		"amendment_attestations": {
			Rule:  "on a patch whose record this viewer may read; the adopted text follows the charter's visibility.",
			Where: "node_id IN (" + sqlRecordNodes + ")",
			Cols: map[string]string{
				"adopted_body": charterText("adopted_body"),
				// The charter this adopted, when that charter travelled.
				// Nullable already, because a record of what a meeting
				// adopted outlives the document (migration 051).
				"doc_id": "CASE WHEN doc_id IN (" + sqlVisibleDocs + ") THEN doc_id ELSE NULL END",
			},
		},
		"attestation_names": {
			Rule:  "the names on an attestation that travelled.",
			Where: "attestation_id IN (SELECT va.id FROM attestations va WHERE va.node_id IN (" + sqlRecordNodes + "))",
		},
		"votes": {
			Rule:  "the votes on a proposal that travelled: a tally is what makes the record a decision.",
			Where: "proposal_id IN (" + sqlVisibleProposals + ")",
		},
		"election_candidates": {
			Rule:  "the slate of a proposal that travelled.",
			Where: "proposal_id IN (" + sqlVisibleProposals + ")",
		},
		"election_ballots": {
			Rule:  "the approvals cast on a proposal that travelled.",
			Where: "proposal_id IN (" + sqlVisibleProposals + ")",
		},
		"election_abstentions": {
			Rule:  "the ballots cast for nobody on a proposal that travelled: turnout is half of why a contest settled as it did.",
			Where: "proposal_id IN (" + sqlVisibleProposals + ")",
		},
		"proposal_comments": {
			Rule:  "the discussion under a proposal that travelled.",
			Where: "proposal_id IN (" + sqlVisibleProposals + ")",
		},
		"comment_reactions": {
			Rule:  "the reactions on a comment that travelled.",
			Where: "comment_id IN (SELECT vc.id FROM proposal_comments vc WHERE vc.proposal_id IN (" + sqlVisibleProposals + "))",
		},
		"notices": {
			Rule:  "never: the noticeboard is the room's, and a member carries their own notices out through the personal export instead (docs/adr/081).",
			Never: true,
		},
		"notice_replies": {
			Rule:  "never, with the noticeboard.",
			Never: true,
		},
		"notice_reactions": {
			Rule:  "never, with the noticeboard.",
			Never: true,
		},
		"notice_reply_reactions": {
			Rule:  "never, with the noticeboard.",
			Never: true,
		},
		"proposal_revisions": {
			Rule:  "the revision history of a proposal that travelled; mirrored charter text follows the charter's visibility.",
			Where: "proposal_id IN (" + sqlVisibleProposals + ")",
			Cols: map[string]string{
				// proposal_revisions has no node_id of its own, so the
				// charter-text test is asked through the proposal.
				"proposed_body": `CASE WHEN COALESCE(proposed_body,'') = ''
					OR EXISTS (SELECT 1 FROM proposals rp WHERE rp.id = mv.proposal_id
						AND rp.node_id IN (` + sqlInsiderNodes + `))
					OR NOT EXISTS (SELECT 1 FROM proposals rp JOIN governance_docs rg ON rg.node_id = rp.node_id
						WHERE rp.id = mv.proposal_id AND rg.visibility = 'members')
					THEN proposed_body ELSE '' END`,
			},
		},
		"governance_docs": {
			Rule:  "on a patch that travelled: public charters, plus members-only ones where the viewer is a member or admin of that patch (docs/adr/036).",
			Where: "id IN (" + sqlVisibleDocs + ")",
		},
		"claim_requests": {
			Rule:  "never: a claim is a person's evidence of who they are, handled by the instance's review (docs/adr/030), not the patch's record.",
			Never: true,
		},
		"notification_preferences": {
			Rule:  "never: a person's own settings travel in their own export (docs/adr/012, affordance 1), not in somebody else's fork.",
			Never: true,
		},
		"mentions": {
			Rule: "mentions in comments under a proposal that travelled, in a patch the viewer is inside; never one on the noticeboard, which does not travel. Outside the room a mention can name a member the viewer could not list, so those stay and the text reads \"@Someone\" (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md).",
			Where: "comment_id IN (SELECT mc.id FROM proposal_comments mc JOIN proposals mp ON mp.id = mc.proposal_id WHERE mp.node_id IN (" + sqlInsiderNodes + ") AND mp.id IN (" + sqlVisibleProposals + "))",
		},
		"patch_notification_levels": {
			Rule:  "never: which patches a person has quieted is their own setting, and travels in their own export, not in somebody else's fork (issue #557).",
			Never: true,
		},
		"patch_notification_config": {
			Rule:  "the notification categories of a patch the viewer is inside.",
			Where: "node_id IN (" + sqlInsiderNodes + ")",
		},
	}
}

// View returns the member-view rule for a table, and whether one is stated.
func (t Table) View() (MemberView, bool) {
	v, ok := memberViews()[t.Name]
	return v, ok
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
		items, err := queryMemberTable(db, t, v, viewerID)
		if err != nil {
			return fmt.Errorf("member export %s: %w", t.Name, err)
		}
		rows[t.Name] = items

		refs, err := userRefColumns(db, t.Name)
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
		all, err := queryMemberTable(db, t, v, viewerID)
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
func queryMemberTable(db *database.DB, t Table, v MemberView, viewerID string) ([]map[string]any, error) {
	q := memberQuery(t, v)
	args := make([]any, strings.Count(q, "?"))
	for i := range args {
		args[i] = viewerID
	}
	return scanRows(db, q, t.Columns, args)
}

// scanRows reads a result set into column-keyed maps, the shape Import
// reads back.
func scanRows(db *database.DB, query string, columns []Column, args []any) ([]map[string]any, error) {
	rs, err := db.Query(query, args...)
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
func userRefColumns(db *database.DB, table string) ([]string, error) {
	rs, err := db.Query(`SELECT "from" FROM pragma_foreign_key_list(?) WHERE "table" = 'users'`, table)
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
