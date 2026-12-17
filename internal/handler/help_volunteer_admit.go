package handler

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// A yes to volunteering carries membership
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decision 4): a person who was not a member of the patch becomes one by the
// coordinator's answer, and the patch's admins are not asked again. It is
// the rule the invite link follows, and this is a new way to become a
// member, so it is written once, here, and listed in .github/tier1-paths.
//
// The write is acceptInvitedRowTx's (invitations.go), the one write that
// turns an invitation into a member: the row ends active, role member, with
// its join message, request time and invitation cleared and joined_at now.
// What follows the commit is recordAcceptedInviteSideEffects's: the audit
// line, the patch's trust grant dropped (a membership replaces it), and the
// admins told the person is in.
//
// A ban is never answered by it. A yes is no quieter way back in than
// reinstating somebody, exactly as for the invite link.

// errHelpAdmitBanned is the refusal for a person banned from the patch.
var errHelpAdmitBanned = errors.New("banned from this patch")

// helpAdmission is what admitting somebody did, for the side effects after
// the commit.
type helpAdmission struct {
	MembershipID string
	// WasFollower is true where the row was a follow, as acceptInvitedRowTx
	// reports it.
	WasFollower bool
	// WasRequest is true where the row was a join request waiting on the
	// patch's admins, whose bell line the commit should take down.
	WasRequest bool
}

// admitHelpVolunteerTx makes userID an active member of nodeID inside tx.
// The caller has already found that they are not an active member or admin.
// A person with no row gets one; a follow, a row that left, a join request
// and an open invitation are each turned into the membership. A banned row
// is refused with errHelpAdmitBanned and nothing is written.
func admitHelpVolunteerTx(tx *sql.Tx, userID, nodeID string) (helpAdmission, error) {
	var a helpAdmission
	var status, role string
	err := tx.QueryRow(
		`SELECT id, status, role FROM memberships WHERE user_id = ? AND node_id = ?`,
		userID, nodeID,
	).Scan(&a.MembershipID, &status, &role)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		a.MembershipID = auth.NewUUIDv7()
		_, err = tx.Exec(
			`INSERT INTO memberships (id, user_id, node_id, role, status, joined_at)
			 VALUES (?, ?, ?, 'member', 'active', strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))`,
			a.MembershipID, userID, nodeID)
		return a, err
	case err != nil:
		return a, err
	case status == "banned":
		return a, errHelpAdmitBanned
	case status == "active" && role != "follower":
		// Already in: nothing to admit. The caller checks first; this
		// keeps a race from rewriting an admin's row as a member's, and
		// from recording a join that did not happen.
		return helpAdmission{}, nil
	}
	a.WasFollower = status == "active"
	a.WasRequest = status == "pending"
	res, err := tx.Exec(
		"UPDATE memberships SET status = 'active', role = 'member', join_message = NULL, requested_at = NULL, invited_by = NULL, invited_at = NULL, joined_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ? AND status = ?",
		a.MembershipID, status,
	)
	if err != nil {
		return a, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return a, err
	} else if n != 1 {
		return a, sql.ErrNoRows
	}
	return a, nil
}

// recordHelpAdmission is what follows the commit of an admission: the audit
// line, the patch's trust grant dropped, a join request's bell line taken
// down, and the patch's admins told who is in, as for any other join.
func recordHelpAdmission(db *database.DB, r *http.Request, a helpAdmission, volunteerID, volunteerName, coordinatorID, nodeID, kindID, kindName string) {
	if a.MembershipID == "" {
		return
	}
	details := map[string]any{"via": "help_volunteer", "kind_id": kindID, "by": coordinatorID}
	if a.WasFollower {
		details["from"] = "follower"
	}
	auth.LogAuditEventJSON(db, volunteerID, "membership.join", "membership", a.MembershipID, details, clientIP(r))
	// A membership replaces the patch's grant (patch_trust.go).
	dropPatchTrust(db, volunteerID, nodeID)
	if a.WasRequest {
		notifications.ClearMembershipRequest(db, a.MembershipID)
	}

	var nodeSlug, nodeName string
	_ = db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&nodeSlug, &nodeName)
	notify(notifications.Event{
		Type:     notifications.MembershipJoined,
		NodeID:   nodeID,
		NodeSlug: nodeSlug,
		NodeName: nodeName,
		ActorID:  volunteerID,
		Title:    "New member joined " + nodeName,
		Body:     volunteerName + " joined, approved to volunteer for " + kindName + ".",
		Link:     weblink.PatchMembers(nodeSlug),
	})
}
