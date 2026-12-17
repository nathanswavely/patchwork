package handler

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"log"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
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
		if err := json.Unmarshal([]byte(linksJSON), &n.Links); err != nil {
			log.Printf("node links: reading the stored list: %v", err)
		}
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
		if err := json.Unmarshal([]byte(fpJSON), fp); err != nil {
			log.Printf("node follower permissions: reading the stored value: %v", err)
		}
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
	// Logo is the one square of the block that shows the patch's logo
	// (docs/adr/2026-12-17-a-patch-may-wear-its-logo.md), nil for none.
	Logo *draftLogo `json:"logo,omitempty"`
}

// draftLogo is a square of whole cells: its top-left cell and how many
// cells it spans each way. At most half the grid each way, so a logo is
// never more than a quarter of its block.
type draftLogo struct {
	Col  int `json:"col"`
	Row  int `json:"row"`
	Span int `json:"span"`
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
		if err := json.Unmarshal([]byte(gcJSON), gc); err != nil {
			log.Printf("node governance config: reading the stored value: %v", err)
		}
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
	if err := db.QueryRow("SELECT id FROM nodes WHERE slug = ? AND status IN ('active','unclaimed') AND removed_at IS NULL", slug).Scan(&id); err != nil && err != sql.ErrNoRows {
		log.Printf("node id from slug: %v", err)
		return ""
	}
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
	if err := db.QueryRow(
		fmt.Sprintf("SELECT COUNT(*) FROM memberships WHERE user_id = ? AND node_id = ? AND status = 'active' AND role IN (%s)", strings.Join(placeholders, ",")),
		args...,
	).Scan(&count); err != nil {
		// A failed read denies: no role is granted on a guess.
		log.Printf("node role check: %v", err)
		return false
	}
	return count > 0
}
