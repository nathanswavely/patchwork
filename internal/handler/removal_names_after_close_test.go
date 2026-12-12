package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// A removal vote shows names after it closes
// (docs/adr/2026-12-07-a-removal-vote-shows-names-after-it-closes.md).
//
// While a removal is voting, nobody is sent who voted which way, the patch's
// admins and the instance's included. The list keeps one entry per ballot,
// because an empty one reads as "no vote was held" (docs/adr/041). Once it
// settles the room sees names as on any proposal, and the person it names
// never does.

type payloadVoter struct {
	UserID      string `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Value       string `json:"value"`
	Counted     bool   `json:"counted"`
	Withheld    bool   `json:"withheld"`
	ReasonID    any    `json:"reason_comment_id"`
}

type votersPayload struct {
	Voters       []payloadVoter `json:"voters"`
	VoterNames   string         `json:"voter_names"`
	MyVote       string         `json:"my_vote"`
	ApproveCount int            `json:"approve_count"`
	RejectCount  int            `json:"reject_count"`
}

// readPayload fetches a proposal as the holder of token. The raw body comes
// back too, so a test can assert a key is absent rather than false.
func readPayload(t *testing.T, db *database.DB, id, token string) (votersPayload, string, int) {
	t.Helper()
	r := authedRequest("GET", "/api/v1/proposals/"+id, nil, token)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/proposals/{id}", middleware.AuthOptional(db, handler.GetProposal(db)))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	var p votersPayload
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
			t.Fatalf("decode: %v", err)
		}
	}
	return p, w.Body.String(), w.Code
}

func mustVote(t *testing.T, db *database.DB, id, token, value string) {
	t.Helper()
	r := authedRequest("POST", "/api/v1/proposals/"+id+"/vote", map[string]string{"value": value}, token)
	if w := serveMux(t, db, "POST", "/api/v1/proposals/{id}/vote", handler.VoteOnProposal(db), r); w.Code != http.StatusOK {
		t.Fatalf("vote %s: %d %s", value, w.Code, w.Body.String())
	}
}

func assertWithheld(t *testing.T, who string, p votersPayload, wantValues []string) {
	t.Helper()
	if p.VoterNames == "shown" || p.VoterNames == "" {
		t.Errorf("%s: voter_names %q", who, p.VoterNames)
	}
	if len(p.Voters) != len(wantValues) {
		t.Fatalf("%s: want one entry per ballot (%d), got %+v", who, len(wantValues), p.Voters)
	}
	for i, v := range p.Voters {
		if v.UserID != "" || v.Username != "" || v.DisplayName != "" || v.ReasonID != nil {
			t.Errorf("%s: entry %d carries identity: %+v", who, i, v)
		}
		if !v.Withheld {
			t.Errorf("%s: entry %d not marked withheld", who, i)
		}
		if v.Value != wantValues[i] || !v.Counted {
			t.Errorf("%s: entry %d is %q counted=%v, want %q counted", who, i, v.Value, v.Counted, wantValues[i])
		}
	}
}

// The three templates where a removal is a vote. On the admin-decides
// template (minimal) a removal is a direct act and a removal proposal is
// refused, so there is no ballot to withhold
// (TestRemoval_AdminDecidesPatch_AdminActsDirectly).
var removalVoteTemplates = []string{"casual", "collaborative", "formal"}

func TestRemovalNames_OpenVoteIsAnonymousToEveryone(t *testing.T) {
	for _, tpl := range removalVoteTemplates {
		t.Run(tpl, func(t *testing.T) {
			rig := newTemplateRig(t, tpl, "rn-open-"+tpl)
			code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, nil)
			if code != http.StatusCreated {
				t.Fatalf("propose: %d %s", code, id)
			}
			mustVote(t, rig.db, id, rig.member2Tok, "reject")
			mustVote(t, rig.db, id, rig.adminTok, "approve")

			// The proposer, a member, another admin (promoted), and an
			// instance admin holding no role all get the same list.
			otherAdmin, otherTok := createTestUser(t, rig.db, "rn_other_admin_"+tpl, "member")
			createTestMembership(t, rig.db, otherAdmin.ID, rig.nodeID, "admin", "active")

			viewers := []struct{ name, tok, my string }{
				{"proposing admin", rig.adminTok, "approve"},
				{"member", rig.member2Tok, "reject"},
				{"other admin", otherTok, ""},
				{"instance admin", rig.instanceTok, ""},
			}
			for _, v := range viewers {
				p, _, status := readPayload(t, rig.db, id, v.tok)
				if status != http.StatusOK {
					t.Fatalf("%s: %d", v.name, status)
				}
				assertWithheld(t, v.name, p, []string{"approve", "reject"})
				if p.VoterNames != "after_close" {
					t.Errorf("%s: voter_names %q, want after_close", v.name, p.VoterNames)
				}
				if p.ApproveCount != 1 || p.RejectCount != 1 {
					t.Errorf("%s: counts stay live, got %d/%d", v.name, p.ApproveCount, p.RejectCount)
				}
				if p.MyVote != v.my {
					t.Errorf("%s: my_vote %q, want %q", v.name, p.MyVote, v.my)
				}
			}
		})
	}
}

func TestRemovalNames_SubjectNeverSeesBallots(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rn-subject")
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, map[string]any{"interim_ban": true})
	if code != http.StatusCreated {
		t.Fatalf("propose: %d %s", code, id)
	}
	if _, status, _ := standing(t, rig.db, rig.nodeID, rig.memberID); status != "banned" {
		t.Fatalf("interim ban should hold them out, got %q", status)
	}
	mustVote(t, rig.db, id, rig.member2Tok, "approve")
	mustVote(t, rig.db, id, rig.adminTok, "approve")

	p, _, status := readPayload(t, rig.db, id, rig.memberTok)
	if status != http.StatusOK {
		t.Fatalf("the subject may read their own removal: %d", status)
	}
	assertWithheld(t, "subject (open, banned)", p, []string{"approve", "approve"})
	if p.VoterNames != "never" {
		t.Errorf("subject voter_names %q, want never", p.VoterNames)
	}

	// Settled and carried: the room gets names, the subject still does not.
	settle(t, rig.db, id)
	room, _, _ := readPayload(t, rig.db, id, rig.adminTok)
	if room.VoterNames != "shown" || len(room.Voters) != 2 || room.Voters[0].DisplayName == "" || room.Voters[0].Withheld {
		t.Errorf("the room sees names once it closes: %+v", room)
	}
	// The ban carried, so they are out of the room, and still the person the
	// proposal names: they may read it, and get the withheld list.
	got, _, gotStatus := readPayload(t, rig.db, id, rig.memberTok)
	if gotStatus != http.StatusOK {
		t.Fatalf("a banned subject still reads their own removal: %d", gotStatus)
	}
	assertWithheld(t, "subject (carried)", got, []string{"approve", "approve"})
	if got.VoterNames != "never" {
		t.Errorf("subject voter_names %q, want never", got.VoterNames)
	}
}

func TestRemovalNames_FailedVoteStillWithholdsFromTheSubject(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rn-failed")
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, nil)
	if code != http.StatusCreated {
		t.Fatalf("propose: %d %s", code, id)
	}
	mustVote(t, rig.db, id, rig.member2Tok, "reject")
	mustVote(t, rig.db, id, rig.adminTok, "reject")
	settle(t, rig.db, id)
	if _, status, _ := standing(t, rig.db, rig.nodeID, rig.memberID); status != "active" {
		t.Fatalf("a failed vote leaves them a member, got %q", status)
	}

	room, _, _ := readPayload(t, rig.db, id, rig.member2Tok)
	if room.VoterNames != "shown" || len(room.Voters) != 2 || room.Voters[0].Username == "" {
		t.Errorf("a member of the room sees names after it closes: %+v", room)
	}
	// Active again, in the room, and still not handed the list.
	p, _, status := readPayload(t, rig.db, id, rig.memberTok)
	if status != http.StatusOK {
		t.Fatalf("subject read: %d", status)
	}
	assertWithheld(t, "subject (failed)", p, []string{"reject", "reject"})
	if p.VoterNames != "never" {
		t.Errorf("voter_names %q, want never", p.VoterNames)
	}
}

func TestRemovalNames_HiddenMembershipOnASettledRemoval(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rn-hidden")
	if _, err := rig.db.Exec(`UPDATE memberships SET visible = 0 WHERE node_id = ? AND user_id = ?`, rig.nodeID, rig.member2ID); err != nil {
		t.Fatalf("hide: %v", err)
	}
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, nil)
	if code != http.StatusCreated {
		t.Fatalf("propose: %d %s", code, id)
	}
	mustVote(t, rig.db, id, rig.member2Tok, "approve")
	mustVote(t, rig.db, id, rig.adminTok, "approve")
	settle(t, rig.db, id)

	// A removal is the room's, so an outsider is not shown a hidden voter's
	// stand-in: they are shown nothing, a 404.
	_, outsiderTok := createTestUser(t, rig.db, "rn_outsider", "member")
	if _, _, status := readPayload(t, rig.db, id, outsiderTok); status != http.StatusNotFound {
		t.Errorf("an outsider reading a removal should get 404, got %d", status)
	}
	if _, _, status := readPayload(t, rig.db, id, ""); status != http.StatusNotFound {
		t.Errorf("a signed-out reader should get 404, got %d", status)
	}
	// Inside the room a hidden membership is still visible (docs/adr/006).
	room, _, _ := readPayload(t, rig.db, id, rig.adminTok)
	names := map[string]bool{}
	for _, v := range room.Voters {
		names[v.Username] = true
	}
	if !names["rn-hidden_member2"] {
		t.Errorf("the room sees a hidden member's name, got %+v", room.Voters)
	}
}

func TestRemovalNames_OrdinaryProposalIsUnchanged(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rn-ordinary")
	code, p := createProposal(t, rig.db, rig.slug, rig.adminTok, map[string]interface{}{
		"title": "Paint the door", "proposal_type": "action",
	})
	if code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, p)
	}
	id := p["id"].(string)
	mustVote(t, rig.db, id, rig.member2Tok, "approve")

	got, raw, status := readPayload(t, rig.db, id, rig.memberTok)
	if status != http.StatusOK {
		t.Fatalf("read: %d", status)
	}
	if got.VoterNames != "shown" || len(got.Voters) != 1 || got.Voters[0].UserID != rig.member2ID {
		t.Errorf("an ordinary open proposal names its voters: %+v", got)
	}
	var generic struct {
		Voters []map[string]any `json:"voters"`
	}
	if err := json.Unmarshal([]byte(raw), &generic); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, has := generic.Voters[0]["withheld"]; has {
		t.Error("withheld should be absent when false")
	}
}

func TestRemovalNames_WithheldOrderDoesNotFollowCastOrder(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rn-order")
	third, thirdTok := createTestUser(t, rig.db, "rn_order_third", "member")
	createTestMembership(t, rig.db, third.ID, rig.nodeID, "member", "active")
	if _, err := rig.db.Exec(`UPDATE memberships SET joined_at = '2020-01-01T00:00:00.000Z' WHERE node_id = ?`, rig.nodeID); err != nil {
		t.Fatalf("backdate: %v", err)
	}

	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, nil)
	if code != http.StatusCreated {
		t.Fatalf("propose: %d %s", code, id)
	}
	// Cast: approve, reject, approve.
	mustVote(t, rig.db, id, rig.adminTok, "approve")
	mustVote(t, rig.db, id, rig.member2Tok, "reject")
	mustVote(t, rig.db, id, thirdTok, "approve")

	p, _, _ := readPayload(t, rig.db, id, rig.adminTok)
	assertWithheld(t, "ordered", p, []string{"approve", "approve", "reject"})
}

func TestRemovalNames_VoteReceivedIsNotSentForARemoval(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rn-notify")
	// Without a notifier the handler's bell is a no-op and a zero proves nothing.
	handler.SetNotifier(notifications.NewNotifier(rig.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, nil)
	if code != http.StatusCreated {
		t.Fatalf("propose: %d %s", code, id)
	}
	mustVote(t, rig.db, id, rig.member2Tok, "approve")
	if n := countNotifications(t, rig.db, rig.adminID, notifications.ProposalVoteReceived, 0); n != 0 {
		t.Errorf("a ballot on a removal told its author, %d sent", n)
	}

	// And an ordinary proposal still tells its author.
	code2, p := createProposal(t, rig.db, rig.slug, rig.adminTok, map[string]interface{}{
		"title": "Paint the door", "proposal_type": "action",
	})
	if code2 != http.StatusCreated {
		t.Fatalf("create: %d %v", code2, p)
	}
	// Creating it rings the members from a goroutine; let that finish so the
	// ballot is not racing it for the one writer.
	countNotifications(t, rig.db, rig.adminID, notifications.ProposalVoteReceived, 0)
	mustVote(t, rig.db, p["id"].(string), rig.member2Tok, "approve")
	if n := countNotifications(t, rig.db, rig.adminID, notifications.ProposalVoteReceived, 1); n != 1 {
		t.Errorf("a ballot on an ordinary proposal should still tell its author, %d sent", n)
	}
}

func withdrawAs(t *testing.T, db *database.DB, id, token string) (int, string) {
	t.Helper()
	r := authedRequest("DELETE", "/api/v1/proposals/"+id, nil, token)
	w := serveMux(t, db, "DELETE", "/api/v1/proposals/{id}", handler.WithdrawProposal(db), r)
	return w.Code, w.Body.String()
}

// A withdrawn removal is not a settled one: an admin who could read the
// ballots by withdrawing would watch the count, withdraw, read, and file again.
func TestRemovalNames_WithdrawnShowsNamesToNobody(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rn-withdrawn")
	otherAdmin, otherTok := createTestUser(t, rig.db, "rn_wd_admin", "member")
	createTestMembership(t, rig.db, otherAdmin.ID, rig.nodeID, "admin", "active")
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, nil)
	if code != http.StatusCreated {
		t.Fatalf("propose: %d %s", code, id)
	}
	mustVote(t, rig.db, id, rig.member2Tok, "reject")
	mustVote(t, rig.db, id, rig.adminTok, "approve")
	if c, body := withdrawAs(t, rig.db, id, rig.adminTok); c != http.StatusOK {
		t.Fatalf("withdraw: %d %s", c, body)
	}
	for _, v := range []struct{ name, tok string }{
		{"withdrawing admin", rig.adminTok}, {"other admin", otherTok},
		{"member", rig.member2Tok}, {"instance admin", rig.instanceTok},
	} {
		p, _, status := readPayload(t, rig.db, id, v.tok)
		if status != http.StatusOK {
			t.Fatalf("%s: %d", v.name, status)
		}
		assertWithheld(t, v.name, p, []string{"approve", "reject"})
		if p.VoterNames != "withdrawn" {
			t.Errorf("%s: voter_names %q, want withdrawn", v.name, p.VoterNames)
		}
	}
}

func TestRemovalNames_ASettledTieShowsNamesToTheRoom(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rn-tie")
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, nil)
	if code != http.StatusCreated {
		t.Fatalf("propose: %d %s", code, id)
	}
	mustVote(t, rig.db, id, rig.member2Tok, "reject")
	mustVote(t, rig.db, id, rig.adminTok, "approve")
	settle(t, rig.db, id)
	var status string
	if err := rig.db.QueryRow(`SELECT status FROM proposals WHERE id = ?`, id).Scan(&status); err != nil || status == "open" {
		t.Fatalf("should have closed: %q %v", status, err)
	}
	p, _, code2 := readPayload(t, rig.db, id, rig.member2Tok)
	if code2 != http.StatusOK || p.VoterNames != "shown" || len(p.Voters) != 2 || p.Voters[0].Username == "" {
		t.Errorf("the room sees names once it has closed: %d %+v", code2, p)
	}
}

func TestRemovalNames_InstanceAdminWithNoRoleGetsRoomOnlyAfterClose(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rn-roomonly")
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, nil)
	if code != http.StatusCreated {
		t.Fatalf("propose: %d %s", code, id)
	}
	mustVote(t, rig.db, id, rig.member2Tok, "approve")
	mustVote(t, rig.db, id, rig.adminTok, "approve")
	settle(t, rig.db, id)
	p, _, status := readPayload(t, rig.db, id, rig.instanceTok)
	if status != http.StatusOK {
		t.Fatalf("read: %d", status)
	}
	assertWithheld(t, "instance admin", p, []string{"approve", "approve"})
	if p.VoterNames != "room_only" {
		t.Errorf("voter_names %q, want room_only", p.VoterNames)
	}
}

// A ballot whose caster has left no longer counts, and in a small room
// everyone knows who left, so its entry would name it.
func TestRemovalNames_UncountedBallotsAreDroppedFromTheWithheldList(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rn-uncounted")
	third, thirdTok := createTestUser(t, rig.db, "rn_unc_third", "member")
	createTestMembership(t, rig.db, third.ID, rig.nodeID, "member", "active")
	if _, err := rig.db.Exec(`UPDATE memberships SET joined_at = '2020-01-01T00:00:00.000Z' WHERE node_id = ?`, rig.nodeID); err != nil {
		t.Fatalf("backdate: %v", err)
	}
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, nil)
	if code != http.StatusCreated {
		t.Fatalf("propose: %d %s", code, id)
	}
	mustVote(t, rig.db, id, rig.adminTok, "approve")
	mustVote(t, rig.db, id, rig.member2Tok, "reject")
	mustVote(t, rig.db, id, thirdTok, "approve")
	if _, err := rig.db.Exec(`UPDATE memberships SET status = 'left' WHERE node_id = ? AND user_id = ?`, rig.nodeID, third.ID); err != nil {
		t.Fatalf("leave: %v", err)
	}
	p, _, status := readPayload(t, rig.db, id, rig.adminTok)
	if status != http.StatusOK {
		t.Fatalf("read: %d", status)
	}
	assertWithheld(t, "after one voter left", p, []string{"approve", "reject"})
	if p.ApproveCount+p.RejectCount != len(p.Voters) {
		t.Errorf("the list should be exactly what the counts add up to: %d+%d vs %d", p.ApproveCount, p.RejectCount, len(p.Voters))
	}
}

func voteAuditDetail(t *testing.T, db *database.DB, proposalID string) string {
	t.Helper()
	var detail string
	if err := db.QueryRow(`SELECT metadata FROM audit_log WHERE action = 'proposal.vote' AND entity_id = ? ORDER BY created_at DESC LIMIT 1`,
		proposalID).Scan(&detail); err != nil {
		t.Fatalf("read audit: %v", err)
	}
	return detail
}

func voteAuditRows(t *testing.T, db *database.DB, proposalID string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'proposal.vote' AND entity_id = ?`, proposalID).Scan(&n); err != nil {
		t.Fatalf("count audit: %v", err)
	}
	return n
}

