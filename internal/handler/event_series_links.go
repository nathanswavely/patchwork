package handler

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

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

// A repeating event keeps its co-hosts
// (docs/adr/2026-12-22-a-repeating-event-keeps-its-co-hosts.md).
//
// The handshake is docs/adr/032's, asked once for every date: the owner's
// side names a co-host on the series, the co-host's admins confirm, and
// the confirmed arrangement is worn by each upcoming date as an ordinary
// event link (internal/eventsource/series_links.go). Only the owner's side
// asks; a patch that wants onto somebody else's repeating event still asks
// per date. Nothing here changes the rule or the template, which stay with
// seriesEditable: a co-host's edit rights are rights over single dates.

// speaksForSeriesSide reports whether a user may act for a patch in a
// series' co-host handshake: an admin of an active patch, and on an
// unclaimed one whoever holds its calendar in trust, the instance admin
// or a trusted contributor the grant reaches (docs/adr/057).
//
// Narrower than userSpeaksForNode on purpose. That helper lets an instance
// admin speak for a patch with admins of its own, a reach docs/adr/115
// decided against and instance_admin_reach.go says not to copy.
func speaksForSeriesSide(db *database.DB, user *model.User, nodeID string) bool {
	if user == nil {
		return false
	}
	var status string
	if err := db.QueryRow(`SELECT status FROM nodes WHERE id = ? AND removed_at IS NULL`, nodeID).Scan(&status); err != nil {
		return false
	}
	switch status {
	case "active":
		return userHasNodeRole(db, user.ID, nodeID, "admin")
	case "unclaimed":
		return user.ActsAsInstanceAdmin() || userTrustedOn(db, user, nodeID)
	}
	return false
}

// seriesLinkPayload is one co-host of a series as its two sides read it.
type seriesLinkPayload struct {
	ID         string `json:"id"`
	SeriesID   string `json:"series_id"`
	NodeID     string `json:"node_id"`
	NodeName   string `json:"node_name"`
	NodeSlug   string `json:"node_slug"`
	NodeStatus string `json:"node_status"`
	Status     string `json:"status"`
	CanEdit    bool   `json:"can_edit"`
	CreatedAt  string `json:"created_at"`
	// ViewerSide is which side of this link the caller speaks for:
	// "owner", "linked" or "both".
	ViewerSide string `json:"viewer_side"`
}

const seriesNotFound = `{"error":"repeating event not found"}`

// seriesCoHostNeedsPublic is the refusal for naming a co-host on a series
// that is not public. Co-hosting is for public events (docs/adr/2026-10-19-
// co-hosts-read-as-equals-and-the-owner-can-share-the-pen.md).
const seriesCoHostNeedsPublic = "only a public repeating event can have co-hosts"

