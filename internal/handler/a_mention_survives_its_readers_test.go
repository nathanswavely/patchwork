package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// What a review of the first build found
// (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md,
// decisions 10, 17 and 18): a notification must not say more than the thread
// does, an edit must not drop a mention its author could not be shown, the
// server must accept whoever the members list offers, and nothing inside
// code or a link is a mention.

// proposalRoom is mentionRoom with a public record, a hidden member
// (nbother) and a proposal, which is the one place somebody outside the room
// reads and writes beside the people in it.
func proposalRoom(t *testing.T, publicList string) (*room, string) {
	t.Helper()
	rm := mentionRoom(t)
	if _, err := rm.db.Exec(`UPDATE nodes SET public_member_list = ?, public_governance_record = 'everyone' WHERE id = ?`, publicList, rm.nodeID); err != nil {
		t.Fatal(err)
	}
	if _, err := rm.db.Exec(`UPDATE memberships SET visible = 0 WHERE user_id = ? AND node_id = ?`, rm.otherID, rm.nodeID); err != nil {
		t.Fatal(err)
	}
	return rm, createTestProposal(t, rm.db, rm.nodeID, rm.adminID)
}

func (rm *room) comment(t *testing.T, proposalID, token, body string) map[string]interface{} {
	t.Helper()
	w := rm.do(t, "POST", "/api/v1/proposals/{id}/comments", "/api/v1/proposals/"+proposalID+"/comments",
		map[string]interface{}{"body": body}, token, handler.CreateComment(rm.db))
	if w.Code != http.StatusCreated {
		t.Fatalf("comment: %d %s", w.Code, w.Body.String())
	}
	return decodeJSON(t, w)
}

func (rm *room) editComment(t *testing.T, id, token, body string) map[string]interface{} {
	t.Helper()
	w := rm.do(t, "PATCH", "/api/v1/comments/{id}", "/api/v1/comments/"+id,
		map[string]interface{}{"body": body}, token, handler.UpdateComment(rm.db))
	if w.Code != http.StatusOK {
		t.Fatalf("edit comment: %d %s", w.Code, w.Body.String())
	}
	return decodeJSON(t, w)
}

func bellLine(t *testing.T, rm *room, userID string, typ notifications.NotificationType) string {
	t.Helper()
	if got := countNotifications(t, rm.db, userID, typ, 1); got != 1 {
		t.Fatalf("expected one %s for the recipient, got %d", typ, got)
	}
	var body string
	if err := rm.db.QueryRow(`SELECT body FROM notifications WHERE user_id = ? AND type = ?`, userID, string(typ)).Scan(&body); err != nil {
		t.Fatal(err)
	}
	return body
}

// A follower who commented is a participant, so the next comment rings their
// bell. That line is cut from the comment as an outsider reads it: the typed
// handle beside a thread that says "@Hidden member" would prove a membership
// the roster withholds.
func TestAFollowersBellSaysNoMoreThanTheThreadDoes(t *testing.T) {
	rm, proposalID := proposalRoom(t, "everyone")
	rm.comment(t, proposalID, rm.followerTok, "a question from outside")
	rm.comment(t, proposalID, rm.memberTok, "ask @nbother about this")

	got := bellLine(t, rm, rm.followerID, notifications.ProposalComment)
	if strings.Contains(got, "nbother") {
		t.Errorf("the follower's notification names a hidden member: %q", got)
	}
	if got != "ask @Hidden member about this" {
		t.Errorf("it is the comment as the follower reads it in the thread: %q", got)
	}
	// The person mentioned is in the room and reads their own name.
	if got := bellLine(t, rm, rm.otherID, notifications.ProposalMention); got != "ask @nbother about this" {
		t.Errorf("the mention is the comment as the room reads it: %q", got)
	}
}

