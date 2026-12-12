package handler

import (
	"io/fs"
	"net/http"
	"path/filepath"
	"testing"

	patchwork "github.com/patchwork-toolkit/patchwork"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

func openHandlerTestDB(t *testing.T) *database.DB {
	t.Helper()
	migFS, err := fs.Sub(patchwork.MigrationsFS, "migrations")
	if err != nil {
		t.Fatalf("migrations sub fs: %v", err)
	}
	db, err := database.Open(filepath.Join(t.TempDir(), "handler_internal.db"), migFS)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestFailClosedPredicatesOnDBError(t *testing.T) {
	db := openHandlerTestDB(t)
	user := &model.User{ID: auth.NewUUIDv7(), Username: "tester", Role: "member"}

	// Close the DB so every query fails with sql.ErrConnDone / database closed.
	_ = db.Close()

	if mayPostNotice(db, user, "node-1") {
		t.Error("mayPostNotice failed open on DB error")
	}
	if followerMayReadEvents(db, "node-1") {
		t.Error("followerMayReadEvents failed open on DB error")
	}
	if followerMayJoinProposals(db, user.ID, "node-1") {
		t.Error("followerMayJoinProposals failed open on DB error")
	}

	req, _ := http.NewRequest("GET", "/", nil)
	redact := hiddenDocRedactor(db, req, "node-1")
	if !redact("charter.md") {
		t.Error("hiddenDocRedactor failed open on DB error (expected target doc to be redacted)")
	}
	if redact("") {
		t.Error("hiddenDocRedactor should not redact empty targetDoc")
	}

	if _, err := votingTerms(db, "prop-1", "node-1"); err == nil {
		t.Error("votingTerms returned nil error on closed DB")
	}
	if _, err := electorateUserIDs(db, "node-1", model.GovernanceConfig{}, ""); err == nil {
		t.Error("electorateUserIDs returned nil error on closed DB")
	}
	if _, err := recusedSubject(db, "node-1", model.GovernanceConfig{SubjectRecusal: true}, "user-1"); err == nil {
		t.Error("recusedSubject returned nil error on closed DB")
	}
}

func TestResolveProposal_AbortsOnMalformedVotingTerms(t *testing.T) {
	db := openHandlerTestDB(t)
	uid := auth.NewUUIDv7()
	nid := auth.NewUUIDv7()
	pid := auth.NewUUIDv7()
	mid := auth.NewUUIDv7()
	vid := auth.NewUUIDv7()

	if _, err := db.Exec(`INSERT INTO users (id, username, display_name, role) VALUES (?, 'voter1', 'Voter 1', 'member')`, uid); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO nodes (id, owner_id, name, slug, visibility, membership_policy, status) VALUES (?, ?, 'Broken Terms', 'broken-terms', 'public', 'open', 'active')`, nid, uid); err != nil {
		t.Fatalf("insert node: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status) VALUES (?, ?, ?, 'admin', 'active')`, mid, uid, nid); err != nil {
		t.Fatalf("insert membership: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, voting_terms) VALUES (?, ?, ?, 'Test', '', 'open', 'voting', '{bad-json')`, pid, nid, uid); err != nil {
		t.Fatalf("insert proposal: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')`, vid, pid, uid); err != nil {
		t.Fatalf("insert vote: %v", err)
	}

	// resolveProposal must abort ("") instead of silently falling back to zeroed
	// majority/0%-quorum defaults when voting_terms fails to parse.
	if res := resolveProposal(db, pid); res != "" {
		t.Fatalf("resolveProposal returned %q on corrupt voting_terms, want empty (abort)", res)
	}
	var status string
	if err := db.QueryRow(`SELECT status FROM proposals WHERE id = ?`, pid).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "open" {
		t.Fatalf("proposal status mutated to %q despite corrupt voting_terms", status)
	}
}

func TestSucceedOnDeparture_ChecksRowsAffected(t *testing.T) {
	db := openHandlerTestDB(t)
	adminID := auth.NewUUIDv7()
	succID := auth.NewUUIDv7()
	nodeID := auth.NewUUIDv7()

	if _, err := db.Exec(`INSERT INTO users (id, username, display_name, role) VALUES (?, 'm-admin', 'Admin', 'member')`, adminID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users (id, username, display_name, role) VALUES (?, 'm-succ', 'Succ', 'member')`, succID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO nodes (id, owner_id, name, slug, visibility, membership_policy, status, governance_config, designated_successor_id)
		VALUES (?, ?, 'Succ Patch', 'succ-patch', 'public', 'open', 'active', '{"leadership_model":"maintainer"}', ?)`, nodeID, adminID, succID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status) VALUES (?, ?, ?, 'admin', 'active')`, auth.NewUUIDv7(), adminID, nodeID); err != nil {
		t.Fatal(err)
	}
	// Successor was banned before departure.
	if _, err := db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status) VALUES (?, ?, ?, 'member', 'banned')`, auth.NewUUIDv7(), succID, nodeID); err != nil {
		t.Fatal(err)
	}

	if succeedOnDeparture(db, nil, nodeID, "succ-patch", adminID) {
		t.Fatal("succeedOnDeparture returned true for a banned successor")
	}
}
