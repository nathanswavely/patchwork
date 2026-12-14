package handler

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// UpdateProposal handles PATCH /api/v1/proposals/{id}.
//
// It sets one thing: the answer to whether AI made the proposal. It used to
// set three more, and each was a way around something built on purpose.
//
// `status` let any admin of the patch write `approved` or `rejected` onto an
// open proposal, on every template, elections and removals included, with no
// tally, no frozen terms (docs/adr/047) and no `state` written beside it. On a
// voting patch the tally is the decision and an admin waits like everyone
// else; this was the door that rule did not know about. Withdrawing is DELETE,
// a maintainer's decision is /decide, and nothing else ends a vote.
//
// `title` and `body` rewrote the text with no status check and no snapshot,
// so the question could change under the votes already cast on it, or after
// it was settled, and nothing recorded that it had. A change of text is a
// revision (POST .../revisions): open proposals only, the author only, a
// change note required, the earlier text kept.
//
// All three are decoded only to be refused by name, the way `state` is, so a
// caller built against the old shape is told where the act lives now.
func UpdateProposal(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		proposalID := r.PathValue("id")

		var authorID, nodeID, currentStatus string
		err := db.QueryRow(
			`SELECT p.author_id, p.node_id, p.status
			 FROM proposals p JOIN nodes n ON n.id = p.node_id
			 WHERE p.id = ? AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`, proposalID,
		).Scan(&authorID, &nodeID, &currentStatus)
		if err != nil {
			http.Error(w, `{"error":"proposal not found"}`, http.StatusNotFound)
			return
		}

		isAuthor := user.ID == authorID
		isAdmin := user.ActsAsInstanceAdmin() || userHasNodeRole(db, user.ID, nodeID, "admin")

		if !isAuthor && !isAdmin {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}

		var req struct {
			Title  *string `json:"title"`
			Body   *string `json:"body"`
			Status *string `json:"status"`
			// A proposal opens for voting when it is created (docs/adr/048):
			// there is no pre-voting state to leave, so nothing promotes one.
			State *string `json:"state"`
			// Absent keeps the stored answer; "" withdraws it, except where
			// the quilt requires one.
			AIUse *string `json:"ai_use"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		// Every refusal comes before any write, so a request carrying a
		// refused field beside an allowed one is not half applied.
		if req.State != nil {
			http.Error(w, `{"error":"state is not settable: proposals open for voting when they are created (docs/adr/048)"}`, http.StatusBadRequest)
			return
		}
		if req.Status != nil {
			http.Error(w, `{"error":"status is not settable: a proposal is settled by its vote or by the maintainer's decision, and withdrawn with DELETE"}`, http.StatusBadRequest)
			return
		}
		if req.Title != nil || req.Body != nil {
			http.Error(w, `{"error":"title and body are not settable here: revise an open proposal with POST /api/v1/proposals/{id}/revisions"}`, http.StatusBadRequest)
			return
		}

		if req.AIUse == nil {
			http.Error(w, `{"error":"no valid fields to update"}`, http.StatusBadRequest)
			return
		}
		if msg := checkAIAnswer(db, "ai_use", req.AIUse); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}

		// updated_at is the decided date of a settled proposal (the Record, the
		// lists, the feed) and the closed date of a sense check, so a label put
		// on one after the fact must not redate it. Only an open one moves.
		query := "UPDATE proposals SET ai_use = ? WHERE id = ?"
		if currentStatus == "open" {
			query = "UPDATE proposals SET ai_use = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?"
		}
		_, err = db.Exec(query, aiAnswerValue(req.AIUse), proposalID)
		if err != nil {
			http.Error(w, `{"error":"failed to update proposal"}`, http.StatusInternalServerError)
			return
		}

		auth.LogAuditEventJSON(db, user.ID, "proposal.update", "proposal", proposalID,
			reachDetail(nil, !isAuthor && actingWithoutRole(db, user, nodeID)), clientIP(r))

		var p model.Proposal
		if err := db.QueryRow(
			`SELECT id, node_id, author_id, title, body, status, proposal_type, duration_hours, voting_ends_at, created_at, updated_at, ai_use FROM proposals WHERE id = ?`, proposalID,
		).Scan(&p.ID, &p.NodeID, &p.AuthorID, &p.Title, &p.Body, &p.Status, &p.ProposalType, &p.DurationHours, &p.VotingEndsAt, &p.CreatedAt, &p.UpdatedAt, &p.AIUse); err != nil {
			log.Printf("proposal %s: read back after update: %v", proposalID, err)
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(p); err != nil {
			log.Printf("proposal update: writing the answer: %v", err)
		}
	}
}

// ApplyProposal handles POST /api/v1/proposals/{id}/apply.
// Admin makes an approved proposal official (for manual-merge templates).
func ApplyProposal(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		proposalID := r.PathValue("id")

		var p model.Proposal
		// COALESCE like every other proposal query here: the amendment
		// columns are NULL on non-amendment proposals, and a bare Scan into
		// string fields turns that NULL into a bogus "proposal not found".
		var seatsContested int
		var rawState string
		err := db.QueryRow(
			`SELECT p.id, p.node_id, p.author_id, p.status, COALESCE(p.state,''), p.proposal_type,
			 COALESCE(p.target_doc,''), COALESCE(p.proposed_branch,''), COALESCE(p.proposed_body,''), COALESCE(p.proposed_title,''),
			 COALESCE(p.target_user_id,''), COALESCE(p.seats_contested,0)
			 FROM proposals p JOIN nodes n ON n.id = p.node_id
			 WHERE p.id = ? AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`, proposalID,
		).Scan(&p.ID, &p.NodeID, &p.AuthorID, &p.Status, &rawState, &p.ProposalType, &p.TargetDoc, &p.ProposedBranch, &p.ProposedBody, &p.ProposedTitle,
			&p.TargetUserID, &seatsContested)
		if err != nil {
			http.Error(w, `{"error":"proposal not found"}`, http.StatusNotFound)
			return
		}
		p.State = rawState

		// A patch admin's act. No `user.Role == "admin"` bypass: an instance
		// admin "curates instance-wide options; does not override per-patch
		// choices" (CONTEXT.md), and making a patch's decision official is
		// the most per-patch choice there is.
		if !userHasNodeRole(db, user.ID, p.NodeID, "admin") {
			http.Error(w, `{"error":"only this patch's admins can make proposals official"}`, http.StatusForbidden)
			return
		}

		// A sense check is never applied: it carries no change and no
		// decision (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
		if isSenseCheck(db, proposalID) {
			http.Error(w, `{"error":"a sense check decides nothing, so there is nothing to apply"}`, http.StatusConflict)
			return
		}

		// An election is never the maintainer's, here any more than at decide
		// (docs/adr/051): the electorate closes it. Reject unconditionally,
		// regardless of status.
		if seatsContested > 0 {
			http.Error(w, `{"error":"an election is closed by the electorate, not by an admin (docs/adr/051)"}`, http.StatusConflict)
			return
		}

		// Two things an admin may apply: a proposal the electorate approved,
		// on any patch — the approved → in_effect step (never re-applying one
		// already in_effect) — and an open one on an admin-decides patch, where
		// applying is the decision itself (docs/adr/092). Nothing else.
		terms, err := votingTerms(db, proposalID, p.NodeID)
		if err != nil {
			http.Error(w, `{"error":"`+applyFailureMessage+`"}`, http.StatusInternalServerError)
			return
		}
		electorateApproved := rawState != "in_effect" && (rawState == "approved" || (rawState == "" && p.Status == "approved"))
		maintainersToDecide := terms.DecisionMethod == "admin" && p.Status == "open" &&
			(rawState == "" || rawState == "voting" || rawState == "awaiting_admin")
		if !electorateApproved && !maintainersToDecide {
			if p.Status == "open" {
				http.Error(w, `{"error":"this patch decides proposals by vote; wait for the window to close"}`, http.StatusConflict)
				return
			}
			http.Error(w, `{"error":"proposal cannot be applied in its current state"}`, http.StatusBadRequest)
			return
		}

		if err := applyProposalChanges(db, p, rawState, user); err != nil {
			if errors.Is(err, errProposalStateChanged) {
				http.Error(w, `{"error":"proposal cannot be applied in its current state"}`, http.StatusConflict)
				return
			}
			log.Printf("proposal %s: apply failed: %v", proposalID, err)
			http.Error(w, `{"error":"`+applyFailureMessage+`"}`, http.StatusInternalServerError)
			return
		}
		// Applying an open proposal on an admin-decides patch is the
		// maintainer deciding it, so a nomination promotes here. The
		// approved → in_effect step does not: resolution already ratified
		// that one, and running it again is how a vote that found no seat
		// would be quietly carried out later.
		if maintainersToDecide {
			ratifyMaintainerApproval(db, p, user)
		}

		auth.LogAuditEvent(db, user.ID, "proposal.applied", "proposal", proposalID, "{}", clientIP(r))
		notifyProposalApplied(db, p.NodeID, proposalID, user.ID)

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok", "state": "in_effect"}); err != nil {
			log.Printf("proposal apply: writing the answer: %v", err)
		}
	}
}
