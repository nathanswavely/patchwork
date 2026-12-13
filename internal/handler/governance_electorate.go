package handler

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// What a rule costs this patch today (docs/adr/104).
//
// The rules editor asks for a quorum as a bare percentage and a tenure bar as
// a bare number of days, and says nothing about what either comes to for the
// patch being edited. A simulated eight-person co-op took the Formal defaults
// — consensus, 50% quorum, thirty days' tenure — ran three proposals in its
// first month and carried none. Its founder read "Quorum (%)" beside a number
// box and had no way to learn that it meant four of her eight members had to
// act inside a fortnight, or that one reject would defeat anything the other
// seven approved.
//
// The arithmetic is not hard. It is just nowhere. This endpoint is the facts
// the editor needs to do it in front of the person while they choose, without
// a round trip per keystroke: how many people are in the room, how long each
// of them has been there, and how old the patch itself is.
//
// The tenures come as bare numbers, sorted, with no names attached — the
// question is "how many clear thirty days", and answering it does not need to
// say who. It is still a members-and-admins endpoint: the count of a patch's
// members is public (the quilt sizes a tile by it), and when its people
// arrived is a fact about the room.

// electorateFacts is the patch as the rules editor needs to reason about it.
type electorateFacts struct {
	// Members is everyone the electorate is drawn from: active admins and
	// members, before any tenure bar. A follower is not one (docs/adr/044).
	Members int `json:"members"`
	// TenureDays is how long each of those people has been here, in whole
	// days, longest first. `count(t >= bar)` is the electorate a bar of `bar`
	// days would leave — the same comparison `electorateFilter` makes in SQL.
	TenureDays []int `json:"tenure_days"`
	// PatchAgeDays is how old the patch is, because a patch younger than its
	// own bar has no bar (docs/adr/098) and an editor that did not know that
	// would tell a week-old co-op it had an electorate of nobody.
	PatchAgeDays int `json:"patch_age_days"`
}

// GovernanceElectorate handles GET /api/v1/nodes/{slug}/governance/electorate.
func GovernanceElectorate(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID := NodeIDFromSlug(db, r.PathValue("slug"))
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}
		// The room, which is the same set that may raise a rules proposal in
		// the first place. A 403 rather than a 404: the patch is public and
		// so are its rules; what is inside is who is in it.
		if user == nil || !mayPropose(db, user.ID, nodeID) {
			http.Error(w, `{"error":"only this patch's members can see who votes here"}`, http.StatusForbidden)
			return
		}

		facts := electorateFacts{TenureDays: []int{}}
		rows, err := db.Query(
			`SELECT CAST(julianday('now') - julianday(joined_at) AS INTEGER)
			 FROM memberships WHERE node_id = ? AND `+electorateMembership(""), nodeID)
		if err != nil {
			http.Error(w, `{"error":"failed to read the electorate"}`, http.StatusInternalServerError)
			return
		}
		for rows.Next() {
			var days int
			if rows.Scan(&days) != nil {
				continue
			}
			if days < 0 {
				days = 0
			}
			facts.TenureDays = append(facts.TenureDays, days)
		}
		rows.Close()
		facts.Members = len(facts.TenureDays)
		sort.Sort(sort.Reverse(sort.IntSlice(facts.TenureDays)))

		// An unreadable age reads as brand new, exactly as the tenure cap
		// treats it, so the editor and the gate agree about a patch neither
		// can date.
		facts.PatchAgeDays, _ = patchAgeDays(db, nodeID)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(facts)
	}
}

// countedBallot separates a vote that counts from a row that merely exists.
// It expects the ballot's membership joined as `m`.
//
// The electorate is active admins and members (see electorateMembership), but
// membership moves underneath a vote: a member can vote and then be demoted to
// follower, leave — LeaveNode sets status 'left' rather than deleting the row —
// or be banned. Nothing purges their votes, and deliberately so: the record of
// who voted is worth keeping. So the tally asks who counts *now* instead of
// trusting that every membership path remembered to clean up after itself.
// Every surface that counts ballots shares this predicate, so the resolution
// math and the tally people read can't diverge.
var countedBallot = electorateMembership("m.")

// tallyProposal counts a proposal's approve/reject/abstain ballots, excluding
// any cast by people the electorate no longer counts (see countedBallot).
func tallyProposal(db *database.DB, proposalID string) (approve, reject, abstain int) {
	approve, reject, abstain, _ = tallyProposalE(db, proposalID)
	return approve, reject, abstain
}

