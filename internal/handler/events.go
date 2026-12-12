package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/eventsource"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// dayBound widens a date-only `from`/`to` to the instant it means.
//
// starts_at holds a full timestamp and the range comparison below is
// lexicographic, so '2026-07-26T20:00:00Z' sorts *after* '2026-07-26' — a
// bare `to` silently excluded the day it named, and a caller asking for a
// single day got nothing at all. A bare `from` was already equivalent to the
// day's first instant; it is widened too so both ends read the same way.
//
// The day meant here is UTC's. A caller whose day starts somewhere else can
// only say so by sending instants, which is what the web app does
// (docs/adr/045); this is the floor for everyone else, including the other
// quilts that read this endpoint cross-origin.
//
// The upper bound is T23:59:59Z and deliberately not T23:59:59.999Z: starts_at
// holds two precisions (the web app writes .000Z, feed ingest writes none),
// and under text comparison 'Z' sorts after '.', so a fractional bound would
// have excluded a zero-fraction event in the day's last second. T23:59:59Z is
// the largest string any timestamp on that day can take, so it admits every
// precision while still sorting before the next day.
func dayBound(v, instant string) string {
	if len(v) != len("2006-01-02") {
		return v
	}
	if _, err := time.Parse("2006-01-02", v); err != nil {
		return v
	}
	return v + instant
}

// ListEvents handles GET /api/v1/events.
// nullableZone stores an absent zone as NULL rather than "", so the column
// says "inherit" in one spelling instead of two.
func nullableZone(tz string) any {
	if strings.TrimSpace(tz) == "" {
		return nil
	}
	return strings.TrimSpace(tz)
}

// eventZoneSQL resolves an event's zone the way docs/adr/045 specifies:
// the event's own, else its patch's, else the instance's. The last rung is
// a bound parameter rather than a column because it lives in config plus
// an admin override, not in the row — so every query using this fragment
// must bind the instance zone as its FIRST argument, ahead of any WHERE
// parameters.
//
// NULLIF because an empty string is how a cleared control arrives, and an
// event that inherits should inherit whether its zone is NULL or blank.
const eventZoneSQL = `COALESCE(NULLIF(e.timezone,''), NULLIF(n.timezone,''), ?)`

// validEventVisibility reports whether v is an event visibility the API
// accepts. Mirrors the CHECK constraint in
// migrations/20260919T155435_event_visibility_tiers.sql. Empty is not
// valid here — callers default it to "public" before checking, the same
// way BulkCreateEvents does.
func validEventVisibility(v string) bool {
	return v == "public" || v == "followers" || v == "members"
}

// badVisibilityMessage is the 400 every write path answers with, so the
// three doors into this column say the same thing.
const badVisibilityMessage = "visibility must be public, followers, or members"

// Who may read an event at which tier is decided in event_tiers.go —
// canReadEvent for a single row, eventVisibleSQL and
// eventVisibleToMatchedMembership for the listings.

// validateRecurrence refuses the retired `recurrence` label.
//
// `events.recurrence` was a stored word from migration 001 that nothing
// ever expanded. One row said "Repeats weekly" and showed one date; the
// ICS feed carried no RRULE, so a subscriber got one occurrence; every
// list counted it once. docs/adr/101 withdrew the control, because
// Patchwork states only what it enforces (docs/adr/049).
//
// What replaced it is `repeat`, which is not a label: it makes a series
// whose every date is a real row
// (docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md).
// The old field keeps being refused rather than quietly mapped onto the
// new one. Its values never carried a weekday or an end, and a client
// still sending "weekly" was written against a promise that put one date
// on the calendar; turning that into thirteen without being asked is its
// own silent move.
//
// Rows already carrying a word keep it: the column stays, it still
// travels in a seamrip, and the event page renders it with the caveat it
// always needed. An edit may clear it and may not set it.
func validateRecurrence(v string) string {
	if strings.TrimSpace(v) == "" {
		return ""
	}
	return "recurrence is a retired label that never put more than one date on the calendar. Send repeat to make a repeating event, add each date as its own event, or attach the calendar as an event source in the patch's settings"
}

