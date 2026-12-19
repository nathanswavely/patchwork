package seamrip

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	patchwork "github.com/patchwork-toolkit/patchwork"
	"github.com/patchwork-toolkit/patchwork/internal/database"
)

func testDB(t *testing.T) *database.DB {
	t.Helper()
	tmp, err := os.CreateTemp("", "seamrip-test-*.db")
	if err != nil {
		t.Fatal(err)
	}
	tmp.Close()
	t.Cleanup(func() { os.Remove(tmp.Name()) })

	migrations, err := fs.Sub(patchwork.MigrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(tmp.Name(), migrations)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

var idCounter int

func nextID() string {
	idCounter++
	return fmt.Sprintf("019f0000-0000-7000-8000-%012d", idCounter)
}

func mustExec(t *testing.T, db *database.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
}

func count(t *testing.T, db *database.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", q, err)
	}
	return n
}

// seedSource builds a small community: three users, two patches with
// overlapping members, an event, a proposal with votes and a threaded
// comment, a governance doc, tags, and notification preferences.
func seedSource(t *testing.T, db *database.DB) {
	u1, u2, u3 := nextID(), nextID(), nextID()
	n1, n2 := nextID(), nextID()
	now := "2026-01-01T00:00:00Z"

	for i, u := range []string{u1, u2, u3} {
		mustExec(t, db,
			`INSERT INTO users (id, email, username, display_name, role, created_at, updated_at) VALUES (?, ?, ?, ?, 'member', ?, ?)`,
			u, fmt.Sprintf("user%d@example.com", i+1), fmt.Sprintf("user%d", i+1), fmt.Sprintf("User %d", i+1), now, now)
	}

	for i, n := range []string{n1, n2} {
		mustExec(t, db,
			`INSERT INTO nodes (id, owner_id, name, slug, description, visibility, membership_policy, status, activated_at, created_at, updated_at) VALUES (?, ?, ?, ?, '', 'public', 'open', 'active', ?, ?, ?)`,
			n, u1, fmt.Sprintf("Patch %d", i+1), fmt.Sprintf("patch-%d", i+1), "2026-02-02T00:00:00.000Z", now, now)
	}

	// u1 and u2 are members of BOTH patches (overlap = 2); u3 follows n1.
	for _, m := range []struct {
		user, node, role string
	}{
		{u1, n1, "admin"}, {u2, n1, "member"}, {u3, n1, "follower"},
		{u1, n2, "admin"}, {u2, n2, "member"},
	} {
		mustExec(t, db,
			`INSERT INTO memberships (id, user_id, node_id, role, status, joined_at) VALUES (?, ?, ?, ?, 'active', ?)`,
			nextID(), m.user, m.node, m.role, now)
	}

	// A patch's image is a URL it owns, so the reference travels even though
	// the bytes were never the instance's to move (docs/adr/007).
	mustExec(t, db,
		`UPDATE nodes SET image_url = 'https://cdn.example/patch-1.jpg', image_alt = 'The storefront' WHERE id = ?`, n1)

	// Choices a fork must not silently reverse: a member who hid a membership
	// (docs/adr/006), a patch that closed its door to event suggestions
	// (docs/adr/026), and a person's profile links.
	mustExec(t, db, `UPDATE memberships SET visible = 0 WHERE user_id = ? AND node_id = ?`, u2, n1)
	// user2 shares a contact card with n1 only (docs/adr/080).
	mustExec(t, db, `UPDATE users SET contact_phone = '+1 717 555 0100', contact_note = 'Signal only' WHERE id = ?`, u2)
	mustExec(t, db, `UPDATE memberships SET share_contact = 1 WHERE user_id = ? AND node_id = ?`, u2, n1)
	mustExec(t, db, `UPDATE nodes SET accept_event_suggestions = 0 WHERE id = ?`, n2)
	mustExec(t, db, `UPDATE users SET links = '[{"url":"https://example.com","label":"Site"}]' WHERE id = ?`, u1)

	// A patch and a person who have already said where they went
	// (docs/adr/090). Both pointers travel: the fork is what somebody
	// followed the pointer to, and a chain of moves that forgets its last
	// hop strands anyone reading it from the far end.
	mustExec(t, db, `UPDATE nodes SET moved_to = 'https://newer.example/patches/patch-2' WHERE id = ?`, n2)
	mustExec(t, db, `UPDATE users SET moved_to = 'https://newer.example/users/user3' WHERE id = ?`, u3)

	tag := nextID()
	mustExec(t, db, `INSERT INTO tags (id, name) VALUES (?, 'music')`, tag)
	mustExec(t, db, `INSERT INTO node_tags (node_id, tag_id) VALUES (?, ?)`, n1, tag)

	ev := nextID()
	mustExec(t, db,
		`INSERT INTO events (id, node_id, created_by, title, description, location, starts_at, recurrence, visibility, created_at, updated_at) VALUES (?, ?, ?, 'Show', '', 'Venue', ?, '', 'public', ?, ?)`,
		ev, n1, u1, now, now, now)

	// The show is also n2's (docs/adr/032): a confirmed link, and a doorway to
	// a band on another quilt.
	mustExec(t, db,
		`INSERT INTO event_links (id, event_id, node_id, status, initiated_by, requested_by, confirmed_at)
		 VALUES (?, ?, ?, 'confirmed', 'owner', ?, ?)`,
		nextID(), ev, n2, u1, now)
	mustExec(t, db,
		`INSERT INTO event_mentions (id, event_id, host, slug, name) VALUES (?, ?, 'other.example', 'the-band', 'The Band')`,
		nextID(), ev)

	// A second event carrying a link nobody confirmed. A fork cannot carry a
	// handshake half-finished, and a pending link is invisible everywhere.
	ev2 := nextID()
	mustExec(t, db,
		`INSERT INTO events (id, node_id, created_by, title, description, location, starts_at, recurrence, visibility, created_at, updated_at) VALUES (?, ?, ?, 'Workshop', '', 'Shop', ?, '', 'public', ?, ?)`,
		ev2, n2, u1, now, now, now)
	mustExec(t, db,
		`INSERT INTO event_links (id, event_id, node_id, status, initiated_by, requested_by)
		 VALUES (?, ?, ?, 'pending', 'linked', ?)`,
		nextID(), ev2, n1, u2)

	prop := nextID()
	mustExec(t, db,
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, created_at, updated_at) VALUES (?, ?, ?, 'Prop', '', 'open', 'voting', ?, ?)`,
		prop, n1, u1, now, now)
	mustExec(t, db,
		`INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')`,
		nextID(), prop, u1)
	mustExec(t, db,
		`INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'reject')`,
		nextID(), prop, u2)

	parent := nextID()
	child := nextID()
	// Insert child-before-parent in export order is not controllable, but
	// exercise threading either way.
	mustExec(t, db,
		`INSERT INTO proposal_comments (id, proposal_id, author_id, body) VALUES (?, ?, ?, 'root')`,
		parent, prop, u1)
	mustExec(t, db,
		`INSERT INTO proposal_comments (id, proposal_id, parent_id, author_id, body) VALUES (?, ?, ?, ?, 'reply')`,
		child, prop, parent, u2)
	// u2's reject says why, in the reply: the vote links to a comment.
	mustExec(t, db, `UPDATE votes SET comment_id = ? WHERE proposal_id = ? AND user_id = ?`, child, prop, u2)
	mustExec(t, db,
		`INSERT INTO comment_reactions (id, comment_id, user_id, emoji) VALUES (?, ?, ?, '+1')`,
		nextID(), parent, u2)

	mustExec(t, db,
		`INSERT INTO governance_docs (id, node_id, title, body, version, created_by) VALUES (?, ?, 'Lining', 'Be kind.', 1, ?)`,
		nextID(), n1, u1)

	mustExec(t, db,
		`INSERT INTO notification_preferences (id, user_id, notification_type, channel, enabled) VALUES (?, ?, 'proposal', 'email', 0)`,
		nextID(), u2)

	// An elected council on n2: two seats with a term end, and the election
	// that filled them — the proposal, who stood, and who approved whom
	// (docs/adr/051).
	seatA, seatB := nextID(), nextID()
	mustExec(t, db,
		`INSERT INTO seats (id, node_id, holder_id, term_ends_at, created_at) VALUES (?, ?, ?, '2027-03-01', ?)`,
		seatA, n2, u1, now)
	// A vacant chair: it exists, it will be contested, nobody holds it.
	mustExec(t, db,
		`INSERT INTO seats (id, node_id, holder_id, term_ends_at, created_at) VALUES (?, ?, NULL, '2027-03-01', ?)`,
		seatB, n2, now)

	election := nextID()
	mustExec(t, db,
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, proposal_type,
		 seats_contested, nominations_close_at, voting_terms, created_at, updated_at)
		 VALUES (?, ?, ?, 'Council election', '', 'open', 'voting', 'membership', 2, ?,
		 '{"decision_method":"majority","quorum_percent":40}', ?, ?)`,
		election, n2, u1, now, now, now)
	candA, candB := nextID(), nextID()
	mustExec(t, db,
		`INSERT INTO election_candidates (id, proposal_id, user_id, created_at) VALUES (?, ?, ?, ?)`,
		candA, election, u1, now)
	mustExec(t, db,
		`INSERT INTO election_candidates (id, proposal_id, user_id, created_at) VALUES (?, ?, ?, ?)`,
		candB, election, u2, now)
	// u1 approves both; u2 approves only u1. An approval ballot is rows.
	for _, b := range []struct{ voter, cand string }{{u1, candA}, {u1, candB}, {u2, candA}} {
		mustExec(t, db,
			`INSERT INTO election_ballots (id, proposal_id, voter_id, candidate_id, created_at) VALUES (?, ?, ?, ?, ?)`,
			nextID(), election, b.voter, b.cand, now)
	}

	// Things that must NOT travel.
	mustExec(t, db,
		`INSERT INTO sessions (id, user_id, token, expires_at) VALUES (?, ?, 'tok', '2027-01-01T00:00:00Z')`,
		nextID(), u1)
	mustExec(t, db, `UPDATE users SET private_key = 'SECRET', public_key = 'PUB', ap_id = 'https://old.example/ap/users/x' WHERE id = ?`, u1)
}

// A reject whose reason comment cannot be imported still imports, unlinked:
// dropping the vote could flip a consensus outcome on the fork.
func TestImportKeepsAVoteWhoseReasonCommentIsMissing(t *testing.T) {
	src := testDB(t)
	seedSource(t, src)
	files := map[string][]map[string]any{}
	if err := Export(src, func(tab Table, items []map[string]any) error {
		files[tab.File] = items
		return nil
	}); err != nil {
		t.Fatalf("export: %v", err)
	}
	// Lose the linked comment ("reply") from the archive.
	var kept []map[string]any
	for _, row := range files["proposal_comments.json"] {
		if row["body"] != "reply" {
			kept = append(kept, row)
		}
	}
	files["proposal_comments.json"] = kept

	dst := testDB(t)
	_, results, err := Import(dst,
		func(file string) ([]map[string]any, error) { return files[file], nil }, nextID)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	for _, r := range results {
		if r.Table == "votes" && r.Skipped > 0 {
			t.Errorf("votes skipped %d rows", r.Skipped)
		}
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM votes WHERE value = 'reject' AND comment_id IS NULL`); n != 1 {
		t.Errorf("the reject should import unlinked: got %d, want 1", n)
	}
}

