package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// A block is the reader's, not the room's
// (docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md).

func blockCall(t *testing.T, db *database.DB, token, method, userID string) *httptest.ResponseRecorder {
	t.Helper()
	path := "/api/v1/users/me/blocked/" + userID
	h := handler.BlockPerson(db)
	if method == "DELETE" {
		h = handler.UnblockPerson(db)
	}
	r := authedRequest(method, path, nil, token)
	return serveMux(t, db, method, "/api/v1/users/me/blocked/{userId}", h, r)
}

func blockedRows(t *testing.T, db *database.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM blocked_people`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestBlockAndUnblockAreIdempotent(t *testing.T) {
	db := setupTestDB(t)
	_, a := createTestUser(t, db, "blk_a", "member")
	b, _ := createTestUser(t, db, "blk_b", "member")

	for i := 0; i < 2; i++ {
		w := blockCall(t, db, a, "PUT", b.ID)
		if w.Code != http.StatusOK || decodeJSON(t, w)["status"] != "blocked" {
			t.Fatalf("block #%d: %d %s", i, w.Code, w.Body.String())
		}
	}
	if n := blockedRows(t, db); n != 1 {
		t.Errorf("blocking twice should leave one row, got %d", n)
	}
	for i := 0; i < 2; i++ {
		w := blockCall(t, db, a, "DELETE", b.ID)
		if w.Code != http.StatusOK || decodeJSON(t, w)["status"] != "unblocked" {
			t.Fatalf("unblock #%d: %d %s", i, w.Code, w.Body.String())
		}
	}
	if n := blockedRows(t, db); n != 0 {
		t.Errorf("unblock should remove the row, got %d", n)
	}
	// Lifting a block that never existed is the same 200.
	if w := blockCall(t, db, a, "DELETE", "no-such-person"); w.Code != http.StatusOK {
		t.Errorf("unblocking nobody: want 200, got %d", w.Code)
	}
}

func TestYouCannotBlockYourselfOrNobody(t *testing.T) {
	db := setupTestDB(t)
	a, tok := createTestUser(t, db, "blk_self", "member")
	gone, _ := createTestUser(t, db, "blk_gone", "member")
	if _, err := db.Exec(`UPDATE users SET deleted_at = '2026-01-01T00:00:00.000Z' WHERE id = ?`, gone.ID); err != nil {
		t.Fatal(err)
	}

	if w := blockCall(t, db, tok, "PUT", a.ID); w.Code != http.StatusBadRequest {
		t.Errorf("blocking yourself: want 400, got %d", w.Code)
	}
	if w := blockCall(t, db, tok, "PUT", auth.NewUUIDv7()); w.Code != http.StatusNotFound {
		t.Errorf("blocking an unknown id: want 404, got %d", w.Code)
	}
	if w := blockCall(t, db, tok, "PUT", gone.ID); w.Code != http.StatusNotFound {
		t.Errorf("blocking a deleted account: want 404, got %d", w.Code)
	}
	if n := blockedRows(t, db); n != 0 {
		t.Errorf("no refused block may leave a row, got %d", n)
	}
	r := authedRequest("PUT", "/api/v1/users/me/blocked/x", nil, "")
	if w := serveMux(t, db, "PUT", "/api/v1/users/me/blocked/{userId}", handler.BlockPerson(db), r); w.Code != http.StatusUnauthorized {
		t.Errorf("anonymous block: want 401, got %d", w.Code)
	}
}

func TestTheBlockListIsYoursNewestFirstAndWritesNoAuditLine(t *testing.T) {
	db := setupTestDB(t)
	a, tok := createTestUser(t, db, "blk_list_a", "member")
	b, _ := createTestUser(t, db, "blk_list_b", "member")
	c, _ := createTestUser(t, db, "blk_list_c", "member")
	_, otherTok := createTestUser(t, db, "blk_list_other", "member")

	blockCall(t, db, tok, "PUT", b.ID)
	if _, err := db.Exec(`UPDATE blocked_people SET created_at = '2026-01-01T00:00:00.000Z' WHERE blocked_id = ?`, b.ID); err != nil {
		t.Fatal(err)
	}
	blockCall(t, db, tok, "PUT", c.ID)
	blockCall(t, db, tok, "DELETE", c.ID)
	blockCall(t, db, tok, "PUT", c.ID)

	list := func(token string) []interface{} {
		r := authedRequest("GET", "/api/v1/users/me/blocked", nil, token)
		w := serveMux(t, db, "GET", "/api/v1/users/me/blocked", handler.ListMyBlockedPeople(db), r)
		if w.Code != http.StatusOK {
			t.Fatalf("list: %d %s", w.Code, w.Body.String())
		}
		return decodeJSON(t, w)["items"].([]interface{})
	}
	items := list(tok)
	if len(items) != 2 {
		t.Fatalf("want 2 blocked people, got %v", items)
	}
	first := items[0].(map[string]interface{})
	if first["user_id"] != c.ID || first["username"] != "blk_list_c" || first["blocked_at"] == "" {
		t.Errorf("newest first, with identity and blocked_at: %v", first)
	}
	for _, k := range []string{"display_name", "avatar_url"} {
		if _, ok := first[k]; !ok {
			t.Errorf("item should carry %s: %v", k, first)
		}
	}
	if got := list(otherTok); len(got) != 0 {
		t.Errorf("somebody else's list must not show it: %v", got)
	}

	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE user_id = ?`, a.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("making or lifting a block must write no audit-log line, found %d", n)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action LIKE '%block%'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("no audit row may mention a block, found %d", n)
	}
}