func ListEvents(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		after, limit := parsePaginationParams(r)
		nodeID := r.URL.Query().Get("node_id")
		nodeSlug := r.URL.Query().Get("node_slug")
		from := dayBound(r.URL.Query().Get("from"), "T00:00:00Z")
		to := dayBound(r.URL.Query().Get("to"), "T23:59:59Z")
		search := searchParam(r)
		viewer := middleware.UserFromContext(r.Context())

		// order=desc reads the calendar newest first: a patch's past events,
		// most recent at the top. Ascending stays the default, and anything
		// but exactly "desc" keeps it. The cursor runs in whichever direction
		// was asked, so a client must keep sending the same order with every
		// page; a cursor from one direction read in the other skips rows.
		desc := r.URL.Query().Get("order") == "desc"

		// "My Quilt" scope, matching GET /api/v1/nodes and /nodes/tree so the
		// events surface answers the scope switcher the way the quilt and the
		// map already do (docs/adr/035). Without it "My Quilt" silently meant
		// "the whole instance" here — the one surface of the three that never
		// got the parameter.
		myScope := r.URL.Query().Get("scope") == "my"
		if myScope && viewer == nil {
			// Nobody to have a quilt. The SPA never sits here — the switcher
			// offers My Quilt only to signed-in people, and App.svelte bounces
			// a logged-out visitor off `/events/my` to `/events`. This is the
			// API's own answer, and it has one real caller: another quilt
			// reading this endpoint cross-origin, which is always anonymous
			// (CORS is `*`, so no cookie ever rides along). Answering "show me
			// mine" with "here is everyone's" is worse than answering with
			// nothing, so it matches ListNodes: an empty page.
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(map[string]interface{}{
				"items":       []model.Event{},
				"next_cursor": "",
			}); err != nil {
				log.Printf("events: writing empty list for scope=my: %v", err)
			}
			return
		}

		// No lower bound means *upcoming*, and history is asked for by name.
		//
		// This query sorts starts_at ascending, so an unbounded list is a
		// list of a patch's oldest events — the exact inverse of what every
		// caller headed "upcoming events" meant. Three surfaces shipped that
		// bug simultaneously and none of their reviewers caught it, because
		// it reads correctly on a young instance where every event is still
		// ahead and only inverts as a calendar ages. Documenting the trap
		// would have left it armed for the fourth caller; defaulting makes
		// the safe reading free and the unsafe one deliberate.
		//
		// An explicit `from` always wins, including one in the past, so
		// include_past is only for callers wanting no lower bound at all: a
		// workspace calendar, a "has this patch any events yet" probe, a
		// scoped search that should find what already happened.
		if from == "" && r.URL.Query().Get("include_past") != "true" {
			from = clock.Now()
		}

		// Resolve node_slug to node_id if provided.
		if nodeSlug != "" && nodeID == "" {
			nodeID = NodeIDFromSlug(db, nodeSlug)
			if nodeID == "" {
				// Slug didn't match any node — return empty results.
				w.Header().Set("Content-Type", "application/json")
				if err := json.NewEncoder(w).Encode(map[string]interface{}{
					"items":       []model.Event{},
					"next_cursor": "",
				}); err != nil {
					log.Printf("events: writing empty list for node_slug %s: %v", nodeSlug, err)
				}
				return
			}
		}

		query := `SELECT e.id, e.node_id, e.created_by, e.title, e.description, e.location, e.latitude, e.longitude, e.starts_at, e.ends_at, ` + eventZoneSQL + ` AS timezone, e.recurrence, e.visibility, COALESCE(e.image_url,''), COALESCE(e.image_alt,''), e.ai_use, e.image_ai, COALESCE(e.event_url,''), e.admission, e.created_at, e.updated_at, n.name AS node_name, n.slug AS node_slug, n.status AS node_status, ` + listRepeatsSQL + ` FROM events e JOIN nodes n ON e.node_id = n.id`
		var conditions []string
		var args []interface{}

		// First, because eventZoneSQL's placeholder sits in the SELECT
		// clause and therefore precedes every WHERE parameter appended below.
		args = append(args, settings.EffectiveTimezone(db))

		if myScope {
			// One relationship, one rule — this mirrors PersonalICSFeed
			// exactly, so the My Quilt page and the My Quilt calendar you
			// subscribe to list the same events. Every active relationship
			// counts (admin, member AND follower), and confirmed event links
			// travel with it (docs/adr/032), so a followed band's gig at a
			// venue you don't follow still lands on your quilt.
			//
			// EXISTS rather than a JOIN: a person who belongs to both the
			// host patch and a linked one matches twice, and a duplicate row
			// would break the keyset cursor as well as the list.
			//
			// The visibility test lives inside the same subquery on purpose.
			// It has to read the membership row that matched, so that a
			// non-public event is admitted only on the strength of a
			// relationship with the event's OWN patch — a confirmed link
			// never widens visibility.
			//
			// The second way in is the person's own mark: an event they said
			// they are going to is on their calendar whatever their
			// relationship with its patch, while they can still read it
			// (docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md).
			goingCond, goingArgs := goingOnOwnCalendarSQL("e", viewer)
			conditions = append(conditions, `(EXISTS (
				SELECT 1 FROM memberships m
				WHERE m.user_id = ? AND m.status = 'active'
				AND (m.node_id = e.node_id OR EXISTS (
					SELECT 1 FROM event_links el WHERE el.event_id = e.id
					AND el.node_id = m.node_id AND el.status = 'confirmed'))
				AND `+eventVisibleToMatchedMembership("m", "e", "n")+`) OR `+goingCond+`)`)
			args = append(args, viewer.ID)
			args = append(args, goingArgs...)
		} else if nodeID != "" {
			// One patch's own calendar, which is where a tier is for. The
			// question here is only about the event's own patch, so the
			// plain predicate answers it: a member browsing the patch's
			// events tab sees its members-only nights, and a follower sees
			// its followers ones where that patch's Follower Permissions
			// still grant events.
			//
			// Before tiers this branch was `e.visibility = 'public'` like
			// the one below, so a members-only event was invisible on the
			// one page it exists for.
			cond, condArgs := eventVisibleSQL("e", viewer)
			conditions = append(conditions, cond)
			args = append(args, condArgs...)
		} else {
			// The unscoped, instance-wide feed stays public-only no matter
			// who asks. Wrapping the route in AuthOptional must not turn
			// discovery into a personal feed — scope=my is the parameter
			// that asks for one, and this is the same line ListNodes and
			// the tree draw (docs/adr/035).
			conditions = append(conditions, "e.visibility = 'public'")
		}
		conditions = append(conditions, "e.removed_at IS NULL")
		conditions = append(conditions, "e.status = 'active'")

		// The hosting patch gates its events: an archived or removed patch's
		// calendar is gone from every listing. Visibility gates discovery
		// only — a private patch is unlisted, not locked, so its own page
		// (reached by slug, matching GetNode) still lists its events, but
		// the instance-wide feed and map never surface them.
		conditions = append(conditions, "n.status IN ('active','unclaimed')")
		conditions = append(conditions, "n.removed_at IS NULL")
		if nodeID == "" && !myScope {
			// Discovery gates, and My Quilt is not discovery: it is the
			// patches this person already stood up and joined, plus the
			// events they said they are going to, so these are skipped
			// under scope=my.

			// Private is unlisted, not locked. Under scope=my a row is one
			// the viewer holds an active relationship with, so a private
			// patch they belong to is already theirs to see (the quilt, the
			// map and this listing agree on that, see ListNodes), or it is
			// an event they marked as going, which they reached by its own
			// address and chose themselves
			// (docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md).
			// Neither is discovery.
			conditions = append(conditions, "n.visibility = 'public'")

			// Amended-lining discovery filter (docs/adr/037): the instance-wide
			// feed drops a diverged patch's events, except for viewers who
			// knowingly joined or followed it — the filter protects browsers,
			// not participants. A patch's own page (nodeID != "") is a direct
			// link, and direct links always work. Under scope=my the list
			// is patches they knowingly joined and events they marked
			// themselves, which is the exemption; tree.go declines the
			// filter for the same reason.
			if hideAmendedLinings(db, r) {
				for divergedID, status := range NodeLiningStatuses(db) {
					if status != governance.LiningDiverged {
						continue
					}
					if viewer != nil && userHasNodeRole(db, viewer.ID, divergedID, "admin", "member", "follower") {
						continue
					}
					conditions = append(conditions, "e.node_id != ?")
					args = append(args, divergedID)
				}
			}
			// Declared AI work, hidden by this person's own choice
			// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md), with
			// the same exemption for patches they knowingly joined.
			if hideAIWork(db, r) {
				conditions = append(conditions, `(COALESCE(n.ai_work, 0) = 0 OR EXISTS (
					SELECT 1 FROM memberships hm WHERE hm.node_id = e.node_id AND hm.user_id = ? AND hm.status = 'active'))`)
				args = append(args, viewer.ID)
			}
		}

		if nodeID != "" {
			// A patch's calendar carries its own events plus confirmed
			// event links (docs/adr/032). A private patch's events never
			// blend onto another patch's page — its calendar stays its own.
			conditions = append(conditions, `(e.node_id = ? OR EXISTS (
				SELECT 1 FROM event_links el WHERE el.event_id = e.id
				AND el.node_id = ? AND el.status = 'confirmed'))`)
			args = append(args, nodeID, nodeID)
			conditions = append(conditions, "(n.visibility = 'public' OR e.node_id = ?)")
			args = append(args, nodeID)
		}
		if from != "" {
			conditions = append(conditions, "e.starts_at >= ?")
			args = append(args, from)
		}
		if to != "" {
			conditions = append(conditions, "e.starts_at <= ?")
			args = append(args, to)
		}
		// By title, inside every gate above: a search narrows what this
		// viewer could already list and never reaches past it (search.go).
		if search != "" {
			conditions = append(conditions, "e.title LIKE ?"+likeEscape)
			args = append(args, containsPattern(search))
		}
		if sortKey, id, ok := decodeCursor(after); after != "" && ok {
			conditions = append(conditions, keysetCondition("e.starts_at", "e.id", desc))
			args = append(args, sortKey, sortKey, id)
		}

		query += " WHERE " + strings.Join(conditions, " AND ")
		if desc {
			query += " ORDER BY e.starts_at DESC, e.id DESC LIMIT ?"
		} else {
			query += " ORDER BY e.starts_at ASC, e.id ASC LIMIT ?"
		}
		args = append(args, limit+1)

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to list events"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		// node_status travels with each event so feeds can derive the
		// community-submitted label (docs/adr/026) where the event renders
		// away from its patch.
		type eventWithNode struct {
			model.Event
			NodeName   string `json:"node_name"`
			NodeSlug   string `json:"node_slug"`
			NodeStatus string `json:"node_status"`
			// The viewer's own mark; false for a signed-out reader. No row
			// of a list carries a count.
			ViewerGoing bool `json:"viewer_going"`
			// Repeats says a row is a date of a repeating event and how
			// often, and nothing else about the rule; absent on any other
			// event (docs/adr/2026-12-09-a-list-row-may-say-it-repeats.md).
			Repeats *listRepeats `json:"repeats,omitempty"`
		}

		var events []eventWithNode
		for rows.Next() {
			var e eventWithNode
			var seriesRule *string
			if err := rows.Scan(&e.ID, &e.NodeID, &e.CreatedBy, &e.Title, &e.Description, &e.Location, &e.Latitude, &e.Longitude, &e.StartsAt, &e.EndsAt, &e.Timezone, &e.Recurrence, &e.Visibility, &e.ImageURL, &e.ImageAlt, &e.AIUse, &e.ImageAI, &e.EventURL, &e.Admission, &e.CreatedAt, &e.UpdatedAt, &e.NodeName, &e.NodeSlug, &e.NodeStatus, &seriesRule); err != nil {
				continue
			}
			e.Repeats = listRepeatsOf(seriesRule)
			events = append(events, e)
		}

		var nextCursor string
		if len(events) > limit {
			nextCursor = encodeCursor(events[limit-1].StartsAt, events[limit-1].ID)
			events = events[:limit]
		}
		if events == nil {
			events = []eventWithNode{}
		}
		if viewer != nil {
			ids := make([]string, len(events))
			for i := range events {
				ids[i] = events[i].ID
			}
			marked := viewerGoingAmong(db, viewer, ids)
			for i := range events {
				events[i].ViewerGoing = marked[events[i].ID]
			}
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"items":       events,
			"next_cursor": nextCursor,
		}); err != nil {
			log.Printf("events: writing event list: %v", err)
		}
	}
}

