package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// CreateNotification inserts a notification for the given user.
// This is a helper used by other handlers (report resolution, suspension, etc.).
func CreateNotification(db *database.DB, userID, notifType, title, body, link string) {
	id := auth.NewUUIDv7()
	db.Exec(
		`INSERT INTO notifications (id, user_id, type, title, body, link) VALUES (?, ?, ?, ?, ?, ?)`,
		id, userID, notifType, title, body, link,
	)
}

// The categories the notifications list can be filtered by, and the LIKE
// patterns each covers. A pattern is either a whole type or a prefix.
//
// This was derived from the category name — "proposals" → "proposal.%" — which
// worked only while every category was one prefix with an s on the end.
// Moderation is not: it spans account. and report., and it deliberately leaves
// one account. type out (see below). Deriving it also meant a mistyped
// category matched nothing and returned an empty list, which reads as "you
// have no notifications" rather than "that is not a category". The
// noticeboard shows the trap: its types are notice.*, so the old rule would
// have turned a Noticeboard tab into "noticeboard.%" and shown an empty list
// forever. A tab with no entry here now fails loudly instead.
//
// Moderation covers what a moderator did about you or about something you
// reported. account.email_changed is not here: an admin setting an address
// (docs/adr/072) is account security, not a moderation outcome, and filing it
// under Moderation would tell somebody they had been moderated when they had
// not.
//
// These are browsing filters, not preferences. The account. and report. types
// are absent from the preference registry on purpose — a warning or a
// suspension is not something its recipient may switch off — so this list
// stays separate from notifications.AllCategories() rather than extending it.
var notificationListCategories = map[string][]string{
	"proposals":  {"proposal.%"},
	"governance": {"governance.%"},
	"membership": {"membership.%"},
	"events":     {"event.%"},
	"moderation": {
		"account.warned",
		"account.suspended",
		"account.unsuspended",
		"report.%",
	},
}

func sortedKeys(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// notificationReachable is what a notification must satisfy to be shown or
// counted: it does not point into an archived patch.
//
// Archiving a patch (docs/adr/034) makes every slug route under it answer
// "not found", but the bell kept every line that linked there. A founder
// archived a duplicate of her press and went on being told about its
// election, each line opening onto "Patch not found" and the badge counting
// it (F-033). Hidden rather than deleted, because archive is reversible: a
// restore brings the patch back silently, and its notifications come back
// with it exactly as they were, read or not. That is also why mark-all-read
// leaves them alone.
//
// Matched on the link, because the link is the only thing a notification
// row stores about its object. Every patch-scoped link starts with
// /patches/{slug} (internal/weblink), slugs are [a-z0-9-] so LIKE needs no
// escaping, and an archived patch holds its slug forever (docs/adr/034), so a
// slug never comes to mean a different patch. The '/' and '?' boundaries
// stop an archived "press" from hiding "press-two".
const notificationReachable = `NOT EXISTS (
	SELECT 1 FROM nodes n WHERE n.status = 'archived'
	  AND (notifications.link = '/patches/' || n.slug
	       OR notifications.link LIKE '/patches/' || n.slug || '/%'
	       OR notifications.link LIKE '/patches/' || n.slug || '?%'))`

// ListNotifications handles GET /api/v1/notifications.
func ListNotifications(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		after, limit := parsePaginationParams(r)
		unread := r.URL.Query().Get("unread")

		// node_name is the patch the notification is about, when it is about
		// one, for the line above its title. Nothing else of the patch is
		// sent: the row names its sender and the link does the rest.
		query := `SELECT id, user_id, type, title, body, link, read_at, created_at,
			COALESCE((SELECT name FROM nodes WHERE nodes.id = notifications.node_id), '')
			FROM notifications`
		var conditions []string
		var args []interface{}

		conditions = append(conditions, "user_id = ?")
		args = append(args, user.ID)
		conditions = append(conditions, notificationReachable)

		if unread == "true" {
			conditions = append(conditions, "read_at IS NULL")
		}

		if category := r.URL.Query().Get("category"); category != "" {
			patterns, known := notificationListCategories[category]
			if !known {
				writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("category must be one of %s",
					strings.Join(sortedKeys(notificationListCategories), ", ")))
				return
			}
			var likes []string
			for _, pat := range patterns {
				likes = append(likes, "type LIKE ?")
				args = append(args, pat)
			}
			conditions = append(conditions, "("+strings.Join(likes, " OR ")+")")
		}

		if after != "" {
			conditions = append(conditions, "id < ?")
			args = append(args, after)
		}

		query += " WHERE " + strings.Join(conditions, " AND ")
		query += " ORDER BY id DESC LIMIT ?"
		args = append(args, limit+1)

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to list notifications"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		var notifications []model.Notification
		for rows.Next() {
			var n model.Notification
			if err := rows.Scan(&n.ID, &n.UserID, &n.Type, &n.Title, &n.Body, &n.Link, &n.ReadAt, &n.CreatedAt, &n.NodeName); err != nil {
				continue
			}
			notifications = append(notifications, n)
		}

		var nextCursor string
		if len(notifications) > limit {
			nextCursor = notifications[limit-1].ID
			notifications = notifications[:limit]
		}
		if notifications == nil {
			notifications = []model.Notification{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"items":       notifications,
			"next_cursor": nextCursor,
		})
	}
}

