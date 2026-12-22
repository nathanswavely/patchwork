package handler

// Instance-admin reach into a patch (docs/adr/115).
//
// An instance admin's reach into a patch is custody, not rank: it exists
// exactly while the patch has no admin of its own, and ends the moment
// somebody holds the role. That rule is decided and its implementation is
// deliberately deferred (issue #286), so this file is a **characterization**
// of what the handlers do today, not an assertion that they are right.
//
// It exists because of how the reach got here. Nobody decided it. Every
// `user.Role == "admin"` on a node-scoped route was copied from the handler
// next door, about thirty times, past the point where its own justification
// still applied. `event_links.go` granted the reach "everywhere" in a sentence
// whose own parenthetical said "unclaimed", and `event_submissions.go` called
// it "global admin override ... as on every node endpoint" three lines below
// code implementing ADR 026's rule that active calendars are reviewed by that
// patch's admins, "never the instance admin". ADR 115 quotes both; the
// comments now state the rule and point here.
//
// A reflex that spreads by copying will keep spreading while the rule waits.
// So every site is declared here with what ADR 115 says it should end up as,
// and `TestEveryInstanceAdminReachIsDeclared` fails the build on a
// thirty-first. The cost of adding one is now reading this file; the cost of
// adding one silently is gone.
//
// This file sees the checks in this package and nothing else. The routes they
// open, and the six that middleware.RequireNodeRole opens before any handler
// runs, are declared from the caller's side by cmd/patchwork's
// TestEveryRouteAnInstanceAdminReachesIsDeclared.
//
// When #286 is implemented this file stops being a snapshot and becomes the
// rule: the `settled` column goes all true, and anything that is not
// `custodyUnclaimed`, `custodyVacated`, `instanceSurface` or `speech` is gone.

// reachDisposition is what docs/adr/115 says an instance admin holding no
// role in a patch should be able to do at one site. It describes the decided
// end state, which is not always what the code does yet — see `settled`.
type reachDisposition int

const (
	// reachNone: nothing. The patch has an admin of its own, so it is held by
	// nobody else, and this check should not consult user.Role at all.
	reachNone reachDisposition = iota
	// reachCustodyUnclaimed: the calendar of a patch nobody has claimed, held
	// in trust (docs/adr/026, 031, 056, 057). Worth nothing once it is
	// claimed.
	reachCustodyUnclaimed
	// reachCustodyVacated: a claimed patch with zero active admins, held only
	// to hand back. The one act is putting an admin in place.
	reachCustodyVacated
	// reachInstanceSurface: not a patch's to hold in the first place, so
	// custody never applied. The instance's own roster, the quilt's own
	// curation.
	reachInstanceSurface
	// reachSpeech: commenting, kept deliberately (proposals.go's
	// CreateProposal comment). Speech is not authority over a patch.
	reachSpeech
	// reachRecordsIt: grants nothing. Asks whether the instance role is what
	// let an act through, so the audit entry can say so (audit_reach.go).
	reachRecordsIt
)

