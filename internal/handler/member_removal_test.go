package handler_test

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// A member is removed the way the patch decides
// (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
//
// Before this, Remove on Patch Settings was a ban an admin placed alone, on
// every template, and the patch's own documents described a different
// mechanism. These tests hold the one the ADR names: an admin acts directly
// only where the patch has no vote to hold, a removal is otherwise a proposal
// the members decide, its subject never votes on it, and a vote that does not
// carry never keeps anybody out.

func updateMember(t *testing.T, db *database.DB, slug, userID, token string, body map[string]any) (int, string) {
	t.Helper()
	r := authedRequest("PATCH", "/api/v1/nodes/"+slug+"/members/"+userID, body, token)
	w := serveMux(t, db, "PATCH", "/api/v1/nodes/{slug}/members/{userId}", handler.UpdateMember(db), r)
	return w.Code, w.Body.String()
}

func proposeRemoval(t *testing.T, rig adminDecidesRig, token, targetID string, extra map[string]any) (int, string) {
	t.Helper()
	body := map[string]any{
		"title":          "Remove them",
		"body":           "Why.",
		"proposal_type":  "membership",
		"target_user_id": targetID,
		"removal":        "remove",
	}
	for k, v := range extra {
		body[k] = v
	}
	r := authedRequest("POST", "/api/v1/nodes/"+rig.slug+"/proposals", body, token)
	w := serveMux(t, rig.db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(rig.db), r)
	if w.Code != http.StatusCreated {
		return w.Code, w.Body.String()
	}
	var p struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	return w.Code, p.ID
}

func standing(t *testing.T, db *database.DB, nodeID, userID string) (role, status, bannedUntil string) {
	t.Helper()
	var until sql.NullString
	if err := db.QueryRow(`SELECT role, status, banned_until FROM memberships WHERE node_id = ? AND user_id = ?`,
		nodeID, userID).Scan(&role, &status, &until); err != nil {
		t.Fatalf("read membership: %v", err)
	}
	return role, status, until.String
}

func settle(t *testing.T, db *database.DB, proposalID string) {
	t.Helper()
	closeWindow(t, db, proposalID)
	handler.SweepProposals(db)
}

func TestRemoval_AdminDecidesPatch_AdminActsDirectly(t *testing.T) {
	rig := newTemplateRig(t, "minimal", "rm-minimal")

	if code, body := updateMember(t, rig.db, rig.slug, rig.memberID, rig.adminTok, map[string]any{"status": "removed"}); code != http.StatusOK {
		t.Fatalf("remove on an admin-decides patch: %d %s", code, body)
	}
	if _, status, _ := standing(t, rig.db, rig.nodeID, rig.memberID); status != "left" {
		t.Errorf("a removal should leave the row 'left' so the door stays open, got %q", status)
	}

	until := time.Now().UTC().AddDate(0, 0, 10).Format("2006-01-02")
	if code, body := updateMember(t, rig.db, rig.slug, rig.member2ID, rig.adminTok,
		map[string]any{"status": "banned", "banned_until": until}); code != http.StatusOK {
		t.Fatalf("ban with an end: %d %s", code, body)
	}
	if _, status, bu := standing(t, rig.db, rig.nodeID, rig.member2ID); status != "banned" || !strings.HasPrefix(bu, until) {
		t.Errorf("ban should be stored with its end: status %q until %q", status, bu)
	}

	// No vote to hold here, so a removal proposal has nothing to be.
	if code, _ := proposeRemoval(t, rig, rig.adminTok, rig.adminID, nil); code == http.StatusCreated {
		t.Error("a removal proposal on an admin-decides patch should be refused")
	}
}

func TestRemoval_FollowerIsOnlyBanned(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rm-follower")
	follower, _ := createTestUser(t, rig.db, "rm_follower", "member")
	createTestMembership(t, rig.db, follower.ID, rig.nodeID, "follower", "active")

	if code, _ := updateMember(t, rig.db, rig.slug, follower.ID, rig.adminTok, map[string]any{"status": "removed"}); code != http.StatusBadRequest {
		t.Errorf("removing a follower should be refused, since they can follow again at once: %d", code)
	}
	// Even on a voting patch: a follower is not in the room the vote is.
	if code, body := updateMember(t, rig.db, rig.slug, follower.ID, rig.adminTok, map[string]any{"status": "banned"}); code != http.StatusOK {
		t.Fatalf("an admin bans a follower directly on every template: %d %s", code, body)
	}
}

