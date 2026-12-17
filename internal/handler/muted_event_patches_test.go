package handler_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// A reader can mute a patch's events in the Events list
// (docs/adr/2026-12-17-a-reader-can-mute-a-patchs-events-in-the-events-list.md).

func muteCall(t *testing.T, db *database.DB, token, method, nodeID string) *httptest.ResponseRecorder {
	t.Helper()
	h := handler.MutePatchEvents(db)
	if method == "DELETE" {
		h = handler.UnmutePatchEvents(db)
	}
	r := authedRequest(method, "/api/v1/users/me/muted-patches/"+nodeID, nil, token)
	return serveMux(t, db, method, "/api/v1/users/me/muted-patches/{nodeId}", h, r)
}

func mutedRows(t *testing.T, db *database.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM muted_event_patches`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestMutingHidesAPatchFromTheWholeQuiltEventsListOnly(t *testing.T) {
	db := setupTestDB(t)
	reader, readerTok := createTestUser(t, db, "mute_reader", "member")
	owner, _ := createTestUser(t, db, "mute_owner", "member")
	_, otherTok := createTestUser(t, db, "mute_other", "member")

	loud := createTestNode(t, db, owner.ID, "Loud Patch", "mute-loud", "open")
	quiet := createTestNode(t, db, owner.ID, "Quiet Patch", "mute-quiet", "open")
	createTestMembership(t, db, owner.ID, loud, "admin", "active")
	createTestMembership(t, db, reader.ID, loud, "follower", "active")
	loudEvent := insertEvent(t, db, loud, owner.ID, "Trivia", soon(4))
	quietEvent := insertEvent(t, db, quiet, owner.ID, "Reading", soon(5))

	if w := muteCall(t, db, readerTok, "PUT", loud); w.Code != http.StatusOK {
		t.Fatalf("mute: %d %s", w.Code, w.Body.String())
	}

	list := func(token, query string) map[string]bool {
		return listScopedEventIDs(t, db, authedRequest("GET", "/api/v1/events?limit=100"+query, nil, token))
	}

	whole := list(readerTok, "")
	if whole[loudEvent] {
		t.Error("a muted patch's event must be left out of the whole-quilt list")
	}
	if !whole[quietEvent] {
		t.Error("another patch's event must stay on the list")
	}
	if list(readerTok, "&search=Tri")[loudEvent] {
		t.Error("a search inside the whole-quilt list is still narrowed by the mute")
	}
	if !list(readerTok, "&scope=my")[loudEvent] {
		t.Error("My Quilt is not narrowed by a mute")
	}
	if !list(readerTok, "&node_id="+loud)[loudEvent] {
		t.Error("a list naming the patch (node_id) is not narrowed by a mute")
	}
	if !list(readerTok, "&node_slug=mute-loud")[loudEvent] {
		t.Error("a list naming the patch (node_slug) is not narrowed by a mute")
	}
	if !list(otherTok, "")[loudEvent] {
		t.Error("a mute is one person's: somebody else still sees the event")
	}
	if !list("", "")[loudEvent] {
		t.Error("a signed-out reader still sees the event")
	}

	if w := muteCall(t, db, readerTok, "DELETE", loud); w.Code != http.StatusOK {
		t.Fatalf("unmute: %d %s", w.Code, w.Body.String())
	}
	if !list(readerTok, "")[loudEvent] {
		t.Error("unmuting brings the event back")
	}
}

func TestMuteAndUnmuteAreIdempotentAndWriteNoAuditLine(t *testing.T) {
	db := setupTestDB(t)
	reader, tok := createTestUser(t, db, "mute_idem", "member")
	owner, _ := createTestUser(t, db, "mute_idem_owner", "member")
	node := createTestNode(t, db, owner.ID, "Idem", "mute-idem", "open")

	for i := 0; i < 2; i++ {
		w := muteCall(t, db, tok, "PUT", node)
		if w.Code != http.StatusOK || decodeJSON(t, w)["status"] != "muted" {
			t.Fatalf("mute #%d: %d %s", i, w.Code, w.Body.String())
		}
	}
	if n := mutedRows(t, db); n != 1 {
		t.Errorf("muting twice should leave one row, got %d", n)
	}
	for i := 0; i < 2; i++ {
		w := muteCall(t, db, tok, "DELETE", node)
		if w.Code != http.StatusOK || decodeJSON(t, w)["status"] != "unmuted" {
			t.Fatalf("unmute #%d: %d %s", i, w.Code, w.Body.String())
		}
	}
	if n := mutedRows(t, db); n != 0 {
		t.Errorf("unmute should remove the row, got %d", n)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE user_id = ? OR action LIKE '%mute%'`, reader.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("muting writes no audit-log line, found %d", n)
	}
}

