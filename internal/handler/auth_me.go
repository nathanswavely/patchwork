package handler

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// loadUserLinks populates user.Links from the users.links JSON column.
func loadUserLinks(db *database.DB, user *model.User) {
	var linksJSON string
	if err := db.QueryRow("SELECT COALESCE(links,'[]') FROM users WHERE id = ?", user.ID).Scan(&linksJSON); err != nil {
		log.Printf("auth: read links for %s: %v", user.ID, err)
		linksJSON = "[]"
	}
	user.Links = []model.NodeLink{}
	if err := json.Unmarshal([]byte(linksJSON), &user.Links); err != nil {
		log.Printf("auth: parse links for %s: %v", user.ID, err)
		user.Links = []model.NodeLink{}
	}
	user.Links = readableNodeLinks(user.Links)
}

// loadContactCard populates user.ContactItems with the person's own card
// (docs/adr/083). Only the Me handlers call it: the card is the person's own
// to see in full, and everyone else sees items patch by patch, through
// ListMembers or a profile they share a room with.
func loadContactCard(db *database.DB, user *model.User) {
	items, err := loadMyContactItems(db, user.ID)
	if err != nil {
		return
	}
	user.ContactItems = items
}

// Contact card field limits. Phone is free text on purpose — "+1 717 555
// 0100, Signal only" is a phone field as people actually fill it in.
const (
	maxContactPhone = 60
	maxContactEmail = 254
	maxContactNote  = 200
)

// loadMovedTo populates user.MovedTo from the users.moved_to column
// (docs/adr/090). Session validation does not carry it, so every handler
// that answers with the person's own record reads it here.
func loadMovedTo(db *database.DB, user *model.User) {
	if err := db.QueryRow("SELECT COALESCE(moved_to,'') FROM users WHERE id = ?", user.ID).Scan(&user.MovedTo); err != nil {
		log.Printf("auth: read moved_to for %s: %v", user.ID, err)
	}
}

// loadTrustedPatches fills the per-patch scope of the trusted-contributor
// grant (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-
// calendar.md) — only the patches still unclaimed, because trustedNodesByUser
// filters by status and the instance admin's grant ends when a patch is
// claimed.
// The Me payload is the one place a client learns this reach: memberships
// cannot carry it, since an unclaimed patch admits nobody, and without it a
// person trusted on one patch would be shown no way to speak for it from
// anywhere but that patch's own page.
func loadTrustedPatches(db *database.DB, user *model.User) {
	refs := trustedNodesByUser(db, []string{user.ID})[user.ID]
	user.TrustedPatches = nil
	for _, n := range refs {
		user.TrustedPatches = append(user.TrustedPatches, model.TrustedPatch{ID: n.ID, Slug: n.Slug, Name: n.Name})
	}

	// The grants active patches gave, as their own list (see
	// model.User.PatchTrustedOn for why they are not folded in above).
	user.PatchTrustedOn = nil
	rows, err := db.Query(
		`SELECT n.id, n.slug, n.name
		 FROM node_trusted_contributors ntc JOIN nodes n ON n.id = ntc.node_id
		 WHERE ntc.user_id = ? AND ntc.source = 'patch'
		   AND n.status = 'active' AND n.removed_at IS NULL
		 ORDER BY ntc.granted_at ASC`, user.ID,
	)
	if err != nil {
		return
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var p model.TrustedPatch
		if err := rows.Scan(&p.ID, &p.Slug, &p.Name); err != nil {
			continue
		}
		user.PatchTrustedOn = append(user.PatchTrustedOn, p)
	}
}

// Me handles GET /api/v1/auth/me.
func Me(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		loadUserLinks(db, user)
		loadContactCard(db, user)
		loadMovedTo(db, user)
		loadTrustedPatches(db, user)
		var hide, hideAI, credit int
		if err := db.QueryRow("SELECT hide_amended_linings, hide_ai_work, credit_added_patches FROM users WHERE id = ?", user.ID).Scan(&hide, &hideAI, &credit); err != nil {
			log.Printf("auth: read personal settings for %s: %v", user.ID, err)
		}
		user.HideAmendedLinings = hide == 1
		user.HideAIWork = hideAI == 1
		user.CreditAddedPatches = credit == 1
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(user); err != nil {
			log.Printf("auth: writing user: %v", err)
		}
	}
}

