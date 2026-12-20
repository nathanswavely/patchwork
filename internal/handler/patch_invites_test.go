package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// A patch can be joined by a link or an emailed invitation
// (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md). These pin the
// three rules the record states: a link admits nobody until a signed-in
// person joins, it never outranks a ban, and only the patch's own admins
// hold it.

func setInviteLink(t *testing.T, db *database.DB, slug, token string, body any) (map[string]any, int) {
	t.Helper()
	r := authedRequest("PUT", "/api/v1/nodes/"+slug+"/invite-link", body, token)
	w := serveMux(t, db, "PUT", "/api/v1/nodes/{slug}/invite-link", handler.SetPatchInviteLink(db, outreachCfg(true)), r)
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp, w.Code
}

func linkToken(t *testing.T, resp map[string]any) string {
	t.Helper()
	link, _ := resp["link"].(map[string]any)
	tok, _ := link["token"].(string)
	if tok == "" {
		t.Fatalf("no link token in %v", resp)
	}
	return tok
}

func acceptInvite(t *testing.T, db *database.DB, inviteToken, sessionToken string, body any) (map[string]any, int) {
	t.Helper()
	r := authedRequest("POST", "/api/v1/patch-invites/"+inviteToken+"/accept", body, sessionToken)
	w := serveMux(t, db, "POST", "/api/v1/patch-invites/{token}/accept", handler.AcceptPatchInvite(db), r)
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp, w.Code
}

func membershipOf(t *testing.T, db *database.DB, userID, nodeID string) (role, status string, visible bool) {
	t.Helper()
	_ = db.QueryRow("SELECT role, status, visible FROM memberships WHERE user_id = ? AND node_id = ?", userID, nodeID).Scan(&role, &status, &visible)
	return
}

func TestPatchInviteLinkIsThePatchAdminsAlone(t *testing.T) {
	db := setupTestDB(t)
	f := newInviteFixture(t, db, "link-room")
	for name, tok := range map[string]string{
		"member": f.memberToken, "follower": f.followerToken, "stranger": f.strangerToken, "instance admin with no role": f.siteToken,
	} {
		if _, code := setInviteLink(t, db, f.slug, tok, nil); code != http.StatusNotFound {
			t.Errorf("%s making a link: got %d, want 404", name, code)
		}
		r := authedRequest("GET", "/api/v1/nodes/"+f.slug+"/invites", nil, tok)
		if w := serveMux(t, db, "GET", "/api/v1/nodes/{slug}/invites", handler.ListPatchInvites(db, outreachCfg(true)), r); w.Code != http.StatusNotFound {
			t.Errorf("%s reading invites: got %d, want 404", name, w.Code)
		}
	}
	if _, code := setInviteLink(t, db, f.slug, f.adminToken, map[string]int{"days": 3}); code != http.StatusBadRequest {
		t.Errorf("a lifetime that is not 1, 7 or 30: got %d, want 400", code)
	}
}

