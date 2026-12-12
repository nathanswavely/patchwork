package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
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

		// Must match the SPA route (/invite/:token in App.svelte).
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

// magicLinkURL builds the sign-in link — both the one emailed and the one
// printed to the server log when SMTP is not configured. It points at the
// SPA's link page (weblink.SignInLink), which spends nothing on load and asks
// the server by POST whether this browser is the one that asked
// (docs/adr/2026-09-28-a-link-knows-where-it-was-asked-for.md). With
// instance.domain set it must be clickable from outside the box
// (DEPLOYMENT.md tells deployers to grep the log for it), so it uses https on
// the public domain like the other outward-facing URLs. Only a domainless
// config (local dev) falls back to localhost.
func magicLinkURL(domain, port, token string) string {
	if domain != "" {
		return weblink.Absolute(domain, weblink.SignInLink(token))
	}
	if port == "" {
		port = "8080"
	}
	return fmt.Sprintf("http://localhost:%s%s", port, weblink.SignInLink(token))
}

// signInRequestCookie holds the nonce that binds a sign-in link to the
// browser that asked for it. Scoped to the two routes that read it and alive
// as long as a link is, so it outlives nothing it could vouch for.
const signInRequestCookie = "patchwork_signin_request"

const signInRequestCookiePath = "/api/v1/auth/magic-link"

