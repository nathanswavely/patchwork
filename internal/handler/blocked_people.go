package handler

import (
	"encoding/json"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// Blocking a person (docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md).
//
// A block is the reader's, not the room's: one row saying whose page changes,
// and nothing else about the blocked person's account or standing moves.
// What it does is spread over the places it is read:
//
//   - a notice, a reply or a proposal comment by a blocked person comes back
//     to the blocker with hidden_by_block and its text withheld
//     (hideBlockedNotice, hideBlockedReply, and the comment tree);
//   - four notification types stop ringing the blocker's bell
//     (notifications.blockSilenced);
//   - the blocker's contact card is withheld from the blocked person
//     (sharedContactItemsFor, sharedContactItemsForNode);
//   - the blocker's profile read says blocked_by_viewer.
//
// Making or lifting a block writes NO audit-log line, on purpose
// (decision 10): instance admins read that log, and a block is private to the
// person who made it.

// blockedSetFor returns the ids of every person the viewer has blocked, or nil
// for an anonymous viewer. Read once per request and consulted per row, so a
// list never costs a query per item.
func blockedSetFor(db *database.DB, viewerID string) map[string]bool {
	if viewerID == "" {
		return nil
	}
	rows, err := db.Query(`SELECT blocked_id FROM blocked_people WHERE blocker_id = ?`, viewerID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	set := map[string]bool{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			set[id] = true
		}
	}
	return set
}

// viewerHasBlocked reports whether viewerID has blocked personID.
func viewerHasBlocked(db *database.DB, viewerID, personID string) bool {
	if viewerID == "" || personID == "" {
		return false
	}
	var one int
	return db.QueryRow(`SELECT 1 FROM blocked_people WHERE blocker_id = ? AND blocked_id = ?`,
		viewerID, personID).Scan(&one) == nil
}

// hideBlockedNotice withholds a notice's words from a viewer who has blocked
// its author. Identity, timestamps and counts stay so the board keeps its
// shape; the title, body and image reference go (decision 2). The server
// withholds the text, so no client can disagree about it (decision 3).
func hideBlockedNotice(n *noticeItem, blocked map[string]bool) {
	if !blocked[n.AuthorID] {
		return
	}
	n.Title, n.Body, n.ImageURL, n.ImageAlt = "", "", "", ""
	n.HiddenByBlock = true
}

// hideBlockedReply is hideBlockedNotice for a reply under a notice.
func hideBlockedReply(x *replyItem, blocked map[string]bool) {
	if !blocked[x.AuthorID] {
		return
	}
	x.Body = ""
	x.HiddenByBlock = true
}

// blockedPerson is one row of the caller's own block list.
type blockedPerson struct {
	UserID      string `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	AvatarURL   string `json:"avatar_url"`
	BlockedAt   string `json:"blocked_at"`
}

// ListMyBlockedPeople handles GET /api/v1/users/me/blocked — the people the
// caller has blocked, newest first.
//
// Not paged, on purpose: it is one person's own list, a few rows in any real
// use, and it is not one of the listings TestPagedEndpointListMatchesTheHandlers
// is about (it never calls parsePaginationParams). A client that wants to show
// every blocked person must be able to, and a page boundary would hide the
// rest of a list whose whole job is to be complete.
func ListMyBlockedPeople(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		rows, err := db.Query(`SELECT b.blocked_id, `+usernameExpr("u")+`, `+displayNameExpr("u")+`,
				COALESCE(u.avatar_url, ''), b.created_at
			FROM blocked_people b JOIN users u ON u.id = b.blocked_id
			WHERE b.blocker_id = ?
			ORDER BY b.created_at DESC, b.blocked_id DESC`, user.ID)
		if err != nil {
			http.Error(w, `{"error":"failed to list blocked people"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()
		items := []blockedPerson{}
		for rows.Next() {
			var p blockedPerson
			if err := rows.Scan(&p.UserID, &p.Username, &p.DisplayName, &p.AvatarURL, &p.BlockedAt); err != nil {
				continue
			}
			items = append(items, p)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"items": items})
	}
}

// BlockPerson handles PUT /api/v1/users/me/blocked/{userId}. Idempotent:
// blocking twice is a no-op and keeps the first blocked_at. Blocking yourself
// is a 400; a person who does not exist, is the system user, or is a deleted
// account is a 404 (a tombstone is nobody to block, docs/adr/086).
func BlockPerson(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		targetID := r.PathValue("userId")
		if targetID == user.ID {
			http.Error(w, `{"error":"you cannot block yourself"}`, http.StatusBadRequest)
			return
		}
		var one int
		if err := db.QueryRow(
			`SELECT 1 FROM users WHERE id = ? AND deleted_at IS NULL AND id != ?`,
			targetID, model.SystemUserID,
		).Scan(&one); err != nil {
			http.Error(w, `{"error":"user not found"}`, http.StatusNotFound)
			return
		}
		if _, err := db.Exec(
			`INSERT OR IGNORE INTO blocked_people (blocker_id, blocked_id) VALUES (?, ?)`,
			user.ID, targetID,
		); err != nil {
			http.Error(w, `{"error":"failed to block"}`, http.StatusInternalServerError)
			return
		}
		// No audit-log line: see the note at the top of this file.
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "blocked"})
	}
}

// UnblockPerson handles DELETE /api/v1/users/me/blocked/{userId}. Idempotent:
// lifting a block that is not there is the same 200. Nothing was ever removed
// by the block, so unblocking restores everything at once (decision 11).
func UnblockPerson(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		if _, err := db.Exec(
			`DELETE FROM blocked_people WHERE blocker_id = ? AND blocked_id = ?`,
			user.ID, r.PathValue("userId"),
		); err != nil {
			http.Error(w, `{"error":"failed to unblock"}`, http.StatusInternalServerError)
			return
		}
		// No audit-log line: see the note at the top of this file.
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "unblocked"})
	}
}
