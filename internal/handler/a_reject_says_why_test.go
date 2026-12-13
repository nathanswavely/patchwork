package handler_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// A reject on a proposal judged by consensus says why. One reject defeats
// such a proposal however many approve, so the person who blocks it owes the
// discussion a reason, posted as an ordinary comment and linked to the ballot.
// The requirement is frozen into the proposal's terms when it is created
// (docs/adr/047) and is computed, never a patch setting.

var rejectProposalSeq int

// rejectProposal creates an action proposal as the given token's holder.
func rejectProposal(t *testing.T, rig adminDecidesRig, token string) string {
	t.Helper()
	rejectProposalSeq++
	code, p := createProposal(t, rig.db, rig.slug, token, map[string]interface{}{
		"title": fmt.Sprintf("Paint the door %d", rejectProposalSeq), "proposal_type": "action",
	})
	if code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, p)
	}
	return p["id"].(string)
}

func voteWithReason(t *testing.T, db *database.DB, id, token, value, reason string) (int, string) {
	t.Helper()
	body := map[string]string{"value": value}
	if reason != "" {
		body["reason"] = reason
	}
	r := authedRequest("POST", "/api/v1/proposals/"+id+"/vote", body, token)
	w := serveMux(t, db, "POST", "/api/v1/proposals/{id}/vote", handler.VoteOnProposal(db), r)
	return w.Code, w.Body.String()
}

func termsRequireReason(t *testing.T, db *database.DB, id string) bool {
	t.Helper()
	var terms string
	if err := db.QueryRow(`SELECT COALESCE(voting_terms,'') FROM proposals WHERE id = ?`, id).Scan(&terms); err != nil {
		t.Fatalf("read terms: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(terms), &m); err != nil {
		t.Fatalf("parse terms %q: %v", terms, err)
	}
	v, _ := m["reject_needs_reason"].(bool)
	return v
}

func discussionOf(t *testing.T, db *database.DB, id, token string) []map[string]any {
	t.Helper()
	r := authedRequest("GET", "/api/v1/proposals/"+id+"/comments", nil, token)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/proposals/{id}/comments", middleware.AuthOptional(db, handler.ListComments(db)))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("list comments: %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("parse comments: %v", err)
	}
	return out.Items
}

func commentByID(items []map[string]any, id string) map[string]any {
	for _, c := range items {
		if c["id"] == id {
			return c
		}
	}
	return nil
}

func deleteCommentAs(t *testing.T, db *database.DB, commentID, token string) int {
	t.Helper()
	r := authedRequest("DELETE", "/api/v1/comments/"+commentID, nil, token)
	return serveMux(t, db, "DELETE", "/api/v1/comments/{id}", handler.DeleteComment(db), r).Code
}

func voteRow(t *testing.T, db *database.DB, proposalID, userID string) (value string, commentID *string, found bool) {
	t.Helper()
	err := db.QueryRow(`SELECT value, comment_id FROM votes WHERE proposal_id = ? AND user_id = ?`, proposalID, userID).Scan(&value, &commentID)
	return value, commentID, err == nil
}

func voterEntry(p map[string]any, userID string) map[string]any {
	vs, _ := p["voters"].([]any)
	for _, v := range vs {
		m, _ := v.(map[string]any)
		if m["user_id"] == userID {
			return m
		}
	}
	return nil
}

