package handler_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// What an independent review of the names and titles found
// (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md,
// decision 8).

// A name that draws the same as somebody else's is somebody else's name,
// whatever its bytes are.
func TestPatchName_ALookalikeIsTheSameName(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "lkowner", "member")
	sam, samTok := createTestUser(t, db, "lksam", "member")
	node := createTestNode(t, db, owner.ID, "Lookalikes", "lk-node", "open")
	createTestMembership(t, db, owner.ID, node, "admin", "active")
	mem := createTestMembership(t, db, sam.ID, node, "member", "active")
	mustExec(t, db, "UPDATE users SET display_name = 'Émile Rivera' WHERE id = ?", owner.ID)
	mustExec(t, db, "UPDATE memberships SET patch_name = 'The Chair' WHERE user_id = ? AND node_id = ?", owner.ID, node)

	try := func(name string) int {
		r := authedRequest("PATCH", "/api/v1/users/me/memberships/"+node, map[string]string{"patch_name": name}, samTok)
		return serveMux(t, db, "PATCH", "/api/v1/users/me/memberships/{nodeId}", handler.UpdateMyMembership(db), r).Code
	}
	for _, c := range []struct {
		why, name string
		want      int
	}{
		{"a zero-width space in an admin's account name", "Émile\u200b Rivera", http.StatusConflict},
		{"a word joiner in it", "Émile Riv\u2060era", http.StatusConflict},
		{"a byte order mark before it", "\ufeffÉmile Rivera", http.StatusConflict},
		{"a soft hyphen in it", "Émi\u00adle Rivera", http.StatusConflict},
		{"capitals outside ASCII", "ÉMILE RIVERA", http.StatusConflict},
		{"a decomposed accent", "E\u0301mile Rivera", http.StatusConflict},
		{"a no-break space", "Émile\u00a0Rivera", http.StatusConflict},
		{"fullwidth letters in a patch name", "Ｔｈｅ Ｃｈａｉｒ", http.StatusConflict},
		{"a zero-width joiner in a patch name", "The\u200d Chair", http.StatusConflict},
		{"a username with a zero-width space", "lk\u200bowner", http.StatusConflict},
		{"the patch's own name", "lookalikes", http.StatusConflict},
		{"the patch's own name, hidden character", "Look\u200balikes", http.StatusConflict},
		{"the tombstone label with a zero-width space", "Deleted\u200b account", http.StatusBadRequest},
		{"the hidden label with a word joiner", "Hidden member\u2060", http.StatusBadRequest},
		{"the hidden label with a byte order mark", "\ufeffHidden member", http.StatusBadRequest},
		{"a role word", "Admin", http.StatusBadRequest},
		{"a role word in fullwidth", "ＡＤＭＩＮ", http.StatusBadRequest},
		{"a role word with a hidden character", "mem\u200bber", http.StatusBadRequest},
		{"another role word", "FOLLOWER", http.StatusBadRequest},
		{"a private-use character", "Sam\ue000", http.StatusBadRequest},
		{"a name of their own with a joiner in it", "Stage\u200b Name", http.StatusOK},
	} {
		if got := try(c.name); got != c.want {
			t.Errorf("%s (%q): got %d, want %d", c.why, c.name, got, c.want)
		}
	}
	// What is stored is what is drawn.
	var stored string
	scanOne(t, db, &stored, "SELECT COALESCE(patch_name,'') FROM memberships WHERE id = ?", mem)
	if stored != "Stage Name" {
		t.Errorf("stored %q, want the name without the invisible character", stored)
	}
	// Nothing but invisible characters is no name: it clears.
	if got := try("\u200b\u2060\ufeff"); got != http.StatusOK {
		t.Fatalf("an invisible name: %d", got)
	}
	scanOne(t, db, &stored, "SELECT COALESCE(patch_name,'') FROM memberships WHERE id = ?", mem)
	if stored != "" {
		t.Errorf("an invisible name was stored as %q", stored)
	}
}

