package handler

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// A person may go by another name in a patch
// (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md).
//
// The name is presentation and not a pseudonym: it changes the words shown
// for a member inside one patch, and the username, the profile link and the
// account behind it stay exactly where they were. The SQL half of the rule is
// patchNameExpr in deleted_accounts.go; this file holds the Go half and the
// two writes.

// maxPatchNameLen is the longest name a member may go by in a patch, in
// characters.
const maxPatchNameLen = 50

var (
	errPatchNameTooLong  = errors.New("a name in a patch is at most 50 characters")
	errPatchNameReserved = errors.New("that name is one Patchwork uses itself")
)

// cleanShownText is the cleaning a patch name and a title share: text that
// will be shown beside a person and must not be able to pass for something it
// is not.
//
// It is normalized to NFKC, so a fullwidth or mathematical-alphabet letter is
// the plain one it looks like. Characters that draw nothing are dropped:
// Unicode format characters (zero-width space and joiners, the word joiner,
// the byte order mark, the soft hyphen, the direction overrides), variation
// selectors, the Hangul fillers and the blank braille cell. "Sam Rivera" with
// a zero-width space in it is otherwise a second "Sam Rivera" to every
// reader and a different string to every comparison. Whitespace of any kind
// becomes single spaces. Control and private-use characters, and bytes that
// are not UTF-8, are refused outright.
//
// What it does not catch: a lookalike from another script (a Cyrillic "а"
// for a Latin "a"). That needs the Unicode confusables table, which is not a
// dependency here. The username beside the name is what answers it.
func cleanShownText(raw, what string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", errors.New(what + " must be valid text")
	}
	var b strings.Builder
	for _, r := range norm.NFKC.String(raw) {
		switch {
		case unicode.IsSpace(r):
			b.WriteRune(' ')
		case unicode.IsControl(r), unicode.Is(unicode.Co, r):
			return "", errors.New(what + " cannot hold control characters")
		case drawsNothing(r):
			// dropped
		default:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " "), nil
}

// drawsNothing reports a character that occupies no space on the page and is
// not whitespace.
func drawsNothing(r rune) bool {
	if unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Variation_Selector, r) {
		return true
	}
	switch r {
	case 0x034F, // combining grapheme joiner
		0x115F, 0x1160, 0x3164, 0xFFA0, // Hangul fillers
		0x2800: // blank braille cell
		return true
	}
	return false
}

// foldShownText is the key two shown texts are compared by: cleaned, then
// folded for case over the whole of Unicode ("ÉMILE" is "Émile", "STRASSE"
// is "straße"), then normalized again because folding can denormalize.
// SQLite's COLLATE NOCASE folds ASCII only, so this comparison is made in Go.
func foldShownText(s string) string {
	cleaned, err := cleanShownText(s, "text")
	if err != nil {
		cleaned = s
	}
	return norm.NFKC.String(cases.Fold().String(cleaned))
}

// shownTextKey is what two shown texts are held to be the same by:
// foldShownText with the spaces taken out. Cleaning drops an invisible
// character where it stands, so "Super", a zero-width space, "Organizer" is
// stored as "SuperOrganizer", which is "Super Organizer" with the gap closed
// up; and "Ad min" is the role word with one opened. Neither is a different
// name to a reader. Only the comparison ignores spacing: what is stored
// keeps the spaces its owner typed.
func shownTextKey(s string) string {
	return strings.ReplaceAll(foldShownText(s), " ", "")
}

// reservedPersonWords are what a patch name may never be: the two labels the
// product shows in place of a person, and the role words, which beside a
// name read as a statement of who runs the patch.
var reservedPersonWords = []string{DeletedAccountName, HiddenMemberName, "admin", "member", "follower"}

// normalizePatchName cleans a name and refuses what cannot be one. An empty
// result means "clear it".
func normalizePatchName(raw string) (string, error) {
	name, err := cleanShownText(raw, "a name")
	if err != nil {
		return "", err
	}
	if utf8.RuneCountInString(name) > maxPatchNameLen {
		return "", errPatchNameTooLong
	}
	key := shownTextKey(name)
	for _, w := range reservedPersonWords {
		if key == shownTextKey(w) {
			return "", errPatchNameReserved
		}
	}
	return name, nil
}

// The two ways a name can already be spoken for in a patch.
const (
	patchNameIsThePatchs = "patch"
	patchNameIsSomeones  = "person"
)

