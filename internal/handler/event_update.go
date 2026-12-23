package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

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

		// The cancelled mark. Whoever edits this event through the direct
		// door or as a co-host with edit rights may make it or take it
		// back; a suggester whose edit would re-enter review may not, and
		// neither may anyone on an event still waiting in the queue.
		cancelClause, cancelMarks, msg := patchedCancelled(req)
		if msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}
		if cancelClause != "" && !direct && !coHost {
			writeJSONError(w, http.StatusForbidden, "insufficient permissions")
			return
		}
		if cancelClause != "" && eventStatus != "active" {
			writeJSONError(w, http.StatusConflict, "only a published event can be marked cancelled")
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

		if cancelClause != "" {
			setClauses = append(setClauses, cancelClause)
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
		if cancelClause != "" {
			action := "event.uncancel"
			if cancelMarks {
				action = "event.cancel"
			}
			auth.LogAuditEventJSON(db, user.ID, action, "event", eventID,
				reachDetail(nil, without), clientIP(r))
		}

		var e model.Event
		if err := db.QueryRow(
			`SELECT e.id, e.node_id, e.created_by, e.title, e.description, e.location, e.latitude, e.longitude, e.starts_at, e.ends_at, `+eventZoneSQL+` AS timezone, e.recurrence, e.visibility, COALESCE(e.image_url,''), COALESCE(e.image_alt,''), e.ai_use, e.image_ai, COALESCE(e.event_url,''), e.admission, e.cancelled_at, e.status, e.created_at, e.updated_at
			 FROM events e JOIN nodes n ON e.node_id = n.id WHERE e.id = ?`, settings.EffectiveTimezone(db), eventID,
		).Scan(&e.ID, &e.NodeID, &e.CreatedBy, &e.Title, &e.Description, &e.Location, &e.Latitude, &e.Longitude, &e.StartsAt, &e.EndsAt, &e.Timezone, &e.Recurrence, &e.Visibility, &e.ImageURL, &e.ImageAlt, &e.AIUse, &e.ImageAI, &e.EventURL, &e.Admission, &e.CancelledAt, &e.Status, &e.CreatedAt, &e.UpdatedAt); err != nil {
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
