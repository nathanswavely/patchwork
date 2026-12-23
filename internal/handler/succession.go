package handler

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// sqlExecutor is the subset of *database.DB and *sql.Tx shared by helpers that
// run either standalone or inside a caller's BEGIN IMMEDIATE transaction.
type sqlExecutor interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// Succession follows the leadership model (docs/adr/051). This file carries
// the `maintainer` mechanic: one person runs the patch and names who inherits
// it. No seats, no terms, no ballot — those belong to the other two models.
//
// The designation is only meaningful because it fires: a successor nobody can
// ever succeed to would be a seventh field in the family docs/adr/049 and 050
// catalogued, stored and rendered and read by nothing. Its trigger is the
// maintainer leaving, which is also what lets them leave at all.

// roleSinceNow is the SET clause every write that changes a membership's role
// carries with it (migration 072).
//
// `memberships.role_since` is when this person got the role they hold now, and
// it is a floor the inactivity sweep measures absence from (docs/adr/051).
// Without it the floor was `joined_at`, so somebody promoted to fill an
// absence was already older than the vacate threshold on the day they were
// appointed: vacated on the next pass, replaced by the next member down, and
// round again — 1,348 successions in a simulated year.
//
// It is a constant spliced into the SQL rather than a bound parameter because
// the statements it joins are a mix of positional-argument shapes, and a
// literal `strftime` keeps the timestamp in the same format and the same clock
// as every other column written by the same statement.
//
// Paths that write `joined_at = now` in the same statement — a follower
// upgrading, an invitation being accepted — deliberately do not carry it:
// NULL reads as `joined_at`, which is the same instant.
const roleSinceNow = "role_since = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')"

// leadershipModel reads the node's cached governance config. Empty when the
// config is absent or unparseable, which reads as "not maintainer" everywhere
// this is used — the conservative direction, since every caller is deciding
// whether to permit a power transfer.
func leadershipModel(db *database.DB, nodeID string) string {
	return leadershipModelQ(db, nodeID)
}

func leadershipModelQ(q sqlExecutor, nodeID string) string {
	var gcJSON string
	if err := q.QueryRow("SELECT COALESCE(governance_config,'{}') FROM nodes WHERE id = ?", nodeID).Scan(&gcJSON); err != nil {
		return ""
	}
	var gc model.GovernanceConfig
	if err := json.Unmarshal([]byte(gcJSON), &gc); err != nil {
		return ""
	}
	return gc.LeadershipModel
}

// designatedSuccessor returns the node's named successor, but only if the
// designation is still good: the person must be an active admin or member of
// this patch. Leaving voids a designation without touching the row, so the
// membership is re-checked here rather than trusted from when it was written.
// A follower is never eligible — admin is a rung on the member ladder.
func designatedSuccessor(db *database.DB, nodeID string) string {
	return designatedSuccessorQ(db, nodeID)
}

func designatedSuccessorQ(q sqlExecutor, nodeID string) string {
	var successorID string
	if err := q.QueryRow("SELECT COALESCE(designated_successor_id,'') FROM nodes WHERE id = ?", nodeID).Scan(&successorID); err != nil || successorID == "" {
		return ""
	}
	var role string
	err := q.QueryRow(
		"SELECT role FROM memberships WHERE user_id = ? AND node_id = ? AND status = 'active'",
		successorID, nodeID,
	).Scan(&role)
	if err != nil || (role != "admin" && role != "member") {
		return ""
	}
	return successorID
}

