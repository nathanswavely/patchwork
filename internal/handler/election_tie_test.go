package handler

import "testing"

func TestElectionTieAtNamesWhoIsTiedForTheLastSeat(t *testing.T) {
	cv := func(name string, approvals int) candidateView {
		return candidateView{DisplayName: name, Approvals: approvals}
	}
	names := func(in []candidateView) []string {
		var out []string
		for _, c := range in {
			out = append(out, c.DisplayName)
		}
		return out
	}

	got := names(electionTieAt([]candidateView{cv("A", 5), cv("B", 3), cv("C", 3)}, 2))
	if len(got) != 2 || got[0] != "B" || got[1] != "C" {
		t.Errorf("B and C are tied for the second chair, got %v", got)
	}
	if electionTieAt([]candidateView{cv("A", 5), cv("B", 4), cv("C", 3)}, 2) != nil {
		t.Error("no tie when the last seat is clear")
	}
	if electionTieAt([]candidateView{cv("A", 5), cv("B", 3), cv("C", 3)}, 1) != nil {
		t.Error("a tie below the last seat decides nothing")
	}
	if electionTieAt([]candidateView{cv("A", 3), cv("B", 3)}, 2) != nil {
		t.Error("everyone seated, nothing to break")
	}
	if electionTieAt([]candidateView{cv("A", 2), cv("B", 0), cv("C", 0)}, 2) != nil {
		t.Error("a tie on zero approvals seats nobody, so it is not a tie-break")
	}
}

// Once a contest has resolved, who was seated is stored and the live tally
// is not: it moves when a voter leaves. The payload names a tie only while
// voting is open, so the page can never point at somebody other than the
// person holding the seat.
func TestElectionTieNamesIsSilentOnceTheContestIsClosed(t *testing.T) {
	cands := []candidateView{{DisplayName: "Bea", Approvals: 2}, {DisplayName: "Ada", Approvals: 2}}
	if got := electionTieNames(nil, "", "", 1, false, cands); got != nil {
		t.Errorf("a closed contest must name no tie, got %v", got)
	}
	if got := electionTieNames(nil, "", "", 0, true, cands); got != nil {
		t.Errorf("a proposal that is not an election must name no tie, got %v", got)
	}
}