func TestRoundTrip(t *testing.T) {
	src := testDB(t)
	seedSource(t, src)

	// Export to an in-memory file set.
	files := map[string][]map[string]any{}
	err := Export(src, func(tab Table, items []map[string]any) error {
		files[tab.File] = items
		return nil
	})
	if err != nil {
		t.Fatalf("export: %v", err)
	}

	// Nothing secret in the users export.
	for _, u := range files["users.json"] {
		for _, forbidden := range []string{"private_key", "public_key", "ap_id"} {
			if _, ok := u[forbidden]; ok {
				t.Errorf("users.json leaks %s", forbidden)
			}
		}
	}
	if len(files["memberships.json"]) != 5 {
		t.Fatalf("expected 5 memberships exported, got %d", len(files["memberships.json"]))
	}

	// Import into a fresh database.
	dst := testDB(t)
	idMap, results, err := Import(dst,
		func(file string) ([]map[string]any, error) { return files[file], nil },
		nextID)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	for _, r := range results {
		if r.Skipped > 0 {
			t.Errorf("table %s skipped %d rows", r.Table, r.Skipped)
		}
	}

	// Every table round-trips by count.
	for table, want := range map[string]int{
		"users": 3, "nodes": 2, "memberships": 5, "tags": 1, "node_tags": 1,
		"events": 2, "proposals": 2, "votes": 2, "proposal_comments": 2,
		"comment_reactions": 1, "governance_docs": 1, "notification_preferences": 1,
		"seats": 2, "election_candidates": 2, "election_ballots": 3,
		"event_links": 1, "event_mentions": 1,
	} {
		if got := count(t, dst, "SELECT COUNT(*) FROM "+table); got < want {
			t.Errorf("%s: got %d rows, want >= %d", table, got, want)
		}
	}

	// THE mission-critical property: member overlap between the two patches
	// survives the fork. Threads are inferred from shared admin/member rows.
	overlap := count(t, dst, `
		SELECT COUNT(*) FROM memberships m1
		JOIN memberships m2 ON m1.user_id = m2.user_id AND m1.node_id != m2.node_id
		WHERE m1.role IN ('admin','member') AND m2.role IN ('admin','member')`)
	if overlap != 4 { // 2 shared users x 2 directed pairs
		t.Errorf("member overlap lost in seamrip: got %d directed overlap rows, want 4", overlap)
	}

	// The fork can still hold an election. Dueness is derived from
	// `seats.term_ends_at` rather than stored (docs/adr/051), so a fork with no
	// seats never schedules another contest — the safety valve would have
	// stripped the machinery that rotates leadership.
	if n := count(t, dst, `SELECT COUNT(*) FROM seats WHERE term_ends_at = '2027-03-01'`); n != 2 {
		t.Errorf("election calendar lost: got %d seats with a term end, want 2", n)
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM seats WHERE holder_id IS NULL`); n != 1 {
		t.Errorf("the vacant chair did not travel: got %d, want 1", n)
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM seats s JOIN nodes n ON n.id = s.node_id WHERE n.slug = 'patch-2'`); n != 2 {
		t.Errorf("seats landed on the wrong patch: got %d on patch-2, want 2", n)
	}

	// And it is still an election. `seats_contested` is what every read path
	// branches on; a proposal carrying candidates with zero seats renders as an
	// ordinary proposal and the slate below it is orphaned rows.
	if n := count(t, dst, `SELECT COUNT(*) FROM proposals WHERE seats_contested = 2`); n != 1 {
		t.Errorf("the election stopped being one: got %d proposals with seats contested, want 1", n)
	}

	// The tally survives, joined through both remapped ends. u1 approved by two
	// people, u2 by one — a record that says a contest happened must be able to
	// say what it decided.
	winner := count(t, dst, `
		SELECT COUNT(*) FROM election_ballots b
		JOIN election_candidates c ON c.id = b.candidate_id
		JOIN users u ON u.id = c.user_id
		WHERE u.username = 'user1' AND b.proposal_id = c.proposal_id`)
	if winner != 2 {
		t.Errorf("approval tally lost: user1 has %d approvals, want 2", winner)
	}

	// A vote keeps the terms it opened with (docs/adr/047), across a fork too.
	var terms string
	dst.QueryRow(`SELECT COALESCE(voting_terms,'') FROM proposals WHERE seats_contested = 2`).Scan(&terms)
	if terms == "" {
		t.Error("voting terms lost: the fork would judge an in-flight vote by its own live rules")
	}

	// An event's other patch survives, joined through both remapped ends
	// (docs/adr/032) — and only the confirmed one. A pending link is a
	// handshake nobody finished; a fork cannot carry it.
	linked := count(t, dst, `
		SELECT COUNT(*) FROM event_links l
		JOIN events e ON e.id = l.event_id
		JOIN nodes n ON n.id = l.node_id
		WHERE e.title = 'Show' AND n.slug = 'patch-2'`)
	if linked != 1 {
		t.Errorf("event link lost: got %d, want 1", linked)
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM event_links WHERE status = 'pending'`); n != 0 {
		t.Errorf("a pending link traveled: %d", n)
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM event_mentions WHERE host = 'other.example' AND slug = 'the-band'`); n != 1 {
		t.Errorf("cross-quilt mention lost: got %d, want 1", n)
	}

	// Both moved-to pointers survive the fork (docs/adr/090).
	if n := count(t, dst, `SELECT COUNT(*) FROM nodes WHERE moved_to = 'https://newer.example/patches/patch-2'`); n != 1 {
		t.Errorf("a patch's moved-to pointer was lost: got %d, want 1", n)
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM users WHERE moved_to = 'https://newer.example/users/user3'`); n != 1 {
		t.Errorf("a person's moved-to pointer was lost: got %d, want 1", n)
	}
	// And nothing invents one. The instance being left is the last one that
	// should get to write where a community went.
	if n := count(t, dst, `SELECT COUNT(*) FROM nodes WHERE moved_to IS NOT NULL`); n != 1 {
		t.Errorf("import set a pointer nobody asked for: %d patches carry one, want 1", n)
	}

	// The image reference travels with its description. Both, or the fork
	// arrives with a picture nobody can read (docs/adr/007).
	var imgURL, imgAlt string
	dst.QueryRow(`SELECT image_url, image_alt FROM nodes WHERE slug = 'patch-1'`).Scan(&imgURL, &imgAlt)
	if imgURL != "https://cdn.example/patch-1.jpg" || imgAlt != "The storefront" {
		t.Errorf("image reference lost: url=%q alt=%q", imgURL, imgAlt)
	}

	// A hidden membership stays hidden. `visible` defaults to 1, so leaving it
	// behind re-exposed it — on the profile and in the patch's public member
	// list at once, since one switch drives both (docs/adr/006). A seamrip is
	// when that choice matters most: it is what a community does when its
	// leadership goes sideways.
	var hidden int
	dst.QueryRow(`SELECT COUNT(*) FROM memberships m JOIN users u ON u.id = m.user_id
	              WHERE u.username = 'user2' AND m.visible = 0`).Scan(&hidden)
	if hidden != 1 {
		t.Errorf("a hidden membership was re-exposed by the fork: got %d hidden, want 1", hidden)
	}

	// The contact card travels with the switch that shows it (docs/adr/080):
	// the fork shows user2's card in exactly the room user2 chose.
	var phone, note string
	var shared int
	dst.QueryRow(`SELECT contact_phone, contact_note FROM users WHERE username = 'user2'`).Scan(&phone, &note)
	if phone != "+1 717 555 0100" || note != "Signal only" {
		t.Errorf("contact card lost in the fork: phone=%q note=%q", phone, note)
	}
	dst.QueryRow(`SELECT COUNT(*) FROM memberships m JOIN users u ON u.id = m.user_id
	              WHERE u.username = 'user2' AND m.share_contact = 1`).Scan(&shared)
	if shared != 1 {
		t.Errorf("contact sharing went silent on the fork: got %d shared, want 1", shared)
	}

	// When each patch joined the quilt travels (docs/adr/076). Without it a
	// fork dates every patch to the day of the import - its "Recently added"
	// order becomes noise and its first bulletin would announce the entire
	// community as new arrivals.
	var joined string
	dst.QueryRow(`SELECT COALESCE(activated_at,'') FROM nodes WHERE slug = 'patch-1'`).Scan(&joined)
	if joined != "2026-02-02T00:00:00.000Z" {
		t.Errorf("arrival date lost in the fork: %q", joined)
	}

	// A patch that closed its door to event suggestions keeps it closed.
	var accepts int
	dst.QueryRow(`SELECT accept_event_suggestions FROM nodes WHERE slug = 'patch-2'`).Scan(&accepts)
	if accepts != 0 {
		t.Error("a patch that refused event suggestions found the door open again")
	}

	// Profile links travel, the way a patch's already did.
	var links string
	dst.QueryRow(`SELECT COALESCE(links,'') FROM users WHERE username = 'user1'`).Scan(&links)
	if !strings.Contains(links, "example.com") {
		t.Errorf("profile links lost: %q", links)
	}

	// Comment threading survives with remapped IDs.
	threaded := count(t, dst, `
		SELECT COUNT(*) FROM proposal_comments c
		JOIN proposal_comments p ON c.parent_id = p.id`)
	if threaded != 1 {
		t.Errorf("threaded comment lost: got %d, want 1", threaded)
	}

	// A reject's reason link survives, pointing at the imported comment.
	linkedReasons := count(t, dst, `
		SELECT COUNT(*) FROM votes v
		JOIN proposal_comments c ON c.id = v.comment_id
		WHERE v.value = 'reject' AND c.body = 'reply'`)
	if linkedReasons != 1 {
		t.Errorf("a reject's reason link lost in the round trip: got %d, want 1", linkedReasons)
	}

	// No secrets or instance identity in the destination.
	if n := count(t, dst, `SELECT COUNT(*) FROM sessions`); n != 0 {
		t.Errorf("sessions traveled: %d", n)
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM users WHERE private_key IS NOT NULL`); n != 0 {
		t.Errorf("private keys traveled: %d", n)
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM users WHERE ap_id IS NOT NULL AND username != '_system'`); n != 0 {
		t.Errorf("ap_ids traveled: %d", n)
	}

	// Emails travel so people can re-auth by magic link.
	if n := count(t, dst, `SELECT COUNT(*) FROM users WHERE email LIKE 'user%@example.com'`); n != 3 {
		t.Errorf("emails lost: got %d, want 3", n)
	}

	// The landing preference stays behind, so an imported account takes the
	// default, which lives in code rather than in the column
	// (docs/adr/2026-12-04-a-signed-in-person-starts-on-their-own-quilt.md).
	if n := count(t, dst, `SELECT COUNT(*) FROM users WHERE email LIKE 'user%@example.com' AND start_on_my_quilt = 1`); n != 3 {
		t.Errorf("imported accounts starting on My Quilt: got %d, want 3", n)
	}

	// All IDs were rewritten.
	for old, minted := range idMap {
		if old == SentinelUserID {
			continue
		}
		if old == minted {
			t.Errorf("ID %s not rewritten", old)
		}
	}
}

func TestImportUnclaimedSentinelOwner(t *testing.T) {
	src := testDB(t)
	now := "2026-01-01T00:00:00Z"
	// An unclaimed patch owned by the sentinel user.
	mustExec(t, src,
		`INSERT INTO nodes (id, owner_id, name, slug, description, visibility, membership_policy, status, submission_source, created_at, updated_at) VALUES (?, ?, 'Unclaimed Venue', 'unclaimed-venue', '', 'public', 'open', 'active', 'community', ?, ?)`,
		nextID(), SentinelUserID, now, now)

	files := map[string][]map[string]any{}
	if err := Export(src, func(tab Table, items []map[string]any) error {
		files[tab.File] = items
		return nil
	}); err != nil {
		t.Fatalf("export: %v", err)
	}
	if len(files["users.json"]) != 0 {
		t.Fatalf("sentinel user must not be exported, got %d users", len(files["users.json"]))
	}

	dst := testDB(t)
	_, results, err := Import(dst,
		func(file string) ([]map[string]any, error) { return files[file], nil },
		nextID)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	for _, r := range results {
		if r.Skipped > 0 {
			t.Errorf("table %s skipped %d rows", r.Table, r.Skipped)
		}
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM nodes WHERE owner_id = ?`, SentinelUserID); n != 1 {
		t.Errorf("unclaimed node lost its sentinel owner: %d", n)
	}
}

