package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// The Label takes a message
// (docs/adr/2026-12-02-the-label-takes-a-message.md): anyone may write to the
// people who run the quilt, it lands in the instance admins' queue and rings
// their bell without the words, and an admin settles it once.

type labelMessages struct {
	db                  *database.DB
	adminID, senderID   string
	adminTok, senderTok string
	memberTok           string
}

func newLabelMessages(t *testing.T, published bool) *labelMessages {
	t.Helper()
	db := setupTestDB(t)
	handler.SetNotifier(notifications.NewNotifier(db))
	t.Cleanup(func() { handler.SetNotifier(nil) })

	admin, adminTok := createTestUser(t, db, "lmadmin", "admin")
	sender, senderTok := createTestUser(t, db, "lmsender", "member")
	_, memberTok := createTestUser(t, db, "lmother", "member")
	pub := 0
	if published {
		pub = 1
	}
	if _, err := db.Exec(`INSERT INTO label (id, published) VALUES (1, ?)
		ON CONFLICT(id) DO UPDATE SET published = excluded.published`, pub); err != nil {
		t.Fatal(err)
	}
	return &labelMessages{db: db, adminID: admin.ID, senderID: sender.ID,
		adminTok: adminTok, senderTok: senderTok, memberTok: memberTok}
}

func (lm *labelMessages) send(t *testing.T, token string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("POST", "/api/v1/label/message", body, token)
	w := httptest.NewRecorder()
	middleware.AuthOptional(lm.db, handler.PostLabelMessage(lm.db))(w, r)
	return w
}

func (lm *labelMessages) list(t *testing.T, token, query string) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("GET", "/api/v1/admin/label/messages"+query, nil, token)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/label/messages", middleware.AdminRequired(lm.db, handler.AdminListLabelMessages(lm.db)))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func (lm *labelMessages) answer(t *testing.T, token, id string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("PATCH", "/api/v1/admin/label/messages/"+id, body, token)
	mux := http.NewServeMux()
	mux.HandleFunc("PATCH /api/v1/admin/label/messages/{id}", middleware.AdminRequired(lm.db, handler.AdminAnswerLabelMessage(lm.db)))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

// onlyID is the id of the one stored message, failing if there is not one.
func (lm *labelMessages) onlyID(t *testing.T) string {
	t.Helper()
	var n int
	var id string
	if err := lm.db.QueryRow(`SELECT COUNT(*), COALESCE(MAX(id), '') FROM label_messages`).Scan(&n, &id); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("want exactly one stored message, got %d", n)
	}
	return id
}