func TestRejectReason_StampAcrossTemplates(t *testing.T) {
	custom := `{"decision_method":"majority","quorum_percent":0,"default_vote_duration_hours":72,"amendment_threshold":"consensus","amendment_auto_apply":false,"min_voting_tenure_days":0,"leadership_model":"maintainer","max_admins":3}`
	cases := []struct {
		name, template, rules string
		action, amendment     bool
	}{
		{"formal", "formal", "", true, true},
		{"collaborative", "collaborative", "", false, false},
		{"casual", "casual", "", false, false},
		{"minimal", "minimal", "", false, false},
		{"majority with a consensus amendment threshold", "casual", custom, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rig := newTemplateRig(t, tc.template, "rs-"+strings.ReplaceAll(tc.name, " ", "-"))
			if tc.rules != "" {
				setNodeRules(t, rig.db, rig.nodeID, tc.rules)
			}
			action := rejectProposal(t, rig, rig.memberTok)
			if got := termsRequireReason(t, rig.db, action); got != tc.action {
				t.Errorf("action proposal: reject_needs_reason = %v, want %v", got, tc.action)
			}
			code, p := createProposal(t, rig.db, rig.slug, rig.memberTok, map[string]interface{}{
				"title": "Amend the standards", "proposal_type": "amendment",
				"target_doc": "community-standards.md", "proposed_body": "# Standards\n\nNew words.",
			})
			if code != http.StatusCreated {
				t.Fatalf("amendment: %d %v", code, p)
			}
			if got := termsRequireReason(t, rig.db, p["id"].(string)); got != tc.amendment {
				t.Errorf("amendment: reject_needs_reason = %v, want %v", got, tc.amendment)
			}
		})
	}
}

func TestRejectReason_AStampInThePatchesConfigIsNotTrusted(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rs-injected")
	setNodeRules(t, rig.db, rig.nodeID,
		`{"decision_method":"majority","quorum_percent":0,"default_vote_duration_hours":72,"amendment_threshold":"majority","min_voting_tenure_days":0,"reject_needs_reason":true}`)
	id := rejectProposal(t, rig, rig.memberTok)
	if termsRequireReason(t, rig.db, id) {
		t.Error("a key sitting in the patch's config became a proposal's requirement")
	}
	if code, body := voteWithReason(t, rig.db, id, rig.member2Tok, "reject", ""); code != http.StatusOK {
		t.Errorf("a bare reject was refused on a majority patch: %d %s", code, body)
	}
}

func TestRejectReason_ARulesAmendmentCannotMakeItAPatchRule(t *testing.T) {
	rig := newTemplateRig(t, "minimal", "rs-rules")
	r := authedRequest("GET", "/api/v1/nodes/"+rig.slug+"/governance/rules", nil, rig.adminTok)
	before := serveMux(t, rig.db, "GET", "/api/v1/nodes/{slug}/governance/rules", handler.GetGovernanceRules(rig.db), r)
	if before.Code != http.StatusOK {
		t.Fatalf("rules: %d %s", before.Code, before.Body.String())
	}

	// Admin-decides, so the admin's rules change applies directly.
	code, p := createProposal(t, rig.db, rig.slug, rig.adminTok, map[string]interface{}{
		"title": "Majority rules", "proposal_type": "amendment", "target_doc": "governance-rules.json",
		"proposed_body": `{"decision_method":"majority","quorum_percent":0,"amendment_threshold":"majority","amendment_auto_apply":true,"min_voting_tenure_days":0,"reject_needs_reason":true}`,
	})
	if code != http.StatusCreated {
		t.Fatalf("rules change: %d %v", code, p)
	}
	if cfg := nodeGovernanceConfigMap(t, rig.db, rig.nodeID); cfg["decision_method"] != "majority" {
		t.Fatalf("fixture: the rules change did not apply: %v", cfg)
	}
	if cfg := nodeGovernanceConfigMap(t, rig.db, rig.nodeID); cfg["reject_needs_reason"] != nil {
		t.Errorf("the key became a patch rule: %v", cfg)
	}
	r = authedRequest("GET", "/api/v1/nodes/"+rig.slug+"/governance/rules", nil, rig.adminTok)
	after := serveMux(t, rig.db, "GET", "/api/v1/nodes/{slug}/governance/rules", handler.GetGovernanceRules(rig.db), r)
	if strings.Contains(after.Body.String(), "reject_needs_reason") {
		t.Errorf("the rules endpoint emits the key: %s", after.Body.String())
	}
	// And a proposal raised afterwards, on a majority patch, owes no reason.
	id := rejectProposal(t, rig, rig.memberTok)
	if termsRequireReason(t, rig.db, id) {
		t.Error("a proposal on a majority patch carried the stamp")
	}
}