// signInRequestNonce returns the nonce this browser already holds, or mints
// one and sets it. Reusing a live cookie is what lets a person who asks twice
// open either link here and be signed in.
func signInRequestNonce(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(signInRequestCookie); err == nil && len(c.Value) >= 32 && len(c.Value) <= 128 {
		return c.Value
	}
	nonce, err := auth.NewRequesterNonce()
	if err != nil {
		// No binding is the safe failure: the link still works, by code
		// or by the "sign in on this device" button.
		return ""
	}
	http.SetCookie(w, &http.Cookie{
		Name:     signInRequestCookie,
		Value:    nonce,
		Path:     signInRequestCookiePath,
		MaxAge:   15 * 60,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
	return nonce
}

// RequestMagicLink handles POST /api/v1/auth/magic-link.
func RequestMagicLink(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Email string `json:"email"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			// Always return 200 to not leak info.
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok"}); err != nil {
				log.Printf("auth: writing status: %v", err)
			}
			return
		}

		// An absent address is not a malformed one: nothing was typed, so
		// there is nothing to correct and nothing to say. Checked before
		// NormalizeEmail, which folds "" and "not an address" into the same
		// error, and these two want different answers.
		if strings.TrimSpace(req.Email) == "" {
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok"}); err != nil {
				log.Printf("auth: writing status: %v", err)
			}
			return
		}

		// Canonicalize before anything keys off the address: the rate-limit
		// bucket as much as the row it will eventually match. Left raw,
		// "Bob@Example.com" and "bob@example.com" are separate buckets, so
		// the per-email limit is only ever one capitalization deep.
		//
		// A malformed address is the one thing this endpoint can say out
		// loud. The blanket 200 elsewhere exists to keep "does this person
		// have an account" unanswerable; whether a string parses as an
		// address is a property of what was typed, so refusing it reveals
		// nothing about the instance. Answering 200 here would be worse
		// than useless — it tells someone who fat-fingered their address to
		// go and wait for mail that was never going to arrive.
		email, err := auth.NormalizeEmail(req.Email)
		if err != nil {
			http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}

		ip := clientIP(r)

		// Bind the link to this browser. Set before the throttle, so the
		// response looks the same whether or not anything was issued.
		requesterHash := auth.RequesterHash(signInRequestNonce(w, r))

		// Rate limit. The client still gets the blanket 200 — whether an
		// address has an account must stay unanswerable — but the log must
		// say what happened, because without SMTP the log *is* the delivery
		// channel. Silent here, a throttled request is indistinguishable
		// from a sent one: no new link appears, the person reuses the last
		// one, and "magic link already used" is the only symptom (#222).
		if err := middleware.CheckMagicLinkRate(email, ip); err != nil {
			log.Printf("magic link: request for %s throttled (%v); nothing was issued", email, err)
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok"}); err != nil {
				log.Printf("auth: writing status: %v", err)
			}
			return
		}

		if cfg.SMTP.Configured() {
			// Best-effort send. The response never exposes errors, but the log
			// must — a broken SMTP config is otherwise invisible to operators.
			linkFor := func(token string) string {
				return magicLinkURL(cfg.Instance.Domain, cfg.Server.Port, token)
			}
			if err := auth.GenerateMagicLink(db, email, requesterHash, cfg.SMTP, linkFor); err != nil {
				log.Printf("magic link: send to %s failed: %v", email, err)
			}
		} else {
			// No SMTP — generate the link and print it to the server log,
			// with the code under it. Same reason the throttle notice is
			// logged at all (#222): without SMTP the log *is* the delivery
			// channel, so a client that signs in by code has nowhere else to
			// read one.
			token, code, err := auth.GenerateMagicLinkLocal(db, email, requesterHash)
			if err == nil {
				link := magicLinkURL(cfg.Instance.Domain, cfg.Server.Port, token)
				log.Printf("\n\033[1;36m✉  Magic link for %s:\033[0m\n   \033[4m%s\033[0m\n   \033[1mcode: %s\033[0m\n", email, link, code)
			} else {
				log.Printf("magic link: generate for %s failed: %v", email, err)
			}
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok"}); err != nil {
			log.Printf("auth: writing status: %v", err)
		}
	}
}

// MagicLinkRedirect handles GET /api/v1/auth/verify/{token} and its
// /auth/verify/{token} alias: the URLs sign-in mail carried before the link
// pointed at its own page. A GET never spends a link
// (docs/adr/2026-09-28-a-link-knows-where-it-was-asked-for.md), because mail
// scanners fetch links before a person sees them; it sends the browser to the
// page that decides. API clients post to /api/v1/auth/magic-link/open.
func MagicLinkRedirect() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rawToken := r.PathValue("token")
		if rawToken == "" {
			http.Error(w, `{"error":"token required"}`, http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, weblink.SignInLink(url.PathEscape(rawToken)), http.StatusFound)
	}
}

// OpenMagicLink handles POST /api/v1/auth/magic-link/open with
// {token, here}. It is the only way a link signs anybody in
// (docs/adr/2026-09-28-a-link-knows-where-it-was-asked-for.md):
//
//   - the browser that asked (its cookie matches the row): signed in, or
//     username_required plus a signup token for a new address (docs/adr/013);
//   - anywhere else: {"status":"code"} with the code to type where sign-in
//     was asked for, and nothing spent;
//   - here: true, the "Sign in on this device" button: signed in, and the row
//     spent, so the code stops working;
//   - a new address on a quilt that takes new accounts by invitation only:
//     {"status":"invite_required"} in place of username_required, row spent.
//
// Unknown, spent and expired links are one refusal.
func OpenMagicLink(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Token string `json:"token"`
			Here  bool   `json:"here"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Token == "" {
			writeJSONError(w, http.StatusBadRequest, "invalid or expired link")
			return
		}

		nonce := ""
		if c, err := r.Cookie(signInRequestCookie); err == nil {
			nonce = c.Value
		}

		opening, err := auth.OpenMagicLink(db, req.Token, nonce, req.Here)
		if errors.Is(err, auth.ErrInviteRequired) {
			writeInviteRequired(w)
			return
		}
		if err != nil {
			if !errors.Is(err, auth.ErrInvalidMagicLink) {
				log.Printf("magic link: open failed: %v", err)
			}
			writeJSONError(w, http.StatusBadRequest, "invalid or expired link")
			return
		}

		if !opening.Redeemed {
			writeJSONStatus(w, http.StatusOK, map[string]interface{}{
				"status": "code",
				"email":  opening.Email,
				"code":   opening.Code,
			})
			return
		}

		if opening.User == nil {
			writeJSONStatus(w, http.StatusOK, map[string]interface{}{
				"status":       "username_required",
				"signup_token": opening.SignupToken,
			})
			return
		}

		ip := clientIP(r)
		sessionToken, err := auth.CreateSession(db, opening.User.ID, ip, r.UserAgent())
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to create session")
			return
		}
		auth.SetSessionCookie(w, sessionToken)
		auth.LogAuditEvent(db, opening.User.ID, "user.login", "user", opening.User.ID, `{"method":"magic_link"}`, ip)

		writeJSONStatus(w, http.StatusOK, map[string]interface{}{
			"status": "signed_in",
			"user":   opening.User,
		})
	}
}

// writeInviteRequired is what the link's page and the code form get for an
// address with no account on a quilt that takes new accounts by invitation
// only (docs/adr/2026-12-04-a-quilt-can-take-new-accounts-by-invitation-only.md).
// A 200 with a status, like username_required beside it: it is the answer to
// a proven address, not a failure, and the client branches on status.
func writeInviteRequired(w http.ResponseWriter) {
	writeJSONStatus(w, http.StatusOK, map[string]interface{}{
		"status": "invite_required",
	})
}

