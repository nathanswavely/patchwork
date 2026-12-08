package handler

import (
	"encoding/json"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// A person's own notification setting for one patch (issue #557). The rule
// itself lives in internal/notifications/patch_levels.go; these are the three
// doors to it.
//
// It belongs to anyone with an active relationship to the patch, a follower
// included, because a follower is who most wants to quiet one. Somebody with
// no relationship gets a 404, the same answer as a patch that does not exist:
// there is nothing of theirs here to set, and a private patch is not this
// route's to confirm.
//
// Setting it writes no audit-log line. It is the person's own preference
// about their own bell, like a block.

// relatedNodeID resolves a slug to the patch's id for a caller who holds an
// active row there, in any role.
func relatedNodeID(db *database.DB, slug, userID string) (string, bool) {
	var nodeID string
	err := db.QueryRow(
		`SELECT n.id FROM nodes n
		   JOIN memberships m ON m.node_id = n.id
		  WHERE n.slug = ? AND n.removed_at IS NULL
		    AND m.user_id = ? AND m.status = 'active'`,
		slug, userID,
	).Scan(&nodeID)
	return nodeID, err == nil
}

// GetPatchNotificationLevel handles GET /api/v1/nodes/{slug}/notification-level.
func GetPatchNotificationLevel(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := relatedNodeID(db, r.PathValue("slug"), user.ID)
		if !ok {
			http.Error(w, `{"error":"patch not found"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"level": string(notifications.GetPatchLevel(db, user.ID, nodeID)),
		})
	}
}

// UpdatePatchNotificationLevel handles PUT /api/v1/nodes/{slug}/notification-level.
// Body: {"level": "everything" | "important" | "nothing"}.
func UpdatePatchNotificationLevel(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := relatedNodeID(db, r.PathValue("slug"), user.ID)
		if !ok {
			http.Error(w, `{"error":"patch not found"}`, http.StatusNotFound)
			return
		}
		var body struct {
			Level string `json:"level"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if !notifications.ValidPatchLevel(body.Level) {
			http.Error(w, `{"error":"level must be everything, important or nothing"}`, http.StatusBadRequest)
			return
		}
		if err := notifications.SetPatchLevel(db, user.ID, nodeID, notifications.PatchLevel(body.Level)); err != nil {
			http.Error(w, `{"error":"could not save"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"level": body.Level})
	}
}

// ListMyPatchNotificationLevels handles
// GET /api/v1/users/me/patch-notification-levels: the patches the caller has
// quieted, by name. Whole and unpaged, like the block list: it is one
// person's own short list.
//
// Only patches they still hold an active row in. A row for a patch somebody
// has left is kept, so coming back finds it as quiet as they left it, but it
// is not listed while there is nothing there to hear.
func ListMyPatchNotificationLevels(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		type item struct {
			NodeID   string `json:"node_id"`
			NodeSlug string `json:"node_slug"`
			NodeName string `json:"node_name"`
			Level    string `json:"level"`
		}
		items := []item{}
		rows, err := db.Query(
			`SELECT n.id, n.slug, n.name, l.level
			   FROM patch_notification_levels l
			   JOIN nodes n ON n.id = l.node_id AND n.removed_at IS NULL
			   JOIN memberships m ON m.node_id = n.id AND m.user_id = l.user_id AND m.status = 'active'
			  WHERE l.user_id = ?
			  ORDER BY n.name COLLATE NOCASE, n.id`,
			user.ID,
		)
		if err == nil {
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var it item
				if rows.Scan(&it.NodeID, &it.NodeSlug, &it.NodeName, &it.Level) == nil {
					items = append(items, it)
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"items": items})
	}
}
