package handler_test

import (
	"net/http"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// A coordinator is a grant on one kind of help, held by an active member or
// admin of the patch, and it ends with the membership
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md).

func coordinator(t *testing.T, list []interface{}, userID string) map[string]interface{} {
	t.Helper()
	for _, c := range list {
		if m := c.(map[string]interface{}); m["user_id"] == userID {
			return m
		}
	}
	t.Fatalf("no coordinator %s in %v", userID, list)
	return nil
}

func TestCoordinatorsAreTheWholeSetAndAGrantKeepsWhoGaveIt(t *testing.T) {
	rm := newRoom(t)
	areaIDs := rm.setAreas(t, "Southeast", "Cabbage Hill", "West End")
	kindID := rm.newKind(t, "Snow")

	list := rm.grant(t, kindID,
		helpBody{"user_id": rm.memberID, "all_areas": false, "area_ids": []string{areaIDs[2], areaIDs[0], areaIDs[2]}},
		// all_areas stores no area rows, whatever area_ids says.
		helpBody{"user_id": rm.otherID, "all_areas": true, "area_ids": []string{areaIDs[1]}},
	)
	if len(list) != 2 {
		t.Fatalf("want 2 coordinators, got %v", list)
	}
	member := coordinator(t, list, rm.memberID)
	if member["username"] != "nbmember" || member["display_name"] != "nbmember" || member["all_areas"] != false {
		t.Errorf("the member's grant: %v", member)
	}
	// The areas named, once each, in the patch's own order.
	if ids := member["area_ids"].([]interface{}); len(ids) != 2 || ids[0] != areaIDs[0] || ids[1] != areaIDs[2] {
		t.Errorf("area_ids: want [%s %s], got %v", areaIDs[0], areaIDs[2], ids)
	}
	other := coordinator(t, list, rm.otherID)
	if other["all_areas"] != true || len(other["area_ids"].([]interface{})) != 0 {
		t.Errorf("a grant on all areas names none: %v", other)
	}
	if n := rm.count(t, `SELECT COUNT(*) FROM help_coordinator_areas WHERE user_id = ?`, rm.otherID); n != 0 {
		t.Errorf("all_areas stored %d area rows", n)
	}

	// The grant is dated and attributed. A second admin setting the list
	// again changes what it covers and not who gave it or when.
	if _, err := rm.db.Exec(`UPDATE help_kind_coordinators SET granted_at = '2026-01-01T00:00:00Z' WHERE kind_id = ?`, kindID); err != nil {
		t.Fatal(err)
	}
	second, secondTok := createTestUser(t, rm.db, "nbsecondadmin", "member")
	createTestMembership(t, rm.db, second.ID, rm.nodeID, "admin", "active")
	w := rm.help(t, "PUT", helpCoords, kindID, helpBody{"coordinators": []helpBody{
		{"user_id": rm.memberID, "all_areas": true},
		{"user_id": second.ID, "all_areas": true},
	}}, secondTok)
	if w.Code != http.StatusOK {
		t.Fatalf("second admin's PUT: %d %s", w.Code, w.Body.String())
	}
	var grantedBy, grantedAt string
	var allAreas bool
	if err := rm.db.QueryRow(`SELECT granted_by, granted_at, all_areas FROM help_kind_coordinators WHERE kind_id = ? AND user_id = ?`,
		kindID, rm.memberID).Scan(&grantedBy, &grantedAt, &allAreas); err != nil {
		t.Fatal(err)
	}
	if grantedBy != rm.adminID || grantedAt != "2026-01-01T00:00:00Z" {
		t.Errorf("a grant that already existed keeps who gave it and when: %s %s", grantedBy, grantedAt)
	}
	if !allAreas || rm.count(t, `SELECT COUNT(*) FROM help_coordinator_areas WHERE user_id = ?`, rm.memberID) != 0 {
		t.Error("the grant now covers all areas and names none")
	}
	if n := rm.count(t, `SELECT COUNT(*) FROM help_kind_coordinators WHERE kind_id = ? AND user_id = ?`, kindID, rm.otherID); n != 0 {
		t.Error("a person left out of the set loses the grant")
	}
	if n := rm.count(t, `SELECT COUNT(*) FROM help_kind_coordinators WHERE kind_id = ? AND user_id = ? AND granted_by = ?`, kindID, second.ID, second.ID); n != 1 {
		t.Error("a new grant is attributed to the admin who gave it")
	}
	// The read carries the same list.
	kinds := decodeJSON(t, rm.help(t, "GET", helpPath, "", nil, rm.adminTok))["kinds"].([]interface{})
	if c := kinds[0].(map[string]interface{})["coordinators"].([]interface{}); len(c) != 2 {
		t.Errorf("the read lists the kind's coordinators: %v", c)
	}
	// An empty set ends every grant.
	if list := rm.grant(t, kindID); len(list) != 0 {
		t.Errorf("an empty set is no coordinators, got %v", list)
	}
}

