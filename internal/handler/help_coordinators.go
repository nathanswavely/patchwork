package handler

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// A coordinator is a grant on one kind of help, given by the patch's admins
// to an active member or admin of the patch, and never a role
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// decision 3). Where the patch keeps areas the grant may name the ones it
// covers (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decision 3). A grant that covers all areas also takes the requests that
// name none.
//
// The grant ends with the membership, by the triggers in the migration, so
// no way out of a patch has to remember it.

// A kind's coordinators are the people who read its requests, not a
// committee of the whole.
const maxHelpCoordinators = 30

type helpCoordinatorInput struct {
	UserID   string   `json:"user_id"`
	AllAreas bool     `json:"all_areas"`
	AreaIDs  []string `json:"area_ids"`
}

// SetHelpCoordinators handles PUT
// /api/v1/nodes/{slug}/help/kinds/{id}/coordinators: the whole set of one
// kind's coordinators. A person left out loses the grant; a grant that
// already existed keeps who gave it and when, whatever else about it
// changes.
func SetHelpCoordinators(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := helpManager(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}
		kindID := r.PathValue("id")
		var req struct {
			Coordinators []helpCoordinatorInput `json:"coordinators"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		// The whole set, so a body that leaves the key out is not read as
		// "nobody": that would end every grant on a slip.
		if req.Coordinators == nil {
			writeJSONError(w, http.StatusBadRequest, "send the whole list of coordinators, or an empty list for none")
			return
		}

		var coordinators []model.HelpCoordinator
		granted, ended := []string{}, []string{}
		if !helpWrite(db, w, "set help coordinators for "+kindID, func(tx *sql.Tx) error {
			if _, found, err := helpKindOf(tx, nodeID, kindID); err != nil {
				return err
			} else if !found {
				return sql.ErrNoRows
			}
			if len(req.Coordinators) > maxHelpCoordinators {
				return helpBad("a kind of help can have at most %d coordinators", maxHelpCoordinators)
			}
			// One question for every id sent, so an id that names nobody,
			// an account outside the patch, a follower and a person who
			// left all get the same sentence, which says nothing about any
			// account.
			eligible, err := helpGrantable(tx, nodeID)
			if err != nil {
				return err
			}
			areas, err := idsOf(tx, `SELECT id FROM help_areas WHERE node_id = ?`, nodeID)
			if err != nil {
				return err
			}
			existing, err := idsOf(tx, `SELECT user_id FROM help_kind_coordinators WHERE kind_id = ?`, kindID)
			if err != nil {
				return err
			}

			named := map[string]bool{}
			cleaned := make([]helpCoordinatorInput, 0, len(req.Coordinators))
			for _, in := range req.Coordinators {
				in.UserID = strings.TrimSpace(in.UserID)
				if !eligible[in.UserID] {
					return helpBad("a coordinator has to be an active member or admin of this patch")
				}
				if named[in.UserID] {
					return helpBad("a person can be listed as a coordinator of a kind of help only once")
				}
				named[in.UserID] = true
				if in.AllAreas {
					// Every area, and the requests that name none: the
					// list sent with it says nothing more.
					in.AreaIDs = nil
				} else {
					seen := map[string]bool{}
					ids := make([]string, 0, len(in.AreaIDs))
					for _, id := range in.AreaIDs {
						if !areas[id] {
							return helpBad("that area is not one of this patch's")
						}
						if !seen[id] {
							seen[id] = true
							ids = append(ids, id)
						}
					}
					if len(ids) == 0 {
						return helpBad("a coordinator covers all areas or at least one named area")
					}
					in.AreaIDs = ids
				}
				cleaned = append(cleaned, in)
			}

			for id := range existing {
				if named[id] {
					continue
				}
				if _, err := tx.Exec(
					`DELETE FROM help_kind_coordinators WHERE kind_id = ? AND user_id = ?`, kindID, id); err != nil {
					return err
				}
				ended = append(ended, id)
			}
			now := time.Now().UTC().Format(time.RFC3339)
			for _, c := range cleaned {
				if existing[c.UserID] {
					_, err = tx.Exec(
						`UPDATE help_kind_coordinators SET all_areas = ? WHERE kind_id = ? AND user_id = ?`,
						c.AllAreas, kindID, c.UserID)
				} else {
					granted = append(granted, c.UserID)
					_, err = tx.Exec(
						`INSERT INTO help_kind_coordinators (kind_id, user_id, all_areas, granted_by, granted_at)
						 VALUES (?, ?, ?, ?, ?)`,
						kindID, c.UserID, c.AllAreas, user.ID, now)
				}
				if err != nil {
					return err
				}
				if _, err := tx.Exec(
					`DELETE FROM help_coordinator_areas WHERE kind_id = ? AND user_id = ?`, kindID, c.UserID); err != nil {
					return err
				}
				for _, areaID := range c.AreaIDs {
					if _, err := tx.Exec(
						`INSERT INTO help_coordinator_areas (kind_id, user_id, area_id) VALUES (?, ?, ?)`,
						kindID, c.UserID, areaID); err != nil {
						return err
					}
				}
			}
			coordinators, err = helpCoordinatorsOf(tx, kindID)
			return err
		}) {
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "help.coordinators_set", "help_kind", kindID,
			map[string]any{"node_id": nodeID, "kind_id": kindID, "count": len(coordinators),
				"granted": granted, "ended": ended}, clientIP(r))
		writeHelpJSON(w, http.StatusOK, map[string]any{"coordinators": coordinators})
	}
}
