package handler

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// CreateProposal handles POST /api/v1/nodes/{slug}/proposals.
func CreateProposal(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// Raising a proposal is a member act, and a member act is a member's
		// alone. Not userHasMembership — that counts any active membership row,
		// followers included, so it let a follower author a live proposal on a
		// patch they cannot vote in.
		//
		// No `user.Role == "admin"` bypass either. Instance admins keep one for
		// commenting, which is speech (docs/adr/115 names it as an exception).
		// Proposing is not speech: once it became a member act, an instance
		// admin holding no role here proposing in a patch's governance was
		// instance authority reaching into a per-patch choice, which
		// CONTEXT.md ("Instance admin") and ADR 026 both refuse. Wanting a
		// voice in a patch is what joining is for (docs/adr/044).
		if !mayPropose(db, user.ID, nodeID) {
			http.Error(w, `{"error":"must be member of node"}`, http.StatusForbidden)
			return
		}

		var req struct {
			Title         string `json:"title"`
			Body          string `json:"body"`
			ProposalType  string `json:"proposal_type"`
			DurationHours int    `json:"duration_hours"`
			TargetDoc     string `json:"target_doc"`
			ProposedBody  string `json:"proposed_body"`
			ProposedTitle string `json:"proposed_title"`
			ChangeSummary string `json:"change_summary"`
			// The person this proposal is about, as opposed to the author who
			// raised it. Set on a meritocratic nomination (docs/adr/051).
			TargetUserID string `json:"target_user_id"`
			// On an admin-decides patch an admin's proposal is a direct change
			// unless they ask the members first (docs/adr/092). Ignored
			// everywhere else: on a voting patch every proposal is put to a
			// vote, and there is nothing for the flag to choose.
			PutToVote bool `json:"put_to_vote"`
			// Whether AI made the proposed text, an amendment's included
			// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md).
			AIUse *string `json:"ai_use"`
			// A question rather than a proposal: it asks and decides nothing
			// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
			SenseCheck bool `json:"sense_check"`
			// A removal proposal's own fields: whether it removes or bans,
			// for how long a ban lasts, and whether an admin bans the person
			// at once while the vote runs
			// (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
			removalRequest
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.Title == "" {
			http.Error(w, `{"error":"title is required"}`, http.StatusBadRequest)
			return
		}
		if msg := checkAIAnswer(db, "ai_use", req.AIUse); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}

		// A sense check carries a title, a description and a window, and
		// nothing that would make it a decision. Refused by name rather than
		// ignored, so a client that sends a nominee or an amendment finds out
		// it is not getting one.
		if req.SenseCheck {
			if req.TargetDoc != "" || req.ProposedBody != "" || req.ProposedTitle != "" || req.ChangeSummary != "" ||
				req.TargetUserID != "" || req.Removal != "" || req.BanDays != 0 || req.InterimBan || req.PutToVote ||
				(req.ProposalType != "" && req.ProposalType != "other") {
				writeJSONError(w, http.StatusBadRequest, "a sense check carries only a title and a description")
				return
			}
			createSenseCheck(db, w, r, user, slug, nodeID, senseCheckRequest{
				Title: req.Title, Body: req.Body, DurationHours: req.DurationHours, AIUse: req.AIUse,
			})
			return
		}

		// Defaults.
		if req.ProposalType == "" {
			req.ProposalType = "other"
		}
		validTypes := map[string]bool{"amendment": true, "membership": true, "action": true, "other": true}
		if !validTypes[req.ProposalType] {
			http.Error(w, `{"error":"invalid proposal_type"}`, http.StatusBadRequest)
			return
		}
		// A proposal about a person is a nomination, and carries conditions an
		// ordinary proposal does not (docs/adr/051). Validated before anything
		// is written, so a refused nomination leaves no record behind.
		//
		// A removal is the other proposal about a person, the same shape
		// pointed the other way (migration 047 named the column for both).
		// It is told apart by `removal`, and validated as what it is: a
		// nomination's conditions are about who may be made an admin, which
		// says nothing about who may be asked to leave.
		isRemoval := req.Removal != ""
		if !isRemoval && (req.BanDays != 0 || req.InterimBan) {
			http.Error(w, `{"error":"ban_days and interim_ban belong to a removal proposal"}`, http.StatusBadRequest)
			return
		}
		if isRemoval {
			if req.ProposalType != "membership" || req.TargetUserID == "" {
				http.Error(w, `{"error":"a removal is a membership proposal naming the person it is about"}`, http.StatusBadRequest)
				return
			}
			if msg, status := validateRemoval(db, nodeID, user.ID, req.TargetUserID, req.removalRequest); msg != "" {
				writeJSONError(w, status, msg)
				return
			}
		} else if req.TargetUserID != "" {
			if req.ProposalType != "membership" {
				http.Error(w, `{"error":"a proposal about a person must be of type membership"}`, http.StatusBadRequest)
				return
			}
			if msg := validateNomination(db, nodeID, user.ID, req.TargetUserID); msg != "" {
				http.Error(w, `{"error":"`+msg+`"}`, http.StatusConflict)
				return
			}
		}
		// And a membership proposal has to be about somebody (docs/adr/100).
		// Without a target it is the shape a candidacy takes when the product
		// offers no other: it changes nothing whichever way it closes, and
		// somebody who wanted a seat found themselves the subject of a public
		// vote published under a Reject button. Elections are the exception
		// and never reach here — the calendar writes them directly, with
		// candidates rather than a target.
		if req.ProposalType == "membership" && req.TargetUserID == "" {
			http.Error(w, `{"error":"a membership proposal has to name the person it is about"}`, http.StatusBadRequest)
			return
		}

		// The rules in force, read once. Everything below decides from this
		// same photograph — the default duration, whether the ballot exists,
		// and the terms stored on the row — so nothing can be decided against
		// a config that moved mid-request.
		isNodeAdmin := userHasNodeRole(db, user.ID, nodeID, "admin")
		var gcJSON string
		if err := db.QueryRow("SELECT COALESCE(governance_config,'{}') FROM nodes WHERE id = ?", nodeID).Scan(&gcJSON); err != nil {
			if err == sql.ErrNoRows {
				http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
				return
			}
			http.Error(w, `{"error":"failed to create proposal"}`, http.StatusInternalServerError)
			return
		}
		var gc model.GovernanceConfig
		if err := json.Unmarshal([]byte(gcJSON), &gc); err != nil {
			http.Error(w, `{"error":"failed to create proposal"}`, http.StatusInternalServerError)
			return
		}

		if req.DurationHours <= 0 {
			if gc.DefaultVoteDuration > 0 {
				req.DurationHours = gc.DefaultVoteDuration
			} else {
				req.DurationHours = 72
			}
		}
		// Somebody is out of the room while an interim ban's vote runs, so
		// the vote is short, whatever the patch's usual window or the
		// request asked for.
		if req.InterimBan {
			req.DurationHours = interimVoteHours
		}
		// The subject of a removal never votes on it, and its terms say so
		// (removalVotingTerms).
		termsJSON := gcJSON
		if isRemoval {
			termsJSON = removalVotingTerms(gcJSON, req.InterimBan)
		}
		// Whether a reject here must say why: computed from these terms and
		// this proposal, never read from the patch's stored config.
		termsJSON = stampRejectReason(termsJSON, req.ProposalType, isRemoval)

		// Where the patch decides its proposals (docs/adr/053). Elsewhere
		// removes the ballot and keeps the discussion: a proposal can still be
		// raised, argued over and revised, and the decision comes back as an
		// attestation. This is what makes the attestation gate mean anything —
		// a patch with both would let an admin who disliked where a tally was
		// heading record a meeting result instead.
		decidedElsewhere := gc.ProposalVenue == "elsewhere"
		isRulesDoc := req.TargetDoc == rulesFilename || req.TargetDoc == "Governance Rules"

		// The rules file is not a text a meeting adopts, so it never becomes an
		// attestation, so a rules proposal on such a patch has no way to ever
		// be decided. On this patch a rules change is a direct change an admin
		// applies (docs/adr/041's existing sense), and saying so is better than
		// accepting a proposal that would sit open forever.
		if decidedElsewhere && isRulesDoc && !isNodeAdmin {
			http.Error(w, `{"error":"this patch decides at meetings, and the governance rules are not something a meeting adopts. Ask an admin to apply the change directly (docs/adr/053)."}`, http.StatusConflict)
			return
		}
		if isRulesDoc {
			if msg := venueNoteProblem(req.ProposedBody); msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
		}

		id := auth.NewUUIDv7()
		now := time.Now().UTC()
		createdAt := clock.Format(now)
		votingEndsAt := clock.Format(now.Add(time.Duration(req.DurationHours) * time.Hour))

		// Amendment-specific: create git branch with proposed changes
		var branchName, gitSHA, baseSHA string
		if req.ProposalType == "amendment" && req.TargetDoc != "" {
			// Capture the base document SHA for conflict detection.
			history, _ := governance.GetHistory(governance.GetDataDir(), nodeID, req.TargetDoc)
			if len(history) > 0 {
				baseSHA = history[0].SHA
			}
			branchName = fmt.Sprintf("amendment-%s", id[:8])
			commitMsg := req.ChangeSummary
			if commitMsg == "" {
				commitMsg = fmt.Sprintf("Proposed amendment: %s", req.Title)
			}
			// The proposed text's AI answer rides on its commit as well as on
			// the proposal, so the charter's history says it once the
			// amendment lands (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md).
			commitMsg = governance.WithAIUseTrailer(commitMsg, aiAnswerValue(req.AIUse))
			authorName, authorEmail := commitIdentity(user)
			sha, branchErr := governance.CreateBranch(governance.GetDataDir(), nodeID, branchName, req.TargetDoc, req.ProposedBody, authorName, authorEmail, commitMsg)
			if branchErr != nil {
				writeJSONError(w, http.StatusInternalServerError, "failed to create amendment branch: "+branchErr.Error())
				return
			}
			gitSHA = sha
		}

		// Ceremony follows the rules in force (docs/adr/041): only the
		// admin-decides decision method lets an admin apply directly — a
		// direct change, born applied. Every voting method votes, admins
		// included; the old maintainer+zero-quorum bypass let admins skip a
		// vote the patch's own charter promised, and was removed.
		initialState := "voting"
		autoApplyNow := false
		adminDecides := gc.DecisionMethod == "admin"

		switch {
		case adminDecides && isNodeAdmin && !req.PutToVote:
			initialState, autoApplyNow = "in_effect", true

		case decidedElsewhere && isRulesDoc:
			// Only an admin reaches here — the refusal above sent everyone
			// else away. docs/adr/053: on a patch that decides elsewhere a
			// rules change is a direct change, honest because it claims
			// nothing about a vote.
			initialState, autoApplyNow = "in_effect", true

		case decidedElsewhere:
			// No ballot, and therefore no clock: `voting_ends_at` stays NULL
			// so nothing resolves this, and `state` says why rather than
			// leaving a proposal that looks open for voting and refuses every
			// vote. Not docs/adr/048's retired `discussion` — what killed that
			// was a stage nothing governed, ahead of a vote that would come;
			// here the vote is not coming, and the venue is the rule that says
			// so.
			initialState = "elsewhere"

		case adminDecides && !isNodeAdmin:
			// The maintainer decides this patch's proposals (docs/adr/092).
			// A member's proposal is a request to them, not a question to
			// the members: it waits, with no ballot and no clock, until an
			// admin approves it, declines it, or puts it to an advisory
			// vote. Born voting it was decided by the members' majority,
			// which the patch's own rules say decides nothing here.

			initialState = "awaiting_admin"

		case adminDecides && isNodeAdmin && req.PutToVote:
			// An admin asking the members first. The vote is advisory: it
			// runs on the ordinary ballot and closes on the ordinary clock,
			// and when it closes the proposal comes back to the admin with
			// the tally attached instead of resolving on it.
			initialState = "voting"
		}

		// A proposal with no ballot has no window either. NULL rather than a
		// date nothing watches: resolveProposal only runs where there is an
		// end to have passed, so the absence is what keeps an undecidable
		// proposal from being decided by a clock. A direct change carries no
		// window for the same reason — it was never open.
		var votingEnds interface{} = votingEndsAt
		if initialState == "elsewhere" || initialState == "awaiting_admin" || initialState == "in_effect" {
			votingEnds = nil
		}

		apID := ap.ProposalAPID(ap.GetDomain(), id)
		// Photograph the rules this vote will be judged by (docs/adr/047).
		// `gcJSON` is the config read above, before anything in this request
		// could have changed it — the terms in force at the moment voting
		// opens. From here the node's rules may move; this vote's may not.
		_, err := db.Exec(
			`INSERT INTO proposals (id, node_id, author_id, title, body, status, proposal_type, duration_hours, voting_ends_at, created_at, updated_at, ap_id, target_doc, proposed_branch, proposed_body, proposed_title, git_sha, base_sha, state, voting_terms, target_user_id, ai_use, removal, ban_days, interim_ban) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, nodeID, user.ID, req.Title, req.Body, "open", req.ProposalType, req.DurationHours, votingEnds, createdAt, createdAt, apID, req.TargetDoc, branchName, req.ProposedBody, req.ProposedTitle, gitSHA, baseSHA, initialState, termsJSON, nullIfEmpty(req.TargetUserID), aiAnswerValue(req.AIUse),
			nullIfEmpty(req.Removal), nullIfZero(req.BanDays), boolInt(req.InterimBan),
		)
		if err != nil {
			http.Error(w, `{"error":"failed to create proposal"}`, http.StatusInternalServerError)
			return
		}

		// Apply a direct change now (docs/adr/041). Amendments merge their
		// branch first; a merge failure leaves the record open rather than
		// claiming an application that didn't happen.
		if autoApplyNow {
			applied := true
			mergedSHA := ""
			if req.ProposalType == "amendment" && branchName != "" {
				dataDir := governance.GetDataDir()
				mergeName, mergeEmail := commitIdentity(user)
				sha, mergeErr := governance.MergeBranch(dataDir, nodeID, branchName, mergeName, mergeEmail)
				if mergeErr != nil {
					log.Printf("proposal %s: direct-change merge failed: %v", id, mergeErr)
					applied = false
				} else {
					mergedSHA = sha
					if err := governance.DeleteBranch(dataDir, nodeID, branchName); err != nil {
						log.Printf("proposal %s: delete merged branch %s: %v", id, branchName, err)
					}
					// Same post-merge DB syncs as the other apply paths (docs/adr/011).
					if req.TargetDoc == "governance-rules.json" || req.TargetDoc == "Governance Rules" {
						if err := syncRulesAndNotify(db, dataDir, nodeID, user.ID, id); err != nil {
							applyIncomplete(db, id, mergedSHA, "rules sync", err)
						}
					}
					if err := syncLiningToDB(db, nodeID, req.TargetDoc, req.ProposedTitle, user.ID); err != nil {
						applyIncomplete(db, id, mergedSHA, "charter mirror", err)
					}
				}
			}
			if applied {
				// 'approved' is the terminal success status everywhere else
				// (and the only one the schema CHECK allows — 'passed' was
				// silently rejected, leaving fast-tracked amendments 'open').
				// The sha travels with it: settleApplied writes both together.
				if err := settleApplied(db, id, mergedSHA, user.ID, createdAt); err != nil {
					applyIncomplete(db, id, mergedSHA, "settle", err)
				} else if req.ProposalType == "membership" && req.TargetUserID != "" && !isRemoval {
					// An admin's own nomination on an admin-decides patch
					// is their decision, made at creation, so it promotes
					// here and not on a vote that will never run.
					ratifyNomination(db, id, nodeID, req.TargetUserID, user.ID)
				}
			} else {
				// The INSERT above stamped state 'in_effect'; roll it back so
				// the unapplied record reads as an open proposal, not an
				// applied change. It gets the window it would have had, so
				// the open proposal has a clock like every other. If even that
				// write fails the row claims a change nothing made, which is
				// the one thing this must not do quietly.
				if _, err := db.Exec("UPDATE proposals SET state = 'voting', voting_ends_at = ? WHERE id = ?", votingEndsAt, id); err != nil {
					applyIncomplete(db, id, "", "reopen after failed merge", err)
				}
			}
		}

		auth.LogAuditEventJSON(db, user.ID, "proposal.create", "proposal", id, map[string]any{"state": initialState, "auto_applied": autoApplyNow}, clientIP(r))

		// The interim ban takes effect with the proposal, in the same act, so
		// there is never a moment when an admin has banned somebody and the
		// members have not been asked.
		if req.InterimBan {
			placeInterimBan(db, user.ID, nodeID, slug, id, req.TargetUserID)
		}

		var p model.Proposal
		if err := db.QueryRow(
			`SELECT id, node_id, author_id, title, body, status, proposal_type, duration_hours, voting_ends_at, created_at, updated_at, COALESCE(target_doc,''), COALESCE(proposed_branch,''), COALESCE(proposed_body,''), COALESCE(proposed_title,''), COALESCE(git_sha,''), COALESCE(state,'voting'), ai_use FROM proposals WHERE id = ?`, id,
		).Scan(&p.ID, &p.NodeID, &p.AuthorID, &p.Title, &p.Body, &p.Status, &p.ProposalType, &p.DurationHours, &p.VotingEndsAt, &p.CreatedAt, &p.UpdatedAt, &p.TargetDoc, &p.ProposedBranch, &p.ProposedBody, &p.ProposedTitle, &p.GitSHA, &p.State, &p.AIUse); err != nil {
			log.Printf("proposal %s: read back after create: %v", id, err)
		}

		// Broadcast to node followers, behind two gates that answer different
		// questions. Whether this patch publishes its deliberation at all
		// (docs/adr/2026-09-18-the-default-should-match-the-assumption.md):
		// without it the record is closed to a browser and delivered in full
		// to every remote follower, in copies that never come back. And, if it
		// does publish, whether the author's own membership is switched out of
		// sight (docs/adr/006) — writing a proposal takes a membership, so
		// attributing one asserts that membership to every remote reader.
		//
		// Synchronous, for the reason broadcastDocUpdate gives: this only
		// writes rows to the outbox queue, and a goroutine racing the
		// assertion leaves a test unable to tell "withheld" from "hasn't run
		// yet".
		if !isRemoval && governanceRecordIsPublic(db, nodeID) {
			if err := ap.BroadcastToFollowers(db, "node", nodeID, map[string]interface{}{
				"@context": ap.GovernanceContext(),
				"type":     "Create",
				"actor":    ap.NodeAPID(ap.GetDomain(), nodeID),
				"object":   ap.ProposalToObject(proposalForBroadcast(db, nodeID, p), ap.GetDomain(), !membershipHidden(db, nodeID, p.AuthorID)),
			}); err != nil {
				log.Printf("proposal %s: federate create: %v", id, err)
			}
		}

		// Write down who this announcement reaches with standing to vote, so
		// the hourly pass can tell a person who was never told from one who
		// was (docs/adr/093). Before the notify, because the notify is a
		// goroutine and this is the record it is measured against.
		if initialState == "voting" {
			seedVoteAudienceNow(db, id, nodeID)
		}

		// Notify members about the new proposal.
		var nodeName string
		if err := db.QueryRow("SELECT name FROM nodes WHERE id = ?", nodeID).Scan(&nodeName); err != nil {
			log.Printf("proposal %s: node name for the announcement: %v", id, err)
		}
		notify(notifications.Event{
			Type:     notifications.ProposalNew,
			NodeID:   nodeID,
			NodeSlug: slug,
			NodeName: nodeName,
			ActorID:  user.ID,
			EntityID: id,
			Title:    "New proposal: " + req.Title,
			Body:     excerpt(req.Body, 200),
			Link:     weblink.Proposal(slug, id),
		})

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if err := json.NewEncoder(w).Encode(p); err != nil {
			log.Printf("proposal create: writing the answer: %v", err)
		}
	}
}
