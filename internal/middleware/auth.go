package middleware

import (
	"context"
	"encoding/json"
	"log"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

type contextKey string

// UserContextKey is the context key used to store the authenticated user.
const UserContextKey contextKey = "patchwork_user"

// For backwards compat with internal references
const userContextKey = UserContextKey

// UserFromContext extracts the authenticated user from the request context.
func UserFromContext(ctx context.Context) *model.User {
	u, _ := ctx.Value(userContextKey).(*model.User)
	return u
}

// AuthRequired is middleware that checks for a valid session cookie
// and injects the user into the request context. Returns 401 if no valid session.
func AuthRequired(db *database.DB, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(auth.CookieName)
		if err != nil {
			http.Error(w, `{"error":"authentication required"}`, http.StatusUnauthorized)
			return
		}

		user, err := auth.ValidateSession(db, cookie.Value)
		if err != nil || user == nil {
			http.Error(w, `{"error":"invalid or expired session"}`, http.StatusUnauthorized)
			return
		}

		// A suspended account signs in to one page and nothing else
		// (docs/adr/2026-12-12-a-suspended-account-signs-in-to-one-page.md).
		if user.SuspendedAt != nil && !SuspendedMayReach(r) {
			writeSuspended(w)
			return
		}

		ctx := context.WithValue(r.Context(), userContextKey, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	}
}

// AuthOptional injects the user into context if a valid session exists,
// but does NOT block the request if unauthenticated. Use for public
// endpoints that return extra data for logged-in users.
func AuthOptional(db *database.DB, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(auth.CookieName)
		if err == nil {
			user, err := auth.ValidateSession(db, cookie.Value)
			// A suspended session reads what a signed-out visitor reads:
			// no members-only room opens to it.
			if err == nil && user != nil && (user.SuspendedAt == nil || SuspendedMayReach(r)) {
				ctx := context.WithValue(r.Context(), userContextKey, user)
				r = r.WithContext(ctx)
			}
		}
		next.ServeHTTP(w, r)
	}
}

// suspendedRoutes are the only routes a suspended session reaches
// (docs/adr/2026-12-12-a-suspended-account-signs-in-to-one-page.md): read
// who you are, see the suspension and appeal it, download your data, delete
// the account (with the step-up it takes, and a passkey to give that
// step-up), and sign out. Everything else answers 403, reads included, and an
// AuthOptional read treats the session as signed out. Matched on the route
// pattern the mux chose, so a path parameter cannot widen it.
var suspendedRoutes = map[string]bool{
	"GET /api/v1/auth/me":                        true,
	"POST /api/v1/auth/logout":                   true,
	"GET /api/v1/users/me/suspension":            true,
	"POST /api/v1/users/me/suspension/appeal":    true,
	"GET /api/v1/users/me/export":                true,
	"DELETE /api/v1/users/me":                    true,
	"GET /api/v1/auth/step-up":                   true,
	"POST /api/v1/auth/step-up/begin":            true,
	"POST /api/v1/auth/step-up/finish":           true,
	"POST /api/v1/auth/step-up/recovery":         true,
	"POST /api/v1/auth/webauthn/register/begin":  true,
	"POST /api/v1/auth/webauthn/register/finish": true,
}

// SuspendedMayReach reports whether a suspended session may use the route
// this request was matched to.
func SuspendedMayReach(r *http.Request) bool {
	return suspendedRoutes[r.Pattern]
}

// SuspendedRoutes lists the routes a suspended session reaches, for the
// test that holds the list to the route table.
func SuspendedRoutes() []string {
	out := make([]string, 0, len(suspendedRoutes))
	for p := range suspendedRoutes {
		out = append(out, p)
	}
	return out
}

func writeSuspended(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	if err := json.NewEncoder(w).Encode(map[string]any{"error": "Your account has been suspended", "suspended": true}); err != nil {
		return
	}
}

// AdminRequired wraps AuthRequired and additionally checks that the user has the
// "admin" role and is not suspended.
//
// AuthRequired already confines a suspended session to SuspendedMayReach,
// which names no admin route; the check here stays so that an admin route can
// never be opened to one by adding it to that list.
func AdminRequired(db *database.DB, next http.HandlerFunc) http.HandlerFunc {
	return AuthRequired(db, func(w http.ResponseWriter, r *http.Request) {
		user := UserFromContext(r.Context())
		if user == nil || user.Role != "admin" {
			http.Error(w, `{"error":"admin access required"}`, http.StatusForbidden)
			return
		}
		if user.SuspendedAt != nil {
			http.Error(w, `{"error":"Your account has been suspended"}`, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// SudoRequired gates an action behind a live step-up window — a WebAuthn
// assertion (or pre-session recovery code, docs/adr/099) completed in the last
// few minutes (docs/adr/017).
//
// It wraps the high-impact and irreversible routes: instance wipe, instance
// export, setting a user's email, issuing an admin attestation, adding a
// native app, self-serve account deletion, designating a patch successor, and
// recording, linking or striking governance attestations. Promotion to instance
// admin asks SudoSatisfied conditionally instead. cmd/patchwork/routes.go is
// the list, and TestBuildRoutes_SudoRequiredGates holds it.
// Deliberately not every admin route: re-prompting for routine moderation trains
// people to approve prompts without reading them, which is how step-up auth stops
// working. Holding a valid session is proof of *identity*; for these actions it
// is not proof of *presence*, and that is what this asks for.
//
// Compose it inside AuthRequired or AdminRequired, which has already established
// the session.
func SudoRequired(db *database.DB, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !SudoSatisfied(db, r) {
			WriteSudoRequired(db, w, r)
			return
		}
		next.ServeHTTP(w, r)
	}
}

// SudoSatisfied reports whether the request's own session is inside a live
// step-up window. Exposed for handlers that gate conditionally — promoting to
// admin is one field of a general-purpose PATCH, so the check cannot live in
// the router.
func SudoSatisfied(db *database.DB, r *http.Request) bool {
	cookie, err := r.Cookie(auth.CookieName)
	if err != nil {
		return false
	}
	return auth.SudoActive(db, cookie.Value)
}

// WriteSudoRequired sends the 403 that tells the SPA to run a step-up
// ceremony. The body distinguishes "confirm with your passkey" from "you have
// no passkey, enroll one first", because those need different UI and the
// second is not something to discover mid-action.
func WriteSudoRequired(db *database.DB, w http.ResponseWriter, r *http.Request) {
	code := "sudo_required"
	message := "Confirm with your passkey to continue."

	if user := UserFromContext(r.Context()); user != nil && !auth.HasCredential(db, user.ID) {
		code = "passkey_required"
		message = "This action needs a passkey. Enroll one in Security settings first."
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	if err := json.NewEncoder(w).Encode(map[string]string{"error": message, "code": code}); err != nil {
		log.Printf("middleware: encode sudo required response: %v", err)
	}
}
