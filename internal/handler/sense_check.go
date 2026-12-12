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
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// A sense check asks and decides nothing
// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
//
// It is a `proposals` row with `sense_check = 1`, so it inherits the read
// gate, the discussion and the revisions, and it is `status = 'open'` with a
// clock, which is exactly what a good deal of code takes to mean "an open
// vote". Every one of those places asks isSenseCheck (or filters on the
// column) and is told otherwise. Its answers are `sense_answers` rows and
// never `votes`, so nothing that tallies a ballot can pick one up.
//
//	open      status 'open',      state 'sounding'
//	closed    status 'withdrawn', state 'sounded'   (the clock ended it)
//	taken back status 'withdrawn', state 'withdrawn' (its author or an admin)
//
// 'withdrawn' is the one terminal status that is neither a yes nor a no, the
// precedent a lapse set (docs/adr/097); `state` says which of the two it was.

const (
	stateSounding = "sounding"
	stateSounded  = "sounded"

	// The window a sense check gets when neither the request nor the patch
	// says. The minimal template carries 0, which would mean "already over".
	senseCheckDefaultHours = 72
)

// How recently a window must have ended for its closing to be announced.
const senseCloseNoticeWindow = 7 * 24 * time.Hour

var senseAnswers = []string{"good", "better", "rethink"}

func validSenseAnswer(a string) bool {
	for _, v := range senseAnswers {
		if a == v {
			return true
		}
	}
	return false
}

// isSenseCheck says whether a proposal row is one.
func isSenseCheck(db *database.DB, proposalID string) bool {
	var n int
	if err := db.QueryRow(`SELECT sense_check FROM proposals WHERE id = ?`, proposalID).Scan(&n); err != nil {
		return false
	}
	return n == 1
}

// senseWindowEnded is the one boundary rule: closed when now >= the window's
// end. A sense check with no end (or one that cannot be read) is closed, so
// nothing stays open that no clock will ever end. The sweep query, the
// closing, the answer gate and the payload all agree with it.
func senseWindowEnded(votingEndsAt *string) bool {
	if votingEndsAt == nil || *votingEndsAt == "" {
		return true
	}
	ends, err := clock.Parse(*votingEndsAt)
	return err != nil || !time.Now().UTC().Before(ends)
}

// senseCheckOpen says whether answers are being taken: still sounding, and
// the window has not run out (a sweep may not have closed it yet).
func senseCheckOpen(status, state string, votingEndsAt *string) bool {
	if status != "open" || state != stateSounding {
		return false
	}
	return !senseWindowEnded(votingEndsAt)
}

// senseCounts reads the three counts and the number of people who answered.
// Only answers from people who are in the room now count, the way countedBallot
// asks of a vote: so "answered" can never exceed "members", and somebody added,
// used and removed leaves nothing behind. The rows are kept, so a leaver who
// rejoins counts again, and a hidden membership is still a membership
// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md). Never a
// name, here or anywhere.
func senseCounts(db *database.DB, proposalID string) (map[string]int, int) {
	counts := map[string]int{"good": 0, "better": 0, "rethink": 0}
	rows, err := db.Query(`SELECT s.answer, COUNT(*) FROM sense_answers s
		 JOIN proposals p ON p.id = s.proposal_id
		 JOIN memberships m ON m.user_id = s.user_id AND m.node_id = p.node_id
		 WHERE s.proposal_id = ? AND `+electorateMembership("m.")+` GROUP BY s.answer`, proposalID)
	if err != nil {
		return counts, 0
	}
	defer func() { _ = rows.Close() }()
	answered := 0
	for rows.Next() {
		var a string
		var n int
		if rows.Scan(&a, &n) == nil {
			counts[a] = n
			answered += n
		}
	}
	return counts, answered
}

