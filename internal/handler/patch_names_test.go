package handler_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// A person may go by another name in a patch
// (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md).

func memberRow(t *testing.T, items []interface{}, username string) map[string]interface{} {
	t.Helper()
	for _, it := range items {
		m := it.(map[string]interface{})
		if m["username"] == username {
			return m
		}
	}
	t.Fatalf("no row for %s in %v", username, items)
	return nil
}

func TestPatchName_ShownInThatPatchAndNowhereElse(t *testing.T) {
	db := setupTestDB(t)
	owner, ownerTok := createTestUser(t, db, "pnowner", "member")
	sam, samTok := createTestUser(t, db, "pnsam", "member")
	band := createTestNode(t, db, owner.ID, "The Band", "pn-band", "open")
	assoc := createTestNode(t, db, owner.ID, "The Association", "pn-assoc", "open")
	mustExec(t, db, "UPDATE nodes SET public_member_list = 'everyone' WHERE id IN (?, ?)", band, assoc)
	createTestMembership(t, db, owner.ID, band, "admin", "active")
	createTestMembership(t, db, sam.ID, band, "member", "active")
	createTestMembership(t, db, sam.ID, assoc, "member", "active")

	r := authedRequest("PATCH", "/api/v1/users/me/memberships/"+band, map[string]string{"patch_name": "  Stage   Name "}, samTok)
	w := serveMux(t, db, "PATCH", "/api/v1/users/me/memberships/{nodeId}", handler.UpdateMyMembership(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("set name: %d %s", w.Code, w.Body.String())
	}
	if got := decodeJSON(t, w)["patch_name"]; got != "Stage Name" {
		t.Fatalf("name is trimmed and collapsed, got %q", got)
	}

	list := func(slug, query, token string) []interface{} {
		r := authedRequest("GET", "/api/v1/nodes/"+slug+"/members"+query, nil, token)
		w := serveOptionalMux(t, db, "GET", "/api/v1/nodes/{slug}/members", handler.ListMembers(db), r)
		items, _ := decodeJSON(t, w)["items"].([]interface{})
		return items
	}

	// In the band, to a member and to a signed-out reader alike.
	for _, token := range []string{ownerTok, ""} {
		row := memberRow(t, list("pn-band", "", token), "pnsam")
		if row["display_name"] != "Stage Name" || row["patch_name"] != "Stage Name" {
			t.Errorf("band row (token %q) = %v", token, row)
		}
	}
	// The search finds them by the name a reader sees, and by their handle.
	for _, q := range []string{"stage", "pnsam"} {
		if items := list("pn-band", "?search="+q, ownerTok); len(items) != 1 {
			t.Errorf("search %q found %d rows", q, len(items))
		}
	}
	// In the association they are who their account says.
	row := memberRow(t, list("pn-assoc", "", ""), "pnsam")
	if row["display_name"] != sam.DisplayName || row["patch_name"] != "" {
		t.Errorf("association row = %v", row)
	}
	// And the profile is the account's page.
	pr := authedRequest("GET", "/api/v1/users/pnsam", nil, "")
	pw := servePublicMux(t, "GET", "/api/v1/users/{username}", handler.GetUserProfile(db), pr)
	if body := pw.Body.String(); strings.Contains(body, "Stage Name") {
		t.Errorf("the profile carries a patch name: %s", body)
	}
}

func TestPatchName_Refusals(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "rfowner", "member")
	sam, samTok := createTestUser(t, db, "rfsam", "member")
	fan, fanTok := createTestUser(t, db, "rffan", "member")
	node := createTestNode(t, db, owner.ID, "Refusals", "rf-node", "open")
	createTestMembership(t, db, owner.ID, node, "admin", "active")
	createTestMembership(t, db, sam.ID, node, "member", "active")
	createTestMembership(t, db, fan.ID, node, "follower", "active")
	mustExec(t, db, "UPDATE memberships SET patch_name = 'The Chair' WHERE user_id = ? AND node_id = ?", owner.ID, node)

	try := func(token, name string) int {
		r := authedRequest("PATCH", "/api/v1/users/me/memberships/"+node, map[string]string{"patch_name": name}, token)
		return serveMux(t, db, "PATCH", "/api/v1/users/me/memberships/{nodeId}", handler.UpdateMyMembership(db), r).Code
	}
	cases := []struct {
		why, token, name string
		want             int
	}{
		{"another member's patch name", samTok, "the chair", http.StatusConflict},
		{"another member's username", samTok, "RFOWNER", http.StatusConflict},
		{"another member's account name", samTok, owner.DisplayName, http.StatusConflict},
		{"the tombstone label", samTok, "deleted account", http.StatusBadRequest},
		{"the hidden label", samTok, "Hidden member", http.StatusBadRequest},
		{"too long", samTok, strings.Repeat("a", 51), http.StatusBadRequest},
		{"a follower", fanTok, "Fan", http.StatusConflict},
		{"their own account name", samTok, sam.DisplayName, http.StatusOK},
		{"clearing", samTok, "", http.StatusOK},
	}
	for _, c := range cases {
		if got := try(c.token, c.name); got != c.want {
			t.Errorf("%s: got %d, want %d", c.why, got, c.want)
		}
	}
}

