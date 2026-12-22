package handler

import (
	"database/sql"
	"encoding/json"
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

// Membership invitations (docs/adr/098).
//
// An invite-only patch had no door: JoinNode refuses on invite_only, and
// instance invite links (docs/adr/001) create accounts without admitting
// anyone to a patch. An admin now invites by username and the person
// accepts — consent stays with the person, which is why there is no
// add-member route and why UpdateMember cannot approve an invited row.
//
// 'invited' is not membership anywhere. It is outside the ladder the way a
// pending request is (docs/adr/088): no role, no thread, absent from every
// count, listing, audience and electorate. Every membership query pins
// status = 'active', so an invited row is invisible to all of them; the two
// surfaces that do show it — the admin's Invited list and the invitee's own
// Accept/Decline control — read it by name.
//
// A follower can be invited too, and the invitation sits beside the follow
// rather than replacing it (docs/adr/2026-12-02-an-invitation-sits-beside-a-
// follow.md), the way a request does: the row stays role='follower',
// status='active', and invited_at carries the invitation. So an invitation
// has two shapes, and every reader asks openInvitation rather than testing
// status = 'invited'. A follower holding one is still only a follower: the
// invitation adds nothing to any count, listing, audience or electorate,
// because none of them reads invited_at.
//
// Every admin-side route checks the room the way the noticeboard does
// (docs/adr/081): an active admin of this patch, never a follower, never an
// instance admin holding no role here — a 404, because who has been asked
// into a room is not an outsider's to learn.

// openInvitation is the one test for an unanswered invitation, given the
// alias of a memberships row. Somebody with no standing is status='invited'
// (docs/adr/098); a follower keeps their active follower row and carries the
// invitation in invited_at. The role is checked because a follower is the
// only standing an invitation can sit beside: a member or admin has nothing
// to be asked into, so a stale invited_at on their row never reads as one.
// The status is checked in both arms for the reason openRequest checks it.
func openInvitation(alias string) string {
	return "(" + alias + ".status = 'invited' OR (" + alias + ".status = 'active' AND " + alias + ".role = 'follower' AND " + alias + ".invited_at IS NOT NULL))"
}

// endInvitation closes an invitation on row memID, whichever shape it had,
// without making anybody a member. An invitation to somebody with no
// standing is deleted, as docs/adr/098 has it: an invitation nobody took is
// not a record of anything. A follower's row stays a follow and loses only
// the invitation. Shared by decline and rescind, which differ only in who
// decided.
func endInvitation(db *database.DB, memID string) error {
	if _, err := db.Exec("DELETE FROM memberships WHERE id = ? AND status = 'invited'", memID); err != nil {
		return err
	}
	_, err := db.Exec("UPDATE memberships SET invited_at = NULL, invited_by = NULL WHERE id = ? AND status = 'active'", memID)
	return err
}

// invitedPerson is one row of the admin's Invited list.
type invitedPerson struct {
	ID          string `json:"id"`
	UserID      string `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	AvatarURL   string `json:"avatar_url"`
	// InvitedAt is the moment the invitation was made: invited_at, or
	// joined_at on a row written before that column, which was set at the
	// moment of inviting. Not joined_at alone, because a follower's is the
	// day they followed.
	InvitedAt string `json:"invited_at"`
	// Following says the invitation sits beside a follow
	// (docs/adr/2026-12-02-an-invitation-sits-beside-a-follow.md), so
	// rescinding it leaves them following rather than leaving them nothing.
	Following bool `json:"following"`
	// InvitedBy names the admin who made the invitation (F-044): who asked
	// is the first thing the invitee wants to know, and an admin reading the
	// list wants to know whether a colleague already did. Blank on an
	// invitation made before the column existed.
	InvitedBy invitationInviter `json:"invited_by"`
}

// invitedPeople lists the outstanding invitations on a patch, oldest first.
// Callers have already established the viewer is an active admin of it.
func invitedPeople(db *database.DB, nodeID string) []invitedPerson {
	rows, err := db.Query(`SELECT m.id, m.user_id, `+usernameExpr("u")+`, `+displayNameExpr("u")+`,
			COALESCE(u.avatar_url, ''), COALESCE(m.invited_at, m.joined_at), m.status = 'active',
			COALESCE(m.invited_by, ''), `+usernameExpr("iu")+`, `+patchNameExpr("iu", "m.node_id")+`
		FROM memberships m JOIN users u ON u.id = m.user_id LEFT JOIN users iu ON iu.id = m.invited_by
		WHERE m.node_id = ? AND `+openInvitation("m")+`
		ORDER BY COALESCE(m.invited_at, m.joined_at) ASC, m.id ASC`, nodeID)
	if err != nil {
		return []invitedPerson{}
	}
	defer rows.Close()
	out := []invitedPerson{}
	for rows.Next() {
		var p invitedPerson
		if err := rows.Scan(&p.ID, &p.UserID, &p.Username, &p.DisplayName, &p.AvatarURL, &p.InvitedAt, &p.Following, &p.InvitedBy.ID, &p.InvitedBy.Username, &p.InvitedBy.DisplayName); err != nil {
			continue
		}
		out = append(out, p)
	}
	return out
}

// invitationRoom resolves the slug and checks the caller is an active admin
// of the patch. One 404 for every failure, the noticeboard's rule.
func invitationRoom(db *database.DB, w http.ResponseWriter, user *model.User, slug string) (string, bool) {
	nodeID := NodeIDFromSlug(db, slug)
	if nodeID == "" || user == nil || !userHasNodeRole(db, user.ID, nodeID, "admin") {
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		return "", false
	}
	return nodeID, true
}

// InviteMember handles POST /api/v1/nodes/{slug}/invitations.
func InviteMember(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := invitationRoom(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}

		// A patch that has moved starts no new relationships (docs/adr/090),
		// and an invitation is the admin's side of starting one.
		if moved := nodeMovedTo(db, nodeID); moved != "" {
			writeMovedAway(w, moved)
			return
		}

		var req struct {
			Username string `json:"username"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		// People paste handles with the @ on; the column stores it without.
		username := strings.TrimPrefix(strings.TrimSpace(req.Username), "@")
		if username == "" {
			http.Error(w, `{"error":"username is required"}`, http.StatusBadRequest)
			return
		}

		var targetID string
		err := db.QueryRow(
			"SELECT id FROM users WHERE username = ? AND suspended_at IS NULL AND deleted_at IS NULL",
			username,
		).Scan(&targetID)
		if err != nil {
			http.Error(w, `{"error":"no account with that username"}`, http.StatusNotFound)
			return
		}

		var nodeSlug, nodeName string
		if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&nodeSlug, &nodeName); err != nil {
			log.Printf("invitations: read node %s: %v", nodeID, err)
		}

		// One row per person per patch, so what an invitation does depends
		// on what is already there. A 'left' row is re-invited and a
		// follower's row takes the invitation beside the follow; every other
		// state is a relationship or a decision this route must not quietly
		// overwrite.
		var memID, status, role string
		var asked, invited bool
		err = db.QueryRow(
			"SELECT m.id, m.status, m.role, "+openRequest("m")+", "+openInvitation("m")+" FROM memberships m WHERE m.user_id = ? AND m.node_id = ?",
			targetID, nodeID,
		).Scan(&memID, &status, &role, &asked, &invited)
		switch {
		case err == nil && asked:
			// They asked first, with or without a follow beside the request
			// (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md). The
			// answer is Approve, in the pending queue, not an invitation
			// crossing their request in the post.
			http.Error(w, `{"error":"they have already asked to join: approve their request instead"}`, http.StatusConflict)
			return
		case err == nil && invited:
			http.Error(w, `{"error":"already invited"}`, http.StatusConflict)
			return
		case err == nil && status == "active" && role == "follower":
			// A follower, asked in. docs/adr/117 sends an admin here instead
			// of promoting them, so this is the case the route most needs to
			// take. The invitation sits beside the follow
			// (docs/adr/2026-12-02-an-invitation-sits-beside-a-follow.md):
			// they go on following while they decide, declining leaves them
			// following, and joined_at stays the day they followed.
			_, err = db.Exec(
				"UPDATE memberships SET invited_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), invited_by = ? WHERE id = ?",
				user.ID, memID,
			)
		case err == nil && status == "active":
			http.Error(w, `{"error":"already in this patch"}`, http.StatusConflict)
			return
		case err == nil && status == "banned":
			// An invitation is not a quiet un-ban. Reinstating is a
			// decision and is logged as one (UpdateMember).
			http.Error(w, `{"error":"removed from this patch: reinstate them first"}`, http.StatusConflict)
			return
		case err == nil:
			// 'left': re-invite on the same row. join_message goes, as it
			// does everywhere a request ends — whatever they wrote was for a
			// request this invitation is not.
			_, err = db.Exec(
				"UPDATE memberships SET role = 'member', status = 'invited', invited_by = ?, join_message = NULL, requested_at = NULL, invited_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), joined_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?",
				user.ID, memID,
			)
		default:
			memID = auth.NewUUIDv7()
			_, err = db.Exec(
				"INSERT INTO memberships (id, user_id, node_id, role, status, invited_by, invited_at) VALUES (?, ?, ?, 'member', 'invited', ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))",
				memID, targetID, nodeID, user.ID,
			)
		}
		if err != nil {
			http.Error(w, `{"error":"failed to invite"}`, http.StatusInternalServerError)
			return
		}

		audit := map[string]any{"target_user_id": targetID}
		if status == "active" {
			audit["from"] = "follower"
		}
		auth.LogAuditEventJSON(db, user.ID, "membership.invite", "membership", memID, audit, clientIP(r))

		notify(notifications.Event{
			Type:     notifications.MembershipInvited,
			NodeID:   nodeID,
			NodeSlug: nodeSlug,
			NodeName: nodeName,
			ActorID:  user.ID,
			TargetID: targetID,
			Title:    "You're invited to join " + nodeName,
			Body:     personNameIn(db, user, nodeID) + " invited you.",
			Link:     weblink.Patch(nodeSlug),
		})

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "invited", "membership_id": memID, "user_id": targetID}); err != nil {
			log.Printf("invitations: encode invite response: %v", err)
		}
	}
}

