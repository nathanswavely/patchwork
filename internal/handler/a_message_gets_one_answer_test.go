package handler_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// A message gets one answer (docs/adr/2026-12-08-a-message-gets-one-answer.md):
// marking a signed-in sender's message handled may carry a reply, which
// reaches them in place of "Message read" and can reach their mailbox. There
// is no thread, and nothing else about the queue changes.

func TestAReplyReachesTheSenderInPlaceOfMessageRead(t *testing.T) {
	lm := newLabelMessages(t, true)
	lm.send(t, lm.senderTok, map[string]any{"topic": "other", "body": "can the feed field take RSS?"})
	id := lm.onlyID(t)

	w := lm.answer(t, lm.adminTok, id, map[string]any{
		"action": "handled",
		"reply":  "  Not as a calendar, but it will follow a feed to its site now.  ",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("handled with a reply: %d %s", w.Code, w.Body.String())
	}
	got := decodeJSON(t, w)
	if got["status"] != "handled" || got["reply"] != "Not as a calendar, but it will follow a feed to its site now." {
		t.Errorf("answered message = %v", got)
	}

	if n := countNotifications(t, lm.db, lm.senderID, notifications.LabelReply, 1); n != 1 {
		t.Fatalf("reply notifications: got %d, want 1", n)
	}
	var title, body, link string
	if err := lm.db.QueryRow(`SELECT title, body, link FROM notifications WHERE user_id = ? AND type = ?`,
		lm.senderID, string(notifications.LabelReply)).Scan(&title, &body, &link); err != nil {
		t.Fatal(err)
	}
	if title != "The people who run this quilt replied to your message" ||
		body != "Not as a calendar, but it will follow a feed to its site now." || link != "/label" {
		t.Errorf("reply notification = %q / %q / %q", title, body, link)
	}
	// The reply replaces the bare "Message read", never comes beside it.
	if n := countNotifications(t, lm.db, lm.senderID, "report.resolved", 0); n != 0 {
		t.Errorf("a replied message also sent Message read: %d", n)
	}

	// The queue shows what was said, under Handled.
	msgs := messagesOf(t, lm.list(t, lm.adminTok, "?status=handled"))
	if len(msgs) != 1 || msgs[0]["reply"] != "Not as a calendar, but it will follow a feed to its site now." {
		t.Errorf("handled list = %v", msgs)
	}
}

// The reply can reach a mailbox, which the old in-app-only line never could.
func TestAReplyIsHighPriority(t *testing.T) {
	if !notifications.DefaultEnabled(notifications.LabelReply, "email") {
		t.Error("a reply should default on for email, like an approval")
	}
}

// Handled with nothing to say is exactly what it was.
func TestHandledWithoutAReplyStillSaysMessageRead(t *testing.T) {
	lm := newLabelMessages(t, true)
	lm.send(t, lm.senderTok, map[string]any{"topic": "other", "body": "hello"})
	id := lm.onlyID(t)
	if w := lm.answer(t, lm.adminTok, id, map[string]any{"action": "handled", "reply": "   "}); w.Code != http.StatusOK {
		t.Fatalf("handled: %d %s", w.Code, w.Body.String())
	}
	if n := countNotifications(t, lm.db, lm.senderID, "report.resolved", 1); n != 1 {
		t.Errorf("Message read: got %d, want 1", n)
	}
	if n := countNotifications(t, lm.db, lm.senderID, notifications.LabelReply, 0); n != 0 {
		t.Errorf("a blank reply sent a reply: %d", n)
	}
	var reply string
	if err := lm.db.QueryRow(`SELECT reply FROM label_messages WHERE id = ?`, id).Scan(&reply); err != nil {
		t.Fatal(err)
	}
	if reply != "" {
		t.Errorf("stored reply = %q, want empty", reply)
	}
}

// A reply goes with handled, to an account, at a length a message has. Each
// refusal leaves the message waiting.
func TestAReplyIsRefusedWhereThereIsNobodyToReceiveIt(t *testing.T) {
	lm := newLabelMessages(t, true)
	lm.send(t, lm.senderTok, map[string]any{"topic": "other", "body": "signed in"})
	signedIn := lm.onlyID(t)
	lm.send(t, "", map[string]any{"topic": "other", "body": "signed out", "reply_to": "someone@example.org"})
	var signedOut string
	if err := lm.db.QueryRow(`SELECT id FROM label_messages WHERE sender_id IS NULL`).Scan(&signedOut); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		id   string
		body map[string]any
		want string
	}{
		{"with dismiss", signedIn, map[string]any{"action": "dismiss", "reply": "no"},
			"a reply goes with handled"},
		{"to a signed-out sender", signedOut, map[string]any{"action": "handled", "reply": "hi"},
			"there is nobody to reply to here"},
		{"too long", signedIn, map[string]any{"action": "handled", "reply": strings.Repeat("a", 4001)},
			"reply must be 4000 characters or fewer"},
	}
	for _, c := range cases {
		w := lm.answer(t, lm.adminTok, c.id, c.body)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s: want 400 %q, got %d %s", c.name, c.want, w.Code, w.Body.String())
		}
	}
	var waiting int
	if err := lm.db.QueryRow(`SELECT COUNT(*) FROM label_messages WHERE status = 'pending'`).Scan(&waiting); err != nil {
		t.Fatal(err)
	}
	if waiting != 2 {
		t.Errorf("a refused reply settled a message: %d still waiting, want 2", waiting)
	}

	// A sender whose account is gone has nobody left to receive it either.
	if _, err := lm.db.Exec(`UPDATE users SET deleted_at = '2026-12-08T00:00:00Z' WHERE id = ?`, lm.senderID); err != nil {
		t.Fatal(err)
	}
	w := lm.answer(t, lm.adminTok, signedIn, map[string]any{"action": "handled", "reply": "hello?"})
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "there is nobody to reply to here") {
		t.Errorf("deleted sender: want 400, got %d %s", w.Code, w.Body.String())
	}
}

// The audit line says a reply went, and never what it said.
func TestTheAuditLineSaysAReplyWentButNotWhatItSaid(t *testing.T) {
	lm := newLabelMessages(t, true)
	lm.send(t, lm.senderTok, map[string]any{"topic": "account", "body": "help"})
	id := lm.onlyID(t)
	if w := lm.answer(t, lm.adminTok, id, map[string]any{"action": "handled", "reply": "a private answer"}); w.Code != http.StatusOK {
		t.Fatalf("handled: %d", w.Code)
	}
	var meta string
	if err := lm.db.QueryRow(`SELECT metadata FROM audit_log WHERE action = 'label_message.handled'`).Scan(&meta); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(meta, `"replied":true`) || strings.Contains(meta, "private answer") {
		t.Errorf("audit metadata = %s", meta)
	}
}
