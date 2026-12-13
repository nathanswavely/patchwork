package handler

import (
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// Outcome notes: what happens next, after a proposal settles
// (docs/adr/2026-12-06-a-decision-says-what-happens-next.md).
//
// The record said a proposal carried and stopped. A note is appended to a
// settled one and never edited: a correction is a new note, and a withdrawn
// note is struck, which keeps the row and blanks the body, the way an
// attestation is struck rather than deleted. Nothing here federates.

const (
	outcomeMaxBody  = 2000
	outcomeMaxNotes = 20

	// Dedupe key for the one review reminder a note earns, in
	// notification_reminders_sent beside the vote notices'.
	reminderEntityOutcome = "proposal_outcome"
	reminderReviewDue     = "review_due"
)

// outcomeRefusal says why a proposal cannot take an outcome note, or "" when
// it can. A status and a sentence, in the order the gates are documented:
// the kinds that never keep one, then the state that is not settled yet.
func outcomeRefusal(db *database.DB, proposalID string) (int, string) {
	var status, state string
	var seats, sense int
	if err := db.QueryRow(`SELECT status, COALESCE(state,''), COALESCE(seats_contested, 0), sense_check FROM proposals WHERE id = ?`, proposalID).Scan(&status, &state, &seats, &sense); err != nil {
		return http.StatusNotFound, "proposal not found"
	}
	// A sense check has no result to follow up, but once it has closed "here
	// is what we heard and what we will propose" is what one is for
	// (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md). It
	// closes with status `withdrawn`, so the state is what tells a closed
	// one from one somebody took back, which keeps no note.
	if sense == 1 {
		if state == "sounded" {
			return 0, ""
		}
		return http.StatusConflict, "an outcome can be added once the sense check has closed"
	}
	// An election's result is a seating, and a removal's is the room's own
	// business about a person; neither carries a plan.
	if seats > 0 {
		return http.StatusConflict, "outcome notes are not kept on elections"
	}
	if _, ok := loadRemoval(db, proposalID); ok {
		return http.StatusConflict, "outcome notes are not kept on removals"
	}
	if status != "approved" && status != "rejected" {
		return http.StatusConflict, "an outcome can be added once the proposal is settled"
	}
	return 0, ""
}

// mayWriteOutcome: the proposal's author while still in the room, or an
// admin of the patch. No instance-admin reach: the notes are the patch's.
func mayWriteOutcome(db *database.DB, userID, nodeID, proposalAuthorID string) bool {
	if userID == "" {
		return false
	}
	if userHasNodeRole(db, userID, nodeID, "admin") {
		return true
	}
	return userID == proposalAuthorID && userHasNodeRole(db, userID, nodeID, "admin", "member")
}

// outcomeStrikeKind says how a person may strike a note, and "" when they
// may not. An author strikes their own note only while they are still in the
// room, so someone put out of the patch cannot blank the record afterwards;
// that strike blanks the body. An admin who is not the author may strike too,
// but the body stays in the row for the room to read: otherwise an admin
// could erase an account of what was agreed and write a different one.
func outcomeStrikeKind(db *database.DB, userID, nodeID, noteAuthorID string) string {
	if userID == "" {
		return ""
	}
	if userID == noteAuthorID && userHasNodeRole(db, userID, nodeID, "admin", "member") {
		return "author"
	}
	if userHasNodeRole(db, userID, nodeID, "admin") {
		return "admin"
	}
	return ""
}

func outcomeCount(db *database.DB, proposalID string) int {
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM proposal_outcomes WHERE proposal_id = ?`, proposalID).Scan(&n); err != nil {
		log.Printf("outcome count %s: %v", proposalID, err)
	}
	return n
}

type outcomeItem struct {
	ID           string  `json:"id"`
	Body         string  `json:"body"`
	ReviewOn     *string `json:"review_on"`
	CreatedAt    string  `json:"created_at"`
	AuthorID     string  `json:"author_id"`
	AuthorName   string  `json:"author_name"`
	AuthorHandle string  `json:"author_username"`
	Struck       bool    `json:"struck"`
	// StruckByAuthor says whose hand withdrew it, so the page can word it.
	StruckByAuthor bool    `json:"struck_by_author"`
	StruckAt       *string `json:"struck_at"`
	StruckByName   *string `json:"struck_by_name"`
	CanStrike      bool    `json:"can_strike"`
}

// loadOutcomes reads a proposal's notes oldest first, for one viewer. Names
// go through the tombstone expressions so a deleted account reads as one, and
// through the hidden-membership rule the ballot roster uses: a note's author
// and striker are necessarily members, so naming them to somebody outside
// the room would disclose a membership its holder switched off (docs/adr/006).
// A note struck by somebody other than its author keeps its words for the
// room only.
func loadOutcomes(db *database.DB, r *http.Request, proposalID, nodeID, viewerID string) []outcomeItem {
	out := []outcomeItem{}
	rows, err := db.Query(`
		SELECT o.id, o.body, o.review_on, o.created_at, o.author_id,
		       `+displayNameExpr("a")+`, `+usernameExpr("a")+`,
		       o.struck_at, COALESCE(o.struck_by, ''),
		       CASE WHEN o.struck_by IS NULL THEN NULL ELSE `+displayNameExpr("s")+` END,
		       COALESCE((SELECT m.visible FROM memberships m WHERE m.user_id = o.author_id AND m.node_id = ?), 1),
		       COALESCE((SELECT m.visible FROM memberships m WHERE m.user_id = o.struck_by AND m.node_id = ?), 1)
		FROM proposal_outcomes o
		JOIN users a ON a.id = o.author_id
		LEFT JOIN users s ON s.id = o.struck_by
		WHERE o.proposal_id = ?
		ORDER BY o.created_at ASC, o.id ASC`, nodeID, nodeID, proposalID)
	if err != nil {
		log.Printf("outcomes %s: %v", proposalID, err)
		return out
	}
	defer func() { _ = rows.Close() }()
	inRoom := viewerIsInPatchRoom(db, r, nodeID)
	// The words an admin struck are the room's, and the room here is the
	// patch's own active admins and members: membership only, the removal
	// roster's rule. viewerIsInPatchRoom also admits an instance admin who
	// holds no role there, which is right for reading and wrong for this.
	wordsRoom := inRoom && viewerID != "" && userHasNodeRole(db, viewerID, nodeID, "admin", "member")
	for rows.Next() {
		var it outcomeItem
		var struckBy string
		var authorVisible, strikerVisible bool
		if err := rows.Scan(&it.ID, &it.Body, &it.ReviewOn, &it.CreatedAt, &it.AuthorID,
			&it.AuthorName, &it.AuthorHandle, &it.StruckAt, &struckBy, &it.StruckByName,
			&authorVisible, &strikerVisible); err != nil {
			continue
		}
		it.Struck = it.StruckAt != nil
		if it.Struck {
			it.ReviewOn = nil
			it.StruckByAuthor = struckBy == it.AuthorID
			// Words survive a strike only when somebody other than the author
			// struck them, and then only inside the room.
			if it.StruckByAuthor || !wordsRoom {
				it.Body = ""
			}
		} else {
			it.CanStrike = outcomeStrikeKind(db, viewerID, nodeID, it.AuthorID) != ""
		}
		if !inRoom {
			if !authorVisible {
				it.AuthorID, it.AuthorHandle, it.AuthorName = "", "", HiddenMemberName
			}
			if !strikerVisible && it.StruckByName != nil {
				hidden := HiddenMemberName
				it.StruckByName = &hidden
			}
		}
		out = append(out, it)
	}
	return out
}

// canAddOutcome is the server's answer for one viewer, every write gate
// included, so the page never offers a form the endpoint will refuse.
func canAddOutcome(db *database.DB, viewerID, nodeID, proposalID, authorID string) bool {
	if viewerID == "" {
		return false
	}
	if status, _ := outcomeRefusal(db, proposalID); status != 0 {
		return false
	}
	return mayWriteOutcome(db, viewerID, nodeID, authorID) && outcomeCount(db, proposalID) < outcomeMaxNotes
}

// AddOutcome handles POST /api/v1/proposals/{id}/outcomes.
func AddOutcome(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		proposalID := r.PathValue("id")

		var nodeID, authorID, title string
		if err := db.QueryRow(`SELECT node_id, author_id, title FROM proposals WHERE id = ?`, proposalID).Scan(&nodeID, &authorID, &title); err != nil ||
			!canReadProposal(db, r, nodeID, proposalID) {
			writeJSONError(w, http.StatusNotFound, "proposal not found")
			return
		}
		if status, msg := outcomeRefusal(db, proposalID); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
		if !mayWriteOutcome(db, user.ID, nodeID, authorID) {
			writeJSONError(w, http.StatusForbidden, "only the proposal's author or an admin of this patch can add an outcome")
			return
		}

		var req struct {
			Body     string  `json:"body"`
			ReviewOn *string `json:"review_on"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		body := strings.TrimSpace(req.Body)
		if body == "" {
			writeJSONError(w, http.StatusBadRequest, "body is required")
			return
		}
		if utf8.RuneCountInString(body) > outcomeMaxBody {
			writeJSONError(w, http.StatusBadRequest, "body must be 2000 characters or fewer")
			return
		}
		var reviewOn interface{}
		if req.ReviewOn != nil && strings.TrimSpace(*req.ReviewOn) != "" {
			day := strings.TrimSpace(*req.ReviewOn)
			if _, err := time.Parse("2006-01-02", day); err != nil {
				writeJSONError(w, http.StatusBadRequest, "review_on must be a date, YYYY-MM-DD")
				return
			}
			// A day behind UTC is accepted so nobody is refused their own
			// local "today".
			if day < time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02") {
				writeJSONError(w, http.StatusBadRequest, "review_on cannot be in the past")
				return
			}
			reviewOn = day
		}

		// The cap is part of the insert, so two writers racing for the last
		// place cannot both take it.
		id := auth.NewUUIDv7()
		res, err := db.Exec(
			`INSERT INTO proposal_outcomes (id, proposal_id, author_id, body, review_on)
			 SELECT ?, ?, ?, ?, ?
			 WHERE (SELECT COUNT(*) FROM proposal_outcomes WHERE proposal_id = ?) < ?`,
			id, proposalID, user.ID, body, reviewOn, proposalID, outcomeMaxNotes,
		)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to add outcome")
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			writeJSONError(w, http.StatusConflict, "this proposal already has 20 outcome notes")
			return
		}

		var slug, name string
		if err := db.QueryRow(`SELECT slug, name FROM nodes WHERE id = ?`, nodeID).Scan(&slug, &name); err != nil {
			log.Printf("outcome %s: node lookup for notice: %v", id, err)
		}
		notify(notifications.Event{
			Type:     notifications.ProposalOutcome,
			NodeID:   nodeID,
			NodeSlug: slug,
			NodeName: name,
			ActorID:  user.ID,
			EntityID: proposalID,
			Title:    "What happens next: " + title,
			Body:     "A note was added to this proposal.",
			Link:     weblink.Proposal(slug, proposalID),
		})
		auth.LogAuditEvent(db, user.ID, "proposal.outcome_add", "proposal", proposalID, `{"outcome_id":"`+id+`"}`, clientIP(r))

		var item *outcomeItem
		for _, it := range loadOutcomes(db, r, proposalID, nodeID, user.ID) {
			if it.ID == id {
				it := it
				item = &it
			}
		}
		if item == nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to read outcome")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if err := json.NewEncoder(w).Encode(item); err != nil {
			log.Printf("outcome %s: encode: %v", id, err)
		}
	}
}