// acceptInvitedRow turns the caller's own invited row into an active
// membership: the one write that makes a member out of an invitation, shared
// by AcceptInvitation and by JoinNode, so a person pressing the ordinary
// button is not refused for having been asked first. Callers have already
// established that memID is the caller's row and that it holds an open
// invitation, in either shape. A follower accepting gets today as joined_at,
// the day they became a member, as a follower approved or joining an open
// patch does.
func acceptInvitedRowTx(tx *sql.Tx, memID, expectedStatus string) (bool, error) {
	var wasFollower bool
	if err := tx.QueryRow("SELECT status = 'active' FROM memberships WHERE id = ? AND status = ?", memID, expectedStatus).Scan(&wasFollower); err != nil {
		return false, err
	}
	res, err := tx.Exec(
		"UPDATE memberships SET status = 'active', role = 'member', join_message = NULL, requested_at = NULL, invited_by = NULL, invited_at = NULL, joined_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ? AND status = ? AND "+openInvitation("memberships"),
		memID, expectedStatus,
	)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return false, err
	} else if n != 1 {
		return false, sql.ErrNoRows
	}
	return wasFollower, nil
}

func recordAcceptedInviteSideEffects(db *database.DB, r *http.Request, user *model.User, memID, nodeID string, wasFollower bool) {
	detail := "{}"
	if wasFollower {
		detail = `{"from":"follower"}`
	}
	auth.LogAuditEvent(db, user.ID, "membership.accept_invite", "membership", memID, detail, clientIP(r))
	// A membership replaces the patch's grant (patch_trust.go).
	dropPatchTrust(db, user.ID, nodeID)

	// The admins hear what they hear for any other join: the person is in.
	var nodeSlug, nodeName string
	if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&nodeSlug, &nodeName); err != nil {
		log.Printf("invitations: read node %s: %v", nodeID, err)
	}
	notify(notifications.Event{
		Type:     notifications.MembershipJoined,
		NodeID:   nodeID,
		NodeSlug: nodeSlug,
		NodeName: nodeName,
		ActorID:  user.ID,
		Title:    "New member joined " + nodeName,
		Body:     personName(user) + " joined, accepting an invitation.",
		Link:     weblink.PatchMembers(nodeSlug),
	})
}

