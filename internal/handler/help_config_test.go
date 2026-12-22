package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// A patch's admins set up the help it gives
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).

const (
	helpPath     = "/api/v1/nodes/{slug}/help"
	helpAreas    = helpPath + "/areas"
	helpKinds    = helpPath + "/kinds"
	helpKind     = helpKinds + "/{id}"
	helpCoords   = helpKind + "/coordinators"
	helpNotFound = `{"error":"not found"}`
)

// helpCall sends one request to one of the six routes, on the patch named
// by slug.
func (rm *room) helpCall(t *testing.T, method, pattern, slug, kindID string, body interface{}, token string) *httptest.ResponseRecorder {
	t.Helper()
	handlers := map[string]http.HandlerFunc{
		"GET " + helpPath:    handler.GetHelp(rm.db),
		"PUT " + helpAreas:   handler.SetHelpAreas(rm.db),
		"POST " + helpKinds:  handler.CreateHelpKind(rm.db),
		"PATCH " + helpKind:  handler.UpdateHelpKind(rm.db),
		"DELETE " + helpKind: handler.DeleteHelpKind(rm.db),
		"PUT " + helpCoords:  handler.SetHelpCoordinators(rm.db),
	}
	h, ok := handlers[method+" "+pattern]
	if !ok {
		t.Fatalf("no help route %s %s", method, pattern)
	}
	path := strings.NewReplacer("{slug}", slug, "{id}", kindID).Replace(pattern)
	return rm.do(t, method, pattern, path, body, token, h)
}

func (rm *room) help(t *testing.T, method, pattern, kindID string, body interface{}, token string) *httptest.ResponseRecorder {
	t.Helper()
	return rm.helpCall(t, method, pattern, rm.slug, kindID, body, token)
}

// helpOK is help for a call that has to succeed, decoded.
func (rm *room) helpOK(t *testing.T, method, pattern, kindID string, body interface{}, want int) map[string]interface{} {
	t.Helper()
	w := rm.help(t, method, pattern, kindID, body, rm.adminTok)
	if w.Code != want {
		t.Fatalf("%s %s: want %d, got %d: %s", method, pattern, want, w.Code, w.Body.String())
	}
	return decodeJSON(t, w)
}

type helpBody = map[string]interface{}

func (rm *room) newKind(t *testing.T, name string) string {
	t.Helper()
	return rm.helpOK(t, "POST", helpKinds, "", helpBody{"name": name, "description": ""}, http.StatusCreated)["id"].(string)
}

// setAreas PUTs the named areas and returns their ids in order.
func (rm *room) setAreas(t *testing.T, names ...string) []string {
	t.Helper()
	list := []helpBody{}
	for _, n := range names {
		list = append(list, helpBody{"id": "", "name": n})
	}
	out := rm.helpOK(t, "PUT", helpAreas, "", helpBody{"areas": list}, http.StatusOK)
	var ids []string
	for _, a := range out["areas"].([]interface{}) {
		ids = append(ids, a.(map[string]interface{})["id"].(string))
	}
	return ids
}

func (rm *room) grant(t *testing.T, kindID string, coordinators ...helpBody) []interface{} {
	t.Helper()
	if coordinators == nil {
		// Nobody is an empty list on the wire: a missing one is refused.
		coordinators = []helpBody{}
	}
	return rm.helpOK(t, "PUT", helpCoords, kindID, helpBody{"coordinators": coordinators}, http.StatusOK)["coordinators"].([]interface{})
}

