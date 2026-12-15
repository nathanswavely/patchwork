package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/atproto"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/eventsource"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/safehttp"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// maxSourcesPerNode bounds how many feeds one patch may pull from.
const maxSourcesPerNode = 5

// sourceNodeAccess resolves a slug and answers whether the user may
// manage its event sources (docs/adr/031): patch admins on their own
// active patch, the instance admin on unclaimed patches (who holds those
// calendars in trust), and a trusted contributor whose grant reaches an
// unclaimed patch — at either scope, quilt-wide or that one patch.
//
// That last clause reverses an exclusion ADR 031 stated on purpose: the
// grant "delegates the review queue, not standing feeds". The distinction
// did not survive contact with the rest of the code, because a trusted
// contributor could already CSV-upload forty events silently onto a
// listing (event_upload.go), and a feed is that same batch kept current.
// Reversed by docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-
// carries-its-calendar.md, decision 5. The consent stays in reach of the
// people who gave it: the grant is revocable, and an instance admin can
// detach any source at any time. Revoking does not detach what that
// person already attached — those are ordinary rows the admin sees and
// can stop, exactly as ADR 057 leaves their pending links standing.
//
// It stops where every other clause of the grant stops: a claimed patch
// runs its own calendar, and this is worth nothing there.
func sourceNodeAccess(db *database.DB, user *model.User, slug string) (nodeID string, ok bool) {
	var status string
	err := db.QueryRow(
		`SELECT id, status FROM nodes WHERE slug = ? AND status IN ('active','unclaimed') AND removed_at IS NULL`,
		slug,
	).Scan(&nodeID, &status)
	if err != nil {
		return "", false
	}
	if user.ActsAsInstanceAdmin() {
		return nodeID, true
	}
	if status == "active" && userHasNodeRole(db, user.ID, nodeID, "admin") {
		return nodeID, true
	}
	if status == "unclaimed" && userTrustedOn(db, user, nodeID) {
		return nodeID, true
	}
	return nodeID, false
}

