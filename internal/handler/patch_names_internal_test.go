package handler

import (
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
)

// The tombstone rule keeps its place at the front (docs/adr/086): a deleted
// account is never shown by a name it went by in a patch, even if a row
// somehow still carries one.
func TestPatchNameExpr_TombstoneFirstThenPatchThenAccount(t *testing.T) {
	db := newRulesNoticeTestDB(t)

	user := func(username, display string) string {
		id := auth.NewUUIDv7()
		if _, err := db.Exec(`INSERT INTO users (id, username, display_name, role) VALUES (?, ?, ?, 'member')`, id, username, display); err != nil {
			t.Fatal(err)
		}
		return id
	}
	owner := user("xowner", "Owner")
	live := user("xlive", "Live Account")
	gone := user("xgone", "Gone Account")
	plain := user("xplain", "Plain Account")
	node := func(slug string) string {
		id := auth.NewUUIDv7()
		if _, err := db.Exec(`INSERT INTO nodes (id, owner_id, name, slug, description, node_type, visibility, membership_policy, status)
			VALUES (?, ?, ?, ?, '', 'leaf', 'public', 'open', 'active')`, id, owner, slug, slug); err != nil {
			t.Fatal(err)
		}
		return id
	}
	here, there := node("x-here"), node("x-there")
	for _, uid := range []string{live, gone, plain} {
		name := any("In The Room")
		if uid == plain {
			name = nil
		}
		if _, err := db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status, patch_name) VALUES (?, ?, ?, 'member', 'active', ?)`,
			auth.NewUUIDv7(), uid, here, name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("UPDATE users SET deleted_at = '2026-12-08T00:00:00Z' WHERE id = ?", gone); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct{ why, user, node, want string }{
		{"a member with a name here", live, here, "In The Room"},
		{"the same person in another patch", live, there, "Live Account"},
		{"a member with no name here", plain, here, "Plain Account"},
		{"a tombstone whose row still carries one", gone, here, DeletedAccountName},
	} {
		if got := nameInPatch(db, c.user, c.node); got != c.want {
			t.Errorf("%s: got %q, want %q", c.why, got, c.want)
		}
	}
}
