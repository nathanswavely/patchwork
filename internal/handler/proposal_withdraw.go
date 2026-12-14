package handler

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// WithdrawProposal handles DELETE /api/v1/proposals/{id}.
func WithdrawProposal(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		proposalID := r.PathValue("id")

		var authorID, nodeID, currentStatus string
		var seatsContested int
		err := db.QueryRow(
			`SELECT p.author_id, p.node_id, p.status, p.seats_contested
			 FROM proposals p JOIN nodes n ON n.id = p.node_id
			 WHERE p.id = ? AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`, proposalID,
		).Scan(&authorID, &nodeID, &currentStatus, &seatsContested)
		if err != nil {
			http.Error(w, `{"error":"proposal not found"}`, http.StatusNotFound)
			return
		}

		// A sense check past its window is closed first, and closed is closed:
		// it cannot be taken back after the fact
		// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
		if isSenseCheck(db, proposalID) {
			closeSenseCheck(db, proposalID)
			var st string
			if db.QueryRow(`SELECT COALESCE(state,'') FROM proposals WHERE id = ?`, proposalID).Scan(&st) == nil && st == stateSounded {
				writeJSONError(w, http.StatusConflict, "this sense check has closed")
				return
			}
		}

		if currentStatus != "open" {
			http.Error(w, `{"error":"can only withdraw open proposals"}`, http.StatusBadRequest)
			return
		}

		// Nobody calls an election and nobody closes one (docs/adr/051). The
		// calendar opens it, and `systemAuthorFor` names the longest-standing
		// admin as its author only because a record needs one — that is a
		// stand-in for the calendar, not somebody who raised a proposal, and it
		// must not carry an author's power to take it back.
		//
		// Left open this was a live bypass, not a cosmetic button. Any admin
		// could withdraw the contest; `scheduleFor` opens one whenever none is
		// open and the council is due, so the next sweep reopened it with a
		// fresh nomination window — and `status = 'withdrawn'` is not
		// 'rejected', so the anti-retry breather never applied either. A
		// council facing an election it might lose could withdraw it on every
		// pass and hold its seats forever, with holdover doing the rest.
		if seatsContested > 0 {
			http.Error(w, `{"error":"an election cannot be withdrawn: the calendar opens it and the electorate closes it (docs/adr/051)"}`, http.StatusConflict)
			return
		}

		// The person a removal is about may not take it back: a withdrawn
		// removal can be filed again, so it would be the subject's own act on
		// their own case.
		rp, isRemoval := loadRemoval(db, proposalID)
		if isRemoval && rp.TargetID == user.ID {
			http.Error(w, `{"error":"the person a removal is about cannot withdraw it"}`, http.StatusForbidden)
			return
		}

		isAuthor := user.ID == authorID
		isAdmin := userHasNodeRole(db, user.ID, nodeID, "admin")
		// A removal is the room's, so the instance role does not reach it:
		// only its author or an active admin of the patch.
		if !isRemoval && user.Role == "admin" {
			isAdmin = true
		}

		if !isAuthor && !isAdmin {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}

		// Both columns: `state` is what the SPA renders from (migration 016),
		// so leaving it at 'voting' left the page looking untouched.
		res, err := db.Exec(
			`UPDATE proposals SET status = 'withdrawn', state = 'withdrawn', updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			 WHERE id = ? AND status = 'open'
			   AND COALESCE(state, 'voting') NOT IN ('applying', 'in_effect', 'withdrawn', 'approved', 'rejected', 'lapsed', 'unsettled')`,
			proposalID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to withdraw proposal"}`, http.StatusInternalServerError)
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			http.Error(w, `{"error":"can only withdraw open proposals"}`, http.StatusBadRequest)
			return
		}

		auth.LogAuditEventJSON(db, user.ID, "proposal.withdraw", "proposal", proposalID,
			reachDetail(nil, !isAuthor && actingWithoutRole(db, user, nodeID)), clientIP(r))
		// Withdrawn is not carried, so an interim ban lifts with it.
		settleRemoval(db, proposalID, false)

		// Taking a sense check back tells the patch nothing. The ordinary
		// notice is the all-members, high-priority, emailed one, and
		// raise-then-withdraw would let any member email the whole patch.
		// Answers already given are kept and still shown as counts. When
		// somebody other than its author took it back, the author alone is
		// told, so a question cannot vanish without a trace they can read.
		if isSenseCheck(db, proposalID) {
			if user.ID != authorID {
				tellSenseCheckWithdrawn(db, proposalID, nodeID, authorID, user.ID)
			}
		} else {
			var nodeSlug, nodeName, proposalTitle string
			if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&nodeSlug, &nodeName); err != nil {
				log.Printf("proposal %s: node for the withdrawal notice: %v", proposalID, err)
			}
			if err := db.QueryRow("SELECT title FROM proposals WHERE id = ?", proposalID).Scan(&proposalTitle); err != nil {
				log.Printf("proposal %s: title for the withdrawal notice: %v", proposalID, err)
			}
			notify(notifications.Event{
				Type:     notifications.ProposalRejected,
				NodeID:   nodeID,
				NodeSlug: nodeSlug,
				NodeName: nodeName,
				ActorID:  user.ID,
				EntityID: proposalID,
				Title:    "Proposal withdrawn: " + proposalTitle,
				Body:     "This proposal was withdrawn by the author.",
				Link:     weblink.Proposal(nodeSlug, proposalID),
			})
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "withdrawn"}); err != nil {
			log.Printf("proposal withdraw: writing the answer: %v", err)
		}
	}
}