func (rm *room) count(t *testing.T, query string, args ...interface{}) int {
	t.Helper()
	var n int
	if err := rm.db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

// The room is the patch's admins and the coordinators of its kinds. Everyone
// else signed in gets the one 404, on every route, and inside the room only
// an admin changes anything.
func TestHelpSetupIsReadByItsRoomAndChangedByItsAdmins(t *testing.T) {
	rm := newRoom(t)
	kindID := rm.newKind(t, "Snow")
	// `other` is a member holding a coordinator's grant; `member` holds none.
	rm.grant(t, kindID, helpBody{"user_id": rm.otherID, "all_areas": true})

	routes := []struct {
		method, pattern string
		body            interface{}
		mutates         bool
		ok              int
	}{
		{"GET", helpPath, nil, false, http.StatusOK},
		{"PUT", helpAreas, helpBody{"areas": []helpBody{{"name": "West End"}}}, true, http.StatusOK},
		{"POST", helpKinds, helpBody{"name": "Rides"}, true, http.StatusCreated},
		{"PATCH", helpKind, helpBody{"description": "Walks cleared"}, true, http.StatusOK},
		{"PUT", helpCoords, helpBody{"coordinators": []helpBody{{"user_id": rm.otherID, "all_areas": true}}}, true, http.StatusOK},
		// Last, because it ends the kind the others name.
		{"DELETE", helpKind, nil, true, http.StatusOK},
	}
	callers := []struct {
		name, token string
		inRoom      bool
		admin       bool
	}{
		{"stranger", rm.strangerTok, false, false},
		{"follower", rm.followerTok, false, false},
		{"member", rm.memberTok, false, false},
		{"admin of another patch", rm.elsewhereTok, false, false},
		{"instance admin with no role here", rm.siteAdminTok, false, false},
		{"coordinator", rm.otherTok, true, false},
		{"patch admin", rm.adminTok, true, true},
	}
	for _, rt := range routes {
		for _, c := range callers {
			want := rt.ok
			switch {
			case !c.inRoom:
				want = http.StatusNotFound
			case rt.mutates && !c.admin:
				want = http.StatusForbidden
			}
			t.Run(c.name+" "+rt.method+" "+rt.pattern, func(t *testing.T) {
				w := rm.help(t, rt.method, rt.pattern, kindID, rt.body, c.token)
				if w.Code != want {
					t.Fatalf("want %d, got %d: %s", want, w.Code, w.Body.String())
				}
				if want == http.StatusNotFound && strings.TrimSpace(w.Body.String()) != helpNotFound {
					t.Errorf("the room's refusal is one body, got %s", w.Body.String())
				}
			})
		}
		// Nobody signed in at all is the middleware's.
		if w := rm.help(t, rt.method, rt.pattern, kindID, rt.body, ""); w.Code != http.StatusUnauthorized {
			t.Errorf("anonymous %s %s: want 401, got %d", rt.method, rt.pattern, w.Code)
		}
	}
}

// An unknown patch is the same 404 the room gives, for every caller.
func TestHelpOfAnUnknownPatchIsNotFound(t *testing.T) {
	rm := newRoom(t)
	for _, tok := range []string{rm.adminTok, rm.siteAdminTok, rm.strangerTok} {
		w := rm.helpCall(t, "GET", helpPath, "no-such-patch", "", nil, tok)
		if w.Code != http.StatusNotFound || strings.TrimSpace(w.Body.String()) != helpNotFound {
			t.Errorf("want the room's 404, got %d %s", w.Code, w.Body.String())
		}
	}
}

// The coordinator reads the whole setup and is told they do not manage it.
func TestACoordinatorReadsTheSetupAndIsToldTheyDoNotManageIt(t *testing.T) {
	rm := newRoom(t)
	kindID := rm.newKind(t, "Snow")
	rm.grant(t, kindID, helpBody{"user_id": rm.otherID, "all_areas": true})

	w := rm.help(t, "GET", helpPath, "", nil, rm.otherTok)
	if w.Code != http.StatusOK {
		t.Fatalf("coordinator GET: %d %s", w.Code, w.Body.String())
	}
	got := decodeJSON(t, w)
	if got["can_manage"] != false {
		t.Errorf("a coordinator does not manage the setup: can_manage = %v", got["can_manage"])
	}
	if kinds := got["kinds"].([]interface{}); len(kinds) != 1 {
		t.Errorf("a coordinator reads the patch's kinds, got %d", len(kinds))
	}
	if got := decodeJSON(t, rm.help(t, "GET", helpPath, "", nil, rm.adminTok)); got["can_manage"] != true {
		t.Errorf("an admin manages the setup: can_manage = %v", got["can_manage"])
	}
}

// Every list is an array at every level, so a client never meets a null
// where it loops.
func TestHelpSetupSendsArraysAtEveryLevel(t *testing.T) {
	rm := newRoom(t)
	w := rm.help(t, "GET", helpPath, "", nil, rm.adminTok)
	if body := w.Body.String(); !strings.Contains(body, `"areas":[]`) || !strings.Contains(body, `"kinds":[]`) {
		t.Fatalf("an empty setup is two empty arrays, got %s", body)
	}
	kindID := rm.newKind(t, "Snow")
	rm.grant(t, kindID, helpBody{"user_id": rm.memberID, "all_areas": true, "area_ids": []string{}})
	body := rm.help(t, "GET", helpPath, "", nil, rm.adminTok).Body.String()
	for _, want := range []string{`"questions":[]`, `"area_ids":[]`, `"coordinators":[{`} {
		if !strings.Contains(body, want) {
			t.Errorf("want %s in %s", want, body)
		}
	}
	if strings.Contains(body, "null") {
		t.Errorf("no level of the setup is null: %s", body)
	}
}

func TestAreasAreOneListKeptByID(t *testing.T) {
	rm := newRoom(t)
	ids := rm.setAreas(t, "Southeast", "Cabbage Hill", "West End")
	if len(ids) != 3 {
		t.Fatalf("want 3 areas, got %d", len(ids))
	}
	// Reorder, rename one by id, drop one, add one.
	out := rm.helpOK(t, "PUT", helpAreas, "", helpBody{"areas": []helpBody{
		{"id": ids[2], "name": "West End"},
		{"id": ids[0], "name": "  South\u200beast  side "},
		{"id": "", "name": "Northeast"},
	}}, http.StatusOK)["areas"].([]interface{})
	if len(out) != 3 {
		t.Fatalf("want 3 areas, got %v", out)
	}
	first, second, third := out[0].(map[string]interface{}), out[1].(map[string]interface{}), out[2].(map[string]interface{})
	if first["id"] != ids[2] || second["id"] != ids[0] {
		t.Errorf("an entry with an id keeps its row, in the order sent: %v", out)
	}
	if second["name"] != "Southeast side" {
		t.Errorf("a name is cleaned as shown text is: %q", second["name"])
	}
	if third["name"] != "Northeast" || third["id"] == "" || third["id"] == ids[1] {
		t.Errorf("an entry without an id is a new row: %v", third)
	}
	if n := rm.count(t, `SELECT COUNT(*) FROM help_areas WHERE id = ?`, ids[1]); n != 0 {
		t.Error("an area left out of the list is removed")
	}
	// The read gives the same list.
	got := decodeJSON(t, rm.help(t, "GET", helpPath, "", nil, rm.adminTok))["areas"].([]interface{})
	if len(got) != 3 || got[0].(map[string]interface{})["id"] != ids[2] {
		t.Errorf("the read gives the admins' order: %v", got)
	}
	// An empty list clears them.
	if out := rm.helpOK(t, "PUT", helpAreas, "", helpBody{"areas": []helpBody{}}, http.StatusOK)["areas"].([]interface{}); len(out) != 0 {
		t.Errorf("an empty list is no areas, got %v", out)
	}
}

func TestAreasRefuseWhatTheListCannotHold(t *testing.T) {
	rm := newRoom(t)
	ids := rm.setAreas(t, "Southeast")
	// An area of another patch, to be named by id here.
	elsewhereArea := "0192f0c0-0000-7000-8000-00000000e15e"
	if _, err := rm.db.Exec(`INSERT INTO help_areas (id, node_id, name, created_at, updated_at) VALUES (?, ?, 'Theirs', 'x', 'x')`,
		elsewhereArea, rm.elsewhereNodeID); err != nil {
		t.Fatal(err)
	}
	tooMany := []helpBody{}
	for i := 0; i < 41; i++ {
		tooMany = append(tooMany, helpBody{"name": "Area " + strings.Repeat("i", i+1)})
	}
	cases := map[string][]helpBody{
		"a duplicate name":                  {{"name": "West End"}, {"name": "West End"}},
		"a duplicate that differs by case":  {{"name": "ÉMILE Street"}, {"name": "émile street"}},
		"the reserved name":                 {{"name": "Not sure"}},
		"the reserved name in another case": {{"name": "  NOT   SURE "}},
		"an empty name":                     {{"name": "  "}},
		"a name of 61 characters":           {{"name": strings.Repeat("a", 61)}},
		"an id that is another patch's":     {{"id": elsewhereArea, "name": "Mine now"}},
		"an id that is nobody's":            {{"id": "no-such-area", "name": "Somewhere"}},
		"an id repeated":                    {{"id": ids[0], "name": "Southeast"}, {"id": ids[0], "name": "Southeast again"}},
		"more than forty":                   tooMany,
	}
	for name, areas := range cases {
		if w := rm.help(t, "PUT", helpAreas, "", helpBody{"areas": areas}, rm.adminTok); w.Code != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d: %s", name, w.Code, w.Body.String())
		}
	}
	if w := rm.help(t, "PUT", helpAreas, "", helpBody{"areas": []helpBody{{"name": strings.Repeat("a", 60)}, {"id": ids[0], "name": "Southeast"}}}, rm.adminTok); w.Code != http.StatusOK {
		t.Errorf("a name of 60 characters is allowed: %d %s", w.Code, w.Body.String())
	}
	// A refused list changed nothing, and nothing of another patch moved.
	if n := rm.count(t, `SELECT COUNT(*) FROM help_areas WHERE node_id = ?`, rm.nodeID); n != 2 {
		t.Errorf("want the 2 areas of the last accepted list, got %d", n)
	}
	if n := rm.count(t, `SELECT COUNT(*) FROM help_areas WHERE id = ? AND node_id = ? AND name = 'Theirs'`, elsewhereArea, rm.elsewhereNodeID); n != 1 {
		t.Error("another patch's area was touched")
	}
}

