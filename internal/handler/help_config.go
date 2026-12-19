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
	"unicode"
	"unicode/utf8"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// A patch's admins set up the help it gives: a list of areas and its kinds
// of help
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).
// Who may call any of this is helpRoom and helpManager, in help_room.go;
// a kind's coordinators are in help_coordinators.go.
const (
	// A city's neighborhoods, not its street corners.
	maxHelpAreas    = 40
	maxHelpAreaName = 60
	// A patch offers a handful of things, each of which somebody coordinates.
	maxHelpKinds           = 12
	maxHelpKindName        = 60
	maxHelpKindDescription = 500
	// The guidelines are a page a person reads before going on, not a
	// handbook.
	maxHelpGuidelines = 4000
	// "A short list of questions" (decision 5 of the amending record).
	maxHelpQuestions      = 5
	maxHelpQuestionPrompt = 200
)

// helpNotSure is the entry every list of areas ends with, for a recipient
// who cannot name theirs. It is the absence of an area and never a row, so a
// patch cannot keep an area by that name beside it.
const helpNotSure = "Not sure"

// errHelpInput carries a message for a 400 out of a transaction.
type errHelpInput struct{ msg string }

func (e errHelpInput) Error() string { return e.msg }

func helpBad(format string, args ...any) error {
	return errHelpInput{fmt.Sprintf(format, args...)}
}

// errHelpRefused carries a status and a message out of a transaction, for a
// request that is well formed and refused by where things stand: a 409, or
// a 429 for one made too often.
type errHelpRefused struct {
	status int
	msg    string
}

func (e errHelpRefused) Error() string { return e.msg }

// helpWrite runs fn in one transaction and answers for its failure: a
// helpBad is a 400 with its message, an errHelpRefused its own status and
// message, sql.ErrNoRows is the room's 404 (a kind
// that is not this patch's), and anything else is a 500. It reports whether
// the write committed.
func helpWrite(db *database.DB, w http.ResponseWriter, what string, fn func(tx *sql.Tx) error) bool {
	tx, err := db.Begin()
	if err == nil {
		defer func() { _ = tx.Rollback() }()
		if err = fn(tx); err == nil {
			err = tx.Commit()
		}
	}
	if err == nil {
		return true
	}
	var bad errHelpInput
	var refused errHelpRefused
	switch {
	case errors.As(err, &bad):
		writeJSONError(w, http.StatusBadRequest, bad.msg)
	case errors.As(err, &refused):
		writeJSONError(w, refused.status, refused.msg)
	case errors.Is(err, sql.ErrNoRows):
		http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
	default:
		log.Printf("%s: %v", what, err)
		http.Error(w, `{"error":"failed to save"}`, http.StatusInternalServerError)
	}
	return false
}

// cleanHelpLine returns a short shown text (a name, a description, a
// question) ready to store: cleaned as every shown text is, and within its
// length. min is 0 or 1.
func cleanHelpLine(raw, what string, min, max int) (string, error) {
	s, err := cleanShownText(raw, what)
	if err != nil {
		return "", helpBad("%s", err.Error())
	}
	if n := len([]rune(s)); n < min {
		return "", helpBad("%s cannot be empty", what)
	} else if n > max {
		return "", helpBad("%s can be at most %d characters", what, max)
	}
	return s, nil
}

// helpLineEndings turns every way of ending a line into a newline. The
// Unicode line and paragraph separators are among them: neither is a control
// character, so left alone they would be stored and break a line wherever
// the text is later put inside a script or a feed.
var helpLineEndings = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n")

// cleanHelpText returns a text that keeps its line breaks ready to store: a
// kind's description, or one of its two guidelines. Plain text, so it is not
// passed through cleanShownText, which folds every space into one. Line
// endings become newlines and the whole is trimmed. What cleanShownText
// refuses or drops is refused or dropped here too, since these are the
// texts a help page will show: a control character that is not a newline or
// a tab and a private-use character are refused, and a character that draws
// nothing (a zero-width space, a direction override) is dropped.
func cleanHelpText(raw, what string, max int) (string, error) {
	if !utf8.ValidString(raw) {
		return "", helpBad("%s must be valid text", what)
	}
	var b strings.Builder
	for _, r := range helpLineEndings.Replace(raw) {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case unicode.IsControl(r), unicode.Is(unicode.Co, r):
			return "", helpBad("%s cannot hold control characters", what)
		case drawsNothing(r):
			// dropped
		default:
			b.WriteRune(r)
		}
	}
	s := strings.TrimSpace(b.String())
	if len([]rune(s)) > max {
		return "", helpBad("%s can be at most %d characters", what, max)
	}
	return s, nil
}

