package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// The trusted-contributor grant an active patch gives, and the withdrawal
// (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md).

type patchTrustRig struct {
	db         *database.DB
	nodeID     string
	slug       string
	admin      *model.User
	adminToken string
	// dana keeps the calendar from outside: no membership row at all.
	dana      *model.User
	danaToken string
}

func newPatchTrustRig(t *testing.T, policy string) patchTrustRig {
	t.Helper()
	db := setupTestDB(t)
	admin, adminToken := createTestUser(t, db, "pt-admin", "member")
	dana, danaToken := createTestUser(t, db, "pt-dana", "member")
	nodeID := createTestNode(t, db, admin.ID, "Gallery Row", "pt-gallery-row", policy)
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	return patchTrustRig{db: db, nodeID: nodeID, slug: "pt-gallery-row", admin: admin, adminToken: adminToken, dana: dana, danaToken: danaToken}
}

func (rig patchTrustRig) grant(t *testing.T, token string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("POST", "/api/v1/nodes/"+rig.slug+"/trusted-contributors", body, token)
	return serveMux(t, rig.db, "POST", "/api/v1/nodes/{slug}/trusted-contributors", handler.GrantPatchTrust(rig.db), r)
}

func (rig patchTrustRig) revoke(t *testing.T, token, userID string) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("DELETE", "/api/v1/nodes/"+rig.slug+"/trusted-contributors/"+userID, nil, token)
	return serveMux(t, rig.db, "DELETE", "/api/v1/nodes/{slug}/trusted-contributors/{userId}", handler.RevokePatchTrust(rig.db), r)
}

func (rig patchTrustRig) list(t *testing.T, token string) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("GET", "/api/v1/nodes/"+rig.slug+"/trusted-contributors", nil, token)
	return serveMux(t, rig.db, "GET", "/api/v1/nodes/{slug}/trusted-contributors", handler.ListPatchTrustedContributors(rig.db), r)
}

func (rig patchTrustRig) holds(t *testing.T, userID string) bool {
	t.Helper()
	var n int
	if err := rig.db.QueryRow(
		`SELECT COUNT(*) FROM node_trusted_contributors WHERE user_id = ? AND node_id = ? AND source = 'patch'`,
		userID, rig.nodeID,
	).Scan(&n); err != nil {
		t.Fatalf("read grant: %v", err)
	}
	return n == 1
}

// mustGrant gives dana the grant the way the patch's admin does.
func (rig patchTrustRig) mustGrant(t *testing.T) {
	t.Helper()
	if w := rig.grant(t, rig.adminToken, map[string]any{"user_id": rig.dana.ID}); w.Code != http.StatusCreated {
		t.Fatalf("grant: %d %s", w.Code, w.Body.String())
	}
}

