package handler

import (
	"errors"
	"testing"
)

// The parts of the yes that the handler's own filters shadow, asked
// directly (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decision 4).

// helpApprovalAdmits refuses a yes on a closed door whatever reaches it.
func TestHelpApprovalAdmitsRefusesAClosedDoor(t *testing.T) {
	f := newHelpFixture(t)
	target := helpAnswerTarget{NodeID: f.nodeID, KindID: f.kindID, AskerID: f.stranger, AreaID: &f.southeast}
	ask := func(name string, wantAdmit bool, wantErr error) {
		t.Helper()
		got, err := helpApprovalAdmits(f.db, target)
		if got != wantAdmit || !errors.Is(err, wantErr) {
			t.Errorf("%s: got %v %v, want %v %v", name, got, err, wantAdmit, wantErr)
		}
	}
	// Fixture kinds take no asks until switched on.
	ask("a kind not set to take asks", false, errHelpKindClosed)
	helpExec(t, f.db, `UPDATE help_kinds SET volunteers_ask = 1 WHERE id = ?`, f.kindID)
	ask("an open kind, a stranger", true, nil)
	target.AskerID = f.member
	ask("an open kind, a member", false, nil)
	target.AskerID = f.stranger

	helpExec(t, f.db, `UPDATE help_kinds SET active = 0 WHERE id = ?`, f.kindID)
	ask("a kind switched off", false, errHelpKindClosed)
	helpExec(t, f.db, `UPDATE help_kinds SET active = 1 WHERE id = ?`, f.kindID)
	helpExec(t, f.db, `UPDATE nodes SET status = 'archived' WHERE id = ?`, f.nodeID)
	ask("a patch that is not active", false, errHelpKindClosed)
}

// helpIsActiveVolunteer and the volunteers list agree that an approved
// volunteer of a kind no longer taking asks is still one.
func TestAnApprovedVolunteerOfAClosedKindIsStillOne(t *testing.T) {
	f := newHelpFixture(t)
	helpVolunteer(t, f.db, f.kindID, f.member, "active", &f.southeast)
	for name, q := range map[string]string{
		"asking off":   `UPDATE help_kinds SET volunteers_ask = 0, active = 1 WHERE id = ?`,
		"switched off": `UPDATE help_kinds SET volunteers_ask = 1, active = 0 WHERE id = ?`,
	} {
		helpExec(t, f.db, q, f.kindID)
		if got, err := helpIsActiveVolunteer(f.db, f.member, f.kindID, &f.southeast); err != nil || !got {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}

// admitHelpVolunteerTx never rewrites the row of somebody already in.
func TestAdmittingSomebodyAlreadyInRewritesNothing(t *testing.T) {
	f := newHelpFixture(t)
	const then = "2020-01-01T00:00:00Z"
	helpExec(t, f.db, `UPDATE memberships SET joined_at = ?, role_since = ?, visible = 1 WHERE node_id = ?`, then, then, f.nodeID)
	for _, who := range []struct{ name, id, role string }{
		{"an admin", f.admin, "admin"},
		{"a member", f.member, "member"},
	} {
		tx, err := f.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		no := false
		a, err := admitHelpVolunteerTx(tx, who.id, f.nodeID, &no)
		if err != nil || a.MembershipID != "" {
			t.Errorf("%s: %+v %v", who.name, a, err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		var role, status, joined, since string
		var visible bool
		if err := f.db.QueryRow(`SELECT role, status, joined_at, COALESCE(role_since, ''), visible FROM memberships WHERE user_id = ? AND node_id = ?`,
			who.id, f.nodeID).Scan(&role, &status, &joined, &since, &visible); err != nil {
			t.Fatal(err)
		}
		if role != who.role || status != "active" || joined != then || since != then || !visible {
			t.Errorf("%s's row was rewritten: %s %s %s %s %v", who.name, role, status, joined, since, visible)
		}
	}
}
