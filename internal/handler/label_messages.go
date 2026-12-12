package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// The Label takes a message (docs/adr/2026-12-02-the-label-takes-a-message.md).
// The default legal text sends a reader to the Label for a person to ask; this
// is the door. Anyone may write to the people who run the quilt, signed in or
// not, and the message lands in the instance admins' queue beside reports.
// An admin writes back at the address given, or acts and marks it handled,
// and a signed-in sender may be sent one reply with that
// (docs/adr/2026-12-08-a-message-gets-one-answer.md). There is no thread:
// a sender with more to say writes again, and that is a new message.

const (
	labelMessageMaxBody  = 4000
	labelMessageMaxReply = 4000
	labelMessageMaxFact  = 300 // page and client, for a bug
	labelMessageMaxEmail = 254
)

// labelMessageTopics are the four things a message can be about, with the
// words the notification uses for each. The web names the same four.
var labelMessageTopics = map[string]string{
	"person_or_post": "A person or something posted",
	"account":        "My account",
	"broken":         "Something is broken",
	"other":          "Something else",
}

// labelMessageAppealWords are what the bell says for an appeal of a suspension.
const labelMessageAppealWords = "An appeal of a suspension"

// looksLikeAddress is the whole of the check on an address given for an
// answer: one @, something on both sides, no spaces, a length a mailbox can
// have. Whether it is real is the admin's to find out by writing to it.
//
// And none of the characters a mailto: link reads as something other than
// the address: ? starts its parameters, & and % carry them, , and ; add
// recipients. The queue renders the address as a mailto: link, so
// "a@b.org?bcc=x%40y.org" would open an admin's mail client with a hidden
// copy to somebody they never saw. A real mailbox can in principle use some
// of these; one that does can sign in or write from another address.
func looksLikeAddress(s string) bool {
	if s == "" || len(s) > labelMessageMaxEmail || strings.Count(s, "@") != 1 {
		return false
	}
	if strings.IndexFunc(s, unicode.IsSpace) >= 0 || strings.ContainsAny(s, `?&%,;<>"'()\[]`) {
		return false
	}
	at := strings.IndexByte(s, '@')
	return at > 0 && at < len(s)-1
}

// cutRunes shortens s to at most n characters.
func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// PostLabelMessage handles POST /api/v1/label/message, the quilt's feedback
// form. Open to anyone and wrapped in its own rate limiter and AuthOptional
// where it is routed. It answers whether or not a Label is published: the
// route keeps its name, but feedback is the quilt's and not the Label's
// (docs/adr/2026-12-09-feedback-belongs-to-the-quilt.md). Until then it was
// a 404 on a quilt with no Label, which left that quilt with no way in.
func PostLabelMessage(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {

		var req struct {
			Topic   string `json:"topic"`
			Body    string `json:"body"`
			ReplyTo string `json:"reply_to"`
			Page    string `json:"page"`
			Client  string `json:"client"`
			Website string `json:"website"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		// A field a person never sees. A script that fills it is answered as
		// a real message is, and nothing is kept or rung.
		if req.Website != "" {
			writeLabelMessageAccepted(w)
			return
		}

		if _, ok := labelMessageTopics[req.Topic]; !ok {
			http.Error(w, `{"error":"topic must be person_or_post, account, broken, or other"}`, http.StatusBadRequest)
			return
		}
		body := strings.TrimSpace(req.Body)
		if body == "" {
			http.Error(w, `{"error":"body is required"}`, http.StatusBadRequest)
			return
		}
		if utf8.RuneCountInString(body) > labelMessageMaxBody {
			http.Error(w, `{"error":"body must be 4000 characters or fewer"}`, http.StatusBadRequest)
			return
		}

		var senderID any
		replyTo := ""
		if user := middleware.UserFromContext(r.Context()); user != nil {
			// The account is how a signed-in sender is answered, so an
			// address they typed is not kept.
			senderID = user.ID
		} else if given := strings.TrimSpace(req.ReplyTo); given != "" {
			if !looksLikeAddress(given) {
				http.Error(w, `{"error":"reply_to must be an email address"}`, http.StatusBadRequest)
				return
			}
			replyTo = given
		}

		// What a bug was sent from is kept for a bug and for nothing else.
		page, quiltVersion, client := "", "", ""
		if req.Topic == "broken" {
			page = cutRunes(strings.TrimSpace(req.Page), labelMessageMaxFact)
			client = cutRunes(strings.TrimSpace(req.Client), labelMessageMaxFact)
			quiltVersion = Version
		}

		id := auth.NewUUIDv7()
		if _, err := db.Exec(
			`INSERT INTO label_messages (id, sender_id, reply_to, topic, body, page, quilt_version, client)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, senderID, replyTo, req.Topic, body, page, quiltVersion, client,
		); err != nil {
			http.Error(w, `{"error":"failed to send message"}`, http.StatusInternalServerError)
			return
		}

		// The bell says that a message came, and what it is about. The text,
		// the sender and the address stay in the queue.
		notify(notifications.Event{
			Type:     notifications.AdminLabelMessage,
			EntityID: id,
			Title:    "Someone wrote to the people who run this quilt",
			Body:     labelMessageTopics[req.Topic],
			Link:     weblink.AdminReportMessages(),
		})

		writeLabelMessageAccepted(w)
	}
}

