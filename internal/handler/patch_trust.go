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

// The trusted-contributor grant an active patch gives
// (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md).
//
// Trust is given by whoever would otherwise review. On an unclaimed patch
// that is an instance admin (trust.go). On an active patch it is that patch's
// own admins, and this file is their half: the gate, the three routes, and
// the two things that end a grant without anybody revoking it.
//
// What it opens is narrow on purpose (decision 2): the holder posts their own
// events directly, makes them repeat, and edits or ends what they made. All
// of it public (decision 3). Feeds, CSV upload and the link handshake stay
// with the patch's admins, who exist here as they do not on an unclaimed
// patch.

// userTrustedByPatch reports whether an active patch's own admins have given
// this person the grant.
//
// It asks for `source = 'patch'` and never reads the quilt-wide flag
// (decision 4). The claim transaction already deletes every instance-granted
// row, so a row on an active patch is patch-granted by construction; the
// condition is stated anyway, because the rule that an instance admin's grant
// does not reach a calendar that has owners (docs/adr/115) belongs where it
// is enforced and not in an invariant three files away.
func userTrustedByPatch(db *database.DB, user *model.User, nodeID string) bool {
	if user == nil || nodeID == "" {
		return false
	}
	var count int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM node_trusted_contributors ntc
		 JOIN nodes n ON n.id = ntc.node_id
		 WHERE ntc.user_id = ? AND ntc.node_id = ? AND ntc.source = 'patch'
		   AND n.status = 'active' AND n.removed_at IS NULL`,
		user.ID, nodeID,
	).Scan(&count); err != nil {
		return false
	}
	return count > 0
}

// viewerTrustedOn is what `viewer_trusted` answers: whether the grant that
// applies to a patch in this state reaches this person. Each state has
// exactly one granter, so each asks exactly one question.
func viewerTrustedOn(db *database.DB, user *model.User, nodeID, nodeStatus string) bool {
	switch nodeStatus {
	case "unclaimed":
		return userTrustedOn(db, user, nodeID)
	case "active":
		return userTrustedByPatch(db, user, nodeID)
	}
	return false
}

// postsOnPatchGrant reports whether the patch's grant is the whole of what
// lets this person write to an active patch's calendar. It is what the
// public-only rule (decision 3) is asked of: a member or admin who somehow
// also held a row would be writing on their role.
//
// It makes no exception for an instance admin. One who holds a patch's grant
// and no role there is that patch's trusted contributor, and acts as one:
// standing the patch gave is what docs/adr/115 prefers to the instance role,
// and a carve-out here would be one more reach for issue #286 to remove.
func postsOnPatchGrant(db *database.DB, user *model.User, nodeID string) bool {
	if user == nil {
		return false
	}
	return userTrustedByPatch(db, user, nodeID) && !userHasNodeRole(db, user.ID, nodeID, "member", "admin")
}

// trustedEventIsPublicMessage is the refusal for a tier other than public
// from somebody posting on the patch's grant.
const trustedEventIsPublicMessage = "a trusted contributor's events are public; the patch's admins choose who else an event is for"

// dropPatchTrust ends a patch-given grant without anybody revoking it
// (decision 7). Two things do that. A membership replaces it: one fact says
// what a person may do on a calendar, and for a member that fact is the
// membership, so a row left behind would quietly come back to life the day
// they left. And a ban closes every door.
//
// It is called from each path that makes an active member (JoinNode's three,
// an accepted invitation, an approved request) and from banMembership.
// Promotions are not on that list: they start from a member, whose row is
// already gone.
func dropPatchTrust(db *database.DB, userID, nodeID string) {
	if _, err := db.Exec(
		`DELETE FROM node_trusted_contributors WHERE user_id = ? AND node_id = ? AND source = 'patch'`,
		userID, nodeID,
	); err != nil {
		// The membership or the ban has already landed and is not undone
		// for this. Said loudly, because a row left behind is a grant that
		// outlives the thing that replaced it.
		log.Printf("patch trust: clearing the grant for user %s on node %s: %v", userID, nodeID, err)
	}
}

// patchTrustOutcome is what became of an attempt to give the grant.
type patchTrustOutcome string

const (
	patchTrustGranted patchTrustOutcome = "granted"
	patchTrustHeld    patchTrustOutcome = "already_trusted"
	patchTrustMember  patchTrustOutcome = "already_member"
	patchTrustBanned  patchTrustOutcome = "banned"
	patchTrustNobody  patchTrustOutcome = "no_such_person"
)

// givePatchTrust writes the grant, audits it and tells the person. The
// caller has established that `granter` is an admin of this active patch.
//
// It refuses nobody loudly. The review card offers the grant beside Approve,
// and an approval must not fail because the suggester joined the patch while
// their event waited; the outcome says what happened and each caller decides
// whether that is an error.
func givePatchTrust(db *database.DB, granter *model.User, nodeID, targetID, ip string) patchTrustOutcome {
	if targetID == "" || targetID == model.SystemUserID || !userExistsUndeleted(db, targetID) {
		return patchTrustNobody
	}
	var status, role string
	err := db.QueryRow(
		`SELECT status, role FROM memberships WHERE user_id = ? AND node_id = ?`, targetID, nodeID,
	).Scan(&status, &role)
	if err != nil && err != sql.ErrNoRows {
		return patchTrustNobody
	}
	if status == "banned" {
		return patchTrustBanned
	}
	if status == "active" && (role == "member" || role == "admin") {
		return patchTrustMember
	}

	res, err := db.Exec(
		`INSERT OR IGNORE INTO node_trusted_contributors (user_id, node_id, granted_by, granted_at, source)
		 VALUES (?, ?, ?, ?, 'patch')`,
		targetID, nodeID, granter.ID, trustNow(),
	)
	if err != nil {
		return patchTrustNobody
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return patchTrustHeld
	}

	auth.LogAuditEventJSON(db, granter.ID, "node.trust_granted", "node", nodeID,
		map[string]any{"target_user_id": targetID}, ip)

	slug, name := nodeSlugName(db, nodeID)
	notify(notifications.Event{
		Type:     notifications.PatchTrustGranted,
		NodeID:   nodeID,
		NodeSlug: slug,
		NodeName: name,
		ActorID:  granter.ID,
		TargetID: targetID,
		EntityID: nodeID,
		Title:    "You can post events to " + name + " without review",
		Link:     weblink.Patch(slug),
	})
	return patchTrustGranted
}

// patchTrustRoom resolves the patch and answers whether the caller may give
// and take back its grant: an active admin of that patch, and nobody else.
//
// Not an instance admin holding no role there (docs/adr/115). Giving the
// grant decides who writes to a calendar that has owners, which is the reach
// that record is taking away, so it is not added here to be removed later.
//
// A 403 and not the noticeboard's 404: that a patch has trusted contributors
// is not a secret worth hiding, and the refusal hides a control, not a room.
func patchTrustRoom(w http.ResponseWriter, r *http.Request, db *database.DB) (user *model.User, nodeID string, ok bool) {
	user = middleware.UserFromContext(r.Context())
	var status string
	err := db.QueryRow(
		`SELECT id, status FROM nodes WHERE slug = ? AND status IN ('active','unclaimed') AND removed_at IS NULL`,
		r.PathValue("slug"),
	).Scan(&nodeID, &status)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "node not found")
		return nil, "", false
	}
	if user == nil || !userHasNodeRole(db, user.ID, nodeID, "admin") {
		writeJSONError(w, http.StatusForbidden, "insufficient permissions")
		return nil, "", false
	}
	if status != "active" {
		// Unreachable today, since an unclaimed patch has no admins. Kept
		// because the rule is about the patch's state and not about who
		// happens to hold a row.
		writeJSONError(w, http.StatusConflict, "on an unclaimed patch the grant is an instance admin's to give")
		return nil, "", false
	}
	return user, nodeID, true
}

// patchTrustedContributor is one row of a patch's list.
type patchTrustedContributor struct {
	UserID      string `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	AvatarURL   string `json:"avatar_url"`
	GrantedBy   string `json:"granted_by_name"`
	GrantedAt   string `json:"granted_at"`
}