// Spacing does not make a second name. An invisible character is dropped
// where it stands, so one put in place of the space closes the gap: the name
// stored would be the other member's with the space taken out. Both
// directions are refused, against a patch name, an account name, a username
// and the patch's own name.
func TestPatchName_SpacingDoesNotMakeASecondName(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "superorganizer", "member")
	other, _ := createTestUser(t, db, "spother", "member")
	sam, samTok := createTestUser(t, db, "spsam", "member")
	node := createTestNode(t, db, owner.ID, "Orange Street Players", "sp-node", "open")
	createTestMembership(t, db, owner.ID, node, "admin", "active")
	createTestMembership(t, db, other.ID, node, "member", "active")
	mem := createTestMembership(t, db, sam.ID, node, "member", "active")
	mustExec(t, db, "UPDATE users SET display_name = 'Super Organizer' WHERE id = ?", owner.ID)
	mustExec(t, db, "UPDATE users SET display_name = 'MaryAnn' WHERE id = ?", other.ID)
	mustExec(t, db, "UPDATE memberships SET patch_name = 'The Chair' WHERE user_id = ? AND node_id = ?", owner.ID, node)
	mustExec(t, db, "UPDATE memberships SET patch_name = 'Boxoffice' WHERE user_id = ? AND node_id = ?", other.ID, node)

	try := func(name string) (int, string) {
		r := authedRequest("PATCH", "/api/v1/users/me/memberships/"+node, map[string]string{"patch_name": name}, samTok)
		w := serveMux(t, db, "PATCH", "/api/v1/users/me/memberships/{nodeId}", handler.UpdateMyMembership(db), r)
		return w.Code, w.Body.String()
	}
	const someones = "someone else in this patch already goes by that name"
	const thePatchs = "that is the patch's own name"
	for _, c := range []struct {
		why, name string
		want      int
		says      string
	}{
		{"an account name, a zero-width space for its space", "Super\u200bOrganizer", http.StatusConflict, someones},
		{"an account name with the space taken out", "SuperOrganizer", http.StatusConflict, someones},
		{"an account name, closed up and in capitals", "SUPERORGANIZER", http.StatusConflict, someones},
		{"an account name with a space put in", "Mary Ann", http.StatusConflict, someones},
		{"an account name with a space at every letter", "M a r y A n n", http.StatusConflict, someones},
		{"a patch name with the space taken out", "TheChair", http.StatusConflict, someones},
		{"a patch name with a space put in", "Box Office", http.StatusConflict, someones},
		{"a username with a space put in", "Super Organizer", http.StatusConflict, someones},
		{"a username with a space put in elsewhere", "sp other", http.StatusConflict, someones},
		{"the patch's own name", "Orange Street Players", http.StatusConflict, thePatchs},
		{"the patch's own name closed up", "OrangeStreetPlayers", http.StatusConflict, thePatchs},
		{"the patch's own name, a zero-width space for a space", "Orange\u200bStreet Players", http.StatusConflict, thePatchs},
		{"a role word with a space put in", "Ad min", http.StatusBadRequest, "Patchwork uses itself"},
		{"the tombstone label closed up", "DeletedAccount", http.StatusBadRequest, "Patchwork uses itself"},
		{"a name that only shares a word", "Super", http.StatusOK, ""},
		{"a name of their own, with its spaces", "Mary Anne  Rivers", http.StatusOK, ""},
	} {
		got, body := try(c.name)
		if got != c.want {
			t.Errorf("%s (%q): got %d, want %d", c.why, c.name, got, c.want)
			continue
		}
		if c.says != "" && !strings.Contains(body, c.says) {
			t.Errorf("%s (%q): answered %s, want it to say %q", c.why, c.name, body, c.says)
		}
		if c.says == thePatchs && strings.Contains(body, "someone else") {
			t.Errorf("%s (%q): blamed a member for the patch's own name: %s", c.why, c.name, body)
		}
	}
	// Only the comparison ignores spacing: what is stored keeps its spaces.
	var stored string
	scanOne(t, db, &stored, "SELECT COALESCE(patch_name,'') FROM memberships WHERE id = ?", mem)
	if stored != "Mary Anne Rivers" {
		t.Errorf("stored %q, want the name with its spaces kept", stored)
	}
}

