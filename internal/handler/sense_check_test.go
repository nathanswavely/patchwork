package handler_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// A sense check asks and decides nothing
// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
//
// A sense check is `status = 'open'` with a clock, which is exactly what a
// good deal of code takes to mean "an open vote". These tests are the other
// half of every guard that tells it otherwise.

type senseRig struct {
	adminDecidesRig
	followerID, followerTok string
	strangerID, strangerTok string
}

func newSenseRig(t *testing.T, template, slug string) senseRig {
	t.Helper()
	base := newTemplateRig(t, template, slug)
	follower, followerTok := createTestUser(t, base.db, slug+"_follower", "member")
	createTestMembership(t, base.db, follower.ID, base.nodeID, "follower", "active")
	stranger, strangerTok := createTestUser(t, base.db, slug+"_stranger", "member")
	return senseRig{
		adminDecidesRig: base,
		followerID:      follower.ID, followerTok: followerTok,
		strangerID: stranger.ID, strangerTok: strangerTok,
	}
}

func (r senseRig) ask(t *testing.T, token string, extra map[string]interface{}) (int, map[string]interface{}) {
	t.Helper()
	body := map[string]interface{}{"title": "Is Tuesday right?", "body": "Would a Tuesday suit you?", "sense_check": true}
	for k, v := range extra {
		body[k] = v
	}
	return createProposal(t, r.db, r.slug, token, body)
}

func (r senseRig) mustAsk(t *testing.T, token string) string {
	t.Helper()
	code, p := r.ask(t, token, nil)
	if code != http.StatusCreated {
		t.Fatalf("ask: %d %v", code, p)
	}
	return p["id"].(string)
}

func answerOn(t *testing.T, db *database.DB, id, token, answer string) (int, string) {
	t.Helper()
	r := authedRequest("PUT", "/api/v1/proposals/"+id+"/sense-answer", map[string]string{"answer": answer}, token)
	w := serveMux(t, db, "PUT", "/api/v1/proposals/{id}/sense-answer", handler.AnswerSenseCheck(db), r)
	return w.Code, w.Body.String()
}

func takeBackOn(t *testing.T, db *database.DB, id, token string) int {
	t.Helper()
	r := authedRequest("DELETE", "/api/v1/proposals/"+id+"/sense-answer", nil, token)
	return serveMux(t, db, "DELETE", "/api/v1/proposals/{id}/sense-answer", handler.TakeBackSenseAnswer(db), r).Code
}

// readSense is GET /proposals/{id} with the optional-auth wrapper the real
// route has, so a signed-out or roleless reader can be asked too.
func readSense(t *testing.T, db *database.DB, id, token string) (int, map[string]interface{}) {
	t.Helper()
	r := authedRequest("GET", "/api/v1/proposals/"+id, nil, token)
	w := serveOptionalAuthMux(t, db, "GET", "/api/v1/proposals/{id}", handler.GetProposal(db), r)
	if w.Code != http.StatusOK {
		return w.Code, nil
	}
	return w.Code, decodeJSON(t, w)
}

func senseOf(t *testing.T, db *database.DB, id, token string) map[string]interface{} {
	t.Helper()
	code, p := readSense(t, db, id, token)
	if code != http.StatusOK {
		t.Fatalf("read %s: %d", id, code)
	}
	sc, ok := p["sense_check"].(map[string]interface{})
	if !ok {
		t.Fatalf("no sense_check object on %v", p)
	}
	return sc
}

func listAs(t *testing.T, db *database.DB, slug, token, status string) map[string]interface{} {
	t.Helper()
	r := authedRequest("GET", "/api/v1/nodes/"+slug+"/proposals?status="+status, nil, token)
	w := serveOptionalAuthMux(t, db, "GET", "/api/v1/nodes/{slug}/proposals", handler.ListProposals(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	return decodeJSON(t, w)
}

func listedIDs(list map[string]interface{}) map[string]bool {
	out := map[string]bool{}
	items, _ := list["items"].([]interface{})
	for _, it := range items {
		m, _ := it.(map[string]interface{})
		if id, _ := m["id"].(string); id != "" {
			out[id] = true
		}
	}
	return out
}

func countOf(t *testing.T, sc map[string]interface{}, answer string) int {
	t.Helper()
	counts, _ := sc["counts"].(map[string]interface{})
	n, _ := counts[answer].(float64)
	return int(n)
}

func rowCount(t *testing.T, db *database.DB, q string, args ...interface{}) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", q, err)
	}
	return n
}

// --- creation -------------------------------------------------------------

// Born sounding on every template, by an admin and by a member, and never as
// an admin's direct change or a member's request to the maintainer.
func TestSenseCheck_BornSoundingOnEveryTemplate(t *testing.T) {
	for _, template := range []string{"minimal", "casual", "collaborative", "formal"} {
		for _, role := range []string{"admin", "member"} {
			t.Run(template+"/"+role, func(t *testing.T) {
				rig := newSenseRig(t, template, "sc-"+template+"-"+role)
				token := rig.adminTok
				if role == "member" {
					token = rig.memberTok
				}
				code, p := rig.ask(t, token, nil)
				if code != http.StatusCreated {
					t.Fatalf("create: %d %v", code, p)
				}
				if p["state"] != "sounding" || p["status"] != "open" || p["sense_check"] != true {
					t.Errorf("born %v/%v sense_check=%v, want open/sounding/true", p["status"], p["state"], p["sense_check"])
				}
				if p["proposal_type"] != "other" {
					t.Errorf("proposal_type = %v, want other", p["proposal_type"])
				}
				if p["voting_ends_at"] == nil {
					t.Error("a sense check has a window")
				}
				got := rig.db
				id := p["id"].(string)
				var terms string
				if err := got.QueryRow(`SELECT COALESCE(voting_terms,'') FROM proposals WHERE id = ?`, id).Scan(&terms); err != nil {
					t.Fatal(err)
				}
				if terms == "" || strings.Contains(terms, "reject_needs_reason") {
					t.Errorf("voting_terms must be photographed without reject_needs_reason: %q", terms)
				}
				// The minimal template carries a window of 0; it must not
				// mean "already over".
				if hours := p["duration_hours"].(float64); hours <= 0 {
					t.Errorf("duration_hours = %v", hours)
				}
			})
		}
	}
}

func TestSenseCheck_DurationAndPatchDefault(t *testing.T) {
	rig := newSenseRig(t, "collaborative", "sc-dur")
	code, p := rig.ask(t, rig.memberTok, map[string]interface{}{"duration_hours": 24})
	if code != http.StatusCreated || p["duration_hours"].(float64) != 24 {
		t.Fatalf("explicit duration: %d %v", code, p)
	}
	id := rig.mustAsk(t, rig.memberTok)
	_, got := readSense(t, rig.db, id, rig.memberTok)
	if got["duration_hours"].(float64) != 168 {
		t.Errorf("the patch default is 168 hours, got %v", got["duration_hours"])
	}
	min := newSenseRig(t, "minimal", "sc-dur-min")
	_, q := min.ask(t, min.memberTok, nil)
	if q["duration_hours"].(float64) != 72 {
		t.Errorf("a default of 0 means 72, got %v", q["duration_hours"])
	}
}

// Where the patch decides at meetings (docs/adr/053) a proposal is born
// without a ballot; a sense check is not a ballot, so it is born sounding.
func TestSenseCheck_BornSoundingWhereTheVenueIsElsewhere(t *testing.T) {
	db := setupTestDB(t)
	admin, adminTok := createTestUser(t, db, "scv_admin", "member")
	member, memberTok := createTestUser(t, db, "scv_member", "member")
	nodeID := proposalsElsewhereNode(t, db, admin.ID, "Venue", "sc-venue")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, member.ID, nodeID, "member", "active")

	for _, tok := range []string{adminTok, memberTok} {
		code, p := createProposal(t, db, "sc-venue", tok, map[string]interface{}{"title": "Ask", "sense_check": true})
		if code != http.StatusCreated || p["state"] != "sounding" {
			t.Fatalf("elsewhere: %d %v", code, p)
		}
		if p["voting_ends_at"] == nil {
			t.Error("a sense check has a clock even where the patch has no ballot")
		}
		id := p["id"].(string)
		if c, _ := answerOn(t, db, id, memberTok, "good"); c != http.StatusOK {
			t.Errorf("a member may answer on an elsewhere patch, got %d", c)
		}
	}
}

