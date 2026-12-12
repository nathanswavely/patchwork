package handler

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// WithdrawMembershipRequest handles POST /api/v1/nodes/{slug}/withdraw.
//
// A requester rescinds their own unanswered membership request. Distinct
// from leaving, the way WithdrawClaim is distinct from rejection: nobody
// admitted this person, so there is no community to exit and no admin
// decision to undo. Keeping the two verbs apart is what lets the audit log
// tell "changed their mind before anyone answered" from "was here and
// left" — and stops a patch's record showing a departure by somebody who
// was never a member.
//
// Its own route rather than a relaxed LeaveNode for the same reason: that
// handler's only-admin floor and its 'active' precondition are about a
// standing this row does not have, and widening the status it accepts
// would have made both of those read as if they applied.
//
// join_message goes with the request, as it does on rejection: the intro
// was written for a request that no longer exists. A follower who withdraws
// is still a follower: the request sat beside the follow and only the
// request goes.
func WithdrawMembershipRequest(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// Scoped to this caller's own row: there is no admin path in here.
		// An admin turning a request down is UpdateMember's reject, which
		// is a decision and is logged as one.
		//
		// An approved request has no requested_at, so a Withdraw from a
		// stale page finds nothing here and changes nothing (docs/adr/088).
		var memID string
		err := db.QueryRow(
			"SELECT m.id FROM memberships m WHERE m.user_id = ? AND m.node_id = ? AND "+openRequest("m"),
			user.ID, nodeID,
		).Scan(&memID)
		if err != nil {
			http.Error(w, `{"error":"no membership request to withdraw"}`, http.StatusBadRequest)
			return
		}

		_, err = db.Exec(endRequestSQL, memID)
		if err != nil {
			http.Error(w, `{"error":"failed to withdraw request"}`, http.StatusInternalServerError)
			return
		}

		auth.LogAuditEvent(db, user.ID, "membership.withdraw", "membership", memID, "{}", clientIP(r))
		// The admins' line about this request goes with it (F-045).
		notifications.ClearMembershipRequest(db, memID)

		// Nobody is notified, matching WithdrawClaim and matching rejection:
		// the request simply leaves the pending queue. An admin who never
		// got round to it has nothing to act on and nothing to be told.

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "withdrawn"}); err != nil {
			log.Printf("withdraw: writing the answer for membership %s: %v", memID, err)
		}
	}
}

// LeaveNode handles POST /api/v1/nodes/{slug}/leave.
func LeaveNode(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// Active rows only, checked and updated atomically inside one BEGIN
		// IMMEDIATE transaction so a concurrent ban cannot be overwritten to
		// 'left' and two co-admins racing to leave cannot empty the council.
		tx, err := db.Begin()
		if err != nil {
			http.Error(w, `{"error":"failed to leave node"}`, http.StatusInternalServerError)
			return
		}
		defer func() { _ = tx.Rollback() }()

		var memberRole string
		err = tx.QueryRow("SELECT role FROM memberships WHERE user_id = ? AND node_id = ? AND status = 'active'", user.ID, nodeID).Scan(&memberRole)
		if err == sql.ErrNoRows {
			http.Error(w, `{"error":"not a member"}`, http.StatusBadRequest)
			return
		}
		if err != nil {
			http.Error(w, `{"error":"failed to leave node"}`, http.StatusInternalServerError)
			return
		}

		// Cannot leave if you're the only admin — unless the patch runs on a
		// maintainer and has named a successor, in which case leaving is what
		// hands the patch over (docs/adr/051). docs/adr/012 says leaving is a
		// member right, and this floor has always made that untrue for the one
		// person nobody can replace; designation is how they earn the exit.
		// With no successor named the floor holds, because the alternative is
		// a patch nobody can administer.
		var succeededSuccessorID string
		if memberRole == "admin" {
			var adminCount int
			if err := tx.QueryRow("SELECT COUNT(*) FROM memberships WHERE node_id = ? AND role = 'admin' AND status = 'active'", nodeID).Scan(&adminCount); err != nil {
				http.Error(w, `{"error":"failed to leave node"}`, http.StatusInternalServerError)
				return
			}
			if adminCount <= 1 {
				succID, ok := succeedOnDepartureTx(tx, nodeID, user.ID)
				if !ok {
					http.Error(w, `{"error":"cannot leave as the only admin"}`, http.StatusConflict)
					return
				}
				succeededSuccessorID = succID
			}
		}

		// Unfollowing is not withdrawing, for the reason withdrawing is not
		// leaving (docs/adr/088): each verb ends the one thing it names. A
		// follower with a request open keeps the request, and the row falls
		// back to the shape a request with no standing has
		// (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md). Only a
		// follower can hold one: a member or admin has nothing to ask for.
		//
		// An invitation is the same, and unfollowing does not answer it
		// either (docs/adr/2026-12-02-an-invitation-sits-beside-a-follow.md):
		// the row falls back to 'invited', the shape an invitation to
		// somebody with no standing has. A row never holds both, because
		// inviting somebody who asked is refused and asking when invited
		// accepts.
		res, err := tx.Exec(`UPDATE memberships SET
			status = CASE WHEN role = 'follower' AND requested_at IS NOT NULL THEN 'pending'
				WHEN role = 'follower' AND invited_at IS NOT NULL THEN 'invited'
				ELSE 'left' END,
			role = CASE WHEN role = 'follower' AND (requested_at IS NOT NULL OR invited_at IS NOT NULL) THEN 'member' ELSE role END
			WHERE user_id = ? AND node_id = ? AND status = 'active'`, user.ID, nodeID)
		if err != nil {
			http.Error(w, `{"error":"failed to leave node"}`, http.StatusInternalServerError)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			http.Error(w, `{"error":"not a member"}`, http.StatusBadRequest)
			return
		}
		if err := tx.Commit(); err != nil {
			http.Error(w, `{"error":"failed to leave node"}`, http.StatusInternalServerError)
			return
		}

		if succeededSuccessorID != "" {
			recordSuccessionSideEffects(db, r, nodeID, slug, user.ID, succeededSuccessorID)
		}

		// Leaving drops what this patch could reach you by (docs/adr/083).
		// Only here, not in WithdrawFromNode: sharing needs an active
		// member/admin row, so a pending request never had any to drop.
		DropContactSharesFor(db, user.ID, nodeID)
		// And an admin who leaves leaves their seat.
		if memberRole == "admin" {
			vacateSeatsOf(db, user.ID, nodeID, user.ID, "left")
		}

		auth.LogAuditEvent(db, user.ID, "membership.leave", "membership", nodeID, "{}", clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok"}); err != nil {
			log.Printf("leave: writing the answer for patch %s: %v", nodeID, err)
		}
	}
}
