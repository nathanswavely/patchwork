package handler

import (
	"database/sql"
	"log"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// Credit for adding a patch
// (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md).
//
// The adder is nodes.submitted_by, a fact recorded since migration 015. Two
// columns decide what is shown of it: the adder's own switch
// (users.credit_added_patches, off by default) and the owner's refusal
// (nodes.added_by_hidden). Everything here is derived when it is read
// (decision 9): no counter, no table, no worker.

// addedByPerson is the adder as a reader sees them: the three fields a link
// to a profile needs, and nothing that would make it a stake in the patch.
type addedByPerson struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	AvatarURL   string `json:"avatar_url"`
}

// adderCredit returns the patch's adder when they may be named: somebody is
// recorded, the account is neither deleted nor suspended, and its owner has
// asked to be credited. hidden is the owner's added_by_hidden, returned
// beside it for the patch admins who read the setting. ok is false whenever
// nobody may be named, and the caller then omits the key rather than
// sending null.
//
// Who may read it at all — every reader on an unclaimed listing, only the
// patch's admins once it is active — is the caller's decision, because it
// turns on the viewer.
func adderCredit(db *database.DB, nodeID string) (person addedByPerson, hidden bool, ok bool) {
	err := db.QueryRow(
		`SELECT `+usernameExpr("u")+`, `+displayNameExpr("u")+`, COALESCE(u.avatar_url, ''), n.added_by_hidden
		 FROM nodes n JOIN users u ON u.id = n.submitted_by
		 WHERE n.id = ? AND u.credit_added_patches = 1
		   AND u.deleted_at IS NULL AND u.suspended_at IS NULL`,
		nodeID,
	).Scan(&person.Username, &person.DisplayName, &person.AvatarURL, &hidden)
	if err != nil {
		return addedByPerson{}, false, false
	}
	return person, hidden, true
}

// addedPatch is one line of a profile's "Brought to the quilt" list.
type addedPatch struct {
	Slug   string `json:"slug"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// addedPatches lists what a person brought to the quilt (decision 4): every
// public patch they added that is unclaimed or active, not removed and not
// hidden by its owner, oldest first. Empty — never nil, so the payload is
// always an array — when the person has not asked to be named. Unpaged like
// the rest of a profile, and a list rather than a count (decision 5).
//
// The caller has already established that the profile is readable, which
// excludes deleted and suspended accounts.
func addedPatches(db *database.DB, userID string) []addedPatch {
	out := []addedPatch{}
	rows, err := db.Query(
		`SELECT n.slug, n.name, n.status
		 FROM nodes n JOIN users u ON u.id = n.submitted_by
		 WHERE n.submitted_by = ? AND u.credit_added_patches = 1
		   AND n.status IN ('unclaimed', 'active')
		   AND n.visibility = 'public'
		   AND n.removed_at IS NULL
		   AND n.added_by_hidden = 0
		 ORDER BY n.created_at, n.id`,
		userID,
	)
	if err != nil {
		log.Printf("adder credit: list added patches for %s: %v", userID, err)
		return out
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var p addedPatch
		if err := rows.Scan(&p.Slug, &p.Name, &p.Status); err != nil {
			continue
		}
		out = append(out, p)
	}
	return out
}

// notifySubmissionClaimed tells a patch's adder that the people who run it
// have arrived (decision 7). Called once, by SetupClaim, after activation:
// that is the moment a claimed patch goes live (docs/adr/039). Sent whatever
// the adder's credit switch says, since it is private to them; not sent when
// nobody is recorded, when the claimant is the adder, or when the adder's
// account is gone. The claimant is not named.
func notifySubmissionClaimed(db *database.DB, nodeID, claimantID string) {
	var (
		submittedBy sql.NullString
		slug, name  string
		deletedAt   sql.NullString
	)
	err := db.QueryRow(
		`SELECT n.submitted_by, n.slug, n.name, u.deleted_at
		 FROM nodes n LEFT JOIN users u ON u.id = n.submitted_by
		 WHERE n.id = ?`, nodeID,
	).Scan(&submittedBy, &slug, &name, &deletedAt)
	if err != nil {
		log.Printf("adder credit: read node %s for claimed notice: %v", nodeID, err)
		return
	}
	if !submittedBy.Valid || submittedBy.String == "" || submittedBy.String == claimantID {
		return
	}
	if deletedAt.Valid && deletedAt.String != "" {
		return
	}
	notify(notifications.Event{
		Type:     notifications.SubmissionClaimed,
		NodeID:   nodeID,
		NodeSlug: slug,
		NodeName: name,
		ActorID:  claimantID,
		TargetID: submittedBy.String,
		EntityID: nodeID,
		Title:    name + " has been claimed",
		Body:     "You added it to the quilt. The people who run it have it now.",
		Link:     weblink.Patch(slug),
	})
}
