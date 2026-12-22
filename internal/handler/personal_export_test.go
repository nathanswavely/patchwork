package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// Personal export (docs/adr/012, affordance 1): everything about the person
// asking and nothing about anybody else.

func exportCfg() *config.Config {
	return &config.Config{Instance: config.Instance{Domain: "quilt.example"}}
}

// requestExport runs GET /api/v1/users/me/export through the auth middleware.
func requestExport(t *testing.T, db *database.DB, token string) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("GET", "/api/v1/users/me/export", nil, token)
	return serveMux(t, db, "GET", "/api/v1/users/me/export",
		handler.PersonalExport(db, exportCfg()), r)
}

func exportSection(t *testing.T, doc map[string]interface{}, key string) []interface{} {
	t.Helper()
	items, ok := doc[key].([]interface{})
	if !ok {
		t.Fatalf("export has no %q array: %T", key, doc[key])
	}
	return items
}

func TestPersonalExport_RequiresAuth(t *testing.T) {
	db := setupTestDB(t)

	w := requestExport(t, db, "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated export: got %d, want 401", w.Code)
	}
}

func TestPersonalExport_CarriesHiddenMembershipsAndOwnContent(t *testing.T) {
	db := setupTestDB(t)
	weaver, token := createTestUser(t, db, "weaver", "member")
	_, err := db.Exec(
		`UPDATE users SET email = ?, bio = ? WHERE id = ?`,
		"weaver@example.com", "Sews at night", weaver.ID)
	if err != nil {
		t.Fatal(err)
	}

	shown := createTestNode(t, db, weaver.ID, "Gallery Row", "gallery-row", "open")
	hidden := createTestNode(t, db, weaver.ID, "The Selvage", "the-selvage", "open")
	createTestMembership(t, db, weaver.ID, shown, "admin", "active")
	hiddenMembership := createTestMembership(t, db, weaver.ID, hidden, "member", "active")
	if _, err := db.Exec(`UPDATE memberships SET visible = 0 WHERE id = ?`, hiddenMembership); err != nil {
		t.Fatal(err)
	}

	// A contact item, shared into one patch (docs/adr/083). The export is the
	// one place a person reads back what they disclosed and to whom.
	contactItemID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO contact_items (id, user_id, kind, value, position) VALUES (?, ?, 'phone', ?, 0)`,
		contactItemID, weaver.ID, "+1 717 555 0100",
	); err != nil {
		t.Fatalf("insert contact item: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO contact_item_shares (item_id, node_id) VALUES (?, ?)`,
		contactItemID, shown,
	); err != nil {
		t.Fatalf("share contact item: %v", err)
	}

	proposalID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, state)
		 VALUES (?, ?, ?, 'Buy a PA', 'The old one hums.', 'open', 'voting')`,
		proposalID, shown, weaver.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')`,
		auth.NewUUIDv7(), proposalID, weaver.ID); err != nil {
		t.Fatal(err)
	}
	noticeID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO notices (id, node_id, author_id, title, body) VALUES (?, ?, ?, 'PA is broken', 'Again.')`,
		noticeID, shown, weaver.ID); err != nil {
		t.Fatal(err)
	}

	w := requestExport(t, db, token)
	if w.Code != http.StatusOK {
		t.Fatalf("export: got %d: %s", w.Code, w.Body.String())
	}

	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	disp := w.Header().Get("Content-Disposition")
	if !strings.HasPrefix(disp, "attachment; filename=") || !strings.Contains(disp, "patchwork-weaver-") {
		t.Errorf("Content-Disposition = %q", disp)
	}
	if !strings.HasSuffix(strings.TrimSuffix(disp, `"`), ".json") {
		t.Errorf("export is not named as JSON: %q", disp)
	}

	doc := decodeJSON(t, w)
	if doc["exported_at"] == nil || doc["exported_at"] == "" {
		t.Error("export has no exported_at")
	}
	instance, _ := doc["instance"].(map[string]interface{})
	if instance == nil || instance["domain"] != "quilt.example" {
		t.Errorf("instance block = %v", doc["instance"])
	}

	profile, _ := doc["user"].(map[string]interface{})
	if profile == nil {
		t.Fatal("export has no user block")
	}
	if profile["email"] != "weaver@example.com" || profile["bio"] != "Sews at night" {
		t.Errorf("profile = %v", profile)
	}
	items, _ := profile["contact_items"].([]interface{})
	if len(items) != 1 {
		t.Fatalf("contact items = %v", profile["contact_items"])
	}
	item, _ := items[0].(map[string]interface{})
	if item["value"] != "+1 717 555 0100" || item["kind"] != "phone" {
		t.Errorf("contact item = %v", item)
	}
	// Who could read it travels with it: an export that listed the number
	// without the rooms would not tell the person what they had disclosed.
	sharedWith, _ := item["shared_with"].([]interface{})
	if len(sharedWith) != 1 {
		t.Fatalf("shared_with = %v", item["shared_with"])
	}
	if got, _ := sharedWith[0].(map[string]interface{}); got["slug"] != "gallery-row" {
		t.Errorf("shared_with = %v", sharedWith[0])
	}

	// The hidden membership is the person's own, so it travels — ADR 012
	// says the visibility flags are theirs.
	memberships := exportSection(t, doc, "memberships")
	if len(memberships) != 2 {
		t.Fatalf("expected 2 memberships, got %d", len(memberships))
	}
	var sawHidden bool
	for _, m := range memberships {
		row := m.(map[string]interface{})
		if row["node_slug"] == "the-selvage" {
			sawHidden = true
			if visible, _ := row["visible"].(float64); visible != 0 {
				t.Errorf("hidden membership exported as visible: %v", row["visible"])
			}
		}
	}
	if !sawHidden {
		t.Error("the hidden membership is missing from the export")
	}

	if n := len(exportSection(t, doc, "proposals_authored")); n != 1 {
		t.Errorf("proposals_authored = %d, want 1", n)
	}
	if n := len(exportSection(t, doc, "votes")); n != 1 {
		t.Errorf("votes = %d, want 1", n)
	}
	if n := len(exportSection(t, doc, "notices")); n != 1 {
		t.Errorf("notices = %d, want 1", n)
	}

	// A section with nothing in it is still an empty array, so a reader
	// never has to tell "no rows" from "key absent".
	for _, key := range []string{"remote_follows", "claims_filed", "notification_preferences"} {
		if _, ok := doc[key].([]interface{}); !ok {
			t.Errorf("%s is %T, want an (empty) array", key, doc[key])
		}
	}

	// Downloading your own record is a self-service action the audit log
	// carries, the way feed_secret.generate is.
	var audited int
	db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'user.export' AND user_id = ?`,
		weaver.ID).Scan(&audited)
	if audited != 1 {
		t.Errorf("audit rows for user.export = %d, want 1", audited)
	}
}

func TestPersonalExport_ExcludesOtherPeoplesData(t *testing.T) {
	db := setupTestDB(t)
	weaver, token := createTestUser(t, db, "weaver", "member")
	stranger, _ := createTestUser(t, db, "stranger", "member")
	if _, err := db.Exec(`UPDATE users SET email = ? WHERE id = ?`,
		"stranger@example.com", stranger.ID); err != nil {
		t.Fatal(err)
	}

	node := createTestNode(t, db, weaver.ID, "Gallery Row", "gallery-row", "open")
	createTestMembership(t, db, weaver.ID, node, "admin", "active")
	strangerMembership := createTestMembership(t, db, stranger.ID, node, "member", "active")
	if _, err := db.Exec(`UPDATE memberships SET visible = 0 WHERE id = ?`, strangerMembership); err != nil {
		t.Fatal(err)
	}

	// The stranger authors a proposal, votes, and posts a notice in the same
	// patch the exporter administers. None of it is the exporter's.
	proposalID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, state)
		 VALUES (?, ?, ?, 'Stranger proposal', '', 'open', 'voting')`,
		proposalID, node, stranger.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'reject')`,
		auth.NewUUIDv7(), proposalID, stranger.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO notices (id, node_id, author_id, title, body) VALUES (?, ?, ?, 'Stranger notice', '')`,
		auth.NewUUIDv7(), node, stranger.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO notifications (id, user_id, type, title) VALUES (?, ?, 'proposal', 'For the stranger')`,
		auth.NewUUIDv7(), stranger.ID); err != nil {
		t.Fatal(err)
	}

	w := requestExport(t, db, token)
	if w.Code != http.StatusOK {
		t.Fatalf("export: got %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()

	for _, needle := range []string{
		"stranger@example.com",
		"Stranger proposal",
		"Stranger notice",
		"For the stranger",
		strangerMembership,
	} {
		if strings.Contains(body, needle) {
			t.Errorf("export leaks another person's data: %q", needle)
		}
	}

	doc := map[string]interface{}{}
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)
	}
	if n := len(exportSection(t, doc, "memberships")); n != 1 {
		t.Errorf("memberships = %d, want only the exporter's 1", n)
	}
	if n := len(exportSection(t, doc, "proposals_authored")); n != 0 {
		t.Errorf("proposals_authored = %d, want 0", n)
	}
	if n := len(exportSection(t, doc, "votes")); n != 0 {
		t.Errorf("votes = %d, want 0", n)
	}
	if n := len(exportSection(t, doc, "notifications")); n != 0 {
		t.Errorf("notifications = %d, want 0", n)
	}
}

// Nothing in the file should help anybody get in. The person's own secrets
// are as absent as everybody else's.
func TestPersonalExport_CarriesNoCredentialMaterial(t *testing.T) {
	db := setupTestDB(t)
	weaver, token := createTestUser(t, db, "weaver", "member")

	if _, err := db.Exec(
		`UPDATE users SET private_key = 'PRIVATE-KEY-MATERIAL', public_key = 'PUBLIC-KEY-MATERIAL',
		 feed_secret_hash = 'FEED-SECRET-HASH', ap_id = 'https://quilt.example/ap/users/weaver'
		 WHERE id = ?`, weaver.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO credentials (id, user_id, credential_id, public_key, sign_count, name)
		 VALUES (?, ?, 'CREDENTIAL-ID', 'CREDENTIAL-PUBLIC-KEY', 0, 'Yubikey')`,
		auth.NewUUIDv7(), weaver.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO recovery_codes (id, user_id, code) VALUES (?, ?, 'RECOVERY-CODE-HASH')`,
		auth.NewUUIDv7(), weaver.ID); err != nil {
		t.Fatal(err)
	}

	w := requestExport(t, db, token)
	if w.Code != http.StatusOK {
		t.Fatalf("export: got %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()

	for _, needle := range []string{
		"PRIVATE-KEY-MATERIAL",
		"PUBLIC-KEY-MATERIAL",
		"FEED-SECRET-HASH",
		"CREDENTIAL-ID",
		"CREDENTIAL-PUBLIC-KEY",
		"RECOVERY-CODE-HASH",
		token, // the session token that fetched it
	} {
		if strings.Contains(body, needle) {
			t.Errorf("export leaks credential material: %q", needle)
		}
	}

	// Not by name either: no session, credential, or recovery block at all.
	doc := decodeJSON(t, w)
	for _, key := range []string{"sessions", "credentials", "passkeys", "recovery_codes", "feed_secret"} {
		if _, present := doc[key]; present {
			t.Errorf("export has a %q section", key)
		}
	}
	profile, _ := doc["user"].(map[string]interface{})
	for _, key := range []string{"private_key", "public_key", "feed_secret_hash"} {
		if _, present := profile[key]; present {
			t.Errorf("profile carries %q", key)
		}
	}
}

// Every section's query binds only the requesting user's id, which is what
// makes "no other person's rows" a property of the shape rather than of each
// query being read carefully.
func TestPersonalExport_SectionsBindOnlyTheCaller(t *testing.T) {
	db := setupTestDB(t)
	weaver, weaverToken := createTestUser(t, db, "weaver", "member")
	bystander, bystanderToken := createTestUser(t, db, "bystander", "member")
	third, _ := createTestUser(t, db, "third", "member")

	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("seed %s: %v", query, err)
		}
	}

	const stamp = "2026-12-11T12:00:00.000Z"

	// Seed a row belonging to bystander in every exported section table (plus
	// contact_items) so dropping WHERE <user_col> = ? from any section query
	// causes weaver's export to carry non-empty data and fail this test.
	nodeID := createTestNode(t, db, bystander.ID, "Bystander Patch", "bystander-patch", "open")
	exec(`UPDATE nodes SET submitted_by = ?, designated_successor_id = ? WHERE id = ?`, bystander.ID, bystander.ID, nodeID)
	createTestMembership(t, db, bystander.ID, nodeID, "admin", "active")

	otherNodeID := createTestNode(t, db, third.ID, "Third Patch", "third-patch", "open")

	// contact_items + contact_item_shares
	ciID := auth.NewUUIDv7()
	exec(`INSERT INTO contact_items (id, user_id, kind, value, position) VALUES (?, ?, 'phone', '+1 717 555 0111', 0)`, ciID, bystander.ID)
	exec(`INSERT INTO contact_item_shares (item_id, node_id) VALUES (?, ?)`, ciID, nodeID)

	// seats_held
	exec(`INSERT INTO seats (id, node_id, holder_id, term_ends_at) VALUES (?, ?, ?, ?)`, auth.NewUUIDv7(), nodeID, bystander.ID, stamp)

	// proposals_authored + proposals_applied
	proposalID := auth.NewUUIDv7()
	exec(`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, applied_by, applied_at)
		VALUES (?, ?, ?, 'Bystander Proposal', 'Body', 'approved', 'in_effect', ?, ?)`,
		proposalID, nodeID, bystander.ID, bystander.ID, stamp)

	// votes
	exec(`INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')`, auth.NewUUIDv7(), proposalID, bystander.ID)

	// election_candidacies + election_ballots
	candID := auth.NewUUIDv7()
	exec(`INSERT INTO election_candidates (id, proposal_id, user_id) VALUES (?, ?, ?)`, candID, proposalID, bystander.ID)
	exec(`INSERT INTO election_ballots (id, proposal_id, voter_id, candidate_id) VALUES (?, ?, ?, ?)`, auth.NewUUIDv7(), proposalID, bystander.ID, candID)

	// proposal_comments + comment_reactions + proposal_revisions
	commentID := auth.NewUUIDv7()
	exec(`INSERT INTO proposal_comments (id, proposal_id, author_id, body) VALUES (?, ?, ?, 'Bystander comment')`, commentID, proposalID, bystander.ID)
	exec(`INSERT INTO comment_reactions (id, comment_id, user_id, emoji) VALUES (?, ?, ?, '👍')`, auth.NewUUIDv7(), commentID, bystander.ID)
	exec(`INSERT INTO proposal_revisions (id, proposal_id, title, body, revision_number, author_id) VALUES (?, ?, 'Rev', 'Body', 1, ?)`, auth.NewUUIDv7(), proposalID, bystander.ID)

	// sense_answers + outcomes_written
	exec(`INSERT INTO sense_answers (id, proposal_id, user_id, answer) VALUES (?, ?, ?, 'good')`, auth.NewUUIDv7(), proposalID, bystander.ID)
	exec(`INSERT INTO proposal_outcomes (id, proposal_id, author_id, body) VALUES (?, ?, ?, 'Bystander outcome')`, auth.NewUUIDv7(), proposalID, bystander.ID)

	// notices + notice_replies + notice_reactions + notice_reply_reactions
	noticeID := auth.NewUUIDv7()
	exec(`INSERT INTO notices (id, node_id, author_id, title, body) VALUES (?, ?, ?, 'Bystander Notice', 'Body')`, noticeID, nodeID, bystander.ID)
	replyID := auth.NewUUIDv7()
	exec(`INSERT INTO notice_replies (id, notice_id, author_id, body) VALUES (?, ?, ?, 'Bystander Reply')`, replyID, noticeID, bystander.ID)
	exec(`INSERT INTO notice_reactions (id, notice_id, user_id, emoji) VALUES (?, ?, ?, '👍')`, auth.NewUUIDv7(), noticeID, bystander.ID)
	exec(`INSERT INTO notice_reply_reactions (id, reply_id, user_id, emoji) VALUES (?, ?, ?, '👍')`, auth.NewUUIDv7(), replyID, bystander.ID)

	// events_created + event_series_created + event_links_requested + events_going
	eventID := auth.NewUUIDv7()
	exec(`INSERT INTO events (id, node_id, created_by, title, starts_at) VALUES (?, ?, ?, 'Bystander Event', ?)`, eventID, nodeID, bystander.ID, stamp)
	seriesID := auth.NewUUIDv7()
	exec(`INSERT INTO event_series (id, node_id, created_by, rule, starts_at, title) VALUES (?, ?, ?, '{"freq":"weekly","interval":1,"weekdays":["mo"]}', ?, 'Bystander Series')`,
		seriesID, nodeID, bystander.ID, stamp)
	// event_series_links_requested
	exec(`INSERT INTO event_series_links (id, series_id, node_id, status, requested_by) VALUES (?, ?, ?, 'pending', ?)`,
		auth.NewUUIDv7(), seriesID, otherNodeID, bystander.ID)
	exec(`INSERT INTO event_links (id, event_id, node_id, status, initiated_by, requested_by) VALUES (?, ?, ?, 'pending', 'owner', ?)`,
		auth.NewUUIDv7(), eventID, otherNodeID, bystander.ID)
	exec(`INSERT INTO event_going (event_id, user_id) VALUES (?, ?)`, eventID, bystander.ID)

	// attestations_recorded + attestations_struck + attestation_names + amendment_attestations_recorded
	attID := auth.NewUUIDv7()
	exec(`INSERT INTO attestations (id, node_id, kind, decided_at, recorded_by, struck_by, struck_at) VALUES (?, ?, 'leadership', ?, ?, ?, ?)`,
		attID, nodeID, stamp, bystander.ID, bystander.ID, stamp)
	exec(`INSERT INTO attestation_names (id, attestation_id, user_id, display_name) VALUES (?, ?, ?, 'Bystander')`, auth.NewUUIDv7(), attID, bystander.ID)
	exec(`INSERT INTO amendment_attestations (id, node_id, target_doc, doc_title, decided_at, adopted_body, recorded_by) VALUES (?, ?, 'charter.md', 'Charter', ?, 'Body', ?)`,
		auth.NewUUIDv7(), nodeID, stamp, bystander.ID)

	// claims_filed
	exec(`INSERT INTO claim_requests (id, node_id, user_id, method) VALUES (?, ?, ?, 'dns')`, auth.NewUUIDv7(), otherNodeID, bystander.ID)

	// event_sources_added + aggregators_added + aggregator_names_ignored + aggregator_programs_credited + aggregator_offers_dismissed
	aggID := auth.NewUUIDv7()
	exec(`INSERT INTO aggregators (id, name, url, added_by) VALUES (?, 'Bystander Agg', 'https://agg.example/feed.ics', ?)`, aggID, bystander.ID)
	exec(`INSERT INTO event_sources (id, node_id, url, added_by) VALUES (?, ?, 'https://src.example/feed.ics', ?)`, auth.NewUUIDv7(), nodeID, bystander.ID)
	exec(`INSERT INTO aggregator_ignored_names (aggregator_id, name_key, ignored_by) VALUES (?, 'ignored', ?)`, aggID, bystander.ID)
	progID := auth.NewUUIDv7()
	exec(`INSERT INTO aggregator_programs (id, aggregator_id, name_key, title_key, display_title, node_id, credited_by) VALUES (?, ?, 'nk', 'tk', 'Prog', ?, ?)`,
		progID, aggID, nodeID, bystander.ID)
	exec(`INSERT INTO aggregator_offer_dismissals (program_id, event_id, dismissed_by) VALUES (?, ?, ?)`, progID, eventID, bystander.ID)

	// notification_preferences + patch_notification_levels + notifications
	exec(`INSERT INTO notification_preferences (id, user_id, notification_type, channel, enabled) VALUES (?, ?, 'proposal.created', 'in_app', 1)`, auth.NewUUIDv7(), bystander.ID)
	exec(`INSERT INTO patch_notification_levels (id, user_id, node_id, level) VALUES (?, ?, ?, 'important')`, auth.NewUUIDv7(), bystander.ID, nodeID)
	exec(`INSERT INTO notifications (id, user_id, type, title) VALUES (?, ?, 'proposal.created', 'Bystander Notif')`, auth.NewUUIDv7(), bystander.ID)

	// help_kinds_coordinated + help_areas_coordinated
	helpKindID, helpAreaID := auth.NewUUIDv7(), auth.NewUUIDv7()
	exec(`INSERT INTO help_areas (id, node_id, name, created_at, updated_at) VALUES (?, ?, 'Southeast', ?, ?)`, helpAreaID, nodeID, stamp, stamp)
	exec(`INSERT INTO help_kinds (id, node_id, name, created_at, updated_at) VALUES (?, ?, 'Snow', ?, ?)`, helpKindID, nodeID, stamp, stamp)
	exec(`INSERT INTO help_kind_coordinators (kind_id, user_id, all_areas, granted_by, granted_at) VALUES (?, ?, 0, ?, ?)`, helpKindID, bystander.ID, third.ID, stamp)
	exec(`INSERT INTO help_coordinator_areas (kind_id, user_id, area_id) VALUES (?, ?, ?)`, helpKindID, bystander.ID, helpAreaID)

	// help_volunteering + help_volunteer_areas + help_volunteer_answers
	helpVolunteerID := auth.NewUUIDv7()
	exec(`INSERT INTO help_volunteers (id, kind_id, user_id) VALUES (?, ?, ?)`, helpVolunteerID, helpKindID, bystander.ID)
	exec(`INSERT INTO help_volunteer_areas (id, volunteer_id, area_id, status, asked_at) VALUES (?, ?, ?, 'pending', ?)`, auth.NewUUIDv7(), helpVolunteerID, helpAreaID, stamp)
	exec(`INSERT INTO help_volunteer_answers (id, volunteer_id, prompt, answer) VALUES (?, ?, 'Shovel?', 'Two')`, auth.NewUUIDv7(), helpVolunteerID)
	// help_volunteer_declines
	exec(`INSERT INTO help_volunteer_declines (kind_id, user_id, area_key, declined_at, declined_by) VALUES (?, ?, ?, ?, ?)`, helpKindID, bystander.ID, helpAreaID, stamp, third.ID)

	// help_requests_asked + help_requests_helped
	helpRecipientID, helpRequestID := auth.NewUUIDv7(), auth.NewUUIDv7()
	exec(`INSERT INTO help_recipients (id, node_id, user_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`, helpRecipientID, nodeID, bystander.ID, stamp, stamp)
	exec(`INSERT INTO help_requests (id, node_id, kind_id, recipient_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, helpRequestID, nodeID, helpKindID, helpRecipientID, stamp, stamp)
	exec(`INSERT INTO help_request_helpers (request_id, user_id, assigned_at) VALUES (?, ?, ?)`, helpRequestID, bystander.ID, stamp)

	// connected_quilts + remote_follows
	exec(`INSERT INTO user_quilts (id, user_id, url, name) VALUES (?, ?, 'https://other.example', 'Other Quilt')`, auth.NewUUIDv7(), bystander.ID)
	exec(`INSERT INTO remote_follows (id, user_id, quilt_url, node_ap_id, node_slug, node_name) VALUES (?, ?, 'https://other.example', 'https://other.example/ap/nodes/1', 'remote', 'Remote')`,
		auth.NewUUIDv7(), bystander.ID)

	// mentions_of_you + blocked_people + muted_event_patches + reports_filed + label_messages_sent + steward_listing + activity_log
	exec(`INSERT INTO mentions (id, notice_id, slot, user_id) VALUES (?, ?, 0, ?)`, auth.NewUUIDv7(), noticeID, bystander.ID)
	exec(`INSERT INTO blocked_people (blocker_id, blocked_id) VALUES (?, ?)`, bystander.ID, third.ID)
	exec(`INSERT INTO muted_event_patches (user_id, node_id) VALUES (?, ?)`, bystander.ID, nodeID)
	exec(`INSERT INTO content_reports (id, reporter_id, entity_type, entity_id, reason, node_id) VALUES (?, ?, 'notice', ?, 'spam', ?)`, auth.NewUUIDv7(), bystander.ID, noticeID, nodeID)
	exec(`INSERT INTO label_messages (id, sender_id, topic, body) VALUES (?, ?, 'other', 'Bystander msg')`, auth.NewUUIDv7(), bystander.ID)
	exec(`INSERT INTO label_stewards (id, user_id, blurb) VALUES (?, ?, 'Bystander steward')`, auth.NewUUIDv7(), bystander.ID)
	exec(`INSERT INTO audit_log (id, user_id, action, entity_type, entity_id) VALUES (?, ?, 'test.action', 'user', ?)`, auth.NewUUIDv7(), bystander.ID, bystander.ID)

	// First request weaver's export (before any weaver audit rows exist): every
	// exported section array must be empty, even though bystander owns rows in
	// every section table.
	w := requestExport(t, db, weaverToken)
	if w.Code != http.StatusOK {
		t.Fatalf("weaver export: got %d: %s", w.Code, w.Body.String())
	}
	weaverDoc := decodeJSON(t, w)

	// Sanity: the document is not silently empty of sections, and EVERY section
	// array in weaver's export has length 0.
	arrays := 0
	for k, v := range weaverDoc {
		if items, ok := v.([]interface{}); ok {
			arrays++
			if len(items) != 0 {
				t.Errorf("weaver export section %q leaked %d row(s): %v", k, len(items), items)
			}
		}
	}
	if arrays < 20 {
		t.Errorf("export has %d sections, expected the full survey", arrays)
	}
	weaverProfile := weaverDoc["user"].(map[string]interface{})
	if weaverProfile["id"] != weaver.ID {
		t.Error("export describes somebody other than the caller")
	}
	if items, _ := weaverProfile["contact_items"].([]interface{}); len(items) != 0 {
		t.Errorf("weaver export leaked %d contact_items: %v", len(items), items)
	}

	// Control: bystander's own export sees at least 1 row in every section array,
	// proving our fixture populated every section rather than failing a JOIN.
	bw := requestExport(t, db, bystanderToken)
	if bw.Code != http.StatusOK {
		t.Fatalf("bystander export: got %d: %s", bw.Code, bw.Body.String())
	}
	bystanderDoc := decodeJSON(t, bw)
	for k, v := range bystanderDoc {
		if items, ok := v.([]interface{}); ok {
			if len(items) == 0 {
				t.Errorf("bystander export section %q was empty — fixture did not populate this section", k)
			}
		}
	}
}
