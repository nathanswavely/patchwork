package handler

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// A member is removed the way the patch decides
// (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
//
// Removing and banning are two acts. A removal ends a membership: the row goes
// to 'left' and the person may come back through the patch's ordinary door. A
// ban also closes every door, following included, and may end on a date.
//
// Who does either follows decision_method. On an admin-decides patch, and on a
// patch that decides its proposals elsewhere, an admin acts directly
// (UpdateMember). On a voting patch it is a removal proposal the members
// decide, which an admin may open with an interim ban that takes effect at
// once and that the vote then settles. A follower is only ever banned, by an
// admin directly, on every template: following is not membership, and a ban
// on watching is a safety tool rather than a membership decision.

// interimVoteHours is how long the vote behind an interim ban runs. Shorter
// than an ordinary vote, because somebody is out of the room while it runs
// and the vote is what decides whether they should be. Formal's conflict
// resolution has always said the council reviews an emergency removal within
// 48 hours; this is that review, held by the members.
const interimVoteHours = 48

// maxBanDays caps a ban's length at ten years, so a typo cannot write a date
// SQLite and the page disagree about. A longer ban is a ban with no end.
const maxBanDays = 3650

// nodeGovernanceConfig reads a patch's live rules.
func nodeGovernanceConfig(db *database.DB, nodeID string) model.GovernanceConfig {
	var gcJSON string
	_ = db.QueryRow("SELECT COALESCE(governance_config,'{}') FROM nodes WHERE id = ?", nodeID).Scan(&gcJSON)
	var gc model.GovernanceConfig
	_ = json.Unmarshal([]byte(gcJSON), &gc)
	return gc
}

// removalByVote reports whether removing a member of this patch is the
// members' decision rather than an admin's. Everywhere the patch puts its
// proposals to a vote, a removal is one more proposal. Where the admin
// decides every proposal (docs/adr/092), or where proposals are decided at a
// meeting Patchwork is not at (docs/adr/053), there is no vote here to hold,
// and the admin acts.
func removalByVote(db *database.DB, nodeID string) bool {
	gc := nodeGovernanceConfig(db, nodeID)
	return gc.DecisionMethod != "admin" && gc.ProposalVenue != "elsewhere"
}

// removalByVoteDenial is what an admin who tried to remove or ban a member
// directly on a voting patch is told: which mechanism runs, and that it does
// not leave them unable to act.
const removalByVoteDenial = "this patch decides removals by vote: propose removing them, or ban them now and the members vote on it"

// activeAdminCount counts a patch's active admins.
func activeAdminCount(db *database.DB, nodeID string) int {
	var n int
	_ = db.QueryRow("SELECT COUNT(*) FROM memberships WHERE node_id = ? AND role = 'admin' AND status = 'active'", nodeID).Scan(&n)
	return n
}

// vacateSeatsOf frees every chair a person holds on a patch. Any act that ends
// an admin's role ends their seat with it: a chair held by somebody who is no
// longer an admin is a chair nothing can fill, because vacantSeat only finds
// empty ones. Before this, only account deletion, an election and the
// inactivity sweep ever emptied one.
func vacateSeatsOf(db *database.DB, actorID, nodeID, userID, reason string) {
	rows, err := db.Query("SELECT id FROM seats WHERE node_id = ? AND holder_id = ?", nodeID, userID)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()
	for _, id := range ids {
		if _, err := db.Exec("UPDATE seats SET holder_id = NULL WHERE id = ?", id); err != nil {
			log.Printf("seat %s: vacate failed: %v", id, err)
			continue
		}
		auth.LogAuditEventJSON(db, actorID, "seat.vacated", "seat", id,
			map[string]any{"node_id": nodeID, "holder_id": userID, "reason": reason}, "")
	}
}

