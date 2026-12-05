package seamrip

import (
	"fmt"
	"testing"
)

// Credit for adding a patch travels in an admin seamrip with its rows, and a
// member seamrip carries none of it
// (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md).
func TestAdderCreditTravelsInTheAdminSeamripOnly(t *testing.T) {
	src := testDB(t)
	seedSource(t, src)
	mustExec(t, src, `UPDATE users SET credit_added_patches = 1 WHERE username = 'user2'`)
	mustExec(t, src, `UPDATE nodes SET submitted_by = (SELECT id FROM users WHERE username = 'user2'),
		added_by_hidden = 1 WHERE slug = 'patch-1'`)

	files := map[string][]map[string]any{}
	if err := Export(src, func(tab Table, items []map[string]any) error {
		files[tab.File] = items
		return nil
	}); err != nil {
		t.Fatalf("export: %v", err)
	}
	dst := testDB(t)
	if _, _, err := Import(dst,
		func(file string) ([]map[string]any, error) { return files[file], nil },
		nextID); err != nil {
		t.Fatalf("import: %v", err)
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM users WHERE username = 'user2' AND credit_added_patches = 1`); n != 1 {
		t.Error("the admin seamrip lost a person's credit switch")
	}
	if n := count(t, dst, `SELECT COUNT(*) FROM nodes n JOIN users u ON u.id = n.submitted_by
		WHERE n.slug = 'patch-1' AND n.added_by_hidden = 1 AND u.username = 'user2'`); n != 1 {
		t.Error("the admin seamrip lost the owner's refusal or the adder it refuses")
	}

	var viewer string
	if err := src.QueryRow(`SELECT id FROM users WHERE username = 'user1'`).Scan(&viewer); err != nil {
		t.Fatal(err)
	}
	mine := memberFiles(t, src, viewer)
	for _, u := range mine["users.json"] {
		if v, ok := u["credit_added_patches"]; !ok || fmt.Sprint(v) != "0" {
			t.Errorf("a member seamrip carried %v's credit switch", u["username"])
		}
	}
	for _, n := range mine["nodes.json"] {
		if n["submitted_by"] != nil {
			t.Errorf("a member seamrip carried %v's adder", n["slug"])
		}
		if v, ok := n["added_by_hidden"]; !ok || fmt.Sprint(v) != "0" {
			t.Errorf("a member seamrip carried %v's added_by_hidden", n["slug"])
		}
	}
}
