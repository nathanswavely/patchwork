package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// The maintainer's verbs on an admin-decides patch (docs/adr/092).
//
// On a patch whose decision method is admin-decides, the maintainer decides
// every proposal and may consult the members before deciding. A member's
// proposal is born waiting on them (`state = 'awaiting_admin'`, no ballot, no
// clock); a vote an admin opens on it — or asks for on their own proposal —
// is advisory: it runs on the ordinary ballot and closes on the ordinary
// clock, and closing hands the proposal back to the admin with the tally
// attached instead of resolving on it. The only things that end such a
// proposal are the two decisions below, and the author withdrawing.
//
// Both are gated on the proposal's *frozen* terms, not the patch's live
// rules (docs/adr/047): a patch that switches to a voting method mid-way
// does not turn its maintainer's open questions into member majorities.

// maintainerDecidable loads a proposal and checks the caller may decide it:
// a patch admin (never an instance admin holding no role here), on a
// proposal whose terms are admin-decides, while it is open. Writes the
// refusal and returns ok=false otherwise.
func maintainerDecidable(db *database.DB, w http.ResponseWriter, user *model.User, proposalID string) (model.Proposal, model.GovernanceConfig, bool) {
	var p model.Proposal
	var votingEndsAt *string
	var seatsContested int
	var rawState string
	err := db.QueryRow(
		`SELECT p.id, p.node_id, p.author_id, p.status, COALESCE(p.state,''), p.proposal_type,
		 COALESCE(p.target_doc,''), COALESCE(p.proposed_branch,''), COALESCE(p.proposed_body,''), COALESCE(p.proposed_title,''),
		 COALESCE(p.target_user_id,''), p.voting_ends_at, p.seats_contested
		 FROM proposals p JOIN nodes n ON n.id = p.node_id
		 WHERE p.id = ? AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`, proposalID,
	).Scan(&p.ID, &p.NodeID, &p.AuthorID, &p.Status, &rawState, &p.ProposalType, &p.TargetDoc, &p.ProposedBranch, &p.ProposedBody, &p.ProposedTitle, &p.TargetUserID, &votingEndsAt, &seatsContested)
	if err != nil {
		http.Error(w, `{"error":"proposal not found"}`, http.StatusNotFound)
		return p, model.GovernanceConfig{}, false
	}
	p.State = rawState
	p.VotingEndsAt = votingEndsAt

	if !userHasNodeRole(db, user.ID, p.NodeID, "admin") {
		http.Error(w, `{"error":"only this patch's admins can decide its proposals"}`, http.StatusForbidden)
		return p, model.GovernanceConfig{}, false
	}
	// Nobody decides a sense check, on any patch: there is nothing to decide
	// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md). After
	// the role gate, so a stranger still learns nothing from the refusal.
	if isSenseCheck(db, proposalID) {
		http.Error(w, `{"error":"a sense check decides nothing, so there is nothing for an admin to decide"}`, http.StatusConflict)
		return p, model.GovernanceConfig{}, false
	}
	gc, err := votingTerms(db, proposalID, p.NodeID)
	if err != nil {
		http.Error(w, `{"error":"failed to update proposal"}`, http.StatusInternalServerError)
		return p, gc, false
	}
	if gc.DecisionMethod != "admin" {
		http.Error(w, `{"error":"this patch decides proposals by vote, not by its admins"}`, http.StatusConflict)
		return p, gc, false
	}
	// An election is the one proposal an admin-decides patch never
	// decides by admin: docs/adr/051's holdover rule is that the
	// electorate closes it and nobody else does.
	if seatsContested > 0 {
		http.Error(w, `{"error":"an election is closed by the electorate, not by an admin (docs/adr/051)"}`, http.StatusConflict)
		return p, gc, false
	}
	if p.Status != "open" || (rawState != "" && rawState != "voting" && rawState != "awaiting_admin") {
		http.Error(w, `{"error":"this proposal is not open for a decision"}`, http.StatusConflict)
		return p, gc, false
	}
	return p, gc, true
}

