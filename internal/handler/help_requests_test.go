package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// Requests for help: a member asks, a coordinator reads and assigns, the
// volunteers accept and give, the person it was for confirms
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// decisions 1, 6, 9, 10, 12, 13 and 17).

const (
	reqCreate   = helpPath + "/requests"
	reqMine     = reqCreate + "/mine"
	reqAsking   = helpPath + "/asking"
	reqOne      = "/api/v1/help/requests/{id}"
	reqReview   = reqOne + "/review"
	reqHelpers  = reqOne + "/helpers"
	reqAccept   = reqOne + "/accept"
	reqDecline  = reqOne + "/decline"
	reqGiven    = reqOne + "/given"
	reqConfirm  = reqOne + "/confirm"
	reqWithdraw = reqOne + "/withdraw"
	reqNotDone  = reqOne + "/not-done"
)

// reqRig is a volRig whose kind takes requests from members, with a member
// who asks, a member who is nothing here, and three approved volunteers:
// two in Southeast and one in West End. The member coordinates Southeast and
// the other member West End (newVolRig).
type reqRig struct {
	*volRig
	askerID, askerTok string
	plainID, plainTok string
	vol1ID, vol1Tok   string
	vol2ID, vol2Tok   string
	vol3ID, vol3Tok   string
}

func newReqRig(t *testing.T) *reqRig {
	t.Helper()
	v := newVolRig(t)
	v.helpOK(t, "PATCH", helpKind, v.kindID, helpBody{"asks_from": "members"}, http.StatusOK)
	q := &reqRig{volRig: v}
	member := func(name string) (string, string) {
		u, tok := createTestUser(t, v.db, name, "member")
		createTestMembership(t, v.db, u.ID, v.nodeID, "member", "active")
		return u.ID, tok
	}
	q.askerID, q.askerTok = member("nbasks")
	q.plainID, q.plainTok = member("nbplain")
	q.vol1ID, q.vol1Tok = member("nbvol1")
	q.vol2ID, q.vol2Tok = member("nbvol2")
	q.vol3ID, q.vol3Tok = member("nbvol3")
	q.approve(t, q.vol1ID, v.southeast)
	q.approve(t, q.vol2ID, v.southeast)
	q.approve(t, q.vol3ID, v.westEnd)
	return q
}

// approve makes the person an approved volunteer of the rig's kind in one
// area, as a coordinator's yes would.
func (q *reqRig) approve(t *testing.T, userID, areaID string) {
	t.Helper()
	vid := auth.NewUUIDv7()
	if err := q.db.QueryRow(`SELECT id FROM help_volunteers WHERE kind_id = ? AND user_id = ?`, q.kindID, userID).Scan(&vid); err != nil {
		mustExec(t, q.db, `INSERT INTO help_volunteers (id, kind_id, user_id) VALUES (?, ?, ?)`, vid, q.kindID, userID)
	}
	var area interface{}
	if areaID != "" {
		area = areaID
	}
	mustExec(t, q.db, `INSERT INTO help_volunteer_areas (id, volunteer_id, area_id, status, asked_at) VALUES (?, ?, ?, 'active', '2026-01-01T00:00:00Z')`,
		auth.NewUUIDv7(), vid, area)
}

// call sends one request to one of the request routes. id is the request's
// id where the route names one; query is added to the path.
func (q *reqRig) call(t *testing.T, method, pattern, id, query string, body interface{}, token string) *httptest.ResponseRecorder {
	t.Helper()
	handlers := map[string]http.HandlerFunc{
		"POST " + reqCreate:   handler.CreateHelpRequest(q.db),
		"GET " + reqCreate:    handler.ListHelpRequests(q.db),
		"GET " + reqMine:      handler.ListMyHelpRequests(q.db),
		"GET " + reqAsking:    handler.GetHelpAsking(q.db),
		"GET " + reqOne:       handler.GetHelpRequest(q.db),
		"POST " + reqReview:   handler.ReviewHelpRequest(q.db),
		"PUT " + reqHelpers:   handler.SetHelpRequestHelpers(q.db),
		"POST " + reqAccept:   handler.AcceptHelpRequest(q.db),
		"POST " + reqDecline:  handler.DeclineHelpRequestOffer(q.db),
		"POST " + reqGiven:    handler.MarkHelpRequestGiven(q.db),
		"POST " + reqConfirm:  handler.ConfirmHelpRequest(q.db),
		"POST " + reqWithdraw: handler.WithdrawHelpRequest(q.db),
		"POST " + reqNotDone:  handler.NotDoneHelpRequest(q.db),
	}
	h, ok := handlers[method+" "+pattern]
	if !ok {
		t.Fatalf("no request route %s %s", method, pattern)
	}
	path := strings.NewReplacer("{slug}", q.slug, "{id}", id).Replace(pattern) + query
	return q.do(t, method, pattern, path, body, token, h)
}

