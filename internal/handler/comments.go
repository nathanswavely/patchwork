package handler

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// allowedEmoji is the set of valid reaction emoji.
var allowedEmoji = map[string]bool{
	"👍":  true,
	"👎":  true,
	"❤️": true,
	"🤔":  true,
	"🎉":  true,
	"👀":  true,
}

// commentItem is the JSON shape returned by ListComments.
type commentItem struct {
	ID         string `json:"id"`
	Body       string `json:"body"`
	AuthorName string `json:"author_name"`
	// AuthorUsername is blank for a deleted account (usernameExpr), so a
	// client has nowhere to link; it stays present on a hidden comment.
	AuthorUsername string `json:"author_username"`
	// AuthorPatchName is the name the author set for this patch, blank when
	// they go by their account's. It says whether to show the handle beside
	// the name (ownPatchNameExpr).
	AuthorPatchName string         `json:"author_patch_name"`
	AuthorID        string         `json:"author_id"`
	CreatedAt       string         `json:"created_at"`
	UpdatedAt       string         `json:"updated_at"`
	ParentID        *string        `json:"parent_id"`
	Replies         []commentItem  `json:"replies"`
	Reactions       []reactionItem `json:"reactions"`
	// HiddenByBlock is true when the signed-in viewer has blocked the author:
	// the body is withheld, and the id, author, parent and replies stay so the
	// thread keeps its shape (docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md).
	HiddenByBlock bool `json:"hidden_by_block,omitempty"`
	// VoteReason is true while some reject is linked to this comment as its
	// reason (docs/adr/2026-12-06-a-reject-under-consensus-says-why.md). Derived by join: a
	// voter who changes their mind clears the link and the comment stays.
	VoteReason bool `json:"vote_reason"`
	// Mentions are the people the body links, named as they are now
	// (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md).
	// Always an array. The body beside it has "@username" where the stored
	// text has a token.
	Mentions []mentionItem `json:"mentions"`
	// UnnamedMentions are the places in the body where a mention names
	// nobody to this reader (mentionSpan). Always an array.
	UnnamedMentions []mentionSpan `json:"unnamed_mentions"`
}

type reactionItem struct {
	Emoji string `json:"emoji"`
	Count int    `json:"count"`
	Me    bool   `json:"me"`
}

