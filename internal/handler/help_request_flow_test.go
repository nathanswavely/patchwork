package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// A request from asking to confirmed, and everything it refuses on the way
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md).

// noPersonalDetail fails if any notification carries the address, the
// contact, the description or a recipient's name.
func noPersonalDetail(t *testing.T, q *reqRig, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		if n := q.count(t, `SELECT COUNT(*) FROM notifications WHERE title LIKE ? OR body LIKE ?`, "%"+s+"%", "%"+s+"%"); n != 0 {
			t.Errorf("%d notifications carry %q", n, s)
		}
	}
}

func TestARequestGoesFromAskedToConfirmed(t *testing.T) {
	q := newReqRig(t)
	withNotifier(t, q.db)
	id := q.ask(t, q.askerTok, helpBody{"hands_wanted": 2, "description": "SECRET-NEED", "address": "SECRET-STREET"})
	if s := q.state(t, id); s != "received" {
		t.Fatalf("a member's request is born received: %s", s)
	}
	// Southeast's coordinator hears; West End's and the admin do not.
	if n := countNotifications(t, q.db, q.memberID, notifications.HelpRequestReceived, 1); n != 1 {
		t.Errorf("the coordinator of the area: %d", n)
	}
	for _, uid := range []string{q.otherID, q.adminID, q.askerID, q.vol1ID} {
		if n := countNotifications(t, q.db, uid, notifications.HelpRequestReceived, 0); n != 0 {
			t.Errorf("%s heard of a request it does not cover: %d", uid, n)
		}
	}

	q.ok(t, "POST", reqReview, id, helpBody{"action": "open"}, q.memberTok, http.StatusOK)
	if n := countNotifications(t, q.db, q.askerID, notifications.HelpRequestAnswered, 1); n != 1 {
		t.Errorf("the asker hears it is open: %d", n)
	}
	got := q.ok(t, "PUT", reqHelpers, id, helpBody{"user_ids": []string{q.vol1ID, q.vol2ID}}, q.memberTok, http.StatusOK)
	if len(got["helpers"].([]interface{})) != 2 || got["unfilled"] != true {
		t.Errorf("two on it, nobody accepted: %v", got)
	}
	for _, uid := range []string{q.vol1ID, q.vol2ID} {
		if n := countNotifications(t, q.db, uid, notifications.HelpRequestAssigned, 1); n != 1 {
			t.Errorf("%s is told they were asked: %d", uid, n)
		}
	}
	if n := countNotifications(t, q.db, q.vol3ID, notifications.HelpRequestAssigned, 0); n != 0 {
		t.Errorf("a volunteer not put on it heard: %d", n)
	}

	q.ok(t, "POST", reqAccept, id, nil, q.vol1Tok, http.StatusOK)
	if n := countNotifications(t, q.db, q.askerID, notifications.HelpRequestAnswered, 2); n != 2 {
		t.Errorf("the asker hears somebody accepted: %d", n)
	}
	own := q.ok(t, "GET", reqOne, id, nil, q.askerTok, http.StatusOK)
	if h := own["helpers"].([]interface{}); len(h) != 1 || h[0].(map[string]interface{})["username"] != "nbvol1" {
		t.Errorf("the asker reads who accepted: %v", h)
	}
	q.ok(t, "POST", reqDecline, id, nil, q.vol2Tok, http.StatusOK)
	if n := countNotifications(t, q.db, q.memberID, notifications.HelpRequestHelperDeclined, 1); n != 1 {
		t.Errorf("the coordinator hears a volunteer declined: %d", n)
	}
	if n := countNotifications(t, q.db, q.vol2ID, notifications.HelpRequestHelperDeclined, 0); n != 0 {
		t.Errorf("the volunteer who declined is told what they did: %d", n)
	}
	if w := q.call(t, "GET", reqOne, id, "", nil, q.vol2Tok); w.Code != http.StatusNotFound {
		t.Errorf("having declined, the volunteer reads nothing: %d", w.Code)
	}

	// Somebody who has not given cannot confirm, and the first given moves it.
	if w := q.call(t, "POST", reqConfirm, id, "", nil, q.askerTok); w.Code != http.StatusConflict {
		t.Errorf("confirming before it was given: %d", w.Code)
	}
	given := q.ok(t, "POST", reqGiven, id, nil, q.vol1Tok, http.StatusOK)
	if given["state"] != "given" || given["my_help"].(map[string]interface{})["given"] != true {
		t.Errorf("given: %v", given)
	}
	if w := q.call(t, "POST", reqGiven, id, "", nil, q.vol1Tok); w.Code != http.StatusConflict {
		t.Errorf("giving twice: %d", w.Code)
	}
	if n := countNotifications(t, q.db, q.askerID, notifications.HelpRequestAnswered, 3); n != 3 {
		t.Errorf("the asker is asked to confirm: %d", n)
	}
	done := q.ok(t, "POST", reqConfirm, id, nil, q.askerTok, http.StatusOK)
	if done["state"] != "confirmed" || done["closed_at"] == nil {
		t.Errorf("confirmed and closed: %v", done)
	}
	var by string
	if err := q.db.QueryRow(`SELECT confirmed_by FROM help_requests WHERE id = ?`, id).Scan(&by); err != nil || by != q.askerID {
		t.Errorf("confirmed by the asker: %q %v", by, err)
	}
	noPersonalDetail(t, q, "SECRET", "Orange")
}

