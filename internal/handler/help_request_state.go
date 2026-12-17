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
// help_requests.state is written by this file and no other:
// TestOnlyTheStateFileWritesARequestsState fails the build on an UPDATE or
// an INSERT of help_requests anywhere else in the package. A request moves
//
//	received -> open                  a coordinator read it
//	received, open -> declined        the patch will not serve it
//	received, open -> withdrawn       the person it is for took it back
//	open -> given                     the first volunteer on it said it was done
//	given -> confirmed                the person it was for, or a coordinator
//	                                  for them, said it arrived
//
// and nothing else. Whether anybody is helping is never a state: it is read
// from help_request_helpers, so a request whose volunteers all drop away
// stays open, with nobody on it, on its coordinators' list (decision 13).

// helpTransitions names, for each state a request may move to, the states
// it may move from.
var helpTransitions = map[string][]string{
	"open":      {"received"},
	"declined":  {"received", "open"},
	"withdrawn": {"received", "open"},
	"given":     {"open"},
	"confirmed": {"given"},
}

// helpClosedStates are the ends. Reaching one stamps closed_at, from which
// the thirty days to erasure run (decision 17).
var helpClosedStates = map[string]bool{"confirmed": true, "declined": true, "withdrawn": true}

// helpEraseAfter is how long a closed request keeps its personal details.
const helpEraseAfter = 30 * 24 * time.Hour

// errHelpRequestMoved is the 409 for an act on a request that is not where
// the act needs it: answered by somebody else a moment ago, or already past
// that point.
var errHelpRequestMoved = errHelpRefused{http.StatusConflict, "This request has moved on. Reload to see where it stands."}

// helpTransitionBy is who moves a request, and what they say with it. By is
// stamped as the reviewer on open and declined, and as who confirmed on
// confirmed. Message is a decline's message to the person it was for.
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
	switch to {
	case "open":
		sets = append(sets, "reviewed_by = ?", "reviewed_at = ?")
		args = append(args, by.By, now)
	case "declined":
		sets = append(sets, "reviewed_by = ?", "reviewed_at = ?", "declined_message = ?")
		args = append(args, by.By, now, by.Message)
	case "confirmed":
		sets = append(sets, "confirmed_by = ?")
		args = append(args, by.By)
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

// helpNewRequest is a request as it is created.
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
	_, err := tx.Exec(
		`INSERT INTO help_requests (id, node_id, kind_id, area_id, recipient_id, description, address,
		        wanted_at, wanted_until, hands_wanted, group_id, state, entered_by, reviewed_by, reviewed_at,
		        created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.NodeID, r.KindID, r.AreaID, r.RecipientID, r.Description, r.Address,
		r.WantedAt, r.WantedUntil, r.HandsWanted, r.GroupID, state, r.EnteredBy, reviewedBy, reviewedAt,
		now, now)
	return err
}

// helpErase empties a request's personal details and keeps the record of it:
// the kind, the area, the dates, who coordinated, who went and how it ended
// (decision 17). The person's name and contact go too, once no other request
// of theirs still holds its details. A member asking for themselves has
// neither stored, since both are their account's.
func helpErase(tx *sql.Tx, requestID string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	var recipientID string
	if err := tx.QueryRow(`SELECT recipient_id FROM help_requests WHERE id = ?`, requestID).Scan(&recipientID); err != nil {
		return err
	}
	if _, err := tx.Exec(
		`UPDATE help_requests SET description = '', address = '', declined_message = '',
		        erased_at = COALESCE(erased_at, ?), updated_at = ?
		  WHERE id = ?`, now, now, requestID); err != nil {
		return err
	}
	_, err := tx.Exec(
		`UPDATE help_recipients SET name = '', contact = '', erased_at = COALESCE(erased_at, ?), updated_at = ?
		  WHERE id = ? AND NOT EXISTS (
		        SELECT 1 FROM help_requests WHERE recipient_id = help_recipients.id AND erased_at IS NULL)`,
		now, now, recipientID)
	return err
}

// SweepHelpRequests erases the requests that closed more than thirty days
// ago (decision 17). Each in its own transaction, so one that fails is tried
// again on the next pass and holds up none of the others.
func SweepHelpRequests(db *database.DB) {
	cutoff := time.Now().UTC().Add(-helpEraseAfter).Format(time.RFC3339)
	ids, err := idsList(db,
		`SELECT id FROM help_requests WHERE erased_at IS NULL AND closed_at IS NOT NULL AND closed_at < ? ORDER BY closed_at`, cutoff)
	if err != nil {
		log.Printf("help requests sweep: %v", err)
		return
	}
	for _, id := range ids {
		tx, err := db.Begin()
		if err != nil {
			log.Printf("help requests sweep: %v", err)
			return
		}
		if err := helpErase(tx, id); err != nil {
			_ = tx.Rollback()
			log.Printf("help requests sweep: erase %s: %v", id, err)
			continue
		}
		if err := tx.Commit(); err != nil {
			log.Printf("help requests sweep: commit %s: %v", id, err)
		}
	}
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
		if r.state == "received" || r.state == "open" {
			if _, err := tx.Exec(`DELETE FROM help_request_helpers WHERE request_id = ?`, r.id); err != nil {
				return err
			}
			if err := helpTransition(tx, r.id, []string{r.state}, "withdrawn", helpTransitionBy{By: userID}); err != nil {
				return err
			}
		}
		if err := helpErase(tx, r.id); err != nil {
			return err
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = tx.Exec(
		`UPDATE help_recipients SET name = '', contact = '', user_id = NULL,
		        erased_at = COALESCE(erased_at, ?), updated_at = ?
		  WHERE user_id = ?`, now, now, userID)
	return err
}
