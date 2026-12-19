package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"log"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// ListNodes handles GET /api/v1/nodes.
func ListNodes(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		after, limit := parsePaginationParams(r)
		tag := r.URL.Query().Get("tag")
		search := r.URL.Query().Get("search")
		visibility := r.URL.Query().Get("visibility")
		scope := r.URL.Query().Get("scope")
		user := middleware.UserFromContext(r.Context())

		// "My Quilt" scope. Mirrors GET /api/v1/nodes/tree so the map and the
		// quilt show the same set of patches (issue #45).
		myScope := scope == "my"
		if myScope && user == nil {
			// A personal quilt has no meaning without a viewer. The tree
			// handler silently falls through to the whole instance here;
			// that is not a behaviour worth copying — answering "show me
			// mine" with "here is everyone's" is worse than answering with
			// nothing. Anonymous callers get an empty page, not the instance.
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(map[string]interface{}{
				"items":       []model.Node{},
				"next_cursor": "",
			}); err != nil {
				log.Printf("list nodes: writing the answer: %v", err)
			}
			return
		}

		query := "SELECT n.id, n.owner_id, n.name, n.slug, n.description, n.latitude, n.longitude, n.address, COALESCE(n.timezone,'') AS timezone, n.website, COALESCE(n.image_url,''), COALESCE(n.image_alt,''), COALESCE(n.links,'[]'), COALESCE(n.follower_permissions,'{}'), COALESCE(n.governance_config,'{}'), n.visibility, n.membership_policy, COALESCE(n.appearance,''), n.status, n.accept_event_suggestions, COALESCE(n.moved_to,''), n.founded_at, n.nonprofit, n.ai_use, n.image_ai, n.ai_work, n.created_at, n.updated_at, " + viewerStandingColumn + " FROM nodes n" + viewerStandingJoin
		var conditions []string
		// The standing join's placeholder is the first in the text.
		args := []interface{}{viewerStandingArg(viewerOf(r))}

		conditions = append(conditions, "n.status IN ('active','unclaimed')")
		conditions = append(conditions, "n.removed_at IS NULL")

		// This JOIN carries a placeholder, and it sits textually before every
		// WHERE condition — so its argument must be bound first. Keep this
		// block above the tag block.
		if myScope {
			// Every active relationship counts: admin, member, AND follower.
			// A follower is an interested observer, not a member, but the
			// patch is still theirs on their quilt — so no role filter here,
			// matching the tree handler's join.
			query += " JOIN memberships mem ON mem.node_id = n.id AND mem.user_id = ? AND mem.status = 'active'"
			args = append(args, user.ID)
		}

		if tag != "" {
			query += " JOIN node_tags nt ON n.id = nt.node_id JOIN tags t ON nt.tag_id = t.id"
			// Approved only, or a guessed pending word would say which patch
			// suggested it (docs/adr/114).
			conditions = append(conditions, "t.name = ?", "t.status = 'approved'")
			args = append(args, tag)
		}

		// Visibility. Private is unlisted, not locked: GetNode serves a private
		// patch by slug, but no discovery surface may enumerate them — so the
		// public gate on the unscoped listing is unconditional, not a default
		// the caller can override. ?visibility= only ever narrows: outside
		// scope=my it filters within the public set (asking for private yields
		// nothing), and under scope=my it filters within the caller's own
		// memberships — every row the scoped query reaches is one they hold an
		// active membership on, so a private patch they belong to is already
		// theirs to see, and the quilt, map, and this listing all agree.
		if !myScope {
			conditions = append(conditions, "n.visibility = 'public'")
		}
		if visibility != "" {
			conditions = append(conditions, "n.visibility = ?")
			args = append(args, visibility)
		}

		if search != "" {
			conditions = append(conditions, "(n.name LIKE ? OR n.description LIKE ?)")
			s := "%" + search + "%"
			args = append(args, s, s)
		}

		// ?status= narrows the listing to one of the two kinds this endpoint
		// serves. The trust request needs it (docs/adr/2026-09-18-trust-has-a-
		// scope-and-a-suggestion-carries-its-calendar.md, decision 7: "active
		// patches are never askable"), so a picker of what a person may ask
		// about can be filled from one query rather than by fetching
		// everything and discarding most of it. An unknown value is refused
		// rather than ignored: silently listing active patches to a picker
		// that must not offer them is exactly the mistake to avoid.
		if status := r.URL.Query().Get("status"); status != "" {
			if status != "active" && status != "unclaimed" {
				http.Error(w, `{"error":"status must be active or unclaimed"}`, http.StatusBadRequest)
				return
			}
			conditions = append(conditions, "n.status = ?")
			args = append(args, status)
		}

		if r.URL.Query().Get("has_location") == "true" {
			conditions = append(conditions, "n.latitude IS NOT NULL AND n.longitude IS NOT NULL")
		}

		// Amended-lining discovery filter (docs/adr/037). Excluded in SQL so
		// cursor pagination stays exact. Never applies to My Quilt — a patch
		// you belong to is yours to see.
		if !myScope && hideAmendedLinings(db, r) {
			for nodeID, status := range NodeLiningStatuses(db) {
				if status == governance.LiningDiverged {
					conditions = append(conditions, "n.id != ?")
					args = append(args, nodeID)
				}
			}
		}

		// The personal filter for declared AI work, same shape and same
		// exemption (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md).
		if !myScope && hideAIWork(db, r) {
			conditions = append(conditions, "COALESCE(n.ai_work, 0) = 0")
		}

		if after != "" {
			conditions = append(conditions, "n.id > ?")
			args = append(args, after)
		}

		if len(conditions) > 0 {
			query += " WHERE " + strings.Join(conditions, " AND ")
		}

		query += " ORDER BY n.id ASC LIMIT ?"
		args = append(args, limit+1) // fetch one extra to determine next_cursor

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to list nodes"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		var nodes []model.Node
		for rows.Next() {
			var n model.Node
			var linksJSON, fpJSON, gcJSON, apJSON string
			if err := rows.Scan(&n.ID, &n.OwnerID, &n.Name, &n.Slug, &n.Description, &n.Latitude, &n.Longitude, &n.Address, &n.Timezone, &n.Website, &n.ImageURL, &n.ImageAlt, &linksJSON, &fpJSON, &gcJSON, &n.Visibility, &n.MembershipPolicy, &apJSON, &n.Status, &n.AcceptEventSuggestions, &n.MovedTo,
				&n.FoundedAt, &n.Nonprofit, &n.AIUse, &n.ImageAI, &n.AIWork, &n.CreatedAt, &n.UpdatedAt, &n.ViewerStanding); err != nil {
				continue
			}
			scanNodeLinks(linksJSON, &n)
			scanFollowerPermissions(fpJSON, &n)
			scanGovernanceConfig(gcJSON, &n)
			scanAppearance(apJSON, &n)
			nodes = append(nodes, n)
		}

		var nextCursor string
		if len(nodes) > limit {
			nextCursor = nodes[limit-1].ID
			nodes = nodes[:limit]
		}

		if nodes == nil {
			nodes = []model.Node{}
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"items":       nodes,
			"next_cursor": nextCursor,
		}); err != nil {
			log.Printf("list nodes: writing the answer: %v", err)
		}
	}
}