// ---------------------------------------------------------------------------
// Hidden speech.

func TestABlockedAuthorsNoticeAndReplyAreHiddenFromTheBlockerOnly(t *testing.T) {
	rm := newRoom(t)
	noticeID := rm.post(t, rm.memberTok, map[string]interface{}{
		"title": "Loud title", "body": "Loud body", "image_url": "https://img.example/x.png", "image_alt": "x",
	})["id"].(string)
	rm.reply(t, rm.memberTok, noticeID, "a reply from the member")
	rm.reply(t, rm.otherTok, noticeID, "a reply from other")

	blockCall(t, rm.db, rm.adminTok, "PUT", rm.memberID)

	list := func(token string) map[string]interface{} {
		w := rm.do(t, "GET", "/api/v1/nodes/{slug}/notices", "/api/v1/nodes/room/notices", nil, token, handler.ListNotices(rm.db))
		if w.Code != http.StatusOK {
			t.Fatalf("list: %d %s", w.Code, w.Body.String())
		}
		return decodeJSON(t, w)["items"].([]interface{})[0].(map[string]interface{})
	}
	get := func(token string) map[string]interface{} {
		w := rm.do(t, "GET", "/api/v1/notices/{id}", "/api/v1/notices/"+noticeID, nil, token, handler.GetNotice(rm.db))
		return decodeJSON(t, w)["notice"].(map[string]interface{})
	}
	replies := func(token string) []interface{} {
		w := rm.do(t, "GET", "/api/v1/notices/{id}/replies", "/api/v1/notices/"+noticeID+"/replies", nil, token, handler.ListReplies(rm.db))
		return decodeJSON(t, w)["items"].([]interface{})
	}

	for name, n := range map[string]map[string]interface{}{"list": list(rm.adminTok), "detail": get(rm.adminTok)} {
		if n["hidden_by_block"] != true {
			t.Errorf("%s: blocker should see hidden_by_block: %v", name, n)
		}
		if n["title"] != "" || n["body"] != "" || n["image_url"] != "" || n["image_alt"] != "" {
			t.Errorf("%s: text and image must be withheld: %v", name, n)
		}
		if n["id"] != noticeID || n["author_id"] != rm.memberID || n["author_username"] != "nbmember" || n["created_at"] == "" {
			t.Errorf("%s: the row keeps its place and its author: %v", name, n)
		}
		if n["reply_count"].(float64) != 2 {
			t.Errorf("%s: reply_count stays: %v", name, n)
		}
	}

	rs := replies(rm.adminTok)
	if len(rs) != 2 {
		t.Fatalf("both replies come back: %v", rs)
	}
	// Same-millisecond ids are unordered, so tell the two apart by author.
	hidden, shown := rs[0].(map[string]interface{}), rs[1].(map[string]interface{})
	if hidden["author_id"] != rm.memberID {
		hidden, shown = shown, hidden
	}
	if hidden["hidden_by_block"] != true || hidden["body"] != "" || hidden["author_username"] != "nbmember" {
		t.Errorf("the blocked member's reply is hidden but keeps its author: %v", hidden)
	}
	if shown["hidden_by_block"] == true || shown["body"] != "a reply from other" {
		t.Errorf("each reply is judged on its own author: %v", shown)
	}

	// A third member, and the author, see today's response.
	for name, tok := range map[string]string{"third member": rm.otherTok, "the author": rm.memberTok} {
		if n := list(tok); n["hidden_by_block"] == true || n["title"] != "Loud title" || n["body"] != "Loud body" {
			t.Errorf("%s should see the notice: %v", name, n)
		}
		for _, r := range replies(tok) {
			if m := r.(map[string]interface{}); m["hidden_by_block"] == true || m["body"] == "" {
				t.Errorf("%s should see the replies: %v", name, m)
			}
		}
	}

	// Unblocking restores everything at once.
	blockCall(t, rm.db, rm.adminTok, "DELETE", rm.memberID)
	if n := list(rm.adminTok); n["hidden_by_block"] == true || n["title"] != "Loud title" {
		t.Errorf("unblocking should restore the notice: %v", n)
	}
}

