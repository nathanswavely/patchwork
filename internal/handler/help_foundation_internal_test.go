package handler

import (
	"database/sql"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// The shared rules the help-request slices stand on: who covers an area, who
// coordinates which kinds, who is an active volunteer, what erasing means,
// and what an account's deletion does to every help table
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

// helpVolunteer adds a volunteer with one area row per entry of areas, each
// in the given status; a nil entry is the row with no area.
func helpVolunteer(t *testing.T, db *database.DB, kindID, userID, status string, areas ...*string) string {
	t.Helper()
	id := auth.NewUUIDv7()
	helpExec(t, db, `INSERT INTO help_volunteers (id, kind_id, user_id, asked_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, kindID, userID, helpTestTime, helpTestTime, helpTestTime)
	for _, a := range areas {
		var area any
		if a != nil {
			area = *a
		}
		helpExec(t, db, `INSERT INTO help_volunteer_areas (id, volunteer_id, area_id, status, created_at) VALUES (?, ?, ?, ?, ?)`,
			auth.NewUUIDv7(), id, area, status, helpTestTime)
	}
	helpExec(t, db, `INSERT INTO help_volunteer_answers (id, volunteer_id, prompt, answer, updated_at) VALUES (?, ?, 'Do you have a shovel?', 'Two', ?)`,
		auth.NewUUIDv7(), id, helpTestTime)
	return id
}

func helpRecipient(t *testing.T, db *database.DB, nodeID string, userID, enteredBy any, name string) string {
	t.Helper()
	id := auth.NewUUIDv7()
	helpExec(t, db, `INSERT INTO help_recipients (id, node_id, user_id, name, contact, entered_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, '717-555-0100', ?, ?, ?)`, id, nodeID, userID, name, enteredBy, helpTestTime, helpTestTime)
	return id
}

func helpRequest(t *testing.T, db *database.DB, nodeID, kindID, recipientID, state string, area *string) string {
	t.Helper()
	id := auth.NewUUIDv7()
	var a any
	if area != nil {
		a = *area
	}
	helpExec(t, db, `INSERT INTO help_requests (id, node_id, kind_id, area_id, recipient_id, recurs, description, address, state, declined_message, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 1, 'The front walk', '12 King St', ?, 'Not this time', ?, ?)`,
		id, nodeID, kindID, a, recipientID, state, helpTestTime, helpTestTime)
	return id
}

func helpMatch(t *testing.T, db *database.DB, requestID, kindID, volunteer, madeBy string) string {
	t.Helper()
	id := auth.NewUUIDv7()
	helpExec(t, db, `INSERT INTO help_matches (id, request_id, kind_id, volunteer_id, made_by, made_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, requestID, kindID, volunteer, madeBy, helpTestTime)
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

func (f *helpFixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := f.db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// Volunteering ends with the membership, as a coordinator's grant does, and
// the matches the volunteer stood in end with it.
func TestVolunteeringEndsWithTheMembership(t *testing.T) {
	for _, way := range []struct {
		name string
		do   string
	}{
		{"leaving", `UPDATE memberships SET status = 'left' WHERE user_id = ? AND node_id = ?`},
		{"a ban", `UPDATE memberships SET status = 'banned' WHERE user_id = ? AND node_id = ?`},
		{"demotion to follower", `UPDATE memberships SET role = 'follower' WHERE user_id = ? AND node_id = ?`},
		{"the row going", `DELETE FROM memberships WHERE user_id = ? AND node_id = ?`},
	} {
		t.Run(way.name, func(t *testing.T) {
			f := newHelpFixture(t)
			helpVolunteer(t, f.db, f.kindID, f.member, "active", &f.southeast)
			// The same person volunteers in another patch, which is untouched.
			helpMember(t, f.db, f.member, f.otherNodeID, "member")
			helpVolunteer(t, f.db, f.otherKindID, f.member, "active", nil)

			r := helpRecipient(t, f.db, f.nodeID, nil, f.coordSE, "Maria")
			req := helpRequest(t, f.db, f.nodeID, f.kindID, r, "matched", &f.southeast)
			m := helpMatch(t, f.db, req, f.kindID, f.member, f.coordSE)
			otherR := helpRecipient(t, f.db, f.otherNodeID, nil, f.otherNodeAdmin, "Ann")
			otherReq := helpRequest(t, f.db, f.otherNodeID, f.otherKindID, otherR, "matched", nil)
			otherM := helpMatch(t, f.db, otherReq, f.otherKindID, f.member, f.otherNodeAdmin)

			helpExec(t, f.db, way.do, f.member, f.nodeID)

			if n := f.count(t, `SELECT COUNT(*) FROM help_volunteers WHERE user_id = ? AND kind_id = ?`, f.member, f.kindID); n != 0 {
				t.Errorf("the volunteer row stayed")
			}
			if n := f.count(t, `SELECT COUNT(*) FROM help_volunteer_areas va JOIN help_volunteers v ON v.id = va.volunteer_id WHERE v.kind_id = ?`, f.kindID); n != 0 {
				t.Errorf("its areas stayed")
			}
			var ended sql.NullString
			var reason sql.NullString
			if err := f.db.QueryRow(`SELECT ended_at, ended_reason FROM help_matches WHERE id = ?`, m).Scan(&ended, &reason); err != nil {
				t.Fatal(err)
			}
			if !ended.Valid || reason.String != "volunteer" {
				t.Errorf("the match stands: %v %v", ended, reason)
			}
			if n := f.count(t, `SELECT COUNT(*) FROM help_volunteers WHERE user_id = ? AND kind_id = ?`, f.member, f.otherKindID); n != 1 {
				t.Errorf("volunteering in another patch ended")
			}
			if n := f.count(t, `SELECT COUNT(*) FROM help_matches WHERE id = ? AND ended_at IS NULL`, otherM); n != 1 {
				t.Errorf("a match in another patch ended")
			}
		})
	}

	// Promotion keeps it: an admin is still an active member or admin.
	f := newHelpFixture(t)
	helpVolunteer(t, f.db, f.kindID, f.member, "active", &f.southeast)
	helpExec(t, f.db, `UPDATE memberships SET role = 'admin' WHERE user_id = ? AND node_id = ?`, f.member, f.nodeID)
	if n := f.count(t, `SELECT COUNT(*) FROM help_volunteers WHERE user_id = ?`, f.member); n != 1 {
		t.Errorf("promotion ended volunteering")
	}
}

func TestHelpEraseEmptiesTheRequestAndALastRecipient(t *testing.T) {
	f := newHelpFixture(t)
	r := helpRecipient(t, f.db, f.nodeID, nil, f.coordSE, "Maria")
	first := helpRequest(t, f.db, f.nodeID, f.kindID, r, "confirmed", &f.southeast)
	second := helpRequest(t, f.db, f.nodeID, f.kindID, r, "open", &f.southeast)

	if err := helpErase(f.db, first); err != nil {
		t.Fatal(err)
	}
	var desc, addr, declined string
	var erased sql.NullString
	if err := f.db.QueryRow(`SELECT description, address, declined_message, erased_at FROM help_requests WHERE id = ?`, first).
		Scan(&desc, &addr, &declined, &erased); err != nil {
		t.Fatal(err)
	}
	if desc != "" || addr != "" || declined != "" || !erased.Valid {
		t.Errorf("the request kept its personal columns: %q %q %q %v", desc, addr, declined, erased)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM help_requests WHERE id = ? AND state = 'confirmed' AND kind_id = ?`, first, f.kindID); n != 1 {
		t.Error("erasing changed what the patch counts")
	}
	if n := f.count(t, `SELECT COUNT(*) FROM help_recipients WHERE id = ? AND name = 'Maria' AND erased_at IS NULL`, r); n != 1 {
		t.Error("the recipient was erased while another request of theirs stands")
	}

	if err := helpErase(f.db, second); err != nil {
		t.Fatal(err)
	}
	var name, contact string
	if err := f.db.QueryRow(`SELECT name, contact, erased_at FROM help_recipients WHERE id = ?`, r).Scan(&name, &contact, &erased); err != nil {
		t.Fatal(err)
	}
	if name != "" || contact != "" || !erased.Valid {
		t.Errorf("the recipient's last request was erased and they were not: %q %q %v", name, contact, erased)
	}

	if err := helpErase(f.db, "no-such-request"); err == nil {
		t.Error("erasing a request that does not exist succeeded")
	}
}

// What deleting an account does to every help table (deletion_boundary.go).
func TestAccountDeletionAndHelp(t *testing.T) {
	f := newHelpFixture(t)
	gone := f.member

	// As a volunteer, with a standing match.
	helpVolunteer(t, f.db, f.kindID, gone, "active", &f.southeast)
	maria := helpRecipient(t, f.db, f.nodeID, nil, f.coordSE, "Maria")
	mariaReq := helpRequest(t, f.db, f.nodeID, f.kindID, maria, "matched", &f.southeast)
	goneVolunteers := helpMatch(t, f.db, mariaReq, f.kindID, gone, f.coordSE)
	// A match in a patch the person had already left: the trigger never saw it.
	strayR := helpRecipient(t, f.db, f.otherNodeID, nil, f.otherNodeAdmin, "Ann")
	strayReq := helpRequest(t, f.db, f.otherNodeID, f.otherKindID, strayR, "matched", nil)
	stray := helpMatch(t, f.db, strayReq, f.otherKindID, gone, f.otherNodeAdmin)

	// As a recipient asking for themselves, matched with somebody else.
	helpVolunteer(t, f.db, f.kindID, f.coordAll, "active", &f.westEnd)
	self := helpRecipient(t, f.db, f.nodeID, gone, nil, "Me")
	selfOpen := helpRequest(t, f.db, f.nodeID, f.kindID, self, "matched", &f.westEnd)
	selfMatch := helpMatch(t, f.db, selfOpen, f.kindID, f.coordAll, f.admin)
	selfDone := helpRequest(t, f.db, f.nodeID, f.kindID, self, "confirmed", &f.westEnd)
	// A recipient row with no request at all.
	bare := helpRecipient(t, f.db, f.otherNodeID, gone, nil, "Me again")

	// As an actor: entered a recipient, reviewed and assigned a request,
	// made and ended a match, answered a volunteer, declared an occasion and
	// marked a match on it.
	entered := helpRecipient(t, f.db, f.nodeID, nil, gone, "Phoned in")
	acted := helpRequest(t, f.db, f.nodeID, f.kindID, entered, "accepted", nil)
	helpExec(t, f.db, `UPDATE help_requests SET entered_by = ?, reviewed_by = ?, assigned_by = ?, volunteer_id = ? WHERE id = ?`,
		gone, gone, gone, f.coordAll, acted)
	took := helpRequest(t, f.db, f.nodeID, f.kindID, maria, "given", nil)
	helpExec(t, f.db, `UPDATE help_requests SET volunteer_id = ? WHERE id = ?`, gone, took)
	made := helpMatch(t, f.db, helpRequest(t, f.db, f.nodeID, f.kindID, entered, "matched", nil), f.kindID, f.coordAll, gone)
	endedReq := helpRequest(t, f.db, f.nodeID, f.kindID, entered, "ended", nil)
	endedM := helpMatch(t, f.db, endedReq, f.kindID, gone, f.admin)
	helpExec(t, f.db, `UPDATE help_matches SET ended_at = ?, ended_by = ?, ended_reason = 'season' WHERE id = ?`, helpTestTime, gone, endedM)
	answered := helpVolunteer(t, f.db, f.kindID, f.follower, "active", &f.westEnd)
	helpExec(t, f.db, `UPDATE help_volunteer_areas SET answered_by = ?, answered_at = ? WHERE volunteer_id = ?`, gone, helpTestTime, answered)
	occ := auth.NewUUIDv7()
	helpExec(t, f.db, `INSERT INTO help_occasions (id, node_id, kind_id, all_areas, declared_by, declared_at, done_by, created_at) VALUES (?, ?, ?, 1, ?, ?, ?, ?)`,
		occ, f.nodeID, f.kindID, gone, helpTestTime, helpTestTime, helpTestTime)
	helpExec(t, f.db, `INSERT INTO help_occasion_matches (occasion_id, match_id, state, marked_by, marked_at) VALUES (?, ?, 'cleared', ?, ?)`,
		occ, made, gone, helpTestTime)

	tx, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := eraseAccount(tx, gone); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	// Volunteering: gone, areas and answers with it.
	if n := f.count(t, `SELECT COUNT(*) FROM help_volunteers WHERE user_id = ?`, gone); n != 0 {
		t.Errorf("%d volunteer rows stayed", n)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM help_volunteer_answers a WHERE NOT EXISTS (SELECT 1 FROM help_volunteers v WHERE v.id = a.volunteer_id)`); n != 0 {
		t.Errorf("%d orphaned answers", n)
	}
	for _, m := range []string{goneVolunteers, stray} {
		if n := f.count(t, `SELECT COUNT(*) FROM help_matches WHERE id = ? AND ended_at IS NOT NULL AND ended_reason = 'volunteer'`, m); n != 1 {
			t.Errorf("match %s the person stood in did not end as the volunteer stepping back", m)
		}
	}

	// Asking: emptied, withdrawn, the match ended as the recipient stepping back.
	for _, r := range []string{self, bare} {
		if n := f.count(t, `SELECT COUNT(*) FROM help_recipients WHERE id = ? AND name = '' AND contact = '' AND user_id IS NULL AND erased_at IS NOT NULL`, r); n != 1 {
			t.Errorf("recipient %s was not emptied", r)
		}
	}
	for _, req := range []string{selfOpen, selfDone} {
		if n := f.count(t, `SELECT COUNT(*) FROM help_requests WHERE id = ? AND description = '' AND address = '' AND declined_message = '' AND erased_at IS NOT NULL`, req); n != 1 {
			t.Errorf("request %s was not erased", req)
		}
	}
	if n := f.count(t, `SELECT COUNT(*) FROM help_requests WHERE id = ? AND state = 'withdrawn' AND closed_at IS NOT NULL`, selfOpen); n != 1 {
		t.Error("an open request of the person's was left open with nobody to help")
	}
	if n := f.count(t, `SELECT COUNT(*) FROM help_requests WHERE id = ? AND state = 'confirmed'`, selfDone); n != 1 {
		t.Error("a finished request changed state")
	}
	if n := f.count(t, `SELECT COUNT(*) FROM help_matches WHERE id = ? AND ended_reason = 'recipient'`, selfMatch); n != 1 {
		t.Error("the match on the person's own request did not end as the recipient stepping back")
	}

	// Acts of record stay and name the tombstone.
	if n := f.count(t, `SELECT COUNT(*) FROM help_recipients WHERE id = ? AND entered_by = ? AND name = 'Phoned in'`, entered, gone); n != 1 {
		t.Error("a recipient the person entered for somebody else changed")
	}
	if n := f.count(t, `SELECT COUNT(*) FROM help_requests WHERE id = ? AND entered_by = ? AND reviewed_by = ? AND assigned_by = ? AND address = '12 King St' AND state = 'accepted'`,
		acted, gone, gone, gone); n != 1 {
		t.Error("a request the person entered, reviewed and assigned changed")
	}
	if n := f.count(t, `SELECT COUNT(*) FROM help_requests WHERE id = ? AND volunteer_id = ? AND state = 'given'`, took, gone); n != 1 {
		t.Error("a request the person took lost its volunteer")
	}
	if n := f.count(t, `SELECT COUNT(*) FROM help_matches WHERE id = ? AND made_by = ? AND ended_at IS NULL`, made, gone); n != 1 {
		t.Error("a match the person made between two others changed")
	}
	if n := f.count(t, `SELECT COUNT(*) FROM help_matches WHERE id = ? AND ended_by = ? AND ended_reason = 'season'`, endedM, gone); n != 1 {
		t.Error("a match that had already ended changed")
	}
	if n := f.count(t, `SELECT COUNT(*) FROM help_volunteer_areas WHERE volunteer_id = ? AND answered_by = ?`, answered, gone); n != 1 {
		t.Error("an area the person answered as a coordinator was not kept")
	}
	if n := f.count(t, `SELECT COUNT(*) FROM help_occasions WHERE id = ? AND declared_by = ?`, occ, gone); n != 1 {
		t.Error("an occasion the person declared was not kept")
	}
	if n := f.count(t, `SELECT COUNT(*) FROM help_occasion_matches WHERE occasion_id = ? AND marked_by = ?`, occ, gone); n != 1 {
		t.Error("a mark the person made was not kept")
	}
	// Nobody else's recipient was touched.
	if n := f.count(t, `SELECT COUNT(*) FROM help_recipients WHERE id = ? AND name = 'Maria' AND erased_at IS NULL`, maria); n != 1 {
		t.Error("another recipient was erased")
	}
}

// The schema's own guarantees, which every slice codes against.
func TestHelpSchemaHolds(t *testing.T) {
	f := newHelpFixture(t)

	var openTo string
	if err := f.db.QueryRow(`SELECT open_to FROM help_kinds WHERE id = ?`, f.kindID).Scan(&openTo); err != nil || openTo != "members" {
		t.Errorf("a kind is born open to members: %q %v", openTo, err)
	}

	r := helpRecipient(t, f.db, f.nodeID, nil, f.coordSE, "Maria")
	req := helpRequest(t, f.db, f.nodeID, f.kindID, r, "matched", &f.southeast)
	helpMatch(t, f.db, req, f.kindID, f.coordAll, f.coordSE)
	if _, err := f.db.Exec(`INSERT INTO help_matches (id, request_id, kind_id, volunteer_id, made_by, made_at) VALUES (?, ?, ?, ?, ?, ?)`,
		auth.NewUUIDv7(), req, f.kindID, f.member, f.coordSE, helpTestTime); err == nil {
		t.Error("a request took a second standing match")
	}
	helpExec(t, f.db, `UPDATE help_matches SET ended_at = ?, ended_reason = 'coordinator' WHERE request_id = ?`, helpTestTime, req)
	helpMatch(t, f.db, req, f.kindID, f.member, f.coordSE)

	v := helpVolunteer(t, f.db, f.kindID, f.follower, "pending", nil)
	if _, err := f.db.Exec(`INSERT INTO help_volunteer_areas (id, volunteer_id, area_id, status, created_at) VALUES (?, ?, NULL, 'pending', ?)`,
		auth.NewUUIDv7(), v, helpTestTime); err == nil {
		t.Error("a volunteer took a second row with no area")
	}

	// A kind with requests cannot be deleted out from under them.
	if _, err := f.db.Exec(`DELETE FROM help_kinds WHERE id = ?`, f.kindID); err == nil {
		t.Error("a kind with requests was deleted")
	}
	// An area going leaves its requests as Not sure.
	helpExec(t, f.db, `DELETE FROM help_areas WHERE id = ?`, f.southeast)
	if n := f.count(t, `SELECT COUNT(*) FROM help_requests WHERE id = ? AND area_id IS NULL`, req); n != 1 {
		t.Error("an area's request did not become Not sure")
	}
}
