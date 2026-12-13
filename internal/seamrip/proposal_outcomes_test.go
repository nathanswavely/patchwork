package seamrip

import (
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// seedOutcomes puts three notes on a proposal: one standing, one its author
// struck (body blank) and one an admin struck (body kept for the room).
func seedOutcomes(t *testing.T, db *database.DB, proposalID, author, admin string) {
	t.Helper()
	mustExec(t, db, `INSERT INTO proposal_outcomes (id, proposal_id, author_id, body, review_on) VALUES (?, ?, ?, 'LIVE NOTE', '2026-12-31')`,
		nextID(), proposalID, author)
	mustExec(t, db, `INSERT INTO proposal_outcomes (id, proposal_id, author_id, body, struck_at, struck_by) VALUES (?, ?, ?, '', '2026-02-01T00:00:00.000Z', ?)`,
		nextID(), proposalID, author, author)
	mustExec(t, db, `INSERT INTO proposal_outcomes (id, proposal_id, author_id, body, struck_at, struck_by) VALUES (?, ?, ?, 'ADMIN STRUCK WORDS', '2026-02-02T00:00:00.000Z', ?)`,
		nextID(), proposalID, author, admin)
}

func bodies(items []map[string]any) map[string]bool {
	out := map[string]bool{}
	for _, it := range items {
		s, _ := it["body"].(string)
		out[s] = true
	}
	return out
}

func TestMemberExport_OutcomeNotesFollowTheirProposal(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)
	seedOutcomes(t, db, f.proposalOwn, f.insider, f.insider)
	seedOutcomes(t, db, f.proposalOther, f.stranger, f.stranger)

	files := memberFiles(t, db, f.viewer)
	notes := files["proposal_outcomes.json"]
	if len(notes) != 3 {
		t.Fatalf("the viewer should carry the 3 notes of the proposal they can read, got %d", len(notes))
	}
	for _, n := range notes {
		if n["proposal_id"] != f.proposalOwn {
			t.Errorf("a note of a proposal the viewer cannot read travelled: %v", n["proposal_id"])
		}
	}
	// Inside the room the admin-struck words travel with the record.
	if !bodies(notes)["ADMIN STRUCK WORDS"] {
		t.Error("an insider's export should keep the words of a note an admin struck")
	}
}

func TestMemberExport_AdminStruckWordsStayWithTheRoom(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)
	seedOutcomes(t, db, f.proposalOwn, f.insider, f.insider)
	// The patch publishes its record, so somebody outside its room may carry
	// the proposal; the struck words are still the room's.
	mustExec(t, db, `UPDATE nodes SET public_governance_record = 'everyone' WHERE id = ?`, f.pubOwn)

	notes := memberFiles(t, db, f.stranger)["proposal_outcomes.json"]
	if len(notes) != 3 {
		t.Fatalf("the outsider should carry the 3 notes of an open record, got %d", len(notes))
	}
	b := bodies(notes)
	if b["ADMIN STRUCK WORDS"] {
		t.Error("an outsider's export carried the words an admin struck")
	}
	if !b["LIVE NOTE"] {
		t.Error("the standing note should travel to anyone who may read the proposal")
	}
}

func TestRoundTrip_OutcomeNotes(t *testing.T) {
	src := testDB(t)
	seedSource(t, src)
	var proposalID, author, admin string
	if err := src.QueryRow(`SELECT id, author_id FROM proposals LIMIT 1`).Scan(&proposalID, &author); err != nil {
		t.Fatal(err)
	}
	if err := src.QueryRow(`SELECT id FROM users WHERE id != ? AND username != '_system' LIMIT 1`, author).Scan(&admin); err != nil {
		t.Fatal(err)
	}
	seedOutcomes(t, src, proposalID, author, admin)

	files := map[string][]map[string]any{}
	if err := Export(src, func(tab Table, items []map[string]any) error {
		files[tab.File] = items
		return nil
	}); err != nil {
		t.Fatalf("export: %v", err)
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
	if n := count(t, dst, `SELECT COUNT(*) FROM proposal_outcomes`); n != 3 {
		t.Fatalf("want 3 notes after the round trip, got %d", n)
	}
	// The live note has no striker, and nobody was invented for it.
	if n := count(t, dst, `SELECT COUNT(*) FROM proposal_outcomes WHERE body = 'LIVE NOTE' AND struck_by IS NULL AND struck_at IS NULL AND review_on = '2026-12-31'`); n != 1 {
		t.Error("the standing note lost its shape across the fork")
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM proposal_outcomes WHERE body = '' AND struck_by = author_id`); n != 1 {
		t.Error("the author-struck note lost its striker")
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM proposal_outcomes WHERE body = 'ADMIN STRUCK WORDS' AND struck_by != author_id`); n != 1 {
		t.Error("the admin-struck note lost its words or its striker")
	}
	var violations int
	if err := dst.QueryRow(`SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&violations); err != nil || violations != 0 {
		t.Errorf("the fork has %d foreign key violations (%v)", violations, err)
	}
}

// An outsider exporting a public record does not carry a note whose author or
// striker keeps their membership in that patch hidden: the page shows them the
// hidden-member placeholder, and the export may not carry the ids it withholds.
// Somebody inside the patch carries every note.
func TestMemberExport_OutcomeNotesOfHiddenMembersStayWithTheRoom(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)
	// The record is public, so an outsider may carry the proposal.
	mustExec(t, db, `UPDATE nodes SET public_governance_record = 'everyone' WHERE id = ?`, f.pubOwn)
	mustExec(t, db, `INSERT INTO proposal_outcomes (id, proposal_id, author_id, body) VALUES (?, ?, ?, 'SHOWN NOTE')`, nextID(), f.proposalOwn, f.insider)
	mustExec(t, db, `INSERT INTO proposal_outcomes (id, proposal_id, author_id, body) VALUES (?, ?, ?, 'HIDDEN AUTHOR NOTE')`, nextID(), f.proposalOwn, f.hiddenPerson)
	mustExec(t, db, `INSERT INTO proposal_outcomes (id, proposal_id, author_id, body, struck_at, struck_by) VALUES (?, ?, ?, '', '2026-02-01T00:00:00.000Z', ?)`, nextID(), f.proposalOwn, f.insider, f.hiddenPerson)

	outsider := bodies(memberFiles(t, db, f.stranger)["proposal_outcomes.json"])
	if !outsider["SHOWN NOTE"] || outsider["HIDDEN AUTHOR NOTE"] {
		t.Errorf("an outsider carries the visible author's note and not the hidden one's: %v", outsider)
	}
	if n := len(memberFiles(t, db, f.stranger)["proposal_outcomes.json"]); n != 1 {
		t.Errorf("an outsider carries %d notes, want 1 (the hidden striker's strike stays too)", n)
	}
	inside := memberFiles(t, db, f.viewer)["proposal_outcomes.json"]
	if len(inside) != 3 {
		t.Errorf("somebody inside the patch carries all 3, got %d", len(inside))
	}
}
