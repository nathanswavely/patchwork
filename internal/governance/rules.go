package governance

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// GovernanceRules is the complete governance configuration stored in governance-rules.json.
type GovernanceRules struct {
	// Decision making
	DecisionMethod      string `json:"decision_method"`
	QuorumPercent       int    `json:"quorum_percent"`
	DefaultVoteDuration int    `json:"default_vote_duration_hours"`
	AmendmentThreshold  string `json:"amendment_threshold"`
	AmendmentAutoApply  bool   `json:"amendment_auto_apply"`
	MinVotingTenureDays int    `json:"min_voting_tenure_days"`
	// SubjectRecusal bars a proposal's subject from voting on it
	// (docs/adr/051).
	SubjectRecusal bool `json:"subject_recusal"`

	// Leadership & succession
	LeadershipModel string `json:"leadership_model"`
	// LeadershipVenue: where admins are chosen (docs/adr/052).
	LeadershipVenue string `json:"leadership_venue"`
	// ProposalVenue: where the things proposals are about get decided
	// (docs/adr/053). Elsewhere removes the ballot and gates amendment
	// attestation.
	ProposalVenue string `json:"proposal_venue"`
	// VenueNote: where and when the patch meets to decide, when either venue
	// is elsewhere (docs/adr/2026-11-11-a-patch-that-meets-elsewhere-says-where.md).
	VenueNote string `json:"venue_note"`
	// NominationDays: how long an election takes nominations (docs/adr/051).
	NominationDays   int    `json:"nomination_days"`
	SuccessionMethod string `json:"succession_method"`
	SuccessionPolicy string `json:"succession_policy"`
	AdminTermMonths  int    `json:"admin_term_months"`
	MaxAdmins        int    `json:"max_admins"`
	InactivityDays   int    `json:"inactivity_days"`

	// Membership
	MembershipPolicy    string                    `json:"membership_policy"`
	FollowerPermissions model.FollowerPermissions `json:"follower_permissions"`
}

// DefaultRules returns the default governance rules.
func DefaultRules() *GovernanceRules {
	return &GovernanceRules{
		DecisionMethod:      "majority",
		QuorumPercent:       0,
		DefaultVoteDuration: 72,
		AmendmentThreshold:  "majority",
		AmendmentAutoApply:  true,
		MinVotingTenureDays: 0,
		SubjectRecusal:      false,
		LeadershipModel:     "maintainer",
		LeadershipVenue:     "patchwork",
		ProposalVenue:       "patchwork",
		// 14 days is the shipped succession plan's own nomination period.
		NominationDays:   14,
		SuccessionMethod: "admin_nominate",
		SuccessionPolicy: "longest_tenure",
		AdminTermMonths:  0,
		MaxAdmins:        3,
		InactivityDays:   90,
		MembershipPolicy: "open",
		// Charters is the one of these four that is off by default
		// (docs/adr/116). The other three govern what a follower sees of a
		// patch's public life; this one hands over the charters the patch
		// chose not to publish, and following costs nothing and asks nobody.
		// It shipped on, from a time when the key also gated published
		// charters, and stayed on after docs/adr/036 narrowed it to the
		// members-only shelf — so every patch granted it without ever
		// deciding to. A patch that wants it says so.
		FollowerPermissions: model.FollowerPermissions{
			Events:    true,
			Proposals: true,
			Charters:  false,
			Members:   true,
		},
	}
}

// TemplateRules returns the rules a governance template ships in its
// governance-rules.json, read over DefaultRules() exactly as ReadRules reads
// a node's file, so a field the template omits takes the shipped default. An
// unknown template is an error rather than a fallback: ForkForNode falls
// back to casual for a name it does not know, and a caller asking what a
// template says should learn it asked about nothing.
func TemplateRules(template string) (*GovernanceRules, error) {
	content, ok := templateFiles(template)["governance-rules.json"]
	if !ok {
		return nil, fmt.Errorf("governance template %q has no governance-rules.json", template)
	}
	rules := DefaultRules()
	if err := json.Unmarshal([]byte(content), rules); err != nil {
		return nil, fmt.Errorf("parse %s template rules: %w", template, err)
	}
	return rules, nil
}

