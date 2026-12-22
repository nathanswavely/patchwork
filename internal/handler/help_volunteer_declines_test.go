package handler_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// The second review of asking to volunteer
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decision 4): a decline the asker cannot erase, a door that closes without
// taking the roster with it, an approval that outlasts the patch adding
// areas, and a coordinator rung once a day by one person.

// ageDeclines moves every decline of the person back past the wait.
func (rm *room) ageDeclines(t *testing.T, userID string) {
	t.Helper()
	mustExec(t, rm.db, `UPDATE help_volunteer_declines SET declined_at = '2026-01-01T00:00:00Z' WHERE user_id = ?`, userID)
}

// Stepping back took the area rows, and with them the decline, so DELETE
// then PUT skipped the wait and came back unmarked.
func TestADeclineSurvivesSteppingBack(t *testing.T) {
	v := newVolRig(t)
	stranger := v.strangerID(t)
	v.askOK(t, v.strangerTok, v.ask(v.southeast))
	if code, _ := v.answer(t, v.areaRow(t, stranger, v.southeast), "decline", v.memberTok); code != http.StatusOK {
		t.Fatalf("decline: %d", code)
	}
	if w := v.vol(t, "DELETE", helpVolunteer, v.kindID, "", nil, v.strangerTok); w.Code != http.StatusOK {
		t.Fatalf("step back: %d", w.Code)
	}
	w := v.vol(t, "PUT", helpVolunteer, v.kindID, "", v.ask(v.southeast), v.strangerTok)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "You can ask again for that area after") {
		t.Fatalf("asking again at once after stepping back: %d %s", w.Code, w.Body.String())
	}
	v.ageDeclines(t, stranger)
	v.askOK(t, v.strangerTok, v.ask(v.southeast))
	row := v.areaRow(t, stranger, v.southeast)
	if s := v.areaStatus(t, row); s != "pending" {
		t.Errorf("asked again after the wait: %q", s)
	}
	if !v.declinedBefore(t, row) {
		t.Error("an ask made after stepping back does not say it was declined before")
	}
}

// Leaving a re-asked area out of one save and naming it again lost the mark.
func TestADeclineSurvivesDroppingAnArea(t *testing.T) {
	v := newVolRig(t)
	stranger := v.strangerID(t)
	v.askOK(t, v.strangerTok, v.ask(v.southeast, v.westEnd))
	v.answer(t, v.areaRow(t, stranger, v.southeast), "decline", v.memberTok)
	v.ageDeclines(t, stranger)
	v.askOK(t, v.strangerTok, v.ask(v.southeast, v.westEnd))
	if !v.declinedBefore(t, v.areaRow(t, stranger, v.southeast)) {
		t.Error("re-asked, the area does not say it was declined before")
	}
	v.askOK(t, v.strangerTok, v.ask(v.westEnd))
	v.askOK(t, v.strangerTok, v.ask(v.southeast, v.westEnd))
	if !v.declinedBefore(t, v.areaRow(t, stranger, v.southeast)) {
		t.Error("dropped and named again, the area does not say it was declined before")
	}
}

// A patch's areas are part of a door nobody has opened yet.
func TestAreasAreNotPublicUntilAKindTakesAsks(t *testing.T) {
	rm := newRoom(t)
	rm.setAreas(t, "Southeast Lancaster (Mrs. Ortiz's block)", "West End")
	kind := rm.newKind(t, "Snow")
	areas := func() []interface{} {
		t.Helper()
		w := rm.vol(t, "GET", helpVolunteering, "", "", nil, "")
		if w.Code != http.StatusOK {
			t.Fatalf("read: %d", w.Code)
		}
		return decodeJSON(t, w)["areas"].([]interface{})
	}
	if got := areas(); len(got) != 0 {
		t.Errorf("no kind takes asks, yet the areas are public: %v", got)
	}
	rm.helpOK(t, "PATCH", helpKind, kind, helpBody{"volunteers_ask": true}, http.StatusOK)
	if got := areas(); len(got) != 2 {
		t.Errorf("a kind takes asks: %v", got)
	}
	rm.helpOK(t, "PATCH", helpKind, kind, helpBody{"active": false}, http.StatusOK)
	if got := areas(); len(got) != 0 {
		t.Errorf("the kind switched off: %v", got)
	}
}

