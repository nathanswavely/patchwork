package handler

// The deletion boundary (docs/adr/086, generalised).
//
// Deleting an account keeps the users row as a tombstone, so **every foreign
// key declared ON DELETE CASCADE never fires**. Whatever a person's rows are
// supposed to do when they leave has to be written down and carried out by
// hand — the ADR does exactly that for seats.holder_id, and the purge list in
// account_deletion.go does it for the tables that go.
//
// A list maintained by hand fails silently when somebody adds a table and
// does not think of it: nothing errors, the rows simply stay. docs/adr/083's
// contact_items was added that way and left a person's phone number in the
// database after they deleted their account. The seamrip boundary has had a
// test against this failure mode since migration 050's seats
// (TestEveryTableHasABoundaryDecision) and the member view since docs/adr/089
// (TestEveryTableHasAMemberViewRule). This is the same guard for the third
// list.
//
// The rules are declared here rather than in account_deletion.go so the
// question reads as its own thing: not "what does the purge loop run", but
// "what happens to this table when a person leaves".

// deletionDisposition is what a self-serve deletion does with one table.
type deletionDisposition int

const (
	// purged: the rows are the person alone and are deleted outright.
	purged deletionDisposition = iota
	// kept: the rows are a community record that outlives the person, who
	// remains as a tombstone reference — a vote still has a voter.
	kept
	// emptied: the rows stay and the person's own fields in them are
	// cleared, the way the users row itself is.
	emptied
)

// deletionAlsoPersonal names tables whose rows are about a person through a
// reference the schema does not declare as a foreign key, so the boundary
// test's walk cannot find them. Each still needs a rule; this is only how the
// test learns to ask.
func deletionAlsoPersonal() map[string]string {
	return map[string]string{
		"ap_followers":   "local_actor_id is polymorphic — local_actor_type says whether it names a user or a node — so there is no foreign key to follow.",
		"blocked_people": "blocker_id and blocked_id are deliberately not foreign keys (the tombstone means a cascade never fires), so the walk cannot find the table through the schema.",
		"label_messages": "sender_id is deliberately not a foreign key (the tombstone means a cascade never fires, and a message may come from nobody at all), so the walk cannot find the table through the schema.",
	}
}

// deletionRule is one table's answer, with the reasoning that makes it one.
type deletionRule struct {
	Disposition deletionDisposition
	// Why is prose and is required: it is what the boundary test checks for,
	// and what a reader comes here to find.
	Why string
}

