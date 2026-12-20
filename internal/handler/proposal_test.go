package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

func TestCreateProposal(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "padmin1", "member")
	nodeID := createTestNode(t, db, admin.ID, "Prop Node", "prop-node", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	body := map[string]interface{}{
		"title":          "Test Proposal",
		"body":           "This is a test proposal",
		"proposal_type":  "action",
		"duration_hours": 48,
	}
	r := authedRequest("POST", "/api/v1/nodes/prop-node/proposals", body, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
	result := decodeJSON(t, w)
	if result["title"] != "Test Proposal" {
		t.Errorf("expected title=Test Proposal, got %v", result["title"])
	}
	if result["proposal_type"] != "action" {
		t.Errorf("expected proposal_type=action, got %v", result["proposal_type"])
	}
	if result["voting_ends_at"] == nil || result["voting_ends_at"] == "" {
		t.Error("expected voting_ends_at to be set")
	}
}

// A follower has an active membership row, so the old userHasMembership check
// waved them through: they could author a live proposal — including a charter
// amendment, which cuts a branch in the governance repo — on a patch whose
// ballot they are not on. Proposing is a member act (CONTEXT.md, "Member
// count"); the frontend gates say so and the server has to say it too, since
// the route is one fetch away with or without a button.
func TestCreateProposal_FollowerRefused(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "padminf", "member")
	nodeID := createTestNode(t, db, admin.ID, "Follower Prop", "follower-prop", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	follower, followerToken := createTestUser(t, db, "pfollower", "member")
	createTestMembership(t, db, follower.ID, nodeID, "follower", "active")

	for _, proposalType := range []string{"action", "other", "membership", "amendment"} {
		body := map[string]interface{}{
			"title":         "Follower proposal",
			"proposal_type": proposalType,
		}
		r := authedRequest("POST", "/api/v1/nodes/follower-prop/proposals", body, followerToken)
		w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)

		if w.Code != http.StatusForbidden {
			t.Errorf("proposal_type=%s: expected 403 for a follower, got %d: %s", proposalType, w.Code, w.Body.String())
		}
	}

	var count int
	db.QueryRow("SELECT COUNT(*) FROM proposals WHERE node_id = ?", nodeID).Scan(&count)
	if count != 0 {
		t.Errorf("expected no proposals to exist, got %d", count)
	}
}

// An instance admin curates instance-wide options and does not override
// per-patch choices (CONTEXT.md, "Instance admin"). Once proposing became a
// member act, a site-wide admin raising a proposal in a patch they hold no
// role in was instance authority reaching into a patch's own governance — the
// thing ADR 026 refuses over the far smaller matter of an event queue. They
// keep the bypass where it is speech (commenting) or stewardship (withdraw,
// apply, moderate); wanting a voice in a patch is what joining is for.
func TestCreateProposal_InstanceAdminWithoutMembershipRefused(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "padmin_ia", "member")
	nodeID := createTestNode(t, db, owner.ID, "Autonomy Prop", "autonomy-prop", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")

	// Site-wide admin, no membership in this patch.
	instanceAdmin, instanceAdminToken := createTestUser(t, db, "pinstance_ia", "admin")

	body := map[string]interface{}{"title": "Reaching in", "proposal_type": "amendment"}
	r := authedRequest("POST", "/api/v1/nodes/autonomy-prop/proposals", body, instanceAdminToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("instance admin propose: expected 403, got %d: %s", w.Code, w.Body.String())
	}

	var count int
	db.QueryRow("SELECT COUNT(*) FROM proposals WHERE node_id = ?", nodeID).Scan(&count)
	if count != 0 {
		t.Errorf("expected no proposal written, got %d", count)
	}

	// Joining is the route back in: the same person, now a member, proposes.
	createTestMembership(t, db, instanceAdmin.ID, nodeID, "member", "active")
	r = authedRequest("POST", "/api/v1/nodes/autonomy-prop/proposals", body, instanceAdminToken)
	w = serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	if w.Code != http.StatusCreated {
		t.Fatalf("instance admin as member: expected 201, got %d: %s", w.Code, w.Body.String())
	}
}

// Commenting stays open to an instance admin with no role in the patch: it is
// speech, not a decision, and explaining a moderation action in the thread it
// concerns is a thing stewardship legitimately needs.
func TestCreateComment_InstanceAdminMayComment(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "padmin_ic", "member")
	nodeID := createTestNode(t, db, owner.ID, "Speech Node", "speech-node", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")
	proposalID := createTestProposal(t, db, nodeID, owner.ID)

	_, instanceAdminToken := createTestUser(t, db, "pinstance_ic", "admin")

	body := map[string]interface{}{"body": "Acting on a report about this thread."}
	r := authedRequest("POST", "/api/v1/proposals/"+proposalID+"/comments", body, instanceAdminToken)
	w := serveMux(t, db, "POST", "/api/v1/proposals/{id}/comments", handler.CreateComment(db), r)
	if w.Code != http.StatusCreated {
		t.Fatalf("instance admin comment: expected 201, got %d: %s", w.Code, w.Body.String())
	}
}

// The gate is on the role, not on having a membership row: a plain member —
// no admin rights, no tenure — proposes freely. Voting has a minimum tenure;
// raising the question does not.
func TestCreateProposal_MemberAllowed(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "padminm", "member")
	nodeID := createTestNode(t, db, admin.ID, "Member Prop", "member-prop", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	member, memberToken := createTestUser(t, db, "pmember", "member")
	createTestMembership(t, db, member.ID, nodeID, "member", "active")

	body := map[string]interface{}{"title": "Member proposal", "proposal_type": "action"}
	r := authedRequest("POST", "/api/v1/nodes/member-prop/proposals", body, memberToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 for a member, got %d: %s", w.Code, w.Body.String())
	}
}

// A membership that ended stops being a membership. LeaveNode sets status
// 'left' rather than deleting the row, so status has to be part of the gate.
func TestCreateProposal_LeftMemberRefused(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "padminl", "member")
	nodeID := createTestNode(t, db, admin.ID, "Left Prop", "left-prop", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	former, formerToken := createTestUser(t, db, "pformer", "member")
	createTestMembership(t, db, former.ID, nodeID, "member", "left")

	body := map[string]interface{}{"title": "Former member proposal", "proposal_type": "action"}
	r := authedRequest("POST", "/api/v1/nodes/left-prop/proposals", body, formerToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403 for a former member, got %d: %s", w.Code, w.Body.String())
	}
}

func TestListProposals(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "padmin2", "member")
	nodeID := createTestNode(t, db, admin.ID, "List Prop", "list-prop", "open")
	openGovernanceRecord(t, db, nodeID)
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	// Create a proposal.
	body := map[string]interface{}{"title": "Proposal 1", "proposal_type": "other", "duration_hours": 72}
	r := authedRequest("POST", "/api/v1/nodes/list-prop/proposals", body, adminToken)
	serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)

	// List proposals.
	r = authedRequest("GET", "/api/v1/nodes/list-prop/proposals", nil, "")
	w := servePublicMux(t, "GET", "/api/v1/nodes/{slug}/proposals", handler.ListProposals(db), r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	result := decodeJSON(t, w)
	items, ok := result["items"].([]interface{})
	if !ok {
		t.Fatal("expected items array")
	}
	if len(items) != 1 {
		t.Errorf("expected 1 proposal, got %d", len(items))
	}
	first := items[0].(map[string]interface{})
	if first["author_name"] == nil || first["author_name"] == "" {
		t.Error("expected author_name in list response")
	}
}

