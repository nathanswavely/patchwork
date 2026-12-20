package handler

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// clientIP extracts the client IP address from the request. See
// middleware.ClientIP for the trust model around X-Forwarded-For.
func clientIP(r *http.Request) string {
	return middleware.ClientIP(r)
}

// GenerateInviteLink handles POST /api/v1/auth/invite-link (admin-only).
func GenerateInviteLink(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		var req struct {
			MaxUses      int `json:"max_uses"`
			ExpiresInHrs int `json:"expires_in_hours"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			// Body is optional; defaults are fine.
		}

		if err := middleware.CheckInviteGenerationRate(user.ID); err != nil {
			w.Header().Set("Retry-After", "180")
			http.Error(w, `{"error":"rate limit exceeded"}`, http.StatusTooManyRequests)
			return
		}

		maxUses := req.MaxUses
		if maxUses <= 0 {
			maxUses = 1
		}

		var expiresAt *time.Time
		if req.ExpiresInHrs > 0 {
			t := time.Now().Add(time.Duration(req.ExpiresInHrs) * time.Hour)
			expiresAt = &t
		}

		rawToken, err := auth.GenerateInviteLink(db, user.ID, maxUses, expiresAt)
		if err != nil {
			http.Error(w, `{"error":"failed to generate invite link"}`, http.StatusInternalServerError)
			return
		}

		auth.LogAuditEvent(db, user.ID, "invite.generate", "invite_link", "", "{}", clientIP(r))

		// Must match the SPA route (/invite/:token in web/src/lib/appRoutes.js).
		url := "https://" + cfg.Instance.Domain + "/invite/" + rawToken

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{
			"token": rawToken,
			"url":   url,
		}); err != nil {
			log.Printf("auth: writing invite link: %v", err)
		}
	}
}

// ValidateInviteLink handles GET /api/v1/auth/invite/{token}/validate.
// Lets the invite landing page distinguish a live invite from an expired or
// used-up one before the visitor fills in the signup form. Returns no
// invite metadata beyond validity.
func ValidateInviteLink(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rawToken := r.PathValue("token")
		if rawToken == "" {
			http.Error(w, `{"error":"token required"}`, http.StatusBadRequest)
			return
		}

		if err := auth.ValidateInviteLink(db, rawToken); err != nil {
			http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusNotFound)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]bool{"valid": true}); err != nil {
			log.Printf("auth: writing invite validity: %v", err)
		}
	}
}

// RedeemInviteLink handles POST /api/v1/auth/invite with
// {token, username, email} body.
//
// Where SMTP is configured the email is required, and that is the whole point
// (docs/adr/071): an invite used to hand out an account whose only way back in
// was a passkey the next screen let you skip, so skipping it left an account
// nobody — not even an instance admin — could ever sign into again. With mail
// available, the address is the floor and the passkey is the fast path on top
// of it. Without mail there is nothing to send, so the floor is recovery codes
// and the invite page collects no address it could not use.
func RedeemInviteLink(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Token       string `json:"token"`
			Username    string `json:"username"`
			DisplayName string `json:"display_name"`
			Email       string `json:"email"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.Token == "" || req.Username == "" {
			http.Error(w, `{"error":"token and username are required"}`, http.StatusBadRequest)
			return
		}

		// Normalized even when optional, so the stored form always matches
		// what the person will later type into the sign-in box.
		var email string
		if strings.TrimSpace(req.Email) != "" {
			normalized, err := auth.NormalizeEmail(req.Email)
			if err != nil {
				http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusBadRequest)
				return
			}
			email = normalized
		} else if cfg.SMTP.Configured() {
			http.Error(w, `{"error":"email is required so you can sign in again later"}`, http.StatusBadRequest)
			return
		}

		user, err := auth.RedeemInviteLink(db, req.Token, req.Username, req.DisplayName, email)
		if err != nil {
			http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}

		ip := clientIP(r)

		// A new account starts by following the home patch, where the quilt
		// names one (docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md).
		followHomePatch(db, user.ID, ip)

		// Create session.
		token, err := auth.CreateSession(db, user.ID, ip, r.UserAgent())
		if err != nil {
			http.Error(w, `{"error":"failed to create session"}`, http.StatusInternalServerError)
			return
		}

		auth.SetSessionCookie(w, token)
		auth.LogAuditEvent(db, user.ID, "invite.redeem", "user", user.ID, "{}", ip)
		auth.LogAuditEvent(db, user.ID, "user.create", "user", user.ID, "{}", ip)

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(user); err != nil {
			log.Printf("auth: writing user: %v", err)
		}
	}
}
