package seamrip

import (
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// The member seamrip's boundary (docs/adr/089): a member carries what they
// can already see, other people travel as stubs, and nothing in the bundle
// is a key.

type fixture struct {
	viewer, insider, hiddenPerson, stranger, ghost string
	pubOwn, privOwn, pubOther, privOther           string
	membersDocOwn, membersDocOther                 string
	membersEventOwn, membersEventOther             string
	proposalOwn, proposalOther                     string
}

// seedTwoRooms builds a quilt with two rooms the viewer is in and two they
// are not, each carrying the things that are supposed to stop at the door:
// a hidden membership, a members-only charter, a members-only event, a
// notice.
func seedTwoRooms(t *testing.T, db *database.DB) fixture {
	t.Helper()
	f := fixture{
		viewer: nextID(), insider: nextID(), hiddenPerson: nextID(),
		stranger: nextID(), ghost: nextID(),
		pubOwn: nextID(), privOwn: nextID(), pubOther: nextID(), privOther: nextID(),
	}
	now := "2026-01-01T00:00:00Z"

	people := []struct{ id, name string }{
		{f.viewer, "weaver"}, {f.insider, "binder"}, {f.hiddenPerson, "quiet"},
		{f.stranger, "stranger"}, {f.ghost, "ghost"},
	}
	for _, p := range people {
		mustExec(t, db,
			`INSERT INTO users (id, email, username, display_name, bio, avatar_url, links, role, contact_phone, created_at, updated_at)
			 VALUES (?, ?, ?, ?, 'Sews at night', 'https://cdn.example/a.png', '[{"url":"https://example.com","label":"Site"}]', 'member', '+1 717 555 0100', ?, ?)`,
			p.id, p.name+"@example.com", p.name, strings.ToUpper(p.name[:1])+p.name[1:], now, now)
	}
	// Somebody who has already said where they went (docs/adr/090), so the
	// stub assertion below is testing a column that had something in it.
	mustExec(t, db, `UPDATE users SET moved_to = 'https://elsewhere.example/users/weaver' WHERE id = ?`, f.viewer)

	// The ghost deleted their account (docs/adr/086): the row survives as a
	// tombstone, and the handle stays retired on it.
	mustExec(t, db,
		`UPDATE users SET email = NULL, display_name = '', bio = '', avatar_url = '', links = '[]',
		 contact_phone = '', deleted_at = ? WHERE id = ?`, now, f.ghost)

	rooms := []struct {
		id, name, slug, visibility string
	}{
		{f.pubOwn, "Gallery Row", "gallery-row", "public"},
		{f.privOwn, "The Selvage", "the-selvage", "private"},
		{f.pubOther, "Binns Park", "binns-park", "public"},
		{f.privOther, "Back Room", "back-room", "private"},
	}
	for _, n := range rooms {
		mustExec(t, db,
			`INSERT INTO nodes (id, owner_id, name, slug, description, visibility, membership_policy, status, created_at, updated_at)
			 VALUES (?, ?, ?, ?, '', ?, 'open', 'active', ?, ?)`,
			n.id, f.insider, n.name, n.slug, n.visibility, now, now)
	}

	type mem struct {
		user, node, role string
		visible          int
	}
	for _, m := range []mem{
		{f.viewer, f.pubOwn, "member", 1},
		{f.viewer, f.privOwn, "member", 1},
		{f.insider, f.pubOwn, "admin", 1},
		{f.insider, f.privOwn, "admin", 1},
		{f.hiddenPerson, f.pubOwn, "member", 0},
		{f.stranger, f.pubOther, "admin", 1},
		{f.hiddenPerson, f.pubOther, "member", 0},
		{f.stranger, f.privOther, "admin", 1},
	} {
		mustExec(t, db,
			`INSERT INTO memberships (id, user_id, node_id, role, status, visible, joined_at) VALUES (?, ?, ?, ?, 'active', ?, ?)`,
			nextID(), m.user, m.node, m.role, m.visible, now)
	}

	// Charters: one public and one members-only in each room.
	f.membersDocOwn, f.membersDocOther = nextID(), nextID()
	for _, d := range []struct{ id, node, title, visibility string }{
		{nextID(), f.pubOwn, "Charter", "public"},
		{f.membersDocOwn, f.pubOwn, "House Rules", "members"},
		{nextID(), f.pubOther, "Charter", "public"},
		{f.membersDocOther, f.pubOther, "House Rules", "members"},
	} {
		mustExec(t, db,
			`INSERT INTO governance_docs (id, node_id, title, body, visibility, version, created_by) VALUES (?, ?, ?, 'The rule.', ?, 1, ?)`,
			d.id, d.node, d.title, d.visibility, f.insider)
	}

	// Events: one public and one members-only in each room.
	f.membersEventOwn, f.membersEventOther = nextID(), nextID()
	for _, e := range []struct{ id, node, title, visibility string }{
		{nextID(), f.pubOwn, "Open Show", "public"},
		{f.membersEventOwn, f.pubOwn, "Members Meeting", "members"},
		{nextID(), f.pubOther, "Park Show", "public"},
		{f.membersEventOther, f.pubOther, "Their Meeting", "members"},
	} {
		mustExec(t, db,
			`INSERT INTO events (id, node_id, created_by, title, description, location, starts_at, recurrence, visibility, created_at, updated_at)
			 VALUES (?, ?, ?, ?, '', 'Venue', ?, '', ?, ?, ?)`,
			e.id, e.node, f.insider, e.title, now, e.visibility, now, now)
	}

	// A proposal the ghost wrote before deleting, so the bundle has to carry
	// a tombstone to keep the record whole.
	f.proposalOwn = nextID()
	mustExec(t, db,
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, target_doc, proposed_body, created_at, updated_at)
		 VALUES (?, ?, ?, 'Amend the house rules', '', 'open', 'voting', 'house-rules.md', 'SECRET AMENDMENT TEXT', ?, ?)`,
		f.proposalOwn, f.pubOwn, f.ghost, now, now)
	mustExec(t, db, `INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')`,
		nextID(), f.proposalOwn, f.viewer)

	// A proposal in the other room amending THEIR members-only charter.
	otherProposal := nextID()
	f.proposalOther = otherProposal
	mustExec(t, db,
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, target_doc, proposed_body, created_at, updated_at)
		 VALUES (?, ?, ?, 'Amend their house rules', '', 'open', 'voting', 'house-rules.md', 'THEIR SECRET TEXT', ?, ?)`,
		otherProposal, f.pubOther, f.stranger, now, now)

	// Noticeboards in both rooms. Neither travels, not even the viewer's own
	// (docs/adr/081): the room is the members', and a person carries their
	// own notices out through the personal export.
	for _, n := range []struct{ node, author string }{{f.pubOwn, f.viewer}, {f.pubOther, f.stranger}} {
		notice := nextID()
		mustExec(t, db,
			`INSERT INTO notices (id, node_id, author_id, title, body) VALUES (?, ?, ?, 'The PA is broken', 'Again.')`,
			notice, n.node, n.author)
		mustExec(t, db,
			`INSERT INTO notice_replies (id, notice_id, author_id, body) VALUES (?, ?, ?, 'On it.')`,
			nextID(), notice, n.author)
	}

	// A calendar feed on each room. Only an admin sees the URL, and the
	// viewer administers neither.
	for _, node := range []string{f.pubOwn, f.pubOther} {
		mustExec(t, db,
			`INSERT INTO event_sources (id, node_id, type, url, added_by) VALUES (?, ?, 'ics', 'https://calendar.example/secret-token.ics', ?)`,
			nextID(), node, f.insider)
	}

	// Contact cards and a claim, neither of which is anybody's to carry out.
	mustExec(t, db, `UPDATE memberships SET share_contact = 1 WHERE user_id = ? AND node_id = ?`, f.hiddenPerson, f.pubOwn)
	mustExec(t, db,
		`INSERT INTO claim_requests (id, node_id, user_id, method, evidence, status) VALUES (?, ?, ?, 'email', 'me@venue.example', 'pending')`,
		nextID(), f.pubOther, f.stranger)

	return f
}

// memberFiles runs a member seamrip into an in-memory file set.
func memberFiles(t *testing.T, db *database.DB, viewerID string) map[string][]map[string]any {
	t.Helper()
	files := map[string][]map[string]any{}
	if err := MemberExport(db, viewerID, func(tab Table, items []map[string]any) error {
		files[tab.File] = items
		return nil
	}); err != nil {
		t.Fatalf("member export: %v", err)
	}
	return files
}

func has(items []map[string]any, key, want string) bool {
	for _, item := range items {
		if s, _ := item[key].(string); s == want {
			return true
		}
	}
	return false
}

func TestMemberExport_PrivatePatchNeedsARole(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)

	mine := memberFiles(t, db, f.viewer)
	if !has(mine["nodes.json"], "id", f.privOwn) {
		t.Error("a member of a private patch did not get it")
	}
	if has(mine["nodes.json"], "id", f.privOther) {
		t.Error("a private patch the viewer holds no role on travelled")
	}
	if !has(mine["nodes.json"], "id", f.pubOther) {
		t.Error("a public patch the viewer is not in should still travel")
	}

	theirs := memberFiles(t, db, f.stranger)
	if has(theirs["nodes.json"], "id", f.privOwn) {
		t.Error("a non-member carried out a private patch")
	}
	if !has(theirs["nodes.json"], "id", f.privOther) {
		t.Error("the stranger's own private patch did not travel for them")
	}
}

func TestMemberExport_HiddenMembershipStopsAtTheDoor(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)

	// docs/adr/006: a hidden membership stays visible inside the workspace,
	// so a member of that patch carries it. Outside, it does not exist.
	mine := memberFiles(t, db, f.viewer)
	if !hasMembership(mine, f.hiddenPerson, f.pubOwn) {
		t.Error("a hidden membership did not travel for a member of that patch")
	}
	if hasMembership(mine, f.hiddenPerson, f.pubOther) {
		t.Error("a hidden membership travelled to somebody outside that patch")
	}

	theirs := memberFiles(t, db, f.stranger)
	if hasMembership(theirs, f.hiddenPerson, f.pubOwn) {
		t.Error("an outsider carried out a hidden membership")
	}
}

// docs/adr/095: the patch's own answer rides on top of the member's. Without
// it this export is a route around a withheld roster — a member of one patch
// carrying out the member list of an unrelated patch that had taken its list
// down, which is the drift between two copies of the boundary that
// docs/adr/089 exists to stop.
func TestMemberExport_WithheldRosterStopsAtTheDoor(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)

	// pubOther is a public patch the viewer is not in. It takes its member
	// list down; the viewer's own rooms do not.
	mustExec(t, db, `UPDATE nodes SET public_member_list = 'nobody' WHERE id = ?`, f.pubOther)

	mine := memberFiles(t, db, f.viewer)
	if hasMembership(mine, f.stranger, f.pubOther) {
		t.Error("a withheld member list travelled to somebody outside that patch")
	}
	// The patch itself still travels — it is public, and this setting is
	// about who is listed, never about whether the patch can be seen.
	if !has(mine["nodes.json"], "id", f.pubOther) {
		t.Error("the patch stopped travelling; only its roster should have")
	}
	// And the viewer's own rooms are untouched.
	if !hasMembership(mine, f.hiddenPerson, f.pubOwn) {
		t.Error("a patch the viewer is inside lost rows it should keep")
	}

	// 'admins' is the middle rung: the admin row leaves, the member row
	// does not. The shared fixture gives pubOther a visible admin but no
	// visible plain member, so this test brings its own rather than moving
	// a row every other test in the file reads.
	mustExec(t, db, `UPDATE nodes SET public_member_list = 'admins' WHERE id = ?`, f.pubOther)
	plain := f.ghost
	mustExec(t, db,
		`INSERT INTO memberships (id, user_id, node_id, role, status, visible, joined_at)
		 VALUES (?, ?, ?, 'member', 'active', 1, '2026-01-01T00:00:00Z')`,
		nextID(), plain, f.pubOther)
	var admin string
	db.QueryRow(`SELECT user_id FROM memberships WHERE node_id = ? AND role = 'admin' AND visible = 1 LIMIT 1`, f.pubOther).Scan(&admin)
	if admin == "" {
		t.Fatal("fixture needs a visible admin on pubOther")
	}
	mine = memberFiles(t, db, f.viewer)
	if !hasMembership(mine, admin, f.pubOther) {
		t.Error("an admin row did not travel from a patch publishing its admins")
	}
	if hasMembership(mine, plain, f.pubOther) {
		t.Error("a member row travelled from a patch publishing only its admins")
	}
}

func hasMembership(files map[string][]map[string]any, userID, nodeID string) bool {
	for _, m := range files["memberships.json"] {
		u, _ := m["user_id"].(string)
		n, _ := m["node_id"].(string)
		if u == userID && n == nodeID {
			return true
		}
	}
	return false
}

func TestMemberExport_MembersOnlyCharterAndEvent(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)

	mine := memberFiles(t, db, f.viewer)
	if !has(mine["governance.json"], "id", f.membersDocOwn) {
		t.Error("a members-only charter did not travel for a member of that patch")
	}
	if has(mine["governance.json"], "id", f.membersDocOther) {
		t.Error("another patch's members-only charter travelled")
	}
	if !has(mine["events.json"], "id", f.membersEventOwn) {
		t.Error("a members-only event did not travel for a member of that patch")
	}
	if has(mine["events.json"], "id", f.membersEventOther) {
		t.Error("another patch's members-only event travelled")
	}

	// The amendment text mirrored into a proposal follows the charter, or a
	// members-only charter is one proposal away from being world-readable
	// (docs/adr/036).
	for _, p := range mine["proposals.json"] {
		body, _ := p["proposed_body"].(string)
		if strings.Contains(body, "THEIR SECRET TEXT") {
			t.Error("mirrored charter text leaked out of a patch the viewer is not in")
		}
	}
	found := false
	for _, p := range mine["proposals.json"] {
		if id, _ := p["id"].(string); id == f.proposalOwn {
			found = true
			if body, _ := p["proposed_body"].(string); body != "SECRET AMENDMENT TEXT" {
				t.Errorf("a member lost the amendment text of their own patch: %q", body)
			}
		}
	}
	if !found {
		t.Error("the viewer's own patch's proposal did not travel")
	}
}

func TestMemberExport_NeverTravels(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)
	mine := memberFiles(t, db, f.viewer)

	for _, file := range []string{
		"notices.json", "notice_replies.json", "claim_requests.json",
		"notification_preferences.json", "aggregators.json",
	} {
		if len(mine[file]) != 0 {
			t.Errorf("%s travelled in a member seamrip: %d rows", file, len(mine[file]))
		}
	}

	// A feed URL can carry a token, so it travels only for an admin of that
	// patch — and the viewer administers neither room.
	if len(mine["event_sources.json"]) != 0 {
		t.Errorf("a calendar feed travelled to a non-admin: %d rows", len(mine["event_sources.json"]))
	}
}

func TestMemberExport_PeopleAreStubs(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)
	mine := memberFiles(t, db, f.viewer)

	if len(mine["users.json"]) == 0 {
		t.Fatal("nobody travelled")
	}
	for _, u := range mine["users.json"] {
		id, _ := u["id"].(string)
		if u["email"] != nil {
			t.Errorf("user %s carried an email address", id)
		}
		if bio, _ := u["bio"].(string); bio != "" {
			t.Errorf("user %s carried a bio", id)
		}
		if phone, _ := u["contact_phone"].(string); phone != "" {
			t.Errorf("user %s carried a contact card", id)
		}
		if links, _ := u["links"].(string); links != "[]" {
			t.Errorf("user %s carried profile links: %q", id, links)
		}
		// Where somebody says they went is a profile field like the rest
		// (docs/adr/090), and the stub rule is about consent rather than
		// publicity.
		if u["moved_to"] != nil {
			t.Errorf("user %s carried a moved-to pointer: %v", id, u["moved_to"])
		}
		for _, forbidden := range []string{"private_key", "public_key", "ap_id", "feed_secret_hash"} {
			if _, present := u[forbidden]; present {
				t.Errorf("users.json leaks %s", forbidden)
			}
		}
	}

	// The stranger has no visible relationship to anything the viewer can
	// see except their own public patch's admin row, so they DO travel —
	// through that membership. The tombstone travels as a tombstone.
	var ghostSeen bool
	for _, u := range mine["users.json"] {
		if id, _ := u["id"].(string); id == f.ghost {
			ghostSeen = true
			if u["deleted_at"] == nil {
				t.Error("a deleted account arrived on the fork as a live one")
			}
			if name, _ := u["display_name"].(string); name != "" {
				t.Errorf("a tombstone carried a display name: %q", name)
			}
			if handle, _ := u["username"].(string); handle != "ghost" {
				t.Errorf("a tombstone lost the handle that keeps it retired: %q", handle)
			}
		}
	}
	if !ghostSeen {
		t.Error("the author of a travelling proposal did not travel, so the fork drops the proposal")
	}
}

// The closure property, stated as the failure it prevents: every user id any
// travelling row names has a users row in the bundle. Without it the import
// mints an id for a person who is not there and SQLite refuses the insert.
func TestMemberExport_EveryReferencedPersonTravels(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)
	mine := memberFiles(t, db, f.viewer)

	present := map[string]bool{SentinelUserID: true}
	for _, u := range mine["users.json"] {
		if id, _ := u["id"].(string); id != "" {
			present[id] = true
		}
	}

	for _, tab := range Tables() {
		if tab.Name == "users" {
			continue
		}
		cols, err := userRefColumns(db, tab.Name)
		if err != nil {
			t.Fatal(err)
		}
		for _, col := range cols {
			for _, row := range mine[tab.File] {
				id, _ := row[col].(string)
				if id != "" && !present[id] {
					t.Errorf("%s.%s names %s, who is not in the bundle", tab.Name, col, id)
				}
			}
		}
	}
}

// The round trip: a member's bundle imports into a fresh database and the
// fork arrives with the patches they could see, the people as stubs, and the
// memberships that the threads are inferred from.
func TestMemberExport_RoundTrip(t *testing.T) {
	src := testDB(t)
	f := seedTwoRooms(t, src)
	files := memberFiles(t, src, f.viewer)

	dst := testDB(t)
	_, results, err := Import(dst,
		func(file string) ([]map[string]any, error) { return files[file], nil },
		nextID)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	for _, r := range results {
		if r.Skipped > 0 {
			t.Errorf("table %s skipped %d rows importing a member seamrip", r.Table, r.Skipped)
		}
	}

	if n := count(t, dst, `SELECT COUNT(*) FROM nodes WHERE slug IN ('gallery-row','the-selvage','binns-park')`); n != 3 {
		t.Errorf("the fork arrived with %d of 3 visible patches", n)
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM nodes WHERE slug = 'back-room'`); n != 0 {
		t.Error("a private patch the member holds no role on reached the fork")
	}

	// Nobody can be signed in from this file.
	if n := count(t, dst, `SELECT COUNT(*) FROM users WHERE email IS NOT NULL AND username != '_system'`); n != 0 {
		t.Errorf("%d email addresses reached the fork", n)
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM users WHERE private_key IS NOT NULL`); n != 0 {
		t.Errorf("%d keys reached the fork", n)
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM notices`); n != 0 {
		t.Errorf("%d notices reached the fork", n)
	}

	// The stubs are enough to name people.
	if n := count(t, dst, `SELECT COUNT(*) FROM users WHERE username = 'weaver' AND display_name = 'Weaver'`); n != 1 {
		t.Error("the person who took the bundle is not in it under their own name")
	}

	// THE property the seamrip exists for: the shared-member overlap the
	// threads and the quilt are inferred from survives the move.
	overlap := count(t, dst, `
		SELECT COUNT(*) FROM memberships m1
		JOIN memberships m2 ON m1.user_id = m2.user_id AND m1.node_id != m2.node_id
		WHERE m1.role IN ('admin','member') AND m2.role IN ('admin','member')`)
	if overlap < 4 {
		t.Errorf("member overlap lost: got %d directed overlap rows, want at least 4", overlap)
	}

	// The record stays a record: the proposal keeps its proposer, even
	// though the proposer is a tombstone.
	if n := count(t, dst, `SELECT COUNT(*) FROM proposals p JOIN users u ON u.id = p.author_id
	                        WHERE p.title = 'Amend the house rules' AND u.deleted_at IS NOT NULL`); n != 1 {
		t.Error("the proposal lost its proposer across the fork")
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM votes`); n != 1 {
		t.Errorf("the tally lost its votes: %d", n)
	}

	var violations int
	if err := dst.QueryRow(`SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&violations); err != nil {
		t.Fatalf("foreign key check: %v", err)
	}
	if violations != 0 {
		t.Errorf("the fork has %d foreign key violations", violations)
	}
}

