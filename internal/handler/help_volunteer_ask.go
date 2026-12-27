package handler

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// What one save of an ask to volunteer writes
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decision 4): the ask's row, its areas, its answers, and who is rung about
// it. SetHelpVolunteer (help_volunteers.go) checks the request and calls
// these inside one transaction.

// helpNewlyAsked is an area an ask put waiting, with whoever is to hear of it
// now (helpRingsDue).
type helpNewlyAsked struct {
	AreaID     *string
	AreaName   string
	Recipients []string
}

// helpRingEvery is how often one person may ring one coordinator about one
// kind of help, however many areas they name and however they come to be
// waiting again.
const helpRingEvery = 24 * time.Hour

// helpRingsKept is how long a ring is kept: past helpRingEvery it paces
// nothing, and the hourly sweep deletes it a day after that.
const helpRingsKept = 48 * time.Hour

// helpAsk is one save of one person's ask for one kind.
type helpAsk struct {
	KindID, UserID, VolunteerID string
	// Keys are the areas named, nil for the one row of a patch that keeps no
	// areas; Names the patch's areas by id, empty where it keeps none.
	Keys  []*string
	Names map[string]string
	// AskAgain is the person asking again for the declined row of a patch
	// that keeps no areas, which every save names.
	AskAgain bool
}

// helpAreaKey is an area row's key in help_volunteer_declines: the area's
// id, or "" for the row with no area.
func helpAreaKey(area *string) string {
	if area == nil {
		return ""
	}
	return *area
}

// helpRecordDecline records that a coordinator declined the person for an
// area of a kind, or ended their approval there. It replaces an earlier one,
// so the wait runs from the latest.
func helpRecordDecline(q sqlExecutor, kindID, userID string, area *string, by, at string) error {
	_, err := q.Exec(
		`INSERT INTO help_volunteer_declines (kind_id, user_id, area_key, declined_at, declined_by) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT (kind_id, user_id, area_key) DO UPDATE SET declined_at = excluded.declined_at, declined_by = excluded.declined_by`,
		kindID, userID, helpAreaKey(area), at, by)
	return err
}

// helpAskAreas checks the areas an ask names against the patch's list and
// returns them as row keys, in the order named, each once. Where the patch
// keeps no areas the ask names none and is kept as one row with no area (a
// nil key). Whether an ask names enough is helpSetAskAreas's, which knows
// what the ask already holds.
func helpAskAreas(tx *sql.Tx, nodeID string, ids []string) ([]*string, map[string]string, error) {
	areas, err := helpAreasOf(tx, nodeID)
	if err != nil {
		return nil, nil, err
	}
	names := map[string]string{}
	for _, a := range areas {
		names[a.ID] = a.Name
	}
	if len(areas) == 0 {
		if len(ids) > 0 {
			return nil, nil, helpBad("this patch keeps no areas, so an ask to volunteer names none")
		}
		return []*string{nil}, names, nil
	}
	seen := map[string]bool{}
	keys := []*string{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if _, ok := names[id]; !ok {
			return nil, nil, helpBad("that area is not one of this patch's")
		}
		if !seen[id] {
			seen[id] = true
			id := id
			keys = append(keys, &id)
		}
	}
	return keys, names, nil
}

// helpVolunteerRow returns the id of the person's ask for the kind, making it
// if there is none, and stores their listing choice when the request states
// one. changed says whether it wrote anything.
func helpVolunteerRow(tx *sql.Tx, kindID, userID string, visible *bool) (string, bool, error) {
	var id string
	var stored sql.NullBool
	err := tx.QueryRow(`SELECT id, visible FROM help_volunteers WHERE kind_id = ? AND user_id = ?`, kindID, userID).Scan(&id, &stored)
	if errors.Is(err, sql.ErrNoRows) {
		id = auth.NewUUIDv7()
		_, err = tx.Exec(`INSERT INTO help_volunteers (id, kind_id, user_id, visible) VALUES (?, ?, ?, ?)`,
			id, kindID, userID, visible)
		return id, true, err
	}
	if err != nil {
		return "", false, err
	}
	if visible == nil || (stored.Valid && stored.Bool == *visible) {
		return id, false, nil
	}
	_, err = tx.Exec(`UPDATE help_volunteers SET visible = ? WHERE id = ?`, *visible, id)
	return id, true, err
}

