package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/handler"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// A suspended account signs in to one page
// (docs/adr/2026-12-12-a-suspended-account-signs-in-to-one-page.md).

func (lm *labelMessages) suspendSender(t *testing.T) {
	t.Helper()
	if _, err := lm.db.Exec(`UPDATE users SET suspended_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, lm.senderID); err != nil {
		t.Fatal(err)
	}
}

func (lm *labelMessages) suspensionMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/users/me/suspension", middleware.AuthRequired(lm.db, handler.MySuspension(lm.db)))
	mux.HandleFunc("POST /api/v1/users/me/suspension/appeal", middleware.AuthRequired(lm.db, handler.AppealSuspension(lm.db)))
	mux.HandleFunc("GET /api/v1/users/me/blocked", middleware.AuthRequired(lm.db, handler.ListMyBlockedPeople(lm.db)))
	return mux
}

func (lm *labelMessages) do(t *testing.T, method, path, token string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	var b any
	if body != nil {
		b = body
	}
	r := authedRequest(method, path, b, token)
	w := httptest.NewRecorder()
	lm.suspensionMux().ServeHTTP(w, r)
	return w
}

func TestASuspendedAccountAppealsOnceAtATime(t *testing.T) {
	lm := newLabelMessages(t, false)

	// Not suspended: nothing to appeal, and the page reads two nulls.
	if w := lm.do(t, "POST", "/api/v1/users/me/suspension/appeal", lm.senderTok, map[string]any{"body": "please"}); w.Code != http.StatusForbidden {
		t.Fatalf("appeal from an account in good standing: %d %s, want 403", w.Code, w.Body)
	}
	if got := decodeJSON(t, lm.do(t, "GET", "/api/v1/users/me/suspension", lm.senderTok, nil)); got["suspended_at"] != nil || got["appeal"] != nil {
		t.Fatalf("an account in good standing reads %v, want two nulls", got)
	}

	lm.suspendSender(t)

	if w := lm.do(t, "POST", "/api/v1/users/me/suspension/appeal", lm.senderTok, map[string]any{"body": "  "}); w.Code != http.StatusBadRequest {
		t.Errorf("an empty appeal: %d, want 400", w.Code)
	}
	w := lm.do(t, "POST", "/api/v1/users/me/suspension/appeal", lm.senderTok, map[string]any{"body": "I think this was a mistake."})
	if w.Code != http.StatusCreated {
		t.Fatalf("appeal: %d %s, want 201", w.Code, w.Body)
	}
	if w := lm.do(t, "POST", "/api/v1/users/me/suspension/appeal", lm.senderTok, map[string]any{"body": "again"}); w.Code != http.StatusConflict {
		t.Errorf("a second appeal while the first waits: %d, want 409", w.Code)
	}

	// The stewards see it in their queue, marked as an appeal, from the account.
	msgs := messagesOf(t, lm.list(t, lm.adminTok, ""))
	if len(msgs) != 1 || msgs[0]["appeal"] != true || msgs[0]["topic"] != "account" || msgs[0]["sender"] == nil {
		t.Fatalf("queue holds %v, want one appeal on topic account from the sender", msgs)
	}

	// Their reply lands on the page, and then the person may appeal again.
	if w := lm.answer(t, lm.adminTok, msgs[0]["id"].(string), map[string]any{"action": "handled", "reply": "We looked again; it stands for now."}); w.Code != http.StatusOK {
		t.Fatalf("answer: %d %s", w.Code, w.Body)
	}
	got := decodeJSON(t, lm.do(t, "GET", "/api/v1/users/me/suspension", lm.senderTok, nil))
	appeal, _ := got["appeal"].(map[string]any)
	if got["suspended_at"] == nil || appeal == nil || appeal["status"] != "handled" || appeal["reply"] != "We looked again; it stands for now." {
		t.Fatalf("page reads %v, want the suspension and the answered appeal with its reply", got)
	}
	if w := lm.do(t, "POST", "/api/v1/users/me/suspension/appeal", lm.senderTok, map[string]any{"body": "One more thing."}); w.Code != http.StatusCreated {
		t.Errorf("appeal after an answer: %d, want 201", w.Code)
	}
}

// Anything outside the page is refused to a suspended session, reads
// included, and says why so the app can show the page.
func TestASuspendedSessionIsRefusedOffItsPage(t *testing.T) {
	lm := newLabelMessages(t, false)
	lm.suspendSender(t)
	w := lm.do(t, "GET", "/api/v1/users/me/blocked", lm.senderTok, nil)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"suspended":true`) {
		t.Fatalf("a suspended read off the page: %d %s, want 403 saying suspended", w.Code, w.Body)
	}
	if w := lm.do(t, "GET", "/api/v1/users/me/blocked", lm.memberTok, nil); w.Code != http.StatusOK {
		t.Fatalf("the same read in good standing: %d, want 200", w.Code)
	}
}

// An AuthOptional read hands a suspended session what it hands a visitor.
func TestASuspendedSessionReadsAsSignedOut(t *testing.T) {
	lm := newLabelMessages(t, false)
	lm.suspendSender(t)
	var seen bool
	h := middleware.AuthOptional(lm.db, func(w http.ResponseWriter, r *http.Request) {
		seen = middleware.UserFromContext(r.Context()) != nil
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/nodes/{slug}", h)
	mux.ServeHTTP(httptest.NewRecorder(), authedRequest("GET", "/api/v1/nodes/x", nil, lm.senderTok))
	if seen {
		t.Fatal("AuthOptional handed a suspended session to the handler as signed in")
	}
}
