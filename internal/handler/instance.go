package handler

import (
	"log"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

type InstanceResponse struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Domain      string `json:"domain"`
	// A second, shorter name the operator points at this quilt for links
	// (docs/adr/2026-12-06-a-short-domain-is-a-way-in.md). Empty when
	// there is none. https://{short_domain}/{slug} redirects to that
	// patch's page here; nothing is served on it.
	ShortDomain string            `json:"short_domain"`
	IconURL     string            `json:"icon_url"`
	Geography   InstanceGeography `json:"geography"`
	Branding    InstanceBranding  `json:"branding"`
	Stats       InstanceStats     `json:"stats"`
	Tags        []string          `json:"tags"`
	Version     string            `json:"version"`
	MultiQuilt  bool              `json:"multi_quilt"`
	Federation  bool              `json:"federation"`
	Modules     map[string]bool   `json:"modules"`
	Submissions bool              `json:"submissions_enabled"`
	// Whether the forms ask if AI made a post: "off", "optional" or
	// "required" (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md).
	AIDisclosure string `json:"ai_disclosure"`
	// Whether this quilt can send mail. Signup reads it to decide which
	// floor an account gets — a magic-link address, or recovery codes
	// (docs/adr/071) — and the sign-in page to decide whether offering to
	// email a link is honest. It says nothing about who the mail server is.
	EmailEnabled bool `json:"email_enabled"`
	// Whether a new account needs an invite link
	// (docs/adr/2026-12-04-a-quilt-can-take-new-accounts-by-invitation-only.md).
	// Public so a visitor learns it before typing an address. It is about
	// accounts on the quilt, never about joining a patch.
	InviteOnly bool `json:"invite_only"`
	// Whether the quilt reaches out to the people its unclaimed patches
	// are about: an admin's intro, and a visitor's "know who runs this?"
	// link (docs/adr/2026-12-05-anyone-can-tell-the-owner.md). One switch
	// for both, so a quilt that writes to nobody who did not ask first
	// does not ask its visitors to do it instead.
	OutreachEnabled bool `json:"outreach_enabled"`
	// Whether the stewards keep a What's new page
	// (docs/adr/2026-12-09-a-release-is-news-for-admins-and-a-page-for-everyone-else.md).
	// The footer links to it only when this is true; with nothing written
	// the page is a 404.
	WhatsNew bool `json:"whats_new"`
	// Neighbor quilts are the instance's public statement of adjacency
	// (docs/adr/024) — visible to every visitor, anonymous included.
	NeighborQuilts []NeighborQuiltPublic `json:"neighbor_quilts"`
	// The Label's cross-quilt-safe summary: steward count, monthly total,
	// staleness — never handles (docs/adr/023).
	Label LabelSummary `json:"label"`
	// The one patch this quilt offers a newcomer to join, or null
	// (docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md).
	// Present only while the offer would be true for anybody: the patch
	// is active, public, not moved, and takes members. It says nothing
	// about the viewer, whose own standing a client reads from the patch.
	HomePatch *HomePatchPublic `json:"home_patch"`
}

// NeighborQuiltPublic is the anonymous-visible shape of a neighbor quilt.
type NeighborQuiltPublic struct {
	URL  string `json:"url"`
	Name string `json:"name"`
}

type InstanceGeography struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Radius    float64 `json:"radius"`
	// Where this quilt keeps time (docs/adr/045). Public because it is
	// the same claim the coordinates make, and because the event form
	// needs a sensible default before a patch is chosen — and because a
	// quilt reading us cross-origin renders our events and would
	// otherwise have to guess.
	Timezone string `json:"timezone"`
}

type InstanceBranding struct {
	Color   string `json:"color"`
	LogoURL string `json:"logo_url"`
}

type InstanceStats struct {
	NodeCount   int `json:"node_count"`
	EventCount  int `json:"event_count"`
	MemberCount int `json:"member_count"`
}

