package handler

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// The noticeboard (docs/adr/081): a patch's members-only room for notices.
//
// Every route here goes through inRoom, and inRoom names exactly one
// population: the patch's active admins and members. Not followers — a
// follower who could read would be back in a click after a ban, since
// following is frictionless by design. Not an instance admin holding no
// role in the patch — they curate the quilt, they are not in this room, and
// the same line was drawn for the contact card (docs/adr/080). The check is
// here, in the handler, and never a hidden tab: follower permissions hide
// tabs over public reads (docs/adr/050); this is a genuinely withheld read.

const (
	maxNoticeTitle = 140
	maxNoticeBody  = 20000
	maxReplyBody   = 5000
)

// inRoom reports whether user may read this patch's noticeboard.
func inRoom(db *database.DB, user *model.User, nodeID string) bool {
	if user == nil {
		return false
	}
	return userHasNodeRole(db, user.ID, nodeID, "member", "admin")
}

// mayPostNotice applies the patch's notice_posting setting: its admins, or
// its members too. Callers have already established the user is in the room.
func mayPostNotice(db *database.DB, user *model.User, nodeID string) bool {
	var policy string
	if err := db.QueryRow("SELECT notice_posting FROM nodes WHERE id = ?", nodeID).Scan(&policy); err != nil {
		return false
	}
	if policy == "admins" {
		return userHasNodeRole(db, user.ID, nodeID, "admin")
	}
	return true
}

// noticeItem is the JSON shape of a notice on the list and detail routes.
type noticeItem struct {
	model.Notice
	AuthorUsername    string `json:"author_username"`
	AuthorDisplayName string `json:"author_display_name"`
	// AuthorPatchName: the name the author set for this patch, blank when
	// they go by their account's (ownPatchNameExpr).
	AuthorPatchName string `json:"author_patch_name"`
	ReplyCount      int    `json:"reply_count"`
	// HiddenByBlock is true when the signed-in viewer has blocked the author:
	// the text is withheld and the row keeps its place
	// (docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md).
	HiddenByBlock bool `json:"hidden_by_block,omitempty"`
	// Reactions as counts (notice_reactions.go).
	Reactions []reactionItem `json:"reactions"`
	// Mentions are the people the body links, named as they are now
	// (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md).
	// Always an array. The body beside it has "@username" where the stored
	// text has a token.
	Mentions []mentionItem `json:"mentions"`
	// UnnamedMentions are the places in the body where a mention names
	// nobody (mentionSpan): on the noticeboard, a deleted account or a row
	// that did not travel. Always an array.
	UnnamedMentions []mentionSpan `json:"unnamed_mentions"`
}

// readMentions turns the stored body into the one a reader is sent. Every
// reader of a notice is in the room, so every name is shown. Call it after
// the block check: a hidden notice has no body and so no mentions.
func (n *noticeItem) readMentions(db *database.DB) {
	n.Body, n.Mentions, n.UnnamedMentions = renderMentions(db, noticeMentions(n.ID), n.NodeID, readerInRoom, n.Body)
}

var noticeSelect = `SELECT n.id, n.node_id, n.author_id, n.title, n.body, n.image_url, n.image_alt,
	n.replies_open, n.members_told, n.ai_use, n.created_at, n.updated_at, n.pinned_at,
	` + usernameExpr("u") + `, ` + patchNameExpr("u", "n.node_id") + `, ` + ownPatchNameExpr("u", "n.node_id") + `,
	(SELECT COUNT(*) FROM notice_replies r WHERE r.notice_id = n.id)
	FROM notices n JOIN users u ON u.id = n.author_id`