// ok is call for a request that has to answer want, decoded.
func (q *reqRig) ok(t *testing.T, method, pattern, id string, body interface{}, token string, want int) map[string]interface{} {
	t.Helper()
	w := q.call(t, method, pattern, id, "", body, token)
	if w.Code != want {
		t.Fatalf("%s %s: want %d, got %d: %s", method, pattern, want, w.Code, w.Body.String())
	}
	return decodeJSON(t, w)
}

// ask is the asker asking for themselves in Southeast; it returns the id.
func (q *reqRig) ask(t *testing.T, token string, body helpBody) string {
	t.Helper()
	full := helpBody{"kind_id": q.kindID, "area_id": q.southeast, "description": "A ride to the clinic",
		"address": "12 Orange St", "wanted_at": "2026-12-20T14:00:00Z"}
	for k, v := range body {
		full[k] = v
	}
	return q.ok(t, "POST", reqCreate, "", full, token, http.StatusCreated)["id"].(string)
}

// seed writes a request straight to the database, for the who-may tests
// that need one per call and would otherwise spend the asker's allowance:
// the asker's, in Southeast, open, wanting two, with vol1 assigned and vol2
// accepted.
func (q *reqRig) seed(t *testing.T) string {
	t.Helper()
	var recipient string
	if err := q.db.QueryRow(`SELECT id FROM help_recipients WHERE node_id = ? AND user_id = ?`, q.nodeID, q.askerID).Scan(&recipient); err != nil {
		recipient = auth.NewUUIDv7()
		mustExec(t, q.db, `INSERT INTO help_recipients (id, node_id, user_id, created_at, updated_at) VALUES (?, ?, ?, 'x', 'x')`, recipient, q.nodeID, q.askerID)
	}
	id := auth.NewUUIDv7()
	now := time.Now().UTC().Format(time.RFC3339)
	mustExec(t, q.db, `INSERT INTO help_requests (id, node_id, kind_id, area_id, recipient_id, description, address, hands_wanted, state, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 'A ride to the clinic', '12 Orange St', 2, 'open', ?, ?)`, id, q.nodeID, q.kindID, q.southeast, recipient, now, now)
	mustExec(t, q.db, `INSERT INTO help_request_helpers (request_id, user_id, assigned_at) VALUES (?, ?, ?)`, id, q.vol1ID, now)
	mustExec(t, q.db, `INSERT INTO help_request_helpers (request_id, user_id, assigned_at, accepted_at) VALUES (?, ?, ?, ?)`, id, q.vol2ID, now, now)
	return id
}

func (q *reqRig) state(t *testing.T, id string) string {
	t.Helper()
	var s string
	if err := q.db.QueryRow(`SELECT state FROM help_requests WHERE id = ?`, id).Scan(&s); err != nil {
		t.Fatalf("state of %s: %v", id, err)
	}
	return s
}

// reqCaller is one kind of caller and the view of the seeded request it
// holds: anon, none, own, offered, helping or coordinating.
type reqCaller struct {
	name, token, view string
	member, room      bool
}

func (q *reqRig) callers() []reqCaller {
	return []reqCaller{
		{"anonymous", "", "anon", false, false},
		{"stranger", q.strangerTok, "none", false, false},
		{"follower", q.followerTok, "none", false, false},
		{"member who is not the recipient", q.plainTok, "none", true, false},
		{"the recipient", q.askerTok, "own", true, false},
		{"an assigned helper who has not accepted", q.vol1Tok, "offered", true, false},
		{"a helper who accepted", q.vol2Tok, "helping", true, false},
		{"coordinator of the area", q.memberTok, "coordinating", true, true},
		{"coordinator of another area", q.otherTok, "none", true, true},
		{"admin of another patch", q.elsewhereTok, "none", false, false},
		{"instance admin with no role", q.siteAdminTok, "none", false, false},
		{"patch admin", q.adminTok, "coordinating", true, true},
	}
}

