package handler

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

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
// Only a kind that takes asks (helpKindTakesAsksSQL: switched on, and set to
// take them) has the door. A kind switched off afterwards keeps the asks
// already made, marked closed, so the person can still see theirs and step
// back from it; nobody can say yes to one.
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
// AreaID the patch's area: nil where the patch kept no areas when the person
// asked, which on a patch that keeps areas now is an approval given before
// it had any. AskAgainAfter is set on a declined area while it may not be
// asked for again: the instant the wait ends, read from the person's last
// decline there (help_volunteer_declines). AreaName is the area's name, so
// the person can read their own ask where the page lists no areas.
type helpMineArea struct {
	ID            string  `json:"id"`
	AreaID        *string `json:"area_id"`
	AreaName      *string `json:"area_name"`
	Status        string  `json:"status"`
	AskAgainAfter *string `json:"ask_again_after"`
}

// helpDeclinedWait is how long a declined area waits before it may be asked
// for again, as for a declined trust request (trustRequestCooldown).
const helpDeclinedWait = 30 * 24 * time.Hour

// helpAskAgainAt is when an area declined at declinedAt may be asked for
// again, or "" if it may be now.
func helpAskAgainAt(declinedAt string, now time.Time) string {
	at, err := time.Parse(time.RFC3339, declinedAt)
	if err != nil {
		return ""
	}
	until := at.Add(helpDeclinedWait)
	if !until.After(now) {
		return ""
	}
	return until.UTC().Format(time.RFC3339)
}

type helpMineAnswer struct {
	QuestionID *string `json:"question_id"`
	Prompt     string  `json:"prompt"`
	Answer     string  `json:"answer"`
}