// ListComments handles GET /api/v1/proposals/{id}/comments.
// Returns threaded comments with reactions.
func ListComments(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		proposalID := r.PathValue("id")

		// The discussion under a proposal follows the proposal
		// (docs/adr/2026-09-18-the-default-should-match-the-assumption.md).
		// This route was mounted bare — no auth wrapper, no viewer at all —
		// which is how a thread nobody meant to publish became world-readable
		// with every commenter named. It is AuthOptional now so there is
		// somebody to check.
		//
		// 404 rather than an empty list, matching the single proposal: the
		// thread is reached from a proposal that already answered 404, so an
		// empty 200 here would only ever be read by somebody who guessed.
		var commentNodeID string
		if err := db.QueryRow(
			`SELECT p.node_id FROM proposals p
			 JOIN nodes n ON n.id = p.node_id
			 WHERE p.id = ? AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`, proposalID,
		).Scan(&commentNodeID); err != nil {
			http.Error(w, `{"error":"proposal not found"}`, http.StatusNotFound)
			return
		}
		if !canReadProposal(db, r, commentNodeID, proposalID) {
			http.Error(w, `{"error":"proposal not found"}`, http.StatusNotFound)
			return
		}

		// Determine current user (optional, for reaction "me" flag).
		var currentUserID string
		cookie, _ := r.Cookie(auth.CookieName)
		if cookie != nil {
			if u, _ := auth.ValidateSession(db, cookie.Value); u != nil && u.SuspendedAt == nil {
				currentUserID = u.ID
			}
		}

		// Fetch all comments for this proposal.
		rows, err := db.Query(
			`SELECT c.id, c.body, `+patchNameExpr("u", "(SELECT pp.node_id FROM proposals pp WHERE pp.id = c.proposal_id)")+` as author_name, `+usernameExpr("u")+` as author_username, `+ownPatchNameExpr("u", "(SELECT pp.node_id FROM proposals pp WHERE pp.id = c.proposal_id)")+`, c.author_id, c.created_at, c.updated_at, c.parent_id,
			 `+voteReasonExpr+` as vote_reason
			 FROM proposal_comments c
			 LEFT JOIN users u ON u.id = c.author_id
			 WHERE c.proposal_id = ?
			 ORDER BY c.created_at ASC`, boolInt(viewerIsInPatchRoom(db, r, commentNodeID)), proposalID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to list comments"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		// Build a flat list and index by ID.
		type flatComment struct {
			commentItem
			parentID *string
		}
		var all []flatComment
		byID := make(map[string]int) // id -> index in all

		blocked := blockedSetFor(db, currentUserID)
		reader := commentReader(db, commentNodeID, proposalID, viewerIsInPatchRoom(db, r, commentNodeID))
		for rows.Next() {
			var c flatComment
			if err := rows.Scan(&c.ID, &c.Body, &c.AuthorName, &c.AuthorUsername, &c.AuthorPatchName, &c.AuthorID, &c.CreatedAt, &c.UpdatedAt, &c.parentID, &c.VoteReason); err != nil {
				continue
			}
			// Each comment is judged on its own author, and before any reply
			// is attached to its parent, so a hidden comment's children still
			// come back under it. Reactions stay as counts.
			if blocked[c.AuthorID] {
				c.Body = ""
				c.HiddenByBlock = true
			}
			// Outside the room, a published thread names everybody but a
			// member who hid themselves (commentReader).
			c.Body, c.Mentions, c.UnnamedMentions = renderMentions(db, commentMentions(c.ID), commentNodeID, reader, c.Body)
			c.ParentID = c.parentID
			c.Replies = []commentItem{}
			c.Reactions = []reactionItem{}
			byID[c.ID] = len(all)
			all = append(all, c)
		}

		// Fetch all reactions grouped by comment.
		reactionRows, err := db.Query(
			`SELECT cr.comment_id, cr.emoji, COUNT(*) as cnt,
			 MAX(CASE WHEN cr.user_id = ? THEN 1 ELSE 0 END) as me
			 FROM comment_reactions cr
			 JOIN proposal_comments pc ON pc.id = cr.comment_id
			 WHERE pc.proposal_id = ?
			 GROUP BY cr.comment_id, cr.emoji`,
			currentUserID, proposalID,
		)
		if err == nil {
			defer reactionRows.Close()
			for reactionRows.Next() {
				var commentID, emoji string
				var count, me int
				if err := reactionRows.Scan(&commentID, &emoji, &count, &me); err != nil {
					continue
				}
				if idx, ok := byID[commentID]; ok {
					all[idx].Reactions = append(all[idx].Reactions, reactionItem{
						Emoji: emoji,
						Count: count,
						Me:    me == 1,
					})
				}
			}
		}

		// Index each comment's replies, then build the tree from the top.
		// Copying a reply into its parent as the rows went by dropped every
		// reply to a reply (#504): the copy was taken before that reply's own
		// replies were attached. A parent always exists before its reply, so
		// the walk cannot loop.
		children := make(map[int][]int)
		for i := range all {
			if all[i].parentID != nil {
				if parentIdx, ok := byID[*all[i].parentID]; ok {
					children[parentIdx] = append(children[parentIdx], i)
				}
			}
		}
		var build func(i int) commentItem
		build = func(i int) commentItem {
			item := all[i].commentItem
			item.Replies = []commentItem{}
			for _, j := range children[i] {
				item.Replies = append(item.Replies, build(j))
			}
			return item
		}

		var topLevel []commentItem
		for i := range all {
			if all[i].parentID == nil {
				topLevel = append(topLevel, build(i))
			}
		}

		if topLevel == nil {
			topLevel = []commentItem{}
		}

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]interface{}{
			"items": topLevel,
		})
	}
}

// voteReasonExpr says whether some reject is linked to comment c as its
// reason. The one parameter is whether the viewer is in the patch's room: to
// anyone outside it a hidden member's ballot is not named, and a tag on their
// comment would name it (docs/adr/006), so the link reads false there.
const voteReasonExpr = `EXISTS(SELECT 1 FROM votes v
	JOIN proposals vp ON vp.id = v.proposal_id
	LEFT JOIN memberships vm ON vm.user_id = v.user_id AND vm.node_id = vp.node_id
	WHERE v.comment_id = c.id AND v.proposal_id = c.proposal_id AND (? = 1 OR COALESCE(vm.visible, 1) = 1))`

