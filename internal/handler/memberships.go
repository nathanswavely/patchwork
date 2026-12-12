package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// JoinNode handles POST /api/v1/nodes/{slug}/join.
func JoinNode(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// A patch that has moved takes no new relationships (docs/adr/090).
		// The old home stays readable and everybody already in it keeps
		// everything they had — this refuses only the two acts that would
		// start a relationship with a room the community has left, and it
		// answers with the address instead of a dead end.
		if moved := nodeMovedTo(db, nodeID); moved != "" {
			writeMovedAway(w, moved)
			return
		}

		// Check if this is a follow request.
		var reqBody struct {
			Role    string `json:"role"`
			Message string `json:"message"`
			// Visible is the join sheet's listing choice
			// (docs/adr/2026-12-07-joining-says-where-you-are-listed.md):
			// the member's own switch (docs/adr/006), set in the act that
			// makes the membership instead of found afterwards. Absent
			// leaves the row as it is, so an older client changes nothing.
			Visible *bool `json:"visible"`
		}
		// The body is optional: with none this is a member join. A body
		// that is there and does not parse is refused. Read as "no body" it
		// turned a follow whose JSON was cut short into a membership.
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil && !errors.Is(err, io.EOF) {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		isFollow := reqBody.Role == "follower"

		// The listing choice belongs to becoming a member. A follow is
		// never listed anywhere, so there is nothing for it to decide.
		listing := reqBody.Visible
		if isFollow {
			listing = nil
		}

		// The join sheet's optional intro message (docs/adr/040). Trimmed
		// and length-checked regardless of path; only ever stored when
		// the join lands as a pending member request — see below.
		joinMessage := strings.TrimSpace(reqBody.Message)
		if len(joinMessage) > 500 {
			http.Error(w, `{"error":"message must be 500 characters or fewer"}`, http.StatusBadRequest)
			return
		}

		// Run membership lookup, policy gates, and mutation inside a single
		// BEGIN IMMEDIATE transaction so a concurrent ban cannot be overwritten
		// back to 'active'.
		tx, err := db.Begin()
		if err != nil {
			http.Error(w, `{"error":"failed to join node"}`, http.StatusInternalServerError)
			return
		}
		defer func() { _ = tx.Rollback() }()

		var vis, membershipPolicy, nodeStatus string
		if err := tx.QueryRow("SELECT visibility, membership_policy, status FROM nodes WHERE id = ?", nodeID).Scan(&vis, &membershipPolicy, &nodeStatus); err != nil {
			if err == sql.ErrNoRows {
				http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
				return
			}
			http.Error(w, `{"error":"failed to join node"}`, http.StatusInternalServerError)
			return
		}

		// Followers can follow any public patch regardless of membership policy.
		if isFollow && vis != "public" {
			http.Error(w, `{"error":"can only follow public patches"}`, http.StatusForbidden)
			return
		}

		// Unclaimed patches only accept followers, not members. Callers are
		// expected to render no member rung here at all (docs/adr/042), so
		// anyone reaching this message is looking at a stale page: it says
		// what the patch is and what would change it, not what the reader
		// could already have done.
		if nodeStatus == "unclaimed" && !isFollow {
			http.Error(w, `{"error":"Patch must be claimed to accept members"}`, http.StatusForbidden)
			return
		}

		// Check for existing membership.
		var existingID, existingStatus, existingRole string
		var existingRequested sql.NullString
		var existingInvited bool
		err = tx.QueryRow("SELECT m.id, m.status, m.role, m.requested_at, "+openInvitation("m")+" FROM memberships m WHERE m.user_id = ? AND m.node_id = ?", user.ID, nodeID).Scan(&existingID, &existingStatus, &existingRole, &existingRequested, &existingInvited)
		if err != nil && err != sql.ErrNoRows {
			http.Error(w, `{"error":"failed to join node"}`, http.StatusInternalServerError)
			return
		}

		// An invited person pressing the ordinary button is accepting
		// (docs/adr/098), from either shape: a follower's invitation sits
		// beside their follow (docs/adr/2026-12-02-an-invitation-sits-
		// beside-a-follow.md), and Become a member is the button their row
		// offers. Checked ahead of the policy gate on purpose: the patch is
		// invite_only precisely when invitations are the door, and refusing
		// the person who was asked in for having been asked in is the bug
		// this route exists to close.
		if err == nil && existingInvited && existingStatus == "invited" && isFollow {
			// Somebody invited without following, following now. The
			// invitation stays and the follow is added beside it, as it is
			// for a request: following is frictionless for anyone, and it
			// no longer overwrites anything. invited_at is kept, falling
			// back to joined_at for a row written before the column, which
			// was the moment of inviting.
			res, uerr := tx.Exec(
				"UPDATE memberships SET role = 'follower', status = 'active', invited_at = COALESCE(invited_at, joined_at), joined_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ? AND status = ?",
				existingID, existingStatus,
			)
			if uerr != nil {
				http.Error(w, `{"error":"failed to follow"}`, http.StatusInternalServerError)
				return
			}
			if n, _ := res.RowsAffected(); n != 1 {
				http.Error(w, `{"error":"failed to follow"}`, http.StatusConflict)
				return
			}
			if cerr := tx.Commit(); cerr != nil {
				http.Error(w, `{"error":"failed to follow"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEvent(db, user.ID, "membership.follow", "membership", existingID, `{"invitation":"open"}`, clientIP(r))
			writeJSONStatus(w, http.StatusCreated, map[string]interface{}{"status": "active", "membership_id": existingID})
			return
		}
		if err == nil && existingInvited && !isFollow {
			visChanged, verr := setJoinVisibilityTx(tx, existingID, listing)
			if verr != nil {
				http.Error(w, `{"error":"failed to accept invitation"}`, http.StatusInternalServerError)
				return
			}
			wasFollower, aerr := acceptInvitedRowTx(tx, existingID, existingStatus)
			if aerr != nil {
				http.Error(w, `{"error":"failed to accept invitation"}`, http.StatusInternalServerError)
				return
			}
			if cerr := tx.Commit(); cerr != nil {
				http.Error(w, `{"error":"failed to accept invitation"}`, http.StatusInternalServerError)
				return
			}
			if visChanged {
				auth.LogAuditEvent(db, user.ID, "membership.visibility", "membership", existingID, `{"at":"join"}`, clientIP(r))
			}
			recordAcceptedInviteSideEffects(db, r, user, existingID, nodeID, wasFollower)
			writeJSONStatus(w, http.StatusCreated, map[string]interface{}{"status": "active", "membership_id": existingID})
			return
		}

		if !isFollow && membershipPolicy == "invite_only" {
			http.Error(w, `{"error":"this node is invite only"}`, http.StatusForbidden)
			return
		}

		if err == nil {
			// Membership row exists.
			if existingStatus == "banned" {
				// Says ban, and until when, because a removal and a ban are
				// two acts now and only a ban closes this door
				// (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
				var until string
				_ = tx.QueryRow("SELECT COALESCE(banned_until,'') FROM memberships WHERE id = ?", existingID).Scan(&until)
				writeJSONError(w, http.StatusForbidden, "You're banned from this patch"+banEndPhrase(until)+".")
				return
			}
			if existingStatus == "active" {
				if isFollow && existingRole == "follower" {
					http.Error(w, `{"error":"already following"}`, http.StatusConflict)
					return
				}
				if isFollow && existingRole != "follower" {
					// Already a member or admin — following is a downgrade, ignore.
					http.Error(w, `{"error":"already a member"}`, http.StatusConflict)
					return
				}
				if !isFollow && existingRole == "follower" && existingRequested.Valid {
					// Already asked, from beside the follow.
					http.Error(w, `{"error":"membership request already pending"}`, http.StatusConflict)
					return
				}
				if !isFollow && existingRole == "follower" && membershipPolicy == "approval_required" {
					// A follower asking. The request sits beside the follow
					// rather than replacing it (docs/adr/2026-12-02-a-request-
					// sits-beside-a-follow.md): the row keeps role='follower'
					// and status='active', so the person goes on following
					// while they wait, and a withdrawal or a rejection only
					// has to clear the request to leave them where they were.
					// joined_at stays the day they followed.
					var storedMessage interface{}
					if joinMessage != "" {
						storedMessage = joinMessage
					}
					visChanged, verr := setJoinVisibilityTx(tx, existingID, listing)
					if verr != nil {
						http.Error(w, `{"error":"failed to request membership"}`, http.StatusInternalServerError)
						return
					}
					res, uerr := tx.Exec(
						"UPDATE memberships SET requested_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), join_message = ? WHERE id = ? AND status = ?",
						storedMessage, existingID, existingStatus,
					)
					if uerr != nil {
						http.Error(w, `{"error":"failed to request membership"}`, http.StatusInternalServerError)
						return
					}
					if n, _ := res.RowsAffected(); n != 1 {
						http.Error(w, `{"error":"failed to request membership"}`, http.StatusConflict)
						return
					}
					if cerr := tx.Commit(); cerr != nil {
						http.Error(w, `{"error":"failed to request membership"}`, http.StatusInternalServerError)
						return
					}
					if visChanged {
						auth.LogAuditEvent(db, user.ID, "membership.visibility", "membership", existingID, `{"at":"join"}`, clientIP(r))
					}
					auth.LogAuditEvent(db, user.ID, "membership.request", "membership", existingID, `{"from":"follower"}`, clientIP(r))

					var nodeSlugN, nodeNameN string
					if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&nodeSlugN, &nodeNameN); err != nil {
						log.Printf("membership request %s: reading patch for notification: %v", existingID, err)
					}
					notify(membershipRequestEvent(nodeID, nodeSlugN, nodeNameN, user, existingID))

					writeJSONStatus(w, http.StatusCreated, map[string]interface{}{"status": "pending", "membership_id": existingID})
					return
				}
				if !isFollow && existingRole == "follower" {
					// Follower upgrading to member on a patch that takes
					// members as they come — this is the "Become Member" flow.
					// An approval_required patch never reaches here: a
					// follower's request is handled above, beside the follow.
					visChanged, verr := setJoinVisibilityTx(tx, existingID, listing)
					if verr != nil {
						http.Error(w, `{"error":"failed to upgrade membership"}`, http.StatusInternalServerError)
						return
					}
					res, uerr := tx.Exec(
						"UPDATE memberships SET role = 'member', status = 'active', join_message = NULL, requested_at = NULL, joined_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ? AND status = ?",
						existingID, existingStatus,
					)
					if uerr != nil {
						http.Error(w, `{"error":"failed to upgrade membership"}`, http.StatusInternalServerError)
						return
					}
					if n, _ := res.RowsAffected(); n != 1 {
						http.Error(w, `{"error":"failed to upgrade membership"}`, http.StatusConflict)
						return
					}
					if cerr := tx.Commit(); cerr != nil {
						http.Error(w, `{"error":"failed to upgrade membership"}`, http.StatusInternalServerError)
						return
					}
					if visChanged {
						auth.LogAuditEvent(db, user.ID, "membership.visibility", "membership", existingID, `{"at":"join"}`, clientIP(r))
					}
					auth.LogAuditEvent(db, user.ID, "membership.join", "membership", existingID, `{"from":"follower"}`, clientIP(r))
					dropPatchTrust(db, user.ID, nodeID)

					var nodeSlugN, nodeNameN string
					if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&nodeSlugN, &nodeNameN); err != nil {
						// The membership is already written, so the join stands and
						// the admins' line goes out without the patch's name.
						log.Printf("join: reading patch %s for the notification: %v", nodeID, err)
					}
					notify(notifications.Event{
						Type:     notifications.MembershipJoined,
						NodeID:   nodeID,
						NodeSlug: nodeSlugN,
						NodeName: nodeNameN,
						ActorID:  user.ID,
						Title:    "New member joined " + nodeNameN,
						Body:     personName(user) + " joined.",
						Link:     weblink.PatchMembers(nodeSlugN),
					})

					writeJSONStatus(w, http.StatusCreated, map[string]interface{}{"status": "active", "membership_id": existingID})
					return
				}
				// Already an active member/admin trying to join again.
				http.Error(w, `{"error":"already a member"}`, http.StatusConflict)
				return
			}
			if existingStatus == "pending" && isFollow {
				// Somebody who asked without following, following now. The
				// request stays where it is and the follow is added beside
				// it: following is frictionless for anyone, and a person
				// waiting on an answer is the last one who should be refused
				// it (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md).
				// requested_at is kept, falling back to joined_at for a row
				// written before the column, which was the moment of asking.
				res, uerr := tx.Exec(
					"UPDATE memberships SET role = 'follower', status = 'active', requested_at = COALESCE(requested_at, joined_at), joined_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ? AND status = ?",
					existingID, existingStatus,
				)
				if uerr != nil {
					http.Error(w, `{"error":"failed to follow"}`, http.StatusInternalServerError)
					return
				}
				if n, _ := res.RowsAffected(); n != 1 {
					http.Error(w, `{"error":"failed to follow"}`, http.StatusConflict)
					return
				}
				if cerr := tx.Commit(); cerr != nil {
					http.Error(w, `{"error":"failed to follow"}`, http.StatusInternalServerError)
					return
				}
				auth.LogAuditEvent(db, user.ID, "membership.follow", "membership", existingID, `{"request":"open"}`, clientIP(r))
				writeJSONStatus(w, http.StatusCreated, map[string]interface{}{"status": "active", "membership_id": existingID})
				return
			}
			if existingStatus == "pending" {
				http.Error(w, `{"error":"membership request already pending"}`, http.StatusConflict)
				return
			}
			if existingStatus != "left" {
				http.Error(w, `{"error":"failed to rejoin node"}`, http.StatusConflict)
				return
			}
			// Status is "left" — reactivate with the requested role.
			newRole := "member"
			newStatus := "active"
			auditAction := "membership.join"
			if isFollow {
				newRole = "follower"
				auditAction = "membership.follow"
			} else if membershipPolicy == "approval_required" {
				newStatus = "pending"
				auditAction = "membership.request"
			}
			// Store the join sheet message only on a pending request (docs/adr/040).
			var storedMessage interface{}
			if newStatus == "pending" && joinMessage != "" {
				storedMessage = joinMessage
			}
			visChanged, verr := setJoinVisibilityTx(tx, existingID, listing)
			if verr != nil {
				http.Error(w, `{"error":"failed to rejoin node"}`, http.StatusInternalServerError)
				return
			}
			// requested_at marks the request, and only a request
			// (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md).
			res, uerr := tx.Exec(
				"UPDATE memberships SET status = ?, role = ?, join_message = ?, requested_at = CASE WHEN ? = 'pending' THEN strftime('%Y-%m-%dT%H:%M:%fZ', 'now') END, joined_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ? AND status = ?",
				newStatus, newRole, storedMessage, newStatus, existingID, existingStatus,
			)
			if uerr != nil {
				http.Error(w, `{"error":"failed to rejoin node"}`, http.StatusInternalServerError)
				return
			}
			if n, _ := res.RowsAffected(); n != 1 {
				http.Error(w, `{"error":"failed to rejoin node"}`, http.StatusConflict)
				return
			}
			if cerr := tx.Commit(); cerr != nil {
				http.Error(w, `{"error":"failed to rejoin node"}`, http.StatusInternalServerError)
				return
			}
			if visChanged {
				auth.LogAuditEvent(db, user.ID, "membership.visibility", "membership", existingID, `{"at":"join"}`, clientIP(r))
			}
			auth.LogAuditEvent(db, user.ID, auditAction, "membership", existingID, "{}", clientIP(r))
			if newStatus == "active" && !isFollow {
				dropPatchTrust(db, user.ID, nodeID)
			}

			// Notify admins about the join/request (not for follows).
			if !isFollow {
				var nodeSlugN, nodeNameN string
				if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&nodeSlugN, &nodeNameN); err != nil {
					// The membership is already written, so the join stands and
					// the admins' line goes out without the patch's name.
					log.Printf("join: reading patch %s for the notification: %v", nodeID, err)
				}
				if newStatus == "active" {
					notify(notifications.Event{
						Type:     notifications.MembershipJoined,
						NodeID:   nodeID,
						NodeSlug: nodeSlugN,
						NodeName: nodeNameN,
						ActorID:  user.ID,
						Title:    "New member joined " + nodeNameN,
						Body:     personName(user) + " joined.",
						Link:     weblink.PatchMembers(nodeSlugN),
					})
				} else if newStatus == "pending" {
					notify(membershipRequestEvent(nodeID, nodeSlugN, nodeNameN, user, existingID))
				}
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			if err := json.NewEncoder(w).Encode(map[string]string{"status": newStatus, "membership_id": existingID}); err != nil {
				log.Printf("join: writing the answer for membership %s: %v", existingID, err)
			}
			return
		}

		// No existing membership — create new one.
		role := "member"
		newStatus := "active"
		auditAction := "membership.join"

		if isFollow {
			role = "follower"
			auditAction = "membership.follow"
		} else if membershipPolicy == "approval_required" {
			newStatus = "pending"
			auditAction = "membership.request"
		}

		// Store the join sheet message only on a pending request (docs/adr/040).
		var storedMessage interface{}
		if newStatus == "pending" && joinMessage != "" {
			storedMessage = joinMessage
		}

		// requested_at marks the request, and only a request
		// (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md).
		id := auth.NewUUIDv7()
		_, err = tx.Exec(
			`INSERT INTO memberships (id, user_id, node_id, role, status, join_message, requested_at, visible)
			 VALUES (?, ?, ?, ?, ?, ?, CASE WHEN ? = 'pending' THEN strftime('%Y-%m-%dT%H:%M:%fZ', 'now') END, ?)`,
			id, user.ID, nodeID, role, newStatus, storedMessage, newStatus, listing == nil || *listing,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to join node"}`, http.StatusInternalServerError)
			return
		}
		if cerr := tx.Commit(); cerr != nil {
			http.Error(w, `{"error":"failed to join node"}`, http.StatusInternalServerError)
			return
		}
		if listing != nil && !*listing {
			auth.LogAuditEvent(db, user.ID, "membership.visibility", "membership", id, `{"at":"join"}`, clientIP(r))
		}

		auth.LogAuditEvent(db, user.ID, auditAction, "membership", id, "{}", clientIP(r))
		if newStatus == "active" && !isFollow {
			dropPatchTrust(db, user.ID, nodeID)
		}

		// Notify admins about member join/request (not for follows).
		if !isFollow {
			var nodeSlugN, nodeNameN string
			if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&nodeSlugN, &nodeNameN); err != nil {
				// The membership is already written, so the join stands and
				// the admins' line goes out without the patch's name.
				log.Printf("join: reading patch %s for the notification: %v", nodeID, err)
			}
			if newStatus == "active" {
				notify(notifications.Event{
					Type:     notifications.MembershipJoined,
					NodeID:   nodeID,
					NodeSlug: nodeSlugN,
					NodeName: nodeNameN,
					ActorID:  user.ID,
					Title:    "New member joined " + nodeNameN,
					Body:     personName(user) + " joined.",
					Link:     weblink.PatchMembers(nodeSlugN),
				})
			} else if newStatus == "pending" {
				notify(membershipRequestEvent(nodeID, nodeSlugN, nodeNameN, user, id))
			}
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if err := json.NewEncoder(w).Encode(map[string]string{"status": newStatus, "membership_id": id}); err != nil {
			log.Printf("join: writing the answer for membership %s: %v", id, err)
		}
	}
}

// setJoinVisibility writes the join sheet's listing choice onto a row that
// already exists, and is called before the write that makes the membership:
// hidden first, then joined, so a failure between the two leaves a hidden
// row that is not a membership rather than a membership the person asked not
// to have listed. nil leaves the row alone. Audited like the switch in
// Settings, and only when the value moves.
func setJoinVisibilityTx(tx *sql.Tx, memID string, visible *bool) (bool, error) {
	if visible == nil {
		return false, nil
	}
	res, err := tx.Exec("UPDATE memberships SET visible = ? WHERE id = ? AND visible != ?", *visible, memID, *visible)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func setJoinVisibility(db *database.DB, r *http.Request, user *model.User, memID string, visible *bool) error {
	if visible == nil {
		return nil
	}
	res, err := db.Exec("UPDATE memberships SET visible = ? WHERE id = ? AND visible != ?", *visible, memID, *visible)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		auth.LogAuditEvent(db, user.ID, "membership.visibility", "membership", memID, `{"at":"join"}`, clientIP(r))
	}
	return nil
}

// openRequest is the one test for an unanswered membership request, given
// the alias of a memberships row (docs/adr/2026-12-02-a-request-sits-beside-
// a-follow.md). A request has two shapes because it sits beside whatever
// standing the person already has: somebody with none is status='pending'
// (docs/adr/088), and a follower keeps their active follower row and carries
// the request in requested_at. The status is checked in both arms, so a stale
// requested_at on a row that has since left or been banned never reads as a
// request, and a pending row written before the column still does.
func openRequest(alias string) string {
	return "(" + alias + ".status = 'pending' OR (" + alias + ".status = 'active' AND " + alias + ".requested_at IS NOT NULL))"
}

// endRequestSQL closes a request on row ?, whichever shape it had: a
// requester with no standing is left with none, and a follower stays a
// follower. Shared by withdrawal and rejection, which end a request the
// same way and differ only in who decided.
const endRequestSQL = `UPDATE memberships SET
	status = CASE WHEN status = 'pending' THEN 'left' ELSE status END,
	requested_at = NULL, join_message = NULL
	WHERE id = ?`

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

// activeRoomRole is the caller's role in the patch's room, "admin" or
// "member", and "" for anyone outside it: a follower, a pending or banned
// row, no row at all. A read that fails is an error and not "outside", so a
// member is never handed the public view of their own patch by a fault.
func activeRoomRole(db *database.DB, userID, nodeID string) (string, error) {
	var role string
	err := db.QueryRow(
		"SELECT role FROM memberships WHERE user_id = ? AND node_id = ? AND status = 'active' AND role IN ('member','admin')",
		userID, nodeID,
	).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return role, err
}

// ListMembers handles GET /api/v1/nodes/{slug}/members.
func ListMembers(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		after, limit := parsePaginationParams(r)

		// Default to active members only. Allow ?status=pending for node admins.
		statusFilter := r.URL.Query().Get("status")
		if statusFilter == "" {
			statusFilter = "active"
		}

		// viewerOf: this whole handler is a read, and an admin previewing
		// their patch as a visitor gets the roster a visitor gets
		// (see view_as_visitor.go).
		user := viewerOf(r)

		// The patch's own admins hold every management verb here, and the
		// one surface that is theirs alone: who has been invited and has not
		// answered (docs/adr/098). Not an instance admin with no role in the
		// patch — the room rule of docs/adr/081.
		patchAdmin := user != nil && userHasNodeRole(db, user.ID, nodeID, "admin")

		// Only allow pending/banned status filter for node admins or site
		// admins. Anything else — 'invited', 'left', a typo — lists as
		// active: an invited row is served under its own key below, to the
		// patch's admins only, and never as a page of members wearing the
		// role they would have.
		switch statusFilter {
		case "pending", "banned":
			if user == nil || (!user.ActsAsInstanceAdmin() && !patchAdmin) {
				// Non-admins just see active members.
				statusFilter = "active"
			}
		default:
			statusFilter = "active"
		}

		// Which category this listing is about (docs/adr/117). "/members"
		// means the membership: admins and members, the same two roles
		// member_count counts and CONTEXT.md defines. A follower is a
		// different relationship, not a quieter member, so followers are
		// asked for by name.
		//
		// This used to be no filter at all, so an insider's listing mixed
		// followers into a page headed by a count that excluded them: the
		// roster said 2 and the count said 1. Patch Settings then rendered
		// every row it got with a role dropdown, which is how a follower
		// could be handed admin without ever passing through membership.
		roleFilter := r.URL.Query().Get("role")
		switch roleFilter {
		case "follower", "member", "admin":
			// An exact role, as asked for.
		default:
			// The membership. Unknown values land here rather than 400ing,
			// matching how statusFilter treats a typo: a listing is a read,
			// and the safe reading of a word we do not know is the narrower
			// one.
			roleFilter = ""
		}

		// The patch's admins and members see the full list, including hidden
		// memberships and followers. Everyone else gets the public view:
		// visible member/admin rows only — hidden memberships and follower
		// relationships are never public (docs/adr/006).
		insider := false
		if user != nil {
			if user.ActsAsInstanceAdmin() {
				insider = true
			} else {
				role, err := activeRoomRole(db, user.ID, nodeID)
				if err != nil {
					http.Error(w, `{"error":"failed to list members"}`, http.StatusInternalServerError)
					return
				}
				insider = role != ""
			}
		}

		// Who this patch publishes (docs/adr/095). Read for every viewer,
		// because the payload carries it either way: an endpoint that just
		// returned an empty array would leave the client unable to tell "no
		// members yet" from "this patch does not publish its list", and
		// those two want opposite copy.
		publicList := "nobody"
		if err := db.QueryRow("SELECT public_member_list FROM nodes WHERE id = ?", nodeID).Scan(&publicList); err != nil {
			if err == sql.ErrNoRows {
				http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
				return
			}
			http.Error(w, `{"error":"failed to list members"}`, http.StatusInternalServerError)
			return
		}

		// The roster gate, as a SQL clause, applied to outsiders only. The
		// states are a ladder (nodes.go, publicMemberListStates), so each is
		// one more conjunct rather than a different query. "nobody" is
		// written as a false clause instead of an early return so that the
		// counts below still run: the patch's size stays public at every
		// setting, because the quilt sizes its tile by member count and a
		// control claiming to hide the number would be contradicted by the
		// front page (docs/adr/095 decision 3).
		rosterClause := ""
		if !insider {
			switch publicList {
			case "admins":
				rosterClause = " AND m.role = 'admin'"
			case "nobody":
				rosterClause = " AND 0"
			}
		}

		// The pending queue is admin-only reachable (see the statusFilter gate
		// above), so join_message rides along only there — it never appears on
		// the active/public listing (docs/adr/040).
		includeMessage := statusFilter == "pending"

		// Contact items are shown to the people in the room: the patch's own
		// active admins and members, and nobody else (docs/adr/083). That is
		// narrower than `insider` — an instance admin with no role here
		// curates the quilt but was not who the person chose to be reachable
		// by. Only items shared into *this* patch appear, and only on the
		// active listing.
		inRoom := false
		if user != nil && statusFilter == "active" {
			role, err := activeRoomRole(db, user.ID, nodeID)
			if err != nil {
				http.Error(w, `{"error":"failed to list members"}`, http.StatusInternalServerError)
				return
			}
			inRoom = role != ""
		}

		// Two facts about the room that no page of it can answer, both about
		// the offer to share (the insight is #231's, against the pre-083
		// card). Whether the viewer already shares something here is a fact
		// about their own row, which may sit on page 4; whether anyone here
		// shares is a fact about the whole room. Derived from the loaded
		// array, each really meant "…among the twenty who happened to load",
		// so a member far down the list was never offered anything.
		//
		// Simpler under docs/adr/083 than it was under the card: there is no
		// emptiness test, because an item cannot be empty — a blank value is
		// refused at write, and deleting is how an item goes away. The second
		// query re-checks the owner's membership for the same reason
		// sharedContactItemsForNode does, so the sentence cannot promise a
		// card the listing will not show.
		viewerShares := false
		anyContact := false
		if inRoom {
			if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM contact_item_shares s
				JOIN contact_items ci ON ci.id = s.item_id
				WHERE s.node_id = ? AND ci.user_id = ?)`, nodeID, user.ID).Scan(&viewerShares); err != nil {
				http.Error(w, `{"error":"failed to list members"}`, http.StatusInternalServerError)
				return
			}
			if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM contact_item_shares s
				JOIN contact_items ci ON ci.id = s.item_id
				JOIN memberships om ON om.user_id = ci.user_id AND om.node_id = s.node_id
					AND om.status = 'active' AND om.role IN ('member','admin')
				WHERE s.node_id = ?
				  AND NOT EXISTS (SELECT 1 FROM blocked_people b
				                   WHERE b.blocker_id = ci.user_id AND b.blocked_id = ?))`, nodeID, user.ID).Scan(&anyContact); err != nil {
				http.Error(w, `{"error":"failed to list members"}`, http.StatusInternalServerError)
				return
			}
		}

		// display_name is the name the person goes by here (patchNameExpr);
		// patch_name says whether that is a name they set for this patch, so
		// a client can tell the two apart without a second read
		// (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md).
		cols := "m.id, m.user_id, m.node_id, m.role, m.status, m.joined_at, u.username, " +
			patchNameExpr("u", "m.node_id") + ", u.avatar_url, COALESCE(m.patch_name,''), COALESCE(m.title_label,''), m.declines_title"
		if includeMessage {
			cols += ", m.join_message"
		}
		// A ban's end, on the admin-only banned listing, so the page can say
		// when it lifts (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
		listingBans := statusFilter == "banned"
		if listingBans {
			cols += ", COALESCE(m.banned_until,'')"
		}
		query := `SELECT ` + cols + `
			FROM memberships m JOIN users u ON m.user_id = u.id
			WHERE m.node_id = ?`
		args := []interface{}{nodeID}
		if statusFilter == "pending" {
			// The queue is every open request, whichever shape it has: a
			// follower asking keeps role='follower' on an active row
			// (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md), so
			// neither the status nor the role alone finds them. The role
			// filter is a membership-listing idea and does not apply here.
			query += " AND " + openRequest("m")
		} else {
			query += " AND m.status = ?"
			args = append(args, statusFilter)
			if roleFilter != "" {
				query += " AND m.role = ?"
				args = append(args, roleFilter)
			} else if !listingBans {
				// A banned follower is banned too, and the banned listing is
				// where an admin lifts it, so it lists every role.
				query += " AND m.role IN ('member','admin')"
			}
		}
		if !insider {
			query += " AND m.visible = 1 AND m.role IN ('member','admin')" + rosterClause
		}
		// Inside the roster gate above, so a search can only find somebody
		// this viewer's listing would already hand over: a hidden member is
		// not discoverable by typing their name (docs/adr/006). The counts
		// below stay the patch's size and ignore it.
		if search := searchParam(r); search != "" {
			// The name a reader sees and the one a member may know them by:
			// the patch name, the account's name and the username.
			query += " AND (u.username LIKE ?" + likeEscape + " OR u.display_name LIKE ?" + likeEscape +
				" OR m.patch_name LIKE ?" + likeEscape + ")"
			p := containsPattern(search)
			args = append(args, p, p, p)
		}

		if after != "" {
			query += " AND m.id > ?"
			args = append(args, after)
		}
		query += " ORDER BY m.id ASC LIMIT ?"
		args = append(args, limit+1)

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to list members"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		type memberResponse struct {
			ID          string `json:"id"`
			UserID      string `json:"user_id"`
			NodeID      string `json:"node_id"`
			Role        string `json:"role"`
			Status      string `json:"status"`
			JoinedAt    string `json:"joined_at"`
			Username    string `json:"username"`
			DisplayName string `json:"display_name"`
			AvatarURL   string `json:"avatar_url"`
			// PatchName is the name this member set for this patch, empty
			// when they go by their account's. DisplayName already carries
			// whichever applies.
			PatchName string `json:"patch_name"`
			// Title is a label this patch's admins gave the member
			// ("Treasurer"). Display only: it grants nothing and nothing
			// reads it to decide anything (titles.go).
			Title string `json:"title"`
			// TitleDeclined says the member removed a title and has not
			// allowed another, so giving one would be refused. Sent to the
			// patch's own admins only: it is why their control is off, and
			// nobody else's to know.
			TitleDeclined bool `json:"title_declined,omitempty"`
			// JoinMessage is the join sheet's intro note. Present only on the
			// admin-only pending listing (docs/adr/040).
			JoinMessage string `json:"join_message,omitempty"`
			// When a ban lifts, on the banned listing; empty for a ban with
			// no end. InterimProposalID names the removal vote holding them
			// out, when an admin banned them while it runs.
			BannedUntil       string `json:"banned_until,omitempty"`
			InterimProposalID string `json:"interim_proposal_id,omitempty"`
			// Contact is the items this member shares into this patch, for a
			// viewer who is an active admin or member of it (docs/adr/083).
			// Attached after the page loads, in one batched query.
			Contact []model.ContactItem `json:"contact,omitempty"`
		}
		viewerRunsPatch := user != nil && userHasNodeRole(db, user.ID, nodeID, "admin")
		var members []memberResponse
		for rows.Next() {
			var m memberResponse
			dest := []interface{}{&m.ID, &m.UserID, &m.NodeID, &m.Role, &m.Status, &m.JoinedAt, &m.Username, &m.DisplayName, &m.AvatarURL, &m.PatchName, &m.Title, &m.TitleDeclined}
			var jm sql.NullString
			if includeMessage {
				dest = append(dest, &jm)
			}
			if listingBans {
				dest = append(dest, &m.BannedUntil)
			}
			if err := rows.Scan(dest...); err != nil {
				continue
			}
			if jm.Valid {
				m.JoinMessage = jm.String
			}
			if listingBans {
				m.InterimProposalID = openInterimBan(db, nodeID, m.UserID)
			}
			if !viewerRunsPatch {
				m.TitleDeclined = false
			}
			members = append(members, m)
		}

		var nextCursor string
		if len(members) > limit {
			nextCursor = members[limit-1].ID
			members = members[:limit]
		}
		if members == nil {
			members = []memberResponse{}
		}

		// Contact items ride along for a viewer in the room (docs/adr/083),
		// attached after the page is trimmed so the lookahead row nobody sees
		// is never asked about.
		if inRoom && len(members) > 0 {
			ids := make([]string, 0, len(members))
			for _, m := range members {
				ids = append(ids, m.UserID)
			}
			byUser := sharedContactItemsForNode(db, nodeID, user.ID, ids)
			for i := range members {
				if items := byUser[members[i].UserID]; len(items) > 0 {
					members[i].Contact = items
				}
			}
		}

		// Totals for the header: how many people this patch holds, counted
		// exactly as GetNode and the tree endpoint count them — every active
		// member/admin row and every active follower row, under no visibility
		// gate at all. Deliberately *not* "how many rows this viewer's listing
		// would hand over", which is what these used to be and what made the
		// profile head say 40 Members over a members page saying 37.
		//
		// The listing and the count answer different questions, so one gate
		// cannot serve both. A count names nobody: docs/adr/006 gives a member
		// a say over being *listed*, and docs/adr/095 decision 3 already
		// settled that the patch's own roster gate hides who and never how
		// many — the quilt sizes a tile by member count, so a number the front
		// page publishes is not withheld by a second page declining to state
		// it. `m.visible` is the weaker of the two gates and cannot reach
		// further than the stronger one: counting under it would make a
		// patch's published size a function of its members' private choices,
		// and would have the quilt redraw itself per viewer.
		//
		// The cost, recorded rather than hidden: on a small patch a count of
		// five over a list of two says two people are not listed. That
		// inference came off the profile head regardless — it has always
		// stated the ungated number directly above this page — so gating here
		// concealed nothing and only made the two numbers fight. A patch that
		// cannot afford the inference sets public_member_list to nobody, where
		// no row is published and there is nothing to subtract from.
		//
		// Followers are counted apart from members and admins and never summed
		// with them (CONTEXT.md). Status still follows the listing, so the
		// admin-only pending queue counts pending rows: there the question
		// really is how long the queue this viewer is working through is.
		countQuery := `SELECT
				COALESCE(SUM(CASE WHEN m.role IN ('member','admin') THEN 1 ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN m.role = 'follower' THEN 1 ELSE 0 END), 0)
			FROM memberships m
			WHERE m.node_id = ? AND m.status = ?`
		var memberTotal, followerTotal int
		if statusFilter == "pending" {
			// Every request is a request to be a member, so the queue's
			// length is member_count and follower_count is nought, as it was
			// when a request was always a role='member' row. A follower
			// asking is counted once, here, and not as a follower: the
			// Dashboard reads this number as "requests waiting on you".
			countQuery = `SELECT COUNT(*) FROM memberships m WHERE m.node_id = ? AND ` + openRequest("m")
			if err := db.QueryRow(countQuery, nodeID).Scan(&memberTotal); err != nil {
				http.Error(w, `{"error":"failed to list members"}`, http.StatusInternalServerError)
				return
			}
		} else if err := db.QueryRow(countQuery, nodeID, statusFilter).Scan(&memberTotal, &followerTotal); err != nil {
			http.Error(w, `{"error":"failed to list members"}`, http.StatusInternalServerError)
			return
		}

		payload := map[string]interface{}{
			"items":          members,
			"next_cursor":    nextCursor,
			"member_count":   memberTotal,
			"follower_count": followerTotal,
			// What this patch publishes, so the page can tell an empty list
			// from a withheld one (docs/adr/095). Sent to every viewer: the
			// admin who sets it is looking at the very room it governs.
			"public_member_list": publicList,
		}
		// Only for a viewer in the room: outside it there is no offer to
		// make, and whether anyone here is reachable is not an outsider's
		// fact to learn.
		if inRoom {
			payload["viewer_shares_contact"] = viewerShares
			payload["any_contact_shared"] = anyContact
		}
		// Outstanding invitations, for the patch's own admins and nobody
		// else (docs/adr/098). A separate key rather than rows in `items`:
		// an invited person is not a member, and nothing that counts or
		// pages members should have to know the difference.
		if patchAdmin {
			payload["invited"] = invitedPeople(db, nodeID)
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(payload); err != nil {
			log.Printf("members: writing the list for patch %s: %v", nodeID, err)
		}
	}
}