func TestABlockedAuthorsCommentIsHiddenButItsThreadKeepsItsShape(t *testing.T) {
	db := setupTestDB(t)
	admin, adminTok := createTestUser(t, db, "cb_admin", "member")
	blocker, blockerTok := createTestUser(t, db, "cb_blocker", "member")
	loud, loudTok := createTestUser(t, db, "cb_loud", "member")
	third, thirdTok := createTestUser(t, db, "cb_third", "member")
	nodeID := createTestNode(t, db, admin.ID, "Thread", "thread", "open")
	openGovernanceRecord(t, db, nodeID)
	for _, u := range []string{admin.ID, blocker.ID, loud.ID, third.ID} {
		role := "member"
		if u == admin.ID {
			role = "admin"
		}
		createTestMembership(t, db, u, nodeID, role, "active")
	}
	proposalID := createTestProposal(t, db, nodeID, admin.ID)

	post := func(tok, body, parent string) string {
		req := map[string]interface{}{"body": body}
		if parent != "" {
			req["parent_id"] = parent
		}
		r := authedRequest("POST", "/api/v1/proposals/"+proposalID+"/comments", req, tok)
		w := serveMux(t, db, "POST", "/api/v1/proposals/{id}/comments", handler.CreateComment(db), r)
		if w.Code != http.StatusCreated {
			t.Fatalf("comment: %d %s", w.Code, w.Body.String())
		}
		created := decodeJSON(t, w)
		if created["author_username"] == "" || created["author_username"] == nil {
			t.Errorf("a created comment carries author_username: %v", created)
		}
		return created["id"].(string)
	}
	root := post(loudTok, "loud root", "")
	post(thirdTok, "third's reply under the loud root", root)
	post(loudTok, "loud reply under the admin", post(adminTok, "admin root", ""))

	// A reaction on the hidden comment stays as a count.
	if _, err := db.Exec(`INSERT INTO comment_reactions (id, comment_id, user_id, emoji) VALUES (?, ?, ?, '👍')`, auth.NewUUIDv7(), root, third.ID); err != nil {
		t.Fatal(err)
	}
	blockCall(t, db, blockerTok, "PUT", loud.ID)

	read := func(tok string) []interface{} {
		r := authedRequest("GET", "/api/v1/proposals/"+proposalID+"/comments", nil, tok)
		w := servePublicMux(t, "GET", "/api/v1/proposals/{id}/comments", handler.ListComments(db), r)
		if w.Code != http.StatusOK {
			t.Fatalf("list comments: %d %s", w.Code, w.Body.String())
		}
		return decodeJSON(t, w)["items"].([]interface{})
	}
	byBody := func(items []interface{}, id string) map[string]interface{} {
		for _, it := range items {
			if m := it.(map[string]interface{}); m["id"] == id {
				return m
			}
		}
		t.Fatalf("comment %s missing", id)
		return nil
	}

	items := read(blockerTok)
	h := byBody(items, root)
	if h["hidden_by_block"] != true || h["body"] != "" {
		t.Errorf("the loud root should be hidden for the blocker: %v", h)
	}
	if h["author_id"] != loud.ID || h["author_username"] != "cb_loud" || h["author_name"] != "cb_loud" || h["created_at"] == "" {
		t.Errorf("the hidden row keeps its author and its place: %v", h)
	}
	kids := h["replies"].([]interface{})
	if len(kids) != 1 {
		t.Fatalf("a hidden comment's child replies still come back: %v", h)
	}
	if k := kids[0].(map[string]interface{}); k["hidden_by_block"] == true || k["body"] != "third's reply under the loud root" || k["parent_id"] != root {
		t.Errorf("the child is judged on its own author and keeps its parent: %v", k)
	}
	if rx := h["reactions"].([]interface{}); len(rx) != 1 || rx[0].(map[string]interface{})["count"].(float64) != 1 {
		t.Errorf("reactions stay as counts: %v", rx)
	}
	var admin1 map[string]interface{}
	for _, it := range items {
		if m := it.(map[string]interface{}); m["author_id"] == admin.ID {
			admin1 = m
		}
	}
	if admin1["body"] != "admin root" || admin1["hidden_by_block"] == true {
		t.Errorf("an unblocked author's comment is untouched: %v", admin1)
	}
	if nested := admin1["replies"].([]interface{})[0].(map[string]interface{}); nested["hidden_by_block"] != true || nested["body"] != "" {
		t.Errorf("a blocked author's reply under someone else is hidden too: %v", nested)
	}

	// A third member and an anonymous reader get exactly today's thread.
	for name, tok := range map[string]string{"third member": thirdTok, "anonymous": ""} {
		got := byBody(read(tok), root)
		if got["body"] != "loud root" || got["hidden_by_block"] == true {
			t.Errorf("%s should read the comment: %v", name, got)
		}
	}
}

