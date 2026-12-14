package handler

// Admin direct creation of unclaimed patches (single and bulk). Split out of
// unclaimed.go to keep each file under the size ceiling.

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// CreateUnclaimedPatch handles POST /api/v1/admin/unclaimed.
// Admin directly creates an unclaimed patch.
func CreateUnclaimedPatch(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		var req struct {
			Name               string           `json:"name"`
			Description        string           `json:"description"`
			Website            string           `json:"website"`
			VerificationDomain string           `json:"verification_domain"`
			Links              []model.NodeLink `json:"links"`
			Address            string           `json:"address"`
			Latitude           *float64         `json:"latitude"`
			Longitude          *float64         `json:"longitude"`
			Tags               []string         `json:"tags"`
			Nonprofit          bool             `json:"nonprofit"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.Name == "" {
			http.Error(w, `{"error":"name is required"}`, http.StatusBadRequest)
			return
		}

		// Website and links render as hrefs (node_links.go).
		var linkMsg string
		if req.Website, linkMsg = normalizeLinkURL(req.Website); linkMsg != "" {
			writeJSONError(w, http.StatusBadRequest, linkMsg)
			return
		}
		if req.Links, linkMsg = normalizeNodeLinks(req.Links); linkMsg != "" {
			writeJSONError(w, http.StatusBadRequest, linkMsg)
			return
		}

		// Explicit domain wins; otherwise derive from the website the admin
		// supplied (shared platforms yield none — docs/adr/030).
		verificationDomain := deriveVerificationDomain(req.Website)
		if req.VerificationDomain != "" {
			d, err := validateExplicitDomain(req.VerificationDomain)
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
			verificationDomain = d
		}

		id := auth.NewUUIDv7()
		slug := uniqueSlug(db, generateSlug(req.Name))

		linksStr := "[]"
		if len(req.Links) > 0 {
			lb, _ := json.Marshal(req.Links)
			linksStr = string(lb)
		}

		apID := ap.NodeAPID(ap.GetDomain(), id)
		now := clock.Now()

		_, err := db.Exec(
			`INSERT INTO nodes (id, owner_id, name, slug, description, latitude, longitude, address, website, links, visibility, membership_policy, status, submitted_by, submission_source, verification_domain, ap_id, created_at, updated_at, follower_permissions, nonprofit)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'public', 'invite_only', 'unclaimed', ?, 'admin', ?, ?, ?, ?, '{}', ?)`,
			id, model.SystemUserID, req.Name, slug, req.Description, req.Latitude, req.Longitude, req.Address, req.Website, linksStr, user.ID, verificationDomain, apID, now, now, req.Nonprofit,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to create unclaimed patch"}`, http.StatusInternalServerError)
			return
		}

		// Assign tags if provided.
		for _, tagName := range req.Tags {
			var tagID string
			err := db.QueryRow("SELECT id FROM tags WHERE name = ?", tagName).Scan(&tagID)
			if err != nil {
				continue
			}
			if _, err := db.Exec("INSERT OR IGNORE INTO node_tags (node_id, tag_id) VALUES (?, ?)", id, tagID); err != nil {
				log.Printf("unclaimed: assign tag %s to node %s: %v", tagID, id, err)
			}
		}

		auth.LogAuditEvent(db, user.ID, "node.create_unclaimed", "node", id, "", r.RemoteAddr)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if err := json.NewEncoder(w).Encode(map[string]string{"id": id, "slug": slug, "name": req.Name, "status": "unclaimed"}); err != nil {
			log.Printf("unclaimed: encode create unclaimed response: %v", err)
		}
	}
}

// BulkCreateUnclaimed handles POST /api/v1/admin/unclaimed/bulk.
func BulkCreateUnclaimed(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		var req struct {
			Nodes []struct {
				Name               string           `json:"name"`
				Description        string           `json:"description"`
				Website            string           `json:"website"`
				VerificationDomain string           `json:"verification_domain"`
				Links              []model.NodeLink `json:"links"`
				Address            string           `json:"address"`
				Latitude           *float64         `json:"latitude"`
				Longitude          *float64         `json:"longitude"`
				Tags               []string         `json:"tags"`
				Nonprofit          bool             `json:"nonprofit"`
			} `json:"nodes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		created := 0
		var errors []string
		now := clock.Now()

		for i, n := range req.Nodes {
			if n.Name == "" {
				errors = append(errors, fmt.Sprintf("item %d: name is required", i))
				continue
			}

			id := auth.NewUUIDv7()
			slug := uniqueSlug(db, generateSlug(n.Name))

			linksStr := "[]"
			if len(n.Links) > 0 {
				lb, _ := json.Marshal(n.Links)
				linksStr = string(lb)
			}

			verificationDomain := deriveVerificationDomain(n.Website)
			if n.VerificationDomain != "" {
				d, err := validateExplicitDomain(n.VerificationDomain)
				if err != nil {
					errors = append(errors, fmt.Sprintf("item %d (%s): %v", i, n.Name, err))
					continue
				}
				verificationDomain = d
			}

			apID := ap.NodeAPID(ap.GetDomain(), id)
			_, err := db.Exec(
				`INSERT INTO nodes (id, owner_id, name, slug, description, latitude, longitude, address, website, links, visibility, membership_policy, status, submitted_by, submission_source, verification_domain, ap_id, created_at, updated_at, follower_permissions, nonprofit)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'public', 'invite_only', 'unclaimed', ?, 'admin', ?, ?, ?, ?, '{}', ?)`,
				id, model.SystemUserID, n.Name, slug, n.Description, n.Latitude, n.Longitude, n.Address, n.Website, linksStr, user.ID, verificationDomain, apID, now, now, n.Nonprofit,
			)
			if err != nil {
				errors = append(errors, fmt.Sprintf("item %d (%s): %v", i, n.Name, err))
				continue
			}

			for _, tagName := range n.Tags {
				var tagID string
				if db.QueryRow("SELECT id FROM tags WHERE name = ?", tagName).Scan(&tagID) == nil {
					if _, err := db.Exec("INSERT OR IGNORE INTO node_tags (node_id, tag_id) VALUES (?, ?)", id, tagID); err != nil {
						log.Printf("unclaimed: assign tag %s to node %s: %v", tagID, id, err)
					}
				}
			}
			created++
		}

		auth.LogAuditEventJSON(db, user.ID, "node.bulk_create_unclaimed", "", "", map[string]any{"created": created}, r.RemoteAddr)

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"created": created,
			"errors":  errors,
		}); err != nil {
			log.Printf("unclaimed: encode bulk create response: %v", err)
		}
	}
}