// UpdateMe handles PATCH /api/v1/auth/me — update current user's profile.
func UpdateMe(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		var req struct {
			DisplayName        *string           `json:"display_name"`
			Bio                *string           `json:"bio"`
			Links              *[]model.NodeLink `json:"links"`
			StartOnMyQuilt     *bool             `json:"start_on_my_quilt"`
			HideAmendedLinings *bool             `json:"hide_amended_linings"`
			// Hide patches that declare their work relies on AI from this
			// person's discovery (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md).
			HideAIWork *bool `json:"hide_ai_work"`
			// Name me on the patches I added
			// (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md).
			CreditAddedPatches *bool `json:"credit_added_patches"`
			// MovedTo is the person's own "we've moved" pointer
			// (docs/adr/090). "" clears it.
			MovedTo *string `json:"moved_to"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		// A person's links are hrefs on a public page exactly as a patch's
		// are, and take the same rule (node_links.go): http(s) only, checked
		// before anything in this request is written, so a refused list
		// does not leave the name half saved beside it. Until this they
		// were stored as sent, and `javascript:` on a profile ran for
		// whoever clicked it.
		if req.Links != nil {
			links, msg := normalizeProfileLinks(*req.Links)
			if msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
			req.Links = &links
		}

		// The moved-to pointer (docs/adr/090). Checked here because the
		// public profile renders it as an href, the same reason
		// events.event_url is checked at every write path (docs/adr/079).
		if req.MovedTo != nil {
			moved := strings.TrimSpace(*req.MovedTo)
			if msg := validateMovedTo(moved); msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
			var stored interface{}
			if moved != "" {
				stored = moved
			}
			_, err := db.Exec("UPDATE users SET moved_to = ?, updated_at = ? WHERE id = ?",
				stored, clock.Now(), user.ID)
			if err != nil {
				http.Error(w, `{"error":"failed to update where you moved to"}`, http.StatusInternalServerError)
				return
			}
		}

		if req.DisplayName != nil {
			_, err := db.Exec("UPDATE users SET display_name = ?, updated_at = ? WHERE id = ?",
				*req.DisplayName, clock.Now(), user.ID)
			if err != nil {
				http.Error(w, `{"error":"failed to update display name"}`, http.StatusInternalServerError)
				return
			}
			user.DisplayName = *req.DisplayName
		}

		if req.Bio != nil {
			_, err := db.Exec("UPDATE users SET bio = ?, updated_at = ? WHERE id = ?",
				*req.Bio, clock.Now(), user.ID)
			if err != nil {
				http.Error(w, `{"error":"failed to update bio"}`, http.StatusInternalServerError)
				return
			}
			user.Bio = *req.Bio
		}

		if req.Links != nil {
			lb, _ := json.Marshal(*req.Links)
			_, err := db.Exec("UPDATE users SET links = ?, updated_at = ? WHERE id = ?",
				string(lb), clock.Now(), user.ID)
			if err != nil {
				http.Error(w, `{"error":"failed to update links"}`, http.StatusInternalServerError)
				return
			}
		}
		if req.StartOnMyQuilt != nil {
			_, err := db.Exec("UPDATE users SET start_on_my_quilt = ?, updated_at = ? WHERE id = ?",
				*req.StartOnMyQuilt, clock.Now(), user.ID)
			if err != nil {
				http.Error(w, `{"error":"failed to update landing preference"}`, http.StatusInternalServerError)
				return
			}
			user.StartOnMyQuilt = *req.StartOnMyQuilt
		}

		if req.HideAmendedLinings != nil {
			v := 0
			if *req.HideAmendedLinings {
				v = 1
			}
			_, err := db.Exec("UPDATE users SET hide_amended_linings = ?, updated_at = ? WHERE id = ?",
				v, clock.Now(), user.ID)
			if err != nil {
				http.Error(w, `{"error":"failed to update setting"}`, http.StatusInternalServerError)
				return
			}
		}
		if req.HideAIWork != nil {
			if _, err := db.Exec("UPDATE users SET hide_ai_work = ?, updated_at = ? WHERE id = ?",
				*req.HideAIWork, clock.Now(), user.ID); err != nil {
				http.Error(w, `{"error":"failed to update setting"}`, http.StatusInternalServerError)
				return
			}
		}
		if req.CreditAddedPatches != nil {
			if _, err := db.Exec("UPDATE users SET credit_added_patches = ?, updated_at = ? WHERE id = ?",
				*req.CreditAddedPatches, clock.Now(), user.ID); err != nil {
				http.Error(w, `{"error":"failed to update setting"}`, http.StatusInternalServerError)
				return
			}
		}
		loadUserLinks(db, user)
		loadContactCard(db, user)
		loadMovedTo(db, user)
		var hide, hideAI, credit int
		if err := db.QueryRow("SELECT hide_amended_linings, hide_ai_work, credit_added_patches FROM users WHERE id = ?", user.ID).Scan(&hide, &hideAI, &credit); err != nil {
			log.Printf("auth: read personal settings for %s: %v", user.ID, err)
		}
		user.HideAmendedLinings = hide == 1
		user.HideAIWork = hideAI == 1
		user.CreditAddedPatches = credit == 1

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(user); err != nil {
			log.Printf("auth: writing user: %v", err)
		}
	}
}

// Logout handles POST /api/v1/auth/logout.
func Logout(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(auth.CookieName)
		if err == nil {
			user := middleware.UserFromContext(r.Context())
			if err := auth.DestroySession(db, cookie.Value); err != nil {
				log.Printf("auth: destroy session: %v", err)
			}
			if user != nil {
				auth.LogAuditEvent(db, user.ID, "user.logout", "user", user.ID, "{}", clientIP(r))
			}
		}

		auth.ClearSessionCookie(w)

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok"}); err != nil {
			log.Printf("auth: writing status: %v", err)
		}
	}
}
