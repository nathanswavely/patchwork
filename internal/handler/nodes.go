package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"log"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// pkgNotifier is the package-level notifier, set via SetNotifier from main.go.
// This avoids changing every handler function signature.
var pkgNotifier *notifications.Notifier

// SetNotifier sets the package-level notifier used by handlers.
func SetNotifier(n *notifications.Notifier) {
	pkgNotifier = n
}

// notify is a shorthand that safely calls Notify if the notifier is set.
func notify(event notifications.Event) {
	if pkgNotifier != nil {
		go pkgNotifier.Notify(event)
	}
}

// scanNodeLinks scans a JSON string into []NodeLink and assigns to node.
func scanNodeLinks(linksJSON string, n *model.Node) {
	if linksJSON != "" && linksJSON != "[]" {
		json.Unmarshal([]byte(linksJSON), &n.Links)
	}
	n.Links = readableNodeLinks(n.Links)
	if n.Links == nil {
		n.Links = []model.NodeLink{}
	}
}

// scanFollowerPermissions scans a JSON string into FollowerPermissions and assigns to node.
func scanFollowerPermissions(fpJSON string, n *model.Node) {
	// Charters false, matching DefaultRules and what canReadPatchDocs already
	// reads out of an empty object (docs/adr/116). These two disagreed: a
	// patch created through the API stores "{}", so the gate said no while
	// this said yes, and Patch Settings showed a grant the server refused.
	fp := &model.FollowerPermissions{Events: true, Proposals: true, Charters: false, Members: true}
	if fpJSON != "" && fpJSON != "{}" {
		json.Unmarshal([]byte(fpJSON), fp)
	}
	n.FollowerPermissions = fp
}

// scanAppearance scans a JSON string into Appearance and assigns to node.
// Empty/blank stays nil — unset appearance is a meaningful state (the tile
// is hash-assigned from the patch ID).
func scanAppearance(apJSON string, n *model.Node) {
	if apJSON == "" || apJSON == "{}" {
		return
	}
	a := &model.Appearance{}
	if err := json.Unmarshal([]byte(apJSON), a); err == nil {
		n.Appearance = a
	}
}

var appearanceSlugRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,32}$`)

// Drafted-block limits (docs/adr/029). Coordinates are integers in
// quarter-cell units: a grid-n block spans 0..4n, so cell walls sit on
// multiples of 4 and the 25/50/75% anchor subdivisions land on integers.
const (
	draftMaxGrid           = 10
	draftSeamBudget        = 24
	draftBundleSlots       = 6
	draftFineAnchorMaxGrid = 5 // above this, anchors are midpoints only
	appearanceMaxBytes     = 8192
)

var draftCellKeyRe = regexp.MustCompile(`^(\d{1,2}),(\d{1,2})$`)

// draftBlock is the canonical shape of an embedded drafted block. It is
// validated structurally — grid bounds, seam budget, anchor legality, slot
// ranges — never aesthetically (docs/adr/029).
type draftBlock struct {
	Grid   int              `json:"grid"`
	Seams  [][4]int         `json:"seams,omitempty"`
	Colors map[string][]int `json:"colors,omitempty"`
}

// legalAnchor reports whether (x, y) is a seam anchor on a grid-n block:
// on a cell wall, within bounds, at a quarter subdivision (halves only
// above 5x5 — finer grids get expressiveness from density instead).
func legalAnchor(grid, x, y int) bool {
	max := 4 * grid
	if x < 0 || y < 0 || x > max || y > max {
		return false
	}
	if x%4 != 0 && y%4 != 0 {
		return false
	}
	if grid > draftFineAnchorMaxGrid && (x%2 != 0 || y%2 != 0) {
		return false
	}
	return true
}

// normalizeDraftBlock validates a decoded drafted-block object and returns
// its canonical form.
func normalizeDraftBlock(m map[string]interface{}) (*draftBlock, error) {
	for k := range m {
		switch k {
		case "grid", "seams", "colors":
		default:
			return nil, fmt.Errorf("unknown appearance.block field %q", k)
		}
	}
	gf, ok := m["grid"].(float64)
	g := int(gf)
	if !ok || float64(g) != gf || g < 1 || g > draftMaxGrid {
		return nil, fmt.Errorf("appearance.block.grid must be an integer 1-%d", draftMaxGrid)
	}
	d := &draftBlock{Grid: g}

	if sv, present := m["seams"]; present {
		arr, ok := sv.([]interface{})
		if !ok {
			return nil, fmt.Errorf("appearance.block.seams must be an array")
		}
		if len(arr) > draftSeamBudget {
			return nil, fmt.Errorf("appearance.block.seams exceeds the seam budget of %d", draftSeamBudget)
		}
		for _, e := range arr {
			quad, ok := e.([]interface{})
			if !ok || len(quad) != 4 {
				return nil, fmt.Errorf("each seam must be [x1, y1, x2, y2]")
			}
			var pts [4]int
			for i, cv := range quad {
				f, ok := cv.(float64)
				n := int(f)
				if !ok || float64(n) != f {
					return nil, fmt.Errorf("seam coordinates must be integers in quarter-cell units")
				}
				pts[i] = n
			}
			if !legalAnchor(g, pts[0], pts[1]) || !legalAnchor(g, pts[2], pts[3]) {
				return nil, fmt.Errorf("seam endpoints must be anchors on cell walls (quarter points up to 5x5, midpoints above)")
			}
			if pts[0] == pts[2] && pts[1] == pts[3] {
				return nil, fmt.Errorf("a seam must connect two distinct anchors")
			}
			d.Seams = append(d.Seams, pts)
		}
	}

	if cv, present := m["colors"]; present {
		cm, ok := cv.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf(`appearance.block.colors must be an object keyed by "row,col"`)
		}
		d.Colors = make(map[string][]int, len(cm))
		for key, sv := range cm {
			mm := draftCellKeyRe.FindStringSubmatch(key)
			if mm == nil {
				return nil, fmt.Errorf(`appearance.block.colors keys must be "row,col"`)
			}
			r, _ := strconv.Atoi(mm[1])
			c, _ := strconv.Atoi(mm[2])
			if r >= g || c >= g {
				return nil, fmt.Errorf("appearance.block.colors cell %q is outside the %dx%d grid", key, g, g)
			}
			slots, ok := sv.([]interface{})
			if !ok {
				return nil, fmt.Errorf("appearance.block.colors values must be arrays of bundle slots")
			}
			out := make([]int, 0, len(slots))
			for _, e := range slots {
				f, ok := e.(float64)
				n := int(f)
				if !ok || float64(n) != f || n < 0 || n >= draftBundleSlots {
					return nil, fmt.Errorf("bundle slots must be integers 0-%d", draftBundleSlots-1)
				}
				out = append(out, n)
			}
			d.Colors[key] = out
		}
	}
	return d, nil
}

// normalizeAppearance validates a decoded appearance request value and
// returns the canonical JSON string to store, or nil for SQL NULL (unset).
// Slug values (palette, icon, curated block) are validated for shape only —
// membership is the frontend registry's concern, and unknown keys fall back
// to hash assignment there (docs/adr/004). A drafted block object is
// validated structurally per docs/adr/029.
func normalizeAppearance(v interface{}) (*string, error) {
	if v == nil {
		return nil, nil
	}
	m, ok := v.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("appearance must be an object or null")
	}
	a := model.Appearance{}
	for k, val := range m {
		switch k {
		case "palette", "icon":
			s, ok := val.(string)
			if !ok || !appearanceSlugRe.MatchString(s) {
				return nil, fmt.Errorf("appearance.%s must be a slug of 1-32 chars [a-zA-Z0-9_-]", k)
			}
			if k == "palette" {
				a.Palette = s
			} else {
				a.Icon = s
			}
		case "block":
			switch bv := val.(type) {
			case string:
				if !appearanceSlugRe.MatchString(bv) {
					return nil, fmt.Errorf("appearance.block must be a slug of 1-32 chars [a-zA-Z0-9_-]")
				}
				a.Block, _ = json.Marshal(bv)
			case map[string]interface{}:
				d, err := normalizeDraftBlock(bv)
				if err != nil {
					return nil, err
				}
				b, err := json.Marshal(d)
				if err != nil {
					return nil, err
				}
				a.Block = b
			default:
				return nil, fmt.Errorf("appearance.block must be a slug or a drafted block object")
			}
		case "bundle":
			arr, ok := val.([]interface{})
			if !ok || len(arr) == 0 || len(arr) > draftBundleSlots {
				return nil, fmt.Errorf("appearance.bundle must be an array of 1-%d hex colors", draftBundleSlots)
			}
			for _, e := range arr {
				s, ok := e.(string)
				if !ok || !hexColorRE.MatchString(s) {
					return nil, fmt.Errorf("appearance.bundle entries must be hex colors like #RRGGBB")
				}
				a.Bundle = append(a.Bundle, s)
			}
		case "rotation":
			f, ok := val.(float64)
			r := int(f)
			if !ok || float64(r) != f || (r != 0 && r != 90 && r != 180 && r != 270) {
				return nil, fmt.Errorf("appearance.rotation must be one of 0, 90, 180, 270")
			}
			a.Rotation = &r
		default:
			return nil, fmt.Errorf("unknown appearance field %q", k)
		}
	}
	if a.Palette == "" && len(a.Block) == 0 && a.Rotation == nil && len(a.Bundle) == 0 && a.Icon == "" {
		return nil, nil
	}
	b, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	if len(b) > appearanceMaxBytes {
		return nil, fmt.Errorf("appearance exceeds %d bytes", appearanceMaxBytes)
	}
	s := string(b)
	return &s, nil
}

// scanGovernanceConfig scans a JSON string into GovernanceConfig and assigns to node.
func scanGovernanceConfig(gcJSON string, n *model.Node) {
	gc := &model.GovernanceConfig{
		DecisionMethod:      "majority",
		QuorumPercent:       0,
		DefaultVoteDuration: 72,
		AmendmentThreshold:  "majority",
		AmendmentAutoApply:  true,
		SuccessionPolicy:    "longest_tenure",
		MinVotingTenureDays: 0,
	}
	if gcJSON != "" && gcJSON != "{}" {
		json.Unmarshal([]byte(gcJSON), gc)
	}
	n.GovernanceConfig = gc
}

// A patch's visibility and membership policy are CHECK-constrained columns, so
// an unrecognized value is refused here rather than by the database. The
// constraint would reject it too, but as a 500 the caller cannot act on —
// migration 065 is the lesson in what a CHECK is bad at explaining.
//
// These lists are the constraints in migrations/001 and 004. A value added to
// one must be added to the other, and TestEveryWrittenEnumValueIsAllowed does
// not cover this: it reads SQL literals, and these arrive as bound parameters.
var (
	nodeVisibilities   = []string{"public", "private", "unlisted"}
	membershipPolicies = []string{"open", "approval_required", "invite_only"}
	// Who appears in the patch's public member list (docs/adr/095), in
	// descending order of exposure. Each state shows a strict subset of the
	// one before it, which is what lets the listing apply it as one clause.
	publicMemberListStates = []string{"everyone", "admins", "nobody"}
	// Whether the patch's deliberation can be read from outside the room
	// (docs/adr/2026-09-18-the-default-should-match-the-assumption.md). Two
	// states, not three: the middle rung its sibling has would mean
	// "proposals visible, authors hidden", and a nomination names its
	// subject in its own title, so there is nothing coherent between them.
	publicGovernanceRecordStates = []string{"everyone", "nobody"}
)

// The value both controls above are born with, and the value the retraction
// migration wrote onto every patch that already existed. Named once because
// the create path, the import fallbacks and the tests all have to agree.
const (
	defaultPublicMemberList       = "nobody"
	defaultPublicGovernanceRecord = "nobody"
)

func oneOf(v string, allowed []string) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

// validateCoordinate checks a latitude or longitude value taken from a JSON
// request. A nil value is an explicit null — clearing the position — and is
// always allowed; a present value must be a number within its geographic
// range (lat −90..90, lng −180..180). Placement is map-drag only, so the
// numbers a client can send are already bounded, but a stored out-of-range
// coordinate would put a marker nowhere or throw off the map's fit, so it is
// rejected rather than clamped.
func validateCoordinate(field string, val interface{}) (interface{}, error) {
	if val == nil {
		return nil, nil
	}
	f, ok := val.(float64)
	if !ok {
		return nil, fmt.Errorf("%s must be a number or null", field)
	}
	switch field {
	case "latitude":
		if f < -90 || f > 90 {
			return nil, fmt.Errorf("latitude must be between -90 and 90")
		}
	case "longitude":
		if f < -180 || f > 180 {
			return nil, fmt.Errorf("longitude must be between -180 and 180")
		}
	}
	return f, nil
}

func generateSlug(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = slugRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 60 {
		s = s[:60]
	}
	if s == "" {
		s = "node"
	}
	return s
}

// uniqueSlug finds a free address for a new patch. A retired address is not
// free: it still leads to the patch that gave it up
// (docs/adr/2026-12-07-a-patch-can-change-its-address.md).
func uniqueSlug(db *database.DB, base string) string {
	slug := base
	for {
		var count int
		// A failed lookup offers the slug anyway, as it always did: the
		// UNIQUE on nodes.slug refuses the INSERT if it was taken after all.
		if err := db.QueryRow(
			`SELECT (SELECT COUNT(*) FROM nodes WHERE slug = ?) +
			        (SELECT COUNT(*) FROM node_slug_history WHERE slug = ?)`,
			slug, slug,
		).Scan(&count); err != nil || count == 0 {
			return slug
		}
		slug = fmt.Sprintf("%s-%04x", base, rand.Intn(0xFFFF))
	}
}

func parsePaginationParams(r *http.Request) (string, int) {
	after := r.URL.Query().Get("after")
	limit := 20
	if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 {
		if l > 100 {
			l = 100
		}
		limit = l
	}
	return after, limit
}

// NodeIDFromSlug resolves a node slug to its ID. Returns empty string if not found.
func NodeIDFromSlug(db *database.DB, slug string) string {
	var id string
	db.QueryRow("SELECT id FROM nodes WHERE slug = ? AND status IN ('active','unclaimed') AND removed_at IS NULL", slug).Scan(&id)
	return id
}

// userHasMembership is deliberately absent. It counted any active membership
// row and read as "is a member", which followers are not, and it was wrong at
// four doors in a row: a follower's event published straight to a calendar
// (docs/adr/042), a follower voted and broke the quorum tally, a follower
// authored proposals, and the "needs your vote" nudge counted them
// (docs/adr/044). Every gate names the roles it admits — `userHasNodeRole`,
// or one of the shared electorate conditions in proposals.go. Spell out
// "follower" where followers belong, as CreateComment does, rather than
// reaching for a helper that means it silently.

// userHasNodeRole checks if a user has a specific role (or higher) on a node.
func userHasNodeRole(db *database.DB, userID, nodeID string, roles ...string) bool {
	placeholders := make([]string, len(roles))
	args := make([]interface{}, 0, len(roles)+2)
	args = append(args, userID, nodeID)
	for i, r := range roles {
		placeholders[i] = "?"
		args = append(args, r)
	}
	var count int
	db.QueryRow(
		fmt.Sprintf("SELECT COUNT(*) FROM memberships WHERE user_id = ? AND node_id = ? AND status = 'active' AND role IN (%s)", strings.Join(placeholders, ",")),
		args...,
	).Scan(&count)
	return count > 0
}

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
			json.NewEncoder(w).Encode(map[string]interface{}{
				"items":       []model.Node{},
				"next_cursor": "",
			})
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
		json.NewEncoder(w).Encode(map[string]interface{}{
			"items":       nodes,
			"next_cursor": nextCursor,
		})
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
		db.QueryRow(
			`SELECT COUNT(*) FROM memberships WHERE node_id = ? AND status = 'active' AND role IN ('admin','member')`, n.ID,
		).Scan(&n.MemberCount)
		db.QueryRow(
			`SELECT COUNT(*) FROM memberships WHERE node_id = ? AND status = 'active' AND role = 'follower'`, n.ID,
		).Scan(&n.FollowerCount)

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
		db.QueryRow(
			`SELECT COUNT(*) FROM events e JOIN nodes n ON e.node_id = n.id
			 WHERE `+visCond+` AND e.removed_at IS NULL
			   AND e.status = 'active' AND e.starts_at >= ?
			   AND (e.node_id = ? OR EXISTS (
			         SELECT 1 FROM event_links el WHERE el.event_id = e.id
			         AND el.node_id = ? AND el.status = 'confirmed'))
			   AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL
			   AND (n.visibility = 'public' OR e.node_id = ?)`,
			countArgs...,
		).Scan(&n.UpcomingEventCount)

		isUnclaimed := n.Status == "unclaimed"

		// Include owner info (hide for unclaimed patches — owner is system user).
		resp := map[string]interface{}{
			"node":         n,
			"is_unclaimed": isUnclaimed,
			// Always stated, so a client never has to read an absent key as
			// "no". Set for real below when there is a viewer to ask about.
			"viewer_trusted": false,
		}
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
			db.QueryRow("SELECT COALESCE(verification_domain,'') FROM nodes WHERE id = ?", n.ID).Scan(&vd)
			resp["verification_domain"] = vd
			// The intro address is workspace-only
			// (docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md,
			// decision 3): the instance admin who may send to it, and a
			// trusted contributor who may enter it, see it; nobody else does.
			// Bound as `u` so the docs/adr/115 guard counts it beside the
			// is_admin check below rather than letting it ride in unseen.
			if u := viewer; u != nil && (u.Role == "admin" || userTrustedOn(db, u, n.ID)) {
				var ce, cu string
				if err := db.QueryRow("SELECT contact_email, contact_url FROM nodes WHERE id = ?", n.ID).Scan(&ce, &cu); err == nil {
					resp["contact_email"] = ce
					resp["contact_url"] = cu
				}
			}
		}
		if !isUnclaimed {
			var owner model.User
			db.QueryRow(
				`SELECT id, username, display_name, avatar_url FROM users WHERE id = ?`, n.OwnerID,
			).Scan(&owner.ID, &owner.Username, &owner.DisplayName, &owner.AvatarURL)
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
			if user.Role == "admin" {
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
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}
}

// CreateNode handles POST /api/v1/nodes.
func CreateNode(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		var req struct {
			Name                string                     `json:"name"`
			Description         string                     `json:"description"`
			Latitude            *float64                   `json:"latitude"`
			Longitude           *float64                   `json:"longitude"`
			Address             string                     `json:"address"`
			Website             string                     `json:"website"`
			Links               []model.NodeLink           `json:"links"`
			Visibility          string                     `json:"visibility"`
			MembershipPolicy    string                     `json:"membership_policy"`
			Appearance          interface{}                `json:"appearance"`
			Template            string                     `json:"template"`
			FollowerPermissions *model.FollowerPermissions `json:"follower_permissions"`
			Tags                []string                   `json:"tags"`
			// SuggestTags carries words that are not in the vocabulary yet
			// (docs/adr/114). Separate from Tags on purpose: an unknown name
			// in Tags stays a 400 everywhere, so a typo never coins a word.
			SuggestTags []string `json:"suggest_tags"`
			// The two exposure controls, taken at creation rather than only
			// from Patch Settings afterwards
			// (docs/adr/2026-09-18-the-default-should-match-the-assumption.md).
			// A control a patch can only reach after it exists is one most
			// patches never reach, which is how rosters stayed public here
			// without anybody deciding they should be.
			//
			// Pointers because "" and "absent" have to differ: an omitted
			// field takes the closed default, and a client that sends a
			// value gets it validated rather than silently replaced.
			PublicMemberList       *string `json:"public_member_list"`
			PublicGovernanceRecord *string `json:"public_governance_record"`
			// Whether the organisation says it is a nonprofit (#448). A
			// plain bool: absent and false mean the same thing here, since
			// a patch being created has no earlier answer to keep.
			Nonprofit bool `json:"nonprofit"`
			// Whether AI made the description, and whether the patch's work
			// relies heavily on AI, which is a declaration and not a label
			// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). A
			// patch is created without an image, so there is no image
			// answer to take here.
			AIUse  *string `json:"ai_use"`
			AIWork *bool   `json:"ai_work"`
			// The clock this patch keeps (docs/adr/2026-11-11-a-patch-is-asked-its-timezone-when-it-is-made.md).
			// Asked at creation because a patch born without one keeps the
			// quilt's, which on a fresh instance is UTC, and its first event
			// lands at the hour nobody lives in. Empty still means "follow
			// the quilt", exactly as it does in Patch Settings.
			Timezone string `json:"timezone"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.Name == "" {
			http.Error(w, `{"error":"name is required"}`, http.StatusBadRequest)
			return
		}
		if msg := checkAIAnswer(db, "ai_use", req.AIUse); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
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
		// The same check, and the same correction, Patch Settings gives:
		// a place name, never a fixed offset like EST (F-074).
		req.Timezone = strings.TrimSpace(req.Timezone)
		if req.Timezone != "" && !settings.ValidTimezone(req.Timezone) {
			writeJSONError(w, http.StatusBadRequest, settings.BadTimezoneMessage)
			return
		}
		var timezone interface{}
		if req.Timezone != "" {
			timezone = req.Timezone
		}
		if req.Visibility == "" {
			req.Visibility = "public"
		}
		if req.MembershipPolicy == "" {
			req.MembershipPolicy = "open"
		}
		if !oneOf(req.Visibility, nodeVisibilities) {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("visibility must be one of %s",
				strings.Join(nodeVisibilities, ", ")))
			return
		}
		// Both default closed. The patch opens them by an act, which is the
		// whole point of the ADR: the default now matches what admins
		// already assumed it was.
		publicMemberList := defaultPublicMemberList
		if req.PublicMemberList != nil {
			publicMemberList = *req.PublicMemberList
		}
		if !oneOf(publicMemberList, publicMemberListStates) {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("public_member_list must be one of %s",
				strings.Join(publicMemberListStates, ", ")))
			return
		}
		publicGovernanceRecord := defaultPublicGovernanceRecord
		if req.PublicGovernanceRecord != nil {
			publicGovernanceRecord = *req.PublicGovernanceRecord
		}
		if !oneOf(publicGovernanceRecord, publicGovernanceRecordStates) {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("public_governance_record must be one of %s",
				strings.Join(publicGovernanceRecordStates, ", ")))
			return
		}
		if !oneOf(req.MembershipPolicy, membershipPolicies) {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("membership_policy must be one of %s",
				strings.Join(membershipPolicies, ", ")))
			return
		}

		if req.Latitude != nil {
			if _, err := validateCoordinate("latitude", *req.Latitude); err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		if req.Longitude != nil {
			if _, err := validateCoordinate("longitude", *req.Longitude); err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
		}

		id := auth.NewUUIDv7()
		slug := uniqueSlug(db, generateSlug(req.Name))

		linksStr := "[]"
		if len(req.Links) > 0 {
			lb, _ := json.Marshal(req.Links)
			linksStr = string(lb)
		}

		fpStr := "{}"
		if req.FollowerPermissions != nil {
			fb, _ := json.Marshal(req.FollowerPermissions)
			fpStr = string(fb)
		}

		appearanceStr, apErr := normalizeAppearance(req.Appearance)
		if apErr != nil {
			writeJSONError(w, http.StatusBadRequest, apErr.Error())
			return
		}

		// Set when a suggestion could not be taken (an already-declined word).
		// The patch itself is created regardless; this is reported alongside.
		var suggestWarning string

		// Tags come from the curated vocabulary only; validate before insert.
		// A word that is not in it travels in suggest_tags instead, so a typo
		// here stays an immediate error rather than quietly coining
		// vocabulary (docs/adr/114).
		tagIDs, unknownTag := resolveTagIDs(db, req.Tags)
		if unknownTag != "" {
			writeJSONError(w, http.StatusBadRequest, "unknown tag: "+unknownTag)
			return
		}

		apID := ap.NodeAPID(ap.GetDomain(), id)
		// A patch created here is active from the first moment, so this is
		// when it joined the quilt (docs/adr/076). Submitted listings take a
		// different path and stay NULL until a claim completes.
		activatedAt := clock.Now()
		_, err := db.Exec(
			`INSERT INTO nodes (id, owner_id, name, slug, description, latitude, longitude, address, timezone, website, links, follower_permissions, visibility, membership_policy, appearance, ap_id, activated_at, public_member_list, public_governance_record, nonprofit, ai_use, ai_work)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, user.ID, req.Name, slug, req.Description, req.Latitude, req.Longitude, req.Address, timezone, req.Website, linksStr, fpStr, req.Visibility, req.MembershipPolicy, appearanceStr, apID, activatedAt, publicMemberList, publicGovernanceRecord, req.Nonprofit, aiAnswerValue(req.AIUse), req.AIWork,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to create node"}`, http.StatusInternalServerError)
			return
		}

		// Generate keypair for ActivityPub federation.
		ap.EnsureNodeKeypair(db, id)

		// Array order is the stored order — the admin's priority order
		// (first motif-bearing tag derives the motif; docs/adr/021).
		if len(tagIDs) > 0 {
			setNodeTags(db, id, tagIDs)
		}

		// Suggested tags are attached after the picked ones, so a word still
		// awaiting review never wins motif derivation (docs/adr/114). The
		// patch is already created at this point: a word an admin declined is
		// reported, not a reason to fail the whole creation.
		if len(req.SuggestTags) > 0 {
			if coined, serr := suggestTagsForNode(db, id, user.ID, req.SuggestTags); serr != "" {
				suggestWarning = serr
			} else if coined > 0 {
				notifyAdminsOfTagSuggestion(strings.Join(req.SuggestTags, ", "), user.ID)
			}
		}

		// Auto-create admin membership for the creator.
		memID := auth.NewUUIDv7()
		db.Exec(
			`INSERT INTO memberships (id, user_id, node_id, role, status) VALUES (?, ?, ?, 'admin', 'active')`,
			memID, user.ID, id,
		)

		// Fork governance repo for the new patch, absorb the creation form's
		// membership choices into the template's rules file, and sync the
		// rules into the DB cache. Without the sync, the rules in force are
		// invisible to every DB read path — the gap that left admin-decides
		// patches waiting out voting windows (docs/adr/041). Skipped entirely
		// when the fork fails; the startup backfill heals such nodes later.
		//
		// The fork comes before the lining, the order patch setup already
		// uses (claims.go): CreateDefaultLining mirrors the lining into the
		// repo, and there was no repo yet, so every creation logged a git
		// warning for a mirror the fork's own first commit then supplied.
		dataDir := governance.GetDataDir()
		if err := governance.ForkForNode(dataDir, id, req.Template); err != nil {
			log.Printf("warning: governance fork for node %s: %v", id, err)
			// Still cache complete default rules on the row — the INSERT
			// above leaves the column default, which predates the leadership
			// fields (migration 041). The startup backfill heals the git side
			// once the repo can be created.
			if err := governance.SyncConfigToDB(db, dataDir, id); err != nil {
				log.Printf("warning: governance config sync for node %s: %v", id, err)
			}
		} else {
			if rules, err := governance.ReadRules(dataDir, id); err == nil {
				rules.MembershipPolicy = req.MembershipPolicy
				if req.FollowerPermissions != nil {
					rules.FollowerPermissions = *req.FollowerPermissions
				}
				if _, err := governance.WriteRules(dataDir, id, rules, "Membership choices from patch creation"); err != nil {
					log.Printf("warning: absorb creation choices for node %s: %v", id, err)
				}
			}
			if err := governance.SyncRulesToDB(db, dataDir, id); err != nil {
				log.Printf("warning: sync governance rules for node %s: %v", id, err)
			}
		}

		// Auto-create default governance doc (lining). After the fork, so
		// the repo it mirrors into exists. Then the template's own
		// documents, which the fork has already written into the repo.
		CreateDefaultLining(db, id, user.ID)
		CreateTemplateDocs(db, id, req.Template, user.ID)

		// A patch born under an elected template adopts elected leadership
		// at birth. It does not hold an election at birth (docs/adr/098):
		// docs/adr/051's "adoption starts an election" is for a community
		// that already exists, and a founder alone has nobody to elect from
		// — the contest was one seat, opened the day the page was made,
		// attributed to the founder, and one the founder could not vote in.
		// The founder is seated for one term instead, and the calendar opens
		// the first real election a lead time before that term ends, as it
		// opens every one after. Silent on every other template and where
		// the venue is elsewhere.
		SeatFounder(db, id, user.ID, clientIP(r))

		auth.LogAuditEvent(db, user.ID, "node.create", "node", id, "{}", clientIP(r))
		auth.LogAuditEvent(db, user.ID, "membership.join", "membership", memID, `{"role":"admin","auto":true}`, clientIP(r))

		var n model.Node
		var linksJSON, fpJSON, gcJSON, apJSON string
		db.QueryRow(
			`SELECT id, owner_id, name, slug, description, latitude, longitude, address, COALESCE(timezone,'') AS timezone, website, COALESCE(image_url,''), COALESCE(image_alt,''), COALESCE(links,'[]'), COALESCE(follower_permissions,'{}'), COALESCE(governance_config,'{}'), visibility, membership_policy, COALESCE(appearance,''), founded_at, nonprofit, ai_use, image_ai, ai_work, created_at, updated_at
			 FROM nodes WHERE id = ?`, id,
		).Scan(&n.ID, &n.OwnerID, &n.Name, &n.Slug, &n.Description, &n.Latitude, &n.Longitude, &n.Address, &n.Timezone, &n.Website, &n.ImageURL, &n.ImageAlt, &linksJSON, &fpJSON, &gcJSON, &n.Visibility, &n.MembershipPolicy, &apJSON, &n.FoundedAt, &n.Nonprofit, &n.AIUse, &n.ImageAI, &n.AIWork, &n.CreatedAt, &n.UpdatedAt)
		scanNodeLinks(linksJSON, &n)
		scanFollowerPermissions(fpJSON, &n)
		scanGovernanceConfig(gcJSON, &n)
		scanAppearance(apJSON, &n)
		n.Tags = nodeTagNames(db, id)
		// The creator is this patch's admin by construction, so the chips
		// they just proposed come straight back.
		n.PendingTags = nodePendingTagNames(db, id)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if suggestWarning != "" {
			var payload map[string]interface{}
			if b, err := json.Marshal(n); err == nil {
				json.Unmarshal(b, &payload)
				payload["tag_warning"] = suggestWarning
				json.NewEncoder(w).Encode(payload)
				return
			}
		}
		json.NewEncoder(w).Encode(n)
	}
}