// VerifyMagicCode handles POST /api/v1/auth/magic-link/verify with
// {email, code}. It is the same sign-in as the emailed link, for a client
// that cannot receive that link in its own session — a native app, a CLI,
// a second device — so the proof walks back as six typed digits instead of
// a redirect. Nothing about it is specific to any one kind of client.
//
// Responses match the JSON branch of VerifyMagicLink: the user with a
// session cookie set, or username_required plus a signup token for an
// address with no account yet (docs/adr/013).
func VerifyMagicCode(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Email string `json:"email"`
			Code  string `json:"code"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid or expired code")
			return
		}

		// The per-email limiter keeps this endpoint cheap; the row's own
		// attempt counter is what actually bounds a guesser (five wrong
		// codes spend the row, link included). A throttled caller gets the
		// one generic refusal every other failure gets, so the endpoint has
		// exactly one thing to say and cannot be read for anything else.
		email, err := auth.NormalizeEmail(req.Email)
		if err == nil {
			if rerr := middleware.CheckMagicCodeRate(email); rerr != nil {
				writeJSONError(w, http.StatusBadRequest, "invalid or expired code")
				return
			}
		}

		user, signupToken, err := auth.VerifyMagicCode(db, req.Email, req.Code)
		if errors.Is(err, auth.ErrInviteRequired) {
			writeInviteRequired(w)
			return
		}
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid or expired code")
			return
		}

		if user == nil {
			// New address: no account yet. The client sends the person to
			// username selection with this token.
			writeJSONStatus(w, http.StatusOK, map[string]interface{}{
				"status":       "username_required",
				"signup_token": signupToken,
			})
			return
		}

		ip := clientIP(r)

		sessionToken, err := auth.CreateSession(db, user.ID, ip, r.UserAgent())
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to create session")
			return
		}

		auth.SetSessionCookie(w, sessionToken)
		auth.LogAuditEvent(db, user.ID, "user.login", "user", user.ID, `{"method":"magic_code"}`, ip)

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(user)
	}
}

// ValidateSignupToken handles GET /api/v1/auth/signup/{token}/validate.
// Lets the signup-completion page show which email is being signed up
// before the form is submitted. Possession of the token is proof of
// control of that email (it arrived there), so echoing it back to the
// holder leaks nothing.
func ValidateSignupToken(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rawToken := r.PathValue("token")
		if rawToken == "" {
			http.Error(w, `{"error":"token required"}`, http.StatusBadRequest)
			return
		}

		email, err := auth.ValidateSignupToken(db, rawToken)
		if err != nil {
			http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusNotFound)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		// Whether this signup is the one that claims the quilt, so the form
		// knows to ask for the bootstrap token (docs/adr/070). Told here
		// rather than on /instance because it is only ever the next question
		// for someone already holding a valid signup token.
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"valid":                 true,
			"email":                 email,
			"needs_bootstrap_token": auth.NoUsersExist(db),
		}); err != nil {
			log.Printf("auth: writing signup token check: %v", err)
		}
	}
}

// CompleteSignup handles POST /api/v1/auth/signup with
// {token, username, display_name}. Consumes the signup token issued by
// magic-link verification and creates the account with the chosen
// username (docs/adr/013).
func CompleteSignup(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Token       string `json:"token"`
			Username    string `json:"username"`
			DisplayName string `json:"display_name"`
			// Only a fresh instance reads this (docs/adr/070); once an
			// account exists it is ignored.
			BootstrapToken string `json:"bootstrap_token"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.Token == "" || req.Username == "" {
			http.Error(w, `{"error":"token and username are required"}`, http.StatusBadRequest)
			return
		}

		user, err := auth.CompleteSignup(db, req.Token, req.Username, req.DisplayName, req.BootstrapToken)
		if errors.Is(err, auth.ErrInviteRequired) {
			writeJSONStatus(w, http.StatusForbidden, map[string]interface{}{
				"error": auth.ErrInviteRequired.Error(),
				"code":  "invite_required",
			})
			return
		}
		if err != nil {
			http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}

		ip := clientIP(r)

		// A new account starts by following the home patch, where the quilt
		// names one (docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md).
		followHomePatch(db, user.ID, ip)

		token, err := auth.CreateSession(db, user.ID, ip, r.UserAgent())
		if err != nil {
			http.Error(w, `{"error":"failed to create session"}`, http.StatusInternalServerError)
			return
		}

		auth.SetSessionCookie(w, token)
		auth.LogAuditEvent(db, user.ID, "user.create", "user", user.ID, `{"method":"magic_link"}`, ip)
		auth.LogAuditEvent(db, user.ID, "user.login", "user", user.ID, `{"method":"magic_link"}`, ip)

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(user); err != nil {
			log.Printf("auth: writing user: %v", err)
		}
	}
}

