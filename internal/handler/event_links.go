package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// Event links (docs/adr/032): one owner, two consents. Admins on either
// side propose a link; admins on the other side confirm it. Pending
// links are invisible everywhere. The sync never writes links — every
// link is human-initiated.

// userSpeaksForNode reports whether a user may act for a patch in the
// link handshake. Speaking for a patch is admin territory: patch admins
// on active patches, and the instance admin on unclaimed ones, whose
// calendars they hold in trust (docs/adr/031, docs/adr/057).
//
// The `user.Role` check below is wider than that: it lets an instance
// admin speak for a patch that has admins of its own. That is the reach
// docs/adr/115 decided against, kept for now on purpose and narrowed by
// issue #286. It is declared in instance_admin_reach.go; it is not the
// rule, so do not copy it.
//
// Plus one seam (docs/adr/057): a trusted contributor speaks for a patch
// while that patch is unclaimed — at either scope of the grant, quilt-wide
// or this one patch (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-
// carries-its-calendar.md). An unclaimed patch has no admins by
// definition, so without this the person who recorded a community event
// is shown no link control at all — the events with the least
// institutional attention would be the only ones that can never be
// linked. This is the same seam the grant already runs along for events
// (docs/adr/026) and for aggregators (docs/adr/056), and it stops at the
// same place: on a claimed patch the grant is worth nothing, on either
// side of the handshake.
func userSpeaksForNode(db *database.DB, user *model.User, nodeID string) bool {
	if user == nil {
		return false
	}
	if user.ActsAsInstanceAdmin() {
		return true
	}
	if userHasNodeRole(db, user.ID, nodeID, "admin") {
		return true
	}
	return nodeIsUnclaimed(db, nodeID) && userTrustedOn(db, user, nodeID)
}

// nodeIsUnclaimed reports whether a patch is still unclaimed — held in
// trust rather than run by its own organization (docs/adr/030).
func nodeIsUnclaimed(db *database.DB, nodeID string) bool {
	var status string
	if err := db.QueryRow("SELECT status FROM nodes WHERE id = ? AND removed_at IS NULL", nodeID).Scan(&status); err != nil && !errors.Is(err, sql.ErrNoRows) {
		log.Printf("event links: check unclaimed %s: %v", nodeID, err)
	}
	return status == "unclaimed"
}

// linkTargetNode resolves the request's target — a slug or a pasted
// patch URL — to a local node ID, or to a remote (host, slug) pair when
// the URL points at another quilt. A local URL routes into the real
// handshake, never a consent-free mention (docs/adr/032).
func linkTargetNode(db *database.DB, cfg *config.Config, target string) (nodeID, remoteHost, remoteSlug string) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", "", ""
	}
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		u, err := url.Parse(target)
		if err != nil {
			return "", "", ""
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) != 2 || parts[0] != "patches" || parts[1] == "" {
			return "", "", ""
		}
		if !strings.EqualFold(u.Hostname(), cfg.Instance.Domain) {
			return "", u.Hostname(), parts[1]
		}
		target = parts[1]
	}
	return NodeIDFromSlug(db, target), "", ""
}

// loadLinkableEvent loads what the handshake needs and enforces that
// only active events are linkable (docs/adr/032).
func loadLinkableEvent(db *database.DB, eventID string) (nodeID, title, status string, ok bool) {
	err := db.QueryRow(
		`SELECT e.node_id, e.title, e.status FROM events e
		 JOIN nodes n ON e.node_id = n.id
		 WHERE e.id = ? AND e.removed_at IS NULL
		   AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`,
		eventID,
	).Scan(&nodeID, &title, &status)
	return nodeID, title, status, err == nil
}

// notifyLinkRequest routes the pending link to whoever confirms it:
// patch admins for active patches, site admins for unclaimed ones (the
// same door as event submissions — docs/adr/026).
func notifyLinkRequest(db *database.DB, confirmingNodeID, actorID, eventID, eventTitle, ownerSlug string) {
	var slug, name, status string
	if err := db.QueryRow("SELECT slug, name, status FROM nodes WHERE id = ?", confirmingNodeID).Scan(&slug, &name, &status); err != nil {
		log.Printf("event links: lookup confirming node %s: %v", confirmingNodeID, err)
	}
	link := weblink.Event(eventID)
	if status == "unclaimed" {
		notify(notifications.Event{
			Type:     notifications.AdminEventLinkRequest,
			NodeID:   confirmingNodeID,
			NodeSlug: slug,
			NodeName: name,
			ActorID:  actorID,
			EntityID: eventID,
			Title:    "Event link request: " + eventTitle,
			Link:     link,
		})
		return
	}
	notify(notifications.Event{
		Type:     notifications.EventLinkRequested,
		NodeID:   confirmingNodeID,
		NodeSlug: slug,
		NodeName: name,
		ActorID:  actorID,
		EntityID: eventID,
		Title:    "Event link request: " + eventTitle,
		Link:     link,
	})
}

