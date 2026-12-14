package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sort"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// GetProposal handles GET /api/v1/proposals/{id}.
func GetProposal(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		proposalID := r.PathValue("id")

		var p model.Proposal
		var authorName, appliedAt, targetUserName, nominationsCloseAt string
		var authorUsername, authorPatchName, targetUsername, targetPatchName string
		var seatsContested int
		err := db.QueryRow(
			`SELECT p.id, p.node_id, p.author_id, p.title, p.body, p.status, COALESCE(p.state,''), COALESCE(p.applied_at,''), p.proposal_type, p.duration_hours, p.voting_ends_at, p.created_at, p.updated_at,
			 COALESCE(p.target_doc,''), COALESCE(p.target_user_id,''), COALESCE(p.proposed_branch,''), COALESCE(p.proposed_body,''), COALESCE(p.proposed_title,''), COALESCE(p.git_sha,''),
			 p.seats_contested, COALESCE(p.nominations_close_at,''), p.ai_use,
			 `+patchNameExpr("u", "p.node_id")+` as author_name,
			 `+patchNameExpr("tu", "p.node_id")+` as target_user_name,
			 COALESCE(`+usernameExpr("u")+`,''), COALESCE(`+ownPatchNameExpr("u", "p.node_id")+`,''),
			 COALESCE(`+usernameExpr("tu")+`,''), COALESCE(`+ownPatchNameExpr("tu", "p.node_id")+`,'')
			 FROM proposals p
			 JOIN nodes n ON n.id = p.node_id
			 LEFT JOIN users u ON u.id = p.author_id
			 LEFT JOIN users tu ON tu.id = p.target_user_id
			 WHERE p.id = ? AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`, proposalID,
		).Scan(&p.ID, &p.NodeID, &p.AuthorID, &p.Title, &p.Body, &p.Status, &p.State, &appliedAt, &p.ProposalType, &p.DurationHours, &p.VotingEndsAt, &p.CreatedAt, &p.UpdatedAt, &p.TargetDoc, &p.TargetUserID, &p.ProposedBranch, &p.ProposedBody, &p.ProposedTitle, &p.GitSHA, &seatsContested, &nominationsCloseAt, &p.AIUse, &authorName, &targetUserName, &authorUsername, &authorPatchName, &targetUsername, &targetPatchName)
		if err != nil {
			http.Error(w, `{"error":"proposal not found"}`, http.StatusNotFound)
			return
		}

		// A single proposal on a closed record is a 404, not the list's
		// 200-with-the-setting
		// (docs/adr/2026-09-18-the-default-should-match-the-assumption.md).
		// Without the listing there is no legitimate way to be holding this
		// id, and it matches how a members-only charter answers.
		//
		// A removal is the room's and its subject's, whatever the record's
		// setting (canReadProposal).
		if !canReadProposal(db, r, p.NodeID, proposalID) {
			http.Error(w, `{"error":"proposal not found"}`, http.StatusNotFound)
			return
		}

		// The mirrored charter text follows that charter's visibility, even
		// when the proposal quoting it is public (docs/adr/036).
		docTextHidden := hiddenDocRedactor(db, r, p.NodeID)(p.TargetDoc)
		if docTextHidden {
			p.ProposedBody, p.ProposedTitle = "", ""
		}

		// A sense check is closed by its clock and resolved by nothing.
		senseCheck := isSenseCheck(db, proposalID)
		if senseCheck && p.Status == "open" && closeSenseCheck(db, proposalID) {
			// Includes a sense check with no end at all, which is closed.
			_ = db.QueryRow(`SELECT status, COALESCE(state,'') FROM proposals WHERE id = ?`, proposalID).Scan(&p.Status, &p.State)
		}

		// Vote resolution: if voting_ends_at has passed and status is open, resolve.
		if p.Status == "open" && p.VotingEndsAt != nil {
			endsAt, parseErr := clock.Parse(*p.VotingEndsAt)
			if parseErr == nil && time.Now().UTC().After(endsAt) {
				if senseCheck {
					closeSenseCheck(db, proposalID)
				} else {
					resolveProposal(db, proposalID)
				}
				// Re-read rather than patching Status alone: resolution
				// moves state too, and an auto-applied amendment also
				// stamps applied_at. Unconditionally, because an advisory
				// window closing moves state without returning a status
				// (docs/adr/092).
				if err := db.QueryRow(
					`SELECT status, COALESCE(state,''), COALESCE(applied_at,'') FROM proposals WHERE id = ?`, proposalID,
				).Scan(&p.Status, &p.State, &appliedAt); err != nil {
					log.Printf("get proposal %s: reload after resolution: %v", proposalID, err)
				}
			}
		}

		// Tally.
		approveCount, rejectCount, abstainCount := tallyProposal(db, proposalID)

		// Voter list — the whole record, with each ballot saying whether it
		// still counts. Deliberately not filtered like the tally.
		//
		// A vote is a fact; whether it counts is a separate question asked
		// fresh at read time (docs/adr/044). Dropping the uncounted ones from
		// this list answered the second question by erasing the first, and it
		// broke a third thing: the UI reads an empty voter list as "no vote
		// ever happened" to recognise a direct change (docs/adr/041). That
		// inference is only sound while the list is complete. Filtered, a
		// proposal that was genuinely voted on and passed would — once its
		// voters had left or been demoted — render as one that was applied
		// without a vote. A governance record must not describe a vote that
		// happened as a vote that did not.
		//
		// LEFT JOIN, so a voter with no membership row at all (an instance
		// admin from before the vote gate closed) still appears, uncounted:
		// countedBallot is NULL for them, and the CASE falls through to 0.
		// A hidden membership is not named to anyone outside the room
		// (docs/adr/006). Only members vote, so a public voter list naming
		// somebody publishes the one fact their switch took down — and
		// across a patch's proposals it reassembles the member list the
		// switch removed them from. The room itself still sees every name,
		// which is what ADR 006 means by hidden-inside-the-workspace.
		//
		// The row stays. Substituting the name rather than dropping the
		// ballot is what keeps the paragraph above true: the list is the
		// complete record, and ProposalDetail.svelte reads an empty one as
		// "no vote ever happened" to recognise a direct change. Filter it
		// and a proposal that was voted on and passed would claim it never
		// was.
		//
		// The substitution is in Go rather than in SQL like
		// displayNameExpr's, because this one turns on who is asking. A
		// tombstone is a fact about the row; a hidden membership is a fact
		// about the row *and* the viewer, and a per-viewer CASE is a worse
		// place to read that than a named boolean here.
		inRoom := viewerIsInPatchRoom(db, r, p.NodeID)
		removal, isRemoval := loadRemoval(db, proposalID)

		// Who is asking, by id, for the removal rule below and for my_vote.
		var myVote, viewerID string
		var myReasonCommentID *string
		cookie, _ := r.Cookie(auth.CookieName)
		if cookie != nil {
			if u, _ := auth.ValidateSession(db, cookie.Value); u != nil && u.SuspendedAt == nil {
				viewerID = u.ID
				// No row is no ballot: the zero values stand.
				_ = db.QueryRow(`SELECT v.value, CASE WHEN v.value = 'reject' THEN c.id END
					FROM votes v LEFT JOIN proposal_comments c ON c.id = v.comment_id
					WHERE v.proposal_id = ? AND v.user_id = ?`, proposalID, u.ID).Scan(&myVote, &myReasonCommentID)
			}
		}

		// A removal is a vote about a person, so its names are withheld while
		// it runs, from everybody, and afterwards from the person it names
		// (docs/adr/2026-12-07-a-removal-vote-shows-names-after-it-closes.md).
		// The entries stay, one per ballot, because an empty list reads as "no
		// vote was held" (docs/adr/041).
		voterNames := voterNamesFor(db, removal, isRemoval, p.NodeID, p.Status, viewerID)
		withhold := voterNames != "shown"

		type voterInfo struct {
			UserID      string `json:"user_id"`
			DisplayName string `json:"display_name"`
			Username    string `json:"username"`
			PatchName   string `json:"patch_name"`
			Value       string `json:"value"`
			Counted     bool   `json:"counted"`
			Withheld    bool   `json:"withheld,omitempty"`
			// The comment a reject was posted as, while it exists
			// (docs/adr/2026-12-06-a-reject-under-consensus-says-why.md); null otherwise.
			ReasonCommentID *string `json:"reason_comment_id"`
		}
		var voters []voterInfo
		rows, err := db.Query(
			`SELECT v.user_id, `+patchNameExpr("u", "p.node_id")+` as display_name, `+usernameExpr("u")+` as username, `+ownPatchNameExpr("u", "p.node_id")+`, v.value,
			        CASE WHEN `+countedBallot+` THEN 1 ELSE 0 END as counted,
			        COALESCE(m.visible, 1) as membership_visible,
			        CASE WHEN v.value = 'reject' THEN rc.id END as reason_comment_id
			 FROM votes v
			 LEFT JOIN proposal_comments rc ON rc.id = v.comment_id
			 JOIN users u ON u.id = v.user_id
			 JOIN proposals p ON p.id = v.proposal_id
			 LEFT JOIN memberships m ON m.user_id = v.user_id AND m.node_id = p.node_id
			 WHERE v.proposal_id = ?
			 ORDER BY v.created_at ASC`, proposalID,
		)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var vi voterInfo
				var membershipVisible bool
				if err := rows.Scan(&vi.UserID, &vi.DisplayName, &vi.Username, &vi.PatchName, &vi.Value, &vi.Counted, &membershipVisible, &vi.ReasonCommentID); err == nil {
					// COALESCE(...,1) above means a voter with no membership
					// row reads as visible. That is deliberate: they left, and
					// a departed voter has no membership to hide. ADR 006
					// governs a switch on a row that exists.
					if withhold {
						// No identity at all, and no link to a comment that
						// carries one. Not the hidden-member stand-in: that
						// names a kind of person, this names nobody.
						// A ballot that no longer counts is dropped: in a small room
						// everyone knows who voted and then left, so its entry would
						// name it. What is left is exactly what the counts add up to.
						if !vi.Counted {
							continue
						}
						vi = voterInfo{Value: vi.Value, Counted: vi.Counted, Withheld: true}
					} else if !membershipVisible && !inRoom {
						// The id goes with the name. Left in place it would
						// link one anonymous ballot to another across every
						// proposal this patch has run, which is the member
						// list again, assembled from the other end.
						vi.UserID, vi.Username, vi.PatchName = "", "", ""
						// A reason is a comment with its author's name on it, so
						// the link would name the ballot it is withholding.
						vi.ReasonCommentID = nil
						vi.DisplayName = HiddenMemberName
					}
					voters = append(voters, vi)
				}
			}
		}
		if voters == nil {
			voters = []voterInfo{}
		}
		if withhold {
			// Cast order is the one thing left that could name somebody: the
			// same list read again after the names come out, or beside the
			// audit trail, would line up by position. Entries that differ only
			// in value and counted are identical, so sorting on exactly those
			// leaves nothing else to order by.
			rank := map[string]int{"approve": 0, "reject": 1, "abstain": 2}
			sort.SliceStable(voters, func(i, j int) bool {
				if voters[i].Value != voters[j].Value {
					return rank[voters[i].Value] < rank[voters[j].Value]
				}
				return voters[i].Counted && !voters[j].Counted
			})
		}

		// Electorate size — drives the sole-voter notice in the UI
		// (docs/adr/041). Measured against this vote's own terms
		// (docs/adr/047), so the number matches who the gate will admit.
		gc, err := votingTerms(db, proposalID, p.NodeID)
		if err != nil {
			http.Error(w, `{"error":"failed to list proposals"}`, http.StatusInternalServerError)
			return
		}
		recused, err := recusedSubject(db, p.NodeID, gc, p.TargetUserID)
		if err != nil {
			http.Error(w, `{"error":"failed to list proposals"}`, http.StatusInternalServerError)
			return
		}
		eligibleCount, _, err := eligibleVotersExcept(db, p.NodeID, gc, recused)
		if err != nil {
			http.Error(w, `{"error":"failed to list proposals"}`, http.StatusInternalServerError)
			return
		}

		// Whether this viewer is in the electorate, answered by the same
		// condition VoteOnProposal gates on. The page used to work this out in
		// JavaScript from membership_role alone, which knows nothing about
		// min_voting_tenure_days — so a member inside the tenure window was
		// shown vote buttons and got a 403 on click. Deciding who may vote is
		// the server's answer to give (docs/adr/044); the client still decides
		// whether the proposal is in a state that accepts one.
		//
		// A proposal with no ballot answers no: `can_vote` is the gate's own
		// answer, and the gate refuses this one (docs/adr/053). The page also
		// hides the vote surfaces on the state, but the two must agree — a
		// payload saying you may vote on something nothing will accept a vote
		// for is the contradiction docs/adr/044 was written to end.
		//
		// And only while there is a ballot: `status = 'open'`, and a state
		// with a vote in it. A direct change used to answer true here — it is
		// born approved, and nothing above looked at that — which is the
		// same contradiction one field over.
		canVote := viewerID != "" && p.Status == "open" &&
			p.State != "elsewhere" && p.State != "awaiting_admin" &&
			inElectorateExcept(db, viewerID, p.NodeID, gc, recused)

		// The maintainer's proposal, on a maintainer's patch (docs/adr/092).
		// `advisory` says any tally here is advice, and `can_decide` is the
		// decide gate's own answer for this viewer — a patch admin, on a
		// proposal whose frozen terms are admin-decides, while it is open.
		// Both from the terms rather than the patch's live rules, like
		// everything else that decides a proposal (docs/adr/047).
		//
		// Neither is true of an election. The electorate closes a contest on
		// every patch, admin-decides included (docs/adr/051), so its ballot is
		// binding and decide refuses it; a payload offering Approve and
		// Decline on one is the contradiction docs/adr/044 was written to end.
		// The state test is decide's too: an `elsewhere` proposal is open and
		// no admin decides it here.
		// Whether this vote closes once everyone has answered it the same
		// way, and which of this viewer's ballots would be the one that does
		// (docs/adr/2026-12-03-a-vote-everyone-answered-the-same-way-is-decided.md).
		// The second is the warning before the click: after it there is no
		// vote left to change.
		closesOnTurnout := closesEarly(gc, seatsContested)
		closingChoices := []string{}
		if canVote && closesOnTurnout {
			closingChoices = closingBallots(db, proposalID, p.NodeID, viewerID, gc, recused)
		}

		advisory := gc.DecisionMethod == "admin" && seatsContested == 0
		canDecide := advisory && p.Status == "open" &&
			(p.State == "voting" || p.State == "awaiting_admin") && viewerID != "" &&
			userHasNodeRole(db, viewerID, p.NodeID, "admin")
		var declinedBy string
		if err := db.QueryRow(`SELECT COALESCE(`+patchNameExpr("u", "p.node_id")+`,'') FROM proposals p
		             JOIN users u ON u.id = p.declined_by WHERE p.id = ?`, proposalID).Scan(&declinedBy); err != nil && !errors.Is(err, sql.ErrNoRows) {
			log.Printf("get proposal %s: read declined_by: %v", proposalID, err)
		}

		electionCands := electionCandidates(db, proposalID, viewerID)
		result := map[string]interface{}{
			"id":          p.ID,
			"node_id":     p.NodeID,
			"author_id":   p.AuthorID,
			"author_name": authorName,
			// The handle and the name set for this patch, for the author
			// and for whoever the proposal is about: the page links the
			// name to the profile and shows the handle beside a patch name.
			"author_username":        authorUsername,
			"author_patch_name":      authorPatchName,
			"target_user_username":   targetUsername,
			"target_user_patch_name": targetPatchName,
			// Who the proposal is *about*, when it is about anyone — a
			// meritocratic nomination (docs/adr/051). Empty on every proposal
			// that decides a thing rather than a person.
			"target_user_id":   p.TargetUserID,
			"target_user_name": targetUserName,
			// Election fields, empty on every proposal that is not one
			// (docs/adr/051). The page needs the phase to know whether to show
			// nominations or a ballot, and both dates to say what happens next.
			"seats_contested":      seatsContested,
			"nominations_close_at": nominationsCloseAt,
			"election_phase":       electionPhase(seatsContested, nominationsCloseAt, p.Status),
			"candidates":           electionCands,
			// The candidates the last seat is tied between, by name, or
			// null, while voting is open. The tally breaks such a tie by who
			// stood first; this is how the page says so beforehand.
			"election_tie": electionTieNames(db, p.NodeID, proposalID, seatsContested, p.Status == "open", electionCands),
			// How many took part and how many had to. An ordinary proposal
			// has carried this since it existed, in approve/reject/abstain
			// against `eligible_voters`; an election's ballots live in their
			// own table, so those counts are all zero and the page had
			// nothing to say. Null on anything that is not an election.
			"election_turnout": electionTurnoutFor(db, seatsContested, proposalID, p.NodeID, gc),
			// Whether this viewer took part without approving anybody, so
			// the panel can render the ballot they hold rather than an empty
			// form that reads as not having voted (F-092).
			"i_abstained": abstained(db, proposalID, viewerID),
			"title":       p.Title,
			"body":        p.Body,
			// Whether AI made the proposed text
			// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md).
			"ai_use":         p.AIUse,
			"status":         p.Status,
			"proposal_type":  p.ProposalType,
			"duration_hours": p.DurationHours,
			"voting_ends_at": p.VotingEndsAt,
			"created_at":     p.CreatedAt,
			"updated_at":     p.UpdatedAt,
			"approve_count":  approveCount,
			"reject_count":   rejectCount,
			"abstain_count":  abstainCount,
			"voters":         voters,
			// shown, after_close or never, for this viewer, so the page can
			// say why a roster is not there.
			"voter_names": voterNames,
			"my_vote":     myVote,
			// Whether a reject on this proposal must carry a reason, from its
			// frozen terms and only while there is a ballot to cast; and the
			// viewer's own live reason, so a re-cast knows it needs no new one.
			"reject_needs_reason":  gc.RejectNeedsReason && p.Status == "open" && p.State == "voting",
			"my_reason_comment_id": myReasonCommentID,
			"eligible_voters":      eligibleCount,
			"can_vote":             canVote,
			"closes_on_turnout":    closesOnTurnout,
			"closing_ballots":      closingChoices,
			// On a closed proposal with no ballot from this viewer, whether
			// they were somebody who could have cast one, so the page can say
			// "You did not vote" only where that is true (F-070).
			"could_have_voted": p.Status != "open" && myVote == "" &&
				couldHaveVoted(db, viewerID, p.NodeID, gc, recused, voteClosedAt(p, appliedAt)),
			// The terms this vote is judged by, so the page can say so rather
			// than leaving a refused voter to guess (docs/adr/047). Fixed when
			// voting opened — which is created_at, already in this payload.
			"voting_terms": gc,
			// The tenure actually in force, which on a patch younger than its
			// own bar is none (docs/adr/098). The page must say this number
			// and never `voting_terms.min_voting_tenure_days`, or it recites a
			// rule the gate is not running.
			"tenure_days": effectiveTenureDays(db, p.NodeID, gc),
			// And, for a member the tenure is still holding back, the day it
			// stops: "you can vote from the 15th" is the whole answer to the
			// question they are actually asking.
			"vote_eligible_at": voteEligibleAt(db, p.NodeID, viewerID, gc),
			"state":            p.State,
			"applied_at":       appliedAt,
			"advisory":         advisory,
			"can_decide":       canDecide,
			"declined_by":      declinedBy,
			// What a removal does, when this is one: remove or ban, for how
			// long, and whether its subject is banned while the vote runs
			// (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
			"removal": removalPayload(removal, isRemoval),
			// What happens next, once settled (docs/adr/2026-12-06-a-decision-says-what-happens-next.md).
			// Never null, and the viewer's own answers are the server's:
			// the page offers a form only where the endpoint will take it.
			// Blocks are not applied: the proposal's own body is not either.
			"outcomes":        loadOutcomes(db, r, proposalID, p.NodeID, viewerID),
			"can_add_outcome": canAddOutcome(db, viewerID, p.NodeID, proposalID, p.AuthorID),
		}

		// A sense check has no ballot, so every field that describes one is
		// made inert and unmisleading here, in one place, rather than hoping
		// each computation above answers no for a state it was never written
		// for. `sense_check` is absent from every other proposal. Nothing in
		// it names anybody who answered
		// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
		if senseCheck {
			result["sense_check"] = senseCheckPayload(db, proposalID, p.NodeID, p.Status, p.State, p.VotingEndsAt, viewerID)
			result["voters"] = []voterInfo{}
			result["voter_names"] = "shown"
			result["approve_count"], result["reject_count"], result["abstain_count"] = 0, 0, 0
			result["my_vote"] = ""
			result["can_vote"] = false
			result["can_decide"] = false
			result["advisory"] = false
			result["closes_on_turnout"] = false
			result["closing_ballots"] = []string{}
			result["reject_needs_reason"] = false
			result["my_reason_comment_id"] = nil
			result["eligible_voters"] = 0
			result["could_have_voted"] = false
			result["vote_eligible_at"] = ""
			result["i_abstained"] = false
		}

		// The Discussion tab's badge (#368). The page read `comment_count`
		// from this payload for as long as the tab has had a badge, and
		// nothing ever sent it, so the badge was always 0 and never drawn.
		// Every comment, replies included: deletion is a hard delete that
		// cascades to replies, so the rows are exactly the thread. The
		// thread itself is behind the same canReadGovernanceRecord gate this
		// handler has already passed, so the number tells nobody anything
		// the comments endpoint would not. A failed count is left out of
		// the payload rather than sent as 0, which would state "nobody has
		// said anything" about a thread nobody counted.
		var commentCount int
		if err := db.QueryRow(`SELECT COUNT(*) FROM proposal_comments WHERE proposal_id = ?`, proposalID).Scan(&commentCount); err == nil {
			result["comment_count"] = commentCount
		}

		// Include amendment-specific fields if this is a governance amendment.
		// The two text fields — the proposed body and the current text it would
		// replace — are the charter itself, so they carry its visibility; the
		// rest of the amendment stays public.
		if p.TargetDoc != "" {
			result["target_doc"] = p.TargetDoc
			result["proposed_branch"] = p.ProposedBranch
			result["proposed_body"] = p.ProposedBody
			result["proposed_title"] = p.ProposedTitle
			result["git_sha"] = p.GitSHA
			result["doc_text_hidden"] = docTextHidden
			if !docTextHidden {
				currentContent, _ := governance.GetDocument(governance.GetDataDir(), p.NodeID, p.TargetDoc)
				result["current_doc_content"] = currentContent
				// A settled proposal's diff is against the text it was made
				// against, not the live one. Applied, the live text *is* the
				// proposed body, and a diff against it said "No changes" for a
				// change that changed something; closed unapplied, the live
				// text may have moved since, and the diff would describe a
				// proposal nobody made. Still pending (open, or approved and
				// waiting on an admin), the live text is what applying would
				// change, so it stays the comparison.
				if p.Status == "rejected" || p.Status == "withdrawn" || p.State == "in_effect" {
					found := false
					if p.GitSHA != "" {
						if prior, err := governance.GetDocumentBefore(governance.GetDataDir(), p.NodeID, p.TargetDoc, p.GitSHA); err == nil {
							result["prior_doc_content"] = prior
							found = true
							// Once the amendment is in effect the current text
							// *is* the proposed text, so a diff against it shows
							// nothing changed on the page of the change itself.
							// `base_doc_content` is the text the amendment
							// replaced: the document at the first parent of the
							// commit applying it put on main, which is the text
							// it was written against when nothing moved in
							// between and the text it actually displaced when
							// something did. Revisions rebuild the branch, so
							// `base_sha` would be stale for those; the applied
							// commit never is. An empty string means the
							// amendment created the document. Omitted where the
							// commit cannot be read — a repo rebuilt from the
							// database (docs/adr/084) carries synthetic history
							// — so a client falls back to the current text
							// rather than a false "everything was added".
							if p.State == "in_effect" {
								result["base_doc_content"] = prior
							}
						}
					}
					if !found {
						// No commit to read it from — a repo rebuilt from rows
						// (docs/adr/084) holds none of the old ones. Said
						// rather than papered over with the live text, which
						// is the wrong answer this field exists to replace.
						result["prior_doc_unavailable"] = true
					}
				}
			}
			// Whether this document was adopted elsewhere since the draft was
			// written, which makes the diff below a comparison against
			// something that has moved (docs/adr/053).
			if moved, decidedAt := amendmentGroundMoved(db, p.NodeID, p.TargetDoc, p.CreatedAt, p.Status); moved {
				result["ground_moved"] = true
				result["ground_moved_at"] = decidedAt
			}
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(result); err != nil {
			log.Printf("get proposal %s: encode response: %v", proposalID, err)
		}
	}
}
