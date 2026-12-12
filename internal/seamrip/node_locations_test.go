package seamrip

import "testing"

// A patch's other locations travel with it
// (docs/adr/2026-12-12-a-patch-may-be-in-more-than-one-place.md), land on
// the patch they belonged to, and an archive written before the table
// imports as patches with one location.
func TestOtherLocationsTravelWithTheirPatch(t *testing.T) {
	src := testDB(t)
	seedSource(t, src)
	mustExec(t, src, `INSERT INTO node_locations (id, node_id, label, address, latitude, longitude, position, created_at, updated_at)
		SELECT ?, id, 'Studio', '433 Ice Avenue', 40.05, -76.31, 0, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z'
		FROM nodes WHERE slug = 'patch-1'`, nextID())
	mustExec(t, src, `UPDATE nodes SET location_label = 'Gallery', address = 'Prince St' WHERE slug = 'patch-1'`)

	files := map[string][]map[string]any{}
	if err := Export(src, func(tab Table, items []map[string]any) error {
		files[tab.File] = items
		return nil
	}); err != nil {
		t.Fatalf("export: %v", err)
	}
	importInto := func(files map[string][]map[string]any) int {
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
		return count(t, dst, `SELECT COUNT(*) FROM node_locations l JOIN nodes n ON n.id = l.node_id
			WHERE n.slug = 'patch-1' AND l.label = 'Studio' AND l.latitude = 40.05 AND n.location_label = 'Gallery'`)
	}
	if got := importInto(files); got != 1 {
		t.Errorf("round trip: %d Studio rows on patch-1, want 1", got)
	}
	delete(files, "node_locations.json")
	if got := importInto(files); got != 0 {
		t.Errorf("an archive from before the table imported %d locations, want none", got)
	}
}

// A member carries out the locations of the patches that travel for them
// and of no other.
func TestMemberExport_OtherLocationsFollowTheirPatch(t *testing.T) {
	db := testDB(t)
	f := seedTwoRooms(t, db)
	for _, nodeID := range []string{f.privOwn, f.privOther, f.pubOther} {
		mustExec(t, db, `INSERT INTO node_locations (id, node_id, label, address, position, created_at, updated_at)
			VALUES (?, ?, 'Annex', 'Water St', 0, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, nextID(), nodeID)
	}
	mine := memberFiles(t, db, f.viewer)["node_locations.json"]
	if !has(mine, "node_id", f.privOwn) || !has(mine, "node_id", f.pubOther) {
		t.Error("the locations of a patch that travelled did not")
	}
	if has(mine, "node_id", f.privOther) {
		t.Error("a private patch the viewer holds no role on gave up its locations")
	}
}