// GetEvent handles GET /api/v1/events/{id}.
func GetEvent(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		eventID := r.PathValue("id")
		if eventID == "" {
			http.Error(w, `{"error":"event id required"}`, http.StatusBadRequest)
			return
		}

		var e struct {
			model.Event
			NodeName   string               `json:"node_name"`
			NodeSlug   string               `json:"node_slug"`
			NodeStatus string               `json:"node_status"`
			Links      []model.EventLink    `json:"links"`
			Mentions   []model.EventMention `json:"mentions"`
			// ViewerTrusted: does the trusted-contributor grant that applies
			// to the event's own patch reach this viewer? On an unclaimed
			// patch that is the instance admin's grant at either scope
			// (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-
			// carries-its-calendar.md); on an active one it is the grant that
			// patch's own admins gave
			// (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md).
			// Same answer GetNode gives beside is_unclaimed, carried here so
			// the event page can decide what this viewer may do from the
			// payload it already has. A reader that means the link handshake
			// (docs/adr/057) must also check the patch is unclaimed: the
			// patch's own grant opens posting and not speaking for it.
			// Always stated, never absent.
			ViewerTrusted bool `json:"viewer_trusted"`
			// Repeat is the rule behind a date of a repeating event, with
			// series_id beside it; absent on an ordinary event.
			Repeat *eventsource.Rule `json:"repeat,omitempty"`
			// ViewerCoEdits: this viewer edits the event only as a co-host
			// the owner granted edit rights to (docs/adr/2026-10-19-co-hosts-
			// read-as-equals-and-the-owner-can-share-the-pen.md), answered by
			// the same check UpdateEvent runs. False for anyone who edits
			// through the direct door, so a client can tell "may edit" from
			// "may edit everything but who it is for" without re-deriving
			// either rule.
			ViewerCoEdits bool `json:"viewer_co_edits"`
			// ViewerGoing is the viewer's own mark, and the only thing about
			// who is going that any reader is told. GoingCount is the host
			// side's number, zero included, and is absent for everyone else
			// (docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md).
			ViewerGoing bool `json:"viewer_going"`
			GoingCount  *int `json:"going_count,omitempty"`
		}
		// An archived or removed patch takes its events with it — same gate
		// as GetNode, so an event link doesn't outlive its patch page.
		err := db.QueryRow(
			`SELECT e.id, e.node_id, e.created_by, e.title, e.description, e.location, e.latitude, e.longitude, e.starts_at, e.ends_at, `+eventZoneSQL+` AS timezone, e.recurrence, e.visibility, COALESCE(e.image_url,''), COALESCE(e.image_alt,''), e.ai_use, e.image_ai, COALESCE(e.event_url,''), e.admission, e.status, e.source_id, e.created_at, e.updated_at, n.name AS node_name, n.slug AS node_slug, n.status AS node_status
			 FROM events e JOIN nodes n ON e.node_id = n.id
			 WHERE e.id = ? AND e.removed_at IS NULL
			   AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`, settings.EffectiveTimezone(db), eventID,
		).Scan(&e.ID, &e.NodeID, &e.CreatedBy, &e.Title, &e.Description, &e.Location, &e.Latitude, &e.Longitude, &e.StartsAt, &e.EndsAt, &e.Timezone, &e.Recurrence, &e.Visibility, &e.ImageURL, &e.ImageAlt, &e.AIUse, &e.ImageAI, &e.EventURL, &e.Admission, &e.Status, &e.SourceID, &e.CreatedAt, &e.UpdatedAt, &e.NodeName, &e.NodeSlug, &e.NodeStatus)
		if err != nil {
			http.Error(w, `{"error":"event not found"}`, http.StatusNotFound)
			return
		}

		// A pending submission is visible only to its submitter and its
		// reviewers (docs/adr/026) — to everyone else it doesn't exist yet.
		// That branch decides the whole question for a submission, so the
		// visibility gate below is the published event's rule and never
		// runs on top of it: an instance admin reviewing a submission to an
		// unclaimed patch holds no membership there, and a members-only
		// submission must not vanish from the queue that has to answer it.
		user := middleware.UserFromContext(r.Context())
		if e.Status == "pending_review" {
			if user == nil || (user.ID != e.CreatedBy && !user.ActsAsInstanceAdmin() && !userHasNodeRole(db, user.ID, e.NodeID, "admin")) {
				http.Error(w, `{"error":"event not found"}`, http.StatusNotFound)
				return
			}
		} else if !canReadEvent(db, user, e.NodeID, e.Visibility) {
			// The event's tier, read against this viewer's role on the
			// event's OWN patch and that patch's Follower Permissions —
			// the rule ListEvents and EventICS apply in SQL. A confirmed
			// link never widens it. A 404 rather than a 403: to someone
			// who can't read it, the event doesn't exist. A private
			// *patch* is unlisted rather than locked, so its public events
			// stay readable by anyone holding the link, exactly as its
			// page stays readable — this gate reads the event's own
			// visibility and never the patch's.
			http.Error(w, `{"error":"event not found"}`, http.StatusNotFound)
			return
		}

		// Event links and cross-quilt mentions (docs/adr/032): confirmed
		// links and mentions are public; pending links only reach the
		// admins who could act on them.
		e.Links = eventLinksForViewer(db, user, e.ID, e.NodeID)
		e.Mentions = eventMentions(db, e.ID)
		e.SeriesID, e.Repeat = eventRepeat(db, e.ID)
		e.ViewerTrusted = viewerTrustedOn(db, user, e.NodeID, e.NodeStatus)
		e.ViewerCoEdits = user != nil && e.Status == "active" &&
			!eventDirectEditor(db, user, e.NodeID, e.NodeStatus, e.CreatedBy) &&
			userCoEditsEvent(db, user, e.ID)
		if e.Status == "active" {
			e.ViewerGoing = viewerGoing(db, user, e.ID)
			if hostsEvent(db, user, e.ID, e.NodeID) {
				e.GoingCount = goingForHost(db, e.ID)
			}
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(e); err != nil {
			log.Printf("events: writing event %s: %v", e.ID, err)
		}
	}
}

