package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// Asks to volunteer, as the people who answer them read them
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decisions 3 and 4). The room is helpRoom's: the patch's admins and the
// coordinators of its kinds, and a 404 for everyone else. Inside it, what a
// person is shown is helpQueueShowsSQL's, whether they may answer a row is
// helpMayAnswer's, and what a yes may do and admits is helpApprovalAdmits's,
// all in help_room.go. This file asks them and decides nothing itself. An
// area a person does not cover is not shown to them at all, so answering one
// is the same 404 as a row that does not exist.

type helpVolunteerAnswerOut struct {
	Prompt string `json:"prompt"`
	Answer string `json:"answer"`
}

// helpVolunteerItem is one area of one person's ask to volunteer.
type helpVolunteerItem struct {
	ID          string  `json:"id"`
	KindID      string  `json:"kind_id"`
	KindName    string  `json:"kind_name"`
	AreaID      *string `json:"area_id"`
	AreaName    *string `json:"area_name"`
	Status      string  `json:"status"`
	AskedAt     string  `json:"asked_at"`
	UserID      string  `json:"user_id"`
	Username    string  `json:"username"`
	DisplayName string  `json:"display_name"`
	IsMember    bool    `json:"is_member"`
	Paused      bool    `json:"paused"`
	// Contact is how the person said to reach them for this kind of help,
	// "" where they gave none, with what they ticked beside a phone number.
	Contact     string `json:"contact"`
	ContactCall bool   `json:"contact_call"`
	ContactText bool   `json:"contact_text"`
	// KindClosed is a kind that no longer takes asks. Its approved
	// volunteers are still volunteers and are listed, and may be ended;
	// nobody may say yes to anything of it.
	KindClosed bool `json:"kind_closed"`
	// A waiting ask for an area this person was declined for before. The
	// decline is kept apart from the ask (help_volunteer_declines), so
	// stepping back or leaving the area out of a save does not erase it.
	DeclinedBefore bool                     `json:"declined_before"`
	Answers        []helpVolunteerAnswerOut `json:"answers"`
	volunteerID    string
}

// helpVolunteerFrom is the FROM and the patch condition every read of these
// rows shares. The person is named as a participant in the patch, by the
// name they go by there.
const helpVolunteerFrom = ` FROM help_volunteer_areas va
	   JOIN help_volunteers v ON v.id = va.volunteer_id
	   JOIN help_kinds k ON k.id = v.kind_id
	   JOIN users u ON u.id = v.user_id
	   LEFT JOIN help_areas a ON a.id = va.area_id
	  WHERE k.node_id = ?`

func helpVolunteerSelect() string {
	return `SELECT va.id, v.kind_id, k.name, va.area_id, a.name, va.status, va.asked_at, v.user_id, ` +
		usernameExpr("u") + `, ` + patchNameExpr("u", "k.node_id") + `,
		EXISTS (SELECT 1 FROM memberships mm WHERE mm.user_id = v.user_id AND mm.node_id = k.node_id
		         AND mm.status = 'active' AND mm.role IN ('member','admin')),
		v.paused_at IS NOT NULL, NOT ` + helpKindTakesAsksSQL("k") + `,
		va.status = 'pending' AND EXISTS (
			SELECT 1 FROM help_volunteer_declines hd
			 WHERE hd.kind_id = v.kind_id AND hd.user_id = v.user_id AND hd.area_key = COALESCE(va.area_id, '')),
		v.contact, v.contact_call, v.contact_text,
		v.id` + helpVolunteerFrom
}