// CreateEventLink handles POST /api/v1/events/{id}/links.
//
// Body: {"target": "<slug or patch URL>", "absorb_event_id": "...",
// "can_edit": false}. The caller's admin standing decides which side is
// proposing; adminning both sides confirms instantly. A remote patch URL
// becomes a cross-quilt mention instead — display-only, owner-side action.
//
// can_edit asks for the co-host to be granted edit rights once the link is
// confirmed (docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-
// share-the-pen.md). Only the owner's side may grant them, so the event
// form can choose a co-host and their rights in one save.
func CreateEventLink(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		eventID := r.PathValue("id")

		var req struct {
			Target        string `json:"target"`
			AbsorbEventID string `json:"absorb_event_id"`
			CanEdit       bool   `json:"can_edit"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Target) == "" {
			http.Error(w, `{"error":"target is required"}`, http.StatusBadRequest)
			return
		}

		ownerNodeID, eventTitle, eventStatus, ok := loadLinkableEvent(db, eventID)
		if !ok {
			http.Error(w, `{"error":"event not found"}`, http.StatusNotFound)
			return
		}
		if eventStatus != "active" {
			http.Error(w, `{"error":"only active events can be linked"}`, http.StatusConflict)
			return
		}

		ownerSide := userSpeaksForNode(db, user, ownerNodeID)

		targetNodeID, remoteHost, remoteSlug := linkTargetNode(db, cfg, req.Target)

		// A remote patch URL is a cross-quilt mention: a doorway on the
		// event page, owned by the event's own patch (docs/adr/032).
		if remoteHost != "" {
			if !ownerSide {
				http.Error(w, `{"error":"only this patch's admins can add a mention"}`, http.StatusForbidden)
				return
			}
			id := auth.NewUUIDv7()
			if _, err := db.Exec(
				`INSERT INTO event_mentions (id, event_id, host, slug, name) VALUES (?, ?, ?, ?, ?)`,
				id, eventID, remoteHost, remoteSlug, remoteSlug,
			); err != nil {
				http.Error(w, `{"error":"already mentioned"}`, http.StatusConflict)
				return
			}
			auth.LogAuditEventJSON(db, user.ID, "event.mention_add", "event", eventID,
				reachDetail(nil, actingWithoutRoleOrGrant(db, user, ownerNodeID)), clientIP(r))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			encodeJSON(w, model.EventMention{ID: id, EventID: eventID, Host: remoteHost, Slug: remoteSlug, Name: remoteSlug})
			return
		}

		if targetNodeID == "" {
			http.Error(w, `{"error":"patch not found"}`, http.StatusNotFound)
			return
		}
		if targetNodeID == ownerNodeID {
			http.Error(w, `{"error":"an event is already on its own patch"}`, http.StatusBadRequest)
			return
		}

		linkedSide := userSpeaksForNode(db, user, targetNodeID)
		if !ownerSide && !linkedSide {
			http.Error(w, `{"error":"only admins of either patch can link"}`, http.StatusForbidden)
			return
		}

		// Refused rather than dropped: a request that asked for edit rights
		// and quietly got a plain link would report success and store
		// something else.
		if req.CanEdit && !ownerSide {
			http.Error(w, `{"error":"only the event's own patch can grant edit rights"}`, http.StatusForbidden)
			return
		}
		if req.CanEdit && !eventIsPublic(db, eventID) {
			writeJSONError(w, http.StatusConflict, coHostEditNeedsPublic)
			return
		}

		initiatedBy := "owner"
		if !ownerSide {
			initiatedBy = "linked"
		}
		status := "pending"
		if ownerSide && linkedSide {
			// One person admins both sides — the handshake completes itself.
			status = "confirmed"
		}

		// Absorption is the linked side's call: the duplicate must be that
		// patch's own event, chosen by one of its admins (docs/adr/032).
		var absorb *string
		if req.AbsorbEventID != "" {
			if !linkedSide {
				http.Error(w, `{"error":"only the linked patch's admins choose an event to absorb"}`, http.StatusForbidden)
				return
			}
			if !validAbsorbTarget(db, req.AbsorbEventID, targetNodeID, eventID) {
				http.Error(w, `{"error":"absorb_event_id must be an event on the linked patch"}`, http.StatusBadRequest)
				return
			}
			absorb = &req.AbsorbEventID
		}

		id := auth.NewUUIDv7()
		var err error
		if status == "confirmed" {
			_, err = db.Exec(
				`INSERT INTO event_links (id, event_id, node_id, status, initiated_by, requested_by, absorb_event_id, can_edit, confirmed_at)
				 VALUES (?, ?, ?, 'confirmed', ?, ?, ?, ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))`,
				id, eventID, targetNodeID, initiatedBy, user.ID, absorb, req.CanEdit,
			)
		} else {
			_, err = db.Exec(
				`INSERT INTO event_links (id, event_id, node_id, status, initiated_by, requested_by, absorb_event_id, can_edit)
				 VALUES (?, ?, ?, 'pending', ?, ?, ?, ?)`,
				id, eventID, targetNodeID, initiatedBy, user.ID, absorb, req.CanEdit,
			)
		}
		if err != nil {
			http.Error(w, `{"error":"link already exists"}`, http.StatusConflict)
			return
		}
		// Either side spoken for by the instance role alone is the reach, and
		// when it is both, the handshake above confirmed itself with nobody
		// on either patch agreeing.
		auth.LogAuditEventJSON(db, user.ID, "event.link_request", "event", eventID,
			reachDetail(map[string]any{"node_id": targetNodeID, "can_edit": req.CanEdit},
				actingWithoutRoleOrGrant(db, user, ownerNodeID) || actingWithoutRoleOrGrant(db, user, targetNodeID)), clientIP(r))

		var ownerSlug string
		if err := db.QueryRow("SELECT slug FROM nodes WHERE id = ?", ownerNodeID).Scan(&ownerSlug); err != nil {
			log.Printf("event links: lookup owner node %s: %v", ownerNodeID, err)
		}

		if status == "confirmed" {
			finalizeConfirmedLink(db, user.ID, eventID, eventTitle, ownerNodeID, ownerSlug, targetNodeID, absorb)
		} else {
			confirming := targetNodeID
			if initiatedBy == "linked" {
				confirming = ownerNodeID
			}
			notifyLinkRequest(db, confirming, user.ID, eventID, eventTitle, ownerSlug)
		}

		link := loadEventLink(db, eventID, targetNodeID)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		encodeJSON(w, link)
	}
}

// validAbsorbTarget checks a chosen duplicate: an event on the linked
// patch that isn't the event being linked to.
func validAbsorbTarget(db *database.DB, absorbID, linkedNodeID, eventID string) bool {
	if absorbID == eventID {
		return false
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM events WHERE id = ? AND node_id = ? AND removed_at IS NULL`, absorbID, linkedNodeID).Scan(&n); err != nil {
		log.Printf("event links: check absorb target %s: %v", absorbID, err)
		return false
	}
	return n > 0
}