// Turning asking off stops new asks and new yeses. The people already
// approved are still volunteers, and still listed and endable.
func TestSwitchingAskingOffKeepsTheRoster(t *testing.T) {
	v := newVolRig(t)
	stranger := v.strangerID(t)
	v.askOK(t, v.strangerTok, v.ask(v.southeast))
	approved := v.areaRow(t, stranger, v.southeast)
	if code, b := v.answer(t, approved, "approve", v.memberTok); code != http.StatusOK {
		t.Fatalf("approve: %d %v", code, b)
	}
	v.askOK(t, v.followerTok, v.ask(v.southeast))
	waiting := v.areaRow(t, v.followerID, v.southeast)
	v.askOK(t, v.otherTok, v.ask(v.southeast))
	waiting2 := v.areaRow(t, v.otherID, v.southeast)

	v.helpOK(t, "PATCH", helpKind, v.kindID, helpBody{"volunteers_ask": false}, http.StatusOK)

	list := decodeJSON(t, v.vol(t, "GET", helpVolunteers, "", "?status=active", nil, v.adminTok))
	items := list["items"].([]interface{})
	if len(items) != 1 || items[0].(map[string]interface{})["id"] != approved {
		t.Fatalf("the approved volunteers of a closed kind: %v", items)
	}
	if items[0].(map[string]interface{})["kind_closed"] != true {
		t.Errorf("an approved row of a closed kind says so: %v", items[0])
	}
	if c := list["counts"].(map[string]interface{}); c["active"] != float64(1) || c["pending"] != float64(0) {
		t.Errorf("counts with the door closed: %v", c)
	}
	if items := decodeJSON(t, v.vol(t, "GET", helpVolunteers, "", "", nil, v.adminTok))["items"].([]interface{}); len(items) != 0 {
		t.Errorf("waiting asks of a closed kind are not in the waiting list: %v", items)
	}
	if code, _ := v.answer(t, waiting, "approve", v.memberTok); code != http.StatusConflict {
		t.Errorf("a yes to a waiting ask of a closed kind: %d", code)
	}
	if code, _ := v.answer(t, waiting2, "decline", v.memberTok); code != http.StatusOK {
		t.Errorf("a no to a waiting ask of a closed kind: %d", code)
	}
	if code, b := v.answer(t, approved, "decline", v.memberTok); code != http.StatusOK {
		t.Errorf("ending an approved volunteer of a closed kind: %d %v", code, b)
	}
	if s := v.areaStatus(t, approved); s != "declined" {
		t.Errorf("ended: %q", s)
	}
}