// patchNameTaken reports whether a name is the patch's own name or is
// already how somebody else in the patch is known (their patch name, their
// account's display name or their username), and which (decision 8). Empty
// means free. Compared by shownTextKey, in Go, so neither case nor spacing
// makes a second name. Asked when a name is set and never afterwards; the
// username beside the name is the standing answer.
func patchNameTaken(db *database.DB, nodeID, userID, name string) string {
	key := shownTextKey(name)
	var patch string
	if err := db.QueryRow("SELECT name FROM nodes WHERE id = ?", nodeID).Scan(&patch); err == nil && shownTextKey(patch) == key {
		return patchNameIsThePatchs
	}
	rows, err := db.Query(`SELECT COALESCE(m.patch_name,''), COALESCE(u.display_name,''), u.username
		FROM memberships m JOIN users u ON u.id = m.user_id
		WHERE m.node_id = ? AND m.user_id <> ? AND m.role IN ('member','admin')
		  AND (m.status = 'active' OR (m.status = 'banned' AND m.patch_name IS NOT NULL))`,
		nodeID, userID)
	if err != nil {
		// The check is a courtesy at write time (decision 8), so a read that
		// fails does not refuse the name; the username beside it still answers.
		log.Printf("patch name: checking whether %q is taken in %s: %v", name, nodeID, err)
		return ""
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var known [3]string
		if rows.Scan(&known[0], &known[1], &known[2]) != nil {
			continue
		}
		for _, k := range known {
			if k != "" && shownTextKey(k) == key {
				return patchNameIsSomeones
			}
		}
	}
	return ""
}

// nameInPatch is the name one person goes by in one patch, for a sentence
// written in Go: patchNameExpr for a single id. Empty when there is no such
// account.
func nameInPatch(db *database.DB, userID, nodeID string) string {
	var name string
	if err := db.QueryRow("SELECT "+patchNameExpr("u", "?")+" FROM users u WHERE u.id = ?", nodeID, userID).Scan(&name); err != nil {
		return ""
	}
	return name
}

// personNameIn is personName for something that happened in a patch: the
// name the person goes by there, falling back to the account's.
func personNameIn(db *database.DB, u *model.User, nodeID string) string {
	if name := nameInPatch(db, u.ID, nodeID); name != "" {
		return name
	}
	return personName(u)
}

// notifyPatchNameReset tells a member that an admin cleared the name they
// went by in a patch. Nobody else is told.
func notifyPatchNameReset(db *database.DB, nodeID, actorID, userID string) {
	slug, name := nodeSlugName(db, nodeID)
	notify(notifications.Event{
		Type:     notifications.MembershipNameReset,
		NodeID:   nodeID,
		NodeSlug: slug,
		NodeName: name,
		ActorID:  actorID,
		TargetID: userID,
		Title:    "Your name in " + name + " was reset",
		Body:     "An admin of this patch cleared the name you went by there. You are shown by your account's name, and you can set another.",
		Link:     weblink.Patch(slug),
	})
}

// resetMemberPatchName is the admin's half: clearing the name a member goes
// by in this patch, as moderation (decision 8). Only the patch's own admins,
// never an instance admin holding no role here, and only ever to empty: what
// somebody is called is theirs to choose and an admin's to refuse.
func resetMemberPatchName(db *database.DB, w http.ResponseWriter, r *http.Request, user *model.User, nodeID, targetUserID, memID, name string) {
	if !userHasNodeRole(db, user.ID, nodeID, "admin") {
		http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
		return
	}
	if strings.TrimSpace(name) != "" {
		http.Error(w, `{"error":"an admin can clear a member's name in a patch, not set one"}`, http.StatusBadRequest)
		return
	}
	var had string
	if err := db.QueryRow("SELECT COALESCE(patch_name,'') FROM memberships WHERE id = ?", memID).Scan(&had); err != nil {
		http.Error(w, `{"error":"failed to reset the name"}`, http.StatusInternalServerError)
		return
	}
	if had != "" {
		if _, err := db.Exec("UPDATE memberships SET patch_name = NULL WHERE id = ?", memID); err != nil {
			http.Error(w, `{"error":"failed to reset the name"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "membership.patch_name_reset", "membership", memID,
			map[string]any{"target_user_id": targetUserID, "node_id": nodeID}, clientIP(r))
		if targetUserID != user.ID {
			notifyPatchNameReset(db, nodeID, user.ID, targetUserID)
		}
	}
	writeJSONStatus(w, http.StatusOK, map[string]interface{}{"status": "ok", "patch_name": ""})
}