func TestSenseCheck_RefusesWhatMakesItADecision(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-fields")
	for name, extra := range map[string]map[string]interface{}{
		"target_doc":     {"target_doc": "Charter"},
		"proposed_body":  {"proposed_body": "text"},
		"target_user_id": {"target_user_id": rig.memberID},
		"removal":        {"removal": "remove"},
		"ban_days":       {"ban_days": 3},
		"interim_ban":    {"interim_ban": true},
		"put_to_vote":    {"put_to_vote": true},
		"proposal_type":  {"proposal_type": "action"},
	} {
		code, body := rig.ask(t, rig.adminTok, extra)
		if code != http.StatusBadRequest {
			t.Errorf("%s: %d %v, want 400", name, code, body)
		} else if !strings.Contains(body["error"].(string), "only a title and a description") {
			t.Errorf("%s: %v", name, body["error"])
		}
	}
	if code, p := rig.ask(t, rig.adminTok, map[string]interface{}{"proposal_type": "other"}); code != http.StatusCreated {
		t.Errorf("proposal_type other is the one it is: %d %v", code, p)
	}
	if _, err := rig.db.Exec(`DELETE FROM proposals WHERE node_id = ?`, rig.nodeID); err != nil {
		t.Fatal(err)
	}
	if code, _ := createProposal(t, rig.db, rig.slug, rig.adminTok, map[string]interface{}{"sense_check": true}); code != http.StatusBadRequest {
		t.Errorf("a title is still required, got %d", code)
	}
	if n := rowCount(t, rig.db, `SELECT COUNT(*) FROM proposals WHERE node_id = ?`, rig.nodeID); n != 0 {
		t.Errorf("a refused sense check left %d rows", n)
	}
}

func TestSenseCheck_WhoMayAsk(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-ask")
	for name, tok := range map[string]string{"follower": rig.followerTok, "stranger": rig.strangerTok, "instance admin": rig.instanceTok} {
		if code, _ := rig.ask(t, tok, nil); code != http.StatusForbidden {
			t.Errorf("%s asking: %d, want 403", name, code)
		}
	}
}

// --- answering ------------------------------------------------------------

func TestSenseCheck_AnswerChangeTakeBackAndCount(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-answer")
	id := rig.mustAsk(t, rig.adminTok)

	sc := senseOf(t, rig.db, id, rig.memberTok)
	if sc["open"] != true || sc["can_answer"] != true || sc["my_answer"] != nil || sc["members"].(float64) != 3 {
		t.Fatalf("before answering: %v", sc)
	}
	if code, body := answerOn(t, rig.db, id, rig.memberTok, "good"); code != http.StatusOK {
		t.Fatalf("answer: %d %s", code, body)
	}
	if code, _ := answerOn(t, rig.db, id, rig.member2Tok, "rethink"); code != http.StatusOK {
		t.Fatal("member2 answer")
	}
	if code, _ := answerOn(t, rig.db, id, rig.adminTok, "better"); code != http.StatusOK {
		t.Fatal("admin answer")
	}
	sc = senseOf(t, rig.db, id, rig.memberTok)
	if sc["my_answer"] != "good" || sc["answered"].(float64) != 3 ||
		countOf(t, sc, "good") != 1 || countOf(t, sc, "better") != 1 || countOf(t, sc, "rethink") != 1 {
		t.Errorf("after three answers: %v", sc)
	}

	// Changing an answer replaces it.
	if code, _ := answerOn(t, rig.db, id, rig.memberTok, "rethink"); code != http.StatusOK {
		t.Fatal("change")
	}
	sc = senseOf(t, rig.db, id, rig.memberTok)
	if sc["my_answer"] != "rethink" || countOf(t, sc, "rethink") != 2 || countOf(t, sc, "good") != 0 || sc["answered"].(float64) != 3 {
		t.Errorf("after changing: %v", sc)
	}

	// Taking it back removes it.
	if code := takeBackOn(t, rig.db, id, rig.memberTok); code != http.StatusOK {
		t.Fatalf("take back: %d", code)
	}
	sc = senseOf(t, rig.db, id, rig.memberTok)
	if sc["my_answer"] != nil || sc["answered"].(float64) != 2 || countOf(t, sc, "rethink") != 1 {
		t.Errorf("after taking back: %v", sc)
	}

	// A bad answer is a 400, and nothing is written.
	if code, _ := answerOn(t, rig.db, id, rig.memberTok, "yes"); code != http.StatusBadRequest {
		t.Errorf("bad answer: %d", code)
	}
}

func TestSenseCheck_CanAnswerPerRoleAndRefusals(t *testing.T) {
	rig := newSenseRig(t, "formal", "sc-roles") // tenure 30 days, and members here are old; admins too
	openGovernanceRecord(t, rig.db, rig.nodeID)
	id := rig.mustAsk(t, rig.memberTok)

	for name, tc := range map[string]struct {
		tok string
		can bool
	}{
		"admin": {rig.adminTok, true}, "member": {rig.memberTok, true},
		"follower": {rig.followerTok, false}, "stranger": {rig.strangerTok, false}, "instance admin": {rig.instanceTok, false},
	} {
		if got := senseOf(t, rig.db, id, tc.tok)["can_answer"]; got != tc.can {
			t.Errorf("%s can_answer = %v, want %v", name, got, tc.can)
		}
		code, _ := answerOn(t, rig.db, id, tc.tok, "good")
		if tc.can && code != http.StatusOK {
			t.Errorf("%s answer: %d", name, code)
		}
		if !tc.can && code != http.StatusForbidden {
			t.Errorf("%s answer: %d, want 403", name, code)
		}
		if !tc.can {
			if code := takeBackOn(t, rig.db, id, tc.tok); code != http.StatusForbidden {
				t.Errorf("%s take back: %d, want 403", name, code)
			}
		}
	}
}

// A new member answers at once: tenure stops a vote being packed and there
// is no vote.
func TestSenseCheck_NoTenureWait(t *testing.T) {
	rig := newSenseRig(t, "formal", "sc-tenure")
	fresh, freshTok := createTestUser(t, rig.db, "sc_tenure_fresh", "member")
	createTestMembership(t, rig.db, fresh.ID, rig.nodeID, "member", "active")
	id := rig.mustAsk(t, rig.adminTok)
	if code, body := answerOn(t, rig.db, id, freshTok, "good"); code != http.StatusOK {
		t.Fatalf("a member of a day answers: %d %s", code, body)
	}
}

// Where the record is closed a roleless caller is told nothing exists.
func TestSenseCheck_ClosedRecordIsA404ToOutsiders(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-closed")
	id := rig.mustAsk(t, rig.adminTok)
	if code, _ := answerOn(t, rig.db, id, rig.strangerTok, "good"); code != http.StatusNotFound {
		t.Errorf("stranger answering a closed record: %d, want 404", code)
	}
	if code := takeBackOn(t, rig.db, id, rig.strangerTok); code != http.StatusNotFound {
		t.Errorf("stranger taking back on a closed record: %d, want 404", code)
	}
	// An instance admin reads a closed record as the proposal's own gate lets
	// them (canReadProposal), and is still refused: answering is a member's.
	if code, _ := answerOn(t, rig.db, id, rig.instanceTok, "good"); code != http.StatusForbidden {
		t.Errorf("instance admin answering: %d, want 403", code)
	}
	if code := takeBackOn(t, rig.db, id, rig.instanceTok); code != http.StatusForbidden {
		t.Errorf("instance admin taking back: %d, want 403", code)
	}
	if code, _ := answerOn(t, rig.db, "no-such-id", rig.memberTok, "good"); code != http.StatusNotFound {
		t.Errorf("unknown id: %d", code)
	}
}

func TestSenseCheck_AnsweringAnOrdinaryProposalIs409(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-ordinary")
	_, p := createProposal(t, rig.db, rig.slug, rig.adminTok, map[string]interface{}{"title": "Paint", "proposal_type": "action"})
	if code, body := answerOn(t, rig.db, p["id"].(string), rig.memberTok, "good"); code != http.StatusConflict || !strings.Contains(body, "not a sense check") {
		t.Errorf("answering an ordinary proposal: %d %s", code, body)
	}
	_, got := readSense(t, rig.db, p["id"].(string), rig.memberTok)
	if _, present := got["sense_check"]; present {
		t.Error("`sense_check` is absent from an ordinary proposal's payload")
	}
}

// --- nobody is named ------------------------------------------------------

func TestSenseCheck_NobodyIsNamed(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-names")
	openGovernanceRecord(t, rig.db, rig.nodeID)
	id := rig.mustAsk(t, rig.adminTok)
	answerOn(t, rig.db, id, rig.memberTok, "good")
	answerOn(t, rig.db, id, rig.member2Tok, "better")

	// A hidden membership is indistinguishable: counts only.
	if _, err := rig.db.Exec(`UPDATE memberships SET visible = 0 WHERE user_id = ?`, rig.memberID); err != nil {
		t.Fatal(err)
	}

	for name, tok := range map[string]string{"admin": rig.adminTok, "member": rig.memberTok, "stranger": rig.strangerTok, "anonymous": ""} {
		code, p := readSense(t, rig.db, id, tok)
		if code != http.StatusOK {
			t.Fatalf("%s read: %d", name, code)
		}
		raw, err := json.Marshal(p["sense_check"])
		if err != nil {
			t.Fatal(err)
		}
		for _, leak := range []string{rig.memberID, rig.member2ID, rig.adminID, "sc-names_member", "sc-names_member2", "user_id", "username", "display_name"} {
			if strings.Contains(string(raw), leak) {
				t.Errorf("%s: the sense_check object names %q: %s", name, leak, raw)
			}
		}
		if voters, ok := p["voters"].([]interface{}); !ok || len(voters) != 0 {
			t.Errorf("%s: voters = %v, want []", name, p["voters"])
		}
	}
}

