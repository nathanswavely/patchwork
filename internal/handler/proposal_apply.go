package handler

import (
	"errors"
	"log"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/model"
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
