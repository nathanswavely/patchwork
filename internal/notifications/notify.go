package notifications

import (
	"log"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// Event describes something that happened and should generate notifications.
type Event struct {
	Type     NotificationType
	NodeID   string // Patch context (empty for site-level admin notifications)
	NodeSlug string // For building links
	NodeName string // For display / email subject
	ActorID  string // Who triggered the event (excluded from recipients, unless NotifiesSelf)
	TargetID string // Specific user for AudienceSpecificUser
	EntityID string // Proposal/event/doc ID for building links
	Title    string // Notification title
	Body     string // Notification body text
	Link     string // In-app link path
	// MembershipID ties the notification to the membership it asks about,
	// so answering that membership can take the line down (F-045). Set on
	// membership.request only; see ClearMembershipRequest.
	MembershipID string
	// Recipients, when set, is an audience resolved earlier and replaces the
	// audience query. For the one act that removes the rows the query reads:
	// revising a sense check clears its answers, and the people who gave them
	// are still the ones to tell.
	Recipients []string
}

// Audience resolves who an event's type would reach right now, without
// sending anything. The caller may pass the result back as Event.Recipients.
func (n *Notifier) Audience(event Event) []string {
	meta, ok := TypeRegistry[event.Type]
	if !ok {
		return nil
	}
	return n.resolveRecipients(event, meta.Audience)
}

// Notifier is the main entry point for sending notifications.
type Notifier struct {
	DB       *database.DB
	Channels []Channel
}

// NewNotifier creates a Notifier with the in-app channel always present.
// Additional channels (email, etc.) can be appended to Channels.
func NewNotifier(db *database.DB) *Notifier {
	return &Notifier{
		DB:       db,
		Channels: []Channel{&InAppChannel{}},
	}
}

// AvailableChannels returns the names of all configured channels.
func (n *Notifier) AvailableChannels() []string {
	var names []string
	for _, ch := range n.Channels {
		if ch.Available() {
			names = append(names, ch.Name())
		}
	}
	return names
}

// Notify resolves recipients, checks preferences, and delivers via all channels.
func (n *Notifier) Notify(event Event) {
	n.deliver(event, nil)
}

// NotifyWithMentions delivers a post's mentions and then the ordinary
// notification for the same post, so that nobody hears twice about one post
// (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md,
// decision 14). Whoever a mention actually reached, on any channel, is left
// out of the thread notification; whoever it did not reach (a preference, a
// block, a quieted patch) is treated by the thread notification exactly as
// before. thread may be nil: a notice posted without "tell members" has no
// ordinary notification.
//
// Synchronous, like Notify. Callers that must not block run it in a
// goroutine.
func (n *Notifier) NotifyWithMentions(mentions []Event, thread *Event) {
	reached := map[string]bool{}
	for _, m := range mentions {
		for uid := range n.deliver(m, nil) {
			reached[uid] = true
		}
	}
	if thread != nil {
		n.deliver(*thread, reached)
	}
}

// deliver is Notify, with two additions: recipients in skip are left out, and
// the set of people at least one channel was sent for is returned.
func (n *Notifier) deliver(event Event, skip map[string]bool) map[string]bool {
	reached := map[string]bool{}
	meta, ok := TypeRegistry[event.Type]
	if !ok {
		log.Printf("notifications: unknown type %q", event.Type)
		return reached
	}

	// 1. Check patch-level category config.
	if event.NodeID != "" && !IsCategoryEnabled(n.DB, event.NodeID, meta.Category) {
		return reached
	}

	// 2. Resolve recipients.
	recipients := n.resolveRecipients(event, meta.Audience)

	// 3. Filter out actor, unless this type reaches them too.
	self := NotifiesSelf(event.Type)
	filtered := make([]string, 0, len(recipients))
	for _, uid := range recipients {
		if !self && uid == event.ActorID {
			continue
		}
		if skip[uid] {
			continue
		}
		if n.hasBlocked(uid, event) {
			continue
		}
		if n.quietedByPatchLevel(uid, event, meta) {
			continue
		}
		filtered = append(filtered, uid)
	}

	// 4. For each recipient × channel, check preferences and deliver.
	for _, uid := range filtered {
		for _, ch := range n.Channels {
			if !ch.Available() {
				continue
			}
			if IsChannelEnabled(n.DB, uid, event.Type, ch.Name()) {
				ch.Send(n.DB, uid, event)
				reached[uid] = true
			}
		}
	}
	return reached
}

// NotifyCoalesced delivers a batch of same-type events with at most one
// notification per recipient. Recipients are resolved per event — each
// patch's category config still gates its own event, and each event's actor
// is excluded from that event only (unless NotifiesSelf) — then a user
// reached by several events gets a single notification, built by merge from
// exactly the events that reached them. Delivery is synchronous; callers that
// must not block wrap the call in a goroutine.
func (n *Notifier) NotifyCoalesced(events []Event, merge func(userEvents []Event) Event) {
	if len(events) == 0 {
		return
	}
	meta, ok := TypeRegistry[events[0].Type]
	if !ok {
		log.Printf("notifications: unknown type %q", events[0].Type)
		return
	}

	self := NotifiesSelf(events[0].Type)
	perUser := map[string][]Event{}
	var order []string
	for _, event := range events {
		if event.NodeID != "" && !IsCategoryEnabled(n.DB, event.NodeID, meta.Category) {
			continue
		}
		for _, uid := range n.resolveRecipients(event, meta.Audience) {
			if uid == event.ActorID && !self {
				continue
			}
			if n.hasBlocked(uid, event) {
				continue
			}
			if n.quietedByPatchLevel(uid, event, meta) {
				continue
			}
			if len(perUser[uid]) == 0 {
				order = append(order, uid)
			}
			perUser[uid] = append(perUser[uid], event)
		}
	}

	for _, uid := range order {
		event := merge(perUser[uid])
		for _, ch := range n.Channels {
			if !ch.Available() {
				continue
			}
			if IsChannelEnabled(n.DB, uid, event.Type, ch.Name()) {
				ch.Send(n.DB, uid, event)
			}
		}
	}
}

// blockSilenced is the list of notification types a block silences
// (docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md, decision 4):
// a person's words, and an invitation to a room, do not ring the bell of
// someone who has blocked them. Adding a type here is a decision, never a
// default. Everything else is delivered: a vote owed is an obligation the
// member took on (docs/adr/093), and a notice about someone's own standing
// is not the acting admin's speech.
//
// ProposalRevised is delivered too, though its body is the author's change
// note. It tells a voter that the text their ballot stands on has moved, and
// a block must not leave somebody counted for words they never saw. It is in
// the company of ProposalNew, whose title is the author's as well.
//
// HelpVolunteerAsked is silenced. It carries no words of the person who
// asked, but asking is the asker's act and they choose when to make it, so
// without this a person somebody blocked could ring them by asking, taking
// an area off and naming it again. A block empties nothing: the ask still
// waits in the volunteers list, where the coordinator who blocked the asker
// reads it when they choose, and the patch's other coordinators are rung as
// before.
//
// None of the help request types is silenced, and that is a decision. A
// request for help rings its coordinators with no words of the person who
// asked, a member may make only a few an hour, and a request must never go
// quiet (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// decision 13): a coordinator who blocked somebody still has to hear that
// they need a hand. The rest are fixed sentences about the reader's own
// request or the help they took on.
//
// HelpVolunteerAnswered is absent. It is a fixed sentence about the
// person's own ask and standing, the kind of notice the paragraph above
// keeps.
//
// ProposalOutcome and ProposalReviewDue are absent because they carry no
// author's words (a fixed sentence, and a title), so there is nothing for a
// block to silence.
var blockSilenced = map[NotificationType]bool{
	ProposalComment:   true,
	NoticeReply:       true,
	NoticePosted:      true,
	MembershipInvited: true,
	// A mention is the blocked person's words aimed at the blocker
	// (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md,
	// decision 11).
	NoticeMention:   true,
	ProposalMention: true,
	// An ask to volunteer, which the asker can repeat (above).
	HelpVolunteerAsked: true,
}

// hasBlocked reports whether the recipient has blocked the event's actor and
// the event is one a block silences. It sits beside the check that drops the
// actor and runs before any channel, so it holds for in-app and email alike.
func (n *Notifier) hasBlocked(recipientID string, event Event) bool {
	if !blockSilenced[event.Type] || event.ActorID == "" {
		return false
	}
	var one int
	err := n.DB.QueryRow(
		`SELECT 1 FROM blocked_people WHERE blocker_id = ? AND blocked_id = ?`,
		recipientID, event.ActorID,
	).Scan(&one)
	return err == nil
}

// allowsSuspended reports whether a notification type may be delivered to a
// suspended account. Only LabelReply qualifies, so stewards can answer a
// suspended person's appeal.
func allowsSuspended(t NotificationType) bool {
	return t == LabelReply
}

// resolveRecipients returns user IDs based on audience type.
func (n *Notifier) resolveRecipients(event Event, audience Audience) []string {
	if len(event.Recipients) > 0 {
		// A named list (mentions) meets the same live-account rule as
		// every audience below.
		live := make([]string, 0, len(event.Recipients))
		for _, id := range event.Recipients {
			q := `SELECT id FROM users WHERE id = ? AND deleted_at IS NULL AND suspended_at IS NULL`
			if allowsSuspended(event.Type) {
				q = `SELECT id FROM users WHERE id = ? AND deleted_at IS NULL`
			}
			live = append(live, n.queryUserIDs(q, id)...)
		}
		return live
	}
	switch audience {
	case AudienceSpecificUser:
		if event.TargetID == "" {
			return nil
		}
		if allowsSuspended(event.Type) {
			return n.queryUserIDs(
				`SELECT id FROM users WHERE id = ? AND deleted_at IS NULL`,
				event.TargetID,
			)
		}
		return n.queryUserIDs(
			`SELECT id FROM users WHERE id = ? AND deleted_at IS NULL AND suspended_at IS NULL`,
			event.TargetID,
		)

	case AudienceAdminsOnly:
		return n.queryUserIDs(
			`SELECT m.user_id FROM memberships m
			 JOIN users u ON u.id = m.user_id AND u.deleted_at IS NULL AND u.suspended_at IS NULL
			 WHERE m.node_id = ? AND m.status = 'active' AND m.role = 'admin'`,
			event.NodeID,
		)

	case AudienceAllMembers:
		return n.queryUserIDs(
			`SELECT m.user_id FROM memberships m
			 JOIN users u ON u.id = m.user_id AND u.deleted_at IS NULL AND u.suspended_at IS NULL
			 WHERE m.node_id = ? AND m.status = 'active' AND m.role IN ('admin', 'member')`,
			event.NodeID,
		)

	case AudienceParticipants:
		if event.EntityID == "" {
			return nil
		}
		// Voters + commenters + proposal author.
		//
		// An election's ballots live in their own table (docs/adr/051), so a
		// member who voted in a contest was not a participant in it and heard
		// nothing about the discussion under it. And the author is skipped
		// where it is the sentinel system user: a contest the calendar opened
		// is signed by nobody (docs/adr/109), and a notification row for
		// `_system` is one nobody will ever read.
		//
		// Having taken part is not the same as still being able to read it.
		// The audience is cut down to the proposal's own read gate
		// (canReadProposal), stated here in SQL: the room, which is the
		// patch's active admins and members; on a removal, the person it names
		// (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md);
		// and on anything else, everyone who took part where the patch keeps a
		// public governance record on a non-private patch. Without it a member
		// who voted and then left a patch with a closed record, or was put out
		// by the vote's own interim ban, kept receiving the comments and
		// revisions of a page that answers them 404.
		//
		// Somebody who answered a sense check took part in it though `votes`
		// says nothing
		// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
		//
		// A deleted account keeps its votes (docs/adr/086) and reads nothing;
		// a suspended account cannot read the room either.
		return n.queryUserIDs(
			`SELECT DISTINCT part.user_id FROM (
				SELECT user_id FROM votes WHERE proposal_id = ?
				UNION
				SELECT voter_id AS user_id FROM election_ballots WHERE proposal_id = ?
				UNION
				SELECT user_id FROM sense_answers WHERE proposal_id = ?
				UNION
				SELECT author_id AS user_id FROM proposal_comments WHERE proposal_id = ?
				UNION
				SELECT author_id AS user_id FROM proposals WHERE id = ?
			) part
			JOIN users u ON u.id = part.user_id AND u.deleted_at IS NULL AND u.suspended_at IS NULL
			WHERE part.user_id != ?
			AND (
				part.user_id IN (
					SELECT m.user_id FROM memberships m JOIN proposals p ON p.node_id = m.node_id
					WHERE p.id = ? AND m.status = 'active' AND m.role IN ('admin', 'member'))
				OR EXISTS (
					SELECT 1 FROM proposals p WHERE p.id = ?
					AND COALESCE(p.removal, '') != '' AND p.target_user_id = part.user_id)
				OR EXISTS (
					SELECT 1 FROM proposals p JOIN nodes nd ON nd.id = p.node_id
					WHERE p.id = ? AND COALESCE(p.removal, '') = ''
					AND nd.public_governance_record = 'everyone')
			)`,
			event.EntityID, event.EntityID, event.EntityID, event.EntityID, event.EntityID, model.SystemUserID,
			event.EntityID, event.EntityID, event.EntityID,
		)

	case AudienceNoticeParticipants:
		if event.EntityID == "" {
			return nil
		}
		// The notice's author and everyone who replied (docs/adr/081): nobody
		// is told about a conversation they have not joined, and only current
		// active members/admins whose accounts are live still belong to the room.
		return n.queryUserIDs(
			`SELECT DISTINCT p.user_id FROM (
				SELECT author_id AS user_id FROM notices WHERE id = ?
				UNION
				SELECT author_id AS user_id FROM notice_replies WHERE notice_id = ?
			) p
			JOIN memberships m ON m.user_id = p.user_id
			  AND m.node_id = (SELECT node_id FROM notices WHERE id = ?)
			  AND m.status = 'active' AND m.role IN ('admin', 'member')
			JOIN users u ON u.id = p.user_id
			  AND u.deleted_at IS NULL AND u.suspended_at IS NULL`,
			event.EntityID, event.EntityID, event.EntityID,
		)

	case AudienceSiteAdmins:
		return n.queryUserIDs(
			`SELECT id FROM users WHERE role = 'admin' AND deleted_at IS NULL AND suspended_at IS NULL`,
		)

	case AudienceSubscribers:
		// The one audience that is not a relationship (docs/adr/076):
		// whoever asked for the bulletin. It defaults off on every channel,
		// so a stored preference saying yes is the entire membership of this
		// audience — there is deliberately no "and everyone who has not
		// opted out". Any enabled channel puts a person in; which channels
		// actually deliver is settled per-channel further down.
		return n.queryUserIDs(
			`SELECT DISTINCT p.user_id FROM notification_preferences p
			 JOIN users u ON u.id = p.user_id AND u.deleted_at IS NULL AND u.suspended_at IS NULL
			 WHERE p.notification_type = ? AND p.enabled = 1`,
			string(QuiltBulletin),
		)

	default:
		return nil
	}
}

func (n *Notifier) queryUserIDs(query string, args ...interface{}) []string {
	rows, err := n.DB.Query(query, args...)
	if err != nil {
		log.Printf("notifications: query recipients: %v", err)
		return nil
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	return ids
}