func acceptInvitedRow(db *database.DB, r *http.Request, user *model.User, memID, nodeID string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var currentStatus string
	if err := tx.QueryRow("SELECT status FROM memberships WHERE id = ? AND "+openInvitation("memberships"), memID).Scan(&currentStatus); err != nil {
		return err
	}
	wasFollower, err := acceptInvitedRowTx(tx, memID, currentStatus)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	recordAcceptedInviteSideEffects(db, r, user, memID, nodeID, wasFollower)
	return nil
}

// ownInvitation finds the caller's invited row on a patch. Scoped to the
// caller: there is no admin path through accept or decline, because the
// answer is the invitee's to give.
func ownInvitation(db *database.DB, w http.ResponseWriter, user *model.User, slug string) (memID, nodeID string, ok bool) {
	nodeID = NodeIDFromSlug(db, slug)
	if nodeID == "" {
		http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
		return "", "", false
	}
	err := db.QueryRow(
		"SELECT m.id FROM memberships m WHERE m.user_id = ? AND m.node_id = ? AND "+openInvitation("m"),
		user.ID, nodeID,
	).Scan(&memID)
	if err != nil {
		http.Error(w, `{"error":"no invitation to answer"}`, http.StatusBadRequest)
		return "", "", false
	}
	return memID, nodeID, true
}