// senseMembers is how many people the question was put to: the patch's
// active admins and members.
func senseMembers(db *database.DB, nodeID string) int {
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM memberships WHERE node_id = ? AND `+electorateMembership(""), nodeID).Scan(&n); err != nil {
		return 0
	}
	return n
}

// senseCheckPayload is the `sense_check` object on GET /proposals/{id}: the
// counts, how many answered of how many, the viewer's own answer and whether
// they may give one. It carries no identity of anybody else, ever.
func senseCheckPayload(db *database.DB, proposalID, nodeID, status, state string, votingEndsAt *string, viewerID string) map[string]any {
	counts, answered := senseCounts(db, proposalID)
	open := senseCheckOpen(status, state, votingEndsAt)
	var mine any
	if viewerID != "" {
		var a string
		if db.QueryRow(`SELECT answer FROM sense_answers WHERE proposal_id = ? AND user_id = ?`, proposalID, viewerID).Scan(&a) == nil {
			mine = a
		}
	}
	var closesAt any
	if votingEndsAt != nil && *votingEndsAt != "" {
		closesAt = *votingEndsAt
	}
	return map[string]any{
		"open":      open,
		"closes_at": closesAt,
		"counts":    counts,
		"answered":  answered,
		"members":   senseMembers(db, nodeID),
		"my_answer": mine,
		// The server's answer for this viewer: members and admins of the
		// patch while it is open. No tenure, no instance-admin reach.
		"can_answer": open && viewerID != "" && userHasNodeRole(db, viewerID, nodeID, "admin", "member"),
	}
}

// senseCountsInWords is the closing notification's body.
func senseCountsInWords(counts map[string]int, answered, members int) string {
	return fmt.Sprintf("Looks good: %d. Could be better: %d. Needs a rethink: %d. %d of %d members answered.",
		counts["good"], counts["better"], counts["rethink"], answered, members)
}

// closeSenseCheck ends a sense check whose window has run out. It is the only
// thing that does: no tally, no resolution, no lapse. The UPDATE is guarded
// by status and state, so a sweep and a reader arriving together close it
// once, and only the call that closed it tells the author. Reports whether
// this call was the one.
func closeSenseCheck(db *database.DB, proposalID string) bool {
	var nodeID, authorID, title, status, state string
	var votingEndsAt *string
	var sense int
	if err := db.QueryRow(
		`SELECT node_id, author_id, title, status, COALESCE(state,''), voting_ends_at, sense_check FROM proposals WHERE id = ?`, proposalID,
	).Scan(&nodeID, &authorID, &title, &status, &state, &votingEndsAt, &sense); err != nil {
		return false
	}
	if sense != 1 || status != "open" || state != stateSounding || !senseWindowEnded(votingEndsAt) {
		return false
	}
	// Dated when it closed, which is the window's end, and not when a reader
	// happened by: the feed's "closed" item takes this date.
	res, err := db.Exec(
		`UPDATE proposals SET status = 'withdrawn', state = ?, updated_at = COALESCE(voting_ends_at, ?)
		 WHERE id = ? AND sense_check = 1 AND status = 'open' AND state = ?`,
		stateSounded, clock.Now(), proposalID, stateSounding)
	if err != nil {
		log.Printf("sense check %s: close failed: %v", proposalID, err)
		return false
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false
	}

	// No actor: the clock closed it.
	auth.LogAuditEventJSON(db, "", "proposal.sense_check_closed", "proposal", proposalID, map[string]any{}, "")

	// A fork must not announce old closings: a sense check imported with a
	// window that ended long ago is closed by the first sweep, quietly. Only a
	// window that ended within a week is news.
	if votingEndsAt != nil {
		if ends, perr := clock.Parse(*votingEndsAt); perr == nil && time.Since(ends) > senseCloseNoticeWindow {
			return true
		}
	}

	// Told to the person who asked, if they can still read what they asked:
	// the notifier does not cut a specific-user notice down to the read gate.
	if accountDeleted(db, authorID) {
		return true
	}
	if !mayPropose(db, authorID, nodeID) && !governanceRecordIsPublic(db, nodeID) {
		return true
	}
	var slug, name string
	if err := db.QueryRow(`SELECT slug, name FROM nodes WHERE id = ?`, nodeID).Scan(&slug, &name); err != nil {
		log.Printf("sense check %s: node lookup for notice: %v", proposalID, err)
	}
	counts, answered := senseCounts(db, proposalID)
	notify(notifications.Event{
		Type:     notifications.ProposalSenseCheckClosed,
		NodeID:   nodeID,
		NodeSlug: slug,
		NodeName: name,
		TargetID: authorID,
		EntityID: proposalID,
		Title:    "Sense check closed: " + title,
		Body:     senseCountsInWords(counts, answered, senseMembers(db, nodeID)),
		Link:     weblink.Proposal(slug, proposalID),
	})
	return true
}

// tellSenseCheckWithdrawn tells a sense check's author, and nobody else, that
// somebody else took it back. It reuses the closing type: the same person, the
// same normal priority, the same specific-user audience.
func tellSenseCheckWithdrawn(db *database.DB, proposalID, nodeID, authorID, byID string) {
	if accountDeleted(db, authorID) {
		return
	}
	if !mayPropose(db, authorID, nodeID) && !governanceRecordIsPublic(db, nodeID) {
		return
	}
	var slug, name, title, who string
	if err := db.QueryRow(`SELECT slug, name FROM nodes WHERE id = ?`, nodeID).Scan(&slug, &name); err != nil {
		log.Printf("sense check %s: node lookup for notice: %v", proposalID, err)
	}
	if err := db.QueryRow(`SELECT title FROM proposals WHERE id = ?`, proposalID).Scan(&title); err != nil {
		log.Printf("sense check %s: title lookup for notice: %v", proposalID, err)
	}
	// The project's display-name expression, so a tombstone reads as one.
	if err := db.QueryRow(`SELECT `+displayNameExpr("u")+` FROM users u WHERE u.id = ?`, byID).Scan(&who); err != nil {
		log.Printf("sense check %s: name lookup for notice: %v", proposalID, err)
	}
	notify(notifications.Event{
		Type:     notifications.ProposalSenseCheckClosed,
		NodeID:   nodeID,
		NodeSlug: slug,
		NodeName: name,
		ActorID:  byID,
		TargetID: authorID,
		EntityID: proposalID,
		Title:    "Sense check withdrawn: " + title,
		Body:     who + " withdrew it.",
		Link:     weblink.Proposal(slug, proposalID),
	})
}

// sweepSenseChecks closes every sense check whose window has ended. Run from
// SweepProposals, the hourly pass; it does nothing else to one.
func sweepSenseChecks(db *database.DB) {
	closeExpiredSenseChecks(db, "")
}

// closeExpiredSenseChecks is the sweep's body, optionally for one patch (the
// list closes its own patch's before it reads). The ids are collected and the
// cursor closed before anything is written.
func closeExpiredSenseChecks(db *database.DB, nodeID string) {
	// Two queries, not `(? = '' OR p.node_id = ?)`: that form makes SQLite scan
	// the whole table on every proposals list, where a plain node_id equality
	// uses its index.
	const base = `SELECT p.id FROM proposals p
	               JOIN nodes n ON n.id = p.node_id
	               WHERE p.sense_check = 1 AND p.status = 'open' AND p.state = 'sounding'
	                 AND (p.voting_ends_at IS NULL OR p.voting_ends_at <= ?)`
	const live = ` AND n.status IN ('active', 'unclaimed') AND n.removed_at IS NULL`
	var rows *sql.Rows
	var err error
	if nodeID != "" {
		rows, err = db.Query(base+` AND p.node_id = ?`+live, clock.Now(), nodeID)
	} else {
		rows, err = db.Query(base+live, clock.Now())
	}
	if err != nil {
		log.Printf("sense check sweep: %v", err)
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
		closeSenseCheck(db, id)
	}
}

// senseCheckRequest is what CreateProposal hands over once it has seen
// `sense_check: true`.
type senseCheckRequest struct {
	Title         string
	Body          string
	DurationHours int
	AIUse         *string
}

// createSenseCheck raises a sense check. Who may is decided by the caller with
// the gate an ordinary proposal uses (mayPropose); how the patch decides is
// not asked at all, because there is nothing here to decide. So it is born
// sounding on every decision method and both venues, never a direct change,
// never waiting on an admin, never `elsewhere`.
//
// The anti-retry breather (election_cycle.go) is an election's, and ordinary
// proposals have no duplicate-open check, so there is nothing here to apply
// or to be blocked by.
func createSenseCheck(db *database.DB, w http.ResponseWriter, r *http.Request, user *model.User, slug, nodeID string, req senseCheckRequest) {
	var gcJSON string
	_ = db.QueryRow("SELECT COALESCE(governance_config,'{}') FROM nodes WHERE id = ?", nodeID).Scan(&gcJSON)
	var gc model.GovernanceConfig
	_ = json.Unmarshal([]byte(gcJSON), &gc)

	hours := req.DurationHours
	if hours <= 0 {
		hours = gc.DefaultVoteDuration
	}
	if hours <= 0 {
		hours = senseCheckDefaultHours
	}

	id := auth.NewUUIDv7()
	now := time.Now().UTC()
	createdAt := clock.Format(now)
	endsAt := clock.Format(now.Add(time.Duration(hours) * time.Hour))

	// The terms are still photographed, since other code reads them, but
	// nothing judges a sense check by them and the reject-reason stamp is a
	// ballot's, so the key is dropped rather than computed.
	terms := clearRejectReason(gcJSON)

	if _, err := db.Exec(
		`INSERT INTO proposals (id, node_id, author_id, title, body, status, proposal_type, duration_hours, voting_ends_at, created_at, updated_at, ap_id, state, voting_terms, ai_use, sense_check)
		 VALUES (?, ?, ?, ?, ?, 'open', 'other', ?, ?, ?, ?, ?, ?, ?, ?, 1)`,
		id, nodeID, user.ID, req.Title, req.Body, hours, endsAt, createdAt, createdAt,
		ap.ProposalAPID(ap.GetDomain(), id), stateSounding, terms, aiAnswerValue(req.AIUse),
	); err != nil {
		http.Error(w, `{"error":"failed to create sense check"}`, http.StatusInternalServerError)
		return
	}

	auth.LogAuditEventJSON(db, user.ID, "proposal.create", "proposal", id,
		map[string]any{"state": stateSounding, "sense_check": true}, clientIP(r))

	// Told as a sense check, to the audience a new proposal reaches, and not
	// federated: a remote follower is told about decisions.
	var nodeName string
	_ = db.QueryRow("SELECT name FROM nodes WHERE id = ?", nodeID).Scan(&nodeName)
	notify(notifications.Event{
		Type:     notifications.ProposalSenseCheck,
		NodeID:   nodeID,
		NodeSlug: slug,
		NodeName: nodeName,
		ActorID:  user.ID,
		EntityID: id,
		Title:    "Sense check: " + req.Title,
		Body:     excerpt(plainText(req.Body), 200),
		Link:     weblink.Proposal(slug, id),
	})

	var p model.Proposal
	_ = db.QueryRow(
		`SELECT id, node_id, author_id, title, body, status, proposal_type, duration_hours, voting_ends_at, created_at, updated_at, COALESCE(state,''), ai_use FROM proposals WHERE id = ?`, id,
	).Scan(&p.ID, &p.NodeID, &p.AuthorID, &p.Title, &p.Body, &p.Status, &p.ProposalType, &p.DurationHours, &p.VotingEndsAt, &p.CreatedAt, &p.UpdatedAt, &p.State, &p.AIUse)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(struct {
		model.Proposal
		SenseCheck bool `json:"sense_check"`
	}{p, true})
}

// senseAnswerGate runs the gates both PUT and DELETE share, in the order the
// decision lists them, and writes the refusal itself. ok=false means done.
func senseAnswerGate(db *database.DB, w http.ResponseWriter, r *http.Request) (user *model.User, proposalID, nodeID string, ok bool) {
	user = middleware.UserFromContext(r.Context())
	proposalID = r.PathValue("id")

	var status, state string
	var votingEndsAt *string
	var sense int
	if err := db.QueryRow(
		`SELECT node_id, status, COALESCE(state,''), voting_ends_at, sense_check FROM proposals WHERE id = ?`, proposalID,
	).Scan(&nodeID, &status, &state, &votingEndsAt, &sense); err != nil || !canReadProposal(db, r, nodeID, proposalID) {
		writeJSONError(w, http.StatusNotFound, "proposal not found")
		return nil, "", "", false
	}
	if sense != 1 {
		writeJSONError(w, http.StatusConflict, "this proposal is not a sense check")
		return nil, "", "", false
	}
	if !senseCheckOpen(status, state, votingEndsAt) {
		// A window that ran out between sweeps is closed here too, so the
		// page a person reloads says what the refusal does.
		closeSenseCheck(db, proposalID)
		writeJSONError(w, http.StatusConflict, "this sense check has closed")
		return nil, "", "", false
	}
	// Membership only. Not userHasMembership (followers hold one), no
	// instance-admin reach, and no tenure: tenure stops a vote being packed,
	// and there is no vote.
	if !userHasNodeRole(db, user.ID, nodeID, "admin", "member") {
		writeJSONError(w, http.StatusForbidden, "only this patch's members can answer a sense check")
		return nil, "", "", false
	}
	return user, proposalID, nodeID, true
}

// writeSenseCheckState answers a PUT or DELETE with the caller's view.
func writeSenseCheckState(db *database.DB, w http.ResponseWriter, proposalID, nodeID, viewerID string) {
	var status, state string
	var votingEndsAt *string
	_ = db.QueryRow(`SELECT status, COALESCE(state,''), voting_ends_at FROM proposals WHERE id = ?`, proposalID).Scan(&status, &state, &votingEndsAt)
	writeJSONStatus(w, http.StatusOK, map[string]interface{}{
		"status":      "ok",
		"sense_check": senseCheckPayload(db, proposalID, nodeID, status, state, votingEndsAt, viewerID),
	})
}

// AnswerSenseCheck handles PUT /api/v1/proposals/{id}/sense-answer: the
// caller's one answer, replaced wholesale if they give another.
//
// Nothing is audited and nobody is notified: answers are not attributed to
// anybody on any surface.
func AnswerSenseCheck(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, proposalID, nodeID, ok := senseAnswerGate(db, w, r)
		if !ok {
			return
		}
		var req struct {
			Answer string `json:"answer"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		if !validSenseAnswer(req.Answer) {
			writeJSONError(w, http.StatusBadRequest, "answer must be good, better or rethink")
			return
		}
		// Open is part of the statement, not only of the gate above: an
		// answer racing the close writes nothing, and the one that lost is told.
		// No audit line either way: the log is read by instance admins, and a
		// line naming who answered and when, beside a count that just moved,
		// is the answer. Blocking writes none for the same reason.
		res, err := db.Exec(
			`INSERT INTO sense_answers (id, proposal_id, user_id, answer)
			 SELECT ?, id, ?, ? FROM proposals
			 WHERE id = ? AND sense_check = 1 AND status = 'open' AND state = 'sounding'
			   AND voting_ends_at IS NOT NULL AND voting_ends_at > ?
			 ON CONFLICT(proposal_id, user_id) DO UPDATE SET answer = excluded.answer`,
			auth.NewUUIDv7(), user.ID, req.Answer, proposalID, clock.Now(),
		)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to save answer")
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			closeSenseCheck(db, proposalID)
			writeJSONError(w, http.StatusConflict, "this sense check has closed")
			return
		}
		writeSenseCheckState(db, w, proposalID, nodeID, user.ID)
	}
}

// TakeBackSenseAnswer handles DELETE /api/v1/proposals/{id}/sense-answer: the
// caller takes their answer back, under the same gates as giving one.
func TakeBackSenseAnswer(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, proposalID, nodeID, ok := senseAnswerGate(db, w, r)
		if !ok {
			return
		}
		if _, err := db.Exec(`DELETE FROM sense_answers WHERE proposal_id = ? AND user_id = ?`, proposalID, user.ID); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to take answer back")
			return
		}
		writeSenseCheckState(db, w, proposalID, nodeID, user.ID)
	}
}