// absorbDuplicate deletes the linked side's duplicate event, skip-listing
// its feed item first if it was imported, so the next sync doesn't
// resurrect it (docs/adr/031, docs/adr/032).
//
// The night itself survives as eventID, so anybody who said they were going
// to the duplicate is carried over to it before the row goes: without that
// the delete's cascade would take their marks for an event that is still
// on (docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md). One
// transaction, so a failure leaves the duplicate and its marks where they
// were rather than a deleted event and nobody going.
func absorbDuplicate(db *database.DB, absorbID, eventID string) {
	tx, err := db.Begin()
	if err != nil {
		log.Printf("event links: absorb %s: %v", absorbID, err)
		return
	}
	defer func() { _ = tx.Rollback() }()

	var sourceID, sourceUID *string
	var sourceOccurrence string
	if err := tx.QueryRow(
		`SELECT source_id, source_uid, source_occurrence FROM events WHERE id = ?`, absorbID,
	).Scan(&sourceID, &sourceUID, &sourceOccurrence); err != nil {
		return
	}
	if sourceID != nil && sourceUID != nil {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO event_source_skips (source_id, uid, occurrence) VALUES (?, ?, ?)`,
			*sourceID, *sourceUID, sourceOccurrence); err != nil {
			log.Printf("event links: absorb %s: %v", absorbID, err)
			return
		}
	}
	if err := carryGoingMarks(tx, absorbID, eventID); err != nil {
		log.Printf("event links: absorb %s: %v", absorbID, err)
		return
	}
	if _, err := tx.Exec(`DELETE FROM events WHERE id = ?`, absorbID); err != nil {
		log.Printf("event links: absorb %s: %v", absorbID, err)
		return
	}
	if err := tx.Commit(); err != nil {
		log.Printf("event links: absorb %s: %v", absorbID, err)
	}
}

// finalizeConfirmedLink runs everything a link confirmation owes: the
// absorb, the notification back to the requesting side, and the AP
// Announce from the linked patch's actor (docs/adr/032 — never Create;
// the object stays attributed to the owner).
func finalizeConfirmedLink(db *database.DB, actorID, eventID, eventTitle, ownerNodeID, ownerSlug, linkedNodeID string, absorb *string) {
	if absorb != nil {
		absorbDuplicate(db, *absorb, eventID)
	}

	var linkedSlug, linkedName string
	if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", linkedNodeID).Scan(&linkedSlug, &linkedName); err != nil {
		log.Printf("event links: lookup linked node %s: %v", linkedNodeID, err)
	}
	notify(notifications.Event{
		Type:     notifications.EventLinkConfirmed,
		NodeID:   linkedNodeID,
		NodeSlug: linkedSlug,
		NodeName: linkedName,
		ActorID:  actorID,
		EntityID: eventID,
		Title:    "Event linked: " + eventTitle,
		Link:     weblink.Event(eventID),
	})

	// Only public events federate (matching broadcastEventCreate).
	var visibility string
	if err := db.QueryRow("SELECT visibility FROM events WHERE id = ?", eventID).Scan(&visibility); err != nil {
		log.Printf("event links: lookup event %s visibility: %v", eventID, err)
	}
	if visibility == "public" {
		go func() {
			domain := ap.GetDomain()
			eventAPID := ap.EventAPID(domain, eventID)
			activity := map[string]interface{}{
				"@context": ap.Context,
				"type":     "Announce",
				"id":       eventAPID + "/announce/" + linkedNodeID,
				"actor":    ap.NodeAPID(domain, linkedNodeID),
				"object":   eventAPID,
			}
			if err := ap.BroadcastToFollowers(db, "node", linkedNodeID, activity); err != nil {
				log.Printf("event links: broadcast announce for %s: %v", eventID, err)
			}
		}()
	}
}

// ConfirmEventLink handles POST /api/v1/events/{id}/links/{nodeId}/confirm.
// Whichever side didn't initiate confirms. When the owner initiated, the
// confirmer is the linked patch's admin and may pick a duplicate of their
// own to absorb.
func ConfirmEventLink(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		eventID := r.PathValue("id")
		linkedNodeID := r.PathValue("nodeId")

		var status, initiatedBy string
		var absorb *string
		err := db.QueryRow(
			`SELECT status, initiated_by, absorb_event_id FROM event_links WHERE event_id = ? AND node_id = ?`,
			eventID, linkedNodeID,
		).Scan(&status, &initiatedBy, &absorb)
		if err != nil {
			http.Error(w, `{"error":"link not found"}`, http.StatusNotFound)
			return
		}
		if status != "pending" {
			http.Error(w, `{"error":"link is already confirmed"}`, http.StatusConflict)
			return
		}

		ownerNodeID, eventTitle, _, ok := loadLinkableEvent(db, eventID)
		if !ok {
			http.Error(w, `{"error":"event not found"}`, http.StatusNotFound)
			return
		}

		// The non-initiating side confirms (docs/adr/032).
		confirmingNodeID := linkedNodeID
		if initiatedBy == "linked" {
			confirmingNodeID = ownerNodeID
		}
		if !userSpeaksForNode(db, user, confirmingNodeID) {
			http.Error(w, `{"error":"only the other patch's admins can confirm"}`, http.StatusForbidden)
			return
		}

		// The linked side's confirmer may choose a duplicate to absorb.
		var req struct {
			AbsorbEventID string `json:"absorb_event_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			log.Printf("event links: decode confirm body: %v", err)
		}
		if req.AbsorbEventID != "" {
			if initiatedBy != "owner" {
				http.Error(w, `{"error":"only the linked patch's admins choose an event to absorb"}`, http.StatusForbidden)
				return
			}
			if !validAbsorbTarget(db, req.AbsorbEventID, linkedNodeID, eventID) {
				http.Error(w, `{"error":"absorb_event_id must be an event on the linked patch"}`, http.StatusBadRequest)
				return
			}
			absorb = &req.AbsorbEventID
		}

		if _, err := db.Exec(
			`UPDATE event_links SET status = 'confirmed', confirmed_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			 WHERE event_id = ? AND node_id = ?`,
			eventID, linkedNodeID,
		); err != nil {
			http.Error(w, `{"error":"failed to confirm link"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "event.link_confirm", "event", eventID,
			reachDetail(map[string]any{"node_id": linkedNodeID}, actingWithoutRoleOrGrant(db, user, confirmingNodeID)), clientIP(r))

		var ownerSlug string
		if err := db.QueryRow("SELECT slug FROM nodes WHERE id = ?", ownerNodeID).Scan(&ownerSlug); err != nil {
			log.Printf("event links: lookup owner node %s: %v", ownerNodeID, err)
		}
		finalizeConfirmedLink(db, user.ID, eventID, eventTitle, ownerNodeID, ownerSlug, linkedNodeID, absorb)

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, loadEventLink(db, eventID, linkedNodeID))
	}
}

// RemoveEventLink handles DELETE /api/v1/events/{id}/links/{nodeId}.
// Either side severs unilaterally, one tap — consent is continuous
// (docs/adr/032). Removing a pending link is declining it.
func RemoveEventLink(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		eventID := r.PathValue("id")
		linkedNodeID := r.PathValue("nodeId")

		var ownerNodeID string
		err := db.QueryRow(
			`SELECT e.node_id FROM event_links l JOIN events e ON e.id = l.event_id
			 WHERE l.event_id = ? AND l.node_id = ?`,
			eventID, linkedNodeID,
		).Scan(&ownerNodeID)
		if err != nil {
			http.Error(w, `{"error":"link not found"}`, http.StatusNotFound)
			return
		}

		if !userSpeaksForNode(db, user, ownerNodeID) && !userSpeaksForNode(db, user, linkedNodeID) {
			http.Error(w, `{"error":"only admins of either patch can remove a link"}`, http.StatusForbidden)
			return
		}

		if _, err := db.Exec(`DELETE FROM event_links WHERE event_id = ? AND node_id = ?`, eventID, linkedNodeID); err != nil {
			http.Error(w, `{"error":"failed to remove link"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "event.link_remove", "event", eventID,
			reachDetail(map[string]any{"node_id": linkedNodeID},
				actingWithoutRoleOrGrant(db, user, ownerNodeID) && actingWithoutRoleOrGrant(db, user, linkedNodeID)), clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]string{"status": "ok"})
	}
}

