package handler_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

func TestNoticeAndReplyReactionsAreTheRooms(t *testing.T) {
	rm := newRoom(t)
	notice := rm.post(t, rm.memberTok, map[string]interface{}{"title": "PA is broken", "replies_open": true})["id"].(string)
	reply := decodeJSON(t, rm.reply(t, rm.memberTok, notice, "I have one"))["id"].(string)
	// Reactions stay open when replies are off.
	mustExec(t, rm.db, "UPDATE notices SET replies_open = 0 WHERE id = ?", notice)
	mustExec(t, rm.db, "INSERT INTO blocked_people (blocker_id, blocked_id) VALUES (?, ?)", rm.memberID, rm.otherID)
	bells := countRows(rm.db, "SELECT COUNT(*) FROM notifications")

	for _, c := range []struct {
		kind, id    string
		add, remove http.HandlerFunc
	}{
		{"notices", notice, handler.AddNoticeReaction(rm.db), handler.RemoveNoticeReaction(rm.db)},
		{"replies", reply, handler.AddReplyReaction(rm.db), handler.RemoveReplyReaction(rm.db)},
	} {
		base := "/api/v1/" + c.kind + "/" + c.id + "/reactions"
		add := func(token, emoji string) int {
			return rm.do(t, "POST", "/api/v1/"+c.kind+"/{id}/reactions", base, map[string]string{"emoji": emoji}, token, c.add).Code
		}
		remove := func(token string) int {
			return rm.do(t, "DELETE", "/api/v1/"+c.kind+"/{id}/reactions/{emoji}", base+"/"+url.PathEscape("👍"), nil, token, c.remove).Code
		}
		for _, tok := range []string{rm.followerTok, rm.strangerTok, rm.siteAdminTok, rm.elsewhereTok} {
			if a, d := add(tok, "👍"), remove(tok); a != http.StatusNotFound || d != http.StatusNotFound {
				t.Fatalf("%s outside the room: add %d, remove %d", c.kind, a, d)
			}
		}
		if code := add(rm.memberTok, "🧵"); code != http.StatusBadRequest {
			t.Fatalf("an emoji outside the set: %d", code)
		}
		add(rm.memberTok, "👍")
		add(rm.memberTok, "👍")
		add(rm.otherTok, "👍")
	}

	count := func() (float64, bool) {
		w := rm.do(t, "GET", "/api/v1/notices/{id}/replies", "/api/v1/notices/"+notice+"/replies", nil, rm.memberTok, handler.ListReplies(rm.db))
		x := decodeJSON(t, w)["items"].([]interface{})[0].(map[string]interface{})
		r := x["reactions"].([]interface{})[0].(map[string]interface{})
		return r["count"].(float64), r["me"].(bool)
	}
	// otherID is blocked by the viewer and still counted.
	if n, me := count(); n != 2 || !me {
		t.Fatalf("count=%v me=%v", n, me)
	}
	rm.do(t, "DELETE", "/api/v1/replies/{id}/reactions/{emoji}", "/api/v1/replies/"+reply+"/reactions/"+url.PathEscape("👍"), nil, rm.memberTok, handler.RemoveReplyReaction(rm.db))
	if n, me := count(); n != 1 || me {
		t.Fatalf("after removing: count=%v me=%v", n, me)
	}

	after := countRows(rm.db, "SELECT COUNT(*) FROM notifications")
	if after != bells {
		t.Fatalf("a reaction rang a bell: %d then %d", bells, after)
	}
	// Taking the notice down takes every reaction under it.
	if _, err := rm.db.Exec("DELETE FROM notices WHERE id = ?", notice); err != nil {
		t.Fatal(err)
	}
	left := countRows(rm.db, "SELECT (SELECT COUNT(*) FROM notice_reactions) + (SELECT COUNT(*) FROM notice_reply_reactions)")
	if left != 0 {
		t.Fatalf("%d reactions outlived the notice", left)
	}
}

// A post hidden by a block carries no reaction counts to the person who
// blocked its author, on any read.
func TestAHiddenPostCarriesNoReactions(t *testing.T) {
	rm := newRoom(t)
	notice := rm.post(t, rm.otherTok, map[string]interface{}{"title": "PA is broken", "replies_open": true})["id"].(string)
	reply := decodeJSON(t, rm.reply(t, rm.otherTok, notice, "still is"))["id"].(string)
	mustExec(t, rm.db, "INSERT INTO notice_reactions (notice_id, user_id, emoji) VALUES (?, ?, '👍')", notice, rm.otherID)
	mustExec(t, rm.db, "INSERT INTO notice_reply_reactions (reply_id, user_id, emoji) VALUES (?, ?, '👍')", reply, rm.otherID)
	mustExec(t, rm.db, "UPDATE notices SET pinned_at = '2026-12-08T00:00:00Z' WHERE id = ?", notice)
	mustExec(t, rm.db, "INSERT INTO blocked_people (blocker_id, blocked_id) VALUES (?, ?)", rm.adminID, rm.otherID)

	hidden := func(where string, item interface{}) {
		x := item.(map[string]interface{})
		if r, ok := x["reactions"].([]interface{}); x["hidden_by_block"] != true || !ok || len(r) != 0 {
			t.Fatalf("%s: hidden=%v reactions=%v", where, x["hidden_by_block"], x["reactions"])
		}
	}
	get := func(pattern, path string, h http.HandlerFunc) map[string]interface{} {
		return decodeJSON(t, rm.do(t, "GET", pattern, path, nil, rm.adminTok, h))
	}
	hidden("detail", get("/api/v1/notices/{id}", "/api/v1/notices/"+notice, handler.GetNotice(rm.db))["notice"])
	hidden("replies", get("/api/v1/notices/{id}/replies", "/api/v1/notices/"+notice+"/replies", handler.ListReplies(rm.db))["items"].([]interface{})[0])
	hidden("board", get("/api/v1/nodes/{slug}/notices", "/api/v1/nodes/room/notices", handler.ListNotices(rm.db))["items"].([]interface{})[0])
	hidden("pin", decodeJSON(t, rm.do(t, "PUT", "/api/v1/notices/{id}/pin", "/api/v1/notices/"+notice+"/pin", nil, rm.adminTok, handler.PinNotice(rm.db))))
}
