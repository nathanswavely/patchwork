package handler

import (
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// What a patch's admins did to keep order, in order
// (docs/adr/2026-12-08-a-room-can-read-what-its-admins-did-to-keep-order.md).
//
// The governance Record (docs/adr/055) assembles what a patch decided. This
// assembles what its admins did directly: removals and bans and their ends,
// notices, replies and comments taken down, replies closed. Like the Record it
// stores nothing. Every entry is an audit_log row that the act already wrote,
// read back for the room, so there is no second copy to drift and no write path.
//
// Unlike the Record it is the room's alone: active admins and members of the
// patch, never followers, never the public, never an instance admin holding no
// role here, and a 404 to everybody else, signed out included (docs/adr/081).
// It never federates and is no section of the Record, which can be public.
//
// Naming. A removal or ban names the person and the admin who acted: the room
// already knows who left it. Something taken down is listed without its author
// and without its text, since the point of taking it down was that the room
// stop reading it. A reporter is never named, and a report's existence is not
// shown either: a dismissed report changed nothing in the room, and an entry
// saying "removed after a report" would point at whoever had been arguing.
//
// An instance admin who acted while holding no admin role here is listed as
// "an instance admin", never by name: the entry stays, so the room learns the
// act came from outside it, but the roster stays unpublished (docs/adr/023).
// The capacity is the audit line's acting_without_role mark, written when the
// act was, never derived from today's roles. Older lines without the mark
// name whoever acted.

// moderationActions is every audit action this log reads. Anything not here is
// not moderation, or is already the Record's (a removal decided by vote is a
// proposal; its audit row is read here only to link to that proposal).
var moderationActions = []string{
	"membership.remove", "membership.ban", "membership.reinstate", "membership.ban_ended",
	"membership.interim_ban", "membership.interim_ban_lifted",
	"notice.delete", "notice.reply_delete", "notice.replies", "notice.ai_label",
	"comment.delete",
}

// moderationKinds maps an audit action to the kind the client renders. The
// audit names are the instance log's and are not reshaped for this.
var moderationKinds = map[string]string{
	"membership.remove":             "removed",
	"membership.ban":                "banned",
	"membership.reinstate":          "ban_lifted",
	"membership.ban_ended":          "ban_ended",
	"membership.interim_ban":        "interim_ban",
	"membership.interim_ban_lifted": "interim_ban_lifted",
	"notice.delete":                 "notice_removed",
	"notice.reply_delete":           "reply_removed",
	"notice.replies":                "replies_closed",
	"notice.ai_label":               "notice_labelled",
	"comment.delete":                "comment_removed",
}

// moderationLogCTE attributes each candidate row to a patch and drops what is
// not an admin's act on somebody else's words. Attribution, by action:
//
//   - membership.*: metadata node_id where the row carries it (vote, sweep and
//     interim rows always have; direct acts from 2026-12-08), else the
//     membership row the entry names. Account deletion deletes membership
//     rows, so a direct act written before node_id was recorded, on a person
//     who has since deleted their account, cannot be attributed and is left
//     out.
//   - notice.delete, notice.ai_label: metadata node_id, which both writers
//     have always recorded.
//   - notice.reply_delete, notice.replies: metadata node_id (from 2026-12-08),
//     else the notice, if it still exists.
//   - comment.delete: the proposal named in the metadata; proposals are never
//     hard-deleted.
//
// Self-acts are not moderation: an author deleting their own notice, reply or
// comment, or closing replies on their own notice, is left out. A
// comment.delete written before author_id was recorded (2026-12-08) cannot be
// told apart from an author deleting their own unless it came through a
// report, so only the report-driven ones are listed.
var moderationLogCTE = `WITH cand AS (
	SELECT a.rowid AS seq, a.id, a.created_at, a.action, a.user_id, a.entity_id, a.metadata,
	       json_extract(a.metadata, '$.target_user_id') AS target_id,
	       json_extract(a.metadata, '$.proposal_id') AS proposal_id,
	       json_extract(a.metadata, '$.banned_until') AS banned_until,
	       json_extract(a.metadata, '$.author_id') AS author_id,
	       json_extract(a.metadata, '$.report_id') AS report_id,
	       COALESCE(json_extract(a.metadata, '$.acting_without_role'), 0) AS outside,
	       CASE
	         WHEN a.action LIKE 'membership.%' THEN COALESCE(json_extract(a.metadata, '$.node_id'),
	              (SELECT m.node_id FROM memberships m WHERE m.id = a.entity_id))
	         WHEN a.action IN ('notice.delete', 'notice.ai_label') THEN json_extract(a.metadata, '$.node_id')
	         WHEN a.action = 'notice.reply_delete' THEN COALESCE(json_extract(a.metadata, '$.node_id'),
	              (SELECT n.node_id FROM notices n WHERE n.id = json_extract(a.metadata, '$.notice_id')))
	         WHEN a.action = 'notice.replies' THEN COALESCE(json_extract(a.metadata, '$.node_id'),
	              (SELECT n.node_id FROM notices n WHERE n.id = a.entity_id))
	         WHEN a.action = 'comment.delete' THEN
	              (SELECT p.node_id FROM proposals p WHERE p.id = json_extract(a.metadata, '$.proposal_id'))
	       END AS node_id
	FROM audit_log a
	WHERE a.action IN (` + moderationPlaceholders(len(moderationActions)) + `)
	  AND json_valid(a.metadata)
), log AS (
	SELECT c.*, MIN(c.created_at) OVER () AS earliest FROM cand c
	WHERE c.node_id = ?
	  AND CASE
	    WHEN c.action IN ('notice.delete', 'notice.reply_delete') THEN
	         c.author_id IS NULL OR c.user_id IS NULL OR c.author_id <> c.user_id
	    WHEN c.action = 'notice.replies' THEN
	         json_extract(c.metadata, '$.replies_open') = 0
	         AND (c.report_id IS NOT NULL OR
	              COALESCE(c.author_id, (SELECT n.author_id FROM notices n WHERE n.id = c.entity_id)) <> c.user_id)
	    WHEN c.action = 'comment.delete' THEN
	         (c.author_id IS NOT NULL AND c.author_id <> c.user_id)
	         OR (c.author_id IS NULL AND c.report_id IS NOT NULL)
	    ELSE 1
	  END
)`

func moderationPlaceholders(n int) string {
	s := ""
	for i := 0; i < n; i++ {
		if i > 0 {
			s += ", "
		}
		s += "?"
	}
	return s
}

type moderationPerson struct {
	Name     string `json:"name"`
	Username string `json:"username"`
}

type moderationProposal struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type moderationEntry struct {
	ID   string `json:"id"`
	At   string `json:"at"`
	Kind string `json:"kind"`
	// Actor is the admin who acted. Null where the clock or a vote did:
	// a ban that ran out, a removal the members carried.
	Actor *moderationPerson `json:"actor"`
	// ByInstanceAdmin marks an act by an instance admin who held no admin
	// role in this patch when they acted, as the audit line recorded it then
	// (acting_without_role). Actor is null on it and nothing identifies who:
	// the instance admin roster is unpublished (docs/adr/023), and a patch's
	// log must not become a route to it.
	ByInstanceAdmin bool `json:"by_instance_admin,omitempty"`
	// Subject is the person a membership act was about. Never set on a
	// deletion: what was taken down is listed without its author.
	Subject *moderationPerson `json:"subject,omitempty"`
	// Proposal links a removal the members voted on to its own page, and a
	// removed comment to the proposal it was under.
	Proposal    *moderationProposal `json:"proposal,omitempty"`
	BannedUntil string              `json:"banned_until,omitempty"`
	// Ended marks a ban that is over: lifted by an admin, run out and swept,
	// or past its end and waiting for the hourly sweep.
	Ended bool `json:"ended,omitempty"`
	// NoticeID, on replies closed: the notice, which is still there.
	NoticeID string `json:"notice_id,omitempty"`
}

// ModerationLog handles GET /api/v1/nodes/{slug}/moderation-log.
func ModerationLog(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID := NodeIDFromSlug(db, r.PathValue("slug"))
		if nodeID == "" || !inRoom(db, user, nodeID) {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		// Ordered by insertion (rowid), not by id: two acts in the same
		// millisecond have UUIDv7 ids in random order. The cursor is still
		// the entry's id.
		after, limit := parsePaginationParams(r)

		args := make([]interface{}, 0, len(moderationActions)+3)
		for _, a := range moderationActions {
			args = append(args, a)
		}
		// The CTE's patch, then once for each of the two names: a person is
		// named here as a participant in this patch.
		args = append(args, nodeID, nodeID, nodeID)

		query := moderationLogCTE + `
		SELECT l.id, l.created_at, l.action, l.entity_id,
		       l.user_id IS NOT NULL AND NOT l.outside, l.outside, COALESCE(` + patchNameExpr("ua", "?") + `, ''), COALESCE(` + usernameExpr("ua") + `, ''),
		       l.target_id IS NOT NULL, COALESCE(` + patchNameExpr("ut", "?") + `, ''), COALESCE(` + usernameExpr("ut") + `, ''),
		       COALESCE(l.proposal_id, ''), COALESCE(p.title, ''),
		       COALESCE(l.banned_until, ''),
		       l.earliest,
		       EXISTS (SELECT 1 FROM audit_log e
		               WHERE e.entity_type = 'membership' AND e.entity_id = l.entity_id AND e.rowid > l.seq
		                 AND (e.action IN ('membership.reinstate', 'membership.ban_ended', 'membership.interim_ban_lifted')
		                      -- an interim ban gives way to whatever the vote carried
		                      OR (l.action = 'membership.interim_ban' AND e.action IN ('membership.ban', 'membership.remove'))))
		FROM log l
		LEFT JOIN users ua ON ua.id = l.user_id
		LEFT JOIN users ut ON ut.id = l.target_id
		LEFT JOIN proposals p ON p.id = l.proposal_id`
		if after != "" {
			query += " WHERE l.seq < (SELECT rowid FROM audit_log WHERE id = ?)"
			args = append(args, after)
		}
		query += " ORDER BY l.seq DESC LIMIT ?"
		args = append(args, limit+1)

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to read the moderation log"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		now := clock.Now()
		items := []moderationEntry{}
		// The earliest entry, so an empty or short log is never read as a
		// spotless history: the log can only show what audit_log kept. It is a
		// window over the whole log, computed before the page's cursor, so it
		// costs no second pass.
		var earliest string
		for rows.Next() {
			var e moderationEntry
			var action, entityID, proposalID, proposalTitle string
			var hasActor, hasSubject, liftedLater bool
			var actor, subject moderationPerson
			if err := rows.Scan(&e.ID, &e.At, &action, &entityID,
				&hasActor, &e.ByInstanceAdmin, &actor.Name, &actor.Username,
				&hasSubject, &subject.Name, &subject.Username,
				&proposalID, &proposalTitle, &e.BannedUntil, &earliest, &liftedLater); err != nil {
				// Never skip a row: it holds one of the limit+1 slots, and a
				// page short by one would end the paging early.
				http.Error(w, `{"error":"failed to read the moderation log"}`, http.StatusInternalServerError)
				return
			}
			e.Kind = moderationKinds[action]
			if hasActor {
				a := actor
				e.Actor = &a
			}
			if hasSubject && actionNamesSubject(action) {
				s := subject
				e.Subject = &s
			}
			if proposalID != "" {
				e.Proposal = &moderationProposal{ID: proposalID, Title: proposalTitle}
			}
			if action == "membership.ban" || action == "membership.interim_ban" {
				e.Ended = liftedLater || (e.BannedUntil != "" && e.BannedUntil <= now)
			} else {
				e.BannedUntil = ""
			}
			if action == "notice.replies" {
				e.NoticeID = entityID
			}
			items = append(items, e)
		}
		if err := rows.Err(); err != nil {
			http.Error(w, `{"error":"failed to read the moderation log"}`, http.StatusInternalServerError)
			return
		}
		var next string
		if len(items) > limit {
			next = items[limit-1].ID
			items = items[:limit]
		}

		writeJSONStatus(w, http.StatusOK, map[string]interface{}{
			"items":       items,
			"next_cursor": next,
			"earliest_at": earliest,
		})
	}
}

// actionNamesSubject reports whether an entry names the person it was about:
// every membership act does, and nothing taken down does.
func actionNamesSubject(action string) bool {
	switch action {
	case "membership.remove", "membership.ban", "membership.reinstate", "membership.ban_ended",
		"membership.interim_ban", "membership.interim_ban_lifted":
		return true
	}
	return false
}
