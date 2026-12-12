package handler_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// The two questions the review left open, as decided
// (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md).

// A patch name is presentation everywhere it is shown: every payload that
// names a participant carries the handle to link to, and the name they set
// for this patch so the page can put the handle beside it.
func TestPatchName_EveryParticipantPayloadCarriesTheHandle(t *testing.T) {
	db := setupTestDB(t)
	owner, ownerTok := createTestUser(t, db, "phowner", "member")
	sam, _ := createTestUser(t, db, "phsam", "member")
	node := createTestNode(t, db, owner.ID, "Handles", "ph-node", "open")
	createTestMembership(t, db, owner.ID, node, "admin", "active")
	samMem := createTestMembership(t, db, sam.ID, node, "member", "active")
	mustExec(t, db, "UPDATE memberships SET patch_name = 'Stage Name' WHERE id = ?", samMem)

	// Sam's proposal, with a comment and a vote each from Sam and the owner.
	prop := createTestProposal(t, db, node, sam.ID)
	mustExec(t, db, "UPDATE proposals SET target_user_id = ? WHERE id = ?", sam.ID, prop)
	for _, u := range []string{sam.ID, owner.ID} {
		mustExec(t, db, `INSERT INTO proposal_comments (id, proposal_id, author_id, body) VALUES (?, ?, ?, 'a comment')`, auth.NewUUIDv7(), prop, u)
		mustExec(t, db, `INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')`, auth.NewUUIDv7(), prop, u)
	}

	// named checks one participant: Sam goes by a name here, the owner does not.
	named := func(where string, row map[string]interface{}, nameKey, userKey, patchKey string, isSam bool) {
		t.Helper()
		wantName, wantUser, wantPatch := "phowner", "phowner", ""
		if isSam {
			wantName, wantUser, wantPatch = "Stage Name", "phsam", "Stage Name"
		}
		if row[nameKey] != wantName || row[userKey] != wantUser || row[patchKey] != wantPatch {
			t.Errorf("%s: %s=%v %s=%v %s=%v, want %q, %q, %q", where,
				nameKey, row[nameKey], userKey, row[userKey], patchKey, row[patchKey], wantName, wantUser, wantPatch)
		}
	}

	// Comments.
	r := authedRequest("GET", "/api/v1/proposals/"+prop+"/comments", nil, ownerTok)
	w := serveOptionalMux(t, db, "GET", "/api/v1/proposals/{id}/comments", handler.ListComments(db), r)
	var comments struct {
		Comments []map[string]interface{} `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &comments); err != nil || len(comments.Comments) != 2 {
		t.Fatalf("comments: %v %s", err, w.Body.String())
	}
	for _, c := range comments.Comments {
		named("comment", c, "author_name", "author_username", "author_patch_name", c["author_id"] == sam.ID)
	}

	// The proposal, on its page and in the list: its author, whoever it is
	// about, and each voter.
	r = authedRequest("GET", "/api/v1/proposals/"+prop, nil, ownerTok)
	w = serveOptionalMux(t, db, "GET", "/api/v1/proposals/{id}", handler.GetProposal(db), r)
	detail := decodeJSON(t, w)
	named("proposal page author", detail, "author_name", "author_username", "author_patch_name", true)
	named("proposal page subject", detail, "target_user_name", "target_user_username", "target_user_patch_name", true)
	voters, _ := detail["voters"].([]interface{})
	if len(voters) != 2 {
		t.Fatalf("voters: %v", detail["voters"])
	}
	for _, v := range voters {
		row := v.(map[string]interface{})
		named("voter", row, "display_name", "username", "patch_name", row["user_id"] == sam.ID)
	}
	r = authedRequest("GET", "/api/v1/nodes/ph-node/proposals", nil, ownerTok)
	w = serveOptionalMux(t, db, "GET", "/api/v1/nodes/{slug}/proposals", handler.ListProposals(db), r)
	items, _ := decodeJSON(t, w)["items"].([]interface{})
	if len(items) != 1 {
		t.Fatalf("proposal list: %s", w.Body.String())
	}
	named("proposal list author", items[0].(map[string]interface{}), "author_name", "author_username", "author_patch_name", true)

	// A notice and a reply.
	notice, reply := auth.NewUUIDv7(), auth.NewUUIDv7()
	mustExec(t, db, `INSERT INTO notices (id, node_id, author_id, title, body) VALUES (?, ?, ?, 'A notice', 'body')`, notice, node, sam.ID)
	mustExec(t, db, `INSERT INTO notice_replies (id, notice_id, author_id, body) VALUES (?, ?, ?, 'a reply')`, reply, notice, sam.ID)
	r = authedRequest("GET", "/api/v1/notices/"+notice, nil, ownerTok)
	w = serveMux(t, db, "GET", "/api/v1/notices/{id}", handler.GetNotice(db), r)
	named("notice", decodeJSON(t, w)["notice"].(map[string]interface{}), "author_display_name", "author_username", "author_patch_name", true)
	r = authedRequest("GET", "/api/v1/notices/"+notice+"/replies", nil, ownerTok)
	w = serveMux(t, db, "GET", "/api/v1/notices/{id}/replies", handler.ListReplies(db), r)
	replies, _ := decodeJSON(t, w)["items"].([]interface{})
	if len(replies) != 1 {
		t.Fatalf("replies: %s", w.Body.String())
	}
	named("reply", replies[0].(map[string]interface{}), "author_display_name", "author_username", "author_patch_name", true)

	// A hidden member's ballot names nobody to a reader outside the room,
	// and the name they set here goes with the handle.
	mustExec(t, db, "UPDATE memberships SET visible = 0 WHERE id = ?", samMem)
	mustExec(t, db, "UPDATE nodes SET public_governance_record = 'everyone' WHERE id = ?", node)
	r = authedRequest("GET", "/api/v1/proposals/"+prop, nil, "")
	w = servePublicMux(t, "GET", "/api/v1/proposals/{id}", handler.GetProposal(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("a public record's proposal to a signed-out reader: %d", w.Code)
	}
	hidden := 0
	for _, v := range decodeJSON(t, w)["voters"].([]interface{}) {
		row := v.(map[string]interface{})
		if row["display_name"] != handler.HiddenMemberName {
			continue
		}
		hidden++
		if row["username"] != "" || row["patch_name"] != "" {
			t.Errorf("a hidden voter still carries a handle or a patch name: %v", row)
		}
	}
	if hidden != 1 {
		t.Errorf("%d ballots were withheld, want the hidden member's one", hidden)
	}
}

// A holder's removal of their title sticks: the patch's admins cannot give
// that membership another until the holder allows it.
func TestTitle_AHoldersRemovalSticks(t *testing.T) {
	db := setupTestDB(t)
	owner, ownerTok := createTestUser(t, db, "tdowner", "member")
	sam, samTok := createTestUser(t, db, "tdsam", "member")
	other, otherTok := createTestUser(t, db, "tdother", "member")
	node := createTestNode(t, db, owner.ID, "Declines", "td-node", "open")
	mustExec(t, db, "UPDATE nodes SET public_member_list = 'everyone' WHERE id = ?", node)
	createTestMembership(t, db, owner.ID, node, "admin", "active")
	mem := createTestMembership(t, db, sam.ID, node, "member", "active")
	createTestMembership(t, db, other.ID, node, "member", "active")

	own := func(body map[string]interface{}) (int, map[string]interface{}) {
		r := authedRequest("PATCH", "/api/v1/users/me/memberships/"+node, body, samTok)
		w := serveMux(t, db, "PATCH", "/api/v1/users/me/memberships/{nodeId}", handler.UpdateMyMembership(db), r)
		out := map[string]interface{}{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	give := func(title string) (int, string) {
		r := authedRequest("PATCH", "/api/v1/nodes/td-node/members/"+sam.ID, map[string]string{"title": title}, ownerTok)
		w := serveMux(t, db, "PATCH", "/api/v1/nodes/{slug}/members/{userId}", handler.UpdateMember(db), r)
		return w.Code, w.Body.String()
	}
	listed := func(token string) map[string]interface{} {
		r := authedRequest("GET", "/api/v1/nodes/td-node/members", nil, token)
		w := serveOptionalMux(t, db, "GET", "/api/v1/nodes/{slug}/members", handler.ListMembers(db), r)
		items, _ := decodeJSON(t, w)["items"].([]interface{})
		return memberRow(t, items, "tdsam")
	}
	mine := func() map[string]interface{} {
		r := authedRequest("GET", "/api/v1/me/nodes", nil, samTok)
		w := serveMux(t, db, "GET", "/api/v1/me/nodes", handler.ListMyMemberships(db), r)
		items, _ := decodeJSON(t, w)["items"].([]interface{})
		for _, it := range items {
			if m := it.(map[string]interface{}); m["node_id"] == node {
				return m
			}
		}
		t.Fatalf("no row for the patch in %s", w.Body.String())
		return nil
	}

	if code, _ := give("Treasurer"); code != http.StatusOK {
		t.Fatalf("giving a title: %d", code)
	}
	if mine()["title_declined"] != false {
		t.Error("a membership that was only given a title reads as declining one")
	}

	// The holder removes it, and the answer says it now stands refused.
	code, body := own(map[string]interface{}{"title": ""})
	if code != http.StatusOK || body["title"] != "" || body["title_declined"] != true {
		t.Fatalf("removing: %d %v", code, body)
	}
	if mine()["title_declined"] != true {
		t.Error("My Patches does not say the title was removed")
	}

	// The admins cannot put one back, and are told why in plain words.
	code, said := give("Treasurer")
	if code != http.StatusConflict || !strings.Contains(said, "removed their title") {
		t.Errorf("giving a title its holder removed: %d %s", code, said)
	}
	if code, _ := give("Booking"); code != http.StatusConflict {
		t.Errorf("a different title is refused the same way: got %d", code)
	}
	// Clearing is never refused: it can put nothing back.
	if code, _ := give(""); code != http.StatusOK {
		t.Errorf("clearing while declined: %d", code)
	}
	var title string
	scanOne(t, db, &title, "SELECT COALESCE(title_label,'') FROM memberships WHERE id = ?", mem)
	if title != "" {
		t.Errorf("a refused write left the title %q", title)
	}

	// The patch's admins see why their control is off; nobody else does.
	if listed(ownerTok)["title_declined"] != true {
		t.Error("an admin is not told the member removed their title")
	}
	for who, token := range map[string]string{"another member": otherTok, "a signed-out reader": ""} {
		if _, sent := listed(token)["title_declined"]; sent {
			t.Errorf("%s is told a member removed their title", who)
		}
	}

	// Only true means anything, and not together with a removal.
	if code, _ := own(map[string]interface{}{"allow_title": false}); code != http.StatusBadRequest {
		t.Errorf("allow_title false: got %d, want 400", code)
	}
	if code, _ := own(map[string]interface{}{"allow_title": true, "title": ""}); code != http.StatusBadRequest {
		t.Errorf("allow_title with a removal: got %d, want 400", code)
	}

	// The holder allows a title again, where they removed it.
	code, body = own(map[string]interface{}{"allow_title": true})
	if code != http.StatusOK || body["title_declined"] != false {
		t.Fatalf("allowing: %d %v", code, body)
	}
	if code, said := give("Treasurer"); code != http.StatusOK {
		t.Fatalf("giving a title once allowed: %d %s", code, said)
	}

	// It ends with the membership, like the title: a person who comes back
	// starts with nothing refused.
	if code, _ := own(map[string]interface{}{"title": ""}); code != http.StatusOK {
		t.Fatal("removing again")
	}
	mustExec(t, db, "UPDATE memberships SET status = 'left' WHERE id = ?", mem)
	var declines int
	scanOne(t, db, &declines, "SELECT declines_title FROM memberships WHERE id = ?", mem)
	if declines != 0 {
		t.Error("a membership that ended still refuses a title")
	}
	mustExec(t, db, "UPDATE memberships SET status = 'active' WHERE id = ?", mem)
	if code, _ := give("Treasurer"); code != http.StatusOK {
		t.Errorf("a member who came back cannot be given a title: %d", code)
	}

	// A demotion to follower ends it too, and a follower cannot set it.
	if code, _ := own(map[string]interface{}{"title": ""}); code != http.StatusOK {
		t.Fatal("removing a third time")
	}
	mustExec(t, db, "UPDATE memberships SET role = 'follower' WHERE id = ?", mem)
	scanOne(t, db, &declines, "SELECT declines_title FROM memberships WHERE id = ?", mem)
	if declines != 0 {
		t.Error("a follower's row still refuses a title")
	}
	if code, _ := own(map[string]interface{}{"title": ""}); code != http.StatusOK {
		t.Errorf("a follower sending an empty title: %d", code)
	}
	scanOne(t, db, &declines, "SELECT declines_title FROM memberships WHERE id = ?", mem)
	if declines != 0 {
		t.Error("a follower's row was marked as refusing a title")
	}
}