// maxCredentialPayloadBytes bounds the attestation body we buffer in order to
// read the passkey name out of it. Attestation objects are a few KB at most;
// this leaves generous headroom without letting an authenticated request hand
// us an unbounded read.
const maxCredentialPayloadBytes = 1 << 20

// WebAuthnRegisterBegin handles POST /api/v1/auth/webauthn/register/begin.
func WebAuthnRegisterBegin(db *database.DB, wa *auth.WebAuthnService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		optJSON, err := wa.BeginRegistration(user)
		if err != nil {
			http.Error(w, `{"error":"failed to begin registration"}`, http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write(optJSON); err != nil {
			log.Printf("auth: writing ceremony options: %v", err)
		}
	}
}

// WebAuthnRegisterFinish handles POST /api/v1/auth/webauthn/register/finish.
func WebAuthnRegisterFinish(db *database.DB, wa *auth.WebAuthnService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		// The name rides alongside the credential as a sibling field rather than
		// wrapping it, so a client that sends only the raw credential still
		// enrolls successfully and just gets the default name.
		body, err := io.ReadAll(io.LimitReader(r.Body, maxCredentialPayloadBytes))
		if err != nil {
			http.Error(w, `{"error":"invalid credential response"}`, http.StatusBadRequest)
			return
		}

		var named struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(body, &named); err != nil {
			http.Error(w, `{"error":"invalid credential response"}`, http.StatusBadRequest)
			return
		}

		parsedResponse, err := protocol.ParseCredentialCreationResponseBody(bytes.NewReader(body))
		if err != nil {
			http.Error(w, `{"error":"invalid credential response"}`, http.StatusBadRequest)
			return
		}

		cred, err := wa.FinishRegistration(user, parsedResponse, named.Name)
		if err != nil {
			http.Error(w, `{"error":"registration failed: `+err.Error()+`"}`, http.StatusBadRequest)
			return
		}

		ip := clientIP(r)
		auth.LogAuditEvent(db, user.ID, "credential.enroll", "credential", cred.ID, "{}", ip)

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(cred); err != nil {
			log.Printf("auth: writing credential: %v", err)
		}
	}
}

// StepUpStatus handles GET /api/v1/auth/step-up — what the current session
// can do without further ceremony, and whether the person even has a passkey
// to step up with.
//
// The admin UI reads this to warn about a missing passkey *before* someone
// reaches for the export button, which ADR 017 asks for specifically: the
// requirement should not be discovered at the moment it blocks you.
func StepUpStatus(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		resp := map[string]interface{}{
			"has_passkey": auth.HasCredential(db, user.ID),
			"active":      middleware.SudoSatisfied(db, r),
			"window_secs": int(auth.SudoWindow.Seconds()),
		}
		// What this session could step up with instead of a passkey
		// (docs/adr/099), so the dialog offers the code field only when a
		// code would actually be taken. Codes minted during this session
		// are not counted, and the page must not pretend otherwise.
		if cookie, err := r.Cookie(auth.CookieName); err == nil {
			resp["recovery_ready"] = auth.UsableStepUpCodes(db, user.ID, cookie.Value)
		} else {
			resp["recovery_ready"] = 0
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			log.Printf("auth: writing step-up status: %v", err)
		}
	}
}

// StepUpBegin handles POST /api/v1/auth/step-up/begin — starts a WebAuthn
// assertion for the signed-in user (docs/adr/017).
func StepUpBegin(db *database.DB, wa *auth.WebAuthnService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		optJSON, err := wa.BeginStepUp(user)
		if errors.Is(err, auth.ErrNoCredentials) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			if err := json.NewEncoder(w).Encode(map[string]string{
				"error": "This action needs a passkey. Enroll one in Security settings first.",
				"code":  "passkey_required",
			}); err != nil {
				log.Printf("auth: writing step-up refusal: %v", err)
			}
			return
		}
		if err != nil {
			http.Error(w, `{"error":"failed to begin step-up"}`, http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write(optJSON); err != nil {
			log.Printf("auth: writing ceremony options: %v", err)
		}
	}
}