// The ballot fields are inert and say so, whatever the viewer holds.
func TestSenseCheck_BallotFieldsAreInert(t *testing.T) {
	for _, template := range []string{"minimal", "casual", "formal"} {
		rig := newSenseRig(t, template, "sc-inert-"+template)
		id := rig.mustAsk(t, rig.adminTok)
		for _, tok := range []string{rig.adminTok, rig.memberTok} {
			_, p := readSense(t, rig.db, id, tok)
			for k, want := range map[string]interface{}{
				"can_vote": false, "can_decide": false, "advisory": false, "closes_on_turnout": false,
				"reject_needs_reason": false, "voter_names": "shown", "my_vote": "", "could_have_voted": false,
			} {
				if p[k] != want {
					t.Errorf("%s: %s = %v, want %v", template, k, p[k], want)
				}
			}
			if cb, ok := p["closing_ballots"].([]interface{}); !ok || len(cb) != 0 {
				t.Errorf("closing_ballots = %v", p["closing_ballots"])
			}
			if p["approve_count"].(float64)+p["reject_count"].(float64)+p["abstain_count"].(float64) != 0 {
				t.Error("a sense check has no tally")
			}
		}
	}
}

// --- audit ------------------------------------------------------------------

// Answering, changing and taking back write no audit row at all: the log is
// read by instance admins, and a line naming who answered and when, beside a
// count that just moved, is the answer. Blocking writes none for the same reason.
func TestSenseCheck_AnsweringWritesNoAuditRow(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-audit")
	id := rig.mustAsk(t, rig.adminTok)
	before := rowCount(t, rig.db, `SELECT COUNT(*) FROM audit_log`)
	answerOn(t, rig.db, id, rig.memberTok, "rethink")
	answerOn(t, rig.db, id, rig.memberTok, "good")
	takeBackOn(t, rig.db, id, rig.memberTok)
	if after := rowCount(t, rig.db, `SELECT COUNT(*) FROM audit_log`); after != before {
		t.Errorf("answering wrote %d audit rows", after-before)
	}
	if n := rowCount(t, rig.db, `SELECT COUNT(*) FROM audit_log WHERE action LIKE 'proposal.sense_answer%'`); n != 0 {
		t.Errorf("%d sense answer audit rows", n)
	}
}

// --- closing ----------------------------------------------------------------

func TestSenseCheck_ClosesByTheSweepOnceAndTellsTheAuthor(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-sweep")
	withNotifier(t, rig.db)
	id := rig.mustAsk(t, rig.memberTok)
	answerOn(t, rig.db, id, rig.adminTok, "good")
	answerOn(t, rig.db, id, rig.member2Tok, "better")

	// Open: listed under open, not under anything settled.
	open := listedIDs(listAs(t, rig.db, rig.slug, rig.adminTok, "open"))
	if !open[id] {
		t.Fatal("an open sense check is under status=open")
	}

	endWindowRecently(t, rig.db, id)
	handler.SweepProposals(rig.db)
	handler.SweepProposals(rig.db)

	var status, state string
	if err := rig.db.QueryRow(`SELECT status, state FROM proposals WHERE id = ?`, id).Scan(&status, &state); err != nil {
		t.Fatal(err)
	}
	if status != "withdrawn" || state != "sounded" {
		t.Fatalf("after the sweep: %s/%s, want withdrawn/sounded", status, state)
	}
	if n := countNotifications(t, rig.db, rig.memberID, notifications.ProposalSenseCheckClosed, 1); n != 1 {
		t.Errorf("the author is told once, got %d", n)
	}
	var title, body string
	if err := rig.db.QueryRow(`SELECT title, body FROM notifications WHERE user_id = ? AND type = ?`,
		rig.memberID, string(notifications.ProposalSenseCheckClosed)).Scan(&title, &body); err != nil {
		t.Fatal(err)
	}
	if title != "Sense check closed: Is Tuesday right?" ||
		body != "Looks good: 1. Could be better: 1. Needs a rethink: 0. 2 of 3 members answered." {
		t.Errorf("notification = %q / %q", title, body)
	}
	if n := countNotifications(t, rig.db, rig.adminID, notifications.ProposalSenseCheckClosed, 0); n != 0 {
		t.Errorf("only the author is told, admin got %d", n)
	}
	if n := rowCount(t, rig.db, `SELECT COUNT(*) FROM proposals WHERE id = ? AND (applied_at IS NOT NULL OR declined_by IS NOT NULL)`, id); n != 0 {
		t.Error("closing decided something")
	}
	if n := rowCount(t, rig.db, `SELECT COUNT(*) FROM audit_log WHERE entity_id = ? AND action = 'proposal.resolved'`, id); n != 0 {
		t.Error("a sense check was resolved")
	}

	// Closed: under all, never under a decision's filters.
	for _, f := range []string{"approved", "rejected", "not_decided", "open"} {
		if listedIDs(listAs(t, rig.db, rig.slug, rig.adminTok, f))[id] {
			t.Errorf("a closed sense check is listed under %s", f)
		}
	}
	if !listedIDs(listAs(t, rig.db, rig.slug, rig.adminTok, "all"))[id] {
		t.Error("a closed sense check is listed under all")
	}

	// And answering is over.
	if code, body := answerOn(t, rig.db, id, rig.memberTok, "good"); code != http.StatusConflict || !strings.Contains(body, "has closed") {
		t.Errorf("answering after close: %d %s", code, body)
	}
	sc := senseOf(t, rig.db, id, rig.adminTok)
	if sc["open"] != false || sc["can_answer"] != false || sc["answered"].(float64) != 2 {
		t.Errorf("a closed sense check keeps its counts and takes no more: %v", sc)
	}
}

func TestSenseCheck_ClosesLazilyOnReadAndOnList(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-lazy")
	withNotifier(t, rig.db)
	byRead := rig.mustAsk(t, rig.memberTok)
	byList := rig.mustAsk(t, rig.memberTok)
	endWindowRecently(t, rig.db, byRead)
	endWindowRecently(t, rig.db, byList)

	_, p := readSense(t, rig.db, byRead, rig.adminTok)
	if p["state"] != "sounded" || p["status"] != "withdrawn" {
		t.Errorf("a read after the window: %v/%v", p["status"], p["state"])
	}
	// The list closes the one it passes over.
	list := listAs(t, rig.db, rig.slug, rig.adminTok, "all")
	for _, it := range list["items"].([]interface{}) {
		m := it.(map[string]interface{})
		if m["id"] == byList && (m["state"] != "sounded" || m["sense_check"] != true) {
			t.Errorf("the list says %v for a sense check past its window", m["state"])
		}
	}
	// Read it again, and sweep: once, not repeatedly.
	readSense(t, rig.db, byRead, rig.adminTok)
	handler.SweepProposals(rig.db)
	if n := countNotifications(t, rig.db, rig.memberID, notifications.ProposalSenseCheckClosed, 2); n != 2 {
		t.Errorf("two sense checks closed, one notice each, got %d", n)
	}
}

func TestSenseCheck_WithdrawingNotifiesNobodyAndKeepsTheCounts(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-withdraw")
	withNotifier(t, rig.db)
	id := rig.mustAsk(t, rig.memberTok)
	answerOn(t, rig.db, id, rig.adminTok, "good")

	// An unrelated member may not; the author may.
	r := authedRequest("DELETE", "/api/v1/proposals/"+id, nil, rig.member2Tok)
	if w := serveMux(t, rig.db, "DELETE", "/api/v1/proposals/{id}", handler.WithdrawProposal(rig.db), r); w.Code != http.StatusForbidden {
		t.Fatalf("another member withdrawing: %d", w.Code)
	}
	r = authedRequest("DELETE", "/api/v1/proposals/"+id, nil, rig.memberTok)
	if w := serveMux(t, rig.db, "DELETE", "/api/v1/proposals/{id}", handler.WithdrawProposal(rig.db), r); w.Code != http.StatusOK {
		t.Fatalf("author withdrawing: %d", w.Code)
	}
	_, p := readSense(t, rig.db, id, rig.adminTok)
	if p["state"] != "withdrawn" || p["status"] != "withdrawn" {
		t.Errorf("after withdrawal: %v/%v", p["status"], p["state"])
	}
	sc := p["sense_check"].(map[string]interface{})
	if sc["open"] != false || countOf(t, sc, "good") != 1 {
		t.Errorf("withdrawn keeps its counts: %v", sc)
	}
	// Taking one back tells nobody: the ordinary notice is the all-members,
	// emailed one, and raise-then-withdraw would be a way to mail the patch.
	for _, uid := range []string{rig.adminID, rig.member2ID} {
		if n := countNotifications(t, rig.db, uid, notifications.ProposalRejected, 0); n != 0 {
			t.Errorf("withdrawing a sense check sent %d proposal.rejected notices", n)
		}
	}
	// The clock never closes a withdrawn one, and nobody is told it closed.
	closeWindow(t, rig.db, id)
	handler.SweepProposals(rig.db)
	if n := countNotifications(t, rig.db, rig.memberID, notifications.ProposalSenseCheckClosed, 0); n != 0 {
		t.Errorf("a withdrawn sense check sends no closing notice, got %d", n)
	}
}