// The edit form is filled with what the author was sent. Somebody who has
// left the room is sent "@Hidden member", and saving that back must not
// write the label over the mention.
func TestAnEditKeepsAMentionItsAuthorCouldNotBeShown(t *testing.T) {
	rm, proposalID := proposalRoom(t, "nobody")
	// Both people mentioned have hidden themselves, which is the one thing
	// that leaves a mention unnamed on a published thread.
	if _, err := rm.db.Exec(`UPDATE memberships SET visible = 0 WHERE user_id = ? AND node_id = ?`, rm.adminID, rm.nodeID); err != nil {
		t.Fatal(err)
	}
	c := rm.comment(t, proposalID, rm.memberTok, "over to @nbother, then @nbadmin")
	id := c["id"].(string)
	if _, err := rm.db.Exec(`UPDATE memberships SET status = 'left' WHERE user_id = ? AND node_id = ?`, rm.memberID, rm.nodeID); err != nil {
		t.Fatal(err)
	}

	list := rm.do(t, "GET", "/api/v1/proposals/{id}/comments", "/api/v1/proposals/"+proposalID+"/comments", nil, rm.memberTok, handler.ListComments(rm.db))
	if !strings.Contains(list.Body.String(), "over to @Hidden member, then @Hidden member") {
		t.Fatalf("the author, outside the room now, is shown no names: %s", list.Body.String())
	}

	// Fix a typo, touch no mention.
	rm.editComment(t, id, rm.memberTok, "Over to @Hidden member, and then @Hidden member.")
	if stored := storedBody(t, rm, "proposal_comments", id); stored != "Over to @{m:1}, and then @{m:2}." {
		t.Errorf("both mentions keep their slots, in order: %q", stored)
	}
	inside := rm.do(t, "GET", "/api/v1/proposals/{id}/comments", "/api/v1/proposals/"+proposalID+"/comments", nil, rm.adminTok, handler.ListComments(rm.db))
	if !strings.Contains(inside.Body.String(), "Over to @nbother, and then @nbadmin.") {
		t.Errorf("the room still reads both names: %s", inside.Body.String())
	}
	if mentionRows(t, rm) != 2 {
		t.Errorf("an edit that touches no mention writes and removes no row")
	}

	// Take the first one out: the one that is left is the second.
	rm.editComment(t, id, rm.memberTok, "And then @Hidden member.")
	if stored := storedBody(t, rm, "proposal_comments", id); stored != "And then @{m:1}." && stored != "And then @{m:2}." {
		t.Errorf("the remaining label is still a mention: %q", stored)
	}
	// A label typed where the post has no mention left for it is text: the
	// body holds one mention now, so one label is it and the rest are words.
	rm.editComment(t, id, rm.memberTok, "@Hidden member, @Hidden member and @Hidden member")
	if stored := storedBody(t, rm, "proposal_comments", id); strings.Count(stored, "@{m:") != 1 || strings.Count(stored, "@Hidden member") != 2 {
		t.Errorf("one mention, and two labels that are only words: %q", stored)
	}
}

// A handle beside the labels is an anchor: remove the hidden mention before
// it and the one after it is the one kept.
func TestAHandleAnchorsTheLabelsAroundIt(t *testing.T) {
	rm, proposalID := proposalRoom(t, "everyone")
	// nbother is hidden, nbadmin is listed; a second hidden member.
	if _, err := rm.db.Exec(`UPDATE memberships SET visible = 0 WHERE user_id = ? AND node_id = ?`, rm.memberID, rm.nodeID); err != nil {
		t.Fatal(err)
	}
	c := rm.comment(t, proposalID, rm.adminTok, "@nbother then @nbadmin then @nbmember")
	id := c["id"].(string)
	if stored := storedBody(t, rm, "proposal_comments", id); stored != "@{m:1} then @{m:2} then @{m:3}" {
		t.Fatalf("stored: %q", stored)
	}
	// The author leaves, so their form reads "@Hidden member then @nbadmin
	// then @Hidden member", and they delete the first.
	if _, err := rm.db.Exec(`UPDATE memberships SET status = 'left' WHERE user_id = ? AND node_id = ?`, rm.adminID, rm.nodeID); err != nil {
		t.Fatal(err)
	}
	rm.editComment(t, id, rm.adminTok, "@nbadmin then @Hidden member")
	if stored := storedBody(t, rm, "proposal_comments", id); stored != "@{m:2} then @{m:3}" {
		t.Errorf("the label after the handle is the mention after it: %q", stored)
	}
}