// nullIfEmpty keeps an empty foreign key out of the column as NULL rather than
// "", which no users row will ever match and which the ON DELETE clause cannot
// clean up.
func nullIfEmpty(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

// validateNomination checks a proposal that is about a person rather than a
// thing — the meritocratic mechanic, where "existing admins nominate from
// active members and the community ratifies." Returns an error message, empty
// when the nomination is good.
//
// The three conditions are the template's own sentence read literally:
// existing *admins* nominate (so the author holds admin), from active
// *members* (so the nominee is one, and a follower never is), and the
// community *ratifies* (so this is a real vote and not a promotion wearing a
// proposal's clothes).
//
// One exception, on the elected model only: a member may put themselves
// forward for a vacant chair (docs/adr/2026-11-11-a-member-can-stand-for-a-vacant-seat.md).
// An elected council's seats are the electorate's to fill, and a contest
// already lets any member stand; between contests the only door was an
// admin remembering you, which a member walked into twice (F-042). The
// ratification is the same vote, so standing grants nothing by itself.
func validateNomination(db *database.DB, nodeID, authorID, nomineeID string) string {
	if leadershipDecidedElsewhere(db, nodeID) {
		return "this patch chooses its admins elsewhere: record that decision instead of nominating"
	}
	lm := leadershipModel(db, nodeID)
	if lm == "elected" && authorID == nomineeID {
		return validateStanding(db, nodeID, authorID)
	}
	switch lm {
	case "meritocratic":
		// The mechanic this was written for. Conditions below.
	case "elected":
		// A mid-term vacancy borrows meritocratic's mechanic, because the
		// template already says so: "the council may appoint a replacement
		// from active members. The appointment must be ratified by the
		// community within 14 days" (docs/adr/051). What is different is
		// that the appointment lands in a chair — so with no vacant chair
		// there is nothing to nominate *into*, and the honest answer is the
		// date of the next contest (docs/adr/100). Refused here, at
		// creation, so the "approved but unseatable" case at ratification
		// stays the rarity it should be.
		if vacantSeat(db, nodeID) == "" {
			return electedPromotionDenial(db, nodeID)
		}
	default:
		return "nominating an admin is the meritocratic model's mechanic; this patch fills admin seats another way"
	}
	if !userHasNodeRole(db, authorID, nodeID, "admin") {
		return "only an admin of this patch can nominate someone for admin"
	}
	var role string
	err := db.QueryRow(
		"SELECT role FROM memberships WHERE user_id = ? AND node_id = ? AND status = 'active'",
		nomineeID, nodeID,
	).Scan(&role)
	if err != nil {
		return "a nominee must be an active member of this patch"
	}
	if role == "admin" {
		return "that person is already an admin of this patch"
	}
	if role != "member" {
		return "a nominee must be an active member of this patch"
	}
	return ""
}

// validateStanding checks a member standing for a vacant chair on an elected
// patch: their own name, a chair to stand for, and a membership to stand
// from. Returns an error message, empty when the candidacy is good.
//
// "A vacant chair" means the same chair a nomination fills, the route
// seatsOf calls `nomination`: vacant, not in a running contest, and on a
// council that still has an admin. A council with none is filled by its
// contest (docs/adr/108), where standing is already a member act, and a
// standing proposal racing the contest for the same chair would have one of
// them seat somebody the other then unseats.
func validateStanding(db *database.DB, nodeID, userID string) string {
	var role string
	if err := db.QueryRow(
		"SELECT role FROM memberships WHERE user_id = ? AND node_id = ? AND status = 'active'",
		userID, nodeID,
	).Scan(&role); err != nil || (role != "member" && role != "admin") {
		return "only an active member of this patch can stand for a seat on its council"
	}
	if role == "admin" {
		return "you already hold admin on this patch"
	}
	if vacantSeat(db, nodeID) == "" {
		// A chair in the running contest is not vacant in this sense
		// (docs/adr/103), and that contest is the way onto it.
		if openContestID(db, nodeID) != "" {
			return "the vacant seats are in the election running now: stand in it instead"
		}
		return electedPromotionDenial(db, nodeID)
	}
	var admins int
	_ = db.QueryRow(`SELECT COUNT(*) FROM memberships
	                 WHERE node_id = ? AND role = 'admin' AND status = 'active'`, nodeID).Scan(&admins)
	if admins == 0 {
		return "this council has nobody on it, so its vacant seats are filled at the next election, where any member may stand"
	}
	return ""
}

// ratifyNomination promotes the subject of an approved nomination. It runs
// wherever the decision lands, and the patch's decision method says where
// that is (docs/adr/2026-10-18-a-nomination-takes-effect-where-the-decision-lands.md):
//
//   - On a voting patch, from resolution, with deciderID empty: the community
//     ratifying *is* the decision, and leaving an admin to "apply" it
//     afterwards would hand admins a veto over the ratification they asked
//     the community for.
//   - On an admin-decides patch, from the three doors the maintainer decides
//     through (an admin's own nomination applied at creation, decide's
//     approve, and apply on an open proposal), with deciderID naming them.
//     That patch's rules say the maintainer decides every proposal
//     (docs/adr/092), so the maintainer approving is the ratification.
//     Without this the nomination settled `in_effect` and promoted nobody.
//
// Membership is re-checked here: a nominee who left the patch between
// nomination and ratification is not dragged back into it, and one who was
// promoted by some other path in the meantime is left alone.
func ratifyNomination(db *database.DB, proposalID, nodeID, nomineeID, deciderID string) {
	if nomineeID == "" {
		return
	}
	// A removal is the other proposal about a person, and carrying one must
	// never promote the person it removes. Checked here, where every door
	// that ratifies a nomination arrives, rather than at each door.
	if _, isRemoval := loadRemoval(db, proposalID); isRemoval {
		return
	}
	lm := leadershipModel(db, nodeID)
	if lm != "meritocratic" && lm != "elected" {
		return
	}
	var role string
	if err := db.QueryRow(
		"SELECT role FROM memberships WHERE user_id = ? AND node_id = ? AND status = 'active'",
		nomineeID, nodeID,
	).Scan(&role); err != nil || role != "member" {
		return
	}

	// On an elected patch the ratification seats them, so it needs a chair.
	// The chair's own term end carries over untouched: someone appointed to a
	// mid-term vacancy serves out the remainder, not a fresh term
	// (docs/adr/051), which is what stops a council resetting its own clocks
	// by appointing allies.
	//
	// No chair, no promotion. The proposal approved something that is no
	// longer possible — somebody else took the last seat, or an admin removed
	// it, between the vote opening and closing — and quietly promoting anyway
	// would put an admin on this patch in no seat at all, which is the state
	// docs/adr/100 exists to end. Creation refuses a nomination with no
	// vacancy, so this is the narrow race and not the ordinary path.
	seatID := ""
	if lm == "elected" {
		seatID = vacantSeat(db, nodeID)
		if seatID == "" {
			reportUnseatableRatification(db, proposalID, nodeID, nomineeID)
			return
		}
	}

	if _, err := db.Exec(
		"UPDATE memberships SET role = 'admin', "+roleSinceNow+" WHERE user_id = ? AND node_id = ? AND status = 'active'",
		nomineeID, nodeID,
	); err != nil {
		return
	}

	// The chair, not a new one, and not a new term. term_ends_at is left
	// exactly as the seat carried it (docs/adr/051).
	if seatID != "" {
		// The promotion above already landed, so a seat that does not record
		// its holder leaves an admin sitting in no chair — the state
		// docs/adr/100 exists to end, and one nothing else would notice.
		// `seat.filled` is only written where the seat was in fact filled.
		if _, err := db.Exec("UPDATE seats SET holder_id = ? WHERE id = ?", nomineeID, seatID); err != nil {
			applyIncomplete(db, proposalID, "", "seat handover to "+nomineeID, err)
		} else {
			auth.LogAuditEvent(db, "", "seat.filled", "seat", seatID,
				`{"node_id":"`+nodeID+`","holder_id":"`+nomineeID+`","proposal_id":"`+proposalID+`"}`, "")
		}
	}

	// No actor where the electorate and the clock decided: that is not a
	// person, so the notice reaches everyone including whoever raised the
	// nomination. Where the maintainer decided, the record names them, the
	// way `proposal.decided` does.
	auth.LogAuditEvent(db, deciderID, "membership.ratified", "membership", nomineeID,
		`{"node_id":"`+nodeID+`","proposal_id":"`+proposalID+`"}`, "")

	var slug, nodeName string
	if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&slug, &nodeName); err != nil {
		log.Printf("succession: lookup node %s: %v", nodeID, err)
	}
	// Say who decided. "The community ratified" over a maintainer's approval
	// would recite a vote that never ran, the failure docs/adr/041 names.
	body := "The community ratified your nomination."
	if deciderID != "" {
		body = "Your nomination was approved."
	}
	notify(notifications.Event{
		Type:     notifications.MembershipRoleChanged,
		NodeID:   nodeID,
		NodeSlug: slug,
		NodeName: nodeName,
		ActorID:  deciderID,
		TargetID: nomineeID,
		EntityID: proposalID,
		Title:    "You are now an admin of " + nodeName,
		Body:     body,
		Link:     weblink.Patch(slug),
	})
}