// An archive written before migration 033 has no provenance keys on its
// event rows. The INSERT names every column, so the table DEFAULT can't
// apply — the Column.Default fallback must, or every event is skipped
// and "older exports stay importable" is broken (docs/adr/031).
func TestImportPre033Archive(t *testing.T) {
	src := testDB(t)
	seedSource(t, src)

	files := map[string][]map[string]any{}
	if err := Export(src, func(tab Table, items []map[string]any) error {
		files[tab.File] = items
		return nil
	}); err != nil {
		t.Fatalf("export: %v", err)
	}

	// Rewind the archive to its pre-033 shape: no provenance keys on
	// events, and no event-source files at all.
	for _, e := range files["events.json"] {
		delete(e, "source_id")
		delete(e, "source_uid")
		delete(e, "source_occurrence")
	}
	delete(files, "event_sources.json")
	delete(files, "event_source_skips.json")

	dst := testDB(t)
	_, results, err := Import(dst,
		func(file string) ([]map[string]any, error) { return files[file], nil },
		nextID)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	for _, r := range results {
		if r.Skipped > 0 {
			t.Errorf("table %s skipped %d rows importing an old archive", r.Table, r.Skipped)
		}
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM events`); n == 0 {
		t.Fatal("old archive imported zero events")
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM events WHERE source_occurrence != ''`); n != 0 {
		t.Errorf("defaulted source_occurrence rows should be '': %d weren't", n)
	}
}