// deletionRules maps a table to what deletion does with it. Every table whose
// rows are about one person needs an entry — see personalTables in the test
// for how that set is derived from the schema rather than listed here.
func deletionRules() map[string]deletionRule {
	return map[string]deletionRule{
		// Credentials and delivery state: the person is the only referent.
		"sessions":                 {purged, "a session is the person signed in; there is nobody left to be signed in as."},
		"credentials":              {purged, "a passkey authenticates one person and authenticates nobody once they are gone."},
		"recovery_codes":           {purged, "a way back into an account that no longer opens."},
		"notifications":            {purged, "delivery state for a reader who will not read."},
		"notification_preferences": {purged, "how to reach somebody who has asked not to be reached at all."},
		"patch_notification_levels": {purged, "how loudly one patch may reach somebody who will not be reached at all (issue #557)."},

		// Relationships that end when the person does.
		"memberships":         {purged, "standing in a community is a relationship, and it ends. Removing it is also what ends every contact disclosure (docs/adr/083)."},
		"user_quilts":         {purged, "the person's own list of other quilts."},
		"remote_follows":      {purged, "a follow the person made, relayed by the instance actor on their behalf."},
		"label_stewards":      {purged, "a steward listing names a person to contact."},
		"ap_followers":        {purged, "an inbox to deliver to, for an actor that is now gone."},
		"event_going":         {purged, "a person's private mark that they are going to an event; the host's count simply stops including them (docs/adr/086, docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md)."},
		"blocked_people":      {purged, "a person's private preference about another account, erased on either side: the rows they made and the rows made about them (docs/adr/086, docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md)."},
		"muted_event_patches": {purged, "a person's private choice about their own Events list; the user_id cascade cannot fire against a tombstone (docs/adr/086, docs/adr/2026-12-17-a-reader-can-mute-a-patchs-events-in-the-events-list.md)."},
		"contact_items":       {purged, "a contact card is the person, never an act. Ending the disclosure is not erasing the value, and CASCADE cannot fire against a tombstone (docs/adr/083)."},
		"contact_item_shares": {purged, "with the items they disclose."},
		"node_trusted_contributors": {purged, "standing on one patch's calendar, held by a person who is gone. It is the per-patch half of the grant the tombstone already clears " +
			"on the users row (trusted_contributor = 0), and leaving it would let a tombstone post events unreviewed " +
			"(docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar.md)."},
		"trust_requests": {purged, "an ask to be trusted, made by somebody who will not be there to be trusted. Like a pending claim, it asks an admin to hand something to a person who cannot receive it; " +
			"unlike a claim there is no settled half worth keeping, because what the answer produced is the grant, and the grant goes above."},
		"help_kind_coordinators": {purged, "a grant to read and answer one kind of help's requests, held by a person who is gone; like the per-patch trust grant, it is a standing and not an act. " +
			"Only the rows where this person is the coordinator: a grant they gave as an admin stays, attributed to the tombstone " +
			"(docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md)."},
		"help_coordinator_areas": {purged, "the areas one of those grants named; the schema cascades them and this list says so out loud."},
		"help_volunteers": {purged, "a person's own ask to volunteer for one kind of help, and their standing as a volunteer once answered; like a coordinator's grant, a standing an absent person cannot honour " +
			"(docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md)."},
		"help_volunteer_areas": {purged, "the areas one of those asks named, and how each was answered. Only the rows of the person's own ask: a row they answered as a coordinator stays, and answered_by names the tombstone."},
		"help_volunteer_answers": {purged, "what the person told one patch's coordinators about themselves when asking to volunteer; it is theirs alone."},
		"help_volunteer_declines": {purged, "when the person was last declined for an area of a kind of help, which paces asks a deleted account will not make. Only the rows about the person: a decline they gave as a coordinator stays, and declined_by names the tombstone."},
		"help_volunteer_rings": {purged, "when a coordinator was last told this person was waiting; it paces asks a deleted account will not make, and a ring the person received paces asks to somebody who will not hear them. Both sides go."},
		"help_request_helpers": {purged, "a volunteer's place on somebody's request for help, which a deleted account cannot honour; the coordinators see one fewer on it. Only rows on help not yet given: " +
			"a row on help already given is the record of who went and stays, naming the tombstone, as do the rows where the person assigned somebody else " +
			"(docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md)."},
		"help_request_rings": {purged, "when a volunteer was last told they were put on a request or taken off it; it paces rings a deleted account will not receive."},
		"help_recipients": {emptied, "the person a request for help was for. A row tied to the account loses its name, its contact and the tie itself, and the requests it asked are withdrawn if still open and erased " +
			"(eraseHelpRecipientOf); a row a person entered for somebody who phoned stays, entered_by naming the tombstone, since that is an act and the name in it is not theirs."},
		"help_requests": {kept, "a request for help is the community's record of what it was asked and how it answered; entered_by, reviewed_by and confirmed_by name the tombstone, and the requests the person asked for themselves are erased by eraseHelpRecipientOf. A patch's own request has no recipient and nothing of the person in it but those acts."},
		"trust_request_nodes": {purged, "the patches one of those asks named; the schema cascades them and this list says so out loud."},

		// Curation and provenance: the row is an instance or patch record
		// and the person is who did it, which is exactly what a record is
		// for. None of these was decided before this boundary existed; each
		// states the behaviour that already ran.
		"aggregators":                 {kept, "instance-level crosswalk curation (docs/adr/056); added_by is provenance for a record the instance keeps."},
		"aggregator_programs":         {kept, "a crediting decision, kept with its aggregator."},
		"aggregator_ignored_names":    {kept, "a curation decision, kept with its aggregator."},
		"aggregator_offer_dismissals": {kept, "a curation decision about an event, not a fact about the person."},
		"event_sources":               {kept, "a feed belongs to the patch it was attached to; added_by is provenance."},
		"intro_sends":                 {kept, "a record that the quilt wrote to a listing's owner, kept with the patch so nobody writes twice; sent_by is provenance (docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md)."},
		"native_apps":                 {kept, "the quilt vouches for the app, not the admin who typed it in (docs/adr/2026-09-20-an-instance-vouches-for-an-app.md). Purging it would quietly unpublish an identifier — and so break sign-in for everybody using that app — because one admin closed their account; added_by is provenance, and removing a listing is an admin's deliberate act."},
		"patch_invites":               {kept, "a patch's invite link and its unanswered emailed invitations are the patch's own way in, which any of its admins can turn off; created_by is provenance, and the page a link opens names a deleted inviter the way every surface does (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md)."},
		"governance_docs":             {kept, "a charter is the community's text; created_by is provenance and the document outlives everyone."},
		"invite_links":                {kept, "instance-scoped and single-use (docs/adr/001); created_by is provenance. NOTE: this records what already happens rather than a decision anybody made — an unspent link outliving the admin who issued it may deserve a second look, and this boundary is where that argument belongs."},

		// Standing offers, which an absent person cannot honour.
		"election_candidates":  {purged, "a candidacy is an offer to serve, and a tombstone must not win a seat."},
		"interim_admin_offers": {purged, "a question addressed to the person, and an account that no longer exists cannot answer it or step in."},
		"claim_requests":       {purged, "a pending claim asks an admin to hand a patch to somebody who will not receive it. Settled claims are a record of a review and are kept, minus the address they carried."},

		// Acts of record. The person becomes a tombstone reference and the
		// row stays: this is the whole design (docs/adr/086).
		"proposals":              {kept, "a proposal is an act; the community's record cannot lose its author."},
		"votes":                  {kept, "a ballot is a decision that stays counted."},
		"sense_answers":          {purged, "counts already leave out anyone no longer in the room, so the row keeps nothing visible and would only preserve an attributable opinion of somebody who asked to be erased (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md)."},
		"proposal_comments":      {kept, "said in a room, and the room's record keeps it."},
		"comment_reactions":      {kept, "part of the same record."},
		"proposal_revisions":     {kept, "the history of a text the community edited."},
		"proposal_outcomes":      {kept, "a note on what happens next is an act on the community's record; author_id and struck_by keep pointing at the tombstone, whose name every read substitutes."},
		"events":                 {kept, "an event happened; who posted it is provenance."},
		"event_series":           {kept, "a repeating event is the patch's calendar; who set it up is provenance, and its admins can still change or end it."},
		"notices":                {kept, "a notice is addressed to a room and stays in it (docs/adr/081)."},
		"notice_replies":         {kept, "part of the notice's record."},
		"notice_reactions":       {kept, "part of the notice's record, as a comment's reactions are."},
		"notice_reply_reactions": {kept, "part of the same record."},
		"nodes":                  {kept, "a patch outlives its creator; deletion is refused while they are its only admin."},
		"seats":                  {kept, "a seat outlives its holder; holder_id is nulled by hand because CASCADE cannot fire (docs/adr/086)."},
		"attestations":           {kept, "a community's statement about a decision it made."},
		"attestation_names":      {kept, "the names that statement carried."},
		"amendment_attestations": {kept, "a text a meeting adopted."},
		"audit_log":              {kept, "the record of what was done, including the deletion itself."},
		"tags":                   {kept, "a coined word is a vocabulary act, not the person alone (docs/adr/114). By the time somebody leaves, a tag they suggested may be worn by a dozen patches, and a suggestion still waiting stays in the queue for an admin to decide, attributed to the tombstone."},
		"content_reports":        {kept, "a report is a moderation record; the queue must not lose its history."},
		"label_messages":         {kept, "a message to the people who run the quilt is part of the queue's history, like a report; the account it came from is the tombstone's, and the admins clear what they have answered."},
		"event_series_links":     {kept, "a repeating event's arrangement with another patch, neither of which is the person."},
		"event_links":            {kept, "a link between an event and a patch, neither of which is the person."},
		"mentions":               {kept, "part of what somebody else wrote. The row stays so the sentence still has somebody in it, and every read names the tombstone \"Deleted account\" (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md)."},
		"election_ballots":       {kept, "an approval vote that stays counted."},
		"election_abstentions":   {kept, "a ballot cast for nobody, which is a vote and stays counted: turnout is what decides a contest."},

		// The row stays and the person's own fields in it are cleared.
		"users": {emptied, "the tombstone: the row is kept so every RESTRICT holds, the identity columns are emptied, and the username is retired rather than freed."},
	}
}

