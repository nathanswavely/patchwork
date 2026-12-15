package handler

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// VoteOnProposal handles POST /api/v1/proposals/{id}/vote.
func VoteOnProposal(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		proposalID := r.PathValue("id")

		// Get proposal's node, status, state, and voting_ends_at.
		var nodeID, status, state string
		var votingEndsAt *string
		err := db.QueryRow(
			`SELECT p.node_id, p.status, COALESCE(p.state,''), p.voting_ends_at
			 FROM proposals p JOIN nodes n ON n.id = p.node_id
			 WHERE p.id = ? AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`, proposalID,
		).Scan(&nodeID, &status, &state, &votingEndsAt)
		if err != nil {
			http.Error(w, `{"error":"proposal not found"}`, http.StatusNotFound)
			return
		}

		// First, and whatever its status: a sense check asks and decides
		// nothing, so it has no ballot to cast open or closed
		// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
		if isSenseCheck(db, proposalID) {
			http.Error(w, `{"error":"a sense check has no ballot"}`, http.StatusConflict)
			return
		}

		if status != "open" {
			http.Error(w, `{"error":"proposal is not open for voting"}`, http.StatusBadRequest)
			return
		}

		// A proposal on a patch that decides elsewhere is open and has no
		// ballot (docs/adr/053). It is still `status = 'open'` — it can be
		// discussed and withdrawn — so the state is what refuses here. Read
		// from the row rather than from the patch's current venue: a patch
		// that flips the venue does not reach back into proposals already
		// raised, the same rule docs/adr/047 applies to terms.
		if state == "elsewhere" {
			http.Error(w, `{"error":"this patch decides elsewhere; the decision is recorded here after it is made"}`, http.StatusConflict)
			return
		}

		// Waiting on the maintainer (docs/adr/092): open, discussable, and
		// carrying no ballot until an admin opens one.
		if state == "awaiting_admin" {
			http.Error(w, `{"error":"this proposal is waiting on the maintainer; there is no vote open on it"}`, http.StatusConflict)
			return
		}

		// Check if voting window has expired.
		if votingEndsAt != nil && *votingEndsAt != "" {
			endsAt, parseErr := clock.Parse(*votingEndsAt)
			if parseErr == nil && time.Now().UTC().After(endsAt) {
				http.Error(w, `{"error":"voting period has ended"}`, http.StatusBadRequest)
				return
			}
		}

		// This vote's terms, not the patch's current rules (docs/adr/047):
		// someone who was eligible when voting opened stays eligible for it,
		// and someone who became eligible afterward votes on the next one.
		gc, err := votingTerms(db, proposalID, nodeID)
		if err != nil {
			http.Error(w, `{"error":"failed to cast vote"}`, http.StatusInternalServerError)
			return
		}

		// Who this proposal is about, if anyone, and whether its terms recuse
		// them (docs/adr/051). Read from the frozen terms like everything else
		// that decides the vote: a patch switching recusal on mid-vote does not
		// retroactively void a ballot already cast (docs/adr/047).
		var voteTargetUser string
		if err := db.QueryRow("SELECT COALESCE(target_user_id,'') FROM proposals WHERE id = ?", proposalID).Scan(&voteTargetUser); err != nil {
			if err == sql.ErrNoRows {
				http.Error(w, `{"error":"proposal not found"}`, http.StatusNotFound)
				return
			}
			http.Error(w, `{"error":"failed to cast vote"}`, http.StatusInternalServerError)
			return
		}
		voteRecused, err := recusedSubject(db, nodeID, gc, voteTargetUser)
		if err != nil {
			http.Error(w, `{"error":"failed to cast vote"}`, http.StatusInternalServerError)
			return
		}

		// Require the vote to come from someone the electorate counts — role
		// and tenure both, evaluated by the one condition eligibleVoters
		// counts by, so that who may vote and who is counted can never be two
		// different sets.
		//
		// This once called userHasMembership, which counts any active
		// membership, so a follower could vote; following carries no voting
		// rights (CONTEXT.md, "Member count"). It also carried the usual
		// `user.Role == "admin"` bypass, which let an instance admin vote in a
		// patch they hold no role in — but an instance admin "curates
		// instance-wide options; does not override per-patch choices"
		// (CONTEXT.md, "Instance admin"), and ADR 026 refuses instance
		// authority reaching into an active patch for the far smaller matter
		// of an event queue. A patch's vote is its own. An instance admin who
		// is also a member votes as that member, like anyone else.
		if denial := electorateDenialExcept(db, user.ID, nodeID, gc, voteRecused); denial != "" {
			http.Error(w, `{"error":"`+denial+`"}`, http.StatusForbidden)
			return
		}

		var req struct {
			Value  string `json:"value"`
			Reason string `json:"reason"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.Value != "approve" && req.Value != "reject" && req.Value != "abstain" {
			http.Error(w, `{"error":"value must be approve, reject, or abstain"}`, http.StatusBadRequest)
			return
		}

		// A reject on a proposal whose frozen terms ask for a reason carries
		// one, posted as a comment in the same transaction as the ballot, so
		// the two are one act. Every other value ignores a reason.
		needsReason := gc.RejectNeedsReason && req.Value == "reject"
		reasonBody := strings.TrimSpace(req.Reason)
		if needsReason {
			if n := utf8.RuneCountInString(reasonBody); n > 2000 {
				http.Error(w, `{"error":"a reason is at most 2000 characters"}`, http.StatusBadRequest)
				return
			}
		}

		// One retry: two first votes from the same person arriving together
		// both find no row, and the loser's insert hits the unique key. Its
		// second pass finds the winner's row and updates it, as any re-cast.
		// The reason's id is chosen here so its mentions can be planned
		// before the transaction stores the body they rewrite.
		reasonID := auth.NewUUIDv7()
		var reasonPlan mentionPlan
		if needsReason {
			reasonPlan = planMentions(db, commentMentions(reasonID), nodeID, viewerIsInPatchRoom(db, r, nodeID), reasonBody)
		}
		var res castResult
		for attempt := 0; attempt < 2; attempt++ {
			res = castVoteTx(db, proposalID, user.ID, req.Value, needsReason, reasonID, reasonPlan.Body)
			if !res.retry {
				break
			}
		}
		if res.errMsg != "" {
			http.Error(w, `{"error":"`+res.errMsg+`"}`, res.status)
			return
		}
		existingID := res.voteID
		if res.reasonID != "" {
			announceProposalComment(db, r, user, nodeID, proposalID, res.reasonID, reasonPlan)
		}

		// The audit log is read live by instance admins, who are often that
		// patch's admins too. A removal's ballot writes no line at all: a line
		// naming the voter and the time, beside a live count, is the roster the
		// page withholds (docs/adr/2026-12-07-a-removal-vote-shows-names-after-it-closes.md).
		_, voteIsRemoval := loadRemoval(db, proposalID)
		if !voteIsRemoval {
			auth.LogAuditEvent(db, user.ID, "proposal.vote", "proposal", proposalID, "", clientIP(r)) // that a vote was cast, never how
		}

		// Unanimous turnout closes the vote
		// (docs/adr/2026-12-03-a-vote-everyone-answered-the-same-way-is-decided.md):
		// every eligible voter has a ballot in and no two that take a side
		// disagree, so the window is holding space for nobody. The sole-voter
		// close of docs/adr/041 is the electorate-of-one case of this. Never
		// on an advisory vote (docs/adr/092) or an election.
		// An unreadable row closes nothing early: the clock still will.
		var seatsContested int
		seatsErr := db.QueryRow("SELECT COALESCE(seats_contested,0) FROM proposals WHERE id = ?", proposalID).Scan(&seatsContested)
		if seatsErr == nil && closesEarly(gc, seatsContested) && settledByTurnout(db, proposalID, nodeID, gc, voteRecused) {
			resolveProposal(db, proposalID)
		}

		// Broadcast vote.
		//
		// A hidden membership must not travel as a fact *or as an inference*
		// (docs/adr/006). Only a member of this patch may vote on its
		// proposals, so a gv:Vote carrying an actor and a node is a
		// membership assertion in all but name — the roster three hundred
		// lines up substitutes HiddenMemberName for precisely that reason,
		// and the wire used to announce the name it had just withheld.
		//
		// The patch-level gate is the same statement drawn wider: where the
		// record is not published, no ballot leaves at all, whoever cast it
		// (docs/adr/2026-09-18-the-default-should-match-the-assumption.md,
		// which corrects docs/adr/095 decision 7 on the same reasoning).
		//
		// Suppressed rather than anonymized. An activity with the actor
		// stripped still says somebody in this patch voted approve at 14:03,
		// which against the patch's own followers collection is often enough
		// to re-identify on a small patch; and the outcome federates anyway,
		// as counts, when the proposal resolves. See VoteToActivity.
		//
		// Synchronous for the same reason as the create broadcast above: a
		// suppression that cannot be asserted on is a suppression that can be
		// deleted without a test noticing.
		if proposalFederates(db, nodeID, proposalID) && !membershipHidden(db, nodeID, user.ID) {
			var pAPID string
			if err := db.QueryRow("SELECT COALESCE(ap_id,'') FROM proposals WHERE id = ?", proposalID).Scan(&pAPID); err != nil {
				log.Printf("proposal %s: federation id for the vote: %v", proposalID, err)
			}
			if pAPID != "" {
				voteActivity := ap.VoteToActivity(
					model.Vote{Value: req.Value, CreatedAt: clock.Now()},
					pAPID,
					ap.UserAPID(ap.GetDomain(), user.ID),
				)
				if err := ap.BroadcastToFollowers(db, "node", nodeID, voteActivity); err != nil {
					log.Printf("proposal %s: federate vote: %v", proposalID, err)
				}
			}
		}

		// A removal's ballots are not told to anyone while it runs, and its
		// author is the person who asked for it
		// (docs/adr/2026-12-07-a-removal-vote-shows-names-after-it-closes.md).
		if !voteIsRemoval {
			// Notify proposal author about the vote, provided they are still
			// allowed to see the proposal and the voter's identity. A departed,
			// banned, or follower author on a closed-record or private patch
			// must not receive ballots, and an outsider author on a public-record
			// patch must not be told a hidden member's name (docs/adr/006).
			var authorID, proposalTitle, nodeSlug, nodeName, nodeVisibility string
			authorErr := db.QueryRow("SELECT author_id, title FROM proposals WHERE id = ?", proposalID).Scan(&authorID, &proposalTitle)
			if authorErr != nil {
				log.Printf("proposal %s: author and title for the vote notice: %v", proposalID, authorErr)
			}
			nodeErr := db.QueryRow("SELECT slug, name, visibility FROM nodes WHERE id = ?", nodeID).Scan(&nodeSlug, &nodeName, &nodeVisibility)
			if nodeErr != nil {
				log.Printf("proposal %s: node for the vote notice: %v", proposalID, nodeErr)
			}
			if authorErr == nil && nodeErr == nil && authorID != "" && authorID != model.SystemUserID && authorID != user.ID {
				inRoom := userHasNodeRole(db, authorID, nodeID, "admin", "member")
				publicVisible := nodeVisibility != "private" && governanceRecordIsPublic(db, nodeID) && !membershipHidden(db, nodeID, user.ID)
				if inRoom || publicVisible {
					notify(notifications.Event{
						Type:     notifications.ProposalVoteReceived,
						NodeID:   nodeID,
						NodeSlug: nodeSlug,
						NodeName: nodeName,
						ActorID:  user.ID,
						TargetID: authorID,
						EntityID: proposalID,
						Title:    "New vote on: " + proposalTitle,
						Body:     personNameIn(db, user, nodeID) + " voted " + req.Value,
						Link:     weblink.Proposal(nodeSlug, proposalID),
					})
				}
			}
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok", "vote_id": existingID}); err != nil {
			log.Printf("vote: writing the answer: %v", err)
		}
	}
}
