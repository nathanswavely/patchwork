package handler

import (
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// Going: a person's private mark that they mean to be at an event
// (docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md).
//
// The whole design is what this file does NOT contain: no function here
// returns a user id, a name or a row of event_going to anyone but the
// person whose row it is. The host reads goingForHost, which is a band and
// at most a number. TestNoEndpointNamesWhoIsGoing holds that line; if you
// are about to add a query that selects user_id from this table for
// somebody else to read, that record is what you are amending.
//
// No audit-log line is written for either verb. Instance admins read that
// log, and a line per mark would be the list of names by another route
// (the same reason a block writes none).

// goingExactFrom is the smallest count a host is told exactly. One or two
// marks read as "a few": on a small event an exact 1 names somebody to
// anyone who knows who was asked.
const goingExactFrom = 3

// goingKeptAfter is how long a mark outlives its event: as far back as the
// personal feed reaches (feedWindowBack), and no further.
const goingKeptAfter = feedWindowBack

// MarkGoing handles PUT /api/v1/events/{id}/going.
func MarkGoing(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		eventID := r.PathValue("id")

		var nodeID, visibility, status, startsAt string
		var endsAt *string
		err := db.QueryRow(
			`SELECT e.node_id, e.visibility, e.status, e.starts_at, e.ends_at
			 FROM events e JOIN nodes n ON e.node_id = n.id
			 WHERE e.id = ? AND e.removed_at IS NULL
			   AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`, eventID,
		).Scan(&nodeID, &visibility, &status, &startsAt, &endsAt)
		// One answer for "no such event", "not published yet" and "not
		// yours to read": the same 404 GetEvent gives a reader it turns
		// away, so this verb cannot be used to ask whether an event exists.
		if err != nil || status != "active" || !canReadEvent(db, user, nodeID, visibility) {
			writeJSONError(w, http.StatusNotFound, "event not found")
			return
		}

		// Not for a night that is over. A mark on a past event is only a
		// record of where somebody was.
		over := startsAt
		if endsAt != nil && *endsAt != "" {
			over = *endsAt
		}
		if over < clock.Now() {
			writeJSONError(w, http.StatusConflict, "this event has already happened")
			return
		}

		if _, err := db.Exec(
			`INSERT OR IGNORE INTO event_going (event_id, user_id, created_at) VALUES (?, ?, ?)`,
			eventID, user.ID, clock.Now(),
		); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to save")
			return
		}
		writeViewerGoing(w, true)
	}
}

// UnmarkGoing handles DELETE /api/v1/events/{id}/going.
//
// Always the same answer: whether there was a mark, whether the event still
// exists, whether the caller can still read it. A person whose event went
// members-only after they marked it must still be able to take the mark
// back, and a verb that answered differently for an event the caller cannot
// read would tell them it exists.
func UnmarkGoing(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		if _, err := db.Exec(
			`DELETE FROM event_going WHERE event_id = ? AND user_id = ?`,
			r.PathValue("id"), user.ID,
		); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to save")
			return
		}
		writeViewerGoing(w, false)
	}
}

func writeViewerGoing(w http.ResponseWriter, going bool) {
	writeJSONStatus(w, http.StatusOK, map[string]interface{}{"viewer_going": going})
}

// viewerGoing reports the viewer's own mark on one event.
func viewerGoing(db *database.DB, user *model.User, eventID string) bool {
	if user == nil {
		return false
	}
	var one int
	return db.QueryRow(
		`SELECT 1 FROM event_going WHERE event_id = ? AND user_id = ?`, eventID, user.ID,
	).Scan(&one) == nil
}

// viewerGoingAmong returns which of eventIDs the viewer has marked: the
// listing's version of viewerGoing, one query for the page.
func viewerGoingAmong(db *database.DB, user *model.User, eventIDs []string) map[string]bool {
	marked := map[string]bool{}
	if user == nil || len(eventIDs) == 0 {
		return marked
	}
	args := make([]interface{}, 0, len(eventIDs)+1)
	args = append(args, user.ID)
	for _, id := range eventIDs {
		args = append(args, id)
	}
	rows, err := db.Query(
		`SELECT event_id FROM event_going WHERE user_id = ? AND event_id IN (?`+
			strings.Repeat(",?", len(eventIDs)-1)+`)`, args...)
	if err != nil {
		return marked
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			marked[id] = true
		}
	}
	return marked
}