// Every table is either exported or deliberately left behind.
//
// This is the test that would have caught the elections gap when it was made
// rather than three PRs later. Migration 050 added `seats`,
// `election_candidates` and `election_ballots`; nothing failed, because a
// table absent from Tables() is simply never asked about. The consequence was
// invisible and severe: dueness is derived from `seats.term_ends_at`, so a
// forked elected patch silently stopped holding elections — the safety valve
// stripping the machinery that rotates leadership.
//
// A new table now forces a choice. Add it to Tables(), or name it here with
// the reason it stays behind. Both are fine; not deciding is not.
func TestEveryTableHasABoundaryDecision(t *testing.T) {
	db := testDB(t)

	// Instance identity, secrets, and derived state (docs/adr/002). A fresh
	// instance mints its own on first boot or rebuilds it from what travels.
	staysBehind := map[string]string{
		"aggregator_holds":            "undecided duplicate questions; they re-arise on the fork's first routing pass (docs/adr/056)",
		"aggregator_listings":         "the cache of one fetch, rebuilt when the fork's steward resumes the aggregator",
		"ap_followers":                "remote followers belong to the old instance's identity",
		"ap_following":                "same, outbound",
		"event_going":                 "who said they are going to what; no surface lists it here and a fork has no use for where the old quilt's people meant to be (docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md)",
		"blocked_people":              "a person's private preference about another account on this instance (docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md)",
		"muted_event_patches":         "a person's private choice about their own Events list on this instance (docs/adr/2026-12-17-a-reader-can-mute-a-patchs-events-in-the-events-list.md)",
		"ap_outbox_queue":             "delivery state, not a record of anything",
		"audit_log":                   "instance operations, not community data",
		"content_reports":             "moderation history is about the old instance's handling — a reported notice arrives on the fork as an ordinary notice for its admins to judge fresh (docs/adr/081)",
		"label_messages":              "messages to the people who run the old instance, and the addresses senders gave for an answer; they are about that instance's running, like reports (docs/adr/2026-12-02-the-label-takes-a-message.md)",
		"credentials":                 "passkeys are bound to the old domain",
		"edges":                       "retired concept: connections are inferred (CLAUDE.md)",
		"instance_actor":              "the fork is a different actor",
		"instance_icon":               "retired by migration 044",
		"instance_settings":           "the fork sets its own name, policy, and icon",
		"interim_admin_offers":        "one instance's inactivity sweep asking one person about one emptying; a fork runs its own sweep on its own clock and asks again if it needs to (docs/adr/2026-10-19-an-interim-admin-is-asked-first.md)",
		"intro_sends":                 "one steward's correspondence with a listing's owner, carrying an address given for that one exchange and a claim token minted against this instance's verification domain (docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md)",
		"invite_links":                "single-use URLs pointing at the old domain",
		"patch_invites":               "links pointing at the old domain, and addresses given for one invitation each; a fork's admins invite again from where they are (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md)",
		"label":                       "instance-level cost transparency, not a patch's data",
		"label_cost_items":            "same",
		"label_stewards":              "same",
		"magic_links":                 "short-lived auth tokens",
		"native_apps":                 "a fork answers at a different domain, so it publishes different association files; the apps it vouches for are its own to list (docs/adr/2026-09-20-an-instance-vouches-for-an-app.md)",
		"neighbor_quilts":             "the fork curates its own neighbors",
		"node_trusted_contributors":   "a per-patch trusted-contributor grant is one instance's judgement about a person, the same reason users.trusted_contributor stays behind (docs/adr/026); the fork's steward grants it again. A row an active patch's own admins gave (source 'patch', docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md) stays behind with the rest: nothing on a calendar depends on it the way dueness depends on seats, the events and series it let somebody post travel as events, and the fork's patch admins give it again from the same review card",
		"help_kind_coordinators":      "a grant a patch's admins gave one person by hand, like the per-patch trust grant; a fork's admins give it again, and a patch's admins read every request without it (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md)",
		"help_coordinator_areas":      "the areas one of those grants named",
		"help_volunteers":             "a person's own ask to volunteer for one patch's kind of help, and a coordinator's approval of it: a standing given by hand, like the coordinator grant, which the fork's coordinators give again (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md)",
		"help_volunteer_areas":        "the areas one of those asks named and how a coordinator answered each, which is the approval itself",
		"help_volunteer_answers":      "what a person told one patch's coordinators about themselves when asking to volunteer, given to those coordinators and not to a fork",
		"help_recipients":             "the names and the ways to reach people who asked a patch for help, many of whom have no account and never agreed to follow a fork (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md)",
		"help_requests":               "what those people asked for and where they live; they stay with the recipients they belong to, and a patch's own requests, which have none, stay with them",
		"help_request_helpers":        "who was put on one of those requests, which travels no further than the request",
		"help_request_rings":          "when a volunteer was last told they were put on one of those requests or taken off it; the requests it paces stay behind with it",
		"help_volunteer_declines":     "when a coordinator last declined a person for an area, which paces that person's asks; the asks stay behind, and a fork's coordinators answer whoever asks there afresh",
		"help_volunteer_rings":        "when a coordinator was last told a person was waiting, so one person rings one coordinator about a kind at most once a day; the asks it paces stay behind with it",
		"trust_requests":              "an ask of this instance's admin, answered by them or not at all — a fork inherits no queue of other people's asks",
		"trust_request_nodes":         "the patches one of those asks named",
		"node_slug_history":           "an old address is kept so links printed for this domain keep working; a fork answers at another domain, where nothing was ever printed (docs/adr/2026-12-07-a-patch-can-change-its-address.md)",
		"notifications":               "in-app rows are read state, regenerated by what travels",
		"notification_reminders_sent": "dedup state for reminders already sent from the old instance",
		"recovery_codes":              "secrets",
		"remote_follows":              "a person's cross-quilt relationships, not the community's",
		"sessions":                    "secrets",
		"signup_tokens":               "single-use, domain-bound",
		"user_quilts":                 "a person's own connected quilts",
		"usage_days":                  "this deployment's traffic, not the community's record (docs/adr/2026-09-18-counting-visitors-without-watching-anyone.md)",
		"usage_visitors":              "same",
	}

	exported := map[string]bool{}
	for _, tab := range Tables() {
		exported[tab.Name] = true
	}

	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'
	                       AND name NOT LIKE 'sqlite_%' AND name != 'schema_migrations'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var undecided []string
	for rows.Next() {
		var name string
		if rows.Scan(&name) != nil {
			continue
		}
		if exported[name] {
			if reason, both := staysBehind[name]; both {
				t.Errorf("%s is both exported and listed as staying behind (%q)", name, reason)
			}
			continue
		}
		if _, known := staysBehind[name]; !known {
			undecided = append(undecided, name)
		}
	}

	for _, name := range undecided {
		t.Errorf("table %q has no portability decision: add it to Tables() so it "+
			"travels with the community, or to staysBehind here with the reason", name)
	}
}

