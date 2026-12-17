package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// A person asks to volunteer for a kind of help: they name the areas they
// would cover and answer the kind's questions, and a coordinator of each
// named area answers for it
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decisions 4 and 5). The ask is the person's own and whole: one PUT says
// everything it holds, and stepping back is a DELETE.
//
// Anybody signed in may ask, a member or not: a yes carries membership
// (help_volunteer_admit.go). Nobody banned from the patch asks, and a patch
// that has moved takes no new asks.
//
// What a person reads here is the kinds the patch takes volunteers for, with
// the guidelines and questions for a volunteer, and their own asks. Never the
// guidelines for a person asking for help (that is the help page's), never
// who coordinates, and never anybody else's volunteering.

// A volunteer's answer to one question is a few sentences, not an essay.
const maxHelpVolunteerAnswer = 1000

type helpVolunteeringKind struct {
	ID                  string              `json:"id"`
	Name                string              `json:"name"`
	Description         string              `json:"description"`
	GuidelinesVolunteer string              `json:"guidelines_volunteer"`
	Questions           []helpVolunteeringQ `json:"questions"`
}

type helpVolunteeringQ struct {
	ID       string `json:"id"`
	Prompt   string `json:"prompt"`
	Required bool   `json:"required"`
}

// helpMineArea is one area of a person's own ask. ID is the area row's id,
// AreaID the patch's area (nil where the patch keeps no areas).
type helpMineArea struct {
	ID     string  `json:"id"`
	AreaID *string `json:"area_id"`
	Status string  `json:"status"`
}

type helpMineAnswer struct {
	QuestionID *string `json:"question_id"`
	Prompt     string  `json:"prompt"`
	Answer     string  `json:"answer"`
}

// helpMine is a person's own ask to volunteer for one kind of help.
type helpMine struct {
	KindID  string           `json:"kind_id"`
	Paused  bool             `json:"paused"`
	Areas   []helpMineArea   `json:"areas"`
	Answers []helpMineAnswer `json:"answers"`
}

// helpPatch is what the volunteer routes need to know about the patch.
type helpPatch struct {
	ID, Slug, Name, Status, MovedTo string
}

// helpPatchOf resolves a slug by the rule GetNode applies (NodeIDFromSlug):
// an active or unclaimed patch that has not been removed, private ones
// included, since a direct link opens those too.
func helpPatchOf(db *database.DB, slug string) (helpPatch, bool) {
	p := helpPatch{ID: NodeIDFromSlug(db, slug)}
	if p.ID == "" {
		return p, false
	}
	if err := db.QueryRow(
		`SELECT slug, name, status, COALESCE(moved_to, '') FROM nodes WHERE id = ?`, p.ID,
	).Scan(&p.Slug, &p.Name, &p.Status, &p.MovedTo); err != nil {
		log.Printf("help patch %s: %v", slug, err)
		return p, false
	}
	return p, true
}