// instanceAdminReach is every function in this package that compares a
// signed-in user's instance role against "admin". Keyed by "file.go:Func" so
// the entry survives the line moving.
//
// `count` is how many such comparisons the function contains, so that adding
// a second one to a function that already has an entry still fails. `settled`
// is whether the code already does what `end` says; false means issue #286
// changes this site.
var instanceAdminReach = map[string]struct {
	end     reachDisposition
	count   int
	settled bool
	why     string
}{
	"account_deletion.go:DeleteMyAccount": {reachInstanceSurface, 1, true,
		"Refuses the last instance admin's own deletion. About the instance's roster, never about a patch."},

	"audit_reach.go:actingWithoutRole": {reachRecordsIt, 1, true,
		"Marks an audit entry acting_without_role when an instance admin's act on a patch went through on " +
			"the instance role alone. It refuses nothing and allows nothing; it is how the reach stops being " +
			"silent while #286 waits (docs/adr/2026-10-20-an-act-the-instance-role-let-through-says-so.md)."},

	"aggregators.go:crosswalkAccess": {reachCustodyUnclaimed, 2, true,
		"The one site that already states ADR 115's rule in full, and states it better than the ADR does: " +
			"manage on an unclaimed patch held in trust, suggest into a claimed patch only where its own " +
			"accept_event_suggestions switch is on (the patch's consent, and nothing publishes without its " +
			"admins), neither otherwise. Read its comment before changing anything in this file."},

	"aggregators.go:crosswalkNodeAccess": {reachCustodyUnclaimed, 1, false,
		"Reading and unmapping crosswalk entries. Follows sourceNodeAccess, which narrows to unclaimed."},

	"aggregators.go:DecideAggregatorHold": {reachNone, 1, false,
		"Deciding a hold on a claimed patch's feed is that patch's call."},

	"event_series.go:seriesEditable": {reachCustodyUnclaimed, 1, true,
		"Who may stand, change or end a repeating event's rule. Written after ADR 115 and to it: the " +
			"comparison sits inside the `unclaimed` branch alone, so an instance admin holding no role " +
			"on a patch with admins of its own reaches no series there."},

	"event_series_links.go:speaksForSeriesSide": {reachCustodyUnclaimed, 1, true,
		"Who speaks for one side of a repeating event's co-host handshake. Written to ADR 115 like " +
			"seriesEditable: the comparison sits inside the `unclaimed` branch alone, and it is " +
			"deliberately not userSpeaksForNode, whose wider reach is the one this file says not to copy."},

	"comments.go:CreateComment": {reachSpeech, 2, true,
		"Commenting on a proposal and the follower-permission gate around it. Kept: speech, not authority."},

	"comments.go:AddReaction": {reachSpeech, 2, true,
		"Reacting to a comment takes the same standing gate CreateComment does, added alongside it " +
			"(issue #321): a role on the patch, and the follower-permission gate around it. Same reasoning " +
			"as its neighbor — a reaction is speech, not authority."},

	"comments.go:RemoveReaction": {reachSpeech, 2, true,
		"Un-reacting, gated the same way as AddReaction even though the delete is already scoped to the " +
			"caller's own row (issue #321)."},

	"comments.go:DeleteComment": {reachNone, 1, false,
		"Deleting somebody else's comment is moderation, not speech. Routes through the report queue like " +
			"every other piece of content."},

	"deleted_accounts.go:viewerIsInPatchRoom": {reachNone, 1, false,
		"Who is in the room. Its own comment cites ADR 006's 'seen by that patch's admins and members " +
			"inside the workspace', and an instance admin holding no role is neither."},

	"event_links.go:userSpeaksForNode": {reachCustodyUnclaimed, 1, false,
		"The link handshake. Its comment says the instance admin speaks for unclaimed patches, whose " +
			"calendars they hold in trust, and the code says everywhere; ADR 115 is the comment winning."},

	"event_sources.go:sourceNodeAccess": {reachCustodyUnclaimed, 1, false,
		"Owning a patch's calendar feeds."},

	"event_sources.go:DetachEvent": {reachNone, 1, false,
		"Severing an imported event's provenance on a patch that runs itself."},

	"event_submissions.go:ListNodeEventSubmissions": {reachCustodyUnclaimed, 1, false,
		"A patch's own review queue. ADR 026: unclaimed queues are the instance admin's, active ones are " +
			"the patch's."},

	"event_submissions.go:ReviewEventSubmission": {reachCustodyUnclaimed, 2, false,
		"Two branches. The unclaimed one is already right and is ADR 026 working; the active one is the " +
			"reflex, and its comment used to call it the rule. Only the second changes."},

	"event_upload.go:BulkCreateEvents": {reachCustodyUnclaimed, 1, false,
		"The CSV door onto a patch's calendar."},

	"event_create.go:CreateEvent": {reachCustodyUnclaimed, 1, false,
		"Publishing straight to a calendar. ADR 026's grant 'must not reach into active patches'."},

	// UpdateEvent's direct door, lifted into a function so GetEvent can ask
	// it too (docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-
	// share-the-pen.md). Same check, same disposition.
	"event_update.go:eventDirectEditor": {reachCustodyUnclaimed, 1, false,
		"Editing anything on a patch's calendar."},

	"event_update.go:DeleteEvent": {reachCustodyUnclaimed, 1, false,
		"Removing an event from a patch's calendar."},

	"events.go:GetEvent": {reachCustodyUnclaimed, 1, false,
		"Reading a submission still pending review. Its comment is already about the unclaimed queue."},

	"governance.go:canReadPatchDocs": {reachNone, 1, false,
		"The largest single site. ADR 110 hangs the git transport off this predicate, so it is not one " +
			"charter: it is every doc body, revision, diff and committer name, in one condition. There is " +
			"no half-clone, so the door carries the whole rule."},

	"governance_docs.go:CreateGovernanceDoc": {reachNone, 1, false,
		"Writing a charter into a patch that runs itself."},

	"governance_docs.go:UpdateGovernanceDoc": {reachNone, 1, false,
		"Rewriting a charter a patch adopted."},

	"members_list.go:ListMembers": {reachNone, 2, false,
		"The pending/banned filter and the `insider` flag. The second exposes hidden memberships and " +
			"followers, and ADR 006 makes that switch the member's own."},

	"member_update.go:UpdateMember": {reachCustodyVacated, 1, false,
		"Putting an admin back. This is the recovery path inactivity.go:624 already names for a patch " +
			"whose seats were vacated (docs/adr/102), which is why it narrows to zero-active-admins " +
			"rather than disappearing."},

	"node_read.go:GetNode": {reachNone, 2, false,
		"Sets is_admin on the payload for any instance admin. Not a display bug: it truthfully reports " +
			"UpdateNode's authz. Twelve sites across Go and Svelte work around this one flag. The second " +
			"comparison is custody of an unclaimed patch's contact address " +
			"(docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md): shown to the instance admin " +
			"who may write to it, inside the is_unclaimed branch, so it ends when the patch is claimed."},

	"outreach.go:SetNodeContact": {reachCustodyUnclaimed, 1, true,
		"The address an intro goes to, on an unclaimed patch only (loadIntroNode selects on status). " +
			"The instance admin holds the listing in trust and may write to its owner; a trusted " +
			"contributor whose grant reaches the patch may enter the address beside them " +
			"(docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md, decision 2)."},

	"node_update.go:UpdateNode": {reachNone, 1, false,
		"Renaming a patch, moving it, changing its membership policy, its visibility, its appearance."},

	"node_update.go:DeleteNode": {reachInstanceSurface, 1, true,
		"Archive. A named exception in ADR 115: it removes a patch from the quilt rather than editing it, " +
			"which is instance curation and the moderation lever of last resort. CONTEXT.md already grants " +
			"it and ADR 034 already makes restore instance-admin-only on purpose."},

	"node_update.go:writeNodeNotFound": {reachInstanceSurface, 1, true,
		"Tells a caller that a slug is an archived patch rather than a missing one, so the person who " +
			"can bring it back knows it is there. Archive and restore are the named exception " +
			"(docs/adr/034, docs/adr/115), and the patch's own admins are told the same. Spelled " +
			"`viewer.Role`, which is why the first, name-matching version of the guard never saw it."},

	"proposal_withdraw.go:WithdrawProposal": {reachNone, 1, false,
		"Withdrawing a patch's proposal. Not enumerated in ADR 115's own list, but it is a held patch's " +
			"governance act and the rule reaches it. CreateProposal's comment used to call withdrawing, " +
			"applying and moderating stewardship the instance admin keeps; ApplyProposal's bypass was " +
			"already gone, and the comment now keeps only commenting."},

	"proposal_update.go:UpdateProposal": {reachNone, 1, false,
		"Editing a patch's proposal. Same reasoning as WithdrawProposal."},
}
