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