// Every travelling table also states which rows a member may carry out.
//
// This is the boundary's second axis (docs/adr/089). The first one decides
// what leaves the instance; a table that passes it still has to say what
// leaves in ONE MEMBER'S copy, and the two answers are different for good
// reasons — the noticeboard travels in a custody transfer and never in a
// member's bundle, a feed URL travels for an admin and for nobody else.
//
// Without this test a new table added to Tables() would join the member
// seamrip with no rule, which fails in the direction that does not announce
// itself: the rows are simply there. A table that must not travel in a
// member's view says so with Never, which is a decision and passes.
func TestEveryTableHasAMemberViewRule(t *testing.T) {
	views := memberViews()
	for _, tab := range Tables() {
		v, ok := views[tab.Name]
		if !ok {
			t.Errorf("table %q travels but has no member-view rule: add one to "+
				"memberViews() saying which rows a member may carry, or Never", tab.Name)
			continue
		}
		if strings.TrimSpace(v.Rule) == "" {
			t.Errorf("table %q has a member-view rule with no prose: the sentence "+
				"is what a reader comes here for", tab.Name)
		}
		if v.Never && (v.Where != "" || len(v.Cols) > 0) {
			t.Errorf("table %q is marked Never and also carries a filter", tab.Name)
		}
		exported := map[string]bool{}
		for _, col := range tab.Columns {
			exported[col.Name] = true
		}
		for col := range v.Cols {
			if !exported[col] {
				t.Errorf("%s: member view replaces %q, which the table does not export", tab.Name, col)
			}
		}
	}
	for name := range views {
		found := false
		for _, tab := range Tables() {
			if tab.Name == name {
				found = true
			}
		}
		if !found {
			t.Errorf("member-view rule for %q names a table that does not travel", name)
		}
	}
}

