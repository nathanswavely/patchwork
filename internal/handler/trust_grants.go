package handler

import (
	"encoding/json"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// The per-patch trusted-contributor grant given or taken back outright by an
// instance admin, with no request behind it. Split out of trust_requests.go
// to keep that file under 800 lines.

// GrantTrustedPatch handles POST /api/v1/admin/users/{id}/trusted-patches —
// the per-patch grant given outright, with no request behind it.
//
// No notification, matching the quilt-wide toggle in UpdateUser, which has
// never sent one either. The two are the same act at two scopes, and one of
// them announcing itself while the other stays quiet would be the kind of
// inconsistency nobody can explain later.
func GrantTrustedPatch(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin := middleware.UserFromContext(r.Context())
		targetID := r.PathValue("id")

		var req struct {
			NodeID string `json:"node_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if !userExistsUndeleted(db, targetID) {
			http.Error(w, `{"error":"user not found"}`, http.StatusNotFound)
			return
		}
		ids, err := unclaimedNodeIDs(db, []string{req.NodeID})
		if err != nil || len(ids) != 1 {
			http.Error(w, `{"error":"a grant may only name an unclaimed patch"}`, http.StatusBadRequest)
			return
		}

		if _, err := db.Exec(
			`INSERT OR IGNORE INTO node_trusted_contributors (user_id, node_id, granted_by, granted_at, source)
			 VALUES (?, ?, ?, ?, 'admin')`,
			targetID, ids[0], admin.ID, trustNow(),
		); err != nil {
			http.Error(w, `{"error":"failed to grant"}`, http.StatusInternalServerError)
			return
		}

		auth.LogAuditEvent(db, admin.ID, "trust.granted", "user", targetID,
			auditJSON(map[string]interface{}{"scope": "patches", "granted": ids, "source": "admin"}), clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}

// RevokeTrustedPatch handles DELETE /api/v1/admin/users/{id}/trusted-patches/{nodeId}.
func RevokeTrustedPatch(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin := middleware.UserFromContext(r.Context())
		targetID := r.PathValue("id")
		nodeID := r.PathValue("nodeId")
		if !userExistsUndeleted(db, targetID) {
			http.Error(w, `{"error":"user not found"}`, http.StatusNotFound)
			return
		}

		// Never a grant an active patch's own admins gave: that one is
		// theirs to take back (patch_trust.go), and an instance admin with
		// no role there does neither (docs/adr/115).
		if _, err := db.Exec(
			`DELETE FROM node_trusted_contributors WHERE user_id = ? AND node_id = ? AND source != 'patch'`, targetID, nodeID,
		); err != nil {
			http.Error(w, `{"error":"failed to revoke"}`, http.StatusInternalServerError)
			return
		}

		auth.LogAuditEvent(db, admin.ID, "trust.revoked", "user", targetID,
			auditJSON(map[string]interface{}{"scope": "patches", "revoked": []string{nodeID}}), clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}