func scanNotice(row interface{ Scan(...interface{}) error }) (noticeItem, error) {
	var n noticeItem
	err := row.Scan(&n.ID, &n.NodeID, &n.AuthorID, &n.Title, &n.Body, &n.ImageURL, &n.ImageAlt,
		&n.RepliesOpen, &n.MembersTold, &n.AIUse, &n.CreatedAt, &n.UpdatedAt, &n.PinnedAt,
		&n.AuthorUsername, &n.AuthorDisplayName, &n.AuthorPatchName, &n.ReplyCount)
	n.Reactions = []reactionItem{}
	return n, err
}

// noticeRoom resolves a notice to its patch and checks the caller is in the
// room. Returns the notice and true, or writes the error and returns false.
// A notice the caller may not read is reported as not found, not forbidden:
// the room's existence is not the caller's to learn.
func noticeRoom(db *database.DB, w http.ResponseWriter, user *model.User, noticeID string) (noticeItem, bool) {
	n, err := scanNotice(db.QueryRow(noticeSelect+" JOIN nodes nd ON nd.id = n.node_id WHERE n.id = ? AND nd.status IN ('active','unclaimed') AND nd.removed_at IS NULL", noticeID))
	if err != nil || !inRoom(db, user, n.NodeID) {
		http.Error(w, `{"error":"notice not found"}`, http.StatusNotFound)
		return noticeItem{}, false
	}
	return n, true
}

// ListNotices handles GET /api/v1/nodes/{slug}/notices — pinned first, then
// newest first. The pins (never more than maxPinnedNotices) lead the first
// page on top of `limit`, and `next_cursor` walks the unpinned notices only,
// so a pin is sent once and never moves the cursor
// (docs/adr/2026-12-08-an-admin-can-pin-three-notices.md).
func ListNotices(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID := NodeIDFromSlug(db, r.PathValue("slug"))
		if nodeID == "" || !inRoom(db, user, nodeID) {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		after, limit := parsePaginationParams(r)

		query := noticeSelect + " WHERE n.node_id = ? AND n.pinned_at IS NULL"
		args := []interface{}{nodeID}
		if after != "" {
			query += " AND n.id < ?"
			args = append(args, after)
		}
		query += " ORDER BY n.id DESC LIMIT ?"
		args = append(args, limit+1)

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to list notices"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()
		blocked := blockedSetFor(db, user.ID)
		items := []noticeItem{}
		for rows.Next() {
			n, err := scanNotice(rows)
			if err != nil {
				continue
			}
			hideBlockedNotice(&n, blocked)
			n.readMentions(db)
			items = append(items, n)
		}
		var next string
		if len(items) > limit {
			next = items[limit-1].ID
			items = items[:limit]
		}

		if after == "" {
			pinned, err := pinnedNotices(db, nodeID, blocked)
			if err != nil {
				http.Error(w, `{"error":"failed to list notices"}`, http.StatusInternalServerError)
				return
			}
			items = append(pinned, items...)
		}
		addNoticeReactions(db, user.ID, items)

		var posting string
		var repliesDefault bool
		if err := db.QueryRow("SELECT notice_posting, notice_replies_default FROM nodes WHERE id = ?", nodeID).Scan(&posting, &repliesDefault); err != nil {
			log.Printf("notices: lookup notice settings for %s: %v", nodeID, err)
		}

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]interface{}{
			"items":       items,
			"next_cursor": next,
			// What this caller may do, so the page never has to guess and
			// then be told no.
			"may_post":        mayPostNotice(db, user, nodeID),
			"may_pin":         userHasNodeRole(db, user.ID, nodeID, "admin"),
			"replies_default": repliesDefault,
			"notice_posting":  posting,
		})
	}
}

// noticeRequest is the body of create and update: the notice, whole.
type noticeRequest struct {
	Title       string `json:"title"`
	Body        string `json:"body"`
	ImageURL    string `json:"image_url"`
	ImageAlt    string `json:"image_alt"`
	RepliesOpen *bool  `json:"replies_open"`
	// TellMembers is the one way a notice reaches the bell (docs/adr/081).
	// Off unless the author reaches for it; honoured on create only.
	TellMembers bool `json:"tell_members"`
	// Whether AI made the notice
	// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md).
	AIUse *string `json:"ai_use"`
}