func tallyProposalE(db *database.DB, proposalID string) (approve, reject, abstain int, err error) {
	rows, err := db.Query(
		`SELECT v.value, COUNT(*)
		 FROM votes v
		 JOIN proposals p ON p.id = v.proposal_id
		 JOIN memberships m ON m.user_id = v.user_id AND m.node_id = p.node_id
		 WHERE v.proposal_id = ? AND `+countedBallot+`
		 GROUP BY v.value`, proposalID)
	if err != nil {
		return 0, 0, 0, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var value string
		var n int
		if err := rows.Scan(&value, &n); err != nil {
			return 0, 0, 0, err
		}
		switch value {
		case "approve":
			approve = n
		case "reject":
			reject = n
		case "abstain":
			abstain = n
		}
	}
	if err := rows.Err(); err != nil {
		return 0, 0, 0, err
	}
	return approve, reject, abstain, nil
}

// votingTerms returns the rules a proposal is judged by: the governance config
// photographed when its voting opened (docs/adr/047). Every surface that
// decides something about a running vote — who may cast a ballot, how many are
// eligible, whether quorum is met, which threshold carries it — asks here
// rather than reading the node's current config, so that a rules edit cannot
// redraw a contest people have already voted in.
//
// Falls back to the node's live config when the proposal carries no
// photograph: rows created before migration 045, and any resolved proposal,
// which the migration deliberately left NULL because its terms no longer
// decide anything.
//
// `amendment_auto_apply` is the exception and is NOT read from here — it says
// what happens after a vote, not who wins it, and a safety valve has to take
// effect when it is flipped. Callers that need it read the live config.
func votingTerms(db *database.DB, proposalID, nodeID string) (model.GovernanceConfig, error) {
	var termsJSON string
	err := db.QueryRow("SELECT COALESCE(voting_terms,'') FROM proposals WHERE id = ?", proposalID).Scan(&termsJSON)
	if err != nil && err != sql.ErrNoRows {
		return model.GovernanceConfig{}, err
	}
	if termsJSON == "" || termsJSON == "{}" {
		if err := db.QueryRow("SELECT COALESCE(governance_config,'{}') FROM nodes WHERE id = ?", nodeID).Scan(&termsJSON); err != nil {
			return model.GovernanceConfig{}, err
		}
		if termsJSON == "" {
			termsJSON = "{}"
		}
		var live model.GovernanceConfig
		if err := json.Unmarshal([]byte(termsJSON), &live); err != nil {
			return model.GovernanceConfig{}, err
		}
		// The stamp belongs to a proposal's own photograph; a patch's config
		// is never a source of it.
		live.RejectNeedsReason = false
		return live, nil
	}
	var gc model.GovernanceConfig
	if err := json.Unmarshal([]byte(termsJSON), &gc); err != nil {
		return model.GovernanceConfig{}, err
	}
	return gc, nil
}

// eligibleVoters returns how many people may currently vote on a node's
// proposals — active admins and members past the minimum voting tenure —
// and, when the electorate is exactly one person, that voter's user ID.
//
// The config passed in should be a proposal's votingTerms, not the node's
// live config, wherever the answer is about one proposal.
// recusedSubject returns the person a proposal's own terms bar from voting on
// it — its subject, when the patch recuses subjects (docs/adr/051).
//
// It returns "" when recusal would empty the electorate. Recusal exists to
// remove a conflicted voter, not to make a vote impossible: with nobody left
// eligible and a quorum above zero, quorumMet can never be true and the
// proposal sits open past its window forever — the exact silent-stall failure
// the comment in resolveProposal describes being fixed once already. A
// contrived self-vote is the lesser fault, and it is at least a vote that
// resolves.
func recusedSubject(db *database.DB, nodeID string, gc model.GovernanceConfig, targetUserID string) (string, error) {
	if !gc.SubjectRecusal || targetUserID == "" {
		return "", nil
	}
	remaining, _, err := eligibleVotersExcept(db, nodeID, gc, targetUserID)
	if err != nil {
		return "", err
	}
	if remaining == 0 {
		return "", nil
	}
	return targetUserID, nil
}

func eligibleVoters(db *database.DB, nodeID string, gc model.GovernanceConfig) (int, string, error) {
	return eligibleVotersExcept(db, nodeID, gc, "")
}

// eligibleVotersExcept is eligibleVoters with one person left out — the
// recused subject of the proposal being counted. The exclusion belongs here
// rather than at the gate alone because ADR 044's rule is that the gate, the
// denominator, the tally, and the UI all name one set: barring someone from
// casting while still dividing quorum by them would make a nomination
// unpassable.
func eligibleVotersExcept(db *database.DB, nodeID string, gc model.GovernanceConfig, exceptUserID string) (int, string, error) {
	ids, err := electorateUserIDs(db, nodeID, gc, exceptUserID)
	if err != nil {
		return 0, "", err
	}
	sole := ""
	if len(ids) == 1 {
		sole = ids[0]
	}
	return len(ids), sole, nil
}

