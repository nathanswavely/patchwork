package handler

import (
	"log"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// Who may read a patch's help setup, and who may change it
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// decisions 1 and 3).
//
// The room is the patch's active admins and anyone holding a coordinator
// grant on one of its kinds of help. Nobody else: not the patch's other
// members, not followers, and not an instance admin holding no role there.
// Everyone outside it gets one 404, as on the noticeboard (docs/adr/081),
// and an unknown patch gets the same one.
//
// Changing the setup is the patch's admins'. A coordinator is a grant on a
// kind and carries no power over the patch's settings, so inside the room a
// coordinator who is not an admin is refused with a 403.

// helpCoordinatorOf reports whether the person holds a coordinator grant on
// any kind of help of this patch. The membership is asked for as well as the
// grant: the triggers in the migration end a grant with its membership, and
// this does not rely on them having run.
func helpCoordinatorOf(db *database.DB, userID, nodeID string) bool {
	var n int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM help_kind_coordinators c
		   JOIN help_kinds k ON k.id = c.kind_id
		   JOIN memberships m ON m.user_id = c.user_id AND m.node_id = k.node_id
		  WHERE c.user_id = ? AND k.node_id = ?
		    AND m.status = 'active' AND m.role IN ('member','admin')`,
		userID, nodeID,
	).Scan(&n); err != nil {
		// A failed read denies: nobody is let into a room on a guess.
		log.Printf("help coordinator check: %v", err)
		return false
	}
	return n > 0
}

// helpRoom resolves the slug and checks the caller is in the room. It
// returns the patch's id and whether the caller manages the setup (is an
// active admin of the patch), or writes the 404 and returns false.
func helpRoom(db *database.DB, w http.ResponseWriter, user *model.User, slug string) (nodeID string, manages bool, ok bool) {
	nodeID = NodeIDFromSlug(db, slug)
	if nodeID != "" && user != nil {
		if userHasNodeRole(db, user.ID, nodeID, "admin") {
			return nodeID, true, true
		}
		if helpCoordinatorOf(db, user.ID, nodeID) {
			return nodeID, false, true
		}
	}
	http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
	return "", false, false
}

// helpManager is helpRoom for a route that changes the setup: the same 404
// outside the room, and a 403 for a coordinator who is not an admin.
func helpManager(db *database.DB, w http.ResponseWriter, user *model.User, slug string) (string, bool) {
	nodeID, manages, ok := helpRoom(db, w, user, slug)
	if !ok {
		return "", false
	}
	if !manages {
		http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
		return "", false
	}
	return nodeID, true
}

// helpGrantable returns who may be given a coordinator grant in a patch:
// its active admins and members, and nobody else. It lives here and not
// beside the handler that asks it because a grant is a way into the room,
// so who may hold one is part of who is in it. The two triggers on
// memberships end a grant by the same test.
func helpGrantable(q sqlExecutor, nodeID string) (map[string]bool, error) {
	return idsOf(q,
		`SELECT user_id FROM memberships
		  WHERE node_id = ? AND status = 'active' AND role IN ('member','admin')`, nodeID)
}

// The three questions the rest of help requests asks about one person and
// one kind of help. They take an sqlExecutor so a handler can ask inside its
// transaction, and they return the error rather than denying on it, so a
// caller can tell a refusal from a failed read; a caller that cannot use the
// error denies.
//
// Each asks for the membership as well as the grant, as helpCoordinatorOf
// does: the triggers end a coordinator's grant and a volunteer's rows with
// the membership, and these do not rely on them having run.

// helpCoversArea reports whether the person may coordinate one area of one
// kind of help: they are an active admin of the kind's patch, or they hold a
// coordinator grant on the kind that covers every area or names this one. A
// nil area ("Not sure", or a patch that keeps no areas) is covered only by an
// admin or a grant on every area
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decisions 2 and 3).
func helpCoversArea(q sqlExecutor, userID, kindID string, areaID *string) (bool, error) {
	var area any
	if areaID != nil {
		area = *areaID
	}
	var covers bool
	err := q.QueryRow(
		`SELECT EXISTS (
		          SELECT 1 FROM help_kinds k
		            JOIN memberships m ON m.node_id = k.node_id
		           WHERE k.id = ? AND m.user_id = ?
		             AND m.status = 'active' AND m.role = 'admin')
		     OR EXISTS (
		          SELECT 1 FROM help_kind_coordinators c
		            JOIN help_kinds k ON k.id = c.kind_id
		            JOIN memberships m ON m.user_id = c.user_id AND m.node_id = k.node_id
		           WHERE c.kind_id = ? AND c.user_id = ?
		             AND m.status = 'active' AND m.role IN ('member','admin')
		             AND (c.all_areas = 1 OR EXISTS (
		                   SELECT 1 FROM help_coordinator_areas ca
		                    WHERE ca.kind_id = c.kind_id AND ca.user_id = c.user_id
		                      AND ca.area_id = ?)))`,
		kindID, userID, kindID, userID, area,
	).Scan(&covers)
	return covers, err
}

// helpCoordinatedKinds returns the ids of the kinds of help the person may
// coordinate in a patch, for a list query to filter by. An active admin of
// the patch coordinates every kind, and the bool says so, so a caller can
// skip the filter. A coordinator's kinds are returned whatever areas their
// grant names; which requests of a kind they read is helpCoversArea's.
func helpCoordinatedKinds(q sqlExecutor, userID, nodeID string) ([]string, bool, error) {
	var admin bool
	if err := q.QueryRow(
		`SELECT EXISTS (SELECT 1 FROM memberships
		                 WHERE user_id = ? AND node_id = ?
		                   AND status = 'active' AND role = 'admin')`,
		userID, nodeID,
	).Scan(&admin); err != nil {
		return nil, false, err
	}
	query := `SELECT c.kind_id FROM help_kind_coordinators c
		   JOIN help_kinds k ON k.id = c.kind_id
		   JOIN memberships m ON m.user_id = c.user_id AND m.node_id = k.node_id
		  WHERE c.user_id = ? AND k.node_id = ?
		    AND m.status = 'active' AND m.role IN ('member','admin')
		  ORDER BY k.position, k.created_at`
	args := []any{userID, nodeID}
	if admin {
		query = `SELECT id FROM help_kinds WHERE node_id = ? ORDER BY position, created_at`
		args = []any{nodeID}
	}
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	kinds := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, false, err
		}
		kinds = append(kinds, id)
	}
	return kinds, admin, rows.Err()
}

// helpIsActiveVolunteer reports whether the person volunteers for one kind
// of help in one area now: an active member or admin of the patch, not
// paused, and approved for that area (decision 4). A nil area matches the
// approval of a volunteer in a patch that keeps no areas, which is the row
// with no area, and nothing else.
func helpIsActiveVolunteer(q sqlExecutor, userID, kindID string, areaID *string) (bool, error) {
	var area any
	if areaID != nil {
		area = *areaID
	}
	var active bool
	err := q.QueryRow(
		`SELECT EXISTS (
		          SELECT 1 FROM help_volunteers v
		            JOIN help_kinds k ON k.id = v.kind_id
		            JOIN memberships m ON m.user_id = v.user_id AND m.node_id = k.node_id
		            JOIN help_volunteer_areas va ON va.volunteer_id = v.id
		           WHERE v.kind_id = ? AND v.user_id = ? AND v.paused_at IS NULL
		             AND m.status = 'active' AND m.role IN ('member','admin')
		             AND va.status = 'active'
		             AND va.area_id IS ?)`,
		kindID, userID, area,
	).Scan(&active)
	return active, err
}