func (req *noticeRequest) validate() string {
	req.Title = strings.TrimSpace(req.Title)
	req.Body = strings.TrimSpace(req.Body)
	req.ImageURL = strings.TrimSpace(req.ImageURL)
	req.ImageAlt = strings.TrimSpace(req.ImageAlt)
	switch {
	case req.Title == "":
		return "a notice needs a title"
	case len(req.Title) > maxNoticeTitle:
		return "keep the title under 140 characters"
	case len(req.Body) > maxNoticeBody:
		return "that notice is too long"
	}
	return validateImageRef(req.ImageURL, req.ImageAlt)
}

// CreateNotice handles POST /api/v1/nodes/{slug}/notices.
func CreateNotice(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")
		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" || !inRoom(db, user, nodeID) {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		if !mayPostNotice(db, user, nodeID) {
			http.Error(w, `{"error":"this patch's admins put up its notices"}`, http.StatusForbidden)
			return
		}

		var req noticeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if msg := req.validate(); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}
		if msg := checkAIAnswer(db, "ai_use", req.AIUse); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}

		repliesOpen := true
		if err := db.QueryRow("SELECT notice_replies_default FROM nodes WHERE id = ?", nodeID).Scan(&repliesOpen); err != nil {
			log.Printf("notices: lookup replies default for %s: %v", nodeID, err)
		}
		if req.RepliesOpen != nil {
			repliesOpen = *req.RepliesOpen
		}

		id := auth.NewUUIDv7()
		now := clock.Now()
		// The stored body carries a token where the typed one names somebody
		// in the room; the rows are written once the notice exists.
		plan := planMentions(db, noticeMentions(id), nodeID, true, req.Body)
		_, err := db.Exec(`INSERT INTO notices (id, node_id, author_id, title, body, image_url, image_alt, replies_open, members_told, ai_use, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, nodeID, user.ID, req.Title, plan.Body, req.ImageURL, req.ImageAlt, repliesOpen, req.TellMembers, aiAnswerValue(req.AIUse), now, now)
		if err != nil {
			http.Error(w, `{"error":"failed to create notice"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "notice.create", "notice", id,
			map[string]any{"node_id": nodeID, "members_told": req.TellMembers}, clientIP(r))

		var nodeName string
		if err := db.QueryRow("SELECT name FROM nodes WHERE id = ?", nodeID).Scan(&nodeName); err != nil {
			log.Printf("notices: lookup node %s name: %v", nodeID, err)
		}
		posted := notifications.Event{
			Type:     notifications.NoticePosted,
			NodeID:   nodeID,
			NodeSlug: slug,
			NodeName: nodeName,
			ActorID:  user.ID,
			EntityID: id,
			Title:    req.Title,
			Link:     weblink.Notice(slug, id),
		}
		// The board is the room's, so the line is the notice as the room
		// reads it, and never the text as typed (mentionExcerpt).
		rung := plan.save(db, user.ID)
		posted.Body = mentionExcerpt(db, noticeMentions(id), nodeID, readerInRoom, plan.Body, 200)
		// A mention rings the person it names whether or not the author
		// told the room, and somebody it reached does not also hear
		// notice.posted for the same notice.
		mentioned := posted
		mentioned.Title = "You were mentioned in: " + req.Title
		var thread *notifications.Event
		if req.TellMembers {
			thread = &posted
		}
		notifyWithMentions(mentionEvents(notifications.NoticeMention, rung, mentioned), thread)

		n, _ := scanNotice(db.QueryRow(noticeSelect+" WHERE n.id = ?", id))
		n.readMentions(db)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		encodeJSON(w, n)
	}
}

