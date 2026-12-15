package handler

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// profileMembership is one visible membership on a public profile.
type profileMembership struct {
	NodeID   string `json:"node_id"`
	NodeSlug string `json:"node_slug"`
	NodeName string `json:"node_name"`
	Role     string `json:"role"`
	JoinedAt string `json:"joined_at"`
	// Title is a label the patch's admins gave this member (titles.go). It
	// rides on a membership this list already decided to show, so a hidden
	// membership shows no title.
	Title string `json:"title,omitempty"`
}

// GetUserProfile handles GET /api/v1/users/{username} — the public profile.
// Identity fields plus visible member/admin memberships in public patches.
// Follower relationships and hidden memberships never appear here, for any
// viewer (docs/adr/006).
//
// A deleted account is a 404 here even though its row is still present
// (docs/adr/086). The tombstone exists to keep the community's record whole,
// not to keep serving a page about somebody who left.
//
// One part does depend on who is looking: the shared contact items
// (docs/adr/083). A visitor sees exactly the items this person shares into a
// patch the visitor is also an active member or admin of — which is what they
// could already have read by walking into that room, so the profile is a
// window onto that audience and never a wider one. The page never says which
// patch an item came through: the granting membership may be private or
// hidden, and citing it would disclose what docs/adr/006 keeps off this page.
//
// Because the response now varies by caller it carries Vary: Cookie. Under
// multi-quilt CORS the public GET answers Access-Control-Allow-Origin: *, so
// a browser sends no credentials cross-origin and a remote quilt receives the
// anonymous view — a shared item never appears in a merged view even for
// someone in the room, which docs/adr/083 records as intended.
func GetUserProfile(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		username := r.PathValue("username")
		viewer := middleware.UserFromContext(r.Context())

		var (
			u         model.User
			linksJSON string
		)
		err := db.QueryRow(
			`SELECT id, username, display_name, bio, avatar_url, COALESCE(links,'[]'), COALESCE(moved_to,''), created_at
			 FROM users WHERE username = ? AND suspended_at IS NULL AND deleted_at IS NULL AND id != ?`,
			username, model.SystemUserID,
		).Scan(&u.ID, &u.Username, &u.DisplayName, &u.Bio, &u.AvatarURL, &linksJSON, &u.MovedTo, &u.CreatedAt)
		if err != nil {
			http.Error(w, `{"error":"user not found"}`, http.StatusNotFound)
			return
		}

		links := []model.NodeLink{}
		if linksJSON != "" {
			if err := json.Unmarshal([]byte(linksJSON), &links); err != nil {
				log.Printf("users: parse links for %s: %v", u.ID, err)
			}
		}
		// Rows written before profile links were checked may hold any
		// scheme. They never reach a response, as for a patch.
		links = readableNodeLinks(links)

		rows, err := db.Query(
			`SELECT m.node_id, n.slug, n.name, m.role, m.joined_at, COALESCE(m.title_label,'')
			 FROM memberships m JOIN nodes n ON m.node_id = n.id
			 WHERE m.user_id = ? AND m.status = 'active' AND m.visible = 1
			   AND m.role IN ('member', 'admin')
			   AND n.visibility = 'public' AND n.status = 'active' AND n.removed_at IS NULL
			 ORDER BY CASE m.role WHEN 'admin' THEN 0 ELSE 1 END, n.name`,
			u.ID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to load profile"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		memberships := []profileMembership{}
		for rows.Next() {
			var m profileMembership
			if err := rows.Scan(&m.NodeID, &m.NodeSlug, &m.NodeName, &m.Role, &m.JoinedAt, &m.Title); err != nil {
				continue
			}
			memberships = append(memberships, m)
		}

		contact := []model.ContactItem{}
		if viewer != nil {
			contact = sharedContactItemsFor(db, u.ID, viewer.ID)
		}

		// The body differs by caller, so no shared cache may reuse it.
		w.Header().Set("Vary", "Cookie")
		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]interface{}{
			"id":           u.ID,
			"username":     u.Username,
			"display_name": u.DisplayName,
			"bio":          u.Bio,
			"avatar_url":   u.AvatarURL,
			"links":        links,
			// Where this person says they have gone (docs/adr/090). Public,
			// like the rest of the profile: a pointer nobody can read is not
			// a pointer.
			"moved_to":    u.MovedTo,
			"created_at":  u.CreatedAt,
			"memberships": memberships,
			"contact":     contact,
			// Whether the signed-in viewer has blocked this person; false for
			// an anonymous reader (docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md).
			"blocked_by_viewer": viewer != nil && viewerHasBlocked(db, viewer.ID, u.ID),
			// What this person brought to the quilt, when they asked to be
			// named for it (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md,
			// decision 4). Always an array; a list and never a count.
			"added_patches": addedPatches(db, u.ID),
		})
	}
}

