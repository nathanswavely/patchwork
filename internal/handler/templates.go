package handler

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// GetTemplate handles GET /api/v1/governance/templates/{id}.
// Returns template metadata + full document contents.
func GetTemplate() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		templateID := r.PathValue("id")

		// Find the template metadata.
		var info *governance.TemplateInfo
		for _, t := range governance.TemplateList() {
			if t.ID == templateID {
				info = &t
				break
			}
		}
		if info == nil {
			http.Error(w, `{"error":"template not found"}`, http.StatusNotFound)
			return
		}

		// The documents a patch made from this template holds, in the order
		// its Documents page lists them: the lining, then the template's own.
		// Each is exactly the row the patch is born with (CreateTemplateDocs),
		// title and body, so the preview cannot promise a document the patch
		// will not have. It walked a map before, which also shuffled them.
		type docContent struct {
			Filename string `json:"filename"`
			Title    string `json:"title"`
			Content  string `json:"content"`
		}
		docs := []docContent{{
			Filename: governance.Filename(governance.DefaultLiningTitle),
			Title:    governance.DefaultLiningTitle,
			Content:  governance.DefaultLiningBody,
		}}
		for _, d := range governance.TemplateDocuments(templateID) {
			docs = append(docs, docContent{Filename: governance.Filename(d.Title), Title: d.Title, Content: d.Body})
		}

		// Parse the rules for this template.
		var rules json.RawMessage
		if rulesContent, ok := governance.ExportDefaultFiles()["templates/"+templateID+"/governance-rules.json"]; ok {
			rules = json.RawMessage(rulesContent)
		}

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]interface{}{
			"template":  info,
			"documents": docs,
			"rules":     rules,
		})
	}
}

// countProposalsAwaitingVote counts the open proposals a person may still cast
// a ballot on: ones they haven't voted on, in whose electorate they stand.
//
// Membership is read once — role and tenure are facts about the person, not
// about any one proposal — but the tenure *requirement* is read per proposal
// from its own voting terms (docs/adr/047), because a patch that raised the
// bar has open votes on both sides of the change. `nodeGCJSON` is the patch's
// live config, used for proposals that carry no terms of their own.
func countProposalsAwaitingVote(db *database.DB, nodeID, userID, nodeGCJSON string) int {
	var role, status, joinedAt string
	err := db.QueryRow(
		"SELECT role, status, joined_at FROM memberships WHERE node_id = ? AND user_id = ?",
		nodeID, userID,
	).Scan(&role, &status, &joinedAt)
	if err != nil || status != "active" || (role != "admin" && role != "member") {
		return 0
	}
	joined, parseErr := clock.Parse(joinedAt)
	if parseErr != nil {
		// An unreadable joined_at can't be shown to clear any requirement.
		// Only a patch with no tenure rule at all can still count.
		joined = time.Now().UTC()
	}

	// Two kinds of open proposal are not awaiting anyone's vote, and both would
	// otherwise be counted because `votes` holds no row for them:
	//
	//   - A proposal on a patch that decides elsewhere has no ballot at all
	//     (docs/adr/053). Counting it produces "1 proposal needs your vote"
	//     pointing at a page with no vote buttons. One waiting on the
	//     maintainer (docs/adr/092) has none either, until an admin opens
	//     an advisory vote — at which point its state is 'voting' and it
	//     counts like any other.
	//   - An election's ballot is rows in `election_ballots`, not `votes`
	//     (docs/adr/051), so a NOT EXISTS against `votes` is true for every
	//     election forever — during nominations, when no ballot may be cast,
	//     and after someone has already approved a slate.
	//
	// An election has a second way to be answered. Taking part without
	// approving anybody writes `election_abstentions` and no
	// `election_ballots` row, so a contest a member had deliberately turned
	// up to went on being counted as one they owed a ballot on. That table
	// arrived after this query did, which is the way a count like this
	// decays: the new act was added to the tally that decides the contest
	// and not to the nudge that chases it.
	//
	// docs/adr/044's rule is that the nudge names the same set the gate does.
	rows, err := db.Query(
		`SELECT COALESCE(p.voting_terms,''), COALESCE(p.target_user_id,'') FROM proposals p
		 -- a sense check is never a vote owed (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md)
		 WHERE p.node_id = ? AND p.status = 'open' AND p.sense_check = 0
		 AND COALESCE(p.state,'') NOT IN ('elsewhere', 'awaiting_admin')
		 AND (p.seats_contested = 0 OR (
		       p.voting_ends_at IS NOT NULL
		       AND NOT EXISTS (SELECT 1 FROM election_ballots b
		                       WHERE b.proposal_id = p.id AND b.voter_id = ?)
		       AND NOT EXISTS (SELECT 1 FROM election_abstentions a
		                       WHERE a.proposal_id = p.id AND a.voter_id = ?)))
		 AND NOT EXISTS (SELECT 1 FROM votes v WHERE v.proposal_id = p.id AND v.user_id = ?)`,
		nodeID, userID, userID, userID,
	)
	if err != nil {
		return 0
	}
	defer rows.Close()

	count := 0
	for rows.Next() {
		var termsJSON, targetUserID string
		if rows.Scan(&termsJSON, &targetUserID) != nil {
			continue
		}
		if termsJSON == "" || termsJSON == "{}" {
			termsJSON = nodeGCJSON
		}
		var gc model.GovernanceConfig
		if termsJSON != "" {
			if err := json.Unmarshal([]byte(termsJSON), &gc); err != nil {
				log.Printf("templates: parse voting terms for %s: %v", nodeID, err)
			}
		}
		// The tenure in force is capped at the patch's age (docs/adr/098),
		// read through the same helper the gate uses.
		if days := effectiveTenureDays(db, nodeID, gc); days > 0 {
			if time.Since(joined) < time.Duration(days)*24*time.Hour {
				continue
			}
		}
		// A proposal about you is not awaiting your vote. Where the patch
		// recuses its subject (docs/adr/051) the gate refuses the ballot, and
		// ADR 044's rule is that the nudge names the same set the gate does.
		// Where it does not, the subject may vote, but a candidate told that
		// their own candidacy "needs" them is being asked to vote themselves
		// onto the council (F-042). The proposal stays in every list and its
		// page keeps its buttons; only the nudge is quiet.
		//
		// The one exception is recusedSubject's: when nobody else could vote
		// on it, the subject's ballot is the only one there will be, and the
		// proposal really does need it.
		if targetUserID == userID {
			if others, _, err := eligibleVotersExcept(db, nodeID, gc, userID); err != nil || others > 0 {
				continue
			}
		}
		count++
	}
	return count
}

