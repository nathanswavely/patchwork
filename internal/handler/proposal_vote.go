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
				log.Printf("proposal %s: read ap_id for vote broadcast: %v", proposalID, err)
			}
			if pAPID != "" {
				voteActivity := ap.VoteToActivity(
					model.Vote{Value: req.Value, CreatedAt: clock.Now()},
					pAPID,
					ap.UserAPID(ap.GetDomain(), user.ID),
				)
				if err := ap.BroadcastToFollowers(db, "node", nodeID, voteActivity); err != nil {
					log.Printf("proposal %s: broadcast vote: %v", proposalID, err)
				}
			}
		}

		// A removal's ballots are not told to anyone while it runs, and its
		// author is the person who asked for it
		// (docs/adr/2026-12-07-a-removal-vote-shows-names-after-it-closes.md).
		if !voteIsRemoval {
			// Notify proposal author about the vote.
			var authorID, proposalTitle, nodeSlug, nodeName string
			if err := db.QueryRow("SELECT author_id, title FROM proposals WHERE id = ?", proposalID).Scan(&authorID, &proposalTitle); err != nil {
				log.Printf("proposal %s: read proposal for vote notice: %v", proposalID, err)
			}
			if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&nodeSlug, &nodeName); err != nil {
				log.Printf("proposal %s: read node for vote notice: %v", proposalID, err)
			}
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

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok", "vote_id": existingID}); err != nil {
			log.Printf("proposal %s: encode vote response: %v", proposalID, err)
		}
	}
}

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
				log.Printf("proposal %s: read node for withdraw notice: %v", proposalID, err)
			}
			if err := db.QueryRow("SELECT title FROM proposals WHERE id = ?", proposalID).Scan(&proposalTitle); err != nil {
				log.Printf("proposal %s: read title for withdraw notice: %v", proposalID, err)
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
			log.Printf("proposal %s: encode withdraw response: %v", proposalID, err)
		}
	}
}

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
		isAdmin := user.Role == "admin" || userHasNodeRole(db, user.ID, nodeID, "admin")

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
			log.Printf("proposal %s: reload after update: %v", proposalID, err)
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(p); err != nil {
			log.Printf("proposal %s: encode update response: %v", proposalID, err)
		}
	}
}
