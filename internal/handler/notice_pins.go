package handler

import (
	"encoding/json"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// Pinned notices (docs/adr/2026-12-08-an-admin-can-pin-three-notices.md). A
// patch's admins keep up to three notices at the top of its board. Pinning
// rings nobody: it says where a notice sits, not that there is news.

const maxPinnedNotices = 3

// pinnedNotices reads a patch's pins, the most recently pinned first.
func pinnedNotices(db *database.DB, nodeID string, blocked map[string]bool) ([]noticeItem, error) {
	rows, err := db.Query(noticeSelect+
		" WHERE n.node_id = ? AND n.pinned_at IS NOT NULL ORDER BY n.pinned_at DESC, n.id DESC", nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []noticeItem{}
	for rows.Next() {
		n, err := scanNotice(rows)
		if err != nil {
			continue
		}
		hideBlockedNotice(&n, blocked)
		// A pinned notice is read like any other: the stored body carries
		// mention tokens, and a raw one must never be sent.
		n.readMentions(db)
		items = append(items, n)
	}
	return items, rows.Err()
}

// PinNotice handles PUT /api/v1/notices/{id}/pin.
func PinNotice(db *database.DB) http.HandlerFunc { return setPin(db, true) }

// UnpinNotice handles DELETE /api/v1/notices/{id}/pin.
func UnpinNotice(db *database.DB) http.HandlerFunc { return setPin(db, false) }

// setPin is both verbs. Each is idempotent: asking for the state a notice is
// already in changes nothing and writes no audit line.
func setPin(db *database.DB, pin bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		n, ok := noticeRoom(db, w, user, r.PathValue("id"))
		if !ok {
			return
		}
		if !userHasNodeRole(db, user.ID, n.NodeID, "admin") {
			http.Error(w, `{"error":"only this patch's admins can pin a notice"}`, http.StatusForbidden)
			return
		}

		var query, action string
		var args []interface{}
		if pin {
			// The count is part of the write, so two admins pinning at once
			// cannot put a fourth on the board.
			query = `UPDATE notices SET pinned_at = ? WHERE id = ? AND pinned_at IS NULL
				AND (SELECT COUNT(*) FROM notices WHERE node_id = ? AND pinned_at IS NOT NULL) < ?`
			args = []interface{}{clock.Now(), n.ID, n.NodeID, maxPinnedNotices}
			action = "notice.pin"
		} else {
			query = "UPDATE notices SET pinned_at = NULL WHERE id = ? AND pinned_at IS NOT NULL"
			args = []interface{}{n.ID}
			action = "notice.unpin"
		}
		res, err := db.Exec(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to update notice"}`, http.StatusInternalServerError)
			return
		}

		out, err := scanNotice(db.QueryRow(noticeSelect+" WHERE n.id = ?", n.ID))
		if err != nil {
			http.Error(w, `{"error":"notice not found"}`, http.StatusNotFound)
			return
		}
		if changed, _ := res.RowsAffected(); changed > 0 {
			auth.LogAuditEventJSON(db, user.ID, action, "notice", n.ID,
				map[string]any{"node_id": n.NodeID}, clientIP(r))
		} else if pin && out.PinnedAt == nil {
			writeJSONError(w, http.StatusConflict, "three notices are already pinned. Unpin one first.")
			return
		}

		hideBlockedNotice(&out, blockedSetFor(db, user.ID))
		if !out.HiddenByBlock {
			out.Reactions = reactionsFor(db, onNotice, user.ID, []string{out.ID})[out.ID]
		}
		out.readMentions(db)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	}
}