// A deleted account reads "@Deleted account" to everyone, the author
// included, and an edit keeps it a mention.
func TestAnEditKeepsADeletedAccountsMention(t *testing.T) {
	rm := mentionRoom(t)
	n := rm.post(t, rm.adminTok, map[string]interface{}{"title": "T", "body": "thanks @nbmember"})
	id := n["id"].(string)
	if _, err := rm.db.Exec(`UPDATE users SET deleted_at = '2026-12-08T00:00:00Z' WHERE id = ?`, rm.memberID); err != nil {
		t.Fatal(err)
	}
	w := rm.do(t, "PATCH", "/api/v1/notices/{id}", "/api/v1/notices/"+id,
		map[string]interface{}{"body": "many thanks @Deleted account"}, rm.adminTok, handler.UpdateNotice(rm.db))
	if w.Code != http.StatusOK {
		t.Fatalf("edit: %d %s", w.Code, w.Body.String())
	}
	if stored := storedBody(t, rm, "notices", id); stored != "many thanks @{m:1}" {
		t.Errorf("the label goes back to its token: %q", stored)
	}
}

// On a fork a mention whose row stayed behind reads "@Someone". That is not
// a possible username, so saving it back can never mention an account, even
// one called "someone", and the token survives the edit.
func TestTheSubstituteLabelsNeverResolveToAnAccount(t *testing.T) {
	rm := mentionRoom(t)
	someone, _ := createTestUser(t, rm.db, "someone", "member")
	createTestMembership(t, rm.db, someone.ID, rm.nodeID, "member", "active")

	n := rm.post(t, rm.adminTok, map[string]interface{}{"title": "T", "body": "thanks @nbmember"})
	id := n["id"].(string)
	if _, err := rm.db.Exec(`DELETE FROM mentions`); err != nil {
		t.Fatal(err)
	}
	got := rm.getNotice(t, rm.adminTok, id)
	if got["body"] != "thanks @"+handler.UnknownMentionName {
		t.Fatalf("a token with no row: %q", got["body"])
	}

	w := rm.do(t, "PATCH", "/api/v1/notices/{id}", "/api/v1/notices/"+id,
		map[string]interface{}{"body": got["body"].(string) + " again"}, rm.adminTok, handler.UpdateNotice(rm.db))
	if w.Code != http.StatusOK {
		t.Fatalf("edit: %d %s", w.Code, w.Body.String())
	}
	if stored := storedBody(t, rm, "notices", id); stored != "thanks @{m:1} again" {
		t.Errorf("the lost mention keeps its token: %q", stored)
	}
	if mentionRows(t, rm) != 0 {
		t.Errorf("and names nobody, least of all a user called someone")
	}
	if got := countNotifications(t, rm.db, someone.ID, notifications.NoticeMention, 0); got != 0 {
		t.Errorf("a user called someone was rung: %d", got)
	}

	// Typed fresh, each label is words and nothing else.
	for _, label := range []string{handler.UnknownMentionName, handler.HiddenMemberName, handler.DeletedAccountName} {
		fresh := rm.post(t, rm.adminTok, map[string]interface{}{"title": "Fresh", "body": "hello @" + label})
		if len(mentionNames(fresh)) != 0 || fresh["body"] != "hello @"+label {
			t.Errorf("@%s typed into a new post is plain text: %v", label, fresh["body"])
		}
		if strings.ToLower(label) == label {
			t.Errorf("%q is all lowercase, so it could be somebody's username", label)
		}
	}
	if mentionRows(t, rm) != 0 {
		t.Errorf("no label wrote a row")
	}
}

// GET .../members hands an instance admin the whole roster, and that list is
// the composer's autocomplete, so the server accepts whoever it offered.
func TestTheServerAcceptsWhoeverTheMembersListOffers(t *testing.T) {
	rm, proposalID := proposalRoom(t, "nobody")
	list := rm.do(t, "GET", "/api/v1/nodes/{slug}/members", "/api/v1/nodes/room/members?search=nbother", nil, rm.siteAdminTok, handler.ListMembers(rm.db))
	if !strings.Contains(list.Body.String(), `"nbother"`) {
		t.Fatalf("the autocomplete offers an instance admin the hidden member: %s", list.Body.String())
	}
	c := rm.comment(t, proposalID, rm.siteAdminTok, "can @nbother confirm?")
	if names := mentionNames(c); len(names) != 1 || names[0] != "nbother" {
		t.Errorf("and the server links who it offered: %v", names)
	}

	// A follower is offered nobody here, and links nobody.
	offered := rm.do(t, "GET", "/api/v1/nodes/{slug}/members", "/api/v1/nodes/room/members?search=nbmember", nil, rm.followerTok, handler.ListMembers(rm.db))
	if strings.Contains(offered.Body.String(), `"nbmember"`) {
		t.Fatalf("a withheld roster offers a follower nobody: %s", offered.Body.String())
	}
	f := rm.comment(t, proposalID, rm.followerTok, "can @nbmember confirm?")
	if len(mentionNames(f)) != 0 {
		t.Errorf("a follower links nobody the list would not offer: %v", mentionNames(f))
	}
}