// parseBanUntil reads the end of a ban as sent by a client: a date
// ("2027-03-01", which ends at the start of that day in UTC) or an instant.
// Empty means no end. It must be in the future: a ban that has already ended
// is a removal, and the client should say so.
func parseBanUntil(s string) (string, string) {
	if s == "" {
		return "", ""
	}
	var t time.Time
	var err error
	if len(s) == len("2006-01-02") {
		t, err = time.Parse("2006-01-02", s)
	} else {
		t, err = clock.Parse(s)
	}
	if err != nil {
		return "", "banned_until must be a date (YYYY-MM-DD)"
	}
	if !t.After(time.Now().UTC()) {
		return "", "banned_until must be in the future"
	}
	if t.After(time.Now().UTC().AddDate(0, 0, maxBanDays)) {
		return "", fmt.Sprintf("a ban can be set for at most %d days; leave the end empty for a ban with no end", maxBanDays)
	}
	return clock.Format(t), ""
}

// banUntilFromDays is when a ban of n days that starts now ends. Zero is no
// end.
func banUntilFromDays(n int) interface{} {
	if n <= 0 {
		return nil
	}
	return clock.Format(time.Now().UTC().AddDate(0, 0, n))
}

// removeMembershipTx performs the membership row update for a removal inside a
// caller-managed transaction, requiring an active row and RowsAffected() == 1.
func removeMembershipTx(tx *sql.Tx, nodeID, userID string) error {
	res, err := tx.Exec(`UPDATE memberships SET status = 'left', banned_until = NULL,
		requested_at = NULL, join_message = NULL, invited_at = NULL, invited_by = NULL
		WHERE user_id = ? AND node_id = ? AND status = 'active'`, userID, nodeID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return sql.ErrNoRows
	}
	return nil
}

// removeMembership ends a membership: the row leaves, everything open on it
// goes, and the room stops being able to reach them. Shared by a direct
// removal and a carried removal proposal.
func removeMembership(db *database.DB, actorID, nodeID, userID string, wasAdmin bool) error {
	if _, err := db.Exec(`UPDATE memberships SET status = 'left', banned_until = NULL,
		requested_at = NULL, join_message = NULL, invited_at = NULL, invited_by = NULL
		WHERE user_id = ? AND node_id = ?`, userID, nodeID); err != nil {
		return err
	}
	DropContactSharesFor(db, userID, nodeID)
	if wasAdmin {
		vacateSeatsOf(db, actorID, nodeID, userID, "removed")
	}
	return nil
}

// banMembershipTx performs the membership row update for a direct ban inside a
// caller-managed transaction, requiring an active row and RowsAffected() == 1.
// The requests for help the person asked of the patch are withdrawn in the
// same transaction (helpWithdrawRecipientTx), since the patch can no longer
// serve them; the caller tells the volunteers who had accepted, after commit
// (notifyHelpRequestsWithdrawn).
func banMembershipTx(tx *sql.Tx, nodeID, userID string, until interface{}) ([]helpWithdrawal, error) {
	res, err := tx.Exec(`UPDATE memberships SET status = 'banned', banned_until = ?,
		requested_at = NULL, join_message = NULL, invited_at = NULL, invited_by = NULL
		WHERE user_id = ? AND node_id = ? AND status = 'active'`, until, userID, nodeID)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n != 1 {
		return nil, sql.ErrNoRows
	}
	return helpWithdrawRecipientTx(tx, nodeID, userID)
}

