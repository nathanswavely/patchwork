package handler_test

import (
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// ProposalVoteReceived carries the voter's display name and ballot value to
// the proposal's author. It must obey the same room, privacy, and hidden-
// membership rules as reading the proposal itself: a departed, banned, or
// follower author on a closed-record or private patch must not receive ballots,
// and an outsider author on a public-record patch must not learn a hidden
// member's identity (docs/adr/006).

type votePrivacyFixture struct {
	db         *database.DB
	nodeID     string
	proposalID string
	authorID   string
	authorTok  string
	voterID    string
	voterTok   string
	adminID    string
	adminTok   string
}

func setupVotePrivacyFixture(t *testing.T, slug string) votePrivacyFixture {
	t.Helper()
	db := setupTestDB(t)
	handler.SetNotifier(notifications.NewNotifier(db))
	t.Cleanup(func() { handler.SetNotifier(nil) })

	admin, adminTok := createTestUser(t, db, slug+"_admin", "member")
	author, authorTok := createTestUser(t, db, slug+"_author", "member")
	voter, voterTok := createTestUser(t, db, slug+"_voter", "member")
	bystander, _ := createTestUser(t, db, slug+"_bystander", "member")

	nodeID := createTestNode(t, db, admin.ID, "Vote Privacy "+slug, slug, "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, author.ID, nodeID, "member", "active")
	createTestMembership(t, db, voter.ID, nodeID, "member", "active")
	createTestMembership(t, db, bystander.ID, nodeID, "member", "active")
	// Backdate memberships so every active member is eligible to vote without
	// waiting on tenure, and keep bystander non-voting so unanimous turnout
	// never closes the proposal early.
	if _, err := db.Exec(`UPDATE memberships SET joined_at = '2020-01-01T00:00:00.000Z' WHERE node_id = ?`, nodeID); err != nil {
		t.Fatalf("backdate memberships: %v", err)
	}

	proposalID := createTestProposal(t, db, nodeID, author.ID)
	return votePrivacyFixture{
		db: db, nodeID: nodeID, proposalID: proposalID,
		authorID: author.ID, authorTok: authorTok,
		voterID: voter.ID, voterTok: voterTok,
		adminID: admin.ID, adminTok: adminTok,
	}
}

func TestProposalVoteReceived_ActiveMemberOnClosedRecordStillNotified(t *testing.T) {
	f := setupVotePrivacyFixture(t, "pvr-active")

	// Default governance record is closed ("nobody"). Hide the voter's
	// membership too: an active member in the room still sees hidden
	// teammates (docs/adr/006).
	if _, err := f.db.Exec(`UPDATE memberships SET visible = 0 WHERE node_id = ? AND user_id = ?`, f.nodeID, f.voterID); err != nil {
		t.Fatalf("hide voter: %v", err)
	}

	mustVote(t, f.db, f.proposalID, f.voterTok, "approve")
	if n := countNotifications(t, f.db, f.authorID, notifications.ProposalVoteReceived, 1); n != 1 {
		t.Errorf("active member author on closed record should receive vote notification, got %d", n)
	}
}

func TestProposalVoteReceived_DepartedOrBannedAuthorOnClosedRecordNotNotified(t *testing.T) {
	for _, tc := range []struct {
		name      string
		slug      string
		setStatus string
		setRole   string
	}{
		{name: "departed", slug: "pvr-left", setStatus: "left", setRole: "member"},
		{name: "banned", slug: "pvr-banned", setStatus: "banned", setRole: "member"},
		{name: "follower", slug: "pvr-follower", setStatus: "active", setRole: "follower"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setupVotePrivacyFixture(t, tc.slug)

			if _, err := f.db.Exec(
				`UPDATE memberships SET status = ?, role = ? WHERE node_id = ? AND user_id = ?`,
				tc.setStatus, tc.setRole, f.nodeID, f.authorID,
			); err != nil {
				t.Fatalf("update author membership: %v", err)
			}

			mustVote(t, f.db, f.proposalID, f.voterTok, "approve")
			if n := countNotifications(t, f.db, f.authorID, notifications.ProposalVoteReceived, 0); n != 0 {
				t.Errorf("%s author on closed record received %d ProposalVoteReceived notifications, want 0", tc.name, n)
			}
		})
	}
}

func TestProposalVoteReceived_DepartedAuthorOnPrivatePatchNotNotified(t *testing.T) {
	f := setupVotePrivacyFixture(t, "pvr-private")

	// Even if public_governance_record is 'everyone', a private patch must
	// never leak ballots to an author who has left the room.
	openGovernanceRecord(t, f.db, f.nodeID)
	if _, err := f.db.Exec(`UPDATE nodes SET visibility = 'private' WHERE id = ?`, f.nodeID); err != nil {
		t.Fatalf("set private: %v", err)
	}
	if _, err := f.db.Exec(`UPDATE memberships SET status = 'left' WHERE node_id = ? AND user_id = ?`, f.nodeID, f.authorID); err != nil {
		t.Fatalf("author leave: %v", err)
	}

	mustVote(t, f.db, f.proposalID, f.voterTok, "approve")
	if n := countNotifications(t, f.db, f.authorID, notifications.ProposalVoteReceived, 0); n != 0 {
		t.Errorf("departed author on private patch received %d ProposalVoteReceived notifications, want 0", n)
	}
}

func TestProposalVoteReceived_DepartedAuthorOnPublicRecordRespectsHiddenVoter(t *testing.T) {
	f := setupVotePrivacyFixture(t, "pvr-public-hidden")

	openGovernanceRecord(t, f.db, f.nodeID)

	// Hide voter's membership; admin stays visible.
	if _, err := f.db.Exec(`UPDATE memberships SET visible = 0 WHERE node_id = ? AND user_id = ?`, f.nodeID, f.voterID); err != nil {
		t.Fatalf("hide voter: %v", err)
	}
	// Author leaves the patch.
	if _, err := f.db.Exec(`UPDATE memberships SET status = 'left' WHERE node_id = ? AND user_id = ?`, f.nodeID, f.authorID); err != nil {
		t.Fatalf("author leave: %v", err)
	}

	// Hidden voter casts a ballot: outsider author must NOT be notified.
	mustVote(t, f.db, f.proposalID, f.voterTok, "approve")
	if n := countNotifications(t, f.db, f.authorID, notifications.ProposalVoteReceived, 0); n != 0 {
		t.Errorf("departed author received %d notifications for hidden voter's ballot, want 0", n)
	}

	// Visible voter casts a ballot: outsider author on a public record DOES get notified.
	mustVote(t, f.db, f.proposalID, f.adminTok, "reject")
	if n := countNotifications(t, f.db, f.authorID, notifications.ProposalVoteReceived, 1); n != 1 {
		t.Errorf("departed author on public record should receive 1 notification for visible voter, got %d", n)
	}
}

func TestProposalVoteReceived_SkipsSelfVoteAndSystemAuthor(t *testing.T) {
	f := setupVotePrivacyFixture(t, "pvr-self-sys")
	openGovernanceRecord(t, f.db, f.nodeID)

	// Author votes on their own proposal: no self-notification.
	mustVote(t, f.db, f.proposalID, f.authorTok, "approve")
	if n := countNotifications(t, f.db, f.authorID, notifications.ProposalVoteReceived, 0); n != 0 {
		t.Errorf("author voting on own proposal received %d notifications, want 0", n)
	}

	// System-authored proposal: SystemUserID is never notified.
	sysProposalID := createTestProposal(t, f.db, f.nodeID, model.SystemUserID)
	mustVote(t, f.db, sysProposalID, f.voterTok, "approve")
	if n := countNotifications(t, f.db, model.SystemUserID, notifications.ProposalVoteReceived, 0); n != 0 {
		t.Errorf("system user received %d notifications, want 0", n)
	}
}
