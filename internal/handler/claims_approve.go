package handler

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// Claim approval and activation (docs/adr/030, docs/adr/039): the
// transitions from a pending claim to an approved one, and from an approved
// one to an active patch with its claimant as admin. Split out of claims.go
// to keep that file under its size ceiling.

// errClaimNotPending reports that a pending-to-terminal claim transition lost
// the race: the claim was already approved, rejected, or withdrawn.
var errClaimNotPending = errors.New("claim is not pending")

// rejectSiblingPendingClaims marks all other pending claims on nodeID rejected
// inside the caller's transaction.
func rejectSiblingPendingClaims(tx *sql.Tx, claimID, nodeID, now string) error {
	_, err := tx.Exec(
		"UPDATE claim_requests SET status = 'rejected', review_note = 'Another claim was approved', updated_at = ? WHERE node_id = ? AND status = 'pending' AND id != ?",
		now, nodeID, claimID,
	)
	return err
}

// notifyClaimApproved notifies the claimant that setup is open (docs/adr/039).
func notifyClaimApproved(claimID, nodeID, nodeSlug, nodeName, claimantID, expiresAt string) {
	notify(notifications.Event{
		Type:     notifications.ClaimApproved,
		NodeID:   nodeID,
		NodeSlug: nodeSlug,
		NodeName: nodeName,
		TargetID: claimantID,
		EntityID: claimID,
		Title:    "Your claim on " + nodeName + " was approved",
		Body:     "Finish setting up the patch to make it yours. This approval expires " + formatClaimDate(expiresAt) + ".",
		Link:     weblink.PatchSetup(nodeSlug),
	})
}

// formatClaimDate renders an ISO timestamp for claimant-facing copy
// ("expires August 7, 2026"). Falls back to the raw string if parsing ever
// fails — never worth failing a notification over.
func formatClaimDate(iso string) string {
	t, err := clock.Parse(iso)
	if err != nil {
		return iso
	}
	return t.Format("January 2, 2006")
}

// markClaimApproved transitions a pending claim to 'approved', opens its
// 14-day setup window, and rejects competing pending claims atomically in a
// transaction (docs/adr/039). It never touches the nodes row — approval is no
// longer activation.
func markClaimApproved(db *database.DB, claimID, reviewedBy, reviewNote string) (nodeID string, err error) {
	tx, err := db.Begin()
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	var nodeSlug, nodeName, claimantID string
	err = tx.QueryRow(
		`SELECT cr.node_id, n.slug, n.name, cr.user_id FROM claim_requests cr JOIN nodes n ON cr.node_id = n.id WHERE cr.id = ?`,
		claimID,
	).Scan(&nodeID, &nodeSlug, &nodeName, &claimantID)
	if err != nil {
		return "", err
	}

	now := time.Now().UTC()
	nowStr := clock.Format(now)
	expiresAt := clock.Format(now.Add(setupWindow))
	var res sql.Result
	if reviewedBy != "" {
		res, err = tx.Exec(
			"UPDATE claim_requests SET status = 'approved', setup_expires_at = ?, reviewed_by = ?, review_note = ?, updated_at = ? WHERE id = ? AND status = 'pending'",
			expiresAt, reviewedBy, reviewNote, nowStr, claimID,
		)
	} else {
		res, err = tx.Exec(
			"UPDATE claim_requests SET status = 'approved', setup_expires_at = ?, updated_at = ? WHERE id = ? AND status = 'pending'",
			expiresAt, nowStr, claimID,
		)
	}
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return "", errClaimNotPending
	}
	if err := rejectSiblingPendingClaims(tx, claimID, nodeID, nowStr); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}

	notifyClaimApproved(claimID, nodeID, nodeSlug, nodeName, claimantID, expiresAt)
	return nodeID, nil
}

// approveClaim marks a claim approved (docs/adr/039) and logs the audit
// event under actorID — the claimant for self-service verification.
func approveClaim(db *database.DB, claimID, actorID, remoteAddr string) error {
	facts, err := loadClaimFacts(db, claimID)
	if err != nil {
		return err
	}
	if _, err := markClaimApproved(db, claimID, "", ""); err != nil {
		return err
	}
	// The claimant approving their own claim is self-verification; anyone
	// else is an admin who reviewed it. The method says which proof.
	approval := claimAdminReviewed
	if actorID == facts.ClaimantID && facts.selfVerifying() {
		approval = claimSelfVerified
	}
	logClaimAudit(db, facts, actorID, "node.claim_approved", map[string]any{"approval": approval}, remoteAddr)
	if approval == claimSelfVerified {
		// A failed read leaves the deadline out of the bell rather than
		// failing an approval that has already been made.
		var expiresAt string
		if err := db.QueryRow("SELECT COALESCE(setup_expires_at,'') FROM claim_requests WHERE id = ?", claimID).Scan(&expiresAt); err != nil {
			log.Printf("claims: reading setup window of claim %s: %v", claimID, err)
		}
		notify(claimVerifiedNotice(facts, expiresAt))
	}
	return nil
}