func writeLabelMessageAccepted(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(map[string]bool{"ok": true}); err != nil {
		log.Printf("label message: write answer: %v", err)
	}
}

// labelMessageSender is the account a message came from, as the queue shows it.
type labelMessageSender struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

// labelMessageView is one message as the instance admins read it.
type labelMessageView struct {
	ID                string              `json:"id"`
	Topic             string              `json:"topic"`
	Body              string              `json:"body"`
	ReplyTo           string              `json:"reply_to"`
	Sender            *labelMessageSender `json:"sender"`
	Page              string              `json:"page"`
	QuiltVersion      string              `json:"quilt_version"`
	Client            string              `json:"client"`
	Appeal            bool                `json:"appeal"`
	Status            string              `json:"status"`
	Reply             string              `json:"reply"`
	HandledByUsername string              `json:"handled_by_username"`
	CreatedAt         string              `json:"created_at"`
	UpdatedAt         string              `json:"updated_at"`
}

// labelMessageSelect reads a message with its sender and whoever answered it.
// A sender whose account is gone or deleted reads as no sender. Names go
// through the tombstone helpers (docs/adr/086): an admin who answered a
// message and later deleted their account reads as a blank handle, never
// their retired one.
var labelMessageSelect = `SELECT m.id, m.topic, m.body, m.reply_to, m.page, m.quilt_version, m.client,
		m.appeal, m.status, m.reply, m.created_at, m.updated_at,
		COALESCE(u.id, ''), ` + usernameExpr("u") + `, ` + displayNameExpr("u") + `,
		` + usernameExpr("h") + `
	FROM label_messages m
	LEFT JOIN users u ON u.id = m.sender_id AND u.deleted_at IS NULL
	LEFT JOIN users h ON h.id = m.handled_by`

func scanLabelMessage(sc interface{ Scan(...any) error }) (labelMessageView, error) {
	var m labelMessageView
	var sender labelMessageSender
	err := sc.Scan(&m.ID, &m.Topic, &m.Body, &m.ReplyTo, &m.Page, &m.QuiltVersion, &m.Client,
		&m.Appeal, &m.Status, &m.Reply, &m.CreatedAt, &m.UpdatedAt,
		&sender.ID, &sender.Username, &sender.DisplayName, &m.HandledByUsername)
	if err != nil {
		return m, err
	}
	if sender.ID != "" {
		m.Sender = &sender
	}
	return m, nil
}

// AdminListLabelMessages handles GET /api/v1/admin/label/messages. Newest
// first and paged like every list: the form is open to anyone, so the
// queue's size is whatever a sender makes it, and one response holding all of
// it is the thing paging exists to prevent. Cursor on the id, which is
// UUIDv7 and so sorts by time to the millisecond; two in one millisecond still
// have one order, so no message is skipped or shown twice across pages.
func AdminListLabelMessages(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		after, limit := parsePaginationParams(r)
		status := r.URL.Query().Get("status")
		if status == "" {
			status = "pending"
		}
		topic := r.URL.Query().Get("topic")

		var conditions []string
		var args []any
		switch status {
		case "pending", "handled", "dismissed":
			conditions = append(conditions, "m.status = ?")
			args = append(args, status)
		case "all":
		default:
			http.Error(w, `{"error":"status must be pending, handled, dismissed, or all"}`, http.StatusBadRequest)
			return
		}
		if topic != "" {
			if _, ok := labelMessageTopics[topic]; !ok {
				http.Error(w, `{"error":"topic must be person_or_post, account, broken, or other"}`, http.StatusBadRequest)
				return
			}
			conditions = append(conditions, "m.topic = ?")
			args = append(args, topic)
		}

		if after != "" {
			conditions = append(conditions, "m.id < ?")
			args = append(args, after)
		}

		query := labelMessageSelect
		if len(conditions) > 0 {
			query += " WHERE " + strings.Join(conditions, " AND ")
		}
		query += " ORDER BY m.id DESC LIMIT ?"
		args = append(args, limit+1)

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to list messages"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		messages := []labelMessageView{}
		for rows.Next() {
			m, err := scanLabelMessage(rows)
			if err != nil {
				log.Printf("label messages: scan: %v", err)
				continue
			}
			messages = append(messages, m)
		}
		if err := rows.Err(); err != nil {
			http.Error(w, `{"error":"failed to list messages"}`, http.StatusInternalServerError)
			return
		}

		var next string
		if len(messages) > limit {
			next = messages[limit-1].ID
			messages = messages[:limit]
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"messages": messages, "next_cursor": next}); err != nil {
			log.Printf("label messages: write list: %v", err)
		}
	}
}

