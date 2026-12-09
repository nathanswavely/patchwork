package handler_test

import (
	"net/http"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

func (rm *room) pin(t *testing.T, method, token, noticeID string) int {
	t.Helper()
	h := handler.PinNotice(rm.db)
	if method == "DELETE" {
		h = handler.UnpinNotice(rm.db)
	}
	return rm.do(t, method, "/api/v1/notices/{id}/pin", "/api/v1/notices/"+noticeID+"/pin", nil, token, h).Code
}

func (rm *room) board(t *testing.T, query string) (titles []string, next string) {
	t.Helper()
	w := rm.do(t, "GET", "/api/v1/nodes/{slug}/notices", "/api/v1/nodes/"+rm.slug+"/notices"+query, nil, rm.memberTok, handler.ListNotices(rm.db))
	body := decodeJSON(t, w)
	for _, it := range body["items"].([]interface{}) {
		titles = append(titles, it.(map[string]interface{})["title"].(string))
	}
	next, _ = body["next_cursor"].(string)
	return titles, next
}

func TestPinnedNoticesLeadTheBoardAndPagingStaysWhole(t *testing.T) {
	rm := newRoom(t)
	ids := map[string]string{}
	for _, title := range []string{"a", "b", "c", "d", "e", "f"} {
		ids[title] = rm.post(t, rm.memberTok, map[string]interface{}{"title": title})["id"].(string)
	}

	if code := rm.pin(t, "PUT", rm.memberTok, ids["a"]); code != http.StatusForbidden {
		t.Fatalf("a member pinned: %d", code)
	}
	for _, tok := range []string{rm.followerTok, rm.strangerTok, rm.siteAdminTok, rm.elsewhereTok} {
		for _, method := range []string{"PUT", "DELETE"} {
			if code := rm.pin(t, method, tok, ids["a"]); code != http.StatusNotFound {
				t.Fatalf("outside the room, %s answered %d", method, code)
			}
		}
	}

	for _, title := range []string{"a", "c", "e"} {
		if code := rm.pin(t, "PUT", rm.adminTok, ids[title]); code != http.StatusOK {
			t.Fatalf("pin %s: %d", title, code)
		}
	}
	if code := rm.pin(t, "PUT", rm.adminTok, ids["b"]); code != http.StatusConflict {
		t.Fatalf("a fourth pin: %d", code)
	}
	if code := rm.pin(t, "PUT", rm.adminTok, ids["a"]); code != http.StatusOK {
		t.Fatalf("pinning a pinned notice: %d", code)
	}

	// Every notice exactly once across the pages, pins only on the first.
	seen := map[string]int{}
	titles, next := rm.board(t, "?limit=2")
	if len(titles) != 5 {
		t.Fatalf("first page: three pins and two notices, got %v", titles)
	}
	for _, title := range titles[:3] {
		if title != "a" && title != "c" && title != "e" {
			t.Fatalf("pins do not lead: %v", titles)
		}
	}
	for {
		for _, title := range titles {
			seen[title]++
		}
		if next == "" {
			break
		}
		titles, next = rm.board(t, "?limit=2&after="+next)
	}
	for title := range ids {
		if seen[title] != 1 {
			t.Fatalf("notice %s seen %d times", title, seen[title])
		}
	}

	if code := rm.pin(t, "DELETE", rm.adminTok, ids["a"]); code != http.StatusOK {
		t.Fatalf("unpin: %d", code)
	}
	var pins, unpins, bells int
	pins = countRows(rm.db, "SELECT COUNT(*) FROM audit_log WHERE action = 'notice.pin'")
	unpins = countRows(rm.db, "SELECT COUNT(*) FROM audit_log WHERE action = 'notice.unpin'")
	bells = countRows(rm.db, "SELECT COUNT(*) FROM notifications")
	if pins != 3 || unpins != 1 || bells != 0 {
		t.Fatalf("pins=%d unpins=%d notifications=%d", pins, unpins, bells)
	}
}

// A pinned notice is read through the same door as any other: the stored
// body carries a mention token, and neither the pin's own answer nor the
// board's pinned rows may send it raw.
func TestAPinnedNoticeRendersItsMentions(t *testing.T) {
	rm := newRoom(t)
	id := rm.post(t, rm.adminTok, map[string]interface{}{"title": "Keys", "body": "Thanks @nbmember for the keys"})["id"].(string)

	w := rm.do(t, "PUT", "/api/v1/notices/{id}/pin", "/api/v1/notices/"+id+"/pin", nil, rm.adminTok, handler.PinNotice(rm.db))
	if w.Code != http.StatusOK {
		t.Fatalf("pin: %d", w.Code)
	}
	if got := decodeJSON(t, w)["body"]; got != "Thanks @nbmember for the keys" {
		t.Fatalf("the pin's answer carries %q", got)
	}

	lw := rm.do(t, "GET", "/api/v1/nodes/{slug}/notices", "/api/v1/nodes/"+rm.slug+"/notices", nil, rm.memberTok, handler.ListNotices(rm.db))
	items := decodeJSON(t, lw)["items"].([]interface{})
	if len(items) != 1 {
		t.Fatalf("the board lists %d notices, want the one pin", len(items))
	}
	first := items[0].(map[string]interface{})
	if first["body"] != "Thanks @nbmember for the keys" {
		t.Fatalf("the pinned row carries %q", first["body"])
	}
	if ms, _ := first["mentions"].([]interface{}); len(ms) != 1 {
		t.Fatalf("the pinned row names %d people, want 1", len(ms))
	}
}