// GetNotice handles GET /api/v1/notices/{id}.
func GetNotice(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		n, ok := noticeRoom(db, w, user, r.PathValue("id"))
		if !ok {
			return
		}
		hideBlockedNotice(&n, blockedSetFor(db, user.ID))
		if !n.HiddenByBlock {
			n.Reactions = reactionsFor(db, onNotice, user.ID, []string{n.ID})[n.ID]
		}
		n.readMentions(db)
		var slug string
		if err := db.QueryRow("SELECT slug FROM nodes WHERE id = ?", n.NodeID).Scan(&slug); err != nil {
			log.Printf("notices: lookup node %s slug: %v", n.NodeID, err)
		}
		isAdmin := userHasNodeRole(db, user.ID, n.NodeID, "admin")
		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]interface{}{
			"notice":    n,
			"node_slug": slug,
			// The two things the page decides from: editing is the author's;
			// the reply switch and removal are the author's or an admin's.
			"may_edit":   n.AuthorID == user.ID,
			"may_manage": n.AuthorID == user.ID || isAdmin,
			// Pinning is an admin's, on every patch.
			"may_pin": isAdmin,
		})
	}
}

// UpdateNotice handles PATCH /api/v1/notices/{id}. The author edits the
// notice; the author or a patch admin flips replies_open — at any time, and
// switching it off keeps the replies already made (docs/adr/081, tool 1).
func UpdateNotice(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		n, ok := noticeRoom(db, w, user, r.PathValue("id"))
		if !ok {
			return
		}
		isAuthor := n.AuthorID == user.ID
		isAdmin := userHasNodeRole(db, user.ID, n.NodeID, "admin")

		var req struct {
			Title       *string `json:"title"`
			Body        *string `json:"body"`
			ImageURL    *string `json:"image_url"`
			ImageAlt    *string `json:"image_alt"`
			RepliesOpen *bool   `json:"replies_open"`
			// Absent keeps the stored answer; "" withdraws it, except
			// where the quilt requires one.
			AIUse *string `json:"ai_use"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		editing := req.Title != nil || req.Body != nil || req.ImageURL != nil || req.ImageAlt != nil || req.AIUse != nil
		if editing {
			if !isAuthor {
				http.Error(w, `{"error":"only the author can edit a notice"}`, http.StatusForbidden)
				return
			}
			full := noticeRequest{Title: n.Title, Body: n.Body, ImageURL: n.ImageURL, ImageAlt: n.ImageAlt}
			if req.Title != nil {
				full.Title = *req.Title
			}
			if req.Body != nil {
				full.Body = *req.Body
			}
			if req.ImageURL != nil {
				full.ImageURL = *req.ImageURL
			}
			if req.ImageAlt != nil {
				full.ImageAlt = *req.ImageAlt
			}
			if msg := full.validate(); msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
			aiUse := n.AIUse
			if req.AIUse != nil {
				if msg := checkAIAnswer(db, "ai_use", req.AIUse); msg != "" {
					writeJSONError(w, http.StatusBadRequest, msg)
					return
				}
				aiUse = aiAnswerValue(req.AIUse)
			}
			// A body that was sent is typed text and is resolved again; one
			// that was not is the stored text, tokens and all, and is left
			// alone. An edit rings only somebody it newly names.
			var plan mentionPlan
			if req.Body != nil {
				plan = planMentions(db, noticeMentions(n.ID), n.NodeID, true, full.Body)
				full.Body = plan.Body
			}
			if _, err := db.Exec(`UPDATE notices SET title = ?, body = ?, image_url = ?, image_alt = ?, ai_use = ?, updated_at = ? WHERE id = ?`,
				full.Title, full.Body, full.ImageURL, full.ImageAlt, aiUse, clock.Now(), n.ID); err != nil {
				http.Error(w, `{"error":"failed to update notice"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEvent(db, user.ID, "notice.update", "notice", n.ID, "{}", clientIP(r))
			if req.Body != nil {
				if rung := plan.save(db, user.ID); len(rung) > 0 {
					var slug, nodeName string
					_ = db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", n.NodeID).Scan(&slug, &nodeName)
					notifyWithMentions(mentionEvents(notifications.NoticeMention, rung, notifications.Event{
						NodeID: n.NodeID, NodeSlug: slug, NodeName: nodeName, ActorID: user.ID, EntityID: n.ID,
						Title: "You were mentioned in: " + full.Title,
						Body:  mentionExcerpt(db, noticeMentions(n.ID), n.NodeID, readerInRoom, plan.Body, 200),
						Link:  weblink.Notice(slug, n.ID),
					}), nil)
				}
			}
		}

		if req.RepliesOpen != nil {
			if !isAuthor && !isAdmin {
				http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
				return
			}
			if _, err := db.Exec("UPDATE notices SET replies_open = ? WHERE id = ?", *req.RepliesOpen, n.ID); err != nil {
				http.Error(w, `{"error":"failed to update notice"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEventJSON(db, user.ID, "notice.replies", "notice", n.ID,
				map[string]any{"node_id": n.NodeID, "author_id": n.AuthorID, "replies_open": *req.RepliesOpen}, clientIP(r))
		}

		out, _ := scanNotice(db.QueryRow(noticeSelect+" WHERE n.id = ?", n.ID))
		// An admin who flips replies_open on a notice by someone they have
		// blocked gets the same hidden notice back as on the board.
		hideBlockedNotice(&out, blockedSetFor(db, user.ID))
		if !out.HiddenByBlock {
			out.Reactions = reactionsFor(db, onNotice, user.ID, []string{out.ID})[out.ID]
		}
		out.readMentions(db)
		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, out)
	}
}

// DeleteNotice handles DELETE /api/v1/notices/{id} — the author or a patch
// admin takes it down. Hard delete, replies with it, audited.
func DeleteNotice(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		n, ok := noticeRoom(db, w, user, r.PathValue("id"))
		if !ok {
			return
		}
		if n.AuthorID != user.ID && !userHasNodeRole(db, user.ID, n.NodeID, "admin") {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}
		if _, err := db.Exec("DELETE FROM notices WHERE id = ?", n.ID); err != nil {
			http.Error(w, `{"error":"failed to delete notice"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "notice.delete", "notice", n.ID,
			map[string]any{"node_id": n.NodeID, "author_id": n.AuthorID}, clientIP(r))
		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]string{"status": "deleted"})
	}
}

// replyItem is the JSON shape of a reply.
type replyItem struct {
	model.NoticeReply
	AuthorUsername    string `json:"author_username"`
	AuthorDisplayName string `json:"author_display_name"`
	// AuthorPatchName: see noticeItem.
	AuthorPatchName string `json:"author_patch_name"`
	// HiddenByBlock: see noticeItem.
	HiddenByBlock bool           `json:"hidden_by_block,omitempty"`
	Reactions     []reactionItem `json:"reactions"`
	// Mentions and UnnamedMentions: see noticeItem.
	Mentions        []mentionItem `json:"mentions"`
	UnnamedMentions []mentionSpan `json:"unnamed_mentions"`
}

// readMentions: see noticeItem.readMentions. nodeID is the notice's patch.
func (x *replyItem) readMentions(db *database.DB, nodeID string) {
	x.Body, x.Mentions, x.UnnamedMentions = renderMentions(db, replyMentions(x.ID), nodeID, readerInRoom, x.Body)
}

var replySelect = `SELECT r.id, r.notice_id, r.author_id, r.body, r.created_at, r.updated_at, ` + usernameExpr("u") + `, ` + patchNameExpr("u", "(SELECT nn.node_id FROM notices nn WHERE nn.id = r.notice_id)") + `, ` + ownPatchNameExpr("u", "(SELECT nn.node_id FROM notices nn WHERE nn.id = r.notice_id)") + `
	FROM notice_replies r JOIN users u ON u.id = r.author_id`

func scanReply(row interface{ Scan(...interface{}) error }) (replyItem, error) {
	var x replyItem
	err := row.Scan(&x.ID, &x.NoticeID, &x.AuthorID, &x.Body, &x.CreatedAt, &x.UpdatedAt, &x.AuthorUsername, &x.AuthorDisplayName, &x.AuthorPatchName)
	x.Reactions = []reactionItem{}
	return x, err
}

// ListReplies handles GET /api/v1/notices/{id}/replies — oldest first, a
// flat list (docs/adr/081, decision 2).
func ListReplies(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		n, ok := noticeRoom(db, w, user, r.PathValue("id"))
		if !ok {
			return
		}
		after, limit := parsePaginationParams(r)
		query := replySelect + " WHERE r.notice_id = ?"
		args := []interface{}{n.ID}
		if after != "" {
			query += " AND r.id > ?"
			args = append(args, after)
		}
		query += " ORDER BY r.id ASC LIMIT ?"
		args = append(args, limit+1)
		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to list replies"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()
		blocked := blockedSetFor(db, user.ID)
		items := []replyItem{}
		for rows.Next() {
			x, err := scanReply(rows)
			if err != nil {
				continue
			}
			hideBlockedReply(&x, blocked)
			x.readMentions(db, n.NodeID)
			items = append(items, x)
		}
		var next string
		if len(items) > limit {
			next = items[limit-1].ID
			items = items[:limit]
		}
		addReplyReactions(db, user.ID, items)
		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]interface{}{"items": items, "next_cursor": next})
	}
}