func TestRemoval_VotingPatch_RefusesTheDirectAct(t *testing.T) {
	for _, tpl := range []string{"casual", "collaborative", "formal"} {
		t.Run(tpl, func(t *testing.T) {
			rig := newTemplateRig(t, tpl, "rm-direct-"+tpl)
			for _, st := range []string{"removed", "banned"} {
				code, body := updateMember(t, rig.db, rig.slug, rig.memberID, rig.adminTok, map[string]any{"status": st})
				if code != http.StatusConflict || !strings.Contains(body, "by vote") {
					t.Errorf("%s on a %s patch should be refused with the mechanism named: %d %s", st, tpl, code, body)
				}
			}
			if _, status, _ := standing(t, rig.db, rig.nodeID, rig.memberID); status != "active" {
				t.Errorf("a refused removal must change nothing, got %q", status)
			}
		})
	}
}

func TestRemoval_ElsewherePatch_AdminActsDirectly(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rm-elsewhere")
	if _, err := rig.db.Exec(`UPDATE nodes SET governance_config = json_set(governance_config, '$.proposal_venue', 'elsewhere') WHERE id = ?`, rig.nodeID); err != nil {
		t.Fatalf("set venue: %v", err)
	}
	if code, body := updateMember(t, rig.db, rig.slug, rig.memberID, rig.adminTok, map[string]any{"status": "removed"}); code != http.StatusOK {
		t.Fatalf("a patch that decides elsewhere has no vote here to hold: %d %s", code, body)
	}
}

func TestRemoval_InstanceAdminHasNoBypass(t *testing.T) {
	rig := newTemplateRig(t, "minimal", "rm-instance")
	if code, _ := updateMember(t, rig.db, rig.slug, rig.memberID, rig.instanceTok, map[string]any{"status": "banned"}); code != http.StatusForbidden {
		t.Errorf("an instance admin with no role here should not ban inside the patch: %d", code)
	}
	if code, _ := updateMember(t, rig.db, rig.slug, rig.memberID, rig.instanceTok, map[string]any{"status": "removed"}); code != http.StatusForbidden {
		t.Errorf("an instance admin with no role here should not remove inside the patch: %d", code)
	}
}

func TestRemoval_CarriedVoteRemoves_SubjectDoesNotVote(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rm-carry")

	// Any member may propose it, as Formal's bylaws say of a councillor.
	code, id := proposeRemoval(t, rig, rig.memberTok, rig.member2ID, nil)
	if code != http.StatusCreated {
		t.Fatalf("member proposing a removal: %d %s", code, id)
	}
	var terms string
	_ = rig.db.QueryRow(`SELECT voting_terms FROM proposals WHERE id = ?`, id).Scan(&terms)
	if !strings.Contains(terms, `"subject_recusal":true`) {
		t.Errorf("a removal's frozen terms should recuse its subject: %s", terms)
	}
	if c := voteOn(t, rig.db, id, rig.member2Tok, "reject"); c != http.StatusForbidden {
		t.Errorf("the person named should not vote on their own removal: %d", c)
	}
	if c := voteOn(t, rig.db, id, rig.adminTok, "approve"); c != http.StatusOK && c != http.StatusCreated {
		t.Fatalf("admin vote: %d", c)
	}
	if c := voteOn(t, rig.db, id, rig.memberTok, "approve"); c != http.StatusOK && c != http.StatusCreated {
		t.Fatalf("member vote: %d", c)
	}
	settle(t, rig.db, id)

	if _, status, _ := standing(t, rig.db, rig.nodeID, rig.member2ID); status != "left" {
		t.Errorf("a carried removal should apply itself, got %q", status)
	}
	var state string
	_ = rig.db.QueryRow(`SELECT state FROM proposals WHERE id = ?`, id).Scan(&state)
	if state != "in_effect" {
		t.Errorf("a carried removal needs no admin step and should read in effect, got %q", state)
	}
}