// ListMyMemberships handles GET /api/v1/me/nodes.
func ListMyMemberships(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		after, limit := parsePaginationParams(r)

		// contact_items_shared is how many of the caller's own items this
		// patch can read (docs/adr/083). It answers the question this page
		// exists for — what does each patch know about me — without a request
		// per row.
		query := `SELECT m.id, m.user_id, m.node_id, m.role, m.status, m.visible, m.share_contact, m.joined_at, COALESCE(m.patch_name,''), COALESCE(m.title_label,''), m.declines_title,
			` + openRequest("m") + `, m.requested_at,
			n.name, n.slug, n.description, n.visibility, n.membership_policy, n.status,
			(SELECT COUNT(*) FROM contact_item_shares s
				JOIN contact_items ci ON ci.id = s.item_id
				WHERE s.node_id = m.node_id AND ci.user_id = m.user_id)
			FROM memberships m JOIN nodes n ON m.node_id = n.id
			WHERE m.user_id = ? AND m.status IN ('active', 'pending') AND n.status IN ('active','unclaimed')`
		// Not 'invited' (docs/adr/098). Every client counts this list as
		// "my patches", and an invitation is not one; the caller's open
		// invitations are GET /users/me/invitations, read by name.
		args := []interface{}{user.ID}

		// ?status=archived asks the opposite question: which patches am I
		// responsible for that nobody can open.
		//
		// A printmaker archived a duplicate of her press by accident and
		// found out a year later by reading her personal export, because
		// every slug route refuses an archived patch (docs/adr/034) and no
		// list she could reach named one. She was its admin; the product's
		// answer to her was "Patch not found".
		//
		// Its own parameter rather than extra rows in the default list,
		// because every client treats this endpoint as "patches I can open"
		// — the membership store derives the role the whole app gates on
		// from it, and an admin row for a patch that 404s would draw doors
		// all over a patch nobody can reach.
		//
		// Admin rows only. Being carried along on a patch somebody else
		// archived is not a thing to answer for, and restore is an instance
		// admin's act in either case.
		if r.URL.Query().Get("status") == "archived" {
			query = strings.Replace(query,
				"AND m.status IN ('active', 'pending') AND n.status IN ('active','unclaimed')",
				"AND m.status = 'active' AND m.role = 'admin' AND n.status = 'archived' AND n.removed_at IS NULL", 1)
		}

		// ?role=admin,member asks for active standing in those roles only,
		// for a caller that needs a subset (the event form's "patches I can
		// post to") rather than every relationship filtered on the client.
		// Active only, because a pending row's role is what it would become.
		// An unknown role is a 400 rather than a silently empty list.
		if roleParam := r.URL.Query().Get("role"); roleParam != "" {
			var roles []string
			for _, role := range strings.Split(roleParam, ",") {
				role = strings.TrimSpace(role)
				if role != "admin" && role != "member" && role != "follower" {
					http.Error(w, `{"error":"role must be admin, member or follower"}`, http.StatusBadRequest)
					return
				}
				roles = append(roles, role)
			}
			query += " AND m.status = 'active' AND m.role IN (?" + strings.Repeat(",?", len(roles)-1) + ")"
			for _, role := range roles {
				args = append(args, role)
			}
		}

		if after != "" {
			query += " AND m.id > ?"
			args = append(args, after)
		}
		query += " ORDER BY m.id ASC LIMIT ?"
		args = append(args, limit+1)

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to list memberships"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		type membershipResponse struct {
			ID     string `json:"id"`
			UserID string `json:"user_id"`
			NodeID string `json:"node_id"`
			// Omitted for a row that holds no standing (docs/adr/088). A
			// pending request is stored on the membership row and carries
			// role='member' — always, since you cannot request admin and
			// following never goes through pending — so the column says
			// what the row would become, not what it is. Sending it made
			// this endpoint assert a membership that GetNode, the member
			// list, the member count and userHasNodeRole all deny, and
			// every client then had to defend itself against its own
			// server. Absent is the honest answer, and a loud one: a
			// caller reading it gets undefined rather than a wrong role.
			Role   string `json:"role,omitempty"`
			Status string `json:"status"`
			// Requested says this person has an unanswered request to join.
			// Not derivable from status since a follower's request sits on
			// their active follower row
			// (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md): such a
			// row is status 'active', role 'follower', requested true.
			Requested bool `json:"requested"`
			// RequestedAt is when they asked, set only while Requested.
			// joined_at cannot say it for a follower: theirs is the day
			// they followed.
			RequestedAt  string `json:"requested_at,omitempty"`
			Visible      bool   `json:"visible"`
			ShareContact bool   `json:"share_contact"`
			JoinedAt     string `json:"joined_at"`
			// PatchName is the name the caller goes by in this patch, empty
			// when it is their account's.
			PatchName string `json:"patch_name"`
			// Title is the label this patch's admins gave the caller, which
			// the caller may remove (titles.go).
			Title string `json:"title"`
			// TitleDeclined: the caller removed a title here and has not
			// allowed another (allow_title on their membership turns it off).
			TitleDeclined    bool   `json:"title_declined"`
			NodeName         string `json:"node_name"`
			NodeSlug         string `json:"node_slug"`
			NodeDescription  string `json:"node_description"`
			NodeVisibility   string `json:"node_visibility"`
			MembershipPolicy string `json:"membership_policy"`
			// The patch's own status, because whether a member rung exists
			// at all depends on it: an unclaimed patch takes followers only
			// (JoinNode), and a caller who can't see that draws a door that
			// 403s (docs/adr/042).
			NodeStatus string `json:"node_status"`
			// ContactItemsShared counts this caller's items the patch can
			// read. Only ever about the caller's own card.
			ContactItemsShared int `json:"contact_items_shared"`
		}
		var memberships []membershipResponse
		for rows.Next() {
			var m membershipResponse
			var requestedAt sql.NullString
			if err := rows.Scan(&m.ID, &m.UserID, &m.NodeID, &m.Role, &m.Status, &m.Visible, &m.ShareContact, &m.JoinedAt, &m.PatchName, &m.Title, &m.TitleDeclined,
				&m.Requested, &requestedAt, &m.NodeName, &m.NodeSlug, &m.NodeDescription, &m.NodeVisibility, &m.MembershipPolicy,
				&m.NodeStatus, &m.ContactItemsShared); err != nil {
				continue
			}
			// Standing is stated once, here, the way GetNode states it:
			// only an active row has a role.
			if m.Status != "active" {
				m.Role = ""
			}
			if m.Requested {
				// A pending row older than the column falls back to
				// joined_at, which was written at the moment of asking.
				m.RequestedAt = m.JoinedAt
				if requestedAt.Valid {
					m.RequestedAt = requestedAt.String
				}
			}
			memberships = append(memberships, m)
		}

		var nextCursor string
		if len(memberships) > limit {
			nextCursor = memberships[limit-1].ID
			memberships = memberships[:limit]
		}
		if memberships == nil {
			memberships = []membershipResponse{}
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"items":       memberships,
			"next_cursor": nextCursor,
		}); err != nil {
			log.Printf("my patches: writing the list for user %s: %v", user.ID, err)
		}
	}
}