func TestRemovalNames_ABallotOnARemovalWritesNoAuditLine(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rn-audit")
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, nil)
	if code != http.StatusCreated {
		t.Fatalf("propose: %d %s", code, id)
	}
	mustVote(t, rig.db, id, rig.member2Tok, "reject")
	// No line at all: a voter and a time beside a live count is the roster.
	if n := voteAuditRows(t, rig.db, id); n != 0 {
		t.Errorf("a removal ballot wrote %d audit rows, want none", n)
	}

	code2, p := createProposal(t, rig.db, rig.slug, rig.adminTok, map[string]interface{}{
		"title": "Paint the door", "proposal_type": "action",
	})
	if code2 != http.StatusCreated {
		t.Fatalf("create: %d %v", code2, p)
	}
	oid := p["id"].(string)
	mustVote(t, rig.db, oid, rig.member2Tok, "reject")
	// An ordinary ballot still writes its line, which says a vote was cast
	// and never how (#611).
	if n := voteAuditRows(t, rig.db, oid); n != 1 {
		t.Errorf("an ordinary ballot wrote %d audit rows, want 1", n)
	}
	if d := voteAuditDetail(t, rig.db, oid); strings.Contains(d, "reject") {
		t.Errorf("an ordinary ballot's audit line names its value: %s", d)
	}
}

