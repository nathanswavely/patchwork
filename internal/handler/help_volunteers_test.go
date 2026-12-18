package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// A person asks to volunteer for a kind of help, naming areas and answering
// its questions, and a coordinator of each area answers
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decisions 4 and 5).

const (
	helpVolunteering = helpPath + "/volunteering"
	helpVolunteer    = helpKind + "/volunteer"
	helpVolunteers   = helpPath + "/volunteers"
	helpVolAnswer    = helpPath + "/volunteer-areas/{id}/answer"
	helpVolPause     = helpVolunteer + "/pause"
)

// vol sends one request to one of the volunteer routes on the room's patch.
// id is the kind's id, or an area row's id for the answer route; query is
// added to the path as it stands.
func (rm *room) vol(t *testing.T, method, pattern, id, query string, body interface{}, token string) *httptest.ResponseRecorder {
	t.Helper()
	return rm.volOn(t, method, pattern, rm.slug, id, query, body, token)
}

func (rm *room) volOn(t *testing.T, method, pattern, slug, id, query string, body interface{}, token string) *httptest.ResponseRecorder {
	t.Helper()
	path := strings.NewReplacer("{slug}", slug, "{id}", id).Replace(pattern) + query
	r := authedRequest(method, path, body, token)
	if method+" "+pattern == "GET "+helpVolunteering {
		// The one route open to a signed-out reader.
		mux := http.NewServeMux()
		mux.HandleFunc(method+" "+pattern, middleware.AuthOptional(rm.db, handler.GetHelpVolunteering(rm.db)))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	handlers := map[string]http.HandlerFunc{
		"PUT " + helpVolunteer:    handler.SetHelpVolunteer(rm.db),
		"DELETE " + helpVolunteer: handler.StepBackHelpVolunteer(rm.db),
		"POST " + helpVolPause:    handler.PauseHelpVolunteer(rm.db),
		"GET " + helpVolunteers:   handler.ListHelpVolunteers(rm.db),
		"POST " + helpVolAnswer:   handler.AnswerHelpVolunteer(rm.db),
	}
	h, ok := handlers[method+" "+pattern]
	if !ok {
		t.Fatalf("no volunteer route %s %s", method, pattern)
	}
	return serveMux(t, rm.db, method, pattern, h, r)
}

// volRig is a room with two areas, a kind of help taking volunteers, the
// member coordinating Southeast and the other member coordinating West End.
type volRig struct {
	*room
	southeast, westEnd string
	kindID             string
	q1, q2             string // a kind's two questions; the second is required
}

func newVolRig(t *testing.T) *volRig {
	t.Helper()
	rm := newRoom(t)
	areas := rm.setAreas(t, "Southeast", "West End")
	kindID := rm.newKind(t, "Snow")
	k := rm.helpOK(t, "PATCH", helpKind, kindID, helpBody{
		"volunteers_ask":       true,
		"guidelines_ask":       "For people who cannot shovel.",
		"guidelines_volunteer": "Bring a shovel.",
		"questions": []helpBody{
			{"id": "", "prompt": "Do you have a shovel?", "required": false},
			{"id": "", "prompt": "Which mornings can you do?", "required": true},
		},
	}, http.StatusOK)
	qs := k["questions"].([]interface{})
	rm.grant(t, kindID,
		helpBody{"user_id": rm.memberID, "all_areas": false, "area_ids": []string{areas[0]}},
		helpBody{"user_id": rm.otherID, "all_areas": false, "area_ids": []string{areas[1]}})
	return &volRig{room: rm, southeast: areas[0], westEnd: areas[1], kindID: kindID,
		q1: qs[0].(map[string]interface{})["id"].(string), q2: qs[1].(map[string]interface{})["id"].(string)}
}

// askingKind is a new kind of help set to take asks to volunteer.
func (rm *room) askingKind(t *testing.T, name string) string {
	t.Helper()
	id := rm.newKind(t, name)
	rm.helpOK(t, "PATCH", helpKind, id, helpBody{"volunteers_ask": true}, http.StatusOK)
	return id
}

// ask is a valid ask for the given areas.
func (v *volRig) ask(areas ...string) helpBody {
	return helpBody{"area_ids": areas, "answers": []helpBody{
		{"question_id": v.q1, "answer": "Two"},
		{"question_id": v.q2, "answer": "Weekdays before eight"},
	}}
}

func (v *volRig) askOK(t *testing.T, token string, body helpBody) map[string]interface{} {
	t.Helper()
	w := v.vol(t, "PUT", helpVolunteer, v.kindID, "", body, token)
	if w.Code != http.StatusOK {
		t.Fatalf("ask: %d %s", w.Code, w.Body.String())
	}
	return decodeJSON(t, w)
}

// areaRow is the id of a person's area row for one area ("" for none).
func (v *volRig) areaRow(t *testing.T, userID, areaID string) string {
	t.Helper()
	var id string
	if err := v.db.QueryRow(
		`SELECT va.id FROM help_volunteer_areas va JOIN help_volunteers hv ON hv.id = va.volunteer_id
		  WHERE hv.user_id = ? AND COALESCE(va.area_id, '') = ?`, userID, areaID).Scan(&id); err != nil {
		t.Fatalf("area row of %s in %q: %v", userID, areaID, err)
	}
	return id
}

func (v *volRig) areaStatus(t *testing.T, rowID string) string {
	t.Helper()
	var s string
	if err := v.db.QueryRow(`SELECT status FROM help_volunteer_areas WHERE id = ?`, rowID).Scan(&s); err != nil {
		return ""
	}
	return s
}

func TestVolunteeringIsReadByWhoeverMayOpenThePatch(t *testing.T) {
	v := newVolRig(t)
	off := v.askingKind(t, "Rides")
	v.helpOK(t, "PATCH", helpKind, off, helpBody{"active": false}, http.StatusOK)
	// On, and not set to take asks: no door.
	v.newKind(t, "Meals")

	w := v.vol(t, "GET", helpVolunteering, "", "", nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("anonymous: %d %s", w.Code, w.Body.String())
	}
	raw := w.Body.String()
	for _, never := range []string{"guidelines_ask", "coordinators", "For people who cannot shovel"} {
		if strings.Contains(raw, never) {
			t.Errorf("the volunteering read carries %q: %s", never, raw)
		}
	}
	doc := decodeJSON(t, w)
	kinds := doc["kinds"].([]interface{})
	if len(kinds) != 1 {
		t.Fatalf("only the kind taking volunteers is listed: %v", kinds)
	}
	k := kinds[0].(map[string]interface{})
	if k["name"] != "Snow" || k["guidelines_volunteer"] != "Bring a shovel." || len(k["questions"].([]interface{})) != 2 {
		t.Errorf("the kind: %v", k)
	}
	if q := k["questions"].([]interface{})[1].(map[string]interface{}); q["required"] != true || q["prompt"] != "Which mornings can you do?" {
		t.Errorf("a question: %v", q)
	}
	if areas := doc["areas"].([]interface{}); len(areas) != 2 {
		t.Errorf("areas: %v", areas)
	}
	if mine := doc["mine"].([]interface{}); len(mine) != 0 {
		t.Errorf("an anonymous reader has no asks: %v", mine)
	}
	viewer := doc["viewer"].(map[string]interface{})
	if viewer["signed_in"] != false || viewer["member"] != false || viewer["banned"] != false || viewer["coordinates"] != false {
		t.Errorf("anonymous viewer: %v", viewer)
	}

	// A follower's own ask comes back to them, and nobody else's does.
	v.askOK(t, v.followerTok, v.ask(v.southeast))
	v.askOK(t, v.strangerTok, v.ask(v.westEnd))
	doc = decodeJSON(t, v.vol(t, "GET", helpVolunteering, "", "", nil, v.followerTok))
	mine := doc["mine"].([]interface{})
	if len(mine) != 1 {
		t.Fatalf("the follower's one ask: %v", mine)
	}
	m := mine[0].(map[string]interface{})
	if m["kind_id"] != v.kindID || m["paused"] != false {
		t.Errorf("mine: %v", m)
	}
	areas := m["areas"].([]interface{})
	if len(areas) != 1 || areas[0].(map[string]interface{})["area_id"] != v.southeast || areas[0].(map[string]interface{})["status"] != "pending" {
		t.Errorf("mine's areas: %v", areas)
	}
	if answers := m["answers"].([]interface{}); len(answers) != 2 || answers[1].(map[string]interface{})["prompt"] != "Which mornings can you do?" {
		t.Errorf("mine's answers: %v", answers)
	}
	if viewer := doc["viewer"].(map[string]interface{}); viewer["signed_in"] != true || viewer["member"] != false {
		t.Errorf("follower viewer: %v", viewer)
	}

	// Who the page is talking to.
	for name, c := range map[string]struct {
		tok                 string
		member, coordinates bool
	}{
		"a member":            {v.otherTok, true, true},
		"the patch's admin":   {v.adminTok, true, true},
		"an instance admin":   {v.siteAdminTok, false, false},
		"another patch admin": {v.elsewhereTok, false, false},
	} {
		viewer := decodeJSON(t, v.vol(t, "GET", helpVolunteering, "", "", nil, c.tok))["viewer"].(map[string]interface{})
		if viewer["member"] != c.member || viewer["coordinates"] != c.coordinates {
			t.Errorf("%s: %v", name, viewer)
		}
	}

	// An unknown patch is a 404; an unclaimed one has nothing to offer.
	if w := v.volOn(t, "GET", helpVolunteering, "nope", "", "", nil, ""); w.Code != http.StatusNotFound {
		t.Errorf("unknown patch: %d", w.Code)
	}
	mustExec(t, v.db, `UPDATE nodes SET status = 'unclaimed' WHERE id = ?`, v.nodeID)
	doc = decodeJSON(t, v.vol(t, "GET", helpVolunteering, "", "", nil, v.followerTok))
	if len(doc["kinds"].([]interface{})) != 0 || len(doc["areas"].([]interface{})) != 0 || len(doc["mine"].([]interface{})) != 0 {
		t.Errorf("an unclaimed patch offers nothing: %v", doc)
	}
	mustExec(t, v.db, `UPDATE nodes SET status = 'active', removed_at = '2026-01-01T00:00:00Z' WHERE id = ?`, v.nodeID)
	if w := v.vol(t, "GET", helpVolunteering, "", "", nil, v.adminTok); w.Code != http.StatusNotFound {
		t.Errorf("a removed patch: %d", w.Code)
	}
}

// The patch payload says whether there is anything to volunteer for.
func TestThePatchSaysWhetherItTakesVolunteers(t *testing.T) {
	rm := newRoom(t)
	takes := func() interface{} {
		t.Helper()
		r := authedRequest("GET", "/api/v1/nodes/room", nil, "")
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/nodes/{slug}", middleware.AuthOptional(rm.db, handler.GetNode(rm.db)))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		doc := decodeJSON(t, w)
		if node := doc["node"].(map[string]interface{}); node["takes_volunteers"] != nil {
			t.Error("takes_volunteers belongs beside the node, not on it")
		}
		return doc["takes_volunteers"]
	}
	if got := takes(); got != false {
		t.Errorf("no kinds: %v", got)
	}
	kindID := rm.newKind(t, "Snow")
	if got := takes(); got != false {
		t.Errorf("a kind not set to take asks: %v", got)
	}
	rm.helpOK(t, "PATCH", helpKind, kindID, helpBody{"volunteers_ask": true}, http.StatusOK)
	if got := takes(); got != true {
		t.Errorf("an active kind taking asks: %v", got)
	}
	rm.helpOK(t, "PATCH", helpKind, kindID, helpBody{"active": false}, http.StatusOK)
	if got := takes(); got != false {
		t.Errorf("only a kind switched off: %v", got)
	}
}

// Every route, asked by every kind of caller.
func TestWhoMayDoWhatWithAsksToVolunteer(t *testing.T) {
	v := newVolRig(t)
	v.askOK(t, v.followerTok, v.ask(v.southeast))
	row := v.areaRow(t, v.followerID, v.southeast)
	// Asks and steps back go to a second kind, so the follower's ask above
	// stays put for the routes that read and answer it.
	meals := v.askingKind(t, "Meals")

	callers := []struct {
		name string
		tok  string
	}{
		{"anonymous", ""},
		{"a signed-in stranger", v.strangerTok},
		{"a follower", v.followerTok},
		{"a member with no grant", ""}, // filled below
		{"the coordinator of the area", v.memberTok},
		{"the coordinator of another area", v.otherTok},
		{"an admin of another patch", v.elsewhereTok},
		{"an instance admin with no role", v.siteAdminTok},
		{"the patch's admin", v.adminTok},
	}
	plain, plainTok := createTestUser(t, v.db, "nbplain", "member")
	createTestMembership(t, v.db, plain.ID, v.nodeID, "member", "active")
	callers[3].tok = plainTok

	// What each route answers each caller, in the order above.
	want := map[string][]int{
		"GET volunteering":  {200, 200, 200, 200, 200, 200, 200, 200, 200},
		"PUT volunteer":     {401, 200, 200, 200, 200, 200, 200, 200, 200},
		"DELETE volunteer":  {401, 200, 200, 200, 200, 200, 200, 200, 200},
		"GET volunteers":    {401, 404, 404, 404, 200, 200, 404, 404, 200},
		"POST answer":       {401, 404, 404, 404, 200, 404, 404, 404, 200},
		"GET volunteers SE": {401, 404, 404, 404, 1, 0, 404, 404, 1},
	}
	for i, c := range callers {
		got := map[string]int{
			"GET volunteering": v.vol(t, "GET", helpVolunteering, "", "", nil, c.tok).Code,
			"PUT volunteer":    v.vol(t, "PUT", helpVolunteer, meals, "", helpBody{"area_ids": []string{v.westEnd}}, c.tok).Code,
			"DELETE volunteer": v.vol(t, "DELETE", helpVolunteer, meals, "", nil, c.tok).Code,
		}
		w := v.vol(t, "GET", helpVolunteers, "", "", nil, c.tok)
		got["GET volunteers"] = w.Code
		got["GET volunteers SE"] = w.Code
		if w.Code == http.StatusOK {
			// How many of the follower's Southeast row the caller is shown.
			n := 0
			for _, it := range decodeJSON(t, w)["items"].([]interface{}) {
				if it.(map[string]interface{})["id"] == row {
					n++
				}
			}
			got["GET volunteers SE"] = n
		}
		// Declining moves nobody in and can be asked twice.
		got["POST answer"] = v.vol(t, "POST", helpVolAnswer, row, "", helpBody{"answer": "decline"}, c.tok).Code
		mustExec(t, v.db, `UPDATE help_volunteer_areas SET status = 'pending' WHERE id = ?`, row)
		for route, codes := range want {
			if got[route] != codes[i] {
				t.Errorf("%s, %s: got %d, want %d", c.name, route, got[route], codes[i])
			}
		}
	}
}

func TestAnAskIsRefusedWhatItCannotHold(t *testing.T) {
	v := newVolRig(t)
	other := v.newKind(t, "Meals")
	mustExec(t, v.db, `INSERT INTO help_areas (id, node_id, name, created_at, updated_at) VALUES ('ea', ?, 'Elsewhere', 'x', 'x')`, v.elsewhereNodeID)
	mustExec(t, v.db, `INSERT INTO help_kinds (id, node_id, name, volunteers_ask, created_at, updated_at) VALUES ('ek', ?, 'Theirs', 1, 'x', 'x')`, v.elsewhereNodeID)

	long := strings.Repeat("a", 1001)
	cases := []struct {
		name string
		kind string
		body interface{}
		code int
		says string
	}{
		{"no area named", v.kindID, v.ask(), 400, "at least one area"},
		{"another patch's area", v.kindID, v.ask("ea"), 400, "not one of this patch's"},
		{"a required question left blank", v.kindID, helpBody{"area_ids": []string{v.southeast},
			"answers": []helpBody{{"question_id": v.q1, "answer": "Two"}, {"question_id": v.q2, "answer": "   "}}}, 400, "Question 2 needs an answer"},
		{"a required question left out", v.kindID, helpBody{"area_ids": []string{v.southeast}}, 400, "Question 2 needs an answer"},
		{"an answer too long", v.kindID, helpBody{"area_ids": []string{v.southeast},
			"answers": []helpBody{{"question_id": v.q1, "answer": long}, {"question_id": v.q2, "answer": "x"}}}, 400, "question 1 can be at most 1000"},
		{"a question the kind does not ask", v.kindID, helpBody{"area_ids": []string{v.southeast},
			"answers": []helpBody{{"question_id": "nope", "answer": "x"}, {"question_id": v.q2, "answer": "x"}}}, 400, "does not ask"},
		{"a question answered twice", v.kindID, helpBody{"area_ids": []string{v.southeast},
			"answers": []helpBody{{"question_id": v.q2, "answer": "x"}, {"question_id": v.q2, "answer": "y"}}}, 400, "only once"},
		{"a kind of another patch", "ek", v.ask(v.southeast), 404, "not found"},
		{"an unknown kind", "nope", v.ask(v.southeast), 404, "not found"},
	}
	for _, c := range cases {
		w := v.vol(t, "PUT", helpVolunteer, c.kind, "", c.body, v.strangerTok)
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.says) {
			t.Errorf("%s: got %d %s, want %d saying %q", c.name, w.Code, w.Body.String(), c.code, c.says)
		}
	}
	// A refusal never echoes another answer back.
	w := v.vol(t, "PUT", helpVolunteer, v.kindID, "", helpBody{"area_ids": []string{v.southeast},
		"answers": []helpBody{{"question_id": v.q1, "answer": "my phone is 717-555-0100"}}}, v.strangerTok)
	if strings.Contains(w.Body.String(), "717") {
		t.Errorf("a refusal echoed an answer: %s", w.Body.String())
	}

	// A kind switched off takes no asks.
	v.helpOK(t, "PATCH", helpKind, other, helpBody{"active": false}, http.StatusOK)
	if w := v.vol(t, "PUT", helpVolunteer, other, "", helpBody{"area_ids": []string{v.southeast}}, v.strangerTok); w.Code != http.StatusNotFound {
		t.Errorf("a kind switched off: %d %s", w.Code, w.Body.String())
	}

	// A patch that keeps no areas takes an ask naming none, and refuses one
	// naming any.
	mustExec(t, v.db, `INSERT INTO help_kind_questions (id, kind_id, prompt, required, position, created_at) VALUES ('eq', 'ek', 'Why?', 0, 0, 'x')`)
	mustExec(t, v.db, `DELETE FROM help_areas WHERE node_id = ?`, v.elsewhereNodeID)
	w = v.volOn(t, "PUT", helpVolunteer, "elsewhere", "ek", "", helpBody{"area_ids": []string{v.southeast}}, v.strangerTok)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "keeps no areas") {
		t.Errorf("an area on a patch without areas: %d %s", w.Code, w.Body.String())
	}
	w = v.volOn(t, "PUT", helpVolunteer, "elsewhere", "ek", "", helpBody{}, v.strangerTok)
	if w.Code != http.StatusOK {
		t.Fatalf("an ask naming no area where there are none: %d %s", w.Code, w.Body.String())
	}
	areas := decodeJSON(t, w)["areas"].([]interface{})
	if len(areas) != 1 || areas[0].(map[string]interface{})["area_id"] != nil {
		t.Errorf("one row with no area: %v", areas)
	}
	if body := v.volOn(t, "PUT", helpVolunteer, "elsewhere", "ek", "", nil, v.strangerTok); body.Code != http.StatusBadRequest {
		t.Errorf("no body at all: %d", body.Code)
	}

	// Banned, and moved: a 403 with a reason, before the kind is looked at.
	banned, bannedTok := createTestUser(t, v.db, "nbbanned", "member")
	createTestMembership(t, v.db, banned.ID, v.nodeID, "member", "banned")
	for _, kind := range []string{v.kindID, "nope"} {
		if w := v.vol(t, "PUT", helpVolunteer, kind, "", v.ask(v.southeast), bannedTok); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "banned") {
			t.Errorf("banned, kind %s: %d %s", kind, w.Code, w.Body.String())
		}
	}
	// Stepping back stays open to them.
	if w := v.vol(t, "DELETE", helpVolunteer, v.kindID, "", nil, bannedTok); w.Code != http.StatusOK {
		t.Errorf("a banned person stepping back: %d", w.Code)
	}
	mustExec(t, v.db, `UPDATE nodes SET moved_to = 'https://elsewhere.example/room' WHERE id = ?`, v.nodeID)
	w = v.vol(t, "PUT", helpVolunteer, v.kindID, "", v.ask(v.southeast), v.strangerTok)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "elsewhere.example") {
		t.Errorf("a moved patch: %d %s", w.Code, w.Body.String())
	}
	if n := v.count(t, `SELECT COUNT(*) FROM help_volunteers hv JOIN help_kinds k ON k.id = hv.kind_id WHERE k.node_id = ?`, v.nodeID); n != 0 {
		t.Errorf("refusals wrote %d asks", n)
	}
}

