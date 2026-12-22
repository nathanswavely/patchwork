package handler_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// What an adversarial review of asking to volunteer found, each as the
// scenario that proved it
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decision 4).

// A kind takes asks only once its admins set it to: the door, the kinds a
// person may ask for and the PUT all follow the switch, and the settings
// read says where it stands.
func TestAKindTakesAsksOnlyWhenItsAdminsSaySo(t *testing.T) {
	rm := newRoom(t)
	kindID := rm.newKind(t, "Snow")
	k := rm.helpOK(t, "PATCH", helpKind, kindID, helpBody{"description": "Walks"}, http.StatusOK)
	if k["volunteers_ask"] != false || k["active"] != true {
		t.Fatalf("a new kind is on and takes no asks: %v", k)
	}
	if kinds := decodeJSON(t, rm.vol(t, "GET", helpVolunteering, "", "", nil, ""))["kinds"].([]interface{}); len(kinds) != 0 {
		t.Errorf("a kind not taking asks is offered: %v", kinds)
	}
	if w := rm.vol(t, "PUT", helpVolunteer, kindID, "", helpBody{}, rm.strangerTok); w.Code != http.StatusNotFound {
		t.Errorf("asking where the kind takes no asks: %d %s", w.Code, w.Body.String())
	}
	rm.helpOK(t, "PATCH", helpKind, kindID, helpBody{"volunteers_ask": true}, http.StatusOK)
	if w := rm.vol(t, "PUT", helpVolunteer, kindID, "", helpBody{}, rm.strangerTok); w.Code != http.StatusOK {
		t.Errorf("asking once it does: %d %s", w.Code, w.Body.String())
	}
	got := rm.helpOK(t, "GET", helpPath, "", nil, http.StatusOK)
	if kinds := got["kinds"].([]interface{}); len(kinds) != 1 || kinds[0].(map[string]interface{})["volunteers_ask"] != true {
		t.Errorf("the settings read: %v", kinds)
	}
}

// Probe P2: a kind switched off after the ask admitted the person anyway,
// and the asker could no longer see the ask to step back from it.
func TestASwitchedOffKindAdmitsNobodyAndTheAskerCanStillLeave(t *testing.T) {
	for _, off := range []helpBody{{"active": false}, {"volunteers_ask": false}} {
		v := newVolRig(t)
		stranger := v.strangerID(t)
		v.askOK(t, v.strangerTok, v.ask(v.southeast))
		row := v.areaRow(t, stranger, v.southeast)
		v.helpOK(t, "PATCH", helpKind, v.kindID, off, http.StatusOK)

		mine := decodeJSON(t, v.vol(t, "GET", helpVolunteering, "", "", nil, v.strangerTok))["mine"].([]interface{})
		if len(mine) != 1 || mine[0].(map[string]interface{})["closed"] != true || mine[0].(map[string]interface{})["kind_name"] != "Snow" {
			t.Errorf("%v: the asker's own ask, marked closed: %v", off, mine)
		}
		if items := decodeJSON(t, v.vol(t, "GET", helpVolunteers, "", "", nil, v.memberTok))["items"].([]interface{}); len(items) != 0 {
			t.Errorf("%v: the queue shows an ask nobody may answer: %v", off, items)
		}
		if code, _ := v.answer(t, row, "approve", v.memberTok); code != http.StatusConflict {
			t.Errorf("%v: approving on a closed kind: %d", off, code)
		}
		if role, status := v.membership(t, stranger); role != "" || status != "" {
			t.Errorf("%v: a closed kind admitted somebody: %s/%s", off, role, status)
		}
		if w := v.vol(t, "POST", helpVolPause, v.kindID, "", helpBody{"paused": true}, v.strangerTok); w.Code != http.StatusOK {
			t.Errorf("%v: pausing a closed ask: %d", off, w.Code)
		}
		if w := v.vol(t, "DELETE", helpVolunteer, v.kindID, "", nil, v.strangerTok); w.Code != http.StatusOK {
			t.Errorf("%v: stepping back from a closed ask: %d", off, w.Code)
		}
		if n := v.count(t, `SELECT COUNT(*) FROM help_volunteers WHERE user_id = ?`, stranger); n != 0 {
			t.Errorf("%v: stepped back, %d asks left", off, n)
		}
	}
}

