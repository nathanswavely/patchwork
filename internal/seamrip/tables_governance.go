package seamrip

// governanceTables returns the export/import specification for proposals,
// seats, attestations, elections, comments, votes, notices, governance docs,
// claims, and notification settings, in dependency order. Split out of
// seamrip.go to keep each file under the size ceiling.
func governanceTables() []Table {
	return []Table{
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