func TestRejectReason_NeverOnAnElection(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "rs-elec", "member")
	nodeID := electedNode(t, db, admin.ID, "Rs Elec", "rs-elec", 0, 12)
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	mustExec(t, db, `UPDATE nodes SET governance_config = ? WHERE id = ?`,
		`{"decision_method":"consensus","quorum_percent":0,"default_vote_duration_hours":72,"amendment_threshold":"consensus","leadership_model":"elected","leadership_venue":"patchwork","nomination_days":14,"admin_term_months":12,"min_voting_tenure_days":0,"reject_needs_reason":true}`, nodeID)
	id := openElection(t, db, nodeID)
	standFor(t, db, id, adminToken, "")
	closeNominations(t, db, id)
	if !handler.OpenElectionVoting(db, id) {
		t.Fatal("fixture: voting did not open")
	}
	if termsRequireReason(t, db, id) {
		t.Error("an election's terms carry a reject requirement")
	}
}

func TestRejectReason_AdvisoryVoteNeedsNone(t *testing.T) {
	rig := newTemplateRig(t, "minimal", "rs-advisory")
	id := rejectProposal(t, rig, rig.memberTok)
	if termsRequireReason(t, rig.db, id) {
		t.Fatal("an admin-decides patch stamped the requirement")
	}
	if code, body := openVoteOn(t, rig.db, id, rig.adminTok, 24); code != http.StatusOK {
		t.Fatalf("open vote: %d %s", code, body)
	}
	if code, body := voteWithReason(t, rig.db, id, rig.member2Tok, "reject", ""); code != http.StatusOK {
		t.Errorf("a bare reject on an advisory vote: %d %s", code, body)
	}
	got := getProposal(t, rig.db, id, rig.adminTok)
	if got["reject_needs_reason"] != false {
		t.Errorf("reject_needs_reason = %v on an advisory vote", got["reject_needs_reason"])
	}
}

// A reject on a removal is somebody defending a person, and must not need a
// named public statement, even where the patch decides by consensus.
func TestRejectReason_RemovalIsExemptEvenUnderConsensus(t *testing.T) {
	rig := newTemplateRig(t, "formal", "rs-removal")
	code, id := proposeRemoval(t, rig, rig.memberTok, rig.member2ID, nil)
	if code != http.StatusCreated {
		t.Fatalf("removal: %d %s", code, id)
	}
	var terms string
	if err := rig.db.QueryRow(`SELECT voting_terms FROM proposals WHERE id = ?`, id).Scan(&terms); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(terms, `"subject_recusal":true`) || strings.Contains(terms, "reject_needs_reason") {
		t.Errorf("a removal's terms should recuse its subject and carry no stamp: %s", terms)
	}
	if code, body := voteWithReason(t, rig.db, id, rig.adminTok, "reject", ""); code != http.StatusOK {
		t.Fatalf("a bare reject on a removal: %d %s", code, body)
	}
	got := getProposal(t, rig.db, id, rig.adminTok)
	if got["reject_count"] != float64(1) || got["reject_needs_reason"] != false {
		t.Errorf("the reject should count and ask for nothing: count=%v needs=%v", got["reject_count"], got["reject_needs_reason"])
	}
}

func TestRejectReason_StampOnANominationAndARulesAmendment(t *testing.T) {
	rig := newTemplateRig(t, "casual", "rs-kinds")
	setNodeRules(t, rig.db, rig.nodeID,
		`{"decision_method":"consensus","quorum_percent":0,"default_vote_duration_hours":72,"amendment_threshold":"consensus","min_voting_tenure_days":0,"leadership_model":"meritocratic","max_admins":5}`)

	code, p := createProposal(t, rig.db, rig.slug, rig.adminTok, map[string]interface{}{
		"title": "Nominate them", "proposal_type": "membership", "target_user_id": rig.memberID,
	})
	if code != http.StatusCreated {
		t.Fatalf("nomination: %d %v", code, p)
	}
	if !termsRequireReason(t, rig.db, p["id"].(string)) {
		t.Error("a nomination under consensus should require a reason on reject")
	}

	code, p = createProposal(t, rig.db, rig.slug, rig.memberTok, map[string]interface{}{
		"title": "Change the rules", "proposal_type": "amendment", "target_doc": "governance-rules.json",
		"proposed_body": templateRules["formal"],
	})
	if code != http.StatusCreated {
		t.Fatalf("rules amendment: %d %v", code, p)
	}
	if !termsRequireReason(t, rig.db, p["id"].(string)) {
		t.Error("a rules amendment under consensus should require a reason on reject")
	}
}