// The page draws no chip inside code or a link, so a handle there is not
// stored as a mention and rings nobody.
func TestAHandleInCodeOrALinkIsNotAMention(t *testing.T) {
	rm := mentionRoom(t)
	body := strings.Join([]string{
		"Run `notify @nbmember` first.",
		"",
		"```",
		"cc @nbmember",
		"```",
		"",
		"    @nbmember in an indented block",
		"",
		"See [@nbmember's notes](https://example.org/@nbmember) and <mailto:@nbmember>.",
		"",
		"Over to @nbother.",
	}, "\n")
	n := rm.post(t, rm.adminTok, map[string]interface{}{"title": "Code", "body": body})
	if names := mentionNames(n); len(names) != 1 || names[0] != "nbother" {
		t.Errorf("only the handle in prose is a mention: %v", names)
	}
	if n["body"] != body {
		t.Errorf("the body reads back as typed: %q", n["body"])
	}
	stored := storedBody(t, rm, "notices", n["id"].(string))
	if strings.Count(stored, "@{m:") != 1 || strings.Count(stored, "@nbmember") != 6 {
		t.Errorf("code and links are stored untouched: %q", stored)
	}
	if got := countNotifications(t, rm.db, rm.memberID, notifications.NoticeMention, 0); got != 0 {
		t.Errorf("somebody named only inside code was rung: %d", got)
	}
	if got := countNotifications(t, rm.db, rm.otherID, notifications.NoticeMention, 1); got != 1 {
		t.Errorf("the one in prose hears: %d", got)
	}
}

// A token quoted in code is what somebody typed, kept as typed; outside
// code it is broken so it can never read as a mention.
func TestATokenQuotedInCodeIsLeftAlone(t *testing.T) {
	rm := mentionRoom(t)
	body := "@nbmember the stored form is `@{m:1}`, not @{m:1}"
	n := rm.post(t, rm.adminTok, map[string]interface{}{"title": "Tokens", "body": body})
	if got := n["body"]; got != "@nbmember the stored form is `@{m:1}`, not @ {m:1}" {
		t.Errorf("read back: %q", got)
	}
	if names := mentionNames(n); len(names) != 1 {
		t.Errorf("one mention, the typed handle: %v", names)
	}
}

// The page draws a mention it has no person for as a mention with no link,
// and it cannot find one by its words: anybody may type "@Hidden member".
// So the server says where its own substitutes are, counted in code points,
// and says nothing about a label somebody typed.
func TestTheServerSaysWhereAMentionNamesNobody(t *testing.T) {
	rm, proposalID := proposalRoom(t, "everyone")
	// An accent and an emoji before the mention: the offsets are code
	// points, not bytes and not UTF-16 units.
	body := "café 🎉 @nbother, not the typed @Hidden member, and @nbadmin"
	rm.comment(t, proposalID, rm.memberTok, body)

	read := func(token string) map[string]interface{} {
		w := rm.do(t, "GET", "/api/v1/proposals/{id}/comments", "/api/v1/proposals/"+proposalID+"/comments", nil, token, handler.ListComments(rm.db))
		if w.Code != http.StatusOK {
			t.Fatalf("read: %d %s", w.Code, w.Body.String())
		}
		items := decodeJSON(t, w)["items"].([]interface{})
		return items[len(items)-1].(map[string]interface{})
	}

	outside := read(rm.followerTok)
	got := outside["body"].(string)
	if got != "café 🎉 @Hidden member, not the typed @Hidden member, and @nbadmin" {
		t.Fatalf("the follower's body: %q", got)
	}
	spans := outside["unnamed_mentions"].([]interface{})
	if len(spans) != 1 {
		t.Fatalf("one substitute, and the typed label is not one: %v", spans)
	}
	span := spans[0].(map[string]interface{})
	runes := []rune(got)
	if cut := string(runes[int(span["start"].(float64)):int(span["end"].(float64))]); cut != "@Hidden member" || int(span["start"].(float64)) != 7 {
		t.Errorf("the span covers the first label and only it: %q at %v", cut, span)
	}
	for key := range span {
		if key != "start" && key != "end" {
			t.Errorf("a span carries a place and nothing about a person: %q", key)
		}
	}

	// The room reads the name, so it has nothing unnamed, and the field is
	// still an array.
	inside := read(rm.adminTok)
	if spans, ok := inside["unnamed_mentions"].([]interface{}); !ok || len(spans) != 0 {
		t.Errorf("inside the room nothing is substituted: %v", inside["unnamed_mentions"])
	}

	// A deleted account is unnamed to everybody, the room included.
	if _, err := rm.db.Exec(`UPDATE users SET deleted_at = '2026-12-08T00:00:00Z' WHERE id = ?`, rm.otherID); err != nil {
		t.Fatal(err)
	}
	inside = read(rm.adminTok)
	if spans := inside["unnamed_mentions"].([]interface{}); len(spans) != 1 || !strings.Contains(inside["body"].(string), "@Deleted account, not") {
		t.Errorf("a deleted account's mention is marked for the room too: %v %q", spans, inside["body"])
	}
}

