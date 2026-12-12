package handler

import (
	"database/sql"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// Rendering a deleted person (docs/adr/086).
//
// Deletion keeps the users row as a tombstone so the community's record
// survives: every vote still counts and every proposal still has a proposer.
// What must not survive is the person. The identity columns are emptied at
// deletion time, but `username` deliberately stays on the row — it is the
// UNIQUE constraint that retires the handle so nobody can register it later
// and inherit the inbound links to a stranger's old profile.
//
// That leaves one handle sitting in a column that a couple of dozen queries
// join to. The substitution therefore happens in SQL, at the API layer, not
// in the Svelte components: a frontend can only leak a name the API sent it,
// and there are far more render sites than query sites.

// DeletedAccountName is the neutral label every surface shows in place of a
// deleted person. Not a username, not a link — there is nothing to link to,
// since the profile route 404s for a tombstone.
const DeletedAccountName = "Deleted account"

// accountDeleted reports whether a user id names a tombstone. Used by the
// surfaces that have to answer differently rather than merely rename — the
// ActivityPub actor, which answers 410 Gone.
func accountDeleted(db *database.DB, userID string) bool {
	var deleted sql.NullString
	if err := db.QueryRow(`SELECT deleted_at FROM users WHERE id = ?`, userID).Scan(&deleted); err != nil {
		return false
	}
	return deleted.Valid && deleted.String != ""
}

// displayNameExpr renders the display name for a user joined under `alias`,
// substituting the neutral label for a tombstone.
//
// The ELSE branch is the expression these queries already carried
// (`COALESCE(display_name, username, ”)`), kept identical so this changes
// nothing for a live account. A LEFT JOIN that matched nothing falls to the
// ELSE and still yields ”, because `NULL IS NOT NULL` is false.
func displayNameExpr(alias string) string {
	return "CASE WHEN " + alias + ".deleted_at IS NOT NULL THEN '" + DeletedAccountName + "'" +
		" ELSE COALESCE(" + alias + ".display_name, " + alias + ".username, '') END"
}

// patchNameExpr renders the name a person goes by in one patch
// (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md): the
// tombstone label first, then the name on their active member or admin row in
// that patch, then exactly what displayNameExpr yields.
//
// 'banned' is in the status list for one case only. The trigger in
// migrations/20261208T060611_patch_name.sql clears the name on every row that
// stops being an active membership except one held out by an interim ban
// while its vote is open, so a banned row that still carries a name is that
// row, and the room goes on reading the name it knows until the vote settles.
//
// This is the one place the rule is written. nodeExpr is SQL for the patch's
// id as the surrounding query can name it: a column (`p.node_id`), a scalar
// subquery, or `?` where the caller binds it. It is a correlated subquery and
// not a join so that a query gains no rows and loses none, and a LEFT JOIN
// that matched nobody still falls through to ''.
//
// Use it on a surface that names a person as a participant in that patch.
// Anything about the account itself (the profile, the admin screens, the
// instance's report queues) keeps displayNameExpr.
func patchNameExpr(alias, nodeExpr string) string {
	return "CASE WHEN " + alias + ".deleted_at IS NOT NULL THEN '" + DeletedAccountName + "'" +
		" ELSE COALESCE(" + patchNameRow(alias, nodeExpr) + ", " +
		alias + ".display_name, " + alias + ".username, '') END"
}

// patchNameRow is the one subquery both expressions read: the name on the
// person's member or admin row in that patch, NULL when they set none.
func patchNameRow(alias, nodeExpr string) string {
	return "(SELECT pnm.patch_name FROM memberships pnm" +
		" WHERE pnm.user_id = " + alias + ".id AND pnm.node_id = " + nodeExpr +
		" AND pnm.status IN ('active','banned') AND pnm.role IN ('member','admin') AND pnm.patch_name <> '')"
}

// ownPatchNameExpr renders the name a person set for one patch and nothing
// else: blank when they set none, and blank for a tombstone. It travels
// beside patchNameExpr and usernameExpr wherever a person is named as a
// participant, so the page can tell a name chosen for this patch from the
// account's own and put the handle beside it (decision 1 of the ADR: the
// name is presentation, and the account stays one click away).
func ownPatchNameExpr(alias, nodeExpr string) string {
	return "CASE WHEN " + alias + ".deleted_at IS NOT NULL THEN ''" +
		" ELSE COALESCE(" + patchNameRow(alias, nodeExpr) + ", '') END"
}

// usernameExpr renders the username, blank for a tombstone. Blank rather
// than the label because this value is what profile links are built from:
// a surface that renders a handle at all has to be able to tell that there
// is nowhere to point it.
func usernameExpr(alias string) string {
	return "CASE WHEN " + alias + ".deleted_at IS NOT NULL THEN ''" +
		" ELSE COALESCE(" + alias + ".username, '') END"
}

// Rendering a hidden membership (docs/adr/006).
//
// A sibling of the substitution above, and a different shape of the same
// problem: a person whose acts must survive a read that their name must not.
// The difference is what the rule turns on. A tombstone is a fact about the
// row, so it can be decided in SQL once; a hidden membership is a fact about
// the row *and* who is asking, so the caller decides and this file supplies
// only the label and the question.

// HiddenMemberName is what stands in for a member who switched their
// membership out of sight (docs/adr/006) on a surface someone outside the
// room is reading. It names the state of the membership, not the person,
// the way DeletedAccountName names the state of the account.
const HiddenMemberName = "Hidden member"

// viewerIsInPatchRoom reports whether the request's viewer is inside a
// patch: an active admin or member of it, or an instance admin. This is the
// line ADR 006 draws for hidden memberships — "still seen by that patch's
// admins and members inside the workspace" — and it is deliberately
// narrower than canReadPatchDocs, which admits a follower holding the
// charters permission. A follower is an observer, not a member, and the
// people in a patch are not theirs to enumerate.
//
// The git transport asks this too (docs/adr/116). A clone carries every
// commit's author, which is that enumeration by another route, so the door
// that hands over a whole repository draws the line here rather than at the
// charters permission.
func viewerIsInPatchRoom(db *database.DB, r *http.Request, nodeID string) bool {
	// viewerOf, not UserFromContext: a reader previewing their own patch as
	// a visitor is outside the room for as long as they are looking
	// (see view_as_visitor.go).
	user := viewerOf(r)
	if user == nil {
		return false
	}
	if user.ActsAsInstanceAdmin() {
		return true
	}
	var role string
	if err := db.QueryRow(
		"SELECT role FROM memberships WHERE user_id = ? AND node_id = ? AND status = 'active' AND role IN ('member','admin')",
		user.ID, nodeID,
	).Scan(&role); err != nil {
		return false
	}
	return role != ""
}

// membershipHidden reports whether a person's membership of a patch is
// switched out of sight (docs/adr/006).
//
// The companion to viewerIsInPatchRoom, for a reader who has no session to
// check. Federation is that reader: there is no room for a remote follower to
// be inside, so the viewer half of the question falls away and only the state
// of the switch is left. A surface that cannot ask "is this viewer in the
// room" must treat the answer as no.
//
// A missing row reads as not hidden, exactly as the voter roster's
// COALESCE(m.visible, 1) does: somebody who left has no membership to hide,
// and ADR 006 governs a switch on a row that exists.
func membershipHidden(db *database.DB, nodeID, userID string) bool {
	var visible int
	if err := db.QueryRow(
		"SELECT COALESCE(visible, 1) FROM memberships WHERE user_id = ? AND node_id = ?",
		userID, nodeID,
	).Scan(&visible); err != nil {
		return false
	}
	return visible == 0
}

// memberIdentityPublic reports whether a member's identity on a patch may be
// shown to an outsider under the patch's public_member_list setting and the
// member's own visibility switch (docs/adr/006, docs/adr/095).
func memberIdentityPublic(db *database.DB, nodeID, userID, publicList string) bool {
	if publicList != "everyone" && publicList != "admins" {
		return false
	}
	var role string
	var visible int
	err := db.QueryRow(
		"SELECT role, COALESCE(visible, 1) FROM memberships WHERE user_id = ? AND node_id = ?",
		userID, nodeID,
	).Scan(&role, &visible)
	if err == sql.ErrNoRows {
		return publicList == "everyone"
	}
	if err != nil {
		return false
	}
	if visible == 0 {
		return false
	}
	if publicList == "admins" && role != "admin" {
		return false
	}
	return true
}

// patchOwnerFor is the owner GetNode names, and whether it names one at all.
// An unclaimed patch's owner is the system user, so it is never named; an
// active patch's owner is named to anyone inside the room, and to anybody
// else only where the roster and the owner's own switch would list them
// (docs/adr/006, docs/adr/095). When it is withheld, n.OwnerID is blanked too,
// because the node itself is in the same response.
func patchOwnerFor(db *database.DB, r *http.Request, n *model.Node, isUnclaimed bool) (model.User, bool) {
	var owner model.User
	if isUnclaimed {
		return owner, false
	}
	ownerID := n.OwnerID
	if !viewerIsInPatchRoom(db, r, n.ID) && !memberIdentityPublic(db, n.ID, ownerID, n.PublicMemberList) {
		n.OwnerID = ""
		return owner, false
	}
	err := db.QueryRow(
		`SELECT u.id, `+usernameExpr("u")+`, `+displayNameExpr("u")+`,
		 CASE WHEN u.deleted_at IS NOT NULL THEN '' ELSE COALESCE(u.avatar_url, '') END
		 FROM users u WHERE u.id = ?`, ownerID,
	).Scan(&owner.ID, &owner.Username, &owner.DisplayName, &owner.AvatarURL)
	return owner, err == nil
}