// StepUpFinish handles POST /api/v1/auth/step-up/finish — verifies the
// assertion and opens the five-minute window on this session.
func StepUpFinish(db *database.DB, wa *auth.WebAuthnService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		parsedResponse, err := protocol.ParseCredentialRequestResponseBody(r.Body)
		if err != nil {
			http.Error(w, `{"error":"invalid assertion response"}`, http.StatusBadRequest)
			return
		}

		if err := wa.FinishStepUp(user, parsedResponse); err != nil {
			http.Error(w, `{"error":"step-up failed: `+err.Error()+`"}`, http.StatusBadRequest)
			return
		}

		// The window is written to the row of the session presenting the
		// cookie, so it is confined to this browser and dies with logout.
		cookie, err := r.Cookie(auth.CookieName)
		if err != nil {
			http.Error(w, `{"error":"no session"}`, http.StatusUnauthorized)
			return
		}
		until, err := auth.GrantSudo(db, cookie.Value)
		if err != nil {
			http.Error(w, `{"error":"failed to open confirmation window"}`, http.StatusInternalServerError)
			return
		}

		auth.LogAuditEvent(db, user.ID, "auth.step_up", "user", user.ID, "{}", clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"active":     true,
			"expires_at": until.Format(time.RFC3339),
		}); err != nil {
			log.Printf("auth: writing step-up window: %v", err)
		}
	}
}