// coHostEditNeedsPublic is the refusal for a grant of edit rights on an
// event that is not public. Co-hosting is for public events
// (docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-share-the-
// pen.md): a confirmed link never widens who may read an event
// (docs/adr/2026-09-19-an-event-says-who-it-is-for-within-what-the-patch-
// allows.md), so on a followers or members event the co-host's admins
// cannot read what they would be given the right to edit, and the grant
// would be a dead one. UpdateEvent still pauses rights on an event narrowed
// after they were granted; this stops them being granted there at all.
const coHostEditNeedsPublic = "only a public event can share editing with a co-host"

// eventIsPublic reports whether an event's stored audience is everyone.
// A failed read answers false, which refuses the grant it guards.
func eventIsPublic(db *database.DB, eventID string) bool {
	var visibility string
	if err := db.QueryRow(`SELECT visibility FROM events WHERE id = ?`, eventID).Scan(&visibility); err != nil {
		return false
	}
	return visibility == "public"
}

// SetEventLinkEditRights handles PATCH /api/v1/events/{id}/links/{nodeId}.
// Body: {"can_edit": true|false}.
//
// The owner's side grants a co-host edit rights and takes them back
// (docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-share-
// the-pen.md). Nobody else does: not the co-host, who already consented to
// the link and is being given something rather than exposed to it, and not
// another co-host holding the rights, because rights that pass one hop at a
// time are rights nobody decided to give. A pending link may carry the
// grant; it does nothing until the other side confirms. Only a public event
// takes a grant (coHostEditNeedsPublic); revoking is always allowed.
func SetEventLinkEditRights(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		eventID := r.PathValue("id")
		linkedNodeID := r.PathValue("nodeId")

		var req struct {
			CanEdit *bool `json:"can_edit"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.CanEdit == nil {
			http.Error(w, `{"error":"can_edit is required"}`, http.StatusBadRequest)
			return
		}

		var ownerNodeID, visibility string
		err := db.QueryRow(
			`SELECT e.node_id, e.visibility FROM event_links l JOIN events e ON e.id = l.event_id
			 WHERE l.event_id = ? AND l.node_id = ? AND e.removed_at IS NULL`,
			eventID, linkedNodeID,
		).Scan(&ownerNodeID, &visibility)
		if err != nil {
			http.Error(w, `{"error":"link not found"}`, http.StatusNotFound)
			return
		}
		if !userSpeaksForNode(db, user, ownerNodeID) {
			http.Error(w, `{"error":"only the event's own patch can change edit rights"}`, http.StatusForbidden)
			return
		}
		// Granting needs a public event; taking the rights back never does,
		// so a grant made before the event was narrowed can always be undone.
		if *req.CanEdit && visibility != "public" {
			writeJSONError(w, http.StatusConflict, coHostEditNeedsPublic)
			return
		}

		if _, err := db.Exec(
			`UPDATE event_links SET can_edit = ? WHERE event_id = ? AND node_id = ?`,
			*req.CanEdit, eventID, linkedNodeID,
		); err != nil {
			http.Error(w, `{"error":"failed to change edit rights"}`, http.StatusInternalServerError)
			return
		}
		// Granting and revoking notify nobody (docs/adr/093): the grant
		// shows on the event, as an Edit button the co-host's admins see.
		auth.LogAuditEventJSON(db, user.ID, "event.link_edit_rights", "event", eventID,
			reachDetail(map[string]any{"node_id": linkedNodeID, "can_edit": *req.CanEdit},
				actingWithoutRoleOrGrant(db, user, ownerNodeID)), clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(loadEventLink(db, eventID, linkedNodeID)); err != nil {
			log.Printf("event links: writing the edit-rights response for event %s: %v", eventID, err)
		}
	}
}

// userCoEditsEvent reports whether a user may edit an event as a co-host:
// they speak for a patch whose confirmed link to the event carries edit
// rights, and that patch is still on the quilt (docs/adr/2026-10-19-co-
// hosts-read-as-equals-and-the-owner-can-share-the-pen.md). It answers
// only the co-host door; UpdateEvent decides what that door may change.
func userCoEditsEvent(db *database.DB, user *model.User, eventID string) bool {
	if user == nil {
		return false
	}
	rows, err := db.Query(
		`SELECT l.node_id FROM event_links l JOIN nodes n ON n.id = l.node_id
		 WHERE l.event_id = ? AND l.status = 'confirmed' AND l.can_edit = 1
		   AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`,
		eventID,
	)
	if err != nil {
		return false
	}
	// Fails closed: a read that broke partway grants nothing, rather than
	// answering from whichever rows arrived before it broke.
	var nodeIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close() // already refusing
			return false
		}
		nodeIDs = append(nodeIDs, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close() // already refusing
		return false
	}
	if err := rows.Close(); err != nil {
		return false
	}
	for _, id := range nodeIDs {
		if userSpeaksForNode(db, user, id) {
			return true
		}
	}
	return false
}

// RemoveEventMention handles DELETE /api/v1/events/{id}/mentions/{mentionId}.
// A mention is the owner's display content — owner-side admins remove it.
func RemoveEventMention(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		eventID := r.PathValue("id")
		mentionID := r.PathValue("mentionId")

		var ownerNodeID string
		err := db.QueryRow(
			`SELECT e.node_id FROM event_mentions m JOIN events e ON e.id = m.event_id
			 WHERE m.id = ? AND m.event_id = ?`,
			mentionID, eventID,
		).Scan(&ownerNodeID)
		if err != nil {
			http.Error(w, `{"error":"mention not found"}`, http.StatusNotFound)
			return
		}
		if !userSpeaksForNode(db, user, ownerNodeID) {
			http.Error(w, `{"error":"only this patch's admins can remove a mention"}`, http.StatusForbidden)
			return
		}

		if _, err := db.Exec(`DELETE FROM event_mentions WHERE id = ?`, mentionID); err != nil {
			http.Error(w, `{"error":"failed to remove link"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "event.mention_remove", "event", eventID,
			reachDetail(nil, actingWithoutRoleOrGrant(db, user, ownerNodeID)), clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]string{"status": "ok"})
	}
}