// ratifyMaintainerApproval carries out a nomination the maintainer approved
// (docs/adr/2026-10-18-a-nomination-takes-effect-where-the-decision-lands.md).
// On a voting patch resolution ratifies; on an admin-decides patch nothing
// resolves, so the maintainer's approval is where the promotion has to
// happen. Called only after the apply has settled, so the row and the role
// never disagree about whether the decision landed.
func ratifyMaintainerApproval(db *database.DB, p model.Proposal, decider *model.User) {
	if p.ProposalType != "membership" || p.TargetUserID == "" {
		return
	}
	ratifyNomination(db, p.ID, p.NodeID, p.TargetUserID, decider.ID)
}

// DecideProposal handles POST /api/v1/proposals/{id}/decide — the
// maintainer's approve or decline, at any time while the proposal is open,
// an advisory vote in progress included (docs/adr/092).
func DecideProposal(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		proposalID := r.PathValue("id")

		var req struct {
			Decision string `json:"decision"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.Decision != "approve" && req.Decision != "decline" {
			http.Error(w, `{"error":"decision must be approve or decline"}`, http.StatusBadRequest)
			return
		}

		p, _, ok := maintainerDecidable(db, w, user, proposalID)
		if !ok {
			return
		}

		approve, reject, abstain := tallyProposal(db, proposalID)
		fromState := p.State
		if fromState == "" {
			fromState = "voting"
		}
		detail := map[string]any{
			"decision":   req.Decision,
			"from_state": fromState,
			"advice": map[string]any{
				"approve": approve,
				"reject":  reject,
				"abstain": abstain,
			},
		}

		var nodeSlug, nodeName string
		if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", p.NodeID).Scan(&nodeSlug, &nodeName); err != nil {
			log.Printf("proposal %s: read node %s: %v", proposalID, p.NodeID, err)
		}
		var title string
		if err := db.QueryRow("SELECT title FROM proposals WHERE id = ?", proposalID).Scan(&title); err != nil {
			log.Printf("proposal %s: read title: %v", proposalID, err)
		}

		if req.Decision == "approve" {
			if err := applyProposalChanges(db, p, p.State, user); err != nil {
				if errors.Is(err, errProposalStateChanged) {
					http.Error(w, `{"error":"this proposal is not open for a decision"}`, http.StatusConflict)
					return
				}
				log.Printf("proposal %s: maintainer approve failed to apply: %v", proposalID, err)
				http.Error(w, `{"error":"`+applyFailureMessage+`"}`, http.StatusInternalServerError)
				return
			}
			ratifyMaintainerApproval(db, p, user)
			auth.LogAuditEventJSON(db, user.ID, "proposal.decided", "proposal", proposalID, detail, clientIP(r))
			notifyProposalApplied(db, p.NodeID, proposalID, user.ID)
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(map[string]string{"status": "approved", "state": "in_effect"}); err != nil {
				log.Printf("proposal %s: encode approve response: %v", proposalID, err)
			}
			return
		}

		// Declined. `declined_by` names the decider the way applied_by names
		// an applier (migration 067): without it a rejected row with no
		// tally reads as a vote that failed. The amendment branch is left
		// in place, like a vote that failed leaves it — the proposal page
		// still shows what was asked for.
		now := clock.Now()
		res, err := db.Exec(
			`UPDATE proposals SET status = 'rejected', state = 'rejected', declined_by = ?, updated_at = ?
			 WHERE id = ? AND status = 'open' AND COALESCE(state, 'voting') IN ('voting', 'awaiting_admin')`,
			user.ID, now, proposalID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to decline proposal"}`, http.StatusInternalServerError)
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			http.Error(w, `{"error":"this proposal is not open for a decision"}`, http.StatusConflict)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "proposal.decided", "proposal", proposalID, detail, clientIP(r))
		notify(notifications.Event{
			Type:     notifications.ProposalRejected,
			NodeID:   p.NodeID,
			NodeSlug: nodeSlug,
			NodeName: nodeName,
			ActorID:  user.ID,
			TargetID: p.AuthorID,
			EntityID: proposalID,
			Title:    "Proposal declined: " + title,
			Body:     personNameIn(db, user, p.NodeID) + " declined this proposal.",
			Link:     weblink.Proposal(nodeSlug, proposalID),
		})

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "rejected", "state": "rejected"}); err != nil {
			log.Printf("proposal %s: encode decline response: %v", proposalID, err)
		}
	}
}

