package handler

import (
	"encoding/json"
	"fmt"
	"log"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// syncRulesAndNotify writes a merged rules change into the node's config cache
// and tells the patch its rules moved.
//
// `governance.rules_changed` was declared in the notification registry when
// the registry was written and never once fired, so changing a patch's rules
// notified nobody — the one governance event that changes what every future
// vote means was the only one that went out silently.
//
// It also carries the news a vote in flight cannot: since docs/adr/047, an
// open proposal is judged by the terms it opened with, so a rules change does
// not reach the votes already running. That case gets its own type and its own
// urgency — see rulesChangeNotice. The people who just lost eligibility will
// notice on their own; the people who just gained it and find no vote buttons
// on the proposals in front of them have been told the truth twice and shown a
// contradiction, and they are who that message is really for.
//
// Only the governance paths call this — a proposal applying, an amendment
// auto-applying, an admin's direct change. Setup-time syncs (claiming a patch,
// choosing a template, the startup backfill) establish rules rather than
// change them, and firing there would mail every member on every boot.
// `causedBy` is the proposal making the change, excluded from the count of
// votes left behind. On the direct-change path the sync runs before the
// proposal's status moves off 'open', so without this a rules change reports
// itself as a vote its own terms no longer reach.
func syncRulesAndNotify(db *database.DB, dataDir, nodeID, actorID, causedBy string) error {
	var before string
	if err := db.QueryRow("SELECT COALESCE(governance_config,'') FROM nodes WHERE id = ?", nodeID).Scan(&before); err != nil {
		log.Printf("governance rules notice: read config before sync for %s: %v", nodeID, err)
	}

	if err := governance.SyncRulesToDB(db, dataDir, nodeID); err != nil {
		return err
	}

	var after string
	if err := db.QueryRow("SELECT COALESCE(governance_config,'') FROM nodes WHERE id = ?", nodeID).Scan(&after); err != nil {
		log.Printf("governance rules notice: read config after sync for %s: %v", nodeID, err)
	}
	if after == before {
		// A merge that touched no rule is not a rules change. Amendments to
		// prose documents come through here too.
		return nil
	}

	var slug, name string
	if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&slug, &name); err != nil {
		log.Printf("governance rules notice: lookup node %s: %v", nodeID, err)
	}

	// Adopting elected leadership starts an election (docs/adr/051). This is
	// the honest trigger and the only one: nobody calls an election, so the
	// rules change that makes a patch elected is what opens its first contest.
	// Idempotent, and silent where the model did not change or the venue is
	// elsewhere.
	if leadershipModelOf(before) != "elected" && leadershipModelOf(after) == "elected" {
		StartElectionOnAdoption(db, nodeID)
	}

	notifType, body := rulesChangeNotice(db, nodeID, after, causedBy)
	notify(notifications.Event{
		Type:     notifType,
		NodeID:   nodeID,
		NodeSlug: slug,
		NodeName: name,
		ActorID:  actorID,
		EntityID: nodeID,
		Title:    "Rules changed in " + name,
		Body:     body,
		Link:     weblink.PatchGovernance(slug),
	})
	return nil
}

// rulesChangeNotice picks which of the two rules-change notifications this edit
// is, and what it says.
//
// They are separate types so a member can mute the routine one without losing
// the urgent one — preferences key on the type — and so only the urgent one
// mails by default, since email follows PriorityHigh. Exactly one fires per
// edit: a mid-vote change is still a rules change, and saying it twice is how
// people learn to ignore both.
func rulesChangeNotice(db *database.DB, nodeID, newConfig, causedBy string) (notifications.NotificationType, string) {
	stillRunning := proposalsUnderOldTerms(db, nodeID, newConfig, causedBy)
	if stillRunning == 0 {
		return notifications.GovernanceRulesChanged,
			"This patch's governance rules have changed."
	}
	if stillRunning == 1 {
		return notifications.GovernanceRulesChangedMidVote,
			"This patch's governance rules have changed. One vote is already " +
				"open and keeps the rules it started under, including who may vote in it."
	}
	return notifications.GovernanceRulesChangedMidVote, fmt.Sprintf(
		"This patch's governance rules have changed. %d votes are already open and "+
			"keep the rules they started under, including who may vote in them.",
		stillRunning,
	)
}

// proposalsUnderOldTerms counts the open votes whose terms no longer match the
// patch's rules — the ones a member reading the new rules would wrongly expect
// to be governed by them (docs/adr/047).
//
// A proposal with no terms of its own is not counted: it has nothing to
// diverge from, and it follows the live config like everything else.
func proposalsUnderOldTerms(db *database.DB, nodeID, newConfig, causedBy string) int {
	rows, err := db.Query(
		`SELECT COALESCE(voting_terms,'') FROM proposals WHERE node_id = ? AND status = 'open' AND sense_check = 0 AND id != ?`,
		nodeID, causedBy,
	)
	if err != nil {
		return 0
	}
	defer rows.Close()

	// Compared as rules, not as strings: a proposal's terms are re-marshalled
	// when it is created (the reject-reason stamp), so they are never
	// byte-equal to the config they copied. The stamp is computed per
	// proposal and is not a rule, so it is zeroed on both sides. A removal's
	// own overrides (subject_recusal) are real differences and still count.
	var current model.GovernanceConfig
	_ = json.Unmarshal([]byte(newConfig), &current)
	current.RejectNeedsReason = false

	count := 0
	for rows.Next() {
		var terms string
		if rows.Scan(&terms) != nil {
			continue
		}
		if terms == "" {
			continue
		}
		var frozen model.GovernanceConfig
		if json.Unmarshal([]byte(terms), &frozen) != nil {
			// Unreadable terms cannot be shown to match.
			count++
			continue
		}
		frozen.RejectNeedsReason = false
		if frozen != current {
			count++
		}
	}
	return count
}