// Every member-view query runs. A predicate that references a column the
// table's own query does not select is a runtime error nobody meets until a
// member asks for a bundle, so ask here instead.
func TestMemberViewQueriesRun(t *testing.T) {
	db := testDB(t)
	seedSource(t, db)

	var viewer string
	db.QueryRow(`SELECT id FROM users WHERE username = 'user2'`).Scan(&viewer)
	if viewer == "" {
		t.Fatal("seed did not create user2")
	}

	for _, tab := range Tables() {
		v, _ := tab.View()
		if v.Never {
			continue
		}
		if _, err := queryMemberTable(db, tab, v, viewer); err != nil {
			t.Errorf("%s: member-view query failed: %v\n%s", tab.Name, err, memberQuery(tab, v))
		}
	}
}

// Every column of an exported table is either exported or deliberately left
// behind.
//
// TestEveryTableHasABoundaryDecision catches a whole table nobody decided
// about. It does not catch a column, and a column is how this has actually
// gone wrong twice: `seats_contested` reached the schema without reaching
// Tables(), so a forked election arrived carrying candidates and no seats to
// contest; and a careless edit dropped `website` and `links` out of the nodes
// column list, which no test noticed because the table was still there.
//
// Adding a column to an exported table now fails here until someone says which
// side of the boundary it falls on.
func TestEveryColumnHasABoundaryDecision(t *testing.T) {
	db := testDB(t)

	// Per table, the columns that deliberately do not travel: instance
	// identity, secrets, fetch state, retired columns, and rows the export
	// already filters out (docs/adr/002).
	staysBehind := map[string]map[string]string{
		"users": {
			"private_key":          "ActivityPub keypair; a fork mints its own on first boot",
			"public_key":           "same",
			"ap_id":                "names an actor on the old domain",
			"ap_type":              "same",
			"feed_secret_hash":     "a personal calendar URL secret",
			"trusted_contributor":  "one instance's judgement about a person, not the community's",
			"hide_amended_linings": "a per-user discovery filter, not community data",
			"hide_ai_work":         "same",
			"start_on_my_quilt":    "a per-user landing preference",
			"last_seen_at":         "derived, and rebuilt by using the fork",
		},
		"nodes": {
			"ap_id":               "names an actor on the old domain",
			"ap_type":             "same",
			"private_key":         "ActivityPub keypair",
			"public_key":          "same",
			"removed_at":          "the export filters these rows out",
			"verification_domain": "vetted by the old instance's claim review (docs/adr/030)",
			"theme":               "retired: replaced by appearance in migration 018",
			"parent_id":           "retired: patches are flat (docs/adr/009)",
			"node_type":           "retired with the container/leaf split (docs/adr/009)",
			"suggested_feed_url": "a feed waiting on this instance's listing review; it is review state, not the patch's data, and once the listing publishes the feed is an event_sources row that travels " +
				"(docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar.md)",
			"suggested_feed_count": "the count one fetch found for that pending feed, for the admin reading the queue",
			"missing_tags": "a note to this instance's listing reviewer about a word its tag list lacks; review state, cleared when the review ends " +
				"(docs/adr/2026-12-09-a-suggestion-can-name-a-word-the-list-lacks.md)",
			"contact_email": "an address a person gave this steward for one correspondence; a fork is a steward the giver never heard of " +
				"(docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md)",
			"contact_url": "the link to message them on, given for the same one correspondence; same reason",
		},
		"events": {
			"ap_id":      "names an object on the old domain",
			"ap_type":    "same",
			"removed_at": "the export filters these rows out",
			"status":     "the export takes active events only",
		},
		"proposals": {
			"ap_id":           "names an object on the old domain",
			"ap_type":         "same",
			"proposed_branch": "a git branch in a repo that does not travel (docs/adr/002 known gap)",
			"git_sha":         "a commit in that repo",
			"base_sha":        "same",
		},
		"votes":             {"ap_id": "names an object on the old domain"},
		"proposal_comments": {"ap_id": "names an object on the old domain"},
		"aggregators": {
			"status":          "fetch state; the fork re-syncs from scratch",
			"last_fetch_at":   "same",
			"last_success_at": "same",
			"last_error":      "same",
			"etag":            "an HTTP cache validator for the old instance's last fetch",
			"last_modified":   "same",
		},
		"event_sources": {
			"status":          "fetch state; the fork re-syncs every feed from scratch",
			"last_fetch_at":   "same",
			"last_success_at": "same",
			"last_error":      "same",
			"etag":            "an HTTP cache validator for the old instance's last fetch",
			"last_modified":   "same",
		},
		"claim_requests": {
			"verification_token":     "a secret the old instance issued (docs/adr/002 says claims travel minus these)",
			"email":                  "contact for that instance's review, not the patch's data",
			"email_token_expires_at": "expiry of a token that did not travel",
			"email_send_count":       "rate-limit state for the old instance",
			"email_window_start":     "same",
			"setup_expires_at":       "a deadline set by the old instance's review",
		},
		"aggregator_programs": {
			"backfilled_at": "announcement state; the fork's first pass is silent back-fill, not an offer per notification (docs/adr/063)",
		},
		"memberships": {"join_message": "written to that instance's admins during review, not to the fork's"},
	}

	for _, tab := range Tables() {
		exported := map[string]bool{}
		for _, col := range tab.Columns {
			exported[col.Name] = true
		}

		rows, err := db.Query(`SELECT name FROM pragma_table_info(?)`, tab.Name)
		if err != nil {
			t.Errorf("%s: %v", tab.Name, err)
			continue
		}
		var undecided []string
		for rows.Next() {
			var col string
			if rows.Scan(&col) != nil {
				continue
			}
			if exported[col] {
				continue
			}
			if _, known := staysBehind[tab.Name][col]; known {
				continue
			}
			undecided = append(undecided, col)
		}
		rows.Close()

		for _, col := range undecided {
			t.Errorf("%s.%s has no portability decision: add it to that table's Columns "+
				"so it travels, or to staysBehind here with the reason", tab.Name, col)
		}
	}
}

