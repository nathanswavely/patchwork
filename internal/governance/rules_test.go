package governance_test

import (
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
)

func TestReadRules_ReturnsErrorOnMissingRepoOrMalformedJSON(t *testing.T) {
	dataDir := tempDataDir(t)
	nodeID := "rules-err-node"

	// Missing repo must return an error, not silently DefaultRules().
	if _, err := governance.ReadRules(dataDir, nodeID); err == nil {
		t.Fatal("expected error reading rules from missing repo, got nil")
	}

	initInstanceAndNode(t, dataDir, nodeID)

	// Corrupt governance-rules.json must return an error, not DefaultRules().
	if _, err := governance.DirectEdit(dataDir, nodeID, "governance-rules.json", "{not valid json", "Test", "test@patchwork.local", "corrupt rules"); err != nil {
		t.Fatalf("DirectEdit: %v", err)
	}
	if _, err := governance.ReadRules(dataDir, nodeID); err == nil {
		t.Fatal("expected error reading malformed governance-rules.json, got nil")
	}
}

func TestSyncRulesToDB_DoesNotClobberExistingRulesOnError(t *testing.T) {
	db := repairDB(t)
	dataDir := tempDataDir(t)

	const (
		userID = "019f0000-0000-7000-8000-000000000010"
		nodeID = "019f0000-0000-7000-8000-000000000011"
		wantGC = `{"decision_method":"consensus","quorum_percent":75,"default_vote_duration_hours":168,"amendment_threshold":"supermajority","amendment_auto_apply":false,"succession_policy":"longest_tenure","min_voting_tenure_days":30,"leadership_model":"elected","leadership_venue":"patchwork","proposal_venue":"patchwork","nomination_days":14,"succession_method":"election","max_admins":3,"inactivity_days":90}`
		wantFP = `{"events":false,"proposals":false,"charters":false,"members":false}`
	)
	if _, err := db.Exec(`INSERT INTO users (id, username, email, display_name, role) VALUES (?, 'owner', 'owner@example.test', 'Owner', 'member')`, userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO nodes (id, name, slug, owner_id, membership_policy, governance_config, follower_permissions, status)
		 VALUES (?, 'Strict Patch', 'strict-patch', ?, 'invite_only', ?, ?, 'active')`,
		nodeID, userID, wantGC, wantFP,
	); err != nil {
		t.Fatalf("insert node: %v", err)
	}

	// Missing repo must fail and leave DB columns intact.
	if err := governance.SyncRulesToDB(db, dataDir, nodeID); err == nil {
		t.Fatal("SyncRulesToDB on missing repo: expected error, got nil")
	}
	assertNodeRulesUnchanged(t, db, nodeID, wantGC, "invite_only", wantFP)

	// Malformed JSON in existing repo must also fail and leave DB columns intact.
	initInstanceAndNode(t, dataDir, nodeID)
	if _, err := governance.DirectEdit(dataDir, nodeID, "governance-rules.json", "{broken", "Test", "test@patchwork.local", "corrupt"); err != nil {
		t.Fatalf("DirectEdit: %v", err)
	}
	if err := governance.SyncRulesToDB(db, dataDir, nodeID); err == nil {
		t.Fatal("SyncRulesToDB on malformed JSON: expected error, got nil")
	}
	assertNodeRulesUnchanged(t, db, nodeID, wantGC, "invite_only", wantFP)

	// SyncConfigToDB must also reject malformed JSON in an existing repo.
	if err := governance.SyncConfigToDB(db, dataDir, nodeID); err == nil {
		t.Fatal("SyncConfigToDB on malformed JSON: expected error, got nil")
	}
	assertNodeRulesUnchanged(t, db, nodeID, wantGC, "invite_only", wantFP)
}

func assertNodeRulesUnchanged(t *testing.T, db *database.DB, nodeID, wantGC, wantPolicy, wantFP string) {
	t.Helper()
	var gotGC, gotPolicy, gotFP string
	if err := db.QueryRow(`SELECT governance_config, membership_policy, follower_permissions FROM nodes WHERE id = ?`, nodeID).
		Scan(&gotGC, &gotPolicy, &gotFP); err != nil {
		t.Fatalf("read node rules: %v", err)
	}
	if gotGC != wantGC {
		t.Errorf("governance_config was clobbered:\ngot:  %s\nwant: %s", gotGC, wantGC)
	}
	if gotPolicy != wantPolicy {
		t.Errorf("membership_policy was clobbered: got %q, want %q", gotPolicy, wantPolicy)
	}
	if gotFP != wantFP {
		t.Errorf("follower_permissions was clobbered: got %q, want %q", gotFP, wantFP)
	}
}