// CreateReply handles POST /api/v1/notices/{id}/replies — anyone in the
// room, while the notice takes replies.
func CreateReply(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		n, ok := noticeRoom(db, w, user, r.PathValue("id"))
		if !ok {
			return
		}
		if !n.RepliesOpen {
			http.Error(w, `{"error":"replies are off on this notice"}`, http.StatusForbidden)
			return
		}
		var req struct {
			Body string `json:"body"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		req.Body = strings.TrimSpace(req.Body)
		if req.Body == "" || len(req.Body) > maxReplyBody {
			http.Error(w, `{"error":"a reply needs a body under 5000 characters"}`, http.StatusBadRequest)
			return
		}

		id := auth.NewUUIDv7()
		now := clock.Now()
		plan := planMentions(db, replyMentions(id), n.NodeID, true, req.Body)
		if _, err := db.Exec(`INSERT INTO notice_replies (id, notice_id, author_id, body, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			id, n.ID, user.ID, plan.Body, now, now); err != nil {
			http.Error(w, `{"error":"failed to create reply"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "notice.reply", "notice_reply", id, map[string]any{"notice_id": n.ID}, clientIP(r))

		// Participants only: the author and those who already replied —
		// which, now, includes this replier, and the actor filter removes
		// them (docs/adr/081, decision 4).
		var slug, nodeName string
		if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", n.NodeID).Scan(&slug, &nodeName); err != nil {
			log.Printf("notices: lookup node %s for reply: %v", n.NodeID, err)
		}
		replied := notifications.Event{
			Type:     notifications.NoticeReply,
			NodeID:   n.NodeID,
			NodeSlug: slug,
			NodeName: nodeName,
			ActorID:  user.ID,
			EntityID: n.ID,
			Title:    "Reply on: " + n.Title,
			Link:     weblink.Notice(slug, n.ID),
		}
		rung := plan.save(db, user.ID)
		replied.Body = mentionExcerpt(db, replyMentions(id), n.NodeID, readerInRoom, plan.Body, 200)
		// A mention is the one way a reply reaches somebody who has not
		// joined the conversation, and they are in the room already.
		mentioned := replied
		mentioned.Title = "You were mentioned in a reply on: " + n.Title
		notifyWithMentions(mentionEvents(notifications.NoticeMention, rung, mentioned), &replied)

		x, _ := scanReply(db.QueryRow(replySelect+" WHERE r.id = ?", id))
		x.readMentions(db, n.NodeID)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		encodeJSON(w, x)
	}
}

// replyRoom resolves a reply to its notice's room.
func replyRoom(db *database.DB, w http.ResponseWriter, user *model.User, replyID string) (replyItem, noticeItem, bool) {
	x, err := scanReply(db.QueryRow(replySelect+" WHERE r.id = ?", replyID))
	if err != nil {
		http.Error(w, `{"error":"reply not found"}`, http.StatusNotFound)
		return replyItem{}, noticeItem{}, false
	}
	n, ok := noticeRoom(db, w, user, x.NoticeID)
	return x, n, ok
}

// UpdateReply handles PATCH /api/v1/replies/{id} — the author edits.
func UpdateReply(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		x, n, ok := replyRoom(db, w, user, r.PathValue("id"))
		if !ok {
			return
		}
		if x.AuthorID != user.ID {
			http.Error(w, `{"error":"only the author can edit a reply"}`, http.StatusForbidden)
			return
		}
		var req struct {
			Body string `json:"body"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		req.Body = strings.TrimSpace(req.Body)
		if req.Body == "" || len(req.Body) > maxReplyBody {
			http.Error(w, `{"error":"a reply needs a body under 5000 characters"}`, http.StatusBadRequest)
			return
		}
		plan := planMentions(db, replyMentions(x.ID), n.NodeID, true, req.Body)
		if _, err := db.Exec("UPDATE notice_replies SET body = ?, updated_at = ? WHERE id = ?",
			plan.Body, clock.Now(), x.ID); err != nil {
			http.Error(w, `{"error":"failed to update reply"}`, http.StatusInternalServerError)
			return
		}
		// An edit rings only somebody it newly names.
		if rung := plan.save(db, user.ID); len(rung) > 0 {
			var slug, nodeName string
			_ = db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", n.NodeID).Scan(&slug, &nodeName)
			notifyWithMentions(mentionEvents(notifications.NoticeMention, rung, notifications.Event{
				NodeID: n.NodeID, NodeSlug: slug, NodeName: nodeName, ActorID: user.ID, EntityID: n.ID,
				Title: "You were mentioned in a reply on: " + n.Title,
				Body:  mentionExcerpt(db, replyMentions(x.ID), n.NodeID, readerInRoom, plan.Body, 200),
				Link:  weblink.Notice(slug, n.ID),
			}), nil)
		}
		out, _ := scanReply(db.QueryRow(replySelect+" WHERE r.id = ?", x.ID))
		out.Reactions = reactionsFor(db, onReply, user.ID, []string{out.ID})[out.ID]
		out.readMentions(db, n.NodeID)
		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, out)
	}
}

// DeleteReply handles DELETE /api/v1/replies/{id} — the author or a patch
// admin removes it. Hard delete, audited; flat replies orphan nothing
// (docs/adr/081, tool 2).
func DeleteReply(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		x, n, ok := replyRoom(db, w, user, r.PathValue("id"))
		if !ok {
			return
		}
		if x.AuthorID != user.ID && !userHasNodeRole(db, user.ID, n.NodeID, "admin") {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}
		if _, err := db.Exec("DELETE FROM notice_replies WHERE id = ?", x.ID); err != nil {
			http.Error(w, `{"error":"failed to delete reply"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "notice.reply_delete", "notice_reply", x.ID,
			map[string]any{"node_id": n.NodeID, "notice_id": n.ID, "author_id": x.AuthorID}, clientIP(r))
		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]string{"status": "deleted"})
	}
}

// excerpt trims a body for a notification line. Notices, proposals and
// comments all send one: a notification carrying a whole proposal is the
// proposal, read in the wrong place. n counts characters, not bytes, so a
// cut never lands inside a multi-byte one and leaves invalid UTF-8.
func excerpt(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n])) + "…"
}