// A proposal is not public deliberation any more — it is public only where
// the patch says so
// (docs/adr/2026-09-18-the-default-should-match-the-assumption.md).
//
// The member-view rule used to carry proposals from every visible node, on a
// comment that said "a proposal is public deliberation". Left that way it
// would have been the seamrip's version of the federation hole: a patch
// closes its record, and any member of any other patch exports its proposals
// wholesale. TestEveryTableHasAMemberViewRule cannot catch this, because
// `proposals` has a rule — it would simply have been the wrong one.
func TestMemberView_ProposalsFollowTheRecordSetting(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)

	// pubOther is a public patch the viewer is not in. Its record is closed,
	// which is what a patch created through the product now is.
	mine := memberFiles(t, db, f.viewer)
	if has(mine["proposals.json"], "id", f.proposalOther) {
		t.Error("a closed patch's proposal travelled to somebody who is not in it")
	}
	// Their own patch is unaffected: being inside the room is the other half
	// of the predicate.
	if !has(mine["proposals.json"], "id", f.proposalOwn) {
		t.Error("the viewer's own patch's proposal stopped travelling")
	}

	// And a patch that publishes its record travels to anyone who can see the
	// patch at all, exactly as before.
	mustExec(t, db, `UPDATE nodes SET public_governance_record = 'everyone' WHERE id = ?`, f.pubOther)
	mine = memberFiles(t, db, f.viewer)
	if !has(mine["proposals.json"], "id", f.proposalOther) {
		t.Error("an open patch's proposal did not travel")
	}
	// Opening the record does not open the charter: the mirrored amendment
	// text still follows the document's own visibility (docs/adr/036), which
	// is why these are two gates and not one.
	for _, p := range mine["proposals.json"] {
		if id, _ := p["id"].(string); id == f.proposalOther {
			if body, _ := p["proposed_body"].(string); strings.Contains(body, "THEIR SECRET TEXT") {
				t.Error("an open record leaked a members-only charter's mirrored text")
			}
		}
	}
}