// helpSetVolunteerContact stores how the person said to reach them for this
// kind of help, and reports whether that changed anything. A nil contact
// keeps what the ask holds; "" clears it and what was ticked beside it.
func helpSetVolunteerContact(tx *sql.Tx, volunteerID string, contact *string, call, text bool) (bool, error) {
	if contact == nil {
		return false, nil
	}
	if *contact == "" {
		call, text = false, false
	}
	res, err := tx.Exec(
		`UPDATE help_volunteers SET contact = ?, contact_call = ?, contact_text = ?
		  WHERE id = ? AND (contact <> ? OR contact_call <> ? OR contact_text <> ?)`,
		*contact, call, text, volunteerID, *contact, call, text)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// helpSetAskAreas makes the ask's area rows the ones named, and returns the
// areas that are newly waiting and whether it wrote anything.
//
// A declined row is kept whether named or not (SetHelpVolunteer), and counts
// toward the one area an ask must hold where the patch keeps areas, so a
// person whose every area was declined can still change their answers. So
// does an approval with no area on a patch that keeps areas now: it was given
// before the patch had any, the person cannot name it, and leaving it out of
// a save is no reason to lose it. A coordinator of every area, or an admin,
// may end it.
//
// Whether an area may be asked for again is read from the person's last
// decline there, which nothing the person does removes: an area they were
// declined for, stepped back from and named again still waits out the rest
// of the 30 days.
func helpSetAskAreas(tx *sql.Tx, ask helpAsk, now time.Time) ([]helpNewlyAsked, bool, error) {
	type row struct{ id, status string }
	existing := map[string]row{}
	rows, err := tx.Query(
		`SELECT id, COALESCE(area_id, ''), status FROM help_volunteer_areas WHERE volunteer_id = ?`, ask.VolunteerID)
	if err != nil {
		return nil, false, err
	}
	for rows.Next() {
		var r row
		var key string
		if err := rows.Scan(&r.id, &key, &r.status); err != nil {
			_ = rows.Close()
			return nil, false, err
		}
		existing[key] = r
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, false, err
	}
	_ = rows.Close()
	declined, err := stringMap(tx,
		`SELECT area_key, declined_at FROM help_volunteer_declines WHERE kind_id = ? AND user_id = ?`, ask.KindID, ask.UserID)
	if err != nil {
		return nil, false, err
	}

	at := now.Format(time.RFC3339)
	newly := []helpNewlyAsked{}
	changed := false
	named := map[string]bool{}
	held := 0
	for _, area := range ask.Keys {
		key, name := helpAreaKey(area), ""
		if area != nil {
			name = ask.Names[*area]
		}
		named[key] = true
		held++
		was, had := existing[key]
		if had && was.status != "declined" {
			continue
		}
		if had && area == nil && !ask.AskAgain {
			// A patch that keeps no areas names its one row on every save,
			// so naming it asks nothing: it stays declined until the person
			// says they are asking again.
			continue
		}
		if again := helpAskAgainAt(declined[key], now); again != "" {
			if area == nil {
				return nil, false, errHelpRefused{http.StatusConflict, "You can ask again after " + again[:10] + "."}
			}
			return nil, false, errHelpRefused{http.StatusConflict, "You can ask again for that area after " + again[:10] + "."}
		}
		if had {
			// Asked again: it waits from today, and the earlier answer is
			// not this one's.
			_, err = tx.Exec(
				`UPDATE help_volunteer_areas SET status = 'pending', asked_at = ?, answered_by = NULL, answered_at = NULL WHERE id = ?`,
				at, was.id)
		} else {
			_, err = tx.Exec(
				`INSERT INTO help_volunteer_areas (id, volunteer_id, area_id, status, asked_at) VALUES (?, ?, ?, 'pending', ?)`,
				auth.NewUUIDv7(), ask.VolunteerID, area, at)
		}
		if err != nil {
			return nil, false, err
		}
		changed = true
		newly = append(newly, helpNewlyAsked{AreaID: area, AreaName: name})
	}
	for key, r := range existing {
		if named[key] {
			continue
		}
		if r.status == "declined" || (key == "" && r.status == "active" && len(ask.Names) > 0) {
			held++
			continue
		}
		if _, err := tx.Exec(`DELETE FROM help_volunteer_areas WHERE id = ?`, r.id); err != nil {
			return nil, false, err
		}
		changed = true
	}
	if held == 0 {
		return nil, false, helpBad("name at least one area you would cover")
	}
	return newly, changed, nil
}

// stringMap reads a two-column query into a map.
func stringMap(q sqlExecutor, query string, args ...any) (map[string]string, error) {
	out := map[string]string{}
	rows, err := q.Query(query, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return out, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// helpSetAnswers replaces the ask's answers with the ones given, one per
// question answered, and reports whether that changed anything; where it
// would not, it writes nothing. An answer keeps the question it answered:
// where the question and the answer are both unchanged, the wording stored
// with it stays, so an edit to another field never re-binds an old answer to
// a question the patch has since rewritten. A changed answer takes the
// question as it is asked now.
func helpSetAnswers(tx *sql.Tx, volunteerID string, questions []model.HelpQuestion, cleaned []string) (bool, error) {
	type stored struct{ prompt, answer string }
	before := map[string]stored{}
	total := 0
	rows, err := tx.Query(`SELECT COALESCE(question_id, ''), prompt, answer FROM help_volunteer_answers
		WHERE volunteer_id = ?`, volunteerID)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var qid string
		var st stored
		if err := rows.Scan(&qid, &st.prompt, &st.answer); err != nil {
			_ = rows.Close()
			return false, err
		}
		total++
		if qid != "" {
			before[qid] = st
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return false, err
	}
	_ = rows.Close()

	given, same := 0, true
	for i, hq := range questions {
		if cleaned[i] == "" {
			continue
		}
		given++
		if st, ok := before[hq.ID]; !ok || st.answer != cleaned[i] {
			same = false
		}
	}
	if same && given == total {
		return false, nil
	}

	if _, err := tx.Exec(`DELETE FROM help_volunteer_answers WHERE volunteer_id = ?`, volunteerID); err != nil {
		return false, err
	}
	for i, hq := range questions {
		if cleaned[i] == "" {
			continue
		}
		prompt := hq.Prompt
		if st, ok := before[hq.ID]; ok && st.answer == cleaned[i] {
			prompt = st.prompt
		}
		if _, err := tx.Exec(
			`INSERT INTO help_volunteer_answers (id, volunteer_id, question_id, prompt, answer, position)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			auth.NewUUIDv7(), volunteerID, hq.ID, prompt, cleaned[i], i); err != nil {
			return false, err
		}
	}
	return true, nil
}

// helpRingsDue fills in, for each area newly waiting, who covers it
// (helpAskRecipients) and of those only the people this person has not rung
// about this kind in the last helpRingEvery, and records that they are being
// rung now. One person rings one coordinator once a day for one kind,
// whatever areas they name and however often they take one off and put it
// back or step back and ask again; the ask still waits in the list.
func helpRingsDue(tx *sql.Tx, askerID, nodeID, kindID string, newly []helpNewlyAsked, now time.Time) ([]helpNewlyAsked, error) {
	cutoff := now.Add(-helpRingEvery).Format(time.RFC3339)
	due := map[string]bool{}
	for i := range newly {
		recipients, err := helpAskRecipients(tx, nodeID, kindID, newly[i].AreaID)
		if err != nil {
			return nil, err
		}
		kept := []string{}
		for _, uid := range recipients {
			if uid == askerID {
				continue
			}
			ring, seen := due[uid]
			if !seen {
				res, err := tx.Exec(
					`INSERT INTO help_volunteer_rings (asker_id, recipient_id, kind_id, rung_at) VALUES (?, ?, ?, ?)
					 ON CONFLICT (asker_id, recipient_id, kind_id) DO UPDATE SET rung_at = excluded.rung_at
					 WHERE help_volunteer_rings.rung_at <= ?`,
					askerID, uid, kindID, now.Format(time.RFC3339), cutoff)
				if err != nil {
					return nil, err
				}
				n, err := res.RowsAffected()
				if err != nil {
					return nil, err
				}
				ring = n > 0
				due[uid] = ring
			}
			if ring {
				kept = append(kept, uid)
			}
		}
		newly[i].Recipients = kept
	}
	return newly, nil
}

// SweepHelpVolunteerRings deletes the rings that pace nothing any more. It
// is one of handler.RunHourlySweeps.
func SweepHelpVolunteerRings(db *database.DB) {
	cutoff := time.Now().UTC().Add(-helpRingsKept).Format(time.RFC3339)
	if _, err := db.Exec(`DELETE FROM help_volunteer_rings WHERE rung_at < ?`, cutoff); err != nil {
		log.Printf("sweep help volunteer rings: %v", err) // retried next hour
	}
}