// StrikeOutcome handles POST /api/v1/proposals/{id}/outcomes/{outcomeId}/strike.
func StrikeOutcome(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		proposalID := r.PathValue("id")
		outcomeID := r.PathValue("outcomeId")

		var nodeID string
		if err := db.QueryRow(`SELECT node_id FROM proposals WHERE id = ?`, proposalID).Scan(&nodeID); err != nil ||
			!canReadProposal(db, r, nodeID, proposalID) {
			writeJSONError(w, http.StatusNotFound, "proposal not found")
			return
		}
		var noteAuthor string
		var struckAt *string
		if err := db.QueryRow(`SELECT author_id, struck_at FROM proposal_outcomes WHERE id = ? AND proposal_id = ?`,
			outcomeID, proposalID).Scan(&noteAuthor, &struckAt); err != nil {
			writeJSONError(w, http.StatusNotFound, "outcome not found")
			return
		}
		kind := outcomeStrikeKind(db, user.ID, nodeID, noteAuthor)
		if kind == "" {
			writeJSONError(w, http.StatusForbidden, "only the note's author or an admin of this patch can withdraw it")
			return
		}
		if struckAt != nil {
			writeJSONError(w, http.StatusConflict, "this note was already withdrawn")
			return
		}
		// The WHERE repeats the check so two withdrawals racing settle once.
		res, err := db.Exec(
			`UPDATE proposal_outcomes SET body = CASE WHEN ? THEN '' ELSE body END, review_on = NULL,
			        struck_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), struck_by = ?
			 WHERE id = ? AND proposal_id = ? AND struck_at IS NULL`, kind == "author", user.ID, outcomeID, proposalID)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to withdraw outcome")
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			writeJSONError(w, http.StatusConflict, "this note was already withdrawn")
			return
		}
		// A withdrawn note has nothing left to review.
		if _, err := db.Exec(`DELETE FROM notification_reminders_sent WHERE entity_type = ? AND entity_id = ? AND reminder_type = ?`,
			reminderEntityOutcome, outcomeID, reminderReviewDue); err != nil {
			log.Printf("outcome %s: clearing reminder: %v", outcomeID, err)
		}
		auth.LogAuditEvent(db, user.ID, "proposal.outcome_strike", "proposal", proposalID, `{"outcome_id":"`+outcomeID+`"}`, clientIP(r))
		writeJSONStatus(w, http.StatusOK, map[string]interface{}{"status": "struck"})
	}
}