// An ask is whole: each area named waits, is kept, or waits again, and each
// left out goes.
func TestAnAskIsTheWholeOfIt(t *testing.T) {
	v := newVolRig(t)
	got := v.askOK(t, v.strangerTok, v.ask(v.southeast, v.westEnd, v.southeast))
	if got["kind_id"] != v.kindID || len(got["areas"].([]interface{})) != 2 {
		t.Fatalf("two areas, once each: %v", got)
	}
	se := v.areaRow(t, v.strangerID(t), v.southeast)
	we := v.areaRow(t, v.strangerID(t), v.westEnd)

	// Approved in Southeast, declined in West End.
	if w := v.vol(t, "POST", helpVolAnswer, se, "", helpBody{"answer": "approve"}, v.memberTok); w.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", w.Code, w.Body.String())
	}
	if w := v.vol(t, "POST", helpVolAnswer, we, "", helpBody{"answer": "decline"}, v.otherTok); w.Code != http.StatusOK {
		t.Fatalf("decline: %d %s", w.Code, w.Body.String())
	}

	// Asked again for both a month later: the approval stands, the
	// declined one waits again.
	mustExec(t, v.db, `UPDATE help_volunteer_declines SET declined_at = '2026-01-01T00:00:00Z' WHERE (kind_id, user_id, area_key) IN (SELECT v.kind_id, v.user_id, COALESCE(va.area_id, '') FROM help_volunteer_areas va JOIN help_volunteers v ON v.id = va.volunteer_id WHERE va.id = ?)`, we)
	v.askOK(t, v.strangerTok, v.ask(v.southeast, v.westEnd))
	if s := v.areaStatus(t, se); s != "active" {
		t.Errorf("an approved area named again stays approved: %s", s)
	}
	if s := v.areaStatus(t, we); s != "pending" {
		t.Errorf("a declined area named again waits again: %s", s)
	}
	var answeredBy *string
	if err := v.db.QueryRow(`SELECT answered_by FROM help_volunteer_areas WHERE id = ?`, we).Scan(&answeredBy); err != nil || answeredBy != nil {
		t.Errorf("the earlier answer is not this one's: %v %v", answeredBy, err)
	}

	// Leaving one out takes it off.
	got = v.askOK(t, v.strangerTok, v.ask(v.westEnd))
	if areas := got["areas"].([]interface{}); len(areas) != 1 || areas[0].(map[string]interface{})["area_id"] != v.westEnd {
		t.Errorf("one area left: %v", areas)
	}
	if s := v.areaStatus(t, se); s != "" {
		t.Errorf("an area left out is gone: %s", s)
	}

	// The answers are replaced whole and keep the question as it was asked.
	v.askOK(t, v.strangerTok, helpBody{"area_ids": []string{v.westEnd},
		"answers": []helpBody{{"question_id": v.q2, "answer": "  Saturdays\r\nand Sundays  "}}})
	var prompt, answer string
	if err := v.db.QueryRow(`SELECT prompt, answer FROM help_volunteer_answers`).Scan(&prompt, &answer); err != nil {
		t.Fatal(err)
	}
	if prompt != "Which mornings can you do?" || answer != "Saturdays\nand Sundays" {
		t.Errorf("answer: %q %q", prompt, answer)
	}
	v.helpOK(t, "PATCH", helpKind, v.kindID, helpBody{"questions": []helpBody{{"id": v.q1, "prompt": "Shovel?", "required": false}}}, http.StatusOK)
	doc := decodeJSON(t, v.vol(t, "GET", helpVolunteering, "", "", nil, v.strangerTok))
	ans := doc["mine"].([]interface{})[0].(map[string]interface{})["answers"].([]interface{})[0].(map[string]interface{})
	if ans["prompt"] != "Which mornings can you do?" || ans["question_id"] != nil {
		t.Errorf("an answer outlives its question as asked: %v", ans)
	}

	// Paused, and back, without losing anything. The PUT says nothing of
	// pausing, whatever it is sent.
	pause := func(paused bool) map[string]interface{} {
		t.Helper()
		w := v.vol(t, "POST", helpVolPause, v.kindID, "", helpBody{"paused": paused}, v.strangerTok)
		if w.Code != http.StatusOK {
			t.Fatalf("pause %v: %d %s", paused, w.Code, w.Body.String())
		}
		return decodeJSON(t, w)
	}
	if got := pause(true); got["paused"] != true || got["kind_id"] != v.kindID {
		t.Errorf("paused: %v", got)
	}
	if got := v.askOK(t, v.strangerTok, helpBody{"area_ids": []string{v.westEnd}, "paused": false}); got["paused"] != true {
		t.Errorf("a PUT does not unpause: %v", got)
	}
	if got := pause(false); got["paused"] != false {
		t.Errorf("unpaused: %v", got)
	}

	// Stepping back takes it all, and says the same twice.
	for i := 0; i < 2; i++ {
		w := v.vol(t, "DELETE", helpVolunteer, v.kindID, "", nil, v.strangerTok)
		if w.Code != http.StatusOK || decodeJSON(t, w)["status"] != "stepped_back" {
			t.Errorf("step back %d: %d", i, w.Code)
		}
	}
	for _, table := range []string{"help_volunteers", "help_volunteer_areas", "help_volunteer_answers"} {
		if n := v.count(t, `SELECT COUNT(*) FROM `+table); n != 0 {
			t.Errorf("%s keeps %d rows after stepping back", table, n)
		}
	}
	if w := v.vol(t, "DELETE", helpVolunteer, "nope", "", nil, v.strangerTok); w.Code != http.StatusNotFound {
		t.Errorf("stepping back from an unknown kind: %d", w.Code)
	}
}

// strangerID reads the room's stranger, whom newRoom returns only a token for.
func (rm *room) strangerID(t *testing.T) string {
	t.Helper()
	var id string
	if err := rm.db.QueryRow(`SELECT id FROM users WHERE username = 'nbstranger'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