// Probes P10 and P11: pausing used to be a whole PUT, so an ask made before
// the patch added an area or a required question could not be paused, and
// pausing rewrote every answer.
func TestPausingChecksNothingAboutTheAsk(t *testing.T) {
	v := newVolRig(t)
	v.askOK(t, v.strangerTok, v.ask(v.southeast))
	v.helpOK(t, "PATCH", helpKind, v.kindID, helpBody{"questions": []helpBody{
		{"id": v.q1, "prompt": "Do you have a criminal record?", "required": false},
		{"id": v.q2, "prompt": "Which mornings can you do?", "required": true},
		{"id": "", "prompt": "New and required", "required": true},
	}}, http.StatusOK)

	w := v.vol(t, "POST", helpVolPause, v.kindID, "", helpBody{"paused": true}, v.strangerTok)
	if w.Code != http.StatusOK || decodeJSON(t, w)["paused"] != true {
		t.Fatalf("pause: %d %s", w.Code, w.Body.String())
	}
	var prompt string
	if err := v.db.QueryRow(`SELECT prompt FROM help_volunteer_answers WHERE question_id = ?`, v.q1).Scan(&prompt); err != nil || prompt != "Do you have a shovel?" {
		t.Errorf("pausing rewrote an answer's question: %q %v", prompt, err)
	}
	for name, c := range map[string]struct {
		tok, kind string
		body      interface{}
		code      int
	}{
		"nobody's ask":           {v.followerTok, v.kindID, helpBody{"paused": true}, 404},
		"an unknown kind":        {v.strangerTok, "nope", helpBody{"paused": true}, 404},
		"no paused":              {v.strangerTok, v.kindID, helpBody{}, 400},
		"not a body":             {v.strangerTok, v.kindID, nil, 400},
		"signed out":             {"", v.kindID, helpBody{"paused": true}, 401},
		"unpausing, as it stood": {v.strangerTok, v.kindID, helpBody{"paused": false}, 200},
	} {
		if w := v.vol(t, "POST", helpVolPause, c.kind, "", c.body, c.tok); w.Code != c.code {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
}

// Probe P9: a save re-bound every stored answer to the question's current
// wording, so "Two" became the answer to a question the patch had rewritten.
func TestAnAnswerKeepsTheQuestionItAnswered(t *testing.T) {
	v := newVolRig(t)
	v.askOK(t, v.strangerTok, v.ask(v.southeast))
	v.helpOK(t, "PATCH", helpKind, v.kindID, helpBody{"questions": []helpBody{
		{"id": v.q1, "prompt": "Do you have a criminal record?", "required": false},
		{"id": v.q2, "prompt": "Which weekday mornings?", "required": true},
	}}, http.StatusOK)
	// The same answers to both, and a new area.
	v.askOK(t, v.strangerTok, v.ask(v.southeast, v.westEnd))
	prompts := func() map[string]string {
		out := map[string]string{}
		rows, err := v.db.Query(`SELECT question_id, prompt FROM help_volunteer_answers`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var q, p string
			if err := rows.Scan(&q, &p); err != nil {
				t.Fatal(err)
			}
			out[q] = p
		}
		return out
	}
	if got := prompts(); got[v.q1] != "Do you have a shovel?" || got[v.q2] != "Which mornings can you do?" {
		t.Errorf("an unchanged answer keeps its question: %v", got)
	}
	// A changed answer takes the question as it is asked now.
	v.askOK(t, v.strangerTok, helpBody{"area_ids": []string{v.southeast}, "answers": []helpBody{
		{"question_id": v.q1, "answer": "Two"}, {"question_id": v.q2, "answer": "Tuesdays"}}})
	if got := prompts(); got[v.q1] != "Do you have a shovel?" || got[v.q2] != "Which weekday mornings?" {
		t.Errorf("a changed answer: %v", got)
	}
}

// A declined area is the coordinator's answer: leaving it out of a save does
// not erase it, and naming it again waits thirty days.
func TestADeclinedAreaIsKeptAndWaitsBeforeItIsAskedAgain(t *testing.T) {
	v := newVolRig(t)
	stranger := v.strangerID(t)
	v.askOK(t, v.strangerTok, v.ask(v.southeast, v.westEnd))
	se, we := v.areaRow(t, stranger, v.southeast), v.areaRow(t, stranger, v.westEnd)
	v.answer(t, we, "decline", v.otherTok)

	got := v.askOK(t, v.strangerTok, v.ask(v.southeast))
	if s := v.areaStatus(t, we); s != "declined" {
		t.Errorf("a declined area left out of a save: %q", s)
	}
	var again interface{}
	for _, a := range got["areas"].([]interface{}) {
		if a.(map[string]interface{})["area_id"] == v.westEnd {
			again = a.(map[string]interface{})["ask_again_after"]
		}
	}
	until := time.Now().UTC().Add(30 * 24 * time.Hour).Format("2006-01-02")
	if s, ok := again.(string); !ok || s[:10] != until {
		t.Errorf("the declined area says when it may be asked for again: %v, want %s", again, until)
	}

	w := v.vol(t, "PUT", helpVolunteer, v.kindID, "", v.ask(v.southeast, v.westEnd), v.strangerTok)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "You can ask again for that area after "+until) {
		t.Errorf("naming a declined area again too soon: %d %s", w.Code, w.Body.String())
	}

	// Every area declined, the person can still change their answers.
	v.answer(t, se, "decline", v.memberTok)
	if w := v.vol(t, "PUT", helpVolunteer, v.kindID, "", helpBody{"area_ids": []string{}, "answers": []helpBody{
		{"question_id": v.q2, "answer": "Only Saturdays"}}}, v.strangerTok); w.Code != http.StatusOK {
		t.Errorf("a save with every area declined: %d %s", w.Code, w.Body.String())
	}
	if v.areaStatus(t, se) != "declined" || v.areaStatus(t, we) != "declined" {
		t.Error("the declined areas went")
	}

	// A month later it waits again.
	mustExec(t, v.db, `UPDATE help_volunteer_declines SET declined_at = '2026-01-01T00:00:00Z' WHERE (kind_id, user_id, area_key) IN (SELECT v.kind_id, v.user_id, COALESCE(va.area_id, '') FROM help_volunteer_areas va JOIN help_volunteers v ON v.id = va.volunteer_id WHERE va.id = ?)`, we)
	v.askOK(t, v.strangerTok, v.ask(v.westEnd))
	if s := v.areaStatus(t, we); s != "pending" {
		t.Errorf("asked again after the wait: %q", s)
	}
	// Whoever answers the new ask is told it was declined before.
	if !v.declinedBefore(t, we) {
		t.Error("the waiting ask does not say its area was declined before")
	}
}

// declinedBefore reads one row's declined_before from the coordinators'
// list, as the patch's admin.
func (v *volRig) declinedBefore(t *testing.T, rowID string) bool {
	t.Helper()
	w := v.vol(t, "GET", helpVolunteers, "", "", nil, v.adminTok)
	if w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	for _, it := range decodeJSON(t, w)["items"].([]interface{}) {
		if row := it.(map[string]interface{}); row["id"] == rowID {
			return row["declined_before"] == true
		}
	}
	t.Fatalf("row %s is not in the waiting list", rowID)
	return false
}

// A first ask is not marked as declined before.
func TestAFirstAskIsNotMarkedDeclinedBefore(t *testing.T) {
	v := newVolRig(t)
	v.askOK(t, v.strangerTok, v.ask(v.southeast))
	var strangerID string
	if err := v.db.QueryRow(`SELECT v.user_id FROM help_volunteers v WHERE v.kind_id = ?`, v.kindID).Scan(&strangerID); err != nil {
		t.Fatal(err)
	}
	if v.declinedBefore(t, v.areaRow(t, strangerID, v.southeast)) {
		t.Error("a first ask says its area was declined before")
	}
}

// Probe P3: an asker could ring a coordinator who blocked them, and anybody
// covering the area, as often as they toggled it.
func TestAnAskRingsEachCoordinatorOnceADay(t *testing.T) {
	v := newVolRig(t)
	handler.SetNotifier(notifications.NewNotifier(v.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	stranger := v.strangerID(t)
	mustExec(t, v.db, `INSERT INTO blocked_people (blocker_id, blocked_id) VALUES (?, ?)`, v.memberID, stranger)
	// Ten saves in all, the most an account makes at once.
	for i := 0; i < 3; i++ {
		v.askOK(t, v.strangerTok, v.ask(v.southeast))
		v.askOK(t, v.strangerTok, v.ask(v.westEnd))
	}
	v.vol(t, "DELETE", helpVolunteer, v.kindID, "", nil, v.strangerTok)
	v.askOK(t, v.strangerTok, v.ask(v.westEnd))
	if got := countNotifications(t, v.db, v.memberID, notifications.HelpVolunteerAsked, 0); got != 0 {
		t.Errorf("a coordinator who blocked the asker was rung %d times", got)
	}
	if got := countNotifications(t, v.db, v.otherID, notifications.HelpVolunteerAsked, 1); got != 1 {
		t.Errorf("West End's coordinator, asked again and again: %d", got)
	}
	// The ask still waits for the coordinator who blocked them.
	v.askOK(t, v.strangerTok, v.ask(v.southeast, v.westEnd))
	if items := decodeJSON(t, v.vol(t, "GET", helpVolunteers, "", "", nil, v.memberTok))["items"].([]interface{}); len(items) != 1 {
		t.Errorf("the blocked asker's ask in the queue: %v", items)
	}

	// Declined and asked again inside the day: it waits, and rings nobody.
	row := v.areaRow(t, stranger, v.westEnd)
	v.answer(t, row, "decline", v.otherTok)
	mustExec(t, v.db, `UPDATE help_volunteer_declines SET declined_at = '2026-01-01T00:00:00Z' WHERE (kind_id, user_id, area_key) IN (SELECT v.kind_id, v.user_id, COALESCE(va.area_id, '') FROM help_volunteer_areas va JOIN help_volunteers v ON v.id = va.volunteer_id WHERE va.id = ?)`, row)
	v.askOK(t, v.strangerTok, v.ask(v.southeast, v.westEnd))
	if s := v.areaStatus(t, row); s != "pending" {
		t.Errorf("asked again: %q", s)
	}
	if got := countNotifications(t, v.db, v.otherID, notifications.HelpVolunteerAsked, 2); got != 1 {
		t.Errorf("a second ring inside a day: %d", got)
	}

	// A day on, it rings again.
	mustExec(t, v.db, `UPDATE help_volunteer_rings SET rung_at = '2026-01-01T00:00:00Z'`)
	v.answer(t, row, "decline", v.otherTok)
	mustExec(t, v.db, `UPDATE help_volunteer_declines SET declined_at = '2026-01-01T00:00:00Z' WHERE (kind_id, user_id, area_key) IN (SELECT v.kind_id, v.user_id, COALESCE(va.area_id, '') FROM help_volunteer_areas va JOIN help_volunteers v ON v.id = va.volunteer_id WHERE va.id = ?)`, row)
	v.askOK(t, v.strangerTok, v.ask(v.southeast, v.westEnd))
	if got := countNotifications(t, v.db, v.otherID, notifications.HelpVolunteerAsked, 2); got != 2 {
		t.Errorf("a day later: %d", got)
	}
}

// Saving an ask is rationed per account: ten, then one every six minutes.
func TestSavingAnAskIsRationed(t *testing.T) {
	v := newVolRig(t)
	_, tok := createTestUser(t, v.db, "nbrationed", "member")
	codes := []int{}
	// Each save changes an answer: a save that changes nothing spends
	// nothing (TestASaveThatChangesNothingAsksNothing).
	for i := 0; i < 11; i++ {
		body := helpBody{"area_ids": []string{v.southeast}, "answers": []helpBody{
			{"question_id": v.q2, "answer": fmt.Sprintf("Mornings, week %d", i+1)}}}
		codes = append(codes, v.vol(t, "PUT", helpVolunteer, v.kindID, "", body, tok).Code)
	}
	for i, c := range codes[:10] {
		if c != http.StatusOK {
			t.Errorf("save %d: %d", i+1, c)
		}
	}
	if codes[10] != http.StatusTooManyRequests {
		t.Errorf("the eleventh save: %d", codes[10])
	}
	// A refusal costs nothing: another account is not affected, and a
	// stepped-back ask is still the person's to leave.
	if w := v.vol(t, "DELETE", helpVolunteer, v.kindID, "", nil, tok); w.Code != http.StatusOK {
		t.Errorf("stepping back while rationed: %d", w.Code)
	}
}

// The listing choice made when asking is the one the membership carries.
func TestAYesListsThePersonAsTheyAsked(t *testing.T) {
	visible := func(t *testing.T, v *volRig, userID string) bool {
		t.Helper()
		var vis bool
		if err := v.db.QueryRow(`SELECT visible FROM memberships WHERE user_id = ? AND node_id = ?`, userID, v.nodeID).Scan(&vis); err != nil {
			t.Fatal(err)
		}
		return vis
	}
	t.Run("hidden, with no row", func(t *testing.T) {
		v := newVolRig(t)
		stranger := v.strangerID(t)
		body := v.ask(v.southeast)
		body["visible"] = false
		v.askOK(t, v.strangerTok, body)
		v.answer(t, v.areaRow(t, stranger, v.southeast), "approve", v.memberTok)
		if visible(t, v, stranger) {
			t.Error("asked hidden, listed")
		}
		if n := v.count(t, `SELECT COUNT(*) FROM audit_log WHERE action = 'membership.visibility' AND user_id = ?`, stranger); n != 1 {
			t.Errorf("the choice is audited as a join's is: %d", n)
		}
	})
	t.Run("never stated, with no row", func(t *testing.T) {
		v := newVolRig(t)
		stranger := v.strangerID(t)
		v.askOK(t, v.strangerTok, v.ask(v.southeast))
		v.answer(t, v.areaRow(t, stranger, v.southeast), "approve", v.memberTok)
		if !visible(t, v, stranger) {
			t.Error("a choice never stated is listed, as a join that does not say is")
		}
	})
	t.Run("a hidden follow, never stated", func(t *testing.T) {
		v := newVolRig(t)
		mustExec(t, v.db, `UPDATE memberships SET visible = 0 WHERE user_id = ? AND node_id = ?`, v.followerID, v.nodeID)
		v.askOK(t, v.followerTok, v.ask(v.southeast))
		v.answer(t, v.areaRow(t, v.followerID, v.southeast), "approve", v.memberTok)
		if visible(t, v, v.followerID) {
			t.Error("a follow's own switch was turned on by a choice never made")
		}
	})
	t.Run("a follow, listed later", func(t *testing.T) {
		v := newVolRig(t)
		mustExec(t, v.db, `UPDATE memberships SET visible = 0 WHERE user_id = ? AND node_id = ?`, v.followerID, v.nodeID)
		body := v.ask(v.southeast)
		body["visible"] = false
		v.askOK(t, v.followerTok, body)
		body["visible"] = true
		v.askOK(t, v.followerTok, body)
		v.answer(t, v.areaRow(t, v.followerID, v.southeast), "approve", v.memberTok)
		if !visible(t, v, v.followerID) {
			t.Error("the latest choice is the one applied")
		}
	})
}

// Probe P4: a follower with a request beside their follow was admitted and
// the admins' request line stayed in their bell.
func TestAYesTakesDownAFollowersRequest(t *testing.T) {
	v := newVolRig(t)
	mustExec(t, v.db, `UPDATE memberships SET requested_at = '2026-01-01T00:00:00Z', join_message = 'hi' WHERE user_id = ? AND node_id = ?`, v.followerID, v.nodeID)
	var memID string
	if err := v.db.QueryRow(`SELECT id FROM memberships WHERE user_id = ? AND node_id = ?`, v.followerID, v.nodeID).Scan(&memID); err != nil {
		t.Fatal(err)
	}
	mustExec(t, v.db, `INSERT INTO notifications (id, user_id, type, title, body, link, membership_id, created_at) VALUES ('nreq', ?, ?, 'asked to join', '', '/x', ?, '2026-01-01T00:00:00Z')`,
		v.adminID, string(notifications.MembershipRequest), memID)
	v.askOK(t, v.followerTok, v.ask(v.southeast))
	if code, _ := v.answer(t, v.areaRow(t, v.followerID, v.southeast), "approve", v.memberTok); code != http.StatusOK {
		t.Fatalf("approve: %d", code)
	}
	if role, status := v.membership(t, v.followerID); role != "member" || status != "active" {
		t.Errorf("after the yes: %s/%s", role, status)
	}
	if n := v.count(t, `SELECT COUNT(*) FROM notifications WHERE membership_id = ? AND type = ?`, memID, string(notifications.MembershipRequest)); n != 0 {
		t.Errorf("the request's bell line stayed: %d", n)
	}
}

// Probes P6 and P7: a follower banned kept their ask, so it came back when
// the ban was lifted, and a suspended account was listed and admitted.
func TestABanEndsAnAskAndAClosedAccountIsNotAdmitted(t *testing.T) {
	v := newVolRig(t)
	asks := func(uid string) int {
		t.Helper()
		return v.count(t, `SELECT COUNT(*) FROM help_volunteers WHERE user_id = ?`, uid)
	}
	v.askOK(t, v.followerTok, v.ask(v.southeast))
	w := v.do(t, "PATCH", "/api/v1/nodes/{slug}/members/{userId}", "/api/v1/nodes/room/members/"+v.followerID,
		map[string]any{"status": "banned"}, v.adminTok, handler.UpdateMember(v.db))
	if w.Code != http.StatusOK {
		t.Fatalf("ban the follower: %d %s", w.Code, w.Body.String())
	}
	if n := asks(v.followerID); n != 0 {
		t.Errorf("a banned follower's ask outlived the ban: %d", n)
	}

	// A member leaving, and a member demoted, by the handlers.
	v.askOK(t, v.otherTok, v.ask(v.westEnd))
	if w := v.do(t, "POST", "/api/v1/nodes/{slug}/leave", "/api/v1/nodes/room/leave", nil, v.otherTok, handler.LeaveNode(v.db)); w.Code != http.StatusOK {
		t.Fatalf("leave: %d", w.Code)
	}
	if n := asks(v.otherID); n != 0 {
		t.Errorf("leaving kept %d asks", n)
	}
	v.askOK(t, v.memberTok, v.ask(v.westEnd))
	if w := v.do(t, "PATCH", "/api/v1/nodes/{slug}/members/{userId}", "/api/v1/nodes/room/members/"+v.memberID,
		map[string]any{"role": "follower"}, v.adminTok, handler.UpdateMember(v.db)); w.Code != http.StatusOK {
		t.Fatalf("demote: %d %s", w.Code, w.Body.String())
	}
	if n := asks(v.memberID); n != 0 {
		t.Errorf("a demotion kept %d asks", n)
	}

	// Suspended and deleted accounts: left out of the list, and their rows
	// are the 404 the list's filter makes them.
	for _, col := range []string{"suspended_at", "deleted_at"} {
		u, tok := createTestUser(t, v.db, "nbclosed-"+strings.ReplaceAll(col, "_", ""), "member")
		v.askOK(t, tok, v.ask(v.southeast))
		mustExec(t, v.db, `UPDATE users SET `+col+` = '2026-01-01T00:00:00Z' WHERE id = ?`, u.ID)
		for _, it := range decodeJSON(t, v.vol(t, "GET", helpVolunteers, "", "", nil, v.adminTok))["items"].([]interface{}) {
			if it.(map[string]interface{})["user_id"] == u.ID {
				t.Errorf("%s: listed", col)
			}
		}
		if code, body := v.answer(t, v.areaRow(t, u.ID, v.southeast), "approve", v.adminTok); code != http.StatusNotFound {
			t.Errorf("%s: approve: %d %v", col, code, body)
		}
		if _, status := v.membership(t, u.ID); status != "" {
			t.Errorf("%s: admitted", col)
		}
	}

	// Somebody held out by a ban, whose ask the ban kept (an interim one),
	// is not listed, and their own page shows them no asks.
	held, heldTok := createTestUser(t, v.db, "nbheld", "member")
	createTestMembership(t, v.db, held.ID, v.nodeID, "member", "active")
	v.askOK(t, heldTok, v.ask(v.southeast))
	mustExec(t, v.db, `INSERT INTO proposals (id, node_id, author_id, title, target_user_id, removal, interim_ban, status) VALUES ('rp', ?, ?, 'Remove', ?, 'remove', 1, 'open')`,
		v.nodeID, v.adminID, held.ID)
	mustExec(t, v.db, `UPDATE memberships SET status = 'banned' WHERE user_id = ? AND node_id = ?`, held.ID, v.nodeID)
	if n := asks(held.ID); n != 1 {
		t.Fatalf("an interim ban keeps the ask: %d", n)
	}
	for _, it := range decodeJSON(t, v.vol(t, "GET", helpVolunteers, "", "", nil, v.adminTok))["items"].([]interface{}) {
		if it.(map[string]interface{})["user_id"] == held.ID {
			t.Error("a person held out by a ban is listed")
		}
	}
	doc := decodeJSON(t, v.vol(t, "GET", helpVolunteering, "", "", nil, heldTok))
	if mine := doc["mine"].([]interface{}); len(mine) != 0 || doc["viewer"].(map[string]interface{})["banned"] != true {
		t.Errorf("a banned viewer's own page: %v", doc)
	}
}

// Probe P5: a coordinator approved their own ask, and so admitted
// themselves to whatever it carried.
func TestNobodyAnswersTheirOwnAsk(t *testing.T) {
	v := newVolRig(t)
	v.askOK(t, v.memberTok, v.ask(v.southeast))
	row := v.areaRow(t, v.memberID, v.southeast)
	for _, answer := range []string{"approve", "decline"} {
		code, body := v.answer(t, row, answer, v.memberTok)
		if code != http.StatusConflict || !strings.Contains(body["error"].(string), "Someone else has to answer your own ask.") {
			t.Errorf("%s their own: %d %v", answer, code, body)
		}
	}
	if s := v.areaStatus(t, row); s != "pending" {
		t.Errorf("a refused answer moved the row: %s", s)
	}
	// An admin of the patch may.
	v.askOK(t, v.adminTok, v.ask(v.westEnd))
	if code, _ := v.answer(t, v.areaRow(t, v.adminID, v.westEnd), "approve", v.adminTok); code != http.StatusOK {
		t.Errorf("an admin answering their own: %d", code)
	}
}

// The admins are told which coordinator let a person in, and a no tells a
// member they still are one.
func TestTheRecordSaysWhoLetThemInAndThatTheyStay(t *testing.T) {
	v := newVolRig(t)
	handler.SetNotifier(notifications.NewNotifier(v.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	mustExec(t, v.db, `UPDATE memberships SET patch_name = 'Shovel Sam' WHERE user_id = ? AND node_id = ?`, v.memberID, v.nodeID)
	asker, tok := createTestUser(t, v.db, "nbasker", "member")
	v.askOK(t, tok, v.ask(v.southeast, v.westEnd))
	v.answer(t, v.areaRow(t, asker.ID, v.southeast), "approve", v.memberTok)
	if got := countNotifications(t, v.db, v.adminID, notifications.MembershipJoined, 1); got != 1 {
		t.Fatalf("the admin's joined line: %d", got)
	}
	var body string
	if err := v.db.QueryRow(`SELECT body FROM notifications WHERE user_id = ? AND type = ?`, v.adminID, notifications.MembershipJoined).Scan(&body); err != nil {
		t.Fatal(err)
	}
	if body != "nbasker joined as a volunteer, approved by Shovel Sam." {
		t.Errorf("joined: %q", body)
	}
	if audit := v.joinAudit(t, asker.ID); audit["by"] != v.memberID {
		t.Errorf("the audit line's by: %v", audit)
	}

	// Now a member: a no to the waiting area, and an end to the approved
	// one, each say they still are one.
	v.answer(t, v.areaRow(t, asker.ID, v.westEnd), "decline", v.otherTok)
	v.answer(t, v.areaRow(t, asker.ID, v.southeast), "decline", v.memberTok)
	countNotifications(t, v.db, asker.ID, notifications.HelpVolunteerAnswered, 3)
	rows, err := v.db.Query(`SELECT body FROM notifications WHERE user_id = ? AND type = ? ORDER BY created_at, id`, asker.ID, notifications.HelpVolunteerAnswered)
	if err != nil {
		t.Fatal(err)
	}
	var bodies []string
	for rows.Next() {
		var b string
		if err := rows.Scan(&b); err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, b)
	}
	_ = rows.Close()
	still := 0
	for _, b := range bodies {
		if strings.HasSuffix(b, " You're still a member of Room.") {
			still++
		}
	}
	if len(bodies) != 3 || still != 2 {
		t.Errorf("answers: %q", bodies)
	}

	// Somebody who is not a member is not told they are one.
	v.askOK(t, v.strangerTok, v.ask(v.westEnd))
	v.answer(t, v.areaRow(t, v.strangerID(t), v.westEnd), "decline", v.otherTok)
	countNotifications(t, v.db, v.strangerID(t), notifications.HelpVolunteerAnswered, 1)
	if err := v.db.QueryRow(`SELECT body FROM notifications WHERE user_id = ? AND type = ?`, v.strangerID(t), notifications.HelpVolunteerAnswered).Scan(&body); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "member") {
		t.Errorf("a non-member's no: %q", body)
	}
}

// An ask is taken only on an active patch, and an area asked for again goes
// to the back of the queue.
func TestAnAskIsTakenOnAnActivePatchAndJoinsTheBackOfTheQueue(t *testing.T) {
	v := newVolRig(t)
	mustExec(t, v.db, `UPDATE nodes SET status = 'unclaimed' WHERE id = ?`, v.nodeID)
	if w := v.vol(t, "PUT", helpVolunteer, v.kindID, "", v.ask(v.southeast), v.strangerTok); w.Code != http.StatusNotFound {
		t.Errorf("an unclaimed patch: %d", w.Code)
	}
	mustExec(t, v.db, `UPDATE nodes SET status = 'active' WHERE id = ?`, v.nodeID)

	var rows, toks []string
	for i, name := range []string{"nbq1", "nbq2", "nbq3"} {
		u, tok := createTestUser(t, v.db, name, "member")
		v.askOK(t, tok, v.ask(v.southeast))
		row := v.areaRow(t, u.ID, v.southeast)
		mustExec(t, v.db, `UPDATE help_volunteer_areas SET asked_at = ? WHERE id = ?`, fmt.Sprintf("2026-12-0%dT00:00:00Z", i+1), row)
		rows, toks = append(rows, row), append(toks, tok)
	}
	order := func() []string {
		t.Helper()
		var ids []string
		page := decodeJSON(t, v.vol(t, "GET", helpVolunteers, "", "?limit=2", nil, v.memberTok))
		for {
			for _, it := range page["items"].([]interface{}) {
				ids = append(ids, it.(map[string]interface{})["id"].(string))
			}
			next, _ := page["next_cursor"].(string)
			if next == "" {
				return ids
			}
			page = decodeJSON(t, v.vol(t, "GET", helpVolunteers, "", "?limit=2&after="+next, nil, v.memberTok))
		}
	}
	if got := strings.Join(order(), ","); got != strings.Join(rows, ",") {
		t.Errorf("oldest ask first, across pages: %s", got)
	}
	// The first is declined, and asked for again a month later.
	v.answer(t, rows[0], "decline", v.memberTok)
	mustExec(t, v.db, `UPDATE help_volunteer_declines SET declined_at = '2026-01-01T00:00:00Z' WHERE (kind_id, user_id, area_key) IN (SELECT v.kind_id, v.user_id, COALESCE(va.area_id, '') FROM help_volunteer_areas va JOIN help_volunteers v ON v.id = va.volunteer_id WHERE va.id = ?)`, rows[0])
	v.askOK(t, toks[0], v.ask(v.southeast))
	if got := strings.Join(order(), ","); got != strings.Join([]string{rows[1], rows[2], rows[0]}, ",") {
		t.Errorf("an area asked for again goes to the back: %s", got)
	}
}

// The list counts people as well as area rows, under the same filters: one
// person asking for two areas is two rows and one person, and a coordinator
// of one area counts only what they cover.
func TestTheVolunteersListCountsPeopleAsWellAsRows(t *testing.T) {
	v := newVolRig(t)
	v.askOK(t, v.strangerTok, v.ask(v.southeast, v.westEnd))
	v.askOK(t, v.followerTok, v.ask(v.southeast))
	counts := func(token, query string) map[string]interface{} {
		t.Helper()
		w := v.vol(t, "GET", helpVolunteers, "", query, nil, token)
		if w.Code != http.StatusOK {
			t.Fatalf("list: %d %s", w.Code, w.Body.String())
		}
		return decodeJSON(t, w)["counts"].(map[string]interface{})
	}
	want := func(got map[string]interface{}, who string, pending, pendingPeople, active, activePeople float64) {
		t.Helper()
		if got["pending"] != pending || got["pending_people"] != pendingPeople ||
			got["active"] != active || got["active_people"] != activePeople {
			t.Errorf("%s: counts %v, want pending %v of %v people, active %v of %v people",
				who, got, pending, pendingPeople, active, activePeople)
		}
	}
	// The admin covers every area: three rows from two people.
	want(counts(v.adminTok, ""), "admin", 3, 2, 0, 0)
	// The Southeast coordinator covers two of those rows, from two people;
	// the West End coordinator one row from one.
	want(counts(v.memberTok, ""), "Southeast coordinator", 2, 2, 0, 0)
	want(counts(v.otherTok, ""), "West End coordinator", 1, 1, 0, 0)

	// Approving one of the stranger's two areas: they are one person in
	// each count.
	var strangerID string
	if err := v.db.QueryRow(`SELECT v.user_id FROM help_volunteers v JOIN help_volunteer_areas va ON va.volunteer_id = v.id
		WHERE v.kind_id = ? AND va.area_id = ?`, v.kindID, v.westEnd).Scan(&strangerID); err != nil {
		t.Fatal(err)
	}
	if code, body := v.answer(t, v.areaRow(t, strangerID, v.westEnd), "approve", v.adminTok); code != http.StatusOK {
		t.Fatalf("approve: %d %v", code, body)
	}
	want(counts(v.adminTok, ""), "admin after one approval", 2, 2, 1, 1)
	want(counts(v.adminTok, "?status=active"), "admin, approved list", 2, 2, 1, 1)
}