// AdminAnswerLabelMessage handles PATCH /api/v1/admin/label/messages/{id}.
// "handled" and "dismiss" each settle a pending message once. A handled
// message from a signed-in sender tells them so, as a resolved report tells
// its reporter, and "reply" puts the admin's words in that notification
// instead (docs/adr/2026-12-08-a-message-gets-one-answer.md); a dismissed one
// tells nobody. The audit line holds the id, the topic and whether a reply
// went, never the text of either or an address.
func AdminAnswerLabelMessage(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin := middleware.UserFromContext(r.Context())
		id := r.PathValue("id")

		var req struct {
			Action string `json:"action"`
			Reply  string `json:"reply"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		var topic, status string
		var senderID sql.NullString
		err := db.QueryRow(`SELECT topic, status, sender_id FROM label_messages WHERE id = ?`, id).
			Scan(&topic, &status, &senderID)
		if err == sql.ErrNoRows {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, `{"error":"failed to read message"}`, http.StatusInternalServerError)
			return
		}

		var newStatus string
		switch req.Action {
		case "handled":
			newStatus = "handled"
		case "dismiss":
			newStatus = "dismissed"
		default:
			http.Error(w, `{"error":"action must be handled or dismiss"}`, http.StatusBadRequest)
			return
		}
		if status != "pending" {
			http.Error(w, `{"error":"this message has already been answered"}`, http.StatusBadRequest)
			return
		}

		// A reply goes to an account, with "handled". A dismissed message
		// tells nobody, and a signed-out sender is answered at the address
		// they gave, by the admin's own mail, as before.
		reply := strings.TrimSpace(req.Reply)
		if reply != "" {
			if newStatus != "handled" {
				http.Error(w, `{"error":"a dismissed message can't carry a reply"}`, http.StatusBadRequest)
				return
			}
			if utf8.RuneCountInString(reply) > labelMessageMaxReply {
				http.Error(w, `{"error":"reply must be 4000 characters or fewer"}`, http.StatusBadRequest)
				return
			}
			var live bool
			if senderID.Valid && senderID.String != "" {
				err := db.QueryRow(`SELECT 1 FROM users WHERE id = ? AND deleted_at IS NULL`, senderID.String).Scan(&live)
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					http.Error(w, `{"error":"failed to update message"}`, http.StatusInternalServerError)
					return
				}
			}
			if !live {
				http.Error(w, `{"error":"this sender has no account to reply to"}`, http.StatusBadRequest)
				return
			}
		}

		res, err := db.Exec(
			`UPDATE label_messages SET status = ?, handled_by = ?, reply = ?, updated_at = ? WHERE id = ? AND status = 'pending'`,
			newStatus, admin.ID, reply, clock.Now(), id)
		if err != nil {
			http.Error(w, `{"error":"failed to update message"}`, http.StatusInternalServerError)
			return
		}
		// Somebody else answered between the read and the write.
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			http.Error(w, `{"error":"this message has already been answered"}`, http.StatusBadRequest)
			return
		}

		action := "label_message." + req.Action
		auth.LogAuditEventJSON(db, admin.ID, action, "label_message", id,
			map[string]any{"topic": topic, "replied": reply != ""}, clientIP(r))

		switch {
		case reply != "":
			// Through the notifier rather than straight into the table, so
			// it can reach a mailbox: a reply nobody comes back to read is
			// the silence this exists to end. Signed by the role, never the
			// admin's name, as the form is addressed to the role.
			notify(notifications.Event{
				Type:     notifications.LabelReply,
				ActorID:  admin.ID,
				TargetID: senderID.String,
				EntityID: id,
				Title:    "Reply to your message",
				Body:     reply,
				Link:     weblink.Feedback(),
			})
		case newStatus == "handled" && senderID.Valid && senderID.String != "":
			CreateNotification(db, senderID.String, "report.resolved", "Message read",
				"The people who run this quilt read your message and marked it handled.", "")
		}

		m, err := scanLabelMessage(db.QueryRow(labelMessageSelect+" WHERE m.id = ?", id))
		if err != nil {
			http.Error(w, `{"error":"failed to read message"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(m); err != nil {
			log.Printf("label messages: write answer: %v", err)
		}
	}
}