// sqlExecer is the one method insertProposalComment needs, so the same insert
// runs on the connection (CreateComment) or inside a vote's transaction.
type sqlExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// insertProposalComment writes a proposal comment row. CreateComment and a
// reject's reason (VoteOnProposal) both use it, so a comment is one shape
// wherever it came from.
func insertProposalComment(q sqlExecer, id, proposalID string, parentID *string, authorID, body string) error {
	_, err := q.Exec(
		`INSERT INTO proposal_comments (id, proposal_id, parent_id, author_id, body) VALUES (?, ?, ?, ?, ?)`,
		id, proposalID, parentID, authorID, body,
	)
	return err
}

// announceProposalComment is everything that follows a committed comment: the
// audit line, the mentions and the bell. Shared for the same reason as the
// insert. plan is what planMentions made of the typed body before the insert,
// so the stored body and the rows it rings are one decision.
func announceProposalComment(db *database.DB, r *http.Request, user *model.User, nodeID, proposalID, id string, plan mentionPlan) {
	// Speech, and kept (docs/adr/115), but still the instance role
	// speaking where this caller's standing in the patch would not: no
	// role at all, or a follower where followers may not join in.
	without := actingWithoutRole(db, user, nodeID, "follower", "member", "admin") ||
		(actingWithoutRole(db, user, nodeID, "member", "admin") && !followerMayJoinProposals(db, user.ID, nodeID))
	auth.LogAuditEventJSON(db, user.ID, "comment.create", "comment", id,
		reachDetail(map[string]any{"proposal_id": proposalID}, without), clientIP(r))

	// Notify proposal participants about the new comment.
	var nodeSlugN, nodeNameN, proposalTitle string
	if err := db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&nodeSlugN, &nodeNameN); err != nil {
		log.Printf("comments: lookup node %s: %v", nodeID, err)
	}
	if err := db.QueryRow("SELECT title FROM proposals WHERE id = ?", proposalID).Scan(&proposalTitle); err != nil {
		log.Printf("comments: lookup proposal %s: %v", proposalID, err)
	}
	commented := notifications.Event{
		Type:     notifications.ProposalComment,
		NodeID:   nodeID,
		NodeSlug: nodeSlugN,
		NodeName: nodeNameN,
		ActorID:  user.ID,
		EntityID: proposalID,
		Title:    "New comment on: " + proposalTitle,
		Link:     weblink.Proposal(nodeSlugN, proposalID),
	}
	rung := plan.save(db, user.ID)
	// The participants of a public proposal include followers and
	// people who have since left, so the line they are sent is the
	// comment as somebody outside the room reads it on the page: the
	// names a published thread shows, and on a closed record only the
	// members list's (commentReader).
	commented.Body = mentionExcerpt(db, commentMentions(id), nodeID, commentReader(db, nodeID, proposalID, false), plan.Body, 200)
	// Somebody a mention reached does not also hear proposal.comment
	// for the same comment. They are in the room, or there would be no
	// mention, so theirs is the comment as the room reads it.
	mentioned := commented
	mentioned.Title = "You were mentioned under: " + proposalTitle
	mentioned.Body = mentionExcerpt(db, commentMentions(id), nodeID, readerInRoom, plan.Body, 200)
	notifyWithMentions(mentionEvents(notifications.ProposalMention, rung, mentioned), &commented)
}

