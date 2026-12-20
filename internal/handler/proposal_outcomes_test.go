package handler_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// Outcome notes (docs/adr/2026-12-06-a-decision-says-what-happens-next.md).

type outcomeRig struct {
	db                                                  *database.DB
	nodeID, slug                                        string
	adminID, adminTok                                   string
	authorID, authorTok                                 string
	memberID, memberTok                                 string
	followerID, followerTok                             string
	strangerTok, instanceTok                            string
	carried, lapsed, open, withdrawn, election, removal string
}

func newOutcomeRig(t *testing.T) outcomeRig {
	t.Helper()
	db := setupTestDB(t)
	admin, adminTok := createTestUser(t, db, "oc_admin", "member")
	author, authorTok := createTestUser(t, db, "oc_author", "member")
	member, memberTok := createTestUser(t, db, "oc_member", "member")
	follower, followerTok := createTestUser(t, db, "oc_follower", "member")
	_, strangerTok := createTestUser(t, db, "oc_stranger", "member")
	_, instanceTok := createTestUser(t, db, "oc_instance", "admin")
	nodeID := createTestNode(t, db, admin.ID, "Outcome Patch", "outcome-patch", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	createTestMembership(t, db, author.ID, nodeID, "member", "active")
	createTestMembership(t, db, member.ID, nodeID, "member", "active")
	createTestMembership(t, db, follower.ID, nodeID, "follower", "active")
	rig := outcomeRig{
		db: db, nodeID: nodeID, slug: "outcome-patch",
		adminID: admin.ID, adminTok: adminTok,
		authorID: author.ID, authorTok: authorTok,
		memberID: member.ID, memberTok: memberTok,
		followerID: follower.ID, followerTok: followerTok,
		strangerTok: strangerTok, instanceTok: instanceTok,
	}
	rig.carried = seedStaleProposal(t, db, nodeID, author.ID, "approved", "in_effect", nil)
	rig.lapsed = seedStaleProposal(t, db, nodeID, author.ID, "rejected", "lapsed", nil)
	rig.open = seedStaleProposal(t, db, nodeID, author.ID, "open", "voting", nil)
	rig.withdrawn = seedStaleProposal(t, db, nodeID, author.ID, "withdrawn", "withdrawn", nil)
	rig.election = seedStaleProposal(t, db, nodeID, author.ID, "approved", "in_effect", nil)
	if _, err := db.Exec(`UPDATE proposals SET seats_contested = 1 WHERE id = ?`, rig.election); err != nil {
		t.Fatalf("seed election: %v", err)
	}
	rig.removal = seedStaleProposal(t, db, nodeID, author.ID, "approved", "in_effect", nil)
	if _, err := db.Exec(`UPDATE proposals SET removal = 'remove', target_user_id = ? WHERE id = ?`, member.ID, rig.removal); err != nil {
		t.Fatalf("seed removal: %v", err)
	}
	return rig
}

func (rig outcomeRig) add(t *testing.T, proposalID, token string, body map[string]interface{}) (int, map[string]interface{}) {
	t.Helper()
	r := authedRequest("POST", "/api/v1/proposals/"+proposalID+"/outcomes", body, token)
	w := serveMux(t, rig.db, "POST", "/api/v1/proposals/{id}/outcomes", handler.AddOutcome(rig.db), r)
	var out map[string]interface{}
	if w.Body.Len() > 0 {
		out = decodeJSON(t, w)
	}
	return w.Code, out
}

func (rig outcomeRig) strike(t *testing.T, proposalID, outcomeID, token string) int {
	t.Helper()
	r := authedRequest("POST", "/api/v1/proposals/"+proposalID+"/outcomes/"+outcomeID+"/strike", nil, token)
	return serveMux(t, rig.db, "POST", "/api/v1/proposals/{id}/outcomes/{outcomeId}/strike", handler.StrikeOutcome(rig.db), r).Code
}

func (rig outcomeRig) get(t *testing.T, proposalID, token string) map[string]interface{} {
	t.Helper()
	r := authedRequest("GET", "/api/v1/proposals/"+proposalID, nil, token)
	w := serveOptionalAuthMux(t, rig.db, "GET", "/api/v1/proposals/{id}", handler.GetProposal(rig.db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("GET proposal: %d %s", w.Code, w.Body.String())
	}
	return decodeJSON(t, w)
}

func (rig outcomeRig) note(t *testing.T, proposalID, token, body string) string {
	t.Helper()
	// Notes are ordered by their millisecond timestamp, so two written in the
	// same one would be ordered by chance.
	time.Sleep(3 * time.Millisecond)
	code, out := rig.add(t, proposalID, token, map[string]interface{}{"body": body})
	if code != http.StatusCreated {
		t.Fatalf("add note: %d %v", code, out)
	}
	return out["id"].(string)
}

func outcomesOf(t *testing.T, p map[string]interface{}) []map[string]interface{} {
	t.Helper()
	raw, ok := p["outcomes"].([]interface{})
	if !ok {
		t.Fatalf("outcomes is not an array: %v", p["outcomes"])
	}
	var out []map[string]interface{}
	for _, it := range raw {
		out = append(out, it.(map[string]interface{}))
	}
	return out
}

func TestOutcomes_AuthorAndAdminCanAddOnCarriedAndLapsed(t *testing.T) {
	rig := newOutcomeRig(t)
	for _, pid := range []string{rig.carried, rig.lapsed} {
		for name, tok := range map[string]string{"author": rig.authorTok, "admin": rig.adminTok} {
			code, out := rig.add(t, pid, tok, map[string]interface{}{"body": "  Ana orders the lock.  "})
			if code != http.StatusCreated {
				t.Fatalf("%s adding: %d %v", name, code, out)
			}
			if out["body"] != "Ana orders the lock." {
				t.Errorf("body should be trimmed, got %q", out["body"])
			}
		}
	}
	var audits int
	if err := rig.db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'proposal.outcome_add'`).Scan(&audits); err != nil || audits != 4 {
		t.Errorf("want 4 audit lines, got %d (%v)", audits, err)
	}
}

func TestOutcomes_WhoMayNot(t *testing.T) {
	rig := newOutcomeRig(t)
	body := map[string]interface{}{"body": "A plan"}

	if code, _ := rig.add(t, rig.carried, rig.memberTok, body); code != http.StatusForbidden {
		t.Errorf("a member who is not the author: want 403, got %d", code)
	}

	// Closed record: those outside the room do not learn it exists.
	if code, _ := rig.add(t, rig.carried, rig.strangerTok, body); code != http.StatusNotFound {
		t.Errorf("a stranger on a closed record: want 404, got %d", code)
	}
	if code, _ := rig.add(t, rig.carried, rig.followerTok, body); code != http.StatusNotFound {
		t.Errorf("a follower on a closed record: want 404, got %d", code)
	}
	// An instance admin may read a closed record, and has no say here.
	if code, _ := rig.add(t, rig.carried, rig.instanceTok, body); code != http.StatusForbidden {
		t.Errorf("an instance admin with no role: want 403, got %d", code)
	}

	// Open record: readable, still not writable.
	openGovernanceRecord(t, rig.db, rig.nodeID)
	for name, tok := range map[string]string{"stranger": rig.strangerTok, "follower": rig.followerTok, "instance admin": rig.instanceTok} {
		if code, _ := rig.add(t, rig.carried, tok, body); code != http.StatusForbidden {
			t.Errorf("%s on an open record: want 403, got %d", name, code)
		}
	}

	// An author who has left the patch loses the pen.
	if _, err := rig.db.Exec(`UPDATE memberships SET status = 'left' WHERE user_id = ? AND node_id = ?`, rig.authorID, rig.nodeID); err != nil {
		t.Fatal(err)
	}
	if code, _ := rig.add(t, rig.carried, rig.authorTok, body); code != http.StatusForbidden {
		t.Errorf("an author who left: want 403, got %d", code)
	}
}

func TestOutcomes_RefusedWhereTheyAreNotKept(t *testing.T) {
	rig := newOutcomeRig(t)
	body := map[string]interface{}{"body": "A plan"}
	for name, pid := range map[string]string{"open": rig.open, "withdrawn": rig.withdrawn, "election": rig.election, "removal": rig.removal} {
		if code, out := rig.add(t, pid, rig.adminTok, body); code != http.StatusConflict {
			t.Errorf("%s: want 409, got %d %v", name, code, out)
		}
		p := rig.get(t, pid, rig.adminTok)
		if p["can_add_outcome"] != false {
			t.Errorf("%s: can_add_outcome should be false", name)
		}
	}
}

func TestOutcomes_Validation(t *testing.T) {
	rig := newOutcomeRig(t)
	if code, _ := rig.add(t, rig.carried, rig.adminTok, map[string]interface{}{"body": "   "}); code != http.StatusBadRequest {
		t.Errorf("empty body: want 400, got %d", code)
	}
	if code, _ := rig.add(t, rig.carried, rig.adminTok, map[string]interface{}{"body": strings.Repeat("a", 2001)}); code != http.StatusBadRequest {
		t.Errorf("2001 characters: want 400, got %d", code)
	}
	if code, _ := rig.add(t, rig.carried, rig.adminTok, map[string]interface{}{"body": strings.Repeat("é", 2000)}); code != http.StatusCreated {
		t.Errorf("2000 characters is allowed, got %d", code)
	}
	// A day behind UTC is accepted so nobody is refused their own local today.
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")
	if code, _ := rig.add(t, rig.carried, rig.adminTok, map[string]interface{}{"body": "x", "review_on": yesterday}); code != http.StatusCreated {
		t.Errorf("UTC yesterday: want 201, got %d", code)
	}
	twoDaysAgo := time.Now().UTC().AddDate(0, 0, -2).Format("2006-01-02")
	if code, _ := rig.add(t, rig.carried, rig.adminTok, map[string]interface{}{"body": "x", "review_on": twoDaysAgo}); code != http.StatusBadRequest {
		t.Errorf("two days ago: want 400, got %d", code)
	}
	if code, _ := rig.add(t, rig.carried, rig.adminTok, map[string]interface{}{"body": "x", "review_on": "next week"}); code != http.StatusBadRequest {
		t.Errorf("unparseable review date: want 400, got %d", code)
	}
	today := time.Now().UTC().Format("2006-01-02")
	if code, out := rig.add(t, rig.carried, rig.adminTok, map[string]interface{}{"body": "x", "review_on": today}); code != http.StatusCreated || out["review_on"] != today {
		t.Errorf("today is allowed: %d %v", code, out)
	}
	if code, out := rig.add(t, rig.carried, rig.adminTok, map[string]interface{}{"body": "x", "review_on": ""}); code != http.StatusCreated || out["review_on"] != nil {
		t.Errorf("an empty review date means none: %d %v", code, out)
	}
}

func TestOutcomes_TwentyNotesIsTheCap(t *testing.T) {
	rig := newOutcomeRig(t)
	for i := 0; i < 20; i++ {
		rig.note(t, rig.carried, rig.adminTok, "note")
	}
	if code, _ := rig.add(t, rig.carried, rig.adminTok, map[string]interface{}{"body": "one more"}); code != http.StatusConflict {
		t.Errorf("21st note: want 409, got %d", code)
	}
	if p := rig.get(t, rig.carried, rig.adminTok); p["can_add_outcome"] != false {
		t.Errorf("can_add_outcome should be false at the cap")
	}
}

func TestOutcomes_Strike(t *testing.T) {
	rig := newOutcomeRig(t)
	byAuthor := rig.note(t, rig.carried, rig.authorTok, "Author's plan")
	byAdmin := rig.note(t, rig.carried, rig.adminTok, "Admin's plan")

	if code := rig.strike(t, rig.carried, byAdmin, rig.memberTok); code != http.StatusForbidden {
		t.Errorf("another member striking: want 403, got %d", code)
	}
	if code := rig.strike(t, rig.carried, byAdmin, rig.authorTok); code != http.StatusForbidden {
		t.Errorf("the proposal's author striking an admin's note: want 403, got %d", code)
	}
	if code := rig.strike(t, rig.carried, byAuthor, rig.strangerTok); code != http.StatusNotFound {
		t.Errorf("a stranger on a closed record: want 404, got %d", code)
	}
	if code := rig.strike(t, rig.carried, byAuthor, rig.instanceTok); code != http.StatusForbidden {
		t.Errorf("an instance admin with no role: want 403, got %d", code)
	}
	if code := rig.strike(t, rig.lapsed, byAuthor, rig.adminTok); code != http.StatusNotFound {
		t.Errorf("a note of another proposal: want 404, got %d", code)
	}
	if code := rig.strike(t, rig.carried, "no-such-note", rig.adminTok); code != http.StatusNotFound {
		t.Errorf("an unknown note: want 404, got %d", code)
	}

	if code := rig.strike(t, rig.carried, byAuthor, rig.authorTok); code != http.StatusOK {
		t.Fatalf("author striking their own note: got %d", code)
	}
	if code := rig.strike(t, rig.carried, byAuthor, rig.authorTok); code != http.StatusConflict {
		t.Errorf("striking twice: want 409, got %d", code)
	}
	if code := rig.strike(t, rig.carried, byAdmin, rig.adminTok); code != http.StatusOK {
		t.Fatalf("admin striking: got %d", code)
	}

	var body, by string
	var at *string
	if err := rig.db.QueryRow(`SELECT body, struck_at, struck_by FROM proposal_outcomes WHERE id = ?`, byAuthor).Scan(&body, &at, &by); err != nil {
		t.Fatal(err)
	}
	if body != "" || at == nil || by != rig.authorID {
		t.Errorf("struck row: body %q, struck_at %v, struck_by %q", body, at, by)
	}

	p := rig.get(t, rig.carried, rig.adminTok)
	notes := outcomesOf(t, p)
	if len(notes) != 2 {
		t.Fatalf("a struck note keeps its place, got %d notes", len(notes))
	}
	for _, n := range notes {
		if n["struck"] != true || n["body"] != "" || n["struck_at"] == nil || n["can_strike"] != false {
			t.Errorf("struck note read wrongly: %v", n)
		}
	}
	if notes[0]["struck_by_name"] != "oc_author" || notes[1]["struck_by_name"] != "oc_admin" {
		t.Errorf("struck_by_name wrong: %v / %v", notes[0]["struck_by_name"], notes[1]["struck_by_name"])
	}
}

func TestOutcomes_GetCarriesTheViewersOwnAnswers(t *testing.T) {
	rig := newOutcomeRig(t)
	empty := rig.get(t, rig.carried, rig.adminTok)
	if empty["outcomes"] == nil || len(outcomesOf(t, empty)) != 0 {
		t.Fatal("outcomes must be [] and never null")
	}
	openGovernanceRecord(t, rig.db, rig.nodeID)

	id := rig.note(t, rig.carried, rig.authorTok, "Ana orders the lock.")
	cases := []struct {
		who, tok    string
		add, strike bool
	}{
		{"admin", rig.adminTok, true, true},
		{"author", rig.authorTok, true, true},
		{"member", rig.memberTok, false, false},
		{"follower", rig.followerTok, false, false},
		{"stranger", rig.strangerTok, false, false},
		{"instance admin", rig.instanceTok, false, false},
		{"signed out", "", false, false},
	}
	for _, c := range cases {
		p := rig.get(t, rig.carried, c.tok)
		if p["can_add_outcome"] != c.add {
			t.Errorf("%s: can_add_outcome = %v, want %v", c.who, p["can_add_outcome"], c.add)
		}
		notes := outcomesOf(t, p)
		if len(notes) != 1 || notes[0]["id"] != id {
			t.Fatalf("%s: notes %v", c.who, notes)
		}
		if notes[0]["can_strike"] != c.strike {
			t.Errorf("%s: can_strike = %v, want %v", c.who, notes[0]["can_strike"], c.strike)
		}
		if notes[0]["author_name"] != "oc_author" {
			t.Errorf("%s: author_name = %v", c.who, notes[0]["author_name"])
		}
	}
}

func TestOutcomes_ATombstonedAuthorReadsAsDeleted(t *testing.T) {
	rig := newOutcomeRig(t)
	rig.note(t, rig.carried, rig.authorTok, "Ana orders the lock.")
	if code := rig.strike(t, rig.carried, rig.note(t, rig.carried, rig.adminTok, "Another"), rig.adminTok); code != http.StatusOK {
		t.Fatal("strike setup failed")
	}
	if _, err := rig.db.Exec(`UPDATE users SET deleted_at = '2026-12-01T00:00:00.000Z' WHERE id IN (?, ?)`, rig.authorID, rig.adminID); err != nil {
		t.Fatal(err)
	}
	p := rig.get(t, rig.carried, rig.memberTok)
	for _, n := range outcomesOf(t, p) {
		if n["author_name"] != handler.DeletedAccountName {
			t.Errorf("author_name = %v, want the deleted-account label", n["author_name"])
		}
		if n["author_username"] != "" {
			t.Errorf("a tombstone's handle must not leak: %v", n["author_username"])
		}
		if n["struck"] == true && n["struck_by_name"] != handler.DeletedAccountName {
			t.Errorf("struck_by_name = %v", n["struck_by_name"])
		}
	}
}

func TestOutcomes_TheRecordShowsTheLatestStandingNote(t *testing.T) {
	rig := newOutcomeRig(t)
	openGovernanceRecord(t, rig.db, rig.nodeID)
	summaryOf := func(proposalTitle string) interface{} {
		for _, e := range readRecord(t, rig.db, rig.slug) {
			if e["link"] != nil && strings.HasSuffix(e["link"].(string), "/"+proposalTitle) {
				if e["summary"] != nil && e["summary"] != "" {
					t.Errorf("a note must never ride as the summary: %v", e["summary"])
				}
				return e["note"]
			}
		}
		t.Fatalf("no record entry for %s", proposalTitle)
		return nil
	}
	if got := summaryOf(rig.carried); got != nil && got != "" {
		t.Errorf("no note yet, summary = %v", got)
	}
	first := rig.note(t, rig.carried, rig.adminTok, "First plan")
	second := rig.note(t, rig.carried, rig.adminTok, "**"+strings.Repeat("b", 300))
	if got, _ := summaryOf(rig.carried).(string); !strings.HasPrefix(got, "bbb") || len([]rune(got)) > 201 {
		t.Errorf("summary should be an excerpt of the latest note, got %q", got)
	}
	if code := rig.strike(t, rig.carried, second, rig.adminTok); code != http.StatusOK {
		t.Fatal("strike failed")
	}
	if got := summaryOf(rig.carried); got != "First plan" {
		t.Errorf("after striking the latest, summary = %v", got)
	}
	if code := rig.strike(t, rig.carried, first, rig.adminTok); code != http.StatusOK {
		t.Fatal("strike failed")
	}
	if got := summaryOf(rig.carried); got != nil && got != "" {
		t.Errorf("all struck, summary = %v", got)
	}
}

func TestOutcomes_ANoteReachesAVoterAndNotTheWriter(t *testing.T) {
	rig := newOutcomeRig(t)
	handler.SetNotifier(notifications.NewNotifier(rig.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	if _, err := rig.db.Exec(`INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')`,
		auth.NewUUIDv7(), rig.carried, rig.memberID); err != nil {
		t.Fatal(err)
	}
	rig.note(t, rig.carried, rig.adminTok, "Ana orders the lock.")
	if got := countNotifications(t, rig.db, rig.memberID, notifications.ProposalOutcome, 1); got != 1 {
		t.Errorf("the voter got %d notices, want 1", got)
	}
	if got := countNotifications(t, rig.db, rig.adminID, notifications.ProposalOutcome, 0); got != 0 {
		t.Errorf("the writer got %d notices, want 0", got)
	}
	var title, nbody string
	if err := rig.db.QueryRow(`SELECT title, body FROM notifications WHERE user_id = ? AND type = ?`, rig.memberID, string(notifications.ProposalOutcome)).Scan(&title, &nbody); err != nil || !strings.HasPrefix(title, "What happens next: ") {
		t.Errorf("title = %q (%v)", title, err)
	}
	if nbody != "A note was added to this proposal." || strings.Contains(nbody, "lock") {
		t.Errorf("the notice must carry no note text, got %q", nbody)
	}
}

func daysFromToday(n int) string {
	return time.Now().UTC().AddDate(0, 0, n).Format("2006-01-02")
}

func seedDueNote(t *testing.T, rig outcomeRig, author, reviewOn string) string {
	t.Helper()
	id := auth.NewUUIDv7()
	if _, err := rig.db.Exec(`INSERT INTO proposal_outcomes (id, proposal_id, author_id, body, review_on) VALUES (?, ?, ?, 'Check the lock', ?)`,
		id, rig.carried, author, reviewOn); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestOutcomes_ReviewReminderSendsOnce(t *testing.T) {
	rig := newOutcomeRig(t)
	handler.SetNotifier(notifications.NewNotifier(rig.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	seedDueNote(t, rig, rig.authorID, daysFromToday(-3))
	handler.SweepOutcomeReviews(rig.db)
	handler.SweepOutcomeReviews(rig.db)
	if got := countNotifications(t, rig.db, rig.authorID, notifications.ProposalReviewDue, 1); got != 1 {
		t.Errorf("the writer got %d reminders after two sweeps, want 1", got)
	}
	if got := countNotifications(t, rig.db, rig.adminID, notifications.ProposalReviewDue, 0); got != 0 {
		t.Errorf("an admin got %d reminders though the writer is still here", got)
	}
}

func TestOutcomes_ReviewReminderGoesToAdminsWhenTheWriterLeft(t *testing.T) {
	rig := newOutcomeRig(t)
	handler.SetNotifier(notifications.NewNotifier(rig.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	seedDueNote(t, rig, rig.authorID, time.Now().UTC().Format("2006-01-02"))
	if _, err := rig.db.Exec(`UPDATE memberships SET status = 'left' WHERE user_id = ? AND node_id = ?`, rig.authorID, rig.nodeID); err != nil {
		t.Fatal(err)
	}
	handler.SweepOutcomeReviews(rig.db)
	if got := countNotifications(t, rig.db, rig.adminID, notifications.ProposalReviewDue, 1); got != 1 {
		t.Errorf("the admin got %d reminders, want 1", got)
	}
	if got := countNotifications(t, rig.db, rig.authorID, notifications.ProposalReviewDue, 0); got != 0 {
		t.Errorf("the writer who left got %d reminders", got)
	}
}

func TestOutcomes_ReviewReminderIgnoresStruckAndFutureNotes(t *testing.T) {
	rig := newOutcomeRig(t)
	handler.SetNotifier(notifications.NewNotifier(rig.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	struck := seedDueNote(t, rig, rig.authorID, daysFromToday(-1))
	seedDueNote(t, rig, rig.authorID, time.Now().UTC().AddDate(0, 0, 3).Format("2006-01-02"))
	if code := rig.strike(t, rig.carried, struck, rig.authorTok); code != http.StatusOK {
		t.Fatal("strike failed")
	}
	handler.SweepOutcomeReviews(rig.db)
	if got := countNotifications(t, rig.db, rig.authorID, notifications.ProposalReviewDue, 0); got != 0 {
		t.Errorf("got %d reminders for a struck and a future note, want 0", got)
	}
}

func TestOutcomes_ReviewReminderWaitsForTheCategorySwitch(t *testing.T) {
	rig := newOutcomeRig(t)
	handler.SetNotifier(notifications.NewNotifier(rig.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	seedDueNote(t, rig, rig.authorID, daysFromToday(-1))
	notifications.SetCategoryEnabled(rig.db, rig.nodeID, notifications.CategoryProposals, false)
	handler.SweepOutcomeReviews(rig.db)
	var marks int
	if err := rig.db.QueryRow(`SELECT COUNT(*) FROM notification_reminders_sent WHERE entity_type = 'proposal_outcome'`).Scan(&marks); err != nil || marks != 0 {
		t.Errorf("a suppressed reminder must leave no dedupe row, got %d (%v)", marks, err)
	}
	notifications.SetCategoryEnabled(rig.db, rig.nodeID, notifications.CategoryProposals, true)
	handler.SweepOutcomeReviews(rig.db)
	if got := countNotifications(t, rig.db, rig.authorID, notifications.ProposalReviewDue, 1); got != 1 {
		t.Errorf("after the switch came back, got %d reminders, want 1", got)
	}
}

// The rule is the same under every template: who may add an outcome is a
// fact about the proposal's author and the patch's admins, never about how
// the patch decides.
func TestOutcomes_WhoMayAddDoesNotVaryByTemplate(t *testing.T) {
	for _, template := range []string{"minimal", "casual", "collaborative", "formal"} {
		t.Run(template, func(t *testing.T) {
			rig := newTemplateRig(t, template, "oc-"+template)
			authorID := rig.memberID
			pid := seedStaleProposal(t, rig.db, rig.nodeID, authorID, "approved", "in_effect", nil)
			cases := []struct {
				who, tok string
				want     int
			}{
				{"other member", rig.member2Tok, http.StatusForbidden},
				{"instance admin", rig.instanceTok, http.StatusForbidden},
				{"author", rig.memberTok, http.StatusCreated},
				{"admin", rig.adminTok, http.StatusCreated},
			}
			for _, c := range cases {
				r := authedRequest("POST", "/api/v1/proposals/"+pid+"/outcomes", map[string]interface{}{"body": "Plan"}, c.tok)
				w := serveMux(t, rig.db, "POST", "/api/v1/proposals/{id}/outcomes", handler.AddOutcome(rig.db), r)
				if w.Code != c.want {
					t.Errorf("%s on %s: got %d, want %d (%s)", c.who, template, w.Code, c.want, w.Body.String())
				}
			}
		})
	}
}

func TestOutcomes_AnAuthorWhoLostTheRoomCannotStrike(t *testing.T) {
	for _, status := range []string{"left", "banned"} {
		rig := newOutcomeRig(t)
		id := rig.note(t, rig.carried, rig.authorTok, "Ana orders the lock.")
		if _, err := rig.db.Exec(`UPDATE memberships SET status = ? WHERE user_id = ? AND node_id = ?`, status, rig.authorID, rig.nodeID); err != nil {
			t.Fatal(err)
		}
		// On a closed record the gate that stops them is the read gate: a
		// person outside the room is told the proposal does not exist.
		if code := rig.strike(t, rig.carried, id, rig.authorTok); code != http.StatusNotFound {
			t.Errorf("%s author, closed record: want 404, got %d", status, code)
		}
		openGovernanceRecord(t, rig.db, rig.nodeID)
		if code := rig.strike(t, rig.carried, id, rig.authorTok); code != http.StatusForbidden {
			t.Errorf("%s author, open record: want 403, got %d", status, code)
		}
		var body string
		if err := rig.db.QueryRow(`SELECT body FROM proposal_outcomes WHERE id = ?`, id).Scan(&body); err != nil || body == "" {
			t.Errorf("%s author blanked the record anyway: %q (%v)", status, body, err)
		}
	}
}

func TestOutcomes_AnAdminsStrikeKeepsTheWordsForTheRoom(t *testing.T) {
	rig := newOutcomeRig(t)
	openGovernanceRecord(t, rig.db, rig.nodeID)
	byAuthor := rig.note(t, rig.carried, rig.authorTok, "Ana orders the lock.")
	if code := rig.strike(t, rig.carried, byAuthor, rig.adminTok); code != http.StatusOK {
		t.Fatalf("admin strike: %d", code)
	}
	var stored string
	if err := rig.db.QueryRow(`SELECT body FROM proposal_outcomes WHERE id = ?`, byAuthor).Scan(&stored); err != nil || stored != "Ana orders the lock." {
		t.Fatalf("an admin's strike must keep the body in the row, got %q (%v)", stored, err)
	}
	member := outcomesOf(t, rig.get(t, rig.carried, rig.memberTok))[0]
	if member["struck"] != true || member["struck_by_author"] != false || member["body"] != "Ana orders the lock." {
		t.Errorf("a room member should read the struck words: %v", member)
	}
	outsider := outcomesOf(t, rig.get(t, rig.carried, rig.strangerTok))[0]
	if outsider["struck"] != true || outsider["body"] != "" {
		t.Errorf("an outsider must get no words: %v", outsider)
	}
	signedOut := outcomesOf(t, rig.get(t, rig.carried, ""))[0]
	if signedOut["body"] != "" {
		t.Errorf("a signed-out reader must get no words: %v", signedOut)
	}

	// The author's own strike blanks the row.
	own := rig.note(t, rig.carried, rig.authorTok, "A second plan")
	if code := rig.strike(t, rig.carried, own, rig.authorTok); code != http.StatusOK {
		t.Fatalf("author strike: %d", code)
	}
	if err := rig.db.QueryRow(`SELECT body FROM proposal_outcomes WHERE id = ?`, own).Scan(&stored); err != nil || stored != "" {
		t.Errorf("an author's own strike must blank the row, got %q (%v)", stored, err)
	}
	for _, n := range outcomesOf(t, rig.get(t, rig.carried, rig.memberTok)) {
		if n["id"] == own && (n["struck_by_author"] != true || n["body"] != "") {
			t.Errorf("author-struck note read wrongly: %v", n)
		}
	}
}

func TestOutcomes_NoNotificationCarriesTheNote(t *testing.T) {
	rig := newOutcomeRig(t)
	handler.SetNotifier(notifications.NewNotifier(rig.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	if _, err := rig.db.Exec(`INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')`,
		auth.NewUUIDv7(), rig.carried, rig.memberID); err != nil {
		t.Fatal(err)
	}
	rig.note(t, rig.carried, rig.adminTok, "ZEBRA-WORDS go here")
	if _, err := rig.db.Exec(`UPDATE proposal_outcomes SET review_on = ?`, daysFromToday(-1)); err != nil {
		t.Fatal(err)
	}
	handler.SweepOutcomeReviews(rig.db)
	countNotifications(t, rig.db, rig.memberID, notifications.ProposalOutcome, 1)
	countNotifications(t, rig.db, rig.adminID, notifications.ProposalReviewDue, 1)
	var n int
	if err := rig.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE type IN ('proposal.outcome','proposal.review_due')
		AND (body LIKE '%ZEBRA%' OR title LIKE '%ZEBRA%')`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d notifications carry the note's words (%v)", n, err)
	}
	var body string
	if err := rig.db.QueryRow(`SELECT body FROM notifications WHERE type = 'proposal.review_due'`).Scan(&body); err != nil ||
		body != "The review date set on this proposal's note has come." {
		t.Errorf("review_due body = %q (%v)", body, err)
	}
}

func TestOutcomes_SweepWindowAndRecipients(t *testing.T) {
	rig := newOutcomeRig(t)
	handler.SetNotifier(notifications.NewNotifier(rig.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })

	seedDueNote(t, rig, rig.authorID, daysFromToday(-30))
	handler.SweepOutcomeReviews(rig.db)
	if got := countNotifications(t, rig.db, rig.authorID, notifications.ProposalReviewDue, 0); got != 0 {
		t.Errorf("a note due 30 days ago sent %d reminders", got)
	}

	seedDueNote(t, rig, rig.authorID, daysFromToday(-3))
	handler.SweepOutcomeReviews(rig.db)
	handler.SweepOutcomeReviews(rig.db)
	if got := countNotifications(t, rig.db, rig.authorID, notifications.ProposalReviewDue, 1); got != 1 {
		t.Errorf("a note due 3 days ago sent %d reminders, want 1", got)
	}
}

func TestOutcomes_SweepFallsBackToAdminsWhenTheWriterIsDeleted(t *testing.T) {
	rig := newOutcomeRig(t)
	handler.SetNotifier(notifications.NewNotifier(rig.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	seedDueNote(t, rig, rig.authorID, daysFromToday(0))
	if _, err := rig.db.Exec(`UPDATE users SET deleted_at = '2026-12-01T00:00:00.000Z' WHERE id = ?`, rig.authorID); err != nil {
		t.Fatal(err)
	}
	handler.SweepOutcomeReviews(rig.db)
	if got := countNotifications(t, rig.db, rig.adminID, notifications.ProposalReviewDue, 1); got != 1 {
		t.Errorf("the admin got %d reminders, want 1", got)
	}
}

func TestOutcomes_SweepWithNoAdminsSendsNothingAndKeepsTheReminder(t *testing.T) {
	rig := newOutcomeRig(t)
	handler.SetNotifier(notifications.NewNotifier(rig.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	seedDueNote(t, rig, rig.authorID, daysFromToday(0))
	if _, err := rig.db.Exec(`UPDATE memberships SET status = 'left' WHERE node_id = ? AND role IN ('admin','member')`, rig.nodeID); err != nil {
		t.Fatal(err)
	}
	handler.SweepOutcomeReviews(rig.db)
	var marks int
	if err := rig.db.QueryRow(`SELECT COUNT(*) FROM notification_reminders_sent WHERE entity_type = 'proposal_outcome'`).Scan(&marks); err != nil || marks != 0 {
		t.Errorf("nobody was told, so nothing should be marked sent: %d (%v)", marks, err)
	}
}

// A review date is the patch's own day: an hour that is already tomorrow in
// Auckland is still today in Los Angeles.
func TestOutcomes_SweepReadsTheDateInThePatchsZone(t *testing.T) {
	rig := newOutcomeRig(t)
	handler.SetNotifier(notifications.NewNotifier(rig.db))
	t.Cleanup(func() { handler.SetNotifier(nil) })
	now := time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC) // Dec 7 09:00 in Auckland, Dec 6 12:00 in Los Angeles
	seedDueNote(t, rig, rig.authorID, "2026-12-07")
	setZone := func(zone string) {
		if _, err := rig.db.Exec(`UPDATE nodes SET timezone = ? WHERE id = ?`, zone, rig.nodeID); err != nil {
			t.Fatal(err)
		}
	}
	for _, zone := range []string{"America/Los_Angeles", "", "Not/AZone"} {
		setZone(zone)
		handler.SweepOutcomeReviewsAt(rig.db, now)
		if got := countNotifications(t, rig.db, rig.authorID, notifications.ProposalReviewDue, 0); got != 0 {
			t.Fatalf("zone %q: the 7th is not here yet, got %d reminders", zone, got)
		}
	}
	setZone("Pacific/Auckland")
	handler.SweepOutcomeReviewsAt(rig.db, now)
	if got := countNotifications(t, rig.db, rig.authorID, notifications.ProposalReviewDue, 1); got != 1 {
		t.Errorf("Auckland: want 1 reminder, got %d", got)
	}
}

func TestOutcomes_AClosedRecordCarriesNoNoteToAnOutsider(t *testing.T) {
	rig := newOutcomeRig(t)
	rig.note(t, rig.carried, rig.adminTok, "Ana orders the lock.")
	if entries := readRecord(t, rig.db, rig.slug); len(entries) != 0 {
		t.Errorf("a closed record returned %d entries to a stranger", len(entries))
	}
}

func TestOutcomes_AHiddenMembershipIsNotNamedOutsideTheRoom(t *testing.T) {
	rig := newOutcomeRig(t)
	openGovernanceRecord(t, rig.db, rig.nodeID)
	id := rig.note(t, rig.carried, rig.authorTok, "Ana orders the lock.")
	if _, err := rig.db.Exec(`UPDATE memberships SET visible = 0 WHERE user_id = ? AND node_id = ?`, rig.authorID, rig.nodeID); err != nil {
		t.Fatal(err)
	}
	if code := rig.strike(t, rig.carried, rig.note(t, rig.carried, rig.authorTok, "Another"), rig.adminTok); code != http.StatusOK {
		t.Fatal("strike failed")
	}
	out := outcomesOf(t, rig.get(t, rig.carried, rig.strangerTok))
	for _, n := range out {
		if n["author_name"] != handler.HiddenMemberName || n["author_id"] != "" || n["author_username"] != "" {
			t.Errorf("an outsider was told who the hidden author is: %v", n)
		}
	}
	if out[1]["struck_by_name"] == nil || out[1]["struck_by_name"] == "" {
		t.Errorf("the striker should still be named: %v", out[1])
	}
	in := outcomesOf(t, rig.get(t, rig.carried, rig.memberTok))
	if in[0]["id"] != id || in[0]["author_name"] != "oc_author" {
		t.Errorf("a room member should see the name: %v", in[0])
	}
}

func TestOutcomes_TheCapHoldsOnTheInsert(t *testing.T) {
	rig := newOutcomeRig(t)
	for i := 0; i < 20; i++ {
		if code, out := rig.add(t, rig.carried, rig.adminTok, map[string]interface{}{"body": "n"}); code != http.StatusCreated {
			t.Fatalf("note %d: %d %v", i+1, code, out)
		}
	}
	if code, _ := rig.add(t, rig.carried, rig.adminTok, map[string]interface{}{"body": "n"}); code != http.StatusConflict {
		t.Errorf("21st: want 409, got %d", code)
	}
	var n int
	if err := rig.db.QueryRow(`SELECT COUNT(*) FROM proposal_outcomes WHERE proposal_id = ?`, rig.carried).Scan(&n); err != nil || n != 20 {
		t.Errorf("rows = %d (%v)", n, err)
	}
}
