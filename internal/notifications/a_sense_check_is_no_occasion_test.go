package notifications

import (
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// A sense check asks and decides nothing
// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
//
// The inactivity sweep measures absence from the first proposal an admin let
// pass. A sense check is a proposals row with a clock, so it would start that
// clock for every admin who did not answer it, and then vacate their seat for
// not answering a question nothing depended on. And it is not governance
// activity either, raised or answered.

func seedSenseCheckAt(t *testing.T, db *database.DB, nodeID string, daysAgo int) string {
	t.Helper()
	id := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, state, proposal_type, duration_hours, created_at, sense_check)
		 SELECT ?, id, owner_id, 'A question', '', 'open', 'sounding', 'other', 72, ?, 1 FROM nodes WHERE id = ?`,
		id, ago(daysAgo), nodeID); err != nil {
		t.Fatalf("seed sense check: %v", err)
	}
	return id
}

func seedSenseAnswer(t *testing.T, db *database.DB, proposalID, userID string, daysAgo int) {
	t.Helper()
	if _, err := db.Exec(
		`INSERT INTO sense_answers (id, proposal_id, user_id, answer, created_at) VALUES (?, ?, ?, 'good', ?)`,
		auth.NewUUIDv7(), proposalID, userID, ago(daysAgo)); err != nil {
		t.Fatalf("seed sense answer: %v", err)
	}
}

// Not answering counts against nobody: a sense check is no occasion.
func TestSweep_ASenseCheckIsNoOccasion(t *testing.T) {
	db := sweepDB(t)
	n := NewNotifier(db)
	nodeID := seedPatch(t, db, "sense-quiet", "longest_tenure", 30)
	admin := seedPerson(t, db, "sensequietadmin")
	seat := seedSeat(t, db, admin, nodeID, "admin", 400)
	seedSenseCheckAt(t, db, nodeID, 90)

	SweepInactiveAdmins(n)

	if got := roleOfSeat(t, db, seat); got != "admin" {
		t.Errorf("an admin who never answered a sense check lost the seat, got %q", got)
	}
	if got := countRows(t, db, countWarnings(seat)); got != 0 {
		t.Errorf("an admin who never answered a sense check was warned %d times", got)
	}
}

// Neither answering nor raising a sense check is a governance act: an admin who
// let a real proposal pass loses the seat whatever they did with the question.
// Otherwise one anonymous click would keep a seat, and who survived the sweep
// would reveal who answered.
func TestSweep_AnsweringOrRaisingASenseCheckDoesNotResetTheClock(t *testing.T) {
	db := sweepDB(t)
	n := NewNotifier(db)
	nodeID := seedPatch(t, db, "sense-clock", "longest_tenure", 30)
	answerer := seedPerson(t, db, "senseclockanswerer")
	answererSeat := seedSeat(t, db, answerer, nodeID, "admin", 400)
	asker := seedPerson(t, db, "senseclockasker")
	askerSeat := seedSeat(t, db, asker, nodeID, "admin", 400)
	silent := seedPerson(t, db, "senseclocksilent")
	silentSeat := seedSeat(t, db, silent, nodeID, "admin", 400)
	seedOccasion(t, db, nodeID, 61)
	question := seedSenseCheckAt(t, db, nodeID, 10)
	seedSenseAnswer(t, db, question, answerer, 5)
	if _, err := db.Exec(`UPDATE proposals SET author_id = ? WHERE id = ?`, asker, question); err != nil {
		t.Fatalf("author the sense check: %v", err)
	}

	SweepInactiveAdmins(n)

	for name, seat := range map[string]string{"answerer": answererSeat, "asker": askerSeat, "silent": silentSeat} {
		if got := roleOfSeat(t, db, seat); got != "member" {
			t.Errorf("%s: an admin who let a 61-day-old proposal pass keeps the seat, got %q", name, got)
		}
	}
}