// StepUpRecovery handles POST /api/v1/auth/step-up/recovery — burns one
// recovery code to open the same five-minute window a passkey opens
// (docs/adr/099).
//
// docs/adr/017 gated the irreversible on a WebAuthn assertion and said that
// locked nobody out, because enrolling needs only the session you hold. It
// does lock people out: a device with no authenticator cannot enrol, and
// since then the gate spread from three instance-level acts to a patch's
// monthly minute-taking (docs/adr/052). A coalition secretary on an office
// desktop had no way to record what her meeting decided.
func StepUpRecovery(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		var req struct {
			Code string `json:"code"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Code == "" {
			http.Error(w, `{"error":"a recovery code is required"}`, http.StatusBadRequest)
			return
		}

		ip := clientIP(r)
		// The same tight limiter sign-in redemption uses: twelve characters
		// of a 31-letter alphabet is a long way beyond an online guessing
		// budget, but only while the budget stays small.
		if err := middleware.CheckRecoveryRedeemRate(user.Username, ip); err != nil {
			w.Header().Set("Retry-After", "120")
			http.Error(w, `{"error":"too many attempts. Wait a couple of minutes"}`, http.StatusTooManyRequests)
			return
		}

		cookie, err := r.Cookie(auth.CookieName)
		if err != nil {
			http.Error(w, `{"error":"no session"}`, http.StatusUnauthorized)
			return
		}

		remaining, err := auth.StepUpWithRecoveryCode(db, user.ID, cookie.Value, req.Code)
		if err != nil {
			code := "invalid_code"
			switch {
			case errors.Is(err, auth.ErrNoRecoveryCodes):
				code = "no_recovery_codes"
			case errors.Is(err, auth.ErrRecoveryCodesTooNew):
				code = "recovery_codes_too_new"
			case errors.Is(err, auth.ErrInvalidRecoveryCode):
				code = "invalid_code"
			default:
				http.Error(w, `{"error":"failed to check that code"}`, http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			if encErr := json.NewEncoder(w).Encode(map[string]string{"error": err.Error(), "code": code}); encErr != nil {
				log.Printf("auth: writing step-up refusal: %v", encErr)
			}
			return
		}

		until, err := auth.GrantSudo(db, cookie.Value)
		if err != nil {
			http.Error(w, `{"error":"failed to open confirmation window"}`, http.StatusInternalServerError)
			return
		}

		auth.LogAuditEventJSON(db, user.ID, "auth.step_up", "user", user.ID,
			map[string]any{"method": "recovery_code", "codes_remaining": remaining}, ip)

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"active":             true,
			"expires_at":         until.Format(time.RFC3339),
			"codes_remaining":    remaining,
			"used_recovery_code": true,
		}); err != nil {
			log.Printf("auth: writing step-up window: %v", err)
		}
	}
}

// WebAuthnLoginBegin handles POST /api/v1/auth/webauthn/login/begin.
func WebAuthnLoginBegin(wa *auth.WebAuthnService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		optJSON, err := wa.BeginLogin()
		if err != nil {
			http.Error(w, `{"error":"failed to begin login"}`, http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write(optJSON); err != nil {
			log.Printf("auth: writing ceremony options: %v", err)
		}
	}
}

// WebAuthnLoginFinish handles POST /api/v1/auth/webauthn/login/finish.
func WebAuthnLoginFinish(db *database.DB, wa *auth.WebAuthnService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parsedResponse, err := protocol.ParseCredentialRequestResponseBody(r.Body)
		if err != nil {
			http.Error(w, `{"error":"invalid assertion response"}`, http.StatusBadRequest)
			return
		}

		user, err := wa.FinishLogin(parsedResponse)
		if err != nil {
			http.Error(w, `{"error":"login failed: `+err.Error()+`"}`, http.StatusBadRequest)
			return
		}

		ip := clientIP(r)

		sessionToken, err := auth.CreateSession(db, user.ID, ip, r.UserAgent())
		if err != nil {
			http.Error(w, `{"error":"failed to create session"}`, http.StatusInternalServerError)
			return
		}

		auth.SetSessionCookie(w, sessionToken)
		auth.LogAuditEvent(db, user.ID, "user.login", "user", user.ID, `{"method":"webauthn"}`, ip)

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(user); err != nil {
			log.Printf("auth: writing user: %v", err)
		}
	}
}

// loadUserLinks populates user.Links from the users.links JSON column.
func loadUserLinks(db *database.DB, user *model.User) {
	var linksJSON string
	if err := db.QueryRow("SELECT COALESCE(links,'[]') FROM users WHERE id = ?", user.ID).Scan(&linksJSON); err != nil {
		log.Printf("auth: read links for %s: %v", user.ID, err)
		linksJSON = "[]"
	}
	user.Links = []model.NodeLink{}
	if err := json.Unmarshal([]byte(linksJSON), &user.Links); err != nil {
		log.Printf("auth: parse links for %s: %v", user.ID, err)
		user.Links = []model.NodeLink{}
	}
	user.Links = readableNodeLinks(user.Links)
}

// loadContactCard populates user.ContactItems with the person's own card
// (docs/adr/083). Only the Me handlers call it: the card is the person's own
// to see in full, and everyone else sees items patch by patch, through
// ListMembers or a profile they share a room with.
func loadContactCard(db *database.DB, user *model.User) {
	items, err := loadMyContactItems(db, user.ID)
	if err != nil {
		return
	}
	user.ContactItems = items
}

// Contact card field limits. Phone is free text on purpose — "+1 717 555
// 0100, Signal only" is a phone field as people actually fill it in.
const (
	maxContactPhone = 60
	maxContactEmail = 254
	maxContactNote  = 200
)

// loadMovedTo populates user.MovedTo from the users.moved_to column
// (docs/adr/090). Session validation does not carry it, so every handler
// that answers with the person's own record reads it here.
func loadMovedTo(db *database.DB, user *model.User) {
	if err := db.QueryRow("SELECT COALESCE(moved_to,'') FROM users WHERE id = ?", user.ID).Scan(&user.MovedTo); err != nil {
		log.Printf("auth: read moved_to for %s: %v", user.ID, err)
	}
}

// loadTrustedPatches fills the per-patch scope of the trusted-contributor
// grant (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-
// calendar.md) — only the patches still unclaimed, because trustedNodesByUser
// filters by status and the instance admin's grant ends when a patch is
// claimed.
// The Me payload is the one place a client learns this reach: memberships
// cannot carry it, since an unclaimed patch admits nobody, and without it a
// person trusted on one patch would be shown no way to speak for it from
// anywhere but that patch's own page.
func loadTrustedPatches(db *database.DB, user *model.User) {
	refs := trustedNodesByUser(db, []string{user.ID})[user.ID]
	user.TrustedPatches = nil
	for _, n := range refs {
		user.TrustedPatches = append(user.TrustedPatches, model.TrustedPatch{ID: n.ID, Slug: n.Slug, Name: n.Name})
	}

	// The grants active patches gave, as their own list (see
	// model.User.PatchTrustedOn for why they are not folded in above).
	user.PatchTrustedOn = nil
	rows, err := db.Query(
		`SELECT n.id, n.slug, n.name
		 FROM node_trusted_contributors ntc JOIN nodes n ON n.id = ntc.node_id
		 WHERE ntc.user_id = ? AND ntc.source = 'patch'
		   AND n.status = 'active' AND n.removed_at IS NULL
		 ORDER BY ntc.granted_at ASC`, user.ID,
	)
	if err != nil {
		return
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var p model.TrustedPatch
		if err := rows.Scan(&p.ID, &p.Slug, &p.Name); err != nil {
			continue
		}
		user.PatchTrustedOn = append(user.PatchTrustedOn, p)
	}
}

// Me handles GET /api/v1/auth/me.
func Me(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		loadUserLinks(db, user)
		loadContactCard(db, user)
		loadMovedTo(db, user)
		loadTrustedPatches(db, user)
		var hide, hideAI, credit int
		if err := db.QueryRow("SELECT hide_amended_linings, hide_ai_work, credit_added_patches FROM users WHERE id = ?", user.ID).Scan(&hide, &hideAI, &credit); err != nil {
			log.Printf("auth: read personal settings for %s: %v", user.ID, err)
		}
		user.HideAmendedLinings = hide == 1
		user.HideAIWork = hideAI == 1
		user.CreditAddedPatches = credit == 1
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(user); err != nil {
			log.Printf("auth: writing user: %v", err)
		}
	}
}

// UpdateMe handles PATCH /api/v1/auth/me — update current user's profile.
func UpdateMe(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		var req struct {
			DisplayName        *string           `json:"display_name"`
			Bio                *string           `json:"bio"`
			Links              *[]model.NodeLink `json:"links"`
			StartOnMyQuilt     *bool             `json:"start_on_my_quilt"`
			HideAmendedLinings *bool             `json:"hide_amended_linings"`
			// Hide patches that declare their work relies on AI from this
			// person's discovery (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md).
			HideAIWork *bool `json:"hide_ai_work"`
			// Name me on the patches I added
			// (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md).
			CreditAddedPatches *bool `json:"credit_added_patches"`
			// MovedTo is the person's own "we've moved" pointer
			// (docs/adr/090). "" clears it.
			MovedTo *string `json:"moved_to"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		// A person's links are hrefs on a public page exactly as a patch's
		// are, and take the same rule (node_links.go): http(s) only, checked
		// before anything in this request is written, so a refused list
		// does not leave the name half saved beside it. Until this they
		// were stored as sent, and `javascript:` on a profile ran for
		// whoever clicked it.
		if req.Links != nil {
			links, msg := normalizeProfileLinks(*req.Links)
			if msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
			req.Links = &links
		}

		// The moved-to pointer (docs/adr/090). Checked here because the
		// public profile renders it as an href, the same reason
		// events.event_url is checked at every write path (docs/adr/079).
		if req.MovedTo != nil {
			moved := strings.TrimSpace(*req.MovedTo)
			if msg := validateMovedTo(moved); msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
			var stored interface{}
			if moved != "" {
				stored = moved
			}
			_, err := db.Exec("UPDATE users SET moved_to = ?, updated_at = ? WHERE id = ?",
				stored, clock.Now(), user.ID)
			if err != nil {
				http.Error(w, `{"error":"failed to update where you moved to"}`, http.StatusInternalServerError)
				return
			}
		}

		if req.DisplayName != nil {
			_, err := db.Exec("UPDATE users SET display_name = ?, updated_at = ? WHERE id = ?",
				*req.DisplayName, clock.Now(), user.ID)
			if err != nil {
				http.Error(w, `{"error":"failed to update display name"}`, http.StatusInternalServerError)
				return
			}
			user.DisplayName = *req.DisplayName
		}

		if req.Bio != nil {
			_, err := db.Exec("UPDATE users SET bio = ?, updated_at = ? WHERE id = ?",
				*req.Bio, clock.Now(), user.ID)
			if err != nil {
				http.Error(w, `{"error":"failed to update bio"}`, http.StatusInternalServerError)
				return
			}
			user.Bio = *req.Bio
		}

		if req.Links != nil {
			lb, _ := json.Marshal(*req.Links)
			_, err := db.Exec("UPDATE users SET links = ?, updated_at = ? WHERE id = ?",
				string(lb), clock.Now(), user.ID)
			if err != nil {
				http.Error(w, `{"error":"failed to update links"}`, http.StatusInternalServerError)
				return
			}
		}
		if req.StartOnMyQuilt != nil {
			_, err := db.Exec("UPDATE users SET start_on_my_quilt = ?, updated_at = ? WHERE id = ?",
				*req.StartOnMyQuilt, clock.Now(), user.ID)
			if err != nil {
				http.Error(w, `{"error":"failed to update landing preference"}`, http.StatusInternalServerError)
				return
			}
			user.StartOnMyQuilt = *req.StartOnMyQuilt
		}

		if req.HideAmendedLinings != nil {
			v := 0
			if *req.HideAmendedLinings {
				v = 1
			}
			_, err := db.Exec("UPDATE users SET hide_amended_linings = ?, updated_at = ? WHERE id = ?",
				v, clock.Now(), user.ID)
			if err != nil {
				http.Error(w, `{"error":"failed to update setting"}`, http.StatusInternalServerError)
				return
			}
		}
		if req.HideAIWork != nil {
			if _, err := db.Exec("UPDATE users SET hide_ai_work = ?, updated_at = ? WHERE id = ?",
				*req.HideAIWork, clock.Now(), user.ID); err != nil {
				http.Error(w, `{"error":"failed to update setting"}`, http.StatusInternalServerError)
				return
			}
		}
		if req.CreditAddedPatches != nil {
			if _, err := db.Exec("UPDATE users SET credit_added_patches = ?, updated_at = ? WHERE id = ?",
				*req.CreditAddedPatches, clock.Now(), user.ID); err != nil {
				http.Error(w, `{"error":"failed to update setting"}`, http.StatusInternalServerError)
				return
			}
		}
		loadUserLinks(db, user)
		loadContactCard(db, user)
		loadMovedTo(db, user)
		var hide, hideAI, credit int
		if err := db.QueryRow("SELECT hide_amended_linings, hide_ai_work, credit_added_patches FROM users WHERE id = ?", user.ID).Scan(&hide, &hideAI, &credit); err != nil {
			log.Printf("auth: read personal settings for %s: %v", user.ID, err)
		}
		user.HideAmendedLinings = hide == 1
		user.HideAIWork = hideAI == 1
		user.CreditAddedPatches = credit == 1

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(user); err != nil {
			log.Printf("auth: writing user: %v", err)
		}
	}
}