// Every route, asked by every kind of caller, against a request in the
// state the route acts on.
func TestWhoMayDoWhatWithAHelpRequest(t *testing.T) {
	q := newReqRig(t)
	// What each view gets from each route on an open request; none is a 404
	// and anon a 401 everywhere, and a view missing here is a 403.
	perView := map[string]map[string]int{
		"GET " + reqOne:       {"own": 200, "offered": 200, "helping": 200, "coordinating": 200},
		"POST " + reqReview:   {"coordinating": 200},
		"PUT " + reqHelpers:   {"coordinating": 200},
		"POST " + reqAccept:   {"offered": 200, "helping": 409},
		"POST " + reqDecline:  {"offered": 200, "helping": 200},
		"POST " + reqGiven:    {"helping": 200},
		"POST " + reqConfirm:  {"own": 409},
		"POST " + reqNotDone:  {"own": 409},
		"POST " + reqWithdraw: {"own": 200},
	}
	bodies := map[string]interface{}{
		"POST " + reqReview: helpBody{"action": "decline", "message": "We can't do rides this week."},
		"PUT " + reqHelpers: helpBody{"user_ids": []string{q.vol1ID, q.vol2ID}},
	}
	for route, codes := range perView {
		method, pattern, _ := strings.Cut(route, " ")
		for _, c := range q.callers() {
			id := q.seed(t)
			want := http.StatusForbidden
			switch {
			case c.view == "anon":
				want = http.StatusUnauthorized
			case c.view == "none":
				want = http.StatusNotFound
			case codes[c.view] != 0:
				want = codes[c.view]
			}
			if w := q.call(t, method, pattern, id, "", bodies[route], c.token); w.Code != want {
				t.Errorf("%s by %s: want %d, got %d: %s", route, c.name, want, w.Code, w.Body.String())
			}
		}
	}

	// The patch's own routes.
	for _, c := range q.callers() {
		create, list, mine := http.StatusForbidden, http.StatusNotFound, http.StatusForbidden
		switch {
		case c.view == "anon":
			create, list, mine = 401, 401, 401
		case c.member:
			create, mine = http.StatusCreated, http.StatusOK
		}
		if c.room {
			list = http.StatusOK
		}
		body := helpBody{"kind_id": q.kindID, "area_id": q.southeast, "description": "Groceries"}
		if w := q.call(t, "POST", reqCreate, "", "", body, c.token); w.Code != create {
			t.Errorf("asking, by %s: want %d, got %d: %s", c.name, create, w.Code, w.Body.String())
		}
		if w := q.call(t, "GET", reqCreate, "", "", nil, c.token); w.Code != list {
			t.Errorf("the list, by %s: want %d, got %d: %s", c.name, list, w.Code, w.Body.String())
		}
		if w := q.call(t, "GET", reqMine, "", "", nil, c.token); w.Code != mine {
			t.Errorf("mine, by %s: want %d, got %d: %s", c.name, mine, w.Code, w.Body.String())
		}
	}
}

