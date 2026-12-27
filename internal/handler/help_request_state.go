package handler

import (
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// Where a help request stands, and the one place it is changed
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// decisions 10, 13 and 17).
//
// help_requests is written by this file and no other:
// TestOnlyTheStateFileWritesHelpRequests fails the build on any write to
// help_requests in any other Go file of the repository. A request moves
//
//	received -> open                  a coordinator read it
//	received, open -> declined        the patch will not serve it
//	received, open -> withdrawn       the person it is for took it back
//	received, open, given -> withdrawn
//	                                  the patch can no longer serve the person
//	                                  it is for (helpUnservableSQL)
//	open -> given                     the first volunteer on it said it was done
//	given -> open                     the person it was for, or a coordinator
//	                                  for somebody with no account, said it
//	                                  was not done
//	given -> confirmed                they said it was done, or nobody said
//	                                  otherwise for helpGivenConfirmAfter
//
// and nothing else. Every request therefore ends, and once it has ended its
// personal details are erased (decision 17). Whether anybody is helping is
// never a state: it is read from help_request_helpers, so a request whose
// volunteers all drop away stays open, with nobody on it, on its
// coordinators' list (decision 13).

// helpTransitions names, for each state a request may move to, the states
// it may move from.
var helpTransitions = map[string][]string{
	"open":      {"received", "given"},
	"declined":  {"received", "open"},
	"withdrawn": {"received", "open", "given"},
	"given":     {"open"},
	"confirmed": {"given"},
}

// helpClosedStates are the ends. Reaching one stamps closed_at, from which
// the thirty days to erasure run (decision 17).
var helpClosedStates = map[string]bool{"confirmed": true, "declined": true, "withdrawn": true}

// helpEraseAfter is how long a closed request keeps its personal details.
// The shipped privacy policy states it (TestThePrivacyPolicySaysWhatHelpHolds).
const helpEraseAfter = 30 * 24 * time.Hour

// helpGivenConfirmAfter is how long a request marked given waits for the
// person it was for to say whether it was done. Past it, nobody having said
// otherwise, the sweep confirms it with nobody recorded as confirming, and
// the thirty days to erasure begin. The privacy policy states it too.
const helpGivenConfirmAfter = 14 * 24 * time.Hour

// errHelpRequestMoved is the 409 for an act on a request that is not where
// the act needs it: answered by somebody else a moment ago, or already past
// that point.
var errHelpRequestMoved = errHelpRefused{http.StatusConflict, "This request has moved on. Reload to see where it stands."}

// helpTransitionBy is who moves a request, and what they say with it. By is
// stamped as the reviewer on open (from received) and declined, and as who
// confirmed on confirmed, where empty is nobody: the sweep. Message is a
// decline's message to the person it was for.
type helpTransitionBy struct {
	By      string
	Message string
}

// helpTransition moves one request from one of the states in from to the
// state to, and is the only writer of help_requests.state. A request not in
// one of those states is errHelpRequestMoved. Moving to given needs a
// volunteer on it who gave the help.
func helpTransition(tx *sql.Tx, requestID string, from []string, to string, by helpTransitionBy) error {
	allowed := map[string]bool{}
	for _, s := range helpTransitions[to] {
		allowed[s] = true
	}
	if len(from) == 0 {
		return fmt.Errorf("help transition to %q from nothing", to)
	}
	for _, s := range from {
		if !allowed[s] {
			return fmt.Errorf("help transition %q -> %q is not one a request makes", s, to)
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	sets := []string{"state = ?", "updated_at = ?"}
	args := []any{to, now}
	notDone := to == "open" && len(from) == 1 && from[0] == "given"
	switch {
	case to == "open" && notDone:
		// Back to open with its volunteers on it, none of them having
		// given it yet: they read the address again, since they are
		// needed again.
		if _, err := tx.Exec(`UPDATE help_request_helpers SET given_at = NULL WHERE request_id = ?`, requestID); err != nil {
			return err
		}
	case to == "open":
		for _, s := range from {
			if s != "received" {
				return fmt.Errorf("help transition to open from %v mixes a review with a not-done", from)
			}
		}
		sets = append(sets, "reviewed_by = ?", "reviewed_at = ?")
		args = append(args, by.By, now)
	case to == "declined":
		sets = append(sets, "reviewed_by = ?", "reviewed_at = ?", "declined_message = ?")
		args = append(args, by.By, now, by.Message)
	case to == "confirmed":
		var confirmedBy any
		if by.By != "" {
			confirmedBy = by.By
		}
		sets = append(sets, "confirmed_by = ?")
		args = append(args, confirmedBy)
	}
	if helpClosedStates[to] {
		sets = append(sets, "closed_at = ?")
		args = append(args, now)
	}
	where := " WHERE id = ? AND erased_at IS NULL AND state IN (" + strings.TrimSuffix(strings.Repeat("?,", len(from)), ",") + ")"
	args = append(args, requestID)
	for _, s := range from {
		args = append(args, s)
	}
	if to == "given" {
		where += " AND EXISTS (SELECT 1 FROM help_request_helpers WHERE request_id = help_requests.id AND given_at IS NOT NULL)"
	}
	res, err := tx.Exec(`UPDATE help_requests SET `+strings.Join(sets, ", ")+where, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return errHelpRequestMoved
	}
	return nil
}

// helpNewRequest is a request as it is created. RecipientID empty is the
// patch's own request, for nobody in particular.
type helpNewRequest struct {
	ID, NodeID, KindID, RecipientID string
	AreaID                          *string
	Description, Address            string
	WantedAt, WantedUntil, GroupID  *string
	HandsWanted                     int
	EnteredBy                       *string
	// Entered is a request a coordinator or admin took down for somebody
	// else. They read it by entering it, so it is born open and reviewed by
	// them; a member's own request is born received.
	Entered bool
}

// helpInsertRequest writes a new request, in the one state it may be born
// in.
func helpInsertRequest(tx *sql.Tx, r helpNewRequest) error {
	now := time.Now().UTC().Format(time.RFC3339)
	state := "received"
	var reviewedBy, reviewedAt any
	if r.Entered {
		state, reviewedBy, reviewedAt = "open", r.EnteredBy, now
	}
	var recipient any
	if r.RecipientID != "" {
		recipient = r.RecipientID
	}
	_, err := tx.Exec(
		`INSERT INTO help_requests (id, node_id, kind_id, area_id, recipient_id, description, address,
		        wanted_at, wanted_until, hands_wanted, group_id, state, entered_by, reviewed_by, reviewed_at,
		        created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.NodeID, r.KindID, r.AreaID, recipient, r.Description, r.Address,
		r.WantedAt, r.WantedUntil, r.HandsWanted, r.GroupID, state, r.EnteredBy, reviewedBy, reviewedAt,
		now, now)
	return err
}

// helpErase empties a request's personal details and keeps the record of it:
// the kind, the area, the dates, who coordinated, who went and how it ended
// (decision 17). The person's name and contact go too, once no other request
// of theirs still holds its details. A member asking for themselves has
// neither stored, since both are their account's. The patch's own request
// has no person, so only the request is emptied.
func helpErase(tx *sql.Tx, requestID string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	var recipientID sql.NullString
	if err := tx.QueryRow(`SELECT recipient_id FROM help_requests WHERE id = ?`, requestID).Scan(&recipientID); err != nil {
		return err
	}
	if _, err := tx.Exec(
		`UPDATE help_requests SET description = '', address = '', declined_message = '',
		        erased_at = COALESCE(erased_at, ?), updated_at = ?
		  WHERE id = ?`, now, now, requestID); err != nil {
		return err
	}
	if !recipientID.Valid {
		return nil
	}
	_, err := tx.Exec(
		`UPDATE help_recipients SET name = '', contact = '', contact_call = 0, contact_text = 0, erased_at = COALESCE(erased_at, ?), updated_at = ?
		  WHERE id = ? AND NOT EXISTS (
		        SELECT 1 FROM help_requests WHERE recipient_id = help_recipients.id AND erased_at IS NULL)`,
		now, now, recipientID.String)
	return err
}

// SweepHelpRequests is the hourly pass that makes every request end, and
// then erases it (decisions 13 and 17):
//
//  1. a request the patch can no longer serve (helpUnservableSQL) is
//     withdrawn, its volunteers taken off, and those who had accepted told;
//  2. a request marked given that nobody has said was or was not done, for
//     helpGivenConfirmAfter since it was first marked, is confirmed with
//     nobody recorded as confirming;
//  3. a request closed for helpEraseAfter is erased.
//
// Each request in its own transaction, so one that fails is tried again on
// the next pass and holds up none of the others.
func SweepHelpRequests(db *database.DB) {
	now := time.Now().UTC()
	each := func(what, query string, act func(tx *sql.Tx, id string) error, args ...any) {
		ids, err := idsList(db, query, args...)
		if err != nil {
			log.Printf("help requests sweep: %s: %v", what, err)
			return
		}
		for _, id := range ids {
			tx, err := db.Begin()
			if err != nil {
				log.Printf("help requests sweep: %v", err)
				return
			}
			if err := act(tx, id); err != nil {
				_ = tx.Rollback()
				log.Printf("help requests sweep: %s %s: %v", what, id, err)
				continue
			}
			if err := tx.Commit(); err != nil {
				log.Printf("help requests sweep: commit %s %s: %v", what, id, err)
			}
		}
	}

	var withdrawn []helpWithdrawal
	each("withdraw",
		`SELECT r.id FROM help_requests r LEFT JOIN help_recipients hr ON hr.id = r.recipient_id JOIN nodes hn ON hn.id = r.node_id
		  WHERE r.erased_at IS NULL AND r.state IN ('received','open','given') AND `+helpUnservableSQL()+`
		  ORDER BY r.created_at, r.id`,
		func(tx *sql.Tx, id string) error {
			w, err := helpWithdrawTx(tx, id)
			if err == nil {
				withdrawn = append(withdrawn, w)
			}
			return err
		})
	notifyHelpRequestsWithdrawn(db, withdrawn)

	each("confirm",
		`SELECT r.id FROM help_requests r
		  WHERE r.erased_at IS NULL AND r.state = 'given'
		    AND (SELECT MIN(h.given_at) FROM help_request_helpers h WHERE h.request_id = r.id) < ?
		  ORDER BY r.created_at, r.id`,
		func(tx *sql.Tx, id string) error {
			return helpTransition(tx, id, []string{"given"}, "confirmed", helpTransitionBy{})
		}, now.Add(-helpGivenConfirmAfter).Format(time.RFC3339))

	each("erase",
		`SELECT id FROM help_requests WHERE erased_at IS NULL AND closed_at IS NOT NULL AND closed_at < ? ORDER BY closed_at`,
		helpErase, now.Add(-helpEraseAfter).Format(time.RFC3339))
}

// helpWithdrawal is one request withdrawn because the patch can no longer
// serve it, and the volunteers who had accepted it and are to be told.
type helpWithdrawal struct {
	RequestID string
	Accepted  []string
}

// helpWithdrawTx withdraws one request that is not yet closed, whatever
// state it is in, taking off everybody on it who has not given the help.
// It is how a request ends when the patch can no longer serve the person it
// is for. It returns who had accepted, for the caller to tell after commit.
func helpWithdrawTx(tx *sql.Tx, requestID string) (helpWithdrawal, error) {
	w := helpWithdrawal{RequestID: requestID}
	var state string
	if err := tx.QueryRow(`SELECT state FROM help_requests WHERE id = ?`, requestID).Scan(&state); err != nil {
		return w, err
	}
	if helpClosedStates[state] {
		return w, nil
	}
	accepted, err := idsList(tx,
		`SELECT user_id FROM help_request_helpers WHERE request_id = ? AND accepted_at IS NOT NULL AND given_at IS NULL ORDER BY user_id`, requestID)
	if err != nil {
		return w, err
	}
	if _, err := tx.Exec(`DELETE FROM help_request_helpers WHERE request_id = ? AND given_at IS NULL`, requestID); err != nil {
		return w, err
	}
	w.Accepted = accepted
	return w, helpTransition(tx, requestID, []string{state}, "withdrawn", helpTransitionBy{})
}

// helpWithdrawRecipientTx withdraws every request not yet closed that a
// member asked for themselves, in one patch, or in every patch where nodeID
// is empty. A ban that is not held for a vote calls it in the ban's own
// transaction, and account deletion in the deletion's, so a request never
// outlives the person's place in the patch; the sweep catches anything
// written another way (helpUnservableSQL).
func helpWithdrawRecipientTx(tx *sql.Tx, nodeID, userID string) ([]helpWithdrawal, error) {
	query := `SELECT r.id FROM help_requests r JOIN help_recipients hr ON hr.id = r.recipient_id
		  WHERE hr.user_id = ? AND r.state IN ('received','open','given')`
	args := []any{userID}
	if nodeID != "" {
		query += ` AND r.node_id = ?`
		args = append(args, nodeID)
	}
	ids, err := idsList(tx, query+` ORDER BY r.created_at, r.id`, args...)
	if err != nil {
		return nil, err
	}
	out := make([]helpWithdrawal, 0, len(ids))
	for _, id := range ids {
		w, err := helpWithdrawTx(tx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, nil
}

// eraseHelpRecipientOf carries out account deletion for the requests a
// person asked for themselves (docs/adr/086): each still open is withdrawn,
// every one is erased, and the recipient row loses its name, its contact and
// its tie to the account. Their requests stay as records, as a vote stays
// counted. Run inside the deletion's transaction.
//
// Their place on other people's requests is the purge list's
// (help_request_helpers, deletionPurges): a row on help not yet given goes,
// and one on help given is the record of who went and stays, naming the
// tombstone.
func eraseHelpRecipientOf(tx *sql.Tx, userID string) error {
	rows, err := tx.Query(
		`SELECT r.id, r.state FROM help_requests r JOIN help_recipients hr ON hr.id = r.recipient_id
		  WHERE hr.user_id = ?`, userID)
	if err != nil {
		return err
	}
	type req struct{ id, state string }
	var reqs []req
	for rows.Next() {
		var r req
		if err := rows.Scan(&r.id, &r.state); err != nil {
			_ = rows.Close()
			return err
		}
		reqs = append(reqs, r)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()
	for _, r := range reqs {
		// DeleteMyAccount has withdrawn these already, so it can tell the
		// volunteers who had accepted; this holds for any other caller.
		if _, err := helpWithdrawTx(tx, r.id); err != nil {
			return err
		}
		if err := helpErase(tx, r.id); err != nil {
			return err
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = tx.Exec(
		`UPDATE help_recipients SET name = '', contact = '', contact_call = 0, contact_text = 0, user_id = NULL,
		        erased_at = COALESCE(erased_at, ?), updated_at = ?
		  WHERE user_id = ?`, now, now, userID)
	return err
}