// validateFoundedAt checks a founding date (docs/adr/098): YYYY-MM-DD, and
// not after today in UTC. Returns "" when it is acceptable.
func validateFoundedAt(v string) string {
	d, err := time.Parse("2006-01-02", v)
	if err != nil || d.Format("2006-01-02") != v {
		return "founded_at must be a date like 2015-06-01"
	}
	if d.After(time.Now().UTC()) {
		return "founded_at cannot be in the future"
	}
	return ""
}

// UpdateNode handles PATCH /api/v1/nodes/{slug}.
func UpdateNode(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// Check permissions: admin on node or global admin.
		if user.Role != "admin" && !userHasNodeRole(db, user.ID, nodeID, "admin") {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}

		var req map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		allowedFields := map[string]bool{
			"name": true, "description": true,
			"latitude": true, "longitude": true, "address": true,
			"timezone": true,
			"website":  true, "links": true, "visibility": true,
			"appearance": true, "accept_event_suggestions": true,
			"notice_posting": true, "notice_replies_default": true,
			"public_member_list":       true,
			"public_governance_record": true,
			"image_url":                true, "image_alt": true,
			"moved_to": true, "founded_at": true,
			"nonprofit": true,
			"ai_use":    true, "image_ai": true, "ai_work": true,
			"added_by_hidden": true,
		}

		// The patch's address (docs/adr/2026-12-07-a-patch-can-change-its-address.md).
		// Asked first, so a refused name refuses the whole edit before
		// anything else in it is written. The rename itself happens after
		// the row's own update, below. slug is the current one even when the
		// request came in on an old address: middleware.RetiredSlugs
		// rewrote the path.
		rawSlug, slugPresent := req["slug"]
		newSlug, slugStatus, slugMsg := slugChangeFor(db, nodeID, slug, rawSlug, slugPresent)
		if slugStatus != 0 {
			writeJSONError(w, slugStatus, slugMsg)
			return
		}

		// When the group started (docs/adr/098). A date, never in the
		// future: it caps the voting tenure a patch may require, so a date
		// ahead of today would ask nothing of anyone until it arrived. ""
		// clears it back to "started with its row".
		if raw, present := req["founded_at"]; present {
			v, _ := raw.(string)
			if v = strings.TrimSpace(v); v == "" {
				req["founded_at"] = nil
			} else if msg := validateFoundedAt(v); msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			} else {
				req["founded_at"] = v
			}
		}

		// The moved-to pointer (docs/adr/090). Checked here, at the one write
		// path a patch has, because it renders as an href on the patch's own
		// page and on its card — the rule events.event_url follows
		// (docs/adr/079), plus the clause that a new home cannot be this
		// quilt. "" clears the pointer: a move called off is a move undone.
		// Website and links render as hrefs too, and are checked the same
		// way (node_links.go). A wrong shape is refused, never skipped: the
		// links column used to store whatever JSON it was sent.
		if raw, present := req["website"]; present {
			v, ok := raw.(string)
			if !ok && raw != nil {
				writeJSONError(w, http.StatusBadRequest, "website must be a link")
				return
			}
			v, msg := normalizeLinkURL(v)
			if msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
			req["website"] = v
		}
		if raw, present := req["links"]; present {
			links, msg := nodeLinksFromJSON(raw)
			if msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
			req["links"] = links
		}

		if raw, present := req["moved_to"]; present {
			v, _ := raw.(string)
			if msg := validateMovedTo(v); msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
			if v = strings.TrimSpace(v); v == "" {
				req["moved_to"] = nil
			} else {
				req["moved_to"] = v
			}
		}

		// Where this patch keeps time (docs/adr/045). Every event it hosts
		// inherits it unless the event says otherwise, and a zoneless feed
		// it attaches is read in it — so a name that doesn't resolve would
		// quietly move a whole calendar. "" clears it back to inheriting
		// the instance's.
		//
		// Changing it changes what every inheriting event *says*, and that
		// is never done in silence: see node_timezone.go, and the 409
		// below.
		var zonePlan *zoneChange
		if raw, present := req["timezone"]; present {
			tz, _ := raw.(string)
			tz = strings.TrimSpace(tz)
			if tz != "" && !settings.ValidTimezone(tz) {
				writeJSONError(w, http.StatusBadRequest, settings.BadTimezoneMessage)
				return
			}

			var storedZone string
			db.QueryRow(`SELECT COALESCE(timezone,'') FROM nodes WHERE id = ?`, nodeID).Scan(&storedZone)
			if strings.TrimSpace(storedZone) != tz {
				plan, err := planZoneChange(db, nodeID, storedZone, tz)
				if err != nil {
					http.Error(w, `{"error":"failed to read this patch's calendar"}`, http.StatusInternalServerError)
					return
				}
				if plan != nil {
					mode, _ := req["timezone_events"].(string)
					mode = strings.TrimSpace(mode)
					if mode != zoneKeepClock && mode != zoneKeepInstant {
						// Do not guess. The two answers move twenty people
						// to the wrong day in opposite directions, and only
						// the person who typed the times knows which one
						// they meant.
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(http.StatusConflict)
						subject := "events follow"
						if plan.EventsAffected == 1 {
							subject = "event follows"
						}
						json.NewEncoder(w).Encode(map[string]interface{}{
							"error": fmt.Sprintf(
								"%d %s this patch's timezone and would read as a different time. Say whether to keep their clock times or leave them where they are.",
								plan.EventsAffected, subject),
							"code":            "timezone_events_undecided",
							"from":            plan.From,
							"to":              plan.To,
							"events_affected": plan.EventsAffected,
							"choices":         []string{zoneKeepClock, zoneKeepInstant},
						})
						return
					}
					plan.Mode = mode
					zonePlan = plan
				}
			}

			if tz == "" {
				req["timezone"] = nil
			} else {
				req["timezone"] = tz
			}
		}

		// Same for visibility, which is editable here and CHECK-constrained
		// like the rest. membership_policy is not in allowedFields, so it has
		// no equivalent on this path.
		if raw, present := req["visibility"]; present {
			v, _ := raw.(string)
			if !oneOf(v, nodeVisibilities) {
				writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("visibility must be one of %s",
					strings.Join(nodeVisibilities, ", ")))
				return
			}
		}

		// The noticeboard's posting policy (docs/adr/081): checked here so a
		// bad value is a 400, not the CHECK constraint's 500.
		if raw, present := req["notice_posting"]; present {
			v, _ := raw.(string)
			if v != "admins" && v != "members" {
				http.Error(w, `{"error":"notice_posting must be admins or members"}`, http.StatusBadRequest)
				return
			}
		}
		if raw, present := req["notice_replies_default"]; present {
			if _, isBool := raw.(bool); !isBool {
				http.Error(w, `{"error":"notice_replies_default must be true or false"}`, http.StatusBadRequest)
				return
			}
		}
		// Whether AI made the description and the image
		// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). Absent
		// keeps the stored answer. A cleared image takes its answer with it,
		// so no label is left standing on a picture that is gone.
		aiFields := []string{"ai_use", "image_ai"}
		if raw, present := req["image_url"]; present {
			if u, _ := raw.(string); strings.TrimSpace(u) == "" {
				req["image_ai"] = nil
				aiFields = aiFields[:1]
			}
		}
		for _, field := range aiFields {
			if msg := checkPatchedAIAnswer(db, field, req); msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
		}
		// Whether the patch's work relies heavily on AI: true, false, or null
		// for not stated. An unclaimed patch carries no declaration
		// (docs/adr/039 holds it carries no governance either); the claim
		// is where it is first asked. A change is audited on its own line
		// below, so a patch cannot quietly drop the badge.
		var aiWorkBefore *bool
		aiWorkChanged := false
		if raw, present := req["ai_work"]; present {
			if _, isBool := raw.(bool); raw != nil && !isBool {
				http.Error(w, `{"error":"ai_work must be true, false or null"}`, http.StatusBadRequest)
				return
			}
			var status string
			if err := db.QueryRow("SELECT status, ai_work FROM nodes WHERE id = ?", nodeID).Scan(&status, &aiWorkBefore); err != nil {
				http.Error(w, `{"error":"failed to read node"}`, http.StatusInternalServerError)
				return
			}
			if status == "unclaimed" {
				http.Error(w, `{"error":"an unclaimed patch carries no AI work declaration; whoever claims it answers"}`, http.StatusBadRequest)
				return
			}
			after, _ := raw.(bool)
			aiWorkChanged = (aiWorkBefore == nil) != (raw == nil) || (aiWorkBefore != nil && raw != nil && *aiWorkBefore != after)
		}
		// Whether the patch's adder is named on their own profile
		// (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md,
		// decision 6). The owner's to refuse, so it is a plain setting under
		// this handler's gate. Omitted means unchanged: the settings form
		// spreads the node back into a wholesale PATCH. Nobody is notified;
		// the change is audited on its own line below, like ai_work.
		var addedByHiddenBefore bool
		addedByHiddenChanged := false
		if raw, present := req["added_by_hidden"]; present {
			after, isBool := raw.(bool)
			if !isBool {
				http.Error(w, `{"error":"added_by_hidden must be true or false"}`, http.StatusBadRequest)
				return
			}
			var status string
			if err := db.QueryRow("SELECT status, added_by_hidden FROM nodes WHERE id = ?", nodeID).Scan(&status, &addedByHiddenBefore); err != nil {
				http.Error(w, `{"error":"failed to read node"}`, http.StatusInternalServerError)
				return
			}
			// Refused while nobody runs the patch, as ai_work is: the
			// choice is the owner's, and whoever else may edit an unclaimed
			// listing must not be able to take a person's credit away.
			if status == "unclaimed" && after != addedByHiddenBefore {
				http.Error(w, `{"error":"an unclaimed patch has no owner to hide who added it"}`, http.StatusBadRequest)
				return
			}
			addedByHiddenChanged = addedByHiddenBefore != after
		}
		// Whether the organisation says it is a nonprofit (#448): a bool, so
		// a stray string is a 400 rather than the CHECK constraint's 500.
		if raw, present := req["nonprofit"]; present {
			if _, isBool := raw.(bool); !isBool {
				http.Error(w, `{"error":"nonprofit must be true or false"}`, http.StatusBadRequest)
				return
			}
		}

		// Who appears in the public member list (docs/adr/095). Checked here
		// for the same reason notice_posting is — a bad value should be a
		// 400 and not the CHECK constraint's 500 — and this is the only
		// write path, so this is the only place it can be checked.
		if raw, present := req["public_member_list"]; present {
			v, _ := raw.(string)
			if !oneOf(v, publicMemberListStates) {
				writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("public_member_list must be one of %s",
					strings.Join(publicMemberListStates, ", ")))
				return
			}
		}

		// The sibling control, checked in the same place and for the same
		// reason (docs/adr/2026-09-18-the-default-should-match-the-assumption.md).
		if raw, present := req["public_governance_record"]; present {
			v, _ := raw.(string)
			if !oneOf(v, publicGovernanceRecordStates) {
				writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("public_governance_record must be one of %s",
					strings.Join(publicGovernanceRecordStates, ", ")))
				return
			}
		}

		if msg := checkPatchedImage(db, "nodes", nodeID, req); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}

		var setClauses []string
		var args []interface{}
		tagsUpdated := false
		for field, val := range req {
			// tags live in node_tags, not a nodes column. Validate against
			// the vocabulary and replace the set; array order is the stored
			// (priority) order. Instance admins pass the permission check
			// above by design — they may seed any patch's tags, and a patch
			// admin's later edit simply wins (docs/adr/021).
			if field == "tags" {
				rawList, ok := val.([]interface{})
				if !ok {
					http.Error(w, `{"error":"tags must be an array of tag names"}`, http.StatusBadRequest)
					return
				}
				names := make([]string, 0, len(rawList))
				for _, rv := range rawList {
					name, ok := rv.(string)
					if !ok {
						http.Error(w, `{"error":"tags must be an array of tag names"}`, http.StatusBadRequest)
						return
					}
					names = append(names, name)
				}
				tagIDs, unknownTag := resolveTagIDs(db, names)
				if unknownTag != "" {
					writeJSONError(w, http.StatusBadRequest, "unknown tag: "+unknownTag)
					return
				}
				// Scoped to approved tags, so this wholesale replace cannot
				// delete a suggestion the form never knew about
				// (docs/adr/114).
				if err := setNodeTags(db, nodeID, tagIDs); err != nil {
					http.Error(w, `{"error":"failed to update tags"}`, http.StatusInternalServerError)
					return
				}
				tagsUpdated = true
				continue
			}
			if field == "suggest_tags" {
				rawList, ok := val.([]interface{})
				if !ok {
					http.Error(w, `{"error":"suggest_tags must be an array of tag names"}`, http.StatusBadRequest)
					return
				}
				names := make([]string, 0, len(rawList))
				for _, rv := range rawList {
					name, ok := rv.(string)
					if !ok {
						http.Error(w, `{"error":"suggest_tags must be an array of tag names"}`, http.StatusBadRequest)
						return
					}
					names = append(names, name)
				}
				coined, serr := suggestTagsForNode(db, nodeID, user.ID, names)
				if serr != "" {
					writeJSONError(w, http.StatusBadRequest, serr)
					return
				}
				if coined > 0 {
					notifyAdminsOfTagSuggestion(strings.Join(names, ", "), user.ID)
				}
				tagsUpdated = true
				continue
			}
			if !allowedFields[field] {
				continue
			}
			// links is stored as a JSON string in the DB
			if field == "links" {
				linksBytes, err := json.Marshal(val)
				if err != nil {
					continue
				}
				setClauses = append(setClauses, field+" = ?")
				args = append(args, string(linksBytes))
				continue
			}
			// latitude/longitude drive the map marker. A number in range sets
			// the position; an explicit null clears it (unset position = off
			// the map — there is no show_on_map flag). Out-of-range or
			// non-numeric values are rejected, not stored.
			if field == "latitude" || field == "longitude" {
				coord, err := validateCoordinate(field, val)
				if err != nil {
					writeJSONError(w, http.StatusBadRequest, err.Error())
					return
				}
				setClauses = append(setClauses, field+" = ?")
				args = append(args, coord)
				continue
			}
			// appearance is shape-validated and stored as canonical JSON
			// (or NULL when cleared back to unset).
			if field == "appearance" {
				apStr, err := normalizeAppearance(val)
				if err != nil {
					writeJSONError(w, http.StatusBadRequest, err.Error())
					return
				}
				setClauses = append(setClauses, field+" = ?")
				args = append(args, apStr)
				continue
			}
			setClauses = append(setClauses, field+" = ?")
			args = append(args, val)
		}

		if len(setClauses) == 0 && !tagsUpdated && newSlug == "" {
			http.Error(w, `{"error":"no valid fields to update"}`, http.StatusBadRequest)
			return
		}

		setClauses = append(setClauses, "updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')")
		args = append(args, nodeID)

		_, err := db.Exec(
			fmt.Sprintf("UPDATE nodes SET %s WHERE id = ?", strings.Join(setClauses, ", ")),
			args...,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to update node"}`, http.StatusInternalServerError)
			return
		}

		if newSlug != "" {
			if err := renameNodeSlug(db, nodeID, slug, newSlug); err != nil {
				if errors.Is(err, errSlugTaken) {
					writeJSONError(w, http.StatusConflict, "That address is taken")
					return
				}
				http.Error(w, `{"error":"failed to change the address"}`, http.StatusInternalServerError)
				return
			}
		}

		// The events move only once the patch's own row says where it
		// keeps time — see applyZoneChange on which half-state is
		// survivable.
		if zonePlan != nil {
			if err := applyZoneChange(db, zonePlan); err != nil {
				http.Error(w, `{"error":"the timezone saved, but this patch's events could not be moved"}`, http.StatusInternalServerError)
				return
			}
		}

		// Which settings this edit touched, by name.
		//
		// This logged a literal "{}" and the comment three lines down already
		// said what that costs: the entry "cannot tell a patch that renamed
		// itself from one that moved four rehearsals by five hours". The bill
		// came due when the September migration retracted public_member_list
		// on every patch. Its own note accepts that some patches had chosen
		// `everyone` deliberately and are being overridden, says they "cannot
		// be identified: node.update is audited with an empty '{}' detail",
		// and hands the telling to the operator — who had no way to produce
		// the list, because this line had thrown it away.
		//
		// Field names only, never values. The question is which control moved,
		// and the values here run to whole descriptions and appearance blobs;
		// an audit row is not the place to copy them. Sorted so two edits of
		// the same fields read the same.
		without := actingWithoutRole(db, user, nodeID)
		auth.LogAuditEventJSON(db, user.ID, "node.update", "node", nodeID,
			reachDetail(changedFields(req, allowedFields), without), clientIP(r))
		if aiWorkChanged {
			auth.LogAuditEventJSON(db, user.ID, "node.ai_work_set", "node", nodeID,
				reachDetail(map[string]any{"from": aiWorkBefore, "to": req["ai_work"]}, without), clientIP(r))
		}
		if addedByHiddenChanged {
			auth.LogAuditEventJSON(db, user.ID, "node.added_by_hidden_set", "node", nodeID,
				reachDetail(map[string]any{"from": addedByHiddenBefore, "to": req["added_by_hidden"]}, without), clientIP(r))
		}
		if newSlug != "" {
			auth.LogAuditEventJSON(db, user.ID, "node.slug_changed", "node", nodeID,
				reachDetail(map[string]any{"from": slug, "to": newSlug}, without), clientIP(r))
		}
		if zonePlan != nil {
			// Its own entry, because "node.update" with an empty detail
			// blob cannot tell a patch that renamed itself from one that
			// moved four rehearsals by five hours.
			auth.LogAuditEventJSON(db, user.ID, "node.timezone", "node", nodeID, reachDetail(map[string]any{
				"from": zonePlan.From, "to": zonePlan.To, "mode": zonePlan.Mode,
				"events_affected": zonePlan.EventsAffected, "events_moved": zonePlan.EventsMoved,
			}, without), clientIP(r))
		}

		var n model.Node
		var linksJSON, fpJSON, gcJSON, apJSON string
		db.QueryRow(
			`SELECT id, owner_id, name, slug, description, latitude, longitude, address, COALESCE(timezone,'') AS timezone, website, COALESCE(image_url,''), COALESCE(image_alt,''), COALESCE(links,'[]'), COALESCE(follower_permissions,'{}'), COALESCE(governance_config,'{}'), visibility, membership_policy, COALESCE(appearance,''), notice_posting, notice_replies_default, COALESCE(moved_to,''), founded_at, nonprofit, ai_use, image_ai, ai_work, created_at, updated_at
			 FROM nodes WHERE id = ?`, nodeID,
		).Scan(&n.ID, &n.OwnerID, &n.Name, &n.Slug, &n.Description, &n.Latitude, &n.Longitude, &n.Address, &n.Timezone, &n.Website, &n.ImageURL, &n.ImageAlt, &linksJSON, &fpJSON, &gcJSON, &n.Visibility, &n.MembershipPolicy, &apJSON, &n.NoticePosting, &n.NoticeRepliesDefault, &n.MovedTo, &n.FoundedAt, &n.Nonprofit, &n.AIUse, &n.ImageAI, &n.AIWork, &n.CreatedAt, &n.UpdatedAt)
		scanNodeLinks(linksJSON, &n)
		scanFollowerPermissions(fpJSON, &n)
		scanGovernanceConfig(gcJSON, &n)
		scanAppearance(apJSON, &n)
		n.Tags = nodeTagNames(db, nodeID)
		n.PendingTags = nodePendingTagNames(db, nodeID)

		w.Header().Set("Content-Type", "application/json")
		if zonePlan == nil {
			json.NewEncoder(w).Encode(n)
			return
		}
		// The node stays at the top level — every existing caller decodes
		// it straight into a Node — and the report rides alongside it, so
		// the page that asked the question can say what the answer did.
		body, err := json.Marshal(n)
		if err != nil {
			json.NewEncoder(w).Encode(n)
			return
		}
		var merged map[string]json.RawMessage
		if err := json.Unmarshal(body, &merged); err != nil {
			json.NewEncoder(w).Encode(n)
			return
		}
		if raw, err := json.Marshal(zonePlan); err == nil {
			merged["timezone_change"] = raw
		}
		json.NewEncoder(w).Encode(merged)
	}
}

