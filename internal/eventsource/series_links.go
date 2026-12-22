package eventsource

import (
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
)

// A repeating event keeps its co-hosts
// (docs/adr/2026-12-22-a-repeating-event-keeps-its-co-hosts.md).
//
// event_series_links holds the arrangement; the dates wear it as ordinary
// event_links rows, which is what every list, feed and page already reads.
// This file is the only place a series link is copied onto a date or taken
// off one. It reaches only dates that still follow the series and have not
// started, the same reach Reconcile has: a date somebody edited on its own
// left the series and keeps the co-hosts it had, and a date that happened
// is the record.

// seriesLink is one confirmed co-host of a series, as a date wears it.
type seriesLink struct {
	nodeID, requestedBy string
	canEdit             bool
}

func confirmedSeriesLinks(q querier, seriesID string) ([]seriesLink, error) {
	rows, err := q.Query(
		`SELECT node_id, requested_by, can_edit FROM event_series_links
		 WHERE series_id = ? AND status = 'confirmed'`, seriesID)
	if err != nil {
		return nil, err
	}
	var out []seriesLink
	for rows.Next() {
		var l seriesLink
		if err := rows.Scan(&l.nodeID, &l.requestedBy, &l.canEdit); err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	return out, rows.Close()
}

// wearLink puts one co-host on one date. A link the date already holds is
// kept as it stands when confirmed, edit rights included, because the two
// patches arranged that date themselves; a pending one is confirmed, since
// both sides have now said yes to every date.
func wearLink(q querier, eventID string, l seriesLink) error {
	_, err := q.Exec(
		`INSERT INTO event_links (id, event_id, node_id, status, initiated_by, requested_by, can_edit, confirmed_at)
		 VALUES (?, ?, ?, 'confirmed', 'owner', ?, ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		 ON CONFLICT (event_id, node_id) DO UPDATE SET
		   status = 'confirmed',
		   confirmed_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		 WHERE event_links.status = 'pending'`,
		auth.NewUUIDv7(), eventID, l.nodeID, l.requestedBy, l.canEdit)
	return err
}

// wearSeriesLinks puts every confirmed co-host of a series on a date the
// series has just made. Called for new rows only: a co-host taken off one
// date stays off it, because the hourly pass never revisits a row.
func wearSeriesLinks(q querier, seriesID, eventID string) error {
	links, err := confirmedSeriesLinks(q, seriesID)
	if err != nil {
		return err
	}
	for _, l := range links {
		if err := wearLink(q, eventID, l); err != nil {
			return err
		}
	}
	return nil
}

// UpcomingSeriesDates lists the dates that still follow a series and have
// not started, soonest first.
func UpcomingSeriesDates(q querier, seriesID string, now time.Time) ([]string, error) {
	rows, err := q.Query(
		`SELECT id, starts_at FROM events
		 WHERE series_id = ? AND removed_at IS NULL ORDER BY starts_at`, seriesID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id, startsAt string
		if err := rows.Scan(&id, &startsAt); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if t, err := clock.Parse(startsAt); err == nil && t.After(now) {
			ids = append(ids, id)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	return ids, rows.Close()
}

// WearSeriesLink puts one confirmed co-host on every upcoming date of its
// series. The row must already be confirmed; a pending one puts nobody
// anywhere.
func WearSeriesLink(q querier, seriesID, nodeID string, now time.Time) error {
	var l seriesLink
	l.nodeID = nodeID
	if err := q.QueryRow(
		`SELECT requested_by, can_edit FROM event_series_links
		 WHERE series_id = ? AND node_id = ? AND status = 'confirmed'`,
		seriesID, nodeID).Scan(&l.requestedBy, &l.canEdit); err != nil {
		return err
	}
	ids, err := UpcomingSeriesDates(q, seriesID, now)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := wearLink(q, id, l); err != nil {
			return err
		}
	}
	return nil
}

// DropSeriesLink takes a co-host off every upcoming date of a series.
func DropSeriesLink(q querier, seriesID, nodeID string, now time.Time) error {
	ids, err := UpcomingSeriesDates(q, seriesID, now)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := q.Exec(`DELETE FROM event_links WHERE event_id = ? AND node_id = ?`, id, nodeID); err != nil {
			return err
		}
	}
	return nil
}

// SetSeriesLinkEditRights carries a change of a co-host's edit rights to
// every upcoming date of the series.
func SetSeriesLinkEditRights(q querier, seriesID, nodeID string, canEdit bool, now time.Time) error {
	ids, err := UpcomingSeriesDates(q, seriesID, now)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := q.Exec(`UPDATE event_links SET can_edit = ? WHERE event_id = ? AND node_id = ?`, canEdit, id, nodeID); err != nil {
			return err
		}
	}
	return nil
}

// CopySeriesLinks gives a series split off another the same co-hosts, on
// the same terms, pending requests included. The dates handed over keep
// the links they already wear; the copy is what puts co-hosts on the dates
// the new rule adds.
func CopySeriesLinks(q querier, fromSeriesID, toSeriesID string) error {
	rows, err := q.Query(
		`SELECT node_id, status, requested_by, can_edit, created_at, confirmed_at
		 FROM event_series_links WHERE series_id = ?`, fromSeriesID)
	if err != nil {
		return err
	}
	type row struct {
		nodeID, status, requestedBy, createdAt string
		canEdit                                bool
		confirmedAt                            *string
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.nodeID, &r.status, &r.requestedBy, &r.canEdit, &r.createdAt, &r.confirmedAt); err != nil {
			_ = rows.Close()
			return err
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, r := range all {
		if _, err := q.Exec(
			`INSERT INTO event_series_links (id, series_id, node_id, status, requested_by, can_edit, created_at, confirmed_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			auth.NewUUIDv7(), toSeriesID, r.nodeID, r.status, r.requestedBy, r.canEdit, r.createdAt, r.confirmedAt); err != nil {
			return err
		}
	}
	return nil
}