// Edit rights and who asked for a link are handshake bookkeeping
// (docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-share-the-pen.md):
// the API states them to the two sides of a link and nobody else, so a
// member seamrip carries them only for an admin of either side. The admin
// seamrip is a custody transfer and carries them whole.
func TestMemberExport_LinkBookkeepingStaysWithItsSides(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)

	// A public event on Gallery Row, co-hosted by Binns Park with edit
	// rights. The insider admins Gallery Row, the stranger admins Binns
	// Park, the viewer is a member of Gallery Row only, the hidden person
	// a member of both, and the outsider is in nothing.
	shared := nextID()
	mustExec(t, db,
		`INSERT INTO events (id, node_id, created_by, title, description, location, starts_at, recurrence, visibility, created_at, updated_at)
		 VALUES (?, ?, ?, 'Shared Show', '', 'Venue', '2026-01-01T00:00:00Z', '', 'public', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		shared, f.pubOwn, f.insider)
	link := nextID()
	mustExec(t, db,
		`INSERT INTO event_links (id, event_id, node_id, status, initiated_by, requested_by, can_edit, confirmed_at)
		 VALUES (?, ?, ?, 'confirmed', 'owner', ?, 1, '2026-01-01T00:00:00Z')`,
		link, shared, f.pubOther, f.insider)
	outsider := nextID()
	mustExec(t, db,
		`INSERT INTO users (id, email, username, display_name, role, created_at, updated_at)
		 VALUES (?, 'outside@example.com', 'outsider', 'Outsider', 'member', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		outsider)

	linkRow := func(t *testing.T, files map[string][]map[string]any) map[string]any {
		t.Helper()
		for _, item := range files["event_links.json"] {
			if s, _ := item["id"].(string); s == link {
				return item
			}
		}
		t.Fatal("the link of a public event between two public patches did not travel")
		return nil
	}
	canEdit := func(item map[string]any) int64 {
		n, _ := item["can_edit"].(int64)
		return n
	}

	for _, tc := range []struct {
		name   string
		viewer string
		sees   bool
	}{
		{"an admin of the event's own patch", f.insider, true},
		{"an admin of the linked patch", f.stranger, true},
		{"a member of one side only", f.viewer, false},
		{"a member of both sides who administers neither", f.hiddenPerson, false},
		{"a person in neither patch", outsider, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := memberFiles(t, db, tc.viewer)
			item := linkRow(t, files)
			if tc.sees {
				if canEdit(item) != 1 {
					t.Errorf("can_edit = %v, want 1", item["can_edit"])
				}
				if s, _ := item["requested_by"].(string); s != f.insider {
					t.Errorf("requested_by = %v, want the insider", item["requested_by"])
				}
				return
			}
			if canEdit(item) != 0 {
				t.Errorf("can_edit = %v travelled to somebody who speaks for neither side", item["can_edit"])
			}
			if s, _ := item["requested_by"].(string); s != SentinelUserID {
				t.Errorf("requested_by = %v travelled to somebody who speaks for neither side", item["requested_by"])
			}

			// Blanked, not broken: requested_by is NOT NULL, and the fork
			// has to take the row.
			dst := testDB(t)
			if _, _, err := Import(dst,
				func(file string) ([]map[string]any, error) { return files[file], nil },
				nextID); err != nil {
				t.Fatalf("import: %v", err)
			}
			if n := count(t, dst, `SELECT COUNT(*) FROM event_links WHERE can_edit = 0 AND requested_by = ?`, SentinelUserID); n != 1 {
				t.Errorf("the fork has %d blanked links, want 1", n)
			}
		})
	}

	t.Run("the admin seamrip carries both whole", func(t *testing.T) {
		files := map[string][]map[string]any{}
		if err := Export(db, func(tab Table, items []map[string]any) error {
			files[tab.File] = items
			return nil
		}); err != nil {
			t.Fatalf("export: %v", err)
		}
		item := linkRow(t, files)
		if canEdit(item) != 1 {
			t.Errorf("admin export can_edit = %v, want 1", item["can_edit"])
		}
		if s, _ := item["requested_by"].(string); s != f.insider {
			t.Errorf("admin export requested_by = %v, want the insider", item["requested_by"])
		}
	})
}

