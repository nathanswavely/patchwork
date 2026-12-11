package handler

import (
	"database/sql"
	"errors"
	"log"
	"sort"
	"strconv"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// Closing an election and seating the council (docs/adr/051).
//
// Holdover is the rule for every way this can fail: no candidates, quorum
// unmet, or nobody approved leaves the sitting council exactly where it is.
// "Directors serve until their successors are elected and qualified" is
// boilerplate in real bylaws for a reason — an election that settles nothing
// must never be able to empty a patch.
//
// Holdover is also a sentence, and the sentence has to be true (docs/adr/106).
// "The council continues until a successor is elected" describes a council
// that exists. Said to a patch with no admins at all it is a comfortable lie,
// and five simulated members read it five times over a year while their co-op
// had nobody in charge. One of them stopped reading the page because of it:
// "Reading a comforting sentence I know to be false, five times in a row, is
// what made me stop trusting the rest of the page." So this file asks the
// council what it is before it says what happened to it.

// resolveElection closes a finished election. Reports whether it resolved.
func resolveElection(db *database.DB, proposalID string) bool {
	var nodeID, votingEnds string
	var seats int
	err := db.QueryRow(
		`SELECT node_id, COALESCE(voting_ends_at,''), seats_contested
		 FROM proposals WHERE id = ? AND status = 'open' AND seats_contested > 0`, proposalID,
	).Scan(&nodeID, &votingEnds, &seats)
	if err != nil || votingEnds == "" {
		return false
	}
	ends, perr := clock.Parse(votingEnds)
	if perr != nil || time.Now().UTC().Before(ends) {
		return false
	}

	var slug, nodeName string
	if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&slug, &nodeName); err != nil {
		log.Printf("election %s: read node %s: %v", proposalID, nodeID, err)
		return false
	}

	// The chairs this contest is for (docs/adr/103). Everything below touches
	// these and nothing else.
	chairs, err := contestedSeats(db, nodeID, proposalID, seats)
	if err != nil {
		log.Printf("election %s: read contested seats: %v", proposalID, err)
		return false
	}

	tally, err := tallyElection(db, proposalID)
	if err != nil {
		log.Printf("election %s: tally failed: %v", proposalID, err)
		return false
	}
	if len(tally) == 0 {
		return closeElectionUnsettled(db, proposalID, nodeID, slug, nodeName, "No candidates stood.")
	}

	// Judged by the terms it opened with (docs/adr/047) — for an election that
	// is the photograph taken when nominations closed, not when they opened.
	gc := votingTerms(db, proposalID, nodeID)

	// Quorum counts people who cast a ballot, over the electorate that could
	// have. An approval ballot with nobody on it leaves no rows, so it cannot
	// be told apart from not voting — a real limit of the model, and one that
	// errs toward "not enough people took part" rather than toward seating a
	// council on silence.
	//
	// Through electionTurnoutOf and quorumReached rather than counting here:
	// the page says this number and the page must not be able to disagree
	// with the thing that decided. The old inline count also drew its
	// numerator from every ballot row and its denominator from the current
	// electorate, so the two came from different populations.
	turnout := electionTurnoutOf(db, proposalID, nodeID, gc)
	if !turnout.Met {
		return closeElectionUnsettled(db, proposalID, nodeID, slug, nodeName,
			quorumShortfall(turnout))
	}

	// Only candidates somebody approved can take a seat. An election nobody
	// voted in seats nobody, rather than handing the council to whoever
	// happened to stand.
	var winners []electionTallyRow
	for _, t := range tally {
		if t.Approvals == 0 || len(winners) == len(chairs) {
			break
		}
		winners = append(winners, t)
	}
	if len(winners) == 0 {
		return closeElectionUnsettled(db, proposalID, nodeID, slug, nodeName, "No candidate was approved by anyone.")
	}

	now := clock.Now()
	tx, err := db.Begin()
	if err != nil {
		log.Printf("election %s: begin resolve tx: %v", proposalID, err)
		return false
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.Exec(`UPDATE proposals SET status = 'approved', state = 'in_effect', applied_at = ?, updated_at = ?
	         WHERE id = ? AND status = 'open'`, now, now, proposalID)
	if err != nil {
		log.Printf("election %s: update proposal: %v", proposalID, err)
		return false
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false
	}

	seatEvents, err := seatWinnersTx(tx, nodeID, slug, nodeName, proposalID, winners, chairs, electionTermEnd(gc))
	if err != nil {
		log.Printf("election %s: seat winners: %v", proposalID, err)
		return false
	}
	if err := tx.Commit(); err != nil {
		log.Printf("election %s: commit resolve tx: %v", proposalID, err)
		return false
	}

	for _, ev := range seatEvents {
		notify(ev)
	}
	announceResult(db, nodeID, slug, nodeName, proposalID, winners, len(chairs))
	auth.LogAuditEvent(db, "", "election.resolved", "proposal", proposalID,
		`{"node_id":"`+nodeID+`"}`, "")
	log.Printf("election: %s seated %d of %d seat(s)", slug, len(winners), seats)
	return true
}

// announceResult tells the patch that its election settled something
// (docs/adr/109).
//
// A contest that settled *nothing* notified every member; a contest that
// seated a council notified the winner and nobody else. So on the one
// occasion a year of elections was actually for, the four people who voted
// were told nothing, and the candidate who was not seated was told nothing —
// her next line was "Nominations are open" for the follow-on contest, in the
// same second. Losing is news too, and it should not be learned from the
// silence after somebody else's good news.
func announceResult(db *database.DB, nodeID, slug, nodeName, proposalID string, winners []electionTallyRow, chairs int) {
	seated := len(winners)
	body := "The votes are counted. " + strconv.Itoa(seated) + " of " +
		strconv.Itoa(chairs) + " seat" + plural(chairs) + " " + wasWere(seated) + " filled."
	if seated < chairs {
		body += " The rest stay vacant until somebody is nominated or elected into them."
	}
	notify(notifications.Event{
		Type: notifications.ProposalApplied, NodeID: nodeID, NodeSlug: slug, NodeName: nodeName,
		EntityID: proposalID,
		Title:    "The election in " + nodeName + " has closed",
		Body:     body,
		Link:     weblink.Proposal(slug, proposalID),
	})
}

// wasWere agrees the verb with a count, so the copy does not have to.
func wasWere(n int) string {
	if n == 1 {
		return "was"
	}
	return "were"
}

// closeElectionUnsettled ends an election that decided nothing. The council is
// untouched — that is what holdover means — and the record says so rather than
// reading as though a council had been rejected.
//
// `why` is the half of the sentence about the contest; holdoverLine is the
// half about the council, and it is the half that can be false (docs/adr/106).
func closeElectionUnsettled(db *database.DB, proposalID, nodeID, slug, nodeName, why string) bool {
	why = why + " " + holdoverLine(db, nodeID)
	now := clock.Now()
	// `status` stays inside the schema's CHECK (open/approved/rejected/
	// withdrawn) and `state` carries the truth — the same split docs/adr/097
	// made for a lapse, for the same reason: a fifth status would be a
	// migration for a word. Without a state of its own this wrote 'rejected'
	// and the banner read "This proposal did not pass. 0 approved, 0
	// rejected." over a contest nobody voted in, while the notice and the
	// record beside it correctly said it settled nothing. A simulated
	// candidate read that as the community turning him down.
	res, err := db.Exec(`UPDATE proposals SET status = 'rejected', state = 'unsettled', updated_at = ? WHERE id = ? AND status = 'open'`, now, proposalID)
	if err != nil {
		log.Printf("election %s: close unsettled: %v", proposalID, err)
		return false
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false
	}
	// The chairs go back to being ordinary chairs. Holdover means nothing
	// happened to them, and a chair still marked as being decided would show
	// a contest on the governance page that has already closed.
	claimed, _ := seatsMarked(db, proposalID)
	if _, err := db.Exec(`UPDATE seats SET contested_in = NULL WHERE contested_in = ?`, proposalID); err != nil {
		log.Printf("election %s: clear contested_in: %v", proposalID, err)
	}
	// And the empty ones rejoin the council's calendar rather than staying
	// permanently overdue (docs/adr/108).
	restVacantChairs(db, nodeID, claimed)
	auth.LogAuditEvent(db, "", "election.unsettled", "proposal", proposalID,
		`{"node_id":"`+nodeID+`"}`, "")
	notify(notifications.Event{
		Type: notifications.ProposalRejected, NodeID: nodeID, NodeSlug: slug, NodeName: nodeName,
		EntityID: proposalID,
		Title:    "The election in " + nodeName + " settled nothing",
		Body:     why,
		Link:     weblink.Proposal(slug, proposalID),
	})
	log.Printf("election: %s unsettled", slug)
	return true
}

// holdoverLine says what an unsettled contest leaves behind, and it is the
// one sentence here that can be wrong.
//
// With somebody still in a chair, holdover is the reassuring and true thing:
// the sitting council carries on. With every chair empty there is no council
// to carry on, and saying there is tells a patch in trouble that it is fine.
// docs/adr/102 made an empty council a state the product accepts; this is the
// product admitting to it at the moment it happens, in the notification, the
// first time rather than the fifth.
// quorumShortfall says why a contest failed, in the numbers it failed by.
//
// "Not enough people voted." on its own is what six consecutive failures told
// a four-person collective, while the arithmetic that produced it sat on a
// settings form two clicks away.
func quorumShortfall(t electionTurnout) string {
	if t.Eligible == 0 {
		return "Nobody was eligible to vote."
	}
	return "Not enough people voted: " + strconv.Itoa(t.Voted) + " of " +
		strconv.Itoa(t.Eligible) + ", and " + strconv.Itoa(t.Needed) + " were needed."
}

func holdoverLine(db *database.DB, nodeID string) string {
	var held, total int
	db.QueryRow(`SELECT COUNT(holder_id), COUNT(*) FROM seats WHERE node_id = ?`, nodeID).Scan(&held, &total)
	// A council can be part full, and saying "the council continues" over one
	// person on a bench of three is what a former chair called generous to
	// the point of being untrue. Three states here were not enough for four
	// worlds: full, part full, empty, and no council at all.
	if held > 0 && held < total {
		empty := total - held
		seats := "seats are"
		if empty == 1 {
			seats = "seat is"
		}
		return "The " + strconv.Itoa(held) + " of " + strconv.Itoa(total) +
			" seats that are held carry on, and " + strconv.Itoa(empty) + " " + seats + " still empty."
	}
	if held > 0 {
		return "The council continues until a successor is elected."
	}
	// No chairs at all is not this file's problem to explain — a patch with
	// no seats has no contest either — but it must not claim empty ones.
	if total == 0 {
		return "Nobody was elected."
	}
	seats := "seats are"
	if total == 1 {
		seats = "seat is"
	}
	return "Nobody was elected, so all " + strconv.Itoa(total) + " " + seats +
		" still empty and this patch has no admins."
}

// electionTermEnd is when the council this election seats stops serving. Empty
// where the patch sets no term length — a council that serves until the next
// election rather than one with no end at all.
func electionTermEnd(gc model.GovernanceConfig) string {
	if gc.AdminTermMonths <= 0 {
		return ""
	}
	return time.Now().UTC().AddDate(0, gc.AdminTermMonths, 0).Format("2006-01-02")
}

// restVacantChairs puts the chairs a contest did not fill back on the
// council's own calendar (docs/adr/108).
//
// A chair nobody wins keeps the term end of whoever sat in it last, which is
// a date in the past. Nothing ever moved it, so the chair was due on every
// pass: the calendar opened a contest, it settled nothing or filled only some
// of the council, the breather ran, and it opened another — six times, 56
// days apart, on a co-op whose page said terms run twelve months.
//
// So an unfilled chair takes the date the council is next contested on, and
// waits its turn with the rest. In the meantime it is a vacancy, and a
// vacancy is filled by nomination on any day (docs/adr/100) — which is what
// the permanently-overdue calendar had been standing in for.
//
// **Only where somebody still holds a chair.** With the whole council empty
// there is no admin to raise that nomination and no held term to borrow, and
// the contest is the patch's only way back, so those chairs stay overdue and
// the calendar keeps trying. That is the state docs/adr/102 leaves behind and
// the one it relies on being retried.
func restVacantChairs(db *database.DB, nodeID string, chairs []string) {
	if len(chairs) == 0 {
		return
	}
	var termEnd string
	if err := db.QueryRow(`SELECT COALESCE(MIN(term_ends_at),'') FROM seats
	             WHERE node_id = ? AND holder_id IS NOT NULL
	               AND term_ends_at IS NOT NULL AND term_ends_at != ''`, nodeID).Scan(&termEnd); err != nil {
		return
	}
	if termEnd == "" {
		return
	}
	for _, seatID := range chairs {
		db.Exec(`UPDATE seats SET term_ends_at = ? WHERE id = ? AND holder_id IS NULL`, termEnd, seatID)
	}
}

func restVacantChairsTx(tx *sql.Tx, nodeID string, chairs []string) error {
	if len(chairs) == 0 {
		return nil
	}
	var termEnd string
	if err := tx.QueryRow(`SELECT COALESCE(MIN(term_ends_at),'') FROM seats
	             WHERE node_id = ? AND holder_id IS NOT NULL
	               AND term_ends_at IS NOT NULL AND term_ends_at != ''`, nodeID).Scan(&termEnd); err != nil {
		return err
	}
	if termEnd == "" {
		return nil
	}
	for _, seatID := range chairs {
		if _, err := tx.Exec(`UPDATE seats SET term_ends_at = ? WHERE id = ? AND holder_id IS NULL`, termEnd, seatID); err != nil {
			return err
		}
	}
	return nil
}

// contestedSeats is which chairs this contest decides, oldest chair first —
// the order winners are seated in.
//
// The set is frozen when the contest opens (docs/adr/103). A contest that
// opened before `seats.contested_in` existed names none, so it is
// reconstructed the way the calendar picked it: the chairs whose terms end
// soonest, as many as the contest counts. That is a reading of history, not a
// guess about intent — `scheduleFor` chose exactly that set, in exactly that
// order, and a contest in flight when a server upgrades has to resolve
// somehow.
func contestedSeats(db *database.DB, nodeID, proposalID string, seats int) ([]string, error) {
	chairs, err := seatsMarked(db, proposalID)
	if err != nil {
		return nil, err
	}
	if len(chairs) > 0 {
		return chairs, nil
	}
	if seats <= 0 {
		return nil, nil
	}
	rows, err := db.Query(`SELECT id FROM seats WHERE node_id = ?
	                       ORDER BY COALESCE(term_ends_at,'9999-12-31') ASC, created_at ASC
	                       LIMIT ?`, nodeID, seats)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		chairs = append(chairs, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return chairs, nil
}

// seatsMarked lists the chairs a contest claimed when it opened.
func seatsMarked(db *database.DB, proposalID string) ([]string, error) {
	rows, err := db.Query(`SELECT id FROM seats WHERE contested_in = ? ORDER BY created_at ASC`, proposalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// seatWinnersTx fills the chairs the contest was for. Winners take those chairs
// and the admin role; whoever held one of them and was not returned steps
// down, which is the other half of what an election decides.
//
// **Only those chairs.** This used to refill the council in created order and
// step down every admin it had not seated, which is right for a contest
// covering the whole council and wrong for every other kind. A council with
// one chair ending in March and two running to the following year put its
// March chair up, and the resolution seated the winner in the *oldest* chair,
// emptied the other two, and removed two admins nobody had voted out
// (docs/adr/103). Staggering is what docs/adr/051 put the clock on the seat
// for, and SetSeatTerm is the box that makes it; the contest had to learn
// which chairs it was for.
//
// The last-admin floor still holds. Every winner becomes an admin before
// anyone steps down, so a resolved election cannot empty a patch.
//
// It runs inside the resolution's transaction and returns the notifications
// to send once that commits. Every database error aborts the whole
// resolution, so a transient failure can never demote an incumbent or leave
// the chairs half filled.
func seatWinnersTx(tx *sql.Tx, nodeID, slug, nodeName, proposalID string, winners []electionTallyRow, chairs []string, termEnds string) ([]notifications.Event, error) {
	// Who sat in a contested chair going in. Read before anything is written:
	// these are the people the contest is deciding about, and they are the
	// only people it may unseat.
	incumbent := map[string]bool{}
	for _, seatID := range chairs {
		var holder string
		err := tx.QueryRow(`SELECT COALESCE(holder_id,'') FROM seats WHERE id = ?`, seatID).Scan(&holder)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return nil, err
		}
		if holder != "" {
			incumbent[holder] = true
		}
	}

	var events []notifications.Event

	// Reuse the contested chairs rather than making new ones: a seat outlives
	// its holder (docs/adr/051), so an election refills the chairs it was for
	// rather than replacing the furniture.
	seated := map[string]bool{}
	for i, wnr := range winners {
		if i >= len(chairs) {
			break // more winners than chairs is not something a tally can produce
		}
		seated[wnr.UserID] = true
		if _, err := tx.Exec(`UPDATE seats SET holder_id = ?, term_ends_at = ?, contested_in = NULL WHERE id = ?`,
			wnr.UserID, nullIfEmpty(termEnds), chairs[i]); err != nil {
			return nil, err
		}
		// And on the contest, so the record can name who it seated without
		// re-deriving it from a tally that moves when somebody leaves the
		// patch. This is the only moment the answer is known for certain:
		// the line above clears `contested_in`, after which nothing joins
		// this contest to the chairs it filled.
		if _, err := tx.Exec(`UPDATE election_candidates SET seated = 1 WHERE id = ?`, wnr.CandidateID); err != nil {
			return nil, err
		}

		var role string
		err := tx.QueryRow(`SELECT role FROM memberships WHERE user_id = ? AND node_id = ? AND status = 'active'`,
			wnr.UserID, nodeID).Scan(&role)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return nil, err
		}
		if role == "admin" {
			continue
		}
		if _, err := tx.Exec(`UPDATE memberships SET role = 'admin', `+roleSinceNow+`
		                      WHERE user_id = ? AND node_id = ? AND status = 'active'`, wnr.UserID, nodeID); err != nil {
			return nil, err
		}
		events = append(events, notifications.Event{
			Type: notifications.MembershipRoleChanged, NodeID: nodeID, NodeSlug: slug, NodeName: nodeName,
			TargetID: wnr.UserID, EntityID: proposalID,
			Title: "You were elected to the council of " + nodeName,
			Body:  "The election has closed and you hold a seat.",
			Link:  weblink.PatchGovernance(slug),
		})
	}

	// A contested chair beyond the ones just filled is vacant: it was put to
	// the electorate and nobody won it. The chair stays for the next contest —
	// on the council's calendar (docs/adr/108), not on the stale date of
	// whoever sat in it last, which would bring it back round in eight weeks
	// under a twelve-month term.
	var unfilled []string
	for i := len(winners); i < len(chairs); i++ {
		if _, err := tx.Exec(`UPDATE seats SET holder_id = NULL, contested_in = NULL WHERE id = ?`, chairs[i]); err != nil {
			return nil, err
		}
		unfilled = append(unfilled, chairs[i])
	}
	// The winners' chairs already carry their new term ends from the loop
	// above, so this borrows a date the electorate just set.
	if err := restVacantChairsTx(tx, nodeID, unfilled); err != nil {
		return nil, err
	}

	// Step down the incumbents the electorate did not return — and only them.
	// An admin holding an uncontested chair was not on this ballot and keeps
	// both chair and role.
	var toStepDown []string
	for uid := range incumbent {
		if seated[uid] {
			continue
		}
		// Somebody who also holds a chair this contest was not for stays: the
		// role follows the chairs, and they still have one.
		var stillSeated int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM seats WHERE node_id = ? AND holder_id = ?`, nodeID, uid).Scan(&stillSeated); err != nil {
			return nil, err
		}
		if stillSeated == 0 {
			toStepDown = append(toStepDown, uid)
		}
	}
	sort.Strings(toStepDown) // a stable order, so the last-admin floor is not a coin toss

	for _, uid := range toStepDown {
		var admins int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM memberships WHERE node_id = ? AND role = 'admin' AND status = 'active'`, nodeID).Scan(&admins); err != nil {
			return nil, err
		}
		if admins <= 1 {
			break
		}
		if _, err := tx.Exec(`UPDATE memberships SET role = 'member', `+roleSinceNow+`
		                      WHERE user_id = ? AND node_id = ? AND status = 'active'`, uid, nodeID); err != nil {
			return nil, err
		}
		events = append(events, notifications.Event{
			Type: notifications.MembershipRoleChanged, NodeID: nodeID, NodeSlug: slug, NodeName: nodeName,
			TargetID: uid, EntityID: proposalID,
			Title: "Your seat on the council of " + nodeName + " has ended",
			Body:  "The election returned a different council. You are still a member.",
			Link:  weblink.PatchGovernance(slug),
		})
	}
	return events, nil
}

// SweepElections moves every election that is due: nominations that have
// closed open their vote, and votes that have ended resolve. This is the
// calendar doing its job — nobody calls an election and nobody closes one
// (docs/adr/051).
func SweepElections(db *database.DB) {
	// Only on a patch that is still here. `ScheduleDueElections` has always
	// filtered this way and this sweep never did, so an archived patch went
	// on holding the contest it was carrying when it was archived: opening
	// voting on the calendar, notifying its members, and seating a council
	// nobody can go and look at. A simulated collective created a duplicate
	// patch by accident, archived it, and a fortnight later its ghost
	// election had closed nominations and opened a ballot.
	//
	// The same condition `SweepProposals` uses, and for the same reason.
	rows, err := db.Query(`SELECT p.id FROM proposals p
	                       JOIN nodes n ON n.id = p.node_id
	                       WHERE p.status = 'open' AND p.seats_contested > 0
	                         AND n.status IN ('active', 'unclaimed') AND n.removed_at IS NULL`)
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
	rows.Close()

	for _, id := range ids {
		OpenElectionVoting(db, id)
		resolveElection(db, id)
	}

	// And open the ones that have come due. Runs after resolution so a council
	// seated on this pass is not immediately found overdue on the same one.
	ScheduleDueElections(db)
}