func TestAKindOfHelpIsCreatedWholeAndNamedOnceInItsPatch(t *testing.T) {
	rm := newRoom(t)
	kind := rm.helpOK(t, "POST", helpKinds, "", helpBody{"name": " Snow ", "description": "Walks and steps"}, http.StatusCreated)
	want := map[string]interface{}{
		"name": "Snow", "description": "Walks and steps", "active": true,
		"guidelines_ask": "", "guidelines_volunteer": "",
	}
	for k, v := range want {
		if kind[k] != v {
			t.Errorf("%s: want %v, got %v", k, v, kind[k])
		}
	}
	for _, list := range []string{"questions", "coordinators"} {
		if l, ok := kind[list].([]interface{}); !ok || len(l) != 0 {
			t.Errorf("%s is an empty array on a new kind, got %v", list, kind[list])
		}
	}
	bad := map[string]helpBody{
		"the same name":               {"name": "Snow"},
		"the same name in other case": {"name": "SNOW"},
		"no name":                     {"name": ""},
		"a name of 61 characters":     {"name": strings.Repeat("n", 61)},
		"a description of 501":        {"name": "Leaves", "description": strings.Repeat("d", 501)},
	}
	for name, body := range bad {
		if w := rm.help(t, "POST", helpKinds, "", body, rm.adminTok); w.Code != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d: %s", name, w.Code, w.Body.String())
		}
	}
	// The same name on another patch is that patch's business.
	if _, err := rm.db.Exec(`INSERT INTO help_kinds (id, node_id, name, created_at, updated_at) VALUES ('ek', ?, 'Rides', 'x', 'x')`, rm.elsewhereNodeID); err != nil {
		t.Fatal(err)
	}
	rm.newKind(t, "Rides")
	// Twelve, and no more.
	for i := 3; i <= 12; i++ {
		rm.newKind(t, "Kind "+strings.Repeat("x", i))
	}
	if w := rm.help(t, "POST", helpKinds, "", helpBody{"name": "A thirteenth"}, rm.adminTok); w.Code != http.StatusBadRequest {
		t.Errorf("a thirteenth kind: want 400, got %d", w.Code)
	}
}