// electorateUserIDs names the electorate rather than counting it: the same
// set eligibleVoters counts, the vote gate admits and the tally credits,
// listed out (docs/adr/044).
//
// Asking who is in the room is a different question from asking how many are,
// and the pass that tells people they still owe a vote needs the first one
// (docs/adr/093). It is one query, not a second definition: everything about
// who belongs comes from electorateFilter, and eligibleVoters is now a count
// of what this returns.
func electorateUserIDs(db *database.DB, nodeID string, gc model.GovernanceConfig, exceptUserID string) ([]string, error) {
	cond, tenureArgs := electorateFilter(db, nodeID, "", gc)
	args := append([]interface{}{nodeID}, tenureArgs...)
	if exceptUserID != "" {
		cond += " AND user_id != ?"
		args = append(args, exceptUserID)
	}
	rows, err := db.Query(`SELECT user_id FROM memberships WHERE node_id = ? AND `+cond+` ORDER BY joined_at`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return ids, nil
}

// quorumReached is the quorum test, written once. resolveProposal decides a
// vote with it; the turnout notice tells people where the vote stands with it
// (docs/adr/093). A notice quoting arithmetic the resolver does not run would
// be worse than no notice.
func quorumReached(gc model.GovernanceConfig, cast, eligible int) bool {
	return gc.QuorumPercent == 0 || (eligible > 0 && (cast*100/eligible) >= gc.QuorumPercent)
}

// votesNeededForQuorum is the smallest number of ballots that satisfies
// quorumReached, or 0 where this patch asks for no quorum. The ceiling, not
// the percentage: "4 needed" is the sentence a person can act on, and
// "50% needed" is the one five simulated members read and did nothing about.
func votesNeededForQuorum(gc model.GovernanceConfig, eligible int) int {
	if gc.QuorumPercent <= 0 || eligible <= 0 {
		return 0
	}
	needed := (eligible*gc.QuorumPercent + 99) / 100
	if needed > eligible {
		needed = eligible
	}
	return needed
}

// thresholdMet says whether the votes for and against carry a proposal under
// a threshold. Abstentions count toward quorum and never here.
//
// "At least two thirds" has to hold at exactly two thirds, which is what the
// templates and the vote panel promise. The check this replaced compared a
// float against 0.667, and 2/3 is 0.6666..., so 2-1, 4-2 and 6-3 all failed.
// Integers have no rounding to get wrong.
func thresholdMet(threshold string, approve, reject int) bool {
	switch threshold {
	case "supermajority":
		return approve > 0 && 3*approve >= 2*(approve+reject)
	case "consensus":
		return reject == 0 && approve > 0
	default: // "majority"
		return approve > reject
	}
}

// effectiveThreshold is the threshold a proposal is judged by under terms: an
// amendment's own when the terms set one, otherwise the decision method. The
// tally and the reject-reason stamp both ask this, so they cannot disagree.
func effectiveThreshold(gc model.GovernanceConfig, proposalType string) string {
	if proposalType == "amendment" && gc.AmendmentThreshold != "" {
		return gc.AmendmentThreshold
	}
	return gc.DecisionMethod
}

// stampRejectReason sets reject_needs_reason in a proposal's terms JSON, true
// exactly when one reject defeats it and the vote decides something: judged by
// consensus, not an election (CreateProposal never makes one), and not
// advisory (docs/adr/092), and not a removal: a reject there is somebody
// defending a person, and must not need a named public statement. It always writes the key, so a value arriving in a
// patch's stored config is overwritten rather than trusted.
func stampRejectReason(termsJSON, proposalType string, isRemoval bool) string {
	var gc model.GovernanceConfig
	if json.Unmarshal([]byte(termsJSON), &gc) != nil {
		return termsJSON
	}
	terms := map[string]any{}
	if json.Unmarshal([]byte(termsJSON), &terms) != nil {
		return termsJSON
	}
	if !isRemoval && gc.DecisionMethod != "admin" && effectiveThreshold(gc, proposalType) == "consensus" {
		terms["reject_needs_reason"] = true
	} else {
		delete(terms, "reject_needs_reason")
	}
	out, err := json.Marshal(terms)
	if err != nil {
		return termsJSON
	}
	return string(out)
}

// clearRejectReason drops reject_needs_reason from a terms JSON: for terms
// copied from a patch's config where no proposal-specific stamp applies.
func clearRejectReason(termsJSON string) string {
	terms := map[string]any{}
	if json.Unmarshal([]byte(termsJSON), &terms) != nil {
		return termsJSON
	}
	delete(terms, "reject_needs_reason")
	out, err := json.Marshal(terms)
	if err != nil {
		return termsJSON
	}
	return string(out)
}

// electorateMembership is the condition a `memberships` row must meet for its
// person to belong to a patch's electorate: an active admin or member.
// CONTEXT.md, "Member count" — following carries no voting rights. `prefix`
// qualifies the columns with a table alias ("m."); pass "" when the query names
// only one table.
//
// The electorate is one set, expressed once (docs/adr/044). It went wrong three
// times because the gate and the denominator each said who could vote in their
// own words; the fix is that they no longer have their own words.
func electorateMembership(prefix string) string {
	return prefix + "status = 'active' AND " + prefix + "role IN ('admin','member')"
}

// effectiveTenureDays is the minimum voting tenure a patch may require right
// now: the configured number, capped at the patch's own age in whole days
// (docs/adr/098). Nobody can be asked to have been here longer than the
// patch has — on the Formal defaults a patch made this morning asked its
// founder for thirty days, counted an electorate of nobody, and lapsed its
// own first rules vote with no ballots.
//
// Age runs from `founded_at` where the patch states one (a date; an
// organisation moving rules it already lives by keeps its full bar from the
// first day) and otherwise from the row's creation instant. The instant, not
// its date: anchoring on midnight would put the founder outside the cutoff
// for part of every day of the ramp.
//
// Every reader of MinVotingTenureDays goes through here — the gate, the
// denominator, the denial message and the "needs your vote" count — so the
// electorate stays one set (docs/adr/044).
func effectiveTenureDays(db *database.DB, nodeID string, gc model.GovernanceConfig) int {
	if gc.MinVotingTenureDays <= 0 {
		return 0
	}
	age, known := patchAgeDays(db, nodeID)
	if !known {
		// A row with no readable age is treated as brand new rather than
		// ancient: the cap exists to let people vote, and an unreadable
		// timestamp should not be the thing that stops them.
		return 0
	}
	// Younger than its own bar, a patch has no bar (docs/adr/098). Not
	// min(bar, age): that only ever admits people who joined on the first
	// day, because everyone after has less tenure than the patch has age
	// and so waits the full configured number anyway — the co-op's board,
	// joining on day two, would have been shut out of the first month's
	// votes, which is the finding this exists to fix. The rule protects a
	// community from newcomers, and until the patch is as old as the rule
	// there is nobody who is not one.
	if age < gc.MinVotingTenureDays {
		return 0
	}
	return gc.MinVotingTenureDays
}

// patchAgeDays is how old a patch is, in whole days, and whether that is
// knowable at all.
//
// Age runs from `founded_at` where the patch states one (a date; an
// organisation moving rules it already lives by keeps its full bar from the
// first day) and otherwise from the row's creation instant. The instant, not
// its date: anchoring on midnight would put the founder outside the cutoff
// for part of every day of the ramp.
//
// Its own function because two surfaces ask: the tenure cap enforces it, and
// the rules editor states it back to the person setting the bar
// (docs/adr/104). One definition, or the editor promises a date the gate does
// not honour.
func patchAgeDays(db *database.DB, nodeID string) (int, bool) {
	var foundedAt, createdAt string
	if err := db.QueryRow("SELECT COALESCE(founded_at,''), created_at FROM nodes WHERE id = ?", nodeID).Scan(&foundedAt, &createdAt); err != nil {
		// An unreadable row has no knowable age.
		return 0, false
	}
	var since time.Time
	if d, err := time.Parse("2006-01-02", foundedAt); err == nil {
		since = d
	} else if t, err := parseStoredInstant(createdAt); err == nil {
		since = t
	} else {
		return 0, false
	}
	age := int(time.Since(since).Hours() / 24)
	if age < 0 {
		age = 0
	}
	return age, true
}

// parseStoredInstant reads a stored ISO 8601 timestamp in either of the
// shapes the schema writes: with milliseconds (the strftime default) or
// without.
func parseStoredInstant(s string) (time.Time, error) {
	return clock.Parse(s)
}

// electorateFilter is electorateMembership plus the minimum voting tenure in
// force — the whole condition for "may vote here, right now" — together with
// the args the tenure term binds. The tenure is effectiveTenureDays, never
// the raw configured number.
func electorateFilter(db *database.DB, nodeID, prefix string, gc model.GovernanceConfig) (string, []interface{}) {
	cond := electorateMembership(prefix)
	var args []interface{}
	if days := effectiveTenureDays(db, nodeID, gc); days > 0 {
		// Stored timestamps are ISO 8601 with a 'T'; format the cutoff the
		// same way so the string comparison stays chronological.
		cond += " AND " + prefix + "joined_at <= strftime('%Y-%m-%dT%H:%M:%fZ', 'now', ?)"
		args = append(args, fmt.Sprintf("-%d days", days))
	}
	return cond, args
}

// voteEligibleAt is the day a member still inside the tenure window may
// first cast a ballot here, as a date, or "" when tenure is not what is
// stopping them — they may already vote, they are not in the room at all,
// or this patch has no tenure bar in force.
//
// The page needs this because the frozen terms carry the *configured*
// number and the gate enforces the *effective* one (docs/adr/098), so a
// page reading `min_voting_tenure_days` recites a rule that may not be
// running. Five simulated members read "voting requires 30 days'
// membership" under a button that took their vote; one pressed it and
// could not tell whether it had counted.
func voteEligibleAt(db *database.DB, nodeID, userID string, gc model.GovernanceConfig) string {
	days := effectiveTenureDays(db, nodeID, gc)
	if days <= 0 || userID == "" {
		return ""
	}
	var eligible, today string
	err := db.QueryRow(
		`SELECT date(joined_at, ?), date('now') FROM memberships
		 WHERE node_id = ? AND user_id = ? AND `+electorateMembership(""),
		fmt.Sprintf("+%d days", days), nodeID, userID,
	).Scan(&eligible, &today)
	if err != nil || eligible <= today {
		return ""
	}
	return eligible
}

// mayPropose reports whether one person may author a proposal on a node.
//
// It is electorateMembership without the tenure clause, and deliberately so:
// the minimum *voting* tenure gates casting a ballot, not raising the question.
// Everything else about the two is the same set, so it is read off the same
// condition rather than spelled out again (docs/adr/044) — the frontend gates
// say `isAdmin || membershipRole === 'member' || membershipRole === 'admin'`,
// and this is that sentence in SQL.
func mayPropose(db *database.DB, userID, nodeID string) bool {
	var one int
	return db.QueryRow(
		`SELECT 1 FROM memberships WHERE node_id = ? AND user_id = ? AND `+electorateMembership(""),
		nodeID, userID,
	).Scan(&one) == nil
}

// inElectorate reports whether one person may currently vote on a node's
// proposals. Every surface that asks "may this person vote?" — the vote gate,
// and the governance hub's "needs your vote" count, which must not nudge
// someone the gate will refuse — asks it here.
func inElectorate(db *database.DB, userID, nodeID string, gc model.GovernanceConfig) bool {
	return inElectorateExcept(db, userID, nodeID, gc, "")
}

// inElectorateExcept is inElectorate with the recused subject taken out, so
// the gate and the denominator agree (docs/adr/044).
func inElectorateExcept(db *database.DB, userID, nodeID string, gc model.GovernanceConfig, exceptUserID string) bool {
	if exceptUserID != "" && userID == exceptUserID {
		return false
	}
	cond, args := electorateFilter(db, nodeID, "", gc)
	all := append([]interface{}{nodeID, userID}, args...)
	var one int
	return db.QueryRow(
		`SELECT 1 FROM memberships WHERE node_id = ? AND user_id = ? AND `+cond, all...,
	).Scan(&one) == nil
}

// electorateDenial explains why a person may not vote, or returns "" when they
// may. The two answers worth telling apart — not one of us, not here long
// enough — are both read off the one electorate condition rather than from a
// second implementation of it.
func electorateDenial(db *database.DB, userID, nodeID string, gc model.GovernanceConfig) string {
	return electorateDenialExcept(db, userID, nodeID, gc, "")
}

// electorateDenialExcept adds the third answer recusal makes possible: this
// proposal is about you. It is named separately from the other two because a
// recused subject is not "not one of us" — they are in the electorate for
// every other vote, and telling them they are not a member would be false.
func electorateDenialExcept(db *database.DB, userID, nodeID string, gc model.GovernanceConfig, exceptUserID string) string {
	if exceptUserID != "" && userID == exceptUserID {
		return "this patch does not let people vote on proposals about themselves"
	}
	if inElectorate(db, userID, nodeID, gc) {
		return ""
	}
	if days := effectiveTenureDays(db, nodeID, gc); days > 0 && inElectorate(db, userID, nodeID, model.GovernanceConfig{}) {
		return fmt.Sprintf("must be a member for at least %d days to vote", days)
	}
	return "must be member of node to vote"
}
