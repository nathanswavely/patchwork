package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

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

// governanceDocColumns is the one column list every governance_docs read uses,
// so adding a column can't leave one read path scanning a stale order.
const governanceDocColumns = `SELECT id, node_id, title, body, kind, visibility, version, created_by, created_at, updated_at FROM governance_docs`

// commitIdentity is the name and address a person's governance commit is
// authored with: what the patch would call them, and an address that is
// derived rather than theirs.
//
// A governance repo has no seam and is handed over whole (docs/adr/110), so
// everything in it is readable by everyone who may clone it, commit metadata
// included. Four call sites used to pass user.Email straight into the
// signature, which wrote members' real addresses into a file the transport
// serves. Nothing else in Patchwork lets an address travel that way: the
// personal export withholds authentication material, the member seamrip
// travels people as stubs and never emails (docs/adr/089), and no API surface
// hands one person another's email. A commit is the same kind of record and
// gets the same answer.
//
// .local is reserved and can never resolve (RFC 6762), so the address stays a
// stable per-person identity for git tooling and reaches nobody. Two call
// sites already built it this way; this is that convention, stated once.
func commitIdentity(user *model.User) (string, string) {
	name := user.DisplayName
	if name == "" {
		name = user.Username
	}
	return name, user.Username + "@patchwork.local"
}

// validDocVisibility reports whether v is a governance doc visibility the API
// accepts. Mirrors the CHECK constraint in migration 036.
func validDocVisibility(v string) bool {
	return v == "public" || v == "members"
}

// canReadPatchDocs reports whether the request's viewer may read this patch's
// *members-only* charters (docs/adr/036). Instance admins and the patch's
// admins/members always may; a follower may when the patch's follower
// permissions grant charters. Signed-out visitors never may.
//
// It is not what gates the git transport. A clone takes the whole repository
// at once, so that door asks viewerIsInPatchRoom instead (docs/adr/116); this
// rule governs REST reads of the members-only shelf, document by document.
//
// A charter the patch published to everyone
// is readable by everyone, signed out included, and no path below consults
// this before handing one over — `follower_permissions.charters` grants a
// follower the members-only shelf and can never take away what the patch
// published. That is the narrowing F-052 needed: the Minimal template ships
// `charters: false`, and while that flag stood for "this patch has no
// governance worth showing you", a document whose own visibility was `public`
// was never linked from the patch's own page at all. docs/adr/036 makes
// publishing a deliberate act whose whole point is that the public can read
// the result, and docs/adr/050 leaves this the one follower key that gates a
// read — of the one thing there is to withhold.
func canReadPatchDocs(db *database.DB, r *http.Request, nodeID string) bool {
	// See viewerIsInPatchRoom: a preview is read through the same gates the
	// public is, so the two cannot disagree.
	user := viewerOf(r)
	if user == nil {
		return false
	}
	if user.ActsAsInstanceAdmin() {
		return true
	}
	var role string
	if err := db.QueryRow(
		"SELECT role FROM memberships WHERE user_id = ? AND node_id = ? AND status = 'active'",
		user.ID, nodeID,
	).Scan(&role); err != nil {
		return false
	}
	if role == "admin" || role == "member" {
		return true
	}
	var fpJSON string
	if err := db.QueryRow("SELECT COALESCE(follower_permissions,'{}') FROM nodes WHERE id = ?", nodeID).Scan(&fpJSON); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			log.Printf("governance: reading follower permissions of patch %s: %v", nodeID, err)
		}
		return false
	}
	var fp model.FollowerPermissions
	if err := json.Unmarshal([]byte(fpJSON), &fp); err != nil {
		log.Printf("governance: parsing follower permissions of patch %s: %v", nodeID, err)
		return false
	}
	return fp.Charters
}

// patchDocReadableSQL is the read rule for one charter as a boolean
// expression — `visibility = 'public'` or canReadPatchDocs — for a listing
// that joins the viewer's own active membership row (memberAlias) to the
// patch (nodeAlias) beside the governance_docs row (docAlias). The activity
// feed spans every patch the viewer has a relationship with, so it cannot ask
// the per-node Go helper, and before this it asked nothing: a follower's feed
// listed the title of every members-only charter (issue #398).
//
// Published is readable by everyone. The members-only shelf is the room's,
// plus a follower whose patch grants `follower_permissions.charters`
// (docs/adr/116, off unless granted). As with governanceRecordReadableSQL
// there is no instance-admin branch: the feed is about the viewer's own
// relationships, and narrowing it is the safe direction (docs/adr/115).
func patchDocReadableSQL(memberAlias, docAlias, nodeAlias string) string {
	return `(` + docAlias + `.visibility = 'public'
		OR ` + memberAlias + `.role IN ('member','admin')
		OR (` + memberAlias + `.role = 'follower' AND ` + followerChartersAllowedSQL(nodeAlias) + `))`
}