// What each view is sent, key by key. A field a view may not have is absent
// from the JSON, never empty.
func TestEachViewIsSentOnlyWhatItMayHave(t *testing.T) {
	q := newReqRig(t)
	id := q.seed(t)
	always := []string{"id", "view", "kind_id", "kind_name", "area_id", "area_name", "state", "description",
		"wanted_at", "wanted_until", "hands_wanted", "group_id", "created_at", "updated_at", "closed_at", "erased", "for_patch", "unfilled", "can"}
	shapes := map[string][]string{
		"own":          {"address", "declined_message", "helpers"},
		"offered":      {"my_help"},
		"helping":      {"address", "helpers", "recipient", "my_help"},
		"coordinating": {"address", "declined_message", "helpers", "recipient", "entered_by_name", "reviewed_by_name", "reviewed_at", "confirmed_by_name", "candidates", "my_help"},
	}
	tokens := map[string]string{"own": q.askerTok, "offered": q.vol1Tok, "helping": q.vol2Tok, "coordinating": q.memberTok}
	for view, extra := range shapes {
		got := q.ok(t, "GET", reqOne, id, nil, tokens[view], http.StatusOK)
		if got["view"] != view {
			t.Errorf("%s: view says %v", view, got["view"])
		}
		allowed := map[string]bool{}
		for _, k := range append(append([]string{}, always...), extra...) {
			allowed[k] = true
		}
		for k := range got {
			if !allowed[k] {
				t.Errorf("%s is sent %q", view, k)
			}
		}
		for _, k := range always {
			if _, ok := got[k]; !ok {
				t.Errorf("%s is not sent %q", view, k)
			}
		}
	}

	// The volunteer who has not accepted reads what the help is, and never
	// who it is for or where.
	offered := q.ok(t, "GET", reqOne, id, nil, q.vol1Tok, http.StatusOK)
	assertNoWhoOrWhere(t, "GET as offered", offered)
	if offered["description"] != "A ride to the clinic" || offered["area_name"] != "Southeast" || offered["hands_wanted"] != float64(2) {
		t.Errorf("offered reads the help itself: %v", offered)
	}
	mine := q.ok(t, "GET", reqMine, "", nil, q.vol1Tok, http.StatusOK)
	for _, it := range mine["helping"].([]interface{}) {
		assertNoWhoOrWhere(t, "mine as offered", it.(map[string]interface{}))
	}
	// And once they accept, they do.
	helping := q.ok(t, "POST", reqAccept, id, nil, q.vol1Tok, http.StatusOK)
	if helping["view"] != "helping" || helping["address"] != "12 Orange St" || helping["recipient"].(map[string]interface{})["name"] != "nbasks" {
		t.Errorf("accepted, the volunteer reads where and who: %v", helping)
	}

	// The recipient reads the names of who accepted and nobody else's.
	own := q.ok(t, "GET", reqOne, id, nil, q.askerTok, http.StatusOK)
	for _, h := range own["helpers"].([]interface{}) {
		if h.(map[string]interface{})["accepted"] != true {
			t.Errorf("the recipient is shown somebody who has not accepted: %v", h)
		}
	}
	if len(own["helpers"].([]interface{})) != 2 {
		t.Errorf("both who accepted: %v", own["helpers"])
	}
	// The coordinator reads every helper, and who else could be put on it.
	co := q.ok(t, "GET", reqOne, id, nil, q.memberTok, http.StatusOK)
	if c := co["candidates"].([]interface{}); len(c) != 0 {
		t.Errorf("both Southeast volunteers are on it, so nobody else could be: %v", c)
	}
}

// assertNoWhoOrWhere fails if the payload carries the person's name, their
// contact or the address, under any key.
func assertNoWhoOrWhere(t *testing.T, where string, doc map[string]interface{}) {
	t.Helper()
	for _, k := range []string{"recipient", "address", "entered_by_name", "declined_message", "candidates"} {
		if _, ok := doc[k]; ok {
			t.Errorf("%s: %q is sent", where, k)
		}
	}
	raw, _ := json.Marshal(doc)
	for _, s := range []string{"12 Orange St", "nbasks"} {
		if strings.Contains(string(raw), s) {
			t.Errorf("%s: %q is in the payload: %s", where, s, raw)
		}
	}
}

// A coordinator who is the request's own recipient reads it as their own and
// cannot act on it as a coordinator; an admin who is reads it as a
// coordinator.
func TestNobodyCoordinatesTheirOwnRequestButAnAdmin(t *testing.T) {
	q := newReqRig(t)
	id := q.ask(t, q.memberTok, nil)
	if got := q.ok(t, "GET", reqOne, id, nil, q.memberTok, http.StatusOK); got["view"] != "own" {
		t.Errorf("a coordinator's own request: %v", got["view"])
	}
	if w := q.call(t, "POST", reqReview, id, "", helpBody{"action": "open"}, q.memberTok); w.Code != http.StatusForbidden {
		t.Errorf("opening their own: %d", w.Code)
	}
	list := q.ok(t, "GET", reqCreate, "", nil, q.memberTok, http.StatusOK)
	if items := list["items"].([]interface{}); len(items) != 0 {
		t.Errorf("their own is not in their queue: %v", items)
	}

	mine := q.ask(t, q.adminTok, nil)
	if got := q.ok(t, "GET", reqOne, mine, nil, q.adminTok, http.StatusOK); got["view"] != "coordinating" {
		t.Errorf("an admin's own request: %v", got["view"])
	}
	q.ok(t, "POST", reqReview, mine, helpBody{"action": "open"}, q.adminTok, http.StatusOK)
}

