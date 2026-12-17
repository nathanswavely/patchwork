package handler

import (
	"database/sql"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// Being put on a request and taken off it, as it reaches the volunteer
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// decisions 9 and 13).
//
// A coordinator chooses when to put somebody on a request and when to take
// them off, so without a pace the two acts would be a way to ring somebody
// as often as a coordinator liked. Each is told at most once a day per
// person per request (help_request_rings), and a person is told they were
// taken off only if they were told, for this assignment, that they were put
// on (help_request_helpers.told_at). A person who set the patch to "nothing"
// is told neither (notifications.PatchLevelQuiets), is recorded as told
// neither, and is marked quiet on the coordinator's read so the coordinator
// reaches them another way.

// helpRequestRingEvery paces both rings, per person per request.
const helpRequestRingEvery = 24 * time.Hour

// helpRingAssigned decides, inside the assignment's transaction, whether the
// volunteer just put on a request is told so, and records it if they are.
func helpRingAssigned(tx *sql.Tx, nodeID, requestID, userID string, now time.Time) (bool, error) {
	if notifications.PatchLevelQuiets(tx, userID, nodeID, notifications.HelpRequestAssigned) {
		return false, nil
	}
	at := now.Format(time.RFC3339)
	res, err := tx.Exec(
		`INSERT INTO help_request_rings (request_id, user_id, assigned_at) VALUES (?, ?, ?)
		 ON CONFLICT (request_id, user_id) DO UPDATE SET assigned_at = excluded.assigned_at
		 WHERE help_request_rings.assigned_at IS NULL OR help_request_rings.assigned_at <= ?`,
		requestID, userID, at, now.Add(-helpRequestRingEvery).Format(time.RFC3339))
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	_, err = tx.Exec(`UPDATE help_request_helpers SET told_at = ? WHERE request_id = ? AND user_id = ?`, at, requestID, userID)
	return err == nil, err
}

// helpRingUnassigned decides, inside the transaction that took a volunteer
// off a request, whether they are told so: only if they were told they were
// put on it (told), and not already told they were taken off it in the last
// day.
func helpRingUnassigned(tx *sql.Tx, nodeID, requestID, userID string, told bool, now time.Time) (bool, error) {
	if !told || notifications.PatchLevelQuiets(tx, userID, nodeID, notifications.HelpRequestUnassigned) {
		return false, nil
	}
	res, err := tx.Exec(
		`INSERT INTO help_request_rings (request_id, user_id, unassigned_at) VALUES (?, ?, ?)
		 ON CONFLICT (request_id, user_id) DO UPDATE SET unassigned_at = excluded.unassigned_at
		 WHERE help_request_rings.unassigned_at IS NULL OR help_request_rings.unassigned_at <= ?`,
		requestID, userID, now.Format(time.RFC3339), now.Add(-helpRequestRingEvery).Format(time.RFC3339))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// helpDropped is one volunteer taken off one request because they no longer
// volunteer for its kind in its area.
type helpDropped struct {
	RequestID string
	Accepted  bool
	// Tell: they are told they were taken off (helpRingUnassigned).
	Tell bool
}

// helpDropUnapprovedTx takes a volunteer off every request of one kind,
// not yet closed and not yet given by them, whose area they are no longer
// approved for (helpStillApprovedSQL): their approval was declined, they
// stepped back from the kind, or they took the area off their ask. A
// pause keeps their places. Run inside the transaction that ended the
// approval, after it.
func helpDropUnapprovedTx(tx *sql.Tx, nodeID, userID, kindID string) ([]helpDropped, error) {
	rows, err := tx.Query(
		`SELECT h.request_id, h.accepted_at IS NOT NULL, h.told_at IS NOT NULL
		   FROM help_request_helpers h JOIN help_requests r ON r.id = h.request_id
		  WHERE h.user_id = ? AND r.kind_id = ? AND h.given_at IS NULL
		    AND r.state IN ('received','open','given')
		    AND NOT `+helpStillApprovedSQL("h.user_id", "r.kind_id", "r.area_id")+`
		  ORDER BY h.request_id`, userID, kindID)
	if err != nil {
		return nil, err
	}
	type row struct {
		helpDropped
		told bool
	}
	var found []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.RequestID, &r.Accepted, &r.told); err != nil {
			_ = rows.Close()
			return nil, err
		}
		found = append(found, r)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()
	now := time.Now().UTC()
	out := make([]helpDropped, 0, len(found))
	for _, r := range found {
		if _, err := tx.Exec(`DELETE FROM help_request_helpers WHERE request_id = ? AND user_id = ? AND given_at IS NULL`,
			r.RequestID, userID); err != nil {
			return nil, err
		}
		if r.Tell, err = helpRingUnassigned(tx, nodeID, r.RequestID, userID, r.told, now); err != nil {
			return nil, err
		}
		out = append(out, r.helpDropped)
	}
	return out, nil
}

// notifyHelpDropped tells, after commit, what helpDropUnapprovedTx did.
// Where a coordinator ended the approval (byOther) the volunteer is told,
// if helpRingUnassigned allowed it. Where the volunteer stepped back
// themselves, they are not told what they did, and the coordinators of each
// request are told a volunteer can no longer help, so they find somebody
// else.
func notifyHelpDropped(db *database.DB, volunteer *model.User, actorID string, dropped []helpDropped, byOther bool) {
	for _, d := range dropped {
		if byOther {
			if d.Tell {
				notifyHelpRequestUnassigned(db, d.RequestID, actorID, []string{volunteer.ID}, "approval_ended")
			}
			continue
		}
		notifyHelpRequestHelperDeclined(db, d.RequestID, volunteer, d.Accepted)
	}
}
