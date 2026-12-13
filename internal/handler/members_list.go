package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// activeRoomRole is the caller's role in the patch's room, "admin" or
// "member", and "" for anyone outside it: a follower, a pending or banned
// row, no row at all. A read that fails is an error and not "outside", so a
// member is never handed the public view of their own patch by a fault.
func activeRoomRole(db *database.DB, userID, nodeID string) (string, error) {
	var role string
	err := db.QueryRow(
		"SELECT role FROM memberships WHERE user_id = ? AND node_id = ? AND status = 'active' AND role IN ('member','admin')",
		userID, nodeID,
	).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return role, err
}

// ListMembers handles GET /api/v1/nodes/{slug}/members.
func ListMembers(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		after, limit := parsePaginationParams(r)

		// Default to active members only. Allow ?status=pending for node admins.
		statusFilter := r.URL.Query().Get("status")
		if statusFilter == "" {
			statusFilter = "active"
		}

		// viewerOf: this whole handler is a read, and an admin previewing
		// their patch as a visitor gets the roster a visitor gets
		// (see view_as_visitor.go).
		user := viewerOf(r)

		// The patch's own admins hold every management verb here, and the
		// one surface that is theirs alone: who has been invited and has not
		// answered (docs/adr/098). Not an instance admin with no role in the
		// patch — the room rule of docs/adr/081.
		patchAdmin := user != nil && userHasNodeRole(db, user.ID, nodeID, "admin")

		// Only allow pending/banned status filter for node admins or site
		// admins. Anything else — 'invited', 'left', a typo — lists as
		// active: an invited row is served under its own key below, to the
		// patch's admins only, and never as a page of members wearing the
		// role they would have.
		switch statusFilter {
		case "pending", "banned":
			if user == nil || (!user.ActsAsInstanceAdmin() && !patchAdmin) {
				// Non-admins just see active members.
				statusFilter = "active"
			}
		default:
			statusFilter = "active"
		}

		// Which category this listing is about (docs/adr/117). "/members"
		// means the membership: admins and members, the same two roles
		// member_count counts and CONTEXT.md defines. A follower is a
		// different relationship, not a quieter member, so followers are
		// asked for by name.
		//
		// This used to be no filter at all, so an insider's listing mixed
		// followers into a page headed by a count that excluded them: the
		// roster said 2 and the count said 1. Patch Settings then rendered
		// every row it got with a role dropdown, which is how a follower
		// could be handed admin without ever passing through membership.
		roleFilter := r.URL.Query().Get("role")
		switch roleFilter {
		case "follower", "member", "admin":
			// An exact role, as asked for.
		default:
			// The membership. Unknown values land here rather than 400ing,
			// matching how statusFilter treats a typo: a listing is a read,
			// and the safe reading of a word we do not know is the narrower
			// one.
			roleFilter = ""
		}

		// The patch's admins and members see the full list, including hidden
		// memberships and followers. Everyone else gets the public view:
		// visible member/admin rows only — hidden memberships and follower
		// relationships are never public (docs/adr/006).
		insider := false
		if user != nil {
			if user.ActsAsInstanceAdmin() {
				insider = true
			} else {
				role, err := activeRoomRole(db, user.ID, nodeID)
				if err != nil {
					http.Error(w, `{"error":"failed to list members"}`, http.StatusInternalServerError)
					return
				}
				insider = role != ""
			}
		}

		// Who this patch publishes (docs/adr/095). Read for every viewer,
		// because the payload carries it either way: an endpoint that just
		// returned an empty array would leave the client unable to tell "no
		// members yet" from "this patch does not publish its list", and
		// those two want opposite copy.
		publicList := "nobody"
		if err := db.QueryRow("SELECT public_member_list FROM nodes WHERE id = ?", nodeID).Scan(&publicList); err != nil {
			if err == sql.ErrNoRows {
				http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
				return
			}
			http.Error(w, `{"error":"failed to list members"}`, http.StatusInternalServerError)
			return
		}

		// The roster gate, as a SQL clause, applied to outsiders only. The
		// states are a ladder (nodes.go, publicMemberListStates), so each is
		// one more conjunct rather than a different query. "nobody" is
		// written as a false clause instead of an early return so that the
		// counts below still run: the patch's size stays public at every
		// setting, because the quilt sizes its tile by member count and a
		// control claiming to hide the number would be contradicted by the
		// front page (docs/adr/095 decision 3).
		rosterClause := ""
		if !insider {
			switch publicList {
			case "admins":
				rosterClause = " AND m.role = 'admin'"
			case "nobody":
				rosterClause = " AND 0"
			}
		}

		// The pending queue is admin-only reachable (see the statusFilter gate
		// above), so join_message rides along only there — it never appears on
		// the active/public listing (docs/adr/040).
		includeMessage := statusFilter == "pending"

		// Contact items are shown to the people in the room: the patch's own
		// active admins and members, and nobody else (docs/adr/083). That is
		// narrower than `insider` — an instance admin with no role here
		// curates the quilt but was not who the person chose to be reachable
		// by. Only items shared into *this* patch appear, and only on the
		// active listing.
		inRoom := false
		if user != nil && statusFilter == "active" {
			role, err := activeRoomRole(db, user.ID, nodeID)
			if err != nil {
				http.Error(w, `{"error":"failed to list members"}`, http.StatusInternalServerError)
				return
			}
			inRoom = role != ""
		}

		// Two facts about the room that no page of it can answer, both about
		// the offer to share (the insight is #231's, against the pre-083
		// card). Whether the viewer already shares something here is a fact
		// about their own row, which may sit on page 4; whether anyone here
		// shares is a fact about the whole room. Derived from the loaded
		// array, each really meant "…among the twenty who happened to load",
		// so a member far down the list was never offered anything.
		//
		// Simpler under docs/adr/083 than it was under the card: there is no
		// emptiness test, because an item cannot be empty — a blank value is
		// refused at write, and deleting is how an item goes away. The second
		// query re-checks the owner's membership for the same reason
		// sharedContactItemsForNode does, so the sentence cannot promise a
		// card the listing will not show.
		viewerShares := false
		anyContact := false
		if inRoom {
			if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM contact_item_shares s
				JOIN contact_items ci ON ci.id = s.item_id
				WHERE s.node_id = ? AND ci.user_id = ?)`, nodeID, user.ID).Scan(&viewerShares); err != nil {
				http.Error(w, `{"error":"failed to list members"}`, http.StatusInternalServerError)
				return
			}
			if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM contact_item_shares s
				JOIN contact_items ci ON ci.id = s.item_id
				JOIN memberships om ON om.user_id = ci.user_id AND om.node_id = s.node_id
					AND om.status = 'active' AND om.role IN ('member','admin')
				WHERE s.node_id = ?
				  AND NOT EXISTS (SELECT 1 FROM blocked_people b
				                   WHERE b.blocker_id = ci.user_id AND b.blocked_id = ?))`, nodeID, user.ID).Scan(&anyContact); err != nil {
				http.Error(w, `{"error":"failed to list members"}`, http.StatusInternalServerError)
				return
			}
		}

		// display_name is the name the person goes by here (patchNameExpr);
		// patch_name says whether that is a name they set for this patch, so
		// a client can tell the two apart without a second read
		// (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md).
		cols := "m.id, m.user_id, m.node_id, m.role, m.status, m.joined_at, u.username, " +
			patchNameExpr("u", "m.node_id") + ", u.avatar_url, COALESCE(m.patch_name,''), COALESCE(m.title_label,''), m.declines_title"
		if includeMessage {
			cols += ", m.join_message"
		}
		// A ban's end, on the admin-only banned listing, so the page can say
		// when it lifts (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
		listingBans := statusFilter == "banned"
		if listingBans {
			cols += ", COALESCE(m.banned_until,'')"
		}
		query := `SELECT ` + cols + `
			FROM memberships m JOIN users u ON m.user_id = u.id
			WHERE m.node_id = ?`
		args := []interface{}{nodeID}
		if statusFilter == "pending" {
			// The queue is every open request, whichever shape it has: a
			// follower asking keeps role='follower' on an active row
			// (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md), so
			// neither the status nor the role alone finds them. The role
			// filter is a membership-listing idea and does not apply here.
			query += " AND " + openRequest("m")
		} else {
			query += " AND m.status = ?"
			args = append(args, statusFilter)
			if roleFilter != "" {
				query += " AND m.role = ?"
				args = append(args, roleFilter)
			} else if !listingBans {
				// A banned follower is banned too, and the banned listing is
				// where an admin lifts it, so it lists every role.
				query += " AND m.role IN ('member','admin')"
			}
		}
		if !insider {
			query += " AND m.visible = 1 AND m.role IN ('member','admin')" + rosterClause
		}
		// Inside the roster gate above, so a search can only find somebody
		// this viewer's listing would already hand over: a hidden member is
		// not discoverable by typing their name (docs/adr/006). The counts
		// below stay the patch's size and ignore it.
		if search := searchParam(r); search != "" {
			// The name a reader sees and the one a member may know them by:
			// the patch name, the account's name and the username.
			query += " AND (u.username LIKE ?" + likeEscape + " OR u.display_name LIKE ?" + likeEscape +
				" OR m.patch_name LIKE ?" + likeEscape + ")"
			p := containsPattern(search)
			args = append(args, p, p, p)
		}

		if after != "" {
			query += " AND m.id > ?"
			args = append(args, after)
		}
		query += " ORDER BY m.id ASC LIMIT ?"
		args = append(args, limit+1)

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to list members"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		type memberResponse struct {
			ID          string `json:"id"`
			UserID      string `json:"user_id"`
			NodeID      string `json:"node_id"`
			Role        string `json:"role"`
			Status      string `json:"status"`
			JoinedAt    string `json:"joined_at"`
			Username    string `json:"username"`
			DisplayName string `json:"display_name"`
			AvatarURL   string `json:"avatar_url"`
			// PatchName is the name this member set for this patch, empty
			// when they go by their account's. DisplayName already carries
			// whichever applies.
			PatchName string `json:"patch_name"`
			// Title is a label this patch's admins gave the member
			// ("Treasurer"). Display only: it grants nothing and nothing
			// reads it to decide anything (titles.go).
			Title string `json:"title"`
			// TitleDeclined says the member removed a title and has not
			// allowed another, so giving one would be refused. Sent to the
			// patch's own admins only: it is why their control is off, and
			// nobody else's to know.
			TitleDeclined bool `json:"title_declined,omitempty"`
			// JoinMessage is the join sheet's intro note. Present only on the
			// admin-only pending listing (docs/adr/040).
			JoinMessage string `json:"join_message,omitempty"`
			// When a ban lifts, on the banned listing; empty for a ban with
			// no end. InterimProposalID names the removal vote holding them
			// out, when an admin banned them while it runs.
			BannedUntil       string `json:"banned_until,omitempty"`
			InterimProposalID string `json:"interim_proposal_id,omitempty"`
			// Contact is the items this member shares into this patch, for a
			// viewer who is an active admin or member of it (docs/adr/083).
			// Attached after the page loads, in one batched query.
			Contact []model.ContactItem `json:"contact,omitempty"`
		}
		viewerRunsPatch := user != nil && userHasNodeRole(db, user.ID, nodeID, "admin")
		var members []memberResponse
		for rows.Next() {
			var m memberResponse
			dest := []interface{}{&m.ID, &m.UserID, &m.NodeID, &m.Role, &m.Status, &m.JoinedAt, &m.Username, &m.DisplayName, &m.AvatarURL, &m.PatchName, &m.Title, &m.TitleDeclined}
			var jm sql.NullString
			if includeMessage {
				dest = append(dest, &jm)
			}
			if listingBans {
				dest = append(dest, &m.BannedUntil)
			}
			if err := rows.Scan(dest...); err != nil {
				continue
			}
			if jm.Valid {
				m.JoinMessage = jm.String
			}
			if listingBans {
				m.InterimProposalID = openInterimBan(db, nodeID, m.UserID)
			}
			if !viewerRunsPatch {
				m.TitleDeclined = false
			}
			members = append(members, m)
		}

		var nextCursor string
		if len(members) > limit {
			nextCursor = members[limit-1].ID
			members = members[:limit]
		}
		if members == nil {
			members = []memberResponse{}
		}

		// Contact items ride along for a viewer in the room (docs/adr/083),
		// attached after the page is trimmed so the lookahead row nobody sees
		// is never asked about.
		if inRoom && len(members) > 0 {
			ids := make([]string, 0, len(members))
			for _, m := range members {
				ids = append(ids, m.UserID)
			}
			byUser := sharedContactItemsForNode(db, nodeID, user.ID, ids)
			for i := range members {
				if items := byUser[members[i].UserID]; len(items) > 0 {
					members[i].Contact = items
				}
			}
		}

		// Totals for the header: how many people this patch holds, counted
		// exactly as GetNode and the tree endpoint count them — every active
		// member/admin row and every active follower row, under no visibility
		// gate at all. Deliberately *not* "how many rows this viewer's listing
		// would hand over", which is what these used to be and what made the
		// profile head say 40 Members over a members page saying 37.
		//
		// The listing and the count answer different questions, so one gate
		// cannot serve both. A count names nobody: docs/adr/006 gives a member
		// a say over being *listed*, and docs/adr/095 decision 3 already
		// settled that the patch's own roster gate hides who and never how
		// many — the quilt sizes a tile by member count, so a number the front
		// page publishes is not withheld by a second page declining to state
		// it. `m.visible` is the weaker of the two gates and cannot reach
		// further than the stronger one: counting under it would make a
		// patch's published size a function of its members' private choices,
		// and would have the quilt redraw itself per viewer.
		//
		// The cost, recorded rather than hidden: on a small patch a count of
		// five over a list of two says two people are not listed. That
		// inference came off the profile head regardless — it has always
		// stated the ungated number directly above this page — so gating here
		// concealed nothing and only made the two numbers fight. A patch that
		// cannot afford the inference sets public_member_list to nobody, where
		// no row is published and there is nothing to subtract from.
		//
		// Followers are counted apart from members and admins and never summed
		// with them (CONTEXT.md). Status still follows the listing, so the
		// admin-only pending queue counts pending rows: there the question
		// really is how long the queue this viewer is working through is.
		countQuery := `SELECT
				COALESCE(SUM(CASE WHEN m.role IN ('member','admin') THEN 1 ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN m.role = 'follower' THEN 1 ELSE 0 END), 0)
			FROM memberships m
			WHERE m.node_id = ? AND m.status = ?`
		var memberTotal, followerTotal int
		if statusFilter == "pending" {
			// Every request is a request to be a member, so the queue's
			// length is member_count and follower_count is nought, as it was
			// when a request was always a role='member' row. A follower
			// asking is counted once, here, and not as a follower: the
			// Dashboard reads this number as "requests waiting on you".
			countQuery = `SELECT COUNT(*) FROM memberships m WHERE m.node_id = ? AND ` + openRequest("m")
			if err := db.QueryRow(countQuery, nodeID).Scan(&memberTotal); err != nil {
				http.Error(w, `{"error":"failed to list members"}`, http.StatusInternalServerError)
				return
			}
		} else if err := db.QueryRow(countQuery, nodeID, statusFilter).Scan(&memberTotal, &followerTotal); err != nil {
			http.Error(w, `{"error":"failed to list members"}`, http.StatusInternalServerError)
			return
		}

		payload := map[string]interface{}{
			"items":          members,
			"next_cursor":    nextCursor,
			"member_count":   memberTotal,
			"follower_count": followerTotal,
			// What this patch publishes, so the page can tell an empty list
			// from a withheld one (docs/adr/095). Sent to every viewer: the
			// admin who sets it is looking at the very room it governs.
			"public_member_list": publicList,
		}
		// Only for a viewer in the room: outside it there is no offer to
		// make, and whether anyone here is reachable is not an outsider's
		// fact to learn.
		if inRoom {
			payload["viewer_shares_contact"] = viewerShares
			payload["any_contact_shared"] = anyContact
		}
		// Outstanding invitations, for the patch's own admins and nobody
		// else (docs/adr/098). A separate key rather than rows in `items`:
		// an invited person is not a member, and nothing that counts or
		// pages members should have to know the difference.
		if patchAdmin {
			payload["invited"] = invitedPeople(db, nodeID)
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(payload); err != nil {
			log.Printf("members: writing the list for patch %s: %v", nodeID, err)
		}
	}
}