func TestMemberExport_AttestationNamesFollowRecordSetting(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)
	now := "2026-01-01T00:00:00Z"

	// A user referenced ONLY by an attestation on pubOther (whose record is closed by default).
	attPerson := nextID()
	mustExec(t, db,
		`INSERT INTO users (id, email, username, display_name, role, created_at, updated_at)
		 VALUES (?, 'attperson@example.com', 'attperson', 'Att Person', 'member', ?, ?)`,
		attPerson, now, now)

	attID := nextID()
	nameID := nextID()
	mustExec(t, db,
		`INSERT INTO attestations (id, node_id, kind, decided_at, summary, recorded_by, created_at)
		 VALUES (?, ?, 'leadership', '2026-01-01', 'Annual meeting', ?, ?)`,
		attID, f.pubOther, f.stranger, now)
	mustExec(t, db,
		`INSERT INTO attestation_names (id, attestation_id, user_id, display_name, position, effect)
		 VALUES (?, ?, ?, 'Att Person', 0, 'seated')`,
		nameID, attID, attPerson)

	// Outsider on closed record: neither attestation nor its names nor the referenced user stub travel.
	mine := memberFiles(t, db, f.viewer)
	if has(mine["attestations.json"], "id", attID) {
		t.Error("closed record attestation travelled to an outsider")
	}
	if has(mine["attestation_names.json"], "id", nameID) {
		t.Error("closed record attestation_names row travelled to an outsider")
	}
	if has(mine["users.json"], "id", attPerson) {
		t.Error("user referenced only by closed-record attestation leaked into users.json")
	}

	// Insider on closed record: sees both.
	theirs := memberFiles(t, db, f.stranger)
	if !has(theirs["attestations.json"], "id", attID) || !has(theirs["attestation_names.json"], "id", nameID) {
		t.Error("insider did not carry their own patch's attestation and names")
	}

	// Once pubOther opens its governance record, the outsider carries both.
	mustExec(t, db, `UPDATE nodes SET public_governance_record = 'everyone' WHERE id = ?`, f.pubOther)
	mine = memberFiles(t, db, f.viewer)
	if !has(mine["attestations.json"], "id", attID) || !has(mine["attestation_names.json"], "id", nameID) {
		t.Error("open record attestation and names did not travel to outsider")
	}
	if !has(mine["users.json"], "id", attPerson) {
		t.Error("open record attestation user did not enter users.json closure")
	}
}

