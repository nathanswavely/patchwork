package handler_test

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// How a help request's people come and go, and how its details end
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// decisions 13 and 17, and docs/adr/086).

// One file writes help_requests: its state and every other column
// (help_request_state.go). Anything else in the repository that writes the
// table fails here, so a state cannot be set, nor a request made or
// changed, around helpTransition and helpInsertRequest.
func TestOnlyTheStateFileWritesHelpRequests(t *testing.T) {
	// The guard's own reach first: each of these is a write it must see,
	// including the ways round a plain pattern a review found.
	for _, src := range []string{
		"`UPDATE help_requests SET state = 'open'`",
		"`update\n  help_requests set state = ?`",
		"`UPDATE \"help_requests\" SET state = 'open'`",
		"`UPDATE [help_requests] SET state = 'open'`",
		"`INSERT INTO help_requests (id) VALUES (?)`",
		"`INSERT OR REPLACE INTO help_requests (id) VALUES (?)`",
		"`INSERT OR IGNORE INTO \"help_requests\" (id) VALUES (?)`",
		"`REPLACE INTO help_requests (id) VALUES (?)`",
		"`DELETE FROM help_requests WHERE id = ?`",
		"\"UPDATE help_\" + \"requests SET state = 'given'\"",
		"`UPDATE help_` +\n\t\t`requests SET state = ?`",
		"\"INSERT INTO \" + \"help_requests (id) VALUES (?)\"",
	} {
		if !writesHelpRequests(src) {
			t.Errorf("the guard does not see a write in %s", src)
		}
	}
	for _, src := range []string{
		"`SELECT id FROM help_requests WHERE state = 'open'`",
		"`UPDATE help_request_helpers SET given_at = ?`",
		"`INSERT INTO help_request_rings (request_id) VALUES (?)`",
	} {
		if writesHelpRequests(src) {
			t.Errorf("the guard calls %s a write to help_requests", src)
		}
	}

	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("not the repository root: %s", root)
	}
	found := false
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "web", "dist":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !writesHelpRequests(string(src)) {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		if filepath.ToSlash(rel) != "internal/handler/help_request_state.go" {
			t.Errorf("%s writes help_requests; a request is written by internal/handler/help_request_state.go alone", rel)
		}
		found = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Error("the state file no longer writes help_requests, so this test is looking at the wrong thing")
	}
}

// writesHelpRequests reports whether Go source writes help_requests. String
// literals joined with + are joined first, so a table name split across
// two literals is one name again, and the name may be quoted or bracketed
// as SQLite allows. A name built from a variable is not caught; nothing in
// the repository builds a table name that way for this table, and a review
// would ask why one did.
func writesHelpRequests(src string) bool {
	joined := helpLiteralJoin.ReplaceAllString(src, "")
	return helpRequestsWrite.MatchString(joined)
}

var (
	helpLiteralJoin   = regexp.MustCompile("[\"`]\\s*\\+\\s*[\"`]")
	helpRequestsWrite = regexp.MustCompile("(?is)\\b(UPDATE(\\s+OR\\s+\\w+)?|INTO|DELETE\\s+FROM)\\s+[\"'`\\[]?help_requests\\b")
)