// The name ends with the membership, whichever way the membership ends.
func TestPatchName_EndsWithTheMembership(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "enowner", "member")
	node := createTestNode(t, db, owner.ID, "Endings", "en-node", "open")
	for i, change := range []string{
		"status = 'left'", "status = 'banned'", "role = 'follower'",
	} {
		u, _ := createTestUser(t, db, "enuser"+string(rune('a'+i)), "member")
		mem := createTestMembership(t, db, u.ID, node, "member", "active")
		mustExec(t, db, "UPDATE memberships SET patch_name = 'Someone' WHERE id = ?", mem)
		if _, err := db.Exec("UPDATE memberships SET "+change+" WHERE id = ?", mem); err != nil {
			t.Fatal(err)
		}
		var left int
		scanOne(t, db, &left, "SELECT COUNT(*) FROM memberships WHERE id = ? AND patch_name IS NOT NULL", mem)
		if left != 0 {
			t.Errorf("after %s the name is still on the row", change)
		}
	}
	// A promotion is not an ending.
	u, _ := createTestUser(t, db, "enkept", "member")
	mem := createTestMembership(t, db, u.ID, node, "member", "active")
	mustExec(t, db, "UPDATE memberships SET patch_name = 'Kept' WHERE id = ?", mem)
	mustExec(t, db, "UPDATE memberships SET role = 'admin' WHERE id = ?", mem)
	var name string
	scanOne(t, db, &name, "SELECT COALESCE(patch_name,'') FROM memberships WHERE id = ?", mem)
	if name != "Kept" {
		t.Errorf("a promotion cleared the name")
	}
}

func TestPatchName_AnAdminClearsAndNeverSets(t *testing.T) {
	db := setupTestDB(t)
	tellingPeople(t, db)
	owner, ownerTok := createTestUser(t, db, "arowner", "member")
	sam, _ := createTestUser(t, db, "arsam", "member")
	_, stewardTok := createTestUser(t, db, "arsteward", "admin")
	node := createTestNode(t, db, owner.ID, "Resets", "ar-node", "open")
	createTestMembership(t, db, owner.ID, node, "admin", "active")
	mem := createTestMembership(t, db, sam.ID, node, "member", "active")
	mustExec(t, db, "UPDATE memberships SET patch_name = 'Not The Owner' WHERE id = ?", mem)

	patch := func(token, name string) int {
		r := authedRequest("PATCH", "/api/v1/nodes/ar-node/members/"+sam.ID, map[string]string{"patch_name": name}, token)
		return serveMux(t, db, "PATCH", "/api/v1/nodes/{slug}/members/{userId}", handler.UpdateMember(db), r).Code
	}
	if got := patch(ownerTok, "Something Else"); got != http.StatusBadRequest {
		t.Errorf("an admin setting a name: got %d, want 400", got)
	}
	if got := patch(stewardTok, ""); got != http.StatusForbidden {
		t.Errorf("an instance admin with no role here: got %d, want 403", got)
	}
	if got := patch(ownerTok, ""); got != http.StatusOK {
		t.Fatalf("an admin clearing a name: got %d", got)
	}
	var name string
	scanOne(t, db, &name, "SELECT COALESCE(patch_name,'') FROM memberships WHERE id = ?", mem)
	if name != "" {
		t.Errorf("the name survived the reset: %q", name)
	}
	if title, _, _ := noticeFor(t, db, sam.ID, "membership.name_reset"); !strings.Contains(title, "Resets") {
		t.Errorf("the member was told %q", title)
	}
	var logged int
	scanOne(t, db, &logged, "SELECT COUNT(*) FROM audit_log WHERE action = 'membership.patch_name_reset' AND entity_id = ?", mem)
	if logged != 1 {
		t.Errorf("reset audited %d times", logged)
	}
}

// Files whose every named person is a participant in one patch. A query
// there that reaches for displayNameExpr shows the account's name where the
// room expects the patch's, and nothing else would notice.
func TestPatchScopedSurfacesNameMembersThroughThePatchHelper(t *testing.T) {
	for _, f := range []string{
		"notices.go", "comments.go", "proposals.go", "proposal_create.go", "proposal_resolve.go", "proposal_get.go",
		"proposal_vote.go", "proposal_withdraw.go", "proposal_update.go", "revisions.go", "governance_record.go",
		"seats.go", "election_view.go", "attestations.go", "amendment_attestations.go", "activity.go",
		"mentions.go", "moderation_log.go", "help_config_read.go",
	} {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(src), "displayNameExpr(") {
			t.Errorf("%s names a person with displayNameExpr; on a patch's own surface use patchNameExpr", f)
		}
	}
}

// Memberships never federate, and a patch name is a column on one.
func TestPatchNameNeverFederates(t *testing.T) {
	files, _ := filepath.Glob("../ap/*.go")
	more, _ := filepath.Glob("ap*.go")
	if len(files) == 0 {
		t.Fatal("found no ActivityPub sources to check")
	}
	for _, f := range append(files, more...) {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, _ := os.ReadFile(f)
		for _, word := range []string{"patch_name", "patchNameExpr", "nameInPatch", "personNameIn"} {
			if strings.Contains(string(src), word) {
				t.Errorf("%s reads a per-patch name (%s); nothing federated may carry one", f, word)
			}
		}
	}
}
