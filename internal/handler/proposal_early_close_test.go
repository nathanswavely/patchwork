package handler_test

import (
	"net/http"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// A vote everyone answered the same way is decided
// (docs/adr/2026-12-03-a-vote-everyone-answered-the-same-way-is-decided.md).
//
// The sweep rig is four eligible voters on a majority patch with a 72-hour
// window still running, so anything that closes here closed early.

func voteAll(t *testing.T, rig sweepRig, values ...string) {
	t.Helper()
	for i, v := range values {
		if code := castVote(t, rig.db, rig.proposalID, rig.tokens[i], v); code != http.StatusOK {
			t.Fatalf("voter %d casting %s: %d", i, v, code)
		}
	}
}

// The case that asked for this: everybody approved, and the page said three
// days left. The last ballot closes it, and not one ballot sooner.
func TestEarlyClose_EveryoneApproves(t *testing.T) {
	rig := newSweepRig(t, "ec-all", 0)
	voteAll(t, rig, "approve", "approve", "approve")
	if status, _ := rig.statusAndState(t); status != "open" {
		t.Fatalf("closed with a voter outstanding: %q", status)
	}
	if code := castVote(t, rig.db, rig.proposalID, rig.tokens[3], "approve"); code != http.StatusOK {
		t.Fatalf("last vote: %d", code)
	}
	if status, state := rig.statusAndState(t); status != "approved" || state != "approved" {
		t.Errorf("after everyone approved: %q/%q, want approved/approved", status, state)
	}
}

// An abstention is a ballot cast, not a placeholder for one.
func TestEarlyClose_AnAbstentionIsABallot(t *testing.T) {
	rig := newSweepRig(t, "ec-abstain", 0)
	voteAll(t, rig, "approve", "approve", "approve", "abstain")
	if status, _ := rig.statusAndState(t); status != "approved" {
		t.Errorf("three approvals and an abstention: %q, want approved", status)
	}
}

// Everyone abstaining is everyone having voted, and nobody supported it.
func TestEarlyClose_EveryoneAbstainsAndItFails(t *testing.T) {
	rig := newSweepRig(t, "ec-noone", 0)
	voteAll(t, rig, "abstain", "abstain", "abstain", "abstain")
	if status, _ := rig.statusAndState(t); status != "rejected" {
		t.Errorf("everyone abstained: %q, want rejected", status)
	}
}

// Everyone rejecting closes it the other way.
func TestEarlyClose_EveryoneRejects(t *testing.T) {
	rig := newSweepRig(t, "ec-rej", 0)
	voteAll(t, rig, "reject", "reject", "abstain", "reject")
	if status, _ := rig.statusAndState(t); status != "rejected" {
		t.Errorf("everyone rejected or abstained: %q, want rejected", status)
	}
}

// A split keeps the window open even at full turnout: the minority may yet
// win somebody over. Their changing their mind is what closes it.
func TestEarlyClose_ASplitStaysOpen(t *testing.T) {
	rig := newSweepRig(t, "ec-split", 0)
	voteAll(t, rig, "approve", "approve", "approve", "reject")
	if status, _ := rig.statusAndState(t); status != "open" {
		t.Fatalf("a split vote closed early: %q", status)
	}
	if code := castVote(t, rig.db, rig.proposalID, rig.tokens[3], "approve"); code != http.StatusOK {
		t.Fatalf("change of mind: %d", code)
	}
	if status, _ := rig.statusAndState(t); status != "approved" {
		t.Errorf("after the dissenter came round: %q, want approved", status)
	}
}

// The maintainer decides on an admin patch (docs/adr/092), so a unanimous
// advisory tally settles nothing early.
func TestEarlyClose_NeverOnAnAdvisoryVote(t *testing.T) {
	rig := newSweepRig(t, "ec-adv", 0)
	if _, err := rig.db.Exec(`UPDATE nodes SET governance_config = '{"decision_method":"admin","quorum_percent":0,"default_vote_duration_hours":72,"min_voting_tenure_days":0}' WHERE id = ?`, rig.nodeID); err != nil {
		t.Fatal(err)
	}
	voteAll(t, rig, "approve", "approve", "approve", "approve")
	handler.SweepProposals(rig.db)
	if status, state := rig.statusAndState(t); status != "open" || state != "voting" {
		t.Errorf("advisory vote moved on unanimous turnout: %q/%q", status, state)
	}
}

// A vote can become unanimous without a ballot: the one person still to
// vote leaves. Nobody votes again, so the sweep is what notices.
func TestEarlyClose_TheSweepClosesAVoteCompletedByALeaving(t *testing.T) {
	rig := newSweepRig(t, "ec-leave", 0)
	voteAll(t, rig, "approve", "approve", "approve")
	if _, err := rig.db.Exec(`UPDATE memberships SET status = 'left' WHERE user_id = ? AND node_id = ?`, rig.userIDs[3], rig.nodeID); err != nil {
		t.Fatal(err)
	}
	if status, _ := rig.statusAndState(t); status != "open" {
		t.Fatalf("closed before the sweep ran: %q", status)
	}
	handler.SweepProposals(rig.db)
	if status, _ := rig.statusAndState(t); status != "approved" {
		t.Errorf("after the sweep: %q, want approved", status)
	}
}

// The sweep leaves a running vote alone while somebody has yet to vote.
func TestEarlyClose_TheSweepWaitsForEveryone(t *testing.T) {
	rig := newSweepRig(t, "ec-wait", 0)
	voteAll(t, rig, "approve", "approve", "approve")
	handler.SweepProposals(rig.db)
	if status, _ := rig.statusAndState(t); status != "open" {
		t.Errorf("sweep closed a vote with a voter outstanding: %q", status)
	}
}

// The page warns the voter whose ballot would close it, and names which
// ballots would. Everybody else gets the rule and no warning.
func TestEarlyClose_ThePageSaysWhichBallotCloses(t *testing.T) {
	rig := newSweepRig(t, "ec-page", 0)
	openGovernanceRecord(t, rig.db, rig.nodeID)
	voteAll(t, rig, "approve", "approve", "approve")

	read := func(token string) map[string]interface{} {
		t.Helper()
		r := authedRequest("GET", "/api/v1/proposals/"+rig.proposalID, nil, token)
		w := servePublicMux(t, "GET", "/api/v1/proposals/{id}", handler.GetProposal(rig.db), r)
		if w.Code != http.StatusOK {
			t.Fatalf("get: %d %s", w.Code, w.Body.String())
		}
		return decodeJSON(t, w)
	}
	ballots := func(p map[string]interface{}) []string {
		var out []string
		for _, v := range p["closing_ballots"].([]interface{}) {
			out = append(out, v.(string))
		}
		return out
	}

	last := read(rig.tokens[3])
	if last["closes_on_turnout"] != true {
		t.Errorf("closes_on_turnout: %v, want true", last["closes_on_turnout"])
	}
	if got := ballots(last); len(got) != 2 || got[0] != "approve" || got[1] != "abstain" {
		t.Errorf("last voter's closing ballots: %v, want [approve abstain]", got)
	}

	// A voter who has already voted: changing their ballot closes nothing,
	// because somebody has still to vote.
	if got := ballots(read(rig.tokens[0])); len(got) != 0 {
		t.Errorf("an early voter's closing ballots: %v, want none", got)
	}
}

// A sole voter's abstention closes the vote too. ADR 041 held it open as
// "not deciding yet"; a person who abstained has decided to abstain.
func TestEarlyClose_ASoleVotersAbstentionCloses(t *testing.T) {
	rig := newSweepRig(t, "ec-sole", 0)
	for _, id := range rig.userIDs[1:] {
		if _, err := rig.db.Exec(`UPDATE memberships SET role = 'follower' WHERE user_id = ? AND node_id = ?`, id, rig.nodeID); err != nil {
			t.Fatal(err)
		}
	}
	voteAll(t, rig, "abstain")
	if status, _ := rig.statusAndState(t); status != "rejected" {
		t.Errorf("sole voter abstained: %q, want rejected", status)
	}
}
