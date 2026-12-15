package notifications

import (
	"context"
	"log"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// StartReminderWorker runs a background goroutine for the sweeps that are
// time-based rather than act-based: expiring claim setups, the bulletin,
// inactive seats, and hygiene. It no longer reminds anyone about an
// event (docs/adr/093). Same pattern as ap/delivery.go — ticker + context
// cancellation.
func StartReminderWorker(ctx context.Context, notifier *Notifier) {
	go func() {
		ticker := time.NewTicker(1 * time.Hour)
		defer ticker.Stop()

		// Run once at startup after a short delay.
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
		RunReminders(notifier)

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				RunReminders(notifier)
			}
		}
	}()
}

// RunReminders is one pass of the hourly worker. Exported so cmd/sim can run
// the same pass the server runs after it moves the world (docs/adr/096).
func RunReminders(n *Notifier) {
	// The proposal-deadline notice used to be sent from here, to every member
	// of the patch, once per proposal, in the last 24 hours. It now belongs
	// to handler.SweepVoteNotices, which addresses it to the people who are
	// still carrying the obligation and says where the vote stands
	// (docs/adr/093). It lives there because the electorate is one set
	// expressed once (docs/adr/044), and that one expression is in
	// internal/handler — which this package cannot import.
	checkClaimSetupExpiring(n)
	sendBulletin(n)
	cleanupOldNotifications(n)
	ExpireStaleClaims(n.DB)
	// Seats that went quiet, and the succession that catches a patch they
	// leave empty (docs/adr/051).
	SweepInactiveAdmins(n)
}

// ExpireStaleClaims moves pending claim requests older than 30 days to
// 'expired' (docs/adr/030). Hygiene, not security — an open claim blocks
// nobody but its author, and re-opening costs nothing. Exported so the
// claim tests can trigger the sweep directly.
func ExpireStaleClaims(db *database.DB) {
	cutoff := clock.Format(time.Now().Add(-30 * 24 * time.Hour))
	now := clock.Now()
	result, err := db.Exec(
		"UPDATE claim_requests SET status = 'expired', updated_at = ? WHERE status = 'pending' AND created_at < ?",
		now, cutoff,
	)
	if err != nil {
		log.Printf("reminders: claim expiry sweep: %v", err)
		return
	}
	if rows, _ := result.RowsAffected(); rows > 0 {
		log.Printf("reminders: expired %d stale claims", rows)
	}
}

// checkClaimSetupExpiring reminds a claimant once when their approved
// claim's setup window closes within 3 days (docs/adr/039). Deduplicated via
// notification_reminders_sent (tellOnce) so disabling or deleting in-app
// notifications never causes hourly repeat emails.
func checkClaimSetupExpiring(n *Notifier) {
	now := clock.Now()
	soon := clock.Format(time.Now().Add(3 * 24 * time.Hour))

	rows, err := n.DB.Query(
		`SELECT cr.id, cr.user_id, cr.setup_expires_at, n.id, n.slug, n.name
		 FROM claim_requests cr
		 JOIN nodes n ON n.id = cr.node_id AND n.status = 'unclaimed' AND n.removed_at IS NULL
		 WHERE cr.status = 'approved'
		   AND cr.setup_expires_at IS NOT NULL
		   AND cr.setup_expires_at > ?
		   AND cr.setup_expires_at <= ?`,
		now, soon,
	)
	if err != nil {
		log.Printf("reminders: claim setup expiry query: %v", err)
		return
	}

	type expiringClaim struct {
		claimID, userID, expiresAt, nodeID, slug, name string
	}
	var claims []expiringClaim
	for rows.Next() {
		var c expiringClaim
		if err := rows.Scan(&c.claimID, &c.userID, &c.expiresAt, &c.nodeID, &c.slug, &c.name); err != nil {
			continue
		}
		claims = append(claims, c)
	}
	if err := rows.Err(); err != nil {
		log.Printf("reminders: claim setup expiry scan: %v", err)
	}
	rows.Close()

	for _, c := range claims {
		if !tellOnce(n.DB, "claim_request", c.claimID, "setup_expiring") {
			continue
		}
		n.Notify(Event{
			Type:     ClaimSetupExpiring,
			NodeID:   c.nodeID,
			NodeSlug: c.slug,
			NodeName: c.name,
			TargetID: c.userID,
			EntityID: c.claimID,
			Title:    "Your approved claim on " + c.name + " expires " + formatClaimDate(c.expiresAt),
			Link:     weblink.PatchSetup(c.slug),
		})
	}
}

// formatClaimDate renders an ISO timestamp for claimant-facing copy
// ("expires August 7, 2026"). Falls back to the raw string if parsing ever
// fails — never worth failing a notification over.
func formatClaimDate(iso string) string {
	t, err := clock.Parse(iso)
	if err != nil {
		return iso
	}
	return t.Format("January 2, 2006")
}

// cleanupOldNotifications deletes notifications older than 90 days to prevent unbounded growth.
func cleanupOldNotifications(n *Notifier) {
	cutoff := clock.Format(time.Now().Add(-90 * 24 * time.Hour))
	result, err := n.DB.Exec(`DELETE FROM notifications WHERE created_at < ?`, cutoff)
	if err != nil {
		log.Printf("reminders: cleanup: %v", err)
		return
	}
	if rows, _ := result.RowsAffected(); rows > 0 {
		log.Printf("reminders: cleaned up %d old notifications", rows)
	}
}
