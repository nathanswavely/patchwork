package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// The read behind "Ask for a hand": what a member needs before asking.

// It is for the patch's members and admins, as the list of a member's own
// requests is.
func TestTheAskingReadIsForMembers(t *testing.T) {
	q := newReqRig(t)
	for _, c := range q.callers() {
		want := http.StatusForbidden
		switch {
		case c.view == "anon":
			want = http.StatusUnauthorized
		case c.member:
			want = http.StatusOK
		}
		w := q.call(t, "GET", reqAsking, "", "", nil, c.token)
		if w.Code != want {
			t.Errorf("%s: want %d, got %d: %s", c.name, want, w.Code, w.Body.String())
		}
		if want != http.StatusOK && strings.Contains(w.Body.String(), "Southeast") {
			t.Errorf("%s was refused and still read an area: %s", c.name, w.Body.String())
		}
	}
	mustExec(t, q.db, `UPDATE memberships SET status = 'banned' WHERE user_id = ? AND node_id = ?`, q.askerID, q.nodeID)
	if w := q.call(t, "GET", reqAsking, "", "", nil, q.askerTok); w.Code != http.StatusForbidden {
		t.Errorf("a banned member: %d %s", w.Code, w.Body.String())
	}
}

// It lists the kinds a member may ask for, in the patch's order, each with
// its "Before you ask" text and never the volunteers' one, and the areas.
func TestTheAskingReadListsWhatAMemberMayAskFor(t *testing.T) {
	q := newReqRig(t)
	q.helpOK(t, "PATCH", helpKind, q.kindID, helpBody{"guidelines_ask": "ASK-TEXT", "guidelines_volunteer": "VOL-TEXT"}, http.StatusOK)
	off := q.newKind(t, "Switched off")
	q.helpOK(t, "PATCH", helpKind, off, helpBody{"asks_from": "members", "active": false}, http.StatusOK)
	q.newKind(t, "Takes none") // asks_from stays nobody
	second := q.newKind(t, "Rides")
	q.helpOK(t, "PATCH", helpKind, second, helpBody{"asks_from": "members"}, http.StatusOK)

	w := q.call(t, "GET", reqAsking, "", "", nil, q.askerTok)
	if w.Code != http.StatusOK {
		t.Fatalf("asking: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "VOL-TEXT") || strings.Contains(w.Body.String(), "Switched off") ||
		strings.Contains(w.Body.String(), "Takes none") {
		t.Errorf("the read carries what it should not: %s", w.Body.String())
	}
	doc := decodeJSON(t, w)
	kinds := doc["kinds"].([]interface{})
	if len(kinds) != 2 {
		t.Fatalf("two kinds take requests, not %d: %s", len(kinds), w.Body.String())
	}
	first := kinds[0].(map[string]interface{})
	if first["id"] != q.kindID || first["guidelines_ask"] != "ASK-TEXT" || kinds[1].(map[string]interface{})["id"] != second {
		t.Errorf("kinds out of order or without their text: %s", w.Body.String())
	}
	for _, key := range []string{"id", "name", "description", "guidelines_ask"} {
		if _, ok := first[key]; !ok {
			t.Errorf("a kind is sent %q", key)
		}
	}
	if len(first) != 4 {
		t.Errorf("a kind is sent four fields, not %d: %v", len(first), first)
	}
	areas := doc["areas"].([]interface{})
	if len(areas) != 2 || areas[0].(map[string]interface{})["name"] != "Southeast" {
		t.Errorf("the patch's areas, in order: %s", w.Body.String())
	}
	viewer := doc["viewer"].(map[string]interface{})
	if viewer["member"] != true || viewer["may_ask"] != true {
		t.Errorf("a member may ask: %v", viewer)
	}
}

// A patch none of whose kinds takes requests sends empty arrays, never null
// and never its areas, and says the member may not ask.
func TestTheAskingReadIsEmptyWhereNothingTakesRequests(t *testing.T) {
	q := newReqRig(t)
	q.helpOK(t, "PATCH", helpKind, q.kindID, helpBody{"asks_from": "nobody"}, http.StatusOK)
	w := q.call(t, "GET", reqAsking, "", "", nil, q.askerTok)
	if w.Code != http.StatusOK {
		t.Fatalf("asking: %d %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, `"kinds":[]`) || !strings.Contains(body, `"areas":[]`) || !strings.Contains(body, `"may_ask":false`) {
		t.Errorf("empty arrays and may_ask false: %s", body)
	}
}

// The patch's page is told whether the help workspace answers its viewer:
// the patch's admins and its coordinators, and nobody else, whether or not
// any kind takes requests from members.
func TestThePatchSaysWhoCoordinatesItsHelp(t *testing.T) {
	q := newReqRig(t)
	q.helpOK(t, "PATCH", helpKind, q.kindID, helpBody{"asks_from": "nobody"}, http.StatusOK)
	for _, c := range q.callers() {
		r := authedRequest("GET", "/api/v1/nodes/room", nil, c.token)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/nodes/{slug}", middleware.AuthOptional(q.db, handler.GetNode(q.db)))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		got, stated := decodeJSON(t, w)["viewer_coordinates_help"]
		if !stated || got != c.room {
			t.Errorf("%s: want %v, got %v (stated %v)", c.name, c.room, got, stated)
		}
	}
}