// banMembership bans: out of the room, and every door closed until `until`
// (nil for no end). Shared by a direct ban and a carried removal proposal
// that bans. Never an interim ban (placeInterimBan), which holds the person
// out while the members vote and so ends nothing.
func banMembership(db *database.DB, actorID, nodeID, userID string, wasAdmin bool, until interface{}) error {
	// A follower banned with a request or an invitation open loses it with
	// the follow: there is no answer left to give, and an invitation
	// outliving a ban would be the quiet un-ban InviteMember refuses. Their
	// own requests for help end with the ban, in the same transaction.
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`UPDATE memberships SET status = 'banned', banned_until = ?,
		requested_at = NULL, join_message = NULL, invited_at = NULL, invited_by = NULL
		WHERE user_id = ? AND node_id = ?`, until, userID, nodeID); err != nil {
		return err
	}
	withdrawn, err := helpWithdrawRecipientTx(tx, nodeID, userID)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	notifyHelpRequestsWithdrawn(db, withdrawn)
	// A banned person is out of the room, so the room stops being able to
	// reach them (docs/adr/083).
	DropContactSharesFor(db, userID, nodeID)
	// And a ban closes every door, the calendar's included (patch_trust.go).
	dropPatchTrust(db, userID, nodeID)
	if wasAdmin {
		vacateSeatsOf(db, actorID, nodeID, userID, "banned")
	}
	return nil
}

// nodeSlugName reads the two things a notification names a patch by.
func nodeSlugName(db *database.DB, nodeID string) (string, string) {
	var slug, name string
	_ = db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&slug, &name)
	return slug, name
}

// banEndPhrase is how a notification says when a ban ends.
func banEndPhrase(until interface{}) string {
	s, ok := until.(string)
	if !ok || s == "" {
		return ""
	}
	t, err := clock.Parse(s)
	if err != nil {
		return ""
	}
	return " until " + t.Format("January 2, 2006")
}

// notifyRemoved tells the person they were removed, and how it was decided.
func notifyRemoved(db *database.DB, nodeID, actorID, userID, how string) {
	slug, name := nodeSlugName(db, nodeID)
	notify(notifications.Event{
		Type:     notifications.MembershipRemoved,
		NodeID:   nodeID,
		NodeSlug: slug,
		NodeName: name,
		ActorID:  actorID,
		TargetID: userID,
		Title:    "You were removed from " + name,
		Body:     how + " You can rejoin the way anyone joins this patch.",
		Link:     weblink.Patch(slug),
	})
}

// notifyBanned tells the person they were banned, until when, and how it was
// decided.
func notifyBanned(db *database.DB, nodeID, actorID, userID, how string, until interface{}) {
	slug, name := nodeSlugName(db, nodeID)
	notify(notifications.Event{
		Type:     notifications.MembershipBanned,
		NodeID:   nodeID,
		NodeSlug: slug,
		NodeName: name,
		ActorID:  actorID,
		TargetID: userID,
		Title:    "You were banned from " + name + banEndPhrase(until),
		Body:     how + " You can't join, follow or ask to join while the ban lasts.",
		Link:     weblink.Patch(slug),
	})
}

// removalRequest is a removal proposal's own fields, as CreateProposal reads
// them.
type removalRequest struct {
	Removal    string `json:"removal"`
	BanDays    int    `json:"ban_days"`
	InterimBan bool   `json:"interim_ban"`
}

// validateRemoval checks a removal proposal before anything is written.
// Returns an error message and an HTTP status, or "" when it is good.
func validateRemoval(db *database.DB, nodeID, authorID, targetID string, req removalRequest) (string, int) {
	if req.Removal != "remove" && req.Removal != "ban" {
		return "removal must be remove or ban", http.StatusBadRequest
	}
	if req.BanDays < 0 || req.BanDays > maxBanDays {
		return fmt.Sprintf("ban_days must be between 1 and %d, or left out for a ban with no end", maxBanDays), http.StatusBadRequest
	}
	if req.BanDays > 0 && req.Removal != "ban" {
		return "ban_days applies only to a removal that bans", http.StatusBadRequest
	}
	if !removalByVote(db, nodeID) {
		return "this patch's admin removes members directly; there is no vote to hold", http.StatusConflict
	}
	if targetID == authorID {
		return "you can't remove yourself; leave the patch instead", http.StatusBadRequest
	}
	var role string
	if err := db.QueryRow(
		"SELECT role FROM memberships WHERE user_id = ? AND node_id = ? AND status = 'active'",
		targetID, nodeID,
	).Scan(&role); err != nil || (role != "member" && role != "admin") {
		return "a removal is about an active member of this patch; an admin bans a follower directly", http.StatusConflict
	}
	if role == "admin" && activeAdminCount(db, nodeID) <= 1 {
		return "they are this patch's only admin, and a patch keeps at least one", http.StatusConflict
	}
	if req.InterimBan && !userHasNodeRole(db, authorID, nodeID, "admin") {
		return "only an admin of this patch can ban somebody while the vote runs", http.StatusForbidden
	}
	var open int
	_ = db.QueryRow(`SELECT COUNT(*) FROM proposals WHERE node_id = ? AND target_user_id = ?
	             AND removal IS NOT NULL AND status = 'open'`, nodeID, targetID).Scan(&open)
	if open > 0 {
		return "a vote on removing them is already open", http.StatusConflict
	}
	return "", 0
}

