package handler

import (
	"encoding/json"
	"log"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// resolveProposal tallies an open proposal and finalizes it: status update,
// amendment auto-apply, audit event, AP broadcast. Returns the new status
// ("approved" or "rejected"), or "" when the proposal stayed open (not open
// to begin with, or quorum not met). Callers decide when resolution is due —
// the voting window expiring, or unanimous turnout closing it early
// (docs/adr/2026-12-03-a-vote-everyone-answered-the-same-way-is-decided.md).
func resolveProposal(db *database.DB, proposalID string) string {
	// A sense check is `open` with a clock and is never resolved, lapsed or
	// closed early: nothing was put to a vote. Only closeSenseCheck ends one
	// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md). Every
	// caller (the sweep, a read after the window, a ballot) comes through here.
	if isSenseCheck(db, proposalID) {
		return ""
	}
	var p model.Proposal
	var votingEndsAt string
	var seatsContested int
	err := db.QueryRow(
		`SELECT id, node_id, author_id, title, status, proposal_type, COALESCE(target_doc,''), COALESCE(proposed_title,''), COALESCE(proposed_branch,''), COALESCE(proposed_body,''), COALESCE(target_user_id,''), COALESCE(voting_ends_at,''), COALESCE(seats_contested,0)
		 FROM proposals WHERE id = ?`, proposalID,
	).Scan(&p.ID, &p.NodeID, &p.AuthorID, &p.Title, &p.Status, &p.ProposalType, &p.TargetDoc, &p.ProposedTitle, &p.ProposedBranch, &p.ProposedBody, &p.TargetUserID, &votingEndsAt, &seatsContested)
	if err != nil || p.Status != "open" {
		return ""
	}

	// An election is resolveElection's, and only its (docs/adr/051): a
	// contest is settled by seating a council, not by a majority over a
	// question, and its ballots are not in `votes` at all. The sweep has
	// always split them; the read path never did, so a reader arriving
	// between an election's deadline and the next hourly pass could run it
	// through the ordinary tally. Nothing carried it there, and now that a
	// resolution tells the whole patch what it decided, nothing may.
	if seatsContested > 0 {
		return ""
	}

	// Tally votes for resolution.
	approveCount, rejectCount, abstainCount, err := tallyProposalE(db, proposalID)
	if err != nil {
		log.Printf("proposal %s: tally failed: %v", proposalID, err)
		return ""
	}

	// The rules this vote is judged by are the ones it opened with, not the
	// node's current ones (docs/adr/047).
	gc, err := votingTerms(db, proposalID, p.NodeID)
	if err != nil {
		log.Printf("proposal %s: load voting terms: %v", proposalID, err)
		return ""
	}

	// An advisory vote resolves nothing (docs/adr/092). Its window closing
	// hands the proposal back to the maintainer with the tally attached; the
	// only things that end it are an admin's approve or decline. Idempotent:
	// a second sweep finds the state already moved.
	if gc.DecisionMethod == "admin" {
		if _, err := db.Exec(`UPDATE proposals SET state = 'awaiting_admin', updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		         WHERE id = ? AND state = 'voting'`, proposalID); err != nil {
			log.Printf("proposal %s: return advisory vote to admin: %v", proposalID, err)
		}
		return ""
	}

	// ...except amendment_auto_apply, which is read live further down: it
	// decides what happens after a vote, not who wins it, and switching it
	// off has to stop in-flight amendments from applying themselves.
	var liveGC model.GovernanceConfig
	var liveGCJSON string
	if err := db.QueryRow("SELECT COALESCE(governance_config,'{}') FROM nodes WHERE id = ?", p.NodeID).Scan(&liveGCJSON); err != nil {
		log.Printf("proposal %s: load live governance config: %v", proposalID, err)
		return ""
	}
	if err := json.Unmarshal([]byte(liveGCJSON), &liveGC); err != nil {
		log.Printf("proposal %s: parse live governance config: %v", proposalID, err)
		return ""
	}

	// Quorum check. The denominator is the electorate — the same set the vote
	// gate admits and the proposal page displays (docs/adr/044).
	recused, err := recusedSubject(db, p.NodeID, gc, p.TargetUserID)
	if err != nil {
		log.Printf("proposal %s: compute recused subject: %v", proposalID, err)
		return ""
	}
	eligibleCount, _, err := eligibleVotersExcept(db, p.NodeID, gc, recused)
	if err != nil {
		log.Printf("proposal %s: count eligible voters: %v", proposalID, err)
		return ""
	}
	totalVotes := approveCount + rejectCount + abstainCount
	quorumMet := quorumReached(gc, totalVotes, eligibleCount)
	if !quorumMet {
		// Under quorum while the window runs: leave open, votes may still
		// come. Under quorum once it has closed: the proposal lapses
		// (docs/adr/097). It used to stay open here forever — the list said
		// "voting", the vote endpoint said "voting period has ended", and
		// nothing told anybody. On the Formal defaults that was a new
		// co-op's first proposal, since tenure keeps most joiners out of
		// the electorate for a month.
		if windowClosed(votingEndsAt) {
			if lapseProposal(db, p, totalVotes) {
				// A vote that decided nothing never keeps anybody out.
				settleRemoval(db, proposalID, false)
				broadcastResolution(db, p.NodeID, proposalID, "lapsed", approveCount, rejectCount, abstainCount)
			}
			return "lapsed"
		}
		return ""
	}

	passed := thresholdMet(effectiveThreshold(gc, p.ProposalType), approveCount, rejectCount)

	newStatus := "rejected"
	if passed {
		newStatus = "approved"
	}

	// Update status and state together. `state` is what the proposal page
	// renders from (migration 016) — moving only `status` left a resolved
	// proposal still showing an open vote. 'approved' is a resting state:
	// the community decided, an admin still makes it official, which is the
	// approved → in_effect step the state machine describes.
	//
	// `AND status = 'open'` makes this the one write that settles the vote,
	// the way lapseProposal's does: three paths call resolveProposal (the
	// sweep, a read after the window, the ballot that completes a unanimous
	// turnout) and two of them
	// can arrive at once. Whoever loses the race stops here rather than
	// re-resolving a settled proposal and telling everybody a second time.
	res, updErr := db.Exec("UPDATE proposals SET status = ?, state = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ? AND status = 'open'", newStatus, newStatus, proposalID)
	if updErr != nil {
		log.Printf("proposal %s: resolve failed: %v", proposalID, updErr)
		return ""
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ""
	}

	// A ratified nomination takes effect on approval (docs/adr/051). There is
	// no admin "apply" step: the community ratifying is the whole decision,
	// and leaving it to an admin afterwards would be a veto over the
	// ratification the admins themselves asked for.
	// A removal is the other proposal about a person, and settles itself
	// the same way: carried, it applies; anything else lifts an interim ban
	// (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
	_, isRemoval := loadRemoval(db, proposalID)
	if isRemoval {
		settleRemoval(db, proposalID, newStatus == "approved")
	}

	if newStatus == "approved" && p.ProposalType == "membership" && p.TargetUserID != "" && !isRemoval {
		ratifyNomination(db, proposalID, p.NodeID, p.TargetUserID, "")
		now := clock.Now()
		// The promotion has already happened by here, so a failure to record
		// it leaves a new admin whose proposal still reads as merely
		// approved. Nothing can undo the promotion; the divergence gets said
		// out loud instead.
		if err := settleApplied(db, proposalID, "", "", now); err != nil {
			applyIncomplete(db, proposalID, "", "ratified nomination settle", err)
		}
	}

	// Auto-apply amendment if approved and configured
	// liveGC, not gc: the auto-apply switch is a safety valve and takes effect
	// the moment it is flipped, including for votes already running
	// (docs/adr/047).
	if newStatus == "approved" && p.ProposalType == "amendment" && p.TargetDoc != "" && liveGC.AmendmentAutoApply {
		branch := p.ProposedBranch
		if branch != "" {
			// The branch may be gone — a repo rebuilt from the database
			// carries `main` and nothing else (docs/adr/084). The proposed
			// text is not gone, so re-derive the branch from it rather than
			// fail an amendment the members carried.
			mergeErr := ensureAmendmentBranch(governance.GetDataDir(), p.NodeID, branch, p.TargetDoc, p.ProposedBody)
			var sha string
			if mergeErr == nil {
				sha, mergeErr = governance.MergeBranch(governance.GetDataDir(), p.NodeID, branch, "Patchwork System", "system@patchwork.local")
			}
			if mergeErr != nil {
				// The vote still carried; it is now an approved proposal
				// waiting on an admin, and the notice below says so. Loud in
				// the log, because an auto-apply patch is not expecting one.
				log.Printf("proposal %s: auto-apply merge failed, left approved for an admin: %v", proposalID, mergeErr)
			}
			if mergeErr == nil {
				// Same post-merge DB syncs as the manual ApplyProposal path
				// (docs/adr/011): rules to governance config, markdown docs
				// to governance_docs. Neither can be rolled back once the
				// merge is in, so a failure here is recorded rather than
				// returned — the charter moved and somebody has to be able
				// to find out that the mirror of it didn't.
				if p.TargetDoc == "governance-rules.json" || p.TargetDoc == "Governance Rules" {
					// No actor: resolution is the clock, not a person, so the
					// notice reaches everyone including the proposal's author.
					if err := syncRulesAndNotify(db, governance.GetDataDir(), p.NodeID, "", proposalID); err != nil {
						applyIncomplete(db, proposalID, sha, "rules sync", err)
					}
				}
				if err := syncLiningToDB(db, p.NodeID, p.TargetDoc, p.ProposedTitle, p.AuthorID); err != nil {
					applyIncomplete(db, proposalID, sha, "charter mirror", err)
				}
				// The merge already happened, so there is nothing left for an
				// admin to make official — skip 'approved' and land where the
				// manual apply path lands. applied_by stays NULL: no person
				// applied this one.
				now := clock.Now()
				if err := settleApplied(db, proposalID, sha, "", now); err != nil {
					applyIncomplete(db, proposalID, sha, "settle", err)
				}
			}
		}
	}

	auth.LogAuditEventJSON(db, "", "proposal.resolved", "proposal", proposalID,
		map[string]any{
			"result":     newStatus,
			"approve":    approveCount,
			"reject":     rejectCount,
			"abstain":    abstainCount,
			"quorum_met": true,
		}, "")

	notifyProposalResolved(db, p, newStatus)

	broadcastResolution(db, p.NodeID, proposalID, newStatus, approveCount, rejectCount, abstainCount)

	return newStatus
}

// broadcastResolution tells a patch's remote followers a proposal closed, and
// how, wherever its record is public. Every way a vote closes goes through
// here: a lapse used to return before the broadcast, so a remote follower
// sent the Create for a proposal was never told it ended and it stayed open
// for ever on the other quilt (F-081). A lapse goes out as "lapsed" rather
// than "rejected", because nobody rejected it (docs/adr/097).
func broadcastResolution(db *database.DB, nodeID, proposalID, result string, approveCount, rejectCount, abstainCount int) {
	go func() {
		if !proposalFederates(db, nodeID, proposalID) {
			return
		}
		resolveActivity := ap.ProposalResolvedActivity(
			ap.ProposalAPID(ap.GetDomain(), proposalID),
			ap.NodeAPID(ap.GetDomain(), nodeID),
			result, approveCount, rejectCount, abstainCount,
		)
		if err := ap.BroadcastToFollowers(db, "node", nodeID, resolveActivity); err != nil {
			log.Printf("proposal %s: broadcast %s resolution: %v", proposalID, result, err)
		}
	}()
}

// notifyProposalResolved tells a patch's members what their own vote decided.
//
// A vote that carried told nobody at all. On the Formal template, which ships
// `amendment_auto_apply: false`, that is the whole failure: the proposal is
// stamped approved, the Record files it under what the patch has settled, and
// the rule does not change until an admin applies it — and the admin is
// exactly the person nobody informed. So the notice says which of the two
// happened, in its own words, rather than announcing an outcome and letting
// people assume the change landed with it.
//
// One notice per resolution, to the members (docs/adr/093: the obligation a
// member took on is that proposals are decided in their name, and admins hold
// the further duty inside the same patch). An admin-only second notice was
// the obvious alternative and would have reached every admin twice for one
// decision, which is how people learn to read neither.
//
// No actor: the clock and the electorate settled it, not whoever happened to
// be on the page, so the notice reaches everyone including the last voter.
func notifyProposalResolved(db *database.DB, p model.Proposal, outcome string) {
	var slug, name string
	if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", p.NodeID).Scan(&slug, &name); err != nil {
		log.Printf("proposal %s: read node for resolution notice: %v", p.ID, err)
	}

	event := notifications.Event{
		NodeID:   p.NodeID,
		NodeSlug: slug,
		NodeName: name,
		EntityID: p.ID,
		Link:     weblink.Proposal(slug, p.ID),
	}

	if outcome != "approved" {
		event.Type = notifications.ProposalRejected
		event.Title = "Not carried: " + p.Title
		event.Body = "Voting closed and the proposal did not carry."
		notify(event)
		return
	}

	// Which of the two approved endings this is, read back from the row the
	// steps above just wrote rather than re-deriving it: a ratified
	// nomination and an auto-applied amendment both land in_effect, and
	// everything else is waiting on somebody.
	var state string
	if err := db.QueryRow("SELECT COALESCE(state,'') FROM proposals WHERE id = ?", p.ID).Scan(&state); err != nil {
		log.Printf("proposal %s: read state for resolution notice: %v", p.ID, err)
	}
	if state == "in_effect" {
		event.Type = notifications.ProposalApplied
		event.Title = "Carried and in effect: " + p.Title
		event.Body = "Voting closed and the proposal carried. The change is in effect."
		notify(event)
		return
	}

	// ProposalApproved has sat registered and unsent since the registry was
	// written. This is the case it was for, and it is not the same case as
	// ProposalApplied: saying "applied" here would tell a patch its rule had
	// changed while the rule sat exactly as it was.
	event.Type = notifications.ProposalApproved
	event.Title = "Carried: " + p.Title
	event.Body = "Voting closed and the proposal carried. It is not in effect yet — an admin of this patch has to apply it. Until then nothing has changed."
	notify(event)
}