// A coordinator is named as a participant in the patch, so by the name they
// go by there.
func TestACoordinatorIsNamedAsThePatchKnowsThem(t *testing.T) {
	rm := newRoom(t)
	kindID := rm.newKind(t, "Snow")
	if _, err := rm.db.Exec(`UPDATE memberships SET patch_name = 'Stage Name' WHERE node_id = ? AND user_id = ?`, rm.nodeID, rm.memberID); err != nil {
		t.Fatal(err)
	}
	list := rm.grant(t, kindID, helpBody{"user_id": rm.memberID, "all_areas": true})
	if c := coordinator(t, list, rm.memberID); c["display_name"] != "Stage Name" || c["username"] != "nbmember" {
		t.Errorf("want the patch name beside the username, got %v", c)
	}
}

func TestCoordinatorsRefuseWhoAndWhatTheGrantCannotName(t *testing.T) {
	rm := newRoom(t)
	areaIDs := rm.setAreas(t, "Southeast")
	kindID := rm.newKind(t, "Snow")
	if _, err := rm.db.Exec(`INSERT INTO help_areas (id, node_id, name, created_at, updated_at) VALUES ('their-area', ?, 'Theirs', 'x', 'x')`, rm.elsewhereNodeID); err != nil {
		t.Fatal(err)
	}
	var strangerID, elsewhereID string
	if err := rm.db.QueryRow(`SELECT id FROM users WHERE username = 'nbstranger'`).Scan(&strangerID); err != nil {
		t.Fatal(err)
	}
	if err := rm.db.QueryRow(`SELECT id FROM users WHERE username = 'nbelsewhere'`).Scan(&elsewhereID); err != nil {
		t.Fatal(err)
	}
	pending, _ := createTestUser(t, rm.db, "nbpending", "member")
	createTestMembership(t, rm.db, pending.ID, rm.nodeID, "member", "pending")

	// Whoever is not an active member or admin of this patch gets one
	// sentence, so the answer says nothing about any account.
	var sentence string
	for name, userID := range map[string]string{
		"a follower":                 rm.followerID,
		"somebody with no role":      strangerID,
		"an admin of another patch":  elsewhereID,
		"a person who asked to join": pending.ID,
		"an id that names nobody":    "no-such-user",
		"no id":                      "",
	} {
		w := rm.help(t, "PUT", helpCoords, kindID, helpBody{"coordinators": []helpBody{{"user_id": userID, "all_areas": true}}}, rm.adminTok)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d: %s", name, w.Code, w.Body.String())
			continue
		}
		msg, _ := decodeJSON(t, w)["error"].(string)
		if sentence == "" {
			sentence = msg
		}
		if msg == "" || msg != sentence {
			t.Errorf("%s: the refusal differs (%q vs %q), which tells one account from another", name, msg, sentence)
		}
	}

	thirtyOne := []helpBody{}
	for i := 0; i < 31; i++ {
		thirtyOne = append(thirtyOne, helpBody{"user_id": rm.memberID, "all_areas": true})
	}
	bad := map[string][]helpBody{
		"named areas with none named":     {{"user_id": rm.memberID, "all_areas": false}},
		"named areas with an empty list":  {{"user_id": rm.memberID, "all_areas": false, "area_ids": []string{}}},
		"all_areas left out and no areas": {{"user_id": rm.memberID}},
		"an area of another patch":        {{"user_id": rm.memberID, "all_areas": false, "area_ids": []string{"their-area"}}},
		"an area that is nobody's":        {{"user_id": rm.memberID, "all_areas": false, "area_ids": []string{areaIDs[0], "no-such-area"}}},
		"the same person twice":           {{"user_id": rm.memberID, "all_areas": true}, {"user_id": rm.memberID, "all_areas": true}},
		"more than thirty":                thirtyOne,
	}
	for name, list := range bad {
		if w := rm.help(t, "PUT", helpCoords, kindID, helpBody{"coordinators": list}, rm.adminTok); w.Code != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d: %s", name, w.Code, w.Body.String())
		}
	}
	if n := rm.count(t, `SELECT COUNT(*) FROM help_kind_coordinators`); n != 0 {
		t.Errorf("a refused set granted %d people", n)
	}
	// An admin may coordinate too.
	rm.grant(t, kindID, helpBody{"user_id": rm.adminID, "all_areas": false, "area_ids": areaIDs})
}

