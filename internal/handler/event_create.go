package handler

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/eventsource"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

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
