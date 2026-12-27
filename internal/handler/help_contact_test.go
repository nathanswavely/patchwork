package handler_test

import (
	"net/http"
	"strings"
	"testing"
)

// A volunteer may say how to reach them, and a phone number says whether the
// person takes a call or a text
// (docs/adr/2026-12-27-a-volunteer-says-how-to-reach-them.md).

// volContact puts a contact line on a rig volunteer's row, as a save would.
func (q *reqRig) volContact(t *testing.T, userID, contact string, call, text bool) {
	t.Helper()
	mustExec(t, q.db, `UPDATE help_volunteers SET contact = ?, contact_call = ?, contact_text = ? WHERE kind_id = ? AND user_id = ?`,
		contact, call, text, q.kindID, userID)
}

func helperNamed(t *testing.T, doc map[string]interface{}, key, username string) map[string]interface{} {
	t.Helper()
	list, _ := doc[key].([]interface{})
	for _, h := range list {
		if m := h.(map[string]interface{}); m["username"] == username {
			return m
		}
	}
	t.Fatalf("%s holds no %s: %v", key, username, doc[key])
	return nil
}

func TestAVolunteersContactIsTheirsToSetAndClear(t *testing.T) {
	v := newVolRig(t)
	body := v.ask(v.southeast)
	body["contact"] = "  717 555 0188  "
	body["contact_call"] = true
	got := v.askOK(t, v.strangerTok, body)
	if got["contact"] != "717 555 0188" || got["contact_call"] != true || got["contact_text"] != false {
		t.Fatalf("stored and read back: %v", got)
	}

	// A save that leaves it out keeps it.
	got = v.askOK(t, v.strangerTok, v.ask(v.southeast, v.westEnd))
	if got["contact"] != "717 555 0188" || got["contact_call"] != true {
		t.Errorf("absent keeps: %v", got)
	}

	// The coordinator of the area reads it in the waiting list.
	w := v.vol(t, "GET", helpVolunteers, "", "", nil, v.memberTok)
	if w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	items := decodeJSON(t, w)["items"].([]interface{})
	if len(items) != 1 {
		t.Fatalf("the coordinator of Southeast reads one row: %v", items)
	}
	if it := items[0].(map[string]interface{}); it["contact"] != "717 555 0188" || it["contact_call"] != true || it["contact_text"] != false {
		t.Errorf("the coordinator reads how to reach them: %v", it)
	}

	// Clearing it clears what was ticked beside it, whatever the save says.
	body = v.ask(v.southeast, v.westEnd)
	body["contact"] = ""
	body["contact_call"] = true
	body["contact_text"] = true
	got = v.askOK(t, v.strangerTok, body)
	if got["contact"] != "" || got["contact_call"] != false || got["contact_text"] != false {
		t.Errorf("cleared: %v", got)
	}

	body = v.ask(v.southeast, v.westEnd)
	body["contact"] = strings.Repeat("c", 201)
	if w := v.vol(t, "PUT", helpVolunteer, v.kindID, "", body, v.strangerTok); w.Code != http.StatusBadRequest {
		t.Errorf("a contact too long: %d", w.Code)
	}
}

