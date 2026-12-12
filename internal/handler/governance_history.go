package handler

import (
	"encoding/json"
	"net/http"

	"log"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
)

// GetGovernanceVersions handles GET /api/v1/governance/{id}/versions.
// Returns the git commit history for the governance document's file.
func GetGovernanceVersions(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		docID := r.PathValue("id")

		// Get the doc to find the node and derive the filename
		var nodeID, title, visibility string
		err := db.QueryRow("SELECT node_id, title, visibility FROM governance_docs WHERE id = ?"+onLivePatch("governance_docs.node_id"), docID).Scan(&nodeID, &title, &visibility)
		if err != nil {
			http.Error(w, `{"error":"governance doc not found"}`, http.StatusNotFound)
			return
		}
		// History carries the same text as the doc, so it wears the same gate.
		if visibility != "public" && !canReadPatchDocs(db, r, nodeID) {
			http.Error(w, `{"error":"governance doc not found"}`, http.StatusNotFound)
			return
		}

		// Derive filename from title (same logic as seed: slugify + .md)
		filename := governanceFilename(title)

		// Get git history
		dataDir := governance.GetDataDir()
		if dataDir == "" {
			// No governance repos configured — return empty
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(map[string]interface{}{"items": []interface{}{}}); err != nil {
				log.Printf("governance: writing empty history for doc %s: %v", docID, err)
			}
			return
		}

		history, err := governance.GetHistory(dataDir, nodeID, filename)
		if err != nil {
			// Repo might not exist — return empty
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(map[string]interface{}{"items": []interface{}{}}); err != nil {
				log.Printf("governance: writing empty history for doc %s: %v", docID, err)
			}
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"items":    history,
			"filename": filename,
		}); err != nil {
			log.Printf("governance: writing history for doc %s: %v", docID, err)
		}
	}
}

// GetGovernanceDiff handles GET /api/v1/governance/{id}/diff?from={sha}&to={sha}.
// Returns the word-level diff between two git versions of a governance doc,
// for the version-compare UI.
func GetGovernanceDiff(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		docID := r.PathValue("id")
		fromSHA := r.URL.Query().Get("from")
		toSHA := r.URL.Query().Get("to")
		if fromSHA == "" || toSHA == "" {
			http.Error(w, `{"error":"from and to query params are required"}`, http.StatusBadRequest)
			return
		}

		var nodeID, title, visibility string
		err := db.QueryRow("SELECT node_id, title, visibility FROM governance_docs WHERE id = ?"+onLivePatch("governance_docs.node_id"), docID).Scan(&nodeID, &title, &visibility)
		if err != nil {
			http.Error(w, `{"error":"governance doc not found"}`, http.StatusNotFound)
			return
		}
		if visibility != "public" && !canReadPatchDocs(db, r, nodeID) {
			http.Error(w, `{"error":"governance doc not found"}`, http.StatusNotFound)
			return
		}

		dataDir := governance.GetDataDir()
		if dataDir == "" {
			http.Error(w, `{"error":"governance repos not configured"}`, http.StatusNotFound)
			return
		}

		diff, err := governance.GetDiff(dataDir, nodeID, governanceFilename(title), fromSHA, toSHA)
		if err != nil {
			http.Error(w, `{"error":"version not found"}`, http.StatusNotFound)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(diff); err != nil {
			log.Printf("governance: writing diff for doc %s: %v", docID, err)
		}
	}
}