// The role words are refused as a title whatever their spacing.
func TestTitle_SpacingDoesNotHideARoleWord(t *testing.T) {
	db := setupTestDB(t)
	owner, ownerTok := createTestUser(t, db, "tsowner", "member")
	sam, _ := createTestUser(t, db, "tssam", "member")
	node := createTestNode(t, db, owner.ID, "Title Spacing", "ts-node", "open")
	createTestMembership(t, db, owner.ID, node, "admin", "active")
	mem := createTestMembership(t, db, sam.ID, node, "member", "active")

	for _, c := range []struct {
		why, title string
		want       int
	}{
		{"a space put in", "Ad min", http.StatusBadRequest},
		{"a space at every letter", "A D M I N", http.StatusBadRequest},
		{"another role word, opened up", "Mem ber", http.StatusBadRequest},
		{"a no-break space put in", "Follow\u00a0er", http.StatusBadRequest},
		{"a title that holds a role word among others", "Admin Liaison", http.StatusOK},
		{"an honest title of two words", "Box Office", http.StatusOK},
	} {
		if got := patchTitle(t, db, "ts-node", sam.ID, ownerTok, c.title); got != c.want {
			t.Errorf("%s (%q): got %d, want %d", c.why, c.title, got, c.want)
		}
	}
	var stored string
	scanOne(t, db, &stored, "SELECT COALESCE(title_label,'') FROM memberships WHERE id = ?", mem)
	if stored != "Box Office" {
		t.Errorf("stored %q, want the title with its space kept", stored)
	}
}

// A title gets the same cleaning, so a role word cannot be smuggled into one.
func TestTitle_ALookalikeRoleWordIsRefused(t *testing.T) {
	db := setupTestDB(t)
	owner, ownerTok := createTestUser(t, db, "tlowner", "member")
	sam, _ := createTestUser(t, db, "tlsam", "member")
	node := createTestNode(t, db, owner.ID, "Title Lookalikes", "tl-node", "open")
	createTestMembership(t, db, owner.ID, node, "admin", "active")
	mem := createTestMembership(t, db, sam.ID, node, "member", "active")

	for _, c := range []struct {
		why, title string
		want       int
	}{
		{"a zero-width space", "Adm\u200bin", http.StatusBadRequest},
		{"a word joiner", "Admin\u2060", http.StatusBadRequest},
		{"a byte order mark", "\ufeffadmin", http.StatusBadRequest},
		{"fullwidth", "ＡＤＭＩＮ", http.StatusBadRequest},
		{"another role word", "Mem\u00adber", http.StatusBadRequest},
		{"a private-use character", "Treasurer\ue000", http.StatusBadRequest},
		{"an honest title with a joiner in it", "Trea\u200bsurer", http.StatusOK},
	} {
		if got := patchTitle(t, db, "tl-node", sam.ID, ownerTok, c.title); got != c.want {
			t.Errorf("%s (%q): got %d, want %d", c.why, c.title, got, c.want)
		}
	}
	var stored string
	scanOne(t, db, &stored, "SELECT COALESCE(title_label,'') FROM memberships WHERE id = ?", mem)
	if stored != "Treasurer" {
		t.Errorf("stored %q, want the title without the invisible character", stored)
	}
}

// nameAndTitle reads what a membership carries.
func nameAndTitle(t *testing.T, rig adminDecidesRig, userID string) (name, title string) {
	t.Helper()
	if err := rig.db.QueryRow(`SELECT COALESCE(patch_name,''), COALESCE(title_label,'') FROM memberships
		WHERE node_id = ? AND user_id = ?`, rig.nodeID, userID).Scan(&name, &title); err != nil {
		t.Fatalf("read membership: %v", err)
	}
	return name, title
}

