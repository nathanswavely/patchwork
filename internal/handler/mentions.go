package handler

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// Mentions (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md).
//
// A person writes "@username" in a notice, a reply or a proposal comment. If
// that names an active admin or member of the patch, the stored text keeps a
// token, @{m:N}, and a mentions row says who slot N is. Anything else stays
// exactly as typed. Reading goes the other way: every body that leaves
// through the API has its tokens replaced by the person's name as it is now,
// which is how a deleted account reads as "Deleted account" (docs/adr/086).
//
// Two rules live here and nowhere else:
//
//   - who may be mentioned, and by whom (planMentions): decisions 2 to 4;
//   - whose name a reader is shown (renderMentions): decision 8.
//
// Both ask memberListedToOutsider, the roster gate GET .../members runs, so
// a mention can neither enumerate a hidden membership when it is written nor
// publish one when it is read.

// maxMentionsPerPost is how many distinct people one post may link
// (decision 9). A name past it stays plain text.
const maxMentionsPerPost = 20

// UnknownMentionName stands in for a token whose row is not there, which is
// what a fork sees for a mention that did not travel (decision 7).
const UnknownMentionName = "someone"

// mentionParent names the post a mention sits in: which of the three parent
// columns, and the id.
type mentionParent struct {
	column string // notice_id | reply_id | comment_id
	id     string
}

func noticeMentions(id string) mentionParent  { return mentionParent{"notice_id", id} }
func replyMentions(id string) mentionParent   { return mentionParent{"reply_id", id} }
func commentMentions(id string) mentionParent { return mentionParent{"comment_id", id} }

