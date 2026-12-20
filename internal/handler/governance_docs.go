package handler

import (
	"encoding/json"
	"net/http"
	"strconv"

	"log"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// CreateGovernanceDoc handles POST /api/v1/nodes/{slug}/governance.
func CreateGovernanceDoc(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// A patch admin, or an instance admin holding no role here. The
		// second is the instance-admin reach docs/adr/115 decides should end
		// (custody, not rank) and deliberately leaves in place until issue
		// #286, as the operator's recovery hatch. It matches
		// UpdateGovernanceDoc and canReadPatchDocs on purpose: closing one
		// door of a shelf whose others stay open protects nothing, so this
		// changes with them, in #286, and not on its own. Distinct from the
		// proposal verbs (apply, decide), whose bypass docs/adr/092 removed
		// because a patch's *decision* was never the steward's to make.
		//
		// And, on a patch that decides outside Patchwork, any active member
		// (docs/adr/2026-11-11-a-member-can-file-the-minutes.md). Its minutes
		// are taken by whoever keeps them, and that is often not an admin: a
		// coalition's secretary looked everywhere for the "here" its page said
		// the minutes were posted to, and was the one person in the room who
		// could not write them (F-057). Filing a document changes nobody's
		// role and no rule, so it is not the kind of act docs/adr/017 gates.
		// Publishing is: a member's document is born members-only and an
		// admin decides whether the whole internet reads it.
		adminReach := user.Role == "admin" || userHasNodeRole(db, user.ID, nodeID, "admin")
		memberFiling := !adminReach &&
			userHasNodeRole(db, user.ID, nodeID, "member") && meetsElsewhere(db, nodeID)
		if !adminReach && !memberFiling {
			http.Error(w, `{"error":"admin access required"}`, http.StatusForbidden)
			return
		}

		var req struct {
			Title      string `json:"title"`
			Body       string `json:"body"`
			Visibility string `json:"visibility"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.Title == "" {
			http.Error(w, `{"error":"title is required"}`, http.StatusBadRequest)
			return
		}
		// Members-only unless the admin asks otherwise, here and in the DB
		// default: a charter is published deliberately (docs/adr/036).
		if req.Visibility == "" {
			req.Visibility = "members"
		}
		if !validDocVisibility(req.Visibility) {
			http.Error(w, `{"error":"visibility must be public or members"}`, http.StatusBadRequest)
			return
		}
		if memberFiling && req.Visibility != "members" {
			http.Error(w, `{"error":"a member's document starts members only: publishing it is an admin's decision"}`, http.StatusForbidden)
			return
		}
		// A new charter can't take the lining's identity: title→filename is
		// how DB rows and git files link (docs/adr/011), so a charter that
		// slugifies to the lining's filename would collide with it in the
		// repo and in the amendment flow (docs/adr/037).
		if governanceFilename(req.Title) == governanceFilename(DefaultLiningTitle) {
			http.Error(w, `{"error":"that title is reserved for the lining"}`, http.StatusBadRequest)
			return
		}

		id := auth.NewUUIDv7()
		_, err := db.Exec(
			`INSERT INTO governance_docs (id, node_id, title, body, visibility, created_by) VALUES (?, ?, ?, ?, ?, ?)`,
			id, nodeID, req.Title, req.Body, req.Visibility, user.ID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to create governance doc"}`, http.StatusInternalServerError)
			return
		}

		auth.LogAuditEventJSON(db, user.ID, "governance.create", "governance_doc", id,
			reachDetail(nil, actingWithoutRole(db, user, nodeID)), clientIP(r))

		var doc model.GovernanceDoc
		if err := db.QueryRow(governanceDocColumns+` WHERE id = ?`, id).Scan(
			&doc.ID, &doc.NodeID, &doc.Title, &doc.Body, &doc.Kind, &doc.Visibility, &doc.Version,
			&doc.CreatedBy, &doc.CreatedAt, &doc.UpdatedAt); err != nil {
			// The row is already written; only the answer cannot be built.
			log.Printf("governance: doc %s was created but reading it back failed: %v", id, err)
			http.Error(w, `{"error":"failed to create governance doc"}`, http.StatusInternalServerError)
			return
		}

		// Notify members about the new governance doc.
		var nodeNameN string
		if err := db.QueryRow("SELECT name FROM nodes WHERE id = ?", nodeID).Scan(&nodeNameN); err != nil {
			log.Printf("governance: reading name of patch %s for a new doc notification: %v", nodeID, err)
		}
		notify(notifications.Event{
			Type:     notifications.GovernanceDocUpdated,
			NodeID:   nodeID,
			NodeSlug: slug,
			NodeName: nodeNameN,
			ActorID:  user.ID,
			EntityID: id,
			Title:    "New governance document: " + req.Title,
			Link:     weblink.GovernanceDoc(slug, id),
		})

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if err := json.NewEncoder(w).Encode(doc); err != nil {
			log.Printf("governance: writing created doc %s: %v", id, err)
		}
	}
}