// A person approved while the patch kept no areas keeps that approval when
// it adds some, through every save they make.
func TestAnApprovalBeforeAreasOutlastsThem(t *testing.T) {
	rm := newRoom(t)
	kind := rm.askingKind(t, "Rides")
	stranger := rm.strangerID(t)
	if w := rm.vol(t, "PUT", helpVolunteer, kind, "", helpBody{"area_ids": []string{}, "answers": []helpBody{}}, rm.strangerTok); w.Code != http.StatusOK {
		t.Fatalf("ask: %d %s", w.Code, w.Body.String())
	}
	var row string
	if err := rm.db.QueryRow(`SELECT va.id FROM help_volunteer_areas va JOIN help_volunteers v ON v.id = va.volunteer_id WHERE v.user_id = ?`, stranger).Scan(&row); err != nil {
		t.Fatal(err)
	}
	if w := rm.vol(t, "POST", helpVolAnswer, row, "", helpBody{"answer": "approve"}, rm.adminTok); w.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", w.Code, w.Body.String())
	}
	areas := rm.setAreas(t, "North", "South")
	status := func() string {
		var s string
		if err := rm.db.QueryRow(`SELECT status FROM help_volunteer_areas WHERE id = ?`, row).Scan(&s); err != nil {
			return ""
		}
		return s
	}

	w := rm.vol(t, "PUT", helpVolunteer, kind, "", helpBody{"area_ids": []string{}, "answers": []helpBody{}, "visible": false}, rm.strangerTok)
	if w.Code != http.StatusOK || status() != "active" {
		t.Fatalf("a save naming no area: %d %s, row %q", w.Code, w.Body.String(), status())
	}
	w = rm.vol(t, "PUT", helpVolunteer, kind, "", helpBody{"area_ids": []string{areas[0]}, "answers": []helpBody{}}, rm.strangerTok)
	if w.Code != http.StatusOK || status() != "active" {
		t.Fatalf("a save naming North: %d %s, row %q", w.Code, w.Body.String(), status())
	}
	mine := decodeJSON(t, w)["areas"].([]interface{})
	if len(mine) != 2 {
		t.Fatalf("mine: %v", mine)
	}
	unnamed := 0
	for _, a := range mine {
		if a := a.(map[string]interface{}); a["area_id"] == nil && a["status"] == "active" {
			unnamed++
		}
	}
	if unnamed != 1 {
		t.Errorf("the approval before areas in mine: %v", mine)
	}

	// Only a coordinator of every area, or an admin, may end it.
	rm.grant(t, kind, helpBody{"user_id": rm.memberID, "all_areas": false, "area_ids": []string{areas[0]}})
	if w := rm.vol(t, "POST", helpVolAnswer, row, "", helpBody{"answer": "decline"}, rm.memberTok); w.Code != http.StatusNotFound {
		t.Errorf("a coordinator of North ends it: %d", w.Code)
	}
	if w := rm.vol(t, "POST", helpVolAnswer, row, "", helpBody{"answer": "decline"}, rm.adminTok); w.Code != http.StatusOK || status() != "declined" {
		t.Errorf("an admin ends it: %d %q", w.Code, status())
	}
}

