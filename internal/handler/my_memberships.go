package handler

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// ListMyMemberships handles GET /api/v1/me/nodes.
func ListMyMemberships(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		after, limit := parsePaginationParams(r)

		// contact_items_shared is how many of the caller's own items this
		// patch can read (docs/adr/083). It answers the question this page
		// exists for — what does each patch know about me — without a request
		// per row.
		query := `SELECT m.id, m.user_id, m.node_id, m.role, m.status, m.visible, m.share_contact, m.joined_at, COALESCE(m.patch_name,''), COALESCE(m.title_label,''), m.declines_title,
			` + openRequest("m") + `, m.requested_at,
			n.name, n.slug, n.description, n.visibility, n.membership_policy, n.status,
			(SELECT COUNT(*) FROM contact_item_shares s
				JOIN contact_items ci ON ci.id = s.item_id
				WHERE s.node_id = m.node_id AND ci.user_id = m.user_id)
			FROM memberships m JOIN nodes n ON m.node_id = n.id
			WHERE m.user_id = ? AND m.status IN ('active', 'pending') AND n.status IN ('active','unclaimed')`
		// Not 'invited' (docs/adr/098). Every client counts this list as
		// "my patches", and an invitation is not one; the caller's open
		// invitations are GET /users/me/invitations, read by name.
		args := []interface{}{user.ID}

		// ?status=archived asks the opposite question: which patches am I
		// responsible for that nobody can open.
		//
		// A printmaker archived a duplicate of her press by accident and
		// found out a year later by reading her personal export, because
		// every slug route refuses an archived patch (docs/adr/034) and no
		// list she could reach named one. She was its admin; the product's
		// answer to her was "Patch not found".
		//
		// Its own parameter rather than extra rows in the default list,
		// because every client treats this endpoint as "patches I can open"
		// — the membership store derives the role the whole app gates on
		// from it, and an admin row for a patch that 404s would draw doors
		// all over a patch nobody can reach.
		//
		// Admin rows only. Being carried along on a patch somebody else
		// archived is not a thing to answer for, and restore is an instance
		// admin's act in either case.
		if r.URL.Query().Get("status") == "archived" {
			query = strings.Replace(query,
				"AND m.status IN ('active', 'pending') AND n.status IN ('active','unclaimed')",
				"AND m.status = 'active' AND m.role = 'admin' AND n.status = 'archived' AND n.removed_at IS NULL", 1)
		}

		// ?role=admin,member asks for active standing in those roles only,
		// for a caller that needs a subset (the event form's "patches I can
		// post to") rather than every relationship filtered on the client.
		// Active only, because a pending row's role is what it would become.
		// An unknown role is a 400 rather than a silently empty list.
		if roleParam := r.URL.Query().Get("role"); roleParam != "" {
			var roles []string
			for _, role := range strings.Split(roleParam, ",") {
				role = strings.TrimSpace(role)
				if role != "admin" && role != "member" && role != "follower" {
					http.Error(w, `{"error":"role must be admin, member or follower"}`, http.StatusBadRequest)
					return
				}
				roles = append(roles, role)
			}
			query += " AND m.status = 'active' AND m.role IN (?" + strings.Repeat(",?", len(roles)-1) + ")"
			for _, role := range roles {
				args = append(args, role)
			}
		}

		if after != "" {
			query += " AND m.id > ?"
			args = append(args, after)
		}
		query += " ORDER BY m.id ASC LIMIT ?"
		args = append(args, limit+1)

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to list memberships"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		type membershipResponse struct {
			ID     string `json:"id"`
			UserID string `json:"user_id"`
			NodeID string `json:"node_id"`
			// Omitted for a row that holds no standing (docs/adr/088). A
			// pending request is stored on the membership row and carries
			// role='member' — always, since you cannot request admin and
			// following never goes through pending — so the column says
			// what the row would become, not what it is. Sending it made
			// this endpoint assert a membership that GetNode, the member
			// list, the member count and userHasNodeRole all deny, and
			// every client then had to defend itself against its own
			// server. Absent is the honest answer, and a loud one: a
			// caller reading it gets undefined rather than a wrong role.
			Role   string `json:"role,omitempty"`
			Status string `json:"status"`
			// Requested says this person has an unanswered request to join.
			// Not derivable from status since a follower's request sits on
			// their active follower row
			// (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md): such a
			// row is status 'active', role 'follower', requested true.
			Requested bool `json:"requested"`
			// RequestedAt is when they asked, set only while Requested.
			// joined_at cannot say it for a follower: theirs is the day
			// they followed.
			RequestedAt  string `json:"requested_at,omitempty"`
			Visible      bool   `json:"visible"`
			ShareContact bool   `json:"share_contact"`
			JoinedAt     string `json:"joined_at"`
			// PatchName is the name the caller goes by in this patch, empty
			// when it is their account's.
			PatchName string `json:"patch_name"`
			// Title is the label this patch's admins gave the caller, which
			// the caller may remove (titles.go).
			Title string `json:"title"`
			// TitleDeclined: the caller removed a title here and has not
			// allowed another (allow_title on their membership turns it off).
			TitleDeclined    bool   `json:"title_declined"`
			NodeName         string `json:"node_name"`
			NodeSlug         string `json:"node_slug"`
			NodeDescription  string `json:"node_description"`
			NodeVisibility   string `json:"node_visibility"`
			MembershipPolicy string `json:"membership_policy"`
			// The patch's own status, because whether a member rung exists
			// at all depends on it: an unclaimed patch takes followers only
			// (JoinNode), and a caller who can't see that draws a door that
			// 403s (docs/adr/042).
			NodeStatus string `json:"node_status"`
			// ContactItemsShared counts this caller's items the patch can
			// read. Only ever about the caller's own card.
			ContactItemsShared int `json:"contact_items_shared"`
		}
		var memberships []membershipResponse
		for rows.Next() {
			var m membershipResponse
			var requestedAt sql.NullString
			if err := rows.Scan(&m.ID, &m.UserID, &m.NodeID, &m.Role, &m.Status, &m.Visible, &m.ShareContact, &m.JoinedAt, &m.PatchName, &m.Title, &m.TitleDeclined,
				&m.Requested, &requestedAt, &m.NodeName, &m.NodeSlug, &m.NodeDescription, &m.NodeVisibility, &m.MembershipPolicy,
				&m.NodeStatus, &m.ContactItemsShared); err != nil {
				continue
			}
			// Standing is stated once, here, the way GetNode states it:
			// only an active row has a role.
			if m.Status != "active" {
				m.Role = ""
			}
			if m.Requested {
				// A pending row older than the column falls back to
				// joined_at, which was written at the moment of asking.
				m.RequestedAt = m.JoinedAt
				if requestedAt.Valid {
					m.RequestedAt = requestedAt.String
				}
			}
			memberships = append(memberships, m)
		}

		var nextCursor string
		if len(memberships) > limit {
			nextCursor = memberships[limit-1].ID
			memberships = memberships[:limit]
		}
		if memberships == nil {
			memberships = []membershipResponse{}
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"items":       memberships,
			"next_cursor": nextCursor,
		}); err != nil {
			log.Printf("my patches: writing the list for user %s: %v", user.ID, err)
		}
	}
}