func TestMemberExport_ExcludesArchivedAndPendingReviewNodes(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)
	now := "2026-01-01T00:00:00Z"

	archived := nextID()
	pending := nextID()
	for _, n := range []struct{ id, slug, status string }{
		{archived, "old-archived", "archived"},
		{pending, "unapproved-sub", "pending_review"},
	} {
		mustExec(t, db,
			`INSERT INTO nodes (id, owner_id, name, slug, description, visibility, membership_policy, status, created_at, updated_at)
			 VALUES (?, ?, ?, ?, '', 'public', 'open', ?, ?, ?)`,
			n.id, f.viewer, n.slug, n.slug, n.status, now, now)
	}
	// Even if the viewer was an active admin of the archived patch and had a feed
	// and notification config on it, none of those rows may travel or dangle on import.
	mustExec(t, db,
		`INSERT INTO memberships (id, user_id, node_id, role, status, visible, joined_at)
		 VALUES (?, ?, ?, 'admin', 'active', 1, ?)`,
		nextID(), f.viewer, archived, now)
	srcID := nextID()
	mustExec(t, db,
		`INSERT INTO event_sources (id, node_id, type, url, added_by)
		 VALUES (?, ?, 'ics', 'https://archived.example/feed.ics', ?)`,
		srcID, archived, f.viewer)
	mustExec(t, db,
		`INSERT INTO patch_notification_config (node_id, category, enabled)
		 VALUES (?, 'events', 1)`,
		archived)

	mine := memberFiles(t, db, f.viewer)
	if has(mine["nodes.json"], "id", archived) {
		t.Error("archived patch travelled in member seamrip")
	}
	if has(mine["nodes.json"], "id", pending) {
		t.Error("pending_review submission travelled in member seamrip")
	}
	if has(mine["event_sources.json"], "id", srcID) {
		t.Error("event source of an archived patch travelled in member seamrip")
	}
	if has(mine["patch_notification_config.json"], "node_id", archived) {
		t.Error("notification config of an archived patch travelled in member seamrip")
	}

	// Import cleanly with zero skipped rows or FK violations.
	dst := testDB(t)
	_, results, err := Import(dst,
		func(file string) ([]map[string]any, error) { return mine[file], nil },
		nextID)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	for _, r := range results {
		if r.Skipped > 0 {
			t.Errorf("table %s skipped %d rows", r.Table, r.Skipped)
		}
	}
	var violations int
	if err := dst.QueryRow(`SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&violations); err != nil {
		t.Fatalf("foreign key check: %v", err)
	}
	if violations != 0 {
		t.Errorf("foreign key violations after import: %d", violations)
	}
}

func TestMemberExport_NonActiveMembershipsRequireAdmin(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)
	now := "2026-01-01T00:00:00Z"

	statuses := []string{"invited", "pending", "banned", "left"}
	byStatus := map[string]string{}
	for _, st := range statuses {
		uid := nextID()
		byStatus[st] = uid
		mustExec(t, db,
			`INSERT INTO users (id, email, username, display_name, role, created_at, updated_at)
			 VALUES (?, ?, ?, ?, 'member', ?, ?)`,
			uid, st+"@example.com", "user-"+st, st, now, now)
		var invitedBy any
		if st == "invited" {
			invitedBy = f.insider
		}
		mustExec(t, db,
			`INSERT INTO memberships (id, user_id, node_id, role, status, visible, joined_at, invited_by)
			 VALUES (?, ?, ?, 'member', ?, 1, ?, ?)`,
			nextID(), uid, f.pubOwn, st, now, invitedBy)
	}

	// Viewer's own invited row on another patch must still travel (user_id = ?).
	mustExec(t, db,
		`INSERT INTO memberships (id, user_id, node_id, role, status, visible, joined_at, invited_by)
		 VALUES (?, ?, ?, 'member', 'invited', 1, ?, ?)`,
		nextID(), f.viewer, f.pubOther, now, f.stranger)

	// viewer is an ordinary member of pubOwn (not admin).
	mine := memberFiles(t, db, f.viewer)
	for _, st := range statuses {
		uid := byStatus[st]
		if hasMembership(mine, uid, f.pubOwn) {
			t.Errorf("ordinary member received %s membership row on their patch", st)
		}
		if has(mine["users.json"], "id", uid) {
			t.Errorf("ordinary member received users stub for %s membership", st)
		}
	}
	if !hasMembership(mine, f.viewer, f.pubOther) {
		t.Error("viewer lost their own invited membership row")
	}

	// insider is an admin of pubOwn and MUST see all four non-active rows.
	adminFiles := memberFiles(t, db, f.insider)
	for _, st := range statuses {
		uid := byStatus[st]
		if !hasMembership(adminFiles, uid, f.pubOwn) {
			t.Errorf("patch admin did not receive %s membership row on their patch", st)
		}
	}
}

func TestMemberExport_WithheldIdentitiesOnNodesAndSeatsBlankedAndImportable(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)
	now := "2026-01-01T00:00:00Z"

	mkUser := func(handle string) string {
		uid := nextID()
		mustExec(t, db,
			`INSERT INTO users (id, email, username, display_name, role, created_at, updated_at)
			 VALUES (?, ?, ?, ?, 'member', ?, ?)`,
			uid, handle+"@example.com", handle, handle, now, now)
		return uid
	}

	// Patch 1: public_member_list = 'nobody' -> owner, successor, and seat holder all withheld from outsiders.
	ownerClosed := mkUser("owner-closed")
	heirClosed := mkUser("heir-closed")
	holderClosed := mkUser("holder-closed")
	pubClosed := nextID()
	mustExec(t, db,
		`INSERT INTO nodes (id, owner_id, designated_successor_id, name, slug, description, visibility, membership_policy, status, public_member_list, created_at, updated_at)
		 VALUES (?, ?, ?, 'Closed Roster Patch', 'closed-roster-patch', '', 'public', 'open', 'active', 'nobody', ?, ?)`,
		pubClosed, ownerClosed, heirClosed, now, now)
	mustExec(t, db, `INSERT INTO memberships (id, user_id, node_id, role, status, visible, joined_at) VALUES (?, ?, ?, 'admin', 'active', 1, ?)`, nextID(), ownerClosed, pubClosed, now)
	mustExec(t, db, `INSERT INTO memberships (id, user_id, node_id, role, status, visible, joined_at) VALUES (?, ?, ?, 'member', 'active', 1, ?)`, nextID(), heirClosed, pubClosed, now)
	mustExec(t, db, `INSERT INTO memberships (id, user_id, node_id, role, status, visible, joined_at) VALUES (?, ?, ?, 'admin', 'active', 1, ?)`, nextID(), holderClosed, pubClosed, now)
	seatClosed := nextID()
	mustExec(t, db, `INSERT INTO seats (id, node_id, holder_id, term_ends_at, created_at) VALUES (?, ?, ?, '2027-09-01', ?)`, seatClosed, pubClosed, holderClosed, now)

	// Patch 2: public_member_list = 'everyone', but owner/successor/holder all have visible = 0.
	ownerHidden := mkUser("owner-hidden")
	heirHidden := mkUser("heir-hidden")
	holderHidden := mkUser("holder-hidden")
	pubHidden := nextID()
	mustExec(t, db,
		`INSERT INTO nodes (id, owner_id, designated_successor_id, name, slug, description, visibility, membership_policy, status, public_member_list, created_at, updated_at)
		 VALUES (?, ?, ?, 'Hidden People Patch', 'hidden-people-patch', '', 'public', 'open', 'active', 'everyone', ?, ?)`,
		pubHidden, ownerHidden, heirHidden, now, now)
	mustExec(t, db, `INSERT INTO memberships (id, user_id, node_id, role, status, visible, joined_at) VALUES (?, ?, ?, 'admin', 'active', 0, ?)`, nextID(), ownerHidden, pubHidden, now)
	mustExec(t, db, `INSERT INTO memberships (id, user_id, node_id, role, status, visible, joined_at) VALUES (?, ?, ?, 'member', 'active', 0, ?)`, nextID(), heirHidden, pubHidden, now)
	mustExec(t, db, `INSERT INTO memberships (id, user_id, node_id, role, status, visible, joined_at) VALUES (?, ?, ?, 'admin', 'active', 0, ?)`, nextID(), holderHidden, pubHidden, now)
	seatHidden := nextID()
	mustExec(t, db, `INSERT INTO seats (id, node_id, holder_id, term_ends_at, created_at) VALUES (?, ?, ?, '2027-09-01', ?)`, seatHidden, pubHidden, holderHidden, now)

	// Patch 3: public_member_list = 'admins' -> visible admin owner travels, plain-member successor does not.
	ownerAdmins := mkUser("owner-admins")
	heirAdmins := mkUser("heir-admins")
	pubAdmins := nextID()
	mustExec(t, db,
		`INSERT INTO nodes (id, owner_id, designated_successor_id, name, slug, description, visibility, membership_policy, status, public_member_list, created_at, updated_at)
		 VALUES (?, ?, ?, 'Admins Only Patch', 'admins-only-patch', '', 'public', 'open', 'active', 'admins', ?, ?)`,
		pubAdmins, ownerAdmins, heirAdmins, now, now)
	mustExec(t, db, `INSERT INTO memberships (id, user_id, node_id, role, status, visible, joined_at) VALUES (?, ?, ?, 'admin', 'active', 1, ?)`, nextID(), ownerAdmins, pubAdmins, now)
	mustExec(t, db, `INSERT INTO memberships (id, user_id, node_id, role, status, visible, joined_at) VALUES (?, ?, ?, 'member', 'active', 1, ?)`, nextID(), heirAdmins, pubAdmins, now)

	// Export as outsider (f.viewer).
	mine := memberFiles(t, db, f.viewer)
	findRow := func(file, id string) map[string]any {
		for _, row := range mine[file] {
			if s, _ := row["id"].(string); s == id {
				return row
			}
		}
		t.Fatalf("%s missing row %s", file, id)
		return nil
	}

	for _, tc := range []struct {
		name   string
		nodeID string
		seatID string
		users  []string
	}{
		{"closed roster", pubClosed, seatClosed, []string{ownerClosed, heirClosed, holderClosed}},
		{"hidden memberships", pubHidden, seatHidden, []string{ownerHidden, heirHidden, holderHidden}},
	} {
		nRow := findRow("nodes.json", tc.nodeID)
		if got, _ := nRow["owner_id"].(string); got != SentinelUserID {
			t.Errorf("%s: owner_id = %q, want SentinelUserID", tc.name, got)
		}
		if nRow["designated_successor_id"] != nil {
			t.Errorf("%s: designated_successor_id = %v, want nil", tc.name, nRow["designated_successor_id"])
		}
		sRow := findRow("seats.json", tc.seatID)
		if sRow["holder_id"] != nil {
			t.Errorf("%s: seat holder_id = %v, want nil", tc.name, sRow["holder_id"])
		}
		for _, uid := range tc.users {
			if has(mine["users.json"], "id", uid) {
				t.Errorf("%s: withheld user %s leaked into users.json", tc.name, uid)
			}
		}
	}

	adminsNode := findRow("nodes.json", pubAdmins)
	if got, _ := adminsNode["owner_id"].(string); got != ownerAdmins {
		t.Errorf("admins-only roster: visible admin owner_id = %q, want %q", got, ownerAdmins)
	}
	if adminsNode["designated_successor_id"] != nil {
		t.Errorf("admins-only roster: member successor leaked: %v", adminsNode["designated_successor_id"])
	}
	if has(mine["users.json"], "id", heirAdmins) {
		t.Error("admins-only roster: member successor stub leaked into users.json")
	}

	// Insider on pubClosed still sees the real identities.
	insiderFiles := memberFiles(t, db, ownerClosed)
	var closedNode, closedSeat map[string]any
	for _, r := range insiderFiles["nodes.json"] {
		if r["id"] == pubClosed {
			closedNode = r
		}
	}
	for _, r := range insiderFiles["seats.json"] {
		if r["id"] == seatClosed {
			closedSeat = r
		}
	}
	if closedNode["owner_id"] != ownerClosed || closedNode["designated_successor_id"] != heirClosed || closedSeat["holder_id"] != holderClosed {
		t.Errorf("insider lost identities on their own closed patch: node=%v seat=%v", closedNode, closedSeat)
	}

	// Redacted outsider bundle imports cleanly with 0 skipped rows and 0 FK violations.
	dst := testDB(t)
	_, results, err := Import(dst,
		func(file string) ([]map[string]any, error) { return mine[file], nil },
		nextID)
	if err != nil {
		t.Fatalf("import redacted bundle: %v", err)
	}
	for _, r := range results {
		if r.Skipped > 0 {
			t.Errorf("table %s skipped %d rows importing redacted bundle", r.Table, r.Skipped)
		}
	}
	var violations int
	if err := dst.QueryRow(`SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&violations); err != nil {
		t.Fatalf("foreign key check: %v", err)
	}
	if violations != 0 {
		t.Errorf("redacted bundle produced %d foreign key violations", violations)
	}
}