// The form spreads what it was sent back into its next save, so a PATCH
// that changes one field answers with every field.
func TestPatchingAKindAnswersWithEveryField(t *testing.T) {
	rm := newRoom(t)
	areaIDs := rm.setAreas(t, "Southeast")
	kindID := rm.newKind(t, "Snow")
	rm.grant(t, kindID, helpBody{"user_id": rm.memberID, "all_areas": false, "area_ids": areaIDs})

	full := rm.helpOK(t, "PATCH", helpKind, kindID, helpBody{
		"name": "Snow clearing", "description": "Walks and steps", "active": false, "volunteers_ask": true,
		"guidelines_ask":       "  For people who cannot clear their own walk.\r\nNot guaranteed.  ",
		"guidelines_volunteer": "Adults only.",
		"questions": []helpBody{
			{"id": "", "prompt": "Do you have a shovel?", "required": true},
			{"id": "", "prompt": "Which mornings?", "required": false},
		},
	}, http.StatusOK)

	fields := []string{"id", "name", "description", "active", "volunteers_ask", "asks_from", "guidelines_ask", "guidelines_volunteer", "questions", "coordinators"}
	// One field changed; the answer still carries all of them, unchanged.
	got := rm.helpOK(t, "PATCH", helpKind, kindID, helpBody{"description": "Walks, steps and ramps"}, http.StatusOK)
	if len(got) != len(fields) {
		t.Errorf("a kind has %d fields, the answer has %d: %v", len(fields), len(got), got)
	}
	for _, f := range fields {
		if _, ok := got[f]; !ok {
			t.Errorf("the answer dropped %q", f)
		}
	}
	if got["description"] != "Walks, steps and ramps" {
		t.Errorf("description: %v", got["description"])
	}
	got["description"] = full["description"]
	a, _ := json.Marshal(full)
	b, _ := json.Marshal(got)
	if string(a) != string(b) {
		t.Errorf("a key left out keeps what is stored:\n before %s\n after  %s", a, b)
	}
	if got["guidelines_ask"] != "For people who cannot clear their own walk.\nNot guaranteed." {
		t.Errorf("guidelines are stored trimmed and keep their lines: %q", got["guidelines_ask"])
	}
	if got["active"] != false || got["name"] != "Snow clearing" || got["volunteers_ask"] != true {
		t.Errorf("name, active and volunteers_ask: %v %v %v", got["name"], got["active"], got["volunteers_ask"])
	}
	if c := got["coordinators"].([]interface{}); len(c) != 1 {
		t.Errorf("the answer carries the kind's coordinators: %v", c)
	}

	// Questions are the whole list, kept by id.
	qs := got["questions"].([]interface{})
	if len(qs) != 2 {
		t.Fatalf("want 2 questions, got %v", qs)
	}
	firstID := qs[0].(map[string]interface{})["id"].(string)
	secondID := qs[1].(map[string]interface{})["id"].(string)
	got = rm.helpOK(t, "PATCH", helpKind, kindID, helpBody{"questions": []helpBody{
		{"id": secondID, "prompt": "Which mornings can you come?", "required": true},
		{"prompt": "Anything else?"},
	}}, http.StatusOK)
	qs = got["questions"].([]interface{})
	q0 := qs[0].(map[string]interface{})
	if len(qs) != 2 || q0["id"] != secondID || q0["prompt"] != "Which mornings can you come?" || q0["required"] != true {
		t.Errorf("a question with an id keeps its row: %v", qs)
	}
	if n := rm.count(t, `SELECT COUNT(*) FROM help_kind_questions WHERE id = ?`, firstID); n != 0 {
		t.Error("a question left out of the list is removed")
	}
	// An empty PATCH changes nothing and still answers whole.
	if again := rm.helpOK(t, "PATCH", helpKind, kindID, helpBody{}, http.StatusOK); len(again) != len(fields) {
		t.Errorf("an empty PATCH answers whole: %v", again)
	}
}

