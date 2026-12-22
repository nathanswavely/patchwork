package handler

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// What happens to a help request after it is asked
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// decisions 9, 10, 12 and 13). A coordinator opens or declines it and puts
// volunteers on it; each volunteer accepts or turns it down; a volunteer
// marks the help given; the person it was for, or a coordinator for them,
// confirms it. Who may do each is helpRequestView's and its may* rules, in
// help_room.go; a state is changed only by helpTransition, in
// help_request_state.go. Every act checks in the same order: a request the
// caller may not read is a 404, one they may read and not act on a 403, and
// a request not where the act needs it a 409.

// helpAct resolves the request and the caller's access to it, writing the
// 404 when they may read none of it.
func helpAct(db *database.DB, w http.ResponseWriter, user *model.User, requestID string) (helpRequestAccess, bool) {
	a, err := helpRequestView(db, user.ID, requestID)
	if err != nil {
		log.Printf("help request %s: view: %v", requestID, err)
		http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
		return a, false
	}
	if a.Level == helpViewNone {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return a, false
	}
	return a, true
}

// helpAnswerWith writes the request as the caller now reads it.
func helpAnswerWith(db *database.DB, w http.ResponseWriter, userID, requestID string) {
	out, found, err := helpRequestOf(db, userID, requestID, true)
	if err != nil || !found {
		log.Printf("help request %s: read back: %v", requestID, err)
		http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
		return
	}
	writeHelpJSON(w, http.StatusOK, out)
}