// followerChartersAllowedSQL renders `follower_permissions.charters` as a
// boolean over the nodes row aliased `alias`, with canReadPatchDocs's
// defaults rather than its neighbours': absent means **not** granted, because
// canReadPatchDocs unmarshals "{}" into a zero struct, and malformed means
// not granted too. That is the opposite of followerEventsAllowedSQL, and it
// is deliberate — this is the one follower key that gates a read of
// something withheld (docs/adr/050, docs/adr/116), so a blob nobody can read
// must not open the shelf.
func followerChartersAllowedSQL(alias string) string {
	return `CASE WHEN json_valid(COALESCE(` + alias + `.follower_permissions, '')) ` +
		`THEN COALESCE(json_extract(` + alias + `.follower_permissions, '$.charters'), 0) ` +
		`ELSE 0 END = 1`
}

// GovernanceRepoNodeID resolves a patch slug for the git transport
// (internal/governance/http.go), and refuses anybody who is not in the patch.
//
// The REST layer above can hand a visitor the published docs and keep the
// rest back, because it filters row by row. A bare repository has no such
// seam: a clone takes every document body, its whole history and its diffs,
// and the commits carry their editors' names besides — which the
// per-membership visibility switch (docs/adr/006) and the tombstone rule
// (docs/adr/086) each exist to govern. So the transport asks the one question
// it can answer honestly (docs/adr/110).
//
// It asks viewerIsInPatchRoom rather than canReadPatchDocs (docs/adr/116).
// Those two looked interchangeable and are not. canReadPatchDocs admits a
// follower holding `follower_permissions.charters`, which is a decision about
// reading a page; this is a decision about being handed a repository, and the
// difference is exactly the thing deleted_accounts.go already refuses to let
// a follower have: "the people in a patch are not theirs to enumerate". Commit
// metadata enumerates them. Following is frictionless and needs nobody's
// approval, so wiring the two together meant anyone who clicked Follow on an
// invite-only patch could clone its whole governance history.
//
// The charters key keeps its narrower job above: a follower the patch grants
// it still reads the members-only shelf over REST, one document at a time,
// with hidden memberships and tombstones still substituted the way every
// other API surface substitutes them.
func GovernanceRepoNodeID(db *database.DB) func(*http.Request, string) string {
	return func(r *http.Request, slug string) string {
		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" || !viewerIsInPatchRoom(db, r, nodeID) {
			return ""
		}
		return nodeID
	}
}

// followerMayJoinProposals reports whether this person may take part in a
// patch's proposals — comment on them, and anything else participation comes
// to mean. Admins and members always may; a follower may unless the patch has
// switched `follower_permissions.proposals` off (docs/adr/050).
//
// Non-members with no membership row at all fall through to true: the role
// gate above this is what refuses them, and answering "yes" here for someone
// who is not in the patch keeps this function about one question.
func followerMayJoinProposals(db *database.DB, userID, nodeID string) bool {
	var role string
	err := db.QueryRow(
		"SELECT role FROM memberships WHERE user_id = ? AND node_id = ? AND status = 'active'",
		userID, nodeID,
	).Scan(&role)
	if err == sql.ErrNoRows {
		return true
	}
	if err != nil {
		return false
	}
	if role != "follower" {
		return true
	}
	var fpJSON string
	if err := db.QueryRow("SELECT COALESCE(follower_permissions,'{}') FROM nodes WHERE id = ?", nodeID).Scan(&fpJSON); err != nil {
		return false
	}
	// Absent means allowed: the shipped default is every box ticked, and a
	// patch that has never opened the rules editor has not said otherwise.
	fp := model.FollowerPermissions{Events: true, Proposals: true, Charters: true, Members: true}
	if err := json.Unmarshal([]byte(fpJSON), &fp); err != nil {
		// The defaults above are permissive, so a stored value that cannot be
		// read must not be allowed to fall back to them.
		log.Printf("governance: parsing follower permissions of patch %s: %v", nodeID, err)
		return false
	}
	return fp.Proposals
}

// membersOnlyDocFilenames returns the git filenames of a node's members-only
// charters. An amendment proposal carries the full proposed text of the doc it
// targets, and proposals are a public read — without this, a members-only
// charter is one amendment away from being world-readable anyway.
func membersOnlyDocFilenames(db *database.DB, nodeID string) (map[string]bool, error) {
	rows, err := db.Query("SELECT title FROM governance_docs WHERE node_id = ? AND visibility = 'members'", nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hidden := map[string]bool{}
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			return nil, err
		}
		hidden[governanceFilename(title)] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(hidden) == 0 {
		return nil, nil
	}
	return hidden, nil
}

