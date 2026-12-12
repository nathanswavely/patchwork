package handler_test

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

func tempGovDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "patchwork-audit-gov-*")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	old := governance.GetDataDir()
	governance.SetDataDir(dir)
	t.Cleanup(func() {
		governance.SetDataDir(old)
		_ = os.RemoveAll(dir)
	})
	if err := governance.InitInstanceRepo(dir); err != nil {
		t.Fatalf("InitInstanceRepo: %v", err)
	}
	return dir
}

// Finding #1: apply accepts only what the electorate settled. A row whose
// status says approved while its state still says voting is what the legacy
// PATCH could write (that route is closed in its own change); apply must
// refuse it rather than treat the status alone as a carried vote. And
// ApplyProposal rejects elections unconditionally.
func TestAuditFinding1_ApplyNeedsASettledVoteAndNeverAnElection(t *testing.T) {
	db := setupTestDB(t)
	admin, adminTok := createTestUser(t, db, "f1_admin", "member")
	author, _ := createTestUser(t, db, "f1_author", "member")

	nodeID := createTestNode(t, db, admin.ID, "Finding 1 Patch", "f1-patch", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, author.ID, nodeID, "member", "active")

	proposalID := createTestProposal(t, db, nodeID, author.ID)
	if _, err := db.Exec("UPDATE proposals SET status = 'approved', state = 'voting' WHERE id = ?", proposalID); err != nil {
		t.Fatal(err)
	}
	r := authedRequest("POST", "/api/v1/proposals/"+proposalID+"/apply", nil, adminTok)
	w := serveMux(t, db, "POST", "/api/v1/proposals/{id}/apply", handler.ApplyProposal(db), r)
	if w.Code == http.StatusOK {
		t.Fatalf("apply of a proposal whose vote never settled: expected a refusal, got 200: %s", w.Body.String())
	}
	var state string
	if err := db.QueryRow("SELECT COALESCE(state,'') FROM proposals WHERE id = ?", proposalID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "voting" {
		t.Fatalf("refused apply moved state to %q", state)
	}

	// ApplyProposal rejects elections unconditionally, even if status='approved'.
	electionID := auth.NewUUIDv7()
	now := clock.Now()
	if _, err := db.Exec(
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, proposal_type, duration_hours, created_at, updated_at, seats_contested)
		 VALUES (?, ?, ?, 'Election', '', 'approved', 'approved', 'membership', 72, ?, ?, 2)`,
		electionID, nodeID, admin.ID, now, now,
	); err != nil {
		t.Fatalf("insert election: %v", err)
	}
	r = authedRequest("POST", "/api/v1/proposals/"+electionID+"/apply", nil, adminTok)
	w = serveMux(t, db, "POST", "/api/v1/proposals/{id}/apply", handler.ApplyProposal(db), r)
	if w.Code != http.StatusConflict {
		t.Fatalf("apply election with status=approved: expected 409, got %d: %s", w.Code, w.Body.String())
	}
}

// Finding #6: Re-applying an already in_effect amendment must be refused so it
// cannot overwrite newer charter amendments, and terminal transitions must be
// guarded atomically.
func TestAuditFinding6_NoReapplyInEffectAndAtomicGuards(t *testing.T) {
	db := setupTestDB(t)
	admin, adminTok := createTestUser(t, db, "f6_admin", "member")
	nodeID := createTestNode(t, db, admin.ID, "Finding 6 Patch", "f6-patch", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	dataDir := tempGovDir(t)
	if err := governance.ForkForNode(dataDir, nodeID, "formal"); err != nil {
		t.Fatalf("ForkForNode: %v", err)
	}

	now := clock.Now()
	oldID := auth.NewUUIDv7()
	oldBranch := "amendment-" + oldID[:8]
	oldBody := "# Community Standards\n\nVersion 1.\n"
	newerBody := "# Community Standards\n\nVersion 2 (newer).\n"

	// Put newer text on main, and insert old amendment already in_effect.
	if _, err := governance.DirectEdit(dataDir, nodeID, "community-standards.md", newerBody, "Admin", "admin@patchwork.local", "v2"); err != nil {
		t.Fatalf("DirectEdit v2: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, proposal_type, duration_hours,
		 created_at, updated_at, target_doc, proposed_branch, proposed_body)
		 VALUES (?, ?, ?, 'Old amendment', '', 'approved', 'in_effect', 'amendment', 72, ?, ?,
		 'community-standards.md', ?, ?)`,
		oldID, nodeID, admin.ID, now, now, oldBranch, oldBody,
	); err != nil {
		t.Fatalf("insert old proposal: %v", err)
	}

	// Re-applying old in_effect proposal must be refused (400) and leave v2 intact.
	r := authedRequest("POST", "/api/v1/proposals/"+oldID+"/apply", nil, adminTok)
	w := serveMux(t, db, "POST", "/api/v1/proposals/{id}/apply", handler.ApplyProposal(db), r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("re-apply in_effect proposal: expected 400, got %d: %s", w.Code, w.Body.String())
	}
	doc, err := governance.GetDocument(dataDir, nodeID, "community-standards.md")
	if err != nil {
		t.Fatalf("GetDocument: %v", err)
	}
	if doc != newerBody {
		t.Fatalf("re-apply clobbered newer charter: got %q, want %q", doc, newerBody)
	}

	// Atomic guard: WithdrawProposal refuses a proposal whose state is 'applying'.
	applyingID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, proposal_type, duration_hours, created_at, updated_at)
		 VALUES (?, ?, ?, 'In flight', '', 'open', 'applying', 'action', 72, ?, ?)`,
		applyingID, nodeID, admin.ID, now, now,
	); err != nil {
		t.Fatalf("insert applying proposal: %v", err)
	}
	r = authedRequest("DELETE", "/api/v1/proposals/"+applyingID, nil, adminTok)
	w = serveMux(t, db, "DELETE", "/api/v1/proposals/{id}", handler.WithdrawProposal(db), r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("withdraw while applying: expected 400, got %d: %s", w.Code, w.Body.String())
	}
	var state string
	if err := db.QueryRow("SELECT state FROM proposals WHERE id = ?", applyingID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "applying" {
		t.Fatalf("withdraw overwrote applying state to %q", state)
	}

	// Atomic guard: DecideProposal decline refuses a proposal already in 'applying'.
	mustExec(t, db, `UPDATE nodes SET governance_config = '{"decision_method":"admin"}' WHERE id = ?`, nodeID)
	r = authedRequest("POST", "/api/v1/proposals/"+applyingID+"/decide", map[string]string{"decision": "decline"}, adminTok)
	w = serveMux(t, db, "POST", "/api/v1/proposals/{id}/decide", handler.DecideProposal(db), r)
	if w.Code != http.StatusConflict {
		t.Fatalf("decline while applying: expected 409, got %d: %s", w.Code, w.Body.String())
	}
}

// Finding #8: ListRevisions enforces canReadGovernanceRecord, checks live node
// status, and handles DB scan errors properly.
func TestAuditFinding8_ListRevisionsReadGateAndLiveNode(t *testing.T) {
	db := setupTestDB(t)
	admin, adminTok := createTestUser(t, db, "f8_admin", "member")
	follower, followerTok := createTestUser(t, db, "f8_follower", "member")
	nodeID := createTestNode(t, db, admin.ID, "Closed Rev Patch", "f8-patch", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, follower.ID, nodeID, "follower", "active")

	proposalID := createTestProposal(t, db, nodeID, admin.ID)
	mustExec(t, db,
		`INSERT INTO proposal_revisions (id, proposal_id, title, body, proposed_body, revision_number, author_id, change_note)
		 VALUES (?, ?, 'Old title', 'Old body', '', 1, ?, 'note')`,
		auth.NewUUIDv7(), proposalID, admin.ID,
	)

	// Default closed record: anonymous and follower both get 404.
	h := middleware.AuthOptional(db, handler.ListRevisions(db))
	r := authedRequest("GET", "/api/v1/proposals/"+proposalID+"/revisions", nil, "")
	w := servePublicMux(t, "GET", "/api/v1/proposals/{id}/revisions", h, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("anonymous on closed record: expected 404, got %d", w.Code)
	}

	r = authedRequest("GET", "/api/v1/proposals/"+proposalID+"/revisions", nil, followerTok)
	w = servePublicMux(t, "GET", "/api/v1/proposals/{id}/revisions", h, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("follower on closed record: expected 404, got %d", w.Code)
	}

	// Admin on live closed record gets 200.
	r = authedRequest("GET", "/api/v1/proposals/"+proposalID+"/revisions", nil, adminTok)
	w = servePublicMux(t, "GET", "/api/v1/proposals/{id}/revisions", h, r)
	if w.Code != http.StatusOK {
		t.Fatalf("admin on closed record: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Archived patch: even admin gets 404.
	mustExec(t, db, "UPDATE nodes SET status = 'archived' WHERE id = ?", nodeID)
	r = authedRequest("GET", "/api/v1/proposals/"+proposalID+"/revisions", nil, adminTok)
	w = servePublicMux(t, "GET", "/api/v1/proposals/{id}/revisions", h, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("archived patch ListRevisions: expected 404, got %d", w.Code)
	}

	// DB query error must return 500 instead of silently failing open.
	mustExec(t, db, "DROP TABLE proposals")
	r = authedRequest("GET", "/api/v1/proposals/"+proposalID+"/revisions", nil, adminTok)
	w = servePublicMux(t, "GET", "/api/v1/proposals/{id}/revisions", h, r)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("DB error in ListRevisions: expected 500, got %d: %s", w.Code, w.Body.String())
	}
}

// Finding #11 (handler backfill): BackfillGovernanceConfig must skip a patch
// whose governance-rules.json is malformed and preserve its DB rules, rather
// than reset them to defaults or stop syncing every patch after it.
func TestAuditFinding11_BackfillDoesNotClobberOnCorruptRules(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "f11_owner", "member")
	dataDir := tempGovDir(t)

	nodeID := createTestNode(t, db, owner.ID, "Corrupt Backfill", "f11-corrupt", "invite_only")
	if err := governance.ForkForNode(dataDir, nodeID, "minimal"); err != nil {
		t.Fatalf("ForkForNode: %v", err)
	}
	if _, err := governance.DirectEdit(dataDir, nodeID, "governance-rules.json", "{corrupt", "Test", "test@patchwork.local", "corrupt"); err != nil {
		t.Fatalf("DirectEdit: %v", err)
	}
	mustExec(t, db, `UPDATE nodes SET governance_config = '{}' WHERE id = ?`, nodeID)

	if _, err := handler.BackfillGovernanceConfig(db); err != nil {
		t.Fatalf("BackfillGovernanceConfig: %v", err)
	}
	var policy string
	if err := db.QueryRow("SELECT membership_policy FROM nodes WHERE id = ?", nodeID).Scan(&policy); err != nil {
		t.Fatal(err)
	}
	if policy != "invite_only" {
		t.Errorf("membership_policy clobbered to %q, want invite_only", policy)
	}
}

// Finding #20: Followers cannot comment/react on closed governance records,
// and direct-ID routes reject archived/removed patches and removed events.
func TestAuditFinding20_ClosedRecordCommentsAndLiveNodeDirectIDRoutes(t *testing.T) {
	db := setupTestDB(t)
	admin, adminTok := createTestUser(t, db, "f20_admin", "member")
	follower, followerTok := createTestUser(t, db, "f20_follower", "member")
	nodeID := createTestNode(t, db, admin.ID, "Finding 20 Patch", "f20-patch", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, follower.ID, nodeID, "follower", "active")
	proposalID := createTestProposal(t, db, nodeID, admin.ID)

	// Admin posts a comment on the closed-record proposal.
	r := authedRequest("POST", "/api/v1/proposals/"+proposalID+"/comments", map[string]any{"body": "Private discussion"}, adminTok)
	w := serveMux(t, db, "POST", "/api/v1/proposals/{id}/comments", handler.CreateComment(db), r)
	if w.Code != http.StatusCreated {
		t.Fatalf("admin comment: expected 201, got %d: %s", w.Code, w.Body.String())
	}
	commentID := decodeJSON(t, w)["id"].(string)

	// Follower on closed-record patch must get 404 on CreateComment, AddReaction, RemoveReaction.
	r = authedRequest("POST", "/api/v1/proposals/"+proposalID+"/comments", map[string]any{"body": "Follower peek"}, followerTok)
	w = serveMux(t, db, "POST", "/api/v1/proposals/{id}/comments", handler.CreateComment(db), r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("follower comment on closed record: expected 404, got %d: %s", w.Code, w.Body.String())
	}

	r = authedRequest("POST", "/api/v1/comments/"+commentID+"/reactions", map[string]any{"emoji": "👍"}, followerTok)
	w = serveMux(t, db, "POST", "/api/v1/comments/{id}/reactions", handler.AddReaction(db), r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("follower add reaction on closed record: expected 404, got %d: %s", w.Code, w.Body.String())
	}

	r = authedRequest("DELETE", "/api/v1/comments/"+commentID+"/reactions/👍", nil, followerTok)
	w = serveMux(t, db, "DELETE", "/api/v1/comments/{id}/reactions/{emoji}", handler.RemoveReaction(db), r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("follower remove reaction on closed record: expected 404, got %d: %s", w.Code, w.Body.String())
	}

	// Seed a notice, governance doc, and event, then archive/remove the patch.
	noticeID := auth.NewUUIDv7()
	now := clock.Now()
	mustExec(t, db, `INSERT INTO notices (id, node_id, author_id, title, body, created_at, updated_at) VALUES (?, ?, ?, 'Notice', 'Body', ?, ?)`,
		noticeID, nodeID, admin.ID, now, now)
	docID := auth.NewUUIDv7()
	mustExec(t, db, `INSERT INTO governance_docs (id, node_id, title, body, kind, visibility, version, created_by, created_at, updated_at)
	         VALUES (?, ?, 'Bylaws', 'Text', 'charter', 'public', 1, ?, ?, ?)`,
		docID, nodeID, admin.ID, now, now)
	eventID := auth.NewUUIDv7()
	mustExec(t, db, `INSERT INTO events (id, node_id, created_by, title, starts_at, visibility, status, created_at, updated_at)
	         VALUES (?, ?, ?, 'Meetup', '2026-12-20T18:00:00Z', 'public', 'active', ?, ?)`,
		eventID, nodeID, admin.ID, now, now)

	// Mark patch as removed_at (moderator-removed) and verify direct-ID routes return 404.
	mustExec(t, db, `UPDATE nodes SET removed_at = ? WHERE id = ?`, now, nodeID)

	// GetUserProfile must omit memberships in moderator-removed patches.
	r = authedRequest("GET", "/api/v1/users/f20_admin", nil, "")
	w = servePublicMux(t, "GET", "/api/v1/users/{username}", handler.GetUserProfile(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("GetUserProfile: expected 200, got %d", w.Code)
	}
	if strings.Contains(w.Body.String(), nodeID) {
		t.Fatalf("GetUserProfile leaked removed patch %s: %s", nodeID, w.Body.String())
	}

	// Direct-ID checks on removed patch.
	checks := []struct {
		name    string
		method  string
		pattern string
		path    string
		body    any
		h       http.HandlerFunc
	}{
		{"GetNotice", "GET", "/api/v1/notices/{id}", "/api/v1/notices/" + noticeID, nil, handler.GetNotice(db)},
		{"GetProposal", "GET", "/api/v1/proposals/{id}", "/api/v1/proposals/" + proposalID, nil, handler.GetProposal(db)},
		{"VoteOnProposal", "POST", "/api/v1/proposals/{id}/vote", "/api/v1/proposals/" + proposalID + "/vote", map[string]string{"value": "approve"}, handler.VoteOnProposal(db)},
		{"WithdrawProposal", "DELETE", "/api/v1/proposals/{id}", "/api/v1/proposals/" + proposalID, nil, handler.WithdrawProposal(db)},
		{"UpdateProposal", "PATCH", "/api/v1/proposals/{id}", "/api/v1/proposals/" + proposalID, map[string]string{"title": "X"}, handler.UpdateProposal(db)},
		{"ApplyProposal", "POST", "/api/v1/proposals/{id}/apply", "/api/v1/proposals/" + proposalID + "/apply", nil, handler.ApplyProposal(db)},
		{"DecideProposal", "POST", "/api/v1/proposals/{id}/decide", "/api/v1/proposals/" + proposalID + "/decide", map[string]string{"decision": "decline"}, handler.DecideProposal(db)},
		{"ListComments", "GET", "/api/v1/proposals/{id}/comments", "/api/v1/proposals/" + proposalID + "/comments", nil, handler.ListComments(db)},
		{"CreateComment", "POST", "/api/v1/proposals/{id}/comments", "/api/v1/proposals/" + proposalID + "/comments", map[string]string{"body": "X"}, handler.CreateComment(db)},
		{"UpdateComment", "PATCH", "/api/v1/comments/{id}", "/api/v1/comments/" + commentID, map[string]string{"body": "X"}, handler.UpdateComment(db)},
		{"DeleteComment", "DELETE", "/api/v1/comments/{id}", "/api/v1/comments/" + commentID, nil, handler.DeleteComment(db)},
		{"AddReaction", "POST", "/api/v1/comments/{id}/reactions", "/api/v1/comments/" + commentID + "/reactions", map[string]string{"emoji": "👍"}, handler.AddReaction(db)},
		{"GetGovernanceDoc", "GET", "/api/v1/governance/{id}", "/api/v1/governance/" + docID, nil, handler.GetGovernanceDoc(db)},
		{"UpdateGovernanceDoc", "PUT", "/api/v1/governance/{id}", "/api/v1/governance/" + docID, map[string]string{"title": "New"}, handler.UpdateGovernanceDoc(db)},
		{"GetGovernanceVersions", "GET", "/api/v1/governance/{id}/versions", "/api/v1/governance/" + docID + "/versions", nil, handler.GetGovernanceVersions(db)},
		{"UpdateEvent", "PATCH", "/api/v1/events/{id}", "/api/v1/events/" + eventID, map[string]string{"title": "New"}, handler.UpdateEvent(db)},
		{"DeleteEvent", "DELETE", "/api/v1/events/{id}", "/api/v1/events/" + eventID, nil, handler.DeleteEvent(db)},
	}
	for _, tc := range checks {
		r := authedRequest(tc.method, tc.path, tc.body, adminTok)
		w := serveMux(t, db, tc.method, tc.pattern, tc.h, r)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s on removed patch: expected 404, got %d: %s", tc.name, w.Code, w.Body.String())
		}
	}

	// Restore patch, mark event as removed_at, verify UpdateEvent and DeleteEvent return 404.
	mustExec(t, db, `UPDATE nodes SET removed_at = NULL WHERE id = ?`, nodeID)
	mustExec(t, db, `UPDATE events SET removed_at = ? WHERE id = ?`, now, eventID)
	r = authedRequest("PATCH", "/api/v1/events/"+eventID, map[string]string{"title": "New"}, adminTok)
	w = serveMux(t, db, "PATCH", "/api/v1/events/{id}", handler.UpdateEvent(db), r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("UpdateEvent on removed event: expected 404, got %d", w.Code)
	}
	r = authedRequest("DELETE", "/api/v1/events/"+eventID, nil, adminTok)
	w = serveMux(t, db, "DELETE", "/api/v1/events/{id}", handler.DeleteEvent(db), r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("DeleteEvent on removed event: expected 404, got %d", w.Code)
	}
}

// Finding #23: Post-deadline election ballots rejected, ballot replacement is
// atomic, moderation write errors return 500 without false audit logs, and
// trust-request decisions are atomic.
func TestAuditFinding23_ElectionDeadlineAndAtomicWrites(t *testing.T) {
	t.Run("CastElectionBallot rejects expired voting_ends_at and rolls back failed writes", func(t *testing.T) {
		db := setupTestDB(t)
		admin, adminTok := createTestUser(t, db, "f23_admin", "member")
		nodeID := createTestNode(t, db, admin.ID, "Election Patch", "f23-election", "open")
		createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

		past := clock.Format(time.Now().UTC().Add(-1 * time.Hour))
		future := clock.Format(time.Now().UTC().Add(24 * time.Hour))
		electionID := auth.NewUUIDv7()
		candID := auth.NewUUIDv7()
		now := clock.Now()
		mustExec(t, db,
			`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, proposal_type, duration_hours,
			 created_at, updated_at, seats_contested, nominations_close_at, voting_ends_at)
			 VALUES (?, ?, ?, 'Election', '', 'open', 'voting', 'membership', 72, ?, ?, 1, ?, ?)`,
			electionID, nodeID, admin.ID, now, now, past, past,
		)
		mustExec(t, db, `INSERT INTO election_candidates (id, proposal_id, user_id) VALUES (?, ?, ?)`, candID, electionID, admin.ID)

		// Post-deadline ballot must be rejected (409).
		r := authedRequest("PUT", "/api/v1/proposals/"+electionID+"/ballot", map[string]any{"candidate_ids": []string{candID}}, adminTok)
		w := serveMux(t, db, "PUT", "/api/v1/proposals/{id}/ballot", handler.CastElectionBallot(db), r)
		if w.Code != http.StatusConflict {
			t.Fatalf("post-deadline ballot: expected 409, got %d: %s", w.Code, w.Body.String())
		}

		// Extend deadline, cast initial ballot, then fail subsequent insert via trigger:
		// transaction must roll back so the initial ballot is preserved!
		mustExec(t, db, `UPDATE proposals SET voting_ends_at = ? WHERE id = ?`, future, electionID)
		r = authedRequest("PUT", "/api/v1/proposals/"+electionID+"/ballot", map[string]any{"candidate_ids": []string{candID}}, adminTok)
		w = serveMux(t, db, "PUT", "/api/v1/proposals/{id}/ballot", handler.CastElectionBallot(db), r)
		if w.Code != http.StatusOK {
			t.Fatalf("initial ballot: expected 200, got %d: %s", w.Code, w.Body.String())
		}

		if _, err := db.Exec(`CREATE TRIGGER fail_ballot_insert BEFORE INSERT ON election_ballots BEGIN SELECT RAISE(ABORT, 'disk full'); END;`); err != nil {
			t.Fatalf("create trigger: %v", err)
		}
		r = authedRequest("PUT", "/api/v1/proposals/"+electionID+"/ballot", map[string]any{"candidate_ids": []string{candID}}, adminTok)
		w = serveMux(t, db, "PUT", "/api/v1/proposals/{id}/ballot", handler.CastElectionBallot(db), r)
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("failed ballot insert: expected 500, got %d: %s", w.Code, w.Body.String())
		}
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM election_ballots WHERE proposal_id = ? AND voter_id = ?`, electionID, admin.ID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("previous ballot was wiped on failed replacement: count=%d, want 1", count)
		}
	})

	t.Run("UpdateReport returns 500, reopens report, and writes no false audit log on action failure", func(t *testing.T) {
		db := setupTestDB(t)
		siteAdmin, siteAdminTok := createTestUser(t, db, "f23_mod", "admin")
		target, _ := createTestUser(t, db, "f23_target", "member")
		reportID := auth.NewUUIDv7()
		mustExec(t, db, `INSERT INTO content_reports (id, reporter_id, entity_type, entity_id, reason, status) VALUES (?, ?, 'user', ?, 'spam', 'pending')`,
			reportID, siteAdmin.ID, target.ID)

		if _, err := db.Exec(`CREATE TRIGGER fail_user_suspend BEFORE UPDATE OF suspended_at ON users BEGIN SELECT RAISE(ABORT, 'io error'); END;`); err != nil {
			t.Fatalf("create trigger: %v", err)
		}

		status := "resolved"
		action := "suspend_user"
		r := authedRequest("PATCH", "/api/v1/admin/reports/"+reportID, map[string]any{"status": status, "action": action}, siteAdminTok)
		w := serveMux(t, db, "PATCH", "/api/v1/admin/reports/{id}", handler.UpdateReport(db), r)
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("failed suspend_user: expected 500, got %d: %s", w.Code, w.Body.String())
		}
		var gotStatus string
		if err := db.QueryRow("SELECT status FROM content_reports WHERE id = ?", reportID).Scan(&gotStatus); err != nil {
			t.Fatal(err)
		}
		if gotStatus != "pending" {
			t.Errorf("report status = %q, want pending after failed action", gotStatus)
		}
		var auditCount int
		if err := db.QueryRow("SELECT COUNT(*) FROM audit_log WHERE action IN ('admin.user_update', 'report.resolve')").Scan(&auditCount); err != nil {
			t.Fatal(err)
		}
		if auditCount != 0 {
			t.Errorf("expected 0 audit entries after failed action, got %d", auditCount)
		}
	})

	t.Run("UpdatePatchReport returns 500, reopens report, and writes no false audit log on action failure", func(t *testing.T) {
		db := setupTestDB(t)
		admin, adminTok := createTestUser(t, db, "f23_padmin", "member")
		nodeID := createTestNode(t, db, admin.ID, "Report Patch", "f23-rpt", "open")
		createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
		noticeID := auth.NewUUIDv7()
		now := clock.Now()
		mustExec(t, db, `INSERT INTO notices (id, node_id, author_id, title, body, created_at, updated_at) VALUES (?, ?, ?, 'N', 'B', ?, ?)`,
			noticeID, nodeID, admin.ID, now, now)
		reportID := auth.NewUUIDv7()
		mustExec(t, db, `INSERT INTO content_reports (id, reporter_id, entity_type, entity_id, node_id, reason, status) VALUES (?, ?, 'notice', ?, ?, 'spam', 'pending')`,
			reportID, admin.ID, noticeID, nodeID)

		if _, err := db.Exec(`CREATE TRIGGER fail_notice_delete BEFORE DELETE ON notices BEGIN SELECT RAISE(ABORT, 'io error'); END;`); err != nil {
			t.Fatalf("create trigger: %v", err)
		}

		r := authedRequest("PATCH", "/api/v1/nodes/f23-rpt/reports/"+reportID, map[string]any{"action": "remove"}, adminTok)
		w := serveMux(t, db, "PATCH", "/api/v1/nodes/{slug}/reports/{id}", handler.UpdatePatchReport(db), r)
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("failed notice remove: expected 500, got %d: %s", w.Code, w.Body.String())
		}
		var gotStatus string
		if err := db.QueryRow("SELECT status FROM content_reports WHERE id = ?", reportID).Scan(&gotStatus); err != nil {
			t.Fatal(err)
		}
		if gotStatus != "pending" {
			t.Errorf("patch report status = %q, want pending", gotStatus)
		}
		var auditCount int
		if err := db.QueryRow("SELECT COUNT(*) FROM audit_log WHERE action IN ('notice.delete', 'report.resolve')").Scan(&auditCount); err != nil {
			t.Fatal(err)
		}
		if auditCount != 0 {
			t.Errorf("expected 0 audit entries after failed patch report action, got %d", auditCount)
		}
	})

	t.Run("DecideTrustRequest is atomic and rejects already-decided requests", func(t *testing.T) {
		db := setupTestDB(t)
		siteAdmin, siteAdminTok := createTestUser(t, db, "f23_trust_admin", "admin")
		asker, _ := createTestUser(t, db, "f23_trust_asker", "member")
		_ = siteAdmin
		reqID := auth.NewUUIDv7()
		now := clock.Now()
		if _, err := db.Exec(
			`INSERT INTO trust_requests (id, user_id, scope, message, status, created_at) VALUES (?, ?, 'all', 'please', 'pending', ?)`,
			reqID, asker.ID, now,
		); err != nil {
			t.Fatalf("insert trust_request: %v", err)
		}

		// Trigger grant failure: trust_requests status must roll back to 'pending'!
		if _, err := db.Exec(`CREATE TRIGGER fail_trust_grant BEFORE UPDATE OF trusted_contributor ON users BEGIN SELECT RAISE(ABORT, 'io error'); END;`); err != nil {
			t.Fatalf("create trigger: %v", err)
		}
		r := authedRequest("PATCH", "/api/v1/admin/trust-requests/"+reqID, map[string]any{"action": "approve", "scope": "all"}, siteAdminTok)
		w := serveMux(t, db, "PATCH", "/api/v1/admin/trust-requests/{id}", handler.DecideTrustRequest(db), r)
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("failed trust grant: expected 500, got %d: %s", w.Code, w.Body.String())
		}
		var trStatus string
		if err := db.QueryRow("SELECT status FROM trust_requests WHERE id = ?", reqID).Scan(&trStatus); err != nil {
			t.Fatal(err)
		}
		if trStatus != "pending" {
			t.Fatalf("trust_request status = %q after failed grant, want pending", trStatus)
		}
		mustExec(t, db, `DROP TRIGGER fail_trust_grant`)

		// Decline succeeds; a subsequent approve must return 404 and NOT grant trusted_contributor.
		r = authedRequest("PATCH", "/api/v1/admin/trust-requests/"+reqID, map[string]any{"action": "decline", "note": "no"}, siteAdminTok)
		w = serveMux(t, db, "PATCH", "/api/v1/admin/trust-requests/{id}", handler.DecideTrustRequest(db), r)
		if w.Code != http.StatusOK {
			t.Fatalf("decline trust request: expected 200, got %d: %s", w.Code, w.Body.String())
		}
		r = authedRequest("PATCH", "/api/v1/admin/trust-requests/"+reqID, map[string]any{"action": "approve", "scope": "all"}, siteAdminTok)
		w = serveMux(t, db, "PATCH", "/api/v1/admin/trust-requests/{id}", handler.DecideTrustRequest(db), r)
		if w.Code != http.StatusNotFound {
			t.Fatalf("approve already-declined trust request: expected 404, got %d: %s", w.Code, w.Body.String())
		}
		var trusted bool
		if err := db.QueryRow("SELECT trusted_contributor FROM users WHERE id = ?", asker.ID).Scan(&trusted); err != nil {
			t.Fatal(err)
		}
		if trusted {
			t.Fatal("user was granted trusted_contributor on an already-declined request")
		}
	})

	t.Run("OpenElectionVoting does not close election unsettled on DB read error", func(t *testing.T) {
		db := setupTestDB(t)
		admin, _ := createTestUser(t, db, "f23_open_admin", "member")
		nodeID := createTestNode(t, db, admin.ID, "Open Elec", "f23-open-elec", "open")
		past := clock.Format(time.Now().UTC().Add(-1 * time.Hour))
		electionID := auth.NewUUIDv7()
		now := clock.Now()
		mustExec(t, db,
			`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, proposal_type, duration_hours,
			 created_at, updated_at, seats_contested, nominations_close_at)
			 VALUES (?, ?, ?, 'Election', '', 'open', 'voting', 'membership', 72, ?, ?, 1, ?)`,
			electionID, nodeID, admin.ID, now, now, past,
		)
		// Drop election_candidates to simulate a transient query error.
		mustExec(t, db, `DROP TABLE election_candidates`)

		if opened := handler.OpenElectionVoting(db, electionID); opened {
			t.Fatal("expected OpenElectionVoting to return false on DB error")
		}
		var status, state string
		if err := db.QueryRow("SELECT status, state FROM proposals WHERE id = ?", electionID).Scan(&status, &state); err != nil {
			t.Fatal(err)
		}
		if status != "open" || state != "voting" {
			t.Fatalf("DB error closed live election: status=%q state=%q, want open/voting", status, state)
		}
	})

	// Silence unused json import if needed.
	_ = json.Marshal
}