// goingOnOwnCalendarSQL is the second way an event reaches a person's own
// calendar (scope=my, the personal feed): they marked it and can still read
// it. `alias` is the events row. The reading rule is eventVisibleSQL, asked
// at read time, so a mark on an event whose tier later closed stops showing
// without anything having to delete it.
func goingOnOwnCalendarSQL(alias string, user *model.User) (string, []interface{}) {
	visible, visibleArgs := eventVisibleSQL(alias, user)
	return `(EXISTS (SELECT 1 FROM event_going eg WHERE eg.event_id = ` + alias + `.id AND eg.user_id = ?)
		AND ` + visible + `)`, append([]interface{}{user.ID}, visibleArgs...)
}

// hostsEvent reports whether user is on the host side of an event for the
// purpose of reading its count: an admin of the event's own patch, or an
// admin of a co-host patch whose confirmed link carries edit rights.
//
// Deliberately narrower than eventDirectEditor and userCoEditsEvent, which
// both wave an instance admin through. An instance admin with no role on
// either patch is not planning this night (docs/adr/115), and neither is
// the member who posted it.
func hostsEvent(db *database.DB, user *model.User, eventID, nodeID string) bool {
	if user == nil {
		return false
	}
	var one int
	return db.QueryRow(
		`SELECT 1 FROM memberships m
		 WHERE m.user_id = ? AND m.status = 'active' AND m.role = 'admin'
		   AND (m.node_id = ? OR EXISTS (
		        SELECT 1 FROM event_links l JOIN nodes ln ON ln.id = l.node_id
		        WHERE l.event_id = ? AND l.node_id = m.node_id
		          AND l.status = 'confirmed' AND l.can_edit = 1
		          AND ln.status = 'active' AND ln.removed_at IS NULL))
		 LIMIT 1`, user.ID, nodeID, eventID,
	).Scan(&one) == nil
}

// goingForHost is what a host reads: a band, and a number only from
// goingExactFrom up. It counts only marks whose owner can still read the
// event, so a person the tier has since closed the event to has left the
// count as well as lost it from their calendar. A suspended account cannot
// sign in, so it reads nothing and is not counted either; the mark is kept
// and counts again if the suspension is lifted.
func goingForHost(db *database.DB, eventID string) (band string, count *int) {
	var n int
	// canReadEvent, per marker, in SQL: the same three branches as
	// eventVisibleSQL with the marker's id where the viewer's would be.
	err := db.QueryRow(
		`SELECT COUNT(*) FROM event_going eg
		 JOIN events e ON e.id = eg.event_id
		 JOIN users u ON u.id = eg.user_id AND u.deleted_at IS NULL AND u.suspended_at IS NULL
		 WHERE eg.event_id = ?
		   AND (e.visibility = 'public' OR EXISTS (
		        SELECT 1 FROM memberships evm JOIN nodes evn ON evn.id = evm.node_id
		        WHERE evm.user_id = eg.user_id AND evm.node_id = e.node_id
		          AND evm.status = 'active'
		          AND (evm.role IN ('member','admin')
		               OR (evm.role = 'follower' AND e.visibility = 'followers'
		                   AND `+followerEventsAllowedSQL("evn")+`))))`, eventID,
	).Scan(&n)
	switch {
	case err != nil || n == 0:
		return "none", nil
	case n < goingExactFrom:
		return "few", nil
	}
	return "count", &n
}

// carryGoingMarks moves every mark on one event to another, for the one
// case where an event row is deleted and the night it stood for goes on as
// a different row: a duplicate absorbed into the event it duplicated
// (absorbDuplicate). A person already marked on both keeps the one they
// have. The rows go from the table to the table and nothing is read back,
// so this is not a query that names anybody. Whether a carried mark
// shows or counts on the surviving event is decided where every mark is,
// at read time.
func carryGoingMarks(tx *sql.Tx, fromEventID, toEventID string) error {
	_, err := tx.Exec(
		`INSERT OR IGNORE INTO event_going (event_id, created_at, user_id)
		 SELECT ?, eg.created_at, eg.user_id FROM event_going eg WHERE eg.event_id = ?`,
		toEventID, fromEventID)
	return err
}

// SweepGoing deletes every mark whose event ended more than goingKeptAfter
// ago. Run from the hourly loop. Marks are not kept: past that window the
// row is only a record of where somebody said they would be.
func SweepGoing(db *database.DB) {
	cutoff := clock.Format(time.Now().Add(-goingKeptAfter))
	_, _ = db.Exec( // a failed sweep is retried next hour
		`DELETE FROM event_going WHERE event_id IN (
			SELECT id FROM events WHERE COALESCE(NULLIF(ends_at,''), starts_at) < ?)`, cutoff)
}