func scanEventSources(db *database.DB, nodeID string) ([]model.EventSource, error) {
	rows, err := db.Query(
		`SELECT s.id, s.node_id, s.type, s.url, s.added_by, s.status,
		 s.last_fetch_at, s.last_success_at, s.last_error,
		 (SELECT COUNT(*) FROM events e WHERE e.source_id = s.id AND e.removed_at IS NULL),
		 s.local_time_stamped_utc, s.visibility,
		 -- One upcoming event, so the settings page can show what flipping
		 -- the switch would do to a real row rather than describing it
		 -- (docs/adr/073). Upcoming rather than any: a past event is not
		 -- something a re-sync would revisit, so previewing against one
		 -- would promise a change that never lands.
		 (SELECT e.starts_at FROM events e
		   WHERE e.source_id = s.id AND e.removed_at IS NULL
		     AND e.starts_at >= strftime('%Y-%m-%dT%H:%M:%SZ','now')
		   ORDER BY e.starts_at LIMIT 1),
		 COALESCE(NULLIF(n.timezone,''), ?),
		 s.created_at, s.updated_at
		 FROM event_sources s JOIN nodes n ON n.id = s.node_id
		 WHERE s.node_id = ? AND s.aggregator_id IS NULL
		 ORDER BY s.created_at`, settings.EffectiveTimezone(db), nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	sources := []model.EventSource{}
	for rows.Next() {
		var s model.EventSource
		if err := rows.Scan(&s.ID, &s.NodeID, &s.Type, &s.URL, &s.AddedBy, &s.Status,
			&s.LastFetchAt, &s.LastSuccessAt, &s.LastError, &s.EventCount,
			&s.LocalTimeStampedUTC, &s.Visibility, &s.SampleStartsAt, &s.Timezone,
			&s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, err
		}
		sources = append(sources, s)
	}
	return sources, rows.Err()
}

// ListEventSources handles GET /api/v1/nodes/{slug}/event-sources.
func ListEventSources(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := sourceNodeAccess(db, user, r.PathValue("slug"))
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}
		if !ok {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}
		sources, err := scanEventSources(db, nodeID)
		if err != nil {
			http.Error(w, `{"error":"failed to list event sources"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]any{"items": sources})
	}
}

// CreateEventSource handles POST /api/v1/nodes/{slug}/event-sources.
// Attaching is vouching for the feed once (docs/adr/031); the first sync
// kicks off immediately in the background.
func CreateEventSource(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := sourceNodeAccess(db, user, r.PathValue("slug"))
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}
		if !ok {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}

		var req struct {
			URL string `json:"url"`
			// The tier every event this feed brings in is born at
			// (docs/adr/2026-09-19-an-event-says-who-it-is-for-within-what-
			// the-patch-allows.md). Absent means public, which is what
			// every feed attached before this existed does.
			Visibility string `json:"visibility"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.URL == "" {
			http.Error(w, `{"error":"url is required"}`, http.StatusBadRequest)
			return
		}
		if req.Visibility == "" {
			req.Visibility = "public"
		} else if !validEventVisibility(req.Visibility) {
			writeJSONError(w, http.StatusBadRequest, badVisibilityMessage)
			return
		}
		// An atproto handle or AT-URI is a source too (docs/adr/064). It is
		// resolved here rather than at sync time so the DID — not the
		// rebindable handle — is what gets stored, and so a typo fails
		// while somebody is still looking at the screen.
		sourceType := "ics"
		if atURI, ok, err := resolveATProtoSource(req.URL); ok {
			if err != nil {
				http.Error(w, `{"error":`+jsonString(err.Error())+`}`, http.StatusBadRequest)
				return
			}
			req.URL, sourceType = atURI, "atproto"
		} else if u, err := url.Parse(req.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			// webcal:// is what calendar apps hand people; accept the
			// intent rather than teaching everyone to rewrite it.
			if u, err2 := url.Parse(req.URL); err2 == nil && u.Scheme == "webcal" && u.Host != "" {
				u.Scheme = "https"
				req.URL = u.String()
			} else {
				http.Error(w, `{"error":"url must be http(s)"}`, http.StatusBadRequest)
				return
			}
		}

		// Crosswalk entries don't count against the feed budget: they
		// cost no fetch, and a venue that answers to four spellings on
		// the city calendar hasn't spent four of its own feeds.
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM event_sources WHERE node_id = ? AND aggregator_id IS NULL`, nodeID).Scan(&count); err != nil {
			http.Error(w, `{"error":"failed to create event source"}`, http.StatusInternalServerError)
			return
		}
		if count >= maxSourcesPerNode {
			http.Error(w, `{"error":"this patch already has the maximum number of event sources"}`, http.StatusConflict)
			return
		}

		id := auth.NewUUIDv7()
		_, err := db.Exec(
			`INSERT INTO event_sources (id, node_id, type, url, added_by, visibility) VALUES (?, ?, ?, ?, ?, ?)`,
			id, nodeID, sourceType, req.URL, user.ID, req.Visibility,
		)
		if err != nil {
			http.Error(w, `{"error":"this feed is already attached"}`, http.StatusConflict)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "event_source.create", "event_source", id,
			reachDetail(map[string]any{"url": req.URL}, actingWithoutRoleOrGrant(db, user, nodeID)), clientIP(r))

		// First sync in the background; the UI polls the source list.
		// Not the request context — the sync must outlive this response.
		go func() {
			if err := eventsource.Sync(context.Background(), db, pkgNotifier, id); err != nil {
				log.Printf("event sources: initial sync %s: %v", id, err)
			}
		}()

		sources, err := scanEventSources(db, nodeID)
		if err != nil {
			http.Error(w, `{"error":"failed to list event sources"}`, http.StatusInternalServerError)
			return
		}
		for _, s := range sources {
			if s.ID == id {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				encodeJSON(w, s)
				return
			}
		}
		http.Error(w, `{"error":"failed to create event source"}`, http.StatusInternalServerError)
	}
}

// DeleteEventSource handles DELETE /api/v1/nodes/{slug}/event-sources/{id}.
// Past events stay with the patch as detached history; future imported
// events were the feed's promises and go with it (docs/adr/031).
func DeleteEventSource(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := sourceNodeAccess(db, user, r.PathValue("slug"))
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}
		if !ok {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}
		sourceID := r.PathValue("id")

		var exists int
		if err := db.QueryRow(`SELECT COUNT(*) FROM event_sources WHERE id = ? AND node_id = ? AND aggregator_id IS NULL`, sourceID, nodeID).Scan(&exists); err != nil || exists == 0 {
			http.Error(w, `{"error":"event source not found"}`, http.StatusNotFound)
			return
		}

		// Removal takes the same per-source lock the sync worker holds
		// and runs as one transaction (eventsource.Remove), so it can't
		// race a mid-reconcile insert or half-apply.
		if err := eventsource.Remove(db, sourceID); err != nil {
			http.Error(w, `{"error":"failed to remove event source"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "event_source.delete", "event_source", sourceID,
			reachDetail(nil, actingWithoutRoleOrGrant(db, user, nodeID)), clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]string{"status": "ok"})
	}
}

