package handler

import (
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// A vote everyone has answered the same way is decided
// (docs/adr/2026-12-03-a-vote-everyone-answered-the-same-way-is-decided.md).
//
// The window holds space for people who have not voted yet and for a minority
// to win somebody over. Once every eligible voter has a ballot in and nobody
// approved while somebody else rejected, neither is left: the only thing a running clock
// still protects is somebody changing their own mind, and the page tells
// them before the last ballot that it will close the vote. So the last
// ballot closes it. This generalizes ADR 041's sole-voter close, which is
// the case of an electorate of one.
//
// An abstention is a ballot cast, not a placeholder for one. ADR 041 read it
// as "not deciding yet" and left the window open behind it; a person who has
// not decided has not voted, and one who abstained has. So everyone
// abstaining but one approver closes, and so does everyone abstaining: in
// both the tally then decides it exactly as the clock would have, and a vote
// nobody supported does not pass.

// closesEarly says whether a proposal's terms let it close on unanimous
// turnout. Never on an advisory vote (docs/adr/092), where the voters are not
// who decides, and never on an election, whose approval ballots over a slate
// live in another table and have no "same way" to agree on.
func closesEarly(gc model.GovernanceConfig, seatsContested int) bool {
	return gc.DecisionMethod != "admin" && seatsContested == 0
}

// countedBallots is every ballot the tally credits, by voter. The same
// predicate tallyProposal counts with (countedBallot), so the early close
// never sees a ballot the resolution would not.
func countedBallots(db *database.DB, proposalID string) map[string]string {
	rows, err := db.Query(
		`SELECT v.user_id, v.value
		 FROM votes v
		 JOIN proposals p ON p.id = v.proposal_id
		 JOIN memberships m ON m.user_id = v.user_id AND m.node_id = p.node_id
		 WHERE v.proposal_id = ? AND `+countedBallot, proposalID)
	if err != nil {
		return nil
	}
	defer func() { _ = rows.Close() }()
	ballots := map[string]string{}
	for rows.Next() {
		var id, value string
		if rows.Scan(&id, &value) == nil {
			ballots[id] = value
		}
	}
	return ballots
}

// unanimousTurnout is the rule itself, kept free of the database so the
// page's "your ballot closes this vote" and the close agree by construction:
// every member of the electorate has a ballot, and the ballots are not split
// between approve and reject.
//
// Agreement is read over every counted ballot, not only the electorate's.
// A ballot can outlive its caster's place in the electorate (a patch growing
// past its own tenure bar, docs/adr/098) and still be counted, and a vote
// with a counted reject in it is not one everybody answered the same way.
func unanimousTurnout(electorate []string, ballots map[string]string) bool {
	if len(electorate) == 0 {
		return false
	}
	for _, id := range electorate {
		if _, voted := ballots[id]; !voted {
			return false
		}
	}
	var approve, reject bool
	for _, v := range ballots {
		switch v {
		case "approve":
			approve = true
		case "reject":
			reject = true
		}
	}
	return !(approve && reject)
}

// settledByTurnout reads the electorate and the ballots and applies
// unanimousTurnout. The electorate is the vote's own (docs/adr/044, 047):
// its frozen terms, less a recused subject.
func settledByTurnout(db *database.DB, proposalID, nodeID string, gc model.GovernanceConfig, recused string) bool {
	electorate, err := electorateUserIDs(db, nodeID, gc, recused)
	if err != nil {
		return false
	}
	return unanimousTurnout(electorate, countedBallots(db, proposalID))
}

// closingBallots names the ballots that would close this vote if this viewer
// cast them now, given everybody else's. Empty when no ballot of theirs
// would, which is every case but the last one outstanding (or the one whose
// own ballot is the disagreement). The page warns before the click rather
// than explaining after it, since after it there is no vote left to change.
func closingBallots(db *database.DB, proposalID, nodeID, viewerID string, gc model.GovernanceConfig, recused string) []string {
	out := []string{}
	if viewerID == "" {
		return out
	}
	electorate, err := electorateUserIDs(db, nodeID, gc, recused)
	if err != nil {
		return out
	}
	ballots := countedBallots(db, proposalID)
	for _, v := range []string{"approve", "reject", "abstain"} {
		trial := make(map[string]string, len(ballots)+1)
		for id, b := range ballots {
			trial[id] = b
		}
		trial[viewerID] = v
		if unanimousTurnout(electorate, trial) {
			out = append(out, v)
		}
	}
	return out
}