// ListPatchTrustedContributors handles GET /api/v1/nodes/{slug}/trusted-contributors.
//
// The patch's own list, shown to its admins (decision 8). Deliberately
// unpaged, like a person's block list: it is as long as the number of people
// a patch has excused from review, and a second page of it would mean the
// patch should be admitting members.
func ListPatchTrustedContributors(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, nodeID, ok := patchTrustRoom(w, r, db)
		if !ok {
			return
		}
		rows, err := db.Query(
			`SELECT u.id, `+usernameExpr("u")+`, `+displayNameExpr("u")+`, COALESCE(u.avatar_url, ''),
			        `+displayNameExpr("g")+`, ntc.granted_at
			 FROM node_trusted_contributors ntc
			 JOIN users u ON u.id = ntc.user_id
			 LEFT JOIN users g ON g.id = ntc.granted_by
			 WHERE ntc.node_id = ? AND ntc.source = 'patch' AND u.deleted_at IS NULL
			 ORDER BY ntc.granted_at ASC, u.id ASC`, nodeID,
		)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to list trusted contributors")
			return
		}
		defer func() { _ = rows.Close() }()
		items := []patchTrustedContributor{}
		for rows.Next() {
			var c patchTrustedContributor
			var grantedBy sql.NullString
			if err := rows.Scan(&c.UserID, &c.Username, &c.DisplayName, &c.AvatarURL, &grantedBy, &c.GrantedAt); err != nil {
				continue
			}
			c.GrantedBy = grantedBy.String
			items = append(items, c)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
	}
}