// Logout handles POST /api/v1/auth/logout.
func Logout(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(auth.CookieName)
		if err == nil {
			user := middleware.UserFromContext(r.Context())
			if err := auth.DestroySession(db, cookie.Value); err != nil {
				log.Printf("auth: destroy session: %v", err)
			}
			if user != nil {
				auth.LogAuditEvent(db, user.ID, "user.logout", "user", user.ID, "{}", clientIP(r))
			}
		}

		auth.ClearSessionCookie(w)

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok"}); err != nil {
			log.Printf("auth: writing status: %v", err)
		}
	}
}

// ListCredentials handles GET /api/v1/auth/credentials.
func ListCredentials(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		rows, err := db.Query(
			`SELECT id, user_id, name, created_at FROM credentials WHERE user_id = ? ORDER BY created_at`,
			user.ID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to list credentials"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		type credResponse struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			CreatedAt string `json:"created_at"`
		}
		var creds []credResponse
		for rows.Next() {
			var c credResponse
			var userID string
			if err := rows.Scan(&c.ID, &userID, &c.Name, &c.CreatedAt); err != nil {
				continue
			}
			creds = append(creds, c)
		}
		if creds == nil {
			creds = []credResponse{}
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(creds); err != nil {
			log.Printf("auth: writing credential list: %v", err)
		}
	}
}

