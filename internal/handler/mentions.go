package handler

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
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
//
// Like DeletedAccountName and HiddenMemberName it is not a possible
// username: a username is lowercase (internal/auth/username.go) and
// mentionHandleRe matches lowercase only, so no substitute label typed back
// by an edit form can ever resolve to an account. It was "someone" once, and
// a fork with a user of that name would have had every lost mention point at
// them. TestTheSubstituteLabelsNeverResolveToAnAccount holds the three to that.
const UnknownMentionName = "Someone"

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

// mentionSpan is where the body sent to a reader has a mention it names
// nobody for: "@Hidden member", "@Deleted account" or "@Someone" written by
// renderMentions in place of a token. The page draws those as mentions with
// no link, and it cannot find them by their words, because anybody may type
// "@Hidden member" by hand. Start and End count Unicode code points in the
// body sent beside it, End exclusive, and the span covers the "@".
//
// It says nothing the body does not: no user id, no username, and not
// whether two spans are the same person.
type mentionSpan struct {
	Start int `json:"start"`
	End   int `json:"end"`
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

// table is where the parent's body is stored.
func (p mentionParent) table() string {
	switch p.column {
	case "notice_id":
		return "notices"
	case "reply_id":
		return "notice_replies"
	}
	return "proposal_comments"
}

// handleAt reports whether typed[start:end], which begins with "@", stands
// on its own: not an email address, a path, "@@name", or the head of a longer
// word.
func handleAt(typed string, start, end int) bool {
	if start > 0 && (isHandleNeighbour(typed[start-1]) || typed[start-1] == '@' || typed[start-1] == '/') {
		return false
	}
	return end >= len(typed) || !isHandleNeighbour(typed[end])
}

// planMentions resolves the handles in a typed body. It writes nothing.
//
// For an edit, parent names a post that exists, and two things keep what it
// already links (decision 10):
//
//   - a handle that is already one of its mentions keeps its slot whatever
//     has happened to that person's membership since;
//   - a substitute label ("@Hidden member", "@Deleted account", "@Someone")
//     is what the edit form showed the author in place of a mention they
//     could not be shown, and it is matched back to the mention it stood for
//     (keptSubstitutes). An edit that does not touch a mention never drops
//     it, whatever label the author was shown.
//
// authorInRoom is whether the author is inside the patch, and the caller
// answers it the way the reads do: true on the noticeboard, where noticeRoom
// has already proved it, and viewerIsInPatchRoom under a proposal. That is
// the line GET .../members draws before it hands over the whole roster, and
// that list is the composer's autocomplete, so the server accepts exactly
// whom it offered (decision 4). It is passed in rather than asked here so
// this file adds no instance-admin check of its own (docs/adr/115): when
// viewerIsInPatchRoom narrows, mentions narrow with it.
//
// Nothing inside a code span, a code block or a link is a mention
// (markdownProtected, decision 17): the page shows no chip there, so nobody
// is rung from there.
func planMentions(db *database.DB, parent mentionParent, nodeID string, authorInRoom bool, typed string) mentionPlan {
	plan := mentionPlan{parent: parent}
	// A token typed by hand is not a mention. Break it so it is stored as
	// the characters it is. Inside code it is left exactly as typed, and
	// renderMentions leaves it alone there too.
	if strings.Contains(typed, "@{m:") {
		protected := markdownProtected(typed)
		var b strings.Builder
		last := 0
		for i := strings.Index(typed, "@{m:"); i >= 0; {
			if !overlapsAny(protected, i, i+4) {
				b.WriteString(typed[last:i])
				b.WriteString("@ {m:")
				last = i + 4
			}
			next := strings.Index(typed[i+4:], "@{m:")
			if next < 0 {
				break
			}
			i += 4 + next
		}
		b.WriteString(typed[last:])
		typed = b.String()
	}
	if !strings.Contains(typed, "@") {
		plan.Body = typed
		return plan
	}
	protected := markdownProtected(typed)

	// What this post already links.
	bySlot := map[string]int{}       // current username -> slot
	existing := map[int]mentionWho{} // slot -> who
	taken := map[string]bool{}       // user id -> already has a row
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
				existing[slot] = mentionWho{username: username, found: true}
				taken[uid] = true
				if slot > maxSlot {
					maxSlot = slot
				}
			}
		}
		_ = rows.Close()
	}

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

	// Every place in the typed text that becomes a token, in order.
	type swap struct{ start, end, slot int }
	var swaps []swap

	// The stored body's tokens, for an edit, matched to the labels typed
	// back. Read before any handle is resolved, so only what the post
	// already linked can be kept this way.
	// No row leaves stored empty: a post being created has no tokens.
	var stored string
	_ = db.QueryRow(`SELECT body FROM `+parent.table()+` WHERE id = ?`, parent.id).Scan(&stored)
	for _, k := range keptSubstitutes(stored, existing, typed, protected, bySlot) {
		swaps = append(swaps, swap(k))
	}

	for _, m := range mentionHandleRe.FindAllStringSubmatchIndex(typed, -1) {
		start, end := m[0], m[1]
		if !handleAt(typed, start, end) || overlapsAny(protected, start, end) {
			continue
		}
		if slot := resolve(typed[m[2]:m[3]]); slot != 0 {
			swaps = append(swaps, swap{start, end, slot})
		}
	}
	sort.Slice(swaps, func(i, j int) bool { return swaps[i].start < swaps[j].start })

	var out strings.Builder
	last := 0
	for _, sw := range swaps {
		if sw.start < last {
			continue
		}
		out.WriteString(typed[last:sw.start])
		out.WriteString("@{m:" + strconv.Itoa(sw.slot) + "}")
		last = sw.end
	}
	out.WriteString(typed[last:])
	plan.Body = out.String()
	return plan
}

