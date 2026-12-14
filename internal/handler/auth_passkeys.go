package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/go-webauthn/webauthn/protocol"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// WebAuthnRegisterBegin handles POST /api/v1/auth/webauthn/register/begin.
func WebAuthnRegisterBegin(db *database.DB, wa *auth.WebAuthnService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !recentOrSteppedUp(db, r) {
			middleware.WriteSudoRequired(db, w, r)
			return
		}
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
		if !recentOrSteppedUp(db, r) {
			middleware.WriteSudoRequired(db, w, r)
			return
		}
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
