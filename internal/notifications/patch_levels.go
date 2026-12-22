package notifications

import (
	"database/sql"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// A person's own notification setting for one patch (issue #557).
//
// Three layers decide whether a notification reaches somebody, and every one
// of them subtracts:
//
//  1. the patch's admins choose which categories the patch sends
//     (patch_notification_config, IsCategoryEnabled);
//  2. the person chooses, per type and channel, for the whole account
//     (notification_preferences, IsChannelEnabled);
//  3. the person chooses a level for one patch (patch_notification_levels,
//     this file).
//
// The third is what somebody in one busy patch and four quiet ones was
// missing, short of leaving. It has three states and stores two: no row is
// "everything". Nothing here ever returns "deliver" on its own authority:
// quietedByPatchLevel only ever says "drop", and what it lets through still
// meets the other two layers.

// PatchLevel is one person's setting for one patch.
type PatchLevel string

const (
	// PatchLevelEverything is the default, and is the absence of a row.
	PatchLevelEverything PatchLevel = "everything"
	// PatchLevelImportant keeps high-priority types (the ones email is on
	// for by default) and whatever ringsThroughImportant names.
	PatchLevelImportant PatchLevel = "important"
	// PatchLevelNothing keeps only what is addressed to the person alone
	// (addressedToThePerson).
	PatchLevelNothing PatchLevel = "nothing"
)

// ValidPatchLevel reports whether s names one of the three states.
func ValidPatchLevel(s string) bool {
	switch PatchLevel(s) {
	case PatchLevelEverything, PatchLevelImportant, PatchLevelNothing:
		return true
	}
	return false
}

// addressedToThePerson is the list of types that ring whatever the person's
// level for the patch says. Each is news about that one person's own standing
// or an answer to something they themselves asked: quieting a patch means "I
// do not want to hear what goes on in there", never "do not tell me I was
// removed from it". Adding a type here is a decision, never a default, the
// way blockSilenced is.
//
// A vote the person owes (ProposalDeadline, ProposalOpenToYou,
// ProposalTurnout) is deliberately not here. It is addressed to one person,
// but it is the patch's business reaching them, and "nothing" has to be able
// to mean it; the deadline is high priority, so "important only" keeps it.
//
// A report's outcome (report.resolved) never passes through the Notifier at
// all, so it rings regardless without being listed.
var addressedToThePerson = map[NotificationType]bool{
	// An answer to their own request or invitation, and the invitation.
	MembershipApproved: true,
	MembershipInvited:  true,
	// Their own removal, ban and return.
	MembershipRemoved:    true,
	MembershipBanned:     true,
	MembershipReinstated: true,
	// A role, nomination or seat of theirs, and the questions about it.
	MembershipRoleChanged:       true,
	MembershipInterimOffer:      true,
	GovernanceInactivityWarning: true,
	// Answers to something they submitted or asked for.
	EventSubmissionApproved: true,
	EventSubmissionRejected: true,
	SubmissionApproved:      true,
	SubmissionRejected:      true,
	SubmissionClaimed:       true,
	PatchTrustGranted:       true,
	TrustRequestApproved:    true,
	TrustRequestDeclined:    true,
	TrustRequestMoot:        true,
	ClaimApproved:           true,
	ClaimSetupExpiring:      true,
	TagSuggestionApproved:   true,
	TagSuggestionRejected:   true,
	// The answer to their own ask to volunteer, which may also say they are
	// now a member (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).
	HelpVolunteerAnswered: true,
	// A help request of theirs: the person it is for hearing where it
	// stands. It is an answer to something they asked for.
	//
	// HelpRequestAssigned and HelpRequestUnassigned are deliberately absent.
	// A coordinator chooses when to put somebody on a request and take them
	// off it, so a volunteer who set the patch to "nothing" must be able to
	// mean it, or an assignment would be a way to ring them. They are not
	// silenced by a block either (blockSilenced): an assignment its volunteer
	// never hears of is a request going quiet. What keeps that request from
	// going quiet instead is that the coordinator sees it: a volunteer who
	// quieted the patch is marked quiet on the request's candidates and
	// helpers (PatchLevelQuiets), and the rings are paced per request.
	HelpRequestAnswered: true,
	// The stewards' answer to a message the person sent the Label. It names
	// no patch today, so no level reaches it; it is listed so that stays
	// true if one ever does.
	LabelReply: true,
}

// ringsThroughImportant names types that are not high priority and still pass
// "important only". A mention is what the middle state is for: somebody in
// the room asked for this one person
// (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md,
// decision 12). It does not ring through "nothing".
var ringsThroughImportant = map[NotificationType]bool{
	NoticeMention:   true,
	ProposalMention: true,
}

// rowQuerier is the one method the level reads need, so a caller inside a
// transaction can ask too.
type rowQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

// GetPatchLevel returns userID's level for nodeID: everything when there is
// no row.
func GetPatchLevel(db rowQuerier, userID, nodeID string) PatchLevel {
	var level string
	if err := db.QueryRow(
		`SELECT level FROM patch_notification_levels WHERE user_id = ? AND node_id = ?`,
		userID, nodeID,
	).Scan(&level); err != nil {
		return PatchLevelEverything
	}
	return PatchLevel(level)
}

// SetPatchLevel stores userID's level for nodeID. Everything deletes the row,
// so the table only ever holds patches somebody has quieted.
func SetPatchLevel(db *database.DB, userID, nodeID string, level PatchLevel) error {
	if level == PatchLevelEverything {
		_, err := db.Exec(`DELETE FROM patch_notification_levels WHERE user_id = ? AND node_id = ?`, userID, nodeID)
		return err
	}
	_, err := db.Exec(
		`INSERT INTO patch_notification_levels (id, user_id, node_id, level) VALUES (?, ?, ?, ?)
		 ON CONFLICT(user_id, node_id) DO UPDATE SET level = excluded.level,
		   updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`,
		auth.NewUUIDv7(), userID, nodeID, string(level),
	)
	return err
}

// PatchLevelQuiets reports whether userID's own level for nodeID would drop
// a notification of type t, by the same rule Notify applies
// (quietedByPatchLevel). A caller that must know whether somebody will be
// rung at all, before deciding who else to ring, asks this.
func PatchLevelQuiets(db rowQuerier, userID, nodeID string, t NotificationType) bool {
	meta, ok := TypeRegistry[t]
	if !ok {
		return false
	}
	return quietedByLevel(db, userID, Event{Type: t, NodeID: nodeID}, meta)
}

// quietedByPatchLevel reports whether the recipient's own level for the
// event's patch drops it. It runs beside the block check and before any
// channel, so it holds for the bell and for email alike.
func (n *Notifier) quietedByPatchLevel(recipientID string, event Event, meta TypeMeta) bool {
	return quietedByLevel(n.DB, recipientID, event, meta)
}

func quietedByLevel(db rowQuerier, recipientID string, event Event, meta TypeMeta) bool {
	if event.NodeID == "" {
		return false
	}
	// An instance admin's queue and the bulletin are not a patch speaking to
	// its people. A steward who quieted a patch they follow still has to
	// hear that a claim on it is waiting for them.
	if meta.Audience == AudienceSiteAdmins || meta.Audience == AudienceSubscribers {
		return false
	}
	if addressedToThePerson[event.Type] {
		return false
	}
	switch GetPatchLevel(db, recipientID, event.NodeID) {
	case PatchLevelNothing:
		return true
	case PatchLevelImportant:
		return meta.Priority != PriorityHigh && !ringsThroughImportant[event.Type]
	}
	return false
}