// removalVotingTerms is the photograph a removal vote is judged by: the
// patch's ordinary rules, with its subject recused. The person a removal is
// about does not vote on it, on any patch, and the terms are where that
// belongs: every surface that asks who may vote on a proposal already reads
// its terms (docs/adr/047), so the gate, the denominator and the nudge all
// leave them out without a second rule. On a consensus patch it is what stops
// the person named from vetoing their own removal. recusedSubject's floor
// still holds: recusal never empties the electorate.
//
// A map rather than model.GovernanceConfig, so every key the stored config
// carries survives, including ones this binary does not know.
//
// Behind an interim ban the window is interimVoteHours, so the terms say that
// too: the proposal page recites `default_vote_duration_hours` as "how long a
// vote stays open", and a 48-hour vote reciting the patch's week would be a
// page stating a rule this vote is not running.
func removalVotingTerms(gcJSON string, interim bool) string {
	terms := map[string]any{}
	if json.Unmarshal([]byte(gcJSON), &terms) != nil {
		terms = map[string]any{}
	}
	terms["subject_recusal"] = true
	if interim {
		terms["default_vote_duration_hours"] = interimVoteHours
	}
	out, err := json.Marshal(terms)
	if err != nil {
		return gcJSON
	}
	return string(out)
}

// placeInterimBan bans the subject of a removal proposal at once, keeping
// their role and their seat, so a vote that does not carry can put them back
// exactly as they were.
func placeInterimBan(db *database.DB, actorID, nodeID, slug, proposalID, targetID string) {
	if _, err := db.Exec(`UPDATE memberships SET status = 'banned', banned_until = NULL
		WHERE user_id = ? AND node_id = ? AND status = 'active'`, targetID, nodeID); err != nil {
		log.Printf("proposal %s: interim ban failed: %v", proposalID, err)
		return
	}
	auth.LogAuditEventJSON(db, actorID, "membership.interim_ban", "membership", membershipRowID(db, nodeID, targetID),
		map[string]any{"node_id": nodeID, "target_user_id": targetID, "proposal_id": proposalID}, "")
	_, name := nodeSlugName(db, nodeID)
	notify(notifications.Event{
		Type:     notifications.MembershipBanned,
		NodeID:   nodeID,
		NodeSlug: slug,
		NodeName: name,
		ActorID:  actorID,
		TargetID: targetID,
		EntityID: proposalID,
		Title:    "You were banned from " + name + " while its members vote",
		Body:     "An admin banned you and asked the members to vote on removing you. If the vote does not carry, you are back as you were.",
		Link:     weblink.Proposal(slug, proposalID),
	})
}

// removalProposal is what settling a removal needs to know about one.
type removalProposal struct {
	ID, NodeID, TargetID, Removal string
	BanDays                       int
	InterimBan                    bool
}

