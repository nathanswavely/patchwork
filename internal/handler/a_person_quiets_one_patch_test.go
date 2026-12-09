package handler_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// A person's own notification setting for one patch (issue #557).

func (rm *room) level(t *testing.T, method, token string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	h := handler.GetPatchNotificationLevel(rm.db)
	if method == "PUT" {
		h = handler.UpdatePatchNotificationLevel(rm.db)
	}
	return rm.do(t, method, "/api/v1/nodes/{slug}/notification-level", "/api/v1/nodes/"+rm.slug+"/notification-level", body, token, h)
}

func TestAnyoneInThePatchSetsTheirOwnLevelAndAFollowerIsOne(t *testing.T) {
	rm := newRoom(t)
	for name, tok := range map[string]string{"admin": rm.adminTok, "member": rm.memberTok, "follower": rm.followerTok} {
		if w := rm.level(t, "GET", tok, nil); w.Code != http.StatusOK || decodeJSON(t, w)["level"] != "everything" {
			t.Fatalf("%s: the default is everything: %d %s", name, w.Code, w.Body.String())
		}
		if w := rm.level(t, "PUT", tok, map[string]string{"level": "important"}); w.Code != http.StatusOK {
			t.Fatalf("%s: set: %d %s", name, w.Code, w.Body.String())
		}
		if w := rm.level(t, "GET", tok, nil); decodeJSON(t, w)["level"] != "important" {
			t.Errorf("%s: the level should read back", name)
		}
	}
	if w := rm.level(t, "PUT", rm.memberTok, map[string]string{"level": "loud"}); w.Code != http.StatusBadRequest {
		t.Errorf("an unknown level is a 400, got %d", w.Code)
	}
}

func TestSomeoneWithNoRelationshipHasNoLevelToSet(t *testing.T) {
	rm := newRoom(t)
	for name, tok := range map[string]string{"stranger": rm.strangerTok, "instance admin": rm.siteAdminTok} {
		if w := rm.level(t, "GET", tok, nil); w.Code != http.StatusNotFound {
			t.Errorf("%s GET: want 404, got %d", name, w.Code)
		}
		if w := rm.level(t, "PUT", tok, map[string]string{"level": "nothing"}); w.Code != http.StatusNotFound {
			t.Errorf("%s PUT: want 404, got %d", name, w.Code)
		}
	}
	var n int
	if err := rm.db.QueryRow(`SELECT COUNT(*) FROM patch_notification_levels`).Scan(&n); err != nil || n != 0 {
		t.Errorf("a refused write stores nothing: n=%d err=%v", n, err)
	}
}

func TestTheListNamesOnlyQuietedPatchesYouAreStillIn(t *testing.T) {
	rm := newRoom(t)
	list := func() []interface{} {
		w := rm.do(t, "GET", "/api/v1/users/me/patch-notification-levels", "/api/v1/users/me/patch-notification-levels", nil, rm.memberTok, handler.ListMyPatchNotificationLevels(rm.db))
		if w.Code != http.StatusOK {
			t.Fatalf("list: %d %s", w.Code, w.Body.String())
		}
		return decodeJSON(t, w)["items"].([]interface{})
	}
	if got := list(); len(got) != 0 {
		t.Fatalf("nothing quieted, nothing listed: %v", got)
	}
	rm.level(t, "PUT", rm.memberTok, map[string]string{"level": "nothing"})
	got := list()
	if len(got) != 1 {
		t.Fatalf("one quieted patch: %v", got)
	}
	row := got[0].(map[string]interface{})
	if row["node_slug"] != "room" || row["node_name"] != "Room" || row["level"] != "nothing" {
		t.Errorf("row: %v", row)
	}
	// Back to everything removes it from the list.
	rm.level(t, "PUT", rm.memberTok, map[string]string{"level": "everything"})
	if got := list(); len(got) != 0 {
		t.Errorf("everything is not listed: %v", got)
	}
	// A patch they have left is not listed, though the row is kept.
	rm.level(t, "PUT", rm.memberTok, map[string]string{"level": "nothing"})
	if _, err := rm.db.Exec(`UPDATE memberships SET status = 'left' WHERE user_id = ? AND node_id = ?`, rm.memberID, rm.nodeID); err != nil {
		t.Fatal(err)
	}
	if got := list(); len(got) != 0 {
		t.Errorf("a patch you left is not listed: %v", got)
	}
}

// The thing the setting is for, end to end: a quieted member stops hearing a
// notice the room was told about, and the member beside them still does.
func TestAQuietedMemberDoesNotHearATellMembersNotice(t *testing.T) {
	rm := newRoom(t)
	handler.SetNotifier(notifications.NewNotifier(rm.db))
	rm.level(t, "PUT", rm.memberTok, map[string]string{"level": "nothing"})
	rm.post(t, rm.adminTok, map[string]interface{}{"title": "Loud", "body": "For everyone", "tell_members": true})
	if got := countNotifications(t, rm.db, rm.memberID, "notice.posted", 0); got != 0 {
		t.Errorf("a quieted member heard notice.posted: %d", got)
	}
	if got := countNotifications(t, rm.db, rm.otherID, "notice.posted", 1); got != 1 {
		t.Errorf("the member beside them should still hear it: %d", got)
	}
}

func TestDeletingAnAccountErasesItsLevelsAndTheExportCarriesThem(t *testing.T) {
	rm := newRoom(t)
	rm.level(t, "PUT", rm.memberTok, map[string]string{"level": "important"})
	rm.level(t, "PUT", rm.otherTok, map[string]string{"level": "nothing"})

	items := exportSection(t, decodeJSON(t, requestExport(t, rm.db, rm.memberTok)), "patch_notification_levels")
	if len(items) != 1 {
		t.Fatalf("the export lists the person's own levels: %v", items)
	}
	if row := items[0].(map[string]interface{}); row["node_slug"] != "room" || row["level"] != "important" {
		t.Errorf("row: %v", row)
	}

	if w := deleteMe(t, rm.db, rm.memberTok, "nbmember"); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	var mine, all int
	if err := rm.db.QueryRow(`SELECT COUNT(*) FROM patch_notification_levels WHERE user_id = ?`, rm.memberID).Scan(&mine); err != nil {
		t.Fatal(err)
	}
	if err := rm.db.QueryRow(`SELECT COUNT(*) FROM patch_notification_levels`).Scan(&all); err != nil {
		t.Fatal(err)
	}
	if mine != 0 || all != 1 {
		t.Errorf("deletion erases the leaver's rows and nobody else's: mine=%d all=%d", mine, all)
	}
}