// SyncEventSource handles POST /api/v1/nodes/{slug}/event-sources/{id}/sync —
// a manual "sync now", lightly rate-limited per source.
func SyncEventSource(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := sourceNodeAccess(db, user, r.PathValue("slug"))
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}
		if !ok {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}
		sourceID := r.PathValue("id")

		var lastFetch *string
		err := db.QueryRow(`SELECT last_fetch_at FROM event_sources WHERE id = ? AND node_id = ? AND aggregator_id IS NULL`, sourceID, nodeID).Scan(&lastFetch)
		if err != nil {
			http.Error(w, `{"error":"event source not found"}`, http.StatusNotFound)
			return
		}
		if lastFetch != nil {
			if t, err := clock.Parse(*lastFetch); err == nil && time.Since(t) < time.Minute {
				http.Error(w, `{"error":"this source just synced, try again in a minute"}`, http.StatusTooManyRequests)
				return
			}
		}

		// Synchronous: the caller wants to see the outcome. Errors are
		// recorded on the source row, which is what we return.
		if err := eventsource.Sync(r.Context(), db, pkgNotifier, sourceID); err != nil {
			log.Printf("event sources: sync %s: %v", sourceID, err)
		}

		sources, err := scanEventSources(db, nodeID)
		if err != nil {
			http.Error(w, `{"error":"failed to sync"}`, http.StatusInternalServerError)
			return
		}
		for _, s := range sources {
			if s.ID == sourceID {
				w.Header().Set("Content-Type", "application/json")
				encodeJSON(w, s)
				return
			}
		}
		http.Error(w, `{"error":"event source not found"}`, http.StatusNotFound)
	}
}

