package handler

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// Reading a patch's help setup: its areas, its kinds of help, and each
// kind's guidelines, questions and coordinators
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).
//
// Every loader takes a sqlExecutor so a write can read back inside its own
// transaction, and every list is a slice and never nil, so the payload says
// "none" with an empty array at every level.

// helpAreasOf returns a patch's areas in the order its admins keep them.
func helpAreasOf(q sqlExecutor, nodeID string) ([]model.HelpArea, error) {
	out := []model.HelpArea{}
	rows, err := q.Query(
		`SELECT id, name FROM help_areas WHERE node_id = ? ORDER BY position, id`, nodeID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var a model.HelpArea
		if err := rows.Scan(&a.ID, &a.Name); err != nil {
			return out, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

const helpKindColumns = `id, name, description, active, volunteers_ask, asks_from, guidelines_ask, guidelines_volunteer`

// helpKindsOf returns a patch's kinds of help, whole, in order.
func helpKindsOf(q sqlExecutor, nodeID string) ([]model.HelpKind, error) {
	out := []model.HelpKind{}
	rows, err := q.Query(
		`SELECT `+helpKindColumns+` FROM help_kinds WHERE node_id = ? ORDER BY position, id`, nodeID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var k model.HelpKind
		if err := rows.Scan(&k.ID, &k.Name, &k.Description, &k.Active, &k.VolunteersAsk, &k.AsksFrom, &k.GuidelinesAsk, &k.GuidelinesVolunteer); err != nil {
			_ = rows.Close()
			return out, err
		}
		out = append(out, k)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return out, err
	}
	_ = rows.Close()
	for i := range out {
		if err := fillHelpKind(q, &out[i]); err != nil {
			return out, err
		}
	}
	return out, nil
}

// helpKindOf returns one kind of help, whole, if it is this patch's. A kind
// of another patch is not found here, whatever its id.
func helpKindOf(q sqlExecutor, nodeID, kindID string) (model.HelpKind, bool, error) {
	var k model.HelpKind
	rows, err := q.Query(
		`SELECT `+helpKindColumns+` FROM help_kinds WHERE id = ? AND node_id = ?`, kindID, nodeID)
	if err != nil {
		return k, false, err
	}
	found := rows.Next()
	if found {
		if err := rows.Scan(&k.ID, &k.Name, &k.Description, &k.Active, &k.VolunteersAsk, &k.AsksFrom, &k.GuidelinesAsk, &k.GuidelinesVolunteer); err != nil {
			_ = rows.Close()
			return k, false, err
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return k, false, err
	}
	_ = rows.Close()
	if !found {
		return k, false, nil
	}
	if err := fillHelpKind(q, &k); err != nil {
		return k, false, err
	}
	return k, true, nil
}

// fillHelpKind attaches a kind's questions and coordinators.
func fillHelpKind(q sqlExecutor, k *model.HelpKind) error {
	var err error
	if k.Questions, err = helpQuestionsOf(q, k.ID); err != nil {
		return err
	}
	k.Coordinators, err = helpCoordinatorsOf(q, k.ID)
	return err
}

func helpQuestionsOf(q sqlExecutor, kindID string) ([]model.HelpQuestion, error) {
	out := []model.HelpQuestion{}
	rows, err := q.Query(
		`SELECT id, prompt, required FROM help_kind_questions WHERE kind_id = ? ORDER BY position, id`, kindID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var hq model.HelpQuestion
		if err := rows.Scan(&hq.ID, &hq.Prompt, &hq.Required); err != nil {
			return out, err
		}
		out = append(out, hq)
	}
	return out, rows.Err()
}

// helpCoordinatorsOf returns a kind's coordinators in the order they were
// granted, each with the areas the grant names. A coordinator is named as a
// participant in the kind's patch, so the name is the one they go by there
// (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md).
func helpCoordinatorsOf(q sqlExecutor, kindID string) ([]model.HelpCoordinator, error) {
	out := []model.HelpCoordinator{}
	rows, err := q.Query(
		`SELECT c.user_id, `+usernameExpr("u")+`, `+patchNameExpr("u", "k.node_id")+`, c.all_areas
		   FROM help_kind_coordinators c
		   JOIN help_kinds k ON k.id = c.kind_id
		   JOIN users u ON u.id = c.user_id
		  WHERE c.kind_id = ?
		  ORDER BY c.granted_at, c.user_id`, kindID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		c := model.HelpCoordinator{AreaIDs: []string{}}
		if err := rows.Scan(&c.UserID, &c.Username, &c.DisplayName, &c.AllAreas); err != nil {
			_ = rows.Close()
			return out, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return out, err
	}
	_ = rows.Close()

	byUser := map[string]int{}
	for i, c := range out {
		byUser[c.UserID] = i
	}
	areas, err := q.Query(
		`SELECT ca.user_id, ca.area_id FROM help_coordinator_areas ca
		   JOIN help_areas a ON a.id = ca.area_id
		  WHERE ca.kind_id = ?
		  ORDER BY a.position, a.id`, kindID)
	if err != nil {
		return out, err
	}
	defer areas.Close()
	for areas.Next() {
		var userID, areaID string
		if err := areas.Scan(&userID, &areaID); err != nil {
			return out, err
		}
		// A grant that covers every area names none, whatever rows it has.
		if i, ok := byUser[userID]; ok && !out[i].AllAreas {
			out[i].AreaIDs = append(out[i].AreaIDs, areaID)
		}
	}
	return out, areas.Err()
}

// writeHelpJSON writes a 200 (or the given status) with a JSON body.
func writeHelpJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("help: encode: %v", err)
	}
}

// GetHelp handles GET /api/v1/nodes/{slug}/help: the patch's whole help
// setup, for the room (helpRoom). can_manage says whether the viewer may
// change it, which is the patch's admins and not its coordinators.
func GetHelp(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, manages, ok := helpRoom(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}
		areas, err := helpAreasOf(db, nodeID)
		if err != nil {
			log.Printf("help of %s: areas: %v", nodeID, err)
			http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
			return
		}
		kinds, err := helpKindsOf(db, nodeID)
		if err != nil {
			log.Printf("help of %s: kinds: %v", nodeID, err)
			http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
			return
		}
		writeHelpJSON(w, http.StatusOK, map[string]any{
			"can_manage": manages,
			"areas":      areas,
			"kinds":      kinds,
		})
	}
}
