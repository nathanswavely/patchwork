package handler_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// The rest of what the adversarial review of help requests found
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md).

// A coordinator confirms only for somebody with no account, and never help
// they were part of: one coordinator cannot take a request down, help on it
// and close it on their own word, nor confirm a member's request over their
// head.
func TestACoordinatorConfirmsOnlyForSomebodyWithNoAccount(t *testing.T) {
	q := newReqRig(t)
	q.approve(t, q.memberID, q.southeast)
	id := q.ask(t, q.memberTok, helpBody{"for": helpBody{"name": "Mrs A", "contact": "555"}})
	q.ok(t, "PUT", reqHelpers, id, helpBody{"user_ids": []string{q.memberID}}, q.memberTok, http.StatusOK)
	q.ok(t, "POST", reqAccept, id, nil, q.memberTok, http.StatusOK)
	got := q.ok(t, "POST", reqGiven, id, nil, q.memberTok, http.StatusOK)
	if got["can"].(map[string]interface{})["confirm"] != false {
		t.Errorf("the coordinator who helped is offered confirm: %v", got["can"])
	}
	if w := q.call(t, "POST", reqConfirm, id, "", nil, q.memberTok); w.Code != http.StatusForbidden {
		t.Errorf("confirming their own help: %d", w.Code)
	}
	if w := q.call(t, "POST", reqNotDone, id, "", nil, q.memberTok); w.Code != http.StatusForbidden {
		t.Errorf("saying their own help was not done: %d", w.Code)
	}
	q.ok(t, "POST", reqConfirm, id, nil, q.adminTok, http.StatusOK)

	member := q.seed(t)
	q.ok(t, "POST", reqGiven, member, nil, q.vol2Tok, http.StatusOK)
	for who, tok := range map[string]string{"coordinator": q.memberTok, "admin": q.adminTok, "the volunteer": q.vol2Tok} {
		if w := q.call(t, "POST", reqConfirm, member, "", nil, tok); w.Code != http.StatusForbidden {
			t.Errorf("%s confirming a member's request: %d", who, w.Code)
		}
	}
	q.ok(t, "POST", reqConfirm, member, nil, q.askerTok, http.StatusOK)
}

// A member who asks can say how to reach them; the coordinators and the
// volunteer who accepts read it, and it is erased with the rest.
func TestAMemberWhoAsksCanSayHowToReachThem(t *testing.T) {
	q := newReqRig(t)
	if w := q.call(t, "POST", reqCreate, "", "", helpBody{"kind_id": q.kindID, "contact": strings.Repeat("c", 201)}, q.askerTok); w.Code != http.StatusBadRequest {
		t.Errorf("a contact too long: %d", w.Code)
	}
	id := q.ask(t, q.askerTok, helpBody{"contact": "  555-0100 "})
	q.ok(t, "POST", reqReview, id, helpBody{"action": "open"}, q.memberTok, http.StatusOK)
	q.ok(t, "PUT", reqHelpers, id, helpBody{"user_ids": []string{q.vol1ID}}, q.memberTok, http.StatusOK)
	if got := q.ok(t, "GET", reqOne, id, nil, q.vol1Tok, http.StatusOK); got["recipient"] != nil {
		t.Errorf("offered, the volunteer reads who: %v", got)
	}
	helping := q.ok(t, "POST", reqAccept, id, nil, q.vol1Tok, http.StatusOK)
	if rec := helping["recipient"].(map[string]interface{}); rec["contact"] != "555-0100" || rec["is_member"] != true {
		t.Errorf("accepted, the volunteer reads how to reach them: %v", rec)
	}
	if rec := q.ok(t, "GET", reqOne, id, nil, q.memberTok, http.StatusOK)["recipient"].(map[string]interface{}); rec["contact"] != "555-0100" {
		t.Errorf("the coordinator: %v", rec)
	}
	q.ok(t, "POST", reqWithdraw, id, nil, q.askerTok, http.StatusOK)
	mustExec(t, q.db, `UPDATE help_requests SET closed_at = ? WHERE id = ?`, helpDaysAgo(31), id)
	handler.SweepHelpRequests(q.db)
	if c := q.column(t, `SELECT contact FROM help_recipients WHERE user_id = ?`, q.askerID); c != "" {
		t.Errorf("erased with the rest: %q", c)
	}
}

