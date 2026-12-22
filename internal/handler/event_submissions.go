package handler

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// eventSubmission is a pending event plus enough context to review it.
// It states the suggester's answer to whether the event is a paid one, so a queue
// never reports "unsaid" for a submission that said.
type eventSubmission struct {
	model.Event
	NodeName          string `json:"node_name"`
	NodeSlug          string `json:"node_slug"`
	NodeStatus        string `json:"node_status"`
	SubmitterUsername string `json:"submitter_username"`
	SubmitterDisplay  string `json:"submitter_display_name"`
	// SubmitterStanding is what the review card needs to know before it
	// offers the patch's grant beside Approve
	// (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md,
	// decision 6): "none" is the only answer the offer is made on. Set on a
	// patch's own queue only; the instance admin's queue is unclaimed
	// patches, where the grant is given another way.
	SubmitterStanding string `json:"submitter_standing,omitempty"`
}

// submitterStanding says where a suggester stands on an active patch now,
// which may not be where they stood when they suggested: "member" (they
// joined since, and post directly), "trusted" (they already hold the grant),
// "unavailable" (banned, gone, or the system user a feed posts as), or
// "none".
func submitterStanding(db *database.DB, nodeID, userID string) string {
	if userID == "" || userID == model.SystemUserID || !userExistsUndeleted(db, userID) {
		return "unavailable"
	}
	var status, role string
	_ = db.QueryRow(`SELECT status, role FROM memberships WHERE user_id = ? AND node_id = ?`, userID, nodeID).Scan(&status, &role)
	switch {
	case status == "banned":
		return "unavailable"
	case status == "active" && (role == "member" || role == "admin"):
		return "member"
	}
	var n int
	_ = db.QueryRow(
		`SELECT COUNT(*) FROM node_trusted_contributors WHERE user_id = ? AND node_id = ? AND source = 'patch'`,
		userID, nodeID,
	).Scan(&n)
	if n > 0 {
		return "trusted"
	}
	return "none"
}

var eventSubmissionSelect = `SELECT e.id, e.node_id, e.created_by, e.title, e.description, e.location,
	e.latitude, e.longitude, e.starts_at, e.ends_at, e.recurrence, e.visibility, e.status,
	e.admission, e.created_at, e.updated_at, n.name, n.slug, n.status,
	` + usernameExpr("u") + `, ` + displayNameExpr("u") + `
	FROM events e
	JOIN nodes n ON n.id = e.node_id
	LEFT JOIN users u ON u.id = e.created_by
	WHERE e.status = 'pending_review' AND e.removed_at IS NULL AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`

func scanEventSubmissions(db *database.DB, query string, args ...interface{}) ([]eventSubmission, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []eventSubmission
	for rows.Next() {
		var s eventSubmission
		if err := rows.Scan(&s.ID, &s.NodeID, &s.CreatedBy, &s.Title, &s.Description, &s.Location,
			&s.Latitude, &s.Longitude, &s.StartsAt, &s.EndsAt, &s.Recurrence, &s.Visibility, &s.Status,
			&s.Admission, &s.CreatedAt, &s.UpdatedAt, &s.NodeName, &s.NodeSlug, &s.NodeStatus,
			&s.SubmitterUsername, &s.SubmitterDisplay); err != nil {
			continue
		}
		items = append(items, s)
	}
	if items == nil {
		items = []eventSubmission{}
	}
	return items, nil
}

// ListAdminEventSubmissions handles GET /api/v1/admin/event-submissions.
// The instance admin's queue: pending events on unclaimed patches, whose
// calendars the instance admin holds in trust (docs/adr/026).
func ListAdminEventSubmissions(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		after, limit := parsePaginationParams(r)

		query := eventSubmissionSelect + " AND n.status = 'unclaimed'"
		args := []interface{}{}
		if sortKey, id, ok := decodeCursor(after); after != "" && ok {
			query += " AND " + keysetCondition("e.created_at", "e.id", true)
			args = append(args, sortKey, sortKey, id)
		}
		query += " ORDER BY e.created_at DESC, e.id DESC LIMIT ?"
		args = append(args, limit+1)

		items, err := scanEventSubmissions(db, query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to query event submissions"}`, http.StatusInternalServerError)
			return
		}

		hasMore := len(items) > limit
		if hasMore {
			items = items[:limit]
		}
		resp := map[string]interface{}{"items": items}
		if hasMore && len(items) > 0 {
			last := items[len(items)-1]
			resp["next_cursor"] = encodeCursor(last.CreatedAt, last.ID)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}
}

