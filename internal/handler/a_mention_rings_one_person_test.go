package handler_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// A mention rings one person who is already in the room
// (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md).

func mentionRoom(t *testing.T) *room {
	t.Helper()
	rm := newRoom(t)
	handler.SetNotifier(notifications.NewNotifier(rm.db))
	return rm
}

func storedBody(t *testing.T, rm *room, table, id string) string {
	t.Helper()
	var body string
	if err := rm.db.QueryRow(`SELECT body FROM `+table+` WHERE id = ?`, id).Scan(&body); err != nil {
		t.Fatalf("read stored body: %v", err)
	}
	return body
}

func mentionRows(t *testing.T, rm *room) int {
	t.Helper()
	var n int
	if err := rm.db.QueryRow(`SELECT COUNT(*) FROM mentions`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func mentionNames(item map[string]interface{}) []string {
	var out []string
	list, _ := item["mentions"].([]interface{})
	for _, m := range list {
		out = append(out, m.(map[string]interface{})["username"].(string))
	}
	return out
}

func (rm *room) getNotice(t *testing.T, token, id string) map[string]interface{} {
	t.Helper()
	w := rm.do(t, "GET", "/api/v1/notices/{id}", "/api/v1/notices/"+id, nil, token, handler.GetNotice(rm.db))
	if w.Code != http.StatusOK {
		t.Fatalf("get notice: %d %s", w.Code, w.Body.String())
	}
	return decodeJSON(t, w)["notice"].(map[string]interface{})
}

func TestAMentionStoresATokenReadsAsANameAndRingsOnce(t *testing.T) {
	rm := mentionRoom(t)
	n := rm.post(t, rm.adminTok, map[string]interface{}{
		"title": "Keys", "body": "@nbmember can you bring the keys? Thanks @nbmember, and again @nbmember.",
	})
	id := n["id"].(string)

	if got := n["body"].(string); !strings.HasPrefix(got, "@nbmember can you") {
		t.Errorf("the body is sent with the name: %q", got)
	}
	if names := mentionNames(n); len(names) != 1 || names[0] != "nbmember" {
		t.Errorf("mentions lists the one person once: %v", names)
	}
	if stored := storedBody(t, rm, "notices", id); strings.Contains(stored, "nbmember") || !strings.Contains(stored, "@{m:1}") {
		t.Errorf("the stored text carries a token, never the handle: %q", stored)
	}
	if mentionRows(t, rm) != 1 {
		t.Errorf("one row per person per post")
	}
	// Not told the room, and still the mentioned person hears. Once.
	if got := countNotifications(t, rm.db, rm.memberID, notifications.NoticeMention, 1); got != 1 {
		t.Errorf("three occurrences ring once: got %d", got)
	}
	if got := countNotifications(t, rm.db, rm.otherID, notifications.NoticeMention, 0); got != 0 {
		t.Errorf("nobody else hears a mention: %d", got)
	}
	// Another reader in the room is sent the same name.
	if got := rm.getNotice(t, rm.otherTok, id); !strings.Contains(got["body"].(string), "@nbmember") || len(mentionNames(got)) != 1 {
		t.Errorf("read back: %v", got)
	}
}

func TestANameOutsideTheRoomIsPlainTextAndRingsNobody(t *testing.T) {
	rm := mentionRoom(t)
	body := "Ask @nbstranger or @nbfollower or @nobody-at-all, mail a@nbmember.example, and tell @everyone and @admins."
	n := rm.post(t, rm.adminTok, map[string]interface{}{"title": "Plain", "body": body})
	if n["body"] != body || storedBody(t, rm, "notices", n["id"].(string)) != body {
		t.Errorf("the text stays exactly as typed: %q", n["body"])
	}
	if len(mentionNames(n)) != 0 || mentionRows(t, rm) != 0 {
		t.Errorf("nothing resolves: %v", n["mentions"])
	}
	var rung int
	if err := rm.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE type LIKE '%mention'`).Scan(&rung); err != nil || rung != 0 {
		t.Errorf("nobody is rung: %d %v", rung, err)
	}
}

func TestAMentionIsDroppedForSomeoneWhoBlockedTheAuthor(t *testing.T) {
	rm := mentionRoom(t)
	blockCall(t, rm.db, rm.memberTok, "PUT", rm.adminID)
	rm.post(t, rm.adminTok, map[string]interface{}{"title": "Hey", "body": "@nbmember and @nbother please read"})
	if got := countNotifications(t, rm.db, rm.otherID, notifications.NoticeMention, 1); got != 1 {
		t.Fatalf("the person who did not block hears: %d", got)
	}
	if got := countNotifications(t, rm.db, rm.memberID, notifications.NoticeMention, 0); got != 0 {
		t.Errorf("a block wins over a mention: %d", got)
	}
}

func TestADeletedAccountsMentionNeverShowsTheHandle(t *testing.T) {
	rm := mentionRoom(t)
	n := rm.post(t, rm.adminTok, map[string]interface{}{"title": "Keys", "body": "Thanks @nbmember for the keys"})
	id := n["id"].(string)
	w := rm.reply(t, rm.adminTok, id, "and @nbmember again")
	if w.Code != http.StatusCreated {
		t.Fatalf("reply: %d %s", w.Code, w.Body.String())
	}
	if w := deleteMe(t, rm.db, rm.memberTok, "nbmember"); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}

	got := rm.getNotice(t, rm.adminTok, id)
	if got["body"] != "Thanks @Deleted account for the keys" {
		t.Errorf("the notice reads the tombstone's label: %q", got["body"])
	}
	if len(mentionNames(got)) != 0 {
		t.Errorf("a deleted account is not linked: %v", got["mentions"])
	}
	lw := rm.do(t, "GET", "/api/v1/notices/{id}/replies", "/api/v1/notices/"+id+"/replies", nil, rm.adminTok, handler.ListReplies(rm.db))
	if strings.Contains(lw.Body.String(), "nbmember") || !strings.Contains(lw.Body.String(), "@Deleted account again") {
		t.Errorf("the reply must not carry the retired handle: %s", lw.Body.String())
	}
	if mentionRows(t, rm) != 2 {
		t.Errorf("the rows are kept, pointing at the tombstone")
	}
}

func TestEditingRingsOnlySomeoneNewlyNamed(t *testing.T) {
	rm := mentionRoom(t)
	n := rm.post(t, rm.adminTok, map[string]interface{}{"title": "T", "body": "hello @nbmember"})
	id := n["id"].(string)
	countNotifications(t, rm.db, rm.memberID, notifications.NoticeMention, 1)

	patch := func(body string) map[string]interface{} {
		w := rm.do(t, "PATCH", "/api/v1/notices/{id}", "/api/v1/notices/"+id, map[string]interface{}{"body": body}, rm.adminTok, handler.UpdateNotice(rm.db))
		if w.Code != http.StatusOK {
			t.Fatalf("edit: %d %s", w.Code, w.Body.String())
		}
		return decodeJSON(t, w)
	}
	patch("hello again")                         // edited out
	out := patch("hello @nbmember and @nbother") // edited back in, and one new
	if names := mentionNames(out); len(names) != 2 {
		t.Errorf("both are linked after the edit: %v", names)
	}
	if got := countNotifications(t, rm.db, rm.otherID, notifications.NoticeMention, 1); got != 1 {
		t.Errorf("somebody newly named by an edit hears once: %d", got)
	}
	if got := countNotifications(t, rm.db, rm.memberID, notifications.NoticeMention, 0); got != 1 {
		t.Errorf("somebody already mentioned is not rung again: %d", got)
	}
	// An edit that sends no body leaves the stored tokens alone.
	w := rm.do(t, "PATCH", "/api/v1/notices/{id}", "/api/v1/notices/"+id, map[string]interface{}{"title": "T2"}, rm.adminTok, handler.UpdateNotice(rm.db))
	if got := decodeJSON(t, w); got["body"] != "hello @nbmember and @nbother" {
		t.Errorf("a title edit keeps the mentions: %q", got["body"])
	}
}

func TestSomeoneMentionedDoesNotAlsoHearTheThread(t *testing.T) {
	rm := mentionRoom(t)
	rm.post(t, rm.adminTok, map[string]interface{}{"title": "All", "body": "@nbmember this one is yours", "tell_members": true})
	if got := countNotifications(t, rm.db, rm.memberID, notifications.NoticeMention, 1); got != 1 {
		t.Fatalf("mentioned: %d", got)
	}
	if got := countNotifications(t, rm.db, rm.otherID, notifications.NoticePosted, 1); got != 1 {
		t.Fatalf("the rest of the room hears notice.posted: %d", got)
	}
	if got := countNotifications(t, rm.db, rm.memberID, notifications.NoticePosted, 0); got != 0 {
		t.Errorf("one post, one ring: the mentioned person also got notice.posted")
	}
}

func TestAMentionRingsThroughImportantOnlyAndNotThroughNothing(t *testing.T) {
	rm := mentionRoom(t)
	rm.level(t, "PUT", rm.memberTok, map[string]string{"level": "important"})
	rm.level(t, "PUT", rm.otherTok, map[string]string{"level": "nothing"})
	rm.post(t, rm.adminTok, map[string]interface{}{"title": "Q", "body": "@nbmember @nbother"})
	if got := countNotifications(t, rm.db, rm.memberID, notifications.NoticeMention, 1); got != 1 {
		t.Errorf("important only keeps a mention: %d", got)
	}
	if got := countNotifications(t, rm.db, rm.otherID, notifications.NoticeMention, 0); got != 0 {
		t.Errorf("nothing drops a mention: %d", got)
	}
}

func TestAMentionRespectsTheAccountWidePreferenceForItsType(t *testing.T) {
	rm := mentionRoom(t)
	notifications.SetUserPreference(rm.db, rm.memberID, notifications.NoticeMention, "in_app", false)
	rm.post(t, rm.adminTok, map[string]interface{}{"title": "Q", "body": "@nbmember", "tell_members": true})
	if got := countNotifications(t, rm.db, rm.memberID, notifications.NoticeMention, 0); got != 0 {
		t.Errorf("a mention switched off for the account is not delivered: %d", got)
	}
	// The mention did not reach them, so the thread notification does.
	if got := countNotifications(t, rm.db, rm.memberID, notifications.NoticePosted, 1); got != 1 {
		t.Errorf("notice.posted still reaches someone the mention did not: %d", got)
	}
}

// Under a proposal a follower may comment, and the room has a hidden member.
// The follower can mention only who the members list would show them, and a
// reader outside the room is shown only those names.
func TestOutsideTheRoomAMentionFollowsTheMembersList(t *testing.T) {
	rm := mentionRoom(t)
	if _, err := rm.db.Exec(`UPDATE nodes SET public_member_list = 'everyone', public_governance_record = 'everyone' WHERE id = ?`, rm.nodeID); err != nil {
		t.Fatal(err)
	}
	if _, err := rm.db.Exec(`UPDATE memberships SET visible = 0 WHERE user_id = ? AND node_id = ?`, rm.otherID, rm.nodeID); err != nil {
		t.Fatal(err)
	}
	proposalID := createTestProposal(t, rm.db, rm.nodeID, rm.adminID)
	comment := func(token, body string) map[string]interface{} {
		w := rm.do(t, "POST", "/api/v1/proposals/{id}/comments", "/api/v1/proposals/"+proposalID+"/comments",
			map[string]interface{}{"body": body}, token, handler.CreateComment(rm.db))
		if w.Code != http.StatusCreated {
			t.Fatalf("comment: %d %s", w.Code, w.Body.String())
		}
		return decodeJSON(t, w)
	}

	// The follower: the listed member links, the hidden one stays text.
	c := comment(rm.followerTok, "@nbmember and @nbother, a question")
	if names := mentionNames(c); len(names) != 1 || names[0] != "nbmember" {
		t.Errorf("a follower mentions only who they could list: %v", names)
	}
	if stored := storedBody(t, rm, "proposal_comments", c["id"].(string)); !strings.Contains(stored, "@nbother") {
		t.Errorf("the hidden member's name stays as typed, which tells the follower nothing: %q", stored)
	}
	if got := countNotifications(t, rm.db, rm.otherID, notifications.ProposalMention, 0); got != 0 {
		t.Errorf("a hidden member is not rung by a guess from outside the room")
	}

	// A member mentions the hidden member; the room reads the name, and a
	// follower reading the same thread does not.
	c2 := comment(rm.memberTok, "over to @nbother")
	if names := mentionNames(c2); len(names) != 1 || names[0] != "nbother" {
		t.Fatalf("inside the room a hidden member can be mentioned: %v", names)
	}
	if got := countNotifications(t, rm.db, rm.otherID, notifications.ProposalMention, 1); got != 1 {
		t.Errorf("and hears it: %d", got)
	}
	list := rm.do(t, "GET", "/api/v1/proposals/{id}/comments", "/api/v1/proposals/"+proposalID+"/comments", nil, rm.followerTok, handler.ListComments(rm.db))
	if list.Code != http.StatusOK {
		t.Fatalf("follower reads the thread: %d %s", list.Code, list.Body.String())
	}
	if !strings.Contains(list.Body.String(), "over to @Hidden member") {
		t.Errorf("outside the room a hidden member's mention is not named: %s", list.Body.String())
	}
	if strings.Contains(list.Body.String(), `"username":"nbother"`) {
		t.Errorf("and is not in the mentions array: %s", list.Body.String())
	}
	inside := rm.do(t, "GET", "/api/v1/proposals/{id}/comments", "/api/v1/proposals/"+proposalID+"/comments", nil, rm.adminTok, handler.ListComments(rm.db))
	if !strings.Contains(inside.Body.String(), "over to @nbother") {
		t.Errorf("the room reads the name: %s", inside.Body.String())
	}
}

func TestATypedTokenIsNotAMention(t *testing.T) {
	rm := mentionRoom(t)
	rm.post(t, rm.adminTok, map[string]interface{}{"title": "First", "body": "@nbmember"})
	n := rm.post(t, rm.adminTok, map[string]interface{}{"title": "Forged", "body": "look @{m:1} here"})
	if strings.Contains(n["body"].(string), "nbmember") || len(mentionNames(n)) != 0 {
		t.Errorf("a token typed by hand names nobody: %v", n)
	}
}

func TestTheExportSaysWhereYouWereMentioned(t *testing.T) {
	rm := mentionRoom(t)
	rm.post(t, rm.adminTok, map[string]interface{}{"title": "T", "body": "@nbmember"})
	items := exportSection(t, decodeJSON(t, requestExport(t, rm.db, rm.memberTok)), "mentions_of_you")
	if len(items) != 1 || items[0].(map[string]interface{})["kind"] != "notice" {
		t.Errorf("mentions_of_you: %v", items)
	}
}

// A mention names a participant in the patch, so it carries the name they go
// by there. The body still reads "@username".
func TestAMentionCarriesThePatchName(t *testing.T) {
	rm := newRoom(t)
	if _, err := rm.db.Exec(`UPDATE memberships SET patch_name = 'Stage Name' WHERE user_id = ? AND node_id = ?`, rm.memberID, rm.nodeID); err != nil {
		t.Fatal(err)
	}
	id := rm.post(t, rm.adminTok, map[string]interface{}{"title": "Keys", "body": "Thanks @nbmember"})["id"].(string)
	got := rm.getNotice(t, rm.otherTok, id)
	list, _ := got["mentions"].([]interface{})
	if len(list) != 1 {
		t.Fatalf("mentions: %v", got["mentions"])
	}
	m := list[0].(map[string]interface{})
	if m["display_name"] != "Stage Name" || m["username"] != "nbmember" || got["body"] != "Thanks @nbmember" {
		t.Fatalf("mention reads %v in %q", m, got["body"])
	}
}