// loadSeriesLinks reads a series' co-hosts as this viewer may see them:
// all of them for the owner's side, and for anyone else only the rows of
// patches they speak for.
func loadSeriesLinks(db *database.DB, user *model.User, s *eventsource.Series, ownerSide bool) ([]seriesLinkPayload, error) {
	rows, err := db.Query(
		`SELECT l.id, l.node_id, n.name, n.slug, n.status, l.status, l.can_edit, l.created_at
		 FROM event_series_links l JOIN nodes n ON n.id = l.node_id
		 WHERE l.series_id = ? AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL
		 ORDER BY l.created_at`, s.ID)
	if err != nil {
		return nil, err
	}
	var all []seriesLinkPayload
	for rows.Next() {
		l := seriesLinkPayload{SeriesID: s.ID}
		if err := rows.Scan(&l.ID, &l.NodeID, &l.NodeName, &l.NodeSlug, &l.NodeStatus, &l.Status, &l.CanEdit, &l.CreatedAt); err != nil {
			_ = rows.Close()
			return nil, err
		}
		all = append(all, l)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	out := []seriesLinkPayload{}
	for _, l := range all {
		linkedSide := speaksForSeriesSide(db, user, l.NodeID)
		switch {
		case ownerSide && linkedSide:
			l.ViewerSide = "both"
		case ownerSide:
			l.ViewerSide = "owner"
		case linkedSide:
			l.ViewerSide = "linked"
		default:
			continue
		}
		out = append(out, l)
	}
	return out, nil
}

func loadSeriesLink(db *database.DB, user *model.User, s *eventsource.Series, nodeID string) seriesLinkPayload {
	links, err := loadSeriesLinks(db, user, s, speaksForSeriesSide(db, user, s.NodeID))
	if err != nil {
		log.Printf("series links: reading back the co-host %s of series %s: %v", nodeID, s.ID, err)
	}
	for _, l := range links {
		if l.NodeID == nodeID {
			return l
		}
	}
	return seriesLinkPayload{SeriesID: s.ID, NodeID: nodeID}
}

// nextSeriesDate is the soonest upcoming date still following a series,
// which is where a notification about the series lands. Empty when none.
func nextSeriesDate(db *database.DB, seriesID string) string {
	ids, err := eventsource.UpcomingSeriesDates(db, seriesID, time.Now())
	if err != nil || len(ids) == 0 {
		return ""
	}
	return ids[0]
}

// notifySeriesSide tells one patch's admins something about a series'
// co-hosts, landing on the series' next date.
func notifySeriesSide(db *database.DB, t notifications.NotificationType, nodeID, actorID, seriesID, title string) {
	eventID := nextSeriesDate(db, seriesID)
	if eventID == "" {
		return
	}
	var slug, name string
	if err := db.QueryRow(`SELECT slug, name FROM nodes WHERE id = ?`, nodeID).Scan(&slug, &name); err != nil {
		return
	}
	notify(notifications.Event{
		Type:     t,
		NodeID:   nodeID,
		NodeSlug: slug,
		NodeName: name,
		ActorID:  actorID,
		EntityID: eventID,
		Title:    title,
		Link:     weblink.Event(eventID),
	})
}

// announceSeriesCoHost federates a confirmed co-host the way creating a
// series federates: the next date only, as an Announce from the co-host's
// actor (docs/adr/032), and only for a public series.
func announceSeriesCoHost(db *database.DB, s *eventsource.Series, nodeID string) {
	eventID := nextSeriesDate(db, s.ID)
	if eventID == "" || s.Visibility != "public" {
		return
	}
	go func() {
		domain := ap.GetDomain()
		eventAPID := ap.EventAPID(domain, eventID)
		if err := ap.BroadcastToFollowers(db, "node", nodeID, map[string]interface{}{
			"@context": ap.Context,
			"type":     "Announce",
			"id":       eventAPID + "/announce/" + nodeID,
			"actor":    ap.NodeAPID(domain, nodeID),
			"object":   eventAPID,
		}); err != nil {
			log.Printf("event series: announcing event %s for node %s: %v", eventID, nodeID, err)
		}
	}()
}

// seriesForLinks loads the series a link route names, for a signed-in
// caller. Who may do what with it is each handler's question.
func seriesForLinks(w http.ResponseWriter, r *http.Request, db *database.DB) (*eventsource.Series, *model.User, bool) {
	user := middleware.UserFromContext(r.Context())
	s, err := eventsource.LoadSeries(db, r.PathValue("id"), settings.EffectiveTimezone(db))
	if err != nil || user == nil {
		http.Error(w, seriesNotFound, http.StatusNotFound)
		return nil, nil, false
	}
	return s, user, true
}

// ListEventSeriesLinks handles GET /api/v1/event-series/{id}/links: the
// co-hosts of a repeating event, for the owner's side, and for a co-host's
// side its own row. A caller who speaks for neither is answered with an
// empty list, not a 404: the event page asks this for any signed-in admin
// looking at a date, an empty answer tells them nothing a date's own
// "Hosted by" line does not, and an error code would put a red line in the
// console under a page that is working.
func ListEventSeriesLinks(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, user, ok := seriesForLinks(w, r, db)
		if !ok {
			return
		}
		ownerSide := speaksForSeriesSide(db, user, s.NodeID)
		links, err := loadSeriesLinks(db, user, s, ownerSide)
		if err != nil {
			http.Error(w, `{"error":"failed to load co-hosts"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"links": links})
	}
}

// CreateEventSeriesLink handles POST /api/v1/event-series/{id}/links.
// Body: {"target": "<slug or this quilt's patch URL>", "can_edit": false}.
//
// The owner's side asks a patch to co-host every date. The co-host's
// admins confirm once; a caller who speaks for both sides confirms by
// asking. A patch on another quilt is a mention, which is made per date.
func CreateEventSeriesLink(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, user, ok := seriesForLinks(w, r, db)
		if !ok {
			return
		}
		if !speaksForSeriesSide(db, user, s.NodeID) {
			http.Error(w, seriesNotFound, http.StatusNotFound)
			return
		}
		var req struct {
			Target  string `json:"target"`
			CanEdit bool   `json:"can_edit"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Target) == "" {
			http.Error(w, `{"error":"target is required"}`, http.StatusBadRequest)
			return
		}
		if s.Visibility != "public" {
			writeJSONError(w, http.StatusConflict, seriesCoHostNeedsPublic)
			return
		}
		targetNodeID, remoteHost, _ := linkTargetNode(db, cfg, req.Target)
		if remoteHost != "" {
			writeJSONError(w, http.StatusBadRequest, "a patch on another quilt is mentioned on one date at a time")
			return
		}
		if targetNodeID == "" {
			http.Error(w, `{"error":"patch not found"}`, http.StatusNotFound)
			return
		}
		if targetNodeID == s.NodeID {
			http.Error(w, `{"error":"an event is already on its own patch"}`, http.StatusBadRequest)
			return
		}
		now := time.Now()
		if ids, err := eventsource.UpcomingSeriesDates(db, s.ID, now); err != nil || len(ids) == 0 {
			writeJSONError(w, http.StatusConflict, "this repeating event has no upcoming dates")
			return
		}

		status := "pending"
		if speaksForSeriesSide(db, user, targetNodeID) {
			status = "confirmed"
		}
		tx, err := db.Begin()
		if err != nil {
			http.Error(w, `{"error":"failed to add co-host"}`, http.StatusInternalServerError)
			return
		}
		defer func() { _ = tx.Rollback() }()
		if status == "confirmed" {
			_, err = tx.Exec(
				`INSERT INTO event_series_links (id, series_id, node_id, status, requested_by, can_edit, confirmed_at)
				 VALUES (?, ?, ?, 'confirmed', ?, ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))`,
				auth.NewUUIDv7(), s.ID, targetNodeID, user.ID, req.CanEdit)
		} else {
			_, err = tx.Exec(
				`INSERT INTO event_series_links (id, series_id, node_id, status, requested_by, can_edit)
				 VALUES (?, ?, ?, 'pending', ?, ?)`,
				auth.NewUUIDv7(), s.ID, targetNodeID, user.ID, req.CanEdit)
		}
		if err != nil {
			http.Error(w, `{"error":"that patch is already a co-host, or has been asked"}`, http.StatusConflict)
			return
		}
		if status == "confirmed" {
			err = eventsource.WearSeriesLink(tx, s.ID, targetNodeID, now)
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			http.Error(w, `{"error":"failed to add co-host"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "event_series.link_request", "event_series", s.ID,
			reachDetail(map[string]any{"node_id": targetNodeID, "can_edit": req.CanEdit, "status": status},
				actingWithoutRoleOrGrant(db, user, s.NodeID) || (status == "confirmed" && actingWithoutRoleOrGrant(db, user, targetNodeID))), clientIP(r))

		if status == "confirmed" {
			announceSeriesCoHost(db, s, targetNodeID)
		} else {
			t := notifications.EventLinkRequested
			if nodeIsUnclaimed(db, targetNodeID) {
				t = notifications.AdminEventLinkRequest
			}
			notifySeriesSide(db, t, targetNodeID, user.ID, s.ID, "Co-host request for every date: "+s.Title)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(loadSeriesLink(db, user, s, targetNodeID))
	}
}

// seriesLinkRow reads the stored state of one co-host of a series.
func seriesLinkRow(db *database.DB, seriesID, nodeID string) (status string, found bool) {
	err := db.QueryRow(`SELECT status FROM event_series_links WHERE series_id = ? AND node_id = ?`, seriesID, nodeID).Scan(&status)
	return status, err == nil
}

// ConfirmEventSeriesLink handles
// POST /api/v1/event-series/{id}/links/{nodeId}/confirm: the co-host's
// admins say yes once, and every upcoming date wears it. One yes covers
// the dates the series has not made yet; stepping off is DELETE.
func ConfirmEventSeriesLink(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, user, ok := seriesForLinks(w, r, db)
		if !ok {
			return
		}
		nodeID := r.PathValue("nodeId")
		status, found := seriesLinkRow(db, s.ID, nodeID)
		if !found || !speaksForSeriesSide(db, user, nodeID) {
			http.Error(w, seriesNotFound, http.StatusNotFound)
			return
		}
		if status != "pending" {
			http.Error(w, `{"error":"already confirmed"}`, http.StatusConflict)
			return
		}
		tx, err := db.Begin()
		if err != nil {
			http.Error(w, `{"error":"failed to confirm"}`, http.StatusInternalServerError)
			return
		}
		defer func() { _ = tx.Rollback() }()
		_, err = tx.Exec(
			`UPDATE event_series_links SET status = 'confirmed', confirmed_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			 WHERE series_id = ? AND node_id = ? AND status = 'pending'`, s.ID, nodeID)
		if err == nil {
			err = eventsource.WearSeriesLink(tx, s.ID, nodeID, time.Now())
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			http.Error(w, `{"error":"failed to confirm"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "event_series.link_confirm", "event_series", s.ID,
			reachDetail(map[string]any{"node_id": nodeID}, actingWithoutRoleOrGrant(db, user, nodeID)), clientIP(r))
		notifySeriesSide(db, notifications.EventLinkConfirmed, s.NodeID, user.ID, s.ID, "Co-host confirmed for every date: "+s.Title)
		announceSeriesCoHost(db, s, nodeID)

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(loadSeriesLink(db, user, s, nodeID))
	}
}

// SetEventSeriesLinkEditRights handles
// PATCH /api/v1/event-series/{id}/links/{nodeId}. Body: {"can_edit": bool}.
// The owner's side grants and takes back, as on one event, and the change
// reaches every upcoming date. The rights are over single dates: nothing a
// co-host holds lets them change the rule.
func SetEventSeriesLinkEditRights(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, user, ok := seriesForLinks(w, r, db)
		if !ok {
			return
		}
		nodeID := r.PathValue("nodeId")
		if _, found := seriesLinkRow(db, s.ID, nodeID); !found || !speaksForSeriesSide(db, user, s.NodeID) {
			http.Error(w, seriesNotFound, http.StatusNotFound)
			return
		}
		var req struct {
			CanEdit *bool `json:"can_edit"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.CanEdit == nil {
			http.Error(w, `{"error":"can_edit is required"}`, http.StatusBadRequest)
			return
		}
		if *req.CanEdit && s.Visibility != "public" {
			writeJSONError(w, http.StatusConflict, coHostEditNeedsPublic)
			return
		}
		tx, err := db.Begin()
		if err != nil {
			http.Error(w, `{"error":"failed to change edit rights"}`, http.StatusInternalServerError)
			return
		}
		defer func() { _ = tx.Rollback() }()
		_, err = tx.Exec(`UPDATE event_series_links SET can_edit = ? WHERE series_id = ? AND node_id = ?`, *req.CanEdit, s.ID, nodeID)
		if err == nil {
			err = eventsource.SetSeriesLinkEditRights(tx, s.ID, nodeID, *req.CanEdit, time.Now())
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			http.Error(w, `{"error":"failed to change edit rights"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "event_series.link_edit_rights", "event_series", s.ID,
			reachDetail(map[string]any{"node_id": nodeID, "can_edit": *req.CanEdit},
				actingWithoutRoleOrGrant(db, user, s.NodeID)), clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(loadSeriesLink(db, user, s, nodeID))
	}
}

// RemoveEventSeriesLink handles
// DELETE /api/v1/event-series/{id}/links/{nodeId}. Either side ends it, as
// on one event: the co-host comes off every upcoming date and off the
// dates the series has yet to make. Dates that already happened keep the
// co-host, because they did co-host them. The other side's admins are told
// once, and only when the arrangement had been confirmed; taking back or
// declining a request tells nobody.
func RemoveEventSeriesLink(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, user, ok := seriesForLinks(w, r, db)
		if !ok {
			return
		}
		nodeID := r.PathValue("nodeId")
		status, found := seriesLinkRow(db, s.ID, nodeID)
		ownerSide := speaksForSeriesSide(db, user, s.NodeID)
		linkedSide := speaksForSeriesSide(db, user, nodeID)
		if !found || (!ownerSide && !linkedSide) {
			http.Error(w, seriesNotFound, http.StatusNotFound)
			return
		}
		tx, err := db.Begin()
		if err != nil {
			http.Error(w, `{"error":"failed to remove co-host"}`, http.StatusInternalServerError)
			return
		}
		defer func() { _ = tx.Rollback() }()
		_, err = tx.Exec(`DELETE FROM event_series_links WHERE series_id = ? AND node_id = ?`, s.ID, nodeID)
		if err == nil && status == "confirmed" {
			err = eventsource.DropSeriesLink(tx, s.ID, nodeID, time.Now())
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			http.Error(w, `{"error":"failed to remove co-host"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "event_series.link_remove", "event_series", s.ID,
			reachDetail(map[string]any{"node_id": nodeID},
				actingWithoutRoleOrGrant(db, user, s.NodeID) && actingWithoutRoleOrGrant(db, user, nodeID)), clientIP(r))

		if status == "confirmed" && ownerSide != linkedSide {
			other := nodeID
			if linkedSide {
				other = s.NodeID
			}
			notifySeriesSide(db, notifications.EventSeriesLinkChanged, other, user.ID, s.ID, "Co-hosting ended for every date: "+s.Title)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}

// notifySeriesCoHostsOfChange tells each confirmed co-host's admins, once,
// that the owner changed the later dates of a repeating event they are on.
// The co-hosts carried over to the new rule without being asked again, so
// this is how they learn there is something to step off if it no longer
// suits them.
func notifySeriesCoHostsOfChange(db *database.DB, actorID, seriesID, title string) {
	rows, err := db.Query(`SELECT node_id FROM event_series_links WHERE series_id = ? AND status = 'confirmed'`, seriesID)
	if err != nil {
		return
	}
	var nodeIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			nodeIDs = append(nodeIDs, id)
		}
	}
	_ = rows.Close()
	for _, id := range nodeIDs {
		notifySeriesSide(db, notifications.EventSeriesLinkChanged, id, actorID, seriesID, "Dates changed: "+title)
	}
}