// deletionPurges is the statement list the deletion runs, in order. It lives
// here beside the rules so the decision and its execution are read together,
// and so the boundary test can check that a table called purged is one.
// Every statement binds the person's id once.
func deletionPurges() []string {
	return []string{
		`DELETE FROM sessions WHERE user_id = ?`,
		`DELETE FROM credentials WHERE user_id = ?`,
		`DELETE FROM recovery_codes WHERE user_id = ?`,
		`DELETE FROM notifications WHERE user_id = ?`,
		`DELETE FROM notification_preferences WHERE user_id = ?`,
		`DELETE FROM patch_notification_levels WHERE user_id = ?`,
		`DELETE FROM memberships WHERE user_id = ?`,
		`DELETE FROM user_quilts WHERE user_id = ?`,
		`DELETE FROM remote_follows WHERE user_id = ?`,
		`DELETE FROM label_stewards WHERE user_id = ?`,
		`DELETE FROM election_candidates WHERE user_id = ?`,
		`DELETE FROM sense_answers WHERE user_id = ?`,
		// An interim admin offer is a question addressed to the person, and
		// an account that no longer exists cannot answer it or serve (docs/adr/
		// 2026-10-19-an-interim-admin-is-asked-first.md), for the reason a
		// standing candidacy goes above.
		`DELETE FROM interim_admin_offers WHERE user_id = ?`,
		`DELETE FROM ap_followers WHERE local_actor_type = 'user' AND local_actor_id = ?`,
		`DELETE FROM claim_requests WHERE user_id = ? AND status = 'pending'`,
		// Shares first, though the FK would cascade them: this list is the
		// statement of what goes, and a reader should not have to know the
		// schema to see that it goes.
		// Blocks, in both directions. Two statements because each binds the
		// person once: the ones they made, and the ones made about them.
		`DELETE FROM event_going WHERE user_id = ?`,
		`DELETE FROM blocked_people WHERE blocker_id = ?`,
		`DELETE FROM blocked_people WHERE blocked_id = ?`,
		`DELETE FROM muted_event_patches WHERE user_id = ?`,
		`DELETE FROM contact_item_shares WHERE item_id IN (SELECT id FROM contact_items WHERE user_id = ?)`,
		`DELETE FROM contact_items WHERE user_id = ?`,
		// The trusted-contributor grant and the ask for it. Only the rows
		// where this person is the one trusted: a row they granted or decided
		// as an instance admin stays, attributed to the tombstone, because
		// that is a decision they made and not a standing they held.
		//
		// Nodes before requests, though the FK would cascade them, for the
		// same reason contact_item_shares is listed above its items: this
		// list is the statement of what goes.
		`DELETE FROM trust_request_nodes WHERE request_id IN (SELECT id FROM trust_requests WHERE user_id = ?)`,
		`DELETE FROM trust_requests WHERE user_id = ?`,
		`DELETE FROM node_trusted_contributors WHERE user_id = ?`,
		// A coordinator's grants on kinds of help. Deleting the memberships
		// above already ended them, by the trigger that ends a grant with
		// its membership; they are listed for the reason the shares are.
		// Areas before grants, as trust_request_nodes is before its requests.
		`DELETE FROM help_coordinator_areas WHERE user_id = ?`,
		`DELETE FROM help_kind_coordinators WHERE user_id = ?`,
		// A person's own asks to volunteer. Deleting the memberships above
		// already took those of a patch they were a member of, by the
		// trigger that ends volunteering with its membership; an ask made
		// from outside a patch has no membership to end and goes here.
		// Areas and answers first, as the shares are above their items. Only
		// the person's own: an area row they answered as a coordinator
		// stays.
		`DELETE FROM help_volunteer_areas WHERE volunteer_id IN (SELECT id FROM help_volunteers WHERE user_id = ?)`,
		`DELETE FROM help_volunteer_answers WHERE volunteer_id IN (SELECT id FROM help_volunteers WHERE user_id = ?)`,
		`DELETE FROM help_volunteers WHERE user_id = ?`,
		`DELETE FROM help_volunteer_declines WHERE user_id = ?`,
		`DELETE FROM help_volunteer_rings WHERE asker_id = ?`,
		`DELETE FROM help_volunteer_rings WHERE recipient_id = ?`,
		// Their place on other people's requests for help, where the help
		// is not given yet. Deleting the memberships above already took the
		// rows on requests of a patch they were in, by the trigger that ends
		// them with the membership; listed for the reason the shares are.
		`DELETE FROM help_request_helpers WHERE user_id = ? AND given_at IS NULL`,
		`DELETE FROM help_request_rings WHERE user_id = ?`,
	}
}

// DeletionRuleView is deletionRule as the boundary test sees it.
type DeletionRuleView struct {
	IsPurged bool
	Why      string
}

// DeletionRules exposes the boundary for the test in handler_test.
func DeletionRules() map[string]DeletionRuleView {
	out := map[string]DeletionRuleView{}
	for name, r := range deletionRules() {
		out[name] = DeletionRuleView{IsPurged: r.Disposition == purged, Why: r.Why}
	}
	return out
}

// DeletionAlsoPersonal exposes the escape hatch for the boundary test.
func DeletionAlsoPersonal() map[string]string { return deletionAlsoPersonal() }

// DeletionPurgeStatements exposes the purge list for the boundary test.
func DeletionPurgeStatements() []string { return deletionPurges() }