// helpDropHelpers takes everybody off a request who has not given help yet,
// and returns who they were, so they can be told.
func helpDropHelpers(tx *sql.Tx, requestID string) ([]string, error) {
	ids, err := idsOf(tx, `SELECT user_id FROM help_request_helpers WHERE request_id = ? AND given_at IS NULL`, requestID)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM help_request_helpers WHERE request_id = ? AND given_at IS NULL`, requestID); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	return out, nil
}

func helpForbidden(w http.ResponseWriter, msg string) {
	writeJSONError(w, http.StatusForbidden, msg)
}

// ReviewHelpRequest handles POST /api/v1/help/requests/{id}/review:
// {"action": "open"} on a received request, or {"action": "decline",
// "message": "..."} on a received or open one. Coordinating only. A decline
// may carry the patch's message to the person it is for (at most 1000
// characters), and takes off anybody who was on it.
func ReviewHelpRequest(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		id := r.PathValue("id")
		a, ok := helpAct(db, w, user, id)
		if !ok {
			return
		}
		if !a.mayCoordinate() {
			helpForbidden(w, "Only a coordinator of this request can review it.")
			return
		}
		var req struct {
			Action  string `json:"action"`
			Message string `json:"message"`
		}
		decodeErr := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req)
		var dropped []string
		if !helpWrite(db, w, "review help request "+id, func(tx *sql.Tx) error {
			if decodeErr != nil {
				return helpBad("invalid request body")
			}
			switch req.Action {
			case "open":
				return helpTransition(tx, id, []string{"received"}, "open", helpTransitionBy{By: user.ID})
			case "decline":
				message, err := cleanHelpText(req.Message, "The message", maxHelpDeclineMessage)
				if err != nil {
					return err
				}
				if dropped, err = helpDropHelpers(tx, id); err != nil {
					return err
				}
				return helpTransition(tx, id, []string{"received", "open"}, "declined",
					helpTransitionBy{By: user.ID, Message: message})
			default:
				return helpBad("action is open or decline")
			}
		}) {
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "help.request_review", "help_request", id,
			map[string]any{"node_id": a.NodeID, "kind_id": a.KindID, "action": req.Action, "message": strings.TrimSpace(req.Message) != ""}, clientIP(r))
		if req.Action == "open" {
			notifyHelpRequestAnswered(db, id, user.ID, "opened", "")
		} else {
			notifyHelpRequestAnswered(db, id, user.ID, "declined", "")
			notifyHelpRequestUnassigned(db, id, user.ID, dropped, "declined")
		}
		helpAnswerWith(db, w, user.ID, id)
	}
}

// SetHelpRequestHelpers handles PUT /api/v1/help/requests/{id}/helpers:
// {"user_ids": [...]}, the whole set of people on an open request.
// Coordinating only. Each must be someone helpMayHelpOn lets on it: never
// the person it is for, nor anybody they and the volunteer have blocked
// between them, and every such refusal is the same one sentence, so the PUT
// cannot be asked who blocked whom. No more than hands_wanted may be on it,
// counting a person who is on it and not shown (held out by an interim ban,
// or suspended): they still fill their place. Somebody already on it and
// named again keeps their place, accepted or not; somebody left out is taken
// off; somebody new is put on. Who of them is told is helpRingAssigned's and
// helpRingUnassigned's (help_request_rings.go). A person on it who is not
// shown is left alone.
func SetHelpRequestHelpers(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		id := r.PathValue("id")
		a, ok := helpAct(db, w, user, id)
		if !ok {
			return
		}
		if !a.mayCoordinate() {
			helpForbidden(w, "Only a coordinator of this request can choose who helps.")
			return
		}
		var req struct {
			UserIDs []string `json:"user_ids"`
		}
		decodeErr := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req)
		var added, removed, tellAdded, tellRemoved []string
		if !helpWrite(db, w, "set helpers on "+id, func(tx *sql.Tx) error {
			if decodeErr != nil {
				return helpBad("invalid request body")
			}
			if req.UserIDs == nil {
				return helpBad("send the whole list of people on it, or an empty list for nobody")
			}
			var state string
			var hands int
			if err := tx.QueryRow(`SELECT state, hands_wanted FROM help_requests WHERE id = ?`, id).Scan(&state, &hands); err != nil {
				return err
			}
			if state != "open" {
				return errHelpRefused{http.StatusConflict, "Only an open request can have people put on it."}
			}
			want := map[string]bool{}
			order := []string{}
			for _, uid := range req.UserIDs {
				uid = strings.TrimSpace(uid)
				if uid != "" && !want[uid] {
					want[uid] = true
					order = append(order, uid)
				}
			}
			// Who is on it and shown: the rows the page could have listed.
			shown, err := idsOf(tx, `SELECT h.user_id FROM help_request_helpers h
				WHERE h.request_id = ? AND `+helpActiveIn("h.user_id", "?"), id, a.NodeID)
			if err != nil {
				return err
			}
			// Everybody on it fills a place, shown or not.
			var hidden int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM help_request_helpers h
				WHERE h.request_id = ? AND NOT `+helpActiveIn("h.user_id", "?"), id, a.NodeID).Scan(&hidden); err != nil {
				return err
			}
			if len(order)+hidden > hands {
				if hidden > 0 {
					return helpBad("This request wants %d and %d of its places are taken, so at most %d more can be on it.", hands, hidden, max(hands-hidden, 0))
				}
				return helpBad("This request wants %d, so at most %d can be on it.", hands, hands)
			}
			for _, uid := range order {
				if shown[uid] {
					continue
				}
				may, err := helpMayHelpOn(tx, uid, id)
				if err != nil {
					return err
				}
				if !may {
					return helpBad("Everyone put on a request has to volunteer for this kind of help in its area.")
				}
			}
			at := time.Now().UTC()
			now := at.Format(time.RFC3339)
			for uid := range shown {
				if want[uid] {
					continue
				}
				var told bool
				if err := tx.QueryRow(`SELECT told_at IS NOT NULL FROM help_request_helpers WHERE request_id = ? AND user_id = ?`,
					id, uid).Scan(&told); err != nil {
					return err
				}
				res, err := tx.Exec(`DELETE FROM help_request_helpers WHERE request_id = ? AND user_id = ? AND given_at IS NULL`, id, uid)
				if err != nil {
					return err
				}
				if n, err := res.RowsAffected(); err != nil {
					return err
				} else if n == 0 {
					continue
				}
				removed = append(removed, uid)
				if tell, err := helpRingUnassigned(tx, a.NodeID, id, uid, told, at); err != nil {
					return err
				} else if tell {
					tellRemoved = append(tellRemoved, uid)
				}
			}
			for _, uid := range order {
				if shown[uid] {
					continue
				}
				if _, err := tx.Exec(
					`INSERT INTO help_request_helpers (request_id, user_id, assigned_by, assigned_at) VALUES (?, ?, ?, ?)`,
					id, uid, user.ID, now); err != nil {
					return err
				}
				added = append(added, uid)
				if tell, err := helpRingAssigned(tx, a.NodeID, id, uid, at); err != nil {
					return err
				} else if tell {
					tellAdded = append(tellAdded, uid)
				}
			}
			return nil
		}) {
			return
		}
		if len(added)+len(removed) > 0 {
			auth.LogAuditEventJSON(db, user.ID, "help.request_helpers", "help_request", id,
				map[string]any{"node_id": a.NodeID, "kind_id": a.KindID, "added": added, "removed": removed}, clientIP(r))
		}
		notifyHelpRequestAssigned(db, id, user.ID, tellAdded)
		notifyHelpRequestUnassigned(db, id, user.ID, tellRemoved, "taken_off")
		helpAnswerWith(db, w, user.ID, id)
	}
}