func TestRemoval_CarriedRemovalNeverPromotes(t *testing.T) {
	// Meritocratic: a 'membership' proposal with a target is otherwise a
	// nomination, and carrying one promotes.
	rig := newTemplateRig(t, "collaborative", "rm-nopromote")
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, nil)
	if code != http.StatusCreated {
		t.Fatalf("propose: %d %s", code, id)
	}
	voteOn(t, rig.db, id, rig.adminTok, "approve")
	voteOn(t, rig.db, id, rig.member2Tok, "approve")
	settle(t, rig.db, id)
	role, status, _ := standing(t, rig.db, rig.nodeID, rig.memberID)
	if role == "admin" {
		t.Fatal("a carried removal promoted the person it removes")
	}
	if status != "left" {
		t.Errorf("want left, got %q", status)
	}
}

func TestRemoval_InterimBan_LiftsWhenTheVoteFails(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rm-interim-fail")

	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, map[string]any{"interim_ban": true, "duration_hours": 300})
	if code != http.StatusCreated {
		t.Fatalf("interim ban: %d %s", code, id)
	}
	if _, status, _ := standing(t, rig.db, rig.nodeID, rig.memberID); status != "banned" {
		t.Fatalf("an interim ban takes effect with the proposal, got %q", status)
	}
	var hours int
	_ = rig.db.QueryRow(`SELECT duration_hours FROM proposals WHERE id = ?`, id).Scan(&hours)
	if hours != 48 {
		t.Errorf("an interim ban's vote is the short one whatever was asked: %d hours", hours)
	}
	var terms string
	_ = rig.db.QueryRow(`SELECT voting_terms FROM proposals WHERE id = ?`, id).Scan(&terms)
	if !strings.Contains(terms, `"default_vote_duration_hours":48`) {
		t.Errorf("the frozen terms should state the 48-hour window the page recites: %s", terms)
	}

	voteOn(t, rig.db, id, rig.member2Tok, "reject")
	settle(t, rig.db, id)

	if role, status, _ := standing(t, rig.db, rig.nodeID, rig.memberID); status != "active" || role != "member" {
		t.Errorf("a failed vote puts them back as they were: role %q status %q", role, status)
	}
}

func TestRemoval_InterimBan_LiftsWhenTheVoteLapses(t *testing.T) {
	rig := newTemplateRig(t, "collaborative", "rm-interim-lapse")
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, map[string]any{"interim_ban": true})
	if code != http.StatusCreated {
		t.Fatalf("interim ban: %d %s", code, id)
	}
	// Nobody votes: a quarter of the electorate is required, so it lapses.
	settle(t, rig.db, id)
	if _, status, _ := standing(t, rig.db, rig.nodeID, rig.memberID); status != "active" {
		t.Errorf("a vote that decided nothing never keeps anybody out, got %q", status)
	}
}

func TestRemoval_InterimBan_LiftsWhenWithdrawn(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rm-interim-withdraw")
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, map[string]any{"interim_ban": true})
	if code != http.StatusCreated {
		t.Fatalf("interim ban: %d %s", code, id)
	}
	r := authedRequest("POST", "/api/v1/proposals/"+id+"/withdraw", nil, rig.adminTok)
	if w := serveMux(t, rig.db, "POST", "/api/v1/proposals/{id}/withdraw", handler.WithdrawProposal(rig.db), r); w.Code != http.StatusOK {
		t.Fatalf("withdraw: %d %s", w.Code, w.Body.String())
	}
	if _, status, _ := standing(t, rig.db, rig.nodeID, rig.memberID); status != "active" {
		t.Errorf("withdrawing the vote lifts the interim ban, got %q", status)
	}
}

func TestRemoval_InterimBan_AdminLiftingItRestoresStanding(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rm-interim-lift")
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, map[string]any{"interim_ban": true})
	if code != http.StatusCreated {
		t.Fatalf("interim ban: %d %s", code, id)
	}
	if code, body := updateMember(t, rig.db, rig.slug, rig.memberID, rig.adminTok, map[string]any{"status": "left"}); code != http.StatusOK {
		t.Fatalf("lift: %d %s", code, body)
	}
	if _, status, _ := standing(t, rig.db, rig.nodeID, rig.memberID); status != "active" {
		t.Errorf("lifting an interim ban puts them back where the ban found them, got %q", status)
	}
}