// Every way out of a membership takes the person off the requests they have
// not helped on yet, and keeps them on the ones they have.
func TestAVolunteerLeavesTheRequestsWithTheirMembership(t *testing.T) {
	endings := map[string]func(t *testing.T, q *reqRig){
		"leaving": func(t *testing.T, q *reqRig) {
			w := q.do(t, "POST", "/api/v1/nodes/{slug}/leave", "/api/v1/nodes/room/leave", nil, q.vol1Tok, handler.LeaveNode(q.db))
			if w.Code != http.StatusOK {
				t.Fatalf("leave: %d %s", w.Code, w.Body.String())
			}
		},
		"removal": func(t *testing.T, q *reqRig) { q.updateVol(t, map[string]interface{}{"status": "removed"}) },
		"a ban":   func(t *testing.T, q *reqRig) { q.updateVol(t, map[string]interface{}{"status": "banned"}) },
		"demotion to follower": func(t *testing.T, q *reqRig) {
			q.updateVol(t, map[string]interface{}{"role": "follower"})
		},
		"the row deleted": func(t *testing.T, q *reqRig) {
			mustExec(t, q.db, `DELETE FROM memberships WHERE node_id = ? AND user_id = ?`, q.nodeID, q.vol1ID)
		},
	}
	for name, end := range endings {
		t.Run(name, func(t *testing.T) {
			q := newReqRig(t)
			mustExec(t, q.db, `UPDATE nodes SET governance_config = json_set(governance_config, '$.decision_method', 'admin') WHERE id = ?`, q.nodeID)
			open := q.seed(t)
			done := q.seed(t)
			mustExec(t, q.db, `UPDATE help_request_helpers SET accepted_at = 'x', given_at = 'x' WHERE request_id = ? AND user_id = ?`, done, q.vol1ID)
			// The same person on a request of another patch, which nothing
			// here ends.
			createTestMembership(t, q.db, q.vol1ID, q.elsewhereNodeID, "member", "active")
			mustExec(t, q.db, `INSERT INTO help_kinds (id, node_id, name, created_at, updated_at) VALUES ('ek', ?, 'Meals', 'x', 'x')`, q.elsewhereNodeID)
			mustExec(t, q.db, `INSERT INTO help_recipients (id, node_id, name, contact, created_at, updated_at) VALUES ('er', ?, 'A', 'B', 'x', 'x')`, q.elsewhereNodeID)
			mustExec(t, q.db, `INSERT INTO help_requests (id, node_id, kind_id, recipient_id, state, created_at, updated_at) VALUES ('eq', ?, 'ek', 'er', 'open', 'x', 'x')`, q.elsewhereNodeID)
			mustExec(t, q.db, `INSERT INTO help_request_helpers (request_id, user_id, assigned_at) VALUES ('eq', ?, 'x')`, q.vol1ID)

			end(t, q)

			if n := q.count(t, `SELECT COUNT(*) FROM help_request_helpers WHERE request_id = ? AND user_id = ?`, open, q.vol1ID); n != 0 {
				t.Error("the person is still on a request they had not helped on")
			}
			if n := q.count(t, `SELECT COUNT(*) FROM help_request_helpers WHERE request_id = ? AND user_id = ?`, done, q.vol1ID); n != 1 {
				t.Error("the record of help they gave went too")
			}
			if n := q.count(t, `SELECT COUNT(*) FROM help_request_helpers WHERE request_id = 'eq'`); n != 1 {
				t.Error("their place on another patch's request went too")
			}
			if n := q.count(t, `SELECT COUNT(*) FROM help_request_helpers WHERE request_id = ? AND user_id = ?`, open, q.vol2ID); n != 1 {
				t.Error("somebody else on the same request went too")
			}
			// The request stays open, with nobody accepted short of its
			// hands, on the coordinator's list.
			got := q.ok(t, "GET", reqOne, open, nil, q.memberTok, http.StatusOK)
			if got["state"] != "open" || got["unfilled"] != true {
				t.Errorf("the request after: %v", got)
			}
		})
	}
}

func (q *reqRig) updateVol(t *testing.T, body map[string]interface{}) {
	t.Helper()
	w := q.do(t, "PATCH", "/api/v1/nodes/{slug}/members/{userId}", "/api/v1/nodes/room/members/"+q.vol1ID, body, q.adminTok, handler.UpdateMember(q.db))
	if w.Code != http.StatusOK {
		t.Fatalf("update member %v: %d %s", body, w.Code, w.Body.String())
	}
}

// Writing to a row that was never a membership, or a promotion, takes
// nobody off anything.
func TestWhatIsNotAnEndingTakesNobodyOff(t *testing.T) {
	q := newReqRig(t)
	id := q.seed(t)
	for _, change := range []string{`role = 'admin'`, `visible = 0`, `role = 'member'`, `status = status`} {
		mustExec(t, q.db, `UPDATE memberships SET `+change+` WHERE node_id = ? AND user_id = ?`, q.nodeID, q.vol1ID)
	}
	mustExec(t, q.db, `UPDATE memberships SET status = status WHERE node_id = ? AND user_id = ?`, q.nodeID, q.followerID)
	if n := q.count(t, `SELECT COUNT(*) FROM help_request_helpers WHERE request_id = ?`, id); n != 2 {
		t.Errorf("%d on the request, want 2", n)
	}
}