// broadcastEventCreate federates a public event to the patch's AP
// followers (docs/adr/024) — this is what makes a cross-quilt follow more
// than a bookmark. Only the public tier goes: `followers` and `members`
// name roles on this quilt, and a remote follower holds neither. Pending
// events never federate either.
func broadcastEventCreate(db *database.DB, e model.Event, nodeID string) {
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
			log.Printf("events: federating new event %s for node %s: %v", e.ID, nodeID, err)
		}
	}()
}

// CreateEvent handles POST /api/v1/events.
//
// Who may post directly and who lands in review follows docs/adr/026:
// review is owed to whoever owns the calendar. Members and admins post
// directly to their own patch; trusted contributors post directly to
// unclaimed patches; everyone else's event enters pending_review for the
// calendar's owner (instance admin for unclaimed, patch admins for
// active patches).
func CreateEvent(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		var req struct {
			NodeID      string   `json:"node_id"`
			Title       string   `json:"title"`
			Description string   `json:"description"`
			Location    string   `json:"location"`
			Latitude    *float64 `json:"latitude"`
			Longitude   *float64 `json:"longitude"`
			StartsAt    string   `json:"starts_at"`
			EndsAt      *string  `json:"ends_at"`
			// Absent or empty means inherit from the patch (docs/adr/045).
			// The form only asks when the event's zone differs from its
			// patch's — a touring band's out-of-town date — because a field
			// that must be filled for every event is a field filled wrong.
			Timezone   string `json:"timezone"`
			Recurrence string `json:"recurrence"`
			Visibility string `json:"visibility"`
			ImageURL   string `json:"image_url"`
			ImageAlt   string `json:"image_alt"`
			// The event's own page out on the web (docs/adr/079) —
			// tickets, the venue's listing, the RSVP form.
			EventURL string `json:"event_url"`
			// Whether it is a paid event: "paid", or left out for unsaid
			// (docs/adr/2026-12-09-an-event-may-say-it-is-paid.md).
			Admission *string `json:"admission"`
			// Whether AI made the description and the flyer
			// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md).
			AIUse   *string `json:"ai_use"`
			ImageAI *string `json:"image_ai"`
			// How the event repeats, if it does
			// (docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md).
			// Not `recurrence`: that is the retired label, still refused.
			Repeat *eventsource.Rule `json:"repeat"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		// A flyer is a reference, and its description comes with it
		// (docs/adr/007).
		if msg := validateImageRef(req.ImageURL, req.ImageAlt); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}
		if msg := validateEventURL(req.EventURL); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}
		admission, ok := admissionAnswer(req.Admission)
		if !ok {
			writeJSONError(w, http.StatusBadRequest, badAdmissionMessage)
			return
		}
		if msg := checkAIAnswer(db, "ai_use", req.AIUse); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}
		msg, imageAI := checkImageAIAnswer(db, "image_ai", strings.TrimSpace(req.ImageURL), req.ImageAI)
		if msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}
		req.Timezone = strings.TrimSpace(req.Timezone)
		if req.Timezone != "" && !settings.ValidTimezone(req.Timezone) {
			writeJSONError(w, http.StatusBadRequest, settings.BadTimezoneMessage)
			return
		}
		if msg := validateRecurrence(req.Recurrence); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}
		if req.NodeID == "" || req.Title == "" || req.StartsAt == "" {
			http.Error(w, `{"error":"node_id, title, and starts_at are required"}`, http.StatusBadRequest)
			return
		}
		if req.Visibility == "" {
			req.Visibility = "public"
		} else if !validEventVisibility(req.Visibility) {
			writeJSONError(w, http.StatusBadRequest, badVisibilityMessage)
			return
		}

		// Verify node exists and load what the authz decision needs.
		var nodeStatus, nodeMoved string
		var acceptSuggestions bool
		err := db.QueryRow(
			"SELECT status, accept_event_suggestions, COALESCE(moved_to,'') FROM nodes WHERE id = ? AND status IN ('active','unclaimed') AND removed_at IS NULL",
			req.NodeID,
		).Scan(&nodeStatus, &acceptSuggestions, &nodeMoved)
		if err != nil {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// Direct posting rights; everyone else may still submit for review.
		//
		// Members and admins only — not followers. This used to call
		// userHasMembership, which counts any active membership, so a
		// follower's event published straight to a calendar they have no
		// standing on. Following is frictionless by design and grants no
		// write rights; the contributor ladder is what earns them.
		direct := user.Role == "admin"
		switch nodeStatus {
		case "active":
			// Members and admins, and whoever the patch's own admins have
			// excused from review
			// (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md).
			// Never the quilt-wide flag: that grant is an instance admin's,
			// and this calendar has owners.
			direct = direct || userHasNodeRole(db, user.ID, req.NodeID, "member", "admin") ||
				userTrustedByPatch(db, user, req.NodeID)
		case "unclaimed":
			// Either scope of the trusted-contributor grant: quilt-wide, or
			// this one patch (docs/adr/2026-09-18-trust-has-a-scope-and-a-
			// suggestion-carries-its-calendar.md).
			direct = direct || userTrustedOn(db, user, req.NodeID)
		}

		status := "active"
		if !direct {
			// A patch that has moved takes no suggestions from outside
			// (docs/adr/090). Its own members and admins still post, because
			// the old home stays a record and a record can be corrected;
			// what stops is asking strangers to feed a calendar the
			// community has left.
			if nodeMoved != "" {
				writeMovedAway(w, nodeMoved)
				return
			}
			if !cfg.Submissions.Enabled {
				http.Error(w, `{"error":"community submissions are disabled on this instance"}`, http.StatusForbidden)
				return
			}
			if nodeStatus == "active" && !acceptSuggestions {
				http.Error(w, `{"error":"this patch does not accept event suggestions"}`, http.StatusForbidden)
				return
			}
			status = "pending_review"

			// A suggestion is public, whatever it asked for (docs/adr/026).
			// Submitting is how somebody outside a patch tells it about a
			// show; it is not a way into the patch's own calendar. A
			// stranger who could name a tier could place an event inside a
			// room they have no standing in, and the reviewer approving a
			// listing would be publishing something they cannot see on the
			// surfaces their members read. The patch can retier it after
			// review like any other event of its own.
			req.Visibility = "public"

			// And it is one date. A series is standing machinery on the
			// patch's calendar, and a reviewer approving one listing would
			// be approving every date the rule ever produces.
			if req.Repeat != nil {
				writeJSONError(w, http.StatusForbidden, suggestionRepeatsMessage)
				return
			}
		}

		// The patch's grant opens its calendar and not its room: what a
		// trusted contributor posts is public, by the rule that governs a
		// suggestion. Refused, not rewritten, as an edit through the review
		// door is: a form that reports success and stores something else is
		// worse than one that says no.
		if nodeStatus == "active" && req.Visibility != "public" && postsOnPatchGrant(db, user, req.NodeID) {
			writeJSONError(w, http.StatusForbidden, trustedEventIsPublicMessage)
			return
		}

		// Posting one event to a patch and standing a rule on its calendar
		// are different reaches (docs/adr/115): the second is for people
		// who hold a role there, or for whoever keeps an unclaimed patch.
		if req.Repeat != nil && !seriesEditable(db, user, req.NodeID, user.ID) {
			writeJSONError(w, http.StatusForbidden, suggestionRepeatsMessage)
			return
		}
		if req.Repeat != nil {
			firstID, code, msg := createEventSeries(db, user, seriesInput{
				NodeID: req.NodeID, Title: req.Title, Description: req.Description,
				Location: req.Location, StartsAt: req.StartsAt, EndsAt: req.EndsAt,
				Timezone: req.Timezone, Visibility: req.Visibility, ImageURL: req.ImageURL,
				ImageAlt: req.ImageAlt, EventURL: req.EventURL, Admission: admission,
				AIUse: aiAnswerValue(req.AIUse), ImageAI: imageAI, Rule: *req.Repeat,
			})
			if msg != "" {
				writeJSONError(w, code, msg)
				return
			}
			// The first date is announced the way a single event is.
			// The rest are not: a series does not federate a burst.
			first, err := loadEventRow(db, firstID)
			if err != nil {
				http.Error(w, `{"error":"the event was created but could not be read back"}`, http.StatusInternalServerError)
				return
			}
			broadcastEventCreate(db, first, req.NodeID)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(first)
			return
		}

		id := auth.NewUUIDv7()
		apID := ap.EventAPID(ap.GetDomain(), id)
		_, err = db.Exec(
			`INSERT INTO events (id, node_id, created_by, title, description, location, latitude, longitude, starts_at, ends_at, timezone, recurrence, visibility, image_url, image_alt, event_url, status, ap_id, ai_use, image_ai, admission)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, req.NodeID, user.ID, req.Title, req.Description, req.Location, req.Latitude, req.Longitude, req.StartsAt, req.EndsAt, nullableZone(req.Timezone), req.Recurrence, req.Visibility, strings.TrimSpace(req.ImageURL), strings.TrimSpace(req.ImageAlt), strings.TrimSpace(req.EventURL), status, apID, aiAnswerValue(req.AIUse), imageAI, admission,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to create event"}`, http.StatusInternalServerError)
			return
		}

		auth.LogAuditEventJSON(db, user.ID, "event.create", "event", id, reachDetail(map[string]any{"status": status},
			actingWithoutRoleOrGrant(db, user, req.NodeID, "member", "admin")), clientIP(r))

		var e model.Event
		if err := db.QueryRow(
			`SELECT e.id, e.node_id, e.created_by, e.title, e.description, e.location, e.latitude, e.longitude, e.starts_at, e.ends_at, `+eventZoneSQL+` AS timezone, e.recurrence, e.visibility, COALESCE(e.image_url,''), COALESCE(e.image_alt,''), e.ai_use, e.image_ai, COALESCE(e.event_url,''), e.admission, e.status, e.created_at, e.updated_at
			 FROM events e JOIN nodes n ON e.node_id = n.id WHERE e.id = ?`, settings.EffectiveTimezone(db), id,
		).Scan(&e.ID, &e.NodeID, &e.CreatedBy, &e.Title, &e.Description, &e.Location, &e.Latitude, &e.Longitude, &e.StartsAt, &e.EndsAt, &e.Timezone, &e.Recurrence, &e.Visibility, &e.ImageURL, &e.ImageAlt, &e.AIUse, &e.ImageAI, &e.EventURL, &e.Admission, &e.Status, &e.CreatedAt, &e.UpdatedAt); err != nil {
			// The write landed; answering with an empty event would hand a form
			// that spreads the response back a blank to save over it.
			http.Error(w, `{"error":"the event was created but could not be read back"}`, http.StatusInternalServerError)
			return
		}

		var nodeSlugN, nodeNameN string
		if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", req.NodeID).Scan(&nodeSlugN, &nodeNameN); err != nil {
			log.Printf("events: looking up patch %s for the notification about event %s: %v", req.NodeID, id, err)
		}

		if status == "pending_review" {
			// Route the submission to whoever owns the calendar.
			if nodeStatus == "unclaimed" {
				notify(notifications.Event{
					Type:     notifications.AdminEventSubmission,
					NodeID:   req.NodeID,
					NodeSlug: nodeSlugN,
					NodeName: nodeNameN,
					ActorID:  user.ID,
					EntityID: id,
					Title:    "New event submission: " + req.Title,
					Link:     "/admin/review/event-submissions",
				})
			} else {
				notify(notifications.Event{
					Type:     notifications.EventSuggested,
					NodeID:   req.NodeID,
					NodeSlug: nodeSlugN,
					NodeName: nodeNameN,
					ActorID:  user.ID,
					EntityID: id,
					Title:    "Event suggested: " + req.Title,
					Link:     weblink.PatchEvents(nodeSlugN),
				})
			}
		} else {
			// No notification: an event is a fact about the world, and
			// Patchwork publishes rather than broadcasts (docs/adr/093).
			// It reaches people through the patch's calendar feed, the
			// quilt, and the map. Federation is publication, so the AP
			// delivery below stays.
			broadcastEventCreate(db, e, req.NodeID)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if err := json.NewEncoder(w).Encode(e); err != nil {
			log.Printf("events: writing created event %s: %v", id, err)
		}
	}
}

