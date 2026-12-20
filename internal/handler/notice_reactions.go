package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// Reactions on notices and their replies
// (docs/adr/2026-12-08-a-notice-and-a-reply-take-reactions.md): the proposal
// comment's pattern and emoji set, behind the noticeboard's own door. A
// reaction notifies nobody and stays open when replies are off.

// reactionTarget names the table one kind of reaction lives in.
type reactionTarget struct{ table, column string }

var (
	onNotice = reactionTarget{"notice_reactions", "notice_id"}
	onReply  = reactionTarget{"notice_reply_reactions", "reply_id"}
)

// reactionsFor reads the reactions on a set of notices or replies as counts,
// marking the viewer's own. Never who: the same as on a comment. Reactions by
// somebody the viewer has blocked are counted like any other. Every id gets a
// list, empty where nobody has reacted.
func reactionsFor(db *database.DB, on reactionTarget, viewerID string, ids []string) map[string][]reactionItem {
	out := make(map[string][]reactionItem, len(ids))
	if len(ids) == 0 {
		return out
	}
	args := []interface{}{viewerID}
	for _, id := range ids {
		out[id] = []reactionItem{}
		args = append(args, id)
	}
	rows, err := db.Query("SELECT "+on.column+", emoji, COUNT(*), MAX(CASE WHEN user_id = ? THEN 1 ELSE 0 END) FROM "+on.table+
		" WHERE "+on.column+" IN (?"+strings.Repeat(",?", len(ids)-1)+") GROUP BY "+on.column+", emoji", args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var x reactionItem
		var me int
		if rows.Scan(&id, &x.Emoji, &x.Count, &me) == nil {
			x.Me = me == 1
			out[id] = append(out[id], x)
		}
	}
	return out
}

func addNoticeReactions(db *database.DB, viewerID string, items []noticeItem) {
	ids := make([]string, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	by := reactionsFor(db, onNotice, viewerID, ids)
	for i := range items {
		if !items[i].HiddenByBlock {
			items[i].Reactions = by[items[i].ID]
		}
	}
}

func addReplyReactions(db *database.DB, viewerID string, items []replyItem) {
	ids := make([]string, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	by := reactionsFor(db, onReply, viewerID, ids)
	for i := range items {
		if !items[i].HiddenByBlock {
			items[i].Reactions = by[items[i].ID]
		}
	}
}

// reactionRoom checks the caller may react to the thing in the path, and
// returns its id. Everyone outside the room gets noticeRoom's 404.
func reactionRoom(db *database.DB, w http.ResponseWriter, r *http.Request, on reactionTarget) (string, bool) {
	user := middleware.UserFromContext(r.Context())
	if on == onReply {
		x, _, ok := replyRoom(db, w, user, r.PathValue("id"))
		return x.ID, ok
	}
	n, ok := noticeRoom(db, w, user, r.PathValue("id"))
	return n.ID, ok
}

func addReaction(db *database.DB, on reactionTarget) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := reactionRoom(db, w, r, on)
		if !ok {
			return
		}
		var req struct {
			Emoji string `json:"emoji"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if !allowedEmoji[req.Emoji] {
			http.Error(w, `{"error":"invalid emoji"}`, http.StatusBadRequest)
			return
		}
		user := middleware.UserFromContext(r.Context())
		if _, err := db.Exec("INSERT INTO "+on.table+" (id, "+on.column+", user_id, emoji) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING",
			auth.NewUUIDv7(), id, user.ID, req.Emoji); err != nil {
			http.Error(w, `{"error":"failed to add reaction"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]interface{}{"reactions": reactionsFor(db, on, user.ID, []string{id})[id]})
	}
}

func removeReaction(db *database.DB, on reactionTarget) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := reactionRoom(db, w, r, on)
		if !ok {
			return
		}
		user := middleware.UserFromContext(r.Context())
		if _, err := db.Exec("DELETE FROM "+on.table+" WHERE "+on.column+" = ? AND user_id = ? AND emoji = ?",
			id, user.ID, r.PathValue("emoji")); err != nil {
			http.Error(w, `{"error":"failed to remove reaction"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"reactions": reactionsFor(db, on, user.ID, []string{id})[id]})
	}
}

// AddNoticeReaction handles POST /api/v1/notices/{id}/reactions.
func AddNoticeReaction(db *database.DB) http.HandlerFunc { return addReaction(db, onNotice) }

// RemoveNoticeReaction handles DELETE /api/v1/notices/{id}/reactions/{emoji}.
func RemoveNoticeReaction(db *database.DB) http.HandlerFunc { return removeReaction(db, onNotice) }

// AddReplyReaction handles POST /api/v1/replies/{id}/reactions.
func AddReplyReaction(db *database.DB) http.HandlerFunc { return addReaction(db, onReply) }

// RemoveReplyReaction handles DELETE /api/v1/replies/{id}/reactions/{emoji}.
func RemoveReplyReaction(db *database.DB) http.HandlerFunc { return removeReaction(db, onReply) }
