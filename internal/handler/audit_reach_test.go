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

// grantTrustOn writes a per-patch trusted-contributor grant as `by` would.
func grantTrustOn(t *testing.T, db *database.DB, nodeID, userID, by string) {
	t.Helper()
	if _, err := db.Exec(
		`INSERT INTO node_trusted_contributors (node_id, user_id, granted_by, granted_at, source)
		 VALUES (?, ?, ?, strftime('%Y-%m-%dT%H:%M:%fZ','now'), 'admin')`,
		nodeID, userID, by); err != nil {
		t.Fatalf("grant per-patch trust: %v", err)
	}
}

// A trust grant excuses an instance admin from the mark only when somebody
// else gave it. GrantTrustedPatch does not stop an instance admin granting to
// themselves, so a self-given grant would let the role write its own excuse
// and act unmarked; a second person's grant is real vouching. The quilt-wide
// flag records no granter and never excuses. An ordinary trusted
// contributor's entry is unmarked as it always was. Who may act does not
// change for anybody: every caller here gets through every door.
func TestATrustGrantExcusesTheMarkOnlyWhenSomebodyElseGaveIt(t *testing.T) {
	type caller struct {
		name   string
		token  string
		marked bool
	}
	setup := func(t *testing.T) (*database.DB, string, []caller) {
		t.Helper()
		db := setupTestDB(t)
		granter, _ := createTestUser(t, db, "granter", "admin")
		nodeID := createTestNode(t, db, granter.ID, "Gallery Row", "gallery-row", "open")
		makeClaimable(t, db, nodeID, "gallery.test")

		vouched, vouchedTok := createTestUser(t, db, "vouched", "admin")
		grantTrustOn(t, db, nodeID, vouched.ID, granter.ID)
		selfGranted, selfTok := createTestUser(t, db, "self-granted", "admin")
		grantTrustOn(t, db, nodeID, selfGranted.ID, selfGranted.ID)
		flagged, flaggedTok := createTestUser(t, db, "flagged", "admin")
		trusted, trustedTok := createTestUser(t, db, "trusted", "member")
		grantTrustOn(t, db, nodeID, trusted.ID, granter.ID)
		quiltWide, quiltWideTok := createTestUser(t, db, "quilt-wide", "member")
		if _, err := db.Exec(`UPDATE users SET trusted_contributor = 1 WHERE id IN (?, ?)`, flagged.ID, quiltWide.ID); err != nil {
			t.Fatalf("set quilt-wide trust: %v", err)
		}

		return db, nodeID, []caller{
			{"an instance admin whose grant another admin gave", vouchedTok, false},
			{"an instance admin who granted themselves", selfTok, true},
			{"an instance admin with only the quilt-wide flag", flaggedTok, true},
			{"a trusted contributor granted on this patch", trustedTok, false},
			{"a trusted contributor with the quilt-wide flag", quiltWideTok, false},
		}
	}
	checkMark := func(t *testing.T, db *database.DB, action string, marked bool) {
		t.Helper()
		detail := lastAuditDetail(t, db, action)
		if _, present := detail["acting_without_role"]; present != marked {
			t.Errorf("acting_without_role present = %v, want %v (detail %v)", present, marked, detail)
		}
	}

	t.Run("posting an event", func(t *testing.T) {
		db, nodeID, callers := setup(t)
		for _, c := range callers {
			t.Run(c.name, func(t *testing.T) {
				w := postEvent(t, db, c.token, map[string]interface{}{
					"node_id": nodeID, "title": c.name, "starts_at": "2030-06-01T19:00:00Z",
				})
				if w.Code != 201 {
					t.Fatalf("POST answered %d: %s", w.Code, w.Body.String())
				}
				var status string
				if err := db.QueryRow(`SELECT status FROM events WHERE title = ?`, c.name).Scan(&status); err != nil || status != "active" {
					t.Fatalf("event status = %q (%v), want active", status, err)
				}
				checkMark(t, db, "event.create", c.marked)
			})
		}
	})

	t.Run("uploading a CSV", func(t *testing.T) {
		db, _, callers := setup(t)
		for _, c := range callers {
			t.Run(c.name, func(t *testing.T) {
				r := authedRequest("POST", "/api/v1/nodes/gallery-row/events/bulk", map[string]interface{}{
					"events": []map[string]interface{}{{"title": c.name, "starts_at": "2030-07-01T19:00:00Z"}},
				}, c.token)
				w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/events/bulk", handler.BulkCreateEvents(db), r)
				if w.Code != 200 {
					t.Fatalf("bulk answered %d: %s", w.Code, w.Body.String())
				}
				checkMark(t, db, "event.bulk_upload", c.marked)
			})
		}
	})

	t.Run("setting the contact address", func(t *testing.T) {
		db, _, callers := setup(t)
		for _, c := range callers {
			t.Run(c.name, func(t *testing.T) {
				r := authedRequest("PUT", "/api/v1/nodes/gallery-row/contact", map[string]any{"email": "hello@gallery.test"}, c.token)
				w := serveMux(t, db, "PUT", "/api/v1/nodes/{slug}/contact", handler.SetNodeContact(db), r)
				if w.Code != 200 {
					t.Fatalf("PUT contact answered %d: %s", w.Code, w.Body.String())
				}
				checkMark(t, db, "node.contact_set", c.marked)
			})
		}
	})
}

// Editing your own event on an unclaimed patch is a door the grant opens to
// its creator, and the same rule holds there: only a grant somebody else gave
// excuses an instance admin.
func TestEditingYourOwnUnclaimedEventFollowsWhoGaveTheGrant(t *testing.T) {
	db := setupTestDB(t)
	granter, _ := createTestUser(t, db, "granter", "admin")
	nodeID := createTestNode(t, db, granter.ID, "Gallery Row", "gallery-row", "open")
	makeClaimable(t, db, nodeID, "gallery.test")

	vouched, vouchedTok := createTestUser(t, db, "vouched", "admin")
	grantTrustOn(t, db, nodeID, vouched.ID, granter.ID)
	selfGranted, selfTok := createTestUser(t, db, "self-granted", "admin")
	grantTrustOn(t, db, nodeID, selfGranted.ID, selfGranted.ID)

	for _, tc := range []struct {
		name   string
		author string
		token  string
		marked bool
	}{
		{"an instance admin whose grant another admin gave", vouched.ID, vouchedTok, false},
		{"an instance admin who granted themselves", selfGranted.ID, selfTok, true},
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