// A patch that publishes its record has published the thread, so a mention
// under one of its proposals is named to every reader whatever
// public_member_list says. The member's own switch is theirs and still
// hides them, and nothing about who an outsider may mention has moved.
func TestAPublicThreadNamesWhoItMentions(t *testing.T) {
	rm, proposalID := proposalRoom(t, "nobody")
	rm.comment(t, proposalID, rm.followerTok, "a question from outside")
	rm.comment(t, proposalID, rm.adminTok, "ask @nbmember, or @nbother")

	for who, token := range map[string]string{"a follower": rm.followerTok, "a signed-out reader": ""} {
		// The route's own middleware: a signed-out reader is let through.
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/proposals/{id}/comments", middleware.AuthOptional(rm.db, handler.ListComments(rm.db)))
		list := httptest.NewRecorder()
		mux.ServeHTTP(list, authedRequest("GET", "/api/v1/proposals/"+proposalID+"/comments", nil, token))
		if list.Code != http.StatusOK {
			t.Fatalf("%s reads a published thread: %d", who, list.Code)
		}
		body := list.Body.String()
		if !strings.Contains(body, "ask @nbmember, or @Hidden member") {
			t.Errorf("%s is shown the listed member's name and not the hidden one's: %s", who, body)
		}
		if !strings.Contains(body, `"username":"nbmember"`) {
			t.Errorf("%s is sent the link for the member named: %s", who, body)
		}
		if strings.Contains(body, "nbother") {
			t.Errorf("%s is sent a member who hid themselves: %s", who, body)
		}
	}

	// The follower's bell says what the thread says.
	if got := bellLine(t, rm, rm.followerID, notifications.ProposalComment); got != "ask @nbmember, or @Hidden member" {
		t.Errorf("the notification is the comment as the follower reads it: %q", got)
	}

	// Reading is not writing: the members list still offers a follower
	// nobody here, so a follower's handle links and rings nobody.
	before := mentionRows(t, rm)
	f := rm.comment(t, proposalID, rm.followerTok, "is @nbadmin a member?")
	if len(mentionNames(f)) != 0 || mentionRows(t, rm) != before {
		t.Errorf("a follower cannot mention somebody the members list withholds: %v", mentionNames(f))
	}
	if stored := storedBody(t, rm, "proposal_comments", f["id"].(string)); stored != "is @nbadmin a member?" {
		t.Errorf("the handle stays as typed: %q", stored)
	}

	// Somebody who has left holds no role, so no switch says to name them.
	if _, err := rm.db.Exec(`UPDATE memberships SET status = 'left' WHERE user_id = ? AND node_id = ?`, rm.memberID, rm.nodeID); err != nil {
		t.Fatal(err)
	}
	list := rm.do(t, "GET", "/api/v1/proposals/{id}/comments", "/api/v1/proposals/"+proposalID+"/comments", nil, rm.followerTok, handler.ListComments(rm.db))
	if !strings.Contains(list.Body.String(), "ask @Hidden member, or @Hidden member") {
		t.Errorf("a mention of somebody no longer in the patch is not named outside the room: %s", list.Body.String())
	}
}
