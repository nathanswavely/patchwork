package seamrip

import "testing"

// A sense check asks and decides nothing
// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md). Its flag
// and its answers travel; the count is the record.

func TestRoundTrip_SenseCheckAndItsAnswers(t *testing.T) {
	src := testDB(t)
	seedSource(t, src)
	var proposalID string
	if err := src.QueryRow(`SELECT id FROM proposals LIMIT 1`).Scan(&proposalID); err != nil {
		t.Fatal(err)
	}
	mustExec(t, src, `UPDATE proposals SET sense_check = 1, status = 'open', state = 'sounding' WHERE id = ?`, proposalID)
	rows, err := src.Query(`SELECT id FROM users WHERE username != '_system' ORDER BY created_at LIMIT 2`)
	if err != nil {
		t.Fatal(err)
	}
	var people []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		people = append(people, id)
	}
	_ = rows.Close()
	if len(people) != 2 {
		t.Fatalf("seed has %d people", len(people))
	}
	mustExec(t, src, `INSERT INTO sense_answers (id, proposal_id, user_id, answer) VALUES (?, ?, ?, 'good')`, nextID(), proposalID, people[0])
	mustExec(t, src, `INSERT INTO sense_answers (id, proposal_id, user_id, answer) VALUES (?, ?, ?, 'rethink')`, nextID(), proposalID, people[1])

	files := map[string][]map[string]any{}
	if err := Export(src, func(tab Table, items []map[string]any) error {
		files[tab.File] = items
		return nil
	}); err != nil {
		t.Fatalf("export: %v", err)
	}
	if len(files["sense_answers.json"]) != 2 {
		t.Fatalf("the full export carries %d answers, want 2", len(files["sense_answers.json"]))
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
	if n := count(t, dst, `SELECT COUNT(*) FROM proposals WHERE sense_check = 1 AND state = 'sounding'`); n != 1 {
		t.Errorf("the flag did not travel: %d", n)
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM sense_answers s JOIN users u ON u.id = s.user_id JOIN proposals p ON p.id = s.proposal_id`); n != 2 {
		t.Errorf("answers after the fork = %d, want 2, each pointing at an imported person and proposal", n)
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM sense_answers WHERE answer = 'rethink'`); n != 1 {
		t.Error("an answer's value changed in the fork")
	}
	var violations int
	if err := dst.QueryRow(`SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&violations); err != nil || violations != 0 {
		t.Errorf("the fork has %d foreign key violations (%v)", violations, err)
	}
}

// An archive from before the flag has no key for it, and imports as an
// ordinary proposal.
func TestImport_AnArchiveWithoutTheSenseCheckFlag(t *testing.T) {
	src := testDB(t)
	seedSource(t, src)
	files := map[string][]map[string]any{}
	if err := Export(src, func(tab Table, items []map[string]any) error {
		files[tab.File] = items
		return nil
	}); err != nil {
		t.Fatalf("export: %v", err)
	}
	for _, p := range files["proposals.json"] {
		delete(p, "sense_check")
	}
	delete(files, "sense_answers.json")

	dst := testDB(t)
	if _, _, err := Import(dst,
		func(file string) ([]map[string]any, error) { return files[file], nil },
		nextID); err != nil {
		t.Fatalf("import: %v", err)
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM proposals WHERE sense_check = 1`); n != 0 {
		t.Errorf("%d proposals imported as sense checks", n)
	}
}

// A member carries out only their own answers, and only on a proposal they
// may read: another member's answer never travels.
func TestMemberExport_OnlyTheExportersOwnSenseAnswersTravel(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)
	for _, p := range []string{f.proposalOwn, f.proposalOther} {
		mustExec(t, db, `UPDATE proposals SET sense_check = 1, status = 'open', state = 'sounding' WHERE id = ?`, p)
		mustExec(t, db, `INSERT INTO sense_answers (id, proposal_id, user_id, answer) VALUES (?, ?, ?, 'better')`, nextID(), p, f.insider)
		mustExec(t, db, `INSERT INTO sense_answers (id, proposal_id, user_id, answer) VALUES (?, ?, ?, 'rethink')`, nextID(), p, f.viewer)
	}

	files := memberFiles(t, db, f.viewer)
	answers := files["sense_answers.json"]
	if len(answers) != 1 || answers[0]["proposal_id"] != f.proposalOwn || answers[0]["answer"] != "rethink" {
		t.Fatalf("the viewer carries their own answer on the proposal they can read and nobody else's, got %v", answers)
	}
	if !has(files["proposals.json"], "id", f.proposalOwn) || has(files["proposals.json"], "id", f.proposalOther) {
		t.Error("the proposals themselves follow the same gate")
	}
	for _, p := range files["proposals.json"] {
		if p["id"] == f.proposalOwn && p["sense_check"] != int64(1) && p["sense_check"] != float64(1) {
			t.Errorf("sense_check = %v (%T)", p["sense_check"], p["sense_check"])
		}
	}
}