// OpenAdvisoryVote handles POST /api/v1/proposals/{id}/open-vote — the
// maintainer putting a proposal that is waiting on them to the members
// before deciding (docs/adr/092). Only from `awaiting_admin` with no window
// ever set: a proposal whose advisory vote already closed has its advice,
// and reopening it would be asking again until the answer changed.
func OpenAdvisoryVote(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		proposalID := r.PathValue("id")

		var req struct {
			DurationHours int `json:"duration_hours"`
		}
		// An empty body is fine: the patch's default window applies.
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		p, gc, ok := maintainerDecidable(db, w, user, proposalID)
		if !ok {
			return
		}
		if p.State != "awaiting_admin" {
			http.Error(w, `{"error":"a vote is already open on this proposal"}`, http.StatusConflict)
			return
		}
		if p.VotingEndsAt != nil && *p.VotingEndsAt != "" {
			http.Error(w, `{"error":"the members have already been asked; the tally is on the proposal"}`, http.StatusConflict)
			return
		}

		if req.DurationHours <= 0 {
			req.DurationHours = gc.DefaultVoteDuration
		}
		if req.DurationHours <= 0 {
			req.DurationHours = 72
		}
		now := time.Now().UTC()
		endsAt := clock.Format(now.Add(time.Duration(req.DurationHours) * time.Hour))
		res, err := db.Exec(
			`UPDATE proposals SET state = 'voting', voting_ends_at = ?, duration_hours = ?, updated_at = ?
			 WHERE id = ? AND status = 'open' AND state = 'awaiting_admin' AND (voting_ends_at IS NULL OR voting_ends_at = '')`,
			endsAt, req.DurationHours, clock.Format(now), proposalID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to open vote"}`, http.StatusInternalServerError)
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			http.Error(w, `{"error":"a vote is already open on this proposal"}`, http.StatusConflict)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "proposal.advisory_vote_opened", "proposal", proposalID,
			map[string]any{"duration_hours": req.DurationHours}, clientIP(r))

		// The advisory ballot opens here rather than at creation, so this is
		// where its electorate is written down as told (docs/adr/093).
		seedVoteAudienceNow(db, proposalID, p.NodeID)

		var nodeSlug, nodeName, title string
		if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", p.NodeID).Scan(&nodeSlug, &nodeName); err != nil {
			log.Printf("proposal %s: read node %s: %v", proposalID, p.NodeID, err)
		}
		if err := db.QueryRow("SELECT title FROM proposals WHERE id = ?", proposalID).Scan(&title); err != nil {
			log.Printf("proposal %s: read title: %v", proposalID, err)
		}
		notify(notifications.Event{
			Type:     notifications.ProposalVoting,
			NodeID:   p.NodeID,
			NodeSlug: nodeSlug,
			NodeName: nodeName,
			ActorID:  user.ID,
			EntityID: proposalID,
			Title:    "The maintainer is asking: " + title,
			Body:     "An advisory vote is open. The maintainer decides after hearing from you.",
			Link:     weblink.Proposal(nodeSlug, proposalID),
		})

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{"status": "ok", "state": "voting", "voting_ends_at": endsAt}); err != nil {
			log.Printf("proposal %s: encode open-vote response: %v", proposalID, err)
		}
	}
}