// GrantPatchTrust handles POST /api/v1/nodes/{slug}/trusted-contributors.
//
// The grant given outright, by `user_id` or `username`. The ordinary way is
// the review card (`grant_trust` on an approval, event_submissions.go), where
// the cost being waived is in front of the admin; this is the same act
// without a suggestion behind it.
func GrantPatchTrust(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, nodeID, ok := patchTrustRoom(w, r, db)
		if !ok {
			return
		}
		var req struct {
			UserID   string `json:"user_id"`
			Username string `json:"username"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		targetID := strings.TrimSpace(req.UserID)
		if targetID == "" {
			name := strings.TrimPrefix(strings.TrimSpace(req.Username), "@")
			if name == "" {
				writeJSONError(w, http.StatusBadRequest, "user_id or username is required")
				return
			}
			if err := db.QueryRow(
				`SELECT id FROM users WHERE username = ? AND suspended_at IS NULL AND deleted_at IS NULL`, name,
			).Scan(&targetID); err != nil {
				writeJSONError(w, http.StatusNotFound, "user not found")
				return
			}
		}

		switch givePatchTrust(db, user, nodeID, targetID, clientIP(r)) {
		case patchTrustGranted:
			writeJSONStatus(w, http.StatusCreated, map[string]interface{}{"status": "granted"})
		case patchTrustHeld:
			writeJSONStatus(w, http.StatusOK, map[string]interface{}{"status": "already_trusted"})
		case patchTrustMember:
			writeJSONError(w, http.StatusConflict, "they are a member here, and members post events directly")
		case patchTrustBanned:
			writeJSONError(w, http.StatusConflict, "they are banned from this patch")
		default:
			writeJSONError(w, http.StatusNotFound, "user not found")
		}
	}
}

// RevokePatchTrust handles DELETE /api/v1/nodes/{slug}/trusted-contributors/{userId}.
//
// It tells nobody (decision 5): the person's form says "will be reviewed"
// again, which is the truth. And it leaves the calendar alone (decision 9):
// what they posted is the patch's, and a series they made keeps making its
// dates until one of the patch's admins changes or ends it.
func RevokePatchTrust(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, nodeID, ok := patchTrustRoom(w, r, db)
		if !ok {
			return
		}
		targetID := r.PathValue("userId")
		res, err := db.Exec(
			`DELETE FROM node_trusted_contributors WHERE user_id = ? AND node_id = ? AND source = 'patch'`,
			targetID, nodeID,
		)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to revoke")
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			writeJSONError(w, http.StatusNotFound, "they are not a trusted contributor here")
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "node.trust_revoked", "node", nodeID,
			map[string]any{"target_user_id": targetID}, clientIP(r))
		writeJSONStatus(w, http.StatusOK, map[string]interface{}{"status": "revoked"})
	}
}