// The seeded request has vol1 put on it and vol2 accepted. Who reads how to
// reach a volunteer: a coordinator for everybody, the person it is for only
// for the volunteer who accepted, and no volunteer for another.
func TestAVolunteersContactGoesOnlyWhereItIsNeeded(t *testing.T) {
	q := newReqRig(t)
	q.volContact(t, q.vol1ID, "ASSIGNED-PHONE", false, true)
	q.volContact(t, q.vol2ID, "ACCEPTED-PHONE", true, false)
	q.volContact(t, q.vol3ID, "ELSEWHERE-PHONE", true, true)
	id := q.seed(t)

	own := q.ok(t, "GET", reqOne, id, nil, q.askerTok, http.StatusOK)
	if h := own["helpers"].([]interface{}); len(h) != 1 {
		t.Fatalf("the person it is for reads who accepted: %v", h)
	}
	if h := helperNamed(t, own, "helpers", "nbvol2"); h["contact"] != "ACCEPTED-PHONE" || h["contact_call"] != true || h["contact_text"] != false {
		t.Errorf("the person it is for reads how to reach who accepted: %v", h)
	}
	if strings.Contains(q.call(t, "GET", reqOne, id, "", nil, q.askerTok).Body.String(), "ASSIGNED-PHONE") {
		t.Error("the person it is for read the contact of a volunteer who has not accepted")
	}

	for name, tok := range map[string]string{"offered": q.vol1Tok, "helping": q.vol2Tok} {
		body := q.call(t, "GET", reqOne, id, "", nil, tok).Body.String()
		for _, secret := range []string{"ASSIGNED-PHONE", "ACCEPTED-PHONE", "ELSEWHERE-PHONE", `"contact_call"`} {
			// The recipient's own contact line is "contact" too; a
			// volunteer's is the one with a preference beside it.
			if secret == `"contact_call"` && name == "helping" {
				continue
			}
			if strings.Contains(body, secret) {
				t.Errorf("a volunteer (%s) read %s: %s", name, secret, body)
			}
		}
	}

	for name, tok := range map[string]string{"coordinator": q.memberTok, "admin": q.adminTok} {
		doc := q.ok(t, "GET", reqOne, id, nil, tok, http.StatusOK)
		if h := helperNamed(t, doc, "helpers", "nbvol1"); h["contact"] != "ASSIGNED-PHONE" || h["contact_text"] != true {
			t.Errorf("%s reads everybody on it: %v", name, h)
		}
		if h := helperNamed(t, doc, "helpers", "nbvol2"); h["contact"] != "ACCEPTED-PHONE" {
			t.Errorf("%s reads everybody on it: %v", name, h)
		}
	}
	for _, tok := range []string{q.plainTok, q.otherTok, q.siteAdminTok, q.strangerTok} {
		if w := q.call(t, "GET", reqOne, id, "", nil, tok); w.Code != http.StatusNotFound {
			t.Errorf("somebody with no view of it: %d", w.Code)
		}
	}

	// Given, the person it is for still holds it, to say it was not done.
	q.ok(t, "POST", reqGiven, id, nil, q.vol2Tok, http.StatusOK)
	own = q.ok(t, "GET", reqOne, id, nil, q.askerTok, http.StatusOK)
	if h := helperNamed(t, own, "helpers", "nbvol2"); h["contact"] != "ACCEPTED-PHONE" {
		t.Errorf("given, not confirmed: %v", h)
	}
	// Confirmed, it is gone again, and the name stays.
	q.ok(t, "POST", reqConfirm, id, nil, q.askerTok, http.StatusOK)
	body := q.call(t, "GET", reqOne, id, "", nil, q.askerTok).Body.String()
	if strings.Contains(body, "ACCEPTED-PHONE") || !strings.Contains(body, "nbvol2") {
		t.Errorf("closed, the person it was for reads the name and no contact: %s", body)
	}
}

func TestAPhoneNumberSaysCallOrText(t *testing.T) {
	q := newReqRig(t)
	// A coordinator takes one down for somebody who phoned.
	id := q.ok(t, "POST", reqCreate, "", helpBody{"kind_id": q.kindID, "area_id": q.southeast, "description": "A call on Sundays",
		"for": helpBody{"name": "Hector", "contact": "717 555 0167", "contact_text": true}}, q.memberTok, http.StatusCreated)["id"].(string)
	rec := q.ok(t, "GET", reqOne, id, nil, q.memberTok, http.StatusOK)["recipient"].(map[string]interface{})
	if rec["contact"] != "717 555 0167" || rec["contact_call"] != false || rec["contact_text"] != true {
		t.Errorf("taken down with what they prefer: %v", rec)
	}

	// A member says it for themselves, and clearing the line clears it.
	mine := q.ask(t, q.askerTok, helpBody{"contact": "717 555 0142", "contact_call": true, "contact_text": true})
	rec = q.ok(t, "GET", reqOne, mine, nil, q.memberTok, http.StatusOK)["recipient"].(map[string]interface{})
	if rec["contact_call"] != true || rec["contact_text"] != true {
		t.Errorf("a member's own: %v", rec)
	}
	again := q.ask(t, q.askerTok, helpBody{"contact": "", "contact_call": true})
	rec = q.ok(t, "GET", reqOne, again, nil, q.memberTok, http.StatusOK)["recipient"].(map[string]interface{})
	if rec["contact"] != "" || rec["contact_call"] != false || rec["contact_text"] != false {
		t.Errorf("cleared: %v", rec)
	}
}
