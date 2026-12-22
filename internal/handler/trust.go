package handler

import (
	"log"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// The trusted-contributor grant, at either scope
// (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar.md,
// amending docs/adr/026).
//
// ADR 026 put the grant on a boolean column, which made it quilt-wide or
// nothing: the person who suggested one listing and wanted to keep its
// calendar had to be handed every unclaimed calendar on the instance. So they
// were handed none, and every event they added queued again for the admin who
// had just approved the patch. The grant now has a second scope — one patch —
// and `node_trusted_contributors` is where a per-patch one lives.

// userTrustedOn reports whether a user holds the trusted-contributor grant
// reaching one patch, at either scope: the quilt-wide flag, or a per-patch row
// for exactly this patch.
//
// It deliberately does **not** check the patch's status. Every gate that calls
// it has already established `unclaimed` — that is the condition the grant is
// about, and duplicating it here would put the rule in two places and let the
// two disagree. The one gate that is about no patch (deriving a verification
// domain from a new suggestion's website, unclaimed.go) still reads the
// quilt-wide flag directly, because a suggestion is not the patch it names.
//
// A row an active patch's own admins wrote (`source = 'patch'`) is not this
// grant and is left out: it is asked for by userTrustedByPatch (patch_trust.go),
// on an active patch, and never here.
//
// A nil user is never trusted: an anonymous caller holds no grant.
func userTrustedOn(db *database.DB, user *model.User, nodeID string) bool {
	if user == nil || nodeID == "" {
		return false
	}
	if user.TrustedContributor {
		return true
	}
	var count int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM node_trusted_contributors
		 WHERE user_id = ? AND node_id = ? AND source != 'patch'`,
		user.ID, nodeID,
	).Scan(&count); err != nil {
		log.Printf("trust: check per-patch grant for user %s on node %s: %v", user.ID, nodeID, err)
		return false
	}
	return count > 0
}

// grantFromAnother reports whether a user holds a per-patch trusted-contributor
// grant for this patch that somebody else gave them, where the grant opens
// anything: an unclaimed patch, or an active one whose own admins gave it
// (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md).
//
// It is not a gate and nothing is allowed or refused by it. It answers one
// question for the audit mark (audit_reach.go): whether an instance admin's act
// on a patch rests on standing a second person vouched for, rather than on the
// instance role. A grant the admin gave themselves is not that: GrantTrustedPatch
// does not stop an instance admin granting to themselves, so counting it would
// let the role write its own excuse and act unmarked. The quilt-wide flag
// records no granter at all, so it never counts either
// (docs/adr/2026-10-20-an-act-the-instance-role-let-through-says-so.md).
func grantFromAnother(db *database.DB, userID, nodeID string) bool {
	if userID == "" || nodeID == "" {
		return false
	}
	var count int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM node_trusted_contributors ntc
		 JOIN nodes n ON n.id = ntc.node_id
		 WHERE ntc.user_id = ? AND ntc.node_id = ?
		   AND ntc.granted_by != ntc.user_id
		   AND (n.status = 'unclaimed' OR (n.status = 'active' AND ntc.source = 'patch'))
		   AND n.removed_at IS NULL`,
		userID, nodeID,
	).Scan(&count); err != nil {
		// Failing to read the grant leaves the mark on: an unexplained
		// reach is recorded as a reach.
		return false
	}
	return count > 0
}