// An interim ban is not an ending yet: "back as you were" includes the name
// the room knows the person by and the title it gave them.
func TestInterimBan_KeepsNameAndTitleUnlessTheVoteCarries(t *testing.T) {
	give := func(t *testing.T, rig adminDecidesRig) {
		t.Helper()
		mustExec(t, rig.db, "UPDATE memberships SET patch_name = 'Stage Name', title_label = 'Treasurer' WHERE node_id = ? AND user_id = ?",
			rig.nodeID, rig.memberID)
	}
	interim := func(t *testing.T, rig adminDecidesRig, extra map[string]any) string {
		t.Helper()
		body := map[string]any{"interim_ban": true}
		for k, v := range extra {
			body[k] = v
		}
		code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, body)
		if code != http.StatusCreated {
			t.Fatalf("interim ban: %d %s", code, id)
		}
		if _, status, _ := standing(t, rig.db, rig.nodeID, rig.memberID); status != "banned" {
			t.Fatalf("the interim ban did not take effect: %q", status)
		}
		if name, title := nameAndTitle(t, rig, rig.memberID); name != "Stage Name" || title != "Treasurer" {
			t.Fatalf("held out while the members vote, the row carries %q / %q", name, title)
		}
		return id
	}
	kept := func(t *testing.T, rig adminDecidesRig) {
		t.Helper()
		if _, status, _ := standing(t, rig.db, rig.nodeID, rig.memberID); status != "active" {
			t.Fatalf("not back in the room: %q", status)
		}
		if name, title := nameAndTitle(t, rig, rig.memberID); name != "Stage Name" || title != "Treasurer" {
			t.Errorf("back as they were, but with %q / %q", name, title)
		}
	}
	gone := func(t *testing.T, rig adminDecidesRig, userID string) {
		t.Helper()
		if name, title := nameAndTitle(t, rig, userID); name != "" || title != "" {
			t.Errorf("out of the patch, the row still carries %q / %q", name, title)
		}
	}

	t.Run("the vote fails", func(t *testing.T) {
		rig := newTemplateRig(t, "casual", "ib-fail")
		give(t, rig)
		id := interim(t, rig, nil)
		// While the vote runs the room goes on reading the name it knows.
		r := authedRequest("GET", "/api/v1/proposals/"+id, nil, rig.adminTok)
		w := serveOptionalMux(t, rig.db, "GET", "/api/v1/proposals/{id}", handler.GetProposal(rig.db), r)
		if got := decodeJSON(t, w)["target_user_name"]; got != "Stage Name" {
			t.Errorf("during the vote the proposal names them %q", got)
		}
		voteOn(t, rig.db, id, rig.member2Tok, "reject")
		settle(t, rig.db, id)
		kept(t, rig)
	})
	t.Run("the vote lapses", func(t *testing.T) {
		rig := newTemplateRig(t, "collaborative", "ib-lapse")
		give(t, rig)
		id := interim(t, rig, nil)
		settle(t, rig.db, id)
		kept(t, rig)
	})
	t.Run("the proposal is withdrawn", func(t *testing.T) {
		rig := newTemplateRig(t, "casual", "ib-withdraw")
		give(t, rig)
		id := interim(t, rig, nil)
		r := authedRequest("POST", "/api/v1/proposals/"+id+"/withdraw", nil, rig.adminTok)
		if w := serveMux(t, rig.db, "POST", "/api/v1/proposals/{id}/withdraw", handler.WithdrawProposal(rig.db), r); w.Code != http.StatusOK {
			t.Fatalf("withdraw: %d %s", w.Code, w.Body.String())
		}
		kept(t, rig)
	})
	t.Run("an admin lifts it", func(t *testing.T) {
		rig := newTemplateRig(t, "casual", "ib-lift")
		give(t, rig)
		interim(t, rig, nil)
		if code, body := updateMember(t, rig.db, rig.slug, rig.memberID, rig.adminTok, map[string]any{"status": "left"}); code != http.StatusOK {
			t.Fatalf("lift: %d %s", code, body)
		}
		kept(t, rig)
	})
	t.Run("the vote carries a removal", func(t *testing.T) {
		rig := newTemplateRig(t, "casual", "ib-carry-remove")
		give(t, rig)
		id := interim(t, rig, nil)
		voteOn(t, rig.db, id, rig.adminTok, "approve")
		voteOn(t, rig.db, id, rig.member2Tok, "approve")
		settle(t, rig.db, id)
		if _, status, _ := standing(t, rig.db, rig.nodeID, rig.memberID); status != "left" {
			t.Fatalf("a carried removal: %q", status)
		}
		gone(t, rig, rig.memberID)
	})
	t.Run("the vote carries a ban", func(t *testing.T) {
		rig := newTemplateRig(t, "casual", "ib-carry-ban")
		give(t, rig)
		id := interim(t, rig, map[string]any{"removal": "ban", "ban_days": 30})
		voteOn(t, rig.db, id, rig.adminTok, "approve")
		voteOn(t, rig.db, id, rig.member2Tok, "approve")
		settle(t, rig.db, id)
		if _, status, until := standing(t, rig.db, rig.nodeID, rig.memberID); status != "banned" || until == "" {
			t.Fatalf("a carried ban: %q until %q", status, until)
		}
		gone(t, rig, rig.memberID)
	})
	// Every ending that was an ending before still is one.
	t.Run("a plain ban, a removal, leaving and a demotion still clear", func(t *testing.T) {
		rig := newTemplateRig(t, "casual", "ib-plain")
		for _, change := range []string{"status = 'banned'", "status = 'left'", "role = 'follower'"} {
			mustExec(t, rig.db, "UPDATE memberships SET status = 'active', role = 'member' WHERE node_id = ? AND user_id = ?", rig.nodeID, rig.member2ID)
			mustExec(t, rig.db, "UPDATE memberships SET patch_name = 'Other', title_label = 'Booking' WHERE node_id = ? AND user_id = ?", rig.nodeID, rig.member2ID)
			mustExec(t, rig.db, "UPDATE memberships SET "+change+" WHERE node_id = ? AND user_id = ?", rig.nodeID, rig.member2ID)
			if name, title := nameAndTitle(t, rig, rig.member2ID); name != "" || title != "" {
				t.Errorf("after %s the row still carries %q / %q", change, name, title)
			}
		}
		// And somebody else's open interim ban protects nobody but its subject.
		give(t, rig)
		interim(t, rig, nil)
		mustExec(t, rig.db, "UPDATE memberships SET status = 'active', role = 'member', patch_name = 'Other', title_label = 'Booking' WHERE node_id = ? AND user_id = ?", rig.nodeID, rig.member2ID)
		mustExec(t, rig.db, "UPDATE memberships SET status = 'banned' WHERE node_id = ? AND user_id = ?", rig.nodeID, rig.member2ID)
		gone(t, rig, rig.member2ID)
	})
}

