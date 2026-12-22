package handler

import (
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// Who covers an area, who coordinates which kinds, and who is an active
// volunteer: the three questions help_room.go answers for the volunteer
// routes and the slices after them
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).

const helpTestTime = "2026-12-17T00:00:00Z"

type helpFixture struct {
	db                                 *database.DB
	nodeID, otherNodeID                string
	kindID, otherKindID                string
	southeast, westEnd                 string
	admin, coordAll, coordSE, member   string
	follower, stranger, otherNodeAdmin string
}

func helpExec(t *testing.T, db *database.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func helpUser(t *testing.T, db *database.DB, username string) string {
	t.Helper()
	id := auth.NewUUIDv7()
	helpExec(t, db, `INSERT INTO users (id, username, display_name, role) VALUES (?, ?, ?, 'member')`, id, username, username)
	return id
}

func helpNode(t *testing.T, db *database.DB, owner, slug string) string {
	t.Helper()
	id := auth.NewUUIDv7()
	helpExec(t, db, `INSERT INTO nodes (id, owner_id, name, slug, description, node_type, visibility, membership_policy, status, follower_permissions, public_member_list, public_governance_record)
		VALUES (?, ?, ?, ?, '', 'leaf', 'public', 'open', 'active', '{}', 'nobody', 'nobody')`, id, owner, slug, slug)
	return id
}

func helpMember(t *testing.T, db *database.DB, userID, nodeID, role string) {
	t.Helper()
	helpExec(t, db, `INSERT INTO memberships (id, user_id, node_id, role, status) VALUES (?, ?, ?, ?, 'active')`,
		auth.NewUUIDv7(), userID, nodeID, role)
}

func helpKind(t *testing.T, db *database.DB, nodeID, name string) string {
	t.Helper()
	id := auth.NewUUIDv7()
	helpExec(t, db, `INSERT INTO help_kinds (id, node_id, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		id, nodeID, name, helpTestTime, helpTestTime)
	return id
}

func helpArea(t *testing.T, db *database.DB, nodeID, name string) string {
	t.Helper()
	id := auth.NewUUIDv7()
	helpExec(t, db, `INSERT INTO help_areas (id, node_id, name, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		id, nodeID, name, helpTestTime, helpTestTime)
	return id
}

func helpGrant(t *testing.T, db *database.DB, kindID, userID, grantedBy string, areas ...string) {
	t.Helper()
	all := 0
	if len(areas) == 0 {
		all = 1
	}
	helpExec(t, db, `INSERT INTO help_kind_coordinators (kind_id, user_id, all_areas, granted_by, granted_at) VALUES (?, ?, ?, ?, ?)`,
		kindID, userID, all, grantedBy, helpTestTime)
	for _, a := range areas {
		helpExec(t, db, `INSERT INTO help_coordinator_areas (kind_id, user_id, area_id) VALUES (?, ?, ?)`, kindID, userID, a)
	}
}

// helpVolunteer adds an ask with one area row per entry of areas, each in
// the given status; a nil entry is the row with no area.
func helpVolunteer(t *testing.T, db *database.DB, kindID, userID, status string, areas ...*string) string {
	t.Helper()
	id := auth.NewUUIDv7()
	helpExec(t, db, `INSERT INTO help_volunteers (id, kind_id, user_id) VALUES (?, ?, ?)`, id, kindID, userID)
	for _, a := range areas {
		var area any
		if a != nil {
			area = *a
		}
		helpExec(t, db, `INSERT INTO help_volunteer_areas (id, volunteer_id, area_id, status, asked_at) VALUES (?, ?, ?, ?, ?)`,
			auth.NewUUIDv7(), id, area, status, helpTestTime)
	}
	return id
}

func newHelpFixture(t *testing.T) *helpFixture {
	t.Helper()
	db := openHandlerTestDB(t)
	f := &helpFixture{db: db}
	f.admin = helpUser(t, db, "hadmin")
	f.coordAll = helpUser(t, db, "hcoordall")
	f.coordSE = helpUser(t, db, "hcoordse")
	f.member = helpUser(t, db, "hmember")
	f.follower = helpUser(t, db, "hfollower")
	f.stranger = helpUser(t, db, "hstranger")
	f.otherNodeAdmin = helpUser(t, db, "hotheradmin")

	f.nodeID = helpNode(t, db, f.admin, "snow")
	helpMember(t, db, f.admin, f.nodeID, "admin")
	helpMember(t, db, f.coordAll, f.nodeID, "member")
	helpMember(t, db, f.coordSE, f.nodeID, "member")
	helpMember(t, db, f.member, f.nodeID, "member")
	helpMember(t, db, f.follower, f.nodeID, "follower")
	f.otherNodeID = helpNode(t, db, f.otherNodeAdmin, "rides")
	helpMember(t, db, f.otherNodeAdmin, f.otherNodeID, "admin")

	f.kindID = helpKind(t, db, f.nodeID, "Snow")
	f.otherKindID = helpKind(t, db, f.otherNodeID, "Rides")
	f.southeast = helpArea(t, db, f.nodeID, "Southeast")
	f.westEnd = helpArea(t, db, f.nodeID, "West End")
	helpGrant(t, db, f.kindID, f.coordAll, f.admin)
	helpGrant(t, db, f.kindID, f.coordSE, f.admin, f.southeast)
	return f
}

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

	// A follower who asked is not an active volunteer, even approved: the
	// membership is asked for, not only the area row.
	helpVolunteer(t, f.db, f.kindID, f.follower, "active", se)
	check("a follower with an approved row", f.follower, f.kindID, se, false)
	helpExec(t, f.db, `DROP TRIGGER memberships_help_volunteer_ends`)
	helpExec(t, f.db, `UPDATE memberships SET role = 'follower' WHERE user_id = ? AND node_id = ?`, f.member, f.nodeID)
	check("a follower with a stale volunteer row", f.member, f.kindID, se, false)
}