func scanHelpVolunteerItems(q sqlExecutor, query string, args ...any) ([]helpVolunteerItem, error) {
	out := []helpVolunteerItem{}
	rows, err := q.Query(query, args...)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		it := helpVolunteerItem{Answers: []helpVolunteerAnswerOut{}}
		var areaID, areaName sql.NullString
		if err := rows.Scan(&it.ID, &it.KindID, &it.KindName, &areaID, &areaName, &it.Status, &it.AskedAt,
			&it.UserID, &it.Username, &it.DisplayName, &it.IsMember, &it.Paused, &it.KindClosed, &it.DeclinedBefore,
			&it.Contact, &it.ContactCall, &it.ContactText, &it.volunteerID); err != nil {
			_ = rows.Close()
			return out, err
		}
		if areaID.Valid {
			it.AreaID, it.AreaName = &areaID.String, &areaName.String
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return out, err
	}
	_ = rows.Close()
	for i := range out {
		answers, err := helpMineAnswersOf(q, out[i].volunteerID)
		if err != nil {
			return out, err
		}
		for _, a := range answers {
			out[i].Answers = append(out[i].Answers, helpVolunteerAnswerOut{Prompt: a.Prompt, Answer: a.Answer})
		}
	}
	return out, nil
}

// ListHelpVolunteers handles GET /api/v1/nodes/{slug}/help/volunteers: the
// asks to volunteer in the areas the caller covers, one item per area,
// paged. status is pending (the default) or active; kind narrows it to one
// kind. counts says how many of each the caller covers under the same kind:
// pending and active count area rows, so a person asking for three areas is
// three, and pending_people and active_people count the people behind them,
// under the same filters, for a page that draws one card a person.
// The waiting list holds only kinds that take asks; the approved list holds
// every kind's volunteers, a closed kind's marked kind_closed
// (helpQueueShowsSQL).
func ListHelpVolunteers(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, _, ok := helpRoom(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}
		status := r.URL.Query().Get("status")
		if status == "" {
			status = "pending"
		}
		if status != "pending" && status != "active" {
			writeJSONError(w, http.StatusBadRequest, "status is pending or active")
			return
		}
		after, limit := parsePaginationParams(r)

		where := ` AND ` + helpQueueShowsSQL("?")
		args := []any{nodeID, user.ID, user.ID}
		if kind := r.URL.Query().Get("kind"); kind != "" {
			where += ` AND v.kind_id = ?`
			args = append(args, kind)
		}

		var pending, active, pendingPeople, activePeople int
		if err := db.QueryRow(
			`SELECT COALESCE(SUM(va.status = 'pending'), 0), COALESCE(SUM(va.status = 'active'), 0),
			        COUNT(DISTINCT CASE WHEN va.status = 'pending' THEN v.user_id END),
			        COUNT(DISTINCT CASE WHEN va.status = 'active' THEN v.user_id END)`+helpVolunteerFrom+where,
			args...,
		).Scan(&pending, &active, &pendingPeople, &activePeople); err != nil {
			log.Printf("help volunteers of %s: count: %v", nodeID, err)
			http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
			return
		}

		// Oldest ask first, so an area asked for again goes to the back.
		// The cursor is (asked_at, id), the pair the list sorts on.
		query := helpVolunteerSelect() + where + ` AND va.status = ?`
		args = append(args, status)
		if after != "" {
			if at, id, ok := decodeCursor(after); ok {
				query += ` AND ` + keysetCondition("va.asked_at", "va.id", false)
				args = append(args, at, at, id)
			}
		}
		query += ` ORDER BY va.asked_at, va.id LIMIT ?`
		args = append(args, limit+1)
		items, err := scanHelpVolunteerItems(db, query, args...)
		if err != nil {
			log.Printf("help volunteers of %s: %v", nodeID, err)
			http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
			return
		}
		next := ""
		if len(items) > limit {
			next = encodeCursor(items[limit-1].AskedAt, items[limit-1].ID)
			items = items[:limit]
		}
		writeHelpJSON(w, http.StatusOK, map[string]any{
			"items":       items,
			"next_cursor": next,
			"counts": map[string]int{
				"pending": pending, "active": active,
				"pending_people": pendingPeople, "active_people": activePeople,
			},
		})
	}
}

// errHelpNoRow is an area row the caller may not see: missing, of another
// patch, of an asker the list hides, or of an area they do not cover. All
// are one 404.
var errHelpNoRow = errors.New("no such ask")

