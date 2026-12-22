// Package weblink builds the in-app paths that notifications, notification
// emails, and public feeds point people at.
//
// The SPA's route table (web/src/lib/appRoutes.js) is the only authority on what
// these look like, and nothing in Go can see it. Ten call sites each
// concatenated their own version of an event's path, all ten agreed, and all
// ten were wrong: `/patches/{slug}/events/{id}` was never a registered
// route, so every event notification, every reminder email, and every ICS
// and RSS item landed on the home quilt instead of the event (issue #56).
// A doc's path drifted the same way, into the proposal detail route.
//
// So: one function per surface, the route it targets named beside it. When a
// route moves, this file moves with it, and weblink_test.go is the list to
// check against App.svelte.
package weblink

// Patch is a patch's public profile — SPA route /patches/:slug.
func Patch(slug string) string {
	return "/patches/" + slug
}

// User is a person's public profile — SPA route /users/:username. Build it
// only from a live username: a tombstone's is blank (docs/adr/086), and a
// link to "/users/" would land on nothing.
func User(username string) string {
	return "/users/" + username
}

// Events is the quilt's events list, SPA route /events.
func Events() string {
	return "/events"
}

// PatchEvents is a patch's workspace events tab — /patches/:slug/events.
func PatchEvents(slug string) string {
	return Patch(slug) + "/events"
}

// PatchMembers is a patch's workspace members tab — /patches/:slug/members.
func PatchMembers(slug string) string {
	return Patch(slug) + "/members"
}

// PatchJoinRequests is where a patch's pending join requests are answered:
// Settings → Roles and requests, /patches/:slug/settings/members.
//
// It used to be the members tab with ?status=pending, which that page never
// read, so the bell's "Membership request" line opened the ordinary roster
// and an admin sent to answer two requests found a page with only their own
// name on it (F-043). The Dashboard already linked here.
func PatchJoinRequests(slug string) string {
	return Patch(slug) + "/settings/members"
}

// PatchSetup is the post-claim setup flow — /patches/:slug/setup.
func PatchSetup(slug string) string {
	return Patch(slug) + "/setup"
}

// PatchSources is a patch's event-source settings — /patches/:slug/settings/sources.
// Where the aggregator's effects on a patch gather: the crosswalk entries
// pointing at it, its held duplicates, and the offers its programs make
// (docs/adr/063).
func PatchSources(slug string) string {
	return Patch(slug) + "/settings/sources"
}

// Event is an event's detail page — SPA route /events/:id.
//
// Events are addressed globally, not under the patch that owns them: one
// event can be linked to several patches (docs/adr/032), so there is no one
// patch to scope the URL to.
func Event(id string) string {
	return "/events/" + id
}

// PatchGovernance is a patch's governance hub, where its rules are stated —
// /patches/:slug/governance. Registered after the /governance/:id route in
// App.svelte, so it is the bare path and nothing more: appending an id here
// lands on a proposal, not on the hub.
func PatchGovernance(slug string) string {
	return Patch(slug) + "/governance"
}

// PatchGovernanceRules is where a patch's rules are read, not changed —
// /patches/:slug/governance/rules.
//
// Anything telling somebody to go and look at a setting points here. The
// hub summarises the rules in prose and does not list them, and the only
// other page carrying the full set is the change form, which is not a
// thing to send a reader to (F-117).
func PatchGovernanceRules(slug string) string {
	return PatchGovernance(slug) + "/rules"
}

// Proposal is a proposal's detail page — /patches/:slug/governance/:id.
func Proposal(slug, proposalID string) string {
	return Patch(slug) + "/governance/" + proposalID
}

// GovernanceDoc is a charter's detail page —
// /patches/:slug/governance/docs/:id. The `docs/` segment is what separates
// it from Proposal above; both take a bare UUID, so dropping it silently
// renders a charter's id as a proposal that does not exist.
func GovernanceDoc(slug, docID string) string {
	return Patch(slug) + "/governance/docs/" + docID
}

// PatchNoticeboard is a patch's members-only noticeboard —
// /patches/:slug/noticeboard (docs/adr/081).
func PatchNoticeboard(slug string) string {
	return Patch(slug) + "/noticeboard"
}

// Notice is a notice's detail page — /patches/:slug/noticeboard/:id.
func Notice(slug, noticeID string) string {
	return PatchNoticeboard(slug) + "/" + noticeID
}

// PatchNoticeboardReports is the patch admins' report queue for their
// noticeboard — /patches/:slug/settings/noticeboard (docs/adr/081).
func PatchNoticeboardReports(slug string) string {
	return Patch(slug) + "/settings/noticeboard"
}

// LendAHand is a patch's help-request workspace page, where volunteers and
// coordinators work — /patches/:slug/lend-a-hand
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).
func LendAHand(slug string) string {
	return Patch(slug) + "/lend-a-hand"
}

// LendAHandSection is one section of that page —
// /patches/:slug/lend-a-hand/:section. "volunteers" is where a coordinator
// answers asks to volunteer.
func LendAHandSection(slug, section string) string {
	return LendAHand(slug) + "/" + section
}

// AdminReports is the instance admins' report queue —
// /admin/review/reports. The flat /admin/reports still redirects there, but
// a link we mint should name the route itself.
func AdminReports() string {
	return "/admin/review/reports"
}

// AdminOverview is the admin panel's Overview, /admin. Where the bell for a
// newer release points, because that page states what is running and what
// is available.
func AdminOverview() string {
	return "/admin"
}

// Feedback is the quilt's feedback form — SPA route /feedback
// (docs/adr/2026-12-09-feedback-belongs-to-the-quilt.md). Where a reply to
// a message sent through it points, so the next thing to do is write again
// (docs/adr/2026-12-08-a-message-gets-one-answer.md).
func Feedback() string {
	return "/feedback"
}

// AdminReportMessages is the messages tab of the instance admins' queue —
// /admin/review/reports?tab=messages. Where the bell for a message sent
// through the Label's form points (docs/adr/2026-12-02-the-label-takes-a-message.md).
func AdminReportMessages() string {
	return AdminReports() + "?tab=messages"
}

// SubmitPatch is the suggest-a-patch form — /submit. Where a declined
// suggestion points: the answer to "it was declined" is the form, not the
// archived row, which its author can no longer see.
func SubmitPatch() string {
	return "/submit"
}

// RemotePatch is the read-only card for a patch on another quilt —
// /quilts/:host/patches/:slug (docs/adr/024).
func RemotePatch(host, slug string) string {
	return "/quilts/" + host + Patch(slug)
}

// SignInLink is the page a sign-in email's link opens: /login/link/:token.
// Opening it spends nothing; the page decides, by POST, whether this browser
// is the one that asked
// (docs/adr/2026-09-28-a-link-knows-where-it-was-asked-for.md).
func SignInLink(token string) string {
	return "/login/link/" + token
}

// PatchInvite is the page a patch's invite link or emailed invitation opens:
// /join/:token. Opening it spends nothing and admits nobody; the person
// signs in and presses Join there
// (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md).
func PatchInvite(token string) string {
	return "/join/" + token
}

// Absolute turns an in-app path into a full URL on this instance, for the
// surfaces that leave the app: notification emails and public feeds.
func Absolute(domain, path string) string {
	return "https://" + domain + path
}