// Several dated asks are one act: a request a date in one group, one notice,
// one use of the allowance, and one recipient for somebody with no account.
func TestSeveralDatedAsksAreOneAct(t *testing.T) {
	q := newReqRig(t)
	withNotifier(t, q.db)
	body := helpBody{"kind_id": q.kindID, "area_id": q.southeast, "description": "Meals after the surgery",
		"dates": []string{"2026-12-20", "2026-12-21", "2026-12-22T17:00:00Z"}}
	w := q.call(t, "POST", reqCreate, "", "", body, q.askerTok)
	if w.Code != http.StatusCreated {
		t.Fatalf("dates: %d %s", w.Code, w.Body.String())
	}
	got := decodeJSON(t, w)
	group, _ := got["group_id"].(string)
	reqs := got["requests"].([]interface{})
	if group == "" || len(reqs) != 3 {
		t.Fatalf("a group of three: %v", got)
	}
	for i, want := range []string{"2026-12-20", "2026-12-21", "2026-12-22T17:00:00Z"} {
		r := reqs[i].(map[string]interface{})
		if r["group_id"] != group || r["wanted_at"] != want || r["view"] != "own" {
			t.Errorf("request %d: %v", i, r)
		}
	}
	if n := q.count(t, `SELECT COUNT(*) FROM help_requests WHERE group_id = ?`, group); n != 3 {
		t.Errorf("%d in the group", n)
	}
	if n := countNotifications(t, q.db, q.memberID, notifications.HelpRequestReceived, 1); n != 1 {
		t.Errorf("the coordinator is rung once: %d", n)
	}
	// One of three in the hour: two more go, the fourth does not.
	q.ask(t, q.askerTok, nil)
	q.ask(t, q.askerTok, nil)
	if w := q.call(t, "POST", reqCreate, "", "", helpBody{"kind_id": q.kindID}, q.askerTok); w.Code != http.StatusTooManyRequests {
		t.Errorf("the fourth ask in the hour: %d", w.Code)
	}

	entered := q.call(t, "POST", reqCreate, "", "", helpBody{"kind_id": q.kindID, "area_id": q.southeast,
		"for": helpBody{"name": "Mrs Dates", "contact": "555"}, "dates": []string{"2026-12-20", "2026-12-27"}}, q.memberTok)
	if entered.Code != http.StatusCreated {
		t.Fatalf("entered dates: %d %s", entered.Code, entered.Body.String())
	}
	if n := q.count(t, `SELECT COUNT(*) FROM help_recipients WHERE name = 'Mrs Dates'`); n != 1 {
		t.Errorf("one person, %d recipient rows", n)
	}

	for name, extra := range map[string]helpBody{
		"no dates":        {"dates": []string{}},
		"too many":        {"dates": make([]string, 32)},
		"a date twice":    {"dates": []string{"2026-12-20", "2026-12-20"}},
		"not a date":      {"dates": []string{"soon"}},
		"with wanted_at":  {"dates": []string{"2026-12-20"}, "wanted_at": "2026-12-20"},
		"with a group id": {"dates": []string{"2026-12-20"}, "group_id": "mine"},
	} {
		b := helpBody{"kind_id": q.kindID, "for": helpBody{"name": "A", "contact": "B"}}
		for k, v := range extra {
			b[k] = v
		}
		if w := q.call(t, "POST", reqCreate, "", "", b, q.adminTok); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
}

// A volunteer on a request who is not shown still fills their place.
func TestAHiddenHelperStillFillsTheirPlace(t *testing.T) {
	q := newReqRig(t)
	id := q.seed(t) // wants 2: vol1 assigned, vol2 accepted
	mustExec(t, q.db, `UPDATE users SET suspended_at = '2026-01-01T00:00:00Z' WHERE id = ?`, q.vol2ID)
	q.approve(t, q.plainID, q.southeast)
	if w := q.call(t, "PUT", reqHelpers, id, "", helpBody{"user_ids": []string{q.vol1ID, q.plainID}}, q.memberTok); w.Code != http.StatusBadRequest {
		t.Errorf("a third on a request for two: %d %s", w.Code, w.Body.String())
	}
	q.ok(t, "PUT", reqHelpers, id, helpBody{"user_ids": []string{q.plainID}}, q.memberTok, http.StatusOK)
	if n := q.count(t, `SELECT COUNT(*) FROM help_request_helpers WHERE request_id = ?`, id); n != 2 {
		t.Errorf("%d on a request for two", n)
	}
}

// Requests waiting in an area that is removed move to "Not sure", and
// whoever covers that is told, once per kind.
func TestRequestsInARemovedAreaReachWhoeverCoversNotSure(t *testing.T) {
	q := newReqRig(t)
	withNotifier(t, q.db)
	id := q.ask(t, q.askerTok, nil)
	q.ask(t, q.plainTok, nil)
	// Now the other member covers every area, so "Not sure" too.
	q.grant(t, q.kindID,
		helpBody{"user_id": q.memberID, "all_areas": false, "area_ids": []string{q.southeast}},
		helpBody{"user_id": q.otherID, "all_areas": true})
	if n := countNotifications(t, q.db, q.otherID, notifications.HelpRequestReceived, 0); n != 0 {
		t.Fatalf("rung before: %d", n)
	}
	q.helpOK(t, "PUT", helpAreas, "", helpBody{"areas": []helpBody{{"id": q.westEnd, "name": "West End"}}}, http.StatusOK)
	if got := q.ok(t, "GET", reqOne, id, nil, q.otherTok, http.StatusOK); got["area_id"] != nil {
		t.Errorf("moved to Not sure: %v", got["area_id"])
	}
	if n := countNotifications(t, q.db, q.otherID, notifications.HelpRequestReceived, 1); n != 1 {
		t.Errorf("whoever covers Not sure is told once: %d", n)
	}
	var title, body string
	if err := q.db.QueryRow(`SELECT title, body FROM notifications WHERE user_id = ? AND type = ?`, q.otherID, notifications.HelpRequestReceived).Scan(&title, &body); err != nil ||
		!strings.Contains(title, "Not sure") || !strings.Contains(body, "2 requests") {
		t.Errorf("told: %q %q %v", title, body, err)
	}
}