func TestPatchingAKindRefusesWhatItCannotHold(t *testing.T) {
	rm := newRoom(t)
	kindID := rm.newKind(t, "Snow")
	rm.newKind(t, "Rides")
	otherKind := rm.newKind(t, "Meals")
	rm.helpOK(t, "PATCH", helpKind, otherKind, helpBody{"questions": []helpBody{{"prompt": "Can you cook?"}}}, http.StatusOK)
	var otherQuestion string
	if err := rm.db.QueryRow(`SELECT id FROM help_kind_questions WHERE kind_id = ?`, otherKind).Scan(&otherQuestion); err != nil {
		t.Fatal(err)
	}
	six := []helpBody{}
	for i := 0; i < 6; i++ {
		six = append(six, helpBody{"prompt": "Question " + strings.Repeat("?", i+1)})
	}
	bad := map[string]helpBody{
		"another kind's name":             {"name": "rides"},
		"an empty name":                   {"name": " "},
		"a name of 61 characters":         {"name": strings.Repeat("n", 61)},
		"a description of 501":            {"description": strings.Repeat("d", 501)},
		"guidelines for asking of 4001":   {"guidelines_ask": strings.Repeat("g", 4001)},
		"guidelines for volunteers, 4001": {"guidelines_volunteer": strings.Repeat("g", 4001)},
		"six questions":                   {"questions": six},
		"an empty question":               {"questions": []helpBody{{"prompt": ""}}},
		"a question of 201 characters":    {"questions": []helpBody{{"prompt": strings.Repeat("q", 201)}}},
		"a question id of another kind":   {"questions": []helpBody{{"id": otherQuestion, "prompt": "Mine now?"}}},
		"a question id that is nobody's":  {"questions": []helpBody{{"id": "no-such", "prompt": "Whose?"}}},
		"a body that is not the shape":    {"questions": "five"},
	}
	for name, body := range bad {
		if w := rm.help(t, "PATCH", helpKind, kindID, body, rm.adminTok); w.Code != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d: %s", name, w.Code, w.Body.String())
		}
	}
	// Keeping its own name is not a clash with itself, and the limits are
	// inclusive.
	rm.helpOK(t, "PATCH", helpKind, kindID, helpBody{
		"name": "SNOW", "guidelines_ask": strings.Repeat("g", 4000),
		"questions": []helpBody{{"prompt": strings.Repeat("q", 200)}},
	}, http.StatusOK)
	if n := rm.count(t, `SELECT COUNT(*) FROM help_kind_questions WHERE id = ? AND kind_id = ?`, otherQuestion, otherKind); n != 1 {
		t.Error("another kind's question was moved or removed")
	}
}