// NotificationCount handles GET /api/v1/notifications/count.
func NotificationCount(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		var count int
		// A badge that cannot be counted shows none, as it always has.
		_ = db.QueryRow("SELECT COUNT(*) FROM notifications WHERE user_id = ? AND read_at IS NULL AND "+notificationReachable, user.ID).Scan(&count)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]int{"unread": count})
	}
}

// MarkNotificationRead handles PATCH /api/v1/notifications/{id}/read.
func MarkNotificationRead(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		notifID := r.PathValue("id")
		if notifID == "" {
			http.Error(w, `{"error":"notification id required"}`, http.StatusBadRequest)
			return
		}

		result, err := db.Exec(
			`UPDATE notifications SET read_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ? AND user_id = ? AND read_at IS NULL`,
			notifID, user.ID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to mark notification read"}`, http.StatusInternalServerError)
			return
		}
		rows, _ := result.RowsAffected()
		if rows == 0 {
			http.Error(w, `{"error":"notification not found or already read"}`, http.StatusNotFound)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}

// MarkAllNotificationsRead handles POST /api/v1/notifications/read-all.
func MarkAllNotificationsRead(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		result, err := db.Exec(
			`UPDATE notifications SET read_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE user_id = ? AND read_at IS NULL AND `+notificationReachable,
			user.ID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to mark all notifications read"}`, http.StatusInternalServerError)
			return
		}
		rows, _ := result.RowsAffected()

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "ok",
			"updated": rows,
		})
	}
}

// DeleteNotification handles DELETE /api/v1/notifications/{id}.
func DeleteNotification(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		notifID := r.PathValue("id")
		if notifID == "" {
			http.Error(w, `{"error":"notification id required"}`, http.StatusBadRequest)
			return
		}

		result, err := db.Exec(
			`DELETE FROM notifications WHERE id = ? AND user_id = ?`,
			notifID, user.ID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to delete notification"}`, http.StatusInternalServerError)
			return
		}
		rows, _ := result.RowsAffected()
		if rows == 0 {
			http.Error(w, `{"error":"notification not found"}`, http.StatusNotFound)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}

// ClearNotifications handles DELETE /api/v1/notifications.
// Deletes all of the requesting user's notifications, read and unread.
func ClearNotifications(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		result, err := db.Exec(`DELETE FROM notifications WHERE user_id = ?`, user.ID)
		if err != nil {
			http.Error(w, `{"error":"failed to clear notifications"}`, http.StatusInternalServerError)
			return
		}
		rows, _ := result.RowsAffected()

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "ok",
			"deleted": rows,
		})
	}
}