func (lm *labelMessages) count(t *testing.T) int {
	t.Helper()
	var n int
	if err := lm.db.QueryRow(`SELECT COUNT(*) FROM label_messages`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func messagesOf(t *testing.T, w *httptest.ResponseRecorder) []map[string]any {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("list: want 200, got %d: %s", w.Code, w.Body.String())
	}
	raw, _ := decodeJSON(t, w)["messages"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, m := range raw {
		out = append(out, m.(map[string]any))
	}
	return out
}

func TestASignedOutMessageIsStoredAndRingsTheAdminsBellWithoutItsWords(t *testing.T) {
	lm := newLabelMessages(t, true)
	w := lm.send(t, "", map[string]any{
		"topic": "account", "body": "I am locked out of the account called quiltfan77.",
		"reply_to": "locked.out@example.org",
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("want 201, got %d: %s", w.Code, w.Body.String())
	}
	got := decodeJSON(t, w)
	if got["ok"] != true || len(got) != 1 {
		t.Errorf("answer should be exactly {ok:true}, got %v", got)
	}

	id := lm.onlyID(t)
	var sender *string
	var replyTo, topic, status string
	if err := lm.db.QueryRow(`SELECT sender_id, reply_to, topic, status FROM label_messages WHERE id = ?`, id).
		Scan(&sender, &replyTo, &topic, &status); err != nil {
		t.Fatal(err)
	}
	if sender != nil || replyTo != "locked.out@example.org" || topic != "account" || status != "pending" {
		t.Errorf("stored row: sender=%v reply_to=%q topic=%q status=%q", sender, replyTo, topic, status)
	}

	if n := countNotifications(t, lm.db, lm.adminID, notifications.AdminLabelMessage, 1); n != 1 {
		t.Fatalf("the admin's bell: want 1 notification, got %d", n)
	}
	var title, body, link string
	if err := lm.db.QueryRow(`SELECT title, body, link FROM notifications WHERE user_id = ? AND type = ?`,
		lm.adminID, string(notifications.AdminLabelMessage)).Scan(&title, &body, &link); err != nil {
		t.Fatal(err)
	}
	if title != "Someone wrote to the people who run this quilt" || body != "My account" || link != "/admin/review/reports?tab=messages" {
		t.Errorf("notification = %q / %q / %q", title, body, link)
	}
	for _, leak := range []string{"locked out", "quiltfan77", "locked.out@example.org"} {
		if strings.Contains(title+body+link, leak) {
			t.Errorf("the notification carries %q", leak)
		}
	}
}

func TestASignedInMessageRecordsTheAccountAndIgnoresReplyTo(t *testing.T) {
	lm := newLabelMessages(t, true)
	w := lm.send(t, lm.senderTok, map[string]any{
		"topic": "other", "body": "A question for whoever runs this.", "reply_to": "not-an-address at all",
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("a signed-in sender's bad reply_to is ignored, not refused: want 201, got %d: %s", w.Code, w.Body.String())
	}
	id := lm.onlyID(t)
	var sender, replyTo string
	if err := lm.db.QueryRow(`SELECT sender_id, reply_to FROM label_messages WHERE id = ?`, id).Scan(&sender, &replyTo); err != nil {
		t.Fatal(err)
	}
	if sender != lm.senderID || replyTo != "" {
		t.Errorf("sender=%q reply_to=%q, want the account and no address", sender, replyTo)
	}
	if n := countNotifications(t, lm.db, lm.adminID, notifications.AdminLabelMessage, 1); n != 1 {
		t.Errorf("want the bell to ring once, got %d", n)
	}
}

func TestAMessageThatBreaksARuleIsRefused(t *testing.T) {
	lm := newLabelMessages(t, true)
	cases := map[string]map[string]any{
		"no topic":         {"body": "hello"},
		"unknown topic":    {"topic": "complaint", "body": "hello"},
		"empty body":       {"topic": "other", "body": ""},
		"blank body":       {"topic": "other", "body": "  \n\t "},
		"body too long":    {"topic": "other", "body": strings.Repeat("a", 4001)},
		"address no @":     {"topic": "other", "body": "hello", "reply_to": "nobody.example.org"},
		"address two @":    {"topic": "other", "body": "hello", "reply_to": "a@b@example.org"},
		"address no name":  {"topic": "other", "body": "hello", "reply_to": "@example.org"},
		"address no host":  {"topic": "other", "body": "hello", "reply_to": "someone@"},
		"address a space":  {"topic": "other", "body": "hello", "reply_to": "some one@example.org"},
		"address too long": {"topic": "other", "body": "hello", "reply_to": strings.Repeat("a", 250) + "@example.org"},
	}
	for name, body := range cases {
		if w := lm.send(t, "", body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d: %s", name, w.Code, w.Body.String())
		}
	}
	if n := lm.count(t); n != 0 {
		t.Errorf("a refused message stored %d rows", n)
	}
	// The edges are allowed: exactly 4000 characters, and a plain address.
	if w := lm.send(t, "", map[string]any{"topic": "other", "body": strings.Repeat("é", 4000), "reply_to": "a@b"}); w.Code != http.StatusCreated {
		t.Errorf("4000 characters and a bare a@b: want 201, got %d: %s", w.Code, w.Body.String())
	}
}

func TestOnlyABugKeepsThePageAndClientAndTheServerSetsTheVersion(t *testing.T) {
	lm := newLabelMessages(t, true)
	long := strings.Repeat("x", 500)

	if w := lm.send(t, "", map[string]any{
		"topic": "broken", "body": "The map is blank.", "page": "/patches/" + long, "client": long,
		"quilt_version": "v9.9.9-forged",
	}); w.Code != http.StatusCreated {
		t.Fatalf("a bug: want 201, got %d: %s", w.Code, w.Body.String())
	}
	if w := lm.send(t, "", map[string]any{
		"topic": "other", "body": "Not a bug.", "page": "/somewhere", "client": "Mozilla/5.0",
	}); w.Code != http.StatusCreated {
		t.Fatalf("not a bug: want 201, got %d", w.Code)
	}

	rows, err := lm.db.Query(`SELECT topic, page, quilt_version, client FROM label_messages`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Error(err)
		}
	}()
	seen := 0
	for rows.Next() {
		var topic, page, version, client string
		if err := rows.Scan(&topic, &page, &version, &client); err != nil {
			t.Fatal(err)
		}
		seen++
		switch topic {
		case "broken":
			if len([]rune(page)) != 300 || len([]rune(client)) != 300 {
				t.Errorf("page and client should be cut to 300, got %d and %d", len([]rune(page)), len([]rune(client)))
			}
			if version != handler.Version || version == "v9.9.9-forged" {
				t.Errorf("quilt_version = %q, want the server's own %q", version, handler.Version)
			}
		default:
			if page != "" || version != "" || client != "" {
				t.Errorf("topic %s kept page=%q version=%q client=%q", topic, page, version, client)
			}
		}
	}
	if seen != 2 {
		t.Errorf("want 2 rows, saw %d", seen)
	}
}

func TestTheHiddenFieldIsAnsweredLikeAMessageAndStoresNothing(t *testing.T) {
	lm := newLabelMessages(t, true)
	w := lm.send(t, "", map[string]any{"topic": "other", "body": "buy now", "website": "http://spam.example"})
	if w.Code != http.StatusCreated {
		t.Fatalf("want 201 as for a real message, got %d: %s", w.Code, w.Body.String())
	}
	if got := decodeJSON(t, w); got["ok"] != true {
		t.Errorf("answer = %v", got)
	}
	if n := lm.count(t); n != 0 {
		t.Errorf("the honeypot stored %d rows", n)
	}
	if n := countNotifications(t, lm.db, lm.adminID, notifications.AdminLabelMessage, 0); n != 0 {
		t.Errorf("the honeypot rang the bell %d times", n)
	}
}

// Feedback is the quilt's and not the Label's
// (docs/adr/2026-12-09-feedback-belongs-to-the-quilt.md): a quilt nobody
// has written a Label for still takes a message and still rings the bell.
// It used to be a 404 here, which left that quilt with no way in.
func TestFeedbackIsTakenWithoutAPublishedLabel(t *testing.T) {
	lm := newLabelMessages(t, false)
	w := lm.send(t, "", map[string]any{"topic": "other", "body": "hello"})
	if w.Code != http.StatusCreated {
		t.Fatalf("want 201, got %d: %s", w.Code, w.Body.String())
	}
	if n := lm.count(t); n != 1 {
		t.Errorf("stored %d rows, want 1", n)
	}
	if n := countNotifications(t, lm.db, lm.adminID, notifications.AdminLabelMessage, 1); n != 1 {
		t.Errorf("rang the bell %d times, want 1", n)
	}
}

func TestOnlyAnInstanceAdminCanListOrAnswerMessages(t *testing.T) {
	lm := newLabelMessages(t, true)
	if w := lm.send(t, "", map[string]any{"topic": "other", "body": "hello"}); w.Code != http.StatusCreated {
		t.Fatalf("send: %d", w.Code)
	}
	id := lm.onlyID(t)

	for name, tok := range map[string]string{"anonymous": "", "member": lm.memberTok, "the sender": lm.senderTok} {
		if w := lm.list(t, tok, ""); w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
			t.Errorf("%s listing: want 401 or 403, got %d", name, w.Code)
		}
		if w := lm.answer(t, tok, id, map[string]any{"action": "handled"}); w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
			t.Errorf("%s answering: want 401 or 403, got %d", name, w.Code)
		}
	}
	var status string
	if err := lm.db.QueryRow(`SELECT status FROM label_messages WHERE id = ?`, id).Scan(&status); err != nil || status != "pending" {
		t.Errorf("a refused caller changed the message: %q %v", status, err)
	}
}

func TestTheQueueFiltersByStatusAndTopicAndShowsTheSender(t *testing.T) {
	lm := newLabelMessages(t, true)
	lm.send(t, lm.senderTok, map[string]any{"topic": "broken", "body": "map blank", "page": "/map", "client": "Safari"})
	lm.send(t, "", map[string]any{"topic": "account", "body": "locked out", "reply_to": "a@example.org"})
	lm.send(t, "", map[string]any{"topic": "other", "body": "hello there"})

	var accountID string
	if err := lm.db.QueryRow(`SELECT id FROM label_messages WHERE topic = 'account'`).Scan(&accountID); err != nil {
		t.Fatal(err)
	}
	if w := lm.answer(t, lm.adminTok, accountID, map[string]any{"action": "dismiss"}); w.Code != http.StatusOK {
		t.Fatalf("dismiss: %d %s", w.Code, w.Body.String())
	}

	pending := messagesOf(t, lm.list(t, lm.adminTok, ""))
	if len(pending) != 2 {
		t.Fatalf("pending by default: want 2, got %d", len(pending))
	}
	for _, m := range pending {
		if m["status"] != "pending" {
			t.Errorf("default list holds a %v message", m["status"])
		}
	}
	if n := len(messagesOf(t, lm.list(t, lm.adminTok, "?status=all"))); n != 3 {
		t.Errorf("status=all: want 3, got %d", n)
	}
	if n := len(messagesOf(t, lm.list(t, lm.adminTok, "?status=dismissed"))); n != 1 {
		t.Errorf("status=dismissed: want 1, got %d", n)
	}
	if n := len(messagesOf(t, lm.list(t, lm.adminTok, "?status=handled"))); n != 0 {
		t.Errorf("status=handled: want 0, got %d", n)
	}

	broken := messagesOf(t, lm.list(t, lm.adminTok, "?status=all&topic=broken"))
	if len(broken) != 1 {
		t.Fatalf("topic=broken: want 1, got %d", len(broken))
	}
	m := broken[0]
	sender, _ := m["sender"].(map[string]any)
	if sender == nil || sender["id"] != lm.senderID || sender["username"] != "lmsender" {
		t.Errorf("a signed-in message shows its sender, got %v", m["sender"])
	}
	if m["page"] != "/map" || m["client"] != "Safari" || m["quilt_version"] != handler.Version || m["body"] != "map blank" {
		t.Errorf("message = %v", m)
	}

	other := messagesOf(t, lm.list(t, lm.adminTok, "?status=all&topic=account"))
	if len(other) != 1 || other[0]["sender"] != nil || other[0]["reply_to"] != "a@example.org" ||
		other[0]["handled_by_username"] != "lmadmin" {
		t.Errorf("a signed-out message has a null sender and its address, and names who answered: %v", other)
	}

	if w := lm.list(t, lm.adminTok, "?status=bogus"); w.Code != http.StatusBadRequest {
		t.Errorf("bad status: want 400, got %d", w.Code)
	}
	if w := lm.list(t, lm.adminTok, "?topic=bogus"); w.Code != http.StatusBadRequest {
		t.Errorf("bad topic: want 400, got %d", w.Code)
	}
}

func TestHandledTellsASignedInSenderAndDismissTellsNobody(t *testing.T) {
	lm := newLabelMessages(t, true)
	lm.send(t, lm.senderTok, map[string]any{"topic": "other", "body": "first"})
	lm.send(t, lm.senderTok, map[string]any{"topic": "other", "body": "second"})
	lm.send(t, "", map[string]any{"topic": "other", "body": "third, signed out"})

	var ids []string
	rows, err := lm.db.Query(`SELECT id FROM label_messages ORDER BY body`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	first, second, third := ids[0], ids[1], ids[2]

	w := lm.answer(t, lm.adminTok, first, map[string]any{"action": "handled"})
	if w.Code != http.StatusOK {
		t.Fatalf("handled: %d %s", w.Code, w.Body.String())
	}
	got := decodeJSON(t, w)
	if got["status"] != "handled" || got["handled_by_username"] != "lmadmin" || got["id"] != first {
		t.Errorf("updated message = %v", got)
	}
	var title, body string
	if err := lm.db.QueryRow(`SELECT title, body FROM notifications WHERE user_id = ? AND type = 'report.resolved'`, lm.senderID).
		Scan(&title, &body); err != nil {
		t.Fatalf("the sender should have been told: %v", err)
	}
	if title != "Message read" || body != "The people who run this quilt read your message and marked it handled." {
		t.Errorf("sender's notification = %q / %q", title, body)
	}

	if w := lm.answer(t, lm.adminTok, second, map[string]any{"action": "dismiss"}); w.Code != http.StatusOK {
		t.Fatalf("dismiss: %d", w.Code)
	}
	if w := lm.answer(t, lm.adminTok, third, map[string]any{"action": "handled"}); w.Code != http.StatusOK {
		t.Fatalf("handled, signed out: %d", w.Code)
	}
	var told int
	if err := lm.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE type = 'report.resolved'`).Scan(&told); err != nil {
		t.Fatal(err)
	}
	if told != 1 {
		t.Errorf("only the handled signed-in message tells anybody: want 1 notification, got %d", told)
	}
}

func TestASecondAnswerIsRefusedAndABadAnswerIsRefused(t *testing.T) {
	lm := newLabelMessages(t, true)
	lm.send(t, "", map[string]any{"topic": "other", "body": "hello"})
	id := lm.onlyID(t)

	if w := lm.answer(t, lm.adminTok, id, map[string]any{"action": "resolve"}); w.Code != http.StatusBadRequest {
		t.Errorf("unknown action: want 400, got %d", w.Code)
	}
	if w := lm.answer(t, lm.adminTok, "no-such-message", map[string]any{"action": "handled"}); w.Code != http.StatusNotFound {
		t.Errorf("unknown id: want 404, got %d", w.Code)
	}
	if w := lm.answer(t, lm.adminTok, id, map[string]any{"action": "dismiss"}); w.Code != http.StatusOK {
		t.Fatalf("first answer: %d", w.Code)
	}
	w := lm.answer(t, lm.adminTok, id, map[string]any{"action": "handled"})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "this message has already been answered") {
		t.Errorf("second answer: want 400 already answered, got %d: %s", w.Code, w.Body.String())
	}
	var status string
	if err := lm.db.QueryRow(`SELECT status FROM label_messages WHERE id = ?`, id).Scan(&status); err != nil || status != "dismissed" {
		t.Errorf("the first answer should stand: %q %v", status, err)
	}
}

func TestTheAuditLineForAnAnswerHoldsNoTextOrAddress(t *testing.T) {
	lm := newLabelMessages(t, true)
	lm.send(t, "", map[string]any{"topic": "broken", "body": "a very private sentence", "reply_to": "private@example.org"})
	id := lm.onlyID(t)
	if w := lm.answer(t, lm.adminTok, id, map[string]any{"action": "handled"}); w.Code != http.StatusOK {
		t.Fatalf("handled: %d", w.Code)
	}
	var action, entityType, entityID, meta string
	if err := lm.db.QueryRow(`SELECT action, entity_type, entity_id, metadata FROM audit_log WHERE action LIKE 'label_message.%'`).
		Scan(&action, &entityType, &entityID, &meta); err != nil {
		t.Fatalf("audit line: %v", err)
	}
	if action != "label_message.handled" || entityType != "label_message" || entityID != id {
		t.Errorf("audit = %q %q %q", action, entityType, entityID)
	}
	if !strings.Contains(meta, "broken") {
		t.Errorf("the audit metadata should name the topic, got %s", meta)
	}
	for _, leak := range []string{"private sentence", "private@example.org"} {
		if strings.Contains(meta, leak) {
			t.Errorf("audit metadata carries %q: %s", leak, meta)
		}
	}

	lm.send(t, "", map[string]any{"topic": "other", "body": "another"})
	var other string
	if err := lm.db.QueryRow(`SELECT id FROM label_messages WHERE status = 'pending'`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	if w := lm.answer(t, lm.adminTok, other, map[string]any{"action": "dismiss"}); w.Code != http.StatusOK {
		t.Fatalf("dismiss: %d", w.Code)
	}
	var n int
	if err := lm.db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'label_message.dismiss'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("dismiss should write label_message.dismiss: %d %v", n, err)
	}
}

func TestThePendingCountForReportsAlsoCountsPendingMessages(t *testing.T) {
	lm := newLabelMessages(t, true)
	reports := func() (int, string) {
		_, p := getOverview(t, lm.db, testConfig(), lm.adminTok)
		for _, q := range p.Inbox {
			if q.Queue == "reports" {
				return q.Count, q.OldestAt
			}
		}
		t.Fatal("no reports queue in the overview")
		return 0, ""
	}
	if n, _ := reports(); n != 0 {
		t.Fatalf("fresh quilt: want 0, got %d", n)
	}
	lm.send(t, "", map[string]any{"topic": "other", "body": "one"})
	lm.send(t, "", map[string]any{"topic": "other", "body": "two"})
	n, oldest := reports()
	if n != 2 || oldest == "" {
		t.Errorf("two pending messages: want count 2 and an oldest date, got %d %q", n, oldest)
	}
	id := ""
	if err := lm.db.QueryRow(`SELECT id FROM label_messages LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	lm.answer(t, lm.adminTok, id, map[string]any{"action": "dismiss"})
	if n, _ := reports(); n != 1 {
		t.Errorf("an answered message leaves the count: want 1, got %d", n)
	}
}