// loadEventLink loads one link with its display fields.
func loadEventLink(db *database.DB, eventID, nodeID string) model.EventLink {
	var l model.EventLink
	if err := db.QueryRow(
		`SELECT l.id, l.event_id, l.node_id, l.status, l.initiated_by, l.requested_by, l.can_edit, l.created_at, n.name, n.slug, n.status
		 FROM event_links l JOIN nodes n ON l.node_id = n.id
		 WHERE l.event_id = ? AND l.node_id = ?`,
		eventID, nodeID,
	).Scan(&l.ID, &l.EventID, &l.NodeID, &l.Status, &l.InitiatedBy, &l.RequestedBy, &l.CanEdit, &l.CreatedAt, &l.NodeName, &l.NodeSlug, &l.NodeStatus); err != nil {
		// Every caller has just written or found this row, so a miss here is
		// a failed read rather than an absent link; say so in the log, and
		// answer with what the caller already knows rather than half a row.
		log.Printf("event links: reading back the link of event %s to patch %s: %v", eventID, nodeID, err)
		return model.EventLink{EventID: eventID, NodeID: nodeID}
	}
	return l
}

// eventLinksForViewer loads an event's links: confirmed for everyone,
// pending only for viewers who could act on them (admins of either
// side). Pending links are invisible to the public (docs/adr/032).
func eventLinksForViewer(db *database.DB, user *model.User, eventID, ownerNodeID string) []model.EventLink {
	rows, err := db.Query(
		`SELECT l.id, l.event_id, l.node_id, l.status, l.initiated_by, l.requested_by, l.can_edit, l.created_at, n.name, n.slug, n.status
		 FROM event_links l JOIN nodes n ON l.node_id = n.id
		 WHERE l.event_id = ? AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL
		 ORDER BY l.created_at`,
		eventID,
	)
	if err != nil {
		return []model.EventLink{}
	}
	defer rows.Close()

	links := []model.EventLink{}
	ownerSide := userSpeaksForNode(db, user, ownerNodeID)
	for rows.Next() {
		var l model.EventLink
		if err := rows.Scan(&l.ID, &l.EventID, &l.NodeID, &l.Status, &l.InitiatedBy, &l.RequestedBy, &l.CanEdit, &l.CreatedAt, &l.NodeName, &l.NodeSlug, &l.NodeStatus); err != nil {
			continue
		}
		linkedSide := !ownerSide && userSpeaksForNode(db, user, l.NodeID)
		if l.Status != "confirmed" && !ownerSide && !linkedSide {
			continue
		}
		if l.Status == "confirmed" {
			// requested_by is handshake bookkeeping, not public data.
			l.RequestedBy = ""
		}
		// So are edit rights: who may edit is back-office, stated to the
		// two sides of this link and nobody else.
		if !ownerSide && !linkedSide {
			l.CanEdit = false
		}
		links = append(links, l)
	}
	return links
}

// eventMentions loads an event's cross-quilt mentions (public display).
func eventMentions(db *database.DB, eventID string) []model.EventMention {
	rows, err := db.Query(
		`SELECT id, event_id, host, slug, name FROM event_mentions WHERE event_id = ? ORDER BY created_at`,
		eventID,
	)
	if err != nil {
		return []model.EventMention{}
	}
	defer rows.Close()
	mentions := []model.EventMention{}
	for rows.Next() {
		var m model.EventMention
		if err := rows.Scan(&m.ID, &m.EventID, &m.Host, &m.Slug, &m.Name); err != nil {
			continue
		}
		mentions = append(mentions, m)
	}
	return mentions
}