// AnswerHelpVolunteer handles POST
// /api/v1/nodes/{slug}/help/volunteer-areas/{id}/answer: a coordinator of
// the area, or an admin of the patch, approves or declines one area of an
// ask. Declining an approved area is how a coordinator ends somebody's
// volunteering there. A kind that no longer takes asks may still have its
// volunteers ended and its waiting asks declined; only a yes is refused
// there. Approving may carry membership (helpApprovalAdmits,
// help_volunteer_admit.go). Every decline is recorded where the asker cannot
// remove it (helpRecordDecline).
//
// The row is read, and who may answer it decided, inside the transaction
// that writes the answer, so a grant or an area removed a moment before
// cannot let an answer land.
func AnswerHelpVolunteer(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, _, ok := helpRoom(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}
		rowID := r.PathValue("id")
		var req struct {
			Answer string `json:"answer"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		next := map[string]string{"approve": "active", "decline": "declined"}[req.Answer]
		if next == "" {
			writeJSONError(w, http.StatusBadRequest, "answer is approve or decline")
			return
		}

		var it helpVolunteerItem
		var admission helpAdmission
		var dropped []helpDropped
		changed := false
		err := func() error {
			tx, err := db.Begin()
			if err != nil {
				return err
			}
			defer func() { _ = tx.Rollback() }()
			// The asker the list hides is hidden here too.
			items, err := scanHelpVolunteerItems(tx,
				helpVolunteerSelect()+` AND va.id = ? AND `+helpAskerReachableSQL("u", "k.node_id"), nodeID, rowID)
			if err != nil {
				return err
			}
			if len(items) != 1 {
				return errHelpNoRow
			}
			it = items[0]
			target := helpAnswerTarget{NodeID: nodeID, KindID: it.KindID, AskerID: it.UserID, AreaID: it.AreaID}
			covers, err := helpMayAnswer(tx, user.ID, target)
			if err != nil {
				return err
			}
			if !covers {
				return errHelpNoRow
			}
			if it.Status == next {
				return nil
			}
			if next == "active" {
				admits, err := helpApprovalAdmits(tx, target)
				if err != nil {
					return err
				}
				if admits {
					var visible sql.NullBool
					if err := tx.QueryRow(`SELECT visible FROM help_volunteers WHERE id = ?`, it.volunteerID).Scan(&visible); err != nil {
						return err
					}
					var listing *bool
					if visible.Valid {
						listing = &visible.Bool
					}
					if admission, err = admitHelpVolunteerTx(tx, it.UserID, nodeID, listing); err != nil {
						return err
					}
				}
			}
			answeredAt := time.Now().UTC().Format(time.RFC3339)
			res, err := tx.Exec(
				`UPDATE help_volunteer_areas SET status = ?, answered_by = ?, answered_at = ? WHERE id = ? AND status = ?`,
				next, user.ID, answeredAt, it.ID, it.Status)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n != 1 {
				// Answered by somebody else a moment ago.
				return sql.ErrNoRows
			}
			if next == "declined" {
				if err := helpRecordDecline(tx, it.KindID, it.UserID, it.AreaID, user.ID, answeredAt); err != nil {
					return err
				}
			}
			changed = true
			// A volunteer whose approval for an area is declined is taken off
			// the requests there they have not given yet.
			if next == "declined" {
				if dropped, err = helpDropUnapprovedTx(tx, nodeID, it.UserID, it.KindID); err != nil {
					return err
				}
			}
			return tx.Commit()
		}()
		switch {
		case errors.Is(err, errHelpNoRow):
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		case errors.Is(err, errHelpOwnAsk):
			writeJSONError(w, http.StatusConflict, "Someone else has to answer your own ask.")
			return
		case errors.Is(err, errHelpAdmitBanned):
			writeJSONError(w, http.StatusConflict, "This person is banned from the patch, so a yes can't make them a member.")
			return
		case errors.Is(err, errHelpPatchMoved):
			writeJSONError(w, http.StatusConflict, "This patch has moved, so a yes can't make anybody a member here.")
			return
		case errors.Is(err, errHelpKindClosed):
			writeJSONError(w, http.StatusConflict, "Not taking volunteers now.")
			return
		case errors.Is(err, errHelpAccountClosed):
			writeJSONError(w, http.StatusConflict, "This account is suspended or deleted.")
			return
		case errors.Is(err, sql.ErrNoRows):
			writeJSONError(w, http.StatusConflict, "This was answered a moment ago. Reload to see where it stands.")
			return
		case err != nil:
			log.Printf("answer volunteer %s: %v", rowID, err)
			http.Error(w, `{"error":"failed to save"}`, http.StatusInternalServerError)
			return
		}

		if changed {
			recordHelpAdmission(db, r, admission, it.UserID, user.ID, nodeID, it.KindID)
			auth.LogAuditEventJSON(db, user.ID, "help.volunteer_answer", "help_volunteer_area", it.ID,
				map[string]any{"node_id": nodeID, "kind_id": it.KindID, "area_id": it.AreaID,
					"answer": req.Answer, "admitted": admission.MembershipID != ""}, clientIP(r))
			notifyHelpVolunteerAnswered(db, nodeID, it, user.ID, it.Status, next, admission.MembershipID != "")
			notifyHelpDropped(db, &model.User{ID: it.UserID}, user.ID, dropped, true)
		}

		items, err := scanHelpVolunteerItems(db, helpVolunteerSelect()+` AND va.id = ?`, nodeID, rowID)
		if err != nil || len(items) != 1 {
			log.Printf("answer volunteer %s: read back: %v", rowID, err)
			http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
			return
		}
		writeHelpJSON(w, http.StatusOK, items[0])
	}
}

// helpAskRecipients returns who hears that an area of a kind is waiting: the
// coordinators whose grant covers it, or the patch's admins where none does,
// so an ask never waits unheard. Whether each is rung now is helpRingsDue's.
func helpAskRecipients(q sqlExecutor, nodeID, kindID string, areaID *string) ([]string, error) {
	var area any
	if areaID != nil {
		area = *areaID
	}
	ids, err := idsList(q,
		`SELECT m.user_id FROM memberships m
		  WHERE m.node_id = ? AND m.status = 'active' AND m.role IN ('member','admin')
		    AND `+helpGrantCoversSQL("m.user_id", "?", "?")+`
		  ORDER BY m.user_id`, nodeID, kindID, area)
	if err == nil && len(ids) == 0 {
		ids, err = idsList(q,
			`SELECT user_id FROM memberships WHERE node_id = ? AND status = 'active' AND role = 'admin' ORDER BY user_id`, nodeID)
	}
	return ids, err
}

func idsList(q sqlExecutor, query string, args ...any) ([]string, error) {
	var out []string
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// notifyHelpVolunteerAsked tells whoever covers each newly waiting area and
// is due a ring (helpRingsDue), once per person however many of their areas
// the ask names. It names the person, the kind and the areas, and never the
// answers.
func notifyHelpVolunteerAsked(db *database.DB, p helpPatch, kindID, kindName, volunteerID, volunteerName string, newly []helpNewlyAsked) {
	if pkgNotifier == nil {
		return
	}
	events := []notifications.Event{}
	// Whoever covers the area and can answer the ask, which leaves out the
	// person asking unless they are an admin (helpMayAnswer), or the
	// patch's admins where none of those would be rung (helpRingOrAdmins).
	mayAct := func(uid string) bool {
		if uid != volunteerID {
			return true
		}
		return userHasNodeRole(db, uid, p.ID, "admin")
	}
	for _, n := range newly {
		// Who is due a ring was settled when the ask was saved
		// (helpRingsDue). Where nobody who covers the area and can answer
		// would be rung at all, the patch's admins are told as well, so an
		// ask never waits unheard (helpRingOrAdmins).
		recipients := n.Recipients
		covering, err := helpAskRecipients(db, p.ID, kindID, n.AreaID)
		if err != nil {
			log.Printf("help ask recipients of %s: %v", p.ID, err)
		}
		covers := map[string]bool{}
		for _, uid := range covering {
			covers[uid] = true
		}
		for _, uid := range helpRingOrAdmins(db, p.ID, covering, mayAct, volunteerID, false, notifications.HelpVolunteerAsked) {
			if !covers[uid] && !slices.Contains(recipients, uid) {
				recipients = append(recipients, uid)
			}
		}
		if len(recipients) == 0 {
			continue
		}
		events = append(events, notifications.Event{
			Type:       notifications.HelpVolunteerAsked,
			NodeID:     p.ID,
			NodeSlug:   p.Slug,
			NodeName:   p.Name,
			ActorID:    volunteerID,
			EntityID:   kindID,
			Recipients: recipients,
			Body:       n.AreaName,
			Link:       weblink.LendAHandSection(p.Slug, "volunteers"),
		})
	}
	if len(events) == 0 {
		return
	}
	merge := func(evs []notifications.Event) notifications.Event {
		e := evs[0]
		var areas []string
		for _, x := range evs {
			if x.Body != "" {
				areas = append(areas, x.Body)
			}
		}
		e.Recipients = nil
		e.Title = volunteerName + " asked to volunteer for " + kindName
		if len(areas) == 0 {
			e.Body = "An ask to volunteer for " + kindName + " in " + p.Name + " is waiting for an answer."
		} else {
			e.Body = "An ask to volunteer for " + kindName + " in " + joinAreaNames(areas) + " is waiting for an answer."
		}
		return e
	}
	go pkgNotifier.NotifyCoalesced(events, merge)
}

// joinAreaNames writes "A", "A and B", "A, B and C".
func joinAreaNames(names []string) string {
	if len(names) <= 1 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// notifyHelpVolunteerAnswered tells the person how one area of their own ask
// was answered, and that they are a member now where the yes made them one.
func notifyHelpVolunteerAnswered(db *database.DB, nodeID string, it helpVolunteerItem, coordinatorID, was, now string, admitted bool) {
	var slug, name string
	_ = db.QueryRow(`SELECT slug, name FROM nodes WHERE id = ?`, nodeID).Scan(&slug, &name)
	where := it.KindName
	if it.AreaName != nil {
		where += " in " + *it.AreaName
	}
	// A no is to volunteering and never to the membership, so a member is
	// told they still are one, and only a member is.
	stillMember := ""
	if now != "active" {
		var member bool
		if err := db.QueryRow(
			`SELECT EXISTS (SELECT 1 FROM memberships WHERE user_id = ? AND node_id = ?
			                   AND status = 'active' AND role IN ('member','admin'))`, it.UserID, nodeID,
		).Scan(&member); err != nil {
			log.Printf("answer volunteer %s: still a member: %v", it.ID, err)
		}
		if member {
			stillMember = " You're still a member of " + name + "."
		}
	}
	var title, body string
	switch {
	case now == "active":
		title = "You can lend a hand with " + it.KindName
		body = "Your ask to volunteer for " + where + " was approved."
		if admitted {
			body += " You're now a member of " + name + "."
		}
	case was == "active":
		title = "You're no longer volunteering for " + it.KindName
		body = "A coordinator ended your volunteering for " + where + "." + stillMember
	default:
		title = "Your ask to volunteer for " + it.KindName + " was declined"
		body = "Your ask to volunteer for " + where + " was declined." + stillMember
	}
	notify(notifications.Event{
		Type:     notifications.HelpVolunteerAnswered,
		NodeID:   nodeID,
		NodeSlug: slug,
		NodeName: name,
		ActorID:  coordinatorID,
		TargetID: it.UserID,
		EntityID: it.KindID,
		Title:    title,
		Body:     body,
		Link:     weblink.LendAHand(slug),
	})
}