// A kind that belongs to another patch is not found under this one, on
// every route that names a kind, even for an admin of both.
func TestAKindOfAnotherPatchIsNotFound(t *testing.T) {
	rm := newRoom(t)
	rm.newKind(t, "Snow")
	// The admin of this patch also runs the other one.
	createTestMembership(t, rm.db, rm.adminID, rm.elsewhereNodeID, "admin", "active")
	w := rm.helpCall(t, "POST", helpKinds, "elsewhere", "", helpBody{"name": "Rides"}, rm.adminTok)
	if w.Code != http.StatusCreated {
		t.Fatalf("create on the other patch: %d %s", w.Code, w.Body.String())
	}
	theirs := decodeJSON(t, w)["id"].(string)

	calls := []struct {
		method, pattern string
		body            interface{}
	}{
		{"PATCH", helpKind, helpBody{"name": "Taken over"}},
		{"PUT", helpCoords, helpBody{"coordinators": []helpBody{{"user_id": rm.memberID, "all_areas": true}}}},
		{"DELETE", helpKind, nil},
	}
	for _, id := range []string{theirs, "no-such-kind"} {
		for _, c := range calls {
			w := rm.help(t, c.method, c.pattern, id, c.body, rm.adminTok)
			if w.Code != http.StatusNotFound || strings.TrimSpace(w.Body.String()) != helpNotFound {
				t.Errorf("%s %s with kind %s: want the 404, got %d %s", c.method, c.pattern, id, w.Code, w.Body.String())
			}
		}
	}
	if n := rm.count(t, `SELECT COUNT(*) FROM help_kinds WHERE id = ? AND name = 'Rides'`, theirs); n != 1 {
		t.Error("the other patch's kind was changed through this one")
	}
	if n := rm.count(t, `SELECT COUNT(*) FROM help_kind_coordinators WHERE kind_id = ?`, theirs); n != 0 {
		t.Error("a coordinator was granted on the other patch's kind through this one")
	}
}

