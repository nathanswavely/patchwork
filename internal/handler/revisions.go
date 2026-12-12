package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// ListRevisions handles GET /api/v1/proposals/{id}/revisions.
func ListRevisions(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		proposalID := r.PathValue("id")

		// Revisions snapshot the proposed charter text, so they inherit the
		// target charter's visibility (docs/adr/036), and live-node gating.
		var revNodeID, revTargetDoc string
		err := db.QueryRow(
			`SELECT p.node_id, COALESCE(p.target_doc,'')
			 FROM proposals p JOIN nodes n ON n.id = p.node_id
			 WHERE p.id = ? AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`,
			proposalID,
		).Scan(&revNodeID, &revTargetDoc)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				http.Error(w, `{"error":"proposal not found"}`, http.StatusNotFound)
				return
			}
			http.Error(w, `{"error":"failed to list revisions"}`, http.StatusInternalServerError)
			return
		}
		// A proposal's earlier drafts are the proposal, so they answer to its
		// read gate: the record's setting, and the room for a removal.
		if !canReadProposal(db, r, revNodeID, proposalID) {
			http.Error(w, `{"error":"proposal not found"}`, http.StatusNotFound)
			return
		}
		docTextHidden := hiddenDocRedactor(db, r, revNodeID)(revTargetDoc)

		rows, err := db.Query(
			`SELECT r.id, r.proposal_id, r.title, r.body, COALESCE(r.proposed_body,''), r.revision_number, r.author_id, r.change_note, r.created_at,
			 `+patchNameExpr("u", "(SELECT pp.node_id FROM proposals pp WHERE pp.id = r.proposal_id)")+` as author_name,
			 `+usernameExpr("u")+`, `+ownPatchNameExpr("u", "(SELECT pp.node_id FROM proposals pp WHERE pp.id = r.proposal_id)")+`
			 FROM proposal_revisions r
			 LEFT JOIN users u ON u.id = r.author_id
			 WHERE r.proposal_id = ?
			 ORDER BY r.revision_number ASC`, proposalID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to list revisions"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		type revisionItem struct {
			ID             string `json:"id"`
			ProposalID     string `json:"proposal_id"`
			Title          string `json:"title"`
			Body           string `json:"body"`
			ProposedBody   string `json:"proposed_body,omitempty"`
			RevisionNumber int    `json:"revision_number"`
			AuthorID       string `json:"author_id"`
			AuthorName     string `json:"author_name"`
			// The handle and the name set for this patch, so the history
			// names an author the way the comments do.
			AuthorUsername  string `json:"author_username"`
			AuthorPatchName string `json:"author_patch_name"`
			ChangeNote      string `json:"change_note"`
			CreatedAt       string `json:"created_at"`
		}

		var revisions []revisionItem
		for rows.Next() {
			var rev revisionItem
			if err := rows.Scan(&rev.ID, &rev.ProposalID, &rev.Title, &rev.Body, &rev.ProposedBody, &rev.RevisionNumber, &rev.AuthorID, &rev.ChangeNote, &rev.CreatedAt, &rev.AuthorName, &rev.AuthorUsername, &rev.AuthorPatchName); err != nil {
				continue
			}
			if docTextHidden {
				rev.ProposedBody = ""
			}
			revisions = append(revisions, rev)
		}
		if revisions == nil {
			revisions = []revisionItem{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"items": revisions,
		})
	}
}

