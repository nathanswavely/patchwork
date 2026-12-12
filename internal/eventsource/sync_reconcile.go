package eventsource

import (
	"database/sql"
	"fmt"
	"log"
	"strings"
	"sync"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// reconcile makes the source's local events match the desired set.
func reconcile(db *database.DB, notifier *notifications.Notifier, src *Source, items []Item) error {
	skipped := map[string]bool{}
	rows, err := db.Query(`SELECT uid, occurrence FROM event_source_skips WHERE source_id = ?`, src.ID)
	if err != nil {
		return fmt.Errorf("load skips: %w", err)
	}
	for rows.Next() {
		var uid, occ string
		if err := rows.Scan(&uid, &occ); err != nil {
			rows.Close()
			return err
		}
		skipped[Key(uid, occ)] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// Removed rows are included on purpose: they still hold their slot in
	// the source-identity unique index, and a reconciler blind to them
	// would re-INSERT the same key and wedge the source in 'error'.
	existing := map[string]existingEvent{}
	rows, err = db.Query(
		`SELECT source_uid, source_occurrence, id, title, description, location,
		 latitude, longitude, starts_at, ends_at, COALESCE(event_url,''), removed_at IS NOT NULL
		 FROM events WHERE source_id = ?`, src.ID)
	if err != nil {
		return fmt.Errorf("load existing: %w", err)
	}
	for rows.Next() {
		var uid, occ string
		var e existingEvent
		if err := rows.Scan(&uid, &occ, &e.ID, &e.Title, &e.Description, &e.Location,
			&e.Latitude, &e.Longitude, &e.StartsAt, &e.EndsAt, &e.EventURL, &e.Removed); err != nil {
			rows.Close()
			return err
		}
		existing[Key(uid, occ)] = e
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// Listings already held as possible duplicates are decided-pending,
	// not undecided: re-checking them every hour would re-hold what an
	// admin is already looking at (docs/adr/056).
	held := map[string]bool{}
	if src.AggregatorID.Valid {
		rows, err = db.Query(`SELECT uid, occurrence FROM aggregator_holds WHERE source_id = ?`, src.ID)
		if err != nil {
			return fmt.Errorf("load holds: %w", err)
		}
		for rows.Next() {
			var uid, occ string
			if err := rows.Scan(&uid, &occ); err != nil {
				rows.Close()
				return err
			}
			held[Key(uid, occ)] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}

	desired := map[string]Item{}
	for _, it := range items {
		k := Key(it.UID, it.Occurrence)
		if skipped[k] {
			continue
		}
		desired[k] = it
	}

	// The first successful sync adopts the whole calendar quietly rather
	// than treating forty backfilled events as arrivals. Nothing rings a
	// bell either way since docs/adr/093, but these still federate and
	// still match programs, and a backfill is not news to those either.
	announce := src.LastSuccessAt.Valid
	now := clock.Now()

	// One transaction for the whole reconcile: a mid-sync failure must
	// not leave half a calendar applied, and one fsync beats hundreds on
	// the Pi-class hardware this targets. Announcements wait for commit —
	// nobody gets notified about an event a rollback then erases.
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin reconcile: %w", err)
	}
	defer tx.Rollback()

	var announcements []model.Event

	for k, it := range desired {
		if prev, ok := existing[k]; ok {
			// Moderation outranks the feed: a soft-removed row is
			// matched (so it can't be re-inserted) but never revived
			// or edited by a sync.
			if prev.Removed || !changed(prev, it) {
				continue
			}
			// visibility is deliberately absent from this list, and stays
			// absent. Every other field here is one the feed owns, so
			// docs/adr/079 has the next sync refill it and no backfill
			// migration is ever needed. Who an event is for is not one of
			// those: it is this quilt's policy about this quilt's roles,
			// which the feed has never heard of. A patch that retiers one
			// imported night keeps that decision through every later sync.
			_, err := tx.Exec(
				`UPDATE events SET title = ?, description = ?, location = ?, latitude = ?,
				 longitude = ?, starts_at = ?, ends_at = ?, event_url = ?, updated_at = ? WHERE id = ?`,
				it.Title, it.Description, it.Location, it.Latitude, it.Longitude,
				it.StartsAt, it.EndsAt, it.URL, nowStamp(), prev.ID,
			)
			if err != nil {
				return fmt.Errorf("update event %s: %w", prev.ID, err)
			}
			continue
		}

		if held[k] {
			continue
		}

		// A suggesting entry needs no duplicate hold: every item it
		// brings already stops at a human, and a reviewer looking at a
		// show they already have will reject it (docs/adr/056).
		//
		// 'public', not src.Visibility, and deliberately. A suggesting entry
		// produces a submission, and a submission is public whatever it
		// asked for — the same rule CreateEvent applies to a stranger's
		// suggestion (docs/adr/026). The patch that reviews it chooses the
		// tier afterwards, on an event that is now its own.
		if src.Suggests {
			id := auth.NewUUIDv7()
			apID := ap.EventAPID(ap.GetDomain(), id)
			if _, err := tx.Exec(
				`INSERT INTO events (id, node_id, created_by, title, description, location,
				 latitude, longitude, starts_at, ends_at, event_url, recurrence, visibility, status,
				 ap_id, source_id, source_uid, source_occurrence)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', 'public', 'pending_review', ?, ?, ?, ?)`,
				id, src.NodeID, src.AddedBy, it.Title, it.Description, it.Location,
				it.Latitude, it.Longitude, it.StartsAt, it.EndsAt, it.URL, apID,
				src.ID, it.UID, it.Occurrence,
			); err != nil {
				return fmt.Errorf("insert suggestion: %w", err)
			}
			// Deliberately not announced and never broadcast: a pending
			// event is not news, and never federates (docs/adr/026).
			continue
		}

		// A listing arriving on a patch that already has an event at that
		// instant is held, never guessed at (docs/adr/056). Titles are
		// not compared — the city writes "Music Friday hosted by Music
		// For Everyone" where the venue writes "Music Friday" — so the
		// collision signal is the start instant alone, and the patch's
		// own event wins until one of its admins says otherwise.
		if src.AggregatorID.Valid {
			var rivalID string
			err := tx.QueryRow(
				`SELECT id FROM events WHERE node_id = ? AND starts_at = ?
				 AND removed_at IS NULL AND (source_id IS NULL OR source_id != ?)
				 ORDER BY created_at LIMIT 1`,
				src.NodeID, it.StartsAt, src.ID,
			).Scan(&rivalID)
			if err == nil {
				if _, err := tx.Exec(
					`INSERT OR IGNORE INTO aggregator_holds
					 (id, source_id, node_id, uid, occurrence, rival_event_id, title, location, starts_at)
					 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
					auth.NewUUIDv7(), src.ID, src.NodeID, it.UID, it.Occurrence,
					rivalID, it.Title, it.Location, it.StartsAt,
				); err != nil {
					return fmt.Errorf("hold listing: %w", err)
				}
				continue
			} else if err != sql.ErrNoRows {
				return fmt.Errorf("check for duplicate: %w", err)
			}
		}

		id := auth.NewUUIDv7()
		apID := ap.EventAPID(ap.GetDomain(), id)
		_, err := tx.Exec(
			`INSERT INTO events (id, node_id, created_by, title, description, location,
			 latitude, longitude, starts_at, ends_at, event_url, recurrence, visibility, status,
			 ap_id, source_id, source_uid, source_occurrence)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, 'active', ?, ?, ?, ?)`,
			id, src.NodeID, src.AddedBy, it.Title, it.Description, it.Location,
			it.Latitude, it.Longitude, it.StartsAt, it.EndsAt, it.URL, src.Visibility, apID,
			src.ID, it.UID, it.Occurrence,
		)
		if err != nil {
			return fmt.Errorf("insert event: %w", err)
		}

		if announce {
			announcements = append(announcements, model.Event{
				ID: id, NodeID: src.NodeID, CreatedBy: src.AddedBy,
				Title: it.Title, Description: it.Description, Location: it.Location,
				Latitude: it.Latitude, Longitude: it.Longitude,
				StartsAt: it.StartsAt, EndsAt: it.EndsAt, EventURL: it.URL,
				Visibility: src.Visibility,
			})
		}
	}

	// Future events the feed no longer carries are promises withdrawn;
	// the past belongs to the patch and stays, and moderated rows stay
	// moderated (docs/adr/031).
	for k, prev := range existing {
		if _, ok := desired[k]; ok {
			continue
		}
		if prev.Removed || prev.StartsAt <= now {
			continue
		}
		if _, err := tx.Exec(`DELETE FROM events WHERE id = ?`, prev.ID); err != nil {
			return fmt.Errorf("delete event %s: %w", prev.ID, err)
		}
	}

	// A held listing the feed no longer carries is not a question anymore.
	for k := range held {
		if _, ok := desired[k]; ok {
			continue
		}
		uid, occ, _ := strings.Cut(k, "\x00")
		if _, err := tx.Exec(
			`DELETE FROM aggregator_holds WHERE source_id = ? AND uid = ? AND occurrence = ?`,
			src.ID, uid, occ,
		); err != nil {
			return fmt.Errorf("drop stale hold: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit reconcile: %w", err)
	}

	// An imported event announces to nobody (docs/adr/093). It is
	// published: it appears on the patch's calendar feed, the quilt and
	// the map, and federates to the patch's AP followers below.
	for _, e := range announcements {
		broadcastCreate(db, e, src.NodeID)
	}
	offerAnnouncements(db, notifier, src, announcements)
	return nil
}

// offerAnnouncements tells credited patches that a new listing matched one
// of their programs (docs/adr/063). Only newly created events pass
// through here, which is what makes crediting silent back-fill: everything
// the feed already carried became an offer the instant the program
// landed, and nobody wants six notifications for a decision just made.
//
// A program still holding a NULL backfilled_at has never had a routing
// pass — it arrived in a seamrip. It gets one silent pass and then
// announces, the same courtesy a fresh crosswalk entry gets.
func offerAnnouncements(db *database.DB, notifier *notifications.Notifier, src *Source, created []model.Event) {
	if !src.AggregatorID.Valid || !src.NameKey.Valid || len(created) == 0 {
		return
	}
	rows, err := db.Query(
		`SELECT p.id, p.node_id, n.name, n.slug, p.title_key, p.display_title,
		        p.backfilled_at IS NOT NULL
		   FROM aggregator_programs p
		   JOIN nodes n ON n.id = p.node_id
		    AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL
		  WHERE p.aggregator_id = ? AND p.name_key = ? AND p.node_id != ?`,
		src.AggregatorID.String, src.NameKey.String, src.NodeID)
	if err != nil {
		return
	}
	type program struct {
		id, nodeID, nodeName, nodeSlug, titleKey, displayTitle string
		backfilled                                             bool
	}
	var programs []program
	for rows.Next() {
		var p program
		if err := rows.Scan(&p.id, &p.nodeID, &p.nodeName, &p.nodeSlug,
			&p.titleKey, &p.displayTitle, &p.backfilled); err == nil {
			programs = append(programs, p)
		}
	}
	rows.Close()

	for _, p := range programs {
		matched := 0
		var first *model.Event
		for i := range created {
			if TitleKey(created[i].Title) == p.titleKey {
				matched++
				if first == nil {
					first = &created[i]
				}
			}
		}
		if matched == 0 {
			continue
		}
		if !p.backfilled {
			if _, err := db.Exec(`UPDATE aggregator_programs
			         SET backfilled_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
			         WHERE id = ?`, p.id); err != nil {
				log.Printf("eventsource: mark program %s backfilled: %v", p.id, err)
			}
			continue
		}
		title := "A listing matched " + p.displayTitle
		if matched > 1 {
			title = fmt.Sprintf("%d listings matched %s", matched, p.displayTitle)
		}
		if notifier != nil {
			go notifier.Notify(notifications.Event{
				Type:     notifications.ProgramOffer,
				NodeID:   p.nodeID,
				NodeSlug: p.nodeSlug,
				NodeName: p.nodeName,
				EntityID: first.ID,
				Title:    title,
				Body:     "Propose a link if it is yours, or dismiss the offer.",
				Link:     weblink.PatchSources(p.nodeSlug),
			})
		}
	}
}

// Remove deletes a source under the same per-source lock Sync holds, so
// a mid-reconcile insert can't slip between its steps, and in one
// transaction, so it can't half-apply. Past events stay with the patch
// as detached history (moderated rows stay moderated, just detached);
// future imported events were the feed's promises and go with it
// (docs/adr/031).
func Remove(db *database.DB, sourceID string) error {
	mu, _ := sourceLocks.LoadOrStore(sourceID, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin remove: %w", err)
	}
	defer tx.Rollback()

	now := clock.Now()
	if _, err := tx.Exec(
		`DELETE FROM events WHERE source_id = ? AND removed_at IS NULL AND starts_at > ?`,
		sourceID, now,
	); err != nil {
		return fmt.Errorf("remove future events: %w", err)
	}
	if _, err := tx.Exec(
		`UPDATE events SET source_id = NULL, source_uid = NULL, source_occurrence = '' WHERE source_id = ?`,
		sourceID,
	); err != nil {
		return fmt.Errorf("detach past events: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM event_sources WHERE id = ?`, sourceID); err != nil {
		return fmt.Errorf("delete source: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit remove: %w", err)
	}
	sourceLocks.Delete(sourceID)
	return nil
}

func changed(prev existingEvent, it Item) bool {
	return prev.Title != it.Title ||
		prev.Description != it.Description ||
		prev.Location != it.Location ||
		!floatEq(prev.Latitude, it.Latitude) ||
		!floatEq(prev.Longitude, it.Longitude) ||
		prev.StartsAt != it.StartsAt ||
		!strEq(prev.EndsAt, it.EndsAt) ||
		prev.EventURL != it.URL
}

func floatEq(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func strEq(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// broadcastCreate mirrors the handler's broadcastEventCreate: a Create
// activity to the patch's AP followers. A no-op without followers.
//
// Including the public-only gate. A feed given a non-public default tier
// stops federating, which is correct — `followers` and `members` name roles
// on this quilt and a remote follower holds neither — and is the thing the
// source form says beside the control, because it will surprise somebody.
func broadcastCreate(db *database.DB, e model.Event, nodeID string) {
	if e.Visibility != "public" {
		return
	}
	go func() {
		obj := ap.EventToObject(e, ap.GetDomain())
		activity := map[string]interface{}{
			"@context": ap.Context,
			"type":     "Create",
			"id":       obj.ID + "/activity",
			"actor":    ap.NodeAPID(ap.GetDomain(), nodeID),
			"object":   obj,
		}
		if err := ap.BroadcastToFollowers(db, "node", nodeID, activity); err != nil {
			log.Printf("eventsource: broadcast event %s: %v", e.ID, err)
		}
	}()
}