// RenameCredential handles PATCH /api/v1/auth/credentials/{id}. Passkeys are
// only distinguishable by their names, so someone who enrolled several before
// naming was possible needs a way to tell them apart after the fact.
func RenameCredential(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		credID := r.PathValue("id")
		if credID == "" {
			http.Error(w, `{"error":"credential id required"}`, http.StatusBadRequest)
			return
		}

		var req struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		name := auth.SanitizeCredentialName(req.Name)

		// Scoped by user_id: a credential id is not a capability to rename
		// someone else's passkey.
		result, err := db.Exec(
			`UPDATE credentials SET name = ? WHERE id = ? AND user_id = ?`,
			name, credID, user.ID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to rename credential"}`, http.StatusInternalServerError)
			return
		}
		if rows, _ := result.RowsAffected(); rows == 0 {
			http.Error(w, `{"error":"credential not found"}`, http.StatusNotFound)
			return
		}

		auth.LogAuditEvent(db, user.ID, "credential.rename", "credential", credID, "{}", clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"id": credID, "name": name}); err != nil {
			log.Printf("auth: writing credential rename: %v", err)
		}
	}
}

// DeleteCredential handles DELETE /api/v1/auth/credentials/{id}.
func DeleteCredential(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		credID := r.PathValue("id")
		if credID == "" {
			http.Error(w, `{"error":"credential id required"}`, http.StatusBadRequest)
			return
		}

		result, err := db.Exec(
			`DELETE FROM credentials WHERE id = ? AND user_id = ?`,
			credID, user.ID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to delete credential"}`, http.StatusInternalServerError)
			return
		}
		rows, _ := result.RowsAffected()
		if rows == 0 {
			http.Error(w, `{"error":"credential not found"}`, http.StatusNotFound)
			return
		}

		// Revoking a passkey is how someone responds to a device being lost or
		// stolen, so cut every other live session with it — removing the
		// credential alone would leave any session it created still valid.
		// The requesting session survives: the person doing this is present
		// and authenticated, and signing them out mid-flow helps no one.
		if cookie, err := r.Cookie(auth.CookieName); err == nil {
			if err := auth.DestroyOtherUserSessions(db, user.ID, cookie.Value); err != nil {
				log.Printf("auth: revoke other sessions for %s: %v", user.ID, err)
			}
		}

		auth.LogAuditEvent(db, user.ID, "credential.revoke", "credential", credID, "{}", clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok"}); err != nil {
			log.Printf("auth: writing status: %v", err)
		}
	}
}
