package handler

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// adminUserRow is a user as the admin screen reads them: the row itself plus
// the listings they hold a per-patch trusted-contributor grant on. Embedded
// rather than copied field by field, so a column added to model.User reaches
// this screen without anybody remembering to add it here too.
type adminUserRow struct {
	model.User
	TrustedNodes []trustNodeRef `json:"trusted_nodes"`
}

// ListUsers handles GET /api/v1/admin/users.
//
// Tombstones are not listed (docs/adr/086). A deleted account is not an
// account to administer: there is nobody to suspend, promote, or write to,
// and every control this screen offers would act on an empty row. The row
// itself lives on so the community's record does.
//
// Neither is the sentinel that owns unclaimed patches (model.SystemUserID).
// Nobody signs in as it, so an email, a role, trust or a suspension would
// each be a control on nobody.
func ListUsers(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		after, limit := parsePaginationParams(r)
		search := r.URL.Query().Get("search")

		query := `SELECT ` + adminUserColumns + ` FROM users`
		conditions := []string{"deleted_at IS NULL", "id != ?"}
		args := []interface{}{model.SystemUserID}

		if search != "" {
			conditions = append(conditions, "(username LIKE ? OR display_name LIKE ? OR email LIKE ?)")
			s := "%" + search + "%"
			args = append(args, s, s, s)
		}
		if after != "" {
			conditions = append(conditions, "id > ?")
			args = append(args, after)
		}

		query += " WHERE " + strings.Join(conditions, " AND ")
		query += " ORDER BY id ASC LIMIT ?"
		args = append(args, limit+1)

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to list users"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		var users []model.User
		for rows.Next() {
			u, err := scanAdminUser(rows)
			if err != nil {
				continue
			}
			users = append(users, u)
		}

		var nextCursor string
		if len(users) > limit {
			nextCursor = users[limit-1].ID
			users = users[:limit]
		}
		if users == nil {
			users = []model.User{}
		}

		// The per-patch half of the trusted-contributor grant
		// (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar.md).
		// The quilt-wide flag is a column on the row above; a per-patch grant
		// is rows in its own table, and this screen is where both are given
		// and taken away — so the listing has to carry both or the admin can
		// only see half of what they granted.
		ids := make([]string, 0, len(users))
		for _, u := range users {
			ids = append(ids, u.ID)
		}
		grants := trustedNodesByUser(db, ids)
		items := make([]adminUserRow, 0, len(users))
		for _, u := range users {
			row := adminUserRow{User: u, TrustedNodes: grants[u.ID]}
			if row.TrustedNodes == nil {
				row.TrustedNodes = []trustNodeRef{}
			}
			items = append(items, row)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"items":       items,
			"next_cursor": nextCursor,
		})
	}
}

// adminUserColumns is the row the admin screens read, in the order
// scanAdminUser takes it.
const adminUserColumns = `id, email, username, display_name, bio, avatar_url, role, trusted_contributor, suspended_at, created_at, updated_at`

func scanAdminUser(row interface{ Scan(...any) error }) (model.User, error) {
	var u model.User
	var email *string
	if err := row.Scan(&u.ID, &email, &u.Username, &u.DisplayName, &u.Bio, &u.AvatarURL, &u.Role, &u.TrustedContributor, &u.SuspendedAt, &u.CreatedAt, &u.UpdatedAt); err != nil {
		return u, err
	}
	if email != nil {
		u.Email = *email
	}
	return u, nil
}

// GetAdminUser handles GET /api/v1/admin/users/by-username/{username}: one
// account as the admin screens read it, the same row ListUsers lists
// (docs/adr/2026-12-03-an-account-is-administered-on-its-profile.md).
//
// It exists because an account is administered on its profile page, and the
// public profile cannot carry what an admin acts on. GetUserProfile sends no
// email, role or trust, and must not start to. It also 404s for a suspended
// person, which is exactly the person an admin has to be able to open: this
// read answers for them, so the page that suspended somebody can still lift
// the suspension. By username because that is what the profile's URL holds,
// and for a suspended account the public read never hands over an id.
//
// A tombstone and the system user are a 404 here as they are absent from the
// list, and for the same reasons.
func GetAdminUser(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := scanAdminUser(db.QueryRow(
			`SELECT `+adminUserColumns+` FROM users WHERE username = ? AND deleted_at IS NULL AND id != ?`,
			r.PathValue("username"), model.SystemUserID,
		))
		if err != nil {
			http.Error(w, `{"error":"user not found"}`, http.StatusNotFound)
			return
		}
		row := adminUserRow{User: u, TrustedNodes: trustedNodesByUser(db, []string{u.ID})[u.ID]}
		if row.TrustedNodes == nil {
			row.TrustedNodes = []trustNodeRef{}
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(row); err != nil {
			log.Printf("admin: write user %s: %v", u.ID, err)
		}
	}
}