// CreateComment handles POST /api/v1/proposals/{id}/comments.
func CreateComment(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		proposalID := r.PathValue("id")

		// Get proposal's node (live patches only).
		var nodeID string
		err := db.QueryRow(
			`SELECT p.node_id FROM proposals p
			 JOIN nodes n ON n.id = p.node_id
			 WHERE p.id = ? AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`, proposalID,
		).Scan(&nodeID)
		if err != nil {
			http.Error(w, `{"error":"proposal not found"}`, http.StatusNotFound)
			return
		}

		// Deliberation is open to everyone with standing here, followers
		// included — the one governance act that is. Voting is deciding and
		// proposing raises the question; commenting is neither, so the rung
		// that carries no vote still carries a voice (docs/adr/044).
		//
		// The roles are named rather than left to a "has a membership row"
		// helper. That helper read as "is a member", admitted followers, and
		// was wrong at four doors in a row before it was gone.
		if user.Role != "admin" && !userHasNodeRole(db, user.ID, nodeID, "follower", "member", "admin") {
			http.Error(w, `{"error":"must be member of node"}`, http.StatusForbidden)
			return
		}

		// ...unless the patch has told its followers that proposals are not
		// theirs to take part in. `follower_permissions.proposals` is off, the
		// workspace hides the tab, and a follower commenting anyway was the
		// one place that setting had no effect (docs/adr/050).
		//
		// This gates taking part, not reading: proposals and their comments
		// are a public read, so the setting cannot and does not hide them —
		// an anonymous visitor sees the same thread. What a patch is saying
		// by switching it off is about participation, and participation is
		// where it can be honoured.
		if user.Role != "admin" && !followerMayJoinProposals(db, user.ID, nodeID) {
			http.Error(w, `{"error":"this patch does not include followers in its proposals"}`, http.StatusForbidden)
			return
		}
		// A closed governance record or removal thread is the room's alone:
		// a follower who cannot read the proposal cannot comment on it.
		if !canReadGovernanceRecord(db, r, nodeID) || removalClosedTo(db, r, nodeID, proposalID) {
			http.Error(w, `{"error":"proposal not found"}`, http.StatusNotFound)
			return
		}

		var req struct {
			Body     string  `json:"body"`
			ParentID *string `json:"parent_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.Body == "" {
			http.Error(w, `{"error":"body is required"}`, http.StatusBadRequest)
			return
		}

		// Validate parent_id if provided.
		if req.ParentID != nil && *req.ParentID != "" {
			var parentProposalID string
			err := db.QueryRow("SELECT proposal_id FROM proposal_comments WHERE id = ?", *req.ParentID).Scan(&parentProposalID)
			if err != nil || parentProposalID != proposalID {
				http.Error(w, `{"error":"parent comment not found or belongs to different proposal"}`, http.StatusBadRequest)
				return
			}
		}

		id := auth.NewUUIDv7()
		plan := planMentions(db, commentMentions(id), nodeID, viewerIsInPatchRoom(db, r, nodeID), req.Body)
		if err := insertProposalComment(db, id, proposalID, req.ParentID, user.ID, plan.Body); err != nil {
			http.Error(w, `{"error":"failed to create comment"}`, http.StatusInternalServerError)
			return
		}
		announceProposalComment(db, r, user, nodeID, proposalID, id, plan)

		// Return the created comment.
		var c commentItem
		err = db.QueryRow(
			`SELECT c.id, c.body, `+patchNameExpr("u", "(SELECT pp.node_id FROM proposals pp WHERE pp.id = c.proposal_id)")+`, `+usernameExpr("u")+`, `+ownPatchNameExpr("u", "(SELECT pp.node_id FROM proposals pp WHERE pp.id = c.proposal_id)")+`, c.author_id, c.created_at, c.updated_at, c.parent_id
			 FROM proposal_comments c LEFT JOIN users u ON u.id = c.author_id
			 WHERE c.id = ?`, id,
		).Scan(&c.ID, &c.Body, &c.AuthorName, &c.AuthorUsername, &c.AuthorPatchName, &c.AuthorID, &c.CreatedAt, &c.UpdatedAt, &c.ParentID)
		if err != nil {
			http.Error(w, `{"error":"failed to read the comment"}`, http.StatusInternalServerError)
			return
		}
		c.Replies = []commentItem{}
		c.Reactions = []reactionItem{}
		c.Body, c.Mentions, c.UnnamedMentions = renderMentions(db, commentMentions(c.ID), nodeID, commentReader(db, nodeID, proposalID, viewerIsInPatchRoom(db, r, nodeID)), c.Body)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		encodeJSON(w, c)
	}
}

// UpdateComment handles PATCH /api/v1/comments/{id}.
func UpdateComment(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		commentID := r.PathValue("id")

		var authorID, proposalID, nodeID string
		err := db.QueryRow(
			`SELECT c.author_id, c.proposal_id, p.node_id FROM proposal_comments c
			 JOIN proposals p ON p.id = c.proposal_id
			 JOIN nodes n ON n.id = p.node_id
			 WHERE c.id = ? AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`, commentID,
		).Scan(&authorID, &proposalID, &nodeID)
		if err != nil {
			http.Error(w, `{"error":"comment not found"}`, http.StatusNotFound)
			return
		}

		if user.ID != authorID {
			http.Error(w, `{"error":"only the author can edit this comment"}`, http.StatusForbidden)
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
		if req.Body == "" {
			http.Error(w, `{"error":"body is required"}`, http.StatusBadRequest)
			return
		}

		plan := planMentions(db, commentMentions(commentID), nodeID, viewerIsInPatchRoom(db, r, nodeID), req.Body)
		_, err = db.Exec(
			`UPDATE proposal_comments SET body = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
			plan.Body, commentID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to update comment"}`, http.StatusInternalServerError)
			return
		}
		// An edit rings only somebody it newly names.
		if rung := plan.save(db, user.ID); len(rung) > 0 {
			var slug, nodeName, title string
			// Best effort: a missing name only makes the notification plainer.
			_ = db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&slug, &nodeName)
			_ = db.QueryRow("SELECT title FROM proposals WHERE id = ?", proposalID).Scan(&title)
			notifyWithMentions(mentionEvents(notifications.ProposalMention, rung, notifications.Event{
				NodeID: nodeID, NodeSlug: slug, NodeName: nodeName, ActorID: user.ID, EntityID: proposalID,
				Title: "You were mentioned under: " + title,
				Body:  mentionExcerpt(db, commentMentions(commentID), nodeID, readerInRoom, plan.Body, 200),
				Link:  weblink.Proposal(slug, proposalID),
			}), nil)
		}

		auth.LogAuditEvent(db, user.ID, "comment.update", "comment", commentID, "{}", clientIP(r))

		var c commentItem
		err = db.QueryRow(
			`SELECT c.id, c.body, `+patchNameExpr("u", "(SELECT pp.node_id FROM proposals pp WHERE pp.id = c.proposal_id)")+`, `+usernameExpr("u")+`, `+ownPatchNameExpr("u", "(SELECT pp.node_id FROM proposals pp WHERE pp.id = c.proposal_id)")+`, c.author_id, c.created_at, c.updated_at, c.parent_id,
			 `+voteReasonExpr+`
			 FROM proposal_comments c LEFT JOIN users u ON u.id = c.author_id
			 WHERE c.id = ?`, boolInt(viewerIsInPatchRoom(db, r, nodeID)), commentID,
		).Scan(&c.ID, &c.Body, &c.AuthorName, &c.AuthorUsername, &c.AuthorPatchName, &c.AuthorID, &c.CreatedAt, &c.UpdatedAt, &c.ParentID, &c.VoteReason)
		if err != nil {
			http.Error(w, `{"error":"failed to read the comment"}`, http.StatusInternalServerError)
			return
		}
		c.Replies = []commentItem{}
		c.Reactions = []reactionItem{}
		c.Body, c.Mentions, c.UnnamedMentions = renderMentions(db, commentMentions(c.ID), nodeID, commentReader(db, nodeID, proposalID, viewerIsInPatchRoom(db, r, nodeID)), c.Body)

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, c)
	}
}

