package seamrip

import "testing"

// A patch's help setup travels with it
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md):
// its areas, its kinds of help with their guidelines, and each kind's
// questions land on the patch and the kind they belonged to. Who
// coordinates a kind stays behind, and an archive written before the tables
// imports as patches with no help set up.
func TestHelpSetupTravelsWithItsPatchAndCoordinatorsStayBehind(t *testing.T) {
	src := testDB(t)
	seedSource(t, src)
	const at = "2026-01-01T00:00:00Z"
	areaID, kindID := nextID(), nextID()
	mustExec(t, src, `INSERT INTO help_areas (id, node_id, name, position, created_at, updated_at)
		SELECT ?, id, 'Cabbage Hill', 0, ?, ? FROM nodes WHERE slug = 'patch-1'`, areaID, at, at)
	mustExec(t, src, `INSERT INTO help_kinds (id, node_id, name, description, active, guidelines_ask, guidelines_volunteer, position, created_at, updated_at)
		SELECT ?, id, 'Snow', 'Walks cleared', 0, 'Before you ask', 'Before you lend a hand', 0, ?, ? FROM nodes WHERE slug = 'patch-1'`, kindID, at, at)
	mustExec(t, src, `INSERT INTO help_kind_questions (id, kind_id, prompt, required, position, created_at)
		VALUES (?, ?, 'Do you have a shovel?', 1, 0, ?)`, nextID(), kindID, at)
	mustExec(t, src, `INSERT INTO help_kind_coordinators (kind_id, user_id, all_areas, granted_by, granted_at)
		SELECT ?, m.user_id, 0, m.user_id, ? FROM memberships m JOIN nodes n ON n.id = m.node_id
		WHERE n.slug = 'patch-1' AND m.status = 'active' AND m.role IN ('member','admin') LIMIT 1`, kindID, at)
	mustExec(t, src, `INSERT INTO help_coordinator_areas (kind_id, user_id, area_id)
		SELECT kind_id, user_id, ? FROM help_kind_coordinators WHERE kind_id = ?`, areaID, kindID)
	if got := count(t, src, `SELECT COUNT(*) FROM help_coordinator_areas`); got != 1 {
		t.Fatalf("the fixture granted %d coordinators an area, want 1", got)
	}

	files := map[string][]map[string]any{}
	if err := Export(src, func(tab Table, items []map[string]any) error {
		files[tab.File] = items
		return nil
	}); err != nil {
		t.Fatalf("export: %v", err)
	}
	for _, f := range []string{"help_kind_coordinators.json", "help_coordinator_areas.json"} {
		if _, ok := files[f]; ok {
			t.Errorf("%s left in the archive; a coordinator's grant stays behind", f)
		}
	}

	importInto := func(files map[string][]map[string]any) (areas, kinds, questions, coordinators int) {
		dst := testDB(t)
		_, results, err := Import(dst,
			func(file string) ([]map[string]any, error) { return files[file], nil }, nextID)
		if err != nil {
			t.Fatalf("import: %v", err)
		}
		for _, r := range results {
			if r.Skipped > 0 {
				t.Errorf("table %s skipped %d rows", r.Table, r.Skipped)
			}
		}
		return count(t, dst, `SELECT COUNT(*) FROM help_areas a JOIN nodes n ON n.id = a.node_id
				WHERE n.slug = 'patch-1' AND a.name = 'Cabbage Hill'`),
			count(t, dst, `SELECT COUNT(*) FROM help_kinds k JOIN nodes n ON n.id = k.node_id
				WHERE n.slug = 'patch-1' AND k.name = 'Snow' AND k.description = 'Walks cleared' AND k.active = 0
				AND k.guidelines_ask = 'Before you ask' AND k.guidelines_volunteer = 'Before you lend a hand'`),
			count(t, dst, `SELECT COUNT(*) FROM help_kind_questions q JOIN help_kinds k ON k.id = q.kind_id
				WHERE k.name = 'Snow' AND q.prompt = 'Do you have a shovel?' AND q.required = 1`),
			count(t, dst, `SELECT COUNT(*) FROM help_kind_coordinators`)
	}
	if a, k, q, c := importInto(files); a != 1 || k != 1 || q != 1 || c != 0 {
		t.Errorf("round trip: %d areas, %d kinds, %d questions, %d coordinators; want 1, 1, 1, 0", a, k, q, c)
	}
	delete(files, "help_areas.json")
	delete(files, "help_kinds.json")
	delete(files, "help_kind_questions.json")
	if a, k, q, _ := importInto(files); a != 0 || k != 0 || q != 0 {
		t.Errorf("an archive from before the tables imported %d areas, %d kinds, %d questions; want none", a, k, q)
	}
}

// A member carries out the help setup of the patches that travel for them
// and of no other.
func TestMemberExport_HelpSetupFollowsItsPatch(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)
	const at = "2026-01-01T00:00:00Z"
	kinds := map[string]string{}
	for _, nodeID := range []string{f.privOwn, f.privOther, f.pubOther} {
		kinds[nodeID] = nextID()
		mustExec(t, db, `INSERT INTO help_areas (id, node_id, name, created_at, updated_at) VALUES (?, ?, 'West End', ?, ?)`,
			nextID(), nodeID, at, at)
		mustExec(t, db, `INSERT INTO help_kinds (id, node_id, name, created_at, updated_at) VALUES (?, ?, 'Rides', ?, ?)`,
			kinds[nodeID], nodeID, at, at)
		mustExec(t, db, `INSERT INTO help_kind_questions (id, kind_id, prompt, created_at) VALUES (?, ?, 'Do you drive?', ?)`,
			nextID(), kinds[nodeID], at)
	}
	mine := memberFiles(t, db, f.viewer)
	for file, key := range map[string]string{"help_areas.json": "node_id", "help_kinds.json": "node_id"} {
		if !has(mine[file], key, f.privOwn) || !has(mine[file], key, f.pubOther) {
			t.Errorf("%s: the help setup of a patch that travelled did not", file)
		}
		if has(mine[file], key, f.privOther) {
			t.Errorf("%s: a private patch the viewer holds no role on gave up its help setup", file)
		}
	}
	questions := mine["help_kind_questions.json"]
	if !has(questions, "kind_id", kinds[f.privOwn]) || !has(questions, "kind_id", kinds[f.pubOther]) {
		t.Error("the questions of a kind that travelled did not")
	}
	if has(questions, "kind_id", kinds[f.privOther]) {
		t.Error("a private patch the viewer holds no role on gave up a kind's questions")
	}
}