// A removal travels. Migration 065 is what first let a membership hold
// status='banned' at all, so this round trip had no rows to carry before it;
// now that it does, losing the status on a fork would quietly readmit
// everyone a community had removed — at exactly the moment a fork happens,
// which is when a community's leadership has gone sideways and its removals
// are the least safe thing to undo.
func TestBannedMembershipTravels(t *testing.T) {
	src := testDB(t)
	seedSource(t, src)

	// Remove user3 (the follower on patch-1) the way UpdateMember does.
	mustExec(t, src, `UPDATE memberships SET status = 'banned'
	                  WHERE user_id = (SELECT id FROM users WHERE username = 'user3')`)

	files := map[string][]map[string]any{}
	if err := Export(src, func(tab Table, items []map[string]any) error {
		files[tab.File] = items
		return nil
	}); err != nil {
		t.Fatalf("export: %v", err)
	}

	var exported int
	for _, m := range files["memberships.json"] {
		if m["status"] == "banned" {
			exported++
		}
	}
	if exported != 1 {
		t.Fatalf("expected 1 banned membership exported, got %d", exported)
	}

	dst := testDB(t)
	if _, _, err := Import(dst,
		func(file string) ([]map[string]any, error) { return files[file], nil },
		nextID); err != nil {
		t.Fatalf("import: %v", err)
	}

	if n := count(t, dst, `SELECT COUNT(*) FROM memberships m JOIN users u ON u.id = m.user_id
	                       WHERE u.username = 'user3' AND m.status = 'banned'`); n != 1 {
		t.Errorf("the fork readmitted a removed person: got %d banned, want 1", n)
	}
}

func TestExportReadOnlyDBSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ro.db")
	migrations, err := fs.Sub(patchwork.MigrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	rw, err := database.Open(path, migrations)
	if err != nil {
		t.Fatal(err)
	}
	seedSource(t, rw)
	if err := rw.Close(); err != nil {
		t.Fatal(err)
	}

	ro, err := database.OpenReadOnly(path, migrations)
	if err != nil {
		t.Fatalf("OpenReadOnly: %v", err)
	}
	defer ro.Close()

	files := map[string][]map[string]any{}
	if err := Export(ro, func(tab Table, items []map[string]any) error {
		files[tab.File] = items
		return nil
	}); err != nil {
		t.Fatalf("Export on OpenReadOnly db: %v", err)
	}
	if len(files["users.json"]) != 3 || len(files["nodes.json"]) != 2 {
		t.Fatalf("unexpected counts from read-only export: users=%d nodes=%d", len(files["users.json"]), len(files["nodes.json"]))
	}
}

func TestImportAtomicRollbackAndSkipErrors(t *testing.T) {
	src := testDB(t)
	seedSource(t, src)
	files := map[string][]map[string]any{}
	if err := Export(src, func(tab Table, items []map[string]any) error {
		files[tab.File] = items
		return nil
	}); err != nil {
		t.Fatalf("export: %v", err)
	}

	// If a later table fails to read, earlier tables (e.g. users) must roll back.
	dst := testDB(t)
	_, _, err := Import(dst, func(file string) ([]map[string]any, error) {
		if file == "nodes.json" {
			return nil, errors.New("corrupt nodes.json")
		}
		return files[file], nil
	}, nextID)
	if err == nil {
		t.Fatal("expected import error when nodes.json fails to read")
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM users WHERE id != ?`, SentinelUserID); n != 0 {
		t.Errorf("failed import left %d users behind instead of rolling back", n)
	}

	// A row that cannot be inserted records its error details in ImportResult.Errors.
	dst2 := testDB(t)
	badFiles := map[string][]map[string]any{
		"nodes.json": {
			{
				"id":                "bad-node-1",
				"owner_id":          "missing-owner",
				"name":              "Orphan",
				"slug":              "orphan",
				"description":       "",
				"visibility":        "public",
				"membership_policy": "open",
				"status":            "active",
				"created_at":        "2026-01-01T00:00:00Z",
				"updated_at":        "2026-01-01T00:00:00Z",
			},
		},
	}
	_, results, err := Import(dst2, func(file string) ([]map[string]any, error) {
		return badFiles[file], nil
	}, nextID)
	if err != nil {
		t.Fatalf("import with skipped row: %v", err)
	}
	var found bool
	for _, r := range results {
		if r.Table == "nodes" {
			found = true
			if r.Skipped != 1 || len(r.Errors) != 1 {
				t.Errorf("nodes result: skipped=%d errors=%v, want 1 / 1", r.Skipped, r.Errors)
			}
		}
	}
	if !found {
		t.Fatal("missing nodes ImportResult")
	}
}