// idsOf reads a one-column query of ids into a set.
func idsOf(q sqlExecutor, query string, args ...any) (map[string]bool, error) {
	out := map[string]bool{}
	rows, err := q.Query(query, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return out, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// SetHelpAreas handles PUT /api/v1/nodes/{slug}/help/areas: the whole list
// of a patch's areas, in the order sent. An entry carrying an id keeps its
// row, one without is added, and a row left out is removed, which takes it
// out of every coordinator's grant.
func SetHelpAreas(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := helpManager(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}
		var req struct {
			Areas []model.HelpArea `json:"areas"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		// The whole list, so a body that leaves the key out is not read as
		// "no areas": that would remove every area on a slip.
		if req.Areas == nil {
			writeJSONError(w, http.StatusBadRequest, "send the whole list of areas, or an empty list for none")
			return
		}

		var areas []model.HelpArea
		var added, removed int
		// Requests still waiting in an area removed now sit under "Not
		// sure" (the schema's ON DELETE SET NULL), and whoever covers that
		// is told: one notice per kind, a request of it and how many.
		moved, movedCount := map[string]string{}, map[string]int{}
		if !helpWrite(db, w, "set help areas for "+nodeID, func(tx *sql.Tx) error {
			if len(req.Areas) > maxHelpAreas {
				return helpBad("a patch can keep at most %d areas", maxHelpAreas)
			}
			existing, err := idsOf(tx, `SELECT id FROM help_areas WHERE node_id = ?`, nodeID)
			if err != nil {
				return err
			}
			cleaned := make([]model.HelpArea, 0, len(req.Areas))
			kept, names := map[string]bool{}, map[string]bool{}
			for _, in := range req.Areas {
				a := model.HelpArea{ID: strings.TrimSpace(in.ID)}
				if a.Name, err = cleanHelpLine(in.Name, "an area's name", 1, maxHelpAreaName); err != nil {
					return err
				}
				key := foldShownText(a.Name)
				if key == foldShownText(helpNotSure) {
					return helpBad("%q is already the last choice on every list of areas, so an area cannot be called that", helpNotSure)
				}
				if names[key] {
					return helpBad("two areas cannot share the name %q", a.Name)
				}
				names[key] = true
				if a.ID != "" {
					// An id from another patch is not found here rather
					// than moved here, and an id sent twice names one row.
					if !existing[a.ID] || kept[a.ID] {
						return helpBad("that area is not one of this patch's")
					}
					kept[a.ID] = true
				}
				cleaned = append(cleaned, a)
			}

			now := time.Now().UTC().Format(time.RFC3339)
			for id := range existing {
				if kept[id] {
					continue
				}
				if err := helpRequestsInArea(tx, id, moved, movedCount); err != nil {
					return err
				}
				if _, err := tx.Exec(`DELETE FROM help_areas WHERE id = ? AND node_id = ?`, id, nodeID); err != nil {
					return err
				}
				removed++
			}
			for i, a := range cleaned {
				if a.ID != "" {
					_, err = tx.Exec(
						`UPDATE help_areas SET name = ?, position = ?, updated_at = ? WHERE id = ? AND node_id = ?`,
						a.Name, i, now, a.ID, nodeID)
				} else {
					added++
					_, err = tx.Exec(
						`INSERT INTO help_areas (id, node_id, name, position, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
						auth.NewUUIDv7(), nodeID, a.Name, i, now, now)
				}
				if err != nil {
					return err
				}
			}
			// A grant that named an area now gone loses it by the schema's
			// cascade. One that named only such areas is left naming none:
			// it covers nothing until the admins say what it covers, which
			// is theirs to say and not this handler's to guess.
			areas, err = helpAreasOf(tx, nodeID)
			return err
		}) {
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "help.areas_set", "node", nodeID,
			map[string]any{"node_id": nodeID, "count": len(areas), "added": added, "removed": removed}, clientIP(r))
		notifyHelpRequestsMovedToNotSure(db, user.ID, moved, movedCount)
		writeHelpJSON(w, http.StatusOK, map[string]any{"areas": areas})
	}
}