// Instance returns a handler that serves full instance metadata.
func Instance(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Public counts describe what a visitor can actually discover: the
		// same set the quilt (tree handler) renders — live public patches
		// and their live public events.
		var stats InstanceStats
		if err := db.QueryRow("SELECT COUNT(*) FROM nodes WHERE status IN ('active','unclaimed') AND removed_at IS NULL AND visibility = 'public'").Scan(&stats.NodeCount); err != nil {
			log.Printf("instance: count nodes: %v", err)
		}
		if err := db.QueryRow(
			`SELECT COUNT(*) FROM events e JOIN nodes n ON n.id = e.node_id
			 WHERE e.status = 'active' AND e.removed_at IS NULL AND e.visibility = 'public'
			   AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL AND n.visibility = 'public'`,
		).Scan(&stats.EventCount); err != nil {
			log.Printf("instance: count events: %v", err)
		}
		if err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&stats.MemberCount); err != nil {
			log.Printf("instance: count users: %v", err)
		}

		// Aggregate unique tags across live public nodes. Approved only: a pending
		// word is one patch admin's request, not the quilt's (docs/adr/114), and a
		// tag used only on private/archived/removed patches must not leak here.
		var tags []string
		tagRows, err := db.Query(`
			SELECT DISTINCT t.name
			FROM tags t
			JOIN node_tags nt ON t.id = nt.tag_id
			JOIN nodes n ON n.id = nt.node_id
			WHERE t.status = 'approved'
			  AND n.status IN ('active','unclaimed')
			  AND n.removed_at IS NULL
			  AND n.visibility = 'public'
			ORDER BY t.name`)
		if err == nil {
			defer tagRows.Close()
			for tagRows.Next() {
				var tag string
				if tagRows.Scan(&tag) == nil {
					tags = append(tags, tag)
				}
			}
		}
		if tags == nil {
			tags = []string{}
		}

		neighbors := []NeighborQuiltPublic{}
		if list, err := loadNeighborQuilts(db); err == nil {
			for _, q := range list {
				neighbors = append(neighbors, NeighborQuiltPublic{URL: q.URL, Name: q.Name})
			}
		}

		resp := InstanceResponse{
			// Name and description honor the admin-UI overrides
			// (docs/adr/014); patchwork.yaml is the bootstrap default.
			Name:        settings.EffectiveName(db, cfg),
			Description: settings.EffectiveDescription(db, cfg),
			Domain:      cfg.Instance.Domain,
			ShortDomain: cfg.Instance.ShortDomain,
			IconURL:     "/api/v1/instance/icon",
			Geography: InstanceGeography{
				Latitude:  cfg.Geographic.Latitude,
				Longitude: cfg.Geographic.Longitude,
				Radius:    cfg.Geographic.Radius,
				Timezone:  settings.EffectiveTimezone(db),
			},
			Branding: InstanceBranding{
				Color:   cfg.Branding.Color,
				LogoURL: cfg.Branding.LogoURL,
			},
			Stats:           stats,
			Tags:            tags,
			EmailEnabled:    cfg.SMTP.Configured(),
			InviteOnly:      settings.InviteOnly(db),
			OutreachEnabled: settings.OutreachEnabled(db),
			WhatsNew:        settings.HasWhatsNew(db),
			Version:         Version,
			MultiQuilt:      cfg.MultiQuilt,
			Federation:      cfg.Federation.Enabled,
			// Module toggles are hints for the SPA (which views to offer);
			// the underlying data endpoints stay available.
			Modules: map[string]bool{
				"map":        cfg.Modules.Map,
				"governance": cfg.Modules.Governance,
				"ledger":     cfg.Modules.Ledger,
			},
			Submissions:    cfg.Submissions.Enabled,
			AIDisclosure:   settings.AIDisclosure(db),
			NeighborQuilts: neighbors,
			Label:          labelSummary(db),
			HomePatch:      publicHomePatch(db),
		}

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, resp)
	}
}