// UpdateMyMembership handles PATCH /api/v1/users/me/memberships/{nodeId}
// — what a member owns on their own membership, never patch admins:
// `visible`, the one membership-visibility switch (docs/adr/006), and
// `patch_name`, the name they go by in that patch
// (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md). A
// `title` may be sent only as "": the holder removes a label an admin gave
// them and never writes one (titles.go). Removing sticks: the admins cannot
// give another until the holder sends `allow_title: true`.
// Either or both may be sent; a field left out is left alone. Contact sharing
// moved off this endpoint with docs/adr/083: it is per item and per patch
// now, at PUT /api/v1/nodes/{slug}/contact-shares.
func UpdateMyMembership(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID := r.PathValue("nodeId")

		var req struct {
			Visible   *bool   `json:"visible"`
			PatchName *string `json:"patch_name"`
			Title     *string `json:"title"`
			// AllowTitle true lets the patch's admins give a title again
			// after the holder removed one. Only true means anything.
			AllowTitle *bool `json:"allow_title"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || (req.Visible == nil && req.PatchName == nil && req.Title == nil && req.AllowTitle == nil) {
			http.Error(w, `{"error":"body must include visible: true|false, patch_name, title or allow_title"}`, http.StatusBadRequest)
			return
		}
		if req.AllowTitle != nil && !*req.AllowTitle {
			http.Error(w, `{"error":"allow_title can only be true: to refuse a title, remove yours by sending it empty"}`, http.StatusBadRequest)
			return
		}
		if req.AllowTitle != nil && req.Title != nil {
			http.Error(w, `{"error":"send either an empty title, which removes yours, or allow_title, not both"}`, http.StatusBadRequest)
			return
		}
		if req.Title != nil && strings.TrimSpace(*req.Title) != "" {
			http.Error(w, `{"error":"a title is given by a patch's admins: you can remove yours, not set it"}`, http.StatusForbidden)
			return
		}

		var (
			memID, role, status, patchName string
			visible                        bool
		)
		if err := db.QueryRow(
			"SELECT id, role, status, visible, COALESCE(patch_name,'') FROM memberships WHERE user_id = ? AND node_id = ?",
			user.ID, nodeID,
		).Scan(&memID, &role, &status, &visible, &patchName); err != nil {
			http.Error(w, `{"error":"membership not found"}`, http.StatusNotFound)
			return
		}

		// Everything is checked before anything is written, so a refused
		// name does not leave the switch half moved.
		newName := patchName
		if req.PatchName != nil {
			name, err := normalizePatchName(*req.PatchName)
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
			if name != "" {
				// A name is for somebody named in the room: an active
				// member or admin. A follower is an observer, and a
				// request or an invitation is not a membership yet.
				if status != "active" || (role != "member" && role != "admin") {
					http.Error(w, `{"error":"only a member of a patch goes by a name in it"}`, http.StatusConflict)
					return
				}
				switch patchNameTaken(db, nodeID, user.ID, name) {
				case patchNameIsThePatchs:
					http.Error(w, `{"error":"that is the patch's own name, so a member cannot go by it"}`, http.StatusConflict)
					return
				case patchNameIsSomeones:
					http.Error(w, `{"error":"someone else in this patch already goes by that name"}`, http.StatusConflict)
					return
				}
			}
			newName = name
		}

		if req.Visible != nil {
			visible = *req.Visible
			if _, err := db.Exec("UPDATE memberships SET visible = ? WHERE id = ?", visible, memID); err != nil {
				http.Error(w, `{"error":"failed to update visibility"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEvent(db, user.ID, "membership.visibility", "membership", memID, "{}", clientIP(r))
		}
		if req.PatchName != nil && newName != patchName {
			if _, err := db.Exec("UPDATE memberships SET patch_name = NULLIF(?, '') WHERE id = ?", newName, memID); err != nil {
				http.Error(w, `{"error":"failed to update the name"}`, http.StatusInternalServerError)
				return
			}
			patchName = newName
			// The log says a name changed and not what to: instance admins
			// read it, and the name belongs to the room.
			auth.LogAuditEvent(db, user.ID, "membership.patch_name", "membership", memID, "{}", clientIP(r))
		}

		// Removing is also refusing the next one: without that an admin
		// could put a label back on somebody's profile as often as they took
		// it off. It is recorded on a row that can hold a title at all, and
		// whether or not one was there: this handler never reads the title
		// to decide anything (TestNoHandlerBranchesOnATitle).
		holdsStanding := status == "active" && (role == "member" || role == "admin")
		if req.Title != nil {
			if _, err := db.Exec("UPDATE memberships SET title_label = NULL, declines_title = ? WHERE id = ?", holdsStanding, memID); err != nil {
				http.Error(w, `{"error":"failed to remove the title"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEvent(db, user.ID, "membership.title_removed", "membership", memID, "{}", clientIP(r))
		}
		if req.AllowTitle != nil {
			if _, err := db.Exec("UPDATE memberships SET declines_title = 0 WHERE id = ?", memID); err != nil {
				http.Error(w, `{"error":"failed to allow a title"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEvent(db, user.ID, "membership.title_allowed", "membership", memID, "{}", clientIP(r))
		}
		var title string
		var declined bool
		err := db.QueryRow("SELECT COALESCE(title_label,''), declines_title FROM memberships WHERE id = ?", memID).Scan(&title, &declined)
		if err != nil {
			http.Error(w, `{"error":"failed to read the membership"}`, http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]interface{}{
			"node_id":    nodeID,
			"visible":    visible,
			"patch_name": patchName,
			"title":      title,
			// Whether the caller removed a title and has not allowed another.
			"title_declined": declined,
		})
	}
}
