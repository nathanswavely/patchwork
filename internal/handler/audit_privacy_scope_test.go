package handler_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// Regression tests for Audit Findings #21 and #22:
// - Finding #21: UpdateReport isolation from patch noticeboards, event_sources
//   isolation from crosswalk rows, and LinkAttestationName leadership venue gate.
// - Finding #22: Withheld owner/successor identities (and deleted account handle
//   substitution), plus pending/private/archived tag non-disclosure.

func TestUpdateReport_CannotTouchPatchScopedNoticeOrReplyReport(t *testing.T) {
	rm := newRoom(t)

	// Create a notice and reply in the patch room.
	n := rm.post(t, rm.otherTok, map[string]interface{}{"title": "PA broken", "body": "Again."})
	noticeID := n["id"].(string)
	replyID := auth.NewUUIDv7()
	if _, err := rm.db.Exec(
		`INSERT INTO notice_replies (id, notice_id, author_id, body) VALUES (?, ?, ?, 'On it.')`,
		replyID, noticeID, rm.memberID,
	); err != nil {
		t.Fatal(err)
	}

	noticeReportID := auth.NewUUIDv7()
	replyReportID := auth.NewUUIDv7()
	if _, err := rm.db.Exec(
		`INSERT INTO content_reports (id, reporter_id, entity_type, entity_id, reason, node_id) VALUES (?, ?, 'notice', ?, 'unlabelled_ai', ?)`,
		noticeReportID, rm.memberID, noticeID, rm.nodeID,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := rm.db.Exec(
		`INSERT INTO content_reports (id, reporter_id, entity_type, entity_id, reason, node_id) VALUES (?, ?, 'reply', ?, 'harassment', ?)`,
		replyReportID, rm.memberID, replyID, rm.nodeID,
	); err != nil {
		t.Fatal(err)
	}

	// Instance admin must NOT be able to resolve or AI-label a patch-scoped notice report.
	for _, tc := range []struct {
		name     string
		reportID string
		body     map[string]interface{}
	}{
		{"label notice", noticeReportID, map[string]interface{}{"status": "resolved", "action": "label"}},
		{"dismiss notice", noticeReportID, map[string]interface{}{"status": "dismissed", "action": "dismiss"}},
		{"dismiss reply", replyReportID, map[string]interface{}{"status": "dismissed", "action": "dismiss"}},
	} {
		r := authedRequest("PATCH", "/api/v1/admin/reports/"+tc.reportID, tc.body, rm.siteAdminTok)
		w := serveMux(t, rm.db, "PATCH", "/api/v1/admin/reports/{id}", middleware.AdminRequired(rm.db, handler.UpdateReport(rm.db)), r)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: got %d, want 404: %s", tc.name, w.Code, w.Body.String())
		}
	}

	// Verify both reports remain pending and notice ai_use was not mutated.
	var status string
	if err := rm.db.QueryRow(`SELECT status FROM content_reports WHERE id = ?`, noticeReportID).Scan(&status); err != nil || status != "pending" {
		t.Errorf("notice report status = %q (err %v), want pending", status, err)
	}
	if err := rm.db.QueryRow(`SELECT status FROM content_reports WHERE id = ?`, replyReportID).Scan(&status); err != nil || status != "pending" {
		t.Errorf("reply report status = %q (err %v), want pending", status, err)
	}
	var aiUse *string
	if err := rm.db.QueryRow(`SELECT ai_use FROM notices WHERE id = ?`, noticeID).Scan(&aiUse); err != nil || aiUse != nil {
		t.Errorf("notice ai_use = %v (err %v), want nil", aiUse, err)
	}

	// Sanity check: an instance-scoped report (node_id IS NULL) still succeeds.
	nodeReportID := auth.NewUUIDv7()
	if _, err := rm.db.Exec(
		`INSERT INTO content_reports (id, reporter_id, entity_type, entity_id, reason, node_id) VALUES (?, ?, 'node', ?, 'spam', NULL)`,
		nodeReportID, rm.memberID, rm.nodeID,
	); err != nil {
		t.Fatal(err)
	}
	r := authedRequest("PATCH", "/api/v1/admin/reports/"+nodeReportID, map[string]interface{}{"status": "dismissed", "action": "dismiss"}, rm.siteAdminTok)
	w := serveMux(t, rm.db, "PATCH", "/api/v1/admin/reports/{id}", middleware.AdminRequired(rm.db, handler.UpdateReport(rm.db)), r)
	if w.Code != http.StatusOK {
		t.Fatalf("instance-scoped report: got %d, want 200: %s", w.Code, w.Body.String())
	}
}

