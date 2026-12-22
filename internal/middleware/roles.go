package middleware

import (
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// RequireNodeRole returns middleware that checks the authenticated user has one of the
// specified roles for the node identified by {slug} in the URL path.
// Site admins (user.Role == "admin") bypass node role checks.
//
// That bypass is the reach docs/adr/115 decided against: an instance admin's
// standing in a patch is custody, not rank. It is kept for now on purpose
// (issue #286), and because it runs before any handler, internal/handler's
// source inventory cannot see it. cmd/patchwork's
// TestEveryRouteAnInstanceAdminReachesIsDeclared walks the routes instead, so
// a new route mounted behind this middleware has to be declared there.
func RequireNodeRole(db *database.DB, roles ...string) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			user := UserFromContext(r.Context())
			if user == nil {
				http.Error(w, `{"error":"authentication required"}`, http.StatusUnauthorized)
				return
			}

			// Site admin bypasses node role checks, unless suspended.
			if user.ActsAsInstanceAdmin() {
				next.ServeHTTP(w, r)
				return
			}

			slug := r.PathValue("slug")
			if slug == "" {
				http.Error(w, `{"error":"slug required"}`, http.StatusBadRequest)
				return
			}

			// Resolve slug to node ID.
			var nodeID string
			err := db.QueryRow("SELECT id FROM nodes WHERE slug = ? AND status IN ('active','unclaimed') AND removed_at IS NULL", slug).Scan(&nodeID)
			if err != nil {
				http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
				return
			}

			// Check membership role.
			placeholders := make([]string, len(roles))
			args := make([]interface{}, 0, len(roles)+2)
			args = append(args, user.ID, nodeID)
			for i, role := range roles {
				placeholders[i] = "?"
				args = append(args, role)
			}

			var count int
			if err := db.QueryRow(
				fmt.Sprintf("SELECT COUNT(*) FROM memberships WHERE user_id = ? AND node_id = ? AND status = 'active' AND role IN (%s)", strings.Join(placeholders, ",")),
				args...,
			).Scan(&count); err != nil {
				log.Printf("middleware: check node role for user %s on node %s: %v", user.ID, nodeID, err)
				http.Error(w, `{"error":"internal server error"}`, http.StatusInternalServerError)
				return
			}

			if count == 0 {
				http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
				return
			}

			next.ServeHTTP(w, r)
		}
	}
}