// A tombstoned answerer's answer still counts: the count is the record.
// Deleting an account erases that person's answers: counts already leave out
// anyone no longer in the room, so the row would keep nothing visible and only
// preserve an attributable opinion of somebody who asked to be erased.
func TestSenseCheck_ADeletedAnswerersAnswerIsGone(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-tomb")
	id := rig.mustAsk(t, rig.adminTok)
	answerOn(t, rig.db, id, rig.memberTok, "rethink")
	answerOn(t, rig.db, id, rig.member2Tok, "good")
	if w := deleteMe(t, rig.db, rig.memberTok, "sc-tomb_member"); w.Code != http.StatusOK {
		t.Fatalf("delete account: %d %s", w.Code, w.Body.String())
	}
	sc := senseOf(t, rig.db, id, rig.adminTok)
	if countOf(t, sc, "rethink") != 0 || countOf(t, sc, "good") != 1 || sc["answered"].(float64) != 1 {
		t.Errorf("the deleted account's answer no longer counts: %v", sc)
	}
	if n := rowCount(t, rig.db, `SELECT COUNT(*) FROM sense_answers WHERE proposal_id = ? AND user_id = ?`, id, rig.memberID); n != 0 {
		t.Errorf("the erased person's answer row is still there: %d", n)
	}
	if n := rowCount(t, rig.db, `SELECT COUNT(*) FROM sense_answers WHERE proposal_id = ?`, id); n != 1 {
		t.Errorf("somebody else's answer is untouched, got %d rows", n)
	}
}

// Three answer, two leave: the page says one of one, and a leaver who comes
// back counts again.
func TestSenseCheck_CountsAreOfPeopleStillInTheRoom(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-room")
	openGovernanceRecord(t, rig.db, rig.nodeID) // so a leaver can still read the page
	id := rig.mustAsk(t, rig.adminTok)
	for _, tok := range []string{rig.adminTok, rig.memberTok, rig.member2Tok} {
		if code, _ := answerOn(t, rig.db, id, tok, "good"); code != http.StatusOK {
			t.Fatalf("answer: %d", code)
		}
	}
	if _, err := rig.db.Exec(`UPDATE memberships SET status = 'left' WHERE user_id IN (?, ?)`, rig.memberID, rig.member2ID); err != nil {
		t.Fatal(err)
	}
	sc := senseOf(t, rig.db, id, rig.adminTok)
	if sc["answered"].(float64) != 1 || sc["members"].(float64) != 1 || countOf(t, sc, "good") != 1 {
		t.Errorf("one of one: %v", sc)
	}
	// A leaver still sees their own row.
	if got := senseOf(t, rig.db, id, rig.memberTok)["my_answer"]; got != "good" {
		t.Errorf("my_answer is the viewer's own row regardless, got %v", got)
	}
	if _, err := rig.db.Exec(`UPDATE memberships SET status = 'active' WHERE user_id = ?`, rig.memberID); err != nil {
		t.Fatal(err)
	}
	sc = senseOf(t, rig.db, id, rig.adminTok)
	if sc["answered"].(float64) != 2 || sc["members"].(float64) != 2 {
		t.Errorf("a leaver who rejoins counts again: %v", sc)
	}
}

// The closing notice counts the same people.
func TestSenseCheck_TheClosingNoticeCountsPeopleStillInTheRoom(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-room-close")
	withNotifier(t, rig.db)
	id := rig.mustAsk(t, rig.memberTok)
	answerOn(t, rig.db, id, rig.adminTok, "good")
	answerOn(t, rig.db, id, rig.member2Tok, "rethink")
	if _, err := rig.db.Exec(`UPDATE memberships SET status = 'left' WHERE user_id = ?`, rig.member2ID); err != nil {
		t.Fatal(err)
	}
	endWindowRecently(t, rig.db, id)
	handler.SweepProposals(rig.db)
	if n := countNotifications(t, rig.db, rig.memberID, notifications.ProposalSenseCheckClosed, 1); n != 1 {
		t.Fatalf("closing notice: %d", n)
	}
	var body string
	if err := rig.db.QueryRow(`SELECT body FROM notifications WHERE user_id = ? AND type = ?`, rig.memberID, string(notifications.ProposalSenseCheckClosed)).Scan(&body); err != nil {
		t.Fatal(err)
	}
	if body != "Looks good: 1. Could be better: 0. Needs a rethink: 0. 1 of 2 members answered." {
		t.Errorf("body = %q", body)
	}
}

// --- notifications ----------------------------------------------------------

func TestSenseCheck_RingsMembersAsASenseCheckAndNotAsAProposal(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-ring")
	withNotifier(t, rig.db)
	id := rig.mustAsk(t, rig.adminTok)

	for name, uid := range map[string]string{"member": rig.memberID, "member2": rig.member2ID} {
		if n := countNotifications(t, rig.db, uid, notifications.ProposalSenseCheck, 1); n != 1 {
			t.Errorf("%s: proposal.sense_check = %d, want 1", name, n)
		}
		if n := countNotifications(t, rig.db, uid, notifications.ProposalNew, 0); n != 0 {
			t.Errorf("%s: proposal.new = %d, a sense check is not a new proposal", name, n)
		}
	}
	if n := countNotifications(t, rig.db, rig.followerID, notifications.ProposalSenseCheck, 0); n != 0 {
		t.Errorf("a follower is not asked: %d", n)
	}
	var title, link string
	if err := rig.db.QueryRow(`SELECT title, link FROM notifications WHERE user_id = ? AND type = ?`,
		rig.memberID, string(notifications.ProposalSenseCheck)).Scan(&title, &link); err != nil {
		t.Fatal(err)
	}
	if title != "Sense check: Is Tuesday right?" || !strings.Contains(link, id) {
		t.Errorf("notification = %q %q", title, link)
	}
	// Priority normal: it does not mail by default.
	if notifications.TypeRegistry[notifications.ProposalSenseCheck].Priority != notifications.PriorityNormal ||
		notifications.TypeRegistry[notifications.ProposalSenseCheckClosed].Priority != notifications.PriorityNormal {
		t.Error("both sense check types are normal priority")
	}
	// And answering rings nobody.
	before := rowCount(t, rig.db, `SELECT COUNT(*) FROM notifications`)
	answerOn(t, rig.db, id, rig.memberTok, "good")
	// countNotifications with want 0 lets the notifier's goroutines settle
	// first, so a zero is a real zero.
	if n := countNotifications(t, rig.db, rig.adminID, notifications.ProposalSenseCheckClosed, 0); n != 0 {
		t.Errorf("answering sent a closing notice: %d", n)
	}
	if after := rowCount(t, rig.db, `SELECT COUNT(*) FROM notifications`); after != before {
		t.Errorf("answering rang %d bells", after-before)
	}
}

// A revision reaches the people who answered, though none of them voted.
// A revision clears the answers (they were given to the old words), tells the
// people who gave them, and does it in one act.
func TestSenseCheck_ARevisionClearsAnswersAndTellsWhoGaveThem(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-revise")
	withNotifier(t, rig.db)
	id := rig.mustAsk(t, rig.memberTok)
	answerOn(t, rig.db, id, rig.adminTok, "better")

	r := authedRequest("POST", "/api/v1/proposals/"+id+"/revisions",
		map[string]interface{}{"body": "How about Wednesday?", "change_note": "Wednesday instead"}, rig.memberTok)
	if w := serveMux(t, rig.db, "POST", "/api/v1/proposals/{id}/revisions", handler.CreateRevision(rig.db), r); w.Code != http.StatusOK && w.Code != http.StatusCreated {
		t.Fatalf("revise: %d %s", w.Code, w.Body.String())
	}
	if n := rowCount(t, rig.db, `SELECT COUNT(*) FROM sense_answers WHERE proposal_id = ?`, id); n != 0 {
		t.Errorf("a revision leaves %d answers", n)
	}
	sc := senseOf(t, rig.db, id, rig.adminTok)
	if sc["answered"].(float64) != 0 || sc["my_answer"] != nil || sc["open"] != true {
		t.Errorf("after revising: %v", sc)
	}
	if n := countNotifications(t, rig.db, rig.adminID, notifications.ProposalRevised, 1); n != 1 {
		t.Fatalf("the answerer is told of the revision, got %d", n)
	}
	var title, body string
	if err := rig.db.QueryRow(`SELECT title, body FROM notifications WHERE user_id = ? AND type = ?`, rig.adminID, string(notifications.ProposalRevised)).Scan(&title, &body); err != nil {
		t.Fatal(err)
	}
	if title != "Sense check revised: Is Tuesday right?" || body != "Wednesday instead Answers were cleared; answer again if you want to." {
		t.Errorf("notice = %q / %q", title, body)
	}
	if n := countNotifications(t, rig.db, rig.member2ID, notifications.ProposalRevised, 0); n != 0 {
		t.Errorf("somebody who did not take part is not told, got %d", n)
	}
	// The history kept the old words.
	if n := rowCount(t, rig.db, `SELECT COUNT(*) FROM proposal_revisions WHERE proposal_id = ?`, id); n != 1 {
		t.Errorf("revisions = %d", n)
	}
}

