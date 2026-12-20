package handler

import (
	"database/sql"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"regexp"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// A patch can change its address (docs/adr/2026-12-07-a-patch-can-change-its-address.md).
// The slug is still the patch's one handle — the short link, the page
// address, the feed URLs and the fediverse handle are all the same word —
// so changing it changes all of them at once, and every address it gives
// up goes into node_slug_history, keeps leading to it
// (middleware.RetiredSlugs), and can never be taken by anybody else.

// maxRetiredSlugs caps how many addresses one patch may hold in reserve.
// Every retired address is a name nobody else can have, so without a cap a
// patch could rename its way through a list of names to keep them from
// everyone else. Taking an old address back frees its row.
const maxRetiredSlugs = 10

const (
	minSlugLen = 2
	maxSlugLen = 60 // generateSlug's cut
)

var chosenSlugRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// reservedSlugs are words a path segment already means. /api/v1/nodes/tree
// is the quilt and /patches/new is the create form; a patch with either
// address would be unreachable at it.
var reservedSlugs = map[string]bool{
	"new":  true,
	"tree": true,
}

// slugTaken reports whether slug belongs to anyone other than nodeID: a
// patch's current address, any patch's retired one, or a person's
// username. Usernames are in the set because people and patches share the
// WebFinger acct: namespace and people win on collision
// (auth.CheckUsernameAvailable), so a patch named after a person would have
// a fediverse handle that finds the person.
func slugTaken(q interface {
	QueryRow(string, ...any) *sql.Row
}, slug, nodeID string) (bool, error) {
	var n int
	err := q.QueryRow(
		`SELECT
		   (SELECT COUNT(*) FROM nodes WHERE slug = ? AND id != ?) +
		   (SELECT COUNT(*) FROM node_slug_history WHERE slug = ? AND node_id != ?) +
		   (SELECT COUNT(*) FROM users WHERE lower(username) = ?)`,
		slug, nodeID, slug, nodeID, slug,
	).Scan(&n)
	return n > 0, err
}

// slugChangeFor reads a requested address and says what to do with it.
// "" with status 0 means nothing changes: the field was absent, or it names
// the address the patch already has (the settings form may send the slug
// it loaded back with every save). A non-zero status is a refusal.
func slugChangeFor(db *database.DB, nodeID, current string, req map[string]any) (string, int, string) {
	raw, present := req["slug"]
	if !present {
		return "", 0, ""
	}
	s, ok := raw.(string)
	if !ok {
		return "", http.StatusBadRequest, "slug must be text"
	}
	slug := strings.ToLower(strings.TrimSpace(s))
	if slug == current {
		return "", 0, ""
	}
	if len(slug) < minSlugLen || len(slug) > maxSlugLen {
		return "", http.StatusBadRequest, fmt.Sprintf("An address is %d to %d characters", minSlugLen, maxSlugLen)
	}
	if !chosenSlugRe.MatchString(slug) {
		return "", http.StatusBadRequest, "Use lowercase letters, numbers and single hyphens, with no hyphen at either end"
	}
	if reservedSlugs[slug] || auth.IsReservedHandle(slug) {
		return "", http.StatusConflict, "That address is taken"
	}
	taken, err := slugTaken(db, slug, nodeID)
	if err != nil {
		return "", http.StatusInternalServerError, "could not check the address"
	}
	if taken {
		return "", http.StatusConflict, "That address is taken"
	}

	// Going back to an address this patch used before frees a row, so it
	// is allowed at the cap; anything else adds one.
	var ownOld, retired int
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(slug = ?), 0), COUNT(*) FROM node_slug_history WHERE node_id = ?`,
		slug, nodeID,
	).Scan(&ownOld, &retired); err != nil {
		return "", http.StatusInternalServerError, "could not check the address"
	}
	if ownOld == 0 && retired >= maxRetiredSlugs {
		return "", http.StatusConflict, fmt.Sprintf(
			"This patch has given up %d addresses, and each one still leads here. It can go back to one of them, but not take a new one.",
			maxRetiredSlugs)
	}
	return slug, 0, ""
}

// renameNodeSlug moves a patch to a new address in one transaction: the
// new one leaves the history if the patch held it before, the old one goes
// in, and the row changes. slugTaken was asked before this, but the UNIQUE
// on nodes.slug and the history's primary key are what actually hold the
// rule if two renames race for one name.
func renameNodeSlug(db *database.DB, nodeID, from, to string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	// A rollback after Commit is a no-op that reports ErrTxDone.
	defer func() { _ = tx.Rollback() }()

	if taken, err := slugTaken(tx, to, nodeID); err != nil {
		return err
	} else if taken {
		return errSlugTaken
	}
	// Re-check the reserve cap inside the transaction so concurrent renames
	// cannot push a patch past maxRetiredSlugs.
	var ownOld, retired int
	if err := tx.QueryRow(
		`SELECT COALESCE(SUM(slug = ?), 0), COUNT(*) FROM node_slug_history WHERE node_id = ?`,
		to, nodeID,
	).Scan(&ownOld, &retired); err != nil {
		return err
	}
	if ownOld == 0 && retired >= maxRetiredSlugs {
		return errSlugCapReached
	}
	if _, err := tx.Exec(`DELETE FROM node_slug_history WHERE slug = ? AND node_id = ?`, to, nodeID); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO node_slug_history (slug, node_id) VALUES (?, ?)`, from, nodeID); err != nil {
		return uniqueAsTaken(err)
	}
	if _, err := tx.Exec(
		`UPDATE nodes SET slug = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
		to, nodeID,
	); err != nil {
		return uniqueAsTaken(err)
	}
	return tx.Commit()
}

var (
	errSlugTaken      = errors.New("slug taken")
	errSlugCapReached = errors.New("slug cap reached")
)

// uniqueAsTaken turns a lost race into the answer the check would have
// given, rather than a 500.
func uniqueAsTaken(err error) error {
	if strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return errSlugTaken
	}
	return err
}

// changeNodeSlug renames the patch once the rest of its edit is written and
// records it as node.slug_changed, answering the request itself when it
// cannot. current is the slug the patch has now even when the request came
// in on an old address, because middleware.RetiredSlugs rewrote the path.
func changeNodeSlug(w http.ResponseWriter, r *http.Request, db *database.DB, user *model.User, nodeID, current, to string) bool {
	err := renameNodeSlug(db, nodeID, current, to)
	switch {
	case err == nil:
		auth.LogAuditEventJSON(db, user.ID, "node.slug_changed", "node", nodeID,
			reachDetail(map[string]any{"from": current, "to": to}, actingWithoutRole(db, user, nodeID)), clientIP(r))
		return true
	case errors.Is(err, errSlugTaken):
		writeJSONError(w, http.StatusConflict, "That address is taken")
	case errors.Is(err, errSlugCapReached):
		writeJSONError(w, http.StatusConflict, fmt.Sprintf(
			"This patch has given up %d addresses, and each one still leads here. It can go back to one of them, but not take a new one.",
			maxRetiredSlugs))
	default:
		http.Error(w, `{"error":"failed to change the address"}`, http.StatusInternalServerError)
	}
	return false
}

// uniqueSlug finds a free address for a new patch. Reserved path/handle words,
// retired addresses, and existing usernames are all treated as taken so a new
// patch cannot shadow static routes or WebFinger handles
// (docs/adr/2026-12-07-a-patch-can-change-its-address.md).
func uniqueSlug(db *database.DB, base string) string {
	slug := base
	for {
		if !reservedSlugs[slug] && !auth.IsReservedHandle(slug) {
			var count int
			// A failed lookup offers the slug anyway, as it always did: the
			// UNIQUE on nodes.slug refuses the INSERT if it was taken after all.
			if err := db.QueryRow(
				`SELECT (SELECT COUNT(*) FROM nodes WHERE slug = ?) +
				        (SELECT COUNT(*) FROM node_slug_history WHERE slug = ?) +
				        (SELECT COUNT(*) FROM users WHERE lower(username) = ?)`,
				slug, slug, slug,
			).Scan(&count); err != nil || count == 0 {
				return slug
			}
		}
		slug = fmt.Sprintf("%s-%04x", base, rand.Intn(0xFFFF))
	}
}
