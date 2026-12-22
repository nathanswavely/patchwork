package handler

import (
	"log"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// A window that closes settles something (docs/adr/097).
//
// A proposal's vote has a clock, and the clock is what ends it — not the
// next person to open the page. Elections had a sweep from the day they
// existed (docs/adr/051); ordinary proposals resolved only when somebody
// read them after the deadline, so a list said "voting" about a vote that
// had ended, and the resolved notice reached people at whatever hour a
// reader happened by. This is the sweep the proposals were missing, run
// from the same hourly loop as the election one.

// SweepProposals resolves every ordinary proposal whose voting window has
// closed, then every one still running that unanimous turnout has already
// decided. Elections are the other sweep's; advisory votes land back on the
// maintainer here exactly as they would on a read (docs/adr/092).
func SweepProposals(db *database.DB) {
	// A sense check is closed by its clock and by nothing else; the two
	// passes below are told apart from it by `sense_check = 0` as well as by
	// state (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
	sweepSenseChecks(db)

	now := clock.Now()
	rows, err := db.Query(`SELECT p.id FROM proposals p
	                       JOIN nodes n ON n.id = p.node_id
	                       WHERE p.status = 'open'
	                         AND COALESCE(p.state, 'voting') = 'voting'
	                         AND COALESCE(p.seats_contested, 0) = 0
	                         AND p.sense_check = 0
	                         AND p.voting_ends_at IS NOT NULL AND p.voting_ends_at <= ?
	                         AND n.status IN ('active', 'unclaimed') AND n.removed_at IS NULL`, now)
	if err != nil {
		log.Printf("proposal sweep: %v", err)
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()

	for _, id := range ids {
		resolveProposal(db, id)
	}

	recoverStuckApplies(db)
	sweepUnanimousTurnout(db)
}

// sweepUnanimousTurnout closes the running votes that are already decided
// (docs/adr/2026-12-03-a-vote-everyone-answered-the-same-way-is-decided.md).
// A ballot closes one as it lands, but a vote can reach unanimous turnout
// without a ballot: the one person yet to vote leaves, or is made a follower.
// And proposals that were unanimous before this rule existed close on the
// first sweep after it ships rather than waiting out their clocks.
func sweepUnanimousTurnout(db *database.DB) {
	rows, err := db.Query(`SELECT p.id, p.node_id, COALESCE(p.target_user_id,'') FROM proposals p
	                       JOIN nodes n ON n.id = p.node_id
	                       WHERE p.status = 'open'
	                         AND COALESCE(p.state, 'voting') = 'voting'
	                         AND COALESCE(p.seats_contested, 0) = 0
	                         AND p.sense_check = 0
	                         AND EXISTS (SELECT 1 FROM votes v WHERE v.proposal_id = p.id)
	                         AND n.status IN ('active', 'unclaimed') AND n.removed_at IS NULL`)
	if err != nil {
		log.Printf("proposal turnout sweep: %v", err)
		return
	}
	type open struct{ id, nodeID, target string }
	var props []open
	for rows.Next() {
		var o open
		if rows.Scan(&o.id, &o.nodeID, &o.target) == nil {
			props = append(props, o)
		}
	}
	_ = rows.Close()

	for _, o := range props {
		gc, err := votingTerms(db, o.id, o.nodeID)
		if err != nil {
			continue
		}
		if !closesEarly(gc, 0) {
			continue
		}
		recused, err := recusedSubject(db, o.nodeID, gc, o.target)
		if err != nil {
			continue
		}
		if settledByTurnout(db, o.id, o.nodeID, gc, recused) {
			resolveProposal(db, o.id)
		}
	}
}

// windowClosed says whether a voting window has run out. Both layouts the
// column has ever been written in are read, because the creation path and
// the sweep have not always agreed on one.
func windowClosed(votingEndsAt string) bool {
	if votingEndsAt == "" {
		return false
	}
	ends, err := clock.Parse(votingEndsAt)
	return err == nil && time.Now().UTC().After(ends)
}

// lapseProposal closes a vote whose window ran out under quorum. Nobody
// decided anything, so it is neither approved nor rejected in the way the
// word means: the status is the schema's terminal "no" (docs/adr/097
// keeps the CHECK constraint as it is), the state says what actually
// happened, and the record and the notice both say "not decided" rather
// than "failed". Idempotent: the WHERE refuses a proposal already moved.
// Reports whether this call was the one that lapsed it, so the caller tells
// remote followers once and only for a lapse that happened.
func lapseProposal(db *database.DB, p model.Proposal, votes int) bool {
	now := clock.Now()
	res, err := db.Exec(`UPDATE proposals SET status = 'rejected', state = 'lapsed', updated_at = ?
	                     WHERE id = ? AND status = 'open'`, now, p.ID)
	if err != nil {
		log.Printf("proposal %s: lapse failed: %v", p.ID, err)
		return false
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false
	}

	var slug, name string
	if err := db.QueryRow(`SELECT slug, name FROM nodes WHERE id = ?`, p.NodeID).Scan(&slug, &name); err != nil {
		log.Printf("proposal sweep: lookup node %s: %v", p.NodeID, err)
	}

	// No actor: the clock closed it, not a person.
	auth.LogAuditEventJSON(db, "", "proposal.lapsed", "proposal", p.ID,
		map[string]any{"node_id": p.NodeID, "votes": votes}, "")
	notify(notifications.Event{
		Type:     notifications.ProposalRejected,
		NodeID:   p.NodeID,
		NodeSlug: slug,
		NodeName: name,
		EntityID: p.ID,
		Title:    "Not decided: " + p.Title,
		Body:     "Voting ended without reaching quorum. The proposal lapsed; nobody decided it either way.",
		Link:     weblink.Proposal(slug, p.ID),
	})
	log.Printf("proposal %s in %s lapsed: quorum unmet at close (%d votes)", p.ID, slug, votes)
	return true
}
