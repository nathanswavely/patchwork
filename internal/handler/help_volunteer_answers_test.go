package handler_test

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// A coordinator answers each area of an ask, and a yes carries membership
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decision 4).

func (v *volRig) answer(t *testing.T, rowID, answer, token string) (int, map[string]interface{}) {
	t.Helper()
	w := v.vol(t, "POST", helpVolAnswer, rowID, "", helpBody{"answer": answer}, token)
	if w.Code != http.StatusOK {
		return w.Code, map[string]interface{}{"error": w.Body.String()}
	}
	return w.Code, decodeJSON(t, w)
}

func (v *volRig) membership(t *testing.T, userID string) (role, status string) {
	t.Helper()
	if err := v.db.QueryRow(`SELECT role, status FROM memberships WHERE user_id = ? AND node_id = ?`, userID, v.nodeID).Scan(&role, &status); err != nil {
		return "", ""
	}
	return role, status
}

func (v *volRig) joinAudit(t *testing.T, userID string) map[string]interface{} {
	t.Helper()
	var meta string
	if err := v.db.QueryRow(`SELECT metadata FROM audit_log WHERE action = 'membership.join' AND user_id = ? ORDER BY id DESC LIMIT 1`, userID).Scan(&meta); err != nil {
		t.Fatalf("no membership.join for %s: %v", userID, err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(meta), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// A yes makes a member of whoever asked, whatever their row said, and the
// write is the one an accepted invitation makes.
func TestAYesCarriesMembership(t *testing.T) {
	setups := map[string]func(t *testing.T, v *volRig, userID string){
		"no row at all": func(t *testing.T, v *volRig, userID string) {},
		"a follower": func(t *testing.T, v *volRig, userID string) {
			createTestMembership(t, v.db, userID, v.nodeID, "follower", "active")
		},
		"a row that left": func(t *testing.T, v *volRig, userID string) {
			createTestMembership(t, v.db, userID, v.nodeID, "member", "left")
		},
		"a join request waiting": func(t *testing.T, v *volRig, userID string) {
			id := createTestMembership(t, v.db, userID, v.nodeID, "member", "pending")
			mustExec(t, v.db, `UPDATE memberships SET join_message = 'I shovel', requested_at = '2026-01-01T00:00:00Z' WHERE id = ?`, id)
		},
		"an invitation": func(t *testing.T, v *volRig, userID string) {
			id := createTestMembership(t, v.db, userID, v.nodeID, "member", "invited")
			mustExec(t, v.db, `UPDATE memberships SET invited_by = ?, invited_at = '2026-01-01T00:00:00Z' WHERE id = ?`, v.adminID, id)
		},
	}
	for name, setup := range setups {
		t.Run(name, func(t *testing.T) {
			v := newVolRig(t)
			person, tok := createTestUser(t, v.db, "nbasker", "member")
			setup(t, v, person.ID)
			// A per-patch trust grant the membership replaces.
			mustExec(t, v.db, `INSERT INTO node_trusted_contributors (user_id, node_id, granted_by, granted_at, source) VALUES (?, ?, ?, '2026-01-01T00:00:00Z', 'patch')`,
				person.ID, v.nodeID, v.adminID)
			v.askOK(t, tok, v.ask(v.southeast))
			row := v.areaRow(t, person.ID, v.southeast)

			code, item := v.answer(t, row, "approve", v.memberTok)
			if code != http.StatusOK {
				t.Fatalf("approve: %d %v", code, item)
			}
			if item["status"] != "active" || item["is_member"] != true || item["user_id"] != person.ID {
				t.Errorf("the item answered: %v", item)
			}
			if role, status := v.membership(t, person.ID); role != "member" || status != "active" {
				t.Errorf("after the yes: %s/%s", role, status)
			}
			var joinMessage, requestedAt, invitedAt, joinedAt *string
			if err := v.db.QueryRow(`SELECT join_message, requested_at, invited_at, joined_at FROM memberships WHERE user_id = ? AND node_id = ?`,
				person.ID, v.nodeID).Scan(&joinMessage, &requestedAt, &invitedAt, &joinedAt); err != nil {
				t.Fatal(err)
			}
			if joinMessage != nil || requestedAt != nil || invitedAt != nil || joinedAt == nil {
				t.Errorf("the row is written as an accepted invitation's: %v %v %v %v", joinMessage, requestedAt, invitedAt, joinedAt)
			}
			audit := v.joinAudit(t, person.ID)
			if audit["via"] != "help_volunteer" || audit["kind_id"] != v.kindID || audit["by"] != v.memberID {
				t.Errorf("membership.join: %v", audit)
			}
			if n := v.count(t, `SELECT COUNT(*) FROM node_trusted_contributors WHERE user_id = ? AND node_id = ?`, person.ID, v.nodeID); n != 0 {
				t.Error("the patch's trust grant outlived the membership that replaces it")
			}
			// The membership is real: the person is now an active
			// volunteer there.
			doc := decodeJSON(t, v.vol(t, "GET", helpVolunteering, "", "", nil, tok))
			if doc["viewer"].(map[string]interface{})["member"] != true {
				t.Errorf("the page says they are a member: %v", doc["viewer"])
			}
		})
	}
}

// A member is approved without anything happening to their membership, and
// a second yes changes nothing.
func TestAYesToAMemberAdmitsNobody(t *testing.T) {
	v := newVolRig(t)
	v.askOK(t, v.otherTok, v.ask(v.southeast))
	row := v.areaRow(t, v.otherID, v.southeast)
	for i := 0; i < 2; i++ {
		if code, item := v.answer(t, row, "approve", v.adminTok); code != http.StatusOK || item["status"] != "active" {
			t.Fatalf("approve %d: %d %v", i, code, item)
		}
	}
	if n := v.count(t, `SELECT COUNT(*) FROM audit_log WHERE action = 'membership.join' AND user_id = ?`, v.otherID); n != 0 {
		t.Errorf("a member's approval recorded %d joins", n)
	}
	if n := v.count(t, `SELECT COUNT(*) FROM audit_log WHERE action = 'help.volunteer_answer' AND entity_id = ?`, row); n != 1 {
		t.Errorf("one answer, recorded once: %d", n)
	}
	// An admin promoted stays an admin.
	mustExec(t, v.db, `UPDATE memberships SET role = 'admin' WHERE user_id = ? AND node_id = ?`, v.otherID, v.nodeID)
	v.answer(t, row, "decline", v.adminTok)
	v.answer(t, row, "approve", v.adminTok)
	if role, _ := v.membership(t, v.otherID); role != "admin" {
		t.Errorf("an admin's yes rewrote their role: %s", role)
	}
}

func TestAYesNeverAdmitsABanOrAMovedPatch(t *testing.T) {
	v := newVolRig(t)
	person, tok := createTestUser(t, v.db, "nbasker", "member")
	v.askOK(t, tok, v.ask(v.southeast))
	row := v.areaRow(t, person.ID, v.southeast)

	// The list hides a banned person's ask, and its id reaches it no more
	// than the list does: a yes and a no are both the 404.
	createTestMembership(t, v.db, person.ID, v.nodeID, "member", "banned")
	code, body := v.answer(t, row, "approve", v.memberTok)
	if code != http.StatusNotFound {
		t.Errorf("approving a banned person: %d %v", code, body)
	}
	if v.areaStatus(t, row) != "pending" {
		t.Error("a refused yes changed the ask")
	}
	if _, status := v.membership(t, person.ID); status != "banned" {
		t.Errorf("a refused yes changed the ban: %s", status)
	}
	if code, _ := v.answer(t, row, "decline", v.memberTok); code != http.StatusNotFound {
		t.Errorf("declining a banned person's ask: %d", code)
	}

	// Somebody with no standing at all, on a patch that has moved since
	// they asked.
	later, laterTok := createTestUser(t, v.db, "nblater", "member")
	v.askOK(t, laterTok, v.ask(v.southeast))
	row = v.areaRow(t, later.ID, v.southeast)
	mustExec(t, v.db, `UPDATE nodes SET moved_to = 'https://elsewhere.example/room' WHERE id = ?`, v.nodeID)
	code, body = v.answer(t, row, "approve", v.memberTok)
	if code != http.StatusConflict || !strings.Contains(body["error"].(string), "moved") {
		t.Errorf("approving on a moved patch: %d %v", code, body)
	}
	if _, status := v.membership(t, later.ID); status != "" {
		t.Errorf("a moved patch admitted somebody: %s", status)
	}
	if v.areaStatus(t, row) != "pending" {
		t.Error("a refused yes on a moved patch changed the ask")
	}
}

func TestAnAnswerIsRefusedWhatItCannotHold(t *testing.T) {
	v := newVolRig(t)
	v.askOK(t, v.followerTok, v.ask(v.southeast))
	row := v.areaRow(t, v.followerID, v.southeast)
	for _, c := range []struct {
		name string
		id   string
		body interface{}
		code int
	}{
		{"an unknown row", "nope", helpBody{"answer": "approve"}, 404},
		{"no answer", row, helpBody{}, 400},
		{"another answer", row, helpBody{"answer": "maybe"}, 400},
		{"no body", row, nil, 400},
	} {
		if w := v.vol(t, "POST", helpVolAnswer, c.id, "", c.body, v.memberTok); w.Code != c.code {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body.String())
		}
	}
	// A row of another patch is not found here, even by its own admin.
	if w := v.volOn(t, "POST", helpVolAnswer, "elsewhere", row, "", helpBody{"answer": "approve"}, v.elsewhereTok); w.Code != http.StatusNotFound {
		t.Errorf("another patch's row: %d", w.Code)
	}
}

// Declining an approved area is how a coordinator ends somebody's
// volunteering there, and the person is told which.
func TestDecliningAnApprovedAreaEndsItAndSaysSo(t *testing.T) {
	v := newVolRig(t)
	handler.SetNotifier(notifications.NewNotifier(v.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	person, tok := createTestUser(t, v.db, "nbasker", "member")
	v.askOK(t, tok, v.ask(v.southeast))
	row := v.areaRow(t, person.ID, v.southeast)

	v.answer(t, row, "approve", v.memberTok)
	if got := countNotifications(t, v.db, person.ID, notifications.HelpVolunteerAnswered, 1); got != 1 {
		t.Fatalf("approved: %d notifications", got)
	}
	var title, body string
	if err := v.db.QueryRow(`SELECT title, body FROM notifications WHERE user_id = ? AND type = ?`, person.ID, notifications.HelpVolunteerAnswered).Scan(&title, &body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "Snow in Southeast") || !strings.Contains(body, "You're now a member of Room") {
		t.Errorf("approval: %q %q", title, body)
	}

	if code, item := v.answer(t, row, "decline", v.memberTok); code != http.StatusOK || item["status"] != "declined" {
		t.Fatalf("declining an approved area: %d %v", code, item)
	}
	if got := countNotifications(t, v.db, person.ID, notifications.HelpVolunteerAnswered, 2); got != 2 {
		t.Fatalf("declined: %d notifications", got)
	}
	if err := v.db.QueryRow(`SELECT body FROM notifications WHERE user_id = ? AND type = ? ORDER BY id DESC LIMIT 1`, person.ID, notifications.HelpVolunteerAnswered).Scan(&body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "ended your volunteering for Snow in Southeast") {
		t.Errorf("ending: %q", body)
	}
	// Still a member: the no is to volunteering, never to the membership.
	if role, status := v.membership(t, person.ID); role != "member" || status != "active" {
		t.Errorf("after the no: %s/%s", role, status)
	}
}

// The coordinators who cover a newly waiting area hear of it once each, and
// the patch's admins only where nobody covers it. Nobody hears the answers.
func TestAnAskReachesWhoeverCoversItsAreas(t *testing.T) {
	v := newVolRig(t)
	handler.SetNotifier(notifications.NewNotifier(v.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	all, _ := createTestUser(t, v.db, "nbcoordall", "member")
	createTestMembership(t, v.db, all.ID, v.nodeID, "member", "active")
	v.grant(t, v.kindID,
		helpBody{"user_id": v.memberID, "all_areas": false, "area_ids": []string{v.southeast}},
		helpBody{"user_id": v.otherID, "all_areas": false, "area_ids": []string{v.westEnd}},
		helpBody{"user_id": all.ID, "all_areas": true})

	asker, askerTok := createTestUser(t, v.db, "nbasker", "member")
	v.askOK(t, askerTok, helpBody{"area_ids": []string{v.southeast, v.westEnd}, "answers": []helpBody{
		{"question_id": v.q2, "answer": "SECRET-ANSWER"}}})

	if got := countNotifications(t, v.db, all.ID, notifications.HelpVolunteerAsked, 1); got != 1 {
		t.Errorf("the coordinator of every area hears once for two areas: %d", got)
	}
	if got := countNotifications(t, v.db, v.memberID, notifications.HelpVolunteerAsked, 1); got != 1 {
		t.Errorf("Southeast's coordinator: %d", got)
	}
	if got := countNotifications(t, v.db, v.otherID, notifications.HelpVolunteerAsked, 1); got != 1 {
		t.Errorf("West End's coordinator: %d", got)
	}
	for _, uid := range []string{v.adminID, v.followerID, asker.ID} {
		if got := countNotifications(t, v.db, uid, notifications.HelpVolunteerAsked, 0); got != 0 {
			t.Errorf("%s heard of an ask that has coordinators: %d", uid, got)
		}
	}
	var title, body, link string
	if err := v.db.QueryRow(`SELECT title, body, link FROM notifications WHERE user_id = ? AND type = ?`, all.ID, notifications.HelpVolunteerAsked).Scan(&title, &body, &link); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "Southeast and West End") || !strings.Contains(title, "nbasker") || link != "/patches/room/lend-a-hand/volunteers" {
		t.Errorf("the ask: %q %q %q", title, body, link)
	}
	if n := v.count(t, `SELECT COUNT(*) FROM notifications WHERE body LIKE '%SECRET%' OR title LIKE '%SECRET%'`); n != 0 {
		t.Errorf("%d notifications carry an answer", n)
	}

	// Asking again for the same areas is nothing new.
	v.askOK(t, askerTok, helpBody{"area_ids": []string{v.southeast, v.westEnd}, "answers": []helpBody{{"question_id": v.q2, "answer": "x"}}})
	if got := countNotifications(t, v.db, all.ID, notifications.HelpVolunteerAsked, 0); got != 1 {
		t.Errorf("an ask that waits already rang again: %d", got)
	}

	// Where nobody covers the area, the patch's admins hear instead.
	v.grant(t, v.kindID)
	_, tok2 := createTestUser(t, v.db, "nbasker2", "member")
	v.askOK(t, tok2, v.ask(v.westEnd))
	if got := countNotifications(t, v.db, v.adminID, notifications.HelpVolunteerAsked, 1); got != 1 {
		t.Errorf("the admin hears an ask nobody covers: %d", got)
	}
}

// The answer is the person's own news, so a patch quieted to nothing still
// delivers it, and a block does not hold it back.
func TestTheAnswerReachesAPersonWhoQuietedThePatch(t *testing.T) {
	v := newVolRig(t)
	handler.SetNotifier(notifications.NewNotifier(v.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	v.askOK(t, v.followerTok, v.ask(v.southeast))
	if err := notifications.SetPatchLevel(v.db, v.followerID, v.nodeID, notifications.PatchLevelNothing); err != nil {
		t.Fatal(err)
	}
	mustExec(t, v.db, `INSERT INTO blocked_people (blocker_id, blocked_id) VALUES (?, ?)`, v.followerID, v.memberID)
	v.answer(t, v.areaRow(t, v.followerID, v.southeast), "approve", v.memberTok)
	if got := countNotifications(t, v.db, v.followerID, notifications.HelpVolunteerAnswered, 1); got != 1 {
		t.Errorf("the answer to their own ask: %d", got)
	}
}

// The list is paged, filtered by status and kind, and shows each caller only
// the areas they cover.
func TestTheVolunteersListIsPagedAndCovered(t *testing.T) {
	v := newVolRig(t)
	var ids []string
	for _, name := range []string{"nba", "nbb", "nbc"} {
		u, tok := createTestUser(t, v.db, name, "member")
		v.askOK(t, tok, v.ask(v.southeast))
		ids = append(ids, v.areaRow(t, u.ID, v.southeast))
	}
	// The list runs oldest ask first; asked within the same second, in
	// row order.
	sort.Strings(ids)
	v.askOK(t, v.followerTok, v.ask(v.westEnd))
	meals := v.askingKind(t, "Meals")
	v.vol(t, "PUT", helpVolunteer, meals, "", helpBody{"area_ids": []string{v.southeast}}, v.followerTok)

	list := func(tok, query string) map[string]interface{} {
		t.Helper()
		w := v.vol(t, "GET", helpVolunteers, "", query, nil, tok)
		if w.Code != http.StatusOK {
			t.Fatalf("list %s: %d %s", query, w.Code, w.Body.String())
		}
		return decodeJSON(t, w)
	}
	page := list(v.memberTok, "?limit=2")
	items := page["items"].([]interface{})
	if len(items) != 2 || items[1].(map[string]interface{})["id"] != ids[1] || page["next_cursor"] == "" {
		t.Fatalf("first page: %v next %v", items, page["next_cursor"])
	}
	first := items[0].(map[string]interface{})
	if first["kind_name"] != "Snow" || first["area_name"] != "Southeast" || first["id"] != ids[0] ||
		first["is_member"] != false || first["paused"] != false || len(first["answers"].([]interface{})) != 2 {
		t.Errorf("an item: %v", first)
	}
	if counts := page["counts"].(map[string]interface{}); counts["pending"] != float64(3) || counts["active"] != float64(0) {
		t.Errorf("Southeast's coordinator covers three of Snow's: %v", counts)
	}
	page = list(v.memberTok, "?limit=2&after="+page["next_cursor"].(string))
	if items := page["items"].([]interface{}); len(items) != 1 || items[0].(map[string]interface{})["id"] != ids[2] || page["next_cursor"] != "" {
		t.Errorf("second page: %v", page)
	}

	// West End's coordinator sees the follower's one ask and nothing of
	// Southeast's.
	page = list(v.otherTok, "")
	if items := page["items"].([]interface{}); len(items) != 1 || items[0].(map[string]interface{})["area_name"] != "West End" {
		t.Errorf("West End: %v", items)
	}
	// The admin covers everything, Meals included, and can narrow by kind.
	if n := len(list(v.adminTok, "")["items"].([]interface{})); n != 5 {
		t.Errorf("the admin covers all five: %d", n)
	}
	if n := len(list(v.adminTok, "?kind="+meals)["items"].([]interface{})); n != 1 {
		t.Errorf("narrowed to Meals: %d", n)
	}

	v.answer(t, ids[0], "approve", v.memberTok)
	page = list(v.memberTok, "?status=active")
	if items := page["items"].([]interface{}); len(items) != 1 || items[0].(map[string]interface{})["is_member"] != true {
		t.Errorf("active: %v", items)
	}
	if counts := page["counts"].(map[string]interface{}); counts["pending"] != float64(2) || counts["active"] != float64(1) {
		t.Errorf("counts after one yes: %v", counts)
	}
	if w := v.vol(t, "GET", helpVolunteers, "", "?status=declined", nil, v.memberTok); w.Code != http.StatusBadRequest {
		t.Errorf("status declined: %d", w.Code)
	}
}

// The name a member goes by in the patch is the one the list shows.
func TestTheListNamesAMemberAsThePatchKnowsThem(t *testing.T) {
	v := newVolRig(t)
	mustExec(t, v.db, `UPDATE memberships SET patch_name = 'Shovel Sam' WHERE user_id = ? AND node_id = ?`, v.otherID, v.nodeID)
	v.askOK(t, v.otherTok, v.ask(v.southeast))
	items := decodeJSON(t, v.vol(t, "GET", helpVolunteers, "", "", nil, v.memberTok))["items"].([]interface{})
	if len(items) != 1 || items[0].(map[string]interface{})["display_name"] != "Shovel Sam" || items[0].(map[string]interface{})["username"] != "nbother" {
		t.Errorf("the item: %v", items)
	}
}

// Volunteering ends with the membership, and only with a membership: an ask
// held by somebody who is not a member yet survives whatever happens to
// their row.
func TestVolunteeringEndsWithAMembershipAndNotBefore(t *testing.T) {
	v := newVolRig(t)
	asks := func(userID string) int {
		t.Helper()
		return v.count(t, `SELECT COUNT(*) FROM help_volunteers WHERE user_id = ?`, userID)
	}

	// A follower's waiting ask survives unfollowing, following again and a
	// write that changes nothing.
	v.askOK(t, v.followerTok, v.ask(v.southeast))
	leave := func(tok string) {
		t.Helper()
		if w := v.do(t, "POST", "/api/v1/nodes/{slug}/leave", "/api/v1/nodes/room/leave", nil, tok, handler.LeaveNode(v.db)); w.Code != http.StatusOK {
			t.Fatalf("leave: %d %s", w.Code, w.Body.String())
		}
	}
	follow := func(tok string) {
		t.Helper()
		if w := v.do(t, "POST", "/api/v1/nodes/{slug}/join", "/api/v1/nodes/room/join", map[string]string{"role": "follower"}, tok, handler.JoinNode(v.db)); w.Code >= 300 {
			t.Fatalf("follow: %d %s", w.Code, w.Body.String())
		}
	}
	leave(v.followerTok)
	follow(v.followerTok)
	mustExec(t, v.db, `UPDATE memberships SET status = status, role = role WHERE user_id = ? AND node_id = ?`, v.followerID, v.nodeID)
	if asks(v.followerID) != 1 {
		t.Error("a follower's ask went with a write to their follow")
	}

	// So does a stranger's, through an invitation declined and a request
	// withdrawn.
	stranger := v.strangerID(t)
	v.askOK(t, v.strangerTok, v.ask(v.westEnd))
	mid := createTestMembership(t, v.db, stranger, v.nodeID, "member", "invited")
	mustExec(t, v.db, `UPDATE memberships SET invited_by = ?, invited_at = '2026-01-01T00:00:00Z' WHERE id = ?`, v.adminID, mid)
	if w := v.do(t, "POST", "/api/v1/nodes/{slug}/invitations/decline", "/api/v1/nodes/room/invitations/decline", nil, v.strangerTok, handler.DeclineInvitation(v.db)); w.Code != http.StatusOK {
		t.Fatalf("decline: %d %s", w.Code, w.Body.String())
	}
	createTestMembership(t, v.db, stranger, v.nodeID, "member", "pending")
	if w := v.do(t, "POST", "/api/v1/nodes/{slug}/withdraw", "/api/v1/nodes/room/withdraw", nil, v.strangerTok, handler.WithdrawMembershipRequest(v.db)); w.Code != http.StatusOK {
		t.Fatalf("withdraw: %d %s", w.Code, w.Body.String())
	}
	if asks(stranger) != 1 {
		t.Error("a stranger's ask went with an invitation or a request")
	}

	// A member's goes when they stop being one, by every way out.
	for name, end := range map[string]func(uid string){
		"leaving": func(uid string) {
			mustExec(t, v.db, `UPDATE memberships SET status = 'left' WHERE user_id = ? AND node_id = ?`, uid, v.nodeID)
		},
		"a ban": func(uid string) {
			mustExec(t, v.db, `UPDATE memberships SET status = 'banned' WHERE user_id = ? AND node_id = ?`, uid, v.nodeID)
		},
		"demotion to follower": func(uid string) {
			mustExec(t, v.db, `UPDATE memberships SET role = 'follower' WHERE user_id = ? AND node_id = ?`, uid, v.nodeID)
		},
		"the row deleted": func(uid string) {
			mustExec(t, v.db, `DELETE FROM memberships WHERE user_id = ? AND node_id = ?`, uid, v.nodeID)
		},
	} {
		u, tok := createTestUser(t, v.db, "nbm-"+strings.ReplaceAll(name, " ", ""), "member")
		createTestMembership(t, v.db, u.ID, v.nodeID, "member", "active")
		v.askOK(t, tok, v.ask(v.southeast))
		// The same person's ask in another patch is not this one's.
		createTestMembership(t, v.db, u.ID, v.elsewhereNodeID, "member", "active")
		mustExec(t, v.db, `INSERT OR IGNORE INTO help_kinds (id, node_id, name, created_at, updated_at) VALUES ('ek', ?, 'Meals', 'x', 'x')`, v.elsewhereNodeID)
		mustExec(t, v.db, `INSERT INTO help_volunteers (id, kind_id, user_id) VALUES (?, 'ek', ?)`, "ev-"+u.ID, u.ID)
		end(u.ID)
		if n := v.count(t, `SELECT COUNT(*) FROM help_volunteers WHERE user_id = ? AND kind_id = ?`, u.ID, v.kindID); n != 0 {
			t.Errorf("%s: the ask outlived the membership", name)
		}
		if n := v.count(t, `SELECT COUNT(*) FROM help_volunteer_areas va JOIN help_volunteers hv ON hv.id = va.volunteer_id WHERE hv.user_id = ? AND hv.kind_id = ?`, u.ID, v.kindID); n != 0 {
			t.Errorf("%s: the ask's areas outlived it", name)
		}
		if n := v.count(t, `SELECT COUNT(*) FROM help_volunteers WHERE user_id = ? AND kind_id = 'ek'`, u.ID); n != 1 {
			t.Errorf("%s: the ask in another patch went too", name)
		}
	}
	// A promotion is not a way out.
	v.askOK(t, v.otherTok, v.ask(v.westEnd))
	mustExec(t, v.db, `UPDATE memberships SET role = 'admin' WHERE user_id = ? AND node_id = ?`, v.otherID, v.nodeID)
	if asks(v.otherID) != 1 {
		t.Error("a promotion ended volunteering")
	}
}

// An interim ban is not an ending yet: the ask is kept while the members
// vote, because a vote that does not carry puts the person "back as you
// were", and it ends when the vote carries.
func TestAnInterimBanKeepsVolunteeringUnlessTheVoteCarries(t *testing.T) {
	const at = "2026-01-01T00:00:00Z"
	asks := func(t *testing.T, rig adminDecidesRig) int {
		t.Helper()
		var n int
		if err := rig.db.QueryRow(`SELECT COUNT(*) FROM help_volunteer_areas va JOIN help_volunteers v ON v.id = va.volunteer_id WHERE v.user_id = ?`, rig.memberID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	held := func(t *testing.T, slug string, extra map[string]any) (adminDecidesRig, string) {
		t.Helper()
		rig := newTemplateRig(t, "casual", slug)
		mustExec(t, rig.db, `INSERT INTO help_kinds (id, node_id, name, created_at, updated_at) VALUES ('kind-'||?, ?, 'Snow', ?, ?)`,
			slug, rig.nodeID, at, at)
		mustExec(t, rig.db, `INSERT INTO help_volunteers (id, kind_id, user_id) VALUES ('vol-'||?, 'kind-'||?, ?)`, slug, slug, rig.memberID)
		mustExec(t, rig.db, `INSERT INTO help_volunteer_areas (id, volunteer_id, status, asked_at, answered_by, answered_at) VALUES ('va-'||?, 'vol-'||?, 'active', ?, ?, ?)`,
			slug, slug, at, rig.adminID, at)
		body := map[string]any{"interim_ban": true}
		for k, v := range extra {
			body[k] = v
		}
		code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, body)
		if code != http.StatusCreated {
			t.Fatalf("interim ban: %d %s", code, id)
		}
		if _, status, _ := standing(t, rig.db, rig.nodeID, rig.memberID); status != "banned" {
			t.Fatalf("the interim ban did not take effect: %q", status)
		}
		if n := asks(t, rig); n != 1 {
			t.Fatalf("held out while the members vote, the person's ask has %d areas, want 1", n)
		}
		return rig, id
	}

	t.Run("the vote fails", func(t *testing.T) {
		rig, id := held(t, "hvb-fail", nil)
		voteOn(t, rig.db, id, rig.member2Tok, "reject")
		settle(t, rig.db, id)
		if n := asks(t, rig); n != 1 {
			t.Errorf("back as they were, with %d approved areas, want 1", n)
		}
	})
	t.Run("the vote carries a removal", func(t *testing.T) {
		rig, id := held(t, "hvb-remove", nil)
		voteOn(t, rig.db, id, rig.adminTok, "approve")
		voteOn(t, rig.db, id, rig.member2Tok, "approve")
		settle(t, rig.db, id)
		if n := asks(t, rig); n != 0 {
			t.Errorf("removed by the vote, the person still volunteers in %d areas", n)
		}
	})
	t.Run("the vote carries a ban", func(t *testing.T) {
		rig, id := held(t, "hvb-ban", map[string]any{"removal": "ban", "ban_days": 30})
		voteOn(t, rig.db, id, rig.adminTok, "approve")
		voteOn(t, rig.db, id, rig.member2Tok, "approve")
		settle(t, rig.db, id)
		if n := asks(t, rig); n != 0 {
			t.Errorf("banned by the vote, the person still volunteers in %d areas", n)
		}
	})
}

// Deleting an account takes the person's own asks and keeps the answers
// they gave as a coordinator.
func TestAccountDeletionTakesAPersonsAsksAndKeepsTheirAnswers(t *testing.T) {
	v := newVolRig(t)
	v.askOK(t, v.followerTok, v.ask(v.southeast))
	v.askOK(t, v.otherTok, v.ask(v.southeast))
	theirs := v.areaRow(t, v.otherID, v.southeast)
	v.answer(t, theirs, "approve", v.memberTok)
	// The coordinator's own ask, too.
	v.askOK(t, v.memberTok, v.ask(v.westEnd))

	if w := deleteMe(t, v.db, v.memberTok, "nbmember"); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	if n := v.count(t, `SELECT COUNT(*) FROM help_volunteers WHERE user_id = ?`, v.memberID); n != 0 {
		t.Error("a deleted account still asks to volunteer")
	}
	var answeredBy string
	if err := v.db.QueryRow(`SELECT answered_by FROM help_volunteer_areas WHERE id = ?`, theirs).Scan(&answeredBy); err != nil || answeredBy != v.memberID {
		t.Errorf("the answer they gave names the tombstone: %q %v", answeredBy, err)
	}

	// A follower's ask is no membership, so only the purge takes it.
	for _, q := range handler.DeletionPurgeStatements() {
		if _, err := v.db.Exec(q, v.followerID); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if n := v.count(t, `SELECT COUNT(*) FROM help_volunteers WHERE user_id = ?`, v.followerID); n != 0 {
		t.Error("the purge left a follower's ask")
	}
	if n := v.count(t, `SELECT COUNT(*) FROM help_volunteer_answers`); n != 2 {
		t.Errorf("only the deleted people's answers go: %d left", n)
	}
}

func TestThePersonalExportCarriesAPersonsOwnAsks(t *testing.T) {
	v := newVolRig(t)
	v.askOK(t, v.followerTok, v.ask(v.southeast, v.westEnd))
	v.askOK(t, v.otherTok, v.ask(v.southeast))
	v.answer(t, v.areaRow(t, v.followerID, v.southeast), "approve", v.memberTok)

	doc := decodeJSON(t, requestExport(t, v.db, v.followerTok))
	asks := exportSection(t, doc, "help_volunteering")
	if len(asks) != 1 || asks[0].(map[string]interface{})["kind_name"] != "Snow" || asks[0].(map[string]interface{})["node_slug"] != "room" {
		t.Errorf("asks: %v", asks)
	}
	areas := exportSection(t, doc, "help_volunteer_areas")
	if len(areas) != 2 {
		t.Fatalf("areas: %v", areas)
	}
	statuses := map[interface{}]interface{}{}
	for _, a := range areas {
		m := a.(map[string]interface{})
		statuses[m["area_name"]] = m["status"]
		if _, has := m["answered_by"]; has {
			t.Error("who answered is the coordinator's act")
		}
	}
	if statuses["Southeast"] != "active" || statuses["West End"] != "pending" {
		t.Errorf("per-area status: %v", statuses)
	}
	if answers := exportSection(t, doc, "help_volunteer_answers"); len(answers) != 2 ||
		answers[1].(map[string]interface{})["answer"] != "Weekdays before eight" {
		t.Errorf("answers: %v", answers)
	}
	// Somebody else's export carries none of it.
	doc = decodeJSON(t, requestExport(t, v.db, v.strangerTok))
	if got := exportSection(t, doc, "help_volunteering"); len(got) != 0 {
		t.Errorf("a stranger's export: %v", got)
	}
}
