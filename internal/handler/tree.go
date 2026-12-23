package handler

import (
	"encoding/json"
	"net/http"
	"sort"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// TreeNode is a representation of a node for the quilt visualization.
type TreeNode struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Slug        string          `json:"slug,omitempty"`
	Description string          `json:"description,omitempty"`
	Tags        []string        `json:"tags"`
	Appearance  json.RawMessage `json:"appearance,omitempty"`
	Latitude    *float64        `json:"latitude,omitempty"`
	Longitude   *float64        `json:"longitude,omitempty"`
	// Locations are every place a patch is, in its admins' order
	// (docs/adr/2026-12-12-no-location-is-the-main-one.md), so the map can
	// draw each. The first is the latitude and longitude above. Always an
	// array.
	Locations []model.NodeLocation `json:"locations"`
	// MemberCount is admins + members only — followers are counted
	// separately. A follower is an interested observer, not a member
	// (CLAUDE.md roles); public counts must not conflate the two,
	// especially on unclaimed patches where membership is impossible.
	MemberCount   int `json:"member_count"`
	FollowerCount int `json:"follower_count"`
	EventCount    int `json:"event_count"`
	// UpcomingEventCount is what the cards list prints. event_count above
	// is all-time, so a patch idle since
	// spring would read as busy on a card that labelled it. Counted by
	// treeUpcomingEventCounts under the same rule as GetNode's figure, so
	// a card and the profile it opens state the same number.
	UpcomingEventCount int `json:"upcoming_event_count"`
	// SizingEventCount is what the tile is sized by: event_count with a
	// repeating event counted once (treeSizingEventCounts). event_count
	// stays the number printed on the tile.
	SizingEventCount int  `json:"sizing_event_count"`
	IsUnclaimed      bool `json:"is_unclaimed,omitempty"`
	// AmendedLining marks a patch whose lining diverged from every shipped
	// version (docs/adr/037) — the badge state, deliberately public.
	// When this patch joined the quilt (docs/adr/076) - the sort key behind
	// the cards list's "Recently added" order (docs/adr/074). Absent on a
	// patch that has not joined: an unclaimed listing is not an arrival.
	ActivatedAt *string `json:"activated_at,omitempty"`
	// When the row was written — for an unclaimed listing, the day someone
	// added it to the directory. Not an arrival (docs/adr/076), and never
	// treated as one; the cards list falls back to it so "Recently added"
	// can order the listings too, which have no arrival to order by.
	CreatedAt     string `json:"created_at,omitempty"`
	AmendedLining bool   `json:"amended_lining,omitempty"`
	// MovedTo is where this patch says it has gone (docs/adr/090). The
	// discovery surfaces read the quilt (docs/adr/074), so a card can only
	// wear the pointer if the tree carries it.
	MovedTo string `json:"moved_to,omitempty"`
	// MembershipPolicy is here for the same reason MovedTo is, and the rule
	// is the one above: a docked profile's head renders from this row
	// (docs/adr/094), and the relationship row offers the next rung only
	// when the policy is not invite_only. Without it the head would offer
	// "Become a member" on an invite-only patch while the same profile's
	// page correctly offers nothing — the two heights of one sheet
	// disagreeing about one patch. Public already: a reader learns it from
	// the profile the moment they look.
	MembershipPolicy string `json:"membership_policy,omitempty"`
	// Nonprofit rides here for the reason MovedTo does: the discovery
	// cards render from the tree, so a card can only say it if the tree
	// carries it (#448). It is never an affinity input — that is what makes
	// it a field and not a tag (docs/adr/021).
	Nonprofit bool `json:"nonprofit,omitempty"`
	// AIWork rides here for the same reason: the discovery cards wear the
	// badge (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). Only
	// a declared 1 is sent. The canvas draws no mark for it, since the
	// quilt shows how people connect and this would make it a map of who
	// to avoid.
	AIWork bool `json:"ai_work,omitempty"`
	// ViewerStanding is the caller's own relationship to this patch, for the
	// card's chip; see viewer_standing.go. Omitted for none and for anonymous
	// callers.
	ViewerStanding string     `json:"viewer_standing,omitempty"`
	Children       []TreeNode `json:"children"`
}