// helpKindNameTaken reports whether another kind of this patch already has
// the name, compared as shown texts are and never by COLLATE NOCASE.
func helpKindNameTaken(q sqlExecutor, nodeID, exceptID, name string) (bool, error) {
	rows, err := q.Query(`SELECT name FROM help_kinds WHERE node_id = ? AND id <> ?`, nodeID, exceptID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	key := foldShownText(name)
	for rows.Next() {
		var other string
		if err := rows.Scan(&other); err != nil {
			return false, err
		}
		if foldShownText(other) == key {
			return true, nil
		}
	}
	return false, rows.Err()
}

// CreateHelpKind handles POST /api/v1/nodes/{slug}/help/kinds: a new kind of
// help, last in the patch's order, with no guidelines, questions or
// coordinators yet.
func CreateHelpKind(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := helpManager(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}
		var req struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		var kind model.HelpKind
		if !helpWrite(db, w, "create help kind for "+nodeID, func(tx *sql.Tx) error {
			name, err := cleanHelpLine(req.Name, "a kind of help's name", 1, maxHelpKindName)
			if err != nil {
				return err
			}
			description, err := cleanHelpText(req.Description, "a kind of help's description", maxHelpKindDescription)
			if err != nil {
				return err
			}
			var count, last int
			if err := tx.QueryRow(
				`SELECT COUNT(*), COALESCE(MAX(position), -1) FROM help_kinds WHERE node_id = ?`, nodeID,
			).Scan(&count, &last); err != nil {
				return err
			}
			if count >= maxHelpKinds {
				return helpBad("a patch can offer at most %d kinds of help", maxHelpKinds)
			}
			if taken, err := helpKindNameTaken(tx, nodeID, "", name); err != nil {
				return err
			} else if taken {
				return helpBad("this patch already has a kind of help called %q", name)
			}
			id := auth.NewUUIDv7()
			now := time.Now().UTC().Format(time.RFC3339)
			if _, err := tx.Exec(
				`INSERT INTO help_kinds (id, node_id, name, description, position, created_at, updated_at)
				 VALUES (?, ?, ?, ?, ?, ?, ?)`,
				id, nodeID, name, description, last+1, now, now); err != nil {
				return err
			}
			var found bool
			if kind, found, err = helpKindOf(tx, nodeID, id); err == nil && !found {
				err = sql.ErrNoRows
			}
			return err
		}) {
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "help.kind_create", "help_kind", kind.ID,
			map[string]any{"node_id": nodeID, "kind_id": kind.ID}, clientIP(r))
		writeHelpJSON(w, http.StatusCreated, kind)
	}
}

// helpQuestionInput is one entry of a PATCH's questions. An id names a
// question the kind already asks; an entry without one is new.
type helpQuestionInput struct {
	ID       string `json:"id"`
	Prompt   string `json:"prompt"`
	Required bool   `json:"required"`
}