// GetNode handles GET /api/v1/nodes/{slug}.
func GetNode(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		if slug == "" {
			http.Error(w, `{"error":"slug required"}`, http.StatusBadRequest)
			return
		}
		// The standing this payload reports is what the whole SPA draws
		// its patch chrome from, so a preview has to be nobody here too or
		// the page would say "you are an admin" over a visitor's view
		// (see view_as_visitor.go).
		viewer := viewerOf(r)

		var n model.Node
		var linksJSON, fpJSON, gcJSON, apJSON string
		err := db.QueryRow(
			`SELECT id, owner_id, name, slug, description, latitude, longitude, address, COALESCE(timezone,'') AS timezone, website, COALESCE(did,''), COALESCE(image_url,''), COALESCE(image_alt,''), COALESCE(links,'[]'), COALESCE(follower_permissions,'{}'), COALESCE(governance_config,'{}'), visibility, membership_policy, COALESCE(appearance,''), status, COALESCE(submission_source,'owner'), accept_event_suggestions, notice_posting, notice_replies_default, public_member_list, public_governance_record, COALESCE(moved_to,''), founded_at, nonprofit, ai_use, image_ai, ai_work, created_at, updated_at
			 FROM nodes WHERE slug = ? AND status IN ('active','unclaimed') AND removed_at IS NULL`, slug,
		).Scan(&n.ID, &n.OwnerID, &n.Name, &n.Slug, &n.Description, &n.Latitude, &n.Longitude, &n.Address, &n.Timezone, &n.Website, &n.DID, &n.ImageURL, &n.ImageAlt, &linksJSON, &fpJSON, &gcJSON, &n.Visibility, &n.MembershipPolicy, &apJSON, &n.Status, &n.SubmissionSource, &n.AcceptEventSuggestions, &n.NoticePosting, &n.NoticeRepliesDefault, &n.PublicMemberList, &n.PublicGovernanceRecord, &n.MovedTo, &n.FoundedAt, &n.Nonprofit, &n.AIUse, &n.ImageAI, &n.AIWork, &n.CreatedAt, &n.UpdatedAt)
		if err != nil {
			writeNodeNotFound(db, w, viewer, slug)
			return
		}
		scanNodeLinks(linksJSON, &n)
		scanFollowerPermissions(fpJSON, &n)
		scanGovernanceConfig(gcJSON, &n)
		scanAppearance(apJSON, &n)

		// Tags in stored (priority) order, matching the tree endpoint — the
		// appearance settings page needs them to show the effective
		// (tag-derived) motif, and order decides which tag derives it.
		n.Tags = nodeTagNames(db, n.ID)

		// Suggested tags go only to this patch's own admins (docs/adr/114):
		// not to members, not to followers, and not to an instance admin
		// holding no role here. A pending word is a request one of its admins
		// filed, not a fact about the patch.
		if viewer != nil && userHasNodeRole(db, viewer.ID, n.ID, "admin") {
			n.PendingTags = nodePendingTagNames(db, n.ID)
		}

		// Same counts the tree endpoint and ListMembers report, so the quilt
		// tile, the card, the profile head and the members page all state one
		// number: members are admins + members; followers are counted
		// separately and never conflated (a follower is an observer, not a
		// member). No visibility gate on either — a count names nobody, and
		// the gates decide who is listed rather than how many there are. See
		// ListMembers for the argument (docs/adr/095 decision 3).
		if err := db.QueryRow(
			`SELECT COUNT(*) FROM memberships WHERE node_id = ? AND status = 'active' AND role IN ('admin','member')`, n.ID,
		).Scan(&n.MemberCount); err != nil {
			log.Printf("get node: count members: %v", err)
			http.Error(w, `{"error":"failed to read node"}`, http.StatusInternalServerError)
			return
		}
		if err := db.QueryRow(
			`SELECT COUNT(*) FROM memberships WHERE node_id = ? AND status = 'active' AND role = 'follower'`, n.ID,
		).Scan(&n.FollowerCount); err != nil {
			log.Printf("get node: count followers: %v", err)
			http.Error(w, `{"error":"failed to read node"}`, http.StatusInternalServerError)
			return
		}

		// The profile states an upcoming count, so the server counts it —
		// the page used to report the length of the capped page of rows it
		// had fetched, which meant a venue with forty shows advertised
		// five (CONTEXT.md "Upcoming events"). Deliberately not the tree's
		// event_count: that one is all-time, and a patch idle since spring
		// should not read as busy. The conditions mirror ListEvents' own
		// node filter, including the guard that keeps a private patch's
		// linked events off another patch's page — a count that disagrees
		// with the list under it is the bug being fixed.
		//
		// The hosting patch's own gate is part of that mirror: an archived
		// or removed patch's calendar is gone from every listing
		// (docs/adr/034), so a confirmed link into *this* patch from one
		// that has since been archived is counted by nothing and listed by
		// nothing. Leaving it out of the count was the one filter ListEvents
		// applied and this query did not.
		//
		// The event tier is part of that mirror too: a member reading a
		// patch's page counts the members-only nights the list under it
		// shows them, and a stranger counts neither.
		visCond, visArgs := eventVisibleSQL("e", viewer)
		countArgs := append([]interface{}{}, visArgs...)
		countArgs = append(countArgs, clock.Now(), n.ID, n.ID, n.ID)
		if err := db.QueryRow(
			`SELECT COUNT(*) FROM events e JOIN nodes n ON e.node_id = n.id
			 WHERE `+visCond+` AND e.removed_at IS NULL
			   AND e.status = 'active' AND e.starts_at >= ?
			   AND (e.node_id = ? OR EXISTS (
			         SELECT 1 FROM event_links el WHERE el.event_id = e.id
			         AND el.node_id = ? AND el.status = 'confirmed'))
			   AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL
			   AND (n.visibility = 'public' OR e.node_id = ?)`,
			countArgs...,
		).Scan(&n.UpcomingEventCount); err != nil {
			log.Printf("get node: count upcoming events: %v", err)
			http.Error(w, `{"error":"failed to read node"}`, http.StatusInternalServerError)
			return
		}

		isUnclaimed := n.Status == "unclaimed"
		owner, ownerVisible := patchOwnerFor(db, r, &n, isUnclaimed)

		resp := map[string]interface{}{
			"node":         n,
			"is_unclaimed": isUnclaimed,
			// Always stated, so a client never has to read an absent key as
			// "no". Set for real below when there is a viewer to ask about.
			"viewer_trusted":      false,
			"viewer_muted_events": false,
			"locations":           locationsOf(db, n.ID),
		}
		// Whether a person can ask to volunteer here: one kind of help that
		// takes asks, by helpKindTakesAsksSQL
		// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
		// decision 4). Stated to every reader, as the kinds themselves are on
		// GET .../help/volunteering, so the page knows whether to offer
		// "Lend a hand" without a second request.
		var takesVolunteers bool
		if err := db.QueryRow(
			`SELECT EXISTS (SELECT 1 FROM help_kinds k WHERE k.node_id = ? AND `+helpKindTakesAsksSQL("k")+`)`, n.ID,
		).Scan(&takesVolunteers); err != nil {
			log.Printf("get node: does %s take volunteers: %v", n.ID, err)
		}
		resp["takes_volunteers"] = takesVolunteers
		// Whether a member can ask this patch for a hand: one kind of help
		// that takes requests, by helpKindTakesRequestsSQL
		// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md).
		// Stated to every reader, as takes_volunteers is, so the page knows
		// whether to offer the door without a second request.
		var takesRequests bool
		if err := db.QueryRow(
			`SELECT EXISTS (SELECT 1 FROM help_kinds k WHERE k.node_id = ? AND `+helpKindTakesRequestsSQL("k")+`)`, n.ID,
		).Scan(&takesRequests); err != nil {
			log.Printf("get node: does %s take requests for help: %v", n.ID, err)
		}
		resp["takes_requests"] = takesRequests
		// Whether the help workspace answers this viewer: the patch's admins
		// and its coordinators, helpRoom's room. takes_requests is about
		// members asking, and a coordinator may enter a request while every
		// kind takes them from nobody, so the page cannot read one for the
		// other. Always stated, never true for an instance admin with no
		// role here.
		resp["viewer_coordinates_help"] = n.Status == "active" && viewer != nil &&
			(userHasNodeRole(db, viewer.ID, n.ID, "admin") || helpCoordinatorOf(db, viewer.ID, n.ID))
		// Who added this patch, when they asked to be named for it
		// (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md).
		// Every reader sees it on an unclaimed listing. Once the owner has
		// arrived the page is theirs (decision 6): only the patch's own
		// admins read it, with the switch that takes it off the adder's
		// profile, so Patch Settings can say who it is about. Not an
		// instance admin holding no role here — the setting is the owner's.
		viewerAdminsPatch := n.Status == "active" && viewer != nil && userHasNodeRole(db, viewer.ID, n.ID, "admin")
		if isUnclaimed || viewerAdminsPatch {
			if addedBy, hidden, ok := adderCredit(db, n.ID); ok {
				resp["added_by"] = addedBy
				if viewerAdminsPatch {
					resp["added_by_hidden"] = hidden
				}
			}
		}
		// Lining status is deliberately public (docs/adr/037): "amended
		// lining" (diverged) is the badge state the whole design hangs on.
		var liningBody string
		if db.QueryRow("SELECT body FROM governance_docs WHERE node_id = ? AND kind = 'lining'", n.ID).Scan(&liningBody) == nil {
			resp["lining_status"] = governance.LiningStatus(liningBody)
		}
		// The verification domain is the trust anchor for claims (docs/adr/030);
		// surface it for unclaimed patches so the admin's Verification settings
		// can show and edit it. It is already public via the claim endpoints.
		if isUnclaimed {
			var vd string
			if err := db.QueryRow("SELECT COALESCE(verification_domain,'') FROM nodes WHERE id = ?", n.ID).Scan(&vd); err != nil {
				log.Printf("get node: read verification domain: %v", err)
				http.Error(w, `{"error":"failed to read node"}`, http.StatusInternalServerError)
				return
			}
			resp["verification_domain"] = vd
			// The intro address is workspace-only
			// (docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md,
			// decision 3): the instance admin who may send to it, and a
			// trusted contributor who may enter it, see it; nobody else does.
			// Bound as `u` so the docs/adr/115 guard counts it beside the
			// is_admin check below rather than letting it ride in unseen.
			if u := viewer; u != nil && (u.ActsAsInstanceAdmin() || userTrustedOn(db, u, n.ID)) {
				var ce, cu string
				if err := db.QueryRow("SELECT contact_email, contact_url FROM nodes WHERE id = ?", n.ID).Scan(&ce, &cu); err == nil {
					resp["contact_email"] = ce
					resp["contact_url"] = cu
				}
			}
		}
		if ownerVisible {
			resp["owner"] = owner
		}
		if user := viewer; user != nil {
			var role, memStatus string
			err := db.QueryRow(
				"SELECT role, status FROM memberships WHERE user_id = ? AND node_id = ?",
				user.ID, n.ID,
			).Scan(&role, &memStatus)
			if err == nil {
				if memStatus == "active" {
					// is_member means the membership: admin or member, the
					// two roles member_count counts (docs/adr/117). It used
					// to mean "has an active row", followers included, which
					// is a different question wearing the word for this one.
					//
					// Six components had written their own guard against it
					// ("Not `isMember`: the node payload sets is_member for
					// followers too") and one had not, so a follower-inclusive
					// flag reached a gate that meant membership. A caller who
					// wants "has any standing here" reads membership_role
					// below, which is set for every active row and empty for
					// everyone else.
					resp["is_member"] = role == "admin" || role == "member"
					resp["is_admin"] = role == "admin"
					resp["membership_role"] = role
				} else if memStatus == "banned" {
					resp["is_banned"] = true
				}
			}
			// Global admins can manage any patch (matches the write-side
			// authz: every admin-gated node endpoint accepts user.Role ==
			// "admin"). Surface that so the UI shows the management surface.
			if user.ActsAsInstanceAdmin() {
				resp["is_admin"] = true
				// How many claims on this listing are waiting on a
				// reviewer. The patch page offers an instance admin
				// "Review claims" only when there is one to review; it
				// used to offer it always, in place of the claim itself,
				// so an admin who ran the place had no way to say so.
				if isUnclaimed {
					var pending int
					if err := db.QueryRow(
						"SELECT COUNT(*) FROM claim_requests WHERE node_id = ? AND status = 'pending'", n.ID,
					).Scan(&pending); err != nil {
						log.Printf("get node: count pending claims for %s: %v", n.ID, err)
					}
					resp["pending_claims"] = pending
				}
			}

			// Does this viewer's trusted-contributor grant reach this patch
			// (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-
			// its-calendar.md)? The event form's "post directly or submit for
			// review" decision used to read the quilt-wide flag off the
			// signed-in user, which cannot see a per-patch grant — so the
			// patch payload has to answer it.
			//
			// On an unclaimed patch it is the instance admin's grant at
			// either scope; on an active one it is the grant that patch's own
			// admins gave, and never the quilt-wide flag
			// (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md).
			// Either way the answer is the one CreateEvent's gate gives.
			// Deliberately not set for an instance admin holding no grant:
			// their reach is a different fact, already on `is_admin`, and
			// folding the two together would make a UI that says "you are
			// trusted here" to somebody who is not.
			resp["viewer_trusted"] = viewerTrustedOn(db, user, n.ID, n.Status)
			resp["viewer_muted_events"] = viewerMutedEvents(db, user.ID, n.ID)
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			log.Printf("get node: writing the answer: %v", err)
		}
	}
}