func TestMutingAnUnknownOrRemovedPatchIs404(t *testing.T) {
	db := setupTestDB(t)
	owner, tok := createTestUser(t, db, "mute_404", "member")
	gone := createTestNode(t, db, owner.ID, "Gone", "mute-gone", "open")
	if _, err := db.Exec(`UPDATE nodes SET removed_at = '2026-01-01T00:00:00.000Z' WHERE id = ?`, gone); err != nil {
		t.Fatal(err)
	}
	if w := muteCall(t, db, tok, "PUT", auth.NewUUIDv7()); w.Code != http.StatusNotFound {
		t.Errorf("unknown patch: want 404, got %d", w.Code)
	}
	if w := muteCall(t, db, tok, "PUT", gone); w.Code != http.StatusNotFound {
		t.Errorf("removed patch: want 404, got %d", w.Code)
	}
	if n := mutedRows(t, db); n != 0 {
		t.Errorf("a refused mute leaves no row, got %d", n)
	}
	r := authedRequest("PUT", "/api/v1/users/me/muted-patches/x", nil, "")
	if w := serveMux(t, db, "PUT", "/api/v1/users/me/muted-patches/{nodeId}", handler.MutePatchEvents(db), r); w.Code != http.StatusUnauthorized {
		t.Errorf("anonymous mute: want 401, got %d", w.Code)
	}
}

func TestTheMuteListIsYoursNewestFirst(t *testing.T) {
	db := setupTestDB(t)
	_, tok := createTestUser(t, db, "mute_list", "member")
	owner, otherTok := createTestUser(t, db, "mute_list_owner", "member")
	a := createTestNode(t, db, owner.ID, "Alpha", "mute-alpha", "open")
	b := createTestNode(t, db, owner.ID, "Beta", "mute-beta", "open")

	muteCall(t, db, tok, "PUT", a)
	if _, err := db.Exec(`UPDATE muted_event_patches SET created_at = '2026-01-01T00:00:00.000Z' WHERE node_id = ?`, a); err != nil {
		t.Fatal(err)
	}
	muteCall(t, db, tok, "PUT", b)

	list := func(token string) []interface{} {
		r := authedRequest("GET", "/api/v1/users/me/muted-patches", nil, token)
		w := serveMux(t, db, "GET", "/api/v1/users/me/muted-patches", handler.ListMyMutedPatches(db), r)
		if w.Code != http.StatusOK {
			t.Fatalf("list: %d %s", w.Code, w.Body.String())
		}
		return decodeJSON(t, w)["items"].([]interface{})
	}
	items := list(tok)
	if len(items) != 2 {
		t.Fatalf("want 2 muted patches, got %v", items)
	}
	first := items[0].(map[string]interface{})
	if first["node_id"] != b || first["slug"] != "mute-beta" || first["name"] != "Beta" || first["muted_at"] == "" {
		t.Errorf("newest first, with slug, name and muted_at: %v", first)
	}
	if got := list(otherTok); len(got) != 0 {
		t.Errorf("somebody else's list is empty: %v", got)
	}
}

func TestThePatchSaysWhetherTheViewerMutedItsEvents(t *testing.T) {
	db := setupTestDB(t)
	_, tok := createTestUser(t, db, "mute_view", "member")
	owner, otherTok := createTestUser(t, db, "mute_view_owner", "member")
	node := createTestNode(t, db, owner.ID, "Viewed", "mute-viewed", "open")
	muteCall(t, db, tok, "PUT", node)

	read := func(token string) interface{} {
		r := authedRequest("GET", "/api/v1/nodes/mute-viewed", nil, token)
		w := serveOptionalMux(t, db, "GET", "/api/v1/nodes/{slug}", handler.GetNode(db), r)
		if w.Code != http.StatusOK {
			t.Fatalf("get node: %d %s", w.Code, w.Body.String())
		}
		return decodeJSON(t, w)["viewer_muted_events"]
	}
	if got := read(tok); got != true {
		t.Errorf("the person who muted it: want true, got %v", got)
	}
	if got := read(otherTok); got != false {
		t.Errorf("somebody else: want false, got %v", got)
	}
	if got := read(""); got != false {
		t.Errorf("signed out: want false, got %v", got)
	}
}

func TestDeletingAnAccountErasesItsMutes(t *testing.T) {
	db := setupTestDB(t)
	_, leaverTok := createTestUser(t, db, "mute_leaver", "member")
	owner, ownerTok := createTestUser(t, db, "mute_stayer", "member")
	node := createTestNode(t, db, owner.ID, "Kept", "mute-kept", "open")
	muteCall(t, db, leaverTok, "PUT", node)
	muteCall(t, db, ownerTok, "PUT", node)

	if w := deleteMe(t, db, leaverTok, "mute_leaver"); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	if n := mutedRows(t, db); n != 1 {
		t.Errorf("the leaver's mute goes and the other person's stays, got %d rows", n)
	}
}

func TestThePersonalExportListsYourOwnMutes(t *testing.T) {
	db := setupTestDB(t)
	_, aTok := createTestUser(t, db, "mute_exp_a", "member")
	owner, bTok := createTestUser(t, db, "mute_exp_b", "member")
	node := createTestNode(t, db, owner.ID, "Exported", "mute-exported", "open")
	muteCall(t, db, aTok, "PUT", node)

	items := exportSection(t, decodeJSON(t, requestExport(t, db, aTok)), "muted_event_patches")
	if len(items) != 1 {
		t.Fatalf("the export lists the mute: %v", items)
	}
	row := items[0].(map[string]interface{})
	if row["node_id"] != node || row["slug"] != "mute-exported" || row["created_at"] == "" {
		t.Errorf("which patch and when: %v", row)
	}
	if theirs := exportSection(t, decodeJSON(t, requestExport(t, db, bTok)), "muted_event_patches"); len(theirs) != 0 {
		t.Errorf("somebody else's export carries none: %v", theirs)
	}
}