// A leadership record stores the names it lists, and a stored name outlives
// the membership a patch name ends with: it is the account's name.
func TestAttestation_StoresTheAccountNameNotThePatchName(t *testing.T) {
	db := setupTestDB(t)
	admin, adminTok := createTestUser(t, db, "anadmin", "member")
	sam, _ := createTestUser(t, db, "ansam", "member")
	node := elsewhereNode(t, db, admin.ID, "Att Names", "att-names")
	createTestMembership(t, db, admin.ID, node, "admin", "active")
	createTestMembership(t, db, sam.ID, node, "member", "active")
	mustExec(t, db, "UPDATE users SET display_name = 'Account Name' WHERE id = ?", sam.ID)
	mustExec(t, db, "UPDATE memberships SET patch_name = 'Stage Name' WHERE node_id = ? AND user_id = ?", node, sam.ID)

	res := recordAttestation(t, db, "att-names", adminTok, map[string]interface{}{
		"decided_at": "2026-12-01", "summary": "Annual meeting.",
		"names": []map[string]interface{}{{"user_id": admin.ID}, {"user_id": sam.ID}},
	})
	if res.Code != http.StatusCreated && res.Code != http.StatusOK {
		t.Fatalf("record: %d %s", res.Code, res.Body)
	}
	var stored string
	scanOne(t, db, &stored, `SELECT an.display_name FROM attestation_names an
		JOIN attestations a ON a.id = an.attestation_id WHERE a.node_id = ? AND an.user_id = ?`, node, sam.ID)
	if stored != "Account Name" {
		t.Errorf("the record stored %q", stored)
	}
}
