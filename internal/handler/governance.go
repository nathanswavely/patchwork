package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"log"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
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