// A coordinator takes one down for somebody who phoned, who needs no
// account. It is born open, it needs a name and a way to reach them, and the
// coordinator withdraws and confirms it for them.
func TestACoordinatorTakesOneDownForSomebodyWhoPhoned(t *testing.T) {
	q := newReqRig(t)
	withNotifier(t, q.db)
	phoned := helpBody{"for": helpBody{"name": "Mrs SECRET-NAME", "contact": "SECRET-PHONE"}, "address": "", "description": "A call on Sundays"}
	for name, c := range map[string]struct {
		tok  string
		body helpBody
		code int
	}{
		"a stranger":                 {q.strangerTok, nil, http.StatusNotFound},
		"a member":                   {q.plainTok, nil, http.StatusNotFound},
		"a coordinator of elsewhere": {q.otherTok, nil, http.StatusForbidden},
		"no name":                    {q.memberTok, helpBody{"for": helpBody{"name": " ", "contact": "x"}}, http.StatusBadRequest},
		"no way to reach them":       {q.memberTok, helpBody{"for": helpBody{"name": "A", "contact": ""}}, http.StatusBadRequest},
		"a kind of another patch":    {q.memberTok, helpBody{"kind_id": "nope"}, http.StatusNotFound},
		"a name too long":            {q.memberTok, helpBody{"for": helpBody{"name": strings.Repeat("n", 101), "contact": "x"}}, http.StatusBadRequest},
		"a contact too long":         {q.memberTok, helpBody{"for": helpBody{"name": "A", "contact": strings.Repeat("c", 201)}}, http.StatusBadRequest},
	} {
		body := helpBody{"kind_id": q.kindID, "area_id": q.southeast}
		for k, v := range phoned {
			body[k] = v
		}
		for k, v := range c.body {
			body[k] = v
		}
		if w := q.call(t, "POST", reqCreate, "", "", body, c.tok); w.Code != c.code {
			t.Errorf("%s: want %d, got %d: %s", name, c.code, w.Code, w.Body.String())
		}
	}

	id := q.ask(t, q.memberTok, phoned)
	got := q.ok(t, "GET", reqOne, id, nil, q.memberTok, http.StatusOK)
	rec := got["recipient"].(map[string]interface{})
	if got["state"] != "open" || rec["name"] != "Mrs SECRET-NAME" || rec["contact"] != "SECRET-PHONE" || rec["is_member"] != false ||
		got["entered_by_name"] != "nbmember" || got["reviewed_by_name"] != "nbmember" {
		t.Errorf("taken down: %v", got)
	}
	// The admin covers it too and hears; the one who took it down does not.
	if n := countNotifications(t, q.db, q.adminID, notifications.HelpRequestReceived, 0); n != 0 {
		t.Errorf("the admin is rung only where no coordinator covers it: %d", n)
	}
	if got["can"].(map[string]interface{})["withdraw"] != true {
		t.Errorf("a coordinator may withdraw it for somebody with no account: %v", got["can"])
	}

	q.ok(t, "PUT", reqHelpers, id, helpBody{"user_ids": []string{q.vol1ID}}, q.memberTok, http.StatusOK)
	q.ok(t, "POST", reqAccept, id, nil, q.vol1Tok, http.StatusOK)
	q.ok(t, "POST", reqGiven, id, nil, q.vol1Tok, http.StatusOK)
	if n := countNotifications(t, q.db, q.memberID, notifications.HelpRequestGiven, 1); n != 1 {
		t.Errorf("the coordinator is asked to confirm for somebody with no account: %d", n)
	}
	q.ok(t, "POST", reqConfirm, id, nil, q.memberTok, http.StatusOK)
	var by string
	if err := q.db.QueryRow(`SELECT confirmed_by FROM help_requests WHERE id = ?`, id).Scan(&by); err != nil || by != q.memberID {
		t.Errorf("confirmed on their behalf, by: %q %v", by, err)
	}

	// Withdrawing one for them.
	other := q.ask(t, q.memberTok, phoned)
	q.ok(t, "PUT", reqHelpers, other, helpBody{"user_ids": []string{q.vol2ID}}, q.memberTok, http.StatusOK)
	if w := q.call(t, "POST", reqWithdraw, other, "", nil, q.memberTok); w.Code != http.StatusOK || q.state(t, other) != "withdrawn" {
		t.Errorf("withdrawn for them: %d %s", w.Code, w.Body.String())
	}
	if n := countNotifications(t, q.db, q.vol2ID, notifications.HelpRequestUnassigned, 1); n != 1 {
		t.Errorf("the volunteer on it is told: %d", n)
	}
	noPersonalDetail(t, q, "SECRET")

	// A kind switched off takes nothing, from either door.
	q.helpOK(t, "PATCH", helpKind, q.kindID, helpBody{"active": false}, http.StatusOK)
	if w := q.call(t, "POST", reqCreate, "", "", helpBody{"kind_id": q.kindID, "area_id": q.southeast, "for": helpBody{"name": "A", "contact": "B"}}, q.memberTok); w.Code != http.StatusConflict {
		t.Errorf("taking one down on a switched-off kind: %d", w.Code)
	}
	if w := q.call(t, "POST", reqCreate, "", "", helpBody{"kind_id": q.kindID}, q.askerTok); w.Code != http.StatusNotFound {
		t.Errorf("asking a switched-off kind: %d", w.Code)
	}
}