// An ordinary proposal's revision still keeps its votes, and says the old thing.
func TestRevision_OfAnOrdinaryProposalStillKeepsItsVotes(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-revise-ordinary")
	withNotifier(t, rig.db)
	_, p := createProposal(t, rig.db, rig.slug, rig.memberTok, map[string]interface{}{"title": "Paint", "proposal_type": "action"})
	id := p["id"].(string)
	if code := voteOn(t, rig.db, id, rig.adminTok, "approve"); code != http.StatusOK {
		t.Fatalf("vote: %d", code)
	}
	r := authedRequest("POST", "/api/v1/proposals/"+id+"/revisions",
		map[string]interface{}{"body": "Paint it blue", "change_note": "Blue"}, rig.memberTok)
	if w := serveMux(t, rig.db, "POST", "/api/v1/proposals/{id}/revisions", handler.CreateRevision(rig.db), r); w.Code != http.StatusOK && w.Code != http.StatusCreated {
		t.Fatalf("revise: %d %s", w.Code, w.Body.String())
	}
	if n := rowCount(t, rig.db, `SELECT COUNT(*) FROM votes WHERE proposal_id = ?`, id); n != 1 {
		t.Errorf("votes after a revision = %d, want 1", n)
	}
	if n := countNotifications(t, rig.db, rig.adminID, notifications.ProposalRevised, 1); n != 1 {
		t.Fatalf("revised notice: %d", n)
	}
	var title string
	if err := rig.db.QueryRow(`SELECT title FROM notifications WHERE user_id = ? AND type = ?`, rig.adminID, string(notifications.ProposalRevised)).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if title != "Proposal revised: Paint" {
		t.Errorf("title = %q", title)
	}
}

// --- every guard ------------------------------------------------------------

// (a) to (d): a sense check has no ballot, no decision, no apply, no election.
func TestSenseCheck_NobodyVotesDecidesOrApplies(t *testing.T) {
	for _, template := range []string{"minimal", "casual", "collaborative", "formal"} {
		for _, author := range []string{"admin", "member"} {
			t.Run(template+"/"+author, func(t *testing.T) {
				rig := newSenseRig(t, template, "sc-no-"+template+"-"+author)
				tok := rig.adminTok
				if author == "member" {
					tok = rig.memberTok
				}
				id := rig.mustAsk(t, tok)
				actors := map[string]string{
					"admin": rig.adminTok, "member": rig.memberTok, "member2": rig.member2Tok,
					"follower": rig.followerTok, "stranger": rig.strangerTok, "instance admin": rig.instanceTok,
				}
				for name, actor := range actors {
					if code := voteOn(t, rig.db, id, actor, "approve"); code != http.StatusConflict {
						t.Errorf("vote by %s: %d, want 409", name, code)
					}
					code, _ := decideOn(t, rig.db, id, actor, "approve")
					if code == http.StatusOK || (name == "admin" && code != http.StatusConflict) {
						t.Errorf("decide by %s: %d", name, code)
					}
					code, _ = openVoteOn(t, rig.db, id, actor, 24)
					if code == http.StatusOK || (name == "admin" && code != http.StatusConflict) {
						t.Errorf("open-vote by %s: %d", name, code)
					}
					code, _ = applyOn(t, rig.db, id, actor)
					if code == http.StatusOK || (name == "admin" && code != http.StatusConflict) {
						t.Errorf("apply by %s: %d", name, code)
					}
				}
				var status, state string
				if err := rig.db.QueryRow(`SELECT status, state FROM proposals WHERE id = ?`, id).Scan(&status, &state); err != nil {
					t.Fatal(err)
				}
				if status != "open" || state != "sounding" {
					t.Errorf("after every attempt: %s/%s", status, state)
				}
				if n := rowCount(t, rig.db, `SELECT COUNT(*) FROM votes WHERE proposal_id = ?`, id); n != 0 {
					t.Errorf("%d ballots were written", n)
				}
			})
		}
	}
}

// The same refusals where the patch decides elsewhere, and after it closed.
func TestSenseCheck_NoBallotWhereTheVenueIsElsewhereOrOnceClosed(t *testing.T) {
	db := setupTestDB(t)
	admin, adminTok := createTestUser(t, db, "scw_admin", "member")
	member, memberTok := createTestUser(t, db, "scw_member", "member")
	nodeID := proposalsElsewhereNode(t, db, admin.ID, "Venue", "sc-venue2")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, member.ID, nodeID, "member", "active")
	_, p := createProposal(t, db, "sc-venue2", memberTok, map[string]interface{}{"title": "Ask", "sense_check": true})
	id := p["id"].(string)
	for _, tok := range []string{adminTok, memberTok} {
		if code := voteOn(t, db, id, tok, "approve"); code != http.StatusConflict {
			t.Errorf("vote: %d", code)
		}
		if code, _ := decideOn(t, db, id, tok, "approve"); code == http.StatusOK {
			t.Error("decide")
		}
		if code, _ := applyOn(t, db, id, tok); code == http.StatusOK {
			t.Error("apply")
		}
	}
	closeWindow(t, db, id)
	handler.SweepProposals(db)
	if code := voteOn(t, db, id, memberTok, "approve"); code != http.StatusConflict {
		t.Errorf("vote on a closed sense check: %d, want 409", code)
	}
	if code, _ := applyOn(t, db, id, adminTok); code != http.StatusConflict {
		t.Errorf("apply on a closed sense check: %d, want 409", code)
	}
}

// (d) and (o): the election and removal machinery cannot be pointed at one.
func TestSenseCheck_ElectionAndRemovalRoutesDoNotSeeOne(t *testing.T) {
	rig := newSenseRig(t, "formal", "sc-elect")
	id := rig.mustAsk(t, rig.adminTok)

	r := authedRequest("POST", "/api/v1/proposals/"+id+"/candidates", map[string]string{"user_id": rig.memberID}, rig.adminTok)
	if w := serveMux(t, rig.db, "POST", "/api/v1/proposals/{id}/candidates", handler.AddCandidate(rig.db), r); w.Code != http.StatusNotFound {
		t.Errorf("nominate: %d, want 404 (no election)", w.Code)
	}
	r = authedRequest("PUT", "/api/v1/proposals/"+id+"/ballot", map[string]interface{}{"candidate_ids": []string{}}, rig.adminTok)
	if w := serveMux(t, rig.db, "PUT", "/api/v1/proposals/{id}/ballot", handler.CastElectionBallot(rig.db), r); w.Code != http.StatusNotFound {
		t.Errorf("election ballot: %d, want 404", w.Code)
	}
	if n := rowCount(t, rig.db, `SELECT COUNT(*) FROM proposals WHERE id = ? AND (seats_contested > 0 OR removal IS NOT NULL OR interim_ban = 1)`, id); n != 0 {
		t.Error("a sense check is never an election or a removal")
	}
	var payload map[string]interface{}
	_, payload = readSense(t, rig.db, id, rig.adminTok)
	if payload["removal"] != nil || payload["election_phase"] != "" {
		t.Errorf("removal/election in the payload: %v %v", payload["removal"], payload["election_phase"])
	}
}

// (e): never resolved, never lapses, never closes early; only the clock.
func TestSenseCheck_IsNeverResolvedLapsedOrClosedEarly(t *testing.T) {
	rig := newSenseRig(t, "formal", "sc-never") // quorum 50%: an ordinary proposal here would lapse
	id := rig.mustAsk(t, rig.memberTok)
	// Every member answers the same way: nothing closes it early.
	for _, tok := range []string{rig.adminTok, rig.memberTok, rig.member2Tok} {
		answerOn(t, rig.db, id, tok, "good")
	}
	handler.SweepProposals(rig.db)
	var status, state string
	if err := rig.db.QueryRow(`SELECT status, state FROM proposals WHERE id = ?`, id).Scan(&status, &state); err != nil {
		t.Fatal(err)
	}
	if status != "open" || state != "sounding" {
		t.Fatalf("a unanimous sense check closed early: %s/%s", status, state)
	}
	// Past its window, with no ballots and quorum unmet, it is sounded, not lapsed or rejected.
	closeWindow(t, rig.db, id)
	handler.SweepProposals(rig.db)
	if err := rig.db.QueryRow(`SELECT status, state FROM proposals WHERE id = ?`, id).Scan(&status, &state); err != nil {
		t.Fatal(err)
	}
	if status != "withdrawn" || state != "sounded" {
		t.Errorf("after the window: %s/%s, want withdrawn/sounded", status, state)
	}
	for _, action := range []string{"proposal.lapsed", "proposal.resolved"} {
		if n := rowCount(t, rig.db, `SELECT COUNT(*) FROM audit_log WHERE entity_id = ? AND action = ?`, id, action); n != 0 {
			t.Errorf("audit says %s for a sense check", action)
		}
	}
}

