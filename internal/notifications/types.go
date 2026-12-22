package notifications

// Category groups notification types for admin-level patch configuration.
type Category string

const (
	CategoryProposals  Category = "proposals"
	CategoryGovernance Category = "governance"
	CategoryMembership Category = "membership"
	CategoryEvents     Category = "events"
	CategoryAdmin      Category = "admin"
	// The one category that is not a patch's own emission (docs/adr/076).
	// Every other notification in this system is a consequence of a
	// relationship the recipient already holds; this one is the quilt
	// speaking about who arrived. It is kept separate rather than folded
	// into Events or Admin so the exception stays legible, and the next
	// person proposing a broadcast has to argue for it rather than inherit
	// it.
	CategoryQuilt Category = "quilt"
	// The noticeboard (docs/adr/081). Its own category, named for the
	// surface, so a busy patch's board can be silenced per patch without
	// touching its events or proposals — the per-patch config and the
	// per-user preferences both key on category.
	CategoryNoticeboard Category = "noticeboard"
	// Help requests (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md).
	// Its own category, named for the surface as the noticeboard's is, so a
	// patch's help alerts can be silenced without touching its events or
	// proposals.
	CategoryHelp Category = "help"
)

// AllCategories returns every category in display order.
func AllCategories() []CategoryInfo {
	return []CategoryInfo{
		{CategoryProposals, "Proposals", "New proposals, voting updates, deadlines", true},
		{CategoryGovernance, "Governance", "Document and rules changes", true},
		{CategoryMembership, "Membership", "Join/leave notifications for admins", true},
		// Named for the surface, not for its old contents: nothing here
		// announces an event any more (docs/adr/093). What is left is an
		// admin queue's duties and answers to something a person did.
		{CategoryEvents, "Events", "Submissions, links, and program offers", true},
		{CategoryAdmin, "Admin", "Claim requests, submissions, suggested tags", true},
		{CategoryNoticeboard, "Noticeboard", "A notice whose author chose to tell members, replies on notices you're in, and reports for admins", true},
		{CategoryHelp, "Lend a hand", "Volunteer submissions, needs, and follow-ups", true},
		{CategoryQuilt, "The quilt", "A monthly note naming the patches that joined. Off unless you ask for it, and the one notification here that is not about you.", false},
	}
}