// An interim ban holds the person's place until the vote settles: back as
// they were if it fails, off it if it carries.
func TestAnInterimBanKeepsAPlaceOnARequestUnlessTheVoteCarries(t *testing.T) {
	held := func(t *testing.T, slug string, extra map[string]any) (adminDecidesRig, string) {
		t.Helper()
		rig := newTemplateRig(t, "casual", slug)
		mustExec(t, rig.db, `INSERT INTO help_kinds (id, node_id, name, created_at, updated_at) VALUES ('k-'||?, ?, 'Rides', 'x', 'x')`, slug, rig.nodeID)
		mustExec(t, rig.db, `INSERT INTO help_recipients (id, node_id, name, contact, created_at, updated_at) VALUES ('r-'||?, ?, 'A', 'B', 'x', 'x')`, slug, rig.nodeID)
		mustExec(t, rig.db, `INSERT INTO help_requests (id, node_id, kind_id, recipient_id, state, created_at, updated_at) VALUES ('q-'||?, ?, 'k-'||?, 'r-'||?, 'open', 'x', 'x')`, slug, rig.nodeID, slug, slug)
		mustExec(t, rig.db, `INSERT INTO help_request_helpers (request_id, user_id, assigned_at, accepted_at) VALUES ('q-'||?, ?, 'x', 'x')`, slug, rig.memberID)
		body := map[string]any{"interim_ban": true}
		for k, v := range extra {
			body[k] = v
		}
		code, id := proposeRemoval(t, rig, rig.adminTok, rig.memberID, body)
		if code != http.StatusCreated {
			t.Fatalf("interim ban: %d %s", code, id)
		}
		return rig, id
	}
	on := func(t *testing.T, rig adminDecidesRig) int {
		t.Helper()
		var n int
		if err := rig.db.QueryRow(`SELECT COUNT(*) FROM help_request_helpers WHERE user_id = ?`, rig.memberID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	t.Run("the vote fails", func(t *testing.T) {
		rig, id := held(t, "hrb-fail", nil)
		if on(t, rig) != 1 {
			t.Fatal("held out while the members vote, the place went")
		}
		voteOn(t, rig.db, id, rig.member2Tok, "reject")
		settle(t, rig.db, id)
		if on(t, rig) != 1 {
			t.Error("back as they were, without their place")
		}
	})
	t.Run("the vote carries", func(t *testing.T) {
		rig, id := held(t, "hrb-carry", nil)
		voteOn(t, rig.db, id, rig.adminTok, "approve")
		voteOn(t, rig.db, id, rig.member2Tok, "approve")
		settle(t, rig.db, id)
		if on(t, rig) != 0 {
			t.Error("removed by the vote, still on the request")
		}
	})
}

// Thirty days after a request closes its details are erased, and not a day
// before; the person's name goes once no other request of theirs holds it.
func TestTheSweepErasesAClosedRequestAfterThirtyDays(t *testing.T) {
	q := newReqRig(t)
	phoned := helpBody{"for": helpBody{"name": "Mrs A", "contact": "555"}, "description": "Soup", "address": "1 King St"}
	old := q.ask(t, q.memberTok, phoned)
	recent := q.ask(t, q.memberTok, phoned)
	q.ok(t, "POST", reqWithdraw, old, nil, q.memberTok, http.StatusOK)
	q.ok(t, "POST", reqReview, recent, helpBody{"action": "decline", "message": "Sorry"}, q.memberTok, http.StatusOK)
	day := func(n int) string {
		return time.Now().UTC().Add(-time.Duration(n) * 24 * time.Hour).Format(time.RFC3339)
	}
	mustExec(t, q.db, `UPDATE help_requests SET closed_at = ? WHERE id = ?`, day(31), old)
	mustExec(t, q.db, `UPDATE help_requests SET closed_at = ? WHERE id = ?`, day(29), recent)

	handler.RunHourlySweeps(q.db)

	var desc, addr, msg string
	var erased *string
	if err := q.db.QueryRow(`SELECT description, address, declined_message, erased_at FROM help_requests WHERE id = ?`, old).Scan(&desc, &addr, &msg, &erased); err != nil {
		t.Fatal(err)
	}
	if desc != "" || addr != "" || erased == nil {
		t.Errorf("31 days closed: %q %q %v", desc, addr, erased)
	}
	if err := q.db.QueryRow(`SELECT description, address, declined_message, erased_at FROM help_requests WHERE id = ?`, recent).Scan(&desc, &addr, &msg, &erased); err != nil {
		t.Fatal(err)
	}
	if desc != "Soup" || msg != "Sorry" || erased != nil {
		t.Errorf("29 days closed is kept: %q %q %v", desc, msg, erased)
	}
	// What is kept: the kind, the dates, how it ended, who took it down.
	got := q.ok(t, "GET", reqOne, old, nil, q.memberTok, http.StatusOK)
	if got["erased"] != true || got["state"] != "withdrawn" || got["kind_name"] != "Snow" || got["entered_by_name"] != "nbmember" || got["recipient"].(map[string]interface{})["name"] != "" {
		t.Errorf("an erased request: %v", got)
	}

	// A person with another request still open keeps their name until it
	// closes too.
	first := q.ask(t, q.askerTok, nil)
	second := q.ask(t, q.askerTok, nil)
	_ = second
	q.ok(t, "POST", reqWithdraw, first, nil, q.askerTok, http.StatusOK)
	mustExec(t, q.db, `UPDATE help_recipients SET name = 'kept', contact = 'kept' WHERE user_id = ?`, q.askerID)
	mustExec(t, q.db, `UPDATE help_requests SET closed_at = ? WHERE id = ?`, day(40), first)
	handler.RunHourlySweeps(q.db)
	var name string
	if err := q.db.QueryRow(`SELECT name FROM help_recipients WHERE user_id = ?`, q.askerID).Scan(&name); err != nil || name != "kept" {
		t.Errorf("a recipient with an open request lost their name: %q %v", name, err)
	}
}

// Deleting an account withdraws and erases what the person asked for, takes
// them off the help they had not given, and keeps what they did.
func TestAccountDeletionErasesARecipientAndKeepsTheActs(t *testing.T) {
	q := newReqRig(t)
	asked := q.ask(t, q.askerTok, nil)
	q.ok(t, "POST", reqReview, asked, helpBody{"action": "open"}, q.memberTok, http.StatusOK)
	q.ok(t, "PUT", reqHelpers, asked, helpBody{"user_ids": []string{q.vol1ID}}, q.memberTok, http.StatusOK)
	// The asker is also a volunteer, on somebody else's request, given and
	// not given.
	q.approve(t, q.askerID, q.southeast)
	given := q.ask(t, q.plainTok, nil)
	q.ok(t, "POST", reqReview, given, helpBody{"action": "open"}, q.memberTok, http.StatusOK)
	q.ok(t, "PUT", reqHelpers, given, helpBody{"user_ids": []string{q.askerID}}, q.memberTok, http.StatusOK)
	q.ok(t, "POST", reqAccept, given, nil, q.askerTok, http.StatusOK)
	q.ok(t, "POST", reqGiven, given, nil, q.askerTok, http.StatusOK)
	pending := q.ask(t, q.plainTok, nil)
	q.ok(t, "POST", reqReview, pending, helpBody{"action": "open"}, q.memberTok, http.StatusOK)
	q.ok(t, "PUT", reqHelpers, pending, helpBody{"user_ids": []string{q.askerID}}, q.memberTok, http.StatusOK)

	if w := deleteMe(t, q.db, q.askerTok, "nbasks"); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	var state, desc string
	var erased *string
	if err := q.db.QueryRow(`SELECT state, description, erased_at FROM help_requests WHERE id = ?`, asked).Scan(&state, &desc, &erased); err != nil {
		t.Fatal(err)
	}
	if state != "withdrawn" || desc != "" || erased == nil {
		t.Errorf("their own request: %s %q %v", state, desc, erased)
	}
	if n := q.count(t, `SELECT COUNT(*) FROM help_recipients WHERE user_id = ?`, q.askerID); n != 0 {
		t.Error("a recipient row still names the deleted account")
	}
	if n := q.count(t, `SELECT COUNT(*) FROM help_request_helpers WHERE request_id = ?`, asked); n != 0 {
		t.Error("a volunteer is still on a withdrawn request")
	}
	if n := q.count(t, `SELECT COUNT(*) FROM help_request_helpers WHERE user_id = ? AND request_id = ?`, q.askerID, given); n != 1 {
		t.Error("the record of help they gave went")
	}
	if n := q.count(t, `SELECT COUNT(*) FROM help_request_helpers WHERE user_id = ? AND request_id = ?`, q.askerID, pending); n != 0 {
		t.Error("they are still on help they had not given")
	}
	// A coordinator's acts name the tombstone.
	if w := deleteMe(t, q.db, q.memberTok, "nbmember"); w.Code != http.StatusOK {
		t.Fatalf("delete coordinator: %d %s", w.Code, w.Body.String())
	}
	if n := q.count(t, `SELECT COUNT(*) FROM help_requests WHERE reviewed_by = ?`, q.memberID); n != 3 {
		t.Errorf("the requests the coordinator opened still say so: %d", n)
	}
	got := q.ok(t, "GET", reqOne, pending, nil, q.adminTok, http.StatusOK)
	if got["reviewed_by_name"] != handler.DeletedAccountName {
		t.Errorf("reviewed by: %v", got["reviewed_by_name"])
	}
}

// The personal export carries a person's own requests and the ones they
// helped on, and never another person's name, contact or address.
func TestThePersonalExportCarriesRequestsAskedAndHelped(t *testing.T) {
	q := newReqRig(t)
	q.ask(t, q.vol1Tok, helpBody{"description": "My own", "address": "My door"})
	theirs := q.ask(t, q.askerTok, helpBody{"description": "SECRET-NEED", "address": "SECRET-DOOR"})
	q.ok(t, "POST", reqReview, theirs, helpBody{"action": "open"}, q.memberTok, http.StatusOK)
	q.ok(t, "PUT", reqHelpers, theirs, helpBody{"user_ids": []string{q.vol1ID}}, q.memberTok, http.StatusOK)
	q.ok(t, "POST", reqAccept, theirs, nil, q.vol1Tok, http.StatusOK)

	w := requestExport(t, q.db, q.vol1Tok)
	doc := decodeJSON(t, w)
	asked := exportSection(t, doc, "help_requests_asked")
	if len(asked) != 1 || asked[0].(map[string]interface{})["description"] != "My own" || asked[0].(map[string]interface{})["address"] != "My door" {
		t.Errorf("their own request: %v", asked)
	}
	helped := exportSection(t, doc, "help_requests_helped")
	if len(helped) != 1 || helped[0].(map[string]interface{})["kind_name"] != "Snow" || helped[0].(map[string]interface{})["accepted_at"] == nil {
		t.Errorf("the request they help on: %v", helped)
	}
	if strings.Contains(w.Body.String(), "SECRET") || strings.Contains(w.Body.String(), "nbasks") {
		t.Errorf("the export carries the other person's details")
	}
}

// The person's own list: what they asked for, read as their own, and what
// they were put on, read as offered until they accept.
func TestMyRequestsAreWhatIAskedAndWhatIHelpOn(t *testing.T) {
	q := newReqRig(t)
	id := q.seed(t)
	mine := q.ok(t, "GET", reqMine, "", nil, q.askerTok, http.StatusOK)
	asked := mine["asked"].([]interface{})
	if len(asked) != 1 || asked[0].(map[string]interface{})["view"] != "own" || len(mine["helping"].([]interface{})) != 0 {
		t.Errorf("the asker's: %v", mine)
	}
	if mine["limit"] != float64(100) || mine["asked_truncated"] != false {
		t.Errorf("the cap is stated: %v", mine)
	}
	for tok, view := range map[string]string{q.vol1Tok: "offered", q.vol2Tok: "helping"} {
		got := q.ok(t, "GET", reqMine, "", nil, tok, http.StatusOK)["helping"].([]interface{})
		if len(got) != 1 || got[0].(map[string]interface{})["view"] != view || got[0].(map[string]interface{})["id"] != id {
			t.Errorf("%s: %v", view, got)
		}
	}
}