// (f): no announcement-seeding, no reminders, no open_to_you.
func TestSenseCheck_SendsNoVoteReminders(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-remind")
	withNotifier(t, rig.db)
	id := rig.mustAsk(t, rig.adminTok)
	// Inside the last 24 hours, where an ordinary vote would be chased.
	soon := time.Now().UTC().Add(2 * time.Hour).Format("2006-01-02T15:04:05.000Z")
	if _, err := rig.db.Exec(`UPDATE proposals SET voting_ends_at = ? WHERE id = ?`, soon, id); err != nil {
		t.Fatal(err)
	}
	handler.SweepVoteNotices(rig.db)
	handler.SweepVoteNotices(rig.db)
	for _, typ := range []notifications.NotificationType{notifications.ProposalOpenToYou, notifications.ProposalTurnout, notifications.ProposalDeadline} {
		if n := countNotifications(t, rig.db, rig.memberID, typ, 0); n != 0 {
			t.Errorf("%s sent %d times for a sense check", typ, n)
		}
	}
	if n := rowCount(t, rig.db, `SELECT COUNT(*) FROM notification_reminders_sent WHERE entity_id = ?`, id); n != 0 {
		t.Errorf("the sweep recorded %d reminders against a sense check", n)
	}
}

// (g): never a vote owed, on the list's counter and the hub's.
func TestSenseCheck_IsNeverAVoteOwed(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-owed")
	rig.mustAsk(t, rig.adminTok)
	if got := listAs(t, rig.db, rig.slug, rig.memberTok, "open")["awaiting_your_vote"]; got != float64(0) {
		t.Errorf("awaiting_your_vote = %v with only a sense check open, want 0", got)
	}
	// Control: an ordinary proposal is one.
	createProposal(t, rig.db, rig.slug, rig.adminTok, map[string]interface{}{"title": "Paint", "proposal_type": "action"})
	if got := listAs(t, rig.db, rig.slug, rig.memberTok, "open")["awaiting_your_vote"]; got != float64(1) {
		t.Errorf("awaiting_your_vote = %v with one ordinary proposal open, want 1", got)
	}

	// The hub's overview counts neither as an open vote nor as owed.
	r := authedRequest("GET", "/api/v1/nodes/"+rig.slug+"/governance/overview", nil, rig.memberTok)
	w := serveOptionalAuthMux(t, rig.db, "GET", "/api/v1/nodes/{slug}/governance/overview", handler.GovernanceOverview(rig.db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("overview: %d", w.Code)
	}
	ov := decodeJSON(t, w)
	if ov["open_proposals"] != float64(1) || ov["needs_vote"] != float64(1) || ov["open_sense_checks"] != float64(1) {
		t.Errorf("overview open=%v sense=%v needs=%v, want 1, 1 and 1: the two open counts sum to the list's Open",
			ov["open_proposals"], ov["open_sense_checks"], ov["needs_vote"])
	}
	if got := len(listedIDs(listAs(t, rig.db, rig.slug, rig.memberTok, "open"))); got != 2 {
		t.Errorf("the list's Open has %d rows, want 2", got)
	}
}

// (h): the Record lists what was decided.
func TestSenseCheck_IsNotOnTheGovernanceRecord(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-record")
	openGovernanceRecord(t, rig.db, rig.nodeID)
	id := rig.mustAsk(t, rig.adminTok)
	closeWindow(t, rig.db, id)
	handler.SweepProposals(rig.db)
	r := authedRequest("GET", "/api/v1/nodes/"+rig.slug+"/governance/record", nil, rig.adminTok)
	w := serveOptionalAuthMux(t, rig.db, "GET", "/api/v1/nodes/{slug}/governance/record", handler.GovernanceRecord(rig.db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("record: %d", w.Code)
	}
	if strings.Contains(w.Body.String(), id) || strings.Contains(w.Body.String(), "Is Tuesday right") {
		t.Errorf("a sense check is on the Record: %s", w.Body.String())
	}
}

// (i): never federates, in either direction.
func TestSenseCheck_NeverFederates(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-ap")
	ap.SetDomain("scap.test.example.com")
	t.Cleanup(func() { ap.SetDomain("") })
	openGovernanceRecord(t, rig.db, rig.nodeID)
	if _, err := rig.db.Exec(
		`INSERT INTO ap_followers (id, local_actor_type, local_actor_id, remote_actor_id, remote_inbox, accepted) VALUES (?, 'node', ?, 'https://remote.example.com/ap/users/sc', 'https://remote.example.com/inbox', 1)`,
		auth.NewUUIDv7(), rig.nodeID); err != nil {
		t.Fatal(err)
	}
	id := rig.mustAsk(t, rig.adminTok)
	answerOn(t, rig.db, id, rig.memberTok, "good")
	closeWindow(t, rig.db, id)
	handler.SweepProposals(rig.db)
	// The resolution broadcast, were there one, is a goroutine: the repo's
	// zero-count helper lets goroutines settle before it reads.
	countNotifications(t, rig.db, rig.adminID, notifications.ProposalApproved, 0)
	if n := rowCount(t, rig.db, `SELECT COUNT(*) FROM ap_outbox_queue`); n != 0 {
		t.Errorf("a sense check put %d activities on the outbox", n)
	}

	pull := func(proposalID string) int {
		r := authedRequest("GET", "/ap/proposals/"+proposalID, nil, "")
		r.Header.Set("Accept", "application/activity+json")
		return servePublicMux(t, "GET", "/ap/proposals/{id}", handler.APProposal(rig.db), r).Code
	}
	if code := pull(id); code != http.StatusNotFound {
		t.Errorf("/ap/proposals/{id} for a sense check: %d, want 404", code)
	}
	// Control: the same patch's ordinary proposal is served, so the 404 is the sense check's.
	ordinary := createTestProposal(t, rig.db, rig.nodeID, rig.adminID)
	if code := pull(ordinary); code != http.StatusOK {
		t.Errorf("an ordinary proposal on the same public record: %d, want 200", code)
	}
}

// (k): comments and reactions are a proposal's own, and a sense check keeps
// them (l).
func TestSenseCheck_KeepsItsDiscussion(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-talk")
	id := rig.mustAsk(t, rig.adminTok)
	r := authedRequest("POST", "/api/v1/proposals/"+id+"/comments", map[string]interface{}{"body": "Tuesdays are bad for me."}, rig.memberTok)
	if w := serveMux(t, rig.db, "POST", "/api/v1/proposals/{id}/comments", handler.CreateComment(rig.db), r); w.Code != http.StatusCreated {
		t.Fatalf("a member comments: %d %s", w.Code, w.Body.String())
	}
	r = authedRequest("POST", "/api/v1/proposals/"+id+"/comments", map[string]interface{}{"body": "Hello."}, rig.strangerTok)
	if w := serveMux(t, rig.db, "POST", "/api/v1/proposals/{id}/comments", handler.CreateComment(rig.db), r); w.Code == http.StatusCreated {
		t.Error("a stranger comments on a closed record, exactly as on any proposal")
	}
	_, p := readSense(t, rig.db, id, rig.adminTok)
	if p["comment_count"] != float64(1) {
		t.Errorf("comment_count = %v", p["comment_count"])
	}
}

// (m): outcome notes on a closed sense check, never while open or withdrawn.
func TestSenseCheck_OutcomeNotesOnlyOnceClosed(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-outcome")
	add := func(id, tok string) (int, string) {
		r := authedRequest("POST", "/api/v1/proposals/"+id+"/outcomes", map[string]interface{}{"body": "We heard Wednesday is better. A proposal follows."}, tok)
		w := serveMux(t, rig.db, "POST", "/api/v1/proposals/{id}/outcomes", handler.AddOutcome(rig.db), r)
		return w.Code, w.Body.String()
	}
	canAdd := func(id, tok string) interface{} {
		_, p := readSense(t, rig.db, id, tok)
		return p["can_add_outcome"]
	}

	open := rig.mustAsk(t, rig.memberTok)
	if code, body := add(open, rig.memberTok); code != http.StatusConflict || !strings.Contains(body, "closed") {
		t.Errorf("a note while open: %d %s", code, body)
	}
	if canAdd(open, rig.memberTok) != false {
		t.Error("can_add_outcome is false while open")
	}

	closeWindow(t, rig.db, open)
	handler.SweepProposals(rig.db)
	if canAdd(open, rig.memberTok) != true {
		t.Error("the author may add a note once it has closed")
	}
	if canAdd(open, rig.member2Tok) != false || canAdd(open, rig.adminTok) != true {
		t.Error("only the author and the patch's admins may")
	}
	if code, body := add(open, rig.memberTok); code != http.StatusCreated {
		t.Errorf("a note once closed: %d %s", code, body)
	}
	if code, _ := add(open, rig.member2Tok); code != http.StatusForbidden {
		t.Errorf("another member's note: %d, want 403", code)
	}

	// Taken back is not closed: nothing was heard.
	taken := rig.mustAsk(t, rig.memberTok)
	r := authedRequest("DELETE", "/api/v1/proposals/"+taken, nil, rig.memberTok)
	serveMux(t, rig.db, "DELETE", "/api/v1/proposals/{id}", handler.WithdrawProposal(rig.db), r)
	if code, _ := add(taken, rig.memberTok); code != http.StatusConflict {
		t.Errorf("a note on a withdrawn sense check: %d, want 409", code)
	}

	// The review reminder works for such a note.
	if _, err := rig.db.Exec(`UPDATE proposal_outcomes SET review_on = ? WHERE proposal_id = ?`,
		time.Now().UTC().Format("2006-01-02"), open); err != nil {
		t.Fatal(err)
	}
	withNotifier(t, rig.db)
	handler.SweepOutcomeReviewsAt(rig.db, time.Now())
	if n := countNotifications(t, rig.db, rig.memberID, notifications.ProposalReviewDue, 1); n != 1 {
		t.Errorf("the review reminder for a note on a sense check: %d, want 1", n)
	}
}

// (u): reports and the search box treat it like any proposal.
func TestSenseCheck_ListIsSearchableAndBadged(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-list")
	id := rig.mustAsk(t, rig.adminTok)
	r := authedRequest("GET", "/api/v1/nodes/"+rig.slug+"/proposals?status=open&search=Tuesday", nil, rig.memberTok)
	w := serveOptionalAuthMux(t, rig.db, "GET", "/api/v1/nodes/{slug}/proposals", handler.ListProposals(rig.db), r)
	list := decodeJSON(t, w)
	if !listedIDs(list)[id] {
		t.Fatalf("the finder finds a sense check: %v", list)
	}
	for _, it := range list["items"].([]interface{}) {
		m := it.(map[string]interface{})
		if m["id"] == id && m["sense_check"] != true {
			t.Errorf("the row says sense_check=%v", m["sense_check"])
		}
	}
}

// --- exports ------------------------------------------------------------------

func TestSenseCheck_PersonalExportCarriesOwnAnswersOnly(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-export")
	id := rig.mustAsk(t, rig.memberTok)
	answerOn(t, rig.db, id, rig.memberTok, "better")
	answerOn(t, rig.db, id, rig.adminTok, "rethink")

	w := requestExport(t, rig.db, rig.memberTok)
	if w.Code != http.StatusOK {
		t.Fatalf("export: %d", w.Code)
	}
	doc := decodeJSON(t, w)
	mine := exportSection(t, doc, "sense_answers")
	if len(mine) != 1 {
		t.Fatalf("own answers = %d, want 1", len(mine))
	}
	m := mine[0].(map[string]interface{})
	if m["answer"] != "better" || m["proposal_title"] != "Is Tuesday right?" || m["proposal_id"] != id || m["created_at"] == nil {
		t.Errorf("entry = %v", m)
	}
	if strings.Contains(w.Body.String(), "rethink") {
		t.Error("somebody else's answer is in the export")
	}
	authored := exportSection(t, doc, "proposals_authored")
	if len(authored) != 1 || authored[0].(map[string]interface{})["sense_check"] != float64(1) {
		t.Errorf("proposals_authored = %v", authored)
	}
}

// A stranger answering is refused, and the table never learns of it.
func TestSenseCheck_RefusedAnswersWriteNothing(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-nowrite")
	id := rig.mustAsk(t, rig.adminTok)
	answerOn(t, rig.db, id, rig.followerTok, "good")
	answerOn(t, rig.db, id, rig.strangerTok, "good")
	answerOn(t, rig.db, id, rig.instanceTok, "good")
	if n := rowCount(t, rig.db, `SELECT COUNT(*) FROM sense_answers`); n != 0 {
		t.Errorf("refused answers left %d rows", n)
	}
}

// One boundary rule: closed when now >= the window's end, and a sense check
// with no end at all is closed. The sweep closes such a row.
func TestSenseCheck_ABoundaryAndANullEnd(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-bound")
	id := rig.mustAsk(t, rig.adminTok)
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	if _, err := rig.db.Exec(`UPDATE proposals SET voting_ends_at = ? WHERE id = ?`, now, id); err != nil {
		t.Fatal(err)
	}
	if code, body := answerOn(t, rig.db, id, rig.memberTok, "good"); code != http.StatusConflict || !strings.Contains(body, "has closed") {
		t.Errorf("answering at the boundary: %d %s", code, body)
	}

	none := rig.mustAsk(t, rig.adminTok)
	if _, err := rig.db.Exec(`UPDATE proposals SET voting_ends_at = NULL WHERE id = ?`, none); err != nil {
		t.Fatal(err)
	}
	handler.SweepProposals(rig.db)
	var status, state string
	if err := rig.db.QueryRow(`SELECT status, state FROM proposals WHERE id = ?`, none).Scan(&status, &state); err != nil {
		t.Fatal(err)
	}
	if status != "withdrawn" || state != "sounded" {
		t.Errorf("the sweep closes a sense check with no end: %s/%s", status, state)
	}

	byRead := rig.mustAsk(t, rig.adminTok)
	if _, err := rig.db.Exec(`UPDATE proposals SET voting_ends_at = NULL WHERE id = ?`, byRead); err != nil {
		t.Fatal(err)
	}
	_, p := readSense(t, rig.db, byRead, rig.adminTok)
	if p["state"] != "sounded" {
		t.Errorf("a read closes it too: %v", p["state"])
	}
}

// Closed is dated when it closed, the window's end, not when somebody read.
func TestSenseCheck_ClosingIsDatedByTheWindowsEnd(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-dated")
	id := rig.mustAsk(t, rig.adminTok)
	ended := "2026-06-01T10:00:00.000Z"
	if _, err := rig.db.Exec(`UPDATE proposals SET voting_ends_at = ? WHERE id = ?`, ended, id); err != nil {
		t.Fatal(err)
	}
	readSense(t, rig.db, id, rig.adminTok)
	handler.SweepProposals(rig.db)
	var updated string
	if err := rig.db.QueryRow(`SELECT updated_at FROM proposals WHERE id = ?`, id).Scan(&updated); err != nil {
		t.Fatal(err)
	}
	if updated != ended {
		t.Errorf("updated_at = %s, want the window's end %s", updated, ended)
	}
}

// An answer that races the close writes nothing and is told so. The statement
// itself is conditional, so it holds even when the gate passed a moment before.
func TestSenseCheck_AnAnswerThatLosesTheRaceWritesNothing(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-race")
	id := rig.mustAsk(t, rig.adminTok)
	// The row is closed underneath a gate that already read it as open.
	if _, err := rig.db.Exec(`UPDATE proposals SET status = 'withdrawn', state = 'sounded' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if code, _ := answerOn(t, rig.db, id, rig.memberTok, "good"); code != http.StatusConflict {
		t.Errorf("answer on a closed one: %d", code)
	}
	if n := rowCount(t, rig.db, `SELECT COUNT(*) FROM sense_answers`); n != 0 {
		t.Errorf("%d answers written", n)
	}
}

// endWindowRecently ends a window an hour ago, which is recent enough for its
// closing to be news. closeWindow's year 2000 is not (a fork's old closings
// are closed quietly).
func endWindowRecently(t *testing.T, db *database.DB, id string) {
	t.Helper()
	ago := time.Now().UTC().Add(-time.Hour).Format("2006-01-02T15:04:05.000Z")
	if _, err := db.Exec(`UPDATE proposals SET voting_ends_at = ? WHERE id = ?`, ago, id); err != nil {
		t.Fatal(err)
	}
}

func withdrawRoute(t *testing.T, db *database.DB, id, token string) (int, string) {
	t.Helper()
	r := authedRequest("DELETE", "/api/v1/proposals/"+id, nil, token)
	w := serveMux(t, db, "DELETE", "/api/v1/proposals/{id}", handler.WithdrawProposal(db), r)
	return w.Code, w.Body.String()
}

func reviseRoute(t *testing.T, db *database.DB, id, token string) (int, string) {
	t.Helper()
	r := authedRequest("POST", "/api/v1/proposals/"+id+"/revisions", map[string]interface{}{"body": "A new body", "change_note": "New"}, token)
	w := serveMux(t, db, "POST", "/api/v1/proposals/{id}/revisions", handler.CreateRevision(db), r)
	return w.Code, w.Body.String()
}

// A sounding row whose window has passed is closed by withdraw and by revise
// before they look at it, and a closed one is refused: it ends sounded, the
// answers are intact, and the author is told it closed once.
func TestSenseCheck_PastItsWindowWithdrawAndReviseRefuseAndClose(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-past")
	withNotifier(t, rig.db)
	for name, act := range map[string]func(id string) (int, string){
		"withdraw": func(id string) (int, string) { return withdrawRoute(t, rig.db, id, rig.memberTok) },
		"revise":   func(id string) (int, string) { return reviseRoute(t, rig.db, id, rig.memberTok) },
	} {
		id := rig.mustAsk(t, rig.memberTok)
		answerOn(t, rig.db, id, rig.adminTok, "good")
		endWindowRecently(t, rig.db, id)
		code, body := act(id)
		if code != http.StatusConflict || !strings.Contains(body, "this sense check has closed") {
			t.Errorf("%s: %d %s, want 409 closed", name, code, body)
		}
		var status, state string
		if err := rig.db.QueryRow(`SELECT status, state FROM proposals WHERE id = ?`, id).Scan(&status, &state); err != nil {
			t.Fatal(err)
		}
		if status != "withdrawn" || state != "sounded" {
			t.Errorf("%s: ended %s/%s, want withdrawn/sounded", name, status, state)
		}
		if n := rowCount(t, rig.db, `SELECT COUNT(*) FROM sense_answers WHERE proposal_id = ?`, id); n != 1 {
			t.Errorf("%s: answers = %d, want them intact", name, n)
		}
	}
	// Two sense checks closed, one notice each.
	if n := countNotifications(t, rig.db, rig.memberID, notifications.ProposalSenseCheckClosed, 2); n != 2 {
		t.Errorf("the author got %d closing notices, want 2 (one each)", n)
	}
}

// A fork closes old windows quietly: only a window that ended within a week is
// announced, and it is always closed.
func TestSenseCheck_AnOldClosingIsQuietAndARecentOneIsNews(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-old")
	withNotifier(t, rig.db)
	old := rig.mustAsk(t, rig.memberTok)
	closeWindow(t, rig.db, old) // the year 2000
	handler.SweepProposals(rig.db)
	var state string
	if err := rig.db.QueryRow(`SELECT state FROM proposals WHERE id = ?`, old).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "sounded" {
		t.Errorf("an old one is closed anyway: %s", state)
	}
	if n := countNotifications(t, rig.db, rig.memberID, notifications.ProposalSenseCheckClosed, 0); n != 0 {
		t.Errorf("an old closing was announced %d times", n)
	}
	fresh := rig.mustAsk(t, rig.memberTok)
	endWindowRecently(t, rig.db, fresh)
	handler.SweepProposals(rig.db)
	if n := countNotifications(t, rig.db, rig.memberID, notifications.ProposalSenseCheckClosed, 1); n != 1 {
		t.Errorf("a recent closing is announced once, got %d", n)
	}
}

// Taking back your own tells nobody; an admin taking back a member's tells that
// member, once, and nobody else.
func TestSenseCheck_AnAdminWithdrawingTellsTheAuthorAlone(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-wd-admin")
	withNotifier(t, rig.db)

	own := rig.mustAsk(t, rig.memberTok)
	if code, _ := withdrawRoute(t, rig.db, own, rig.memberTok); code != http.StatusOK {
		t.Fatalf("author withdraws: %d", code)
	}
	for _, uid := range []string{rig.memberID, rig.adminID, rig.member2ID} {
		if n := countNotifications(t, rig.db, uid, notifications.ProposalSenseCheckClosed, 0); n != 0 {
			t.Errorf("the author's own withdrawal told somebody (%s): %d", uid, n)
		}
	}

	theirs := rig.mustAsk(t, rig.member2Tok)
	if code, body := withdrawRoute(t, rig.db, theirs, rig.adminTok); code != http.StatusOK {
		t.Fatalf("admin withdraws: %d %s", code, body)
	}
	if n := countNotifications(t, rig.db, rig.member2ID, notifications.ProposalSenseCheckClosed, 1); n != 1 {
		t.Fatalf("the author is told once, got %d", n)
	}
	var title, body string
	if err := rig.db.QueryRow(`SELECT title, body FROM notifications WHERE user_id = ? AND type = ?`, rig.member2ID, string(notifications.ProposalSenseCheckClosed)).Scan(&title, &body); err != nil {
		t.Fatal(err)
	}
	if title != "Sense check withdrawn: Is Tuesday right?" || body != "sc-wd-admin_admin withdrew it." {
		t.Errorf("notice = %q / %q", title, body)
	}
	for _, uid := range []string{rig.adminID, rig.memberID} {
		if n := countNotifications(t, rig.db, uid, notifications.ProposalSenseCheckClosed, 0); n != 0 {
			t.Errorf("nobody else is told (%s): %d", uid, n)
		}
	}
}

// The AI label is not a decision: it must not redate one.
func TestUpdateProposal_TheAILabelDoesNotRedateASettledOrClosedOne(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-label")
	label := func(id string) {
		t.Helper()
		r := authedRequest("PATCH", "/api/v1/proposals/"+id, map[string]interface{}{"ai_use": "none"}, rig.adminTok)
		if w := serveMux(t, rig.db, "PATCH", "/api/v1/proposals/{id}", handler.UpdateProposal(rig.db), r); w.Code != http.StatusOK {
			t.Fatalf("label: %d %s", w.Code, w.Body.String())
		}
	}
	stamp := "2026-03-01T10:00:00.000Z"
	lapsed := createTestProposal(t, rig.db, rig.nodeID, rig.memberID)
	if _, err := rig.db.Exec(`UPDATE proposals SET status = 'rejected', state = 'lapsed', updated_at = ? WHERE id = ?`, stamp, lapsed); err != nil {
		t.Fatal(err)
	}
	closed := rig.mustAsk(t, rig.memberTok)
	if _, err := rig.db.Exec(`UPDATE proposals SET status = 'withdrawn', state = 'sounded', updated_at = ? WHERE id = ?`, stamp, closed); err != nil {
		t.Fatal(err)
	}
	open := rig.mustAsk(t, rig.memberTok)
	if _, err := rig.db.Exec(`UPDATE proposals SET updated_at = ? WHERE id = ?`, stamp, open); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{lapsed, closed, open} {
		label(id)
	}
	updated := func(id string) string {
		var u string
		if err := rig.db.QueryRow(`SELECT updated_at FROM proposals WHERE id = ?`, id).Scan(&u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	if updated(lapsed) != stamp || updated(closed) != stamp {
		t.Errorf("a label redated a settled or closed one: %s, %s", updated(lapsed), updated(closed))
	}
	if updated(open) == stamp {
		t.Error("an open one still moves")
	}
}

// A closed sense check does not read as open in the feed.
func TestSenseCheck_TheFeedClosesWhatIsPastItsWindow(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-feed")
	openGovernanceRecord(t, rig.db, rig.nodeID)
	id := rig.mustAsk(t, rig.memberTok)
	endWindowRecently(t, rig.db, id)
	w := getProposalsFeed(t, rig.db, "sc-feed", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("feed: %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Sense check closed: Is Tuesday right?") {
		t.Errorf("the feed has no closed item:\n%s", w.Body.String())
	}
}

// What an admin struck is the patch's own members' to read: an instance admin
// holding no role there does not get the words.
func TestOutcomes_StruckWordsAreMembershipOnly(t *testing.T) {
	rig := newSenseRig(t, "casual", "sc-struck")
	id := createTestProposal(t, rig.db, rig.nodeID, rig.memberID)
	if _, err := rig.db.Exec(`UPDATE proposals SET status = 'approved', state = 'in_effect' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.db.Exec(`INSERT INTO proposal_outcomes (id, proposal_id, author_id, body, struck_at, struck_by) VALUES (?, ?, ?, 'ADMIN STRUCK WORDS', '2026-02-01T00:00:00.000Z', ?)`,
		auth.NewUUIDv7(), id, rig.memberID, rig.adminID); err != nil {
		t.Fatal(err)
	}
	bodyFor := func(tok string) string {
		_, p := readSense(t, rig.db, id, tok)
		outs, _ := p["outcomes"].([]interface{})
		if len(outs) != 1 {
			t.Fatalf("outcomes = %v", p["outcomes"])
		}
		b, _ := outs[0].(map[string]interface{})["body"].(string)
		return b
	}
	if got := bodyFor(rig.instanceTok); got != "" {
		t.Errorf("an instance admin with no role read %q", got)
	}
	if got := bodyFor(rig.memberTok); got != "ADMIN STRUCK WORDS" {
		t.Errorf("a member reads the struck words, got %q", got)
	}
}