func TestRemovalNames_SubjectCannotWithdraw(t *testing.T) {
	// A plain member who is not the author.
	rig := newTemplateRig(t, "casual", "rn-wd-subject")
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, nil)
	if code != http.StatusCreated {
		t.Fatalf("propose: %d %s", code, id)
	}
	if c, body := withdrawAs(t, rig.db, id, rig.memberTok); c != http.StatusForbidden || !strings.Contains(body, "the person a removal is about cannot withdraw it") {
		t.Errorf("subject withdrawing: %d %s", c, body)
	}

	// A patch admin who is the subject, and even as its author.
	admin2, admin2Tok := createTestUser(t, rig.db, "rn_wd_admin2", "member")
	createTestMembership(t, rig.db, admin2.ID, rig.nodeID, "admin", "active")
	code, id2 := proposeRemoval(t, rig, rig.adminTok, admin2.ID, nil)
	if code != http.StatusCreated {
		t.Fatalf("propose admin: %d %s", code, id2)
	}
	if c, body := withdrawAs(t, rig.db, id2, admin2Tok); c != http.StatusForbidden {
		t.Errorf("an admin subject withdrawing: %d %s", c, body)
	}
	if _, err := rig.db.Exec(`UPDATE proposals SET author_id = ? WHERE id = ?`, admin2.ID, id2); err != nil {
		t.Fatalf("make author: %v", err)
	}
	if c, body := withdrawAs(t, rig.db, id2, admin2Tok); c != http.StatusForbidden {
		t.Errorf("a subject who is also the author withdrawing: %d %s", c, body)
	}
	var status string
	if err := rig.db.QueryRow(`SELECT status FROM proposals WHERE id = ?`, id2).Scan(&status); err != nil || status != "open" {
		t.Errorf("it should still be open: %q %v", status, err)
	}
}

func TestRemovalNames_InstanceAdminWithNoRoleCannotWithdrawARemoval(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rn-wd-instance")
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, nil)
	if code != http.StatusCreated {
		t.Fatalf("propose: %d %s", code, id)
	}
	if c, body := withdrawAs(t, rig.db, id, rig.instanceTok); c != http.StatusForbidden {
		t.Errorf("an instance admin with no role withdrew a removal: %d %s", c, body)
	}
	// The proposer and any active admin still can; checked last since it ends it.
	// Ordinary proposals keep today's behaviour: the instance admin may withdraw.
	code2, p := createProposal(t, rig.db, rig.slug, rig.memberTok, map[string]interface{}{
		"title": "Paint the door", "proposal_type": "action",
	})
	if code2 != http.StatusCreated {
		t.Fatalf("create: %d %v", code2, p)
	}
	if c, body := withdrawAs(t, rig.db, p["id"].(string), rig.instanceTok); c != http.StatusOK {
		t.Errorf("ordinary proposal withdrawal by an instance admin changed: %d %s", c, body)
	}
	if c, body := withdrawAs(t, rig.db, id, rig.adminTok); c != http.StatusOK {
		t.Errorf("the proposing admin could not withdraw: %d %s", c, body)
	}
}
