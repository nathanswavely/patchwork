package handler

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// join is a helper to avoid importing strings in this file for a single use.
func join(elems []string, sep string) string {
	result := ""
	for i, e := range elems {
		if i > 0 {
			result += sep
		}
		result += e
	}
	return result
}

// DefaultLiningTitle/Body live in the governance package (docs/adr/011) so
// the canonical governance_docs row and the forked community-standards.md
// are two representations of one document — same title-derived filename,
// same body. These aliases keep existing callers and tests working.
const DefaultLiningTitle = governance.DefaultLiningTitle

// DefaultLiningBody is the body for the auto-created governance doc — the
// head of the shipped lineage (docs/adr/037), so it is a var, not a const.
var DefaultLiningBody = governance.DefaultLiningBody

// CreateDefaultLining creates the lining for a node: kind='lining' is its
// durable identity, and it is born public — the one doc the members-only
// default never applies to (docs/adr/037). Best-effort mirrors to the node's
// governance repo exactly like AutoUpdateLinings' heal path does — until
// this, the create path (including patch setup, docs/adr/039) was the one
// write that never reached git, a live-verified bug.
func CreateDefaultLining(db *database.DB, nodeID, userID string) {
	id := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO governance_docs (id, node_id, title, body, kind, visibility, created_by) VALUES (?, ?, ?, ?, 'lining', 'public', ?)`,
		id, nodeID, DefaultLiningTitle, DefaultLiningBody, userID,
	); err != nil {
		log.Printf("lining: create for node %s: %v", nodeID, err)
		return
	}

	if dataDir := governance.GetDataDir(); dataDir != "" {
		var slug string
		if err := db.QueryRow("SELECT slug FROM nodes WHERE id = ?", nodeID).Scan(&slug); err == nil {
			commitMsg := "The lining, v" + strconv.Itoa(governance.CurrentLiningVersion()) + " (shipped with Patchwork)"
			if _, gitErr := governance.DirectEdit(dataDir, nodeID,
				governanceFilename(DefaultLiningTitle), governance.CurrentLiningBody(),
				"Patchwork", "patchwork@"+slug+".local", commitMsg); gitErr != nil {
				log.Printf("lining: git mirror for node %s: %v", nodeID, gitErr)
			}
		}
	}
}

// outsiderProposalFilter is what a reader outside the room never gets: a
// removal is the room's on every surface, even on a public record. The public
// proposals feed reads the same fragment, so the two cannot disagree.
const outsiderProposalFilter = " AND p.removal IS NULL"

// ListProposals handles GET /api/v1/nodes/{slug}/proposals.
func ListProposals(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// A closed record answers 200 with an empty list and its own setting
		// beside it, never 404
		// (docs/adr/2026-09-18-the-default-should-match-the-assumption.md).
		// A client seeing only an empty array cannot tell "no proposals yet"
		// from "withheld", and those two want opposite copy — the same reason
		// ListMembers states public_member_list back.
		if !canReadGovernanceRecord(db, r, nodeID) {
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(map[string]interface{}{
				"items":       []interface{}{},
				"next_cursor": "",
				// Nobody outside the room owes a ballot here, and the field
				// is present in both branches so a client reads it the same
				// way whichever it got.
				"awaiting_your_vote":       0,
				"total":                    0,
				"public_governance_record": "nobody",
			}); err != nil {
				log.Printf("list proposals: writing the answer: %v", err)
			}
			return
		}

		after, limit := parsePaginationParams(r)
		status := r.URL.Query().Get("status")

		// A sense check whose window ran out since the last sweep is closed
		// before it is listed, so the list does not say "open" about a
		// question nobody can answer any more.
		closeExpiredSenseChecks(db, nodeID)

		query := `SELECT p.id, p.node_id, p.author_id, p.title, p.body, p.status, COALESCE(p.state,''), p.proposal_type, p.duration_hours, p.voting_ends_at, p.created_at, p.updated_at,
			COALESCE(p.target_doc,''), COALESCE(p.proposed_branch,''), COALESCE(p.proposed_body,''), COALESCE(p.proposed_title,''), COALESCE(p.git_sha,''), p.ai_use,
			` + patchNameExpr("u", "p.node_id") + ` as author_name,
			` + usernameExpr("u") + `, ` + ownPatchNameExpr("u", "p.node_id") + `,
			(SELECT COUNT(*) FROM votes v JOIN memberships m ON m.user_id = v.user_id AND m.node_id = p.node_id
				WHERE v.proposal_id = p.id AND v.value = 'approve' AND ` + countedBallot + `) as approve_count,
			(SELECT COUNT(*) FROM votes v JOIN memberships m ON m.user_id = v.user_id AND m.node_id = p.node_id
				WHERE v.proposal_id = p.id AND v.value = 'reject' AND ` + countedBallot + `) as reject_count,
			(SELECT COUNT(*) FROM votes v JOIN memberships m ON m.user_id = v.user_id AND m.node_id = p.node_id
				WHERE v.proposal_id = p.id AND v.value = 'abstain' AND ` + countedBallot + `) as abstain_count,
			COALESCE(p.applied_at, p.updated_at) AS decided_at,
			COALESCE(p.seats_contested,0), COALESCE(p.nominations_close_at,''),
			COALESCE(p.removal,''), p.sense_check
			FROM proposals p
			LEFT JOIN users u ON u.id = p.author_id
			WHERE p.node_id = ?`
		args := []interface{}{nodeID}

		// The filter is by outcome, not by the status column (docs/adr/097,
		// amended). A lapse and an unsettled contest both carry `rejected` —
		// the schema's only terminal "no", and adding a fifth would be a
		// migration for a word — so filtering on the column put three
		// proposals nobody rejected in a drawer labelled Rejected. The two
		// state values are what the product means, and the query reads them.
		//
		// Built once and appended to both the page and the total below, so a
		// header counting one set over a list showing another is not a thing
		// this endpoint can do.
		var filter string
		var filterArgs []interface{}
		switch status {
		case "", "all":
			// Every proposal.
		case "not_decided":
			filter = " AND COALESCE(p.state,'') IN ('lapsed', 'unsettled')"
		case "rejected":
			filter = " AND p.status = 'rejected' AND COALESCE(p.state,'') NOT IN ('lapsed', 'unsettled')"
		default:
			filter = " AND p.status = ?"
			filterArgs = append(filterArgs, status)
		}
		// A removal is the room's even where the record is public
		// (canReadProposal), so outside the room it is neither listed nor
		// counted.
		if !viewerIsInPatchRoom(db, r, nodeID) {
			filter += outsiderProposalFilter
		}
		// A search is part of the filter, so `total` counts the matches and
		// the finder's question gets the same answer the list would.
		if search := searchParam(r); search != "" {
			filter += " AND p.title LIKE ?" + likeEscape
			filterArgs = append(filterArgs, containsPattern(search))
		}
		query += filter
		args = append(args, filterArgs...)

		// How many match, against how many this page carries.
		//
		// A glimpse takes three with no count, so a press running seven
		// contests published three identically-titled rows and nothing said
		// so: "The press's page shows three. The file has six, going back to
		// December 2025. Three of them I have never seen mentioned anywhere
		// on this site. I only know they happened because I opened a zip
		// file." The events glimpse has read its own total this way for as
		// long as it has been capped; this is the same fact for the other
		// list on the same page.
		var total int
		countArgs := append([]interface{}{nodeID}, filterArgs...)
		if err := db.QueryRow(`SELECT COUNT(*) FROM proposals p WHERE p.node_id = ?`+filter, countArgs...).Scan(&total); err != nil {
			log.Printf("list proposals: count: %v", err)
			http.Error(w, `{"error":"failed to list proposals"}`, http.StatusInternalServerError)
			return
		}

		if after != "" {
			query += " AND p.id < ?"
			args = append(args, after)
		}
		query += " ORDER BY p.id DESC LIMIT ?"
		args = append(args, limit+1)

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to list proposals"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		type proposalItem struct {
			model.Proposal
			AuthorName string `json:"author_name"`
			// The handle (blank for a deleted account) and the name the
			// author set for this patch (blank when they set none).
			AuthorUsername  string `json:"author_username"`
			AuthorPatchName string `json:"author_patch_name"`
			ApproveCount    int    `json:"approve_count"`
			RejectCount     int    `json:"reject_count"`
			AbstainCount    int    `json:"abstain_count"`
			// When a closed proposal closed, by the same expression the
			// Record files it under (governance_record.go), so the list and
			// the Record cannot name two different days for one decision.
			// Empty on an open row: a decision that has not happened has no
			// date, and updated_at on an open row is only the last edit.
			DecidedAt string `json:"decided_at,omitempty"`
			// An election, told apart the way the detail page tells it
			// (election_view.go). Without it a contest that settled on no
			// ballots read as a direct change "applied by" whoever the
			// author column names, when the calendar opened it and nobody
			// applied anything (F-137, docs/adr/109).
			SeatsContested int    `json:"seats_contested"`
			ElectionPhase  string `json:"election_phase,omitempty"`
			// "remove" or "ban" on a removal proposal, so a list can say
			// what one is without opening it.
			Removal string `json:"removal,omitempty"`
			// A sense check, so the list can badge it and say neither "vote"
			// nor approve/reject counts (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
			SenseCheck bool `json:"sense_check"`
		}

		docHidden := hiddenDocRedactor(db, r, nodeID)

		var proposals []proposalItem
		for rows.Next() {
			var p proposalItem
			var decidedAt, nominationsCloseAt string
			var senseCheck bool
			if err := rows.Scan(&p.ID, &p.NodeID, &p.AuthorID, &p.Title, &p.Body, &p.Status, &p.State, &p.ProposalType, &p.DurationHours, &p.VotingEndsAt, &p.CreatedAt, &p.UpdatedAt, &p.TargetDoc, &p.ProposedBranch, &p.ProposedBody, &p.ProposedTitle, &p.GitSHA, &p.AIUse, &p.AuthorName, &p.AuthorUsername, &p.AuthorPatchName, &p.ApproveCount, &p.RejectCount, &p.AbstainCount, &decidedAt, &p.SeatsContested, &nominationsCloseAt, &p.Removal, &senseCheck); err != nil {
				continue
			}
			p.SenseCheck = senseCheck
			p.ElectionPhase = electionPhase(p.SeatsContested, nominationsCloseAt, p.Status)
			if p.Status != "open" {
				p.DecidedAt = decidedAt
			}
			if docHidden(p.TargetDoc) {
				p.ProposedBody, p.ProposedTitle = "", ""
			}
			proposals = append(proposals, p)
		}

		var nextCursor string
		if len(proposals) > limit {
			nextCursor = proposals[limit-1].ID
			proposals = proposals[:limit]
		}
		if proposals == nil {
			proposals = []proposalItem{}
		}

		// How many of this patch's open proposals are still waiting on this
		// caller (F-108).
		//
		// The Dashboard's attention block counted the rows it had just
		// fetched, so the front door went on saying "1 open proposal" after
		// the member voted, while the Governance hub two clicks in had
		// already dropped it. Two members checked their ballot a second
		// time to see whether it had saved. The hub was right, so the hub's
		// count is the one both surfaces read: one definition of what a
		// person still owes, including every reason they might owe nothing
		// — tenure, recusal, an election in nominations, a ballot already
		// cast, and a contest they turned up to and approved nobody in.
		//
		// Beside the page of items rather than derived from it, because it
		// is a count of the whole patch and the items are one page. Zero
		// for a signed-out reader and for anybody holding no vote here.
		awaiting := 0
		if user := middleware.UserFromContext(r.Context()); user != nil {
			var gcJSON string
			if err := db.QueryRow("SELECT COALESCE(governance_config,'{}') FROM nodes WHERE id = ?", nodeID).Scan(&gcJSON); err != nil {
				log.Printf("list proposals: governance config for the awaiting count: %v", err)
			} else {
				awaiting = countProposalsAwaitingVote(db, nodeID, user.ID, gcJSON)
			}
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"items":                    proposals,
			"next_cursor":              nextCursor,
			"total":                    total,
			"awaiting_your_vote":       awaiting,
			"public_governance_record": "everyone",
		}); err != nil {
			log.Printf("list proposals: writing the answer: %v", err)
		}
	}
}