// AcceptInvitation handles POST /api/v1/nodes/{slug}/invitations/accept.
func AcceptInvitation(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		memID, nodeID, ok := ownInvitation(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}
		// Accepting is joining, and a patch that has moved takes no joins
		// (docs/adr/090) — the invitation may predate the move.
		if moved := nodeMovedTo(db, nodeID); moved != "" {
			writeMovedAway(w, moved)
			return
		}
		if err := acceptInvitedRow(db, r, user, memID, nodeID); err != nil {
			http.Error(w, `{"error":"failed to accept invitation"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "active", "membership_id": memID}); err != nil {
			log.Printf("invitations: encode accept response: %v", err)
		}
	}
}

// DeclineInvitation handles POST /api/v1/nodes/{slug}/invitations/decline.
//
// The invitation is removed rather than marked: an invitation nobody took is
// not a record of anything. A declined person was never in the patch, so
// unlike leaving there is no departure to keep, and unlike withdrawing there
// is no request of theirs to close — the audit row is the whole trace. A
// follower who declines is still a follower: the invitation sat beside the
// follow and only the invitation goes, so the row stays (endInvitation).
// Nobody is notified; the admin's Invited list simply gets shorter.
func DeclineInvitation(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		memID, _, ok := ownInvitation(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}
		if err := endInvitation(db, memID); err != nil {
			http.Error(w, `{"error":"failed to decline invitation"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEvent(db, user.ID, "membership.decline_invite", "membership", memID, "{}", clientIP(r))
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "declined"}); err != nil {
			log.Printf("invitations: encode decline response: %v", err)
		}
	}
}