func TestAskingRefusesWhatItCannotHold(t *testing.T) {
	q := newReqRig(t)
	elsewhereArea := "nope"
	cases := map[string]struct {
		body helpBody
		code int
	}{
		"an area of no patch":        {helpBody{"area_id": elsewhereArea}, 400},
		"a description too long":     {helpBody{"description": strings.Repeat("d", 2001)}, 400},
		"an address too long":        {helpBody{"address": strings.Repeat("a", 301)}, 400},
		"no hands":                   {helpBody{"hands_wanted": 0}, 400},
		"too many hands":             {helpBody{"hands_wanted": 21}, 400},
		"a time that is not one":     {helpBody{"wanted_at": "next Tuesday"}, 400},
		"an end with no start":       {helpBody{"wanted_at": nil, "wanted_until": "2026-12-21"}, 400},
		"an end before its start":    {helpBody{"wanted_at": "2026-12-21", "wanted_until": "2026-12-20"}, 400},
		"a group id that is not one": {helpBody{"group_id": "a b"}, 400},
		"a control character":        {helpBody{"description": "a\x07b"}, 400},
		"a kind that takes nobody":   {helpBody{"kind_id": "x"}, 404},
	}
	for name, c := range cases {
		body := helpBody{"kind_id": q.kindID, "area_id": q.southeast}
		for k, v := range c.body {
			body[k] = v
		}
		// A fresh member each time, so the allowance is not what answers.
		_, tok := createTestUser(t, q.db, "nbr-"+strings.ReplaceAll(name, " ", ""), "member")
		var uid string
		if err := q.db.QueryRow(`SELECT id FROM users WHERE username = ?`, "nbr-"+strings.ReplaceAll(name, " ", "")).Scan(&uid); err != nil {
			t.Fatal(err)
		}
		createTestMembership(t, q.db, uid, q.nodeID, "member", "active")
		if w := q.call(t, "POST", reqCreate, "", "", body, tok); w.Code != c.code {
			t.Errorf("%s: want %d, got %d: %s", name, c.code, w.Code, w.Body.String())
		}
	}
	// The area of another patch is not this patch's.
	mustExec(t, q.db, `INSERT INTO help_areas (id, node_id, name, created_at, updated_at) VALUES ('ea', ?, 'Theirs', 'x', 'x')`, q.elsewhereNodeID)
	if w := q.call(t, "POST", reqCreate, "", "", helpBody{"kind_id": q.kindID, "area_id": "ea"}, q.plainTok); w.Code != http.StatusBadRequest {
		t.Errorf("another patch's area: %d", w.Code)
	}
	// A date and an instant are both kept as given, the instant in UTC.
	id := q.ask(t, q.plainTok, helpBody{"wanted_at": "2026-12-20T09:00:00-05:00", "wanted_until": "2026-12-20T11:00:00-05:00", "group_id": "meal-train_1", "hands_wanted": 6})
	got := q.ok(t, "GET", reqOne, id, nil, q.plainTok, http.StatusOK)
	if got["wanted_at"] != "2026-12-20T14:00:00Z" || got["wanted_until"] != "2026-12-20T16:00:00Z" || got["group_id"] != "meal-train_1" || got["hands_wanted"] != float64(6) {
		t.Errorf("as stored: %v", got)
	}
	// A member asks three times at once, and then waits.
	_, tok := createTestUser(t, q.db, "nbrationed", "member")
	var uid string
	if err := q.db.QueryRow(`SELECT id FROM users WHERE username = 'nbrationed'`).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	createTestMembership(t, q.db, uid, q.nodeID, "member", "active")
	for i := 0; i < 3; i++ {
		q.ask(t, tok, nil)
	}
	if w := q.call(t, "POST", reqCreate, "", "", helpBody{"kind_id": q.kindID}, tok); w.Code != http.StatusTooManyRequests {
		t.Errorf("a fourth at once: %d", w.Code)
	}
	// A coordinator taking calls is not rationed.
	for i := 0; i < 5; i++ {
		q.ask(t, q.memberTok, helpBody{"for": helpBody{"name": "A", "contact": "B"}})
	}
	// asks_from takes the values it knows.
	if w := q.help(t, "PATCH", helpKind, q.kindID, helpBody{"asks_from": "anyone"}, q.adminTok); w.Code != http.StatusBadRequest {
		t.Errorf("asks_from anyone, before the public page: %d", w.Code)
	}
}

