package handler

import (
	"log"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// commentReportEscalationAfter is how long a comment report may wait for its
// patch's admins before it also goes to the instance's
// (docs/adr/2026-12-02-a-report-nobody-answers-goes-up-a-step.md, decision 3).
// Only comment reports ever escalate; notice and reply reports never do
// (decision 4).
const commentReportEscalationAfter = 24 * time.Hour

// SweepReports escalates every comment report that has been pending for
// longer than commentReportEscalationAfter: it stamps escalated_at, which is
// what lists the report in the instance queue, and tells the instance's
// admins once. The UPDATE refuses a row already stamped, so a report is
// announced exactly once however often the sweep runs, or however many
// sweeps overlap.
func SweepReports(db *database.DB) {
	now, err := clock.Parse(clock.Now())
	if err != nil {
		log.Printf("report sweep: %v", err)
		return
	}
	cutoff := clock.Format(now.Add(-commentReportEscalationAfter))
	rows, err := db.Query(`SELECT id FROM content_reports
	                       WHERE entity_type = 'comment' AND status = 'pending'
	                         AND escalated_at IS NULL AND created_at < ?
	                       ORDER BY id`, cutoff)
	if err != nil {
		log.Printf("report sweep: %v", err)
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	if err := rows.Close(); err != nil {
		log.Printf("report sweep: %v", err)
	}

	for _, id := range ids {
		res, err := db.Exec(`UPDATE content_reports SET escalated_at = ?
		                     WHERE id = ? AND status = 'pending' AND escalated_at IS NULL`, clock.Now(), id)
		if err != nil {
			log.Printf("report %s: escalate failed: %v", id, err)
			continue
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		// No actor and no reporter in the words: the clock sent it up.
		notify(notifications.Event{
			Type:     notifications.AdminReportEscalated,
			EntityID: id,
			Title:    "A reported comment has waited a day",
			Body:     "A comment under a proposal was reported and its patch's admins have not answered. You can read and settle it here.",
			Link:     weblink.AdminReports(),
		})
		log.Printf("report %s: comment report escalated to the instance's admins", id)
	}
}