func TestDeletingAKindTakesItsQuestionsAndGrants(t *testing.T) {
	rm := newRoom(t)
	areaIDs := rm.setAreas(t, "Southeast")
	kindID := rm.newKind(t, "Snow")
	rm.helpOK(t, "PATCH", helpKind, kindID, helpBody{"questions": []helpBody{{"prompt": "A shovel?"}}}, http.StatusOK)
	rm.grant(t, kindID, helpBody{"user_id": rm.otherID, "all_areas": false, "area_ids": areaIDs})

	if got := rm.helpOK(t, "DELETE", helpKind, kindID, nil, http.StatusOK); got["status"] != "deleted" {
		t.Errorf("want status deleted, got %v", got)
	}
	for _, table := range []string{"help_kinds", "help_kind_questions", "help_kind_coordinators", "help_coordinator_areas"} {
		if n := rm.count(t, `SELECT COUNT(*) FROM `+table); n != 0 {
			t.Errorf("%s kept %d rows of a deleted kind", table, n)
		}
	}
	if n := rm.count(t, `SELECT COUNT(*) FROM help_areas`); n != 1 {
		t.Error("deleting a kind is not deleting the patch's areas")
	}
	// The grant was the coordinator's way into the room.
	if w := rm.help(t, "GET", helpPath, "", nil, rm.otherTok); w.Code != http.StatusNotFound {
		t.Errorf("a coordinator of nothing is outside the room: got %d", w.Code)
	}
	if w := rm.help(t, "DELETE", helpKind, kindID, nil, rm.adminTok); w.Code != http.StatusNotFound {
		t.Errorf("deleting it again: want 404, got %d", w.Code)
	}
}