// Who may be put on a request is a volunteer of its kind and area, never the
// person it is for, and no more than it wants.
func TestPuttingPeopleOnARequestRefusesWhoCannotGo(t *testing.T) {
	q := newReqRig(t)
	withNotifier(t, q.db)
	id := q.ask(t, q.askerTok, helpBody{"hands_wanted": 2})
	if w := q.call(t, "PUT", reqHelpers, id, "", helpBody{"user_ids": []string{q.vol1ID}}, q.memberTok); w.Code != http.StatusConflict {
		t.Errorf("before it is open: %d", w.Code)
	}
	q.ok(t, "POST", reqReview, id, helpBody{"action": "open"}, q.memberTok, http.StatusOK)
	q.approve(t, q.askerID, q.southeast)
	mustExec(t, q.db, `UPDATE help_volunteers SET paused_at = 'x' WHERE user_id = ?`, q.vol2ID)
	for name, ids := range map[string][]string{
		"somebody who does not volunteer": {q.plainID},
		"a volunteer of another area":     {q.vol3ID},
		"the person it is for":            {q.askerID},
		"a paused volunteer":              {q.vol2ID},
		"an account that is not one":      {"nobody"},
		"more than it wants":              {q.vol1ID, q.adminID, q.memberID},
	} {
		if w := q.call(t, "PUT", reqHelpers, id, "", helpBody{"user_ids": ids}, q.memberTok); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		} else if strings.Contains(w.Body.String(), "nbplain") || strings.Contains(w.Body.String(), "nobody\"") {
			t.Errorf("%s: the refusal names somebody: %s", name, w.Body.String())
		}
	}
	if w := q.call(t, "PUT", reqHelpers, id, "", helpBody{}, q.memberTok); w.Code != http.StatusBadRequest {
		t.Errorf("no list: %d", w.Code)
	}
	mustExec(t, q.db, `UPDATE help_volunteers SET paused_at = NULL WHERE user_id = ?`, q.vol2ID)
	q.ok(t, "PUT", reqHelpers, id, helpBody{"user_ids": []string{q.vol1ID, q.vol2ID}}, q.memberTok, http.StatusOK)
	q.ok(t, "POST", reqAccept, id, nil, q.vol1Tok, http.StatusOK)
	// Named again, an accepted volunteer keeps their place; left out, the
	// other is taken off and told.
	got := q.ok(t, "PUT", reqHelpers, id, helpBody{"user_ids": []string{q.vol1ID}}, q.memberTok, http.StatusOK)
	if h := got["helpers"].([]interface{}); len(h) != 1 || h[0].(map[string]interface{})["accepted"] != true {
		t.Errorf("the accepted volunteer kept their place: %v", h)
	}
	if n := countNotifications(t, q.db, q.vol2ID, notifications.HelpRequestUnassigned, 1); n != 1 {
		t.Errorf("the one taken off is told: %d", n)
	}
	if n := countNotifications(t, q.db, q.vol1ID, notifications.HelpRequestAssigned, 1); n != 1 {
		t.Errorf("named again rings nobody twice: %d", n)
	}
	// A volunteer whose area was ended since cannot take it on.
	q.ok(t, "PUT", reqHelpers, id, helpBody{"user_ids": []string{q.vol1ID, q.vol2ID}}, q.memberTok, http.StatusOK)
	mustExec(t, q.db, `UPDATE help_volunteer_areas SET status = 'declined' WHERE volunteer_id IN (SELECT id FROM help_volunteers WHERE user_id = ?)`, q.vol2ID)
	if w := q.call(t, "POST", reqAccept, id, "", nil, q.vol2Tok); w.Code != http.StatusConflict {
		t.Errorf("accepting after their area ended: %d", w.Code)
	}
}

