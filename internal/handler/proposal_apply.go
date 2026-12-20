package handler

import (
	"encoding/json"
	"errors"
	"log"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// Applying a proposal: the one path that makes a decided proposal official
// (docs/adr/011, docs/adr/092), and the settle that stamps it. Split out of
// proposals.go to keep that file under its size ceiling.

// errProposalStateChanged signals that another concurrent transition already
// claimed or settled the proposal before this request could act on it.
var errProposalStateChanged = errors.New("proposal state changed")

// applyProposalChanges makes a proposal official: claims the row atomically,
// merges an amendment's branch and runs the post-merge syncs (docs/adr/011),
// then moves the row to approved / in_effect stamped with who applied it.
// Shared by the approved → in_effect step and the maintainer's approve
// (docs/adr/092) so there is one apply path, not two that drift.
func applyProposalChanges(db *database.DB, p model.Proposal, expectedState string, actor *model.User) error {
	// Atomically claim the transition before performing any git or DB side
	// effects so concurrent apply/decline/withdraw requests cannot race.
	claimRes, err := db.Exec(
		`UPDATE proposals SET state = 'applying', updated_at = ?
		 WHERE id = ? AND status = ? AND COALESCE(state, '') = ?
		   AND NOT (status = 'approved' AND COALESCE(state, '') = 'in_effect')`,
		clock.Now(), p.ID, p.Status, expectedState,
	)
	if err != nil {
		return err
	}
	if n, _ := claimRes.RowsAffected(); n == 0 {
		return errProposalStateChanged
	}
	restoreState := func() {
		if _, rerr := db.Exec(
			`UPDATE proposals SET state = NULLIF(?, ''), updated_at = ? WHERE id = ? AND state = 'applying'`,
			expectedState, clock.Now(), p.ID,
		); rerr != nil {
			log.Printf("proposal %s: restore state after failed apply: %v", p.ID, rerr)
		}
	}

	sha := ""
	if p.ProposalType == "amendment" && p.ProposedBranch != "" {
		dataDir := governance.GetDataDir()
		if err := ensureAmendmentBranch(dataDir, p.NodeID, p.ProposedBranch, p.TargetDoc, p.ProposedBody); err != nil {
			restoreState()
			return err
		}
		actorName, actorEmail := commitIdentity(actor)
		merged, err := governance.MergeBranch(dataDir, p.NodeID, p.ProposedBranch, actorName, actorEmail)
		if err != nil {
			restoreState()
			return err
		}
		// From here the change is real and no database error can take it
		// back. The sha is carried to settleApplied below rather than written
		// on its own, so the row never holds a commit without the state that
		// commit put the patch in.
		sha = merged

		if p.TargetDoc == "governance-rules.json" || p.TargetDoc == "Governance Rules" {
			if err := syncRulesAndNotify(db, dataDir, p.NodeID, actor.ID, p.ID); err != nil {
				applyIncomplete(db, p.ID, sha, "rules sync", err)
			}
		}
		// Mirror merged markdown docs into governance_docs — the DB is
		// canonical for linings (docs/adr/011); without this the applied
		// amendment never appears in the governance hub.
		if err := syncLiningToDB(db, p.NodeID, p.TargetDoc, p.ProposedTitle, p.AuthorID); err != nil {
			applyIncomplete(db, p.ID, sha, "charter mirror", err)
		}
		if err := governance.DeleteBranch(dataDir, p.NodeID, p.ProposedBranch); err != nil {
			log.Printf("proposal %s: delete merged branch: %v", p.ID, err)
		}
	}

	now := clock.Now()
	if err := settleApplied(db, p.ID, sha, actor.ID, now); err != nil {
		// The caller turns this into the admin's error message, which says
		// nothing has changed yet. Where a merge did land that is no longer
		// true, so the divergence is recorded before the error goes back.
		if sha != "" {
			applyIncomplete(db, p.ID, sha, "settle", err)
		}
		// Either way the claim is handed back, so the proposal is not left in
		// a state nothing else moves it out of. A retry after a landed merge
		// rebuilds the branch from the stored text, merges nothing new and
		// settles.
		restoreState()
		return err
	}
	return nil
}

// settleApplied stamps a proposal the moment its change is real: the commit
// the merge produced, and the row state that commit put the patch in, written
// together in one transaction. Written separately they can disagree — a sha
// with no state, a state with no sha — and every page renders from the row,
// so a half-written settle shows an open vote over a charter that has already
// been amended. Callers that merged nothing pass an empty sha and only the
// row moves.
//
// `at` is the caller's timestamp rather than one taken here, because a direct
// change stamps the row with the moment it was created.
//
// COALESCE leaves applied_by alone where no person applied it: an
// auto-applied amendment and a ratified nomination were settled by the
// electorate and the clock, and naming somebody would misstate who decided.
func settleApplied(db *database.DB, proposalID, sha, appliedBy, at string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.Exec(
		`UPDATE proposals
		 SET git_sha = CASE WHEN ? != '' THEN ? ELSE git_sha END,
		     status = 'approved', state = 'in_effect', applied_at = ?,
		     applied_by = COALESCE(?, applied_by), updated_at = ?
		 WHERE id = ? AND NOT (status = 'approved' AND COALESCE(state, '') = 'in_effect')`,
		sha, sha, at, nullIfEmpty(appliedBy), at, proposalID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errProposalStateChanged
	}
	return tx.Commit()
}

// staleApplyingAfter is how long a proposal may sit in the 'applying' claim
// before the sweep treats the request that took it as gone. An apply is a
// merge and a few writes; minutes means the process died mid-way.
const staleApplyingAfter = 15 * time.Minute

// recoverStuckApplies hands back claims whose request never finished: a
// crash between the claim and the settle would otherwise leave the proposal
// in 'applying' forever, a state no page renders and nothing else moves.
// The state it came from is not stored, but only three can be claimed, and
// the row says which: an approved proposal was waiting for its apply, an
// open one with a voting window was being decided after a vote, and an open
// one without was awaiting its maintainer (docs/adr/092).
func recoverStuckApplies(db *database.DB) {
	cutoff := clock.Format(time.Now().UTC().Add(-staleApplyingAfter))
	res, err := db.Exec(
		`UPDATE proposals
		 SET state = CASE
		       WHEN status = 'approved' THEN 'approved'
		       WHEN voting_ends_at IS NULL OR voting_ends_at = '' THEN 'awaiting_admin'
		       ELSE 'voting' END,
		     updated_at = ?
		 WHERE state = 'applying' AND updated_at < ?`,
		clock.Now(), cutoff,
	)
	if err != nil {
		log.Printf("proposal sweep: recover stuck applies: %v", err)
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		log.Printf("proposal sweep: handed back %d apply claim(s) left by an interrupted request", n)
	}
}

// applyIncomplete records a write that failed after the change it was meant
// to describe already landed — a merge that is in git, a member already
// promoted. SQLite cannot roll git back and this does not try to. What it
// must not do is go quiet: the divergence that follows is invisible from both
// sides, with `proposals` still saying approved or open while the charter
// reads amended, and an admin's next apply merging a branch that is already
// in.
//
// So it is loud in the log and leaves an audit entry an operator can search
// for, carrying the proposal and the commit the row does not.
func applyIncomplete(db *database.DB, proposalID, sha, step string, cause error) {
	merge := ""
	if sha != "" {
		merge = " (merge " + sha + ")"
	}
	log.Printf("proposal %s: %s failed after the change landed%s; the governance record and the proposal row now disagree: %v",
		proposalID, step, merge, cause)
	detail, err := json.Marshal(map[string]string{"step": step, "git_sha": sha, "error": cause.Error()})
	if err != nil {
		detail = []byte("{}")
	}
	auth.LogAuditEvent(db, "", "proposal.apply_incomplete", "proposal", proposalID, string(detail), "")
}

// ensureAmendmentBranch makes sure the branch an amendment merges from is
// there before anything tries to merge it.
//
// A rebuilt repo has `main` and nothing else (docs/adr/084): `Repair` writes
// what the `governance_docs` rows attest to, and a pending amendment's
// proposed text has no row — it lives in `proposals.proposed_body`, which is
// canonical all the same (docs/adr/011). So a patch restored from its
// database alone held decisions its members had taken and could never enact,
// and the button that was supposed to enact them answered with a git error
// about a ref. The text was never lost; only the mirror of it was, and the
// mirror is the derived half.
//
// A branch that is still there is used as it is. This creates an absence and
// overwrites nothing.
func ensureAmendmentBranch(dataDir, nodeID, branch, targetDoc, proposedBody string) error {
	if branch == "" || targetDoc == "" {
		return nil
	}
	created, err := governance.EnsureBranch(dataDir, nodeID, branch, targetDoc, proposedBody)
	if err != nil {
		return err
	}
	if created {
		log.Printf("governance: reconstructed branch %s for node %s from the proposal's canonical text", branch, nodeID)
	}
	return nil
}

// applyFailureMessage is what a person sees when making a decision official
// does not work. The Go error goes to the log, where somebody can act on it;
// what reaches the admin says what state their patch is in and what to do
// next, because "branch amendment-01a0a26e not found: reference not found"
// is the app talking to itself in front of them.
const applyFailureMessage = "This change could not be written to the patch's governance record, so nothing has changed yet. The decision still stands and you can try again. If it keeps failing, your instance admin can run the governance repair (patchwork -repair-governance) with the server stopped."

// notifyProposalApplied tells the patch a proposal is now in effect.
func notifyProposalApplied(db *database.DB, nodeID, proposalID, actorID string) {
	var nodeSlug, nodeName, proposalTitle string
	// Best effort: a missing name only makes the notification plainer.
	_ = db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&nodeSlug, &nodeName)
	_ = db.QueryRow("SELECT title FROM proposals WHERE id = ?", proposalID).Scan(&proposalTitle)
	notify(notifications.Event{
		Type:     notifications.ProposalApplied,
		NodeID:   nodeID,
		NodeSlug: nodeSlug,
		NodeName: nodeName,
		ActorID:  actorID,
		EntityID: proposalID,
		Title:    "Change applied: " + proposalTitle,
		Body:     "This proposal is now in effect.",
		Link:     weblink.Proposal(nodeSlug, proposalID),
	})
}