// mentionWho is what planMentions knows about one slot of an existing post.
type mentionWho struct {
	username string // "" for a deleted account
	found    bool   // false where the token has no row (a fork)
}

// keptSpan is a stretch of typed text that stands for a mention the post
// already has.
type keptSpan struct{ start, end, slot int }

// keptSubstitutes finds the substitute labels in an edited body and says
// which existing mention each one is.
//
// The edit form is filled with the body as the author was sent it, so a
// mention of somebody they could not be shown arrives back as the literal
// text "@Hidden member". Matching it by name is impossible by construction,
// so it is matched by order: the mentions of the stored body, in the order
// they appear, against the labels and already-linked handles of the typed
// body, in the order they appear, as a longest common subsequence. A label
// can stand only for a mention that could have been shown as it: "Hidden
// member" for a live account, "Deleted account" for a deleted one, "Someone"
// for a token with no row. The handles are in the sequence as anchors, so
// deleting the first of two hidden mentions around an "@maya" keeps the
// second and not the first.
//
// It depends on nothing about who is asking, so a form filled while
// previewing as a visitor, or before a roster setting changed, comes back
// the same way. And it can only ever hand back a slot the post already had:
// no row is written and nobody is rung by it.
func keptSubstitutes(stored string, existing map[int]mentionWho, typed string, protected []byteSpan, bySlot map[string]int) []keptSpan {
	if !strings.Contains(stored, "@{m:") {
		return nil
	}
	// Old: the stored body's tokens, in order.
	var old []int
	storedProtected := markdownProtected(stored)
	for _, m := range mentionTokenRe.FindAllStringSubmatchIndex(stored, -1) {
		if overlapsAny(storedProtected, m[0], m[1]) {
			continue
		}
		slot, _ := strconv.Atoi(stored[m[2]:m[3]])
		old = append(old, slot)
	}
	if len(old) == 0 {
		return nil
	}

	// New: labels and already-linked handles in the typed body, in order.
	type cand struct {
		start, end int
		label      string // a substitute label, or "" for a handle
		slot       int    // the handle's slot
	}
	var cands []cand
	for _, label := range []string{HiddenMemberName, DeletedAccountName, UnknownMentionName} {
		needle := "@" + label
		for from := 0; ; {
			i := strings.Index(typed[from:], needle)
			if i < 0 {
				break
			}
			start, end := from+i, from+i+len(needle)
			if handleAt(typed, start, end) && !overlapsAny(protected, start, end) {
				cands = append(cands, cand{start: start, end: end, label: label})
			}
			from = end
		}
	}
	if len(cands) == 0 {
		return nil
	}
	for _, m := range mentionHandleRe.FindAllStringSubmatchIndex(typed, -1) {
		if !handleAt(typed, m[0], m[1]) || overlapsAny(protected, m[0], m[1]) {
			continue
		}
		if slot, ok := bySlot[typed[m[2]:m[3]]]; ok {
			cands = append(cands, cand{start: m[0], end: m[1], slot: slot})
		}
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].start < cands[j].start })

	fits := func(c cand, slot int) bool {
		who := existing[slot]
		switch c.label {
		case "":
			return c.slot == slot
		case HiddenMemberName:
			return who.found && who.username != ""
		case DeletedAccountName:
			return who.found && who.username == ""
		}
		return !who.found
	}

	// Longest common subsequence, then walk it back.
	n, m := len(cands), len(old)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if fits(cands[i], old[j]) {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	var kept []keptSpan
	for i, j := 0, 0; i < n && j < m; {
		switch {
		case fits(cands[i], old[j]) && lcs[i][j] == lcs[i+1][j+1]+1:
			if cands[i].label != "" {
				kept = append(kept, keptSpan{cands[i].start, cands[i].end, old[j]})
			}
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			i++
		default:
			j++
		}
	}
	return kept
}

