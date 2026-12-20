package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// A suspended account signs in to one page
// (docs/adr/2026-12-12-a-suspended-account-signs-in-to-one-page.md). The
// page says the account is suspended and since when, and offers four things:
// download your data, ask the people who run the quilt to look again, delete
// the account, sign out. middleware.SuspendedMayReach is the list of routes
// that page uses; these two are the ones that exist only for it.
//
// The appeal is a message in the feedback queue (docs/adr/2026-12-02-the-
// label-takes-a-message.md) marked `appeal`, so the stewards answer it where
// they answer everything else, and a reply they write lands on this page.

// suspensionAppealView is the person's own latest appeal, as their page shows it.
type suspensionAppealView struct {
	Status    string `json:"status"`
	Body      string `json:"body"`
	Reply     string `json:"reply"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// latestAppeal reads the person's newest appeal made during this suspension.
// One made during an earlier suspension is about a different decision.
func latestAppeal(q interface {
	QueryRow(string, ...any) *sql.Row
}, userID, since string) (*suspensionAppealView, error) {
	var a suspensionAppealView
	err := q.QueryRow(
		`SELECT status, body, reply, created_at, updated_at FROM label_messages
		 WHERE sender_id = ? AND appeal = 1 AND created_at >= ?
		 ORDER BY id DESC LIMIT 1`, userID, since,
	).Scan(&a.Status, &a.Body, &a.Reply, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// MySuspension handles GET /api/v1/users/me/suspension. It answers for any
// signed-in person; one who is not suspended reads two nulls.
func MySuspension(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		out := map[string]any{"suspended_at": nil, "appeal": nil}
		if user.SuspendedAt != nil {
			out["suspended_at"] = *user.SuspendedAt
			appeal, err := latestAppeal(db, user.ID, *user.SuspendedAt)
			if err != nil {
				http.Error(w, `{"error":"failed to read the suspension"}`, http.StatusInternalServerError)
				return
			}
			if appeal != nil {
				out["appeal"] = appeal
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(out); err != nil {
			log.Printf("suspension: write answer: %v", err)
		}
	}
}

// AppealSuspension handles POST /api/v1/users/me/suspension/appeal. Only a
// suspended account appeals, and it has one appeal open at a time: a second
// while the first waits would only lengthen the queue it is waiting in.
func AppealSuspension(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		if user.SuspendedAt == nil {
			http.Error(w, `{"error":"this account is not suspended"}`, http.StatusForbidden)
			return
		}

		var req struct {
			Body string `json:"body"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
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

		// Check-then-insert runs inside a single BEGIN IMMEDIATE transaction
		// so concurrent appeals cannot slip past the one-pending-appeal cap.
		tx, err := db.Begin()
		if err != nil {
			http.Error(w, `{"error":"failed to send the appeal"}`, http.StatusInternalServerError)
			return
		}
		defer func() { _ = tx.Rollback() }()

		prior, err := latestAppeal(tx, user.ID, *user.SuspendedAt)
		if err != nil {
			http.Error(w, `{"error":"failed to send the appeal"}`, http.StatusInternalServerError)
			return
		}
		if prior != nil && prior.Status == "pending" {
			http.Error(w, `{"error":"your appeal is already waiting for an answer"}`, http.StatusConflict)
			return
		}
		if err := middleware.CheckSuspensionAppealRate(user.ID); err != nil {
			http.Error(w, `{"error":"rate limit exceeded"}`, http.StatusTooManyRequests)
			return
		}

		id := auth.NewUUIDv7()
		if _, err := tx.Exec(
			`INSERT INTO label_messages (id, sender_id, topic, body, appeal) VALUES (?, ?, 'account', ?, 1)`,
			id, user.ID, body,
		); err != nil {
			http.Error(w, `{"error":"failed to send the appeal"}`, http.StatusInternalServerError)
			return
		}
		appeal, err := latestAppeal(tx, user.ID, *user.SuspendedAt)
		if err != nil || appeal == nil {
			http.Error(w, `{"error":"failed to read the appeal"}`, http.StatusInternalServerError)
			return
		}
		if err := tx.Commit(); err != nil {
			http.Error(w, `{"error":"failed to send the appeal"}`, http.StatusInternalServerError)
			return
		}

		notify(notifications.Event{
			Type:     notifications.AdminLabelMessage,
			EntityID: id,
			Title:    "Someone wrote to the people who run this quilt",
			Body:     labelMessageAppealWords,
			Link:     weblink.AdminReportMessages(),
		})

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if err := json.NewEncoder(w).Encode(appeal); err != nil {
			log.Printf("suspension: write appeal: %v", err)
		}
	}
}