// DeleteNode handles DELETE /api/v1/nodes/{slug}.
func DeleteNode(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// Require admin role on node or global admin.
		if user.Role != "admin" && !userHasNodeRole(db, user.ID, nodeID, "admin") {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}

		// archived_from remembers what restore returns the patch to
		// (docs/adr/034); the RHS status reads the pre-update row.
		_, err := db.Exec("UPDATE nodes SET archived_from = status, status = 'archived', updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?", nodeID)
		if err != nil {
			http.Error(w, `{"error":"failed to archive node"}`, http.StatusInternalServerError)
			return
		}

		auth.LogAuditEventJSON(db, user.ID, "node.delete", "node", nodeID,
			reachDetail(nil, actingWithoutRole(db, user, nodeID)), clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}
}

// changedFields is the JSON detail for a node.update audit entry: the
// allowed field names the request actually carried, sorted.
//
// Only allowed ones, because an unknown key is ignored by the update and
// recording it would claim an edit that never happened.
func changedFields(req map[string]interface{}, allowed map[string]bool) map[string]any {
	var names []string
	for k := range req {
		if allowed[k] {
			names = append(names, k)
		}
	}
	if len(names) == 0 {
		return nil
	}
	sort.Strings(names)
	return map[string]any{"fields": names}
}