// Removing an area takes it out of every grant that named it.
func TestRemovingAnAreaDropsItFromACoordinatorsAreas(t *testing.T) {
	rm := newRoom(t)
	areaIDs := rm.setAreas(t, "Southeast", "West End")
	kindID := rm.newKind(t, "Snow")
	rm.grant(t, kindID, helpBody{"user_id": rm.memberID, "all_areas": false, "area_ids": areaIDs})

	rm.helpOK(t, "PUT", helpAreas, "", helpBody{"areas": []helpBody{{"id": areaIDs[1], "name": "West End"}}}, http.StatusOK)

	kinds := decodeJSON(t, rm.help(t, "GET", helpPath, "", nil, rm.adminTok))["kinds"].([]interface{})
	c := coordinator(t, kinds[0].(map[string]interface{})["coordinators"].([]interface{}), rm.memberID)
	if ids := c["area_ids"].([]interface{}); len(ids) != 1 || ids[0] != areaIDs[1] {
		t.Errorf("the grant keeps the area that is left and no other: %v", ids)
	}
	if n := rm.count(t, `SELECT COUNT(*) FROM help_coordinator_areas WHERE area_id = ?`, areaIDs[0]); n != 0 {
		t.Error("a removed area is still named by a grant")
	}
}

// The grant ends with the membership, whichever way the membership ends,
// and with it the person's way into the room.
func TestACoordinatorsGrantEndsWithTheirMembership(t *testing.T) {
	endings := map[string]func(t *testing.T, rm *room){
		"leaving": func(t *testing.T, rm *room) {
			w := rm.do(t, "POST", "/api/v1/nodes/{slug}/leave", "/api/v1/nodes/room/leave", nil, rm.memberTok, handler.LeaveNode(rm.db))
			if w.Code != http.StatusOK {
				t.Fatalf("leave: %d %s", w.Code, w.Body.String())
			}
		},
		"removal": func(t *testing.T, rm *room) {
			rm.updateMember(t, map[string]interface{}{"status": "removed"})
		},
		"a ban": func(t *testing.T, rm *room) {
			rm.updateMember(t, map[string]interface{}{"status": "banned"})
		},
		"demotion to follower": func(t *testing.T, rm *room) {
			rm.updateMember(t, map[string]interface{}{"role": "follower"})
		},
		"the row being deleted": func(t *testing.T, rm *room) {
			if _, err := rm.db.Exec(`DELETE FROM memberships WHERE node_id = ? AND user_id = ?`, rm.nodeID, rm.memberID); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, end := range endings {
		t.Run(name, func(t *testing.T) {
			rm := newRoom(t)
			// The patch's admin acts directly on a member only where the
			// maintainer decides (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
			if _, err := rm.db.Exec(`UPDATE nodes SET governance_config = json_set(governance_config, '$.decision_method', 'admin') WHERE id = ?`, rm.nodeID); err != nil {
				t.Fatal(err)
			}
			areaIDs := rm.setAreas(t, "Southeast")
			snow, rides := rm.newKind(t, "Snow"), rm.newKind(t, "Rides")
			rm.grant(t, snow,
				helpBody{"user_id": rm.memberID, "all_areas": false, "area_ids": areaIDs},
				helpBody{"user_id": rm.otherID, "all_areas": true})
			rm.grant(t, rides, helpBody{"user_id": rm.memberID, "all_areas": true})
			// The same person coordinates a kind of another patch, which
			// nothing here ends.
			createTestMembership(t, rm.db, rm.memberID, rm.elsewhereNodeID, "member", "active")
			if _, err := rm.db.Exec(`INSERT INTO help_kinds (id, node_id, name, created_at, updated_at) VALUES ('ek', ?, 'Meals', 'x', 'x')`, rm.elsewhereNodeID); err != nil {
				t.Fatal(err)
			}
			if _, err := rm.db.Exec(`INSERT INTO help_kind_coordinators (kind_id, user_id, granted_by, granted_at) VALUES ('ek', ?, ?, 'x')`, rm.memberID, rm.memberID); err != nil {
				t.Fatal(err)
			}
			if w := rm.help(t, "GET", helpPath, "", nil, rm.memberTok); w.Code != http.StatusOK {
				t.Fatalf("a coordinator is in the room before: %d", w.Code)
			}

			end(t, rm)

			if n := rm.count(t, `SELECT COUNT(*) FROM help_kind_coordinators WHERE user_id = ? AND kind_id IN (?, ?)`, rm.memberID, snow, rides); n != 0 {
				t.Errorf("%d of the grants outlived the membership", n)
			}
			if n := rm.count(t, `SELECT COUNT(*) FROM help_coordinator_areas WHERE user_id = ?`, rm.memberID); n != 0 {
				t.Errorf("%d of the grant's areas outlived it", n)
			}
			if n := rm.count(t, `SELECT COUNT(*) FROM help_kind_coordinators WHERE user_id = ? AND kind_id = ?`, rm.otherID, snow); n != 1 {
				t.Error("somebody else's grant on the same kind ended too")
			}
			if n := rm.count(t, `SELECT COUNT(*) FROM help_kind_coordinators WHERE user_id = ? AND kind_id = 'ek'`, rm.memberID); n != 1 {
				t.Error("the person's grant in another patch ended too")
			}
			if w := rm.help(t, "GET", helpPath, "", nil, rm.memberTok); w.Code != http.StatusNotFound {
				t.Errorf("without the grant the person is outside the room: got %d", w.Code)
			}
		})
	}
}

// What does not end a membership does not end the grant: a member made an
// admin is still a coordinator.
func TestAPromotionKeepsTheGrant(t *testing.T) {
	rm := newRoom(t)
	kindID := rm.newKind(t, "Snow")
	rm.grant(t, kindID, helpBody{"user_id": rm.memberID, "all_areas": true})
	for _, change := range []string{`role = 'admin'`, `visible = 0`, `role = 'member'`} {
		if _, err := rm.db.Exec(`UPDATE memberships SET `+change+` WHERE node_id = ? AND user_id = ?`, rm.nodeID, rm.memberID); err != nil {
			t.Fatal(err)
		}
		if n := rm.count(t, `SELECT COUNT(*) FROM help_kind_coordinators WHERE user_id = ?`, rm.memberID); n != 1 {
			t.Errorf("%s ended the grant", change)
		}
	}
}

// updateMember is the patch's admin changing the member's row through the
// members route.
func (rm *room) updateMember(t *testing.T, body map[string]interface{}) {
	t.Helper()
	w := rm.do(t, "PATCH", "/api/v1/nodes/{slug}/members/{userId}", "/api/v1/nodes/room/members/"+rm.memberID, body, rm.adminTok, handler.UpdateMember(rm.db))
	if w.Code != http.StatusOK {
		t.Fatalf("update member %v: %d %s", body, w.Code, w.Body.String())
	}
}

// Deleting an account takes the grants it held and leaves the ones it gave.
func TestAccountDeletionEndsTheGrantsAPersonHeld(t *testing.T) {
	rm := newRoom(t)
	areaIDs := rm.setAreas(t, "Southeast")
	kindID := rm.newKind(t, "Snow")
	rm.grant(t, kindID,
		helpBody{"user_id": rm.memberID, "all_areas": false, "area_ids": areaIDs},
		helpBody{"user_id": rm.otherID, "all_areas": true})

	for _, q := range handler.DeletionPurgeStatements() {
		if _, err := rm.db.Exec(q, rm.memberID); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if n := rm.count(t, `SELECT COUNT(*) FROM help_kind_coordinators WHERE user_id = ?`, rm.memberID); n != 0 {
		t.Error("a deleted account still coordinates")
	}
	if n := rm.count(t, `SELECT COUNT(*) FROM help_coordinator_areas WHERE user_id = ?`, rm.memberID); n != 0 {
		t.Error("a deleted account's grant still names areas")
	}
	if n := rm.count(t, `SELECT COUNT(*) FROM help_kind_coordinators WHERE user_id = ? AND granted_by = ?`, rm.otherID, rm.adminID); n != 1 {
		t.Error("somebody else's grant went with the account")
	}
}

// A person's export carries the kinds of help they coordinate and the areas
// their grants name.
func TestThePersonalExportCarriesAPersonsOwnGrants(t *testing.T) {
	rm := newRoom(t)
	areaIDs := rm.setAreas(t, "Southeast", "West End")
	kindID := rm.newKind(t, "Snow")
	rm.grant(t, kindID,
		helpBody{"user_id": rm.memberID, "all_areas": false, "area_ids": areaIDs[1:]},
		helpBody{"user_id": rm.otherID, "all_areas": true})

	doc := decodeJSON(t, requestExport(t, rm.db, rm.memberTok))
	kinds := exportSection(t, doc, "help_kinds_coordinated")
	if len(kinds) != 1 {
		t.Fatalf("want the member's one grant, got %v", kinds)
	}
	k := kinds[0].(map[string]interface{})
	if k["kind_name"] != "Snow" || k["node_slug"] != "room" || k["granted_at"] == "" || k["granted_at"] == nil {
		t.Errorf("the grant names its kind, its patch and its date: %v", k)
	}
	if _, has := k["granted_by"]; has {
		t.Error("who gave the grant is the admin's act and is not in the person's export")
	}
	areas := exportSection(t, doc, "help_areas_coordinated")
	if len(areas) != 1 || areas[0].(map[string]interface{})["area_name"] != "West End" {
		t.Errorf("want the one area the grant names, got %v", areas)
	}
	// Somebody who coordinates nothing carries nothing of it.
	doc = decodeJSON(t, requestExport(t, rm.db, rm.followerTok))
	if got := exportSection(t, doc, "help_kinds_coordinated"); len(got) != 0 {
		t.Errorf("a follower's export lists grants: %v", got)
	}
}

// An interim ban is not an ending yet. The grant is kept while the members
// vote, because a vote that does not carry puts the person "back as you
// were"; it opens nothing meanwhile, since the room asks for an active
// membership as well; and it ends when the vote carries.
func TestAnInterimBanKeepsTheGrantUnlessTheVoteCarries(t *testing.T) {
	const at = "2026-01-01T00:00:00Z"
	grants := func(t *testing.T, rig adminDecidesRig) int {
		t.Helper()
		var n int
		if err := rig.db.QueryRow(`SELECT COUNT(*) FROM help_kind_coordinators WHERE user_id = ?`, rig.memberID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	reads := func(t *testing.T, rig adminDecidesRig) int {
		t.Helper()
		r := authedRequest("GET", "/api/v1/nodes/"+rig.slug+"/help", nil, rig.memberTok)
		return serveMux(t, rig.db, "GET", "/api/v1/nodes/{slug}/help", handler.GetHelp(rig.db), r).Code
	}
	held := func(t *testing.T, slug string, extra map[string]any) (adminDecidesRig, string) {
		t.Helper()
		rig := newTemplateRig(t, "casual", slug)
		mustExec(t, rig.db, `INSERT INTO help_kinds (id, node_id, name, created_at, updated_at) VALUES ('kind-'||?, ?, 'Snow', ?, ?)`,
			slug, rig.nodeID, at, at)
		mustExec(t, rig.db, `INSERT INTO help_kind_coordinators (kind_id, user_id, all_areas, granted_by, granted_at) VALUES ('kind-'||?, ?, 1, ?, ?)`,
			slug, rig.memberID, rig.adminID, at)
		if code := reads(t, rig); code != http.StatusOK {
			t.Fatalf("a coordinator reads the setup: %d", code)
		}
		body := map[string]any{"interim_ban": true}
		for k, v := range extra {
			body[k] = v
		}
		code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, body)
		if code != http.StatusCreated {
			t.Fatalf("interim ban: %d %s", code, id)
		}
		if _, status, _ := standing(t, rig.db, rig.nodeID, rig.memberID); status != "banned" {
			t.Fatalf("the interim ban did not take effect: %q", status)
		}
		if n := grants(t, rig); n != 1 {
			t.Fatalf("held out while the members vote, the person holds %d grants, want 1", n)
		}
		if code := reads(t, rig); code != http.StatusNotFound {
			t.Fatalf("held out of the patch, the person reads its help setup: %d, want 404", code)
		}
		return rig, id
	}

	t.Run("the vote fails", func(t *testing.T) {
		rig, id := held(t, "hib-fail", nil)
		voteOn(t, rig.db, id, rig.member2Tok, "reject")
		settle(t, rig.db, id)
		if n := grants(t, rig); n != 1 {
			t.Errorf("back as they were, with %d grants, want 1", n)
		}
		if code := reads(t, rig); code != http.StatusOK {
			t.Errorf("back in the patch, the coordinator reads the setup: %d, want 200", code)
		}
	})
	t.Run("the vote carries a removal", func(t *testing.T) {
		rig, id := held(t, "hib-remove", nil)
		voteOn(t, rig.db, id, rig.adminTok, "approve")
		voteOn(t, rig.db, id, rig.member2Tok, "approve")
		settle(t, rig.db, id)
		if n := grants(t, rig); n != 0 {
			t.Errorf("removed by the vote, the person still holds %d grants", n)
		}
	})
	t.Run("the vote carries a ban", func(t *testing.T) {
		rig, id := held(t, "hib-ban", map[string]any{"removal": "ban", "ban_days": 30})
		voteOn(t, rig.db, id, rig.adminTok, "approve")
		voteOn(t, rig.db, id, rig.member2Tok, "approve")
		settle(t, rig.db, id)
		if n := grants(t, rig); n != 0 {
			t.Errorf("banned by the vote, the person still holds %d grants", n)
		}
	})
}