// UpdateEvent handles PATCH /api/v1/events/{id}.
func UpdateEvent(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		eventID := r.PathValue("id")

		// Get event to check permissions (live event on a live patch only).
		var nodeID, createdBy, eventStatus, storedVisibility string
		var sourceID, seriesID *string
		var seriesOccurrence string
		err := db.QueryRow("SELECT node_id, created_by, status, source_id, visibility, series_id, series_occurrence FROM events WHERE id = ? AND removed_at IS NULL"+onLivePatch("events.node_id"), eventID).Scan(&nodeID, &createdBy, &eventStatus, &sourceID, &storedVisibility, &seriesID, &seriesOccurrence)
		if err != nil {
			http.Error(w, `{"error":"event not found"}`, http.StatusNotFound)
			return
		}

		// The source is authoritative for imported events (docs/adr/031):
		// they are read-only here — change them in the source calendar,
		// or detach this one to make it an ordinary local event.
		if sourceID != nil {
			http.Error(w, `{"error":"this event comes from an event source. Edit it in the source calendar, or detach it first"}`, http.StatusForbidden)
			return
		}
		var nodeStatus string
		if err := db.QueryRow("SELECT status FROM nodes WHERE id = ?", nodeID).Scan(&nodeStatus); err != nil && !errors.Is(err, sql.ErrNoRows) {
			http.Error(w, `{"error":"failed to update event"}`, http.StatusInternalServerError)
			return
		}

		isCreator := user.ID == createdBy
		// onRole and onGrant are the standing half of eventDirectEditor's
		// door, asked apart because the audit mark below needs to know
		// whether standing or the instance role opened it.
		onRole := (nodeStatus == "active" && userHasNodeRole(db, user.ID, nodeID, "admin")) ||
			(nodeStatus == "active" && isCreator && userHasNodeRole(db, user.ID, nodeID, "member"))
		onGrant := isCreator && viewerTrustedOn(db, user, nodeID, nodeStatus)
		direct := eventDirectEditor(db, user, nodeID, nodeStatus, createdBy)
		// Whether the patch's grant is all that opens this edit. Such an
		// editor stands outside the room, so they edit only what is public
		// and keep it public (decision 3). An event the patch's admins have
		// since moved inside is theirs alone until it is public again, the
		// way a co-host's rights pause on a narrowed event: this handler
		// answers with the whole stored event, so a door that let them write
		// would also let them read.
		grantOnly := nodeStatus == "active" && direct && postsOnPatchGrant(db, user, nodeID)
		if grantOnly && storedVisibility != "public" {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}
		// The instance role is what let this edit through when no standing
		// would have, and the creator's free edit of their own waiting
		// submission is not it either. Being the creator alone is not
		// standing: on a patch that runs itself an adopted event is the
		// patch's (docs/adr/026), so it is not excused from the mark. Nor is
		// an instance admin's trust grant, unless somebody else gave it
		// (actingWithoutRoleOrGrant): a grant they gave themselves, or the
		// quilt-wide flag, would let the role excuse itself.
		without := direct && !onRole && !(isCreator && eventStatus == "pending_review") &&
			(!onGrant || actingWithoutRoleOrGrant(db, user, nodeID))
		// A co-host the owner granted edit rights to
		// (docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-
		// share-the-pen.md). Asked only when the direct door is shut, and
		// only of a published event: links exist only on active events, and
		// a co-host cannot read one that has gone back into review. Nor one
		// whose tier shuts them out: a confirmed link never widens who may
		// read an event, and this handler answers with the whole stored
		// event, so a door that let them write would also let them read.
		// A grant is only made on a public event (coHostEditNeedsPublic), so
		// this is the backstop for one narrowed afterwards: the rights pause
		// rather than being revoked, and work again if it is made public.
		coHost := !direct && eventStatus == "active" &&
			canReadEvent(db, user, nodeID, storedVisibility) &&
			userCoEditsEvent(db, user, eventID)
		reReview := false
		switch {
		case direct:
			// Full edit, status untouched.
		case coHost:
			// Every field but visibility, status untouched (below).
		case isCreator && eventStatus == "pending_review":
			// Editing your own submission while it waits is free.
		case isCreator && nodeStatus == "unclaimed":
			reReview = true
		default:
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}

		var req map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		allowedFields := map[string]bool{
			"title": true, "description": true, "location": true,
			"latitude": true, "longitude": true, "starts_at": true,
			"ends_at": true, "timezone": true, "recurrence": true,
			"visibility": true, "image_url": true, "image_alt": true,
			"event_url": true, "ai_use": true, "image_ai": true,
			"admission": true,
		}

		// A zone that isn't a zone would resolve to nothing and silently
		// hand every reader the instance's clock instead of the event's.
		// Sending "" or null clears it back to inheriting from the patch.
		if raw, present := req["timezone"]; present {
			tz, _ := raw.(string)
			if tz = strings.TrimSpace(tz); tz == "" {
				req["timezone"] = nil
			} else if !settings.ValidTimezone(tz) {
				writeJSONError(w, http.StatusBadRequest, settings.BadTimezoneMessage)
				return
			} else {
				req["timezone"] = tz
			}
		}

		// Recurrence is accepted only as a clearing (see validateRecurrence).
		// An edit that leaves it out leaves a stored word alone; one that
		// sends "" retires it.
		if raw, present := req["recurrence"]; present {
			v, _ := raw.(string)
			if msg := validateRecurrence(v); msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
			req["recurrence"] = ""
		}

		// A bad value here would otherwise reach SQLite as-is and 500 off
		// the CHECK constraint instead of answering with a 400. Absent
		// means unchanged; present-but-empty is not a value this field has,
		// so it fails like any other invalid string.
		//
		// Who the event is for is read against the owner's own Follower
		// Permissions, so a co-host setting it would be choosing the audience
		// of another patch's calendar. The form spreads every field it loaded
		// back into its submission, so the stored value sent back is no change
		// and passes; anything else is refused.
		if raw, present := req["visibility"]; present && coHost {
			if v, _ := raw.(string); v != storedVisibility {
				writeJSONError(w, http.StatusForbidden, "who can see this event is set by the patch that holds it")
				return
			}
			delete(req, "visibility")
		} else if present {
			v, _ := raw.(string)
			if !validEventVisibility(v) {
				writeJSONError(w, http.StatusBadRequest, badVisibilityMessage)
				return
			}
			// Same rule CreateEvent applies to a suggestion (docs/adr/026):
			// whoever is editing through the review door rather than the
			// direct one does not get to place the event inside the patch's
			// private calendar. Refused rather than dropped, because a form
			// that reports success and stores something else is worse than
			// one that says no.
			if !direct && v != "public" {
				writeJSONError(w, http.StatusForbidden, "a suggested event is public; the patch chooses its tier once it is approved")
				return
			}
			if grantOnly && v != "public" {
				writeJSONError(w, http.StatusForbidden, trustedEventIsPublicMessage)
				return
			}
		}

		// Same pairing rule as a patch's image: a PATCH carrying one half is
		// judged against the stored other half (docs/adr/007).
		if msg := checkPatchedImage(db, "events", eventID, req); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}

		// Whether AI made it (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md):
		// absent keeps the stored answer.
		// A cleared image takes its answer with it, so no label is left
		// standing on a picture that is gone.
		aiFields := []string{"ai_use", "image_ai"}
		if raw, present := req["image_url"]; present {
			if u, _ := raw.(string); strings.TrimSpace(u) == "" {
				req["image_ai"] = nil
				aiFields = aiFields[:1]
			}
		}
		for _, field := range aiFields {
			if msg := checkPatchedAIAnswer(db, field, req); msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
		}

		// Whether it is a paid event. Absent keeps the stored answer; null or ""
		// takes it back to unsaid. A co-host may answer it like any other
		// field: it is a fact about the event, not about who may read it.
		if msg := patchedAdmission(req); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}

		// Unlike the image pair, this one is judged alone: it has no second
		// half to be valid against. Sending "" clears it.
		if raw, present := req["event_url"]; present {
			link, _ := raw.(string)
			link = strings.TrimSpace(link)
			if msg := validateEventURL(link); msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
			req["event_url"] = link
		}

		var setClauses []string
		var args []interface{}
		for field, val := range req {
			if !allowedFields[field] {
				continue
			}
			setClauses = append(setClauses, field+" = ?")
			args = append(args, val)
		}

		if len(setClauses) == 0 {
			http.Error(w, `{"error":"no valid fields to update"}`, http.StatusBadRequest)
			return
		}

		if reReview {
			setClauses = append(setClauses, "status = 'pending_review'")
		}
		setClauses = append(setClauses, "updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')")
		args = append(args, eventID)

		_, err = db.Exec(
			fmt.Sprintf("UPDATE events SET %s WHERE id = ?", strings.Join(setClauses, ", ")),
			args...,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to update event"}`, http.StatusInternalServerError)
			return
		}

		// One date of a repeating event, edited on its own, stops following
		// the rule: it is an ordinary event from here, and a later change
		// to the series leaves it as this person left it.
		if seriesID != nil {
			if err := leaveSeries(db, eventID, *seriesID, seriesOccurrence, true); err != nil {
				http.Error(w, `{"error":"failed to update event"}`, http.StatusInternalServerError)
				return
			}
		}

		auth.LogAuditEventJSON(db, user.ID, "event.update", "event", eventID,
			reachDetail(nil, without), clientIP(r))

		var e model.Event
		if err := db.QueryRow(
			`SELECT e.id, e.node_id, e.created_by, e.title, e.description, e.location, e.latitude, e.longitude, e.starts_at, e.ends_at, `+eventZoneSQL+` AS timezone, e.recurrence, e.visibility, COALESCE(e.image_url,''), COALESCE(e.image_alt,''), e.ai_use, e.image_ai, COALESCE(e.event_url,''), e.admission, e.status, e.created_at, e.updated_at
			 FROM events e JOIN nodes n ON e.node_id = n.id WHERE e.id = ?`, settings.EffectiveTimezone(db), eventID,
		).Scan(&e.ID, &e.NodeID, &e.CreatedBy, &e.Title, &e.Description, &e.Location, &e.Latitude, &e.Longitude, &e.StartsAt, &e.EndsAt, &e.Timezone, &e.Recurrence, &e.Visibility, &e.ImageURL, &e.ImageAlt, &e.AIUse, &e.ImageAI, &e.EventURL, &e.Admission, &e.Status, &e.CreatedAt, &e.UpdatedAt); err != nil {
			// The write landed; answering with an empty event would hand a form
			// that spreads the response back a blank to save over it.
			http.Error(w, `{"error":"failed to update event"}`, http.StatusInternalServerError)
			return
		}

		var nodeSlugN, nodeNameN string
		if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&nodeSlugN, &nodeNameN); err != nil {
			log.Printf("events: looking up patch %s for the notification about event %s: %v", nodeID, eventID, err)
		}

		if reReview {
			// The edit pulled the event back into the queue.
			notify(notifications.Event{
				Type:     notifications.AdminEventSubmission,
				NodeID:   nodeID,
				NodeSlug: nodeSlugN,
				NodeName: nodeNameN,
				ActorID:  user.ID,
				EntityID: eventID,
				Title:    "Event edit awaiting review: " + e.Title,
				Link:     "/admin/review/event-submissions",
			})
		}
		// An active event's edit notifies nobody (docs/adr/093): a
		// subscribed calendar takes the change on its next refresh, and a
		// changed detail is not an obligation anyone took on.

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(e); err != nil {
			log.Printf("events: writing updated event %s: %v", eventID, err)
		}
	}
}

