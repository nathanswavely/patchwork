package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"log"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// GetGovernanceRules handles GET /api/v1/nodes/{slug}/governance/rules.
// Reads governance config from the DB cache and returns the combined rules.
func GetGovernanceRules(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")

		var gcJSON, membershipPolicy, fpJSON string
		err := db.QueryRow(
			`SELECT COALESCE(governance_config,'{}'), membership_policy, COALESCE(follower_permissions,'{}')
			 FROM nodes WHERE slug = ? AND status IN ('active','unclaimed') AND removed_at IS NULL`, slug,
		).Scan(&gcJSON, &membershipPolicy, &fpJSON)
		if err != nil {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// Parse the DB-cached values into the combined rules response.
		// The editor spreads this answer back into its next save, so defaults
		// standing in for a value that could not be read would be written over
		// the patch's real rules.
		var gc model.GovernanceConfig
		if err := json.Unmarshal([]byte(gcJSON), &gc); err != nil {
			log.Printf("governance: parsing governance config of patch %s: %v", slug, err)
			http.Error(w, `{"error":"failed to list governance docs"}`, http.StatusInternalServerError)
			return
		}

		var fp model.FollowerPermissions
		if err := json.Unmarshal([]byte(fpJSON), &fp); err != nil {
			log.Printf("governance: parsing follower permissions of patch %s: %v", slug, err)
			http.Error(w, `{"error":"failed to list governance docs"}`, http.StatusInternalServerError)
			return
		}

		// Every field, not the subset this endpoint used to send.
		//
		// The rules editor builds its submission by spreading what it loaded
		// here and overwriting the handful of keys it edits — "the rules file
		// is whole-document, not a patch." That only works if what it loaded
		// is whole. It wasn't: leadership_model, both venues, subject_recusal,
		// the term and inactivity numbers and the nomination window were all
		// omitted, so they never reached the editor to be spread back, and
		// SyncRulesToDB read the resulting file over DefaultRules(). Changing
		// a quorum silently reset an elected patch to `maintainer` and a
		// patch that decides at meetings back to deciding in Patchwork —
		// governance the community never chose, applied by an edit to
		// something else.
		rules := governance.GovernanceRules{
			DecisionMethod:      gc.DecisionMethod,
			QuorumPercent:       gc.QuorumPercent,
			DefaultVoteDuration: gc.DefaultVoteDuration,
			AmendmentThreshold:  gc.AmendmentThreshold,
			AmendmentAutoApply:  gc.AmendmentAutoApply,
			MinVotingTenureDays: gc.MinVotingTenureDays,
			SubjectRecusal:      gc.SubjectRecusal,
			LeadershipModel:     gc.LeadershipModel,
			LeadershipVenue:     gc.LeadershipVenue,
			ProposalVenue:       gc.ProposalVenue,
			VenueNote:           gc.VenueNote,
			NominationDays:      gc.NominationDays,
			SuccessionMethod:    gc.SuccessionMethod,
			SuccessionPolicy:    gc.SuccessionPolicy,
			AdminTermMonths:     gc.AdminTermMonths,
			MaxAdmins:           gc.MaxAdmins,
			InactivityDays:      gc.InactivityDays,
			MembershipPolicy:    membershipPolicy,
			FollowerPermissions: fp,
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(rules); err != nil {
			log.Printf("governance: writing rules for patch %s: %v", slug, err)
		}
	}
}

// governanceFilename converts a governance doc title to a kebab-case .md
// filename. The mapping itself lives in internal/governance, which needs it
// to rebuild a repo from the canonical rows (docs/adr/084); a second copy of
// it here would be a second answer to "which git file is this row's history".
func governanceFilename(title string) string {
	return governance.Filename(title)
}

// titleFromGovernanceFilename inverts governanceFilename well enough for a
// display title: "community-standards.md" -> "Community Standards".
func titleFromGovernanceFilename(filename string) string {
	name := strings.TrimSuffix(filename, ".md")
	words := strings.Split(name, "-")
	for i, w := range words {
		if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}