// ListGovernanceDocs handles GET /api/v1/nodes/{slug}/governance.
// Members-only docs are omitted for viewers who can't read them (docs/adr/036),
// so the route is mounted with AuthOptional rather than left anonymous.
func ListGovernanceDocs(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// Whether this viewer is being handed the whole shelf or only what
		// the patch published. The listing filter and the empty-state signal
		// below are the same fact asked once.
		readsAll := canReadPatchDocs(db, r, nodeID)

		query := governanceDocColumns + ` WHERE node_id = ?`
		if !readsAll {
			query += ` AND visibility = 'public'`
		}
		// rowid breaks ties: a new patch's lining and its template's
		// documents are written in one burst, often inside one millisecond,
		// and the order they were written in is the order a template lists
		// them in.
		query += ` ORDER BY created_at ASC, rowid ASC`

		rows, err := db.Query(query, nodeID)
		if err != nil {
			http.Error(w, `{"error":"failed to list governance docs"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		var docs []model.GovernanceDoc
		for rows.Next() {
			var d model.GovernanceDoc
			if err := rows.Scan(&d.ID, &d.NodeID, &d.Title, &d.Body, &d.Kind, &d.Visibility, &d.Version, &d.CreatedBy, &d.CreatedAt, &d.UpdatedAt); err != nil {
				continue
			}
			docs = append(docs, d)
		}
		if docs == nil {
			docs = []model.GovernanceDoc{}
		}

		type docWithFilename struct {
			model.GovernanceDoc
			Filename string `json:"filename"`
		}
		var items []docWithFilename
		for _, d := range docs {
			items = append(items, docWithFilename{d, governanceFilename(d.Title)})
		}
		if items == nil {
			items = []docWithFilename{}
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"items": items,
			// Which kind of empty an empty list is. Counting rows cannot tell
			// "this patch has published nothing" from "you are not being shown
			// what it has", and those are different sentences to the person
			// reading the page (F-052). This states a fact about the *viewer* —
			// true of every visitor to every patch, whether or not the patch is
			// withholding a single thing — so it discloses neither the
			// existence nor the count of anything hidden.
			"published_only": !readsAll,
		}); err != nil {
			log.Printf("governance: writing doc list for patch %s: %v", nodeID, err)
		}
	}
}

// GetGovernanceDoc handles GET /api/v1/governance/{id}.
func GetGovernanceDoc(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		docID := r.PathValue("id")

		var doc model.GovernanceDoc
		err := db.QueryRow(governanceDocColumns+` WHERE id = ?`+onLivePatch("governance_docs.node_id"), docID).Scan(
			&doc.ID, &doc.NodeID, &doc.Title, &doc.Body, &doc.Kind, &doc.Visibility, &doc.Version,
			&doc.CreatedBy, &doc.CreatedAt, &doc.UpdatedAt)
		if err != nil {
			http.Error(w, `{"error":"governance doc not found"}`, http.StatusNotFound)
			return
		}
		// Not-found rather than forbidden: a members-only charter's existence
		// is itself part of what the patch hasn't published.
		if doc.Visibility != "public" && !canReadPatchDocs(db, r, doc.NodeID) {
			http.Error(w, `{"error":"governance doc not found"}`, http.StatusNotFound)
			return
		}

		filename := governanceFilename(doc.Title)
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"id":      doc.ID,
			"node_id": doc.NodeID,
			"title":   doc.Title,
			"body":    doc.Body,
			// The lining is identified by column, not by title (docs/adr/037),
			// so the page cannot tell which document it is looking at without
			// this. It was scanned here and dropped from the payload; the
			// surfaces that must treat the lining differently were left
			// guessing from the title, which is exactly what the column exists
			// to stop.
			"kind":       doc.Kind,
			"visibility": doc.Visibility,
			"version":    doc.Version,
			"created_by": doc.CreatedBy,
			"created_at": doc.CreatedAt,
			"updated_at": doc.UpdatedAt,
			"filename":   filename,
		}); err != nil {
			log.Printf("governance: writing doc %s: %v", docID, err)
		}
	}
}

// UpdateGovernanceDoc handles PUT /api/v1/governance/{id}.
func UpdateGovernanceDoc(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		docID := r.PathValue("id")

		// Get the doc to check node ownership.
		var nodeID, docKind string
		var currentVersion int
		err := db.QueryRow("SELECT node_id, kind, version FROM governance_docs WHERE id = ?"+onLivePatch("governance_docs.node_id"), docID).Scan(&nodeID, &docKind, &currentVersion)
		if err != nil {
			http.Error(w, `{"error":"governance doc not found"}`, http.StatusNotFound)
			return
		}

		// The same reach as CreateGovernanceDoc, for the same deferred
		// reason (docs/adr/115, issue #286).
		if user.Role != "admin" && !userHasNodeRole(db, user.ID, nodeID, "admin") {
			http.Error(w, `{"error":"admin access required"}`, http.StatusForbidden)
			return
		}

		var req struct {
			Title      *string `json:"title"`
			Body       *string `json:"body"`
			Visibility *string `json:"visibility"`
			// Whether AI made this revision's text
			// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). A
			// charter's revisions live in git, so the answer is written as
			// an AI-Use trailer on the commit rather than a column, and the
			// history view reads it back. Asked only of a body edit.
			AIUse *string `json:"ai_use"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.Body != nil {
			if msg := checkAIAnswer(db, "ai_use", req.AIUse); msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
		}
		if req.Title == nil && req.Body == nil && req.Visibility == nil {
			http.Error(w, `{"error":"title, body, or visibility is required"}`, http.StatusBadRequest)
			return
		}
		if req.Title != nil && *req.Title == "" {
			http.Error(w, `{"error":"title cannot be empty"}`, http.StatusBadRequest)
			return
		}
		if req.Visibility != nil && !validDocVisibility(*req.Visibility) {
			http.Error(w, `{"error":"visibility must be public or members"}`, http.StatusBadRequest)
			return
		}

		// The lining is bible (docs/adr/037): its title is its identity, its
		// visibility is pinned public, and its body changes only through a
		// passed amendment — a voted, recorded act — never a direct edit.
		if docKind == "lining" {
			if req.Title != nil {
				http.Error(w, `{"error":"the lining's title cannot be changed"}`, http.StatusBadRequest)
				return
			}
			if req.Visibility != nil && *req.Visibility != "public" {
				http.Error(w, `{"error":"the lining is always public"}`, http.StatusBadRequest)
				return
			}
			if req.Body != nil {
				http.Error(w, `{"error":"the lining can only be changed by amendment proposal"}`, http.StatusBadRequest)
				return
			}
		}
		// And no charter may be retitled into the lining's identity (same
		// filename-collision rule as CreateGovernanceDoc).
		if docKind != "lining" && req.Title != nil &&
			governanceFilename(*req.Title) == governanceFilename(DefaultLiningTitle) {
			http.Error(w, `{"error":"that title is reserved for the lining"}`, http.StatusBadRequest)
			return
		}

		var curTitle, curBody, curVisibility string
		if err := db.QueryRow(`SELECT title, body, visibility FROM governance_docs WHERE id = ?`, docID).Scan(&curTitle, &curBody, &curVisibility); err != nil {
			// Without the stored values a partial edit would write blanks over
			// whatever it did not name.
			log.Printf("governance: reading doc %s before an update: %v", docID, err)
			http.Error(w, `{"error":"failed to update governance doc"}`, http.StatusInternalServerError)
			return
		}
		newTitle, newBody, newVisibility := curTitle, curBody, curVisibility
		if req.Title != nil {
			newTitle = *req.Title
		}
		if req.Body != nil {
			newBody = *req.Body
		}
		if req.Visibility != nil {
			newVisibility = *req.Visibility
		}

		// A visibility flip is not an amendment: the text is unchanged, so it
		// doesn't earn a version bump, a git commit, or a notification. Only a
		// title/body edit does.
		contentChanged := newTitle != curTitle || newBody != curBody

		newVersion := currentVersion
		if contentChanged {
			newVersion = currentVersion + 1
		}
		_, err = db.Exec(
			`UPDATE governance_docs SET title = ?, body = ?, visibility = ?, version = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
			newTitle, newBody, newVisibility, newVersion, docID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to update governance doc"}`, http.StatusInternalServerError)
			return
		}

		// Mirror the edit into the node's git-backed lining repo so version
		// history and diffs reflect edits made through this endpoint. Best
		// effort: repos may not exist (tests, fresh instances).
		if dataDir := governance.GetDataDir(); dataDir != "" && contentChanged {
			author, authorEmail := commitIdentity(user)
			if _, gitErr := governance.DirectEdit(dataDir, nodeID, governanceFilename(newTitle),
				newBody, author, authorEmail,
				governance.WithAIUseTrailer("Update "+newTitle+" (v"+strconv.Itoa(newVersion)+")", aiAnswerValue(req.AIUse))); gitErr != nil {
				log.Printf("governance: git mirror of doc %s failed: %v", docID, gitErr)
			}
		}

		action := "governance.update"
		if !contentChanged {
			action = "governance.visibility"
		}
		auth.LogAuditEventJSON(db, user.ID, action, "governance_doc", docID,
			reachDetail(map[string]any{"visibility": newVisibility}, actingWithoutRole(db, user, nodeID)), clientIP(r))

		var doc model.GovernanceDoc
		if err := db.QueryRow(governanceDocColumns+` WHERE id = ?`, docID).Scan(
			&doc.ID, &doc.NodeID, &doc.Title, &doc.Body, &doc.Kind, &doc.Visibility, &doc.Version,
			&doc.CreatedBy, &doc.CreatedAt, &doc.UpdatedAt); err != nil {
			// The update is already written; only the answer cannot be built.
			log.Printf("governance: doc %s was updated but reading it back failed: %v", docID, err)
			http.Error(w, `{"error":"failed to update governance doc"}`, http.StatusInternalServerError)
			return
		}

		if contentChanged {
			// Notify members about the governance doc update.
			var nodeSlugN, nodeNameN string
			if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&nodeSlugN, &nodeNameN); err != nil {
				log.Printf("governance: reading patch %s for a doc update notification: %v", nodeID, err)
			}
			notify(notifications.Event{
				Type:     notifications.GovernanceDocUpdated,
				NodeID:   nodeID,
				NodeSlug: nodeSlugN,
				NodeName: nodeNameN,
				ActorID:  user.ID,
				EntityID: docID,
				Title:    "Governance document updated: " + newTitle,
				Link:     weblink.GovernanceDoc(nodeSlugN, docID),
			})
		}

		// Broadcast governance doc update. Followers here are remote actors on
		// other instances, so only a public doc may go out — federating a
		// members-only charter would publish the very thing it withholds.
		if doc.Visibility == "public" && contentChanged {
			go func() {
				docObj := ap.GovernanceDocToObject(doc, ap.GetDomain(), !membershipHidden(db, doc.NodeID, doc.CreatedBy))
				activity := map[string]interface{}{
					"@context": ap.GovernanceContext(),
					"type":     "Update",
					"actor":    ap.NodeAPID(ap.GetDomain(), doc.NodeID),
					"object":   docObj,
				}
				if err := ap.BroadcastToFollowers(db, "node", doc.NodeID, activity); err != nil {
					log.Printf("governance: broadcasting update of doc %s: %v", doc.ID, err)
				}
			}()
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(doc); err != nil {
			log.Printf("governance: writing updated doc %s: %v", docID, err)
		}
	}
}
