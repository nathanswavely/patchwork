package handler

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// A person's own ways back from an ask to volunteer
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decision 4): stepping back for good, and pausing for a while. Neither asks
// anything of anybody, so neither is refused for a ban, a moved patch or a
// kind that no longer takes asks.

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
		// Stepping back takes them off the requests of this kind they have
		// not given yet (helpDropUnapprovedTx), in the same transaction, and
		// the coordinators of each are told a volunteer can no longer help.
		var dropped []helpDropped
		if !helpWrite(db, w, "step back from "+kindID, func(tx *sql.Tx) error {
			if _, err := tx.Exec(`DELETE FROM help_volunteers WHERE kind_id = ? AND user_id = ?`, kindID, user.ID); err != nil {
				return err
			}
			var err error
			dropped, err = helpDropUnapprovedTx(tx, p.ID, user.ID, kindID)
			return err
		}) {
			return
		}
		notifyHelpDropped(db, user, user.ID, dropped, false)
		writeHelpJSON(w, http.StatusOK, map[string]string{"status": "stepped_back"})
	}
}

// PauseHelpVolunteer handles POST
// /api/v1/nodes/{slug}/help/kinds/{id}/volunteer/pause, body
// {"paused": bool}: the caller steps back from their ask for a while, or
// comes back, keeping everything it holds. It is a request of its own so
// that pausing checks nothing about the ask and rewrites no answer: an ask
// made before the patch added an area or a required question can still be
// paused. The caller's own row only, and a 404 where they have none. Like
// stepping back it asks nothing of anybody, so a closed kind, a ban and a
// moved patch do not refuse it. The answer is the caller's `mine` entry.
func PauseHelpVolunteer(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		p, ok := helpPatchOf(db, r.PathValue("slug"))
		if !ok {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		kindID := r.PathValue("id")
		var req struct {
			Paused *bool `json:"paused"`
		}
		decodeErr := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req)
		var mine []helpMine
		if !helpWrite(db, w, "pause volunteering for "+kindID, func(tx *sql.Tx) error {
			var id string
			if err := tx.QueryRow(
				`SELECT v.id FROM help_volunteers v JOIN help_kinds k ON k.id = v.kind_id
				  WHERE v.kind_id = ? AND v.user_id = ? AND k.node_id = ?`, kindID, user.ID, p.ID,
			).Scan(&id); err != nil {
				return err
			}
			if decodeErr != nil || req.Paused == nil {
				return helpBad("paused is true or false")
			}
			var err error
			if *req.Paused {
				_, err = tx.Exec(`UPDATE help_volunteers SET paused_at = COALESCE(paused_at, ?) WHERE id = ?`,
					time.Now().UTC().Format(time.RFC3339), id)
			} else {
				_, err = tx.Exec(`UPDATE help_volunteers SET paused_at = NULL WHERE id = ?`, id)
			}
			if err != nil {
				return err
			}
			mine, err = helpMineOf(tx, user.ID, p.ID, kindID)
			return err
		}) {
			return
		}
		if len(mine) != 1 {
			log.Printf("pause volunteering for %s: read back %d asks", kindID, len(mine))
			http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
			return
		}
		writeHelpJSON(w, http.StatusOK, mine[0])
	}
}
