package eventsource

import (
	"context"
	"log"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// StartWorker runs the background goroutine that re-syncs every event
// source hourly. Same pattern as the reminder and AP delivery workers —
// ticker + context cancellation, no queues. Sources sync sequentially,
// which staggers the outbound fetches by itself.
func StartWorker(ctx context.Context, db *database.DB, notifier *notifications.Notifier) {
	go func() {
		ticker := time.NewTicker(1 * time.Hour)
		defer ticker.Stop()

		// Run once at startup after a short delay.
		select {
		case <-ctx.Done():
			return
		case <-time.After(45 * time.Second):
		}
		syncAll(ctx, db, notifier)

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				syncAll(ctx, db, notifier)
			}
		}
	}()
}

func syncAll(ctx context.Context, db *database.DB, notifier *notifications.Notifier) {
	// Repeating events first: they fetch nothing, so a slow feed below
	// never delays a patch's own calendar being topped up.
	MaterializeAllSeries(db, time.Now())

	// Aggregators first: each fetches once and then routes its own
	// crosswalk entries, so doing them ahead of the ordinary sources
	// keeps a crosswalk entry from being reconciled twice a tick
	// (docs/adr/056).
	syncAggregators(ctx, db, notifier)

	// Sources on archived or removed patches lie dormant: no fetch, no
	// imports. The row survives, so a patch restored to 'active' resumes
	// syncing on the next tick with no extra bookkeeping. Crosswalk
	// entries are excluded — their aggregator just routed them.
	rows, err := db.Query(
		`SELECT es.id FROM event_sources es
		 JOIN nodes n ON n.id = es.node_id
			AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL
		 WHERE es.aggregator_id IS NULL`)
	if err != nil {
		log.Printf("eventsource: list sources: %v", err)
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			log.Printf("eventsource: scan source: %v", err)
			return
		}
		ids = append(ids, id)
	}
	rows.Close()

	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		// Sync recovers its own panics (recoverSync), so one feed that
		// trips a parser ends that source's turn, not this loop.
		if err := Sync(ctx, db, notifier, id); err != nil {
			// Already recorded on the source row; the log line is for
			// the operator tailing the server.
			log.Printf("eventsource: sync %s: %v", id, err)
		}
	}
}

// syncAggregators fetches every aggregator and routes what it carries.
// Paused ones are included on purpose: SyncAggregator skips their fetch
// and still routes off cached listings, because pausing stops the feed,
// not the patches that already consented to it (docs/adr/056).
func syncAggregators(ctx context.Context, db *database.DB, notifier *notifications.Notifier) {
	rows, err := db.Query(`SELECT id FROM aggregators`)
	if err != nil {
		log.Printf("eventsource: list aggregators: %v", err)
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			log.Printf("eventsource: scan aggregator: %v", err)
			return
		}
		ids = append(ids, id)
	}
	rows.Close()

	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if err := SyncAggregator(ctx, db, notifier, id); err != nil {
			log.Printf("eventsource: sync aggregator %s: %v", id, err)
		}
	}
}