func TestEventSources_RejectsCrosswalkRows(t *testing.T) {
	db := setupTestDB(t)
	siteAdmin, siteAdminTok := createTestUser(t, db, "cw-admin", "admin")
	trusted, trustedTok := createTestUser(t, db, "cw-trusted", "member")
	if _, err := db.Exec(`UPDATE users SET trusted_contributor = 1 WHERE id = ?`, trusted.ID); err != nil {
		t.Fatal(err)
	}

	nodeID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO nodes (id, owner_id, name, slug, description, node_type, visibility, membership_policy, status)
		 VALUES (?, '00000000-0000-0000-0000-000000000000', 'Unclaimed Venue', 'unclaimed-venue', '', 'leaf', 'public', 'open', 'unclaimed')`,
		nodeID,
	); err != nil {
		t.Fatal(err)
	}

	aggID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO aggregators (id, name, type, url, added_by) VALUES (?, 'City Feed', 'ics', 'https://city.example/cal.ics', ?)`,
		aggID, siteAdmin.ID,
	); err != nil {
		t.Fatal(err)
	}

	crosswalkID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO event_sources (id, node_id, type, url, added_by, aggregator_id, name_key, visibility)
		 VALUES (?, ?, 'ics', 'https://city.example/cal.ics', ?, ?, 'unclaimed venue', 'public')`,
		crosswalkID, nodeID, siteAdmin.ID, aggID,
	); err != nil {
		t.Fatal(err)
	}

	for _, actor := range []struct {
		name  string
		token string
	}{
		{"trusted contributor", trustedTok},
		{"instance admin", siteAdminTok},
	} {
		// PATCH UpdateEventSource
		r := authedRequest("PATCH", "/api/v1/nodes/unclaimed-venue/event-sources/"+crosswalkID,
			map[string]interface{}{"visibility": "members"}, actor.token)
		w := serveMux(t, db, "PATCH", "/api/v1/nodes/{slug}/event-sources/{id}", handler.UpdateEventSource(db), r)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s PATCH crosswalk: got %d, want 404: %s", actor.name, w.Code, w.Body.String())
		}

		// POST SyncEventSource
		r = authedRequest("POST", "/api/v1/nodes/unclaimed-venue/event-sources/"+crosswalkID+"/sync", nil, actor.token)
		w = serveMux(t, db, "POST", "/api/v1/nodes/{slug}/event-sources/{id}/sync", handler.SyncEventSource(db), r)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s POST sync crosswalk: got %d, want 404: %s", actor.name, w.Code, w.Body.String())
		}

		// DELETE DeleteEventSource
		r = authedRequest("DELETE", "/api/v1/nodes/unclaimed-venue/event-sources/"+crosswalkID, nil, actor.token)
		w = serveMux(t, db, "DELETE", "/api/v1/nodes/{slug}/event-sources/{id}", handler.DeleteEventSource(db), r)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s DELETE crosswalk: got %d, want 404: %s", actor.name, w.Code, w.Body.String())
		}
	}

	// Row must remain intact and unchanged.
	var vis string
	if err := db.QueryRow(`SELECT visibility FROM event_sources WHERE id = ?`, crosswalkID).Scan(&vis); err != nil || vis != "public" {
		t.Errorf("crosswalk row changed or removed: vis=%q err=%v", vis, err)
	}
}

func TestLinkAttestationName_RequiresLeadershipElsewhere(t *testing.T) {
	db := setupTestDB(t)
	admin, adminTok := createTestUser(t, db, "attlink-admin", "member")
	member, _ := createTestUser(t, db, "attlink-member", "member")
	nodeID := createTestNode(t, db, admin.ID, "Att Link", "att-link", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, member.ID, nodeID, "member", "active")

	// Start with leadership decided elsewhere and record an attestation with an unlinked name.
	if _, err := db.Exec(`UPDATE nodes SET governance_config = '{"leadership_venue":"elsewhere","leadership_model":"elected"}' WHERE id = ?`, nodeID); err != nil {
		t.Fatal(err)
	}
	attID := auth.NewUUIDv7()
	nameID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO attestations (id, node_id, kind, decided_at, summary, recorded_by) VALUES (?, ?, 'leadership', '2026-01-01', 'Meeting', ?)`,
		attID, nodeID, admin.ID,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO attestation_names (id, attestation_id, user_id, display_name, position, effect) VALUES (?, ?, NULL, 'Future Admin', 0, 'seated')`,
		nameID, attID,
	); err != nil {
		t.Fatal(err)
	}

	// Switch patch back to deciding leadership in Patchwork.
	if _, err := db.Exec(`UPDATE nodes SET governance_config = '{"leadership_venue":"patchwork","leadership_model":"elected"}' WHERE id = ?`, nodeID); err != nil {
		t.Fatal(err)
	}

	// Linking the old unlinked name must be refused (409) and must NOT promote the member.
	r := authedRequest("PATCH", "/api/v1/nodes/att-link/attestation-names/"+nameID,
		map[string]string{"user_id": member.ID}, adminTok)
	w := serveMux(t, db, "PATCH", "/api/v1/nodes/{slug}/attestation-names/{id}", handler.LinkAttestationName(db), r)
	if w.Code != http.StatusConflict {
		t.Fatalf("link on patchwork-governed patch: got %d, want 409: %s", w.Code, w.Body.String())
	}

	var linkedUser *string
	if err := db.QueryRow(`SELECT user_id FROM attestation_names WHERE id = ?`, nameID).Scan(&linkedUser); err != nil || linkedUser != nil {
		t.Errorf("attestation_name was linked despite refusal: %v (err %v)", linkedUser, err)
	}
	var role string
	if err := db.QueryRow(`SELECT role FROM memberships WHERE user_id = ? AND node_id = ?`, member.ID, nodeID).Scan(&role); err != nil || role != "member" {
		t.Errorf("member role changed to %q (err %v), want member", role, err)
	}
}

func TestGetNode_WithholdsOwnerAndRedactsDeletedOwner(t *testing.T) {
	db := setupTestDB(t)
	owner, ownerTok := createTestUser(t, db, "own-user", "member")
	member, memberTok := createTestUser(t, db, "own-member", "member")
	_, strangerTok := createTestUser(t, db, "own-stranger", "member")
	nodeID := createTestNode(t, db, owner.ID, "Owner Gate", "owner-gate", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")
	createTestMembership(t, db, member.ID, nodeID, "member", "active")

	getNode := func(path, token string) map[string]interface{} {
		t.Helper()
		r := authedRequest("GET", path, nil, token)
		var w = serveOptionalMux(t, db, "GET", "/api/v1/nodes/{slug}", handler.GetNode(db), r)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s: got %d: %s", path, w.Code, w.Body.String())
		}
		return decodeJSON(t, w)
	}

	// Default public_member_list = 'nobody': outsider and ?as=visitor do not see owner or owner_id.
	for _, tc := range []struct {
		name, path, tok string
	}{
		{"anonymous", "/api/v1/nodes/owner-gate", ""},
		{"stranger", "/api/v1/nodes/owner-gate", strangerTok},
		{"admin as visitor", "/api/v1/nodes/owner-gate?as=visitor", ownerTok},
	} {
		body := getNode(tc.path, tc.tok)
		if _, present := body["owner"]; present {
			t.Errorf("%s saw owner on closed-roster patch: %v", tc.name, body["owner"])
		}
		nodeMap := body["node"].(map[string]interface{})
		if oid, _ := nodeMap["owner_id"].(string); oid != "" {
			t.Errorf("%s saw owner_id %q on closed-roster patch", tc.name, oid)
		}
	}

	// Inside the room, member still sees owner.
	memberBody := getNode("/api/v1/nodes/owner-gate", memberTok)
	ownerMap, ok := memberBody["owner"].(map[string]interface{})
	if !ok || ownerMap["username"] != "own-user" {
		t.Errorf("member did not see owner: %v", memberBody["owner"])
	}

	// Open roster, but owner hid their membership (visible = 0): outsider still withheld.
	setPublicMemberList(t, db, nodeID, "everyone")
	if _, err := db.Exec(`UPDATE memberships SET visible = 0 WHERE user_id = ? AND node_id = ?`, owner.ID, nodeID); err != nil {
		t.Fatal(err)
	}
	anonHidden := getNode("/api/v1/nodes/owner-gate", "")
	if _, present := anonHidden["owner"]; present {
		t.Errorf("outsider saw hidden owner on open-roster patch: %v", anonHidden["owner"])
	}
	if oid, _ := anonHidden["node"].(map[string]interface{})["owner_id"].(string); oid != "" {
		t.Errorf("outsider saw hidden owner_id %q", oid)
	}

	// Visible owner on open roster: outsider sees owner.
	if _, err := db.Exec(`UPDATE memberships SET visible = 1 WHERE user_id = ? AND node_id = ?`, owner.ID, nodeID); err != nil {
		t.Fatal(err)
	}
	anonVisible := getNode("/api/v1/nodes/owner-gate", "")
	if o, ok := anonVisible["owner"].(map[string]interface{}); !ok || o["username"] != "own-user" {
		t.Errorf("outsider did not see visible owner on open roster: %v", anonVisible["owner"])
	}

	// Deleted owner account: retired handle and avatar must be scrubbed via usernameExpr/displayNameExpr.
	if _, err := db.Exec(`UPDATE users SET deleted_at = '2026-01-01T00:00:00Z', avatar_url = 'https://old.example/a.png' WHERE id = ?`, owner.ID); err != nil {
		t.Fatal(err)
	}
	deletedBody := getNode("/api/v1/nodes/owner-gate", "")
	delOwner, ok := deletedBody["owner"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected owner object on open roster for tombstone, got %v", deletedBody["owner"])
	}
	if delOwner["username"] != "" {
		t.Errorf("deleted owner leaked retired handle %q", delOwner["username"])
	}
	if delOwner["display_name"] != handler.DeletedAccountName {
		t.Errorf("deleted owner display_name = %q, want %q", delOwner["display_name"], handler.DeletedAccountName)
	}
	if delOwner["avatar_url"] != "" {
		t.Errorf("deleted owner leaked avatar_url %q", delOwner["avatar_url"])
	}
}

func TestGovernanceOverview_WithholdsSuccessorAndRedactsDeleted(t *testing.T) {
	db := setupTestDB(t)
	admin, adminTok := createTestUser(t, db, "succ-admin", "member")
	heir, _ := createTestUser(t, db, "succ-heir", "member")
	member, memberTok := createTestUser(t, db, "succ-member", "member")
	nodeID := maintainerNode(t, db, admin.ID, "Succ Gate", "succ-gate")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, heir.ID, nodeID, "member", "active")
	createTestMembership(t, db, member.ID, nodeID, "member", "active")
	if _, err := db.Exec(`UPDATE nodes SET designated_successor_id = ? WHERE id = ?`, heir.ID, nodeID); err != nil {
		t.Fatal(err)
	}

	getSuccessor := func(path, token string) map[string]interface{} {
		t.Helper()
		r := authedRequest("GET", path, nil, token)
		w := serveOptionalMux(t, db, "GET", "/api/v1/nodes/{slug}/governance/overview", handler.GovernanceOverview(db), r)
		if w.Code != http.StatusOK {
			t.Fatalf("overview: got %d: %s", w.Code, w.Body.String())
		}
		m, _ := decodeJSON(t, w)["successor"].(map[string]interface{})
		return m
	}

	// Default public_member_list = 'nobody': outsider and ?as=visitor get empty successor.
	if s := getSuccessor("/api/v1/nodes/succ-gate/governance/overview", ""); len(s) != 0 {
		t.Errorf("closed roster disclosed successor to anonymous caller: %v", s)
	}
	if s := getSuccessor("/api/v1/nodes/succ-gate/governance/overview?as=visitor", adminTok); len(s) != 0 {
		t.Errorf("closed roster disclosed successor to ?as=visitor: %v", s)
	}
	// Member inside the room still sees successor.
	if s := getSuccessor("/api/v1/nodes/succ-gate/governance/overview", memberTok); s["username"] != "succ-heir" {
		t.Errorf("member did not see successor: %v", s)
	}

	// public_member_list = 'admins': successor is a plain member, so still withheld from outsiders.
	setPublicMemberList(t, db, nodeID, "admins")
	if s := getSuccessor("/api/v1/nodes/succ-gate/governance/overview", ""); len(s) != 0 {
		t.Errorf("admins-only roster disclosed plain-member successor: %v", s)
	}

	// public_member_list = 'everyone', but successor hid membership (visible = 0): withheld.
	setPublicMemberList(t, db, nodeID, "everyone")
	if _, err := db.Exec(`UPDATE memberships SET visible = 0 WHERE user_id = ? AND node_id = ?`, heir.ID, nodeID); err != nil {
		t.Fatal(err)
	}
	if s := getSuccessor("/api/v1/nodes/succ-gate/governance/overview", ""); len(s) != 0 {
		t.Errorf("open roster disclosed hidden successor: %v", s)
	}

	// public_member_list = 'everyone' and visible = 1: shown to outsider.
	if _, err := db.Exec(`UPDATE memberships SET visible = 1 WHERE user_id = ? AND node_id = ?`, heir.ID, nodeID); err != nil {
		t.Fatal(err)
	}
	if s := getSuccessor("/api/v1/nodes/succ-gate/governance/overview", ""); s["username"] != "succ-heir" {
		t.Errorf("open roster did not show visible successor: %v", s)
	}

	// Deleted successor account: usernameExpr blanks retired handle.
	if _, err := db.Exec(`UPDATE users SET deleted_at = '2026-01-01T00:00:00Z' WHERE id = ?`, heir.ID); err != nil {
		t.Fatal(err)
	}
	s := getSuccessor("/api/v1/nodes/succ-gate/governance/overview", "")
	if s["username"] != "" {
		t.Errorf("deleted successor leaked retired handle %q", s["username"])
	}
	if s["display_name"] != handler.DeletedAccountName {
		t.Errorf("deleted successor display_name = %q, want %q", s["display_name"], handler.DeletedAccountName)
	}
}

func TestPendingAndNonPublicPatchTagsNotDisclosedPublicly(t *testing.T) {
	db := setupTestDB(t)
	owner, _ := createTestUser(t, db, "tag-owner", "member")
	pubNode := createTestNode(t, db, owner.ID, "Public Patch", "public-patch", "open")
	privNode := createTestNode(t, db, owner.ID, "Private Patch", "private-patch", "open")
	archNode := createTestNode(t, db, owner.ID, "Archived Patch", "archived-patch", "open")
	if _, err := db.Exec(`UPDATE nodes SET visibility = 'private' WHERE id = ?`, privNode); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE nodes SET status = 'archived' WHERE id = ?`, archNode); err != nil {
		t.Fatal(err)
	}

	addTag := func(name, status, nodeID string) {
		tid := auth.NewUUIDv7()
		if _, err := db.Exec(`INSERT INTO tags (id, name, status) VALUES (?, ?, ?)`, tid, name, status); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO node_tags (node_id, tag_id, position) VALUES (?, ?, 0)`, nodeID, tid); err != nil {
			t.Fatal(err)
		}
	}
	addTag("public-tag", "approved", pubNode)
	addTag("secret-pending", "pending", pubNode)
	addTag("private-only-tag", "approved", privNode)
	addTag("archived-only-tag", "approved", archNode)

	// 1. GET /api/v1/instance: only approved tags on live public nodes.
	cfg := &config.Config{}
	r := authedRequest("GET", "/api/v1/instance", nil, "")
	w := servePublicMux(t, "GET", "/api/v1/instance", handler.Instance(db, cfg), r)
	if w.Code != http.StatusOK {
		t.Fatalf("instance: got %d: %s", w.Code, w.Body.String())
	}
	var inst handler.InstanceResponse
	if err := json.Unmarshal(w.Body.Bytes(), &inst); err != nil {
		t.Fatal(err)
	}
	if len(inst.Tags) != 1 || inst.Tags[0] != "public-tag" {
		t.Errorf("instance tags = %v, want [public-tag]", inst.Tags)
	}

	// 2. GET /api/v1/nodes/tree: pending tag must not appear on the public patch.
	r = authedRequest("GET", "/api/v1/nodes/tree", nil, "")
	w = servePublicMux(t, "GET", "/api/v1/nodes/tree", handler.NodeTree(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("tree: got %d: %s", w.Code, w.Body.String())
	}
	var treeResp struct {
		Tree handler.TreeNode `json:"tree"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &treeResp); err != nil {
		t.Fatal(err)
	}
	if len(treeResp.Tree.Children) != 1 {
		t.Fatalf("tree children = %d, want 1", len(treeResp.Tree.Children))
	}
	if tags := treeResp.Tree.Children[0].Tags; len(tags) != 1 || tags[0] != "public-tag" {
		t.Errorf("tree node tags = %v, want [public-tag]", tags)
	}

	// 3. GET /api/v1/nodes?tag=...: pending tag returns empty, approved tag returns the public patch.
	for _, tc := range []struct {
		tag  string
		want int
	}{
		{"secret-pending", 0},
		{"public-tag", 1},
	} {
		r = authedRequest("GET", "/api/v1/nodes?tag="+tc.tag, nil, "")
		w = servePublicMux(t, "GET", "/api/v1/nodes", handler.ListNodes(db), r)
		if w.Code != http.StatusOK {
			t.Fatalf("list nodes ?tag=%s: got %d", tc.tag, w.Code)
		}
		items, _ := decodeJSON(t, w)["items"].([]interface{})
		if len(items) != tc.want {
			t.Errorf("list nodes ?tag=%s returned %d items, want %d", tc.tag, len(items), tc.want)
		}
	}
}