// personName is how a notification names the person who did something: their
// display name, or their username where they have none. The text is stored on
// the row, as "Kofi Mensah voted approve" already is.
// membershipRequestEvent is the admins' line about one pending request,
// tied to the membership it asks about so that answering the request takes
// the line down (notifications.ClearMembershipRequest, F-045).
func membershipRequestEvent(nodeID, slug, name string, requester *model.User, membershipID string) notifications.Event {
	return notifications.Event{
		Type:         notifications.MembershipRequest,
		NodeID:       nodeID,
		NodeSlug:     slug,
		NodeName:     name,
		ActorID:      requester.ID,
		Title:        "Membership request for " + name,
		Body:         personName(requester) + " asked to join.",
		Link:         weblink.PatchJoinRequests(slug),
		MembershipID: membershipID,
	}
}

func personName(u *model.User) string {
	if u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Username
}

// notifyRoleChanged tells a person their role here was changed by hand (F-041).
//
// Every other membership transition already told the person it happened to:
// approval, a ban, an invitation, and the inactivity sweep's own promotions.
// A role set from the members page told nobody, so three people became admins
// of a co-op without a word, and one spent a whole sitting trying to find out
// what an admin is while already being one. A promotion therefore says what
// the role lets them do, which is the one thing the page they land on does not.
//
// An instance admin putting somebody back on an empty council is not named:
// the instance's admin roster is not published (docs/adr/023), and the person
// needs to know why it happened rather than who did it.
func notifyRoleChanged(db *database.DB, nodeID, slug string, actor *model.User, targetUserID, oldRole, newRole string, restoringEmptyCouncil bool) {
	if oldRole == newRole || actor.ID == targetUserID {
		return
	}
	var name string
	if err := db.QueryRow("SELECT name FROM nodes WHERE id = ?", nodeID).Scan(&name); err != nil {
		return
	}
	who := personNameIn(db, actor, nodeID)
	var title, body string
	switch {
	case newRole == "admin" && restoringEmptyCouncil:
		title = "You are now an admin of " + name
		body = "This patch had no admins, so an instance admin put you back. Admins can change this patch's settings and manage its members."
	case newRole == "admin":
		title = "You are now an admin of " + name
		body = who + " made you an admin. Admins can change this patch's settings and manage its members."
	case oldRole == "admin":
		title = "You are no longer an admin of " + name
		body = who + " changed your role to " + newRole + "."
	default:
		title = "Your role in " + name + " changed"
		body = who + " changed your role from " + oldRole + " to " + newRole + "."
	}
	notify(notifications.Event{
		Type: notifications.MembershipRoleChanged, NodeID: nodeID, NodeSlug: slug, NodeName: name,
		ActorID:  actor.ID,
		TargetID: targetUserID,
		Title:    title,
		Body:     body,
		Link:     weblink.Patch(slug),
	})
}