// RescindInvitation handles DELETE /api/v1/nodes/{slug}/invitations/{userId}.
// An admin takes back an invitation nobody has answered. Ended like a
// decline, for the same reason, and a follower rescinded is still following;
// refused for any row that holds no open invitation, so it can never become
// a quieter way to remove a member or a follower.
func RescindInvitation(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := invitationRoom(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}
		targetID := r.PathValue("userId")
		var memID string
		err := db.QueryRow(
			"SELECT m.id FROM memberships m WHERE m.user_id = ? AND m.node_id = ? AND "+openInvitation("m"),
			targetID, nodeID,
		).Scan(&memID)
		if err != nil {
			http.Error(w, `{"error":"no invitation to rescind"}`, http.StatusNotFound)
			return
		}
		if err := endInvitation(db, memID); err != nil {
			http.Error(w, `{"error":"failed to rescind invitation"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "membership.rescind_invite", "membership", memID,
			map[string]any{"target_user_id": targetID}, clientIP(r))
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "rescinded"}); err != nil {
			log.Printf("invitations: encode rescind response: %v", err)
		}
	}
}

// ListMyInvitations handles GET /api/v1/users/me/invitations: the patches
// the caller has been asked into and has not answered.
//
// Its own endpoint rather than rows on GET /me/nodes, because that list is
// what every client surface counts as "my patches" — the onboarding redirect,
// the event form's host picker, the unlock panel — and an invitation is not
// one. Serving it there would have made every consumer defend itself
// against its own server again (docs/adr/088). The relationship row reads
// this by name to offer Accept and Decline.
func ListMyInvitations(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		rows, err := db.Query(`SELECT m.id, m.node_id, n.slug, n.name, COALESCE(m.invited_at, m.joined_at), m.status = 'active',
				COALESCE(m.invited_by, ''), `+usernameExpr("iu")+`, `+patchNameExpr("iu", "m.node_id")+`
			FROM memberships m JOIN nodes n ON n.id = m.node_id LEFT JOIN users iu ON iu.id = m.invited_by
			WHERE m.user_id = ? AND `+openInvitation("m")+`
			  AND n.status = 'active' AND n.removed_at IS NULL
			ORDER BY m.id ASC`, user.ID)
		if err != nil {
			http.Error(w, `{"error":"failed to list invitations"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		type invitation struct {
			ID       string `json:"id"`
			NodeID   string `json:"node_id"`
			NodeSlug string `json:"node_slug"`
			NodeName string `json:"node_name"`
			// Status is always 'invited'; sent so a client reading this
			// beside me/nodes can tell the two kinds of row apart by the
			// same field. It names the item, an invitation, and not the
			// row: a follower's invitation sits on their active follower
			// row, which me/nodes serves as a follow
			// (docs/adr/2026-12-02-an-invitation-sits-beside-a-follow.md).
			Status    string `json:"status"`
			InvitedAt string `json:"invited_at"`
			// Following says the invitation sits beside a follow, so
			// declining leaves the person following.
			Following bool              `json:"following"`
			InvitedBy invitationInviter `json:"invited_by"`
		}
		items := []invitation{}
		for rows.Next() {
			var it invitation
			if err := rows.Scan(&it.ID, &it.NodeID, &it.NodeSlug, &it.NodeName, &it.InvitedAt, &it.Following, &it.InvitedBy.ID, &it.InvitedBy.Username, &it.InvitedBy.DisplayName); err != nil {
				continue
			}
			it.Status = "invited"
			items = append(items, it)
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{"items": items}); err != nil {
			log.Printf("invitations: encode list response: %v", err)
		}
	}
}

// invitationInviter is the admin who made an invitation, as both of its
// readers show it: a name, and a handle to link when there is one. All three
// fields are blank for an invitation older than memberships.invited_by, and
// the username is blank for a tombstone (usernameExpr).
type invitationInviter struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}
