package handler

import "testing"

// Who covers an area, who coordinates which kinds, and who is an active
// volunteer: the three questions the help-request slices ask of help_room.go
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md). The
// fixture is help_foundation_internal_test.go's.

func TestHelpCoversArea(t *testing.T) {
	f := newHelpFixture(t)
	se, we := &f.southeast, &f.westEnd
	cases := []struct {
		name   string
		user   string
		kind   string
		area   *string
		covers bool
	}{
		{"an admin covers a named area", f.admin, f.kindID, we, true},
		{"an admin covers Not sure", f.admin, f.kindID, nil, true},
		{"a grant on every area covers a named area", f.coordAll, f.kindID, we, true},
		{"a grant on every area covers Not sure", f.coordAll, f.kindID, nil, true},
		{"a grant naming an area covers it", f.coordSE, f.kindID, se, true},
		{"a grant naming an area does not cover another", f.coordSE, f.kindID, we, false},
		{"a grant naming an area does not cover Not sure", f.coordSE, f.kindID, nil, false},
		{"a member with no grant covers nothing", f.member, f.kindID, se, false},
		{"a follower covers nothing", f.follower, f.kindID, nil, false},
		{"a stranger covers nothing", f.stranger, f.kindID, se, false},
		{"another patch's admin covers nothing here", f.otherNodeAdmin, f.kindID, nil, false},
		{"an admin here covers nothing of another patch's kind", f.admin, f.otherKindID, nil, false},
		{"an unknown kind is covered by nobody", f.admin, "no-such-kind", nil, false},
	}
	for _, c := range cases {
		got, err := helpCoversArea(f.db, c.user, c.kind, c.area)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got != c.covers {
			t.Errorf("%s: got %v, want %v", c.name, got, c.covers)
		}
	}

	// The membership is asked for, not only the grant: a grant whose
	// membership is no longer active covers nothing, trigger or no trigger.
	helpExec(t, f.db, `DROP TRIGGER memberships_help_coordinator_ends`)
	helpExec(t, f.db, `UPDATE memberships SET role = 'follower' WHERE user_id = ? AND node_id = ?`, f.coordAll, f.nodeID)
	if got, err := helpCoversArea(f.db, f.coordAll, f.kindID, nil); err != nil || got {
		t.Errorf("a follower holding a stale grant covers Not sure: %v %v", got, err)
	}
}

func TestHelpCoordinatedKinds(t *testing.T) {
	f := newHelpFixture(t)
	second := helpKind(t, f.db, f.nodeID, "Meals")

	kinds, all, err := helpCoordinatedKinds(f.db, f.admin, f.nodeID)
	if err != nil || !all || len(kinds) != 2 {
		t.Errorf("an admin coordinates every kind: %v %v %v", kinds, all, err)
	}
	kinds, all, err = helpCoordinatedKinds(f.db, f.coordSE, f.nodeID)
	if err != nil || all || len(kinds) != 1 || kinds[0] != f.kindID {
		t.Errorf("a coordinator coordinates the kind of their grant, whatever areas it names: %v %v %v", kinds, all, err)
	}
	helpGrant(t, f.db, second, f.coordSE, f.admin)
	if kinds, _, _ = helpCoordinatedKinds(f.db, f.coordSE, f.nodeID); len(kinds) != 2 {
		t.Errorf("two grants, two kinds: %v", kinds)
	}
	for _, u := range []string{f.member, f.follower, f.stranger, f.otherNodeAdmin} {
		kinds, all, err := helpCoordinatedKinds(f.db, u, f.nodeID)
		if err != nil || all || len(kinds) != 0 {
			t.Errorf("%s coordinates nothing here: %v %v %v", u, kinds, all, err)
		}
	}
	// Another patch's kinds never appear, even for a coordinator there.
	if kinds, _, _ := helpCoordinatedKinds(f.db, f.coordSE, f.otherNodeID); len(kinds) != 0 {
		t.Errorf("a grant here reaches no other patch: %v", kinds)
	}
}

func TestHelpIsActiveVolunteer(t *testing.T) {
	f := newHelpFixture(t)
	se, we := &f.southeast, &f.westEnd
	helpVolunteer(t, f.db, f.kindID, f.member, "active", se)
	vID := helpVolunteer(t, f.db, f.otherKindID, f.otherNodeAdmin, "active", nil)

	check := func(name, user, kind string, area *string, want bool) {
		t.Helper()
		got, err := helpIsActiveVolunteer(f.db, user, kind, area)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got != want {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
	check("approved for the area", f.member, f.kindID, se, true)
	check("not approved for another area", f.member, f.kindID, we, false)
	check("a named area is not Not sure", f.member, f.kindID, nil, false)
	check("no areas: the row with none", f.otherNodeAdmin, f.otherKindID, nil, true)
	check("no areas: a named area matches nothing", f.otherNodeAdmin, f.otherKindID, se, false)
	check("never asked", f.coordAll, f.kindID, se, false)

	// Waiting and declined are not active.
	helpVolunteer(t, f.db, f.kindID, f.coordAll, "pending", we)
	check("waiting", f.coordAll, f.kindID, we, false)
	helpExec(t, f.db, `UPDATE help_volunteer_areas SET status = 'declined' WHERE area_id = ?`, f.westEnd)
	check("declined", f.coordAll, f.kindID, we, false)

	// Paused is not active, and unpausing restores it.
	helpExec(t, f.db, `UPDATE help_volunteers SET paused_at = ? WHERE id = ?`, helpTestTime, vID)
	check("paused", f.otherNodeAdmin, f.otherKindID, nil, false)
	helpExec(t, f.db, `UPDATE help_volunteers SET paused_at = NULL WHERE id = ?`, vID)
	check("unpaused", f.otherNodeAdmin, f.otherKindID, nil, true)

	// The membership is asked for, not only the volunteer row.
	helpExec(t, f.db, `DROP TRIGGER memberships_help_volunteer_ends`)
	helpExec(t, f.db, `UPDATE memberships SET role = 'follower' WHERE user_id = ? AND node_id = ?`, f.member, f.nodeID)
	check("a follower with a stale volunteer row", f.member, f.kindID, se, false)
}
