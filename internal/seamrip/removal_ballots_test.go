package seamrip

import "testing"

// A member seamrip leaves out the votes of a removal that is open or was
// withdrawn, and a removal about the exporter altogether
// (docs/adr/2026-12-07-a-removal-vote-shows-names-after-it-closes.md). The
// proposal about somebody else travels, and so does every ordinary
// proposal's ballots.
func TestMemberExport_RemovalBallotsWaitForTheClose(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)
	now := "2026-01-01T00:00:00Z"

	removal := func(status, target string) string {
		id := nextID()
		mustExec(t, db,
			`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, proposal_type, target_user_id, removal, created_at, updated_at)
			 VALUES (?, ?, ?, 'Remove them', '', ?, 'voting', 'membership', ?, 'remove', ?, ?)`,
			id, f.pubOwn, f.insider, status, target, now, now)
		mustExec(t, db, `INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')`,
			nextID(), id, f.insider)
		mustExec(t, db, `INSERT INTO proposal_comments (id, proposal_id, author_id, body) VALUES (?, ?, ?, 'Discussion.')`,
			nextID(), id, f.insider)
		mustExec(t, db, `INSERT INTO proposal_revisions (id, proposal_id, title, body, revision_number, author_id) VALUES (?, ?, 'Remove them', 'x', 1, ?)`,
			nextID(), id, f.insider)
		return id
	}
	open := removal("open", f.hiddenPerson)
	withdrawn := removal("withdrawn", f.hiddenPerson)
	settled := removal("approved", f.hiddenPerson)
	aboutViewer := removal("rejected", f.viewer)

	mine := memberFiles(t, db, f.viewer)
	for _, id := range []string{open, withdrawn, settled} {
		if !has(mine["proposals.json"], "id", id) {
			t.Errorf("removal %s about somebody else should travel to a member of the room", id)
		}
	}
	for _, id := range []string{open, withdrawn} {
		if has(mine["votes.json"], "proposal_id", id) {
			t.Errorf("the ballots of removal %s travelled", id)
		}
	}
	if !has(mine["votes.json"], "proposal_id", settled) {
		t.Error("the ballots of a settled removal should travel to the room")
	}
	if !has(mine["votes.json"], "proposal_id", f.proposalOwn) {
		t.Error("an ordinary open proposal's ballots should still travel")
	}

	// A removal about the exporter leaves no row in any table.
	for file, items := range mine {
		if has(items, "id", aboutViewer) || has(items, "proposal_id", aboutViewer) {
			t.Errorf("%s carries the removal about the exporter", file)
		}
	}

	// Another member of the room still has it, ballots and all.
	theirs := memberFiles(t, db, f.insider)
	if !has(theirs["proposals.json"], "id", aboutViewer) || !has(theirs["votes.json"], "proposal_id", aboutViewer) ||
		!has(theirs["proposal_comments.json"], "proposal_id", aboutViewer) {
		t.Error("somebody else in the room should still carry the removal about the viewer")
	}

	// The full export is unchanged: it is the whole database.
	full := map[string][]map[string]any{}
	if err := Export(db, func(tab Table, items []map[string]any) error {
		full[tab.File] = items
		return nil
	}); err != nil {
		t.Fatalf("export: %v", err)
	}
	for _, id := range []string{open, withdrawn, settled, aboutViewer} {
		if !has(full["proposals.json"], "id", id) || !has(full["votes.json"], "proposal_id", id) {
			t.Errorf("the full export lost removal %s", id)
		}
	}
}