// A request that names no area, in a patch that keeps areas, may take a
// volunteer approved for any of them.
func TestANotSureRequestTakesAVolunteerOfAnyArea(t *testing.T) {
	q := newReqRig(t)
	id := q.ask(t, q.askerTok, helpBody{"area_id": nil})
	q.ok(t, "POST", reqReview, id, helpBody{"action": "open"}, q.adminTok, http.StatusOK)
	got := q.ok(t, "GET", reqOne, id, nil, q.adminTok, http.StatusOK)
	if c := got["candidates"].([]interface{}); len(c) != 3 {
		t.Errorf("every approved volunteer of the kind is a candidate: %v", c)
	}
	q.ok(t, "PUT", reqHelpers, id, helpBody{"user_ids": []string{q.vol3ID}}, q.adminTok, http.StatusOK)
	// In an area, only that area's.
	se := q.ask(t, q.askerTok, nil)
	q.ok(t, "POST", reqReview, se, helpBody{"action": "open"}, q.memberTok, http.StatusOK)
	got = q.ok(t, "GET", reqOne, se, nil, q.memberTok, http.StatusOK)
	if c := got["candidates"].([]interface{}); len(c) != 2 {
		t.Errorf("Southeast's two: %v", c)
	}
}

// Declining with the patch's message: the person it was for reads it, the
// volunteers on it are taken off and told, and the message is not in any
// notification.
func TestADeclineCarriesThePatchsMessage(t *testing.T) {
	q := newReqRig(t)
	withNotifier(t, q.db)
	id := q.ask(t, q.askerTok, nil)
	q.ok(t, "POST", reqReview, id, helpBody{"action": "open"}, q.memberTok, http.StatusOK)
	q.ok(t, "PUT", reqHelpers, id, helpBody{"user_ids": []string{q.vol1ID}}, q.memberTok, http.StatusOK)
	for name, body := range map[string]helpBody{
		"no action":         {},
		"an unknown action": {"action": "maybe"},
		"a long message":    {"action": "decline", "message": strings.Repeat("m", 1001)},
	} {
		if w := q.call(t, "POST", reqReview, id, "", body, q.memberTok); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if w := q.call(t, "POST", reqReview, id, "", helpBody{"action": "open"}, q.memberTok); w.Code != http.StatusConflict {
		t.Errorf("opening it twice: %d", w.Code)
	}
	q.ok(t, "POST", reqReview, id, helpBody{"action": "decline", "message": "Try the SECRET-REFERRAL food bank."}, q.memberTok, http.StatusOK)
	own := q.ok(t, "GET", reqOne, id, nil, q.askerTok, http.StatusOK)
	if own["state"] != "declined" || own["declined_message"] != "Try the SECRET-REFERRAL food bank." {
		t.Errorf("the asker reads the message: %v", own)
	}
	if n := countNotifications(t, q.db, q.vol1ID, notifications.HelpRequestUnassigned, 1); n != 1 {
		t.Errorf("the volunteer on it is told: %d", n)
	}
	if n := q.count(t, `SELECT COUNT(*) FROM help_request_helpers WHERE request_id = ?`, id); n != 0 {
		t.Errorf("%d left on a declined request", n)
	}
	if w := q.call(t, "POST", reqWithdraw, id, "", nil, q.askerTok); w.Code != http.StatusConflict {
		t.Errorf("withdrawing a declined request: %d", w.Code)
	}
	noPersonalDetail(t, q, "SECRET")
}

// A kind that has taken a request is switched off, not deleted; and the
// patch says whether it takes requests.
func TestAKindWithRequestsIsSwitchedOffNotDeleted(t *testing.T) {
	q := newReqRig(t)
	takes := func() interface{} {
		t.Helper()
		r := authedRequest("GET", "/api/v1/nodes/room", nil, "")
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/nodes/{slug}", middleware.AuthOptional(q.db, handler.GetNode(q.db)))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return decodeJSON(t, w)["takes_requests"]
	}
	if got := takes(); got != true {
		t.Errorf("a kind taking requests from members: %v", got)
	}
	q.ask(t, q.askerTok, nil)
	w := q.help(t, "DELETE", helpKind, q.kindID, nil, q.adminTok)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "Switch it off instead.") {
		t.Errorf("deleting a kind with a request: %d %s", w.Code, w.Body.String())
	}
	q.helpOK(t, "PATCH", helpKind, q.kindID, helpBody{"asks_from": "nobody"}, http.StatusOK)
	if got := takes(); got != false {
		t.Errorf("a kind taking requests from nobody: %v", got)
	}
}

