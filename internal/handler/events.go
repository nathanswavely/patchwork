package handler

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/eventsource"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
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

		query := `SELECT e.id, e.node_id, e.created_by, e.title, e.description, e.location, e.latitude, e.longitude, e.starts_at, e.ends_at, ` + eventZoneSQL + ` AS timezone, e.recurrence, e.visibility, COALESCE(e.image_url,''), COALESCE(e.image_alt,''), e.ai_use, e.image_ai, COALESCE(e.event_url,''), e.admission, e.cancelled_at, e.created_at, e.updated_at, n.name AS node_name, n.slug AS node_slug, n.status AS node_status, ` + listRepeatsSQL + ` FROM events e JOIN nodes n ON e.node_id = n.id`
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
			// Patches this person muted (muted_event_patches.go).
			if cond, condArgs := mutedEventPatchesSQL("e", viewer); cond != "" {
				conditions = append(conditions, cond)
				args = append(args, condArgs...)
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
			// CoHosts names the confirmed co-hosts, as the event page's
			// "Hosted by" line does. Always an array.
			CoHosts []listCoHost `json:"co_hosts"`
		}

		var events []eventWithNode
		for rows.Next() {
			var e eventWithNode
			var seriesRule *string
			if err := rows.Scan(&e.ID, &e.NodeID, &e.CreatedBy, &e.Title, &e.Description, &e.Location, &e.Latitude, &e.Longitude, &e.StartsAt, &e.EndsAt, &e.Timezone, &e.Recurrence, &e.Visibility, &e.ImageURL, &e.ImageAlt, &e.AIUse, &e.ImageAI, &e.EventURL, &e.Admission, &e.CancelledAt, &e.CreatedAt, &e.UpdatedAt, &e.NodeName, &e.NodeSlug, &e.NodeStatus, &seriesRule); err != nil {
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
		ids := make([]string, len(events))
		for i := range events {
			ids[i] = events[i].ID
		}
		coHosts := coHostsAmong(db, ids)
		for i := range events {
			events[i].CoHosts = coHosts[events[i].ID]
			if events[i].CoHosts == nil {
				events[i].CoHosts = []listCoHost{}
			}
		}
		if viewer != nil {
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
			`SELECT e.id, e.node_id, e.created_by, e.title, e.description, e.location, e.latitude, e.longitude, e.starts_at, e.ends_at, `+eventZoneSQL+` AS timezone, e.recurrence, e.visibility, COALESCE(e.image_url,''), COALESCE(e.image_alt,''), e.ai_use, e.image_ai, COALESCE(e.event_url,''), e.admission, e.cancelled_at, e.status, e.source_id, e.created_at, e.updated_at, n.name AS node_name, n.slug AS node_slug, n.status AS node_status
			 FROM events e JOIN nodes n ON e.node_id = n.id
			 WHERE e.id = ? AND e.removed_at IS NULL
			   AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`, settings.EffectiveTimezone(db), eventID,
		).Scan(&e.ID, &e.NodeID, &e.CreatedBy, &e.Title, &e.Description, &e.Location, &e.Latitude, &e.Longitude, &e.StartsAt, &e.EndsAt, &e.Timezone, &e.Recurrence, &e.Visibility, &e.ImageURL, &e.ImageAlt, &e.AIUse, &e.ImageAI, &e.EventURL, &e.Admission, &e.CancelledAt, &e.Status, &e.SourceID, &e.CreatedAt, &e.UpdatedAt, &e.NodeName, &e.NodeSlug, &e.NodeStatus)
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
