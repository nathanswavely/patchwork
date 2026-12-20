package handler_test

import (
	"net/http"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// An election is settled in one write
// (docs/adr/2026-12-11-an-election-is-settled-in-one-write.md).
//
// Seating a council was a run of separate statements with their errors
// discarded, and so was replacing a ballot. These tests make one statement in
// the middle fail and then look at everything the statements before it would
// have changed. The failure is a trigger that aborts the write, which is the
// nearest a test gets to a full disk or a busy database without mocking the
// thing under test.

// failWritesTo makes one kind of write abort until the returned func is
// called. `when` is the trigger's event, e.g. "UPDATE OF seated ON
// election_candidates" or "INSERT ON election_ballots".
func failWritesTo(t *testing.T, db *database.DB, name, when string) (restore func()) {
	t.Helper()
	if _, err := db.Exec(`CREATE TRIGGER ` + name + ` BEFORE ` + when + `
	                      BEGIN SELECT RAISE(ABORT, 'injected failure'); END`); err != nil {
		t.Fatalf("install the failing trigger: %v", err)
	}
	return func() {
		t.Helper()
		if _, err := db.Exec(`DROP TRIGGER ` + name); err != nil {
			t.Fatalf("remove the failing trigger: %v", err)
		}
	}
}

func proposalStatus(t *testing.T, db *database.DB, id string) (status, state string) {
	t.Helper()
	if err := db.QueryRow(`SELECT status, COALESCE(state,'') FROM proposals WHERE id = ?`, id).Scan(&status, &state); err != nil {
		t.Fatalf("read the contest: %v", err)
	}
	return status, state
}

func approvalsBy(t *testing.T, db *database.DB, contestID, voterID string) []string {
	t.Helper()
	rows, err := db.Query(`SELECT candidate_id FROM election_ballots
	                       WHERE proposal_id = ? AND voter_id = ? ORDER BY candidate_id`, contestID, voterID)
	if err != nil {
		t.Fatalf("read the ballot: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

// A contest that a challenger wins, stopped at the moment before the sweep
// resolves it.
func contestReadyToResolve(t *testing.T, db *database.DB, prefix string) (nodeID, contestID, incumbent, challenger, seatDue string) {
	t.Helper()
	var dueToken string
	nodeID, _, incumbent, dueToken, _, _ = staggeredCouncil(t, db, prefix)

	ch, chToken := createTestUser(t, db, prefix+"-challenger", "member")
	createTestMembership(t, db, ch.ID, nodeID, "member", "active")
	challenger = ch.ID
	seatDue = seatIDOf(t, db, nodeID, incumbent)

	handler.ScheduleDueElections(db)
	db.QueryRow(`SELECT id FROM proposals WHERE node_id = ? AND status = 'open' AND seats_contested > 0`, nodeID).Scan(&contestID)
	if contestID == "" {
		t.Fatal("expected the overdue chair to open a contest")
	}
	if code := standFor(t, db, contestID, chToken, ""); code != http.StatusCreated {
		t.Fatalf("standing: expected 201, got %d", code)
	}
	closeNominations(t, db, contestID)
	handler.OpenElectionVoting(db, contestID)
	cand := candidateIDFor(t, db, contestID, challenger)
	if code := castApprovals(t, db, contestID, dueToken, []string{cand}); code != http.StatusOK {
		t.Fatalf("ballot: expected 200, got %d", code)
	}
	expireProposal(t, db, contestID)
	return nodeID, contestID, incumbent, challenger, seatDue
}

// The write that fails is the second of the seating: the chair has already
// been handed to the winner by the statement before it. Before this change
// the chair stayed handed over, the winner was made an admin, the incumbent
// was stepped down and the contest was marked settled, all on top of a write
// that had not happened.
func TestElection_AFailedSeatingChangesNothingAndIsRetried(t *testing.T) {
	db := setupTestDB(t)
	nodeID, contestID, incumbent, challenger, seatDue := contestReadyToResolve(t, db, "onewrite")
	termBefore := termEndOf(t, db, seatDue)

	restore := failWritesTo(t, db, "fail_seated", "UPDATE OF seated ON election_candidates")
	handler.SweepElections(db)

	if got := seatIDOf(t, db, nodeID, incumbent); got != seatDue {
		t.Error("the incumbent must still hold the chair: the seating did not complete")
	}
	if got := seatIDOf(t, db, nodeID, challenger); got != "" {
		t.Error("the challenger must hold no chair: the seating did not complete")
	}
	if got := termEndOf(t, db, seatDue); got != termBefore {
		t.Errorf("the chair's term end moved under a seating that failed: was %q, now %q", termBefore, got)
	}
	if got := roleOf(t, db, challenger, nodeID); got != "member" {
		t.Errorf("the challenger was made %q by a seating that failed", got)
	}
	if got := roleOf(t, db, incumbent, nodeID); got != "admin" {
		t.Errorf("the incumbent was made %q by a seating that failed", got)
	}
	if status, state := proposalStatus(t, db, contestID); status != "open" {
		t.Errorf("the contest must stay open to be resolved again, got status %q state %q", status, state)
	}
	if got := chairsClaimed(t, db, nodeID); got != 1 {
		t.Errorf("the contest must still claim its chair, got %d claimed", got)
	}
	var told int
	db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = ? AND title LIKE 'You were elected%'`, challenger).Scan(&told)
	if told != 0 {
		t.Error("nobody is told they were elected by a seating that did not happen")
	}

	// And the retry is clean: with the fault gone, the next sweep settles the
	// same contest from the untouched council.
	restore()
	handler.SweepElections(db)

	if got := seatIDOf(t, db, nodeID, challenger); got != seatDue {
		t.Error("on the retry the winner takes the contested chair")
	}
	if got := roleOf(t, db, challenger, nodeID); got != "admin" {
		t.Errorf("on the retry the winner becomes an admin, got %q", got)
	}
	if got := roleOf(t, db, incumbent, nodeID); got != "member" {
		t.Errorf("on the retry the incumbent steps down, got %q", got)
	}
	if status, state := proposalStatus(t, db, contestID); status != "approved" || state != "in_effect" {
		t.Errorf("on the retry the contest settles, got status %q state %q", status, state)
	}
	var seated int
	db.QueryRow(`SELECT COUNT(*) FROM election_candidates WHERE proposal_id = ? AND seated = 1`, contestID).Scan(&seated)
	if seated != 1 {
		t.Errorf("the contest records exactly the one it seated, got %d", seated)
	}
}

// The last write of all is the contest's own close. If that is the one that
// fails, the council it would have closed over must not have changed either.
func TestElection_AFailedCloseUndoesTheSeating(t *testing.T) {
	db := setupTestDB(t)
	nodeID, contestID, incumbent, challenger, seatDue := contestReadyToResolve(t, db, "closefail")

	restore := failWritesTo(t, db, "fail_close", "UPDATE OF status ON proposals")
	defer restore()
	handler.SweepElections(db)

	if got := seatIDOf(t, db, nodeID, incumbent); got != seatDue {
		t.Error("the incumbent must still hold the chair when the contest could not be closed")
	}
	if got := roleOf(t, db, challenger, nodeID); got != "member" {
		t.Errorf("the challenger was made %q under a contest that is still open", got)
	}
	if status, _ := proposalStatus(t, db, contestID); status != "open" {
		t.Errorf("the contest is still open, got %q", status)
	}
}

// A contest that settles nothing closes and releases its chairs together.
func TestElection_AFailedUnsettledCloseLeavesTheContestRunning(t *testing.T) {
	db := setupTestDB(t)
	nodeID, _, _, _, _, _ := staggeredCouncil(t, db, "unsettled")
	handler.ScheduleDueElections(db)
	var contestID string
	db.QueryRow(`SELECT id FROM proposals WHERE node_id = ? AND status = 'open' AND seats_contested > 0`, nodeID).Scan(&contestID)
	if contestID == "" {
		t.Fatal("expected a contest")
	}
	closeNominations(t, db, contestID) // nobody stood

	// The close lands first and the release of the chairs is what fails.
	restore := failWritesTo(t, db, "fail_release", "UPDATE OF contested_in ON seats")
	handler.SweepElections(db)

	if status, state := proposalStatus(t, db, contestID); status != "open" {
		t.Errorf("a contest whose chairs could not be released is not closed, got status %q state %q", status, state)
	}
	if got := chairsClaimed(t, db, nodeID); got != 1 {
		t.Errorf("the chair is still claimed, got %d", got)
	}
	var told int
	db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE title LIKE '%settled nothing%'`).Scan(&told)
	if told != 0 {
		t.Error("nobody is told the election settled nothing while it is still running")
	}

	restore()
	handler.SweepElections(db)
	if status, state := proposalStatus(t, db, contestID); status != "rejected" || state != "unsettled" {
		t.Errorf("on the retry it closes unsettled, got status %q state %q", status, state)
	}
	if got := chairsClaimed(t, db, nodeID); got != 0 {
		t.Errorf("on the retry the chair is released, got %d claimed", got)
	}
}

// A voter changes their ballot and the new one cannot be written. They keep
// the ballot they had, and they are told it failed. Before this change the
// old ballot was deleted, nothing replaced it, and the answer was 200.
func TestElection_AFailedBallotKeepsTheOneCastBefore(t *testing.T) {
	db := setupTestDB(t)
	nodeID, _, voter, voterToken, _, _ := staggeredCouncil(t, db, "ballot")

	first, firstToken := createTestUser(t, db, "ballot-first", "member")
	createTestMembership(t, db, first.ID, nodeID, "member", "active")
	second, secondToken := createTestUser(t, db, "ballot-second", "member")
	createTestMembership(t, db, second.ID, nodeID, "member", "active")

	handler.ScheduleDueElections(db)
	var contestID string
	db.QueryRow(`SELECT id FROM proposals WHERE node_id = ? AND status = 'open' AND seats_contested > 0`, nodeID).Scan(&contestID)
	if contestID == "" {
		t.Fatal("expected a contest")
	}
	for _, tok := range []string{firstToken, secondToken} {
		if code := standFor(t, db, contestID, tok, ""); code != http.StatusCreated {
			t.Fatalf("standing: expected 201, got %d", code)
		}
	}
	closeNominations(t, db, contestID)
	handler.OpenElectionVoting(db, contestID)
	candFirst := candidateIDFor(t, db, contestID, first.ID)
	candSecond := candidateIDFor(t, db, contestID, second.ID)

	if code := castApprovals(t, db, contestID, voterToken, []string{candFirst}); code != http.StatusOK {
		t.Fatalf("first ballot: expected 200, got %d", code)
	}

	restore := failWritesTo(t, db, "fail_ballot", "INSERT ON election_ballots")
	code := castApprovals(t, db, contestID, voterToken, []string{candSecond})
	if code != http.StatusInternalServerError {
		t.Errorf("a ballot that could not be written must say so: expected 500, got %d", code)
	}
	got := approvalsBy(t, db, contestID, voter)
	if len(got) != 1 || got[0] != candFirst {
		t.Errorf("the voter keeps the ballot they cast before: want [%s], got %v", candFirst, got)
	}

	// With the fault gone the change goes through, whole.
	restore()
	if code := castApprovals(t, db, contestID, voterToken, []string{candSecond}); code != http.StatusOK {
		t.Fatalf("second ballot: expected 200, got %d", code)
	}
	got = approvalsBy(t, db, contestID, voter)
	if len(got) != 1 || got[0] != candSecond {
		t.Errorf("the ballot is replaced wholesale: want [%s], got %v", candSecond, got)
	}
}