func TestPatchInviteLinkAdmitsOnlyOnJoin(t *testing.T) {
	db := setupTestDB(t)
	f := newInviteFixture(t, db, "link-join")
	resp, code := setInviteLink(t, db, f.slug, f.adminToken, nil)
	if code != http.StatusOK {
		t.Fatalf("make link: %d", code)
	}
	tok := linkToken(t, resp)

	// Reading the page, signed out, spends and admits nothing.
	r := httptest.NewRequest("GET", "/api/v1/patch-invites/"+tok, nil)
	w := servePublicMux(t, "GET", "/api/v1/patch-invites/{token}", middleware.AuthOptional(db, handler.GetPatchInvite(db)), r)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"slug":"link-join"`) {
		t.Fatalf("read invite: %d %s", w.Code, w.Body.String())
	}
	if _, status, _ := membershipOf(t, db, f.invitee, f.nodeID); status != "" {
		t.Fatalf("reading the page made a row: status %q", status)
	}

	// Joining makes a member on an invite-only patch, unlisted as asked.
	hidden := false
	if _, code := acceptInvite(t, db, tok, f.inviteeToken, map[string]any{"visible": hidden}); code != http.StatusOK {
		t.Fatalf("accept: %d", code)
	}
	role, status, visible := membershipOf(t, db, f.invitee, f.nodeID)
	if role != "member" || status != "active" || visible {
		t.Errorf("after joining: role %q status %q visible %v, want member/active/hidden", role, status, visible)
	}
	if n := auditCount(t, db, f.invitee, "membership.join_by_invite"); n != 1 {
		t.Errorf("join_by_invite audit rows: %d, want 1", n)
	}

	// A link is used by many people, and a follower keeps their row.
	if _, code := acceptInvite(t, db, tok, f.followerToken, nil); code != http.StatusOK {
		t.Fatalf("follower accept: %d", code)
	}
	var uses int
	_ = db.QueryRow("SELECT use_count FROM patch_invites WHERE node_id = ?", f.nodeID).Scan(&uses)
	if uses != 2 {
		t.Errorf("use_count %d, want 2", uses)
	}
	// Somebody already in is told so and counts for nothing.
	if resp, code := acceptInvite(t, db, tok, f.memberToken, nil); code != http.StatusOK || resp["already_member"] != true {
		t.Errorf("member accepting: %d %v", code, resp)
	}
}

func TestPatchInviteLinkNeverOutranksABanOrAMove(t *testing.T) {
	db := setupTestDB(t)
	f := newInviteFixture(t, db, "link-ban")
	resp, _ := setInviteLink(t, db, f.slug, f.adminToken, nil)
	tok := linkToken(t, resp)

	createTestMembership(t, db, f.invitee, f.nodeID, "member", "banned")
	if _, code := acceptInvite(t, db, tok, f.inviteeToken, nil); code != http.StatusForbidden {
		t.Errorf("banned person accepting: got %d, want 403", code)
	}
	if _, status, _ := membershipOf(t, db, f.invitee, f.nodeID); status != "banned" {
		t.Errorf("ban did not hold: status %q", status)
	}

	if _, err := db.Exec("UPDATE nodes SET moved_to = 'https://elsewhere.example/patches/x' WHERE id = ?", f.nodeID); err != nil {
		t.Fatal(err)
	}
	if _, code := acceptInvite(t, db, tok, f.strangerToken, nil); code == http.StatusOK {
		t.Errorf("a patch that has moved took a join by link")
	}
	if _, code := setInviteLink(t, db, f.slug, f.adminToken, nil); code == http.StatusOK {
		t.Errorf("a patch that has moved made a new link")
	}
}

func TestPatchInviteLinkStopsWhenReplacedTurnedOffOrExpired(t *testing.T) {
	db := setupTestDB(t)
	f := newInviteFixture(t, db, "link-end")
	first, _ := setInviteLink(t, db, f.slug, f.adminToken, nil)
	old := linkToken(t, first)
	second, _ := setInviteLink(t, db, f.slug, f.adminToken, map[string]int{"days": 30})
	current := linkToken(t, second)
	if old == current {
		t.Fatal("a new link kept the old token")
	}
	if _, code := acceptInvite(t, db, old, f.inviteeToken, nil); code != http.StatusNotFound {
		t.Errorf("replaced link: got %d, want 404", code)
	}

	if _, err := db.Exec("UPDATE patch_invites SET expires_at = '2020-01-01T00:00:00.000Z' WHERE node_id = ?", f.nodeID); err != nil {
		t.Fatal(err)
	}
	if _, code := acceptInvite(t, db, current, f.inviteeToken, nil); code != http.StatusNotFound {
		t.Errorf("expired link: got %d, want 404", code)
	}

	third, _ := setInviteLink(t, db, f.slug, f.adminToken, nil)
	live := linkToken(t, third)
	r := authedRequest("DELETE", "/api/v1/nodes/"+f.slug+"/invite-link", nil, f.adminToken)
	if w := serveMux(t, db, "DELETE", "/api/v1/nodes/{slug}/invite-link", handler.EndPatchInviteLink(db, outreachCfg(true)), r); w.Code != http.StatusOK {
		t.Fatalf("turn off: %d", w.Code)
	}
	if _, code := acceptInvite(t, db, live, f.inviteeToken, nil); code != http.StatusNotFound {
		t.Errorf("link turned off: got %d, want 404", code)
	}
	if _, status, _ := membershipOf(t, db, f.invitee, f.nodeID); status != "" {
		t.Errorf("a dead link left a row behind: status %q", status)
	}
}

func sendInviteEmails(t *testing.T, db *database.DB, cfg *config.Config, slug, token string, emails []string) (map[string]any, int) {
	t.Helper()
	r := authedRequest("POST", "/api/v1/nodes/"+slug+"/invite-emails", map[string]any{"emails": emails}, token)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/invite-emails", handler.SendPatchInviteEmails(db, cfg), r)
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp, w.Code
}

var joinLinkPattern = regexp.MustCompile(`/join/([0-9a-f]+)`)

func TestPatchInviteEmailWorksOnceAndSaysTheSameForEveryAddress(t *testing.T) {
	db := setupTestDB(t)
	f := newInviteFixture(t, db, "mail-once")

	type sent struct{ to, msg string }
	var outbox []sent
	prev := handler.PatchInviteSendMail
	handler.PatchInviteSendMail = func(_ config.SMTP, to []string, msg []byte) error {
		outbox = append(outbox, sent{to[0], string(msg)})
		return nil
	}
	t.Cleanup(func() { handler.PatchInviteSendMail = prev })

	// Without a relay the route refuses, and says to use the link.
	if _, code := sendInviteEmails(t, db, outreachCfg(false), f.slug, f.adminToken, []string{"new@example.org"}); code != http.StatusConflict {
		t.Errorf("no SMTP: got %d, want 409", code)
	}
	if _, code := sendInviteEmails(t, db, outreachCfg(true), f.slug, f.memberToken, []string{"new@example.org"}); code != http.StatusNotFound {
		t.Errorf("member sending: got %d, want 404", code)
	}

	// One address has an account here and one does not. Same answer, one
	// mail each, and nothing in the response tells them apart.
	var inviteeEmail string
	_ = db.QueryRow("SELECT COALESCE(email,'') FROM users WHERE id = ?", f.invitee).Scan(&inviteeEmail)
	if inviteeEmail == "" {
		inviteeEmail = "invitee@example.org"
		if _, err := db.Exec("UPDATE users SET email = ? WHERE id = ?", inviteeEmail, f.invitee); err != nil {
			t.Fatal(err)
		}
	}
	resp, code := sendInviteEmails(t, db, outreachCfg(true), f.slug, f.adminToken, []string{" New@Example.org ", inviteeEmail})
	if code != http.StatusCreated {
		t.Fatalf("send: %d %v", code, resp)
	}
	if len(outbox) != 2 {
		t.Fatalf("mails sent: %d, want 2", len(outbox))
	}
	emails, _ := resp["emails"].([]any)
	if len(emails) != 2 {
		t.Fatalf("open email invitations listed: %d, want 2", len(emails))
	}
	for _, e := range emails {
		row := e.(map[string]any)
		for k := range row {
			if k != "id" && k != "email" && k != "sent_at" && k != "expires_at" && k != "invited_by" {
				t.Errorf("an emailed invitation row carries %q, which could say whether the address has an account", k)
			}
		}
	}
	// Only the hash is stored.
	var stored int
	_ = db.QueryRow("SELECT COUNT(*) FROM patch_invites WHERE node_id = ? AND kind = 'email' AND token IS NOT NULL", f.nodeID).Scan(&stored)
	if stored != 0 {
		t.Errorf("%d emailed invitations kept a readable token", stored)
	}

	m := joinLinkPattern.FindStringSubmatch(outbox[0].msg)
	if m == nil {
		t.Fatalf("no join link in the mail:\n%s", outbox[0].msg)
	}
	if !strings.Contains(outbox[0].msg, "https://quilt.test/join/") {
		t.Errorf("the link is not on the quilt's domain:\n%s", outbox[0].msg)
	}
	tok := m[1]
	if _, code := acceptInvite(t, db, tok, f.strangerToken, nil); code != http.StatusOK {
		t.Fatalf("first use: %d", code)
	}
	if _, code := acceptInvite(t, db, tok, f.inviteeToken, nil); code != http.StatusNotFound {
		t.Errorf("second use of an emailed link: got %d, want 404", code)
	}
	// Used, so the address is no longer held.
	var left int
	_ = db.QueryRow("SELECT COUNT(*) FROM patch_invites WHERE node_id = ? AND email = 'new@example.org'", f.nodeID).Scan(&left)
	if left != 0 {
		t.Errorf("a used invitation kept its address")
	}

	// Taking one back deletes it.
	var id string
	_ = db.QueryRow("SELECT id FROM patch_invites WHERE node_id = ? AND kind = 'email'", f.nodeID).Scan(&id)
	r := authedRequest("DELETE", "/api/v1/nodes/"+f.slug+"/invite-emails/"+id, nil, f.adminToken)
	if w := serveMux(t, db, "DELETE", "/api/v1/nodes/{slug}/invite-emails/{id}", handler.RescindPatchInviteEmail(db, outreachCfg(true)), r); w.Code != http.StatusOK {
		t.Errorf("rescind: %d", w.Code)
	}
	_ = db.QueryRow("SELECT COUNT(*) FROM patch_invites WHERE node_id = ?", f.nodeID).Scan(&left)
	if left != 0 {
		t.Errorf("rows left after rescind: %d", left)
	}

	// The audit log, which instance admins read, never holds an address.
	var leaked int
	_ = db.QueryRow("SELECT COUNT(*) FROM audit_log WHERE metadata LIKE '%example.org%'").Scan(&leaked)
	if leaked != 0 {
		t.Errorf("%d audit rows carry an invited address", leaked)
	}
}

func TestPatchInviteEmailRefusesBadInput(t *testing.T) {
	db := setupTestDB(t)
	f := newInviteFixture(t, db, "mail-bad")
	prev := handler.PatchInviteSendMail
	handler.PatchInviteSendMail = func(config.SMTP, []string, []byte) error { return nil }
	t.Cleanup(func() { handler.PatchInviteSendMail = prev })

	if _, code := sendInviteEmails(t, db, outreachCfg(true), f.slug, f.adminToken, []string{"not an address"}); code != http.StatusBadRequest {
		t.Errorf("bad address: got %d, want 400", code)
	}
	if _, code := sendInviteEmails(t, db, outreachCfg(true), f.slug, f.adminToken, nil); code != http.StatusBadRequest {
		t.Errorf("no addresses: got %d, want 400", code)
	}
	many := []string{}
	for i := 0; i < 11; i++ {
		many = append(many, string(rune('a'+i))+"@example.org")
	}
	if _, code := sendInviteEmails(t, db, outreachCfg(true), f.slug, f.adminToken, many); code != http.StatusBadRequest {
		t.Errorf("eleven addresses: got %d, want 400", code)
	}
}

// Concurrent acceptances of a single-use email invite admit at most one caller
// and never destroy a pre-existing username invitation or pending join request
// belonging to the caller who lost the race.
func TestAcceptPatchInviteEmailRacePreservesExistingMembershipState(t *testing.T) {
	db := setupTestDB(t)
	f := newInviteFixture(t, db, "mail-race")

	var outbox []string
	prev := handler.PatchInviteSendMail
	handler.PatchInviteSendMail = func(_ config.SMTP, _ []string, msg []byte) error {
		outbox = append(outbox, string(msg))
		return nil
	}
	t.Cleanup(func() { handler.PatchInviteSendMail = prev })

	if _, code := sendInviteEmails(t, db, outreachCfg(true), f.slug, f.adminToken, []string{"shared@example.org"}); code != http.StatusCreated {
		t.Fatalf("send invite: %d", code)
	}
	m := joinLinkPattern.FindStringSubmatch(outbox[0])
	if m == nil {
		t.Fatalf("no join link in mail")
	}
	tok := m[1]

	// Give f.invitee an existing username invitation and a second caller a
	// pending join request so whichever one loses the race keeps their state.
	requester, requesterToken := createTestUser(t, db, "mail-race-requester", "member")
	createTestMembership(t, db, f.invitee, f.nodeID, "member", "invited")
	createTestMembership(t, db, requester.ID, f.nodeID, "member", "pending")

	type result struct {
		who  string
		code int
	}
	resCh := make(chan result, 2)
	start := make(chan struct{})
	for _, tc := range []struct {
		who string
		tok string
	}{
		{"invitee", f.inviteeToken},
		{"requester", requesterToken},
	} {
		go func(who, sessionTok string) {
			<-start
			_, code := acceptInvite(t, db, tok, sessionTok, nil)
			resCh <- result{who, code}
		}(tc.who, tc.tok)
	}
	close(start)

	codes := map[string]int{}
	for i := 0; i < 2; i++ {
		r := <-resCh
		codes[r.who] = r.code
	}
	if !((codes["invitee"] == http.StatusOK && codes["requester"] == http.StatusNotFound) ||
		(codes["requester"] == http.StatusOK && codes["invitee"] == http.StatusNotFound)) {
		t.Fatalf("expected one 200 and one 404, got %v", codes)
	}
	if codes["invitee"] == http.StatusNotFound {
		if _, status, _ := membershipOf(t, db, f.invitee, f.nodeID); status != "invited" {
			t.Errorf("loser invitee lost pre-existing username invitation: status=%q, want invited", status)
		}
	}
	if codes["requester"] == http.StatusNotFound {
		if _, status, _ := membershipOf(t, db, requester.ID, f.nodeID); status != "pending" {
			t.Errorf("loser requester lost pre-existing pending join request: status=%q, want pending", status)
		}
	}
}

// If accepting the membership fails inside the transaction, the single-use
// email invite is rolled back and NOT burned.
func TestAcceptPatchInviteRollsBackEmailInviteOnFailure(t *testing.T) {
	db := setupTestDB(t)
	f := newInviteFixture(t, db, "mail-rollback")

	var outbox []string
	prev := handler.PatchInviteSendMail
	handler.PatchInviteSendMail = func(_ config.SMTP, _ []string, msg []byte) error {
		outbox = append(outbox, string(msg))
		return nil
	}
	t.Cleanup(func() { handler.PatchInviteSendMail = prev })

	if _, code := sendInviteEmails(t, db, outreachCfg(true), f.slug, f.adminToken, []string{"rollback@example.org"}); code != http.StatusCreated {
		t.Fatalf("send invite: %d", code)
	}
	tok := joinLinkPattern.FindStringSubmatch(outbox[0])[1]

	// Force the visibility UPDATE inside AcceptPatchInvite to fail.
	if _, err := db.Exec(`CREATE TRIGGER fail_membership_visibility BEFORE UPDATE OF visible ON memberships
		BEGIN SELECT RAISE(ABORT, 'simulated visibility failure'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	joiner, joinerToken := createTestUser(t, db, "mail-rollback-joiner", "member")
	hidden := false
	if _, code := acceptInvite(t, db, tok, joinerToken, map[string]any{"visible": hidden}); code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on simulated failure, got %d", code)
	}
	// The email invite row must still exist, and no membership row should remain.
	var invitesLeft int
	if err := db.QueryRow("SELECT COUNT(*) FROM patch_invites WHERE node_id = ? AND kind = 'email'", f.nodeID).Scan(&invitesLeft); err != nil {
		t.Fatal(err)
	}
	if invitesLeft != 1 {
		t.Errorf("email invite was burned on rollback: %d rows left, want 1", invitesLeft)
	}
	if _, status, _ := membershipOf(t, db, joiner.ID, f.nodeID); status != "" {
		t.Errorf("failed accept left membership row behind: status=%q", status)
	}

	// Dropping the trigger allows the unburned invite to succeed cleanly.
	if _, err := db.Exec(`DROP TRIGGER fail_membership_visibility`); err != nil {
		t.Fatal(err)
	}
	if _, code := acceptInvite(t, db, tok, joinerToken, map[string]any{"visible": hidden}); code != http.StatusOK {
		t.Fatalf("retry after rollback: got %d, want 200", code)
	}
}
