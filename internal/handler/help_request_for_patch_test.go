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

// A request may be for nobody in particular: the patch's own, such as hands
// to staff an event or a clean-up of a shared lot
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).

// forPatch is the body of a patch's own request in Southeast.
func (q *reqRig) forPatchBody(extra helpBody) helpBody {
	b := helpBody{"kind_id": q.kindID, "area_id": q.southeast, "for_patch": true,
		"description": "Six people to staff the fair", "address": "SECRET-LOT", "hands_wanted": 2}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

// Who may enter the patch's own request is who may take one down for
// somebody else: the patch's admins and the coordinators who cover the kind
// and the area. A request cannot be for a person and for the patch at once.
func TestOnlyWhoMayTakeOneDownEntersThePatchsOwnRequest(t *testing.T) {
	q := newReqRig(t)
	for name, c := range map[string]struct {
		tok  string
		body helpBody
		code int
	}{
		"anonymous":                  {"", nil, http.StatusUnauthorized},
		"a stranger":                 {q.strangerTok, nil, http.StatusNotFound},
		"a follower":                 {q.followerTok, nil, http.StatusNotFound},
		"a member":                   {q.plainTok, nil, http.StatusNotFound},
		"a member who asks for help": {q.askerTok, nil, http.StatusNotFound},
		"a coordinator of elsewhere": {q.otherTok, nil, http.StatusForbidden},
		"an instance admin":          {q.siteAdminTok, nil, http.StatusNotFound},
		"both at once":               {q.memberTok, helpBody{"for": helpBody{"name": "A", "contact": "B"}}, http.StatusBadRequest},
		"both at once, by an admin":  {q.adminTok, helpBody{"for": helpBody{"name": "A", "contact": "B"}}, http.StatusBadRequest},
		"the covering coordinator":   {q.memberTok, nil, http.StatusCreated},
		"the patch's admin":          {q.adminTok, nil, http.StatusCreated},
	} {
		if w := q.call(t, "POST", reqCreate, "", "", q.forPatchBody(c.body), c.tok); w.Code != c.code {
			t.Errorf("%s: want %d, got %d: %s", name, c.code, w.Code, w.Body.String())
		}
	}
	if n := q.count(t, `SELECT COUNT(*) FROM help_requests WHERE recipient_id IS NULL`); n != 2 {
		t.Errorf("two of the patch's own requests were made, not %d", n)
	}
	if n := q.count(t, `SELECT COUNT(*) FROM help_recipients`); n != 0 {
		t.Errorf("the patch's own request makes no recipient row: %d", n)
	}
	// for_patch false is the ordinary ask.
	if w := q.call(t, "POST", reqCreate, "", "", helpBody{"kind_id": q.kindID, "for_patch": false}, q.askerTok); w.Code != http.StatusCreated {
		t.Errorf("for_patch false asks for yourself: %d %s", w.Code, w.Body.String())
	}
}

// The patch's own request carries recipient null and for_patch true to every
// view that reads a recipient, for_patch to every view, and an offered
// volunteer reads neither the address nor a recipient.
func TestThePatchsOwnRequestSaysItIsForNobody(t *testing.T) {
	q := newReqRig(t)
	id := q.ok(t, "POST", reqCreate, "", q.forPatchBody(nil), q.memberTok, http.StatusCreated)["id"].(string)
	q.ok(t, "PUT", reqHelpers, id, helpBody{"user_ids": []string{q.vol1ID, q.vol2ID}}, q.memberTok, http.StatusOK)
	q.ok(t, "POST", reqAccept, id, nil, q.vol2Tok, http.StatusOK)

	isNull := func(who string, doc map[string]interface{}) {
		t.Helper()
		v, ok := doc["recipient"]
		if !ok || v != nil {
			t.Errorf("%s: recipient is to be sent as null: present=%v value=%v", who, ok, v)
		}
		if doc["for_patch"] != true {
			t.Errorf("%s: for_patch: %v", who, doc["for_patch"])
		}
	}
	for who, tok := range map[string]string{"the coordinator": q.memberTok, "the admin": q.adminTok, "the volunteer who accepted": q.vol2Tok} {
		got := q.ok(t, "GET", reqOne, id, nil, tok, http.StatusOK)
		isNull(who, got)
		if got["address"] != "SECRET-LOT" {
			t.Errorf("%s reads the address: %v", who, got["address"])
		}
	}
	list := q.call(t, "GET", reqCreate, "", "?state=open", nil, q.memberTok)
	items := decodeJSON(t, list)["items"].([]interface{})
	if len(items) != 1 {
		t.Fatalf("the list: %v", items)
	}
	isNull("the list", items[0].(map[string]interface{}))

	offered := q.ok(t, "GET", reqOne, id, nil, q.vol1Tok, http.StatusOK)
	if offered["view"] != "offered" || offered["for_patch"] != true {
		t.Errorf("offered: %v", offered)
	}
	assertNoWhoOrWhere(t, "the patch's own request, offered", offered)
	raw, _ := json.Marshal(offered)
	if strings.Contains(string(raw), "SECRET-LOT") {
		t.Errorf("offered reads the address: %s", raw)
	}

	// A request for a person still says so.
	asked := q.ask(t, q.askerTok, nil)
	if got := q.ok(t, "GET", reqOne, asked, nil, q.memberTok, http.StatusOK); got["for_patch"] != false || got["recipient"] == nil {
		t.Errorf("a person's request: %v", got)
	}
	// Whoever entered it is not its recipient: it is not among what they
	// asked, and nobody reads it as their own.
	mine := q.ok(t, "GET", reqMine, "", nil, q.memberTok, http.StatusOK)
	if a := mine["asked"].([]interface{}); len(a) != 0 {
		t.Errorf("the coordinator who entered it did not ask it: %v", a)
	}
}

// From assigned to confirmed with nobody it is for: a coordinator says it
// was done, or that it was not, as for somebody with no account, and no
// notification is addressed to a recipient.
func TestThePatchsOwnRequestGoesFromOpenToConfirmed(t *testing.T) {
	q := newReqRig(t)
	withNotifier(t, q.db)
	id := q.ok(t, "POST", reqCreate, "", q.forPatchBody(nil), q.memberTok, http.StatusCreated)["id"].(string)
	if s := q.state(t, id); s != "open" {
		t.Fatalf("entered, it is born open: %s", s)
	}
	// A volunteer who blocked whoever entered it is still a candidate:
	// there is nobody on the other side of the block to keep apart.
	mustExec(t, q.db, `INSERT INTO blocked_people (blocker_id, blocked_id) VALUES (?, ?)`, q.vol1ID, q.memberID)
	got := q.ok(t, "GET", reqOne, id, nil, q.memberTok, http.StatusOK)
	if c := got["candidates"].([]interface{}); len(c) != 2 {
		t.Errorf("both Southeast volunteers may be put on it: %v", c)
	}
	if can := got["can"].(map[string]interface{}); can["withdraw"] != true {
		t.Errorf("a coordinator may withdraw the patch's own request: %v", can)
	}

	q.ok(t, "PUT", reqHelpers, id, helpBody{"user_ids": []string{q.vol1ID, q.vol2ID}}, q.memberTok, http.StatusOK)
	q.ok(t, "POST", reqAccept, id, nil, q.vol1Tok, http.StatusOK)
	q.ok(t, "POST", reqAccept, id, nil, q.vol2Tok, http.StatusOK)
	q.ok(t, "POST", reqGiven, id, nil, q.vol1Tok, http.StatusOK)
	if n := countNotifications(t, q.db, q.adminID, notifications.HelpRequestGiven, 0); n != 0 {
		t.Errorf("the admin is rung only where no coordinator covers it: %d", n)
	}
	// The coordinator is the one rung to confirm it, and the entering
	// coordinator is also the only one who could: they hear it.
	if n := q.count(t, `SELECT COUNT(*) FROM notifications WHERE user_id = ? AND type = ?`, q.memberID, string(notifications.HelpRequestGiven)); n != 1 {
		t.Errorf("the coordinator is asked to confirm: %d", n)
	}

	// The volunteers who went cannot say it was done or was not.
	if w := q.call(t, "POST", reqConfirm, id, "", nil, q.vol2Tok); w.Code != http.StatusForbidden {
		t.Errorf("a volunteer on it confirming: %d", w.Code)
	}
	q.ok(t, "POST", reqNotDone, id, nil, q.memberTok, http.StatusOK)
	if s := q.state(t, id); s != "open" {
		t.Errorf("not done puts it back to open: %s", s)
	}
	q.ok(t, "POST", reqGiven, id, nil, q.vol2Tok, http.StatusOK)
	done := q.ok(t, "POST", reqConfirm, id, nil, q.adminTok, http.StatusOK)
	if done["state"] != "confirmed" || done["recipient"] != nil || done["for_patch"] != true {
		t.Errorf("confirmed: %v", done)
	}
	var by string
	if err := q.db.QueryRow(`SELECT confirmed_by FROM help_requests WHERE id = ?`, id).Scan(&by); err != nil || by != q.adminID {
		t.Errorf("confirmed by the admin: %q %v", by, err)
	}
	if n := q.count(t, `SELECT COUNT(*) FROM notifications WHERE type = ?`, string(notifications.HelpRequestAnswered)); n != 0 {
		t.Errorf("nobody is told as the person it was for: %d", n)
	}
	if n := q.count(t, `SELECT COUNT(*) FROM notifications WHERE user_id = '' OR user_id IS NULL`); n != 0 {
		t.Errorf("a notification went to nobody: %d", n)
	}
	noPersonalDetail(t, q, "SECRET")
}

// Thirty days after it closes, the patch's own request loses its description
// and address like any other, with no recipient row to empty.
func TestTheSweepErasesThePatchsOwnRequest(t *testing.T) {
	q := newReqRig(t)
	id := q.ok(t, "POST", reqCreate, "", q.forPatchBody(nil), q.adminTok, http.StatusCreated)["id"].(string)
	q.ok(t, "POST", reqWithdraw, id, nil, q.adminTok, http.StatusOK)
	mustExec(t, q.db, `UPDATE help_requests SET closed_at = ? WHERE id = ?`,
		time.Now().UTC().Add(-31*24*time.Hour).Format(time.RFC3339), id)

	handler.RunHourlySweeps(q.db)

	var desc, addr string
	var erased *string
	if err := q.db.QueryRow(`SELECT description, address, erased_at FROM help_requests WHERE id = ?`, id).Scan(&desc, &addr, &erased); err != nil {
		t.Fatal(err)
	}
	if desc != "" || addr != "" || erased == nil {
		t.Errorf("31 days closed: %q %q %v", desc, addr, erased)
	}
	got := q.ok(t, "GET", reqOne, id, nil, q.adminTok, http.StatusOK)
	if got["erased"] != true || got["recipient"] != nil || got["for_patch"] != true {
		t.Errorf("an erased patch request: %v", got)
	}
}

// Banning whoever entered the patch's own request, or their leaving, does
// not withdraw it: it was never theirs.
func TestThePatchsOwnRequestOutlivesWhoEnteredIt(t *testing.T) {
	q := newReqRig(t)
	id := q.ok(t, "POST", reqCreate, "", q.forPatchBody(nil), q.memberTok, http.StatusCreated)["id"].(string)
	mustExec(t, q.db, `UPDATE memberships SET status = 'left' WHERE user_id = ? AND node_id = ?`, q.memberID, q.nodeID)
	handler.RunHourlySweeps(q.db)
	if s := q.state(t, id); s != "open" {
		t.Errorf("the patch's own request stands when who entered it leaves: %s", s)
	}
	if got := q.ok(t, "GET", reqOne, id, nil, q.adminTok, http.StatusOK); got["entered_by_name"] != "nbmember" {
		t.Errorf("who entered it is still named: %v", got)
	}
}

// A patch that has moved still takes requests for help. Only its own members
// and coordinators can make one, and a moved patch's members keep every act
// they had (docs/adr/090). Volunteering is refused there because a yes makes
// a new member; a request makes nobody anything.
func TestAMovedPatchStillTakesRequestsFromItsOwnPeople(t *testing.T) {
	q := newReqRig(t)
	mustExec(t, q.db, `UPDATE nodes SET moved_to = 'https://elsewhere.example/room' WHERE id = ?`, q.nodeID)
	base := helpBody{"kind_id": q.kindID, "area_id": q.southeast}
	for name, c := range map[string]struct {
		tok   string
		extra helpBody
	}{
		"a member for themselves":    {q.askerTok, nil},
		"a coordinator for a caller": {q.memberTok, helpBody{"for": helpBody{"name": "A", "contact": "B"}}},
		"the patch's own":            {q.adminTok, helpBody{"for_patch": true}},
	} {
		body := helpBody{}
		for k, v := range base {
			body[k] = v
		}
		for k, v := range c.extra {
			body[k] = v
		}
		if w := q.call(t, "POST", reqCreate, "", "", body, c.tok); w.Code != http.StatusCreated {
			t.Errorf("%s: want 201, got %d: %s", name, w.Code, w.Body.String())
		}
	}
}
