package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// The moderation log
// (docs/adr/2026-12-08-a-room-can-read-what-its-admins-did-to-keep-order.md):
// the room reads what its admins did directly, nobody else reads it at all,
// and what was taken down is listed without its author or its words.

type modLog struct {
	Items []struct {
		Kind    string `json:"kind"`
		Actor   *struct{ Name, Username string }
		Subject *struct{ Name, Username string }
		Ended   bool                        `json:"ended"`
		Until   string                      `json:"banned_until"`
		Notice  string                      `json:"notice_id"`
		Prop    *struct{ ID, Title string } `json:"proposal"`
	} `json:"items"`
	Next     string `json:"next_cursor"`
	Earliest string `json:"earliest_at"`
}

func readModLog(t *testing.T, rig adminDecidesRig, token, query string) (int, modLog, string) {
	t.Helper()
	r := authedRequest("GET", "/api/v1/nodes/"+rig.slug+"/moderation-log"+query, nil, token)
	// AuthOptional, as the route mounts it: a signed-out reader is a 404 like
	// everyone else outside the room, not a 401 that says there is a room.
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/nodes/{slug}/moderation-log", middleware.AuthOptional(rig.db, handler.ModerationLog(rig.db)))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	var out modLog
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
	}
	return w.Code, out, w.Body.String()
}

func TestModerationLogIsTheRoomsAndNobodyElses(t *testing.T) {
	rig := newTemplateRig(t, "minimal", "modlog-room")
	follower, followerTok := createTestUser(t, rig.db, "modlog_follower", "member")
	createTestMembership(t, rig.db, follower.ID, rig.nodeID, "follower", "active")
	_, strangerTok := createTestUser(t, rig.db, "modlog_stranger", "member")

	cases := []struct {
		name, token string
		want        int
	}{
		{"signed out", "", http.StatusNotFound},
		{"signed-in stranger", strangerTok, http.StatusNotFound},
		{"follower", followerTok, http.StatusNotFound},
		{"instance admin with no role here", rig.instanceTok, http.StatusNotFound},
		{"member", rig.memberTok, http.StatusOK},
		{"patch admin", rig.adminTok, http.StatusOK},
	}
	for _, c := range cases {
		if code, _, body := readModLog(t, rig, c.token, ""); code != c.want {
			t.Errorf("%s: want %d, got %d: %s", c.name, c.want, code, body)
		}
	}
}