// ReadRules reads the governance rules from the git repo for a node.
//
// A repo that has never had a rules file answers the defaults, which is what
// such a patch has always run on. Anything else that goes wrong, a git or I/O
// failure or a file that does not parse, is an error: answering defaults
// there would let a sync quietly reset a patch that chose other rules.
func ReadRules(dataDir, nodeID string) (*GovernanceRules, error) {
	content, err := GetDocument(dataDir, nodeID, "governance-rules.json")
	if errors.Is(err, object.ErrFileNotFound) {
		return DefaultRules(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("read governance rules for %s: %w", nodeID, err)
	}

	rules := DefaultRules()
	if err := json.Unmarshal([]byte(content), rules); err != nil {
		return nil, fmt.Errorf("parse governance rules for %s: %w", nodeID, err)
	}

	return rules, nil
}

// WriteRules marshals rules to governance-rules.json and commits it directly
// to the node repo's main branch. Returns the commit SHA. The write is
// skipped (empty SHA, nil error) when the file already holds this content,
// so callers can invoke it unconditionally without minting no-op commits.
func WriteRules(dataDir, nodeID string, rules *GovernanceRules, message string) (string, error) {
	b, err := json.MarshalIndent(rules, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal rules: %w", err)
	}
	content := string(b) + "\n"
	if current, err := GetDocument(dataDir, nodeID, "governance-rules.json"); err == nil && current == content {
		return "", nil
	}
	return DirectEdit(dataDir, nodeID, "governance-rules.json", content, "Patchwork System", "system@patchwork.local", message)
}

// MarshalConfig renders the governance_config cache column value for a rule
// set. It is the one place the cache's shape is decided: every writer of
// nodes.governance_config — creation, the amendment apply paths, the seed —
// goes through it, so a hand-written literal that disagrees with the rules
// file has nowhere to come from.
func MarshalConfig(rules *GovernanceRules) (string, error) {
	gcJSON, err := json.Marshal(model.GovernanceConfig{
		DecisionMethod:      rules.DecisionMethod,
		QuorumPercent:       rules.QuorumPercent,
		DefaultVoteDuration: rules.DefaultVoteDuration,
		AmendmentThreshold:  rules.AmendmentThreshold,
		AmendmentAutoApply:  rules.AmendmentAutoApply,
		SuccessionPolicy:    rules.SuccessionPolicy,
		MinVotingTenureDays: rules.MinVotingTenureDays,
		SubjectRecusal:      rules.SubjectRecusal,
		LeadershipModel:     rules.LeadershipModel,
		LeadershipVenue:     rules.LeadershipVenue,
		ProposalVenue:       rules.ProposalVenue,
		VenueNote:           rules.VenueNote,
		NominationDays:      rules.NominationDays,
		SuccessionMethod:    rules.SuccessionMethod,
		AdminTermMonths:     rules.AdminTermMonths,
		MaxAdmins:           rules.MaxAdmins,
		InactivityDays:      rules.InactivityDays,
	})
	if err != nil {
		return "", fmt.Errorf("marshal governance_config: %w", err)
	}
	return string(gcJSON), nil
}

// SyncConfigToDB writes only the governance_config cache column from the
// node's git rules (defaults when no repo exists yet at creation time). Unlike
// SyncRulesToDB it leaves membership_policy and follower_permissions alone —
// at creation those are the creator's form choices, which a template must not
// override.
func SyncConfigToDB(db *database.DB, dataDir, nodeID string) error {
	rules, err := ReadRules(dataDir, nodeID)
	if err != nil {
		if errors.Is(err, git.ErrRepositoryNotExists) || errors.Is(err, os.ErrNotExist) {
			rules = DefaultRules()
		} else {
			return err
		}
	}
	gcJSON, err := MarshalConfig(rules)
	if err != nil {
		return err
	}
	_, err = db.Exec("UPDATE nodes SET governance_config = ? WHERE id = ?", gcJSON, nodeID)
	return err
}

// SyncRulesToDB syncs the governance rules from git into the database cache columns.
func SyncRulesToDB(db *database.DB, dataDir, nodeID string) error {
	rules, err := ReadRules(dataDir, nodeID)
	if err != nil {
		return err
	}

	gcJSON, err := MarshalConfig(rules)
	if err != nil {
		return err
	}

	fpJSON, err := json.Marshal(rules.FollowerPermissions)
	if err != nil {
		return fmt.Errorf("marshal follower_permissions: %w", err)
	}

	_, err = db.Exec(
		"UPDATE nodes SET governance_config = ?, membership_policy = ?, follower_permissions = ? WHERE id = ?",
		gcJSON, rules.MembershipPolicy, string(fpJSON), nodeID,
	)
	return err
}