func TestMemberExport_ApprovedTagBlanksDecisionMetadataAndApproverStub(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)
	now := "2026-01-01T00:00:00Z"

	suggester := nextID()
	approver := nextID()
	for _, u := range []struct{ id, handle string }{
		{suggester, "tag-coiner"},
		{approver, "tag-approver"},
	} {
		mustExec(t, db,
			`INSERT INTO users (id, email, username, display_name, role, created_at, updated_at)
			 VALUES (?, ?, ?, ?, 'admin', ?, ?)`,
			u.id, u.handle+"@example.com", u.handle, u.handle, now, now)
	}

	tagID := nextID()
	mustExec(t, db,
		`INSERT INTO tags (id, name, status, suggested_by, decided_by, decided_at, created_at)
		 VALUES (?, 'ceramics', 'approved', ?, ?, ?, ?)`,
		tagID, suggester, approver, now, now)

	mine := memberFiles(t, db, f.viewer)

	var foundTag map[string]any
	for _, row := range mine["tags.json"] {
		if id, _ := row["id"].(string); id == tagID {
			foundTag = row
			break
		}
	}
	if foundTag == nil {
		t.Fatal("approved tag did not travel in member seamrip")
	}
	if foundTag["suggested_by"] != nil {
		t.Errorf("tags.json leaked suggested_by = %v", foundTag["suggested_by"])
	}
	if foundTag["decided_by"] != nil {
		t.Errorf("tags.json leaked decided_by = %v", foundTag["decided_by"])
	}
	if foundTag["decided_at"] != nil {
		t.Errorf("tags.json leaked decided_at = %v", foundTag["decided_at"])
	}
	if has(mine["users.json"], "id", suggester) {
		t.Error("tag suggester leaked into users.json via FK closure")
	}
	if has(mine["users.json"], "id", approver) {
		t.Error("approving admin leaked into users.json via tags.decided_by FK closure")
	}
}