// The coordinators' list shows each caller what their grant covers, counts
// each state under the same filter, and pages.
func TestTheRequestsListIsCoveredCountedAndPaged(t *testing.T) {
	q := newReqRig(t)
	se1 := q.ask(t, q.askerTok, nil)
	se2 := q.ask(t, q.askerTok, nil)
	west := q.ask(t, q.plainTok, helpBody{"area_id": q.westEnd})
	notSure := q.ask(t, q.plainTok, helpBody{"area_id": nil})
	q.ok(t, "POST", reqReview, se2, helpBody{"action": "open"}, q.memberTok, http.StatusOK)

	ids := func(doc map[string]interface{}) []string {
		var out []string
		for _, it := range doc["items"].([]interface{}) {
			out = append(out, it.(map[string]interface{})["id"].(string))
		}
		return out
	}
	se := q.ok(t, "GET", reqCreate, "", nil, q.memberTok, http.StatusOK)
	if got := ids(se); len(got) != 1 || got[0] != se1 {
		t.Errorf("Southeast's coordinator, received: %v", got)
	}
	if c := se["counts"].(map[string]interface{}); c["received"] != float64(1) || c["open"] != float64(1) || c["given"] != float64(0) {
		t.Errorf("Southeast's counts: %v", c)
	}
	we := q.ok(t, "GET", reqCreate, "", nil, q.otherTok, http.StatusOK)
	if got := ids(we); len(got) != 1 || got[0] != west {
		t.Errorf("West End's coordinator: %v", got)
	}
	// "Not sure" is the admins' and every-area coordinators'.
	admin := q.ok(t, "GET", reqCreate, "", nil, q.adminTok, http.StatusOK)
	if got := ids(admin); len(got) != 3 || got[2] != notSure {
		t.Errorf("the admin reads every received one, oldest first: %v", got)
	}

	// Paged by one: three pages, then none.
	seen := []string{}
	cursor := ""
	for i := 0; i < 4; i++ {
		w := q.call(t, "GET", reqCreate, "", "?limit=1&after="+cursor, nil, q.adminTok)
		doc := decodeJSON(t, w)
		seen = append(seen, ids(doc)...)
		cursor, _ = doc["next_cursor"].(string)
		if cursor == "" {
			break
		}
	}
	if len(seen) != 3 {
		t.Errorf("paging walked %v", seen)
	}
	if w := q.call(t, "GET", reqCreate, "", "?state=nope", nil, q.adminTok); w.Code != http.StatusBadRequest {
		t.Errorf("an unknown state: %d", w.Code)
	}
	if got := ids(decodeJSON(t, q.call(t, "GET", reqCreate, "", "?state=all&kind="+q.kindID, nil, q.adminTok))); len(got) != 4 {
		t.Errorf("state=all: %v", got)
	}
	if got := ids(decodeJSON(t, q.call(t, "GET", reqCreate, "", "?state=open&mine=1", nil, q.memberTok))); len(got) != 1 || got[0] != se2 {
		t.Errorf("mine=1 is what the caller opened: %v", got)
	}
}

// A request for somebody banned or suspended is shown to no coordinator,
// and a volunteer who is suspended is not listed on it.
func TestABannedOrSuspendedPersonIsNeverShown(t *testing.T) {
	q := newReqRig(t)
	id := q.seed(t)
	mustExec(t, q.db, `UPDATE users SET suspended_at = '2026-01-01T00:00:00Z' WHERE id = ?`, q.vol1ID)
	got := q.ok(t, "GET", reqOne, id, nil, q.memberTok, http.StatusOK)
	for _, h := range got["helpers"].([]interface{}) {
		if h.(map[string]interface{})["user_id"] == q.vol1ID {
			t.Error("a suspended volunteer is listed on a request")
		}
	}
	mustExec(t, q.db, `UPDATE memberships SET status = 'banned' WHERE user_id = ? AND node_id = ?`, q.askerID, q.nodeID)
	if w := q.call(t, "GET", reqOne, id, "", nil, q.memberTok); w.Code != http.StatusNotFound {
		t.Errorf("a banned person's request, to their coordinator: %d", w.Code)
	}
	if w := q.call(t, "GET", reqOne, id, "", nil, q.askerTok); w.Code != http.StatusNotFound {
		t.Errorf("a banned person's own request: %d", w.Code)
	}
}