// setHelpQuestions replaces a kind's questions with the list sent, kept by
// id as areas are.
func setHelpQuestions(tx *sql.Tx, kindID string, in []helpQuestionInput, now string) error {
	if len(in) > maxHelpQuestions {
		return helpBad("a kind of help can ask at most %d questions", maxHelpQuestions)
	}
	existing, err := idsOf(tx, `SELECT id FROM help_kind_questions WHERE kind_id = ?`, kindID)
	if err != nil {
		return err
	}
	kept := map[string]bool{}
	cleaned := make([]helpQuestionInput, 0, len(in))
	for _, q := range in {
		q.ID = strings.TrimSpace(q.ID)
		if q.Prompt, err = cleanHelpLine(q.Prompt, "a question", 1, maxHelpQuestionPrompt); err != nil {
			return err
		}
		if q.ID != "" {
			if !existing[q.ID] || kept[q.ID] {
				return helpBad("that question is not one of this kind of help's")
			}
			kept[q.ID] = true
		}
		cleaned = append(cleaned, q)
	}
	for id := range existing {
		if kept[id] {
			continue
		}
		if _, err := tx.Exec(`DELETE FROM help_kind_questions WHERE id = ? AND kind_id = ?`, id, kindID); err != nil {
			return err
		}
	}
	for i, q := range cleaned {
		if q.ID != "" {
			_, err = tx.Exec(
				`UPDATE help_kind_questions SET prompt = ?, required = ?, position = ? WHERE id = ? AND kind_id = ?`,
				q.Prompt, q.Required, i, q.ID, kindID)
		} else {
			_, err = tx.Exec(
				`INSERT INTO help_kind_questions (id, kind_id, prompt, required, position, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
				auth.NewUUIDv7(), kindID, q.Prompt, q.Required, i, now)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// UpdateHelpKind handles PATCH /api/v1/nodes/{slug}/help/kinds/{id}. Any of
// name, description, active, volunteers_ask, asks_from, the two guidelines and
// questions (the whole list); a key left out keeps what is stored. The answer is the whole kind,
// every field, because the form spreads it back into its next save and a
// field dropped here would be reset there.
func UpdateHelpKind(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := helpManager(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}
		kindID := r.PathValue("id")
		var req struct {
			Name                *string              `json:"name"`
			Description         *string              `json:"description"`
			Active              *bool                `json:"active"`
			VolunteersAsk       *bool                `json:"volunteers_ask"`
			AsksFrom            *string              `json:"asks_from"`
			GuidelinesAsk       *string              `json:"guidelines_ask"`
			GuidelinesVolunteer *string              `json:"guidelines_volunteer"`
			Questions           *[]helpQuestionInput `json:"questions"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		var kind model.HelpKind
		var changed []string
		if !helpWrite(db, w, "update help kind "+kindID, func(tx *sql.Tx) error {
			// The kind is looked for before the body is judged: a kind of
			// another patch is a 404 whatever was sent with it.
			if _, found, err := helpKindOf(tx, nodeID, kindID); err != nil {
				return err
			} else if !found {
				return sql.ErrNoRows
			}
			sets, args := []string{}, []any{}
			set := func(column string, value any) {
				sets = append(sets, column+" = ?")
				args = append(args, value)
				changed = append(changed, column)
			}
			if req.Name != nil {
				name, err := cleanHelpLine(*req.Name, "a kind of help's name", 1, maxHelpKindName)
				if err != nil {
					return err
				}
				if taken, err := helpKindNameTaken(tx, nodeID, kindID, name); err != nil {
					return err
				} else if taken {
					return helpBad("this patch already has a kind of help called %q", name)
				}
				set("name", name)
			}
			if req.Description != nil {
				description, err := cleanHelpText(*req.Description, "a kind of help's description", maxHelpKindDescription)
				if err != nil {
					return err
				}
				set("description", description)
			}
			if req.Active != nil {
				set("active", *req.Active)
			}
			if req.VolunteersAsk != nil {
				set("volunteers_ask", *req.VolunteersAsk)
			}
			if req.AsksFrom != nil {
				if !validHelpAsksFrom(*req.AsksFrom) {
					return helpBad("asks_from is nobody or members")
				}
				set("asks_from", *req.AsksFrom)
			}
			if req.GuidelinesAsk != nil {
				text, err := cleanHelpText(*req.GuidelinesAsk, "the guidelines for a person asking", maxHelpGuidelines)
				if err != nil {
					return err
				}
				set("guidelines_ask", text)
			}
			if req.GuidelinesVolunteer != nil {
				text, err := cleanHelpText(*req.GuidelinesVolunteer, "the guidelines for a person volunteering", maxHelpGuidelines)
				if err != nil {
					return err
				}
				set("guidelines_volunteer", text)
			}
			now := time.Now().UTC().Format(time.RFC3339)
			if req.Questions != nil {
				if err := setHelpQuestions(tx, kindID, *req.Questions, now); err != nil {
					return err
				}
				changed = append(changed, "questions")
			}
			if len(changed) > 0 {
				sets, args = append(sets, "updated_at = ?"), append(args, now, kindID, nodeID)
				if _, err := tx.Exec(
					`UPDATE help_kinds SET `+strings.Join(sets, ", ")+` WHERE id = ? AND node_id = ?`, args...); err != nil {
					return err
				}
			}
			var found bool
			var err error
			if kind, found, err = helpKindOf(tx, nodeID, kindID); err == nil && !found {
				err = sql.ErrNoRows
			}
			return err
		}) {
			return
		}
		// Which fields were sent, never what they said: a guideline's text
		// is the patch's and the audit log is read by the instance's admins.
		auth.LogAuditEventJSON(db, user.ID, "help.kind_update", "help_kind", kindID,
			map[string]any{"node_id": nodeID, "kind_id": kindID, "fields": changed, "questions": len(kind.Questions)}, clientIP(r))
		writeHelpJSON(w, http.StatusOK, kind)
	}
}

// DeleteHelpKind handles DELETE /api/v1/nodes/{slug}/help/kinds/{id}. The
// kind's questions and its coordinators' grants go with it. A kind that has
// taken any request is a 409: it is switched off instead.
func DeleteHelpKind(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := helpManager(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}
		kindID := r.PathValue("id")
		if !helpWrite(db, w, "delete help kind "+kindID, func(tx *sql.Tx) error {
			// A kind that has taken a request keeps it: the request is a
			// record that outlives a change of mind, and the schema refuses
			// the delete (ON DELETE RESTRICT). Switching the kind off stops
			// it taking more.
			var asked bool
			if err := tx.QueryRow(
				`SELECT EXISTS (SELECT 1 FROM help_requests WHERE kind_id = ? AND node_id = ?)`, kindID, nodeID,
			).Scan(&asked); err != nil {
				return err
			}
			if asked {
				return errHelpRefused{http.StatusConflict, "Switch it off instead."}
			}
			res, err := tx.Exec(`DELETE FROM help_kinds WHERE id = ? AND node_id = ?`, kindID, nodeID)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n == 0 {
				return sql.ErrNoRows
			}
			return nil
		}) {
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "help.kind_delete", "help_kind", kindID,
			map[string]any{"node_id": nodeID, "kind_id": kindID}, clientIP(r))
		writeHelpJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
	}
}