// DetachEvent handles POST /api/v1/events/{id}/detach: cut one imported
// event loose from its source. It becomes an ordinary local event and
// the source ignores its feed item from then on (docs/adr/031).
func DetachEvent(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		eventID := r.PathValue("id")

		var nodeID string
		var sourceID, sourceUID *string
		var sourceOccurrence string
		err := db.QueryRow(
			`SELECT node_id, source_id, source_uid, source_occurrence FROM events WHERE id = ? AND removed_at IS NULL`,
			eventID,
		).Scan(&nodeID, &sourceID, &sourceUID, &sourceOccurrence)
		if err != nil {
			http.Error(w, `{"error":"event not found"}`, http.StatusNotFound)
			return
		}
		if sourceID == nil {
			http.Error(w, `{"error":"this event is not attached to an event source"}`, http.StatusBadRequest)
			return
		}
		if user.Role != "admin" && !userHasNodeRole(db, user.ID, nodeID, "admin") {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}

		if sourceUID != nil {
			if _, err := db.Exec(
				`INSERT OR IGNORE INTO event_source_skips (source_id, uid, occurrence) VALUES (?, ?, ?)`,
				*sourceID, *sourceUID, sourceOccurrence,
			); err != nil {
				http.Error(w, `{"error":"failed to detach event"}`, http.StatusInternalServerError)
				return
			}
		}
		if _, err := db.Exec(
			`UPDATE events SET source_id = NULL, source_uid = NULL, source_occurrence = '' WHERE id = ?`,
			eventID,
		); err != nil {
			http.Error(w, `{"error":"failed to detach event"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "event.detach", "event", eventID,
			reachDetail(nil, actingWithoutRole(db, user, nodeID)), clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]string{"status": "ok"})
	}
}

// resolveATProtoSource recognises the two things a person might paste for
// an atproto calendar and turns either into the stored AT-URI form
// (docs/adr/064 decision 1).
//
// The second return says "this was meant to be an atproto source" — so a
// handle that fails to resolve reports why, instead of falling through and
// being rejected as a malformed URL.
func resolveATProtoSource(raw string) (string, bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false, nil
	}

	// Already an AT-URI: accept it as given, but insist it names a DID.
	if strings.HasPrefix(raw, "at://") {
		did, collection, err := atproto.ParseATURI(raw)
		if err != nil {
			return "", true, err
		}
		if collection != atproto.EventCollection {
			return "", true, fmt.Errorf("that collection is not %s", atproto.EventCollection)
		}
		return atproto.ATURIFor(did), true, nil
	}

	// A bare DID.
	if strings.HasPrefix(raw, "did:") {
		return atproto.ATURIFor(raw), true, nil
	}

	// A handle, with or without the leading @. Only treated as one when it
	// has no scheme and no path — otherwise a pasted https:// calendar URL
	// would be misread as a domain handle.
	handle := strings.TrimPrefix(raw, "@")
	if strings.Contains(handle, "/") || strings.Contains(handle, ":") || !strings.Contains(handle, ".") {
		return "", false, nil
	}
	did, err := eventSourceResolver().ResolveHandle(handle)
	if err != nil {
		return "", true, fmt.Errorf("no atproto account found at %s", handle)
	}
	return atproto.ATURIFor(did), true, nil
}

// eventSourceResolver reads through the SSRF-guarded client, like every
// other outbound fetch this package makes.
func eventSourceResolver() atproto.Resolver {
	return atproto.Resolver{
		LookupTXT: net.LookupTXT,
		Get:       eventSourceHTTPClient.Get,
	}
}

var eventSourceHTTPClient = safehttp.NewClient(15 * time.Second)

// UpdateEventSource handles PATCH /api/v1/nodes/{slug}/event-sources/{id}.
//
// One field, for now: whether this publisher stamps the venue's local time
// as UTC (docs/adr/073). It is an assertion about a feed, made by somebody
// who compared its markup against the page it came from — Patchwork cannot
// detect it, because a feed with this defect is internally consistent and
// states an offset with full confidence.
//
// Flipping it clears the conditional-GET state as well. Otherwise the
// setting would sit there doing nothing until the venue happened to change
// its calendar: an unchanged feed answers 304, the reconciler never runs,
// and the times stay exactly as wrong as they were.
func UpdateEventSource(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := sourceNodeAccess(db, user, r.PathValue("slug"))
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}
		if !ok {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}
		sourceID := r.PathValue("id")

		var exists int
		if err := db.QueryRow(`SELECT COUNT(*) FROM event_sources WHERE id = ? AND node_id = ? AND aggregator_id IS NULL`, sourceID, nodeID).Scan(&exists); err != nil || exists == 0 {
			http.Error(w, `{"error":"event source not found"}`, http.StatusNotFound)
			return
		}

		var req struct {
			LocalTimeStampedUTC *bool   `json:"local_time_stamped_utc"`
			Visibility          *string `json:"visibility"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.LocalTimeStampedUTC == nil && req.Visibility == nil {
			http.Error(w, `{"error":"no valid fields to update"}`, http.StatusBadRequest)
			return
		}
		if req.Visibility != nil && !validEventVisibility(*req.Visibility) {
			writeJSONError(w, http.StatusBadRequest, badVisibilityMessage)
			return
		}

		audit := map[string]any{}
		// The stamped-UTC correction re-reads the feed, because it changes
		// what every row already imported should say (docs/adr/073) — hence
		// the etag reset. The default tier does not: it applies at insert
		// only, so clearing the conditional-GET state would fetch a feed
		// that would change nothing. Two fields, two updates.
		if req.LocalTimeStampedUTC != nil {
			if _, err := db.Exec(
				`UPDATE event_sources
				    SET local_time_stamped_utc = ?, etag = NULL, last_modified = NULL,
				        updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
				  WHERE id = ? AND node_id = ? AND aggregator_id IS NULL`,
				boolToInt(*req.LocalTimeStampedUTC), sourceID, nodeID,
			); err != nil {
				http.Error(w, `{"error":"failed to update event source"}`, http.StatusInternalServerError)
				return
			}
			audit["local_time_stamped_utc"] = *req.LocalTimeStampedUTC
		}
		if req.Visibility != nil {
			if _, err := db.Exec(
				`UPDATE event_sources
				    SET visibility = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
				  WHERE id = ? AND node_id = ? AND aggregator_id IS NULL`,
				*req.Visibility, sourceID, nodeID,
			); err != nil {
				http.Error(w, `{"error":"failed to update event source"}`, http.StatusInternalServerError)
				return
			}
			audit["visibility"] = *req.Visibility
		}
		auth.LogAuditEventJSON(db, user.ID, "event_source.update", "event_source", sourceID,
			reachDetail(audit, actingWithoutRoleOrGrant(db, user, nodeID)), clientIP(r))

		sources, err := scanEventSources(db, nodeID)
		if err != nil {
			http.Error(w, `{"error":"failed to load event sources"}`, http.StatusInternalServerError)
			return
		}
		for _, s := range sources {
			if s.ID == sourceID {
				w.Header().Set("Content-Type", "application/json")
				encodeJSON(w, s)
				return
			}
		}
		http.Error(w, `{"error":"event source not found"}`, http.StatusNotFound)
	}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