func TestGetProposalWithTally(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "padmin3", "member")
	voter, voterToken := createTestUser(t, db, "voter3", "member")
	nodeID := createTestNode(t, db, admin.ID, "Tally Node", "tally-node", "open")
	openGovernanceRecord(t, db, nodeID)
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, voter.ID, nodeID, "member", "active")

	// Create proposal.
	body := map[string]interface{}{"title": "Tally Test", "duration_hours": 72}
	r := authedRequest("POST", "/api/v1/nodes/tally-node/proposals", body, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	createResult := decodeJSON(t, w)
	proposalID := createResult["id"].(string)

	// Vote approve from admin.
	voteBody := map[string]string{"value": "approve"}
	r = authedRequest("POST", "/api/v1/proposals/"+proposalID+"/vote", voteBody, adminToken)
	serveMux(t, db, "POST", "/api/v1/proposals/{id}/vote", handler.VoteOnProposal(db), r)

	// Vote reject from voter.
	voteBody = map[string]string{"value": "reject"}
	r = authedRequest("POST", "/api/v1/proposals/"+proposalID+"/vote", voteBody, voterToken)
	serveMux(t, db, "POST", "/api/v1/proposals/{id}/vote", handler.VoteOnProposal(db), r)

	// Get proposal.
	r = httptest.NewRequest("GET", "/api/v1/proposals/"+proposalID, nil)
	w = servePublicMux(t, "GET", "/api/v1/proposals/{id}", handler.GetProposal(db), r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	result := decodeJSON(t, w)
	if result["approve_count"].(float64) != 1 {
		t.Errorf("expected approve_count=1, got %v", result["approve_count"])
	}
	if result["reject_count"].(float64) != 1 {
		t.Errorf("expected reject_count=1, got %v", result["reject_count"])
	}
	voters, ok := result["voters"].([]interface{})
	if !ok || len(voters) != 2 {
		t.Errorf("expected 2 voters, got %v", len(voters))
	}
}

func TestVoteAndChangeVote(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "padmin4", "member")
	nodeID := createTestNode(t, db, admin.ID, "Vote Node", "vote-node", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	// A second eligible voter keeps the electorate above one — a sole
	// voter's decisive vote resolves immediately (docs/adr/041), which
	// would make the vote change below impossible.
	other, _ := createTestUser(t, db, "pvoter4", "member")
	createTestMembership(t, db, other.ID, nodeID, "member", "active")

	// Create proposal.
	body := map[string]interface{}{"title": "Vote Test", "duration_hours": 72}
	r := authedRequest("POST", "/api/v1/nodes/vote-node/proposals", body, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	createResult := decodeJSON(t, w)
	proposalID := createResult["id"].(string)

	// Vote approve.
	voteBody := map[string]string{"value": "approve"}
	r = authedRequest("POST", "/api/v1/proposals/"+proposalID+"/vote", voteBody, adminToken)
	w = serveMux(t, db, "POST", "/api/v1/proposals/{id}/vote", handler.VoteOnProposal(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Change vote to reject.
	voteBody = map[string]string{"value": "reject"}
	r = authedRequest("POST", "/api/v1/proposals/"+proposalID+"/vote", voteBody, adminToken)
	w = serveMux(t, db, "POST", "/api/v1/proposals/{id}/vote", handler.VoteOnProposal(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on vote change, got %d: %s", w.Code, w.Body.String())
	}

	// Verify only one vote exists with value=reject.
	var count int
	db.QueryRow("SELECT COUNT(*) FROM votes WHERE proposal_id = ?", proposalID).Scan(&count)
	if count != 1 {
		t.Errorf("expected 1 vote, got %d", count)
	}
	var voteValue string
	db.QueryRow("SELECT value FROM votes WHERE proposal_id = ? AND user_id = ?", proposalID, admin.ID).Scan(&voteValue)
	if voteValue != "reject" {
		t.Errorf("expected vote=reject, got %s", voteValue)
	}
}

// A follower is an interested observer, not a member (CONTEXT.md, "Member
// count"), and the tally is only coherent if the people who may vote are the
// same people eligibleVoters counts. This gate once called userHasMembership,
// which admits any active membership, so a follower's vote was counted in the
// numerator while the quorum denominator — admins and members — never saw it.
func TestVoteOnProposal_FollowerCannotVote(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "padmin20", "member")
	nodeID := createTestNode(t, db, admin.ID, "Follower Vote", "follower-vote", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	// Keep the electorate above one so the proposal stays open for the
	// follower's attempt (docs/adr/041 resolves a sole voter immediately).
	member, memberToken := createTestUser(t, db, "pmember20", "member")
	createTestMembership(t, db, member.ID, nodeID, "member", "active")
	follower, followerToken := createTestUser(t, db, "pfollower20", "member")
	createTestMembership(t, db, follower.ID, nodeID, "follower", "active")

	body := map[string]interface{}{"title": "Members Decide", "duration_hours": 72}
	r := authedRequest("POST", "/api/v1/nodes/follower-vote/proposals", body, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	proposalID := decodeJSON(t, w)["id"].(string)

	voteBody := map[string]string{"value": "approve"}
	r = authedRequest("POST", "/api/v1/proposals/"+proposalID+"/vote", voteBody, followerToken)
	w = serveMux(t, db, "POST", "/api/v1/proposals/{id}/vote", handler.VoteOnProposal(db), r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("follower vote: expected 403, got %d: %s", w.Code, w.Body.String())
	}

	var count int
	db.QueryRow("SELECT COUNT(*) FROM votes WHERE proposal_id = ? AND user_id = ?", proposalID, follower.ID).Scan(&count)
	if count != 0 {
		t.Errorf("expected no vote row for follower, got %d", count)
	}

	// The same request from a member is the control: the gate rejects the
	// role, not the proposal's state.
	r = authedRequest("POST", "/api/v1/proposals/"+proposalID+"/vote", voteBody, memberToken)
	w = serveMux(t, db, "POST", "/api/v1/proposals/{id}/vote", handler.VoteOnProposal(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("member vote: expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

// Nothing purges a vote when the voter stops being part of the electorate, so
// the tally has to exclude them at read time — otherwise their ballot stays in
// the numerator while eligibleVoters drops them from the denominator, and a
// quorum can be met by people who are no longer members.
func TestTally_ExcludesVotersWhoLeftTheElectorate(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "padmin21", "member")
	nodeID := createTestNode(t, db, admin.ID, "Tally Node", "tally-node", "open")
	openGovernanceRecord(t, db, nodeID)
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	demoted, demotedToken := createTestUser(t, db, "pdemoted21", "member")
	createTestMembership(t, db, demoted.ID, nodeID, "member", "active")
	departed, departedToken := createTestUser(t, db, "pdeparted21", "member")
	createTestMembership(t, db, departed.ID, nodeID, "member", "active")

	body := map[string]interface{}{"title": "Tally Test", "duration_hours": 72}
	r := authedRequest("POST", "/api/v1/nodes/tally-node/proposals", body, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	proposalID := decodeJSON(t, w)["id"].(string)

	// Everyone votes while still eligible.
	for _, token := range []string{adminToken, demotedToken, departedToken} {
		r = authedRequest("POST", "/api/v1/proposals/"+proposalID+"/vote", map[string]string{"value": "approve"}, token)
		w = serveMux(t, db, "POST", "/api/v1/proposals/{id}/vote", handler.VoteOnProposal(db), r)
		if w.Code != http.StatusOK {
			t.Fatalf("vote: expected 200, got %d: %s", w.Code, w.Body.String())
		}
	}

	// Then the electorate shifts under the open proposal: one demoted to
	// follower, one gone. Both keep their vote rows.
	mustExec(t, db, "UPDATE memberships SET role = 'follower' WHERE user_id = ? AND node_id = ?", demoted.ID, nodeID)
	mustExec(t, db, "UPDATE memberships SET status = 'left' WHERE user_id = ? AND node_id = ?", departed.ID, nodeID)

	var rowCount int
	db.QueryRow("SELECT COUNT(*) FROM votes WHERE proposal_id = ?", proposalID).Scan(&rowCount)
	if rowCount != 3 {
		t.Fatalf("expected all 3 vote rows to survive, got %d", rowCount)
	}

	r = authedRequest("GET", "/api/v1/proposals/"+proposalID, nil, "")
	w = servePublicMux(t, "GET", "/api/v1/proposals/{id}", handler.GetProposal(db), r)
	result := decodeJSON(t, w)

	if got := result["approve_count"]; got != float64(1) {
		t.Errorf("expected approve_count=1 (admin only), got %v", got)
	}
	// The tally and the electorate must describe the same people, or quorum
	// arithmetic divides by the wrong denominator.
	if got := result["eligible_voters"]; got != float64(1) {
		t.Errorf("expected eligible_voters=1, got %v", got)
	}

	// The list is the record, not the tally: all three ballots are still
	// reported, each saying whether it counts. A vote is a fact; whether it
	// counts is a separate question (docs/adr/044).
	voters, ok := result["voters"].([]interface{})
	if !ok || len(voters) != 3 {
		t.Fatalf("expected all 3 voters listed, got %v", result["voters"])
	}
	counted := map[string]bool{}
	for _, v := range voters {
		vm := v.(map[string]interface{})
		counted[vm["username"].(string)] = vm["counted"].(bool)
	}
	for name, want := range map[string]bool{
		"padmin21":    true,
		"pdemoted21":  false,
		"pdeparted21": false,
	} {
		if counted[name] != want {
			t.Errorf("%s: expected counted=%v, got %v", name, want, counted[name])
		}
	}
}

// The UI reads an empty voter list as "this was applied without a vote"
// (docs/adr/041). That inference is only sound while the list is the complete
// record — filtering it would make a proposal that was genuinely voted on and
// passed, whose voters have since left, describe itself as never voted on.
func TestVoterList_SurvivesEveryVoterLeaving(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "padmin23", "member")
	nodeID := createTestNode(t, db, admin.ID, "Departed", "departed", "open")
	openGovernanceRecord(t, db, nodeID)
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	voter, voterToken := createTestUser(t, db, "pvoter23", "member")
	createTestMembership(t, db, voter.ID, nodeID, "member", "active")

	body := map[string]interface{}{"title": "Voted And Passed", "duration_hours": 72}
	r := authedRequest("POST", "/api/v1/nodes/departed/proposals", body, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	proposalID := decodeJSON(t, w)["id"].(string)

	for _, token := range []string{adminToken, voterToken} {
		r = authedRequest("POST", "/api/v1/proposals/"+proposalID+"/vote", map[string]string{"value": "approve"}, token)
		serveMux(t, db, "POST", "/api/v1/proposals/{id}/vote", handler.VoteOnProposal(db), r)
	}

	// Everyone who voted subsequently leaves.
	mustExec(t, db, "UPDATE memberships SET status = 'left' WHERE node_id = ?", nodeID)

	r = authedRequest("GET", "/api/v1/proposals/"+proposalID, nil, "")
	w = servePublicMux(t, "GET", "/api/v1/proposals/{id}", handler.GetProposal(db), r)
	result := decodeJSON(t, w)

	voters, ok := result["voters"].([]interface{})
	if !ok || len(voters) != 2 {
		t.Fatalf("expected the voter list to survive an empty electorate, got %v", result["voters"])
	}
	for _, v := range voters {
		if vm := v.(map[string]interface{}); vm["counted"] != false {
			t.Errorf("expected counted=false for %v", vm["username"])
		}
	}
	if got := result["approve_count"]; got != float64(0) {
		t.Errorf("expected approve_count=0, got %v", got)
	}
}

// An instance admin curates instance-wide options and does not override
// per-patch choices (CONTEXT.md, "Instance admin"). Voting is the most
// per-patch choice there is, and the site-wide role is not a seat in every
// patch's electorate — eligibleVoters never counted them, so letting them vote
// put a ballot in the numerator that the denominator could not see.
func TestVoteOnProposal_InstanceAdminWithoutMembershipCannotVote(t *testing.T) {
	db := setupTestDB(t)
	owner, ownerToken := createTestUser(t, db, "powner22", "member")
	nodeID := createTestNode(t, db, owner.ID, "Autonomy", "autonomy", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")
	member, _ := createTestUser(t, db, "pmember22", "member")
	createTestMembership(t, db, member.ID, nodeID, "member", "active")

	// Site-wide admin, no membership in this patch.
	_, instanceAdminToken := createTestUser(t, db, "pinstance22", "admin")

	body := map[string]interface{}{"title": "Patch Business", "duration_hours": 72}
	r := authedRequest("POST", "/api/v1/nodes/autonomy/proposals", body, ownerToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	proposalID := decodeJSON(t, w)["id"].(string)

	r = authedRequest("POST", "/api/v1/proposals/"+proposalID+"/vote", map[string]string{"value": "approve"}, instanceAdminToken)
	w = serveMux(t, db, "POST", "/api/v1/proposals/{id}/vote", handler.VoteOnProposal(db), r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("instance admin vote: expected 403, got %d: %s", w.Code, w.Body.String())
	}

	var count int
	db.QueryRow("SELECT COUNT(*) FROM votes WHERE proposal_id = ?", proposalID).Scan(&count)
	if count != 0 {
		t.Errorf("expected no vote row, got %d", count)
	}
}

func TestVoteAfterWindowExpires(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "padmin5", "member")
	nodeID := createTestNode(t, db, admin.ID, "Expired Node", "expired-node", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	// Create proposal with already-expired voting window.
	proposalID := auth.NewUUIDv7()
	pastTime := time.Now().UTC().Add(-1 * time.Hour).Format("2006-01-02T15:04:05.000Z")
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	_, err := db.Exec(
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, proposal_type, duration_hours, voting_ends_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'open', 'other', 1, ?, ?, ?)`,
		proposalID, nodeID, admin.ID, "Expired Proposal", "", pastTime, now, now,
	)
	if err != nil {
		t.Fatalf("insert expired proposal: %v", err)
	}

	// Try to vote — should fail.
	voteBody := map[string]string{"value": "approve"}
	r := authedRequest("POST", "/api/v1/proposals/"+proposalID+"/vote", voteBody, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/proposals/{id}/vote", handler.VoteOnProposal(db), r)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for expired voting, got %d: %s", w.Code, w.Body.String())
	}
}

func TestWithdrawByAuthor(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "admin6", "member")
	author, authorToken := createTestUser(t, db, "author6", "member")
	nodeID := createTestNode(t, db, admin.ID, "Withdraw Node", "withdraw-node", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, author.ID, nodeID, "member", "active")

	// Create proposal as a plain member.
	body := map[string]interface{}{"title": "To Withdraw", "duration_hours": 72}
	r := authedRequest("POST", "/api/v1/nodes/withdraw-node/proposals", body, authorToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	if w.Code != http.StatusCreated {
		t.Fatalf("create proposal: expected 201, got %d: %s", w.Code, w.Body.String())
	}
	createResult := decodeJSON(t, w)
	proposalID := createResult["id"].(string)

	// Withdraw as the plain-member author (not an admin).
	r = authedRequest("DELETE", "/api/v1/proposals/"+proposalID, nil, authorToken)
	w = serveMux(t, db, "DELETE", "/api/v1/proposals/{id}", handler.WithdrawProposal(db), r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	result := decodeJSON(t, w)
	if result["status"] != "withdrawn" {
		t.Errorf("expected status=withdrawn, got %v", result["status"])
	}

	// The SPA renders from `state`, not `status` — if only one moves the
	// page keeps showing an open vote after the withdraw toast.
	var state string
	if err := db.QueryRow("SELECT state FROM proposals WHERE id = ?", proposalID).Scan(&state); err != nil {
		t.Fatalf("read state: %v", err)
	}
	if state != "withdrawn" {
		t.Errorf("expected state=withdrawn, got %q", state)
	}
}

func TestWithdrawByNonAuthor(t *testing.T) {
	db := setupTestDB(t)
	author, authorToken := createTestUser(t, db, "author7", "member")
	other, otherToken := createTestUser(t, db, "other7", "member")
	nodeID := createTestNode(t, db, author.ID, "NonWith Node", "nonwith-node", "open")
	createTestMembership(t, db, author.ID, nodeID, "admin", "active")
	createTestMembership(t, db, other.ID, nodeID, "member", "active")

	// Create proposal.
	body := map[string]interface{}{"title": "Cannot Withdraw", "duration_hours": 72}
	r := authedRequest("POST", "/api/v1/nodes/nonwith-node/proposals", body, authorToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	createResult := decodeJSON(t, w)
	proposalID := createResult["id"].(string)

	// Try to withdraw as a non-author active member of the same patch.
	r = authedRequest("DELETE", "/api/v1/proposals/"+proposalID, nil, otherToken)
	w = serveMux(t, db, "DELETE", "/api/v1/proposals/{id}", handler.WithdrawProposal(db), r)

	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", w.Code, w.Body.String())
	}

	var status string
	if err := db.QueryRow("SELECT status FROM proposals WHERE id = ?", proposalID).Scan(&status); err != nil {
		t.Fatalf("read status: %v", err)
	}
	if status != "open" {
		t.Errorf("expected proposal status to remain 'open', got %q", status)
	}
}

func TestVoteResolutionOnExpiredProposal(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "padmin8", "member")
	voter, voterToken := createTestUser(t, db, "voter8", "member")
	nodeID := createTestNode(t, db, admin.ID, "Resolve Node", "resolve-node", "open")
	openGovernanceRecord(t, db, nodeID)
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, voter.ID, nodeID, "member", "active")

	// Create proposal with past voting_ends_at.
	proposalID := auth.NewUUIDv7()
	pastTime := time.Now().UTC().Add(-1 * time.Hour).Format("2006-01-02T15:04:05.000Z")
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	_, err := db.Exec(
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, proposal_type, duration_hours, voting_ends_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'open', 'other', 1, ?, ?, ?)`,
		proposalID, nodeID, admin.ID, "Resolve Test", "", pastTime, now, now,
	)
	if err != nil {
		t.Fatalf("insert proposal: %v", err)
	}

	// Add votes directly.
	_, _ = db.Exec("INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')", auth.NewUUIDv7(), proposalID, admin.ID)
	_, _ = db.Exec("INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')", auth.NewUUIDv7(), proposalID, voter.ID)

	// Trigger resolution by getting the proposal.
	r := httptest.NewRequest("GET", "/api/v1/proposals/"+proposalID, nil)
	w := servePublicMux(t, "GET", "/api/v1/proposals/{id}", handler.GetProposal(db), r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	result := decodeJSON(t, w)
	if result["status"] != "approved" {
		t.Errorf("expected status=passed, got %v", result["status"])
	}
	// The proposal page renders from `state` — if resolution leaves it at
	// 'voting' the page keeps showing an open vote after the window closed.
	if result["state"] != "approved" {
		t.Errorf("expected state=approved in response, got %v", result["state"])
	}

	// Verify in DB.
	var dbStatus, dbState string
	db.QueryRow("SELECT status, state FROM proposals WHERE id = ?", proposalID).Scan(&dbStatus, &dbState)
	if dbStatus != "approved" {
		t.Errorf("expected DB status=approved, got %s", dbStatus)
	}
	if dbState != "approved" {
		t.Errorf("expected DB state=approved, got %s", dbState)
	}

	// Suppress unused variable warnings.
	_ = adminToken
	_ = voterToken
}

// --- Amendment and Governance Config Tests ---

// setupGovernanceForNode initializes a governance repo for a test node.
func setupGovernanceForNode(t *testing.T, nodeID string) string {
	t.Helper()
	dataDir := t.TempDir()
	governance.SetDataDir(dataDir)
	if err := governance.InitInstanceRepo(dataDir); err != nil {
		t.Fatalf("init instance repo: %v", err)
	}
	if err := governance.ForkForNode(dataDir, nodeID, "casual"); err != nil {
		t.Fatalf("fork for node: %v", err)
	}
	t.Cleanup(func() { governance.SetDataDir("") })
	return dataDir
}

func TestCreateAmendmentProposal(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "amend_admin1", "member")
	nodeID := createTestNode(t, db, admin.ID, "Amendment Node", "amendment-node", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	// Set up governance repo.
	setupGovernanceForNode(t, nodeID)

	// Set governance config on the node.
	db.Exec(`UPDATE nodes SET governance_config = ? WHERE id = ?`,
		`{"decision_method":"majority","quorum_percent":25,"default_vote_duration_hours":168,"amendment_threshold":"supermajority","amendment_auto_apply":true,"succession_policy":"longest_tenure","min_voting_tenure_days":0}`,
		nodeID)

	body := map[string]interface{}{
		"title":          "Amend Community Standards",
		"body":           "Updating the community standards",
		"proposal_type":  "amendment",
		"target_doc":     "community-standards.md",
		"proposed_body":  "# Updated Community Standards\n\nNew content here.",
		"duration_hours": 72,
	}
	r := authedRequest("POST", "/api/v1/nodes/amendment-node/proposals", body, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
	result := decodeJSON(t, w)
	if result["target_doc"] != "community-standards.md" {
		t.Errorf("expected target_doc=community-standards.md, got %v", result["target_doc"])
	}
	if result["proposed_branch"] == nil || result["proposed_branch"] == "" {
		t.Error("expected proposed_branch to be set")
	}
	if result["git_sha"] == nil || result["git_sha"] == "" {
		t.Error("expected git_sha to be set")
	}
	if result["proposal_type"] != "amendment" {
		t.Errorf("expected proposal_type=amendment, got %v", result["proposal_type"])
	}
}

func TestCreateAmendmentProposal_AdminFastTrackApplies(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "amend_admin_ft", "member")
	nodeID := createTestNode(t, db, admin.ID, "FastTrack Node", "fasttrack-node", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	dataDir := setupGovernanceForNode(t, nodeID)

	// Admin-decides rules: the one decision method that applies an admin's
	// change directly (docs/adr/041).
	db.Exec(`UPDATE nodes SET governance_config = ? WHERE id = ?`,
		`{"decision_method":"admin","quorum_percent":0,"default_vote_duration_hours":0,"amendment_threshold":"majority","amendment_auto_apply":true,"succession_policy":"longest_tenure","min_voting_tenure_days":0}`,
		nodeID)

	// DB-canonical lining row the fast-track must sync after merging (adr/011).
	db.Exec(`INSERT INTO governance_docs (id, node_id, title, body, version, created_by) VALUES (?, ?, 'Community Standards', 'old body', 1, ?)`,
		auth.NewUUIDv7(), nodeID, admin.ID)

	body := map[string]interface{}{
		"title":         "Fast-track amendment",
		"body":          "apply immediately",
		"proposal_type": "amendment",
		"target_doc":    "community-standards.md",
		"proposed_body": "# Standards\n\nFast-tracked content.",
	}
	r := authedRequest("POST", "/api/v1/nodes/fasttrack-node/proposals", body, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
	result := decodeJSON(t, w)
	if result["state"] != "in_effect" {
		t.Errorf("expected state=in_effect, got %v", result["state"])
	}
	// The status write must survive the schema CHECK — 'passed' used to be
	// silently rejected, leaving fast-tracked amendments 'open' forever.
	if result["status"] != "approved" {
		t.Errorf("expected status=approved, got %v", result["status"])
	}

	// The merge must have landed on the git main branch.
	content, err := governance.GetDocument(dataDir, nodeID, "community-standards.md")
	if err != nil {
		t.Fatalf("GetDocument after fast-track: %v", err)
	}
	if !strings.Contains(content, "Fast-tracked content") {
		t.Errorf("git main missing amended content, got: %q", content)
	}

	// The DB-canonical doc must be synced to the merged content.
	var docBody string
	db.QueryRow(`SELECT body FROM governance_docs WHERE node_id = ?`, nodeID).Scan(&docBody)
	if !strings.Contains(docBody, "Fast-tracked content") {
		t.Errorf("governance_docs not synced after fast-track, got: %q", docBody)
	}
}

func TestCreateAmendmentProposal_VotingRulesDoNotBypass(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "amend_admin_nb", "member")
	nodeID := createTestNode(t, db, admin.ID, "NoBypass Node", "nobypass-node", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	setupGovernanceForNode(t, nodeID)

	// Casual-style rules: maintainer leadership, no quorum, majority vote.
	// These used to fast-track admin proposals past the vote the charter
	// promised; under docs/adr/041 only decision_method "admin" applies
	// directly, so this proposal must open for voting.
	db.Exec(`UPDATE nodes SET governance_config = ? WHERE id = ?`,
		`{"decision_method":"majority","quorum_percent":0,"default_vote_duration_hours":72,"amendment_threshold":"majority","amendment_auto_apply":true,"leadership_model":"maintainer","succession_policy":"longest_tenure","min_voting_tenure_days":0}`,
		nodeID)

	body := map[string]interface{}{
		"title":         "Not a fast-track",
		"proposal_type": "amendment",
		"target_doc":    "community-standards.md",
		"proposed_body": "# Standards\n\nMust be voted on.",
	}
	r := authedRequest("POST", "/api/v1/nodes/nobypass-node/proposals", body, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
	result := decodeJSON(t, w)
	if result["state"] != "voting" {
		t.Errorf("expected state=voting, got %v", result["state"])
	}
	if result["status"] != "open" {
		t.Errorf("expected status=open, got %v", result["status"])
	}
}

func TestSoleVoterEarlyClose(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "sole_admin", "member")
	nodeID := createTestNode(t, db, admin.ID, "Sole Node", "sole-node", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	db.Exec(`UPDATE nodes SET governance_config = ? WHERE id = ?`,
		`{"decision_method":"majority","quorum_percent":0,"default_vote_duration_hours":72,"amendment_threshold":"majority","amendment_auto_apply":true,"succession_policy":"longest_tenure","min_voting_tenure_days":0}`,
		nodeID)

	body := map[string]interface{}{"title": "Sole voter proposal", "duration_hours": 72}
	r := authedRequest("POST", "/api/v1/nodes/sole-node/proposals", body, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	createResult := decodeJSON(t, w)
	proposalID := createResult["id"].(string)

	// Submitting is not voting: the proposal must still be open.
	var status string
	db.QueryRow("SELECT status FROM proposals WHERE id = ?", proposalID).Scan(&status)
	if status != "open" {
		t.Fatalf("expected open after submit, got %s", status)
	}

	// The only eligible voter's ballot resolves it immediately (docs/adr/041,
	// now the one-voter case of
	// docs/adr/2026-12-03-a-vote-everyone-answered-the-same-way-is-decided.md):
	// no waiting out the 72-hour window. Their abstention would close it too,
	// which proposal_early_close_test.go covers.
	voteBody := map[string]string{"value": "approve"}
	r = authedRequest("POST", "/api/v1/proposals/"+proposalID+"/vote", voteBody, adminToken)
	w = serveMux(t, db, "POST", "/api/v1/proposals/{id}/vote", handler.VoteOnProposal(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on vote, got %d: %s", w.Code, w.Body.String())
	}
	db.QueryRow("SELECT status FROM proposals WHERE id = ?", proposalID).Scan(&status)
	if status != "approved" {
		t.Errorf("expected approved after sole-voter approve, got %s", status)
	}
}

func TestSoleVoterEarlyClose_NotWithTwoVoters(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "duo_admin", "member")
	other, _ := createTestUser(t, db, "duo_member", "member")
	nodeID := createTestNode(t, db, admin.ID, "Duo Node", "duo-node", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, other.ID, nodeID, "member", "active")

	body := map[string]interface{}{"title": "Duo proposal", "duration_hours": 72}
	r := authedRequest("POST", "/api/v1/nodes/duo-node/proposals", body, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	createResult := decodeJSON(t, w)
	proposalID := createResult["id"].(string)

	voteBody := map[string]string{"value": "approve"}
	r = authedRequest("POST", "/api/v1/proposals/"+proposalID+"/vote", voteBody, adminToken)
	serveMux(t, db, "POST", "/api/v1/proposals/{id}/vote", handler.VoteOnProposal(db), r)

	// Two eligible voters — the window stays open even though one voted.
	var status string
	db.QueryRow("SELECT status FROM proposals WHERE id = ?", proposalID).Scan(&status)
	if status != "open" {
		t.Errorf("expected open with a second eligible voter, got %s", status)
	}
}

func TestGetAmendmentProposal_IncludesCurrentContent(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "amend_admin2", "member")
	nodeID := createTestNode(t, db, admin.ID, "AmendGet Node", "amendget-node", "open")
	openGovernanceRecord(t, db, nodeID)
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	setupGovernanceForNode(t, nodeID)

	db.Exec(`UPDATE nodes SET governance_config = ? WHERE id = ?`,
		`{"decision_method":"majority","quorum_percent":25,"default_vote_duration_hours":168,"amendment_threshold":"supermajority","amendment_auto_apply":true,"succession_policy":"longest_tenure","min_voting_tenure_days":0}`,
		nodeID)

	// Create the amendment proposal.
	body := map[string]interface{}{
		"title":          "Amend Standards Again",
		"body":           "More changes",
		"proposal_type":  "amendment",
		"target_doc":     "community-standards.md",
		"proposed_body":  "# Revised Standards\n\nAll new content.",
		"duration_hours": 48,
	}
	r := authedRequest("POST", "/api/v1/nodes/amendget-node/proposals", body, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	if w.Code != http.StatusCreated {
		t.Fatalf("create amendment: expected 201, got %d: %s", w.Code, w.Body.String())
	}
	createResult := decodeJSON(t, w)
	proposalID := createResult["id"].(string)

	// GET the proposal.
	r = httptest.NewRequest("GET", "/api/v1/proposals/"+proposalID, nil)
	w = servePublicMux(t, "GET", "/api/v1/proposals/{id}", handler.GetProposal(db), r)

	if w.Code != http.StatusOK {
		t.Fatalf("get amendment: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	result := decodeJSON(t, w)

	// Should include current_doc_content from the governance repo.
	currentContent, ok := result["current_doc_content"].(string)
	if !ok || currentContent == "" {
		t.Error("expected current_doc_content to be a non-empty string")
	}
	// Should include proposed_body.
	proposedBody, ok := result["proposed_body"].(string)
	if !ok || proposedBody == "" {
		t.Error("expected proposed_body to be a non-empty string")
	}
	if proposedBody != "# Revised Standards\n\nAll new content." {
		t.Errorf("unexpected proposed_body: %v", proposedBody)
	}
}

func TestProposalResolution_QuorumNotMet(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "quorum_admin1", "member")
	_, _ = createTestUser(t, db, "quorum_m1", "member")
	m2, _ := createTestUser(t, db, "quorum_m2", "member")
	m3, _ := createTestUser(t, db, "quorum_m3", "member")
	nodeID := createTestNode(t, db, admin.ID, "Quorum Node", "quorum-node", "open")
	openGovernanceRecord(t, db, nodeID)
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	// Look up m1 ID.
	var m1ID string
	db.QueryRow("SELECT id FROM users WHERE username = 'quorum_m1'").Scan(&m1ID)

	createTestMembership(t, db, m1ID, nodeID, "member", "active")
	createTestMembership(t, db, m2.ID, nodeID, "member", "active")
	createTestMembership(t, db, m3.ID, nodeID, "member", "active")

	// Set governance config with 25% quorum.
	db.Exec(`UPDATE nodes SET governance_config = ? WHERE id = ?`,
		`{"decision_method":"majority","quorum_percent":25,"default_vote_duration_hours":168}`,
		nodeID)

	// Create a proposal with already-expired voting window and NO votes.
	proposalID := auth.NewUUIDv7()
	pastTime := time.Now().UTC().Add(-1 * time.Hour).Format("2006-01-02T15:04:05.000Z")
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	_, err := db.Exec(
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, proposal_type, duration_hours, voting_ends_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'open', 'action', 1, ?, ?, ?)`,
		proposalID, nodeID, admin.ID, "Quorum Test No Votes", "", pastTime, now, now,
	)
	if err != nil {
		t.Fatalf("insert proposal: %v", err)
	}

	// Trigger resolution by GET.
	r := httptest.NewRequest("GET", "/api/v1/proposals/"+proposalID, nil)
	w := servePublicMux(t, "GET", "/api/v1/proposals/{id}", handler.GetProposal(db), r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	result := decodeJSON(t, w)

	// Quorum (25% of 4 = 1 vote needed) was not met (0 votes) and the window
	// has closed, so the proposal lapses (docs/adr/097): the schema's
	// terminal "rejected" status, and a state that says nobody decided it.
	// It used to stay "open" here forever.
	if result["status"] != "rejected" || result["state"] != "lapsed" {
		t.Errorf("expected status=rejected state=lapsed (quorum not met at close), got %v/%v", result["status"], result["state"])
	}
}

func TestProposalResolution_QuorumMet_MajorityPasses(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "qpass_admin", "member")
	m1, _ := createTestUser(t, db, "qpass_m1", "member")
	m2, _ := createTestUser(t, db, "qpass_m2", "member")
	m3, _ := createTestUser(t, db, "qpass_m3", "member")
	nodeID := createTestNode(t, db, admin.ID, "QPass Node", "qpass-node", "open")
	openGovernanceRecord(t, db, nodeID)
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, m1.ID, nodeID, "member", "active")
	createTestMembership(t, db, m2.ID, nodeID, "member", "active")
	createTestMembership(t, db, m3.ID, nodeID, "member", "active")

	// 25% quorum => 1 vote needed out of 4 members.
	db.Exec(`UPDATE nodes SET governance_config = ? WHERE id = ?`,
		`{"decision_method":"majority","quorum_percent":25,"default_vote_duration_hours":168}`,
		nodeID)

	// Create proposal with expired voting window.
	proposalID := auth.NewUUIDv7()
	pastTime := time.Now().UTC().Add(-1 * time.Hour).Format("2006-01-02T15:04:05.000Z")
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	_, err := db.Exec(
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, proposal_type, duration_hours, voting_ends_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'open', 'action', 1, ?, ?, ?)`,
		proposalID, nodeID, admin.ID, "Quorum Pass Test", "", pastTime, now, now,
	)
	if err != nil {
		t.Fatalf("insert proposal: %v", err)
	}

	// 2 of 4 members vote approve (50% > 25% quorum, majority passes).
	db.Exec("INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')", auth.NewUUIDv7(), proposalID, m1.ID)
	db.Exec("INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')", auth.NewUUIDv7(), proposalID, m2.ID)

	// Trigger resolution via GET.
	r := httptest.NewRequest("GET", "/api/v1/proposals/"+proposalID, nil)
	w := servePublicMux(t, "GET", "/api/v1/proposals/{id}", handler.GetProposal(db), r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	result := decodeJSON(t, w)
	if result["status"] != "approved" {
		t.Errorf("expected status=approved, got %v", result["status"])
	}

	// Verify in DB.
	var dbStatus string
	db.QueryRow("SELECT status FROM proposals WHERE id = ?", proposalID).Scan(&dbStatus)
	if dbStatus != "approved" {
		t.Errorf("expected DB status=approved, got %s", dbStatus)
	}
}

func TestProposalResolution_AmendmentAutoApply(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "auto_admin", "member")
	voter, _ := createTestUser(t, db, "auto_voter", "member")
	nodeID := createTestNode(t, db, admin.ID, "AutoApply Node", "autoapply-node", "open")
	openGovernanceRecord(t, db, nodeID)
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, voter.ID, nodeID, "member", "active")

	dataDir := setupGovernanceForNode(t, nodeID)

	// Governance config: majority, 0% quorum (always met), auto_apply enabled.
	db.Exec(`UPDATE nodes SET governance_config = ? WHERE id = ?`,
		`{"decision_method":"majority","quorum_percent":0,"default_vote_duration_hours":168,"amendment_threshold":"majority","amendment_auto_apply":true,"min_voting_tenure_days":0}`,
		nodeID)

	// Create amendment proposal with expired voting window.
	proposalID := auth.NewUUIDv7()
	pastTime := time.Now().UTC().Add(-1 * time.Hour).Format("2006-01-02T15:04:05.000Z")
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	branchName := "amendment-" + proposalID[:8]

	// Create the git branch with the proposed content.
	proposedContent := "# Amended Community Standards\n\nThis is the auto-applied amendment."
	sha, err := governance.CreateBranch(dataDir, nodeID, branchName, "community-standards.md", proposedContent, "Test Admin", "admin@test.local", "Proposed amendment")
	if err != nil {
		t.Fatalf("create branch: %v", err)
	}

	_, err = db.Exec(
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, proposal_type, duration_hours, voting_ends_at, created_at, updated_at, target_doc, proposed_branch, proposed_body, git_sha) VALUES (?, ?, ?, ?, ?, 'open', 'amendment', 1, ?, ?, ?, ?, ?, ?, ?)`,
		proposalID, nodeID, admin.ID, "Auto Apply Amendment", "Testing auto apply", pastTime, now, now, "community-standards.md", branchName, proposedContent, sha,
	)
	if err != nil {
		t.Fatalf("insert amendment proposal: %v", err)
	}

	// Add approve votes (majority).
	db.Exec("INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')", auth.NewUUIDv7(), proposalID, admin.ID)
	db.Exec("INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')", auth.NewUUIDv7(), proposalID, voter.ID)

	// Trigger resolution via GET.
	r := httptest.NewRequest("GET", "/api/v1/proposals/"+proposalID, nil)
	w := servePublicMux(t, "GET", "/api/v1/proposals/{id}", handler.GetProposal(db), r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	result := decodeJSON(t, w)
	if result["status"] != "approved" {
		t.Errorf("expected status=approved, got %v", result["status"])
	}
	// Auto-apply merged the branch, so there is nothing left for an admin to
	// make official — the proposal lands in_effect, not approved.
	if result["state"] != "in_effect" {
		t.Errorf("expected state=in_effect in response, got %v", result["state"])
	}
	var dbState, dbAppliedAt string
	db.QueryRow("SELECT state, COALESCE(applied_at,'') FROM proposals WHERE id = ?", proposalID).Scan(&dbState, &dbAppliedAt)
	if dbState != "in_effect" {
		t.Errorf("expected DB state=in_effect, got %s", dbState)
	}
	if dbAppliedAt == "" {
		t.Error("expected applied_at to be stamped by auto-apply")
	}

	// Verify the governance doc was updated (branch merged).
	content, err := governance.GetDocument(dataDir, nodeID, "community-standards.md")
	if err != nil {
		t.Fatalf("get document after merge: %v", err)
	}
	if content != proposedContent {
		t.Errorf("expected merged content=%q, got %q", proposedContent, content)
	}
}

func TestVoteOnProposal_TenureCheck(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "tenure_admin", "member")
	newMember, newMemberToken := createTestUser(t, db, "tenure_new", "member")
	nodeID := createTestNode(t, db, admin.ID, "Tenure Node", "tenure-node", "open")
	predateNode(t, db, nodeID) // the tenure rule applies in full (docs/adr/098)
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, newMember.ID, nodeID, "member", "active")

	// Set min_voting_tenure_days=30.
	db.Exec(`UPDATE nodes SET governance_config = ? WHERE id = ?`,
		`{"decision_method":"majority","quorum_percent":0,"min_voting_tenure_days":30}`,
		nodeID)

	// The member joined "just now" (default), so they should not be able to vote.

	// Create proposal.
	body := map[string]interface{}{"title": "Tenure Test", "duration_hours": 72}
	r := authedRequest("POST", "/api/v1/nodes/tenure-node/proposals", body, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	if w.Code != http.StatusCreated {
		t.Fatalf("create proposal: expected 201, got %d: %s", w.Code, w.Body.String())
	}
	createResult := decodeJSON(t, w)
	proposalID := createResult["id"].(string)

	// New member tries to vote.
	voteBody := map[string]string{"value": "approve"}
	r = authedRequest("POST", "/api/v1/proposals/"+proposalID+"/vote", voteBody, newMemberToken)
	w = serveMux(t, db, "POST", "/api/v1/proposals/{id}/vote", handler.VoteOnProposal(db), r)

	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for new member tenure check, got %d: %s", w.Code, w.Body.String())
	}
}

func TestVoteOnProposal_TenureCheck_OldMemberPasses(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "tenure_admin2", "member")
	oldMember, oldMemberToken := createTestUser(t, db, "tenure_old", "member")
	nodeID := createTestNode(t, db, admin.ID, "Tenure2 Node", "tenure2-node", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, oldMember.ID, nodeID, "member", "active")

	// Set min_voting_tenure_days=30.
	db.Exec(`UPDATE nodes SET governance_config = ? WHERE id = ?`,
		`{"decision_method":"majority","quorum_percent":0,"min_voting_tenure_days":30}`,
		nodeID)

	// Backdate the member's joined_at to 60 days ago.
	sixtyDaysAgo := time.Now().UTC().Add(-60 * 24 * time.Hour).Format("2006-01-02T15:04:05.000Z")
	db.Exec("UPDATE memberships SET joined_at = ? WHERE user_id = ? AND node_id = ?", sixtyDaysAgo, oldMember.ID, nodeID)

	// Create proposal.
	body := map[string]interface{}{"title": "Tenure Pass Test", "duration_hours": 72}
	r := authedRequest("POST", "/api/v1/nodes/tenure2-node/proposals", body, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	if w.Code != http.StatusCreated {
		t.Fatalf("create proposal: expected 201, got %d: %s", w.Code, w.Body.String())
	}
	createResult := decodeJSON(t, w)
	proposalID := createResult["id"].(string)

	// Old member votes -- should succeed.
	voteBody := map[string]string{"value": "approve"}
	r = authedRequest("POST", "/api/v1/proposals/"+proposalID+"/vote", voteBody, oldMemberToken)
	w = serveMux(t, db, "POST", "/api/v1/proposals/{id}/vote", handler.VoteOnProposal(db), r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for old member vote, got %d: %s", w.Code, w.Body.String())
	}
}

func TestCreateProposal_BroadcastsActivity(t *testing.T) {
	db := setupTestDB(t)

	ap.SetDomain("broadcast.test.example.com")
	t.Cleanup(func() { ap.SetDomain("") })

	admin, adminToken := createTestUser(t, db, "bc_admin", "member")
	nodeID := createTestNode(t, db, admin.ID, "Broadcast Node", "broadcast-node", "open")
	openGovernanceRecord(t, db, nodeID)
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	// Add an ap_follower so BroadcastToFollowers has a target inbox.
	followerID := auth.NewUUIDv7()
	_, err := db.Exec(
		`INSERT INTO ap_followers (id, local_actor_type, local_actor_id, remote_actor_id, remote_inbox, accepted) VALUES (?, 'node', ?, 'https://remote.example.com/ap/users/remote1', 'https://remote.example.com/inbox', 1)`,
		followerID, nodeID,
	)
	if err != nil {
		t.Fatalf("insert ap_follower: %v", err)
	}

	// Create proposal via handler.
	body := map[string]interface{}{
		"title":          "Broadcast Test Proposal",
		"body":           "This proposal should trigger a broadcast.",
		"proposal_type":  "action",
		"duration_hours": 48,
	}
	r := authedRequest("POST", "/api/v1/nodes/broadcast-node/proposals", body, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	// Wait for the goroutine to complete.
	time.Sleep(100 * time.Millisecond)

	// Check ap_outbox_queue for a pending entry.
	var count int
	err = db.QueryRow("SELECT COUNT(*) FROM ap_outbox_queue WHERE status = 'pending'").Scan(&count)
	if err != nil {
		t.Fatalf("query outbox queue: %v", err)
	}
	if count < 1 {
		t.Fatalf("expected at least 1 pending entry in ap_outbox_queue, got %d", count)
	}

	// Verify the activity JSON contains the Create type and proposal title.
	var activityJSON string
	err = db.QueryRow("SELECT activity_json FROM ap_outbox_queue WHERE status = 'pending' LIMIT 1").Scan(&activityJSON)
	if err != nil {
		t.Fatalf("query activity_json: %v", err)
	}
	if !strings.Contains(activityJSON, `"type":"Create"`) {
		t.Errorf("expected activity_json to contain '\"type\":\"Create\"', got: %s", activityJSON)
	}
	if !strings.Contains(activityJSON, "Broadcast Test Proposal") {
		t.Errorf("expected activity_json to contain proposal title, got: %s", activityJSON)
	}
}

// TestVote_HiddenMembershipDoesNotFederate: docs/adr/006's switch reaches the
// federation wire (docs/adr/095 decision 7's correction).
//
// Only a member of a patch may vote on its proposals, so a gv:Vote naming an
// actor and a node asserts that membership to every remote reader. The REST
// roster already substitutes HiddenMemberName for a hidden member; before this
// gate the same ballot went out by name on the same request.
//
// Suppression, not anonymization: the assertion is what the activity is, so
// the test asserts an empty queue rather than an absent actor field. A
// visible member's vote in the same shape proves the gate is the switch and
// not a broken broadcast.
func TestVote_HiddenMembershipDoesNotFederate(t *testing.T) {
	db := setupTestDB(t)

	ap.SetDomain("hidden.test.example.com")
	t.Cleanup(func() { ap.SetDomain("") })

	admin, _ := createTestUser(t, db, "hv_admin", "member")
	nodeID := createTestNode(t, db, admin.ID, "Hidden Vote Node", "hidden-vote-node", "open")
	// Opened so the suppression under test is the membership one. A closed
	// patch federates no ballot from anybody
	// (docs/adr/2026-09-18-the-default-should-match-the-assumption.md),
	// which would make this pass whether or not the hidden-membership
	// gate existed.
	openGovernanceRecord(t, db, nodeID)
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	hidden, hiddenToken := createTestUser(t, db, "hv_hidden", "member")
	createTestMembership(t, db, hidden.ID, nodeID, "member", "active")
	if _, err := db.Exec("UPDATE memberships SET visible = 0 WHERE user_id = ? AND node_id = ?", hidden.ID, nodeID); err != nil {
		t.Fatalf("hide membership: %v", err)
	}

	seen, seenToken := createTestUser(t, db, "hv_seen", "member")
	createTestMembership(t, db, seen.ID, nodeID, "member", "active")

	// A remote follower, so BroadcastToFollowers has an inbox to queue for.
	if _, err := db.Exec(
		`INSERT INTO ap_followers (id, local_actor_type, local_actor_id, remote_actor_id, remote_inbox, accepted)
		 VALUES (?, 'node', ?, 'https://remote.example.com/ap/users/remote1', 'https://remote.example.com/inbox', 1)`,
		auth.NewUUIDv7(), nodeID,
	); err != nil {
		t.Fatalf("insert ap_follower: %v", err)
	}

	proposalID := auth.NewUUIDv7()
	votingEnds := time.Now().Add(48 * time.Hour).Format("2006-01-02T15:04:05.000Z")
	if _, err := db.Exec(
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, proposal_type, duration_hours, voting_ends_at, ap_id)
		 VALUES (?, ?, ?, 'Hidden vote test', 'Body.', 'open', 'voting', 'action', 48, ?, ?)`,
		proposalID, nodeID, admin.ID, votingEnds,
		"https://hidden.test.example.com/ap/proposals/"+proposalID,
	); err != nil {
		t.Fatalf("insert proposal: %v", err)
	}

	castVote := func(token string) {
		t.Helper()
		r := authedRequest("POST", "/api/v1/proposals/"+proposalID+"/vote", map[string]string{"value": "approve"}, token)
		w := serveMux(t, db, "POST", "/api/v1/proposals/{id}/vote", handler.VoteOnProposal(db), r)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 for vote, got %d: %s", w.Code, w.Body.String())
		}
	}

	// The hidden member's ballot counts and is announced to nobody. The
	// broadcast is synchronous, so an empty queue here means withheld and
	// never "hasn't run yet".
	castVote(hiddenToken)

	var queued int
	if err := db.QueryRow("SELECT COUNT(*) FROM ap_outbox_queue").Scan(&queued); err != nil {
		t.Fatalf("query outbox queue: %v", err)
	}
	if queued != 0 {
		var activityJSON string
		db.QueryRow("SELECT activity_json FROM ap_outbox_queue LIMIT 1").Scan(&activityJSON)
		t.Fatalf("hidden member's vote federated (%d queued): %s", queued, activityJSON)
	}

	var votes int
	db.QueryRow("SELECT COUNT(*) FROM votes WHERE proposal_id = ? AND user_id = ?", proposalID, hidden.ID).Scan(&votes)
	if votes != 1 {
		t.Fatalf("the ballot itself should still be recorded, got %d rows", votes)
	}

	// Same request shape from a visible member: this one does go out, which is
	// what tells the assertion above from a broadcast that is simply broken.
	castVote(seenToken)

	var activityJSON string
	if err := db.QueryRow("SELECT activity_json FROM ap_outbox_queue LIMIT 1").Scan(&activityJSON); err != nil {
		t.Fatalf("visible member's vote did not federate: %v", err)
	}
	if !strings.Contains(activityJSON, `"type":"gv:Vote"`) {
		t.Errorf("expected a gv:Vote activity, got: %s", activityJSON)
	}
	if !strings.Contains(activityJSON, "/ap/users/"+seen.ID) {
		t.Errorf("expected the visible voter's actor, got: %s", activityJSON)
	}
	if strings.Contains(activityJSON, "/ap/users/"+hidden.ID) {
		t.Errorf("hidden voter's actor appeared on the wire: %s", activityJSON)
	}
}

// TestCreateProposal_HiddenAuthorIsNotAttributed: the same rule for the object
// rather than the act. The proposal is the patch's own text and still
// federates; the author is not named, because writing one takes a membership.
func TestCreateProposal_HiddenAuthorIsNotAttributed(t *testing.T) {
	db := setupTestDB(t)

	ap.SetDomain("hiddenauthor.test.example.com")
	t.Cleanup(func() { ap.SetDomain("") })

	admin, adminToken := createTestUser(t, db, "ha_admin", "member")
	nodeID := createTestNode(t, db, admin.ID, "Hidden Author Node", "hidden-author-node", "open")
	// A patch only federates its deliberation where it publishes it
	// (docs/adr/2026-09-18-the-default-should-match-the-assumption.md).
	// Opened here so the assertion below is about attribution, which is
	// this test's subject — on a closed patch nothing is broadcast at all
	// and it would pass without testing anything.
	openGovernanceRecord(t, db, nodeID)
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	if _, err := db.Exec("UPDATE memberships SET visible = 0 WHERE user_id = ? AND node_id = ?", admin.ID, nodeID); err != nil {
		t.Fatalf("hide membership: %v", err)
	}

	if _, err := db.Exec(
		`INSERT INTO ap_followers (id, local_actor_type, local_actor_id, remote_actor_id, remote_inbox, accepted)
		 VALUES (?, 'node', ?, 'https://remote.example.com/ap/users/remote1', 'https://remote.example.com/inbox', 1)`,
		auth.NewUUIDv7(), nodeID,
	); err != nil {
		t.Fatalf("insert ap_follower: %v", err)
	}

	body := map[string]interface{}{
		"title":          "Hidden Author Proposal",
		"body":           "This proposal should federate without naming its author.",
		"proposal_type":  "action",
		"duration_hours": 48,
	}
	r := authedRequest("POST", "/api/v1/nodes/hidden-author-node/proposals", body, adminToken)
	w := serveMux(t, db, "POST", "/api/v1/nodes/{slug}/proposals", handler.CreateProposal(db), r)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var activityJSON string
	if err := db.QueryRow("SELECT activity_json FROM ap_outbox_queue LIMIT 1").Scan(&activityJSON); err != nil {
		t.Fatalf("proposal did not federate: %v", err)
	}
	if !strings.Contains(activityJSON, "Hidden Author Proposal") {
		t.Errorf("expected the proposal itself to federate, got: %s", activityJSON)
	}
	if strings.Contains(activityJSON, "attributedTo") {
		t.Errorf("hidden author attributed on the wire: %s", activityJSON)
	}
	if strings.Contains(activityJSON, "/ap/users/"+admin.ID) {
		t.Errorf("hidden author's actor appeared on the wire: %s", activityJSON)
	}
}
