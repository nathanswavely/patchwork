package handler_test

import (
	"net/http"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
)

// Fixes from review of the Label's message form
// (docs/adr/2026-12-02-the-label-takes-a-message.md).

// The form is open to anyone, so the queue is as long as a sender makes it,
// and it pages like every other list rather than answering with all of it.
func TestTheMessageQueuePagesNewestFirst(t *testing.T) {
	lm := newLabelMessages(t, true)
	var ids []string
	for i := 0; i < 25; i++ {
		id := auth.NewUUIDv7()
		ids = append(ids, id)
		if _, err := lm.db.Exec(`INSERT INTO label_messages (id, topic, body) VALUES (?, 'other', ?)`, id, "message "+itoaT(i)); err != nil {
			t.Fatal(err)
		}
	}

	first := lm.list(t, lm.adminTok, "?status=all")
	page1 := messagesOf(t, first)
	cursor, _ := decodeJSON(t, lm.list(t, lm.adminTok, "?status=all"))["next_cursor"].(string)
	if len(page1) != 20 || cursor == "" {
		t.Fatalf("first page: %d messages, cursor %q; want 20 and a cursor", len(page1), cursor)
	}
	// Newest first means the largest id: UUIDv7 sorts by time to the
	// millisecond, and these were all made within a few of them.
	newest := ids[0]
	for _, id := range ids {
		if id > newest {
			newest = id
		}
	}
	if page1[0]["id"] != newest {
		t.Errorf("first page starts at %v, want the largest id %s", page1[0]["id"], newest)
	}

	second := lm.list(t, lm.adminTok, "?status=all&after="+cursor)
	page2 := messagesOf(t, second)
	if len(page2) != 5 {
		t.Fatalf("second page: %d messages, want the remaining 5", len(page2))
	}
	if next, _ := decodeJSON(t, lm.list(t, lm.adminTok, "?status=all&after="+cursor))["next_cursor"].(string); next != "" {
		t.Errorf("last page still offers a cursor: %q", next)
	}
	seen := map[any]bool{}
	for _, m := range append(page1, page2...) {
		if seen[m["id"]] {
			t.Errorf("message %v appears on both pages", m["id"])
		}
		seen[m["id"]] = true
	}
}

// An admin who answered a message and later deleted their account is not
// named by their retired handle (docs/adr/086).
func TestAMessageAnsweredByADeletedAdminNamesNobody(t *testing.T) {
	lm := newLabelMessages(t, true)
	if w := lm.send(t, "", map[string]any{"topic": "other", "body": "hello"}); w.Code != http.StatusCreated {
		t.Fatalf("send: %d %s", w.Code, w.Body.String())
	}
	id := lm.onlyID(t)
	if w := lm.answer(t, lm.adminTok, id, map[string]any{"action": "handled"}); w.Code != http.StatusOK {
		t.Fatalf("answer: %d %s", w.Code, w.Body.String())
	}
	// A tombstone, as account deletion leaves one: the row stays, deleted_at
	// is set, the username is kept so it cannot be registered again.
	if _, err := lm.db.Exec(`UPDATE users SET deleted_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, lm.adminID); err != nil {
		t.Fatal(err)
	}
	_, otherAdminTok := createTestUser(t, lm.db, "lmadmin2", "admin")
	msgs := messagesOf(t, lm.list(t, otherAdminTok, "?status=handled"))
	if len(msgs) != 1 {
		t.Fatalf("want the one handled message, got %d", len(msgs))
	}
	if got := msgs[0]["handled_by_username"]; got != "" {
		t.Errorf("handled_by_username for a deleted admin: %q, want blank", got)
	}
}

// An address a mailto: link would read as parameters or extra recipients is
// refused: the queue links it, and a hidden bcc would ride along.
func TestAReplyToAddressCarryingMailtoParametersIsRefused(t *testing.T) {
	lm := newLabelMessages(t, true)
	for _, addr := range []string{"a@b.org?bcc=x%40evil.org", "a@b.org&body=hi", "a,b@c.org", "a@b.org;c@d.org"} {
		w := lm.send(t, "", map[string]any{"topic": "other", "body": "hello", "reply_to": addr})
		if w.Code != http.StatusBadRequest {
			t.Errorf("reply_to %q: want 400, got %d", addr, w.Code)
		}
	}
	if w := lm.send(t, "", map[string]any{"topic": "other", "body": "hello", "reply_to": "a.b+tag@example.co.uk"}); w.Code != http.StatusCreated {
		t.Errorf("an ordinary address with a plus tag: want 201, got %d: %s", w.Code, w.Body.String())
	}
}

// The privacy policy says a bug report keeps the page, the site's version and
// the browser; the sender's own export carries all three.
func TestTheSendersExportCarriesWhatABugReportKept(t *testing.T) {
	lm := newLabelMessages(t, true)
	if w := lm.send(t, lm.senderTok, map[string]any{
		"topic": "broken", "body": "the map is blank", "page": "/map", "client": "TestBrowser/1.0",
	}); w.Code != http.StatusCreated {
		t.Fatalf("send: %d %s", w.Code, w.Body.String())
	}
	w := requestExport(t, lm.db, lm.senderTok)
	if w.Code != http.StatusOK {
		t.Fatalf("export: %d %s", w.Code, w.Body.String())
	}
	sent := exportSection(t, decodeJSON(t, w), "label_messages_sent")
	if len(sent) != 1 {
		t.Fatalf("want one sent message in the export, got %d", len(sent))
	}
	m := sent[0].(map[string]interface{})
	if m["page"] != "/map" || m["client"] != "TestBrowser/1.0" {
		t.Errorf("export row: page %v client %v; want /map and TestBrowser/1.0", m["page"], m["client"])
	}
	if _, ok := m["quilt_version"]; !ok {
		t.Error("export row has no quilt_version")
	}
}