// reportUnseatableRatification says plainly that a ratification could not be
// carried out (docs/adr/100): the community approved somebody for a seat and
// by the time the vote closed there was no seat to put them in.
//
// The patch's admins hear it, because adding a chair is their act and nobody
// else's. Logged as well as notified: this is the one outcome where an
// approved proposal changes nothing, and a record that does not say so is
// worse than the outcome.
func reportUnseatableRatification(db *database.DB, proposalID, nodeID, nomineeID string) {
	var slug, nodeName string
	if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&slug, &nodeName); err != nil {
		log.Printf("succession: lookup node %s: %v", nodeID, err)
	}
	var who string
	who = nameInPatch(db, nomineeID, nodeID)
	if who == "" {
		who = "the nominee"
	}

	log.Printf("election: %s ratified %s with no vacant seat; nobody promoted", slug, nomineeID)
	auth.LogAuditEvent(db, "", "membership.ratification_unseated", "membership", nomineeID,
		`{"node_id":"`+nodeID+`","proposal_id":"`+proposalID+`"}`, "")

	notify(notifications.Event{
		Type:     notifications.GovernanceSeatUnavailable,
		NodeID:   nodeID,
		NodeSlug: slug,
		NodeName: nodeName,
		EntityID: proposalID,
		Title:    "A ratified nomination had no seat in " + nodeName,
		Body:     "The members approved " + who + " for the council, and every seat was held by the time the vote closed. Nothing changed. Add a seat and nominate again, or wait for the next contest.",
		Link:     weblink.PatchGovernance(slug),
	})
}