// AcceptHelpRequest handles POST /api/v1/help/requests/{id}/accept: a
// volunteer put on an open request takes it on. From then they read the
// address and the contact (decision 9). They must still be one
// helpMayHelpSQL would put on it: a volunteer who paused, or whose area a
// coordinator has since ended, cannot take it on.
func AcceptHelpRequest(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		id := r.PathValue("id")
		a, ok := helpAct(db, w, user, id)
		if !ok {
			return
		}
		if !a.mayAnswerOffer() {
			helpForbidden(w, "You haven't been asked to help with this.")
			return
		}
		if !helpWrite(db, w, "accept help request "+id, func(tx *sql.Tx) error {
			var state string
			if err := tx.QueryRow(`SELECT state FROM help_requests WHERE id = ?`, id).Scan(&state); err != nil {
				return err
			}
			if state != "open" {
				return errHelpRequestMoved
			}
			may, err := helpMayHelpOn(tx, user.ID, id)
			if err != nil {
				return err
			}
			if !may {
				return errHelpRefused{http.StatusConflict, "You're not volunteering for this kind of help here now, so you can't take this on."}
			}
			res, err := tx.Exec(
				`UPDATE help_request_helpers SET accepted_at = ? WHERE request_id = ? AND user_id = ? AND accepted_at IS NULL`,
				time.Now().UTC().Format(time.RFC3339), id, user.ID)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n != 1 {
				return errHelpRefused{http.StatusConflict, "You've already accepted this."}
			}
			return nil
		}) {
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "help.request_accept", "help_request", id,
			map[string]any{"node_id": a.NodeID, "kind_id": a.KindID}, clientIP(r))
		notifyHelpRequestAnswered(db, id, user.ID, "accepted", personNameIn(db, user, a.NodeID))
		helpAnswerWith(db, w, user.ID, id)
	}
}

// DeclineHelpRequestOffer handles POST /api/v1/help/requests/{id}/decline:
// a volunteer on a request turns it down, or, having accepted, says they can
// no longer come. Their row is taken off, the coordinators who cover it are
// told, and the request stays as it is, with one fewer on it. Answers
// {"status": "declined"}: the caller may read none of it now.
func DeclineHelpRequestOffer(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		id := r.PathValue("id")
		a, ok := helpAct(db, w, user, id)
		if !ok {
			return
		}
		if !a.mayAnswerOffer() {
			helpForbidden(w, "You haven't been asked to help with this.")
			return
		}
		if !helpWrite(db, w, "decline help request "+id, func(tx *sql.Tx) error {
			res, err := tx.Exec(
				`DELETE FROM help_request_helpers WHERE request_id = ? AND user_id = ? AND given_at IS NULL
				    AND EXISTS (SELECT 1 FROM help_requests WHERE id = ? AND state IN ('open','given'))`,
				id, user.ID, id)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n != 1 {
				return errHelpRequestMoved
			}
			return nil
		}) {
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "help.request_decline_offer", "help_request", id,
			map[string]any{"node_id": a.NodeID, "kind_id": a.KindID, "had_accepted": a.Accepted}, clientIP(r))
		notifyHelpRequestHelperDeclined(db, id, user, a.Accepted)
		writeHelpJSON(w, http.StatusOK, map[string]string{"status": "declined"})
	}
}

// MarkHelpRequestGiven handles POST /api/v1/help/requests/{id}/given: a
// volunteer who accepted says the help was given. The first to say so moves
// the request to given; the person it was for is asked to confirm it, or,
// where they have no account, the coordinators who cover it are.
func MarkHelpRequestGiven(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		id := r.PathValue("id")
		a, ok := helpAct(db, w, user, id)
		if !ok {
			return
		}
		if !a.mayMarkGiven() {
			if a.Given {
				writeJSONError(w, http.StatusConflict, "You've already said this was done.")
				return
			}
			helpForbidden(w, "Only a volunteer who accepted this can say it was done.")
			return
		}
		first := false
		if !helpWrite(db, w, "mark help request given "+id, func(tx *sql.Tx) error {
			var state string
			if err := tx.QueryRow(`SELECT state FROM help_requests WHERE id = ?`, id).Scan(&state); err != nil {
				return err
			}
			if state != "open" && state != "given" {
				return errHelpRequestMoved
			}
			res, err := tx.Exec(
				`UPDATE help_request_helpers SET given_at = ? WHERE request_id = ? AND user_id = ?
				    AND accepted_at IS NOT NULL AND given_at IS NULL`,
				time.Now().UTC().Format(time.RFC3339), id, user.ID)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n != 1 {
				return errHelpRequestMoved
			}
			if state == "open" {
				first = true
				return helpTransition(tx, id, []string{"open"}, "given", helpTransitionBy{By: user.ID})
			}
			return nil
		}) {
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "help.request_given", "help_request", id,
			map[string]any{"node_id": a.NodeID, "kind_id": a.KindID}, clientIP(r))
		if first {
			if a.RecipientHasAccount {
				notifyHelpRequestAnswered(db, id, user.ID, "given", "")
			} else {
				notifyHelpRequestGiven(db, id, user.ID)
			}
		}
		helpAnswerWith(db, w, user.ID, id)
	}
}