func TestAReportQueueQuotesWhatTheAdminHasBlocked(t *testing.T) {
	rm := newRoom(t)
	noticeID := rm.post(t, rm.otherTok, map[string]interface{}{"title": "Reported title", "body": "x"})["id"].(string)
	replyID := decodeJSON(t, rm.reply(t, rm.otherTok, noticeID, "reported reply"))["id"].(string)
	for _, c := range [][2]string{{"notice", noticeID}, {"reply", replyID}} {
		w := rm.do(t, "POST", "/api/v1/reports", "/api/v1/reports",
			map[string]interface{}{"entity_type": c[0], "entity_id": c[1], "reason": "harassment"}, rm.memberTok, handler.CreateReport(rm.db))
		if w.Code != http.StatusCreated {
			t.Fatalf("report: %d %s", w.Code, w.Body.String())
		}
	}
	blockCall(t, rm.db, rm.adminTok, "PUT", rm.otherID)

	r := authedRequest("GET", "/api/v1/nodes/room/reports", nil, rm.adminTok)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/nodes/{slug}/reports", middleware.AuthRequired(rm.db, middleware.RequireNodeRole(rm.db, "admin")(handler.ListPatchReports(rm.db))))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	targets := map[string]bool{}
	for _, it := range decodeJSON(t, w)["items"].([]interface{}) {
		targets[it.(map[string]interface{})["target"].(string)] = true
	}
	if !targets["Reported title"] || !targets["reported reply"] {
		t.Errorf("the queue is the job: it quotes in full whoever the admin has blocked: %v", targets)
	}
	// The same admin sees the placeholder on the board.
	bw := rm.do(t, "GET", "/api/v1/notices/{id}", "/api/v1/notices/"+noticeID, nil, rm.adminTok, handler.GetNotice(rm.db))
	if decodeJSON(t, bw)["notice"].(map[string]interface{})["hidden_by_block"] != true {
		t.Errorf("the admin still sees the placeholder on the board")
	}
}

// ---------------------------------------------------------------------------
// The invitation survives; only the page to the invitee is dropped.