// loadRemoval reads a proposal's removal fields; ok is false when it is not a
// removal.
func loadRemoval(db *database.DB, proposalID string) (removalProposal, bool) {
	var rp removalProposal
	var removal, target *string
	var banDays *int
	var interim int
	if db.QueryRow(`SELECT node_id, removal, target_user_id, ban_days, interim_ban FROM proposals WHERE id = ?`, proposalID).
		Scan(&rp.NodeID, &removal, &target, &banDays, &interim) != nil {
		return rp, false
	}
	if removal == nil || *removal == "" {
		return rp, false
	}
	rp.ID = proposalID
	rp.Removal = *removal
	if target != nil {
		rp.TargetID = *target
	}
	if banDays != nil {
		rp.BanDays = *banDays
	}
	rp.InterimBan = interim == 1
	return rp, true
}

// settleRemoval runs when a removal proposal closes, however it closes. A
// carried vote applies itself: the members deciding is the whole decision, as
// it is for a ratified nomination, and an admin "applying" it afterwards would
// be a veto. Every other ending lifts an interim ban: a vote that did not
// carry never keeps anybody out. Idempotent: it reads the membership as it
// stands and acts only where there is something to do.
func settleRemoval(db *database.DB, proposalID string, carried bool) {
	rp, ok := loadRemoval(db, proposalID)
	if !ok || rp.TargetID == "" {
		return
	}
	var role, status string
	if db.QueryRow("SELECT role, status FROM memberships WHERE user_id = ? AND node_id = ?", rp.TargetID, rp.NodeID).
		Scan(&role, &status) != nil {
		return
	}
	// Held out of the room by this vote's interim ban, or still in it.
	held := rp.InterimBan && status == "banned"

	if !carried {
		if !held {
			return
		}
		if _, err := db.Exec(`UPDATE memberships SET status = 'active', banned_until = NULL
			WHERE user_id = ? AND node_id = ? AND status = 'banned'`, rp.TargetID, rp.NodeID); err != nil {
			log.Printf("proposal %s: lifting interim ban failed: %v", proposalID, err)
			return
		}
		auth.LogAuditEventJSON(db, "", "membership.interim_ban_lifted", "membership", membershipRowID(db, rp.NodeID, rp.TargetID),
			map[string]any{"node_id": rp.NodeID, "target_user_id": rp.TargetID, "proposal_id": proposalID}, "")
		slug, name := nodeSlugName(db, rp.NodeID)
		notify(notifications.Event{
			Type:     notifications.MembershipReinstated,
			NodeID:   rp.NodeID,
			NodeSlug: slug,
			NodeName: name,
			TargetID: rp.TargetID,
			EntityID: proposalID,
			Title:    "You are back in " + name,
			Body:     "The vote on removing you did not carry, so the ban is lifted and you are back as you were.",
			Link:     weblink.Patch(slug),
		})
		return
	}

	// Carried. The person has to still be here, in the room or held out of
	// it by this vote, for there to be anybody to remove: one who left in the
	// meantime is not dragged back to be removed.
	if status != "active" && !held {
		markRemovalSettled(db, proposalID)
		return
	}
	if role == "follower" && !held {
		markRemovalSettled(db, proposalID)
		return
	}
	wasAdmin := role == "admin"
	// The last-admin floor holds at the end as at the start: two removals
	// carrying together must not leave a patch nobody can administer.
	if wasAdmin && !held && activeAdminCount(db, rp.NodeID) <= 1 {
		applyIncomplete(db, proposalID, "", "removal of the last admin",
			fmt.Errorf("the patch would be left with no admin"))
		return
	}
	how := "The members voted to remove you."
	var err error
	if rp.Removal == "ban" {
		until := banUntilFromDays(rp.BanDays)
		err = banMembership(db, "", rp.NodeID, rp.TargetID, wasAdmin, until)
		if err == nil {
			auth.LogAuditEventJSON(db, "", "membership.ban", "membership", membershipRowID(db, rp.NodeID, rp.TargetID),
				map[string]any{"node_id": rp.NodeID, "target_user_id": rp.TargetID, "proposal_id": proposalID, "banned_until": until}, "")
			notifyBanned(db, rp.NodeID, "", rp.TargetID, "The members voted to ban you.", until)
		}
	} else {
		err = removeMembership(db, "", rp.NodeID, rp.TargetID, wasAdmin)
		if err == nil {
			auth.LogAuditEventJSON(db, "", "membership.remove", "membership", membershipRowID(db, rp.NodeID, rp.TargetID),
				map[string]any{"node_id": rp.NodeID, "target_user_id": rp.TargetID, "proposal_id": proposalID}, "")
			notifyRemoved(db, rp.NodeID, "", rp.TargetID, how)
		}
	}
	if err != nil {
		applyIncomplete(db, proposalID, "", "removal", err)
		return
	}
	markRemovalSettled(db, proposalID)
}

