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
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// UpdateMember handles PATCH /api/v1/nodes/{slug}/members/{userId}.
func UpdateMember(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")
		targetUserID := r.PathValue("userId")

		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// Check that the caller has admin role on the node, or is a site admin.
		if user.Role != "admin" && !userHasNodeRole(db, user.ID, nodeID, "admin") {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}
		// Asked now, before anything below can make the caller an admin of
		// this patch: restoring an empty council may seat the instance admin
		// themselves, and the record should say who let them in.
		without := actingWithoutRole(db, user, nodeID)

		// Look up the target membership.
		var memID, currentRole, currentStatus string
		var hasRequest bool
		err := db.QueryRow(
			"SELECT m.id, m.role, m.status, "+openRequest("m")+" FROM memberships m WHERE m.user_id = ? AND m.node_id = ?",
			targetUserID, nodeID,
		).Scan(&memID, &currentRole, &currentStatus, &hasRequest)
		if err != nil {
			http.Error(w, `{"error":"membership not found"}`, http.StatusNotFound)
			return
		}

		var req struct {
			Role   *string `json:"role"`
			Status *string `json:"status"`
			// When a ban ends: a date, or empty for a ban with no end
			// (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
			BannedUntil string `json:"banned_until"`
			// Clearing the name a member goes by here: only ever "", because
			// an admin resets a name and never gives one
			// (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md).
			PatchName *string `json:"patch_name"`
			// A display-only label ("Treasurer"); "" clears it (titles.go).
			Title *string `json:"title"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		// How a member is shown, apart from whether they belong. Its own
		// request: mixed with a role or status change it would be two acts
		// under one audit line.
		if req.PatchName != nil || req.Title != nil {
			if req.Role != nil || req.Status != nil || (req.PatchName != nil && req.Title != nil) {
				http.Error(w, `{"error":"change how a member is shown in a request of its own"}`, http.StatusBadRequest)
				return
			}
			if req.Title != nil {
				setMemberTitle(db, w, r, user, nodeID, targetUserID, memID, currentRole, currentStatus, *req.Title)
				return
			}
			resetMemberPatchName(db, w, r, user, nodeID, targetUserID, memID, *req.PatchName)
			return
		}

		// Handle status changes (approve/reject/ban/reinstate).
		if req.Status != nil {
			switch *req.Status {
			case "active":
				// Approve a request, from either shape
				// (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md).
				// A follower approved becomes a member on the same row; their
				// joined_at moves to today, as it does when a follower joins
				// an open patch, because it is the day they became a member.
				// A pending row keeps the joined_at it was written with, the
				// moment it asked, as it always has.
				if !hasRequest {
					http.Error(w, `{"error":"can only approve pending members"}`, http.StatusBadRequest)
					return
				}
				_, err = db.Exec(`UPDATE memberships SET
					joined_at = CASE WHEN status = 'active' THEN strftime('%Y-%m-%dT%H:%M:%fZ', 'now') ELSE joined_at END,
					role = 'member', status = 'active', requested_at = NULL, join_message = NULL
					WHERE id = ?`, memID)
				if err != nil {
					http.Error(w, `{"error":"failed to approve member"}`, http.StatusInternalServerError)
					return
				}
				auth.LogAuditEventJSON(db, user.ID, "membership.approve", "membership", memID,
					reachDetail(map[string]any{"target_user_id": targetUserID}, without), clientIP(r))
				// Answered, so no admin's bell should go on asking (F-045).
				notifications.ClearMembershipRequest(db, memID)
				// A membership replaces the patch's grant (patch_trust.go).
				dropPatchTrust(db, targetUserID, nodeID)

				// Notify the approved user.
				var nodeSlugN, nodeNameN string
				if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&nodeSlugN, &nodeNameN); err != nil {
					log.Printf("update member: read patch %s for notification: %v", nodeID, err)
				}
				notify(notifications.Event{
					Type:     notifications.MembershipApproved,
					NodeID:   nodeID,
					NodeSlug: nodeSlugN,
					NodeName: nodeNameN,
					ActorID:  user.ID,
					TargetID: targetUserID,
					Title:    "Your membership in " + nodeNameN + " was approved",
					Link:     weblink.Patch(nodeSlugN),
				})

			case "banned", "removed":
				// Removing and banning are two acts
				// (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
				// A removal ends a membership and leaves the door as open as
				// it is for anyone; a ban closes every door, following
				// included, until it ends. Both are an admin's direct act only
				// where the patch has no vote to hold them in: an admin-decides
				// patch, a patch that decides elsewhere, or a follower, whom
				// only a ban can reach.
				banning := *req.Status == "banned"
				if !userHasNodeRole(db, user.ID, nodeID, "admin") {
					// No instance-admin bypass here. An instance admin with
					// no role in this patch acts on a person quilt-wide
					// (account suspension) and on a patch through the
					// report queue, never inside the patch's own membership.
					http.Error(w, `{"error":"only an admin of this patch can remove or ban its members"}`, http.StatusForbidden)
					return
				}
				if targetUserID == user.ID {
					http.Error(w, `{"error":"you can't remove yourself; leave the patch instead"}`, http.StatusBadRequest)
					return
				}
				var until interface{}
				if banning {
					u, msg := parseBanUntil(req.BannedUntil)
					if msg != "" {
						writeJSONError(w, http.StatusBadRequest, msg)
						return
					}
					if u != "" {
						until = u
					}
				} else if req.BannedUntil != "" {
					http.Error(w, `{"error":"banned_until belongs to a ban"}`, http.StatusBadRequest)
					return
				}

				tx, err := db.Begin()
				if err != nil {
					http.Error(w, `{"error":"failed to remove member"}`, http.StatusInternalServerError)
					return
				}
				if err := tx.QueryRow(
					"SELECT m.role, m.status, "+openRequest("m")+" FROM memberships m WHERE m.id = ?",
					memID,
				).Scan(&currentRole, &currentStatus, &hasRequest); err != nil {
					_ = tx.Rollback()
					if err == sql.ErrNoRows {
						http.Error(w, `{"error":"membership not found"}`, http.StatusNotFound)
						return
					}
					http.Error(w, `{"error":"failed to remove member"}`, http.StatusInternalServerError)
					return
				}
				if currentStatus != "active" {
					_ = tx.Rollback()
					http.Error(w, `{"error":"can only remove or ban somebody active in this patch"}`, http.StatusBadRequest)
					return
				}
				if !banning && currentRole == "follower" {
					_ = tx.Rollback()
					http.Error(w, `{"error":"a follower can follow again at once, so a follower can only be banned"}`, http.StatusBadRequest)
					return
				}
				if currentRole != "follower" && removalByVote(db, nodeID) {
					_ = tx.Rollback()
					http.Error(w, `{"error":"`+removalByVoteDenial+`"}`, http.StatusConflict)
					return
				}
				// Cannot remove the last admin.
				wasAdmin := currentRole == "admin"
				if wasAdmin {
					var adminCount int
					if err := tx.QueryRow("SELECT COUNT(*) FROM memberships WHERE node_id = ? AND role = 'admin' AND status = 'active'", nodeID).Scan(&adminCount); err != nil {
						_ = tx.Rollback()
						http.Error(w, `{"error":"failed to remove member"}`, http.StatusInternalServerError)
						return
					}
					if adminCount <= 1 {
						_ = tx.Rollback()
						http.Error(w, `{"error":"cannot remove the last admin"}`, http.StatusConflict)
						return
					}
				}
				var helpWithdrawn []helpWithdrawal
				if banning {
					helpWithdrawn, err = banMembershipTx(tx, nodeID, targetUserID, until)
				} else {
					err = removeMembershipTx(tx, nodeID, targetUserID)
				}
				if err != nil {
					_ = tx.Rollback()
					if err == sql.ErrNoRows {
						http.Error(w, `{"error":"can only remove or ban somebody active in this patch"}`, http.StatusBadRequest)
						return
					}
					http.Error(w, `{"error":"failed to remove member"}`, http.StatusInternalServerError)
					return
				}
				if err := tx.Commit(); err != nil {
					http.Error(w, `{"error":"failed to remove member"}`, http.StatusInternalServerError)
					return
				}
				DropContactSharesFor(db, targetUserID, nodeID)
				if banning {
					dropPatchTrust(db, targetUserID, nodeID)
					notifyHelpRequestsWithdrawn(db, helpWithdrawn)
				}
				if wasAdmin {
					reason := "removed"
					if banning {
						reason = "banned"
					}
					vacateSeatsOf(db, user.ID, nodeID, targetUserID, reason)
				}
				if hasRequest {
					notifications.ClearMembershipRequest(db, memID)
				}
				if banning {
					auth.LogAuditEventJSON(db, user.ID, "membership.ban", "membership", memID,
						map[string]any{"node_id": nodeID, "target_user_id": targetUserID, "banned_until": until}, clientIP(r))
					notifyBanned(db, nodeID, user.ID, targetUserID, "A patch admin banned you.", until)
				} else {
					auth.LogAuditEventJSON(db, user.ID, "membership.remove", "membership", memID,
						map[string]any{"node_id": nodeID, "target_user_id": targetUserID}, clientIP(r))
					notifyRemoved(db, nodeID, user.ID, targetUserID, "A patch admin removed you.")
				}

			case "left":
				// Reject a request OR reinstate a banned member. A follower
				// whose request is turned down stays a follower: the answer
				// was about the request, not the follow
				// (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md).
				if hasRequest {
					_, err = db.Exec(endRequestSQL, memID)
					if err != nil {
						http.Error(w, `{"error":"failed to reject member"}`, http.StatusInternalServerError)
						return
					}
					auth.LogAuditEventJSON(db, user.ID, "membership.reject", "membership", memID,
						reachDetail(map[string]any{"target_user_id": targetUserID}, without), clientIP(r))
					notifications.ClearMembershipRequest(db, memID)
				} else if currentStatus == "banned" {
					// Lifting a ban is the safe direction, so it stays an
					// admin's act on every template. A ban an admin placed
					// while a removal vote runs lifts back to the standing it
					// interrupted, as the vote failing would; any other ban
					// lifts to 'left', and the person comes back through the
					// ordinary door.
					liftTo := "left"
					if openInterimBan(db, nodeID, targetUserID) != "" {
						liftTo = "active"
					}
					_, err = db.Exec("UPDATE memberships SET status = ?, banned_until = NULL WHERE id = ?", liftTo, memID)
					if err != nil {
						http.Error(w, `{"error":"failed to reinstate member"}`, http.StatusInternalServerError)
						return
					}
					auth.LogAuditEventJSON(db, user.ID, "membership.reinstate", "membership", memID,
						reachDetail(map[string]any{"node_id": nodeID, "target_user_id": targetUserID}, without), clientIP(r))

					var reinstateSlug, reinstateName string
					if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&reinstateSlug, &reinstateName); err != nil {
						log.Printf("update member: read patch %s for notification: %v", nodeID, err)
					}
					notify(notifications.Event{
						Type:     notifications.MembershipReinstated,
						NodeID:   nodeID,
						NodeSlug: reinstateSlug,
						NodeName: reinstateName,
						ActorID:  user.ID,
						TargetID: targetUserID,
						Title:    "You have been reinstated in " + reinstateName,
						Body:     "You can now rejoin this community.",
						Link:     weblink.Patch(reinstateSlug),
					})
				} else {
					http.Error(w, `{"error":"can only reject pending or reinstate banned members"}`, http.StatusBadRequest)
					return
				}

			default:
				http.Error(w, `{"error":"invalid status value"}`, http.StatusBadRequest)
				return
			}
		}

		// Handle role changes.
		if req.Role != nil {
			newRole := *req.Role
			if newRole != "member" && newRole != "follower" && newRole != "admin" {
				http.Error(w, `{"error":"invalid role value"}`, http.StatusBadRequest)
				return
			}

			tx, err := db.Begin()
			if err != nil {
				http.Error(w, `{"error":"failed to update role"}`, http.StatusInternalServerError)
				return
			}

			// Re-read the row inside the transaction (also picking up any
			// status/role transition made by req.Status above).
			if err := tx.QueryRow("SELECT role, status FROM memberships WHERE id = ?", memID).Scan(&currentRole, &currentStatus); err != nil {
				_ = tx.Rollback()
				if err == sql.ErrNoRows {
					http.Error(w, `{"error":"membership not found"}`, http.StatusNotFound)
					return
				}
				http.Error(w, `{"error":"failed to update role"}`, http.StatusInternalServerError)
				return
			}

			// An invited row has no role to change (docs/adr/098): the
			// person has not said yes, and a role set here would be what
			// they became the moment they did — admin, without anyone
			// having asked them into that.
			if currentStatus == "invited" {
				_ = tx.Rollback()
				http.Error(w, `{"error":"they have not accepted the invitation yet"}`, http.StatusBadRequest)
				return
			}
			// Non-active rows (left, banned, pending) have no active standing
			// whose role can be changed.
			if currentStatus != "active" {
				_ = tx.Rollback()
				http.Error(w, `{"error":"not a member"}`, http.StatusBadRequest)
				return
			}

			// A follower is not promoted; a follower joins (docs/adr/117).
			if currentRole == "follower" && newRole != "follower" {
				_ = tx.Rollback()
				http.Error(w, `{"error":"they follow this patch: invite them to join, or let them become a member themselves"}`, http.StatusConflict)
				return
			}

			var nodeAdmins int
			if err := tx.QueryRow("SELECT COUNT(*) FROM memberships WHERE node_id = ? AND role = 'admin' AND status = 'active'", nodeID).Scan(&nodeAdmins); err != nil {
				_ = tx.Rollback()
				http.Error(w, `{"error":"failed to update role"}`, http.StatusInternalServerError)
				return
			}

			// Cannot demote the last admin.
			if currentRole == "admin" && newRole != "admin" && nodeAdmins <= 1 {
				_ = tx.Rollback()
				http.Error(w, `{"error":"cannot demote the last admin"}`, http.StatusConflict)
				return
			}

			restoringEmptyCouncil := nodeAdmins == 0 && newRole == "admin"

			// Where admins are chosen elsewhere, Patchwork does not make them
			// (docs/adr/052). The record of that decision is what promotes,
			// so a hand-made admin here would be a change with no decision
			// behind it — and the next attestation would undo it anyway.
			if !restoringEmptyCouncil && newRole == "admin" && currentRole != "admin" && leadershipDecidedElsewhere(db, nodeID) {
				_ = tx.Rollback()
				http.Error(w, `{"error":"this patch chooses its admins elsewhere: record that decision instead"}`, http.StatusConflict)
				return
			}

			// On a meritocratic patch the community ratifies admins, so an
			// admin cannot simply make one (docs/adr/051).
			if !restoringEmptyCouncil && newRole == "admin" && currentRole != "admin" && leadershipModelQ(tx, nodeID) == "meritocratic" {
				_ = tx.Rollback()
				http.Error(w, `{"error":"this patch ratifies admins by proposal: nominate them instead"}`, http.StatusConflict)
				return
			}

			// On an elected patch the dropdown does not make an admin either
			// (docs/adr/100).
			if !restoringEmptyCouncil && newRole == "admin" && currentRole != "admin" && leadershipModelQ(tx, nodeID) == "elected" {
				_ = tx.Rollback()
				http.Error(w, `{"error":"`+electedPromotionDenial(db, nodeID)+`"}`, http.StatusConflict)
				return
			}

			res, err := tx.Exec("UPDATE memberships SET role = ?, "+roleSinceNow+" WHERE id = ? AND status = 'active'", newRole, memID)
			if err != nil {
				_ = tx.Rollback()
				http.Error(w, `{"error":"failed to update role"}`, http.StatusInternalServerError)
				return
			}
			if n, _ := res.RowsAffected(); n != 1 {
				_ = tx.Rollback()
				http.Error(w, `{"error":"not a member"}`, http.StatusBadRequest)
				return
			}
			if err := tx.Commit(); err != nil {
				http.Error(w, `{"error":"failed to update role"}`, http.StatusInternalServerError)
				return
			}

			// A follower has no room to share into, so a demotion drops
			// this patch's shares (docs/adr/083). Promotion never adds any:
			// there is no standing rule for it to satisfy.
			if newRole == "follower" && currentRole != "follower" {
				DropContactSharesFor(db, targetUserID, nodeID)
			}
			// An admin who stops being one stops holding a seat. A chair
			// held by a member is one no nomination can fill and no
			// election contests as vacant.
			if currentRole == "admin" && newRole != "admin" {
				vacateSeatsOf(db, user.ID, nodeID, targetUserID, "demoted")
			}

			// On an elected patch every admin sits in a chair the record can
			// name (docs/adr/100), so a restoration puts them in one where a
			// chair is free. The chair keeps its own term end — the clock
			// belongs to the seat (docs/adr/051), and a repair is the last
			// act that should hand out a fresh mandate.
			if restoringEmptyCouncil {
				if seatID := vacantSeat(db, nodeID); seatID != "" {
					if _, err := db.Exec("UPDATE seats SET holder_id = ? WHERE id = ?", targetUserID, seatID); err != nil {
						log.Printf("update member: seat %s for %s: %v", seatID, targetUserID, err)
					} else {
						auth.LogAuditEventJSON(db, user.ID, "seat.filled", "seat", seatID,
							reachDetail(map[string]any{"node_id": nodeID, "holder_id": targetUserID, "reason": "council_empty"}, without), clientIP(r))
					}
				}
			}

			roleChangePayload := map[string]any{
				"target_user_id": targetUserID,
				"old_role":       currentRole,
				"new_role":       newRole,
			}
			if restoringEmptyCouncil {
				roleChangePayload["reason"] = "council_empty"
			}
			auth.LogAuditEventJSON(db, user.ID, "membership.role_change", "membership", memID,
				reachDetail(roleChangePayload, without), clientIP(r))
			notifyRoleChanged(db, nodeID, slug, user, targetUserID, currentRole, newRole, restoringEmptyCouncil)
		}

		// Return the updated membership.
		var updatedRole, updatedStatus, joinedAt string
		if err := db.QueryRow("SELECT role, status, joined_at FROM memberships WHERE id = ?", memID).Scan(&updatedRole, &updatedStatus, &joinedAt); err != nil {
			log.Printf("update member: read back %s: %v", memID, err)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"id":        memID,
			"user_id":   targetUserID,
			"node_id":   nodeID,
			"role":      updatedRole,
			"status":    updatedStatus,
			"joined_at": joinedAt,
		})
	}
}