// UpdateUser handles PATCH /api/v1/admin/users/{id}.
func UpdateUser(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		adminUser := middleware.UserFromContext(r.Context())
		targetID := r.PathValue("id")
		if targetID == "" {
			http.Error(w, `{"error":"user id required"}`, http.StatusBadRequest)
			return
		}

		var req struct {
			Role        *string `json:"role"`
			SuspendedAt *string `json:"suspended_at"`
			// The trusted-contributor grant (docs/adr/026): given and
			// revoked explicitly here, never earned automatically.
			TrustedContributor *bool `json:"trusted_contributor"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		var setClauses []string
		var args []interface{}

		if req.Role != nil {
			if *req.Role != "member" && *req.Role != "admin" {
				http.Error(w, `{"error":"role must be member or admin"}`, http.StatusBadRequest)
				return
			}
			// Promotion to instance admin is one of the three step-up actions
			// (docs/adr/017): it hands someone the wipe button, so it needs a
			// fresh assertion rather than whatever cookie is lying around.
			// Demotion does not — taking privilege away is not the dangerous
			// direction, and requiring ceremony to revoke an account you have
			// just lost trust in is the wrong tradeoff.
			if *req.Role == "admin" && !middleware.SudoSatisfied(db, r) {
				var currentRole string
				if err := db.QueryRow("SELECT role FROM users WHERE id = ?", targetID).Scan(&currentRole); err != nil && err != sql.ErrNoRows {
					http.Error(w, `{"error":"failed to update user"}`, http.StatusInternalServerError)
					return
				}
				if currentRole != "admin" {
					middleware.WriteSudoRequired(db, w, r)
					return
				}
			}
			setClauses = append(setClauses, "role = ?")
			args = append(args, *req.Role)
		}

		if req.TrustedContributor != nil {
			setClauses = append(setClauses, "trusted_contributor = ?")
			args = append(args, *req.TrustedContributor)
		}

		if req.SuspendedAt != nil {
			if *req.SuspendedAt == "" {
				// Unsuspend: set to null.
				setClauses = append(setClauses, "suspended_at = NULL")
			} else {
				// Suspend: set to now.
				setClauses = append(setClauses, "suspended_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')")
			}
		}

		if len(setClauses) == 0 {
			http.Error(w, `{"error":"no valid fields to update"}`, http.StatusBadRequest)
			return
		}

		setClauses = append(setClauses, "updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')")
		args = append(args, targetID)

		tx, err := db.Begin()
		if err != nil {
			http.Error(w, `{"error":"failed to update user"}`, http.StatusInternalServerError)
			return
		}
		defer func() { _ = tx.Rollback() }()

		var currentRole string
		var currentSuspended, currentDeleted sql.NullString
		if err := tx.QueryRow("SELECT role, suspended_at, deleted_at FROM users WHERE id = ?", targetID).Scan(&currentRole, &currentSuspended, &currentDeleted); err != nil {
			if err == sql.ErrNoRows {
				http.Error(w, `{"error":"user not found"}`, http.StatusNotFound)
				return
			}
			http.Error(w, `{"error":"failed to update user"}`, http.StatusInternalServerError)
			return
		}

		// Protect against zero-admin lockout: refuse to demote or suspend the
		// last active (non-suspended, non-deleted) instance admin.
		isActiveAdmin := currentRole == "admin" && !currentSuspended.Valid && !currentDeleted.Valid
		demoting := req.Role != nil && *req.Role != "admin"
		suspending := req.SuspendedAt != nil && *req.SuspendedAt != ""
		if isActiveAdmin && (demoting || suspending) {
			var otherAdmins int
			if err := tx.QueryRow(
				"SELECT COUNT(*) FROM users WHERE role = 'admin' AND id != ? AND suspended_at IS NULL AND deleted_at IS NULL",
				targetID,
			).Scan(&otherAdmins); err != nil {
				http.Error(w, `{"error":"failed to update user"}`, http.StatusInternalServerError)
				return
			}
			if otherAdmins == 0 {
				if demoting {
					http.Error(w, `{"error":"cannot demote the last admin"}`, http.StatusConflict)
				} else {
					http.Error(w, `{"error":"cannot remove the last admin"}`, http.StatusConflict)
				}
				return
			}
		}

		result, err := tx.Exec(
			fmt.Sprintf("UPDATE users SET %s WHERE id = ?", strings.Join(setClauses, ", ")),
			args...,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to update user"}`, http.StatusInternalServerError)
			return
		}
		rows, _ := result.RowsAffected()
		if rows == 0 {
			http.Error(w, `{"error":"user not found"}`, http.StatusNotFound)
			return
		}
		if err := tx.Commit(); err != nil {
			http.Error(w, `{"error":"failed to update user"}`, http.StatusInternalServerError)
			return
		}

		auth.LogAuditEvent(db, adminUser.ID, "admin.user_update", "user", targetID, "{}", clientIP(r))

		// Send notification if suspended/unsuspended.
		if req.SuspendedAt != nil {
			if *req.SuspendedAt == "" {
				CreateNotification(db, targetID, "account.unsuspended", "Account Restored",
					"Your account suspension has been lifted.", "/settings")
			} else {
				// Revoke live sessions so the suspension takes effect now
				// rather than whenever their cookie happens to expire.
				if err := auth.DestroyUserSessions(db, targetID); err != nil {
					log.Printf("admin: revoke sessions for suspended user %s: %v", targetID, err)
				}
				CreateNotification(db, targetID, "account.suspended", "Account Suspended",
					"Your account has been suspended due to a policy violation.", "/settings")
			}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}

