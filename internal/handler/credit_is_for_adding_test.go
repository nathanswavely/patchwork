package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// Credit is for adding, never for owning
// (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md).

func creditExec(t *testing.T, db *database.DB, q string, args ...interface{}) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// creditScan runs a one-row query and fails the test if it cannot.
func creditScan(t *testing.T, db *database.DB, q string, args []interface{}, dest ...interface{}) {
	t.Helper()
	if err := db.QueryRow(q, args...).Scan(dest...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// addedBy marks userID as the person who added nodeID.
func addedBy(t *testing.T, db *database.DB, nodeID, userID string) {
	t.Helper()
	creditExec(t, db, `UPDATE nodes SET submitted_by = ?, submission_source = 'community' WHERE id = ?`, userID, nodeID)
}

func creditOn(t *testing.T, db *database.DB, userID string) {
	t.Helper()
	creditExec(t, db, `UPDATE users SET credit_added_patches = 1 WHERE id = ?`, userID)
}

func creditNodeAs(t *testing.T, db *database.DB, slug, token string) map[string]interface{} {
	t.Helper()
	r := authedRequest("GET", "/api/v1/nodes/"+slug, nil, token)
	w := serveOptionalMux(t, db, "GET", "/api/v1/nodes/{slug}", handler.GetNode(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("GET node %s: got %d %s", slug, w.Code, w.Body.String())
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode node: %v", err)
	}
	return resp
}

func TestAddedByOnThePatchPage(t *testing.T) {
	db := setupTestDB(t)
	adder, _ := createTestUser(t, db, "sam", "member")
	owner, ownerToken := createTestUser(t, db, "venueowner", "member")
	_, outsiderToken := createTestUser(t, db, "passerby", "member")
	member, memberToken := createTestUser(t, db, "regular", "member")
	_, stewardToken := createTestUser(t, db, "steward", "admin")

	listing := createTestNode(t, db, owner.ID, "The Listing", "the-listing", "open")
	makeClaimable(t, db, listing, "")
	addedBy(t, db, listing, adder.ID)

	claimed := createTestNode(t, db, owner.ID, "The Claimed", "the-claimed", "open")
	createTestMembership(t, db, owner.ID, claimed, "admin", "active")
	addedBy(t, db, claimed, adder.ID)
	createTestMembership(t, db, member.ID, claimed, "member", "active")

	// Switch off: nobody reads it anywhere, the patch's own admin included.
	if _, ok := creditNodeAs(t, db, "the-listing", "")["added_by"]; ok {
		t.Error("switch off: an unclaimed listing named its adder")
	}
	resp := creditNodeAs(t, db, "the-claimed", ownerToken)
	if _, ok := resp["added_by"]; ok {
		t.Error("switch off: the owner read added_by")
	}
	if _, ok := resp["added_by_hidden"]; ok {
		t.Error("switch off: added_by_hidden sent without anybody to hide")
	}

	creditOn(t, db, adder.ID)

	// On, unclaimed, anonymous: named.
	resp = creditNodeAs(t, db, "the-listing", "")
	ab, ok := resp["added_by"].(map[string]interface{})
	if !ok {
		t.Fatalf("switch on: an unclaimed listing did not name its adder: %v", resp)
	}
	if ab["username"] != "sam" || ab["display_name"] != "sam" {
		t.Errorf("added_by = %v", ab)
	}
	if _, ok := ab["avatar_url"]; !ok {
		t.Error("added_by carries no avatar_url key")
	}
	if _, ok := resp["added_by_hidden"]; ok {
		t.Error("an anonymous reader was sent added_by_hidden")
	}

	// Active, outsider / member / instance admin with no role: the page is
	// the owner's now.
	for name, tok := range map[string]string{"anonymous": "", "outsider": outsiderToken, "member": memberToken, "instance admin": stewardToken} {
		resp := creditNodeAs(t, db, "the-claimed", tok)
		if _, ok := resp["added_by"]; ok {
			t.Errorf("active patch: %s read added_by", name)
		}
		if _, ok := resp["added_by_hidden"]; ok {
			t.Errorf("active patch: %s read added_by_hidden", name)
		}
	}

	// Active, the patch's admin: both keys, so the setting can say who.
	resp = creditNodeAs(t, db, "the-claimed", ownerToken)
	if ab, ok := resp["added_by"].(map[string]interface{}); !ok || ab["username"] != "sam" {
		t.Errorf("patch admin: added_by = %v", resp["added_by"])
	}
	if hidden, ok := resp["added_by_hidden"].(bool); !ok || hidden {
		t.Errorf("patch admin: added_by_hidden = %v", resp["added_by_hidden"])
	}
	creditExec(t, db, `UPDATE nodes SET added_by_hidden = 1 WHERE id = ?`, claimed)
	resp = creditNodeAs(t, db, "the-claimed", ownerToken)
	if hidden, _ := resp["added_by_hidden"].(bool); !hidden {
		t.Error("patch admin: a hidden credit read back as shown")
	}
	if _, ok := resp["added_by"]; !ok {
		t.Error("patch admin: hiding the credit took away the name the setting is about")
	}

	// Suspended adder: gone.
	creditExec(t, db, `UPDATE users SET suspended_at = '2026-12-01T00:00:00Z' WHERE id = ?`, adder.ID)
	if _, ok := creditNodeAs(t, db, "the-listing", "")["added_by"]; ok {
		t.Error("a suspended adder was named")
	}
	creditExec(t, db, `UPDATE users SET suspended_at = NULL WHERE id = ?`, adder.ID)

	// Deleted adder: gone, even if the column somehow survived the tombstone.
	creditExec(t, db, `UPDATE users SET deleted_at = '2026-12-01T00:00:00Z' WHERE id = ?`, adder.ID)
	if _, ok := creditNodeAs(t, db, "the-listing", "")["added_by"]; ok {
		t.Error("a deleted adder was named")
	}
	if _, ok := creditNodeAs(t, db, "the-claimed", ownerToken)["added_by"]; ok {
		t.Error("a deleted adder was named to the patch admin")
	}
}

func getProfileAddedPatches(t *testing.T, db *database.DB, username string) []map[string]interface{} {
	t.Helper()
	r := authedRequest("GET", "/api/v1/users/"+username, nil, "")
	w := serveOptionalMux(t, db, "GET", "/api/v1/users/{username}", handler.GetUserProfile(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("profile: got %d %s", w.Code, w.Body.String())
	}
	var resp map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode profile: %v", err)
	}
	raw, ok := resp["added_patches"]
	if !ok {
		t.Fatal("profile carries no added_patches key")
	}
	var list []map[string]interface{}
	if err := json.Unmarshal(raw, &list); err != nil || list == nil {
		t.Fatalf("added_patches is not an array: %s", raw)
	}
	return list
}

func TestAProfileListsWhatItsPersonAdded(t *testing.T) {
	db := setupTestDB(t)
	adder, _ := createTestUser(t, db, "sam", "member")
	owner, _ := createTestUser(t, db, "venueowner", "member")

	mk := func(name, slug, created string) string {
		id := createTestNode(t, db, owner.ID, name, slug, "open")
		addedBy(t, db, id, adder.ID)
		creditExec(t, db, `UPDATE nodes SET created_at = ? WHERE id = ?`, created, id)
		return id
	}
	unclaimed := mk("First Listing", "first-listing", "2026-01-01T00:00:00Z")
	makeClaimable(t, db, unclaimed, "")
	mk("Second Claimed", "second-claimed", "2026-02-01T00:00:00Z")
	hidden := mk("Owner Hid It", "owner-hid-it", "2026-03-01T00:00:00Z")
	creditExec(t, db, `UPDATE nodes SET added_by_hidden = 1 WHERE id = ?`, hidden)
	private := mk("Private One", "private-one", "2026-04-01T00:00:00Z")
	creditExec(t, db, `UPDATE nodes SET visibility = 'private' WHERE id = ?`, private)
	removed := mk("Removed One", "removed-one", "2026-05-01T00:00:00Z")
	creditExec(t, db, `UPDATE nodes SET removed_at = '2026-06-01T00:00:00Z' WHERE id = ?`, removed)
	pending := mk("Pending One", "pending-one", "2026-06-01T00:00:00Z")
	creditExec(t, db, `UPDATE nodes SET status = 'pending_review' WHERE id = ?`, pending)
	// Somebody else's patch never lands on this list.
	other := createTestNode(t, db, owner.ID, "Not Theirs", "not-theirs", "open")
	addedBy(t, db, other, owner.ID)

	if list := getProfileAddedPatches(t, db, "sam"); len(list) != 0 {
		t.Errorf("switch off: profile listed %v", list)
	}

	creditOn(t, db, adder.ID)
	list := getProfileAddedPatches(t, db, "sam")
	if len(list) != 2 {
		t.Fatalf("switch on: got %d patches %v, want the unclaimed and the claimed one", len(list), list)
	}
	if list[0]["slug"] != "first-listing" || list[0]["status"] != "unclaimed" || list[0]["name"] != "First Listing" {
		t.Errorf("first entry = %v", list[0])
	}
	if list[1]["slug"] != "second-claimed" || list[1]["status"] != "active" {
		t.Errorf("second entry = %v", list[1])
	}
	for _, p := range list {
		if len(p) != 3 {
			t.Errorf("entry carries more than slug, name, status: %v", p)
		}
	}
}

func TestAddedByHiddenRoundTrip(t *testing.T) {
	db := setupTestDB(t)
	adder, _ := createTestUser(t, db, "sam", "member")
	owner, ownerToken := createTestUser(t, db, "venueowner", "member")
	nodeID := createTestNode(t, db, owner.ID, "The Claimed", "the-claimed", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")
	addedBy(t, db, nodeID, adder.ID)

	patch := func(body map[string]interface{}) *httptest.ResponseRecorder {
		r := authedRequest("PATCH", "/api/v1/nodes/the-claimed", body, ownerToken)
		return serveMux(t, db, "PATCH", "/api/v1/nodes/{slug}", handler.UpdateNode(db), r)
	}
	stored := func() int {
		var v int
		creditScan(t, db, `SELECT added_by_hidden FROM nodes WHERE id = ?`, []interface{}{nodeID}, &v)
		return v
	}
	audits := func() int {
		var n int
		creditScan(t, db, `SELECT COUNT(*) FROM audit_log WHERE action = 'node.added_by_hidden_set' AND entity_id = ?`, []interface{}{nodeID}, &n)
		return n
	}

	if w := patch(map[string]interface{}{"added_by_hidden": true}); w.Code != http.StatusOK {
		t.Fatalf("hide: got %d %s", w.Code, w.Body.String())
	}
	if stored() != 1 {
		t.Fatal("added_by_hidden did not store")
	}
	if audits() != 1 {
		t.Errorf("hiding wrote %d audit lines, want 1", audits())
	}

	// The settings form spreads the node back: a PATCH without the field
	// must leave it alone.
	if w := patch(map[string]interface{}{"description": "Still here"}); w.Code != http.StatusOK {
		t.Fatalf("unrelated edit: got %d %s", w.Code, w.Body.String())
	}
	if stored() != 1 {
		t.Error("an edit that omitted added_by_hidden reset it")
	}

	// Same value again is not a change.
	patch(map[string]interface{}{"added_by_hidden": true})
	if audits() != 1 {
		t.Errorf("an unchanged value was audited as a change (%d lines)", audits())
	}

	if w := patch(map[string]interface{}{"added_by_hidden": "yes"}); w.Code != http.StatusBadRequest {
		t.Errorf("a non-bool: got %d, want 400", w.Code)
	}

	if w := patch(map[string]interface{}{"added_by_hidden": false}); w.Code != http.StatusOK {
		t.Fatalf("show: got %d %s", w.Code, w.Body.String())
	}
	if stored() != 0 {
		t.Error("added_by_hidden did not clear")
	}
	if resp := creditNodeAs(t, db, "the-claimed", ownerToken); resp["added_by_hidden"] != nil {
		// Switch is off, so neither key is sent; turn it on and read back.
		t.Errorf("switch off but added_by_hidden sent: %v", resp["added_by_hidden"])
	}
	creditOn(t, db, adder.ID)
	if hidden, ok := creditNodeAs(t, db, "the-claimed", ownerToken)["added_by_hidden"].(bool); !ok || hidden {
		t.Errorf("read back added_by_hidden = %v, %v", hidden, ok)
	}
}

func TestTheAdderHearsTheOwnerCame(t *testing.T) {
	setup := func(t *testing.T) (*database.DB, string) {
		db := setupTestDB(t)
		handler.SetNotifier(notifications.NewNotifier(db))
		t.Cleanup(func() { handler.SetNotifier(nil) })
		oldDir := governance.GetDataDir()
		governance.SetDataDir(t.TempDir())
		t.Cleanup(func() { governance.SetDataDir(oldDir) })
		owner, _ := createTestUser(t, db, "systemish", "member")
		nodeID := createTestNode(t, db, owner.ID, "Corner Venue", "corner-venue", "open")
		makeClaimable(t, db, nodeID, "")
		return db, nodeID
	}
	runSetup := func(t *testing.T, db *database.DB, claimantToken string) {
		_, adminToken := createTestUser(t, db, "siteadmin", "admin")
		claimID := approveAdminClaim(t, db, claimCfg(false), "corner-venue", claimantToken, adminToken)
		r := authedRequest("POST", "/api/v1/claims/"+claimID+"/setup", nil, claimantToken)
		w := serveMux(t, db, "POST", "/api/v1/claims/{id}/setup", handler.SetupClaim(db), r)
		if w.Code != http.StatusOK {
			t.Fatalf("setup: got %d %s", w.Code, w.Body.String())
		}
	}

	t.Run("sent, whatever the switch says", func(t *testing.T) {
		db, nodeID := setup(t)
		adder, _ := createTestUser(t, db, "sam", "member")
		addedBy(t, db, nodeID, adder.ID)
		_, claimantToken := createTestUser(t, db, "realowner", "member")
		runSetup(t, db, claimantToken)

		body := notificationBody(t, db, adder.ID, notifications.SubmissionClaimed)
		if body != "You added it to the quilt. The people who run it have it now." {
			t.Errorf("body = %q", body)
		}
		var title, link string
		creditScan(t, db, `SELECT title, link FROM notifications WHERE user_id = ? AND type = ?`,
			[]interface{}{adder.ID, string(notifications.SubmissionClaimed)}, &title, &link)
		if title != "Corner Venue has been claimed" {
			t.Errorf("title = %q", title)
		}
		if link != "/patches/corner-venue" {
			t.Errorf("link = %q", link)
		}
	})

	t.Run("not sent when the claimant is the adder", func(t *testing.T) {
		db, nodeID := setup(t)
		adder, adderToken := createTestUser(t, db, "sam", "member")
		addedBy(t, db, nodeID, adder.ID)
		runSetup(t, db, adderToken)
		if n := countNotifications(t, db, adder.ID, notifications.SubmissionClaimed, 0); n != 0 {
			t.Errorf("the adder who claimed their own listing got %d claimed notices", n)
		}
	})

	t.Run("not sent to a deleted account", func(t *testing.T) {
		db, nodeID := setup(t)
		adder, _ := createTestUser(t, db, "sam", "member")
		addedBy(t, db, nodeID, adder.ID)
		creditExec(t, db, `UPDATE users SET deleted_at = '2026-12-01T00:00:00Z' WHERE id = ?`, adder.ID)
		_, claimantToken := createTestUser(t, db, "realowner", "member")
		runSetup(t, db, claimantToken)
		if n := countNotifications(t, db, adder.ID, notifications.SubmissionClaimed, 0); n != 0 {
			t.Errorf("a tombstone got %d claimed notices", n)
		}
	})
}

func TestTheReviewerSeesTheSuggestersRecord(t *testing.T) {
	db := setupTestDB(t)
	_, adminToken := createTestUser(t, db, "siteadmin", "admin")
	sam, _ := createTestUser(t, db, "sam", "member")
	newcomer, _ := createTestUser(t, db, "newcomer", "member")
	owner, _ := createTestUser(t, db, "venueowner", "member")
	creditExec(t, db, `UPDATE users SET trusted_contributor = 1 WHERE id = ?`, sam.ID)

	mk := func(slug, by, status string) string {
		id := createTestNode(t, db, owner.ID, slug, slug, "open")
		addedBy(t, db, id, by)
		creditExec(t, db, `UPDATE nodes SET status = ? WHERE id = ?`, status, id)
		return id
	}
	mk("sam-unclaimed", sam.ID, "unclaimed")
	mk("sam-active", sam.ID, "active")
	mk("sam-rejected", sam.ID, "rejected")
	gone := mk("sam-removed", sam.ID, "active")
	creditExec(t, db, `UPDATE nodes SET removed_at = '2026-06-01T00:00:00Z' WHERE id = ?`, gone)
	mk("sam-pending", sam.ID, "pending_review")
	mk("newcomer-pending", newcomer.ID, "pending_review")

	r := authedRequest("GET", "/api/v1/admin/submissions", nil, adminToken)
	w := serveAdminMux(t, db, "GET", "/api/v1/admin/submissions", handler.ListSubmissions(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("queue: got %d %s", w.Code, w.Body.String())
	}
	var resp struct {
		Items []map[string]interface{} `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v %s", err, w.Body.String())
	}
	seen := map[string]map[string]interface{}{}
	for _, it := range resp.Items {
		seen[it["slug"].(string)] = it
	}
	if it := seen["sam-pending"]; it == nil {
		t.Fatalf("sam's suggestion missing from the queue: %s", w.Body.String())
	} else {
		if it["submitter_added_count"] != float64(2) {
			t.Errorf("sam: submitter_added_count = %v, want 2", it["submitter_added_count"])
		}
		if it["submitter_trusted"] != true {
			t.Errorf("sam: submitter_trusted = %v", it["submitter_trusted"])
		}
	}
	if it := seen["newcomer-pending"]; it == nil {
		t.Fatal("newcomer's suggestion missing from the queue")
	} else {
		if it["submitter_added_count"] != float64(0) {
			t.Errorf("newcomer: submitter_added_count = %v, want 0", it["submitter_added_count"])
		}
		if it["submitter_trusted"] != false {
			t.Errorf("newcomer: submitter_trusted = %v", it["submitter_trusted"])
		}
	}
}

func TestCreditSwitchRoundTripsThroughAuthMe(t *testing.T) {
	db := setupTestDB(t)
	user, token := createTestUser(t, db, "sam", "member")

	read := func() map[string]interface{} {
		r := authedRequest("GET", "/api/v1/auth/me", nil, token)
		w := serveMux(t, db, "GET", "/api/v1/auth/me", handler.Me(db), r)
		var resp map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode me: %v", err)
		}
		return resp
	}
	if v, ok := read()["credit_added_patches"].(bool); !ok || v {
		t.Fatalf("default credit_added_patches = %v (present %v), want false", v, ok)
	}

	r := authedRequest("PATCH", "/api/v1/auth/me", map[string]interface{}{"credit_added_patches": true}, token)
	w := serveMux(t, db, "PATCH", "/api/v1/auth/me", handler.UpdateMe(db), r)
	if w.Code != http.StatusOK || !bodyContains(w.Body.Bytes(), `"credit_added_patches":true`) {
		t.Fatalf("PATCH: got %d %s", w.Code, w.Body.String())
	}
	if v, _ := read()["credit_added_patches"].(bool); !v {
		t.Error("GET did not read the switch back on")
	}

	// An unrelated edit leaves it alone.
	r = authedRequest("PATCH", "/api/v1/auth/me", map[string]interface{}{"bio": "hello"}, token)
	serveMux(t, db, "PATCH", "/api/v1/auth/me", handler.UpdateMe(db), r)
	var stored int
	creditScan(t, db, `SELECT credit_added_patches FROM users WHERE id = ?`, []interface{}{user.ID}, &stored)
	if stored != 1 {
		t.Error("an edit that omitted credit_added_patches reset it")
	}

	r = authedRequest("PATCH", "/api/v1/auth/me", map[string]interface{}{"credit_added_patches": false}, token)
	serveMux(t, db, "PATCH", "/api/v1/auth/me", handler.UpdateMe(db), r)
	if v, _ := read()["credit_added_patches"].(bool); v {
		t.Error("the switch did not turn off")
	}
}

// The switch is the person's: it is in their export, and it goes with the
// rest of their identity when they delete the account, so their credit
// disappears everywhere at once.
func TestCreditSwitchIsExportedAndErased(t *testing.T) {
	db := setupTestDB(t)
	user, token := createTestUser(t, db, "sam", "member")
	creditOn(t, db, user.ID)

	w := requestExport(t, db, token)
	if w.Code != http.StatusOK {
		t.Fatalf("export: got %d %s", w.Code, w.Body.String())
	}
	profile, _ := decodeJSON(t, w)["user"].(map[string]interface{})
	if v, ok := profile["credit_added_patches"].(bool); !ok || !v {
		t.Errorf("export user.credit_added_patches = %v (%T)", profile["credit_added_patches"], profile["credit_added_patches"])
	}

	if w := deleteMe(t, db, token, "sam"); w.Code != http.StatusOK {
		t.Fatalf("delete: got %d %s", w.Code, w.Body.String())
	}
	var stored int
	creditScan(t, db, `SELECT credit_added_patches FROM users WHERE id = ?`, []interface{}{user.ID}, &stored)
	if stored != 0 {
		t.Error("the tombstone kept the credit switch")
	}
}

// An unclaimed listing can be edited by people who do not own it (a trusted
// contributor, an instance admin), so the owner's switch is refused there.
func TestAddedByHiddenIsRefusedOnAnUnclaimedPatch(t *testing.T) {
	db := setupTestDB(t)
	adder, _ := createTestUser(t, db, "sam", "member")
	holder, _ := createTestUser(t, db, "placeholder", "member")
	_, stewardToken := createTestUser(t, db, "steward", "admin")
	listing := createTestNode(t, db, holder.ID, "The Listing", "the-listing", "open")
	makeClaimable(t, db, listing, "")
	addedBy(t, db, listing, adder.ID)

	r := authedRequest("PATCH", "/api/v1/nodes/the-listing", map[string]interface{}{"added_by_hidden": true}, stewardToken)
	w := serveMux(t, db, "PATCH", "/api/v1/nodes/{slug}", handler.UpdateNode(db), r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("hiding the adder of an unclaimed patch: got %d %s, want 400", w.Code, w.Body.String())
	}
	var v int
	creditScan(t, db, `SELECT added_by_hidden FROM nodes WHERE id = ?`, []interface{}{listing}, &v)
	if v != 0 {
		t.Error("a refused request still hid the adder")
	}
}

// The patch page offers an instance admin "Review claims" only when this
// listing has a claim waiting, so the count rides on the payload for them
// and for nobody else.
func TestPendingClaimsAreCountedForAnInstanceAdminOnly(t *testing.T) {
	db := setupTestDB(t)
	holder, _ := createTestUser(t, db, "placeholder", "member")
	claimant, claimantToken := createTestUser(t, db, "claimant", "member")
	_, stewardToken := createTestUser(t, db, "steward", "admin")
	listing := createTestNode(t, db, holder.ID, "The Listing", "the-listing", "open")
	makeClaimable(t, db, listing, "")

	if got := creditNodeAs(t, db, "the-listing", stewardToken)["pending_claims"]; got != float64(0) {
		t.Fatalf("no claims yet: pending_claims = %v, want 0", got)
	}
	creditExec(t, db,
		`INSERT INTO claim_requests (id, node_id, user_id, method, status, created_at, updated_at)
		 VALUES ('claim-1', ?, ?, 'admin', 'pending', '2026-12-06T00:00:00Z', '2026-12-06T00:00:00Z')`,
		listing, claimant.ID)
	if got := creditNodeAs(t, db, "the-listing", stewardToken)["pending_claims"]; got != float64(1) {
		t.Errorf("one pending claim: pending_claims = %v, want 1", got)
	}
	for name, token := range map[string]string{"anonymous": "", "the claimant": claimantToken} {
		if _, ok := creditNodeAs(t, db, "the-listing", token)["pending_claims"]; ok {
			t.Errorf("%s was sent pending_claims", name)
		}
	}
}
