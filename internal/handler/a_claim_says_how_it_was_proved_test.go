package handler_test

// What the instance admins are told about a claim, and what the audit log
// keeps. A claim can approve itself four ways and through an intro's link,
// and an admin who heard "New claim request" and then "has been claimed"
// could not tell from either whether anybody had reviewed it.

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

func withClaimNotifier(t *testing.T, db *database.DB) {
	t.Helper()
	handler.SetNotifier(notifications.NewNotifier(db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
}

// adminBell reads the one notification of a type an admin holds for a claim.
// Delivery runs in a goroutine, so it waits for the row; want=false waits the
// short while countNotifications does before declaring a row absent.
func adminBell(t *testing.T, db *database.DB, userID, typ string) (title, body string, ok bool) {
	t.Helper()
	countNotifications(t, db, userID, notifications.NotificationType(typ), 1)
	err := db.QueryRow(`SELECT title, COALESCE(body,'') FROM notifications WHERE user_id = ? AND type = ?`, userID, typ).Scan(&title, &body)
	return title, body, err == nil
}

// claimAudit reads the metadata of the one audit entry an action wrote for a
// claim, and the IP it recorded.
func claimAudit(t *testing.T, db *database.DB, action, claimID string) (map[string]any, string) {
	t.Helper()
	rows, err := db.Query(`SELECT metadata, COALESCE(ip_address,'') FROM audit_log WHERE action = ?`, action)
	if err != nil {
		t.Fatalf("audit query: %v", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var raw, ip string
		if err := rows.Scan(&raw, &ip); err != nil {
			t.Fatalf("audit scan: %v", err)
		}
		var meta map[string]any
		if err := json.Unmarshal([]byte(raw), &meta); err != nil {
			t.Fatalf("%s metadata is not JSON: %q", action, raw)
		}
		if meta["claim_id"] == claimID {
			return meta, ip
		}
	}
	t.Fatalf("no %s audit entry for claim %s", action, claimID)
	return nil, ""
}

func TestASelfVerifyingClaimSaysSoAndSaysWhenItApproved(t *testing.T) {
	db := setupTestDB(t)
	withClaimNotifier(t, db)
	cfg := claimCfg(false)
	owner, _ := createTestUser(t, db, "owner", "member")
	_, aliceToken := createTestUser(t, db, "alice", "member")
	steward, _ := createTestUser(t, db, "steward", "admin")

	nodeID := createTestNode(t, db, owner.ID, "DNS Venue", "dns-venue", "open")
	makeClaimable(t, db, nodeID, "dnsvenue.example")

	resp, code := openClaim(t, db, cfg, aliceToken, "dns-venue", map[string]any{"method": "dns"})
	if code != http.StatusCreated {
		t.Fatalf("open dns claim: %d", code)
	}
	claimID := resp["id"].(string)

	title, body, ok := adminBell(t, db, steward.ID, "admin.claim_request")
	if !ok {
		t.Fatal("the stewards were not told a claim was opened")
	}
	if title != "Claim started: DNS Venue" {
		t.Errorf("opened title = %q", title)
	}
	if !strings.Contains(body, "DNS record on dnsvenue.example") || !strings.Contains(body, "nothing for you to review") {
		t.Errorf("opened body does not say how it is proved or that nothing waits on them: %q", body)
	}

	meta, _ := claimAudit(t, db, "node.claim_requested", claimID)
	if meta["method"] != "dns" || meta["verification_domain"] != "dnsvenue.example" {
		t.Errorf("claim_requested metadata = %v", meta)
	}

	orig := handler.ClaimLookupTXT
	t.Cleanup(func() { handler.ClaimLookupTXT = orig })
	record := resp["record_value"].(string)
	handler.ClaimLookupTXT = func(string) ([]string, error) { return []string{record}, nil }
	r := authedRequest("POST", "/api/v1/claims/"+claimID+"/verify", nil, aliceToken)
	r.RemoteAddr = "203.0.113.9:4000"
	w := serveMux(t, db, "POST", "/api/v1/claims/{id}/verify", handler.VerifyClaim(db), r)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"verified":true`) {
		t.Fatalf("verify: %d %s", w.Code, w.Body.String())
	}

	meta, ip := claimAudit(t, db, "node.claim_approved", claimID)
	if meta["approval"] != "self_verified" || meta["method"] != "dns" {
		t.Errorf("claim_approved metadata = %v, want self_verified by dns", meta)
	}
	if _, named := meta["claimant_id"]; named {
		t.Errorf("the claimant acted, so the entry's actor already names them: %v", meta)
	}
	// The IP used to be written into the metadata column and the IP column
	// left empty.
	if !strings.HasPrefix(ip, "203.0.113.9") {
		t.Errorf("claim_approved ip = %q", ip)
	}

	title, body, ok = adminBell(t, db, steward.ID, "admin.claim_verified")
	if !ok {
		t.Fatal("the stewards were not told the claim approved itself")
	}
	if title != "Claim approved: DNS Venue" || !strings.Contains(body, "no review was needed") {
		t.Errorf("verified bell = %q / %q", title, body)
	}
}

func TestAClaimForReviewWaitsAndTheLogNamesWhoseItWas(t *testing.T) {
	db := setupTestDB(t)
	withClaimNotifier(t, db)
	cfg := claimCfg(false)
	owner, _ := createTestUser(t, db, "owner", "member")
	alice, aliceToken := createTestUser(t, db, "alice", "member")
	steward, adminToken := createTestUser(t, db, "steward", "admin")

	nodeID := createTestNode(t, db, owner.ID, "Review Venue", "review-venue", "open")
	makeClaimable(t, db, nodeID, "")

	resp, _ := openClaim(t, db, cfg, aliceToken, "review-venue", map[string]any{"method": "admin", "evidence": "I book every show"})
	rejected := resp["id"].(string)
	if title, body, _ := adminBell(t, db, steward.ID, "admin.claim_request"); title != "Claim waiting for your review: Review Venue" ||
		!strings.Contains(body, "Nothing happens until someone reviews it") {
		t.Errorf("review bell = %q / %q", title, body)
	}

	r := authedRequest("PATCH", "/api/v1/admin/claims/"+rejected, map[string]any{"action": "reject", "note": "not enough"}, adminToken)
	serveAdminMux(t, db, "PATCH", "/api/v1/admin/claims/{id}", handler.ReviewClaim(db), r)
	meta, _ := claimAudit(t, db, "node.claim_rejected", rejected)
	if meta["method"] != "admin" || meta["claimant_id"] != alice.ID || meta["has_note"] != true {
		t.Errorf("claim_rejected metadata = %v", meta)
	}

	approved := approveAdminClaim(t, db, cfg, "review-venue", aliceToken, adminToken)
	meta, _ = claimAudit(t, db, "node.claim_approved", approved)
	if meta["approval"] != "admin_review" || meta["claimant_id"] != alice.ID {
		t.Errorf("claim_approved metadata = %v, want admin_review naming alice", meta)
	}
	// An admin decided it, so there is no "it approved itself" bell.
	if countNotifications(t, db, steward.ID, notifications.AdminClaimVerified, 0) != 0 {
		t.Error("a reviewed claim rang the self-verified bell")
	}

	r = authedRequest("POST", "/api/v1/claims/"+approved+"/setup", nil, aliceToken)
	serveMux(t, db, "POST", "/api/v1/claims/{id}/setup", handler.SetupClaim(db), r)
	if meta, _ := claimAudit(t, db, "node.claimed", approved); meta["method"] != "admin" {
		t.Errorf("node.claimed metadata = %v", meta)
	}
}

func TestAnIntroLinkClaimIsLoggedAsOne(t *testing.T) {
	db := setupTestDB(t)
	withClaimNotifier(t, db)
	cfg := claimCfg(true)
	owner, _ := createTestUser(t, db, "owner", "member")
	_, aliceToken := createTestUser(t, db, "alice", "member")
	steward, _ := createTestUser(t, db, "steward", "admin")

	nodeID := createTestNode(t, db, owner.ID, "Improv Players", "improv-players", "open")
	makeClaimable(t, db, nodeID, "improv.example")
	if _, err := db.Exec(
		`INSERT INTO intro_sends (id, node_id, email, sent_by, situation, delivery, subject, body, claim_token, claim_token_expires_at)
		 VALUES ('intro-1', ?, 'hello@improv.example', ?, 'none', 'smtp', 's', 'b', 'tok123', ?)`,
		nodeID, steward.ID, clock.Format(time.Now().Add(24*time.Hour)),
	); err != nil {
		t.Fatalf("seed intro: %v", err)
	}

	resp, code := openClaim(t, db, cfg, aliceToken, "improv-players", map[string]any{"intro_token": "tok123"})
	if code != http.StatusCreated {
		t.Fatalf("intro claim: %d %v", code, resp)
	}
	claimID := resp["id"].(string)

	meta, _ := claimAudit(t, db, "node.claim_requested", claimID)
	if meta["method"] != "intro" || meta["email_domain"] != "improv.example" {
		t.Errorf("claim_requested metadata = %v, want method intro at improv.example", meta)
	}
	if strings.Contains(mustJSON(meta), "hello@") {
		t.Errorf("the audit log carries the claim's address, not just its domain: %v", meta)
	}
	meta, _ = claimAudit(t, db, "node.claim_approved", claimID)
	if meta["approval"] != "self_verified" || meta["method"] != "intro" {
		t.Errorf("claim_approved metadata = %v", meta)
	}

	title, body, ok := adminBell(t, db, steward.ID, "admin.claim_verified")
	if !ok {
		t.Fatal("an intro-link claim told the stewards nothing")
	}
	if title != "Claim approved: Improv Players" || !strings.Contains(body, "through the intro link sent to @improv.example") {
		t.Errorf("intro bell = %q / %q", title, body)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