// SetSuccessor handles PUT /api/v1/nodes/{slug}/successor.
func SetSuccessor(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		if !userHasNodeRole(db, user.ID, nodeID, "admin") {
			http.Error(w, `{"error":"only an admin of this patch can name a successor"}`, http.StatusForbidden)
			return
		}

		// Designation is the maintainer model's mechanic and nobody else's. A
		// meritocratic patch fills a seat by nomination and ratification; an
		// elected one runs a cycle. Storing a value on those would be writing
		// a field that nothing will ever act on, which is the whole failure
		// docs/adr/049 was written about.
		if lm := leadershipModel(db, nodeID); lm != "maintainer" {
			http.Error(w, `{"error":"naming a successor is the maintainer model's mechanic; this patch fills admin seats another way"}`, http.StatusConflict)
			return
		}

		var req struct {
			UserID string `json:"user_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.UserID == "" {
			http.Error(w, `{"error":"user_id is required"}`, http.StatusBadRequest)
			return
		}
		if req.UserID == user.ID {
			http.Error(w, `{"error":"you cannot name yourself as your own successor"}`, http.StatusBadRequest)
			return
		}

		// The successor has to already be in the patch. Naming an outsider
		// would hand a stranger the keys on the maintainer's way out, and
		// admin is a rung people climb rather than a role handed sideways.
		var role string
		err := db.QueryRow(
			"SELECT role FROM memberships WHERE user_id = ? AND node_id = ? AND status = 'active'",
			req.UserID, nodeID,
		).Scan(&role)
		if err != nil || (role != "admin" && role != "member") {
			http.Error(w, `{"error":"a successor must be an active member of this patch"}`, http.StatusBadRequest)
			return
		}

		if _, err := db.Exec("UPDATE nodes SET designated_successor_id = ? WHERE id = ?", req.UserID, nodeID); err != nil {
			http.Error(w, `{"error":"failed to name a successor"}`, http.StatusInternalServerError)
			return
		}

		auth.LogAuditEvent(db, user.ID, "node.successor_set", "node", nodeID,
			`{"successor_id":"`+req.UserID+`"}`, clientIP(r))

		// Being named is worth knowing about before it takes effect — the
		// point of naming a successor early is that they are not surprised by
		// it later.
		var nodeName string
		if err := db.QueryRow("SELECT name FROM nodes WHERE id = ?", nodeID).Scan(&nodeName); err != nil {
			log.Printf("succession: lookup node %s name: %v", nodeID, err)
		}
		notify(notifications.Event{
			Type:     notifications.MembershipRoleChanged,
			NodeID:   nodeID,
			NodeSlug: slug,
			NodeName: nodeName,
			ActorID:  user.ID,
			TargetID: req.UserID,
			Title:    "You are named successor for " + nodeName,
			Body:     "If the current admin steps away, this patch passes to you.",
			Link:     weblink.Patch(slug),
		})

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]string{"successor_id": req.UserID})
	}
}

// ClearSuccessor handles DELETE /api/v1/nodes/{slug}/successor.
func ClearSuccessor(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}
		if !userHasNodeRole(db, user.ID, nodeID, "admin") {
			http.Error(w, `{"error":"only an admin of this patch can clear a successor"}`, http.StatusForbidden)
			return
		}

		// Deliberately not gated on the leadership model. Clearing is the
		// safe direction, and a patch that changed models with a designation
		// still on the row has to be able to take it off.
		if _, err := db.Exec("UPDATE nodes SET designated_successor_id = NULL WHERE id = ?", nodeID); err != nil {
			http.Error(w, `{"error":"failed to clear the successor"}`, http.StatusInternalServerError)
			return
		}

		auth.LogAuditEvent(db, user.ID, "node.successor_cleared", "node", nodeID, "{}", clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]string{"successor_id": ""})
	}
}

// succeedOnDeparture promotes a maintainer patch's designated successor so the
// departing sole admin can leave. Reports whether succession happened; false
// means the caller's last-admin floor still applies.
//
// docs/adr/012 says leaving is a member right, and the floor has always made
// that untrue for the one person who cannot be replaced. Designation is how a
// maintainer earns their own exit: name who takes over, and the door opens.
// Without a designation the floor holds, because the alternative is a patch
// with nobody who can administer it.
// succeedOnDepartureTx executes the database writes for maintainer succession
// inside a caller-managed transaction. It verifies RowsAffected() > 0 before
// clearing the designation and returning true, so a successor who left or was
// banned concurrently cannot be treated as promoted.
func succeedOnDepartureTx(tx *sql.Tx, nodeID, departingUserID string) (string, bool) {
	if leadershipModelQ(tx, nodeID) != "maintainer" {
		return "", false
	}
	successorID := designatedSuccessorQ(tx, nodeID)
	if successorID == "" || successorID == departingUserID {
		return "", false
	}

	res, err := tx.Exec(
		"UPDATE memberships SET role = 'admin', "+roleSinceNow+" WHERE user_id = ? AND node_id = ? AND status = 'active' AND role IN ('admin', 'member')",
		successorID, nodeID,
	)
	if err != nil {
		return "", false
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return "", false
	}
	// The designation is spent. Leaving it in place would name the new
	// maintainer as their own successor, and re-naming is theirs to do.
	if _, err := tx.Exec("UPDATE nodes SET designated_successor_id = NULL WHERE id = ?", nodeID); err != nil {
		return "", false
	}
	return successorID, true
}

func recordSuccessionSideEffects(db *database.DB, r *http.Request, nodeID, slug, departingUserID, successorID string) {
	ip := ""
	if r != nil {
		ip = clientIP(r)
	}
	auth.LogAuditEvent(db, departingUserID, "node.succession", "node", nodeID,
		`{"successor_id":"`+successorID+`"}`, ip)

	var nodeName string
	if err := db.QueryRow("SELECT name FROM nodes WHERE id = ?", nodeID).Scan(&nodeName); err != nil {
		log.Printf("succession: lookup node %s name: %v", nodeID, err)
	}
	notify(notifications.Event{
		Type:     notifications.MembershipRoleChanged,
		NodeID:   nodeID,
		NodeSlug: slug,
		NodeName: nodeName,
		ActorID:  departingUserID,
		TargetID: successorID,
		Title:    "You now run " + nodeName,
		Body:     "The previous admin has left and named you as their successor.",
		Link:     weblink.Patch(slug),
	})
}

func succeedOnDeparture(db *database.DB, r *http.Request, nodeID, slug, departingUserID string) bool {
	tx, err := db.Begin()
	if err != nil {
		return false
	}
	defer func() { _ = tx.Rollback() }()

	successorID, ok := succeedOnDepartureTx(tx, nodeID, departingUserID)
	if !ok {
		return false
	}
	if err := tx.Commit(); err != nil {
		return false
	}
	recordSuccessionSideEffects(db, r, nodeID, slug, departingUserID, successorID)
	return true
}