// outcomeReviewWindowDays bounds how far back a review date still earns its
// reminder, so a fork or a re-enabled category does not ring years of old
// dates at once.
const outcomeReviewWindowDays = 14

// SweepOutcomeReviews sends the one reminder a note's review date earns.
// One pass of the hourly loop. It goes to the note's author while they are
// still in the room; once they have left, to the patch's admins, because the
// plan outlives the person who wrote it down. The body carries no note text:
// a note may be struck, and a bell must not outlive that.
func SweepOutcomeReviews(db *database.DB) {
	SweepOutcomeReviewsAt(db, time.Now())
}

// SweepOutcomeReviewsAt is SweepOutcomeReviews with the clock a parameter.
func SweepOutcomeReviewsAt(db *database.DB, now time.Time) {
	// Zones differ per patch, so the SQL prefilter is a day generous on both
	// sides of UTC and the exact comparison is made in Go.
	utc := now.UTC()
	lo := utc.AddDate(0, 0, -(outcomeReviewWindowDays + 1)).Format("2006-01-02")
	hi := utc.AddDate(0, 0, 1).Format("2006-01-02")
	rows, err := db.Query(`
		SELECT o.id, o.author_id, o.review_on, p.id, p.title, p.node_id, n.slug, n.name, COALESCE(n.timezone, '')
		FROM proposal_outcomes o
		JOIN proposals p ON p.id = o.proposal_id
		JOIN nodes n ON n.id = p.node_id
		WHERE o.struck_at IS NULL AND o.review_on IS NOT NULL AND o.review_on BETWEEN ? AND ?
		  AND n.status IN ('active', 'unclaimed') AND n.removed_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM notification_reminders_sent r
		                  WHERE r.entity_type = ? AND r.entity_id = o.id AND r.reminder_type = ?)`,
		lo, hi, reminderEntityOutcome, reminderReviewDue)
	if err != nil {
		log.Printf("outcome reviews: query: %v", err)
		return
	}
	type due struct{ id, author, reviewOn, proposalID, title, nodeID, slug, name, zone string }
	var items []due
	for rows.Next() {
		var d due
		if rows.Scan(&d.id, &d.author, &d.reviewOn, &d.proposalID, &d.title, &d.nodeID, &d.slug, &d.name, &d.zone) == nil {
			items = append(items, d)
		}
	}
	if err := rows.Close(); err != nil {
		log.Printf("outcome reviews: close: %v", err)
	}

	for _, d := range items {
		// A date is the patch's own day: UTC when it keeps no zone or the
		// zone cannot be loaded.
		loc := time.UTC
		if d.zone != "" {
			if l, err := time.LoadLocation(d.zone); err == nil {
				loc = l
			}
		}
		local := now.In(loc)
		if d.reviewOn > local.Format("2006-01-02") ||
			d.reviewOn < local.AddDate(0, 0, -outcomeReviewWindowDays).Format("2006-01-02") {
			continue
		}
		// The patch's own switch, checked before the dedupe row is written: a
		// row recorded for a notice the config suppressed would silence it
		// for good once the switch came back on (see SweepVoteNotices).
		if !notifications.IsCategoryEnabled(db, d.nodeID, notifications.CategoryProposals) {
			continue
		}

		var recipients []string
		if !accountDeleted(db, d.author) && userHasNodeRole(db, d.author, d.nodeID, "admin", "member") {
			recipients = []string{d.author}
		} else {
			recipients = activeAdminIDs(db, d.nodeID)
		}
		if len(recipients) == 0 {
			continue
		}
		markReminderSent(db, reminderEntityOutcome, d.id, reminderReviewDue)
		for _, uid := range recipients {
			notifyNow(notifications.Event{
				Type:     notifications.ProposalReviewDue,
				NodeID:   d.nodeID,
				NodeSlug: d.slug,
				NodeName: d.name,
				TargetID: uid,
				EntityID: d.proposalID,
				Title:    "Review due: " + d.title,
				Body:     "The review date set on this proposal's note has come.",
				Link:     weblink.Proposal(d.slug, d.proposalID),
			})
		}
	}
}

// plainText strips markdown markup so an excerpt reads as plain text: on
// the Record, where a note sits under a decision and must not look like part
// of one (docs/adr/055), and in the proposals feed.
func plainText(s string) string {
	s = mdLink.ReplaceAllString(s, "$1")
	s = mdLineMark.ReplaceAllString(s, "")
	s = mdMark.Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

var (
	mdLink     = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	mdLineMark = regexp.MustCompile(`(?m)^[ \t]*(>[ \t]*)+`)
	mdMark     = strings.NewReplacer("*", "", "_", "", "#", "", "`", "")
)

func activeAdminIDs(db *database.DB, nodeID string) []string {
	rows, err := db.Query(`SELECT m.user_id FROM memberships m JOIN users u ON u.id = m.user_id
	                       WHERE m.node_id = ? AND m.status = 'active' AND m.role = 'admin' AND u.deleted_at IS NULL`, nodeID)
	if err != nil {
		return nil
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	return ids
}