// auditEntryWithUser is an audit log entry enriched with user display info.
type auditEntryWithUser struct {
	model.AuditEntry
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

// AuditLogActions handles GET /api/v1/admin/audit-log/actions: every action
// the log holds, with how many entries each has, so the page's filter offers
// what is there rather than a list written by hand. The hand-written one
// offered 12 of some 200 actions, one of which ("auth.login") was never
// written by anything.
func AuditLogActions(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := db.Query(`SELECT action, COUNT(*) FROM audit_log GROUP BY action ORDER BY action`)
		if err != nil {
			http.Error(w, `{"error":"failed to list audit actions"}`, http.StatusInternalServerError)
			return
		}
		defer func() { _ = rows.Close() }()
		type actionCount struct {
			Action string `json:"action"`
			Count  int    `json:"count"`
		}
		actions := []actionCount{}
		for rows.Next() {
			var a actionCount
			if rows.Scan(&a.Action, &a.Count) == nil {
				actions = append(actions, a)
			}
		}
		writeJSONStatus(w, http.StatusOK, map[string]interface{}{"actions": actions})
	}
}

// AuditLog handles GET /api/v1/admin/audit-log.
func AuditLog(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		after, limit := parsePaginationParams(r)
		action := r.URL.Query().Get("action")
		// action_prefix narrows to one area ("membership.", "node.claim"),
		// because an area is usually the question: "what happened to
		// memberships this week", not one exact verb.
		actionPrefix := r.URL.Query().Get("action_prefix")
		entityType := r.URL.Query().Get("entity_type")
		entityID := r.URL.Query().Get("entity_id")
		userID := r.URL.Query().Get("user_id")
		// username is the filter a person can type. A tombstone keeps its
		// username (docs/adr/086), so a deleted account's history still
		// answers to it.
		username := strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("username")), "@")
		// created_at is a full timestamp compared as text, so a bare date
		// sorts before every entry on the day it names: a `to` of 2026-10-19
		// dropped all of Oct 19. Widened the way ListEvents widens its bounds,
		// except that `from` carries the fraction every created_at has: 'Z'
		// sorts after '.', so a bare T00:00:00Z drops the day's first entry.
		from := dayBound(r.URL.Query().Get("from"), "T00:00:00.000Z")
		to := dayBound(r.URL.Query().Get("to"), "T23:59:59Z")

		query := `SELECT a.id, a.user_id, a.action, a.entity_type, a.entity_id, a.metadata, a.ip_address, a.created_at,
			` + usernameExpr("u") + ` AS username, ` + displayNameExpr("u") + ` AS display_name
			FROM audit_log a LEFT JOIN users u ON a.user_id = u.id`
		var conditions []string
		var args []interface{}

		if action != "" {
			conditions = append(conditions, "a.action = ?")
			args = append(args, action)
		}
		if actionPrefix != "" {
			conditions = append(conditions, "a.action LIKE ?"+likeEscape)
			args = append(args, strings.TrimPrefix(containsPattern(actionPrefix), "%"))
		}
		if entityType != "" {
			conditions = append(conditions, "a.entity_type = ?")
			args = append(args, entityType)
		}
		if entityID != "" {
			conditions = append(conditions, "a.entity_id = ?")
			args = append(args, entityID)
		}
		if username != "" {
			conditions = append(conditions, "a.user_id IN (SELECT id FROM users WHERE username = ? COLLATE NOCASE)")
			args = append(args, username)
		}
		if userID != "" {
			conditions = append(conditions, "a.user_id = ?")
			args = append(args, userID)
		}
		if from != "" {
			conditions = append(conditions, "a.created_at >= ?")
			args = append(args, from)
		}
		if to != "" {
			conditions = append(conditions, "a.created_at <= ?")
			args = append(args, to)
		}
		if after != "" {
			conditions = append(conditions, "a.id < ?")
			args = append(args, after)
		}

		if len(conditions) > 0 {
			query += " WHERE " + strings.Join(conditions, " AND ")
		}
		query += " ORDER BY a.id DESC LIMIT ?"
		args = append(args, limit+1)

		dbRows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to list audit log"}`, http.StatusInternalServerError)
			return
		}
		defer dbRows.Close()

		var entries []auditEntryWithUser
		for dbRows.Next() {
			var e auditEntryWithUser
			var uid *string
			if err := dbRows.Scan(&e.ID, &uid, &e.Action, &e.EntityType, &e.EntityID, &e.Metadata, &e.IPAddress, &e.CreatedAt, &e.Username, &e.DisplayName); err != nil {
				continue
			}
			if uid != nil {
				e.UserID = *uid
			}
			entries = append(entries, e)
		}

		var nextCursor string
		if len(entries) > limit {
			nextCursor = entries[limit-1].ID
			entries = entries[:limit]
		}
		if entries == nil {
			entries = []auditEntryWithUser{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"items":       entries,
			"next_cursor": nextCursor,
		})
	}
}