func TestModerationLogListsTheAdminsActsAndNotTheAuthors(t *testing.T) {
	rig := newTemplateRig(t, "minimal", "modlog")
	db := rig.db
	do := func(method, pattern, path, token string, body any, h http.HandlerFunc) map[string]any {
		t.Helper()
		w := serveMux(t, db, method, pattern, h, authedRequest(method, path, body, token))
		if w.Code >= 300 {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return m
	}
	post := func(token, title string) string {
		m := do("POST", "/api/v1/nodes/{slug}/notices", "/api/v1/nodes/"+rig.slug+"/notices", token,
			map[string]any{"title": title, "body": "secret words"}, handler.CreateNotice(db))
		return m["id"].(string)
	}

	// An author taking down their own notice is not moderation.
	own := post(rig.memberTok, "Mine")
	do("DELETE", "/api/v1/notices/{id}", "/api/v1/notices/"+own, rig.memberTok, nil, handler.DeleteNotice(db))

	// An admin taking down somebody else's is.
	theirs := post(rig.member2Tok, "Theirs")
	do("DELETE", "/api/v1/notices/{id}", "/api/v1/notices/"+theirs, rig.adminTok, nil, handler.DeleteNotice(db))

	// A reply taken down, and replies closed on somebody else's notice.
	kept := post(rig.memberTok, "Kept")
	rep := do("POST", "/api/v1/notices/{id}/replies", "/api/v1/notices/"+kept+"/replies", rig.member2Tok,
		map[string]any{"body": "rude reply"}, handler.CreateReply(db))["id"].(string)
	do("DELETE", "/api/v1/replies/{id}", "/api/v1/replies/"+rep, rig.adminTok, nil, handler.DeleteReply(db))
	do("PATCH", "/api/v1/notices/{id}", "/api/v1/notices/"+kept, rig.adminTok,
		map[string]any{"replies_open": false}, handler.UpdateNotice(db))
	// Closing replies on your own notice is not.
	do("PATCH", "/api/v1/notices/{id}", "/api/v1/notices/"+kept, rig.memberTok,
		map[string]any{"replies_open": true}, handler.UpdateNotice(db))
	do("PATCH", "/api/v1/notices/{id}", "/api/v1/notices/"+kept, rig.memberTok,
		map[string]any{"replies_open": false}, handler.UpdateNotice(db))

	// A comment an admin removes, and one its author removes.
	prop := createTestProposal(t, db, rig.nodeID, rig.adminID)
	comment := func(token string) string {
		return do("POST", "/api/v1/proposals/{id}/comments", "/api/v1/proposals/"+prop+"/comments", token,
			map[string]any{"body": "a comment"}, handler.CreateComment(db))["id"].(string)
	}
	c1 := comment(rig.member2Tok)
	do("DELETE", "/api/v1/comments/{id}", "/api/v1/comments/"+c1, rig.adminTok, nil, handler.DeleteComment(db))
	c2 := comment(rig.member2Tok)
	do("DELETE", "/api/v1/comments/{id}", "/api/v1/comments/"+c2, rig.member2Tok, nil, handler.DeleteComment(db))

	// A ban that runs out and is swept, then a removal of a person who has
	// since deleted their account.
	until := time.Now().UTC().AddDate(0, 0, 10).Format("2006-01-02")
	if code, body := updateMember(t, db, rig.slug, rig.member2ID, rig.adminTok,
		map[string]any{"status": "banned", "banned_until": until}); code != http.StatusOK {
		t.Fatalf("ban: %d %s", code, body)
	}
	if _, err := db.Exec(`UPDATE memberships SET banned_until = '2000-01-01T00:00:00.000Z' WHERE user_id = ? AND node_id = ?`, rig.member2ID, rig.nodeID); err != nil {
		t.Fatal(err)
	}
	handler.LiftEndedBans(db)
	gone, _ := createTestUser(t, db, "modlog_gone", "member")
	createTestMembership(t, db, gone.ID, rig.nodeID, "member", "active")
	if code, body := updateMember(t, db, rig.slug, gone.ID, rig.adminTok, map[string]any{"status": "removed"}); code != http.StatusOK {
		t.Fatalf("remove: %d %s", code, body)
	}
	// What account deletion does to the rows this reads: the membership is
	// deleted and the user becomes a tombstone.
	if _, err := db.Exec(`DELETE FROM memberships WHERE user_id = ?`, gone.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE users SET deleted_at = '2026-12-08T00:00:00.000Z' WHERE id = ?`, gone.ID); err != nil {
		t.Fatal(err)
	}

	// Another patch's acts never show here.
	elsewhere := createTestNode(t, db, rig.adminID, "Elsewhere", "modlog-elsewhere", "open")
	createTestMembership(t, db, rig.adminID, elsewhere, "admin", "active")
	createTestMembership(t, db, rig.memberID, elsewhere, "member", "active")
	if _, err := db.Exec(`UPDATE nodes SET governance_config = (SELECT governance_config FROM nodes WHERE id = ?) WHERE id = ?`, rig.nodeID, elsewhere); err != nil {
		t.Logf("copy governance: %v", err)
	}
	updateMember(t, db, "modlog-elsewhere", rig.memberID, rig.adminTok, map[string]any{"status": "removed"})

	code, log, body := readModLog(t, rig, rig.memberTok, "")
	if code != http.StatusOK {
		t.Fatalf("read: %d %s", code, body)
	}
	if strings.Contains(body, "secret words") || strings.Contains(body, "rude reply") || strings.Contains(body, "a comment") {
		t.Errorf("the log must never carry what was taken down: %s", body)
	}
	if strings.Contains(body, rig.member2ID) {
		// member2 authored every deleted thing; the only place they may be
		// named is the ban, and that is by name, never by id.
		t.Errorf("the log should not carry author ids: %s", body)
	}
	var kinds []string
	for _, e := range log.Items {
		kinds = append(kinds, e.Kind)
	}
	want := []string{"removed", "ban_ended", "banned", "comment_removed", "replies_closed", "reply_removed", "notice_removed"}
	if strings.Join(kinds, ",") != strings.Join(want, ",") {
		t.Fatalf("kinds, newest first:\n got %v\nwant %v", kinds, want)
	}
	removed, ended, banned, cmt := log.Items[0], log.Items[1], log.Items[2], log.Items[3]
	if removed.Subject == nil || removed.Subject.Name != "Deleted account" || removed.Subject.Username != "" {
		t.Errorf("a removed person who deleted their account reads as Deleted account: %+v", removed.Subject)
	}
	if removed.Actor == nil || removed.Actor.Username != "modlog_admin" {
		t.Errorf("a removal names the admin who acted: %+v", removed.Actor)
	}
	if ended.Actor != nil || ended.Subject == nil || ended.Subject.Username != "modlog_member2" {
		t.Errorf("a swept ban is the clock's, about the person: %+v %+v", ended.Actor, ended.Subject)
	}
	if !banned.Ended || banned.Until == "" {
		t.Errorf("a ban the sweep lifted reads as ended, with its end: %+v", banned)
	}
	if cmt.Subject != nil || cmt.Prop == nil || cmt.Prop.ID != prop {
		t.Errorf("a removed comment names no author and links its proposal: %+v", cmt)
	}
	for _, e := range log.Items[3:] {
		if e.Subject != nil {
			t.Errorf("%s should not name anybody it was about: %+v", e.Kind, e.Subject)
		}
	}
	if log.Items[4].Notice != kept {
		t.Errorf("replies closed should point at the notice: %+v", log.Items[4])
	}
	if log.Earliest == "" {
		t.Error("the log states its earliest entry")
	}

	// Paged like every other list.
	_, page1, _ := readModLog(t, rig, rig.memberTok, "?limit=3")
	if len(page1.Items) != 3 || page1.Next == "" {
		t.Fatalf("first page: %d items, next %q", len(page1.Items), page1.Next)
	}
	_, page2, _ := readModLog(t, rig, rig.memberTok, "?limit=3&after="+page1.Next)
	if len(page2.Items) != 3 || page2.Items[0].Kind != "comment_removed" {
		t.Errorf("second page should pick up where the first stopped: %+v", page2.Items)
	}
	if page2.Earliest != log.Earliest || page1.Earliest != log.Earliest {
		t.Errorf("every page states the whole log's earliest entry: %q, %q, want %q", page1.Earliest, page2.Earliest, log.Earliest)
	}
}

func TestModerationLogLinksAVoteRatherThanRepeatingIt(t *testing.T) {
	rig := newTemplateRig(t, "casual", "modlog-vote")
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, nil)
	if code != http.StatusCreated {
		t.Fatalf("propose removal: %d", code)
	}
	voteOn(t, rig.db, id, rig.adminTok, "approve")
	voteOn(t, rig.db, id, rig.member2Tok, "approve")
	settle(t, rig.db, id)

	_, log, body := readModLog(t, rig, rig.member2Tok, "")
	if len(log.Items) == 0 {
		t.Fatalf("a carried removal should be listed: %s", body)
	}
	e := log.Items[0]
	if e.Kind != "removed" || e.Actor != nil || e.Prop == nil || e.Prop.ID != id {
		t.Errorf("a removal the members carried links its proposal and names no admin: %+v", e)
	}
}

// An instance admin who acts while holding no admin role in the patch is
// listed as an instance admin and never named (docs/adr/023): the entry stays,
// the identity does not, in the payload as well as on the page. One who also
// administers the patch is named like any patch admin. The capacity is the
// one recorded when the act was written.
func TestModerationLogNeverNamesAnInstanceAdminFromOutside(t *testing.T) {
	rig := newTemplateRig(t, "minimal", "modlog-steward")
	db := rig.db
	do := func(method, pattern, path, token string, body any, h http.HandlerFunc) map[string]any {
		t.Helper()
		w := serveMux(t, db, method, pattern, h, authedRequest(method, path, body, token))
		if w.Code >= 300 {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return m
	}
	prop := createTestProposal(t, db, rig.nodeID, rig.adminID)
	comment := func(token string) string {
		return do("POST", "/api/v1/proposals/{id}/comments", "/api/v1/proposals/"+prop+"/comments", token,
			map[string]any{"body": "a comment"}, handler.CreateComment(db))["id"].(string)
	}

	// 1. The escalated report's remove_content.
	reported := comment(rig.member2Tok)
	rep := do("POST", "/api/v1/reports", "/api/v1/reports", rig.memberTok,
		map[string]any{"entity_type": "comment", "entity_id": reported, "reason": "harassment"}, handler.CreateReport(db))["id"].(string)
	if _, err := db.Exec(`UPDATE content_reports SET escalated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, rep); err != nil {
		t.Fatal(err)
	}
	do("PATCH", "/api/v1/admin/reports/{id}", "/api/v1/admin/reports/"+rep, rig.instanceTok,
		map[string]any{"action": "remove_content"}, handler.UpdateReport(db))

	// 2. DeleteComment.
	c := comment(rig.member2Tok)
	do("DELETE", "/api/v1/comments/{id}", "/api/v1/comments/"+c, rig.instanceTok, nil, handler.DeleteComment(db))

	// 3. The reinstate branch of UpdateMember, on a ban a patch admin placed.
	if code, body := updateMember(t, db, rig.slug, rig.member2ID, rig.adminTok, map[string]any{"status": "banned"}); code != http.StatusOK {
		t.Fatalf("ban: %d %s", code, body)
	}
	if code, body := updateMember(t, db, rig.slug, rig.member2ID, rig.instanceTok, map[string]any{"status": "left"}); code != http.StatusOK {
		t.Fatalf("reinstate by an instance admin: %d %s", code, body)
	}

	// An instance admin who also administers the patch is a patch admin here.
	steward, stewardTok := createTestUser(t, db, "modlog_steward_admin", "admin")
	createTestMembership(t, db, steward.ID, rig.nodeID, "admin", "active")
	c2 := comment(rig.memberTok)
	do("DELETE", "/api/v1/comments/{id}", "/api/v1/comments/"+c2, stewardTok, nil, handler.DeleteComment(db))

	code, log, body := readModLog(t, rig, rig.memberTok, "")
	if code != http.StatusOK {
		t.Fatalf("read: %d %s", code, body)
	}
	var raw struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		t.Fatal(err)
	}
	want := []string{"comment_removed", "ban_lifted", "banned", "comment_removed", "comment_removed"}
	if len(raw.Items) != len(want) {
		t.Fatalf("want %d entries, got %d: %s", len(want), len(raw.Items), body)
	}
	for i, k := range want {
		if raw.Items[i]["kind"] != k {
			t.Fatalf("entry %d: want %s, got %v (%s)", i, k, raw.Items[i]["kind"], body)
		}
	}
	// Newest first: the dual-role steward, the reinstate, the patch admin's
	// ban, then DeleteComment and the escalated report by the outsider.
	if a := log.Items[0].Actor; a == nil || a.Username != "modlog_steward_admin" || raw.Items[0]["by_instance_admin"] != nil {
		t.Errorf("an instance admin holding the patch's admin role is named as a patch admin: %v", raw.Items[0])
	}
	if a := log.Items[2].Actor; a == nil || a.Username != "modlog-steward_admin" {
		t.Errorf("a patch admin's ban still names them: %v", raw.Items[2])
	}
	for _, i := range []int{1, 3, 4} {
		e := raw.Items[i]
		if e["by_instance_admin"] != true || e["actor"] != nil {
			t.Errorf("entry %d (%v) should say an instance admin acted and name nobody: %v", i, e["kind"], e)
		}
	}
	if strings.Contains(body, "modlog-steward_instance") {
		t.Errorf("the roleless instance admin's username must not reach the payload: %s", body)
	}
}

// The log is the patch's own surface, so an admin who goes by another name
// there is listed under it, with the username still beside it.
func TestModerationLogNamesAnAdminByTheirPatchName(t *testing.T) {
	rig := newTemplateRig(t, "minimal", "modlog-names")
	db := rig.db
	if _, err := db.Exec(`UPDATE memberships SET patch_name = 'The Doorkeeper' WHERE user_id = ? AND node_id = ?`, rig.adminID, rig.nodeID); err != nil {
		t.Fatal(err)
	}
	if code, body := updateMember(t, db, rig.slug, rig.member2ID, rig.adminTok, map[string]any{"status": "removed"}); code != http.StatusOK {
		t.Fatalf("remove: %d %s", code, body)
	}
	code, log, body := readModLog(t, rig, rig.memberTok, "")
	if code != http.StatusOK || len(log.Items) != 1 {
		t.Fatalf("log: %d %s", code, body)
	}
	actor := log.Items[0].Actor
	if actor == nil || actor.Name != "The Doorkeeper" || actor.Username == "" {
		t.Fatalf("the admin is listed as %+v, want their patch name and username", actor)
	}
}
