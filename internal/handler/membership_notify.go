package handler

import (
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// personName is how a notification names the person who did something: their
// display name, or their username where they have none. The text is stored on
// the row, as "Kofi Mensah voted approve" already is.
// membershipRequestEvent is the admins' line about one pending request,
// tied to the membership it asks about so that answering the request takes
// the line down (notifications.ClearMembershipRequest, F-045).
func membershipRequestEvent(nodeID, slug, name string, requester *model.User, membershipID string) notifications.Event {
	return notifications.Event{
		Type:         notifications.MembershipRequest,
		NodeID:       nodeID,
		NodeSlug:     slug,
		NodeName:     name,
		ActorID:      requester.ID,
		Title:        "Membership request for " + name,
		Body:         personName(requester) + " asked to join.",
		Link:         weblink.PatchJoinRequests(slug),
		MembershipID: membershipID,
	}
}

func personName(u *model.User) string {
	if u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Username
}

// notifyRoleChanged tells a person their role here was changed by hand (F-041).
//
// Every other membership transition already told the person it happened to:
// approval, a ban, an invitation, and the inactivity sweep's own promotions.
// A role set from the members page told nobody, so three people became admins
// of a co-op without a word, and one spent a whole sitting trying to find out
// what an admin is while already being one. A promotion therefore says what
// the role lets them do, which is the one thing the page they land on does not.
//
// An instance admin putting somebody back on an empty council is not named:
// the instance's admin roster is not published (docs/adr/023), and the person
// needs to know why it happened rather than who did it.
func notifyRoleChanged(db *database.DB, nodeID, slug string, actor *model.User, targetUserID, oldRole, newRole string, restoringEmptyCouncil bool) {
	if oldRole == newRole || actor.ID == targetUserID {
		return
	}
	var name string
	if err := db.QueryRow("SELECT name FROM nodes WHERE id = ?", nodeID).Scan(&name); err != nil {
		return
	}
	who := personNameIn(db, actor, nodeID)
	var title, body string
	switch {
	case newRole == "admin" && restoringEmptyCouncil:
		title = "You are now an admin of " + name
		body = "This patch had no admins, so an instance admin put you back. Admins can change this patch's settings and manage its members."
	case newRole == "admin":
		title = "You are now an admin of " + name
		body = who + " made you an admin. Admins can change this patch's settings and manage its members."
	case oldRole == "admin":
		title = "You are no longer an admin of " + name
		body = who + " changed your role to " + newRole + "."
	default:
		title = "Your role in " + name + " changed"
		body = who + " changed your role from " + oldRole + " to " + newRole + "."
	}
	notify(notifications.Event{
		Type: notifications.MembershipRoleChanged, NodeID: nodeID, NodeSlug: slug, NodeName: name,
		ActorID:  actor.ID,
		TargetID: targetUserID,
		Title:    title,
		Body:     body,
		Link:     weblink.Patch(slug),
	})
}