// writeNodeNotFound answers a slug this endpoint will not serve.
//
// Still a 404, and still one for almost everybody: docs/adr/034 makes the
// refusal of an archived patch absolute on every slug route, and that does
// not change. What changes is what the patch's own admin is told.
//
// A printmaker archived a duplicate of her press by accident. A year later
// she found it in her personal export, still carrying an election, and every
// door she tried said the patch did not exist. She was its admin, and the
// only fact she needed was the one the product was withholding from the one
// person it could not be withheld from for anybody's protection: it is here,
// it is archived, and an instance admin is who brings it back.
//
// The extra field is only ever sent to an active admin of that patch or an
// instance admin, so a stranger probing slugs learns exactly what they
// learned before.
func writeNodeNotFound(db *database.DB, w http.ResponseWriter, viewer *model.User, slug string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)

	if viewer != nil {
		var id, name string
		err := db.QueryRow(
			`SELECT id, name FROM nodes WHERE slug = ? AND status = 'archived' AND removed_at IS NULL`, slug,
		).Scan(&id, &name)
		if err == nil && (viewer.Role == "admin" || userHasNodeRole(db, viewer.ID, id, "admin")) {
			json.NewEncoder(w).Encode(map[string]interface{}{
				"error":    "patch archived",
				"archived": true,
				"name":     name,
			})
			return
		}
	}
	json.NewEncoder(w).Encode(map[string]string{"error": "node not found"})
}