// Every change is on the audit log with its patch, and no guideline's text
// is.
func TestHelpSetupChangesAreAuditedWithoutTheirText(t *testing.T) {
	rm := newRoom(t)
	rm.setAreas(t, "Southeast")
	kindID := rm.newKind(t, "Snow")
	rm.helpOK(t, "PATCH", helpKind, kindID, helpBody{"guidelines_ask": "SECRET-GUIDELINE-TEXT", "questions": []helpBody{{"prompt": "SECRET-QUESTION"}}}, http.StatusOK)
	rm.grant(t, kindID, helpBody{"user_id": rm.memberID, "all_areas": true})
	rm.helpOK(t, "DELETE", helpKind, kindID, nil, http.StatusOK)

	for _, action := range []string{"help.areas_set", "help.kind_create", "help.kind_update", "help.coordinators_set", "help.kind_delete"} {
		var meta string
		if err := rm.db.QueryRow(`SELECT metadata FROM audit_log WHERE action = ? AND user_id = ?`, action, rm.adminID).Scan(&meta); err != nil {
			t.Errorf("%s: no audit line: %v", action, err)
			continue
		}
		var m map[string]interface{}
		if err := json.Unmarshal([]byte(meta), &m); err != nil || m["node_id"] != rm.nodeID {
			t.Errorf("%s: the line carries its patch: %s", action, meta)
		}
		if strings.Contains(meta, "SECRET") {
			t.Errorf("%s: the audit line carries the patch's text: %s", action, meta)
		}
	}
	// A refused call writes no line.
	before := rm.count(t, `SELECT COUNT(*) FROM audit_log WHERE action LIKE 'help.%'`)
	rm.help(t, "PUT", helpAreas, "", helpBody{"areas": []helpBody{{"name": "Not sure"}}}, rm.adminTok)
	rm.help(t, "POST", helpKinds, "", helpBody{"name": "Rides"}, rm.memberTok)
	if after := rm.count(t, `SELECT COUNT(*) FROM audit_log WHERE action LIKE 'help.%'`); after != before {
		t.Errorf("a refused call wrote %d audit lines", after-before)
	}
}

// A whole-list save that leaves its list out is refused, and never read as
// an empty one: that slip would remove every area, or end every grant.
func TestAWholeListSaveWithNoListIsRefused(t *testing.T) {
	rm := newRoom(t)
	rm.setAreas(t, "Southeast", "West End")
	kindID := rm.newKind(t, "Snow")
	rm.grant(t, kindID, helpBody{"user_id": rm.memberID, "all_areas": true})

	for _, body := range []helpBody{{}, {"areas": nil}} {
		if w := rm.help(t, "PUT", helpAreas, "", body, rm.adminTok); w.Code != http.StatusBadRequest {
			t.Errorf("areas PUT of %v: %d, want 400", body, w.Code)
		}
	}
	for _, body := range []helpBody{{}, {"coordinators": nil}} {
		if w := rm.help(t, "PUT", helpCoords, kindID, body, rm.adminTok); w.Code != http.StatusBadRequest {
			t.Errorf("coordinators PUT of %v: %d, want 400", body, w.Code)
		}
	}
	if n := rm.count(t, `SELECT COUNT(*) FROM help_areas`); n != 2 {
		t.Errorf("%d areas after the refused saves, want 2", n)
	}
	if n := rm.count(t, `SELECT COUNT(*) FROM help_kind_coordinators`); n != 1 {
		t.Errorf("%d grants after the refused saves, want 1", n)
	}
	// An empty list is still how the last area or the last grant goes.
	rm.helpOK(t, "PUT", helpCoords, kindID, helpBody{"coordinators": []helpBody{}}, http.StatusOK)
	rm.helpOK(t, "PUT", helpAreas, "", helpBody{"areas": []helpBody{}}, http.StatusOK)
}

// A description and the two guidelines keep their line breaks, and lose the
// characters that draw nothing: these are the texts a help page will show.
func TestHelpTextsKeepLineBreaksAndDropWhatDrawsNothing(t *testing.T) {
	rm := newRoom(t)
	kindID := rm.newKind(t, "Snow")
	typed := "First line.\r\n\r\nSecond \u202eline\u200b."
	want := "First line.\n\nSecond line."
	out := rm.helpOK(t, "PATCH", helpKind, kindID, helpBody{
		"description": typed, "guidelines_ask": typed, "guidelines_volunteer": typed,
	}, http.StatusOK)
	for _, field := range []string{"description", "guidelines_ask", "guidelines_volunteer"} {
		if got := out[field]; got != want {
			t.Errorf("%s = %q, want %q", field, got, want)
		}
	}
	// A private-use character is refused, as in a name.
	if w := rm.help(t, "PATCH", helpKind, kindID, helpBody{"guidelines_ask": "a\ue000b"}, rm.adminTok); w.Code != http.StatusBadRequest {
		t.Errorf("a private-use character in guidelines: %d, want 400", w.Code)
	}
}