// approveClaimWithReview marks a claim approved with admin review metadata
// atomically in one transaction and logs the audit event.
func approveClaimWithReview(db *database.DB, claimID, adminID, note, remoteAddr string) error {
	facts, err := loadClaimFacts(db, claimID)
	if err != nil {
		return err
	}
	if _, err := markClaimApproved(db, claimID, adminID, note); err != nil {
		return err
	}
	logClaimAudit(db, facts, adminID, "node.claim_approved", map[string]any{"approval": claimAdminReviewed}, remoteAddr)
	return nil
}

// errNodeNotUnclaimed reports that activation lost the race: the node
// stopped being unclaimed between the handler's check and the update.
var errNodeNotUnclaimed = fmt.Errorf("node is not unclaimed")

// activateClaimedNode is the activation core of patch setup (docs/adr/039):
// flips an unclaimed patch to active under its new owner and grants them
// admin membership. Used only by SetupClaim — approval no longer touches
// the nodes row, so this is the one place a node actually goes live.
func activateClaimedNode(db *database.DB, nodeID, newOwnerID, now string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// Conditional on still-unclaimed so two racing setups can't both
	// activate: the status check in SetupClaim is advisory, this is the gate.
	res, err := tx.Exec(
		// Submitting setup is the moment the patch becomes active and its
		// community arrives, so it is the moment it joined the quilt
		// (docs/adr/076). updated_at cannot carry this: every later edit
		// moves it.
		"UPDATE nodes SET owner_id = ?, status = 'active', activated_at = ?, updated_at = ? WHERE id = ? AND status = 'unclaimed'",
		newOwnerID, now, now, nodeID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNodeNotUnclaimed
	}

	// Create admin membership for new owner (if not already a member). A
	// failure here must fail setup: otherwise the patch goes active with an
	// owner who holds no admin membership.
	var existingMem int
	if err := tx.QueryRow("SELECT COUNT(*) FROM memberships WHERE user_id = ? AND node_id = ?", newOwnerID, nodeID).Scan(&existingMem); err != nil {
		return fmt.Errorf("check existing membership: %w", err)
	}
	if existingMem == 0 {
		memID := auth.NewUUIDv7()
		_, err = tx.Exec(
			"INSERT INTO memberships (id, user_id, node_id, role, status, joined_at) VALUES (?, ?, ?, 'admin', 'active', ?)",
			memID, newOwnerID, nodeID, now,
		)
	} else {
		_, err = tx.Exec("UPDATE memberships SET role = 'admin', status = 'active', "+roleSinceNow+" WHERE user_id = ? AND node_id = ?", newOwnerID, nodeID)
	}
	if err != nil {
		return fmt.Errorf("grant admin membership: %w", err)
	}

	// The per-patch trusted-contributor grant ends here
	// (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-
	// calendar.md, decision 2). It was standing on a calendar nobody owned;
	// the calendar now has an owner, and review is owed to whoever owns it
	// (docs/adr/026). ADR 026 already says trusted contributors "become
	// ordinary suggesters there" on claim — for the quilt-wide flag that is
	// what the `status == 'unclaimed'` condition in every gate does, and for
	// a per-patch row it is this delete, because the row would otherwise
	// outlive the condition it was granted under.
	//
	// The patch also drops off any trust request that named it: an ask to
	// keep this listing's calendar is answered by the claim, not by an
	// admin, and a request left with nothing resolves itself as moot.
	if _, err := tx.Exec(`DELETE FROM node_trusted_contributors WHERE node_id = ?`, nodeID); err != nil {
		return fmt.Errorf("clear per-patch trust: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM trust_request_nodes WHERE node_id = ?`, nodeID); err != nil {
		return fmt.Errorf("clear trust requests for node: %w", err)
	}
	return tx.Commit()
}