// AffinityLink represents a weighted connection between two patches.
// Strength is float64 because the tag term is fractional (mass-scaled,
// capped below one shared member — docs/adr/021); people terms stay whole.
type AffinityLink struct {
	Source   string  `json:"source"`
	Target   string  `json:"target"`
	Strength float64 `json:"strength"`
}

// NodeTree handles GET /api/v1/nodes/tree.
// Returns all public patches with affinity data for the quilt layout engine.
func NodeTree(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scope := r.URL.Query().Get("scope")
		user := middleware.UserFromContext(r.Context())

		var query string
		var args []interface{}

		// event_count sizes nothing on its own, but it is printed on the
		// tile and it is the number a tier decides. A quilt tile counted
		// without the gate advertises a members-only night to the people
		// its tier excludes — "4 events" on a patch whose page shows one.
		// Counted with it, the tile and the calendar under it agree, which
		// is the same argument GetNode's upcoming count settles.
		evCond, evArgs := eventVisibleSQL("e", user)

		if scope == "my" && user != nil {
			// Scoped to user's patches only (any active membership).
			query = `
				SELECT
					n.id, n.name, n.slug, n.description, COALESCE(n.appearance,''), n.status, n.latitude, n.longitude, n.activated_at, n.created_at, COALESCE(n.moved_to,''), COALESCE(n.membership_policy,''), n.nonprofit, COALESCE(n.ai_work, 0),
					COALESCE((SELECT COUNT(*) FROM memberships m WHERE m.node_id = n.id AND m.status = 'active' AND m.role IN ('admin','member')), 0) AS member_count,
					COALESCE((SELECT COUNT(*) FROM memberships m WHERE m.node_id = n.id AND m.status = 'active' AND m.role = 'follower'), 0) AS follower_count,
					COALESCE((SELECT COUNT(*) FROM events e WHERE e.node_id = n.id AND e.status = 'active' AND ` + evCond + `), 0)
					+ COALESCE((SELECT COUNT(*) FROM event_links el JOIN events e ON e.id = el.event_id WHERE el.node_id = n.id AND el.status = 'confirmed' AND e.status = 'active' AND ` + evCond + `), 0) AS event_count,
					` + viewerStandingColumn + `
				FROM nodes n` + viewerStandingJoin + `
				JOIN memberships mem ON mem.node_id = n.id AND mem.user_id = ? AND mem.status = 'active'
				WHERE n.status IN ('active','unclaimed') AND n.removed_at IS NULL
				ORDER BY n.name ASC`
			args = append(args, evArgs...)
			args = append(args, evArgs...)
			args = append(args, viewerStandingArg(viewerOf(r)))
			args = append(args, user.ID)
		} else {
			// All public patches (default).
			query = `
				SELECT
					n.id, n.name, n.slug, n.description, COALESCE(n.appearance,''), n.status, n.latitude, n.longitude, n.activated_at, n.created_at, COALESCE(n.moved_to,''), COALESCE(n.membership_policy,''), n.nonprofit, COALESCE(n.ai_work, 0),
					COALESCE((SELECT COUNT(*) FROM memberships m WHERE m.node_id = n.id AND m.status = 'active' AND m.role IN ('admin','member')), 0) AS member_count,
					COALESCE((SELECT COUNT(*) FROM memberships m WHERE m.node_id = n.id AND m.status = 'active' AND m.role = 'follower'), 0) AS follower_count,
					COALESCE((SELECT COUNT(*) FROM events e WHERE e.node_id = n.id AND e.status = 'active' AND ` + evCond + `), 0)
					+ COALESCE((SELECT COUNT(*) FROM event_links el JOIN events e ON e.id = el.event_id WHERE el.node_id = n.id AND el.status = 'confirmed' AND e.status = 'active' AND ` + evCond + `), 0) AS event_count,
					` + viewerStandingColumn + `
				FROM nodes n` + viewerStandingJoin + `
				WHERE n.status IN ('active','unclaimed') AND n.removed_at IS NULL AND n.visibility = 'public'
				ORDER BY n.name ASC`
			args = append(args, evArgs...)
			args = append(args, evArgs...)
			args = append(args, viewerStandingArg(viewerOf(r)))
		}

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to query nodes"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		type flatNode struct {
			ID               string
			Name             string
			Slug             string
			Description      string
			Appearance       string
			Status           string
			Latitude         *float64
			Longitude        *float64
			ActivatedAt      *string
			CreatedAt        string
			MovedTo          string
			MembershipPolicy string
			Nonprofit        bool
			AIWork           bool
			MemberCount      int
			FollowerCount    int
			EventCount       int
			ViewerStanding   string
		}

		var flat []flatNode
		for rows.Next() {
			var fn flatNode
			if err := rows.Scan(&fn.ID, &fn.Name, &fn.Slug, &fn.Description, &fn.Appearance, &fn.Status, &fn.Latitude, &fn.Longitude, &fn.ActivatedAt, &fn.CreatedAt, &fn.MovedTo, &fn.MembershipPolicy, &fn.Nonprofit, &fn.AIWork, &fn.MemberCount, &fn.FollowerCount, &fn.EventCount, &fn.ViewerStanding); err != nil {
				continue
			}
			flat = append(flat, fn)
		}

		// Amended-lining state and the discovery filter (docs/adr/037). The
		// filter never applies to scope=my: hiding someone's own patch from
		// their own workspace would not be a discovery decision.
		liningStates := NodeLiningStatuses(db)
		upcoming := treeUpcomingEventCounts(db, user)
		sizing := treeSizingEventCounts(db, user)
		if scope != "my" && hideAmendedLinings(db, r) {
			kept := flat[:0]
			for _, fn := range flat {
				if liningStates[fn.ID] != governance.LiningDiverged {
					kept = append(kept, fn)
				}
			}
			flat = kept
		}
		// A person may hide declared AI work from their own discovery
		// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). Never
		// under scope=my, for the reason above.
		if scope != "my" && hideAIWork(db, r) {
			kept := flat[:0]
			for _, fn := range flat {
				if !fn.AIWork {
					kept = append(kept, fn)
				}
			}
			flat = kept
		}

		// The node set this response is actually going to return, fixed
		// now so the affinity links built below (which run their own,
		// broader queries over every membership/event row and are not
		// scoped by visibility/status the way "flat" is) can be
		// intersected against it before serialization -- otherwise a
		// private, removed or suspended patch's id (a UUIDv7, so its
		// creation time) and its overlap score with a public patch
		// would leak through "affinity" even though the patch itself
		// never appears in "tree". Applies to both scope=my and the
		// default scope: they share one affinity map built after this
		// point.
		visibleIDs := make(map[string]bool, len(flat))
		for _, fn := range flat {
			visibleIDs[fn.ID] = true
		}

		// Fetch tags for all nodes, in stored (priority) order — the first
		// motif-bearing tag derives the motif, so order must be stable.
		// Approved only: a suggested word is worn by its patch for that
		// patch's admins alone, and attracts nothing on the quilt until an
		// instance admin approves it (docs/adr/114). This map feeds both the
		// payload every card prints and the shared-tag affinity term below.
		tagMap := make(map[string][]string)
		tagRows, err := db.Query(`SELECT nt.node_id, t.name FROM node_tags nt JOIN tags t ON nt.tag_id = t.id WHERE t.status = 'approved' ORDER BY nt.node_id, COALESCE(nt.position, 1000000), t.name`)
		if err == nil {
			defer tagRows.Close()
			for tagRows.Next() {
				var nodeID, tagName string
				if tagRows.Scan(&nodeID, &tagName) == nil {
					tagMap[nodeID] = append(tagMap[nodeID], tagName)
				}
			}
		}

		// Compute affinity between all patch pairs.
		// Weighted: shared admins/members (weight 3), shared followers (weight 1),
		// shared events (weight 2), plus a fractional shared-tag term (below).
		// These are placement affinity, not threads — threads (the user-facing
		// connection concept) are member-only. See docs/adr/021 and CLAUDE.md.
		affinityMap := make(map[string]map[string]float64)

		// Shared admins/members (weight 3 per shared person). Joined against
		// nodes so the database does less work; the visibleIDs intersection
		// below is what actually guarantees no other patch's id reaches the
		// response, since a link needs both ends kept regardless of how it
		// was scored. A membership either side has hidden
		// (memberships.visible = 0, docs/adr/006) is excluded: affinity is
		// an unnormalized public score, so one hidden person joining or
		// leaving would move it by a fixed, identifying amount in a small
		// patch. Decided in
		// docs/adr/2026-09-18-a-hidden-membership-does-not-place.md;
		// member_count stays unfiltered on purpose (docs/adr/095) — a count
		// says how big a patch is, affinity says a specific overlap exists.
		memberRows, err := db.Query(`
			SELECT m1.node_id, m2.node_id, COUNT(*) * 3 AS score
			FROM memberships m1
			JOIN memberships m2 ON m1.user_id = m2.user_id
				AND m1.node_id < m2.node_id
				AND m1.status = 'active' AND m2.status = 'active'
				AND m1.visible = 1 AND m2.visible = 1
				AND m1.role IN ('admin', 'member') AND m2.role IN ('admin', 'member')
			JOIN nodes n1 ON m1.node_id = n1.id AND n1.status IN ('active','unclaimed') AND n1.removed_at IS NULL AND n1.visibility = 'public'
			JOIN nodes n2 ON m2.node_id = n2.id AND n2.status IN ('active','unclaimed') AND n2.removed_at IS NULL AND n2.visibility = 'public'
			GROUP BY m1.node_id, m2.node_id
		`)
		if err == nil {
			defer memberRows.Close()
			for memberRows.Next() {
				var a, b string
				var score int
				if memberRows.Scan(&a, &b, &score) == nil {
					addAffinity(affinityMap, a, b, float64(score))
				}
			}
		}

		// Shared followers (weight 1 per shared follower). Same
		// memberships.visible rule as shared admins/members above
		// (docs/adr/2026-09-18-a-hidden-membership-does-not-place.md).
		//
		// The home patch's follows are left out: every new account follows
		// it, so they say nothing about a shared audience
		// (docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md).
		homeID := homePatchForPlacement(db)
		followerRows, err := db.Query(`
			SELECT m1.node_id, m2.node_id, COUNT(*) AS score
			FROM memberships m1
			JOIN memberships m2 ON m1.user_id = m2.user_id
				AND m1.node_id < m2.node_id
				AND m1.status = 'active' AND m2.status = 'active'
				AND m1.visible = 1 AND m2.visible = 1
				AND m1.role = 'follower' AND m2.role = 'follower'
				AND m1.node_id != ? AND m2.node_id != ?
			JOIN nodes n1 ON m1.node_id = n1.id AND n1.status IN ('active','unclaimed') AND n1.removed_at IS NULL AND n1.visibility = 'public'
			JOIN nodes n2 ON m2.node_id = n2.id AND n2.status IN ('active','unclaimed') AND n2.removed_at IS NULL AND n2.visibility = 'public'
			GROUP BY m1.node_id, m2.node_id
		`, homeID, homeID)
		if err == nil {
			defer followerRows.Close()
			for followerRows.Next() {
				var a, b string
				var score int
				if followerRows.Scan(&a, &b, &score) == nil {
					addAffinity(affinityMap, a, b, float64(score))
				}
			}
		}

		// Shared event participation: patches whose members attend events at the other patch (weight 2).
		// A user who is a member of patch A and has created an event at patch B creates affinity.
		// m.visible = 1 for the same reason as the shared-member/follower
		// queries above: this membership row is the one feeding the score,
		// so a hidden one must not place either
		// (docs/adr/2026-09-18-a-hidden-membership-does-not-place.md).
		eventRows, err := db.Query(`
			SELECT m.node_id, e.node_id, COUNT(DISTINCT m.user_id) * 2 AS score
			FROM memberships m
			JOIN events e ON m.user_id = e.created_by
				AND m.node_id != e.node_id
				AND m.status = 'active'
				AND m.visible = 1
				AND m.role IN ('admin', 'member')
			JOIN nodes n1 ON m.node_id = n1.id AND n1.status IN ('active','unclaimed') AND n1.visibility = 'public'
			JOIN nodes n2 ON e.node_id = n2.id AND n2.status IN ('active','unclaimed') AND n2.visibility = 'public'
			GROUP BY m.node_id, e.node_id
		`)
		if err == nil {
			defer eventRows.Close()
			for eventRows.Next() {
				var a, b string
				var score int
				if eventRows.Scan(&a, &b, &score) == nil {
					// Normalize direction so a < b.
					if a > b {
						a, b = b, a
					}
					addAffinity(affinityMap, a, b, float64(score))
				}
			}
		}

		// Confirmed event links (weight 2 per linked event): two patches
		// explicitly agreeing they did a thing together is the strongest
		// event signal we have (docs/adr/032). Same tier as the
		// created_by heuristic above, which it will eventually subsume.
		// A repeating event counts once however many of its dates are
		// linked, as it does for tile size (docs/adr/2026-12-20-a-repeating-
		// event-sizes-a-tile-once.md): two patches co-hosting a weekly night
		// agreed to one thing, not thirteen.
		linkRows, err := db.Query(`
			SELECT e.node_id, el.node_id, COUNT(DISTINCT COALESCE(e.series_id, e.id)) * 2 AS score
			FROM event_links el
			JOIN events e ON e.id = el.event_id AND e.status = 'active'
			JOIN nodes n1 ON e.node_id = n1.id AND n1.status IN ('active','unclaimed') AND n1.visibility = 'public'
			JOIN nodes n2 ON el.node_id = n2.id AND n2.status IN ('active','unclaimed') AND n2.visibility = 'public'
			WHERE el.status = 'confirmed'
			GROUP BY e.node_id, el.node_id
		`)
		if err == nil {
			defer linkRows.Close()
			for linkRows.Next() {
				var a, b string
				var score int
				if linkRows.Scan(&a, &b, &score) == nil {
					if a > b {
						a, b = b, a
					}
					addAffinity(affinityMap, a, b, float64(score))
				}
			}
		}

		// Shared-tag term (docs/adr/021): declared similarity as a weak
		// attractor, so brand-new patches with no people-overlap still land
		// near their kind. Computed in Go over the visible nodes only.
		//
		//   strength = min(sharedTags, 2) × (0.4 + (1+largerMembers)/(1+maxMembers))
		//
		// Max is 2 × 1.4 = 2.8 — always below one shared member (3). The mass
		// factor pulls thin patches harder toward the biggest patch sharing
		// their tags ("gravitation"); on an instance where nothing has members
		// yet, the factor is 1 for every pair and tags attract uniformly.
		maxMembers := 0
		for _, fn := range flat {
			if fn.MemberCount > maxMembers {
				maxMembers = fn.MemberCount
			}
		}
		for i := 0; i < len(flat); i++ {
			iTags := tagMap[flat[i].ID]
			if len(iTags) == 0 {
				continue
			}
			iSet := make(map[string]bool, len(iTags))
			for _, t := range iTags {
				iSet[t] = true
			}
			for j := i + 1; j < len(flat); j++ {
				shared := 0
				for _, t := range tagMap[flat[j].ID] {
					if iSet[t] {
						shared++
					}
				}
				if shared == 0 {
					continue
				}
				base := 2.0
				if shared < 2 {
					base = 1.0
				}
				larger := flat[i].MemberCount
				if flat[j].MemberCount > larger {
					larger = flat[j].MemberCount
				}
				factor := float64(1+larger) / float64(1+maxMembers)
				addAffinity(affinityMap, flat[i].ID, flat[j].ID, base*(0.4+factor))
			}
		}

		// Build affinity links for the response.
		var links []AffinityLink
		seen := make(map[string]bool)
		for a, targets := range affinityMap {
			if !visibleIDs[a] {
				// a's affinity queries aren't scoped by visibility/status
				// the way "flat" is (event queries excepted), so a can
				// name a private, removed or suspended patch here even
				// though it never reached "tree" above.
				continue
			}
			for b, strength := range targets {
				if !visibleIDs[b] {
					continue
				}
				key := a + ":" + b
				if a > b {
					key = b + ":" + a
				}
				if seen[key] {
					continue
				}
				seen[key] = true
				// The pair is undirected and the map above is walked in
				// no order, so name the smaller id first and sort below:
				// the same data is then the same bytes on every read.
				src, dst := a, b
				if src > dst {
					src, dst = dst, src
				}
				links = append(links, AffinityLink{Source: src, Target: dst, Strength: strength})
			}
		}
		sort.Slice(links, func(i, j int) bool {
			if links[i].Source != links[j].Source {
				return links[i].Source < links[j].Source
			}
			return links[i].Target < links[j].Target
		})
		if links == nil {
			links = []AffinityLink{}
		}

		// Build tree nodes (keep API order — frontend handles placement).
		children := make([]TreeNode, 0, len(flat))
		locations := allLocations(db)
		for _, fn := range flat {
			tags := tagMap[fn.ID]
			if tags == nil {
				tags = []string{}
			}
			// Pass appearance through as raw JSON — but only if it parses,
			// since one bad row would otherwise fail the whole encode.
			var appearance json.RawMessage
			if fn.Appearance != "" && json.Valid([]byte(fn.Appearance)) {
				appearance = json.RawMessage(fn.Appearance)
			}
			children = append(children, TreeNode{
				ID:                 fn.ID,
				Name:               fn.Name,
				Slug:               fn.Slug,
				Description:        fn.Description,
				Tags:               tags,
				Appearance:         appearance,
				Latitude:           fn.Latitude,
				Longitude:          fn.Longitude,
				Locations:          append([]model.NodeLocation{}, locations[fn.ID]...),
				MemberCount:        fn.MemberCount,
				FollowerCount:      fn.FollowerCount,
				EventCount:         fn.EventCount,
				UpcomingEventCount: upcoming[fn.ID],
				SizingEventCount:   sizing[fn.ID],
				IsUnclaimed:        fn.Status == "unclaimed",
				ActivatedAt:        fn.ActivatedAt,
				CreatedAt:          fn.CreatedAt,
				MovedTo:            fn.MovedTo,
				Nonprofit:          fn.Nonprofit,
				AIWork:             fn.AIWork,
				MembershipPolicy:   fn.MembershipPolicy,
				AmendedLining:      liningStates[fn.ID] == governance.LiningDiverged,
				ViewerStanding:     fn.ViewerStanding,
				Children:           []TreeNode{},
			})
		}

		root := TreeNode{
			ID:        "root",
			Name:      "Root",
			Tags:      []string{},
			Locations: []model.NodeLocation{},
			Children:  children,
		}

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]interface{}{
			"tree":     root,
			"affinity": links,
		})
	}
}