// GetNotificationPreferences handles GET /api/v1/notifications/preferences.
// Returns the user's merged preferences grouped by category, plus available channels.
func GetNotificationPreferences(db *database.DB, notifier *notifications.Notifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		channels := notifier.AvailableChannels()
		prefs := notifications.GetUserPreferences(db, user.ID, channels)

		// Group by category for the UI.
		type TypePref struct {
			Type     string          `json:"type"`
			Label    string          `json:"label"`
			Channels map[string]bool `json:"channels"`
			// Whether this person has ever answered for this type, as
			// opposed to sitting on its default. The bulletin's offer shows
			// only until it is answered either way (docs/adr/076).
			Decided bool `json:"decided"`
		}
		type CategoryGroup struct {
			ID          string     `json:"id"`
			Label       string     `json:"label"`
			Description string     `json:"description"`
			Types       []TypePref `json:"types"`
		}

		decided := notifications.DecidedTypes(db, user.ID)

		// Build lookup from flat prefs list.
		prefMap := make(map[string]map[string]bool) // type -> channel -> enabled
		for _, p := range prefs {
			if prefMap[string(p.Type)] == nil {
				prefMap[string(p.Type)] = make(map[string]bool)
			}
			prefMap[string(p.Type)][p.Channel] = p.Enabled
		}

		var groups []CategoryGroup
		for _, cat := range notifications.AllCategories() {
			types := notifications.TypesForCategory(cat.ID)
			var typePrefsList []TypePref
			for _, t := range types {
				meta := notifications.TypeRegistry[t]
				chMap := make(map[string]bool)
				for _, ch := range channels {
					if m, ok := prefMap[string(t)]; ok {
						chMap[ch] = m[ch]
					} else {
						chMap[ch] = notifications.DefaultEnabled(t, ch)
					}
				}
				typePrefsList = append(typePrefsList, TypePref{
					Type:     string(t),
					Label:    meta.Label,
					Channels: chMap,
					Decided:  decided[t],
				})
			}
			groups = append(groups, CategoryGroup{
				ID:          string(cat.ID),
				Label:       cat.Label,
				Description: cat.Description,
				Types:       typePrefsList,
			})
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"channels":   channels,
			"categories": groups,
		})
	}
}

// UpdateNotificationPreferences handles PUT /api/v1/notifications/preferences.
// Body: { "preferences": [{ "type": "proposal.new", "channel": "in_app", "enabled": true }, ...] }
func UpdateNotificationPreferences(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		var body struct {
			Preferences []struct {
				Type    string `json:"type"`
				Channel string `json:"channel"`
				Enabled bool   `json:"enabled"`
			} `json:"preferences"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		for _, p := range body.Preferences {
			notifications.SetUserPreference(db, user.ID, notifications.NotificationType(p.Type), p.Channel, p.Enabled)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}

// GetPatchNotifConfig handles GET /api/v1/nodes/{slug}/notification-config.
func GetPatchNotifConfig(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		var nodeID string
		if err := db.QueryRow(`SELECT id FROM nodes WHERE slug = ? AND removed_at IS NULL`, slug).Scan(&nodeID); err != nil {
			http.Error(w, `{"error":"patch not found"}`, http.StatusNotFound)
			return
		}

		config := notifications.GetPatchNotificationConfig(db, nodeID)

		type CategoryToggle struct {
			ID          string `json:"id"`
			Label       string `json:"label"`
			Description string `json:"description"`
			Enabled     bool   `json:"enabled"`
		}

		// PatchCategories, not AllCategories: the bulletin is not a patch's
		// emission and a patch has no switch over it (docs/adr/076).
		var result []CategoryToggle
		for _, cat := range notifications.PatchCategories() {
			result = append(result, CategoryToggle{
				ID:          string(cat.ID),
				Label:       cat.Label,
				Description: cat.Description,
				Enabled:     config[cat.ID],
			})
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"categories": result})
	}
}

// UpdatePatchNotifConfig handles PUT /api/v1/nodes/{slug}/notification-config.
// Body: { "categories": { "proposals": true, "events": false, ... } }
func UpdatePatchNotifConfig(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		var nodeID string
		if err := db.QueryRow(`SELECT id FROM nodes WHERE slug = ? AND removed_at IS NULL`, slug).Scan(&nodeID); err != nil {
			http.Error(w, `{"error":"patch not found"}`, http.StatusNotFound)
			return
		}

		var body struct {
			Categories map[string]bool `json:"categories"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		for cat, enabled := range body.Categories {
			notifications.SetCategoryEnabled(db, nodeID, notifications.Category(cat), enabled)
		}

		// No check of its own: RequireNodeRole let an instance admin in
		// (docs/adr/115, issue #286), so this is where it is recorded.
		user := middleware.UserFromContext(r.Context())
		auth.LogAuditEventJSON(db, user.ID, "notification_config.updated", "node", nodeID,
			reachDetail(nil, actingWithoutRole(db, user, nodeID)), clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}
