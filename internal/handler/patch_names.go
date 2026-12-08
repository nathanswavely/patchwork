package handler

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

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

// normalizePatchName trims a name, collapses its inner whitespace and refuses
// what cannot be one. An empty result means "clear it".
func normalizePatchName(raw string) (string, error) {
	for _, r := range raw {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return "", errors.New("a name cannot hold control characters")
		}
	}
	name := strings.Join(strings.Fields(raw), " ")
	if utf8.RuneCountInString(name) > maxPatchNameLen {
		return "", errPatchNameTooLong
	}
	// The two labels the product itself shows in place of a person.
	if strings.EqualFold(name, DeletedAccountName) || strings.EqualFold(name, HiddenMemberName) {
		return "", errPatchNameReserved
	}
	return name, nil
}

// patchNameTaken reports whether a name is already how somebody else in the
// patch is known: their patch name, their account's display name or their
// username, ignoring case (decision 8). Asked when a name is set and never
// afterwards; the username beside the name is the standing answer.
func patchNameTaken(db *database.DB, nodeID, userID, name string) bool {
	var taken bool
	err := db.QueryRow(`SELECT EXISTS(
		SELECT 1 FROM memberships m JOIN users u ON u.id = m.user_id
		WHERE m.node_id = ? AND m.user_id <> ? AND m.status = 'active' AND m.role IN ('member','admin')
		  AND (m.patch_name = ? COLLATE NOCASE OR u.display_name = ? COLLATE NOCASE OR u.username = ? COLLATE NOCASE))`,
		nodeID, userID, name, name, name).Scan(&taken)
	if err != nil {
		// The check is a courtesy at write time (decision 8), so a read that
		// fails does not refuse the name; the username beside it still answers.
		log.Printf("patch name: checking whether %q is taken in %s: %v", name, nodeID, err)
		return false
	}
	return taken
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
