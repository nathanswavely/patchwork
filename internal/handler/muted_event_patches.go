package handler

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// Muting a patch's events
// (docs/adr/2026-12-17-a-reader-can-mute-a-patchs-events-in-the-events-list.md).
//
// A mute is the reader's, like a block: one row saying whose list changes.
// It is read in exactly one place, the whole-quilt Events list
// (GET /api/v1/events with no scope=my and no patch named), through
// mutedEventPatchesSQL. My Quilt, the patch's own page and events room, an
// event's page, the feeds, the embed, the map, the quilt and federation do
// not read it.
//
// Making or lifting a mute writes NO audit-log line and tells nobody, for
// the reason a block does not: instance admins read that log, and the
// choice is private to the person who made it.

// mutedEventPatchesSQL is the condition the whole-quilt Events list adds for
// a signed-in viewer: leave out the events of every patch they muted. It
// answers "" for an anonymous viewer. Done in SQL because the list is paged,
// and a filter in the browser would only ever find its own page.
func mutedEventPatchesSQL(alias string, viewer *model.User) (string, []interface{}) {
	if viewer == nil {
		return "", nil
	}
	return `NOT EXISTS (SELECT 1 FROM muted_event_patches mep
		WHERE mep.user_id = ? AND mep.node_id = ` + alias + `.node_id)`, []interface{}{viewer.ID}
}

// viewerMutedEvents reports whether the viewer muted this patch's events;
// it is what GET /api/v1/nodes/{slug} answers as viewer_muted_events.
func viewerMutedEvents(db *database.DB, viewerID, nodeID string) bool {
	if viewerID == "" || nodeID == "" {
		return false
	}
	var one int
	return db.QueryRow(`SELECT 1 FROM muted_event_patches WHERE user_id = ? AND node_id = ?`,
		viewerID, nodeID).Scan(&one) == nil
}

// mutedPatch is one row of the caller's own mute list.
type mutedPatch struct {
	NodeID  string `json:"node_id"`
	Slug    string `json:"slug"`
	Name    string `json:"name"`
	MutedAt string `json:"muted_at"`
}

// ListMyMutedPatches handles GET /api/v1/users/me/muted-patches: the patches
// whose events the caller muted, newest first.
//
// Not paged, on purpose, like the block list: it is one person's own list,
// and the Events page shows all of it so every mute can be lifted where it
// takes effect. A page boundary would hide the rest of a list whose whole
// job is to be complete.
func ListMyMutedPatches(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		rows, err := db.Query(`SELECT m.node_id, n.slug, n.name, m.created_at
			FROM muted_event_patches m JOIN nodes n ON n.id = m.node_id
			WHERE m.user_id = ?
			ORDER BY m.created_at DESC, m.node_id DESC`, user.ID)
		if err != nil {
			http.Error(w, `{"error":"failed to list muted patches"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()
		items := []mutedPatch{}
		for rows.Next() {
			var p mutedPatch
			if err := rows.Scan(&p.NodeID, &p.Slug, &p.Name, &p.MutedAt); err != nil {
				continue
			}
			items = append(items, p)
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{"items": items}); err != nil {
			log.Printf("muted patches: writing the list: %v", err)
		}
	}
}

// MutePatchEvents handles PUT /api/v1/users/me/muted-patches/{nodeId}.
// Idempotent: muting twice keeps the first muted_at. A patch that does not
// exist, or is archived or removed, is a 404: its events are on no list.
func MutePatchEvents(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID := r.PathValue("nodeId")
		var one int
		if err := db.QueryRow(
			`SELECT 1 FROM nodes WHERE id = ? AND status IN ('active','unclaimed') AND removed_at IS NULL`,
			nodeID,
		).Scan(&one); err != nil {
			http.Error(w, `{"error":"patch not found"}`, http.StatusNotFound)
			return
		}
		if _, err := db.Exec(
			`INSERT OR IGNORE INTO muted_event_patches (user_id, node_id) VALUES (?, ?)`,
			user.ID, nodeID,
		); err != nil {
			http.Error(w, `{"error":"failed to mute"}`, http.StatusInternalServerError)
			return
		}
		// No audit-log line: see the note at the top of this file.
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "muted"}); err != nil {
			log.Printf("muted patches: writing the answer: %v", err)
		}
	}
}

// UnmutePatchEvents handles DELETE /api/v1/users/me/muted-patches/{nodeId}.
// Idempotent: lifting a mute that is not there is the same 200, and so is
// lifting one on a patch that has since gone.
func UnmutePatchEvents(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		if _, err := db.Exec(
			`DELETE FROM muted_event_patches WHERE user_id = ? AND node_id = ?`,
			user.ID, r.PathValue("nodeId"),
		); err != nil {
			http.Error(w, `{"error":"failed to unmute"}`, http.StatusInternalServerError)
			return
		}
		// No audit-log line: see the note at the top of this file.
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "unmuted"}); err != nil {
			log.Printf("muted patches: writing the answer: %v", err)
		}
	}
}