// CreateRevision handles POST /api/v1/proposals/{id}/revisions.
func CreateRevision(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		proposalID := r.PathValue("id")

		// Get proposal details.
		var authorID, nodeID, status, currentTitle, currentBody string
		var currentProposedBody, targetDoc, proposedBranch string
		var seatsContested int
		err := db.QueryRow(
			`SELECT p.author_id, p.node_id, p.status, p.title, p.body, COALESCE(p.proposed_body,''), COALESCE(p.target_doc,''), COALESCE(p.proposed_branch,''), p.seats_contested
			 FROM proposals p JOIN nodes n ON n.id = p.node_id
			 WHERE p.id = ? AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`, proposalID,
		).Scan(&authorID, &nodeID, &status, &currentTitle, &currentBody, &currentProposedBody, &targetDoc, &proposedBranch, &seatsContested)
		if err != nil {
			http.Error(w, `{"error":"proposal not found"}`, http.StatusNotFound)
			return
		}

		if user.ID != authorID {
			http.Error(w, `{"error":"only the author can create revisions"}`, http.StatusForbidden)
			return
		}

		if status != "open" {
			http.Error(w, `{"error":"can only revise open proposals"}`, http.StatusBadRequest)
			return
		}

		// An election's author is a stand-in for the calendar that opened it
		// (docs/adr/051), so it carries no author's power to reword the
		// contest, for the reason it carries none to withdraw it.
		if seatsContested > 0 {
			http.Error(w, `{"error":"an election cannot be revised: the calendar opens it (docs/adr/051)"}`, http.StatusConflict)
			return
		}

		var req struct {
			Title        *string `json:"title"`
			Body         *string `json:"body"`
			ProposedBody *string `json:"proposed_body"`
			ChangeNote   string  `json:"change_note"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		req.ChangeNote = strings.TrimSpace(req.ChangeNote)
		if req.ChangeNote == "" {
			http.Error(w, `{"error":"change_note is required"}`, http.StatusBadRequest)
			return
		}
		// This is the only way a proposal's text is written after creation, so
		// it holds the one rule creation holds about a title.
		if req.Title != nil {
			trimmed := strings.TrimSpace(*req.Title)
			if trimmed == "" {
				http.Error(w, `{"error":"title is required"}`, http.StatusBadRequest)
				return
			}
			req.Title = &trimmed
		}
		// The same check a rules proposal meets when it is created: a
		// revision is the other way its text is written.
		if req.ProposedBody != nil && (targetDoc == rulesFilename || targetDoc == "Governance Rules") {
			if msg := venueNoteProblem(*req.ProposedBody); msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
		}

		// Get current max revision number.
		var maxRevision int
		db.QueryRow("SELECT COALESCE(MAX(revision_number), 0) FROM proposal_revisions WHERE proposal_id = ?", proposalID).Scan(&maxRevision)
		nextRevision := maxRevision + 1

		// Snapshot the current proposal state as a revision.
		revID := auth.NewUUIDv7()
		_, err = db.Exec(
			`INSERT INTO proposal_revisions (id, proposal_id, title, body, proposed_body, revision_number, author_id, change_note)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			revID, proposalID, currentTitle, currentBody, currentProposedBody, nextRevision, user.ID, req.ChangeNote,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to create revision"}`, http.StatusInternalServerError)
			return
		}

		// Update the proposal with new values.
		var setClauses []string
		var args []interface{}
		if req.Title != nil {
			setClauses = append(setClauses, "title = ?")
			args = append(args, *req.Title)
		}
		if req.Body != nil {
			setClauses = append(setClauses, "body = ?")
			args = append(args, *req.Body)
		}
		if req.ProposedBody != nil {
			setClauses = append(setClauses, "proposed_body = ?")
			args = append(args, *req.ProposedBody)
		}

		if len(setClauses) > 0 {
			setClauses = append(setClauses, "updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')")
			args = append(args, proposalID)
			_, err = db.Exec(
				"UPDATE proposals SET "+join(setClauses, ", ")+" WHERE id = ?",
				args...,
			)
			if err != nil {
				http.Error(w, `{"error":"failed to update proposal"}`, http.StatusInternalServerError)
				return
			}
		}

		// If this is an amendment with a git branch, update the branch.
		if req.ProposedBody != nil && targetDoc != "" && proposedBranch != "" {
			governance.DeleteBranch(governance.GetDataDir(), nodeID, proposedBranch)
			revName, revEmail := commitIdentity(user)
			governance.CreateBranch(governance.GetDataDir(), nodeID, proposedBranch, targetDoc, *req.ProposedBody, revName, revEmail, req.ChangeNote)
		}

		auth.LogAuditEvent(db, user.ID, "proposal.revise", "proposal", proposalID, `{"revision_number":`+json.Number(itoa(nextRevision)).String()+`}`, clientIP(r))

		// Return the updated proposal.
		var p map[string]interface{}
		var title, body, proposedBody, updatedAt string
		db.QueryRow(
			`SELECT title, body, COALESCE(proposed_body,''), updated_at FROM proposals WHERE id = ?`, proposalID,
		).Scan(&title, &body, &proposedBody, &updatedAt)

		p = map[string]interface{}{
			"id":              proposalID,
			"title":           title,
			"body":            body,
			"proposed_body":   proposedBody,
			"updated_at":      updatedAt,
			"revision_number": nextRevision,
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(p)
	}
}

// itoa converts an int to a string without importing strconv.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	neg := false
	if n < 0 {
		neg = true
		n = -n
	}
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	if neg {
		s = "-" + s
	}
	return s
}