func TestRejectReason_AProposalOpenBeforeThisChangeTakesABareReject(t *testing.T) {
	rig := newTemplateRig(t, "formal", "rs-stale")
	id := seedStaleProposal(t, rig.db, rig.nodeID, rig.memberID, "open", "voting", nil)
	if _, err := rig.db.Exec(
		`UPDATE proposals SET voting_terms = ?, voting_ends_at = '2099-01-01T00:00:00.000Z' WHERE id = ?`,
		templateRules["formal"], id); err != nil {
		t.Fatal(err)
	}
	if code, body := voteWithReason(t, rig.db, id, rig.member2Tok, "reject", ""); code != http.StatusOK {
		t.Errorf("a bare reject on a proposal that predates the rule: %d %s", code, body)
	}
	got := getProposal(t, rig.db, id, rig.adminTok)
	if got["reject_needs_reason"] != false {
		t.Errorf("reject_needs_reason = %v on a proposal with no stamp", got["reject_needs_reason"])
	}
}

func TestRejectReason_RefusedWithoutOneAndWritesNothing(t *testing.T) {
	rig := newTemplateRig(t, "formal", "rs-refuse")
	id := rejectProposal(t, rig, rig.memberTok)
	for name, reason := range map[string]string{
		"none":       "",
		"whitespace": "   \n\t ",
		"too long":   strings.Repeat("x", 2001),
	} {
		want := "a reject on this proposal needs a reason"
		if name == "too long" {
			want = "a reason is at most 2000 characters"
		}
		code, body := voteWithReason(t, rig.db, id, rig.member2Tok, "reject", reason)
		if code != http.StatusBadRequest || !strings.Contains(body, want) {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if _, _, found := voteRow(t, rig.db, id, rig.member2ID); found {
		t.Error("a refused reject wrote a vote")
	}
	if n := countRows(rig.db, `SELECT COUNT(*) FROM proposal_comments WHERE proposal_id = ?`, id); n != 0 {
		t.Errorf("a refused reject wrote %d comments", n)
	}
	// The longest reason allowed goes through.
	if code, body := voteWithReason(t, rig.db, id, rig.member2Tok, "reject", strings.Repeat("x", 2000)); code != http.StatusOK {
		t.Errorf("2000 characters: %d %s", code, body)
	}
}

func TestRejectReason_PostsACommentLinkedToTheBallot(t *testing.T) {
	rig := newTemplateRig(t, "formal", "rs-post")
	handler.SetNotifier(notifications.NewNotifier(rig.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	id := rejectProposal(t, rig, rig.adminTok)

	const why = "  The door is listed; paint would change its character.  "
	if code, body := voteWithReason(t, rig.db, id, rig.member2Tok, "reject", why); code != http.StatusOK {
		t.Fatalf("reject: %d %s", code, body)
	}
	value, link, found := voteRow(t, rig.db, id, rig.member2ID)
	if !found || value != "reject" || link == nil {
		t.Fatalf("vote row: %q link=%v found=%v", value, link, found)
	}
	var author, body string
	var parent *string
	if err := rig.db.QueryRow(`SELECT author_id, body, parent_id FROM proposal_comments WHERE id = ?`, *link).Scan(&author, &body, &parent); err != nil {
		t.Fatalf("the linked comment is missing: %v", err)
	}
	if author != rig.member2ID || body != strings.TrimSpace(why) || parent != nil {
		t.Errorf("comment: author=%s body=%q parent=%v", author, body, parent)
	}
	if n := countNotifications(t, rig.db, rig.adminID, notifications.ProposalComment, 1); n != 1 {
		t.Errorf("the proposal's author should hear of the reason, got %d", n)
	}

	// Reading: voters, my_reason_comment_id, reject_needs_reason, vote_reason.
	mine := getProposal(t, rig.db, id, rig.member2Tok)
	if mine["reject_needs_reason"] != true {
		t.Errorf("reject_needs_reason = %v", mine["reject_needs_reason"])
	}
	if mine["my_reason_comment_id"] != *link {
		t.Errorf("my_reason_comment_id = %v, want %s", mine["my_reason_comment_id"], *link)
	}
	if v := voterEntry(mine, rig.member2ID); v == nil || v["reason_comment_id"] != *link {
		t.Errorf("voter entry = %v", v)
	}
	theirs := getProposal(t, rig.db, id, rig.adminTok)
	if theirs["my_reason_comment_id"] != nil {
		t.Errorf("another viewer's my_reason_comment_id = %v", theirs["my_reason_comment_id"])
	}
	c := commentByID(discussionOf(t, rig.db, id, rig.adminTok), *link)
	if c == nil || c["vote_reason"] != true {
		t.Errorf("the comment should read as a vote reason: %v", c)
	}

	// An approve carries no link, whatever its voter's reject did.
	if code, _ := voteWithReason(t, rig.db, id, rig.memberTok, "approve", ""); code != http.StatusOK {
		t.Fatal("approve")
	}
	if v := voterEntry(getProposal(t, rig.db, id, rig.adminTok), rig.memberID); v == nil || v["reason_comment_id"] != nil {
		t.Errorf("an approve shows a reason: %v", v)
	}
}

func TestRejectReason_ReCastingNeedsNoSecondReason(t *testing.T) {
	rig := newTemplateRig(t, "formal", "rs-recast")
	id := rejectProposal(t, rig, rig.memberTok)
	if code, body := voteWithReason(t, rig.db, id, rig.member2Tok, "reject", "Too soon."); code != http.StatusOK {
		t.Fatalf("reject: %d %s", code, body)
	}
	_, first, _ := voteRow(t, rig.db, id, rig.member2ID)
	if code, body := voteWithReason(t, rig.db, id, rig.member2Tok, "reject", ""); code != http.StatusOK {
		t.Errorf("re-cast: %d %s", code, body)
	}
	_, again, _ := voteRow(t, rig.db, id, rig.member2ID)
	if first == nil || again == nil || *first != *again {
		t.Errorf("the link moved on a re-cast: %v -> %v", first, again)
	}
	if n := countRows(rig.db, `SELECT COUNT(*) FROM proposal_comments WHERE proposal_id = ?`, id); n != 1 {
		t.Errorf("comments = %d, want 1", n)
	}
}

func TestRejectReason_ChangingYourMindUnlinksAndComingBackAsksAgain(t *testing.T) {
	rig := newTemplateRig(t, "formal", "rs-mind")
	id := rejectProposal(t, rig, rig.memberTok)
	if code, body := voteWithReason(t, rig.db, id, rig.member2Tok, "reject", "First thought."); code != http.StatusOK {
		t.Fatalf("reject: %d %s", code, body)
	}
	_, first, _ := voteRow(t, rig.db, id, rig.member2ID)

	// A reason sent with an approve is ignored, and the link is cleared.
	if code, body := voteWithReason(t, rig.db, id, rig.member2Tok, "approve", "ignored words"); code != http.StatusOK {
		t.Fatalf("approve: %d %s", code, body)
	}
	if v, link, _ := voteRow(t, rig.db, id, rig.member2ID); v != "approve" || link != nil {
		t.Errorf("after approve: %s link=%v", v, link)
	}
	if n := countRows(rig.db, `SELECT COUNT(*) FROM proposal_comments WHERE proposal_id = ?`, id); n != 1 {
		t.Errorf("an approve's reason became a comment: %d comments", n)
	}
	items := discussionOf(t, rig.db, id, rig.adminTok)
	if c := commentByID(items, *first); c == nil || c["vote_reason"] != false {
		t.Errorf("the old comment should stay as an ordinary comment: %v", c)
	}
	if v := voterEntry(getProposal(t, rig.db, id, rig.adminTok), rig.member2ID); v == nil || v["reason_comment_id"] != nil {
		t.Errorf("voter entry after approve = %v", v)
	}
	if mine := getProposal(t, rig.db, id, rig.member2Tok); mine["my_reason_comment_id"] != nil {
		t.Errorf("my_reason_comment_id after approve = %v", mine["my_reason_comment_id"])
	}

	// Abstain ignores a reason too.
	if code, _ := voteWithReason(t, rig.db, id, rig.member2Tok, "abstain", "ignored too"); code != http.StatusOK {
		t.Fatal("abstain")
	}
	if n := countRows(rig.db, `SELECT COUNT(*) FROM proposal_comments WHERE proposal_id = ?`, id); n != 1 {
		t.Errorf("an abstain's reason became a comment: %d comments", n)
	}

	// Back to reject: the old comment does not count, a new reason is owed.
	if code, _ := voteWithReason(t, rig.db, id, rig.member2Tok, "reject", ""); code != http.StatusBadRequest {
		t.Errorf("a bare reject after changing back: %d", code)
	}
	if code, body := voteWithReason(t, rig.db, id, rig.member2Tok, "reject", "Second thought."); code != http.StatusOK {
		t.Fatalf("reject again: %d %s", code, body)
	}
	_, second, _ := voteRow(t, rig.db, id, rig.member2ID)
	if second == nil || *second == *first {
		t.Errorf("a second reason should be a second comment: %v vs %v", first, second)
	}
	if n := countRows(rig.db, `SELECT COUNT(*) FROM proposal_comments WHERE proposal_id = ?`, id); n != 2 {
		t.Errorf("comments = %d, want 2", n)
	}
}

// Deleting the reason never undoes the vote: if it did, whoever may delete
// comments (every patch admin) could cancel a block.
func TestRejectReason_DeletingTheCommentLeavesTheRejectCounted(t *testing.T) {
	for _, who := range []string{"author", "admin"} {
		t.Run(who, func(t *testing.T) {
			rig := newTemplateRig(t, "formal", "rs-del-"+who)
			id := rejectProposal(t, rig, rig.memberTok)
			if code, body := voteWithReason(t, rig.db, id, rig.member2Tok, "reject", "This cannot stand."); code != http.StatusOK {
				t.Fatalf("reject: %d %s", code, body)
			}
			_, link, _ := voteRow(t, rig.db, id, rig.member2ID)
			if link == nil {
				t.Fatal("fixture: no link")
			}
			tok := rig.member2Tok
			if who == "admin" {
				tok = rig.adminTok
			}
			if code := deleteCommentAs(t, rig.db, *link, tok); code != http.StatusOK && code != http.StatusNoContent {
				t.Fatalf("delete comment: %d", code)
			}
			v, after, found := voteRow(t, rig.db, id, rig.member2ID)
			if !found || v != "reject" || after != nil {
				t.Errorf("after the delete: found=%v value=%q link=%v", found, v, after)
			}
			// Everyone else approves, quorum is met, and the one reject still blocks.
			if code, _ := voteWithReason(t, rig.db, id, rig.memberTok, "approve", ""); code != http.StatusOK {
				t.Fatal("approve")
			}
			if code, _ := voteWithReason(t, rig.db, id, rig.adminTok, "approve", ""); code != http.StatusOK {
				t.Fatal("approve")
			}
			closeWindow(t, rig.db, id)
			if got := getProposal(t, rig.db, id, rig.adminTok); got["status"] != "rejected" {
				t.Errorf("status = %v, want rejected: the reject must still count", got["status"])
			}
			if v := voterEntry(getProposal(t, rig.db, id, rig.adminTok), rig.member2ID); v == nil || v["reason_comment_id"] != nil || v["value"] != "reject" {
				t.Errorf("voter entry = %v", v)
			}
			// Without its comment a reject is not "already explained".
			if mine := getProposal(t, rig.db, id, rig.member2Tok); mine["my_reason_comment_id"] != nil {
				t.Errorf("my_reason_comment_id = %v after the comment went", mine["my_reason_comment_id"])
			}
		})
	}
}

func TestRejectReason_TermsAreFrozenWhenTheRulesMove(t *testing.T) {
	rig := newTemplateRig(t, "formal", "rs-frozen")
	open := rejectProposal(t, rig, rig.memberTok)
	setNodeRules(t, rig.db, rig.nodeID, templateRules["casual"])

	if code, _ := voteWithReason(t, rig.db, open, rig.member2Tok, "reject", ""); code != http.StatusBadRequest {
		t.Errorf("the open proposal should still ask for a reason: %d", code)
	}
	if got := getProposal(t, rig.db, open, rig.adminTok); got["reject_needs_reason"] != true {
		t.Errorf("reject_needs_reason = %v on the frozen proposal", got["reject_needs_reason"])
	}
	fresh := rejectProposal(t, rig, rig.memberTok)
	if code, body := voteWithReason(t, rig.db, fresh, rig.member2Tok, "reject", ""); code != http.StatusOK {
		t.Errorf("a proposal raised under majority takes a bare reject: %d %s", code, body)
	}
}

// The ballot and its reason are one act. A trigger stands in for any failure
// of the comment insert.
func TestRejectReason_IfTheCommentFailsTheVoteIsNotWritten(t *testing.T) {
	rig := newTemplateRig(t, "formal", "rs-atomic")
	id := rejectProposal(t, rig, rig.memberTok)
	if _, err := rig.db.Exec(`CREATE TRIGGER refuse_comments BEFORE INSERT ON proposal_comments
		BEGIN SELECT RAISE(ABORT, 'no comments today'); END`); err != nil {
		t.Fatal(err)
	}
	if code, _ := voteWithReason(t, rig.db, id, rig.member2Tok, "reject", "A fine reason."); code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", code)
	}
	if _, _, found := voteRow(t, rig.db, id, rig.member2ID); found {
		t.Error("the vote was written though its comment was not")
	}

	// And for a changed vote: the earlier ballot stays as it was.
	if code, _ := voteWithReason(t, rig.db, id, rig.member2Tok, "approve", ""); code != http.StatusOK {
		t.Fatal("approve")
	}
	if code, _ := voteWithReason(t, rig.db, id, rig.member2Tok, "reject", "Another reason."); code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", code)
	}
	if v, _, _ := voteRow(t, rig.db, id, rig.member2ID); v != "approve" {
		t.Errorf("a failed change moved the vote to %q", v)
	}
}

// A voter who keeps their membership hidden is not named by the reason link.
func TestRejectReason_AHiddenVoterIsNotNamedByTheirReason(t *testing.T) {
	rig := newTemplateRig(t, "formal", "rs-hidden")
	id := rejectProposal(t, rig, rig.memberTok)
	if code, body := voteWithReason(t, rig.db, id, rig.member2Tok, "reject", "Not for me."); code != http.StatusOK {
		t.Fatalf("reject: %d %s", code, body)
	}
	if _, err := rig.db.Exec(`UPDATE memberships SET visible = 0 WHERE user_id = ? AND node_id = ?`, rig.member2ID, rig.nodeID); err != nil {
		t.Fatal(err)
	}
	outsider, outsiderTok := createTestUser(t, rig.db, "rs_hidden_outsider", "member")
	createTestMembership(t, rig.db, outsider.ID, rig.nodeID, "follower", "active")
	openGovernanceRecord(t, rig.db, rig.nodeID)

	got := getProposal(t, rig.db, id, outsiderTok)
	vs, _ := got["voters"].([]any)
	if len(vs) != 1 {
		t.Fatalf("voters = %v", vs)
	}
	v, _ := vs[0].(map[string]any)
	if v["reason_comment_id"] != nil || v["user_id"] != "" {
		t.Errorf("a hidden voter was identified to an outsider: %v", v)
	}
	// The room still sees the whole of it.
	room := getProposal(t, rig.db, id, rig.adminTok)
	v2 := voterEntry(room, rig.member2ID)
	if v2 == nil || v2["reason_comment_id"] == nil {
		t.Errorf("the room should see the reason link: %v", v2)
	}

	// The discussion says the same: the comment is there, the tag is not,
	// for anyone outside the room.
	link, _ := v2["reason_comment_id"].(string)
	if c := commentByID(discussionOf(t, rig.db, id, outsiderTok), link); c == nil || c["vote_reason"] != false {
		t.Errorf("an outsider's discussion should not tag a hidden voter's reason: %v", c)
	}
	if c := commentByID(discussionOf(t, rig.db, id, rig.memberTok), link); c == nil || c["vote_reason"] != true {
		t.Errorf("a room member's discussion should tag the reason: %v", c)
	}
}

// Taking the reason down through the patch's report queue leaves the reject
// counted, like any other delete.
func TestRejectReason_RemovingItThroughTheReportQueueLeavesTheRejectCounted(t *testing.T) {
	rig := newTemplateRig(t, "formal", "rs-queue")
	id := rejectProposal(t, rig, rig.memberTok)
	if code, body := voteWithReason(t, rig.db, id, rig.member2Tok, "reject", "Not this."); code != http.StatusOK {
		t.Fatalf("reject: %d %s", code, body)
	}
	_, link, _ := voteRow(t, rig.db, id, rig.member2ID)
	if link == nil {
		t.Fatal("fixture: no link")
	}

	r := authedRequest("POST", "/api/v1/reports",
		map[string]interface{}{"entity_type": "comment", "entity_id": *link, "reason": "harassment"}, rig.memberTok)
	w := serveMux(t, rig.db, "POST", "/api/v1/reports", handler.CreateReport(rig.db), r)
	if w.Code != http.StatusCreated {
		t.Fatalf("report: %d %s", w.Code, w.Body.String())
	}
	reportID, _ := decodeJSON(t, w)["id"].(string)

	r = authedRequest("PATCH", "/api/v1/nodes/"+rig.slug+"/reports/"+reportID, map[string]string{"action": "remove"}, rig.adminTok)
	mux := http.NewServeMux()
	mux.HandleFunc("PATCH /api/v1/nodes/{slug}/reports/{id}", middleware.AuthRequired(rig.db, middleware.RequireNodeRole(rig.db, "admin")(handler.UpdatePatchReport(rig.db))))
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", w.Code, w.Body.String())
	}
	if n := countRows(rig.db, `SELECT COUNT(*) FROM proposal_comments WHERE id = ?`, *link); n != 0 {
		t.Fatal("fixture: the comment is still there")
	}
	v, after, found := voteRow(t, rig.db, id, rig.member2ID)
	if !found || v != "reject" || after != nil {
		t.Errorf("after the removal: found=%v value=%q link=%v", found, v, after)
	}
	if got := getProposal(t, rig.db, id, rig.adminTok); got["reject_count"] != float64(1) {
		t.Errorf("reject_count = %v, want 1", got["reject_count"])
	}
}

// Deleting the account keeps the acts: the vote, its comment and the link.
func TestRejectReason_AccountDeletionKeepsTheVoteTheCommentAndTheLink(t *testing.T) {
	rig := newTemplateRig(t, "formal", "rs-gone")
	id := rejectProposal(t, rig, rig.memberTok)
	if code, body := voteWithReason(t, rig.db, id, rig.member2Tok, "reject", "On the record."); code != http.StatusOK {
		t.Fatalf("reject: %d %s", code, body)
	}
	_, before, _ := voteRow(t, rig.db, id, rig.member2ID)
	if w := deleteMe(t, rig.db, rig.member2Tok, "rs-gone_member2"); w.Code != http.StatusOK {
		t.Fatalf("delete account: %d %s", w.Code, w.Body.String())
	}
	v, after, found := voteRow(t, rig.db, id, rig.member2ID)
	if !found || v != "reject" || before == nil || after == nil || *before != *after {
		t.Errorf("vote after deletion: found=%v value=%q link=%v (was %v)", found, v, after, before)
	}
	if n := countRows(rig.db, `SELECT COUNT(*) FROM proposal_comments WHERE id = ? AND author_id = ?`, *before, rig.member2ID); n != 1 {
		t.Errorf("the comment should stay under the tombstone: %d", n)
	}
}