func TestAnInvitationFromABlockedAdminStillExistsButDoesNotRingTheBell(t *testing.T) {
	db := setupTestDB(t)
	handler.SetNotifier(notifications.NewNotifier(db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	f := newInviteFixture(t, db, "blk-inv")
	blockCall(t, db, f.inviteeToken, "PUT", f.admin)

	if w := invite(t, db, f.slug, f.inviteeName, f.adminToken); w.Code != http.StatusCreated {
		t.Fatalf("a blocked admin's invitation is not refused (it would announce the block): %d %s", w.Code, w.Body.String())
	}
	if n := countNotifications(t, db, f.invitee, notifications.MembershipInvited, 0); n != 0 {
		t.Errorf("the bell should stay quiet, got %d", n)
	}
	r := authedRequest("GET", "/api/v1/users/me/invitations", nil, f.inviteeToken)
	w := serveMux(t, db, "GET", "/api/v1/users/me/invitations", handler.ListMyInvitations(db), r)
	if items := decodeJSON(t, w)["items"].([]interface{}); len(items) != 1 {
		t.Errorf("the invitation is still answerable from the invitee's own list: %v", items)
	}
}

// ---------------------------------------------------------------------------
// The contact card.

type cardFixture struct {
	db                                 *database.DB
	nodeSlug                           string
	owner, blocked, fellow             string
	ownerTok, blockedTok, fellowTok    string
	ownerName, blockedName, fellowName string
}

func newCardFixture(t *testing.T) *cardFixture {
	t.Helper()
	db := setupTestDB(t)
	owner, ownerTok := createTestUser(t, db, "card_owner", "member")
	blocked, blockedTok := createTestUser(t, db, "card_blocked", "member")
	fellow, fellowTok := createTestUser(t, db, "card_fellow", "member")
	nodeID := createTestNode(t, db, owner.ID, "Cards", "cards", "open")
	for _, u := range []string{owner.ID, blocked.ID, fellow.ID} {
		createTestMembership(t, db, u, nodeID, "member", "active")
	}
	itemID := auth.NewUUIDv7()
	if _, err := db.Exec(`INSERT INTO contact_items (id, user_id, kind, value, label, position) VALUES (?, ?, 'phone', '+1 717 555 0100', '', 0)`, itemID, owner.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO contact_item_shares (item_id, node_id) VALUES (?, ?)`, itemID, nodeID); err != nil {
		t.Fatal(err)
	}
	blockCall(t, db, ownerTok, "PUT", blocked.ID)
	return &cardFixture{db: db, nodeSlug: "cards", owner: owner.ID, blocked: blocked.ID, fellow: fellow.ID,
		ownerTok: ownerTok, blockedTok: blockedTok, fellowTok: fellowTok,
		ownerName: "card_owner"}
}

func TestABlockedPersonIsNotShownTheBlockersContactCard(t *testing.T) {
	f := newCardFixture(t)

	inMembers := func(tok string) []interface{} {
		r := authedRequest("GET", "/api/v1/nodes/cards/members", nil, tok)
		w := serveOptionalMux(t, f.db, "GET", "/api/v1/nodes/{slug}/members", handler.ListMembers(f.db), r)
		if w.Code != http.StatusOK {
			t.Fatalf("members: %d %s", w.Code, w.Body.String())
		}
		for _, it := range decodeJSON(t, w)["items"].([]interface{}) {
			if m := it.(map[string]interface{}); m["username"] == f.ownerName {
				c, _ := m["contact"].([]interface{})
				return c
			}
		}
		t.Fatal("owner missing from members list")
		return nil
	}
	inProfile := func(tok string) map[string]interface{} {
		r := authedRequest("GET", "/api/v1/users/"+f.ownerName, nil, tok)
		w := serveOptionalMux(t, f.db, "GET", "/api/v1/users/{username}", handler.GetUserProfile(f.db), r)
		if w.Code != http.StatusOK {
			t.Fatalf("profile: %d %s", w.Code, w.Body.String())
		}
		return decodeJSON(t, w)
	}

	if got := inMembers(f.fellowTok); len(got) != 1 {
		t.Errorf("a fellow member still sees the card in the members list: %v", got)
	}
	if got := inMembers(f.blockedTok); len(got) != 0 {
		t.Errorf("the blocked person is shown nothing in the members list: %v", got)
	}
	if got := inProfile(f.fellowTok)["contact"].([]interface{}); len(got) != 1 {
		t.Errorf("a fellow member still sees the card on the profile: %v", got)
	}
	p := inProfile(f.blockedTok)
	if got := p["contact"].([]interface{}); len(got) != 0 {
		t.Errorf("the blocked person is shown nothing on the profile: %v", got)
	}
	// Nothing else about their view changes: the profile and memberships remain.
	if p["username"] != f.ownerName || len(p["memberships"].([]interface{})) != 1 {
		t.Errorf("the rest of the profile is unchanged: %v", p)
	}
	if p["blocked_by_viewer"] != false {
		t.Errorf("the blocked person's view says nothing of the block: %v", p["blocked_by_viewer"])
	}

	// Unblocking brings the card back.
	blockCall(t, f.db, f.ownerTok, "DELETE", f.blocked)
	if got := inMembers(f.blockedTok); len(got) != 1 {
		t.Errorf("after unblocking the card is shown again: %v", got)
	}
}

func TestTheProfileSaysWhetherTheViewerBlockedThem(t *testing.T) {
	f := newCardFixture(t) // card_owner has blocked card_blocked
	read := func(tok, username string) interface{} {
		r := authedRequest("GET", "/api/v1/users/"+username, nil, tok)
		w := serveOptionalMux(t, f.db, "GET", "/api/v1/users/{username}", handler.GetUserProfile(f.db), r)
		return decodeJSON(t, w)["blocked_by_viewer"]
	}
	if got := read(f.ownerTok, "card_blocked"); got != true {
		t.Errorf("the blocker's view of the blocked: want true, got %v", got)
	}
	if got := read(f.fellowTok, "card_blocked"); got != false {
		t.Errorf("a third person's view: want false, got %v", got)
	}
	if got := read(f.blockedTok, "card_owner"); got != false {
		t.Errorf("a block is one-way: want false, got %v", got)
	}
	if got := read("", "card_blocked"); got != false {
		t.Errorf("anonymous: want false, got %v", got)
	}
}

// ---------------------------------------------------------------------------
// Erasure and export.

func TestDeletingAnAccountErasesBlocksOnBothSides(t *testing.T) {
	db := setupTestDB(t)
	leaver, leaverTok := createTestUser(t, db, "blk_leaver", "member")
	other, otherTok := createTestUser(t, db, "blk_other", "member")
	third, thirdTok := createTestUser(t, db, "blk_third", "member")

	blockCall(t, db, leaverTok, "PUT", other.ID) // made by the leaver
	blockCall(t, db, otherTok, "PUT", leaver.ID) // made about the leaver
	blockCall(t, db, otherTok, "PUT", third.ID)  // unrelated, must survive
	_ = thirdTok

	if w := deleteMe(t, db, leaverTok, "blk_leaver"); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM blocked_people WHERE blocker_id = ? OR blocked_id = ?`, leaver.ID, leaver.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("deletion should erase the rows on either side, %d left", n)
	}
	if blockedRows(t, db) != 1 {
		t.Errorf("a block between two other people survives")
	}
}

func TestThePersonalExportListsYourOwnBlocksAndNobodyElses(t *testing.T) {
	db := setupTestDB(t)
	a, aTok := createTestUser(t, db, "exp_a", "member")
	b, bTok := createTestUser(t, db, "exp_b", "member")
	blockCall(t, db, aTok, "PUT", b.ID)

	doc := decodeJSON(t, requestExport(t, db, aTok))
	items := exportSection(t, doc, "blocked_people")
	if len(items) != 1 {
		t.Fatalf("the blocker's export lists who they blocked: %v", items)
	}
	row := items[0].(map[string]interface{})
	if row["user_id"] != b.ID || row["username"] != "exp_b" || row["created_at"] == "" {
		t.Errorf("who and when: %v", row)
	}

	theirs := exportSection(t, decodeJSON(t, requestExport(t, db, bTok)), "blocked_people")
	if len(theirs) != 0 {
		t.Errorf("who has blocked you never travels in your export: %v", theirs)
	}
	if strings.Contains(requestExport(t, db, bTok).Body.String(), a.ID) {
		t.Errorf("the blocker's id must not appear anywhere in the blocked person's export")
	}
}
