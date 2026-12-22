package handler

import (
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// treeSizingEventCounts returns, per patch id, the events that size its
// tile: event_count's own rule (every active event the viewer may read,
// the patch's own plus confirmed links into it), with a repeating event
// counted once however many dates it has
// (docs/adr/2026-12-20-a-repeating-event-sizes-a-tile-once.md).
//
// A series' dates are ordinary rows, 90 days ahead and kept once past, so
// counted by row one weekly night was 13 events the day it was made and
// one more every week, and a patch with a single karaoke night outgrew
// one with thirty members. A date taken out of its series has no
// series_id and counts as the event of its own it has become.
func treeSizingEventCounts(db *database.DB, user *model.User) map[string]int {
	visCond, visArgs := eventVisibleSQL("e", user)
	args := append([]interface{}{}, visArgs...)
	args = append(args, visArgs...)
	rows, err := db.Query(`
		SELECT node_id, COUNT(DISTINCT k) FROM (
			SELECT e.node_id AS node_id, COALESCE(e.series_id, e.id) AS k FROM events e
			 WHERE e.status = 'active' AND `+visCond+`
			UNION ALL
			SELECT el.node_id, COALESCE(e.series_id, e.id) FROM event_links el
			  JOIN events e ON e.id = el.event_id
			 WHERE el.status = 'confirmed' AND e.status = 'active' AND `+visCond+`
		) GROUP BY node_id`, args...)
	counts := map[string]int{}
	if err != nil {
		return counts
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var n int
		if rows.Scan(&id, &n) == nil {
			counts[id] = n
		}
	}
	return counts
}