// mentionItem is one linked person, sent beside a body.
type mentionItem struct {
	UserID      string `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

// A handle is a username (internal/auth/username.go) after an "@". The
// boundaries are checked by hand in planMentions: Go's regexp has no
// lookbehind.
var (
	mentionHandleRe = regexp.MustCompile(`@([a-z0-9][a-z0-9-]{1,28}[a-z0-9])`)
	mentionTokenRe  = regexp.MustCompile(`@\{m:(\d+)\}`)
)

func isHandleNeighbour(b byte) bool {
	return b == '_' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// memberListedToOutsider is the roster gate of GET /api/v1/nodes/{slug}/members
// for somebody outside the room (docs/adr/095, docs/adr/006), asked about one
// member: the patch's public_member_list ANDed with the member's own switch.
func memberListedToOutsider(publicList, role string, visible bool) bool {
	if !visible || (role != "member" && role != "admin") {
		return false
	}
	switch publicList {
	case "everyone":
		return true
	case "admins":
		return role == "admin"
	}
	return false
}

func publicMemberListOf(db *database.DB, nodeID string) string {
	publicList := "everyone"
	// No row leaves the default, which is the column's own.
	_ = db.QueryRow("SELECT public_member_list FROM nodes WHERE id = ?", nodeID).Scan(&publicList)
	return publicList
}

// mentionPlan is what a typed body turns into: the text to store, and the
// rows to write once the post itself exists.
type mentionPlan struct {
	parent mentionParent
	Body   string
	added  []mentionRow
}

type mentionRow struct {
	slot   int
	userID string
}

// planMentions resolves the handles in a typed body. It writes nothing.
//
// For an edit, parent names a post that exists: a handle that is already one
// of its mentions keeps its slot whatever has happened to that person's
// membership since, so saving an old post never turns a reference back into
// a handle (decision 10).
func planMentions(db *database.DB, parent mentionParent, nodeID string, author *model.User, typed string) mentionPlan {
	plan := mentionPlan{parent: parent}
	// A token typed by hand is not a mention. Break it so it is stored as
	// the characters it is.
	typed = strings.ReplaceAll(typed, "@{m:", "@ {m:")
	if !strings.Contains(typed, "@") {
		plan.Body = typed
		return plan
	}

	// What this post already links, by current username.
	bySlot := map[string]int{} // username -> slot
	taken := map[string]bool{} // user id -> already has a row
	maxSlot := 0
	if rows, err := db.Query(
		`SELECT x.slot, x.user_id, CASE WHEN u.deleted_at IS NOT NULL THEN '' ELSE COALESCE(u.username, '') END
		   FROM mentions x JOIN users u ON u.id = x.user_id WHERE x.`+parent.column+` = ?`, parent.id); err == nil {
		for rows.Next() {
			var slot int
			var uid, username string
			if rows.Scan(&slot, &uid, &username) == nil {
				if username != "" {
					bySlot[username] = slot
				}
				taken[uid] = true
				if slot > maxSlot {
					maxSlot = slot
				}
			}
		}
		_ = rows.Close()
	}

	authorInRoom := userHasNodeRole(db, author.ID, nodeID, "member", "admin")
	publicList := ""
	if !authorInRoom {
		publicList = publicMemberListOf(db, nodeID)
	}

	// resolve answers whether a handle names somebody this author may
	// mention here, and which slot they get.
	resolved := map[string]int{} // handle -> slot, 0 for "plain text"
	resolve := func(handle string) int {
		if slot, ok := resolved[handle]; ok {
			return slot
		}
		slot := 0
		if s, ok := bySlot[handle]; ok {
			slot = s
		} else if len(taken) < maxMentionsPerPost {
			var uid, role string
			var visible bool
			err := db.QueryRow(
				`SELECT u.id, m.role, COALESCE(m.visible, 1)
				   FROM users u
				   JOIN memberships m ON m.user_id = u.id AND m.node_id = ?
				        AND m.status = 'active' AND m.role IN ('member','admin')
				  WHERE u.username = ? AND u.deleted_at IS NULL`,
				nodeID, handle,
			).Scan(&uid, &role, &visible)
			if err == nil && !taken[uid] && (authorInRoom || memberListedToOutsider(publicList, role, visible)) {
				maxSlot++
				slot = maxSlot
				taken[uid] = true
				plan.added = append(plan.added, mentionRow{slot, uid})
			}
		}
		resolved[handle] = slot
		return slot
	}

	var out strings.Builder
	last := 0
	for _, m := range mentionHandleRe.FindAllStringSubmatchIndex(typed, -1) {
		start, end := m[0], m[1]
		if start > 0 && (isHandleNeighbour(typed[start-1]) || typed[start-1] == '@' || typed[start-1] == '/') {
			continue // an email address, a path, "@@name"
		}
		if end < len(typed) && isHandleNeighbour(typed[end]) {
			continue // a longer word than any username
		}
		slot := resolve(typed[m[2]:m[3]])
		if slot == 0 {
			continue
		}
		out.WriteString(typed[last:start])
		out.WriteString("@{m:" + strconv.Itoa(slot) + "}")
		last = end
	}
	out.WriteString(typed[last:])
	plan.Body = out.String()
	return plan
}

// save writes the plan's new rows and returns the people newly mentioned,
// the author left out: mentioning yourself links and rings nobody.
func (p mentionPlan) save(db *database.DB, authorID string) []string {
	var rung []string
	for _, row := range p.added {
		if _, err := db.Exec(
			`INSERT INTO mentions (id, `+p.parent.column+`, slot, user_id) VALUES (?, ?, ?, ?)`,
			auth.NewUUIDv7(), p.parent.id, row.slot, row.userID,
		); err != nil {
			continue
		}
		if row.userID != authorID {
			rung = append(rung, row.userID)
		}
	}
	return rung
}

// renderMentions turns a stored body into the body a reader is sent, with
// the people it links. inRoom is whether the reader is inside the patch (an
// active admin or member, or an instance admin): somebody outside it is
// shown only names the members list would hand them (decision 8).
//
// The returned slice is never nil, so the field is always an array.
func renderMentions(db *database.DB, parent mentionParent, nodeID string, inRoom bool, body string) (string, []mentionItem) {
	items := []mentionItem{}
	if !strings.Contains(body, "@{m:") {
		return body, items
	}
	type who struct {
		item   mentionItem
		label  string
		linked bool
	}
	people := map[int]who{}
	publicList := ""
	if !inRoom {
		publicList = publicMemberListOf(db, nodeID)
	}
	if rows, err := db.Query(
		`SELECT x.slot, x.user_id, `+usernameExpr("u")+`, `+displayNameExpr("u")+`,
		        COALESCE(m.role, ''), COALESCE(m.visible, 1)
		   FROM mentions x
		   JOIN users u ON u.id = x.user_id
		   LEFT JOIN memberships m ON m.user_id = x.user_id AND m.node_id = ?
		        AND m.status = 'active' AND m.role IN ('member','admin')
		  WHERE x.`+parent.column+` = ?`, nodeID, parent.id); err == nil {
		for rows.Next() {
			var slot int
			var w who
			var role string
			var visible bool
			if rows.Scan(&slot, &w.item.UserID, &w.item.Username, &w.item.DisplayName, &role, &visible) != nil {
				continue
			}
			switch {
			case w.item.Username == "":
				w.label = DeletedAccountName
			case !inRoom && !memberListedToOutsider(publicList, role, visible):
				w.label = HiddenMemberName
			default:
				w.label = w.item.Username
				w.linked = true
			}
			people[slot] = w
		}
		_ = rows.Close()
	}

	seen := map[string]bool{}
	out := mentionTokenRe.ReplaceAllStringFunc(body, func(tok string) string {
		slot, _ := strconv.Atoi(mentionTokenRe.FindStringSubmatch(tok)[1])
		w, ok := people[slot]
		if !ok {
			return "@" + UnknownMentionName
		}
		if w.linked && !seen[w.item.UserID] {
			seen[w.item.UserID] = true
			items = append(items, w.item)
		}
		return "@" + w.label
	})
	return out, items
}

// quoteWithMentions is the body as a report queue quotes it: every name
// shown, because the people reading a queue are the room's admins or the
// instance's stewards.
func quoteWithMentions(db *database.DB, parent mentionParent, body string) string {
	out, _ := renderMentions(db, parent, "", true, body)
	return out
}

// mentionEvents builds one notification per newly mentioned person.
func mentionEvents(typ notifications.NotificationType, userIDs []string, base notifications.Event) []notifications.Event {
	events := make([]notifications.Event, 0, len(userIDs))
	for _, uid := range userIDs {
		e := base
		e.Type = typ
		e.TargetID = uid
		events = append(events, e)
	}
	return events
}

// notifyWithMentions delivers a post's mentions and then its ordinary
// notification, leaving out of the second whoever the first reached
// (decision 14). thread is nil where the post has no ordinary notification.
func notifyWithMentions(mentions []notifications.Event, thread *notifications.Event) {
	if pkgNotifier == nil || (len(mentions) == 0 && thread == nil) {
		return
	}
	go pkgNotifier.NotifyWithMentions(mentions, thread)
}