func TestRemoval_CarriedBanForDays(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rm-ban-days")
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID,
		map[string]any{"removal": "ban", "ban_days": 30, "interim_ban": true})
	if code != http.StatusCreated {
		t.Fatalf("propose: %d %s", code, id)
	}
	voteOn(t, rig.db, id, rig.adminTok, "approve")
	voteOn(t, rig.db, id, rig.member2Tok, "approve")
	settle(t, rig.db, id)

	_, status, until := standing(t, rig.db, rig.nodeID, rig.memberID)
	if status != "banned" || until == "" {
		t.Fatalf("a carried ban for 30 days: status %q until %q", status, until)
	}
	end, err := time.Parse("2006-01-02T15:04:05.000Z", until)
	if err != nil {
		t.Fatalf("parse %q: %v", until, err)
	}
	if d := time.Until(end); d < 29*24*time.Hour || d > 31*24*time.Hour {
		t.Errorf("ban should end about 30 days from the vote, ends in %v", d)
	}
}

func TestRemoval_Validation(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rm-validate")
	follower, _ := createTestUser(t, rig.db, "rm_v_follower", "member")
	createTestMembership(t, rig.db, follower.ID, rig.nodeID, "follower", "active")

	cases := []struct {
		name   string
		token  string
		target string
		extra  map[string]any
	}{
		{"yourself", rig.memberTok, rig.memberID, nil},
		{"a follower", rig.adminTok, follower.ID, nil},
		{"the only admin", rig.memberTok, rig.adminID, nil},
		{"an interim ban by a member", rig.memberTok, rig.member2ID, map[string]any{"interim_ban": true}},
		{"ban days on a plain removal", rig.adminTok, rig.memberID, map[string]any{"ban_days": 5}},
		{"an unknown kind", rig.adminTok, rig.memberID, map[string]any{"removal": "exile"}},
	}
	for _, c := range cases {
		if code, _ := proposeRemoval(t, rig, c.token, c.target, c.extra); code == http.StatusCreated {
			t.Errorf("%s: should be refused", c.name)
		}
	}

	if code, _ := proposeRemoval(t, rig, rig.adminTok, rig.memberID, nil); code != http.StatusCreated {
		t.Fatalf("first removal: %d", code)
	}
	if code, _ := proposeRemoval(t, rig, rig.member2Tok, rig.memberID, nil); code != http.StatusConflict {
		t.Errorf("a second open removal of the same person should be refused: %d", code)
	}
}

func getProposalAs(t *testing.T, db *database.DB, id, token string) int {
	t.Helper()
	r := authedRequest("GET", "/api/v1/proposals/"+id, nil, token)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/proposals/{id}", middleware.AuthOptional(db, handler.GetProposal(db)))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w.Code
}

func TestRemoval_IsTheRoomsOnAPublicRecord(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rm-room")
	openGovernanceRecord(t, rig.db, rig.nodeID)
	ap.SetDomain("rmroom.test.example.com")
	t.Cleanup(func() { ap.SetDomain("") })
	if _, err := rig.db.Exec(
		`INSERT INTO ap_followers (id, local_actor_type, local_actor_id, remote_actor_id, remote_inbox, accepted) VALUES (?, 'node', ?, 'https://remote.example.com/ap/users/rm', 'https://remote.example.com/inbox', 1)`,
		auth.NewUUIDv7(), rig.nodeID,
	); err != nil {
		t.Fatalf("insert ap_follower: %v", err)
	}
	follower, followerTok := createTestUser(t, rig.db, "rm_room_follower", "member")
	createTestMembership(t, rig.db, follower.ID, rig.nodeID, "follower", "active")

	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, map[string]any{"interim_ban": true})
	if code != http.StatusCreated {
		t.Fatalf("propose: %d %s", code, id)
	}
	ordinary := createTestProposal(t, rig.db, rig.nodeID, rig.adminID)

	if c := getProposalAs(t, rig.db, id, followerTok); c != http.StatusNotFound {
		t.Errorf("a follower should not read a removal on a public record: %d", c)
	}
	if c := getProposalAs(t, rig.db, id, ""); c != http.StatusNotFound {
		t.Errorf("a visitor should not read a removal on a public record: %d", c)
	}
	if c := getProposalAs(t, rig.db, ordinary, followerTok); c != http.StatusOK {
		t.Errorf("the public record itself stays public: %d", c)
	}
	// The person it names reads it, from outside the room the interim ban
	// put them out of.
	if c := getProposalAs(t, rig.db, id, rig.memberTok); c != http.StatusOK {
		t.Errorf("the person named should read their own removal: %d", c)
	}
	if c := getProposalAs(t, rig.db, id, rig.member2Tok); c != http.StatusOK {
		t.Errorf("a member reads it: %d", c)
	}

	r := authedRequest("GET", "/api/v1/nodes/"+rig.slug+"/proposals", nil, followerTok)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/nodes/{slug}/proposals", middleware.AuthOptional(rig.db, handler.ListProposals(rig.db)))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if strings.Contains(w.Body.String(), id) {
		t.Error("a follower's proposal list should not carry a removal")
	}
	if !strings.Contains(w.Body.String(), ordinary) {
		t.Error("a follower's proposal list should still carry the public proposals")
	}

	// And it never federates: nothing queued for the remote follower,
	// though this record is public and its votes would otherwise go out.
	voteOn(t, rig.db, id, rig.member2Tok, "approve")
	var queued int
	_ = rig.db.QueryRow(`SELECT COUNT(*) FROM ap_outbox_queue WHERE activity_json LIKE ?`, "%"+id+"%").Scan(&queued)
	if queued != 0 {
		t.Errorf("a removal was queued for federation %d times", queued)
	}
}