// helpVolunteeringKindsOf returns the patch's active kinds of help, in order,
// each with its questions.
func helpVolunteeringKindsOf(q sqlExecutor, nodeID string) ([]helpVolunteeringKind, error) {
	out := []helpVolunteeringKind{}
	rows, err := q.Query(
		`SELECT id, name, description, guidelines_volunteer FROM help_kinds
		  WHERE node_id = ? AND active = 1 ORDER BY position, id`, nodeID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		k := helpVolunteeringKind{Questions: []helpVolunteeringQ{}}
		if err := rows.Scan(&k.ID, &k.Name, &k.Description, &k.GuidelinesVolunteer); err != nil {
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
		qs, err := helpQuestionsOf(q, out[i].ID)
		if err != nil {
			return out, err
		}
		for _, hq := range qs {
			out[i].Questions = append(out[i].Questions, helpVolunteeringQ{ID: hq.ID, Prompt: hq.Prompt, Required: hq.Required})
		}
	}
	return out, nil
}

// helpMineOf returns a person's own asks to volunteer in a patch, for its
// active kinds, in the kinds' order. kindID narrows it to one kind.
func helpMineOf(q sqlExecutor, userID, nodeID, kindID string) ([]helpMine, error) {
	out := []helpMine{}
	query := `SELECT v.id, v.kind_id, v.paused_at IS NOT NULL
		   FROM help_volunteers v JOIN help_kinds k ON k.id = v.kind_id
		  WHERE v.user_id = ? AND k.node_id = ? AND k.active = 1`
	args := []any{userID, nodeID}
	if kindID != "" {
		query += ` AND v.kind_id = ?`
		args = append(args, kindID)
	}
	rows, err := q.Query(query+` ORDER BY k.position, k.id`, args...)
	if err != nil {
		return out, err
	}
	var ids []string
	for rows.Next() {
		var id string
		m := helpMine{Areas: []helpMineArea{}, Answers: []helpMineAnswer{}}
		if err := rows.Scan(&id, &m.KindID, &m.Paused); err != nil {
			_ = rows.Close()
			return out, err
		}
		ids = append(ids, id)
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return out, err
	}
	_ = rows.Close()
	for i, id := range ids {
		if out[i].Areas, err = helpMineAreasOf(q, id); err != nil {
			return out, err
		}
		if out[i].Answers, err = helpMineAnswersOf(q, id); err != nil {
			return out, err
		}
	}
	return out, nil
}

func helpMineAreasOf(q sqlExecutor, volunteerID string) ([]helpMineArea, error) {
	out := []helpMineArea{}
	rows, err := q.Query(
		`SELECT va.id, va.area_id, va.status FROM help_volunteer_areas va
		   LEFT JOIN help_areas a ON a.id = va.area_id
		  WHERE va.volunteer_id = ? ORDER BY a.position, va.id`, volunteerID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var a helpMineArea
		var area sql.NullString
		if err := rows.Scan(&a.ID, &area, &a.Status); err != nil {
			return out, err
		}
		if area.Valid {
			a.AreaID = &area.String
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func helpMineAnswersOf(q sqlExecutor, volunteerID string) ([]helpMineAnswer, error) {
	out := []helpMineAnswer{}
	rows, err := q.Query(
		`SELECT question_id, prompt, answer FROM help_volunteer_answers
		  WHERE volunteer_id = ? ORDER BY position, id`, volunteerID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var a helpMineAnswer
		var qid sql.NullString
		if err := rows.Scan(&qid, &a.Prompt, &a.Answer); err != nil {
			return out, err
		}
		if qid.Valid {
			a.QuestionID = &qid.String
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// helpStanding is the caller's membership row in a patch, as the volunteer
// routes read it.
func helpStanding(db *database.DB, userID, nodeID string) (member, banned bool) {
	var role, status string
	if err := db.QueryRow(
		`SELECT role, status FROM memberships WHERE user_id = ? AND node_id = ?`, userID, nodeID,
	).Scan(&role, &status); err != nil {
		return false, false
	}
	return status == "active" && (role == "member" || role == "admin"), status == "banned"
}

// GetHelpVolunteering handles GET /api/v1/nodes/{slug}/help/volunteering:
// the kinds of help a patch takes volunteers for and the caller's own asks.
// Open to whoever may open the patch's page.
func GetHelpVolunteering(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		viewer := viewerOf(r)
		p, ok := helpPatchOf(db, r.PathValue("slug"))
		if !ok {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		kinds, areas, mine := []helpVolunteeringKind{}, []helpAreaOut{}, []helpMine{}
		standing := map[string]bool{"signed_in": viewer != nil, "member": false, "banned": false, "coordinates": false}
		// An unclaimed patch has nobody to answer an ask, and no kinds.
		if p.Status == "active" {
			var err error
			if kinds, err = helpVolunteeringKindsOf(db, p.ID); err == nil {
				areas, err = helpAreasOut(db, p.ID)
			}
			if err == nil && viewer != nil {
				mine, err = helpMineOf(db, viewer.ID, p.ID, "")
			}
			if err != nil {
				log.Printf("help volunteering of %s: %v", p.ID, err)
				http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
				return
			}
			if viewer != nil {
				standing["member"], standing["banned"] = helpStanding(db, viewer.ID, p.ID)
				// Whether the volunteers list answers this viewer: the
				// patch's admins and its coordinators, helpRoom's room.
				standing["coordinates"] = userHasNodeRole(db, viewer.ID, p.ID, "admin") ||
					helpCoordinatorOf(db, viewer.ID, p.ID)
			}
		}
		writeHelpJSON(w, http.StatusOK, map[string]any{
			"kinds":  kinds,
			"areas":  areas,
			"mine":   mine,
			"viewer": standing,
		})
	}
}

// helpAreaOut is an area as a person asking to volunteer reads it.
type helpAreaOut struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func helpAreasOut(q sqlExecutor, nodeID string) ([]helpAreaOut, error) {
	out := []helpAreaOut{}
	areas, err := helpAreasOf(q, nodeID)
	for _, a := range areas {
		out = append(out, helpAreaOut{ID: a.ID, Name: a.Name})
	}
	return out, err
}

// helpAskRefused writes the 403 for a caller who may not ask in this patch
// at all, and reports whether it did.
func helpAskRefused(db *database.DB, w http.ResponseWriter, userID string, p helpPatch) bool {
	if p.MovedTo != "" {
		writeMovedAway(w, p.MovedTo)
		return true
	}
	if _, banned := helpStanding(db, userID, p.ID); banned {
		writeJSONError(w, http.StatusForbidden, "You're banned from this patch, so you can't volunteer here.")
		return true
	}
	return false
}

// helpNewlyAsked is an area an ask put waiting, for the coordinators who
// cover it to hear about.
type helpNewlyAsked struct {
	AreaID   *string
	AreaName string
}

// SetHelpVolunteer handles PUT /api/v1/nodes/{slug}/help/kinds/{id}/volunteer:
// the caller's own ask for one kind of help, whole. An area newly named
// waits; one already waiting or approved stays as it is; one declined and
// named again waits again; one left out is taken off the ask.
func SetHelpVolunteer(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		p, ok := helpPatchOf(db, r.PathValue("slug"))
		if !ok {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		if helpAskRefused(db, w, user.ID, p) {
			return
		}
		kindID := r.PathValue("id")
		var req struct {
			AreaIDs []string `json:"area_ids"`
			Answers []struct {
				QuestionID string `json:"question_id"`
				Answer     string `json:"answer"`
			} `json:"answers"`
			Paused *bool `json:"paused"`
		}
		decodeErr := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req)

		var kindName string
		var newly []helpNewlyAsked
		var mine []helpMine
		if !helpWrite(db, w, "ask to volunteer for "+kindID, func(tx *sql.Tx) error {
			// The kind first, so a kind that is not this patch's, or not
			// taking volunteers, is the 404 whatever the body says.
			if err := tx.QueryRow(
				`SELECT name FROM help_kinds WHERE id = ? AND node_id = ? AND active = 1`, kindID, p.ID,
			).Scan(&kindName); err != nil {
				return err
			}
			if decodeErr != nil {
				return helpBad("invalid request body")
			}
			keys, names, err := helpAskAreas(tx, p.ID, req.AreaIDs)
			if err != nil {
				return err
			}
			answers := map[string]string{}
			for _, a := range req.Answers {
				if _, dup := answers[a.QuestionID]; dup {
					return helpBad("a question can be answered only once")
				}
				answers[a.QuestionID] = a.Answer
			}
			questions, err := helpQuestionsOf(tx, kindID)
			if err != nil {
				return err
			}
			asked := map[string]bool{}
			for _, hq := range questions {
				asked[hq.ID] = true
			}
			for id := range answers {
				if !asked[id] {
					return helpBad("an answer names a question this kind of help does not ask")
				}
			}
			cleaned := make([]string, len(questions))
			for i, hq := range questions {
				s, err := cleanHelpText(answers[hq.ID], fmt.Sprintf("The answer to question %d", i+1), maxHelpVolunteerAnswer)
				if err != nil {
					return err
				}
				if hq.Required && s == "" {
					return helpBad("Question %d needs an answer", i+1)
				}
				cleaned[i] = s
			}

			now := time.Now().UTC().Format(time.RFC3339)
			volunteerID, err := helpVolunteerRow(tx, kindID, user.ID, req.Paused, now)
			if err != nil {
				return err
			}
			if newly, err = helpSetAskAreas(tx, volunteerID, keys, names, now); err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM help_volunteer_answers WHERE volunteer_id = ?`, volunteerID); err != nil {
				return err
			}
			for i, hq := range questions {
				if cleaned[i] == "" {
					continue
				}
				if _, err := tx.Exec(
					`INSERT INTO help_volunteer_answers (id, volunteer_id, question_id, prompt, answer, position)
					 VALUES (?, ?, ?, ?, ?, ?)`,
					auth.NewUUIDv7(), volunteerID, hq.ID, hq.Prompt, cleaned[i], i); err != nil {
					return err
				}
			}
			mine, err = helpMineOf(tx, user.ID, p.ID, kindID)
			return err
		}) {
			return
		}
		if len(newly) > 0 {
			notifyHelpVolunteerAsked(db, p, kindID, kindName, user.ID, personName(user), newly)
		}
		if len(mine) != 1 {
			log.Printf("ask to volunteer for %s: read back %d asks", kindID, len(mine))
			http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
			return
		}
		writeHelpJSON(w, http.StatusOK, mine[0])
	}
}

// helpAskAreas checks the areas an ask names against the patch's list and
// returns them as row keys, in the order named, each once. Where the patch
// keeps areas at least one of them is required; where it keeps none the ask
// names none and is kept as one row with no area (a nil key).
func helpAskAreas(tx *sql.Tx, nodeID string, ids []string) ([]*string, map[string]string, error) {
	areas, err := helpAreasOf(tx, nodeID)
	if err != nil {
		return nil, nil, err
	}
	names := map[string]string{}
	for _, a := range areas {
		names[a.ID] = a.Name
	}
	if len(areas) == 0 {
		if len(ids) > 0 {
			return nil, nil, helpBad("this patch keeps no areas, so an ask to volunteer names none")
		}
		return []*string{nil}, names, nil
	}
	seen := map[string]bool{}
	keys := []*string{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if _, ok := names[id]; !ok {
			return nil, nil, helpBad("that area is not one of this patch's")
		}
		if !seen[id] {
			seen[id] = true
			id := id
			keys = append(keys, &id)
		}
	}
	if len(keys) == 0 {
		return nil, nil, helpBad("name at least one area you would cover")
	}
	return keys, names, nil
}

// helpVolunteerRow returns the id of the person's ask for the kind, making it
// if there is none, and sets whether it is paused when the request says.
func helpVolunteerRow(tx *sql.Tx, kindID, userID string, paused *bool, now string) (string, error) {
	var id string
	err := tx.QueryRow(`SELECT id FROM help_volunteers WHERE kind_id = ? AND user_id = ?`, kindID, userID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		id = auth.NewUUIDv7()
		var pausedAt any
		if paused != nil && *paused {
			pausedAt = now
		}
		_, err = tx.Exec(`INSERT INTO help_volunteers (id, kind_id, user_id, paused_at) VALUES (?, ?, ?, ?)`,
			id, kindID, userID, pausedAt)
		return id, err
	}
	if err != nil {
		return "", err
	}
	if paused != nil {
		if *paused {
			_, err = tx.Exec(`UPDATE help_volunteers SET paused_at = COALESCE(paused_at, ?) WHERE id = ?`, now, id)
		} else {
			_, err = tx.Exec(`UPDATE help_volunteers SET paused_at = NULL WHERE id = ?`, id)
		}
	}
	return id, err
}

// helpSetAskAreas makes the ask's area rows the ones named, and returns the
// areas that are newly waiting.
func helpSetAskAreas(tx *sql.Tx, volunteerID string, keys []*string, names map[string]string, now string) ([]helpNewlyAsked, error) {
	type row struct{ id, status string }
	existing := map[string]row{}
	rows, err := tx.Query(`SELECT id, COALESCE(area_id, ''), status FROM help_volunteer_areas WHERE volunteer_id = ?`, volunteerID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r row
		var key string
		if err := rows.Scan(&r.id, &key, &r.status); err != nil {
			_ = rows.Close()
			return nil, err
		}
		existing[key] = r
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	newly := []helpNewlyAsked{}
	named := map[string]bool{}
	for _, area := range keys {
		key, name := "", ""
		if area != nil {
			key, name = *area, names[*area]
		}
		named[key] = true
		was, had := existing[key]
		switch {
		case !had:
			var areaID any
			if area != nil {
				areaID = *area
			}
			if _, err := tx.Exec(
				`INSERT INTO help_volunteer_areas (id, volunteer_id, area_id, status, asked_at) VALUES (?, ?, ?, 'pending', ?)`,
				auth.NewUUIDv7(), volunteerID, areaID, now); err != nil {
				return nil, err
			}
		case was.status == "declined":
			// Asked again: it waits from today, and the earlier answer is
			// not this one's.
			if _, err := tx.Exec(
				`UPDATE help_volunteer_areas SET status = 'pending', asked_at = ?, answered_by = NULL, answered_at = NULL WHERE id = ?`,
				now, was.id); err != nil {
				return nil, err
			}
		default:
			continue
		}
		newly = append(newly, helpNewlyAsked{AreaID: area, AreaName: name})
	}
	for key, r := range existing {
		if named[key] {
			continue
		}
		if _, err := tx.Exec(`DELETE FROM help_volunteer_areas WHERE id = ?`, r.id); err != nil {
			return nil, err
		}
	}
	return newly, nil
}

// StepBackHelpVolunteer handles DELETE
// /api/v1/nodes/{slug}/help/kinds/{id}/volunteer: the caller stops
// volunteering for one kind of help, and their ask, its areas and their
// answers go. Asking nothing of anybody, it is open to a person banned from
// the patch and on a patch that has moved, and it answers the same whether
// there was anything to take back.
func StepBackHelpVolunteer(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		p, ok := helpPatchOf(db, r.PathValue("slug"))
		if !ok {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		kindID := r.PathValue("id")
		var found int
		if err := db.QueryRow(`SELECT COUNT(*) FROM help_kinds WHERE id = ? AND node_id = ?`, kindID, p.ID).Scan(&found); err != nil {
			log.Printf("step back from %s: %v", kindID, err)
			http.Error(w, `{"error":"failed to save"}`, http.StatusInternalServerError)
			return
		}
		if found == 0 {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		if _, err := db.Exec(`DELETE FROM help_volunteers WHERE kind_id = ? AND user_id = ?`, kindID, user.ID); err != nil {
			log.Printf("step back from %s: %v", kindID, err)
			http.Error(w, `{"error":"failed to save"}`, http.StatusInternalServerError)
			return
		}
		writeHelpJSON(w, http.StatusOK, map[string]string{"status": "stepped_back"})
	}
}
