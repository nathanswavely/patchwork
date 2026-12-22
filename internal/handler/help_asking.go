package handler

import (
	"log"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// helpAskingKind is a kind of help as a member about to ask for it reads
// it: its name, what it is, and the patch's "Before you ask" text.
type helpAskingKind struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	GuidelinesAsk string `json:"guidelines_ask"`
}

// helpAskingKindsOf returns the kinds of help a patch takes requests for
// from the person, in the admins' order: the ones helpMayAskFor would let
// them ask. A kind that is switched off, or takes requests from nobody, is
// not among them.
func helpAskingKindsOf(q sqlExecutor, userID, nodeID string) ([]helpAskingKind, error) {
	out := []helpAskingKind{}
	rows, err := q.Query(
		`SELECT k.id, k.name, k.description, k.guidelines_ask FROM help_kinds k
		  WHERE k.node_id = ? AND `+helpKindTakesRequestsSQL("k")+` ORDER BY k.position, k.id`, nodeID)
	if err != nil {
		return out, err
	}
	all := []helpAskingKind{}
	for rows.Next() {
		var k helpAskingKind
		if err := rows.Scan(&k.ID, &k.Name, &k.Description, &k.GuidelinesAsk); err != nil {
			_ = rows.Close()
			return out, err
		}
		all = append(all, k)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return out, err
	}
	_ = rows.Close()
	// The rule for who may ask is written once, in helpMayAskFor, and the
	// request's own door asks it too.
	for _, k := range all {
		may, err := helpMayAskFor(q, userID, k.ID)
		if err != nil {
			return out, err
		}
		if may {
			out = append(out, k)
		}
	}
	return out, nil
}

// GetHelpAsking handles GET /api/v1/nodes/{slug}/help/asking: what a member
// needs to ask the patch for a hand, which is the kinds of help they may ask
// for, each with its "Before you ask" text, and the patch's areas. It is for
// the patch's active members and admins, as the list of a member's own
// requests is, and a patch none of whose kinds takes requests publishes no
// areas here.
func GetHelpAsking(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		p, ok := helpPatchOf(db, r.PathValue("slug"))
		if !ok {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		if member, _ := helpStanding(db, user.ID, p.ID); !member {
			writeJSONError(w, http.StatusForbidden, "This is for members of the patch.")
			return
		}
		kinds, areas := []helpAskingKind{}, []helpAreaOut{}
		if p.Status == "active" {
			var err error
			if kinds, err = helpAskingKindsOf(db, user.ID, p.ID); err == nil && len(kinds) > 0 {
				areas, err = helpAreasOut(db, p.ID)
			}
			if err != nil {
				log.Printf("help asking of %s: %v", p.ID, err)
				http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
				return
			}
		}
		writeHelpJSON(w, http.StatusOK, map[string]any{
			"kinds": kinds,
			"areas": areas,
			"viewer": map[string]bool{
				"member":  true,
				"may_ask": len(kinds) > 0,
			},
		})
	}
}