// eventDirectEditor reports whether a user edits an event through the
// direct door. Changes follow the same door the event came through
// (docs/adr/026): whoever may post directly edits directly; an ordinary
// submitter may edit their own event, but the edit re-enters review. On
// active patches an adopted suggestion belongs to the patch — the
// suggester keeps no residual rights once it is approved.
//
// The direct door on an active patch is the one CreateEvent opens: members
// and admins. Admins edit anything on their calendar; a member's reach
// stops at the event they created, which is the same line DeleteEvent
// draws. This used to say admins only, so a member could publish an event
// and then get a 403 editing it a minute later.
//
// A trusted contributor edits what they made, on either kind of patch: the
// instance admin's grant on an unclaimed one, the patch's own on an active
// one (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md).
func eventDirectEditor(db *database.DB, user *model.User, nodeID, nodeStatus, createdBy string) bool {
	if user == nil {
		return false
	}
	isCreator := user.ID == createdBy
	return user.ActsAsInstanceAdmin() ||
		(nodeStatus == "active" && userHasNodeRole(db, user.ID, nodeID, "admin")) ||
		(nodeStatus == "active" && isCreator && userHasNodeRole(db, user.ID, nodeID, "member")) ||
		(isCreator && viewerTrustedOn(db, user, nodeID, nodeStatus))
}

