package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// The What's new page (docs/adr/2026-12-09-a-release-is-news-for-admins-and-a-page-for-everyone-else.md):
// one Markdown document the quilt's stewards write, public, read by whoever
// opens it.
//
// Nothing here notifies anybody, and that is the decision, not an omission:
// docs/adr/076 keeps the bulletin the one broadcast, and a page that rang a
// bell, sent mail or wore an unread dot would be a second. TestWhatsNewTellsNobody
// holds it. The project ships no text for the page, and it names no author:
// docs/adr/023 keeps the admin roster unpublished.

// WhatsNewPage handles GET /api/v1/whats-new: public, no auth. A quilt that
// has written nothing has no such page, so the answer is a 404 and not an
// empty document.
func WhatsNewPage(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		md, updatedAt, _ := settings.GetDetailed(db, settings.KeyWhatsNew)
		md = strings.TrimSpace(md)
		w.Header().Set("Content-Type", "application/json")
		if md == "" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
			return
		}
		resp := map[string]interface{}{
			"markdown":   md,
			"updated_at": updatedAt,
			"ai_use":     nil,
		}
		if v, ok := settings.Get(db, settings.KeyWhatsNewAIUse); ok && validAIUse(v) {
			resp["ai_use"] = v
		}
		_ = json.NewEncoder(w).Encode(resp)
	}
}

// AdminSetWhatsNew handles PUT /api/v1/admin/whats-new: write the whole
// page. ai_use answers whether AI made it, one answer for the document
// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md): writing the page
// for the first time is a create and owes an answer where the quilt requires
// one, and a later save that leaves it out keeps the stored one.
func AdminSetWhatsNew(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		adminUser := middleware.UserFromContext(r.Context())

		var req struct {
			Markdown string  `json:"markdown"`
			AIUse    *string `json:"ai_use"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		md := strings.TrimSpace(req.Markdown)
		if md == "" {
			http.Error(w, `{"error":"text cannot be empty, use remove to clear it"}`, http.StatusBadRequest)
			return
		}
		if len(md) > legalMaxBytes {
			http.Error(w, `{"error":"text is too large"}`, http.StatusBadRequest)
			return
		}

		exists := settings.HasWhatsNew(db)
		answered := req.AIUse != nil && *req.AIUse != ""
		if answered || !exists {
			if msg := checkAIAnswer(db, "ai_use", req.AIUse); msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
		}

		if err := settings.Set(db, settings.KeyWhatsNew, md); err != nil {
			http.Error(w, `{"error":"failed to save"}`, http.StatusInternalServerError)
			return
		}
		if answered {
			if err := settings.Set(db, settings.KeyWhatsNewAIUse, *req.AIUse); err != nil {
				http.Error(w, `{"error":"failed to save"}`, http.StatusInternalServerError)
				return
			}
		} else if !exists {
			// A page written fresh carries no answer left over from one
			// that was removed.
			_ = settings.Unset(db, settings.KeyWhatsNewAIUse)
		}

		auth.LogAuditEvent(db, adminUser.ID, "admin.whats_new_set", "instance", "whats_new", "{}", clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}

// AdminClearWhatsNew handles DELETE /api/v1/admin/whats-new: remove the
// page. The footer link goes with it and the page answers 404 again.
func AdminClearWhatsNew(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		adminUser := middleware.UserFromContext(r.Context())

		if err := settings.Unset(db, settings.KeyWhatsNew); err != nil {
			http.Error(w, `{"error":"failed to remove"}`, http.StatusInternalServerError)
			return
		}
		_ = settings.Unset(db, settings.KeyWhatsNewAIUse)

		auth.LogAuditEvent(db, adminUser.ID, "admin.whats_new_clear", "instance", "whats_new", "{}", clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}