// ConfirmHelpRequest handles POST /api/v1/help/requests/{id}/confirm: the
// person a request was for says the help was done, or, for somebody with no
// account, a coordinator who was not one of its volunteers says so for them
// (mayConfirm), and is recorded as who did (confirmed_by).
func ConfirmHelpRequest(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		id := r.PathValue("id")
		a, ok := helpAct(db, w, user, id)
		if !ok {
			return
		}
		if !a.mayConfirm() {
			helpForbidden(w, "Only the person this was for can confirm it, or a coordinator who wasn't one of its volunteers when that person has no account.")
			return
		}
		if !helpWrite(db, w, "confirm help request "+id, func(tx *sql.Tx) error {
			return helpTransition(tx, id, []string{"given"}, "confirmed", helpTransitionBy{By: user.ID})
		}) {
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "help.request_confirm", "help_request", id,
			map[string]any{"node_id": a.NodeID, "kind_id": a.KindID, "by_recipient": a.Recipient}, clientIP(r))
		helpAnswerWith(db, w, user.ID, id)
	}
}

// WithdrawHelpRequest handles POST /api/v1/help/requests/{id}/withdraw: the
// person a request is for takes it back, or a coordinator does for somebody
// with no account. Everybody on it is taken off and told.
func WithdrawHelpRequest(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		id := r.PathValue("id")
		a, ok := helpAct(db, w, user, id)
		if !ok {
			return
		}
		if !a.mayWithdraw() {
			helpForbidden(w, "Only the person this is for can withdraw it. A coordinator can decline it.")
			return
		}
		var dropped []string
		if !helpWrite(db, w, "withdraw help request "+id, func(tx *sql.Tx) error {
			var err error
			if dropped, err = helpDropHelpers(tx, id); err != nil {
				return err
			}
			return helpTransition(tx, id, []string{"received", "open"}, "withdrawn", helpTransitionBy{By: user.ID})
		}) {
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "help.request_withdraw", "help_request", id,
			map[string]any{"node_id": a.NodeID, "kind_id": a.KindID, "by_recipient": a.Recipient}, clientIP(r))
		notifyHelpRequestUnassigned(db, id, user.ID, dropped, "withdrawn")
		helpAnswerWith(db, w, user.ID, id)
	}
}

// NotDoneHelpRequest handles POST /api/v1/help/requests/{id}/not-done: the
// person a request was for says the help marked given was not done, or a
// coordinator says so for somebody with no account (mayConfirm, the same
// people who may confirm it). The request goes back to open with its
// volunteers on it, none of them having given it, and the coordinators and
// those volunteers are told. It may be said until the request is confirmed,
// by them or by the sweep after helpGivenConfirmAfter.
func NotDoneHelpRequest(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		id := r.PathValue("id")
		a, ok := helpAct(db, w, user, id)
		if !ok {
			return
		}
		if !a.mayConfirm() {
			helpForbidden(w, "Only the person this was for can say it wasn't done, or a coordinator who wasn't one of its volunteers when that person has no account.")
			return
		}
		var helpers []string
		if !helpWrite(db, w, "help request not done "+id, func(tx *sql.Tx) error {
			var err error
			if helpers, err = idsList(tx,
				`SELECT user_id FROM help_request_helpers WHERE request_id = ? AND given_at IS NOT NULL ORDER BY user_id`, id); err != nil {
				return err
			}
			return helpTransition(tx, id, []string{"given"}, "open", helpTransitionBy{By: user.ID})
		}) {
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "help.request_not_done", "help_request", id,
			map[string]any{"node_id": a.NodeID, "kind_id": a.KindID, "by_recipient": a.Recipient}, clientIP(r))
		notifyHelpRequestNotDone(db, id, user.ID, helpers)
		helpAnswerWith(db, w, user.ID, id)
	}
}