// DeleteComment handles DELETE /api/v1/comments/{id}.
func DeleteComment(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		commentID := r.PathValue("id")

		var authorID, proposalID, nodeID string
		err := db.QueryRow(
			`SELECT c.author_id, c.proposal_id, p.node_id FROM proposal_comments c
			 JOIN proposals p ON p.id = c.proposal_id
			 JOIN nodes n ON n.id = p.node_id
			 WHERE c.id = ? AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`, commentID,
		).Scan(&authorID, &proposalID, &nodeID)
		if err != nil {
			http.Error(w, `{"error":"comment not found"}`, http.StatusNotFound)
			return
		}

		isAuthor := user.ID == authorID
		isAdmin := user.Role == "admin" || userHasNodeRole(db, user.ID, nodeID, "admin")

		if !isAuthor && !isAdmin {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}

		// A delete answers any report on what it takes down
		// (docs/adr/2026-12-02-a-report-nobody-answers-goes-up-a-step.md).
		if err := settleReportsOnDeletedThread(db, commentID, user.ID); err != nil {
			http.Error(w, `{"error":"failed to delete comment"}`, http.StatusInternalServerError)
			return
		}
		_, err = db.Exec("DELETE FROM proposal_comments WHERE id = ?", commentID)
		if err != nil {
			http.Error(w, `{"error":"failed to delete comment"}`, http.StatusInternalServerError)
			return
		}

		auth.LogAuditEventJSON(db, user.ID, "comment.delete", "comment", commentID,
			reachDetail(map[string]any{"proposal_id": proposalID, "author_id": authorID}, !isAuthor && actingWithoutRole(db, user, nodeID)), clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]string{"status": "deleted"})
	}
}