// helpMine is a person's own ask to volunteer for one kind of help. Closed
// is a kind that no longer takes asks: the ask stays the person's to read
// and to step back from, and nobody may say yes to it.
type helpMine struct {
	KindID   string `json:"kind_id"`
	KindName string `json:"kind_name"`
	Closed   bool   `json:"closed"`
	Paused   bool   `json:"paused"`
	// Visible is the listing choice the person made for the membership a
	// yes would make, or null where they never stated one.
	Visible *bool `json:"visible"`
	// Contact is how the person said to reach them for this kind of help,
	// "" where they gave none, with what they ticked beside a phone number.
	Contact     string           `json:"contact"`
	ContactCall bool             `json:"contact_call"`
	ContactText bool             `json:"contact_text"`
	Areas       []helpMineArea   `json:"areas"`
	Answers     []helpMineAnswer `json:"answers"`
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

// helpVolunteeringKindsOf returns the patch's kinds of help that take asks,
// in order, each with its questions.
func helpVolunteeringKindsOf(q sqlExecutor, nodeID string) ([]helpVolunteeringKind, error) {
	out := []helpVolunteeringKind{}
	rows, err := q.Query(
		`SELECT k.id, k.name, k.description, k.guidelines_volunteer FROM help_kinds k
		  WHERE k.node_id = ? AND `+helpKindTakesAsksSQL("k")+` ORDER BY k.position, k.id`, nodeID)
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

// helpMineOf returns a person's own asks to volunteer in a patch, in the
// kinds' order, those of a kind that no longer takes asks marked closed.
// kindID narrows it to one kind.
func helpMineOf(q sqlExecutor, userID, nodeID, kindID string) ([]helpMine, error) {
	out := []helpMine{}
	query := `SELECT v.id, v.kind_id, k.name, NOT ` + helpKindTakesAsksSQL("k") + `, v.paused_at IS NOT NULL, v.visible,
		v.contact, v.contact_call, v.contact_text
		   FROM help_volunteers v JOIN help_kinds k ON k.id = v.kind_id
		  WHERE v.user_id = ? AND k.node_id = ?`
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
		var visible sql.NullBool
		if err := rows.Scan(&id, &m.KindID, &m.KindName, &m.Closed, &m.Paused, &visible,
			&m.Contact, &m.ContactCall, &m.ContactText); err != nil {
			_ = rows.Close()
			return out, err
		}
		if visible.Valid {
			m.Visible = &visible.Bool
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
		`SELECT va.id, va.area_id, a.name, va.status, COALESCE(d.declined_at, '') FROM help_volunteer_areas va
		   JOIN help_volunteers v ON v.id = va.volunteer_id
		   LEFT JOIN help_areas a ON a.id = va.area_id
		   LEFT JOIN help_volunteer_declines d
		          ON d.kind_id = v.kind_id AND d.user_id = v.user_id AND d.area_key = COALESCE(va.area_id, '')
		  WHERE va.volunteer_id = ? ORDER BY a.position, va.id`, volunteerID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	now := time.Now().UTC()
	for rows.Next() {
		var a helpMineArea
		var area, name sql.NullString
		var declinedAt string
		if err := rows.Scan(&a.ID, &area, &name, &a.Status, &declinedAt); err != nil {
			return out, err
		}
		if area.Valid {
			a.AreaID, a.AreaName = &area.String, &name.String
		}
		if a.Status == "declined" {
			if again := helpAskAgainAt(declinedAt, now); again != "" {
				a.AskAgainAfter = &again
			}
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
			// The areas belong to the door: a patch none of whose kinds
			// takes asks publishes none of them.
			if kinds, err = helpVolunteeringKindsOf(db, p.ID); err == nil && len(kinds) > 0 {
				areas, err = helpAreasOut(db, p.ID)
			}
			if viewer != nil {
				standing["member"], standing["banned"] = helpStanding(db, viewer.ID, p.ID)
			}
			// A banned person's asks ended with the ban (the migration's
			// trigger); an interim ban keeps them, and they are not this
			// page's to show while the members vote.
			if err == nil && viewer != nil && !standing["banned"] {
				mine, err = helpMineOf(db, viewer.ID, p.ID, "")
			}
			if err != nil {
				log.Printf("help volunteering of %s: %v", p.ID, err)
				http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
				return
			}
			if viewer != nil {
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

// SetHelpVolunteer handles PUT /api/v1/nodes/{slug}/help/kinds/{id}/volunteer:
// the caller's own ask for one kind of help, whole. An area newly named
// waits; one already waiting or approved stays as it is; one left out is
// taken off the ask. A declined area is the coordinator's answer and stays
// declined whether it is named or not. Named again once helpDeclinedWait has
// passed since the last decline there (help_volunteer_declines, which
// stepping back does not clear), it waits again, and sooner it is a 409.
//
// Where the patch keeps no areas every save names the ask's one row, so
// naming it asks nothing: a declined row is asked for again only with
// "ask_again": true, and sooner than the wait that too is a 409. An approval
// given before the patch kept areas is kept through every save
// (helpSetAskAreas).
//
// contact is how the person may be reached about this kind of help, with
// contact_call and contact_text beside a phone number; absent keeps what the
// ask holds and "" clears it. The patch's coordinators read it, and so does
// the person a request is for once this volunteer has accepted it
// (helpShape).
//
// visible is the listing choice a membership made by a yes will carry
// (admitHelpVolunteerTx); absent keeps what the ask holds. Pausing is its
// own request (PauseHelpVolunteer). A save that changes nothing writes
// nothing and spends no allowance.
func SetHelpVolunteer(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		p, ok := helpPatchOf(db, r.PathValue("slug"))
		if !ok || p.Status != "active" {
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
			Visible     *bool   `json:"visible"`
			AskAgain    bool    `json:"ask_again"`
			Contact     *string `json:"contact"`
			ContactCall bool    `json:"contact_call"`
			ContactText bool    `json:"contact_text"`
		}
		decodeErr := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req)

		var kindName string
		var newly []helpNewlyAsked
		var dropped []helpDropped
		var mine []helpMine
		if !helpWrite(db, w, "ask to volunteer for "+kindID, func(tx *sql.Tx) error {
			// The kind first, so a kind that is not this patch's, or not
			// taking asks, is the 404 whatever the body says.
			if err := tx.QueryRow(
				`SELECT k.name FROM help_kinds k WHERE k.id = ? AND k.node_id = ? AND `+helpKindTakesAsksSQL("k"), kindID, p.ID,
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

			var contact *string
			if req.Contact != nil {
				c, err := cleanHelpLine(*req.Contact, "A way to reach you", 0, maxHelpRecipientContact)
				if err != nil {
					return err
				}
				contact = &c
			}

			now := time.Now().UTC()
			ask := helpAsk{KindID: kindID, UserID: user.ID, Keys: keys, Names: names, AskAgain: req.AskAgain}
			var rowChanged, areasChanged, answersChanged, contactChanged bool
			if ask.VolunteerID, rowChanged, err = helpVolunteerRow(tx, kindID, user.ID, req.Visible); err != nil {
				return err
			}
			if contactChanged, err = helpSetVolunteerContact(tx, ask.VolunteerID, contact, req.ContactCall, req.ContactText); err != nil {
				return err
			}
			if newly, areasChanged, err = helpSetAskAreas(tx, ask, now); err != nil {
				return err
			}
			if answersChanged, err = helpSetAnswers(tx, ask.VolunteerID, questions, cleaned); err != nil {
				return err
			}
			// An approved area taken off the ask takes them off the requests
			// there they have not given yet.
			if dropped, err = helpDropUnapprovedTx(tx, p.ID, user.ID, kindID); err != nil {
				return err
			}
			// Last, so only a save that would stand spends an allowance,
			// as for a trust request: one refused above costs nothing, and
			// one that changes nothing writes nothing to be rationed.
			if (rowChanged || areasChanged || answersChanged || contactChanged) && !middleware.HelpVolunteerRateLimit(r) {
				return errHelpRefused{http.StatusTooManyRequests, "You have saved this several times just now. Try again in a few minutes."}
			}
			if newly, err = helpRingsDue(tx, user.ID, p.ID, kindID, newly, now); err != nil {
				return err
			}
			mine, err = helpMineOf(tx, user.ID, p.ID, kindID)
			return err
		}) {
			return
		}
		if len(newly) > 0 {
			notifyHelpVolunteerAsked(db, p, kindID, kindName, user.ID, personNameIn(db, user, p.ID), newly)
		}
		notifyHelpDropped(db, user, user.ID, dropped, false)
		if len(mine) != 1 {
			log.Printf("ask to volunteer for %s: read back %d asks", kindID, len(mine))
			http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
			return
		}
		writeHelpJSON(w, http.StatusOK, mine[0])
	}
}