// scanOne reads one value and fails the test if the read does.
func scanOne(t *testing.T, db *database.DB, dest any, query string, args ...any) {
	t.Helper()
	if err := db.QueryRow(query, args...).Scan(dest); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

// decodeBody reads a JSON answer and fails the test if it is not one.
func decodeBody(t *testing.T, w *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
}

func reviewVia(t *testing.T, db *database.DB, token, eventID string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("PATCH", "/api/v1/events/"+eventID+"/review", body, token)
	return serveMux(t, db, "PATCH", "/api/v1/events/{id}/review", handler.ReviewEventSubmission(db), r)
}

// Decision 5: the patch's own admins give and take back its grant, and
// nobody else does, the instance admin with no role there included.
func TestOnlyThePatchsAdminsGiveItsGrant(t *testing.T) {
	rig := newPatchTrustRig(t, "approval_required")
	member, memberToken := createTestUser(t, rig.db, "pt-member", "member")
	createTestMembership(t, rig.db, member.ID, rig.nodeID, "member", "active")
	follower, followerToken := createTestUser(t, rig.db, "pt-follower", "member")
	createTestMembership(t, rig.db, follower.ID, rig.nodeID, "follower", "active")
	_, instanceAdmin := createTestUser(t, rig.db, "pt-instance-admin", "admin")

	for who, token := range map[string]string{
		"a stranger": rig.danaToken, "a member": memberToken, "a follower": followerToken,
		"an instance admin with no role here": instanceAdmin,
	} {
		if w := rig.grant(t, token, map[string]any{"user_id": rig.dana.ID}); w.Code != http.StatusForbidden {
			t.Errorf("%s gave the grant: %d %s", who, w.Code, w.Body.String())
		}
		if w := rig.list(t, token); w.Code != http.StatusForbidden {
			t.Errorf("%s read the list: %d", who, w.Code)
		}
		if w := rig.revoke(t, token, rig.dana.ID); w.Code != http.StatusForbidden {
			t.Errorf("%s revoked: %d", who, w.Code)
		}
	}
	if rig.holds(t, rig.dana.ID) {
		t.Fatal("a refused grant was written anyway")
	}

	withNotifier(t, rig.db)
	rig.mustGrant(t)
	if !rig.holds(t, rig.dana.ID) {
		t.Fatal("the admin's grant was not written")
	}
	// The holder is told (decision 5), and the act is on the audit log with
	// the granter named.
	if n := countNotifications(t, rig.db, rig.dana.ID, notifications.PatchTrustGranted, 1); n != 1 {
		t.Errorf("grant notifications to the holder = %d, want 1", n)
	}
	var audited int
	scanOne(t, rig.db, &audited, `SELECT COUNT(*) FROM audit_log WHERE action = 'node.trust_granted' AND user_id = ? AND entity_id = ?`, rig.admin.ID, rig.nodeID)
	if audited != 1 {
		t.Errorf("node.trust_granted audit rows = %d, want 1", audited)
	}

	// Asked twice, it is given once.
	if w := rig.grant(t, rig.adminToken, map[string]any{"user_id": rig.dana.ID}); w.Code != http.StatusOK {
		t.Errorf("a second grant: %d %s, want 200 already_trusted", w.Code, w.Body.String())
	}
	// By username too, with the @ people paste.
	other, _ := createTestUser(t, rig.db, "pt-other", "member")
	if w := rig.grant(t, rig.adminToken, map[string]any{"username": "@pt-other"}); w.Code != http.StatusCreated || !rig.holds(t, other.ID) {
		t.Errorf("grant by username: %d %s", w.Code, w.Body.String())
	}

	// A member posts directly already, and a banned person has no door.
	if w := rig.grant(t, rig.adminToken, map[string]any{"user_id": member.ID}); w.Code != http.StatusConflict {
		t.Errorf("granting a member: %d, want 409", w.Code)
	}
	banned, _ := createTestUser(t, rig.db, "pt-banned", "member")
	createTestMembership(t, rig.db, banned.ID, rig.nodeID, "follower", "banned")
	if w := rig.grant(t, rig.adminToken, map[string]any{"user_id": banned.ID}); w.Code != http.StatusConflict {
		t.Errorf("granting a banned person: %d, want 409", w.Code)
	}
	if w := rig.grant(t, rig.adminToken, map[string]any{"user_id": "nobody-at-all"}); w.Code != http.StatusNotFound {
		t.Errorf("granting nobody: %d, want 404", w.Code)
	}

	// The list names them, oldest first.
	w := rig.list(t, rig.adminToken)
	var listed struct {
		Items []struct {
			UserID    string `json:"user_id"`
			Username  string `json:"username"`
			GrantedBy string `json:"granted_by_name"`
		} `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil || len(listed.Items) != 2 {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	if listed.Items[0].UserID != rig.dana.ID || listed.Items[0].GrantedBy != rig.admin.DisplayName {
		t.Errorf("first listed = %+v, want dana, granted by the admin", listed.Items[0])
	}
}

// Decisions 2 and 3: the holder's own events post directly, may repeat, and
// are public. Nothing of anybody else's opens.
func TestAPatchTrustedContributorPostsTheirOwnPublicEvents(t *testing.T) {
	rig := newPatchTrustRig(t, "approval_required")
	cfg := submissionsCfg(true)

	// Before the grant, dana suggests.
	before, _ := createEventVia(t, rig.db, cfg, rig.danaToken, eventBody(rig.nodeID, "Before"))
	if before.Status != "pending_review" {
		t.Fatalf("before the grant status = %q, want pending_review", before.Status)
	}
	rig.mustGrant(t)

	e, code := createEventVia(t, rig.db, cfg, rig.danaToken, eventBody(rig.nodeID, "Open Mic"))
	if code != http.StatusCreated || e.Status != "active" || e.Visibility != "public" {
		t.Fatalf("a trusted contributor's event: code %d status %q visibility %q", code, e.Status, e.Visibility)
	}

	// Not inside the room, at either tier.
	for _, tier := range []string{"members", "followers"} {
		body := eventBody(rig.nodeID, "Inside")
		body["visibility"] = tier
		if _, code := createEventVia(t, rig.db, cfg, rig.danaToken, body); code != http.StatusForbidden {
			t.Errorf("a trusted contributor posted a %s event: %d", tier, code)
		}
	}

	// They edit what they made, and keep it public.
	if _, code := patchEventVia(t, rig.db, rig.danaToken, e.ID, map[string]interface{}{"title": "Open Mic Night"}); code != http.StatusOK {
		t.Errorf("editing their own event: %d", code)
	}
	if _, code := patchEventVia(t, rig.db, rig.danaToken, e.ID, map[string]interface{}{"visibility": "members"}); code != http.StatusForbidden {
		t.Errorf("moving their own event inside the room: %d, want 403", code)
	}

	// Not what somebody else made.
	theirs, _ := createEventVia(t, rig.db, cfg, rig.adminToken, eventBody(rig.nodeID, "The admin's"))
	if _, code := patchEventVia(t, rig.db, rig.danaToken, theirs.ID, map[string]interface{}{"title": "Mine now"}); code != http.StatusForbidden {
		t.Errorf("editing the admin's event: %d, want 403", code)
	}

	// An event the admins move inside the room is theirs alone until it is
	// public again: the grant opens the calendar, not the room.
	if _, code := patchEventVia(t, rig.db, rig.adminToken, e.ID, map[string]interface{}{"visibility": "members"}); code != http.StatusOK {
		t.Fatalf("admin retier: %d", code)
	}
	if _, code := patchEventVia(t, rig.db, rig.danaToken, e.ID, map[string]interface{}{"title": "Still mine?"}); code != http.StatusForbidden {
		t.Errorf("editing their event after it went members-only: %d, want 403", code)
	}

	// Feeds, CSV upload and the link handshake stay with the patch's admins.
	r := authedRequest("POST", "/api/v1/nodes/"+rig.slug+"/event-sources", map[string]any{"url": "https://example.test/cal.ics"}, rig.danaToken)
	if w := serveMux(t, rig.db, "POST", "/api/v1/nodes/{slug}/event-sources", handler.CreateEventSource(rig.db), r); w.Code != http.StatusForbidden && w.Code != http.StatusNotFound {
		t.Errorf("a trusted contributor attached a feed to an active patch: %d", w.Code)
	}
}

// Decision 2 and decision 10 of the repeating-events record: the holder
// stands a rule, changes their own, and reads nobody else's.
func TestAPatchTrustedContributorMakesAnEventRepeat(t *testing.T) {
	f := rehearsalSeries(t)
	dana, danaToken := createTestUser(t, f.db, "pt-series-dana", "member")
	start := clock.Format(f.start)
	repeat := map[string]interface{}{"freq": "weekly"}

	// Not yet.
	if w := postSeriesEvent(t, f.db, danaToken, map[string]interface{}{
		"node_id": f.nodeID, "title": "Too soon", "starts_at": start, "repeat": repeat,
	}); w.Code != http.StatusForbidden {
		t.Fatalf("a stranger made an event repeat: %d", w.Code)
	}

	r := authedRequest("POST", "/api/v1/nodes/series-choir/trusted-contributors", map[string]any{"user_id": dana.ID}, f.token)
	if w := serveMux(t, f.db, "POST", "/api/v1/nodes/{slug}/trusted-contributors", handler.GrantPatchTrust(f.db), r); w.Code != http.StatusCreated {
		t.Fatalf("grant: %d %s", w.Code, w.Body.String())
	}

	w := postSeriesEvent(t, f.db, danaToken, map[string]interface{}{
		"node_id": f.nodeID, "title": "Sectional", "starts_at": start, "repeat": repeat,
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("a trusted contributor's repeating event: %d %s", w.Code, w.Body.String())
	}
	var first struct {
		SeriesID string `json:"series_id"`
	}
	decodeBody(t, w, &first)
	mine := seriesFixture{db: f.db, series: first.SeriesID}

	// A members-only rule is refused the way a members-only event is.
	if w := postSeriesEvent(t, f.db, danaToken, map[string]interface{}{
		"node_id": f.nodeID, "title": "Inside", "starts_at": start, "repeat": repeat, "visibility": "members",
	}); w.Code != http.StatusForbidden {
		t.Errorf("a trusted contributor stood a members-only rule: %d", w.Code)
	}

	// Their own rule is theirs to change, and stays public.
	if w := patchSeries(t, mine, danaToken, map[string]interface{}{"title": "Sectional, tenors"}); w.Code != http.StatusOK {
		t.Errorf("changing their own series: %d %s", w.Code, w.Body.String())
	}
	if w := patchSeries(t, mine, danaToken, map[string]interface{}{"visibility": "members"}); w.Code != http.StatusForbidden {
		t.Errorf("moving their own series inside the room: %d, want 403", w.Code)
	}
	// The admin's is not.
	if w := patchSeries(t, f, danaToken, map[string]interface{}{"title": "Mine now"}); w.Code != http.StatusNotFound {
		t.Errorf("changing the admin's series: %d, want 404", w.Code)
	}

	// Once the admins move it inside, it has no address for the holder.
	if w := patchSeries(t, mine, f.token, map[string]interface{}{"visibility": "members"}); w.Code != http.StatusOK {
		t.Fatalf("admin retier of the series: %d %s", w.Code, w.Body.String())
	}
	r = authedRequest("GET", "/api/v1/event-series/"+mine.series, nil, danaToken)
	if w := serveMux(t, f.db, "GET", "/api/v1/event-series/{id}", handler.GetEventSeries(f.db), r); w.Code != http.StatusNotFound {
		t.Errorf("reading their series after it went members-only: %d, want 404", w.Code)
	}

	// Decision 9: revoking leaves the calendar alone, and the patch's admins
	// keep the rule.
	if _, err := f.db.Exec(`UPDATE event_series SET visibility = 'public' WHERE id = ?`, mine.series); err != nil {
		t.Fatalf("reset: %v", err)
	}
	r = authedRequest("DELETE", "/api/v1/nodes/series-choir/trusted-contributors/"+dana.ID, nil, f.token)
	if w := serveMux(t, f.db, "DELETE", "/api/v1/nodes/{slug}/trusted-contributors/{userId}", handler.RevokePatchTrust(f.db), r); w.Code != http.StatusOK {
		t.Fatalf("revoke: %d %s", w.Code, w.Body.String())
	}
	if rows := seriesRows(t, f.db, mine.series); len(rows) == 0 {
		t.Error("revoking the grant took the series' dates off the calendar")
	}
	if w := patchSeries(t, mine, danaToken, map[string]interface{}{"title": "Still mine?"}); w.Code != http.StatusNotFound {
		t.Errorf("changing their series after the grant was revoked: %d, want 404", w.Code)
	}
	if w := patchSeries(t, mine, f.token, map[string]interface{}{"title": "The choir's now"}); w.Code != http.StatusOK {
		t.Errorf("the admin changing the series after the revoke: %d", w.Code)
	}
}

// Decision 4: the instance admin's grant, at either scope, is worth nothing
// on a calendar that has owners. This is the gate walked with the two
// callers who hold that grant and must get a stranger's answer.
func TestTheQuiltWideGrantNeverReachesAnActivePatch(t *testing.T) {
	rig := newPatchTrustRig(t, "approval_required")
	cfg := submissionsCfg(true)

	quiltWide, quiltWideToken := createTestUser(t, rig.db, "pt-quilt-wide", "member")
	makeTrusted(t, rig.db, quiltWide.ID)
	// A per-patch row the instance admin wrote, of the kind the claim
	// deletes. Written straight in, because no route should be able to.
	stale, staleToken := createTestUser(t, rig.db, "pt-stale-row", "member")
	if _, err := rig.db.Exec(
		`INSERT INTO node_trusted_contributors (user_id, node_id, granted_by, granted_at, source) VALUES (?, ?, ?, ?, 'admin')`,
		stale.ID, rig.nodeID, rig.admin.ID, "2026-10-01T00:00:00Z",
	); err != nil {
		t.Fatalf("seed stale row: %v", err)
	}

	for who, token := range map[string]string{"the quilt-wide flag": quiltWideToken, "an instance-granted row": staleToken} {
		e, _ := createEventVia(t, rig.db, cfg, token, eventBody(rig.nodeID, "Reaching in"))
		if e.Status != "pending_review" {
			t.Errorf("%s posted directly to an active patch: status %q", who, e.Status)
		}
		body := eventBody(rig.nodeID, "Standing a rule")
		body["repeat"] = map[string]interface{}{"freq": "weekly"}
		if _, code := createEventVia(t, rig.db, cfg, token, body); code != http.StatusForbidden {
			t.Errorf("%s made an event repeat on an active patch: %d", who, code)
		}
	}

	// And the instance admin cannot take back what a patch gave.
	rig.mustGrant(t)
	_, instanceAdmin := createTestUser(t, rig.db, "pt-instance-admin", "admin")
	r := authedRequest("DELETE", "/api/v1/admin/users/"+rig.dana.ID+"/trusted-patches/"+rig.nodeID, nil, instanceAdmin)
	serveAdminMux(t, rig.db, "DELETE", "/api/v1/admin/users/{id}/trusted-patches/{nodeId}", handler.RevokeTrustedPatch(rig.db), r)
	if !rig.holds(t, rig.dana.ID) {
		t.Error("an instance admin revoked a grant a patch's own admins gave")
	}
}

// Decision 6: the grant rides on an approval, from one of the patch's own
// admins, and a refusal leaves the suggestion waiting.
func TestApprovingASuggestionCanGiveTheGrant(t *testing.T) {
	rig := newPatchTrustRig(t, "approval_required")
	cfg := submissionsCfg(true)
	withNotifier(t, rig.db)

	standingOf := func(eventID string) string {
		t.Helper()
		r := authedRequest("GET", "/api/v1/nodes/"+rig.slug+"/event-submissions", nil, rig.adminToken)
		w := serveMux(t, rig.db, "GET", "/api/v1/nodes/{slug}/event-submissions", handler.ListNodeEventSubmissions(rig.db), r)
		var resp struct {
			Items []struct {
				ID       string `json:"id"`
				Standing string `json:"submitter_standing"`
			} `json:"items"`
		}
		decodeBody(t, w, &resp)
		for _, it := range resp.Items {
			if it.ID == eventID {
				return it.Standing
			}
		}
		t.Fatalf("event %s is not in the queue: %s", eventID, w.Body.String())
		return ""
	}

	first, _ := createEventVia(t, rig.db, cfg, rig.danaToken, eventBody(rig.nodeID, "First"))
	second, _ := createEventVia(t, rig.db, cfg, rig.danaToken, eventBody(rig.nodeID, "Second"))
	if s := standingOf(first.ID); s != "none" {
		t.Errorf("a stranger's standing on the card = %q, want none", s)
	}

	// With a decline it means nothing, and nothing is declined by it.
	if w := reviewVia(t, rig.db, rig.adminToken, first.ID, map[string]any{"action": "reject", "grant_trust": true}); w.Code != http.StatusBadRequest {
		t.Errorf("grant_trust on a decline: %d, want 400", w.Code)
	}
	// The instance admin who can still review here does not also choose who
	// keeps the calendar.
	_, instanceAdmin := createTestUser(t, rig.db, "pt-instance-admin", "admin")
	if w := reviewVia(t, rig.db, instanceAdmin, first.ID, map[string]any{"action": "approve", "grant_trust": true}); w.Code != http.StatusForbidden {
		t.Errorf("an instance admin gave the grant through a review: %d, want 403", w.Code)
	}
	if s := eventStatusInDB(t, rig.db, first.ID); s != "pending_review" {
		t.Fatalf("a refused review changed the event: status %q", s)
	}
	if rig.holds(t, rig.dana.ID) {
		t.Fatal("a refused review gave the grant")
	}

	w := reviewVia(t, rig.db, rig.adminToken, first.ID, map[string]any{"action": "approve", "grant_trust": true})
	var resp map[string]string
	decodeBody(t, w, &resp)
	if w.Code != http.StatusOK || resp["trust"] != "granted" || !rig.holds(t, rig.dana.ID) {
		t.Fatalf("approve with the grant: %d %s", w.Code, w.Body.String())
	}
	if s := standingOf(second.ID); s != "trusted" {
		t.Errorf("standing on the card after the grant = %q, want trusted", s)
	}
	// The next one needs no review.
	if e, _ := createEventVia(t, rig.db, cfg, rig.danaToken, eventBody(rig.nodeID, "Third")); e.Status != "active" {
		t.Errorf("the event after the grant: status %q, want active", e.Status)
	}

	// A plain approval gives nothing and says nothing about trust.
	sam, samToken := createTestUser(t, rig.db, "pt-sam", "member")
	plain, _ := createEventVia(t, rig.db, cfg, samToken, eventBody(rig.nodeID, "Sam's"))
	w = reviewVia(t, rig.db, rig.adminToken, plain.ID, map[string]any{"action": "approve"})
	resp = map[string]string{}
	decodeBody(t, w, &resp)
	if _, said := resp["trust"]; w.Code != http.StatusOK || said || rig.holds(t, sam.ID) {
		t.Errorf("a plain approval: %d %s", w.Code, w.Body.String())
	}

	// A suggester who joined while their event waited is approved all the
	// same, and the answer says why there is no grant.
	joiner, joinerToken := createTestUser(t, rig.db, "pt-joiner", "member")
	waiting, _ := createEventVia(t, rig.db, cfg, joinerToken, eventBody(rig.nodeID, "Joiner's"))
	createTestMembership(t, rig.db, joiner.ID, rig.nodeID, "member", "active")
	if s := standingOf(waiting.ID); s != "member" {
		t.Errorf("standing of a suggester who joined = %q, want member", s)
	}
	w = reviewVia(t, rig.db, rig.adminToken, waiting.ID, map[string]any{"action": "approve", "grant_trust": true})
	resp = map[string]string{}
	decodeBody(t, w, &resp)
	if w.Code != http.StatusOK || resp["trust"] != "already_member" || rig.holds(t, joiner.ID) {
		t.Errorf("approve with the grant for a member: %d %s", w.Code, w.Body.String())
	}
	if s := eventStatusInDB(t, rig.db, waiting.ID); s != "active" {
		t.Errorf("the member's suggestion after approval: status %q", s)
	}

	// On an unclaimed patch the grant is the instance admin's to give.
	unclaimedID := createTestNode(t, rig.db, rig.admin.ID, "Nobody's Yet", "pt-unclaimed", "open")
	makeUnclaimed(t, rig.db, unclaimedID)
	onUnclaimed, _ := createEventVia(t, rig.db, cfg, rig.danaToken, eventBody(unclaimedID, "On an unclaimed patch"))
	if w := reviewVia(t, rig.db, instanceAdmin, onUnclaimed.ID, map[string]any{"action": "approve", "grant_trust": true}); w.Code != http.StatusBadRequest {
		t.Errorf("grant_trust on an unclaimed patch: %d, want 400", w.Code)
	}
}

// Decision 7: a membership replaces the grant, on every path that makes a
// member, and a ban ends it. A row left behind would come back to life the
// day the person left.
func TestAMembershipReplacesTheGrant(t *testing.T) {
	cfg := submissionsCfg(true)

	join := func(rig patchTrustRig, token string) *httptest.ResponseRecorder {
		r := authedRequest("POST", "/api/v1/nodes/"+rig.slug+"/join", map[string]any{}, token)
		return serveMux(t, rig.db, "POST", "/api/v1/nodes/{slug}/join", handler.JoinNode(rig.db), r)
	}

	t.Run("joining an open patch", func(t *testing.T) {
		rig := newPatchTrustRig(t, "open")
		rig.mustGrant(t)
		if w := join(rig, rig.danaToken); w.Code != http.StatusCreated {
			t.Fatalf("join: %d %s", w.Code, w.Body.String())
		}
		if rig.holds(t, rig.dana.ID) {
			t.Error("the grant outlived the membership that replaced it")
		}
		// Leaving later leaves an ordinary suggester.
		r := authedRequest("POST", "/api/v1/nodes/"+rig.slug+"/leave", nil, rig.danaToken)
		if w := serveMux(t, rig.db, "POST", "/api/v1/nodes/{slug}/leave", handler.LeaveNode(rig.db), r); w.Code != http.StatusOK {
			t.Fatalf("leave: %d %s", w.Code, w.Body.String())
		}
		if e, _ := createEventVia(t, rig.db, cfg, rig.danaToken, eventBody(rig.nodeID, "After leaving")); e.Status != "pending_review" {
			t.Errorf("after joining and leaving, status %q, want pending_review", e.Status)
		}
	})

	t.Run("a follower becoming a member", func(t *testing.T) {
		rig := newPatchTrustRig(t, "open")
		createTestMembership(t, rig.db, rig.dana.ID, rig.nodeID, "follower", "active")
		rig.mustGrant(t)
		if w := join(rig, rig.danaToken); w.Code != http.StatusCreated {
			t.Fatalf("upgrade: %d %s", w.Code, w.Body.String())
		}
		if rig.holds(t, rig.dana.ID) {
			t.Error("the grant outlived a follower's upgrade to member")
		}
	})

	t.Run("a request approved", func(t *testing.T) {
		rig := newPatchTrustRig(t, "approval_required")
		rig.mustGrant(t)
		if w := join(rig, rig.danaToken); w.Code != http.StatusCreated {
			t.Fatalf("request: %d %s", w.Code, w.Body.String())
		}
		if !rig.holds(t, rig.dana.ID) {
			t.Fatal("asking to join took the grant away before anyone answered")
		}
		r := authedRequest("PATCH", "/api/v1/nodes/"+rig.slug+"/members/"+rig.dana.ID, map[string]any{"status": "active"}, rig.adminToken)
		if w := serveMux(t, rig.db, "PATCH", "/api/v1/nodes/{slug}/members/{userId}", handler.UpdateMember(rig.db), r); w.Code != http.StatusOK {
			t.Fatalf("approve: %d %s", w.Code, w.Body.String())
		}
		if rig.holds(t, rig.dana.ID) {
			t.Error("the grant outlived an approved request")
		}
	})

	t.Run("an invitation accepted", func(t *testing.T) {
		rig := newPatchTrustRig(t, "invite_only")
		rig.mustGrant(t)
		r := authedRequest("POST", "/api/v1/nodes/"+rig.slug+"/invitations", map[string]any{"username": rig.dana.Username}, rig.adminToken)
		if w := serveMux(t, rig.db, "POST", "/api/v1/nodes/{slug}/invitations", handler.InviteMember(rig.db), r); w.Code != http.StatusCreated && w.Code != http.StatusOK {
			t.Fatalf("invite: %d %s", w.Code, w.Body.String())
		}
		if !rig.holds(t, rig.dana.ID) {
			t.Fatal("an invitation took the grant away before it was accepted")
		}
		r = authedRequest("POST", "/api/v1/nodes/"+rig.slug+"/invitations/accept", nil, rig.danaToken)
		if w := serveMux(t, rig.db, "POST", "/api/v1/nodes/{slug}/invitations/accept", handler.AcceptInvitation(rig.db), r); w.Code != http.StatusOK && w.Code != http.StatusCreated {
			t.Fatalf("accept: %d %s", w.Code, w.Body.String())
		}
		if rig.holds(t, rig.dana.ID) {
			t.Error("the grant outlived an accepted invitation")
		}
	})

	t.Run("a ban", func(t *testing.T) {
		rig := newPatchTrustRig(t, "approval_required")
		createTestMembership(t, rig.db, rig.dana.ID, rig.nodeID, "follower", "active")
		rig.mustGrant(t)
		r := authedRequest("PATCH", "/api/v1/nodes/"+rig.slug+"/members/"+rig.dana.ID, map[string]any{"status": "banned"}, rig.adminToken)
		if w := serveMux(t, rig.db, "PATCH", "/api/v1/nodes/{slug}/members/{userId}", handler.UpdateMember(rig.db), r); w.Code != http.StatusOK {
			t.Fatalf("ban: %d %s", w.Code, w.Body.String())
		}
		if rig.holds(t, rig.dana.ID) {
			t.Error("the grant outlived a ban")
		}
	})
}

// Decisions 5, 9 and 10: revoking tells nobody and leaves what was posted;
// and a patch that has moved still takes its trusted contributors' events
// while it turns a stranger away.
func TestRevokingAndMoving(t *testing.T) {
	rig := newPatchTrustRig(t, "approval_required")
	cfg := submissionsCfg(true)
	withNotifier(t, rig.db)
	rig.mustGrant(t)
	countNotifications(t, rig.db, rig.dana.ID, notifications.PatchTrustGranted, 1)

	posted, _ := createEventVia(t, rig.db, cfg, rig.danaToken, eventBody(rig.nodeID, "Posted on the grant"))

	if _, err := rig.db.Exec(`UPDATE nodes SET moved_to = 'https://new.example/patches/gallery-row' WHERE id = ?`, rig.nodeID); err != nil {
		t.Fatalf("move: %v", err)
	}
	if e, code := createEventVia(t, rig.db, cfg, rig.danaToken, eventBody(rig.nodeID, "After the move")); code != http.StatusCreated || e.Status != "active" {
		t.Errorf("a trusted contributor on a moved patch: code %d status %q", code, e.Status)
	}
	_, strangerToken := createTestUser(t, rig.db, "pt-stranger", "member")
	if _, code := createEventVia(t, rig.db, cfg, strangerToken, eventBody(rig.nodeID, "A stranger's")); code == http.StatusCreated {
		t.Error("a moved patch took a stranger's suggestion")
	}
	if _, err := rig.db.Exec(`UPDATE nodes SET moved_to = NULL WHERE id = ?`, rig.nodeID); err != nil {
		t.Fatalf("unmove: %v", err)
	}

	var before int
	scanOne(t, rig.db, &before, `SELECT COUNT(*) FROM notifications WHERE user_id = ?`, rig.dana.ID)
	if w := rig.revoke(t, rig.adminToken, rig.dana.ID); w.Code != http.StatusOK {
		t.Fatalf("revoke: %d %s", w.Code, w.Body.String())
	}
	if rig.holds(t, rig.dana.ID) {
		t.Fatal("the revoke left the row")
	}
	if w := rig.revoke(t, rig.adminToken, rig.dana.ID); w.Code != http.StatusNotFound {
		t.Errorf("revoking nothing: %d, want 404", w.Code)
	}
	if s := eventStatusInDB(t, rig.db, posted.ID); s != "active" {
		t.Errorf("the event they posted after the revoke: status %q, want active", s)
	}
	if e, _ := createEventVia(t, rig.db, cfg, rig.danaToken, eventBody(rig.nodeID, "After the revoke")); e.Status != "pending_review" {
		t.Errorf("an event after the revoke: status %q, want pending_review", e.Status)
	}
	// Nobody was told. The suggestion above rings the admins, not dana.
	countNotifications(t, rig.db, rig.dana.ID, notifications.PatchTrustGranted, 0)
	var after int
	scanOne(t, rig.db, &after, `SELECT COUNT(*) FROM notifications WHERE user_id = ?`, rig.dana.ID)
	if after != before {
		t.Errorf("revoking sent the holder %d notification(s)", after-before)
	}
	var audited int
	scanOne(t, rig.db, &audited, `SELECT COUNT(*) FROM audit_log WHERE action = 'node.trust_revoked' AND user_id = ? AND entity_id = ?`, rig.admin.ID, rig.nodeID)
	if audited != 1 {
		t.Errorf("node.trust_revoked audit rows = %d, want 1", audited)
	}
}

// Decision 12: a waiting request can be taken back, as a claim and a join
// request can.
func TestAWaitingTrustRequestCanBeWithdrawn(t *testing.T) {
	db := setupTestDB(t)
	withNotifier(t, db)
	_, adminToken := createTestUser(t, db, "tw-admin", "admin")
	asker, askerToken := createTestUser(t, db, "tw-asker", "member")
	nodeID := createTestNode(t, db, asker.ID, "The Cordwainer", "tw-cordwainer", "open")
	makeUnclaimed(t, db, nodeID)

	withdraw := func(token string) *httptest.ResponseRecorder {
		r := authedRequest("POST", "/api/v1/users/me/trust-request/withdraw", nil, token)
		return serveMux(t, db, "POST", "/api/v1/users/me/trust-request/withdraw", handler.WithdrawTrustRequest(db), r)
	}

	// Nothing waiting, nothing to take back.
	if w := withdraw(askerToken); w.Code != http.StatusConflict {
		t.Fatalf("withdrawing nothing: %d, want 409", w.Code)
	}

	ask := map[string]any{"scope": "patches", "node_ids": []string{nodeID}, "message": "I book shows here."}
	if w := postTrustRequest(t, db, askerToken, ask); w.Code != http.StatusCreated {
		t.Fatalf("ask: %d %s", w.Code, w.Body.String())
	}
	if n := len(listTrustRequests(t, db, adminToken)); n != 1 {
		t.Fatalf("admin queue = %d, want 1", n)
	}
	var id string
	scanOne(t, db, &id, `SELECT id FROM trust_requests WHERE user_id = ?`, asker.ID)

	if w := withdraw(askerToken); w.Code != http.StatusOK {
		t.Fatalf("withdraw: %d %s", w.Code, w.Body.String())
	}
	var status, message string
	if err := db.QueryRow(`SELECT status, message FROM trust_requests WHERE id = ?`, id).Scan(&status, &message); err != nil {
		t.Fatalf("read the request: %v", err)
	}
	if status != "withdrawn" || message != "" {
		t.Errorf("after withdrawing: status %q message %q, want withdrawn and no message", status, message)
	}
	// It reads as an ask that is over, with no cooldown, and is off the queue.
	payload := getTrustRequest(t, db, askerToken)
	if req, _ := payload["request"].(map[string]any); req == nil || req["status"] != "withdrawn" {
		t.Errorf("payload after withdrawing: %+v", payload)
	}
	if payload["can_ask_again_at"] != nil {
		t.Errorf("withdrawing started a cooldown: %v", payload["can_ask_again_at"])
	}
	if n := len(listTrustRequests(t, db, adminToken)); n != 0 {
		t.Errorf("admin queue after withdrawing = %d, want 0", n)
	}
	// An admin's answer that arrives after it finds nothing to answer.
	if w := decideTrustRequest(t, db, adminToken, id, map[string]any{"action": "approve", "scope": "patches", "node_ids": []string{nodeID}}); w.Code == http.StatusOK {
		t.Errorf("an admin answered a withdrawn request: %d %s", w.Code, w.Body.String())
	}
	var granted int
	scanOne(t, db, &granted, `SELECT COUNT(*) FROM node_trusted_contributors WHERE user_id = ?`, asker.ID)
	if granted != 0 {
		t.Error("answering a withdrawn request gave a grant")
	}
	// Audited beside the ask, and the asker is told nothing about their own act.
	var audited int
	scanOne(t, db, &audited, `SELECT COUNT(*) FROM audit_log WHERE action = 'trust.withdrawn' AND user_id = ? AND entity_id = ?`, asker.ID, id)
	if audited != 1 {
		t.Errorf("trust.withdrawn audit rows = %d, want 1", audited)
	}
	var told int
	scanOne(t, db, &told, `SELECT COUNT(*) FROM notifications WHERE user_id = ?`, asker.ID)
	if told != 0 {
		t.Errorf("withdrawing sent the asker %d notification(s)", told)
	}

	// They may ask again at once.
	if w := postTrustRequest(t, db, askerToken, ask); w.Code != http.StatusCreated {
		t.Fatalf("asking again after withdrawing: %d %s", w.Code, w.Body.String())
	}
	if w := withdraw(askerToken); w.Code != http.StatusOK {
		t.Fatalf("second withdraw: %d", w.Code)
	}

	// But not without end: each ask rings every instance admin, so the ask
	// is rationed now that it can be repeated. Three up front.
	if w := postTrustRequest(t, db, askerToken, ask); w.Code != http.StatusCreated {
		t.Fatalf("third ask: %d %s", w.Code, w.Body.String())
	}
	if w := withdraw(askerToken); w.Code != http.StatusOK {
		t.Fatalf("third withdraw: %d", w.Code)
	}
	if w := postTrustRequest(t, db, askerToken, ask); w.Code != http.StatusTooManyRequests {
		t.Errorf("fourth ask in a row: %d, want 429", w.Code)
	}
	// A refused ask spends nothing: somebody else is not rationed by it.
	_, otherToken := createTestUser(t, db, "tw-other", "member")
	if w := postTrustRequest(t, db, otherToken, ask); w.Code != http.StatusCreated {
		t.Errorf("another person's first ask: %d %s", w.Code, w.Body.String())
	}
}

// The Me payload lists the active patches that gave the grant apart from the
// unclaimed patches a person may speak for, because the two open different
// things and a client that read them as one would offer the wider reach.
func TestMeListsPatchGrantsApart(t *testing.T) {
	rig := newPatchTrustRig(t, "approval_required")
	rig.mustGrant(t)
	unclaimedID := createTestNode(t, rig.db, rig.admin.ID, "Nobody's Yet", "pt-me-unclaimed", "open")
	makeUnclaimed(t, rig.db, unclaimedID)
	if _, err := rig.db.Exec(
		`INSERT INTO node_trusted_contributors (user_id, node_id, granted_by, granted_at, source) VALUES (?, ?, ?, ?, 'admin')`,
		rig.dana.ID, unclaimedID, rig.admin.ID, "2026-10-01T00:00:00Z",
	); err != nil {
		t.Fatalf("seed: %v", err)
	}

	r := authedRequest("GET", "/api/v1/auth/me", nil, rig.danaToken)
	w := serveMux(t, rig.db, "GET", "/api/v1/auth/me", handler.Me(rig.db), r)
	var me struct {
		TrustedPatches []struct {
			ID string `json:"id"`
		} `json:"trusted_patches"`
		PatchTrustedOn []struct {
			ID string `json:"id"`
		} `json:"patch_trusted_on"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &me); err != nil {
		t.Fatalf("decode me: %v — %s", err, w.Body.String())
	}
	if len(me.TrustedPatches) != 1 || me.TrustedPatches[0].ID != unclaimedID {
		t.Errorf("trusted_patches = %+v, want only the unclaimed patch", me.TrustedPatches)
	}
	if len(me.PatchTrustedOn) != 1 || me.PatchTrustedOn[0].ID != rig.nodeID {
		t.Errorf("patch_trusted_on = %+v, want only the active patch", me.PatchTrustedOn)
	}
}
