package handler_test

import (
	"encoding/json"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// The audit mark for the instance-admin reach
// (docs/adr/2026-10-20-an-act-the-instance-role-let-through-says-so.md).
//
// One edit, three callers. The patch's own admin and an instance admin who is
// also the patch's admin act on standing, and their entries look exactly as
// they did. An instance admin holding no role acts on the instance role
// alone, and only that entry says so. cmd/patchwork's route walk checks the
// mark is on every entry such a caller writes; this checks it is on nothing
// else.
func TestAnActTheInstanceRoleLetThroughSaysSo(t *testing.T) {
	db := setupTestDB(t)

	owner, ownerToken := createTestUser(t, db, "weaver", "member")
	nodeID := createTestNode(t, db, owner.ID, "Gallery Row", "gallery-row", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")

	both, bothToken := createTestUser(t, db, "both", "admin")
	createTestMembership(t, db, both.ID, nodeID, "admin", "active")

	member, memberToken := createTestUser(t, db, "member-steward", "admin")
	createTestMembership(t, db, member.ID, nodeID, "member", "active")

	_, stewardToken := createTestUser(t, db, "steward", "admin")

	cases := []struct {
		name   string
		token  string
		marked bool
	}{
		{"the patch's own admin", ownerToken, false},
		{"an instance admin who is also the patch's admin", bothToken, false},
		{"an instance admin who is only a member", memberToken, true},
		{"an instance admin holding no role", stewardToken, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := authedRequest("PATCH", "/api/v1/nodes/gallery-row", map[string]any{"description": tc.name}, tc.token)
			w := serveMux(t, db, "PATCH", "/api/v1/nodes/{slug}", handler.UpdateNode(db), r)
			if w.Code != 200 {
				t.Fatalf("PATCH answered %d: %s", w.Code, w.Body.String())
			}

			detail := lastAuditDetail(t, db, "node.update")
			if got := detail["acting_without_role"] == true; got != tc.marked {
				t.Errorf("acting_without_role = %v, want %v (detail %v)", detail["acting_without_role"], tc.marked, detail)
			}
			if _, present := detail["acting_without_role"]; present && !tc.marked {
				t.Errorf("an act on standing carries the key at all (detail %v); it should be absent, not false", detail)
			}
			// The mark is added to the entry, never in place of it.
			if fields, _ := detail["fields"].([]any); len(fields) != 1 || fields[0] != "description" {
				t.Errorf("fields = %v, want [description]", detail["fields"])
			}
		})
	}
}

func lastAuditDetail(t *testing.T, db *database.DB, action string) map[string]any {
	t.Helper()
	var metadata string
	if err := db.QueryRow(
		`SELECT metadata FROM audit_log WHERE action = ? ORDER BY rowid DESC LIMIT 1`, action,
	).Scan(&metadata); err != nil {
		t.Fatalf("no %s entry: %v", action, err)
	}
	var detail map[string]any
	if err := json.Unmarshal([]byte(metadata), &detail); err != nil {
		t.Fatalf("%s metadata is not a JSON object: %q", action, metadata)
	}
	return detail
}

// An entry that carries no mark keeps the shape it had before the mark
// existed. reachDetail hands back the caller's payload unchanged, and for
// the many entries with no payload that is a nil map, which marshals to
// `null`. The ADR promises an unchanged shape, and the admin audit page
// shows a Details button for anything but `{}`.
func TestAnUnmarkedEntryWithNoDetailIsStillAnObject(t *testing.T) {
	db := setupTestDB(t)

	owner, ownerToken := createTestUser(t, db, "weaver", "member")
	nodeID := createTestNode(t, db, owner.ID, "Gallery Row", "gallery-row", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")
	author, _ := createTestUser(t, db, "author", "member")
	createTestMembership(t, db, author.ID, nodeID, "member", "active")
	eventID := createTestEvent(t, db, nodeID, author.ID, "Open studio")

	r := authedRequest("DELETE", "/api/v1/events/"+eventID, nil, ownerToken)
	w := serveMux(t, db, "DELETE", "/api/v1/events/{id}", handler.DeleteEvent(db), r)
	if w.Code != 200 {
		t.Fatalf("DELETE answered %d: %s", w.Code, w.Body.String())
	}

	var metadata string
	if err := db.QueryRow(
		`SELECT metadata FROM audit_log WHERE action = 'event.delete' ORDER BY rowid DESC LIMIT 1`,
	).Scan(&metadata); err != nil {
		t.Fatalf("no event.delete entry: %v", err)
	}
	if metadata != "{}" {
		t.Errorf("an unmarked entry with no detail wrote %q, want {}", metadata)
	}
}

// Custody of an unclaimed patch is marked like every other reach: the
// contact address an intro goes to is entered on the instance role or on a
// trusted contributor's grant, and only the first says so.
func TestSettingAnUnclaimedPatchsContactIsMarkedForTheInstanceRole(t *testing.T) {
	f := setupIntro(t)
	for _, tc := range []struct {
		name   string
		token  string
		marked bool
	}{
		{"an instance admin", f.adminTok, true},
		{"a trusted contributor", f.trustedTok, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if code := f.setContact(t, tc.token, "hello@venue.test"); code != 200 {
				t.Fatalf("PUT contact answered %d", code)
			}
			detail := lastAuditDetail(t, f.db, "node.contact_set")
			if _, present := detail["acting_without_role"]; present != tc.marked {
				t.Errorf("acting_without_role present = %v, want %v (detail %v)", present, tc.marked, detail)
			}
		})
	}
}

// Editing your own event is yours only where your standing lets you edit
// it. On a patch that runs itself a creator holding no role there keeps no
// residual rights (docs/adr/026), so an instance admin's edit of an event
// they created there went through on the instance role and says so. A
// member editing their own event did not.
func TestEditingYourOwnEventIsMarkedWhereOnlyTheInstanceRoleAllowsIt(t *testing.T) {
	db := setupTestDB(t)

	owner, _ := createTestUser(t, db, "weaver", "member")
	nodeID := createTestNode(t, db, owner.ID, "Gallery Row", "gallery-row", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")

	member, memberToken := createTestUser(t, db, "member", "member")
	createTestMembership(t, db, member.ID, nodeID, "member", "active")
	steward, stewardToken := createTestUser(t, db, "steward", "admin")

	for _, tc := range []struct {
		name   string
		author string
		token  string
		marked bool
	}{
		{"a member's own event", member.ID, memberToken, false},
		{"an instance admin's own event on a patch they hold no role in", steward.ID, stewardToken, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eventID := createTestEvent(t, db, nodeID, tc.author, "Open studio")
			r := authedRequest("PATCH", "/api/v1/events/"+eventID, map[string]any{"title": "Open studio, late"}, tc.token)
			w := serveMux(t, db, "PATCH", "/api/v1/events/{id}", handler.UpdateEvent(db), r)
			if w.Code != 200 {
				t.Fatalf("PATCH answered %d: %s", w.Code, w.Body.String())
			}
			detail := lastAuditDetail(t, db, "event.update")
			if _, present := detail["acting_without_role"]; present != tc.marked {
				t.Errorf("acting_without_role present = %v, want %v (detail %v)", present, tc.marked, detail)
			}
		})
	}
}
