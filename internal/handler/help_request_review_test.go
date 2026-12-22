package handler_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// What an adversarial review of help requests found, each as the scenario
// that proved it. The two rules they serve: a request always has somebody
// responsible and always ends, so its address is erased; and a person's
// name, contact and address are held by a volunteer only while needed
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// decisions 9, 13 and 17).

func helpDaysAgo(days int) string {
	return time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour).Format(time.RFC3339)
}

func (q *reqRig) column(t *testing.T, query string, args ...interface{}) string {
	t.Helper()
	var s *string
	if err := q.db.QueryRow(query, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	if s == nil {
		return "<nil>"
	}
	return *s
}

// A request for somebody the patch can no longer serve is read by nobody,
// the volunteer who accepted it included, and the sweep withdraws it, takes
// its volunteers off, tells the one who had accepted, and erases it thirty
// days later.
func TestARequestThePatchCannotServeIsWithdrawn(t *testing.T) {
	endings := map[string]func(t *testing.T, q *reqRig){
		"the person it is for is banned": func(t *testing.T, q *reqRig) {
			mustExec(t, q.db, `UPDATE memberships SET status = 'banned' WHERE user_id = ? AND node_id = ?`, q.askerID, q.nodeID)
		},
		"the person it is for is suspended": func(t *testing.T, q *reqRig) {
			mustExec(t, q.db, `UPDATE users SET suspended_at = '2026-01-01T00:00:00Z' WHERE id = ?`, q.askerID)
		},
		"the patch is archived": func(t *testing.T, q *reqRig) {
			mustExec(t, q.db, `UPDATE nodes SET status = 'archived' WHERE id = ?`, q.nodeID)
		},
	}
	for name, end := range endings {
		t.Run(name, func(t *testing.T) {
			q := newReqRig(t)
			withNotifier(t, q.db)
			id := q.seed(t) // vol1 assigned, vol2 accepted
			end(t, q)
			for who, tok := range map[string]string{"accepted": q.vol2Tok, "assigned": q.vol1Tok, "coordinator": q.memberTok, "admin": q.adminTok} {
				if w := q.call(t, "GET", reqOne, id, "", nil, tok); w.Code != http.StatusNotFound {
					t.Errorf("%s reads it meanwhile: %d %s", who, w.Code, w.Body.String())
				}
			}
			handler.SweepHelpRequests(q.db)
			if s := q.state(t, id); s != "withdrawn" {
				t.Fatalf("after the sweep: %s", s)
			}
			if q.column(t, `SELECT closed_at FROM help_requests WHERE id = ?`, id) == "<nil>" {
				t.Error("withdrawn and not closed")
			}
			if n := q.count(t, `SELECT COUNT(*) FROM help_request_helpers WHERE request_id = ?`, id); n != 0 {
				t.Errorf("%d still on it", n)
			}
			if n := countNotifications(t, q.db, q.vol2ID, notifications.HelpRequestUnassigned, 1); n != 1 {
				t.Errorf("the volunteer who accepted is told: %d", n)
			}
			if n := countNotifications(t, q.db, q.vol1ID, notifications.HelpRequestUnassigned, 0); n != 0 {
				t.Errorf("a volunteer who never accepted is told: %d", n)
			}
			noPersonalDetail(t, q, "Orange", "clinic", "nbasks")
			mustExec(t, q.db, `UPDATE help_requests SET closed_at = ? WHERE id = ?`, helpDaysAgo(31), id)
			handler.SweepHelpRequests(q.db)
			if a := q.column(t, `SELECT address FROM help_requests WHERE id = ?`, id); a != "" {
				t.Errorf("thirty days on, the address is %q", a)
			}
		})
	}
}

// A ban written by an admin withdraws the person's requests in the ban's
// own transaction; account deletion does in the deletion's, and the
// volunteer who had accepted is told either way.
func TestABanOrADeletionEndsTheRequestsAtOnce(t *testing.T) {
	t.Run("a direct ban", func(t *testing.T) {
		q := newReqRig(t)
		withNotifier(t, q.db)
		mustExec(t, q.db, `UPDATE nodes SET governance_config = json_set(governance_config, '$.decision_method', 'admin') WHERE id = ?`, q.nodeID)
		id := q.seed(t)
		w := q.do(t, "PATCH", "/api/v1/nodes/{slug}/members/{userId}", "/api/v1/nodes/room/members/"+q.askerID,
			map[string]interface{}{"status": "banned"}, q.adminTok, handler.UpdateMember(q.db))
		if w.Code != http.StatusOK {
			t.Fatalf("ban: %d %s", w.Code, w.Body.String())
		}
		if s := q.state(t, id); s != "withdrawn" {
			t.Errorf("the request after a ban, before any sweep: %s", s)
		}
		if n := countNotifications(t, q.db, q.vol2ID, notifications.HelpRequestUnassigned, 1); n != 1 {
			t.Errorf("the volunteer who accepted is told: %d", n)
		}
	})
	t.Run("account deletion", func(t *testing.T) {
		q := newReqRig(t)
		withNotifier(t, q.db)
		id := q.seed(t)
		if w := deleteMe(t, q.db, q.askerTok, "nbasks"); w.Code != http.StatusOK {
			t.Fatalf("delete: %d %s", w.Code, w.Body.String())
		}
		if s := q.state(t, id); s != "withdrawn" {
			t.Errorf("after deletion: %s", s)
		}
		if n := countNotifications(t, q.db, q.vol2ID, notifications.HelpRequestUnassigned, 1); n != 1 {
			t.Errorf("the volunteer who accepted is told: %d", n)
		}
	})
}

// A ban held while the members vote hides the request and ends nothing: the
// vote that fails puts the person back, request and all. When it carries,
// the ban that follows withdraws it.
func TestAnInterimBanHidesARequestAndAVoteThatCarriesEndsIt(t *testing.T) {
	rig := newTemplateRig(t, "casual", "hrq-interim")
	mustExec(t, rig.db, `INSERT INTO help_kinds (id, node_id, name, created_at, updated_at) VALUES ('k', ?, 'Rides', 'x', 'x')`, rig.nodeID)
	mustExec(t, rig.db, `INSERT INTO help_recipients (id, node_id, user_id, created_at, updated_at) VALUES ('r', ?, ?, 'x', 'x')`, rig.nodeID, rig.memberID)
	mustExec(t, rig.db, `INSERT INTO help_requests (id, node_id, kind_id, recipient_id, address, state, created_at, updated_at) VALUES ('q', ?, 'k', 'r', '1 King St', 'open', 'x', 'x')`, rig.nodeID)
	code, pid := proposeRemoval(t, rig, rig.adminTok, rig.memberID, map[string]any{"interim_ban": true, "removal": "ban"})
	if code != http.StatusCreated {
		t.Fatalf("interim ban: %d %s", code, pid)
	}
	handler.SweepHelpRequests(rig.db)
	state := func() string {
		var s string
		if err := rig.db.QueryRow(`SELECT state FROM help_requests WHERE id = 'q'`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if s := state(); s != "open" {
		t.Errorf("held out while the members vote, the request ended: %s", s)
	}
	voteOn(t, rig.db, pid, rig.adminTok, "approve")
	voteOn(t, rig.db, pid, rig.member2Tok, "approve")
	settle(t, rig.db, pid)
	if s := state(); s != "withdrawn" {
		t.Errorf("removed by the vote, the request is %s", s)
	}
}

// A request marked given always closes: the person it was for may say it was
// not done, which opens it again with its volunteers on it, and nobody
// saying anything for fourteen days confirms it with nobody recorded.
func TestARequestMarkedDoneAlwaysCloses(t *testing.T) {
	q := newReqRig(t)
	withNotifier(t, q.db)
	id := q.seed(t)
	q.ok(t, "POST", reqGiven, id, nil, q.vol2Tok, http.StatusOK)

	if can := q.ok(t, "GET", reqOne, id, nil, q.askerTok, http.StatusOK)["can"].(map[string]interface{}); can["not_done"] != true || can["confirm"] != true {
		t.Errorf("the person it was for may say either: %v", can)
	}
	if can := q.ok(t, "GET", reqOne, id, nil, q.memberTok, http.StatusOK)["can"].(map[string]interface{}); can["not_done"] != false {
		t.Errorf("a coordinator does not say it for a member: %v", can)
	}
	if w := q.call(t, "POST", reqNotDone, id, "", nil, q.memberTok); w.Code != http.StatusForbidden {
		t.Errorf("a coordinator saying not done for a member: %d", w.Code)
	}
	back := q.ok(t, "POST", reqNotDone, id, nil, q.askerTok, http.StatusOK)
	if back["state"] != "open" || back["closed_at"] != nil {
		t.Errorf("not done: %v", back)
	}
	if n := q.count(t, `SELECT COUNT(*) FROM help_request_helpers WHERE request_id = ? AND given_at IS NOT NULL`, id); n != 0 {
		t.Errorf("%d still marked given", n)
	}
	if n := countNotifications(t, q.db, q.vol2ID, notifications.HelpRequestNotDone, 1); n != 1 {
		t.Errorf("the volunteer who gave it is told: %d", n)
	}
	if n := countNotifications(t, q.db, q.memberID, notifications.HelpRequestNotDone, 1); n != 1 {
		t.Errorf("the coordinator is told: %d", n)
	}
	if got := q.ok(t, "GET", reqOne, id, nil, q.vol2Tok, http.StatusOK); got["view"] != "helping" || got["address"] != "12 Orange St" {
		t.Errorf("needed again, the volunteer reads where again: %v", got)
	}
	if w := q.call(t, "POST", reqNotDone, id, "", nil, q.askerTok); w.Code != http.StatusConflict {
		t.Errorf("not done on an open request: %d", w.Code)
	}

	// Marked given again, and nobody says anything.
	q.ok(t, "POST", reqGiven, id, nil, q.vol2Tok, http.StatusOK)
	recent := q.seed(t)
	q.ok(t, "POST", reqGiven, recent, nil, q.vol2Tok, http.StatusOK)
	mustExec(t, q.db, `UPDATE help_request_helpers SET given_at = ? WHERE request_id = ?`, helpDaysAgo(15), id)
	mustExec(t, q.db, `UPDATE help_request_helpers SET given_at = ? WHERE request_id = ?`, helpDaysAgo(13), recent)
	handler.SweepHelpRequests(q.db)
	if s := q.state(t, id); s != "confirmed" {
		t.Fatalf("fifteen days given: %s", s)
	}
	if by := q.column(t, `SELECT confirmed_by FROM help_requests WHERE id = ?`, id); by != "<nil>" {
		t.Errorf("confirmed by the sweep, recorded as %q", by)
	}
	if s := q.state(t, recent); s != "given" {
		t.Errorf("thirteen days given: %s", s)
	}
	mustExec(t, q.db, `UPDATE help_requests SET closed_at = ? WHERE id = ?`, helpDaysAgo(31), id)
	handler.SweepHelpRequests(q.db)
	if a := q.column(t, `SELECT address FROM help_requests WHERE id = ?`, id); a != "" {
		t.Errorf("a request that was given is erased in time too: %q", a)
	}
}

// Whoever is rung can act on it, and somebody always is.
func TestWhoeverIsRungCanActAndSomebodyIs(t *testing.T) {
	t.Run("the area's only coordinator asks for themselves", func(t *testing.T) {
		q := newReqRig(t)
		withNotifier(t, q.db)
		q.ask(t, q.memberTok, nil)
		if n := countNotifications(t, q.db, q.adminID, notifications.HelpRequestReceived, 1); n != 1 {
			t.Errorf("the admins, who can act, are rung: %d", n)
		}
		if n := countNotifications(t, q.db, q.memberID, notifications.HelpRequestReceived, 0); n != 0 {
			t.Errorf("the person who asked is rung as a coordinator: %d", n)
		}
	})
	t.Run("the area's coordinator quieted the patch", func(t *testing.T) {
		q := newReqRig(t)
		withNotifier(t, q.db)
		mustExec(t, q.db, `INSERT INTO patch_notification_levels (id, user_id, node_id, level) VALUES ('l', ?, ?, 'nothing')`, q.memberID, q.nodeID)
		id := q.ask(t, q.askerTok, nil)
		if n := countNotifications(t, q.db, q.adminID, notifications.HelpRequestReceived, 1); n != 1 {
			t.Errorf("the admins are rung: %d", n)
		}
		q.ok(t, "POST", reqReview, id, helpBody{"action": "open"}, q.memberTok, http.StatusOK)
		q.ok(t, "PUT", reqHelpers, id, helpBody{"user_ids": []string{q.vol1ID}}, q.memberTok, http.StatusOK)
		q.ok(t, "POST", reqDecline, id, nil, q.vol1Tok, http.StatusOK)
		if n := countNotifications(t, q.db, q.adminID, notifications.HelpRequestHelperDeclined, 1); n != 1 {
			t.Errorf("the admins hear a volunteer declined: %d", n)
		}
	})
	t.Run("a coordinator who can be rung is enough", func(t *testing.T) {
		q := newReqRig(t)
		withNotifier(t, q.db)
		q.ask(t, q.askerTok, nil)
		if n := countNotifications(t, q.db, q.memberID, notifications.HelpRequestReceived, 1); n != 1 {
			t.Errorf("the coordinator: %d", n)
		}
		if n := countNotifications(t, q.db, q.adminID, notifications.HelpRequestReceived, 0); n != 0 {
			t.Errorf("the admins as well: %d", n)
		}
	})
	t.Run("the area's only coordinator asks to volunteer", func(t *testing.T) {
		q := newReqRig(t)
		withNotifier(t, q.db)
		q.volRig.askOK(t, q.memberTok, q.volRig.ask(q.southeast))
		if n := countNotifications(t, q.db, q.adminID, notifications.HelpVolunteerAsked, 1); n != 1 {
			t.Errorf("the admins, who can answer it, are rung: %d", n)
		}
	})
}

// A volunteer holds the address only while they need it: not once they said
// they gave it, not once the request closed, not once their approval ended,
// and leaving and coming back restores nothing.
func TestAVolunteerHoldsTheAddressOnlyWhileNeeded(t *testing.T) {
	q := newReqRig(t)
	id := q.seed(t)
	q.ok(t, "POST", reqAccept, id, nil, q.vol1Tok, http.StatusOK)
	given := q.ok(t, "POST", reqGiven, id, nil, q.vol2Tok, http.StatusOK)
	reduced := func(where string, got map[string]interface{}) {
		t.Helper()
		if got["view"] != "helped" {
			t.Errorf("%s: view %v", where, got["view"])
		}
		assertNoWhoOrWhere(t, where, got)
		if _, ok := got["helpers"]; ok {
			t.Errorf("%s: helpers sent", where)
		}
		if _, ok := got["my_help"]; !ok {
			t.Errorf("%s: my_help not sent", where)
		}
	}
	reduced("answer to given", given)
	reduced("GET after given", q.ok(t, "GET", reqOne, id, nil, q.vol2Tok, http.StatusOK))
	for _, it := range q.ok(t, "GET", reqMine, "", nil, q.vol2Tok, http.StatusOK)["helping"].([]interface{}) {
		reduced("mine after given", it.(map[string]interface{}))
	}
	// vol1 accepted and had not given; once it is confirmed it has closed.
	if got := q.ok(t, "GET", reqOne, id, nil, q.vol1Tok, http.StatusOK); got["view"] != "helping" {
		t.Errorf("still needed before it closes: %v", got["view"])
	}
	q.ok(t, "POST", reqConfirm, id, nil, q.askerTok, http.StatusOK)
	reduced("closed, accepted but not given", q.ok(t, "GET", reqOne, id, nil, q.vol1Tok, http.StatusOK))

	// Leaving and coming back restores nothing.
	for _, tok := range []string{q.vol1Tok, q.vol2Tok} {
		if w := q.do(t, "POST", "/api/v1/nodes/{slug}/leave", "/api/v1/nodes/room/leave", nil, tok, handler.LeaveNode(q.db)); w.Code != http.StatusOK {
			t.Fatalf("leave: %d %s", w.Code, w.Body.String())
		}
		if w := q.do(t, "POST", "/api/v1/nodes/{slug}/join", "/api/v1/nodes/room/join", map[string]interface{}{}, tok, handler.JoinNode(q.db)); w.Code != http.StatusOK && w.Code != http.StatusCreated {
			t.Fatalf("rejoin: %d %s", w.Code, w.Body.String())
		}
	}
	reduced("given, left and rejoined", q.ok(t, "GET", reqOne, id, nil, q.vol2Tok, http.StatusOK))
	if w := q.call(t, "GET", reqOne, id, "", nil, q.vol1Tok); w.Code != http.StatusNotFound {
		t.Errorf("not given, left and rejoined: %d %s", w.Code, w.Body.String())
	}
}

// A volunteer whose approval for the area is declined, or who steps back
// from the kind or takes the area off their ask, is taken off the requests
// they have not given; a pause keeps their place.
func TestAVolunteerWhoseApprovalEndsComesOffTheRequest(t *testing.T) {
	on := func(q *reqRig, id, uid string) int {
		return q.count(t, `SELECT COUNT(*) FROM help_request_helpers WHERE request_id = ? AND user_id = ?`, id, uid)
	}
	t.Run("declined", func(t *testing.T) {
		q := newReqRig(t)
		withNotifier(t, q.db)
		id := q.seed(t)
		if code, body := q.answer(t, q.areaRow(t, q.vol2ID, q.southeast), "decline", q.memberTok); code != http.StatusOK {
			t.Fatalf("decline: %d %v", code, body)
		}
		if on(q, id, q.vol2ID) != 0 {
			t.Error("still on the request")
		}
		if w := q.call(t, "GET", reqOne, id, "", nil, q.vol2Tok); w.Code != http.StatusNotFound {
			t.Errorf("reads it after: %d", w.Code)
		}
	})
	t.Run("stepped back", func(t *testing.T) {
		q := newReqRig(t)
		withNotifier(t, q.db)
		id := q.seed(t)
		if w := q.vol(t, "DELETE", helpVolunteer, q.kindID, "", nil, q.vol2Tok); w.Code != http.StatusOK {
			t.Fatalf("step back: %d %s", w.Code, w.Body.String())
		}
		if on(q, id, q.vol2ID) != 0 {
			t.Error("still on the request")
		}
		if n := countNotifications(t, q.db, q.memberID, notifications.HelpRequestHelperDeclined, 1); n != 1 {
			t.Errorf("the coordinator hears they can no longer help: %d", n)
		}
	})
	t.Run("a pause keeps the place", func(t *testing.T) {
		q := newReqRig(t)
		id := q.seed(t)
		if w := q.vol(t, "POST", helpVolPause, q.kindID, "", helpBody{"paused": true}, q.vol2Tok); w.Code != http.StatusOK {
			t.Fatalf("pause: %d %s", w.Code, w.Body.String())
		}
		if on(q, id, q.vol2ID) != 1 {
			t.Error("a pause took them off")
		}
	})
}

// Putting somebody on a request and taking them off again rings them at
// most once each a day, and a volunteer who quieted the patch is rung by
// neither and shown to the coordinator as quiet.
func TestPuttingOnAndTakingOffRingsAtMostOnceADay(t *testing.T) {
	q := newReqRig(t)
	withNotifier(t, q.db)
	id := q.ask(t, q.memberTok, helpBody{"for": helpBody{"name": "Mrs A", "contact": "555"}})
	for i := 0; i < 25; i++ {
		q.ok(t, "PUT", reqHelpers, id, helpBody{"user_ids": []string{q.vol1ID}}, q.memberTok, http.StatusOK)
		q.ok(t, "PUT", reqHelpers, id, helpBody{"user_ids": []string{}}, q.memberTok, http.StatusOK)
	}
	time.Sleep(500 * time.Millisecond)
	if n := countNotifications(t, q.db, q.vol1ID, notifications.HelpRequestAssigned, 1); n != 1 {
		t.Errorf("put on 25 times in a day, rung %d times", n)
	}
	if n := countNotifications(t, q.db, q.vol1ID, notifications.HelpRequestUnassigned, 1); n != 1 {
		t.Errorf("taken off 25 times in a day, rung %d times", n)
	}
	var body string
	if err := q.db.QueryRow(`SELECT body FROM notifications WHERE user_id = ? AND type = ?`, q.vol1ID, notifications.HelpRequestAssigned).Scan(&body); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "where") {
		t.Errorf("the ask assumes a visit: %q", body)
	}

	// Quiet: not rung, and the coordinator can see why.
	mustExec(t, q.db, `INSERT INTO patch_notification_levels (id, user_id, node_id, level) VALUES ('l', ?, ?, 'nothing')`, q.vol2ID, q.nodeID)
	quiet := q.ask(t, q.memberTok, helpBody{"for": helpBody{"name": "Mr B", "contact": "556"}})
	co := q.ok(t, "GET", reqOne, quiet, nil, q.memberTok, http.StatusOK)
	quietOf := func(list interface{}, uid string) interface{} {
		for _, it := range list.([]interface{}) {
			if p := it.(map[string]interface{}); p["user_id"] == uid {
				return p["quieted"]
			}
		}
		return "absent"
	}
	if got := quietOf(co["candidates"], q.vol2ID); got != true {
		t.Errorf("a quiet candidate: %v", got)
	}
	if got := quietOf(co["candidates"], q.vol1ID); got != nil {
		t.Errorf("a candidate who is not quiet: %v", got)
	}
	after := q.ok(t, "PUT", reqHelpers, quiet, helpBody{"user_ids": []string{q.vol2ID}}, q.memberTok, http.StatusOK)
	if got := quietOf(after["helpers"], q.vol2ID); got != true {
		t.Errorf("a quiet helper: %v", got)
	}
	if n := countNotifications(t, q.db, q.vol2ID, notifications.HelpRequestAssigned, 0); n != 0 {
		t.Errorf("a volunteer who quieted the patch is rung: %d", n)
	}
	mustExec(t, q.db, `DELETE FROM patch_notification_levels WHERE user_id = ?`, q.vol2ID)
	q.ok(t, "PUT", reqHelpers, quiet, helpBody{"user_ids": []string{}}, q.memberTok, http.StatusOK)
	if n := countNotifications(t, q.db, q.vol2ID, notifications.HelpRequestUnassigned, 0); n != 0 {
		t.Errorf("told they were taken off something they never heard of: %d", n)
	}
}

// A block keeps two people apart here, either way round, and the
// coordinator learns nothing of it.
func TestABlockKeepsAVolunteerOffTheirRequest(t *testing.T) {
	for name, block := range map[string][2]func(q *reqRig) string{
		"the person asking blocked the volunteer": {func(q *reqRig) string { return q.askerID }, func(q *reqRig) string { return q.vol1ID }},
		"the volunteer blocked the person asking": {func(q *reqRig) string { return q.vol1ID }, func(q *reqRig) string { return q.askerID }},
	} {
		t.Run(name, func(t *testing.T) {
			q := newReqRig(t)
			mustExec(t, q.db, `INSERT INTO blocked_people (blocker_id, blocked_id) VALUES (?, ?)`, block[0](q), block[1](q))
			id := q.ask(t, q.askerTok, nil)
			q.ok(t, "POST", reqReview, id, helpBody{"action": "open"}, q.memberTok, http.StatusOK)
			co := q.ok(t, "GET", reqOne, id, nil, q.memberTok, http.StatusOK)
			raw, _ := json.Marshal(co["candidates"])
			if strings.Contains(string(raw), q.vol1ID) || !strings.Contains(string(raw), q.vol2ID) {
				t.Errorf("candidates: %s", raw)
			}
			blocked := q.call(t, "PUT", reqHelpers, id, "", helpBody{"user_ids": []string{q.vol1ID}}, q.memberTok)
			ineligible := q.call(t, "PUT", reqHelpers, id, "", helpBody{"user_ids": []string{q.vol3ID}}, q.memberTok)
			if blocked.Code != http.StatusBadRequest || blocked.Body.String() != ineligible.Body.String() {
				t.Errorf("naming a blocked volunteer: %d %s; an ineligible one: %s", blocked.Code, blocked.Body.String(), ineligible.Body.String())
			}
		})
	}
	// A block made after the volunteer was put on it stops them accepting.
	q := newReqRig(t)
	id := q.ask(t, q.askerTok, nil)
	q.ok(t, "POST", reqReview, id, helpBody{"action": "open"}, q.memberTok, http.StatusOK)
	q.ok(t, "PUT", reqHelpers, id, helpBody{"user_ids": []string{q.vol1ID}}, q.memberTok, http.StatusOK)
	mustExec(t, q.db, `INSERT INTO blocked_people (blocker_id, blocked_id) VALUES (?, ?)`, q.askerID, q.vol1ID)
	if w := q.call(t, "POST", reqAccept, id, "", nil, q.vol1Tok); w.Code != http.StatusConflict || strings.Contains(w.Body.String(), "12 Orange") {
		t.Errorf("accepting after a block: %d %s", w.Code, w.Body.String())
	}
}