// DeleteEvent handles DELETE /api/v1/events/{id}.
func DeleteEvent(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		eventID := r.PathValue("id")
		if eventID == "" {
			http.Error(w, `{"error":"event id required"}`, http.StatusBadRequest)
			return
		}

		// Get the event to check permissions and to find its feed item.
		// Title and status used to be read here for the cancellation
		// notice; nothing announces a deletion now (docs/adr/093).
		var nodeID, createdBy string
		var sourceID, sourceUID, seriesID *string
		var sourceOccurrence, seriesOccurrence string
		err := db.QueryRow("SELECT node_id, created_by, source_id, source_uid, source_occurrence, series_id, series_occurrence FROM events WHERE id = ? AND removed_at IS NULL"+onLivePatch("events.node_id"), eventID).
			Scan(&nodeID, &createdBy, &sourceID, &sourceUID, &sourceOccurrence, &seriesID, &seriesOccurrence)
		if err != nil {
			http.Error(w, `{"error":"event not found"}`, http.StatusNotFound)
			return
		}

		// Admin on hosting node, global admin — or the event's own creator:
		// removing your own contribution is always free (docs/adr/026),
		// whether it is still pending or already published.
		if user.Role != "admin" && !userHasNodeRole(db, user.ID, nodeID, "admin") && user.ID != createdBy {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}

		// Deleting an imported event skip-lists its feed item first, so
		// the next sync doesn't resurrect it (docs/adr/031).
		if sourceID != nil && sourceUID != nil {
			if _, err := db.Exec(
				`INSERT OR IGNORE INTO event_source_skips (source_id, uid, occurrence) VALUES (?, ?, ?)`,
				*sourceID, *sourceUID, sourceOccurrence,
			); err != nil {
				http.Error(w, `{"error":"failed to delete event"}`, http.StatusInternalServerError)
				return
			}
		}

		// Deleting one date of a repeating event skips that date, for the
		// same reason: the hourly pass would otherwise put it back.
		if seriesID != nil {
			if err := leaveSeries(db, eventID, *seriesID, seriesOccurrence, false); err != nil {
				http.Error(w, `{"error":"failed to delete event"}`, http.StatusInternalServerError)
				return
			}
		}

		result, err := db.Exec("DELETE FROM events WHERE id = ?", eventID)
		if err != nil {
			http.Error(w, `{"error":"failed to delete event"}`, http.StatusInternalServerError)
			return
		}
		rows, _ := result.RowsAffected()
		if rows == 0 {
			http.Error(w, `{"error":"event not found"}`, http.StatusNotFound)
			return
		}

		auth.LogAuditEventJSON(db, user.ID, "event.delete", "event", eventID,
			reachDetail(nil, user.ID != createdBy && actingWithoutRole(db, user, nodeID)), clientIP(r))

		// A cancellation notifies nobody, and refusing this is the point
		// (docs/adr/093). It is the strongest case for an exception, so
		// granting it would mean granting every later one. Telling people
		// the show is off is the venue's job; Patchwork's is that the
		// record is right when somebody looks, and the row is gone.

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok"}); err != nil {
			log.Printf("events: writing delete result for event %s: %v", eventID, err)
		}
	}
}
