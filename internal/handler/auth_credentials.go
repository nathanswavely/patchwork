package handler

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// ListCredentials handles GET /api/v1/auth/credentials.
func ListCredentials(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		rows, err := db.Query(
			`SELECT id, user_id, name, created_at FROM credentials WHERE user_id = ? ORDER BY created_at`,
			user.ID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to list credentials"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		type credResponse struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			CreatedAt string `json:"created_at"`
		}
		var creds []credResponse
		for rows.Next() {
			var c credResponse
			var userID string
			if err := rows.Scan(&c.ID, &userID, &c.Name, &c.CreatedAt); err != nil {
				continue
			}
			creds = append(creds, c)
		}
		if creds == nil {
			creds = []credResponse{}
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(creds); err != nil {
			log.Printf("auth: writing credential list: %v", err)
		}
	}
}

// RenameCredential handles PATCH /api/v1/auth/credentials/{id}. Passkeys are
// only distinguishable by their names, so someone who enrolled several before
// naming was possible needs a way to tell them apart after the fact.
func RenameCredential(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		credID := r.PathValue("id")
		if credID == "" {
			http.Error(w, `{"error":"credential id required"}`, http.StatusBadRequest)
			return
		}

		var req struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		name := auth.SanitizeCredentialName(req.Name)

		// Scoped by user_id: a credential id is not a capability to rename
		// someone else's passkey.
		result, err := db.Exec(
			`UPDATE credentials SET name = ? WHERE id = ? AND user_id = ?`,
			name, credID, user.ID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to rename credential"}`, http.StatusInternalServerError)
			return
		}
		if rows, _ := result.RowsAffected(); rows == 0 {
			http.Error(w, `{"error":"credential not found"}`, http.StatusNotFound)
			return
		}

		auth.LogAuditEvent(db, user.ID, "credential.rename", "credential", credID, "{}", clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"id": credID, "name": name}); err != nil {
			log.Printf("auth: writing credential rename: %v", err)
		}
	}
}

// DeleteCredential handles DELETE /api/v1/auth/credentials/{id}.
func DeleteCredential(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !recentOrSteppedUp(db, r) {
			middleware.WriteSudoRequired(db, w, r)
			return
		}
		user := middleware.UserFromContext(r.Context())
		credID := r.PathValue("id")
		if credID == "" {
			http.Error(w, `{"error":"credential id required"}`, http.StatusBadRequest)
			return
		}

		result, err := db.Exec(
			`DELETE FROM credentials WHERE id = ? AND user_id = ?`,
			credID, user.ID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to delete credential"}`, http.StatusInternalServerError)
			return
		}
		rows, _ := result.RowsAffected()
		if rows == 0 {
			http.Error(w, `{"error":"credential not found"}`, http.StatusNotFound)
			return
		}

		// Revoking a passkey is how someone responds to a device being lost or
		// stolen, so cut every other live session with it — removing the
		// credential alone would leave any session it created still valid.
		// The requesting session survives: the person doing this is present
		// and authenticated, and signing them out mid-flow helps no one.
		if cookie, err := r.Cookie(auth.CookieName); err == nil {
			if err := auth.DestroyOtherUserSessions(db, user.ID, cookie.Value); err != nil {
				log.Printf("auth: revoke other sessions for %s: %v", user.ID, err)
			}
		}

		auth.LogAuditEvent(db, user.ID, "credential.revoke", "credential", credID, "{}", clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok"}); err != nil {
			log.Printf("auth: writing status: %v", err)
		}
	}
}