// byteSpan is a stretch of a body, as byte offsets.
type byteSpan struct{ start, end int }

func overlapsAny(spans []byteSpan, start, end int) bool {
	for _, sp := range spans {
		if start < sp.end && end > sp.start {
			return true
		}
	}
	return false
}

var (
	mdFenceRe = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
	// [text](target), ![alt](src), [text][ref], and <scheme:autolink>.
	mdLinkRe = regexp.MustCompile(`\[[^\]\n]*\]\([^)\n]*\)|\[[^\]\n]*\]\[[^\]\n]*\]|<[A-Za-z][A-Za-z0-9+.-]*:[^>\s]*>`)
)

// markdownProtected returns the parts of a body where "@name" is not a
// mention: fenced and indented code blocks, inline code spans, and links
// (decision 17). The page draws no chip inside a link or code
// (linkMentionsInHtml skips `a, code, pre`), so a handle there must neither
// be stored as a mention nor ring anybody, and a token there is text
// somebody typed.
//
// It is an approximation of Markdown, kept on the safe side: where it is
// wrong it calls something code that is not, and a handle there stays plain
// text. The stored body and the typed one always agree about it, because a
// token and a handle contain none of the characters it reads.
func markdownProtected(s string) []byteSpan {
	var spans []byteSpan
	if !strings.ContainsAny(s, "`~[<") && !strings.Contains(s, "    ") && !strings.Contains(s, "\t") {
		return nil
	}

	// Blocks, line by line.
	fenceChar, fenceLen, fenceStart := byte(0), 0, 0
	prevBlank, prevIndented := true, false
	for pos := 0; pos < len(s); {
		end := strings.IndexByte(s[pos:], '\n')
		next := len(s)
		if end < 0 {
			end = len(s)
		} else {
			end += pos
			next = end + 1
		}
		line := s[pos:end]
		switch {
		case fenceChar != 0:
			trimmed := strings.TrimLeft(line, " ")
			run := len(trimmed) - len(strings.TrimLeft(trimmed, string(fenceChar)))
			if len(line)-len(trimmed) <= 3 && run >= fenceLen && strings.TrimSpace(trimmed[run:]) == "" {
				spans = append(spans, byteSpan{fenceStart, end})
				fenceChar = 0
			}
			prevBlank, prevIndented = false, false
		default:
			if m := mdFenceRe.FindStringSubmatch(line); m != nil {
				fenceChar, fenceLen, fenceStart = m[1][0], len(m[1]), pos
				prevBlank, prevIndented = false, false
				break
			}
			blank := strings.TrimSpace(line) == ""
			indented := !blank && (strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t"))
			if indented && (prevBlank || prevIndented) {
				spans = append(spans, byteSpan{pos, end})
				prevIndented = true
			} else if !blank {
				prevIndented = false
			}
			prevBlank = blank
		}
		pos = next
	}
	if fenceChar != 0 {
		// An unclosed fence runs to the end.
		spans = append(spans, byteSpan{fenceStart, len(s)})
	}

	// Inline code: a run of backticks up to the next run of the same length.
	blocks := spans
	for i := 0; i < len(s); {
		if s[i] != '`' || overlapsAny(blocks, i, i+1) {
			i++
			continue
		}
		run := 1
		for i+run < len(s) && s[i+run] == '`' {
			run++
		}
		closed := -1
		for j := i + run; j < len(s); {
			if s[j] != '`' {
				j++
				continue
			}
			r := 1
			for j+r < len(s) && s[j+r] == '`' {
				r++
			}
			if r == run {
				closed = j + r
				break
			}
			j += r
		}
		if closed < 0 || overlapsAny(blocks, i, closed) || strings.Contains(s[i:closed], "\n\n") {
			i += run
			continue
		}
		spans = append(spans, byteSpan{i, closed})
		i = closed
	}

	// Links, where they are not already inside code.
	code := spans
	for _, m := range mdLinkRe.FindAllStringIndex(s, -1) {
		if !overlapsAny(code, m[0], m[1]) {
			spans = append(spans, byteSpan{m[0], m[1]})
		}
	}
	return spans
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

// mentionReader is who a stored body is being rendered for.
type mentionReader int

const (
	// readerOutside is anybody outside the patch's room where nothing has
	// been published to them: they are shown only the names the members
	// list would hand them (decision 8). The zero value, so a caller that
	// says nothing gets the narrowest reading.
	readerOutside mentionReader = iota
	// readerOfPublicThread is somebody outside the room reading a proposal
	// thread the patch publishes (publicThreadReader). A mention there is
	// named whatever public_member_list says, because the thread itself is
	// public and its composer said so before the comment was posted. The
	// member's own switch still hides them (memberNamedOnPublicThread).
	readerOfPublicThread
	// readerInRoom is an active admin or member of the patch, or an
	// instance admin: every name.
	readerInRoom
)

// commentReader is the reader of a comment under one proposal: the room, or
// somebody outside it who is reading a published thread. A removal is the
// room's even on a public record (proposalFederates asks both), so an
// outsider there, the person it is about, gets the narrowest reading.
func commentReader(db *database.DB, nodeID, proposalID string, inRoom bool) mentionReader {
	switch {
	case inRoom:
		return readerInRoom
	case proposalFederates(db, nodeID, proposalID):
		return readerOfPublicThread
	}
	return readerOutside
}

// memberNamedOnPublicThread is whether a mention under a published proposal
// names its person to a reader outside the room. The patch's
// public_member_list is not asked: that setting governs the patch's own
// list, and the patch has separately chosen to publish this thread. The
// member's own switch (docs/adr/006) is asked, because it is theirs, and a
// mention somebody else wrote must not undo it. Somebody who holds no
// active role any more has no switch to read and stays unnamed.
func memberNamedOnPublicThread(role string, visible bool) bool {
	return visible && (role == "member" || role == "admin")
}

// renderMentions turns a stored body into the body a reader is sent, with
// the people it links. The reader decides whose names are shown: all of
// them inside the room, the members list's outside it, and on a published
// proposal thread everybody but a member who hid themselves.
//
// The third value is where the returned body has a substitute label in
// place of a person (mentionSpan). Neither slice is ever nil, so both
// fields are always arrays.
func renderMentions(db *database.DB, parent mentionParent, nodeID string, reader mentionReader, body string) (string, []mentionItem, []mentionSpan) {
	items := []mentionItem{}
	unnamed := []mentionSpan{}
	if !strings.Contains(body, "@{m:") {
		return body, items, unnamed
	}
	type who struct {
		item   mentionItem
		label  string
		linked bool
	}
	people := map[int]who{}
	publicList := ""
	if reader == readerOutside {
		publicList = publicMemberListOf(db, nodeID)
	}
	if rows, err := db.Query(
		`SELECT x.slot, x.user_id, `+usernameExpr("u")+`, `+patchNameExpr("u", "?")+`,
		        COALESCE(m.role, ''), COALESCE(m.visible, 1)
		   FROM mentions x
		   JOIN users u ON u.id = x.user_id
		   LEFT JOIN memberships m ON m.user_id = x.user_id AND m.node_id = ?
		        AND m.status = 'active' AND m.role IN ('member','admin')
		  WHERE x.`+parent.column+` = ?`, nodeID, nodeID, parent.id); err == nil {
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
			case reader == readerOfPublicThread && !memberNamedOnPublicThread(role, visible):
				w.label = HiddenMemberName
			case reader == readerOutside && !memberListedToOutsider(publicList, role, visible):
				w.label = HiddenMemberName
			default:
				w.label = w.item.Username
				w.linked = true
			}
			people[slot] = w
		}
		_ = rows.Close()
	}

	// A token inside code is text somebody typed (planMentions leaves it
	// there untouched), so it is sent as it is.
	protected := markdownProtected(body)
	seen := map[string]bool{}
	var out strings.Builder
	last, runes := 0, 0
	write := func(piece string) {
		out.WriteString(piece)
		runes += utf8.RuneCountInString(piece)
	}
	substitute := func(label string) {
		start := runes
		write("@" + label)
		unnamed = append(unnamed, mentionSpan{Start: start, End: runes})
	}
	for _, m := range mentionTokenRe.FindAllStringSubmatchIndex(body, -1) {
		if overlapsAny(protected, m[0], m[1]) {
			continue
		}
		slot, _ := strconv.Atoi(body[m[2]:m[3]])
		write(body[last:m[0]])
		last = m[1]
		w, ok := people[slot]
		switch {
		case !ok:
			substitute(UnknownMentionName)
		case !w.linked:
			substitute(w.label)
		default:
			if !seen[w.item.UserID] {
				seen[w.item.UserID] = true
				items = append(items, w.item)
			}
			write("@" + w.label)
		}
	}
	write(body[last:])
	return out.String(), items, unnamed
}

// mentionExcerpt is the line a notification carries for a post: the stored
// body rendered for a reader, then cut. The typed text is never used, because
// it holds the handles as typed, and a bell that says "@maya" beside a thread
// that says "@Hidden member" tells a follower that maya is a member of a
// patch whose roster is withheld. The reader is whoever the notification can
// reach: one that can reach somebody outside the room carries the
// outsider's rendering (commentReader with inRoom false). Call it after the plan is saved: a token whose row is
// not written yet reads as "@Someone".
func mentionExcerpt(db *database.DB, parent mentionParent, nodeID string, reader mentionReader, stored string, n int) string {
	out, _, _ := renderMentions(db, parent, nodeID, reader, stored)
	return excerpt(out, n)
}

// quoteWithMentions is the body as a report queue quotes it: every name
// shown, because the people reading a queue are the room's admins or the
// instance's stewards.
func quoteWithMentions(db *database.DB, parent mentionParent, body string) string {
	out, _, _ := renderMentions(db, parent, "", readerInRoom, body)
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