// The database ties a request to its kind's patch.
func TestARequestCannotNameAnotherPatchsKind(t *testing.T) {
	q := newReqRig(t)
	mustExec(t, q.db, `INSERT INTO help_kinds (id, node_id, name, created_at, updated_at) VALUES ('ek', ?, 'Meals', 'x', 'x')`, q.elsewhereNodeID)
	mustExec(t, q.db, `INSERT INTO help_recipients (id, node_id, name, contact, created_at, updated_at) VALUES ('rr', ?, 'A', 'B', 'x', 'x')`, q.nodeID)
	if _, err := q.db.Exec(`INSERT INTO help_requests (id, node_id, kind_id, recipient_id, created_at, updated_at) VALUES ('rq', ?, 'ek', 'rr', 'x', 'x')`, q.nodeID); err == nil {
		t.Error("a request in one patch named a kind of another")
	}
	if _, err := q.db.Exec(`INSERT INTO help_requests (id, node_id, kind_id, recipient_id, state, created_at, updated_at) VALUES ('rq', ?, ?, 'rr', 'accepted', 'x', 'x')`, q.nodeID, q.kindID); err == nil {
		t.Error("a state the schema does not know")
	}
	if _, err := q.db.Exec(`INSERT INTO help_requests (id, node_id, kind_id, recipient_id, hands_wanted, created_at, updated_at) VALUES ('rq', ?, ?, 'rr', 21, 'x', 'x')`, q.nodeID, q.kindID); err == nil {
		t.Error("twenty-one hands")
	}
}
