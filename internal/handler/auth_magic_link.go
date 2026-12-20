package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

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
