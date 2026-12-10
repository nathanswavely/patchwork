package handler_test

// What the audit log does not keep: how anybody voted, and, after 30 days,
// the address an act came from.

import (
	"database/sql"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

func TestTheAuditLogRecordsAVoteButNotHowItWent(t *testing.T) {
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "al1", "member")
	nodeID := createTestNode(t, db, admin.ID, "AL One", "al-one", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	mustExec(t, db, `UPDATE nodes SET governance_config = ? WHERE id = ?`,
		`{"decision_method":"majority","quorum_percent":0,"default_vote_duration_hours":72,"min_voting_tenure_days":0}`,
		nodeID)
	member, memberToken := createTestUser(t, db, "al1m", "member")
	createTestMembership(t, db, member.ID, nodeID, "member", "active")

	_, p := createProposal(t, db, "al-one", adminToken, map[string]interface{}{
		"title": "Paint the door", "proposal_type": "action",
	})
	id := p["id"].(string)
	if code := castVote(t, db, id, memberToken, "reject"); code != http.StatusOK {
		t.Fatalf("vote: %d", code)
	}

	var metadata string
	if err := db.QueryRow(`SELECT metadata FROM audit_log WHERE action = 'proposal.vote' AND user_id = ?`, member.ID).Scan(&metadata); err != nil {
		t.Fatalf("the vote should still be recorded as cast: %v", err)
	}
	if metadata != "{}" {
		t.Errorf("the audit entry for a vote carries %s; it must not say how the person voted", metadata)
	}
}

func TestTheAuditLogDropsAnAddressAfterThirtyDays(t *testing.T) {
	db := setupTestDB(t)
	now := time.Now().UTC()
	for _, row := range []struct {
		id  string
		age time.Duration
	}{
		{"old", 31 * 24 * time.Hour},
		{"edge", 29 * 24 * time.Hour},
		{"new", time.Hour},
	} {
		if _, err := db.Exec(
			`INSERT INTO audit_log (id, action, entity_type, entity_id, metadata, ip_address, created_at)
			 VALUES (?, 'user.login', 'user', 'u', '{"method":"passkey"}', '198.51.100.7', ?)`,
			row.id, clock.Format(now.Add(-row.age)),
		); err != nil {
			t.Fatal(err)
		}
	}

	if n := handler.PruneAuditIPs(db); n != 1 {
		t.Errorf("pruned %d entries, want 1", n)
	}
	got := map[string]string{}
	rows, err := db.Query(`SELECT id, ip_address, metadata FROM audit_log WHERE id IN ('old','edge','new')`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, ip, meta string
		if err := rows.Scan(&id, &ip, &meta); err != nil {
			t.Fatal(err)
		}
		got[id] = ip
		if meta != `{"method":"passkey"}` {
			t.Errorf("%s lost its metadata: %s", id, meta)
		}
	}
	if got["old"] != "" || got["edge"] != "198.51.100.7" || got["new"] != "198.51.100.7" {
		t.Errorf("addresses after pruning = %v", got)
	}
	// The entry outlives its address.
	var n int
	mustScan(t, db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE id = 'old'`), &n)
	if n != 1 {
		t.Error("pruning removed the entry, not just its address")
	}
	if again := handler.PruneAuditIPs(db); again != 0 {
		t.Errorf("a second prune changed %d entries", again)
	}
}

// The migration clears the values already written. A fresh database applies
// it to an empty table, the one case that cannot show it working, so this
// runs it against entries written the old way.
func TestTheMigrationForgetsVotesAlreadyLogged(t *testing.T) {
	db := setupTestDB(t)
	mustExec(t, db, `INSERT INTO audit_log (id, action, entity_type, entity_id, metadata) VALUES
		('v1', 'proposal.vote', 'proposal', 'p', '{"value":"approve"}'),
		('o1', 'proposal.create', 'proposal', 'p', '{"title":"kept"}')`)
	sqlText, err := os.ReadFile("../../migrations/20261210T201523_audit_forgets_vote_values.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(sqlText)); err != nil {
		t.Fatal(err)
	}
	var vote, other string
	mustScan(t, db.QueryRow(`SELECT metadata FROM audit_log WHERE id = 'v1'`), &vote)
	mustScan(t, db.QueryRow(`SELECT metadata FROM audit_log WHERE id = 'o1'`), &other)
	if vote != "{}" || other != `{"title":"kept"}` {
		t.Errorf("after migration: vote=%s other=%s", vote, other)
	}
}

func mustScan(t *testing.T, row *sql.Row, dest ...any) {
	t.Helper()
	if err := row.Scan(dest...); err != nil {
		t.Fatal(err)
	}
}