// One person asking for one kind in five areas, in five saves, rang a
// coordinator of every area five times.
func TestAPersonRingsACoordinatorOnceADayWhateverTheyAsk(t *testing.T) {
	rm := newRoom(t)
	handler.SetNotifier(notifications.NewNotifier(rm.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	areas := rm.setAreas(t, "A", "B", "C", "D", "E")
	kind := rm.askingKind(t, "Snow")
	rm.grant(t, kind, helpBody{"user_id": rm.memberID, "all_areas": true, "area_ids": []string{}})
	for _, a := range areas {
		if w := rm.vol(t, "PUT", helpVolunteer, kind, "", helpBody{"area_ids": []string{a}, "answers": []helpBody{}}, rm.strangerTok); w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	if n := countNotifications(t, rm.db, rm.memberID, notifications.HelpVolunteerAsked, 2); n != 1 {
		t.Errorf("a coordinator of every area was rung %d times by one person", n)
	}
	var cols int
	if err := rm.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('help_volunteer_rings')`).Scan(&cols); err != nil || cols != 4 {
		t.Errorf("the rings table holds the asker, the recipient, the kind and the time: %d columns %v", cols, err)
	}

	// The hourly sweep forgets a ring once it can pace nothing.
	mustExec(t, rm.db, `UPDATE help_volunteer_rings SET rung_at = '2026-01-01T00:00:00Z'`)
	handler.RunHourlySweeps(rm.db)
	if n := rm.count(t, `SELECT COUNT(*) FROM help_volunteer_rings`); n != 0 {
		t.Errorf("rings older than two days after the sweep: %d", n)
	}
}

// On a patch that keeps no areas every save names the one row, so a save
// after the wait asked again by accident. It takes ask_again now.
func TestASaveThatChangesNothingAsksNothing(t *testing.T) {
	rm := newRoom(t)
	kind := rm.askingKind(t, "Rides")
	stranger := rm.strangerID(t)
	empty := helpBody{"area_ids": []string{}, "answers": []helpBody{}}
	rm.vol(t, "PUT", helpVolunteer, kind, "", empty, rm.strangerTok)
	var row string
	if err := rm.db.QueryRow(`SELECT va.id FROM help_volunteer_areas va JOIN help_volunteers v ON v.id = va.volunteer_id WHERE v.user_id = ?`, stranger).Scan(&row); err != nil {
		t.Fatal(err)
	}
	rm.vol(t, "POST", helpVolAnswer, row, "", helpBody{"answer": "decline"}, rm.adminTok)
	status := func() string {
		var s string
		_ = rm.db.QueryRow(`SELECT status FROM help_volunteer_areas WHERE id = ?`, row).Scan(&s)
		return s
	}
	again := helpBody{"area_ids": []string{}, "answers": []helpBody{}, "ask_again": true}
	if w := rm.vol(t, "PUT", helpVolunteer, kind, "", again, rm.strangerTok); w.Code != http.StatusConflict {
		t.Errorf("asking again inside the wait: %d %s", w.Code, w.Body.String())
	}
	rm.ageDeclines(t, stranger)
	if w := rm.vol(t, "PUT", helpVolunteer, kind, "", helpBody{"area_ids": []string{}, "answers": []helpBody{}, "visible": false}, rm.strangerTok); w.Code != http.StatusOK || status() != "declined" {
		t.Errorf("a listing-only save after the wait: %d %s, row %q", w.Code, w.Body.String(), status())
	}
	if w := rm.vol(t, "PUT", helpVolunteer, kind, "", again, rm.strangerTok); w.Code != http.StatusOK || status() != "pending" {
		t.Errorf("asking again after the wait: %d %s, row %q", w.Code, w.Body.String(), status())
	}

	// Saving what is already stored spends nothing.
	v := newVolRig(t)
	v.askOK(t, v.followerTok, v.ask(v.southeast))
	for i := 0; i < 15; i++ {
		if w := v.vol(t, "PUT", helpVolunteer, v.kindID, "", v.ask(v.southeast), v.followerTok); w.Code != http.StatusOK {
			t.Fatalf("unchanged save %d: %d %s", i+1, w.Code, w.Body.String())
		}
	}
}

// The list hides an ask from a suspended, deleted or banned person; its id
// does not reach it either.
func TestAHiddenAskCannotBeAnsweredByItsID(t *testing.T) {
	for name, hide := range map[string]string{
		"suspended": `UPDATE users SET suspended_at = '2026-01-01T00:00:00Z' WHERE id = ?`,
		"deleted":   `UPDATE users SET deleted_at = '2026-01-01T00:00:00Z' WHERE id = ?`,
	} {
		t.Run(name, func(t *testing.T) {
			v := newVolRig(t)
			stranger := v.strangerID(t)
			v.askOK(t, v.strangerTok, v.ask(v.southeast))
			row := v.areaRow(t, stranger, v.southeast)
			mustExec(t, v.db, hide, stranger)
			if items := decodeJSON(t, v.vol(t, "GET", helpVolunteers, "", "", nil, v.memberTok))["items"].([]interface{}); len(items) != 0 {
				t.Errorf("listed: %v", items)
			}
			for _, answer := range []string{"decline", "approve"} {
				if code, _ := v.answer(t, row, answer, v.memberTok); code != http.StatusNotFound {
					t.Errorf("%s by id: %d", answer, code)
				}
			}
		})
	}
	t.Run("interim-banned", func(t *testing.T) {
		v := newVolRig(t)
		v.askOK(t, v.followerTok, v.ask(v.southeast))
		row := v.areaRow(t, v.followerID, v.southeast)
		mustExec(t, v.db, `INSERT INTO proposals (id, node_id, author_id, title, body, status, proposal_type, created_at, updated_at, target_user_id, removal, interim_ban)
			VALUES ('p1', ?, ?, 't', 'b', 'open', 'membership', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', ?, 'ban', 1)`, v.nodeID, v.adminID, v.followerID)
		mustExec(t, v.db, `UPDATE memberships SET status = 'banned' WHERE user_id = ? AND node_id = ?`, v.followerID, v.nodeID)
		if code, _ := v.answer(t, row, "decline", v.memberTok); code != http.StatusNotFound {
			t.Errorf("decline by id: %d", code)
		}
	})
}

// A person who left as an admin years ago and is let back in by a yes
// starts their role on the day of the yes.
func TestReadmissionStartsTheRoleAfresh(t *testing.T) {
	v := newVolRig(t)
	stranger := v.strangerID(t)
	mustExec(t, v.db, `INSERT INTO memberships (id, user_id, node_id, role, status, joined_at, role_since)
		VALUES ('mx', ?, ?, 'admin', 'left', '2020-01-01T00:00:00Z', '2020-01-01T00:00:00Z')`, stranger, v.nodeID)
	v.askOK(t, v.strangerTok, v.ask(v.southeast))
	if code, b := v.answer(t, v.areaRow(t, stranger, v.southeast), "approve", v.memberTok); code != http.StatusOK {
		t.Fatalf("approve: %d %v", code, b)
	}
	var role, since string
	if err := v.db.QueryRow(`SELECT role, COALESCE(role_since, joined_at) FROM memberships WHERE id = 'mx'`).Scan(&role, &since); err != nil {
		t.Fatal(err)
	}
	if role != "member" || strings.HasPrefix(since, "2020") {
		t.Errorf("readmitted: role %s, role since %s", role, since)
	}
}

// The person's export carries their listing choice and the declines they
// cannot take back; a decline they gave as a coordinator outlives them.
func TestThePersonalExportCarriesTheListingChoiceAndDeclines(t *testing.T) {
	v := newVolRig(t)
	stranger := v.strangerID(t)
	body := v.ask(v.southeast, v.westEnd)
	body["visible"] = false
	v.askOK(t, v.strangerTok, body)
	v.answer(t, v.areaRow(t, stranger, v.westEnd), "decline", v.otherTok)

	doc := decodeJSON(t, requestExport(t, v.db, v.strangerTok))
	asks := exportSection(t, doc, "help_volunteering")
	if len(asks) != 1 || asks[0].(map[string]interface{})["visible"] != float64(0) {
		t.Errorf("the listing choice: %v", asks)
	}
	declines := exportSection(t, doc, "help_volunteer_declines")
	if len(declines) != 1 {
		t.Fatalf("declines: %v", declines)
	}
	d := declines[0].(map[string]interface{})
	if d["kind_name"] != "Snow" || d["node_slug"] != "room" || d["area_name"] != "West End" || d["declined_at"] == nil {
		t.Errorf("a decline: %v", d)
	}
	if _, has := d["declined_by"]; has {
		t.Error("who declined is the coordinator's act")
	}

	// The coordinator deletes their account: the decline they gave stays.
	if w := deleteMe(t, v.db, v.otherTok, "nbother"); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	if n := v.count(t, `SELECT COUNT(*) FROM help_volunteer_declines WHERE user_id = ? AND declined_by = ?`, stranger, v.otherID); n != 1 {
		t.Errorf("a decline given by a deleted account: %d", n)
	}
	// The person deletes theirs: their declines go.
	for _, q := range handler.DeletionPurgeStatements() {
		if _, err := v.db.Exec(q, stranger); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if n := v.count(t, `SELECT COUNT(*) FROM help_volunteer_declines WHERE user_id = ?`, stranger); n != 0 {
		t.Errorf("the purge left %d declines", n)
	}
}