// An apply claim left by a request that died is handed back by the sweep,
// to the state the row says it came from, and a fresh claim is left alone.
func TestSweepHandsBackAStaleApplyClaim(t *testing.T) {
	db := setupTestDB(t)
	admin, _ := createTestUser(t, db, "stale_apply_admin", "member")
	nodeID := createTestNode(t, db, admin.ID, "Stale Apply", "stale-apply", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")

	old := clock.Format(time.Now().UTC().Add(-time.Hour))
	fresh := clock.Now()
	future := clock.Format(time.Now().UTC().Add(48 * time.Hour))
	insert := func(status, votingEnds, updated string) string {
		id := auth.NewUUIDv7()
		if _, err := db.Exec(
			`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, proposal_type, duration_hours, voting_ends_at, created_at, updated_at)
			 VALUES (?, ?, ?, 'Claimed', '', ?, 'applying', 'action', 72, NULLIF(?, ''), ?, ?)`,
			id, nodeID, admin.ID, status, votingEnds, updated, updated,
		); err != nil {
			t.Fatalf("insert: %v", err)
		}
		return id
	}
	voting := insert("open", future, old)
	awaiting := insert("open", "", old)
	approved := insert("approved", "", old)
	inFlight := insert("open", future, fresh)

	handler.SweepProposals(db)

	for id, want := range map[string]string{voting: "voting", awaiting: "awaiting_admin", approved: "approved", inFlight: "applying"} {
		var got string
		if err := db.QueryRow("SELECT COALESCE(state,'') FROM proposals WHERE id = ?", id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("state = %q, want %q", got, want)
		}
	}
}