// hiddenDocRedactor returns a predicate reporting whether a proposal's
// target_doc names a charter this viewer can't read. Nil-safe and lazy: for the
// common case (viewer can read, or the patch has no members-only charters) it
// costs one membership lookup and no per-row work.
//
// Only the mirrored document text is withheld. The proposal itself — title,
// the proposer's own rationale, votes — stays public, because that is what the
// author posted knowing proposals are public deliberation.
func hiddenDocRedactor(db *database.DB, r *http.Request, nodeID string) func(targetDoc string) bool {
	if canReadPatchDocs(db, r, nodeID) {
		return func(string) bool { return false }
	}
	hidden, err := membersOnlyDocFilenames(db, nodeID)
	if err != nil {
		// Fail closed: if we cannot verify which charters are members-only,
		// redact every targeted charter's proposed body rather than risking
		// disclosing a members-only charter.
		return func(targetDoc string) bool { return targetDoc != "" }
	}
	if hidden == nil {
		return func(string) bool { return false }
	}
	return func(targetDoc string) bool { return targetDoc != "" && hidden[targetDoc] }
}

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

// GetGovernanceRules handles GET /api/v1/nodes/{slug}/governance/rules.
// Reads governance config from the DB cache and returns the combined rules.
func GetGovernanceRules(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")

		var gcJSON, membershipPolicy, fpJSON string
		err := db.QueryRow(
			`SELECT COALESCE(governance_config,'{}'), membership_policy, COALESCE(follower_permissions,'{}')
			 FROM nodes WHERE slug = ? AND status IN ('active','unclaimed') AND removed_at IS NULL`, slug,
		).Scan(&gcJSON, &membershipPolicy, &fpJSON)
		if err != nil {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// Parse the DB-cached values into the combined rules response.
		// The editor spreads this answer back into its next save, so defaults
		// standing in for a value that could not be read would be written over
		// the patch's real rules.
		var gc model.GovernanceConfig
		if err := json.Unmarshal([]byte(gcJSON), &gc); err != nil {
			log.Printf("governance: parsing governance config of patch %s: %v", slug, err)
			http.Error(w, `{"error":"failed to list governance docs"}`, http.StatusInternalServerError)
			return
		}

		var fp model.FollowerPermissions
		if err := json.Unmarshal([]byte(fpJSON), &fp); err != nil {
			log.Printf("governance: parsing follower permissions of patch %s: %v", slug, err)
			http.Error(w, `{"error":"failed to list governance docs"}`, http.StatusInternalServerError)
			return
		}

		// Every field, not the subset this endpoint used to send.
		//
		// The rules editor builds its submission by spreading what it loaded
		// here and overwriting the handful of keys it edits — "the rules file
		// is whole-document, not a patch." That only works if what it loaded
		// is whole. It wasn't: leadership_model, both venues, subject_recusal,
		// the term and inactivity numbers and the nomination window were all
		// omitted, so they never reached the editor to be spread back, and
		// SyncRulesToDB read the resulting file over DefaultRules(). Changing
		// a quorum silently reset an elected patch to `maintainer` and a
		// patch that decides at meetings back to deciding in Patchwork —
		// governance the community never chose, applied by an edit to
		// something else.
		rules := governance.GovernanceRules{
			DecisionMethod:      gc.DecisionMethod,
			QuorumPercent:       gc.QuorumPercent,
			DefaultVoteDuration: gc.DefaultVoteDuration,
			AmendmentThreshold:  gc.AmendmentThreshold,
			AmendmentAutoApply:  gc.AmendmentAutoApply,
			MinVotingTenureDays: gc.MinVotingTenureDays,
			SubjectRecusal:      gc.SubjectRecusal,
			LeadershipModel:     gc.LeadershipModel,
			LeadershipVenue:     gc.LeadershipVenue,
			ProposalVenue:       gc.ProposalVenue,
			VenueNote:           gc.VenueNote,
			NominationDays:      gc.NominationDays,
			SuccessionMethod:    gc.SuccessionMethod,
			SuccessionPolicy:    gc.SuccessionPolicy,
			AdminTermMonths:     gc.AdminTermMonths,
			MaxAdmins:           gc.MaxAdmins,
			InactivityDays:      gc.InactivityDays,
			MembershipPolicy:    membershipPolicy,
			FollowerPermissions: fp,
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(rules); err != nil {
			log.Printf("governance: writing rules for patch %s: %v", slug, err)
		}
	}
}

// governanceFilename converts a governance doc title to a kebab-case .md
// filename. The mapping itself lives in internal/governance, which needs it
// to rebuild a repo from the canonical rows (docs/adr/084); a second copy of
// it here would be a second answer to "which git file is this row's history".
func governanceFilename(title string) string {
	return governance.Filename(title)
}

// titleFromGovernanceFilename inverts governanceFilename well enough for a
// display title: "community-standards.md" -> "Community Standards".
func titleFromGovernanceFilename(filename string) string {
	name := strings.TrimSuffix(filename, ".md")
	words := strings.Split(name, "-")
	for i, w := range words {
		if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}