func TestRemoval_EndingAnAdminRoleFreesTheSeat(t *testing.T) {
	rig := newTemplateRig(t, "formal", "rm-seat")
	admin2, _ := createTestUser(t, rig.db, "rm_seat_admin2", "member")
	createTestMembership(t, rig.db, admin2.ID, rig.nodeID, "admin", "active")
	seatID := auth.NewUUIDv7()
	if _, err := rig.db.Exec(`INSERT INTO seats (id, node_id, holder_id, term_ends_at) VALUES (?, ?, ?, '2030-01-01T00:00:00.000Z')`,
		seatID, rig.nodeID, admin2.ID); err != nil {
		t.Fatalf("seat: %v", err)
	}

	if code, body := updateMember(t, rig.db, rig.slug, admin2.ID, rig.adminTok, map[string]any{"role": "member"}); code != http.StatusOK {
		t.Fatalf("demote: %d %s", code, body)
	}
	var holder sql.NullString
	_ = rig.db.QueryRow(`SELECT holder_id FROM seats WHERE id = ?`, seatID).Scan(&holder)
	if holder.Valid {
		t.Errorf("a demoted admin should no longer hold a seat, still held by %s", holder.String)
	}
}

func TestLiftEndedBans(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "leb_owner", "member")
	person, _ := createTestUser(t, db, "leb_person", "member")
	other, _ := createTestUser(t, db, "leb_other", "member")
	nodeID := createTestNode(t, db, owner.ID, "Lift", "lift-ended", "open")
	createTestMembership(t, db, person.ID, nodeID, "member", "banned")
	createTestMembership(t, db, other.ID, nodeID, "member", "banned")
	if _, err := db.Exec(`UPDATE memberships SET banned_until = '2000-01-01T00:00:00.000Z' WHERE user_id = ?`, person.ID); err != nil {
		t.Fatalf("end the ban: %v", err)
	}

	handler.LiftEndedBans(db)

	if _, status, _ := standing(t, db, nodeID, person.ID); status != "left" {
		t.Errorf("an ended ban lifts to 'left', through the ordinary door: %q", status)
	}
	if _, status, _ := standing(t, db, nodeID, other.ID); status != "banned" {
		t.Errorf("a ban with no end stays: %q", status)
	}
}

// A removal everyone eligible has answered the same way closes on the last
// ballot (docs/adr/2026-12-03-a-vote-everyone-answered-the-same-way-is-decided.md)
// and applies itself there, as it would at the window's end. The interim
// ban's subject is out of the room, so the electorate is the other two.
func TestRemoval_ClosesEarlyWhenEveryoneAgrees(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rm-early")
	code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, map[string]any{"interim_ban": true})
	if code != http.StatusCreated {
		t.Fatalf("propose: %d %s", code, id)
	}
	voteOn(t, rig.db, id, rig.adminTok, "approve")
	voteOn(t, rig.db, id, rig.member2Tok, "approve")

	if _, status, _ := standing(t, rig.db, rig.nodeID, rig.memberID); status != "left" {
		t.Errorf("a unanimous removal should apply on its closing ballot, got %q", status)
	}
}
