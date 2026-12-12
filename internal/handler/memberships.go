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