// GovernanceOverview handles GET /api/v1/nodes/{slug}/governance/overview.
// Returns a comprehensive governance status for a patch.
func GovernanceOverview(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// Get governance config and roster visibility from DB cache.
		var gcJSON, membershipPolicy string
		rosterSetting := "nobody"
		if err := db.QueryRow(
			"SELECT COALESCE(governance_config,'{}'), membership_policy, public_member_list FROM nodes WHERE id = ?",
			nodeID,
		).Scan(&gcJSON, &membershipPolicy, &rosterSetting); err != nil {
			if err == sql.ErrNoRows {
				http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
				return
			}
			http.Error(w, `{"error":"failed to list members"}`, http.StatusInternalServerError)
			return
		}
		var overviewGC model.GovernanceConfig
		if gcJSON != "" {
			if err := json.Unmarshal([]byte(gcJSON), &overviewGC); err != nil {
				log.Printf("templates: parse governance_config for %s: %v", nodeID, err)
			}
		}

		// Get admin list.
		type adminInfo struct {
			UserID      string `json:"user_id"`
			Username    string `json:"username"`
			DisplayName string `json:"display_name"`
			AvatarURL   string `json:"avatar_url"`
			JoinedAt    string `json:"joined_at"`
		}

		// The council named here is a public member list by another route, and
		// it used to run no gate at all: not the patch's public_member_list
		// (docs/adr/095), not the member's own visible switch (docs/adr/006).
		// So a patch that had taken its roster down published its admins here
		// anyway, and a hidden admin was named to anyone — found by opening
		// the page on a patch set to `nobody`
		// (docs/adr/2026-09-18-the-default-should-match-the-assumption.md).
		//
		// The room always sees its own council. Outside it, `nobody` withholds
		// the names and `everyone`/`admins` both show admins — this is the one
		// listing where those two rungs agree, since admins are what it lists.
		// The member's switch subtracts on top, the one direction no patch
		// setting may overrule.
		adminInsider := viewerIsInPatchRoom(db, r, nodeID)
		adminQuery := `SELECT u.id, ` + usernameExpr("u") + `, ` + patchNameExpr("u", "m.node_id") + `, CASE WHEN u.deleted_at IS NOT NULL THEN '' ELSE COALESCE(u.avatar_url, '') END, m.joined_at
			 FROM memberships m JOIN users u ON m.user_id = u.id
			 WHERE m.node_id = ? AND m.role = 'admin' AND m.status = 'active'`
		if !adminInsider {
			adminQuery += ` AND COALESCE(m.visible, 1) = 1`
		}
		adminQuery += ` ORDER BY m.joined_at ASC`

		var admins []adminInfo
		var rows *sql.Rows
		var err error
		if adminInsider || rosterSetting != "nobody" {
			rows, err = db.Query(adminQuery, nodeID)
		}
		if rows != nil && err == nil {
			defer rows.Close()
			for rows.Next() {
				var a adminInfo
				if err := rows.Scan(&a.UserID, &a.Username, &a.DisplayName, &a.AvatarURL, &a.JoinedAt); err != nil {
					log.Printf("templates: scan admin for %s: %v", nodeID, err)
					continue
				}
				admins = append(admins, a)
			}
		}
		if admins == nil {
			admins = []adminInfo{}
		}

		// Count documents the viewer can actually open — a count that includes
		// charters they can't reach reads as a broken link, not a hint.
		docQuery := "SELECT COUNT(*) FROM governance_docs WHERE node_id = ?"
		if !canReadPatchDocs(db, r, nodeID) {
			docQuery += " AND visibility = 'public'"
		}
		var docCount int
		if err := db.QueryRow(docQuery, nodeID).Scan(&docCount); err != nil {
			log.Printf("templates: count docs for %s: %v", nodeID, err)
		}

		// Count proposals by status — for a viewer the proposals list will
		// actually open to.
		//
		// It counted for everybody, so a patch whose deliberation is closed
		// (public_governance_record = nobody) published "1 open proposal" as
		// a link to a page that answers "This content is only visible to
		// members." A founder read the pair and said the page was willing to
		// tell her a number it would not stand behind. The document count
		// three lines up has always been asked this way, for the same reason
		// written there: a count of things the viewer cannot reach is a
		// broken link rather than a hint.
		//
		// Withheld rather than zeroed. Zero is a number, and "0 open
		// proposals" over a patch running one is the false-empty that
		// admins_withheld below exists to avoid; the client reads the flag
		// before the counts.
		recordReadable := canReadGovernanceRecord(db, r, nodeID)
		var openProposals, openSenseChecks, passedProposals, rejectedProposals int
		if recordReadable {
			// Removals count only for the room, which is the only place
			// they are listed (canReadProposal).
			roomOnly := " AND (removal IS NULL OR ?)"
			inRoom := viewerIsInPatchRoom(db, r, nodeID)
			// A sense check is open but is not an open proposal, so it is counted
			// on its own beside this one and the two sum to the list's Open
			// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
			_ = db.QueryRow("SELECT COUNT(*) FROM proposals WHERE node_id = ? AND status = 'open' AND sense_check = 0"+roomOnly, nodeID, inRoom).Scan(&openProposals)
			_ = db.QueryRow("SELECT COUNT(*) FROM proposals WHERE node_id = ? AND status = 'open' AND sense_check = 1"+roomOnly, nodeID, inRoom).Scan(&openSenseChecks)
			_ = db.QueryRow("SELECT COUNT(*) FROM proposals WHERE node_id = ? AND status = 'approved'"+roomOnly, nodeID, inRoom).Scan(&passedProposals)
			_ = db.QueryRow("SELECT COUNT(*) FROM proposals WHERE node_id = ? AND status = 'rejected'"+roomOnly, nodeID, inRoom).Scan(&rejectedProposals)
		}

		// Count proposals needing current user's vote — but only for someone
		// who may actually cast one. This counted every open proposal the
		// viewer hadn't voted on regardless of role or tenure, so a follower
		// was told "2 proposals need your vote" and VoteOnProposal answered
		// 403: the electorate has to be one set on the nudge too, not just at
		// the gate (docs/adr/044).
		//
		// Each open proposal is judged by the terms it opened with
		// (docs/adr/047), so this is no longer one question about the patch —
		// the viewer can be in one vote's electorate and outside another's,
		// when a tenure requirement changed between them. Ask per proposal.
		var needsVote int
		// viewerOf: a nudge is something the page says to a reader, so an
		// admin previewing their patch as a visitor is not owed one. Found
		// by the preview-equals-a-stranger test, which is what that test
		// is for (see view_as_visitor.go).
		if user := viewerOf(r); user != nil {
			needsVote = countProposalsAwaitingVote(db, nodeID, user.ID, gcJSON)
		}

		// Member count.
		var memberCount int
		if err := db.QueryRow("SELECT COUNT(*) FROM memberships WHERE node_id = ? AND status = 'active' AND role IN ('admin', 'member')", nodeID).Scan(&memberCount); err != nil {
			log.Printf("templates: count members for %s: %v", nodeID, err)
		}

		// The named successor, on maintainer patches only (docs/adr/051).
		// Read through designatedSuccessor so a person who has since left the
		// patch reads as nobody — the same answer the leave path gives, rather
		// than a name the overview shows and succession would refuse.
		// Gated by the patch's roster setting and member visibility switch,
		// matching admins and seats above.
		successor := map[string]string{}
		if gcLeadership := leadershipModel(db, nodeID); gcLeadership == "maintainer" {
			if sid := designatedSuccessor(db, nodeID); sid != "" {
				if adminInsider || memberIdentityPublic(db, nodeID, sid, rosterSetting) {
					var username, displayName string
					if err := db.QueryRow("SELECT "+usernameExpr("u")+", "+patchNameExpr("u", "?")+" FROM users u WHERE u.id = ?", nodeID, sid).Scan(&username, &displayName); err == nil {
						successor = map[string]string{"user_id": sid, "username": username, "display_name": displayName}
					}
				}
			}
		}

		resp := map[string]interface{}{
			"rules": json.RawMessage(gcJSON),
			// The contest this patch is running, and when its council next
			// faces the electorate (docs/adr/051). Both nil/empty on a patch
			// that does not elect, so the hub renders neither.
			// An open contest is a proposal, and its "See the candidates"
			// link lands on the same refusal the counts above do, so it is
			// asked through the same gate.
			"election":      electionIfReadable(db, nodeID, recordReadable),
			"next_term_end": nextTermEnd(db, nodeID),
			// The council's chairs, held and vacant (docs/adr/100). The
			// admin list above says who holds power; this says how many
			// positions there are, which is the number the next contest
			// contests and the number a member is asking about when they
			// wonder how to get on the council. Empty on every patch that
			// does not elect, so the hub renders nothing.
			// Each chair carries its own answer to "what happens to this
			// one" — vacant and fillable by nomination today, in the contest
			// running now, contested when the calendar opens on a date, or
			// held with no calendar at all. The page states that per row
			// instead of three general facts about councils side by side.
			// Asked through the same gate the admin list above is asked
			// through, because a chair's holder is an admin and this is the
			// other place the page names one.
			"seats": withholdSeatHolders(db, seatsOf(db, nodeID, overviewGC), nodeID, adminInsider, rosterSetting),
			// When the calendar next opens a contest. Derived from the
			// seats' own term ends, never stored (see nextContestOpens).
			"next_contest_opens": nextContestOpens(db, nodeID, overviewGC),
			"membership_policy":  membershipPolicy,
			"admins":             admins,
			// Which kind of empty `admins` is. Withholding the names made the
			// page report the patch as leaderless — "nobody holds the admin
			// role here" over a patch with a council — which is worse than
			// the leak it replaced, and is exactly what docs/adr/095 means by
			// letting an empty list say something false. The client reads
			// this before it reads the length.
			"admins_withheld": !adminInsider && rosterSetting == "nobody",
			// Which kind of zero the proposal counts are, for the same reason
			// admins_withheld sits above them.
			"proposals_withheld": !recordReadable,
			"successor":          successor,
			"member_count":       memberCount,
			"document_count":     docCount,
			"open_proposals":     openProposals,
			"open_sense_checks":  openSenseChecks,
			"passed_proposals":   passedProposals,
			"rejected_proposals": rejectedProposals,
			"needs_vote":         needsVote,
			// Whether the inactivity sweep has asked members to step in and
			// somebody still could (docs/adr/2026-10-19-an-interim-admin-is-asked-first.md).
			// Without it the page told a patch with questions out that only
			// an instance admin could put anybody back, directly under the
			// question whose Accept does exactly that. A yes or no, never who:
			// an offer is between the patch and the person asked.
			"interim_offers_open": interimOffersOpen(db, nodeID),
		}

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, resp)
	}
}