// markRemovalSettled lands a carried removal where every applied proposal
// lands, so the page reads it as in effect rather than waiting on somebody.
func markRemovalSettled(db *database.DB, proposalID string) {
	if err := settleApplied(db, proposalID, "", "", clock.Now()); err != nil {
		applyIncomplete(db, proposalID, "", "removal settle", err)
	}
}

// LiftEndedBans lifts every ban whose end has passed. The row goes to 'left',
// not back to what it was: the person comes back through the patch's ordinary
// door, because putting them back would make them a member again without
// asking them (docs/adr/117's asymmetry). Run from the hourly sweep.
func LiftEndedBans(db *database.DB) {
	now := clock.Now()
	rows, err := db.Query(`SELECT id, user_id, node_id FROM memberships
	                       WHERE status = 'banned' AND banned_until IS NOT NULL AND banned_until <= ?`, now)
	if err != nil {
		log.Printf("ban sweep: %v", err)
		return
	}
	type ended struct{ id, userID, nodeID string }
	var due []ended
	for rows.Next() {
		var e ended
		if rows.Scan(&e.id, &e.userID, &e.nodeID) == nil {
			due = append(due, e)
		}
	}
	_ = rows.Close()
	for _, e := range due {
		res, err := db.Exec(`UPDATE memberships SET status = 'left', banned_until = NULL
		                     WHERE id = ? AND status = 'banned' AND banned_until IS NOT NULL AND banned_until <= ?`, e.id, now)
		if err != nil {
			log.Printf("ban sweep: %s: %v", e.id, err)
			continue
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		auth.LogAuditEventJSON(db, "", "membership.ban_ended", "membership", e.id,
			map[string]any{"node_id": e.nodeID, "target_user_id": e.userID}, "")
		slug, name := nodeSlugName(db, e.nodeID)
		notify(notifications.Event{
			Type:     notifications.MembershipReinstated,
			NodeID:   e.nodeID,
			NodeSlug: slug,
			NodeName: name,
			TargetID: e.userID,
			Title:    "Your ban from " + name + " has ended",
			Body:     "You can join, follow or ask to join again.",
			Link:     weblink.Patch(slug),
		})
	}
}

// openInterimBan returns the open removal proposal holding this person out
// of the patch with an interim ban, or "".
func openInterimBan(db *database.DB, nodeID, userID string) string {
	var id string
	_ = db.QueryRow(`SELECT id FROM proposals WHERE node_id = ? AND target_user_id = ?
	             AND removal IS NOT NULL AND interim_ban = 1 AND status = 'open'
	             ORDER BY created_at DESC LIMIT 1`, nodeID, userID).Scan(&id)
	return id
}

// Who may read a removal proposal.
//
// A removal names a person and argues about whether they should stay, so it
// is the room's even on a patch whose governance record is public: a vote on
// a named person, held in public, is the dispute aired in full. The person
// it names may read it too, from outside the room if an interim ban has put
// them there. It never federates.

// viewerMayReadRemoval reports whether this request's viewer may read a
// removal proposal about targetID on nodeID.
func viewerMayReadRemoval(db *database.DB, r *http.Request, nodeID, targetID string) bool {
	if viewerIsInPatchRoom(db, r, nodeID) {
		return true
	}
	viewer := viewerOf(r)
	return viewer != nil && targetID != "" && viewer.ID == targetID
}

// canReadProposal is the read gate for one proposal: the patch's record gate,
// and for a removal the narrower room gate above instead.
func canReadProposal(db *database.DB, r *http.Request, nodeID, proposalID string) bool {
	if rp, ok := loadRemoval(db, proposalID); ok {
		return viewerMayReadRemoval(db, r, nodeID, rp.TargetID)
	}
	return canReadGovernanceRecord(db, r, nodeID)
}

// proposalFederates reports whether a proposal may leave the instance. A
// removal never does.
func proposalFederates(db *database.DB, nodeID, proposalID string) bool {
	if _, ok := loadRemoval(db, proposalID); ok {
		return false
	}
	// A remote follower is told about decisions, and a sense check is not one
	// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
	if isSenseCheck(db, proposalID) {
		return false
	}
	return governanceRecordIsPublic(db, nodeID)
}

// nullIfZero stores 0 as NULL.
func nullIfZero(n int) interface{} {
	if n == 0 {
		return nil
	}
	return n
}

// boolInt stores a bool as SQLite's 0 or 1.
func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// removalPayload is what a proposal's page needs to say what a removal does.
// nil on every proposal that is not one.
func removalPayload(rp removalProposal, ok bool) map[string]any {
	if !ok {
		return nil
	}
	out := map[string]any{
		"kind":        rp.Removal,
		"interim_ban": rp.InterimBan,
	}
	if rp.BanDays > 0 {
		out["ban_days"] = rp.BanDays
	}
	return out
}

// removalClosedTo reports whether a proposal is a removal this request's
// viewer may not read, which closes its discussion and reactions to them as
// well. A follower may comment on a patch's proposals; not on this one.
func removalClosedTo(db *database.DB, r *http.Request, nodeID, proposalID string) bool {
	rp, ok := loadRemoval(db, proposalID)
	return ok && !viewerMayReadRemoval(db, r, nodeID, rp.TargetID)
}

// commentProposal names the proposal a comment is under.
func commentProposal(db *database.DB, commentID string) string {
	var id string
	_ = db.QueryRow("SELECT proposal_id FROM proposal_comments WHERE id = ?", commentID).Scan(&id)
	return id
}

// membershipRowID names the membership row an audit entry is about, the
// entity every other membership.* entry carries.
func membershipRowID(db *database.DB, nodeID, userID string) string {
	var id string
	_ = db.QueryRow("SELECT id FROM memberships WHERE node_id = ? AND user_id = ?", nodeID, userID).Scan(&id)
	return id
}

// voterNamesFor says how this viewer is sent a proposal's ballots, from the
// removal already loaded for it (isRemoval false for every other proposal):
//
//	shown      names, as on any proposal
//	after_close  still voting; names come when it closes
//	withdrawn  taken back; the names are never shown, since an admin could
//	           otherwise read every ballot, withdraw and file again
//	room_only  settled, but this viewer is not an active admin or member
//	           (in practice an instance admin holding no role there)
//	never      the person the removal is about, always
//
// Anything but "shown" sends the withheld list. Membership only, no
// instance-admin branch
// (docs/adr/2026-12-07-a-removal-vote-shows-names-after-it-closes.md).
func voterNamesFor(db *database.DB, rp removalProposal, isRemoval bool, nodeID, status, viewerID string) string {
	switch {
	case !isRemoval:
		return "shown"
	case viewerID != "" && viewerID == rp.TargetID:
		return "never"
	case status == "open":
		return "after_close"
	case status == "withdrawn":
		return "withdrawn"
	case viewerID != "" && userHasNodeRole(db, viewerID, nodeID, "admin", "member"):
		return "shown"
	}
	return "room_only"
}