// ListNodeEventSubmissions handles GET /api/v1/nodes/{slug}/event-submissions.
// A patch admin's queue: pending suggestions to their own patch.
func ListNodeEventSubmissions(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		var nodeID string
		err := db.QueryRow("SELECT id FROM nodes WHERE slug = ? AND status IN ('active','unclaimed') AND removed_at IS NULL", slug).Scan(&nodeID)
		if err != nil {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}
		if !user.ActsAsInstanceAdmin() && !userHasNodeRole(db, user.ID, nodeID, "admin") {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}

		items, err := scanEventSubmissions(db,
			eventSubmissionSelect+" AND e.node_id = ? ORDER BY e.created_at DESC, e.id DESC", nodeID)
		if err != nil {
			http.Error(w, `{"error":"failed to query event submissions"}`, http.StatusInternalServerError)
			return
		}
		for i := range items {
			if items[i].NodeStatus == "active" {
				items[i].SubmitterStanding = submitterStanding(db, nodeID, items[i].CreatedBy)
			}
		}

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]interface{}{"items": items})
	}
}

// ReviewEventSubmission handles PATCH /api/v1/events/{id}/review.
// Review is owed to whoever owns the calendar (docs/adr/026): the
// instance admin for unclaimed patches, the patch's admins for active
// ones. Approval publishes the event — notifications and federation fire
// exactly as if it had just been posted directly.
func ReviewEventSubmission(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		eventID := r.PathValue("id")

		var req struct {
			Action string `json:"action"` // "approve" or "reject"
			Note   string `json:"note"`
			// With an approval on an active patch: also let the suggester
			// post here without review from now on
			// (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md,
			// decision 6). Offered where the cost it waives is being paid.
			GrantTrust bool `json:"grant_trust"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.Action != "approve" && req.Action != "reject" {
			http.Error(w, `{"error":"action must be 'approve' or 'reject'"}`, http.StatusBadRequest)
			return
		}

		var e model.Event
		var nodeStatus, nodeSlug, nodeName string
		err := db.QueryRow(
			`SELECT e.id, e.node_id, e.created_by, e.title, e.visibility, e.status, n.status, n.slug, n.name
			 FROM events e JOIN nodes n ON n.id = e.node_id
			 WHERE e.id = ? AND e.removed_at IS NULL AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`, eventID,
		).Scan(&e.ID, &e.NodeID, &e.CreatedBy, &e.Title, &e.Visibility, &e.Status, &nodeStatus, &nodeSlug, &nodeName)
		if err != nil {
			http.Error(w, `{"error":"event not found"}`, http.StatusNotFound)
			return
		}
		if e.Status != "pending_review" {
			http.Error(w, `{"error":"event is not awaiting review"}`, http.StatusBadRequest)
			return
		}

		// Unclaimed calendars are reviewed by the instance admin alone;
		// active calendars by that patch's admins, never the instance
		// admin (docs/adr/026). The `user.Role` check in the active branch
		// is the reach docs/adr/115 decided against, kept for now on
		// purpose until issue #286 and declared in instance_admin_reach.go.
		// It is not the rule, so do not copy it.
		if nodeStatus == "unclaimed" {
			if user.Role != "admin" {
				http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
				return
			}
		} else {
			if user.Role != "admin" && !userHasNodeRole(db, user.ID, e.NodeID, "admin") {
				http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
				return
			}
		}

		// The grant rides on an approval, on an active patch, from one of
		// that patch's own admins. Checked before anything is written, so a
		// refusal here leaves the suggestion waiting as it was.
		if req.GrantTrust {
			switch {
			case req.Action != "approve":
				writeJSONError(w, http.StatusBadRequest, "grant_trust goes with an approval")
				return
			case nodeStatus != "active":
				writeJSONError(w, http.StatusBadRequest, "on an unclaimed patch the grant is an instance admin's to give")
				return
			case !userHasNodeRole(db, user.ID, e.NodeID, "admin"):
				// The instance admin who reviews here on the reach
				// docs/adr/115 has not yet removed does not also decide
				// who keeps this calendar.
				writeJSONError(w, http.StatusForbidden, "only this patch's admins give its grant")
				return
			}
		}

		trust := ""
		switch req.Action {
		case "approve":
			_, err := db.Exec(
				"UPDATE events SET status = 'active', updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?",
				eventID,
			)
			if err != nil {
				http.Error(w, `{"error":"failed to approve event"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEventJSON(db, user.ID, "event.submission_approved", "event", eventID,
				reachDetail(nil, actingWithoutRole(db, user, e.NodeID)), clientIP(r))

			notify(notifications.Event{
				Type:     notifications.EventSubmissionApproved,
				NodeID:   e.NodeID,
				NodeSlug: nodeSlug,
				NodeName: nodeName,
				ActorID:  user.ID,
				TargetID: e.CreatedBy,
				EntityID: eventID,
				Title:    "Your event was approved: " + e.Title,
				Link:     weblink.Event(eventID),
			})
			// The submitter hears that their event was approved, because
			// that answers something they did. The patch hears nothing:
			// the event itself is a fact about the world (docs/adr/093).

			var full model.Event
			if err := db.QueryRow(
				`SELECT id, node_id, created_by, title, description, location, latitude, longitude, starts_at, ends_at, recurrence, visibility, status, created_at, updated_at
				 FROM events WHERE id = ?`, eventID,
			).Scan(&full.ID, &full.NodeID, &full.CreatedBy, &full.Title, &full.Description, &full.Location, &full.Latitude, &full.Longitude, &full.StartsAt, &full.EndsAt, &full.Recurrence, &full.Visibility, &full.Status, &full.CreatedAt, &full.UpdatedAt); err != nil {
				log.Printf("event submissions: load approved event %s for broadcast: %v", eventID, err)
			} else {
				broadcastEventCreate(db, full, e.NodeID)
			}

			// After the approval, and never able to undo it: a suggester
			// who joined while their event waited is already past needing
			// this, and the answer says so without failing the review.
			if req.GrantTrust {
				trust = string(givePatchTrust(db, user, e.NodeID, e.CreatedBy, clientIP(r)))
			}

		case "reject":
			// A submission that came from a feed must be skip-listed
			// before it is deleted, or the next sync re-inserts it and
			// the same rejection is owed forever (docs/adr/031's skip
			// list, applied to the suggestion path of docs/adr/056).
			var srcID, srcUID *string
			var srcOccurrence string
			if err := db.QueryRow(
				`SELECT source_id, source_uid, source_occurrence FROM events WHERE id = ?`, eventID,
			).Scan(&srcID, &srcUID, &srcOccurrence); err == nil && srcID != nil && srcUID != nil {
				if _, err := db.Exec(
					`INSERT OR IGNORE INTO event_source_skips (source_id, uid, occurrence) VALUES (?, ?, ?)`,
					*srcID, *srcUID, srcOccurrence,
				); err != nil {
					http.Error(w, `{"error":"failed to reject event"}`, http.StatusInternalServerError)
					return
				}
			}
			if _, err := db.Exec("DELETE FROM events WHERE id = ?", eventID); err != nil {
				http.Error(w, `{"error":"failed to reject event"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEventJSON(db, user.ID, "event.submission_rejected", "event", eventID,
				reachDetail(map[string]any{"note": req.Note}, actingWithoutRole(db, user, e.NodeID)), clientIP(r))

			notify(notifications.Event{
				Type:     notifications.EventSubmissionRejected,
				NodeID:   e.NodeID,
				NodeSlug: nodeSlug,
				NodeName: nodeName,
				ActorID:  user.ID,
				TargetID: e.CreatedBy,
				EntityID: eventID,
				Title:    "Your event was declined: " + e.Title,
				Body:     req.Note,
				Link:     weblink.Patch(nodeSlug),
			})
		}

		resp := map[string]string{"status": "ok"}
		if trust != "" {
			resp["trust"] = trust
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}
}