// CategoryInfo holds display metadata for a category.
type CategoryInfo struct {
	ID          Category `json:"id"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	// PatchScoped is whether a patch admin may switch this category off for
	// their own patch. Every category is a patch's own emission except the
	// bulletin, which belongs to no patch — offering a patch a switch over
	// it would imply it had one.
	PatchScoped bool `json:"-"`
}

// PatchCategories returns the categories a patch admin can configure: all of
// them except the broadcast, which no patch emits (docs/adr/076).
func PatchCategories() []CategoryInfo {
	var out []CategoryInfo
	for _, ci := range AllCategories() {
		if ci.PatchScoped {
			out = append(out, ci)
		}
	}
	return out
}

// NotificationType is the specific notification type string stored in the DB.
type NotificationType string

const (
	ProposalNew NotificationType = "proposal.new"
	// ProposalSenseCheck is what a sense check sends in place of ProposalNew
	// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md): the
	// same audience, said differently, because "new proposal" would tell
	// people a vote is open. ProposalSenseCheckClosed goes to the person who
	// asked, once, when the window ends. Neither is High, so neither emails
	// by default.
	ProposalSenseCheck       NotificationType = "proposal.sense_check"
	ProposalSenseCheckClosed NotificationType = "proposal.sense_check_closed"
	ProposalVoting           NotificationType = "proposal.voting"
	ProposalVoteReceived     NotificationType = "proposal.vote_received"
	ProposalApproved         NotificationType = "proposal.approved"
	ProposalRejected         NotificationType = "proposal.rejected"
	ProposalApplied          NotificationType = "proposal.applied"
	ProposalComment          NotificationType = "proposal.comment"
	// ProposalRevised tells the people who already voted or commented that the
	// text they took part in has changed under them. Participants, like a
	// comment, and Normal: it is news about a vote they hold, not a decision.
	ProposalRevised NotificationType = "proposal.revised"
	// ProposalOutcome tells the people who took part in a proposal what its
	// author or an admin wrote about what happens next, once it settled.
	// Participants and Normal, like a comment: news about a vote they held.
	ProposalOutcome NotificationType = "proposal.outcome"
	// ProposalReviewDue is the one reminder a note's review date earns, to
	// the writer or, once they have left, to the patch's admins.
	ProposalReviewDue NotificationType = "proposal.review_due"
	ProposalDeadline  NotificationType = "proposal.deadline"
	// ProposalOpenToYou reaches one person who may vote on a proposal that
	// was already open before they could: they joined after it was raised,
	// or their voting tenure began while it ran (docs/adr/098, where
	// eligibility can start with no membership event at all). An obligation
	// arrives with membership, and ProposalNew above only ever reached
	// whoever was in the room at the instant the question was asked — seven
	// of a simulated co-op's eight members were never told their rules vote
	// existed. Specific-user rather than all-members, because the people who
	// already heard must not hear again.
	ProposalOpenToYou NotificationType = "proposal.open_to_you"
	// HelpVolunteerAsked tells the coordinators who cover an area that
	// somebody asked to volunteer there
	// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
	// decision 4). It names the kind and the area and never the person's
	// answers, which are read on the page. One per ask per coordinator,
	// however many of their areas the ask names.
	HelpVolunteerAsked NotificationType = "help.volunteer_asked"
	// HelpVolunteerAnswered tells the person how their own ask was answered,
	// for which kind and area, and that they are now a member where the yes
	// made them one.
	HelpVolunteerAnswered NotificationType = "help.volunteer_answered"
	// The help requests of one kind of help
	// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
	// decisions 9, 10 and 13). None of them carries an address, a contact,
	// the request's description or the name of the person it is for: each is
	// a fixed sentence naming the kind, the area and the patch, read on the
	// page where the gate decides what the reader may see.
	//
	// HelpRequestReceived tells the coordinators who cover a request's kind
	// and area, or the patch's admins where nobody does, that it is waiting.
	HelpRequestReceived NotificationType = "help.request_received"
	// HelpRequestAssigned tells a volunteer a coordinator put them on a
	// request. They signed up for the kind, so it is an obligation they took
	// on (docs/adr/093).
	HelpRequestAssigned NotificationType = "help.request_assigned"
	// HelpRequestUnassigned tells a volunteer they are no longer needed on a
	// request: taken off it, or the request was declined or withdrawn.
	HelpRequestUnassigned NotificationType = "help.request_unassigned"
	// HelpRequestAnswered tells the person a request is for, where they have
	// an account, what happened to it: opened, declined with the patch's
	// message, accepted by a volunteer, or marked given and waiting for them
	// to confirm.
	HelpRequestAnswered NotificationType = "help.request_answered"
	// HelpRequestHelperDeclined tells the coordinators who cover a request
	// that a volunteer on it turned it down or can no longer come.
	HelpRequestHelperDeclined NotificationType = "help.request_helper_declined"
	// HelpRequestGiven tells the coordinators who cover a request for
	// somebody with no account that the help was marked given, so one of them
	// can confirm it on that person's behalf.
	HelpRequestGiven NotificationType = "help.request_given"
	// HelpRequestNotDone tells the coordinators of a request, and the
	// volunteers who had said they gave it, that the person it was for (or a
	// coordinator, for somebody with no account) said it was not done, so it
	// is open again.
	HelpRequestNotDone NotificationType = "help.request_not_done"
	// ProposalTurnout is the mid-window notice, sent once, only to someone
	// who still owes a ballot and only while the vote is short of quorum —
	// which is to say, only while turning up would change the outcome. The
	// 24-hour notice below is the day before it is any use; this one names
	// the turnout against what quorum needs, at a point where the patch can
	// still act on it. Its own type so it can be muted on its own, and its
	// own dedupe key, because the deadline notice has one already.
	ProposalTurnout NotificationType = "proposal.turnout"

	GovernanceDocUpdated   NotificationType = "governance.doc_updated"
	GovernanceRulesChanged NotificationType = "governance.rules_changed"
	// GovernanceRulesChangedMidVote is the same edit landing while votes are
	// open. Those votes keep the terms they opened with (docs/adr/047), so the
	// new rules do not reach them — which is time-sensitive in a way a routine
	// rules edit is not, since those votes close. Separate from
	// GovernanceRulesChanged so it can be muted separately and mailed
	// separately: preferences key on the type, and email defaults on for high
	// priority only. The two never both fire for one edit.
	GovernanceRulesChangedMidVote NotificationType = "governance.rules_changed_midvote"
	// LiningUpdated fires when a stale lining auto-updates to the current
	// shipped text (docs/adr/037). Notified, never asked.
	LiningUpdated NotificationType = "governance.lining_updated"
	// GovernanceFollowerChartersClosed fires once, at the startup that closes
	// a patch's follower access to its members-only charters (docs/adr/116).
	// Its own type rather than GovernanceRulesChanged because nobody in the
	// patch made this edit: Patchwork did, to a default that leaked, and the
	// notice has to say so or it reads as an admin's change that no admin
	// remembers making.
	//
	// Every member, not admins only. "They are who can put it back" is true
	// until a patch has none, and docs/adr/102 designs for exactly that:
	// inactivity may empty a council, and an elected patch elects its way
	// back with no sitting admin needed. On the reference run the rollout
	// closed two patches and delivered one notice, because the second was a
	// four-member collective with an empty council — so Patchwork edited its
	// governance rules, wrote a commit into its repo, and told nobody who
	// could read it. LiningUpdated, which the delivery below is modelled on,
	// has been AudienceAllMembers all along for the same reason: a change to
	// the rules is the members' business, and on an admin-less patch they are
	// the only people who can start putting it back.
	GovernanceFollowerChartersClosed NotificationType = "governance.follower_charters_closed"
	// GovernanceInactivityWarning reminds an admin their admin role is at risk
	// before it ends, which is the whole point of the reminder: the shipped
	// succession plan gives them the gap between day 30 and day 60 to answer.
	GovernanceInactivityWarning NotificationType = "governance.inactivity_warning"
	// GovernanceSeatUnavailable reaches an elected patch's admins when a
	// ratified nomination could not be seated — the members approved
	// somebody and every seat was held by the time the vote closed
	// (docs/adr/100). Its own type because it is the one outcome where an
	// approved proposal changes nothing, and because adding a chair is the
	// admins' act: no other governance type reaches them alone.
	GovernanceSeatUnavailable NotificationType = "governance.seat_unavailable"
	// GovernanceCouncilEmpty reaches a patch's members when inactivity has
	// vacated every admin seat (docs/adr/051). It says the patch has nobody
	// running it and what fills it next, which differs by leadership model —
	// a contest that is now due, a nomination nobody is left to raise, or an
	// instance admin who has been told.
	//
	// It follows an obligation rather than reporting the world
	// (docs/adr/093): who decides in a member's name is a term of that
	// membership, and this is that term changing. The members are also the
	// only people who can act on it — they are the electorate, and they are
	// who a nomination names. High, because a member who does not hear it
	// finds out by discovering that nothing works.
	GovernanceCouncilEmpty NotificationType = "governance.council_empty"
	// GovernanceSuccessionNeeded reaches instance admins on a patch whose
	// succession policy asks them to step in, and on any patch inactivity
	// has emptied that cannot refill itself — a meritocratic one with nobody
	// left to raise a nomination, an elected one with no contest on its
	// calendar, or one whose longest-standing members are all gone too.
	GovernanceSuccessionNeeded NotificationType = "governance.succession_needed"

	MembershipJoined      NotificationType = "membership.joined"
	MembershipRequest     NotificationType = "membership.request"
	MembershipApproved    NotificationType = "membership.approved"
	MembershipRoleChanged NotificationType = "membership.role_changed"
	MembershipBanned      NotificationType = "membership.banned"
	MembershipReinstated  NotificationType = "membership.reinstated"
	// MembershipRemoved reaches a person whose membership ended without a
	// ban: they can come back through the patch's ordinary door
	// (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
	// Separate from MembershipBanned so the title never tells somebody they
	// were removed when every door is in fact closed to them, or the reverse.
	MembershipRemoved NotificationType = "membership.removed"
	// MembershipNameReset reaches a member whose per-patch name an admin
	// cleared (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md).
	MembershipNameReset NotificationType = "membership.name_reset"
	// MembershipTitleSet reaches a member a patch admin gave a title to
	// (GitHub issue 551). A title is a label and grants nothing.
	MembershipTitleSet NotificationType = "membership.title_set"
	// MembershipInvited reaches the one person an admin invited by username
	// (docs/adr/098). Consent stays with them: the row is 'invited' until
	// they accept or decline, and this is how they learn there is anything
	// to answer.
	MembershipInvited NotificationType = "membership.invited"
	// MembershipInterimOffer asks one person whether they will step in as an
	// interim admin of a patch inactivity has emptied
	// (docs/adr/2026-10-19-an-interim-admin-is-asked-first.md). Nothing
	// changes unless they accept, so this is a question, not a report.
	MembershipInterimOffer NotificationType = "membership.interim_offer"

	// There is deliberately no type for an event being created, updated,
	// cancelled or about to start (docs/adr/093). An event is a fact
	// about the world; a notification follows an obligation the person
	// took on. Events reach people through the patch's calendar feed,
	// the quilt and the map. The four types that used to live here were
	// deleted rather than defaulted off, because a setting invites the
	// argument back every release.

	// Event submissions (docs/adr/026): suggestions to an active patch go
	// to its admins; submissions to unclaimed patches go to site admins.
	EventSuggested          NotificationType = "event.suggested"
	EventSubmissionApproved NotificationType = "event.submission_approved"
	EventSubmissionRejected NotificationType = "event.submission_rejected"

	// Event links (docs/adr/032): the confirming side's admins get the
	// request; the linked patch's admins hear when it lands. Requests to
	// an unclaimed confirming side go to site admins, who hold those
	// calendars in trust.
	EventLinkRequested NotificationType = "event.link_request"
	EventLinkConfirmed NotificationType = "event.link_confirmed"
	// A repeating event's co-hosts
	// (docs/adr/2026-12-22-a-repeating-event-keeps-its-co-hosts.md): the
	// other side's admins hear once when a co-host leaves every date, and
	// a co-host's admins hear once when the owner changes the later dates.
	EventSeriesLinkChanged NotificationType = "event.series_link_changed"

	// A new listing matched a program this patch is credited with
	// (docs/adr/063). Not a link and not an event of theirs — an offer to
	// propose one. Crediting back-fills silently; only offers arriving
	// afterward announce, which is docs/adr/056's rule for crosswalk
	// entries applied to programs.
	ProgramOffer NotificationType = "program.offer"

	// Suggested tags (docs/adr/114). A patch admin proposes a word for the
	// vocabulary; the instance admin decides. The verdict goes to the admins
	// of every patch wearing the word, not to the coiner alone: what changes
	// is a chip on their patch, and one appearing or vanishing unexplained is
	// what these prevent.
	TagSuggestionApproved NotificationType = "tag.suggestion_approved"
	TagSuggestionRejected NotificationType = "tag.suggestion_rejected"

	AdminClaimRequest NotificationType = "admin.claim_request"
	// A claim proved itself (email, DNS, meta tag, did:web or an intro's
	// claim link) and was approved with no admin involved. The other half
	// of AdminClaimRequest: that one says a claim was opened and whether it
	// waits on a review, this one says it no longer waits on anything.
	AdminClaimVerified NotificationType = "admin.claim_verified"
	AdminSubmission    NotificationType = "admin.submission"
	AdminTagSuggestion NotificationType = "admin.tag_suggestion"

	// The verdict on a patch suggestion, to the suggester
	// (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar.md,
	// decision 8). AdminSubmission above is the other half of the same
	// event and goes the other way: it tells the instance admin a queue
	// has something in it. Until these existed a suggester heard nothing
	// either way, so the person who put a venue on the quilt had no signal
	// to come back and add its events.
	SubmissionApproved NotificationType = "submission.approved"
	SubmissionRejected NotificationType = "submission.declined"

	// The patch somebody added has been claimed by the people who run it
	// (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md,
	// decision 7). Sent once, from setup, whatever the adder's credit switch
	// says: it is private to them, and it is the news that the listing did
	// what it was for.
	SubmissionClaimed NotificationType = "submission.claimed"

	AdminEventSubmission  NotificationType = "admin.event_submission"
	AdminEventLinkRequest NotificationType = "admin.event_link_request"

	// A trust request
	// (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar.md,
	// decision 7: "a trust request is answered, never merely seen"). The ask
	// reaches the site admins who can answer it; the three below reach the one
	// person who asked, because an ask that is never answered back is the
	// silence the ADR was written about.
	//
	// Moot is its own outcome rather than a decline: nobody judged anybody.
	// Every patch the request named was claimed before an admin got to it, so
	// there is nothing left to grant, and telling a person they were declined
	// when they were not is the kind of small lie that costs a community
	// somebody.
	AdminTrustRequest    NotificationType = "admin.trust_request"
	TrustRequestApproved NotificationType = "trust_request.approved"
	TrustRequestDeclined NotificationType = "trust_request.declined"
	TrustRequestMoot     NotificationType = "trust_request.moot"

	// An active patch's own admins gave somebody the grant
	// (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md,
	// decision 5). To that person only. Taking it back sends nothing: their
	// form says "will be reviewed" again, which is the truth.
	PatchTrustGranted NotificationType = "trust.granted"

	// Claim lifecycle (docs/adr/039): a verified or approved claim opens a
	// 14-day, single-use window into patch setup — these are claimant-facing,
	// unlike AdminClaimRequest above.
	ClaimApproved      NotificationType = "claim.approved"
	ClaimSetupExpiring NotificationType = "claim.setup_expiring"

	// The bulletin (docs/adr/076): the one broadcast this system sends.
	QuiltBulletin NotificationType = "quilt.bulletin"

	// The noticeboard (docs/adr/081). A notice is born quiet: NoticePosted
	// fires only when its author checked "Tell members". A reply reaches
	// the notice's participants — its author and those who already replied
	// — and nobody else; there is no way to summon someone in. A report
	// reaches the patch's admins, who are the room's stewards.
	NoticePosted   NotificationType = "notice.posted"
	NoticeReply    NotificationType = "notice.reply"
	NoticeReported NotificationType = "notice.reported"

	// A proposal's comment was reported, and a report reached the instance's
	// stewards (docs/adr/2026-12-02-a-report-nobody-answers-goes-up-a-step.md).
	// CommentReported rings the patch's admins, who hold the delete tool for
	// comments; AdminReport rings the instance admins when a report has no
	// room to go to; AdminReportEscalated rings them when a comment report
	// has waited a day for the patch's admins. None names the reporter.
	CommentReported      NotificationType = "comment.reported"
	AdminReport          NotificationType = "admin.report"
	AdminReportEscalated NotificationType = "admin.report_escalated"

	// A mention (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md).
	// Two types because a type has one category and a mention belongs to the
	// surface it was written on: a patch that switched its noticeboard
	// category off sends no mentions from its noticeboard. Each reaches the
	// one person named, once per post.
	NoticeMention   NotificationType = "notice.mention"
	ProposalMention NotificationType = "proposal.mention"

	// Someone wrote to the people who run the quilt, through the Label's form
	// (docs/adr/2026-12-02-the-label-takes-a-message.md). Rings the instance
	// admins, and never carries the text, the sender or the address.
	AdminLabelMessage NotificationType = "admin.label_message"

	// The people who run the quilt answered a signed-in sender's message
	// when they marked it handled (docs/adr/2026-12-08-a-message-gets-one-answer.md).
	// One answer, never a thread: the sender writes again to say more.
	LabelReply NotificationType = "label.reply"

	// A newer release exists
	// (docs/adr/2026-12-09-a-release-is-news-for-admins-and-a-page-for-everyone-else.md).
	// Rings the instance admins once per release, and only on a quilt whose
	// admins turned update checks on. Normal priority for every release,
	// breaking included, so it is never emailed by default.
	AdminUpdateAvailable NotificationType = "admin.update_available"
)

// Priority determines default channel behavior.
type Priority int

const (
	PriorityLow    Priority = 0 // in-app on, email off
	PriorityNormal Priority = 1 // in-app on, email off
	PriorityHigh   Priority = 2 // in-app on, email on (if available)
)

// Audience determines how recipients are resolved.
type Audience int

const (
	AudienceAllMembers         Audience = iota // All active members + admins of the patch
	AudienceAdminsOnly                         // Only patch admins
	AudienceSpecificUser                       // A single user (e.g., proposal author)
	AudienceParticipants                       // Users who voted/commented on a proposal
	AudienceSiteAdmins                         // Instance-level admins
	AudienceSubscribers                        // Everyone who asked for the bulletin (docs/adr/076)
	AudienceNoticeParticipants                 // A notice's author and everyone who replied (docs/adr/081)
)

// TypeMeta holds static metadata for each notification type.
type TypeMeta struct {
	Category Category
	Label    string
	Audience Audience
	Priority Priority
}

// TypeRegistry is the single source of truth for all notification types.
var TypeRegistry = map[NotificationType]TypeMeta{
	ProposalNew:              {CategoryProposals, "New proposal in your patch", AudienceAllMembers, PriorityNormal},
	ProposalSenseCheck:       {CategoryProposals, "A sense check in your patch", AudienceAllMembers, PriorityNormal},
	ProposalSenseCheckClosed: {CategoryProposals, "A sense check you asked has closed", AudienceSpecificUser, PriorityNormal},
	ProposalVoting:           {CategoryProposals, "Voting has started", AudienceAllMembers, PriorityNormal},
	ProposalVoteReceived:     {CategoryProposals, "Vote received on your proposal", AudienceSpecificUser, PriorityLow},
	ProposalApproved:         {CategoryProposals, "Proposal approved", AudienceAllMembers, PriorityHigh},
	ProposalRejected:         {CategoryProposals, "Proposal rejected", AudienceAllMembers, PriorityHigh},
	ProposalApplied:          {CategoryProposals, "Amendment applied", AudienceAllMembers, PriorityHigh},
	ProposalComment:          {CategoryProposals, "Comment on a proposal you're in", AudienceParticipants, PriorityNormal},
	ProposalRevised:          {CategoryProposals, "A proposal you're in was revised", AudienceParticipants, PriorityNormal},
	ProposalOutcome:          {CategoryProposals, "What happens next on a proposal you're in", AudienceParticipants, PriorityNormal},
	ProposalReviewDue:        {CategoryProposals, "A note you wrote is due for review", AudienceSpecificUser, PriorityNormal},
	// Addressed, not broadcast. This went to every member including the ones
	// who had already voted and the person who wrote the proposal, and it is
	// the one proposal type email is on for by default — so the mailing this
	// system does about a vote was aimed at the people with nothing left to
	// do about it. Specific-user now: handler.SweepVoteNotices sends one per
	// person who is in the electorate and has not cast a ballot. Still High,
	// and it now reaches strictly fewer mailboxes than before.
	ProposalDeadline: {CategoryProposals, "Voting ends in 24 hours and you have not voted", AudienceSpecificUser, PriorityHigh},
	// Normal, not High, for both of the below, and deliberately: ProposalNew
	// is Normal, and these two carry the same news to people who could not
	// have received it. Mailing a latecomer what an incumbent only got a bell
	// for would be a stranger rule than the one it replaced, and the comment
	// on GovernanceRulesChanged says what mailing every member about every
	// stage of every vote does to a whole category.
	ProposalOpenToYou: {CategoryProposals, "An open vote you can take part in", AudienceSpecificUser, PriorityNormal},
	ProposalTurnout:   {CategoryProposals, "A vote you have not cast is short of quorum", AudienceSpecificUser, PriorityNormal},

	GovernanceDocUpdated: {CategoryGovernance, "Document updated", AudienceAllMembers, PriorityNormal},
	// Normal, not high: a patch tuning its own rules is significant but not
	// time-sensitive, and email defaults on for high priority. Mailing every
	// member on every config edit is how a whole category gets filtered, and
	// then the mid-vote notice below gets filtered with it.
	GovernanceRulesChanged:        {CategoryGovernance, "Rules changed", AudienceAllMembers, PriorityNormal},
	GovernanceRulesChangedMidVote: {CategoryGovernance, "Rules changed while votes are open", AudienceAllMembers, PriorityHigh},
	LiningUpdated:                 {CategoryGovernance, "The lining was updated", AudienceAllMembers, PriorityNormal},
	// High, unlike a routine rules edit: this one is time-sensitive in the way
	// the mid-vote notice is. It changes who can read the patch's private
	// charters, it happened without anybody asking, and an admin who disagrees
	// should hear rather than find out.
	GovernanceFollowerChartersClosed: {CategoryGovernance, "Followers can no longer read members-only charters", AudienceAllMembers, PriorityHigh},
	GovernanceInactivityWarning:      {CategoryGovernance, "A reminder about your admin role", AudienceSpecificUser, PriorityHigh},
	GovernanceSeatUnavailable:        {CategoryGovernance, "A ratified nomination had no seat", AudienceAdminsOnly, PriorityHigh},
	GovernanceCouncilEmpty:           {CategoryGovernance, "This patch has no admins", AudienceAllMembers, PriorityHigh},
	GovernanceSuccessionNeeded:       {CategoryAdmin, "A patch has no admins left", AudienceSiteAdmins, PriorityHigh},

	MembershipJoined:       {CategoryMembership, "New member joined", AudienceAdminsOnly, PriorityNormal},
	MembershipRequest:      {CategoryMembership, "Membership request pending", AudienceAdminsOnly, PriorityHigh},
	MembershipApproved:     {CategoryMembership, "Your membership was approved", AudienceSpecificUser, PriorityHigh},
	MembershipRoleChanged:  {CategoryMembership, "Your role was changed", AudienceSpecificUser, PriorityHigh},
	MembershipBanned:       {CategoryMembership, "You were banned", AudienceSpecificUser, PriorityHigh},
	MembershipRemoved:      {CategoryMembership, "You were removed", AudienceSpecificUser, PriorityHigh},
	MembershipNameReset:    {CategoryMembership, "Your name in a patch was reset", AudienceSpecificUser, PriorityNormal},
	MembershipTitleSet:     {CategoryMembership, "You were given a title", AudienceSpecificUser, PriorityNormal},
	MembershipReinstated:   {CategoryMembership, "You have been reinstated", AudienceSpecificUser, PriorityHigh},
	MembershipInvited:      {CategoryMembership, "You're invited to join a patch", AudienceSpecificUser, PriorityHigh},
	MembershipInterimOffer: {CategoryMembership, "You're asked to step in as an interim admin", AudienceSpecificUser, PriorityHigh},

	EventSuggested:          {CategoryEvents, "Event suggested to your patch", AudienceAdminsOnly, PriorityHigh},
	EventSubmissionApproved: {CategoryEvents, "Your event was approved", AudienceSpecificUser, PriorityHigh},
	EventSubmissionRejected: {CategoryEvents, "Your event was declined", AudienceSpecificUser, PriorityNormal},

	// AdminsOnly rather than SpecificUser: a suggested tag can be worn by
	// more than one patch, and the decision lands on each of them
	// (docs/adr/114).
	TagSuggestionApproved: {CategoryAdmin, "A tag you suggested was approved", AudienceAdminsOnly, PriorityNormal},
	TagSuggestionRejected: {CategoryAdmin, "A tag you suggested was declined", AudienceAdminsOnly, PriorityNormal},

	EventLinkRequested: {CategoryEvents, "Event link request for your patch", AudienceAdminsOnly, PriorityHigh},
	EventLinkConfirmed: {CategoryEvents, "Event link confirmed", AudienceAdminsOnly, PriorityNormal},
	EventSeriesLinkChanged: {CategoryEvents, "A repeating event you co-host changed", AudienceAdminsOnly, PriorityNormal},

	// Normal, not high: an offer is an invitation to act, and the event is
	// already on the quilt under its venue whether or not anyone acts.
	ProgramOffer: {CategoryEvents, "A listing matched one of your programs", AudienceAdminsOnly, PriorityNormal},

	// Normal, not high, for the first two: the checkbox must not become a
	// "send everyone an email" button. Whether the bell reaches a mailbox
	// belongs to the recipient's preference, not the author (docs/adr/081).
	NoticePosted:   {CategoryNoticeboard, "A notice for your patch", AudienceAllMembers, PriorityNormal},
	NoticeReply:    {CategoryNoticeboard, "Reply on a notice you're in", AudienceNoticeParticipants, PriorityNormal},
	NoticeReported: {CategoryNoticeboard, "A notice or reply was reported", AudienceAdminsOnly, PriorityHigh},

	// Normal, for the reason the two above are: whether a mention reaches a
	// mailbox is the recipient's to choose, not the author's.
	NoticeMention:   {CategoryNoticeboard, "Someone mentioned you in a notice or a reply", AudienceSpecificUser, PriorityNormal},
	ProposalMention: {CategoryProposals, "Someone mentioned you under a proposal", AudienceSpecificUser, PriorityNormal},

	// Proposals, not Noticeboard: the comment lives under a proposal, and the
	// room's admins answer it as the people who run that patch's deliberation.
	CommentReported: {CategoryProposals, "A comment under a proposal was reported", AudienceAdminsOnly, PriorityHigh},

	AdminReport:          {CategoryAdmin, "Something was reported", AudienceSiteAdmins, PriorityHigh},
	AdminReportEscalated: {CategoryAdmin, "A reported comment has waited a day", AudienceSiteAdmins, PriorityHigh},
	AdminLabelMessage:    {CategoryAdmin, "Someone wrote to the people who run this quilt", AudienceSiteAdmins, PriorityHigh},
	AdminUpdateAvailable: {CategoryAdmin, "A newer version of Patchwork is available", AudienceSiteAdmins, PriorityNormal},
	// High so it can reach a mailbox, like an approval: it answers something
	// the person did, and a reply left in a bell nobody opens is the silence
	// it exists to end.
	LabelReply: {CategoryAdmin, "A reply to your message", AudienceSpecificUser, PriorityHigh},

	AdminClaimRequest: {CategoryAdmin, "New patch claim request", AudienceSiteAdmins, PriorityHigh},
	// Normal: nothing to act on, so never emailed by default. It exists so a
	// patch going live is not the first an admin hears of its approval.
	AdminClaimVerified: {CategoryAdmin, "A claim verified itself", AudienceSiteAdmins, PriorityNormal},
	AdminSubmission:    {CategoryAdmin, "New patch submission", AudienceSiteAdmins, PriorityNormal},
	AdminTagSuggestion: {CategoryAdmin, "A tag was suggested", AudienceSiteAdmins, PriorityNormal},

	// Events rather than Admin: these answer something the person did, and
	// what the approval hands them is the patch's calendar. High priority
	// on the approval so it can reach a mailbox — a suggester who never
	// comes back is the failure this exists to fix.
	SubmissionApproved: {CategoryEvents, "Your patch suggestion was approved", AudienceSpecificUser, PriorityHigh},
	SubmissionRejected: {CategoryEvents, "Your patch suggestion was declined", AudienceSpecificUser, PriorityNormal},

	// The adder hears that the owner came
	// (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md).
	// Normal priority: good news, not a thing to act on.
	SubmissionClaimed:     {CategoryEvents, "A patch you added was claimed", AudienceSpecificUser, PriorityNormal},
	AdminEventSubmission:  {CategoryAdmin, "New event submission", AudienceSiteAdmins, PriorityNormal},
	AdminEventLinkRequest: {CategoryAdmin, "Event link request (unclaimed patch)", AudienceSiteAdmins, PriorityNormal},
	AdminTrustRequest:     {CategoryAdmin, "Someone asked to be a trusted contributor", AudienceSiteAdmins, PriorityNormal},

	// Events rather than Admin, because these are not a queue's state: they
	// are the answer to something one person did, which is what the Events
	// category holds since docs/adr/093 emptied it of announcements. Approval
	// is High for the same reason an approved event submission is — it hands
	// somebody standing they will act on, and finding out by accident is how
	// the standing goes unused.
	TrustRequestApproved: {CategoryEvents, "Your trust request was approved", AudienceSpecificUser, PriorityHigh},
	TrustRequestDeclined: {CategoryEvents, "Your trust request was declined", AudienceSpecificUser, PriorityNormal},
	TrustRequestMoot:     {CategoryEvents, "Your trust request no longer applies", AudienceSpecificUser, PriorityNormal},
	// High for the reason an approved request is: it hands somebody
	// standing they will act on.
	PatchTrustGranted: {CategoryEvents, "A patch let you post events without review", AudienceSpecificUser, PriorityHigh},

	ClaimApproved: {CategoryAdmin, "Your claim was approved", AudienceSpecificUser, PriorityHigh},

	// Normal: a queue's news, read on the page, not a thing to mail. The
	// handler names its recipients (the coordinators who cover the area, or
	// the patch's admins where nobody does) in Event.Recipients, so the
	// audience here only says it is addressed to people one by one.
	HelpVolunteerAsked: {CategoryHelp, "Somebody asked to volunteer in an area you cover", AudienceSpecificUser, PriorityNormal},
	// High, for the reason an approved event submission is: it answers
	// something the person asked, and a yes may have made them a member.
	HelpVolunteerAnswered: {CategoryHelp, "Your request to volunteer was answered", AudienceSpecificUser, PriorityHigh},

	// Help requests. The handler names every recipient in Event.Recipients
	// or TargetID, so the audience only says they are addressed one by one.
	// High where somebody is waiting on the reader, so it may be mailed:
	// a request nobody has read, a volunteer put on one or taken off it, the
	// person it is for hearing where it stands, and a volunteer dropping out
	// of one. Normal for the one that waits on nobody's hour: help marked
	// given, for a coordinator to confirm.
	HelpRequestReceived:       {CategoryHelp, "A request for help in an area you cover", AudienceSpecificUser, PriorityHigh},
	HelpRequestAssigned:       {CategoryHelp, "You were asked to lend a hand", AudienceSpecificUser, PriorityHigh},
	HelpRequestUnassigned:     {CategoryHelp, "You're no longer needed on a request", AudienceSpecificUser, PriorityHigh},
	HelpRequestAnswered:       {CategoryHelp, "News about your request for help", AudienceSpecificUser, PriorityHigh},
	HelpRequestHelperDeclined: {CategoryHelp, "A volunteer can't help with a request", AudienceSpecificUser, PriorityHigh},
	HelpRequestGiven:          {CategoryHelp, "Help was given and needs confirming", AudienceSpecificUser, PriorityNormal},
	HelpRequestNotDone:        {CategoryHelp, "Help marked done was not done", AudienceSpecificUser, PriorityHigh},

	// Priority is not what gates this one — DefaultEnabled refuses it on
	// every channel until a person turns it on, so the priority here only
	// says what it is once they have: a monthly note, not an interruption.
	QuiltBulletin:      {CategoryQuilt, "New patches this month", AudienceSubscribers, PriorityLow},
	ClaimSetupExpiring: {CategoryAdmin, "Your claim's setup window is closing", AudienceSpecificUser, PriorityHigh},
}

// selfNotifyingTypes reach their own actor. Notifications normally skip the
// person who caused them — nobody needs telling what they just did — but a
// review-queue notification reports the state of a queue, which is true no
// matter who filled it. It also meant a lone site admin's queues notified
// nobody at all: they are the only recipient and, when they submit, the only
// actor. Patch-level queues need no equivalent, since anyone who could be a
// recipient there posts directly instead of submitting.
var selfNotifyingTypes = map[NotificationType]bool{
	AdminClaimRequest:     true,
	AdminSubmission:       true,
	AdminEventSubmission:  true,
	AdminEventLinkRequest: true,
	AdminTrustRequest:     true,
	// A steward who reports something is still a steward: the queue they
	// just added to is theirs to answer, and a lone admin would otherwise
	// hear nothing.
	AdminReport: true,
	// Same for a message to the quilt: an admin who writes through the form
	// to test it, or the only admin there is, still hears the bell.
	AdminLabelMessage: true,
}

// NotifiesSelf reports whether a type is delivered to its own actor.
func NotifiesSelf(t NotificationType) bool {
	return selfNotifyingTypes[t]
}

// DefaultEnabled returns whether a channel should be on by default for a given type.
func DefaultEnabled(t NotificationType, channel string) bool {
	meta, ok := TypeRegistry[t]
	if !ok {
		return false
	}
	// The bulletin ships off, on every channel (docs/adr/076). Opt-in is the
	// whole of what keeps the front door's promise true: the person decided
	// this should reach them, and the app deciding is exactly what "no
	// algorithm runs it" rules out. In-app defaults on for everything else
	// below, which is why this cannot be expressed as a priority.
	if t == QuiltBulletin {
		return false
	}
	switch channel {
	case "in_app":
		return true // Always default on for in-app.
	case "email":
		return meta.Priority == PriorityHigh
	default:
		return false
	}
}

// TypesForCategory returns all notification types belonging to a category, in order.
func TypesForCategory(cat Category) []NotificationType {
	var types []NotificationType
	// Maintain a stable order by iterating a known list.
	allTypes := []NotificationType{
		ProposalNew, ProposalSenseCheck, ProposalSenseCheckClosed, ProposalVoting, ProposalOpenToYou, ProposalVoteReceived, ProposalApproved,
		ProposalRejected, ProposalApplied, ProposalComment, ProposalMention, ProposalRevised, ProposalOutcome, ProposalReviewDue, ProposalTurnout, ProposalDeadline,
		GovernanceDocUpdated, GovernanceRulesChanged, GovernanceRulesChangedMidVote, LiningUpdated,
		GovernanceFollowerChartersClosed,
		GovernanceInactivityWarning, GovernanceSeatUnavailable, GovernanceCouncilEmpty,
		MembershipJoined, MembershipRequest, MembershipApproved, MembershipRoleChanged, MembershipBanned, MembershipReinstated,
		MembershipRemoved, MembershipNameReset, MembershipTitleSet, MembershipInvited, MembershipInterimOffer,
		EventSuggested, EventSubmissionApproved, EventSubmissionRejected,
		SubmissionApproved, SubmissionRejected, SubmissionClaimed,
		EventLinkRequested, EventLinkConfirmed, EventSeriesLinkChanged, ProgramOffer,
		AdminClaimRequest, AdminClaimVerified, AdminSubmission, AdminEventSubmission, AdminEventLinkRequest,
		AdminTagSuggestion, TagSuggestionApproved, TagSuggestionRejected,
		AdminTrustRequest, TrustRequestApproved, TrustRequestDeclined, TrustRequestMoot, PatchTrustGranted,
		GovernanceSuccessionNeeded,
		ClaimApproved, ClaimSetupExpiring,
		QuiltBulletin,
		NoticePosted, NoticeReply, NoticeMention, NoticeReported,
		CommentReported, AdminReport, AdminReportEscalated, AdminLabelMessage, LabelReply,
		AdminUpdateAvailable,
		HelpVolunteerAsked, HelpVolunteerAnswered,
		HelpRequestReceived, HelpRequestAssigned, HelpRequestUnassigned, HelpRequestAnswered,
		HelpRequestHelperDeclined, HelpRequestGiven, HelpRequestNotDone,
	}
	for _, t := range allTypes {
		if TypeRegistry[t].Category == cat {
			types = append(types, t)
		}
	}
	return types
}