// commentNodeID resolves a comment to the node its proposal belongs to, the
// same path CreateComment's standing check runs, just starting one hop
// later. Returns ok=false when the comment does not exist.
func commentNodeID(db *database.DB, commentID string) (nodeID string, ok bool) {
	err := db.QueryRow(
		`SELECT p.node_id FROM proposal_comments c
		 JOIN proposals p ON p.id = c.proposal_id
		 JOIN nodes n ON n.id = p.node_id
		 WHERE c.id = ? AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`, commentID,
	).Scan(&nodeID)
	return nodeID, err == nil
}

// AddReaction handles POST /api/v1/comments/{id}/reactions.
func AddReaction(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		commentID := r.PathValue("id")

		// Verify comment exists, and resolve it to the patch its proposal
		// belongs to.
		nodeID, ok := commentNodeID(db, commentID)
		if !ok {
			http.Error(w, `{"error":"comment not found"}`, http.StatusNotFound)
			return
		}

		// Reacting is participation the same as commenting is, so it takes
		// the same standing gate CreateComment applies (docs/adr/044,
		// docs/adr/050): a role on the patch, and — for a follower — the
		// patch's own say on whether followers take part in its proposals.
		if user.Role != "admin" && !userHasNodeRole(db, user.ID, nodeID, "follower", "member", "admin") {
			http.Error(w, `{"error":"must be member of node"}`, http.StatusForbidden)
			return
		}
		if user.Role != "admin" && !followerMayJoinProposals(db, user.ID, nodeID) {
			http.Error(w, `{"error":"this patch does not include followers in its proposals"}`, http.StatusForbidden)
			return
		}
		if !canReadGovernanceRecord(db, r, nodeID) || removalClosedTo(db, r, nodeID, commentProposal(db, commentID)) {
			http.Error(w, `{"error":"comment not found"}`, http.StatusNotFound)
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

		id := auth.NewUUIDv7()
		_, err := db.Exec(
			`INSERT INTO comment_reactions (id, comment_id, user_id, emoji) VALUES (?, ?, ?, ?)
			 ON CONFLICT(comment_id, user_id, emoji) DO NOTHING`,
			id, commentID, user.ID, req.Emoji,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to add reaction"}`, http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		encodeJSON(w, map[string]string{"status": "ok"})
	}
}

// RemoveReaction handles DELETE /api/v1/comments/{id}/reactions/{emoji}.
func RemoveReaction(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		commentID := r.PathValue("id")
		emoji := r.PathValue("emoji")

		// Same standing gate as AddReaction. The delete is already scoped to
		// the caller's own row, so a stranger's request was always a no-op —
		// but "does nothing" is not the same as "was allowed to ask", and the
		// gate belongs on its twin regardless.
		nodeID, ok := commentNodeID(db, commentID)
		if !ok {
			http.Error(w, `{"error":"comment not found"}`, http.StatusNotFound)
			return
		}
		if user.Role != "admin" && !userHasNodeRole(db, user.ID, nodeID, "follower", "member", "admin") {
			http.Error(w, `{"error":"must be member of node"}`, http.StatusForbidden)
			return
		}
		if user.Role != "admin" && !followerMayJoinProposals(db, user.ID, nodeID) {
			http.Error(w, `{"error":"this patch does not include followers in its proposals"}`, http.StatusForbidden)
			return
		}
		if !canReadGovernanceRecord(db, r, nodeID) || removalClosedTo(db, r, nodeID, commentProposal(db, commentID)) {
			http.Error(w, `{"error":"comment not found"}`, http.StatusNotFound)
			return
		}

		_, err := db.Exec(
			`DELETE FROM comment_reactions WHERE comment_id = ? AND user_id = ? AND emoji = ?`,
			commentID, user.ID, emoji,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to remove reaction"}`, http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]string{"status": "ok"})
	}
}
