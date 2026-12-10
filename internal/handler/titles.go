package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"unicode/utf8"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// A title is a label and never a power (GitHub issue 551).
//
// "Treasurer", "Booking": a short display-only label a patch's admins put on
// a membership, or on a seat of an elected patch. It grants nothing. The
// moderator role was removed and stays removed, and a title that a handler
// ever checked would be that role coming back under another name, so the
// rule for this file and every other is: a title is written, and it is read
// into a response, and nothing is ever decided by it.
// TestNoHandlerBranchesOnATitle fails the build when that stops being true.
//
// Who writes it: a patch's own admins set one; the holder of a membership
// may clear theirs and may not set it. The holder's removal sticks:
// memberships.declines_title is set with it, and while it stands the admins'
// write is refused. Only the holder turns it off (allow_title on their own
// membership). That column is the holder's wish and is read as one; the
// title itself is still never read to decide anything. A seat's title belongs to the seat
// and outlives its holder; a membership's belongs to that membership and
// ends with it (a trigger in the migration clears it).
//
// Where it shows: wherever the membership or the seat already shows, and
// nowhere else. It rides on rows the roster gates have already decided to
// hand over (docs/adr/006, docs/adr/095), so it adds no gate of its own and
// cannot show where the membership does not.

// maxTitleLen is the longest title, in characters. Short, because it sits in
// a chip beside a role.
const maxTitleLen = 40

// normalizeTitle trims a label, collapses its inner whitespace and refuses
// what cannot be one. An empty result means "clear it".
//
// The three role words are refused. The chip beside a title states the real
// role, and a member titled "admin" would make the two disagree in the one
// place a reader looks to learn who runs the patch.
func normalizeTitle(raw string) (string, error) {
	// The same cleaning a patch name gets (cleanShownText): an invisible
	// character or a fullwidth letter must not get "Admin" past this.
	label, err := cleanShownText(raw, "a title")
	if err != nil {
		return "", err
	}
	if utf8.RuneCountInString(label) > maxTitleLen {
		return "", errors.New("a title is at most 40 characters")
	}
	// Compared with spacing ignored (shownTextKey): "Ad min" reads as the
	// role word too.
	switch shownTextKey(label) {
	case "admin", "member", "follower":
		return "", errors.New("a title cannot be the name of a role: it would read as one, and a title grants nothing")
	}
	return label, nil
}

// setMemberTitle is the admin's half of a membership's title: set it or
// clear it. Only the patch's own admins, never an instance admin holding no
// role here, on every decision method: a label changes what somebody is
// called in a list and nothing about what they may do.
func setMemberTitle(db *database.DB, w http.ResponseWriter, r *http.Request, user *model.User, nodeID, targetUserID, memID, memRole, memStatus, raw string) {
	if !userHasNodeRole(db, user.ID, nodeID, "admin") {
		http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
		return
	}
	label, err := normalizeTitle(raw)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	// A title is for somebody listed as a member. A follower, a request and
	// an invitation are not rows the member list shows.
	if label != "" && (memStatus != "active" || (memRole != "member" && memRole != "admin")) {
		http.Error(w, `{"error":"only a member of the patch can be given a title"}`, http.StatusConflict)
		return
	}
	// The holder removed one and has not allowed another. Clearing is never
	// refused: there is nothing it could put back.
	var declined bool
	if err := db.QueryRow("SELECT declines_title FROM memberships WHERE id = ?", memID).Scan(&declined); err != nil {
		http.Error(w, `{"error":"failed to save the title"}`, http.StatusInternalServerError)
		return
	}
	if label != "" && declined {
		http.Error(w, `{"error":"this member removed their title, and only they can allow another"}`, http.StatusConflict)
		return
	}
	if _, err := db.Exec("UPDATE memberships SET title_label = NULLIF(?, '') WHERE id = ?", label, memID); err != nil {
		http.Error(w, `{"error":"failed to save the title"}`, http.StatusInternalServerError)
		return
	}
	auth.LogAuditEventJSON(db, user.ID, "membership.title_set", "membership", memID,
		map[string]any{"target_user_id": targetUserID, "node_id": nodeID, "title": label}, clientIP(r))
	// The holder is told when they are given one, because it is shown beside
	// their name and theirs to remove. Clearing tells nobody.
	if label != "" && targetUserID != user.ID {
		slug, name := nodeSlugName(db, nodeID)
		notify(notifications.Event{
			Type:     notifications.MembershipTitleSet,
			NodeID:   nodeID,
			NodeSlug: slug,
			NodeName: name,
			ActorID:  user.ID,
			TargetID: targetUserID,
			Title:    "You have a title in " + name,
			Body:     "An admin of this patch gave you the title “" + label + "”. It is a label shown beside your name there and on your profile, and it changes nothing you can do. You can remove it under My Patches.",
			Link:     weblink.Patch(slug),
		})
	}
	writeJSONStatus(w, http.StatusOK, map[string]interface{}{"status": "ok", "title": label})
}

// SetSeatTitle handles PUT /api/v1/nodes/{slug}/seats/{id}/title.
//
// The title belongs to the chair: it stays when the holder changes and when
// the seat falls vacant. A patch admin's act behind seatRoom, like the
// seat's other furniture (docs/adr/100), and like adding a chair it seats
// nobody and unseats nobody. Audited; it rings no bell and is not an entry
// on the governance Record.
func SetSeatTitle(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := seatRoom(db, w, r)
		if !ok {
			return
		}
		seatID := r.PathValue("id")

		var req struct {
			Title *string `json:"title"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Title == nil {
			http.Error(w, `{"error":"body must include title"}`, http.StatusBadRequest)
			return
		}
		label, err := normalizeTitle(*req.Title)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		res, err := db.Exec("UPDATE seats SET title_label = NULLIF(?, '') WHERE id = ? AND node_id = ?", label, seatID, nodeID)
		if err != nil {
			http.Error(w, `{"error":"failed to save the title"}`, http.StatusInternalServerError)
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			http.Error(w, `{"error":"seat not found"}`, http.StatusNotFound)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "seat.title_set", "seat", seatID,
			map[string]any{"node_id": nodeID, "title": label}, clientIP(r))
		writeJSONStatus(w, http.StatusOK, map[string]interface{}{"id": seatID, "title": label})
	}
}