func addAffinity(m map[string]map[string]float64, a, b string, score float64) {
	if m[a] == nil {
		m[a] = make(map[string]float64)
	}
	if m[b] == nil {
		m[b] = make(map[string]float64)
	}
	m[a][b] += score
	m[b][a] += score
}

// treeUpcomingEventCounts returns, per patch id, the events that have not
// started yet, as the viewer may read them. It is GetNode's upcoming count
// run for every patch at once, split into its two halves so each can use
// its index: a patch's own events (the outer tree query has already
// checked the patch itself), and confirmed links into it from a host
// patch that is still listed and public. A link from a private host is
// not counted on someone else's card, for the reason GetNode gives.
func treeUpcomingEventCounts(db *database.DB, user *model.User) map[string]int {
	visCond, visArgs := eventVisibleSQL("e", user)
	now := clock.Now()
	args := append([]interface{}{}, visArgs...)
	args = append(args, now)
	args = append(args, visArgs...)
	args = append(args, now)
	rows, err := db.Query(`
		SELECT node_id, COUNT(*) FROM (
			SELECT e.node_id AS node_id FROM events e
			 WHERE `+visCond+` AND e.removed_at IS NULL
			   AND e.status = 'active' AND e.starts_at >= ?
			UNION ALL
			SELECT el.node_id FROM event_links el
			  JOIN events e ON e.id = el.event_id
			  JOIN nodes hn ON hn.id = e.node_id
			 WHERE el.status = 'confirmed' AND `+visCond+` AND e.removed_at IS NULL
			   AND e.status = 'active' AND e.starts_at >= ?
			   AND hn.status IN ('active','unclaimed') AND hn.removed_at IS NULL
			   AND hn.visibility = 'public'
		) GROUP BY node_id`, args...)
	counts := map[string]int{}
	if err != nil {
		return counts
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var n int
		if rows.Scan(&id, &n) == nil {
			counts[id] = n
		}
	}
	return counts
}
